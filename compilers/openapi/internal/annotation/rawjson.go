// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// RawFromNode converts a YAML node to the canonical JSON an Unmodeled entry
// holds. An absent node yields (nil, nil): no construct was there. One that
// cannot be represented yields an error, so no caller announces a preservation
// that never happened (GitHub #144).
//
// A mapping holds the members the parser reads (nodeview.View.MappingPairs), a
// key written twice at the copy the model reads
// (docs/parser-library.md#duplicate-key). Conversion fails on a mapping merging
// past nodeview.MergeDepthLimit, a scalar value.Classify refuses, invalid
// UTF-8, and an alias that cycles or expands past the node budget. Numeric
// literals stay exact (GitHub #32).
func RawFromNode(node *yaml.Node) (ir.RawValue, error) {
	if node == nil {
		return nil, nil
	}
	conv := newRawConv()
	data, err := conv.node(nil, node, 0)
	if err != nil {
		return nil, fmt.Errorf("render yaml node as json: %w", err)
	}
	return data, nil
}

// Bounds on one conversion, a backstop. A YAML node is a graph, not a tree: an
// alias may point at an ancestor, and a chain of aliases each naming the one
// above it expands multiplicatively. scan's cycle detector refuses both shapes
// long before a node reaches here, at far tighter bounds, so the walk is
// bounded on its own terms rather than by what runs before it.
//
// maxRawDepth is yaml.v3's own parse-time nesting cap, so it binds only on
// input the parser could not have produced by nesting alone: an alias cycle.
const (
	maxRawDepth = 10000
	maxRawNodes = 1 << 20
)

// rawConv renders one YAML node as canonical JSON. It carries the node budget
// shared across the whole walk and the view every mapping is read through;
// depth is a parameter because it is a property of the path rather than of the
// conversion.
//
// A scalar renders to JSON text directly, never through a Go value: decoding a
// number into `any` rounds it through float64, the bug this file exists to close
// (GitHub #32). Every node appends to its parent's buffer, so a render is
// linear in the node's size.
type rawConv struct {
	nodes budget.Budget
	view  *nodeview.View
	// drop says a vendor extension whose value no JSON holds is left out, its
	// pointer from the rendered node noted in dropped, path being where the
	// walk is.
	drop    bool
	path    []string
	dropped []jsontext.Pointer
}

// RenderDroppingExtensions is RawFromNode for a construct kept whole, leaving
// out each vendor extension whose value no JSON holds, as the extension reader
// leaves one out where written: it returns those extensions' pointers from
// node, for their warnings (ExtensionDroppedDiag).
func RenderDroppingExtensions(node *yaml.Node) (ir.RawValue, []jsontext.Pointer, error) {
	if node == nil {
		return nil, nil, nil
	}
	conv := newRawConv()
	conv.drop = true
	data, err := conv.node(nil, node, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("render yaml node as json: %w", err)
	}
	return data, conv.dropped, nil
}

// ExtensionDroppedDiag reports the vendor extension at, which no JSON holds,
// left out of what kept it, as the extension reader reports one where written.
func ExtensionDroppedDiag(at ir.Provenance) ir.Diagnostic {
	name := at.Pointer.LastToken()
	at.Pointer = at.Pointer.Parent()
	return diag.Newf(ir.SeverityWarning, diag.DegradedConstruct, at, "extension %q could not be serialized", name)
}

// newRawConv returns a conversion with the whole of maxRawNodes to spend.
func newRawConv() rawConv {
	return rawConv{nodes: budget.New(budget.AtMost(maxRawNodes)), view: nodeview.New()}
}

// node appends any YAML node to dst as canonical JSON. On an error what it
// returns is no JSON, and the caller discards it.
func (c *rawConv) node(dst jsontext.Value, node *yaml.Node, depth int) (jsontext.Value, error) {
	if node == nil {
		return nil, errors.New("nil yaml node")
	}
	// A value the load phase read as left out is rendered as the source wrote
	// it (nodeview.Unread).
	node = nodeview.Written(node)
	if depth > maxRawDepth {
		return nil, fmt.Errorf("nesting exceeds %d", maxRawDepth)
	}
	if !c.nodes.Spend(1) {
		return nil, fmt.Errorf("expands past %d nodes", c.nodes.Limit().Cap())
	}

	switch node.Kind {
	case yaml.DocumentNode:
		if len(node.Content) != 1 {
			return nil, fmt.Errorf("document node holds %d children", len(node.Content))
		}
		return c.node(dst, node.Content[0], depth+1)
	case yaml.AliasNode:
		if node.Alias == nil {
			return nil, fmt.Errorf("alias %q resolves to nothing", node.Value)
		}
		return c.node(dst, node.Alias, depth+1)
	case yaml.ScalarNode:
		return appendScalar(dst, node)
	case yaml.SequenceNode:
		return c.sequence(dst, node, depth)
	case yaml.MappingNode:
		return c.mapping(dst, node, depth)
	default:
		return nil, fmt.Errorf("unsupported yaml node kind %d", node.Kind)
	}
}

// appendScalar appends a scalar node to dst as value.Classify reads it, the
// classification an ir.Value is lowered from too, so a scalar kept verbatim and
// one lowered are never two kinds (GitHub #783), as the JSON kind it reads as
// (value.Scalar.JSONKind).
func appendScalar(dst jsontext.Value, node *yaml.Node) (jsontext.Value, error) {
	scalar, err := value.Classify(node)
	if err != nil {
		return nil, err
	}
	switch scalar.JSONKind() {
	case value.ScalarNull:
		return append(dst, "null"...), nil
	case value.ScalarBool:
		return strconv.AppendBool(dst, scalar.Bool), nil
	case value.ScalarNumber:
		return spliceNumber(dst, node.Value, string(scalar.Number))
	default:
		// A string, and the kinds JSON names only as the text they were written as.
		return appendString(dst, scalar.Text)
	}
}

// spliceNumber appends number, an already-validated number value.Classify read,
// to dst as raw JSON, refusing it if it is not a JSON number. appendScalar is
// the one caller that splices a numeric literal straight into a document rather
// than an ir.Value field, so BigVal's contract (its text always renders as a
// JSON-valid number) is checked here.
//
// NewBigVal enforces that contract itself, so the check is unreachable through
// appendScalar and tests call this directly. It stays because dropping it would
// turn a future regression in BigVal into a document silently carrying a
// construct JSON cannot name (GitHub #45).
func spliceNumber(dst jsontext.Value, source, number string) (jsontext.Value, error) {
	if !jsontext.Value(number).IsValid() {
		return nil, fmt.Errorf("numeric literal %q renders as %q, which is not JSON", source, number)
	}
	return append(dst, number...), nil
}

// sequence appends a YAML sequence to dst as a JSON array, in source order.
func (c *rawConv) sequence(dst jsontext.Value, node *yaml.Node, depth int) (jsontext.Value, error) {
	dst = append(dst, '[')
	for i, child := range node.Content {
		if i > 0 {
			dst = append(dst, ',')
		}
		var err error
		c.enter(strconv.Itoa(i))
		dst, err = c.node(dst, child, depth+1)
		c.leave()
		if err != nil {
			return nil, err
		}
	}
	return append(dst, ']'), nil
}

// enter steps the walk into token, where it notes what it drops.
func (c *rawConv) enter(token string) {
	if c.drop {
		c.path = append(c.path, token)
	}
}

// leave steps the walk out of the token it entered last.
func (c *rawConv) leave() {
	if c.drop {
		c.path = c.path[:len(c.path)-1]
	}
}

// member renders pair, a mapping's member, onto dst: a vendor extension whose
// value no JSON holds is left out where c drops one, reporting whether it
// wrote.
func (c *rawConv) member(dst jsontext.Value, pair nodeview.Pair, depth int) (jsontext.Value, bool, error) {
	c.enter(pair.Key)
	defer c.leave()
	if !c.drop || !strings.HasPrefix(pair.Key, "x-") {
		out, err := c.member1(dst, pair, depth)
		return out, true, err
	}
	rendered, err := c.node(nil, pair.Val, depth+1)
	if err != nil {
		c.dropped = append(c.dropped, jsonpointer.Append("", c.path...))
		return dst, false, nil
	}
	if dst, err = appendString(dst, pair.Key); err != nil {
		return nil, false, fmt.Errorf("mapping key: %w", err)
	}
	return append(append(dst, ':'), rendered...), true, nil
}

// member1 renders pair, key and value, onto dst.
func (c *rawConv) member1(dst jsontext.Value, pair nodeview.Pair, depth int) (jsontext.Value, error) {
	var err error
	if dst, err = appendString(dst, pair.Key); err != nil {
		return nil, fmt.Errorf("mapping key: %w", err)
	}
	dst = append(dst, ':')
	return c.node(dst, pair.Val, depth+1)
}

// mapping appends a YAML mapping to dst as a JSON object of the members the
// parser reads, each key once (MappingPairs), in the byte order of their keys,
// as the IR's determinism invariant asks of every map it serializes. Of several
// members that fail to convert, the first by key is reported.
//
// A key written twice is held at the copy the model reads: the mapping's own
// last, and a merge source's first (docs/parser-library.md#duplicate-key), so
// a kept value agrees with the typed IR read beside it. A key written through
// an alias is the key it names (GitHub #1072).
func (c *rawConv) mapping(dst jsontext.Value, node *yaml.Node, depth int) (jsontext.Value, error) {
	pairs := c.view.MappingPairs(node)
	if c.view.Exhausted() {
		return nil, fmt.Errorf("mapping merges through `<<` deeper than %d levels", nodeview.MergeDepthLimit)
	}
	sorted := slices.SortedFunc(slices.Values(pairs), func(a, b nodeview.Pair) int {
		return strings.Compare(a.Key, b.Key)
	})

	dst = append(dst, '{')
	wrote := false
	for _, pair := range sorted {
		mark := len(dst)
		if wrote {
			dst = append(dst, ',')
		}
		out, written, err := c.member(dst, pair, depth)
		if err != nil {
			return nil, err
		}
		if !written {
			dst = dst[:mark]
			continue
		}
		dst, wrote = out, true
	}
	return append(dst, '}'), nil
}

// appendString appends text to dst as a JSON string with RFC 8785's minimal
// escaping, matching the IR's canonical form. Text that is not valid UTF-8
// fails the conversion rather than reaching the IR as U+FFFD, which a source
// could also have written itself.
func appendString(dst jsontext.Value, text string) (jsontext.Value, error) {
	quoted, err := jsontext.AppendQuote(dst, text)
	if err != nil {
		return nil, fmt.Errorf("string %q: %w", text, err)
	}
	return quoted, nil
}

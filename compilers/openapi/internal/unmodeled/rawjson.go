// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package unmodeled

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
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// RawFromNode converts a YAML node to the canonical JSON an Unmodeled entry
// holds. An absent node yields (nil, nil): no construct was there. One that
// cannot be represented yields an error, so no caller announces a preservation
// that never happened (GitHub #144).
//
// A mapping holds the members the parser reads (yamltree.View.MappingPairs), a
// key written twice at the copy the model reads
// (docs/parser-library.md#duplicate-key). Conversion fails on a mapping merging
// past yamltree.MergeDepthLimit, a scalar value.Classify refuses, invalid
// UTF-8, and an alias that cycles or expands past the node budget. Numeric
// literals stay exact (GitHub #32).
func RawFromNode(node *yaml.Node) (ir.RawValue, error) {
	data, err := RenderRawValue(node)
	if err != nil {
		return nil, fmt.Errorf("render yaml node as json: %w", err)
	}
	return data, nil
}

// RenderRawValue converts node to canonical JSON without wrapping its error, so
// callers reporting a dropped extension can surface the conversion cause
// directly.
func RenderRawValue(node *yaml.Node) (ir.RawValue, error) {
	if node == nil {
		return nil, nil
	}
	conv := newRawConv()
	return conv.node(nil, node, 0, dropNone)
}

// Bounds on one conversion, a backstop. A YAML node is a graph, not a tree: an
// alias may point at an ancestor, and a chain of aliases each naming the one
// above it expands multiplicatively. treescan's cycle detector refuses both shapes
// long before a node reaches here, at far tighter bounds, so the walk is
// bounded on its own terms rather than by what runs before it.
//
// maxRawDepth is yaml.v3's own parse-time nesting cap, so it binds only on
// input the parser could not have produced by nesting alone: an alias cycle.
const (
	maxRawDepth = 10000
	maxRawNodes = 1 << 20
)

// DroppedExtension is one vendor extension left out during rendering because
// its value could not be serialized as JSON. Pointer locates the extension
// relative to the rendered root; Cause holds the conversion error text for
// ExtensionDroppedDiag.
type DroppedExtension struct {
	Pointer jsontext.Pointer
	Cause   string
}

// dropMode controls whether x-* keys are treated as droppable vendor
// extensions at the current YAML node. The zero value (dropNone) leaves every
// key untouched, as RawFromNode and opaque data payloads require.
type dropMode uint8

const (
	// dropNone disables extension dropping at this node and every descendant.
	dropNone dropMode = iota
	// dropObject marks an extensible OpenAPI or JSON Schema object (or a
	// sequence of them): x-* keys are vendor extensions, and recognized child
	// keywords dispatch to their own dropMode.
	dropObject
	// dropChildren marks a non-extensible mapping whose values are extensible
	// objects (such as properties, patternProperties, or headers): x-* keys at
	// this level are user-defined names and never dropped.
	dropChildren
	// dropExtensibleMap marks an extensible mapping whose non-extension keys
	// map to extensible objects (such as responses, paths, or a Callback).
	dropExtensibleMap
	// dropCallbackMap marks a non-extensible mapping whose values are
	// extensible Callback Objects (Operation.callbacks).
	dropCallbackMap
)

// rawConv renders one YAML node as canonical JSON. It carries the view every
// mapping is read through, the path and dropped records when dropping
// unserializable vendor extensions, and the shared node budget; depth and mode
// are parameters because they are properties of the walk path.
//
// A scalar renders to JSON text directly, never through a Go value: decoding a
// number into `any` rounds it through float64, the bug this file exists to close
// (GitHub #32). Every node appends to its parent's buffer, so a render is
// linear in the node's size.
type rawConv struct {
	view    *yamltree.View
	path    []string
	dropped []DroppedExtension
	nodes   budget.Counter
}

// RenderDroppingExtensions is RawFromNode for an extensible OpenAPI or Schema
// construct kept whole, leaving out each vendor extension on an extensible
// object whose value no JSON holds. It returns each dropped extension's
// relative pointer and conversion cause for ExtensionDroppedDiag.
func RenderDroppingExtensions(node *yaml.Node) (ir.RawValue, []DroppedExtension, error) {
	return renderDroppingExtensions(node, dropObject)
}

// RenderKeywordDroppingExtensions is RenderDroppingExtensions for the value of
// one named schema keyword: extensible sub-objects drop unserializable vendor
// extensions, map-of-schema keywords drop only inside each child schema, and
// data keywords such as default, enum, or dependentRequired drop nothing.
func RenderKeywordDroppingExtensions(keyword string, node *yaml.Node) (ir.RawValue, []DroppedExtension, error) {
	return renderDroppingExtensions(node, childDropMode(keyword, node))
}

// renderDroppingExtensions renders node starting in mode, wrapping any
// conversion error as RawFromNode does.
func renderDroppingExtensions(node *yaml.Node, mode dropMode) (ir.RawValue, []DroppedExtension, error) {
	if node == nil {
		return nil, nil, nil
	}
	conv := newRawConv()
	data, err := conv.node(nil, node, 0, mode)
	if err != nil {
		return nil, nil, fmt.Errorf("render yaml node as json: %w", err)
	}
	return data, conv.dropped, nil
}

// ExtensionDroppedDiag reports the vendor extension at, which no JSON holds,
// left out of what kept it, naming cause when present as the extension reader
// reports one where written.
func ExtensionDroppedDiag(at ir.Provenance, cause string) ir.Diagnostic {
	name := at.Pointer.LastToken()
	at.Pointer = at.Pointer.Parent()
	return ExtensionDroppedDiagAt(at, name, cause)
}

// ExtensionDroppedDiagAt formats the warning for an extension named name on
// owner that could not be serialized, appending cause when non-empty.
func ExtensionDroppedDiagAt(owner ir.Provenance, name, cause string) ir.Diagnostic {
	if cause == "" {
		return diag.Newf(ir.SeverityWarning, diag.DegradedConstruct, owner,
			"extension %q could not be serialized", name)
	}
	return diag.Newf(ir.SeverityWarning, diag.DegradedConstruct, owner,
		"extension %q could not be serialized: %s", name, cause)
}

// newRawConv returns a conversion with the whole of maxRawNodes to spend.
func newRawConv() rawConv {
	return rawConv{nodes: budget.New(budget.AtMost(maxRawNodes)), view: yamltree.New()}
}

// childDropMode returns the dropMode for the value written under key inside an
// extensible OpenAPI or JSON Schema object. Unrecognized keys and data-bearing
// keywords return dropNone so non-extensible payloads never lose x-* keys.
func childDropMode(key string, val *yaml.Node) dropMode {
	switch key {
	case "not", "if", "then", "else", "contains", "propertyNames",
		"unevaluatedProperties", "unevaluatedItems", "items",
		"additionalProperties", "additionalItems", "contentSchema",
		"allOf", "anyOf", "oneOf", "prefixItems",
		"discriminator", "xml", "externalDocs",
		"schema", "itemSchema", "server", "servers", "flows",
		"implicit", "password", "clientCredentials", "authorizationCode",
		"deviceAuthorization", "itemEncoding", "prefixEncoding",
		"requestBody", "components", "info", "contact", "license", "tags",
		"get", "put", "post", "delete", "options", "head", "patch", "trace", "query":
		return dropObject
	case "properties", "patternProperties", "dependentSchemas", "$defs",
		"definitions", "dependencies", "headers", "content", "links",
		"encoding", "variables", "schemas", "requestBodies",
		"securitySchemes", "pathItems", "mediaTypes", "webhooks",
		"additionalOperations":
		return dropChildren
	case "responses", "paths":
		return dropExtensibleMap
	case "callbacks":
		return dropCallbackMap
	case "parameters":
		if deref := yamltree.Deref(val); deref != nil && deref.Kind == yaml.SequenceNode {
			return dropObject
		}
		return dropNone
	case "examples":
		if deref := yamltree.Deref(val); deref != nil && deref.Kind == yaml.MappingNode {
			return dropChildren
		}
		return dropNone
	default:
		return dropNone
	}
}

// node appends any YAML node to output as canonical JSON. On an error what it
// returns is no JSON, and the caller discards it.
func (c *rawConv) node(output jsontext.Value, node *yaml.Node, depth int, mode dropMode) (jsontext.Value, error) {
	if node == nil {
		return nil, errors.New("nil yaml node")
	}
	// A value the load phase read as left out is rendered as the source wrote
	// it (yamltree.MaskAsNull).
	node = yamltree.UnmaskOriginal(node)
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
		return c.node(output, node.Content[0], depth+1, mode)
	case yaml.AliasNode:
		if node.Alias == nil {
			return nil, fmt.Errorf("alias %q resolves to nothing", node.Value)
		}
		return c.node(output, node.Alias, depth+1, mode)
	case yaml.ScalarNode:
		return appendScalar(output, node)
	case yaml.SequenceNode:
		return c.sequence(output, node, depth, mode)
	case yaml.MappingNode:
		return c.mapping(output, node, depth, mode)
	default:
		return nil, fmt.Errorf("unsupported yaml node kind %d", node.Kind)
	}
}

// appendScalar appends a scalar node to output as value.Classify reads it, the
// classification an ir.Value is lowered from too, so a scalar kept verbatim and
// one lowered are never two kinds (GitHub #783), as the JSON kind it reads as
// (value.Scalar.JSONKind).
func appendScalar(output jsontext.Value, node *yaml.Node) (jsontext.Value, error) {
	scalar, err := value.Classify(node)
	if err != nil {
		return nil, err
	}
	switch scalar.JSONKind() {
	case value.ScalarNull:
		return append(output, "null"...), nil
	case value.ScalarBool:
		return strconv.AppendBool(output, scalar.Bool), nil
	case value.ScalarNumber:
		return spliceNumber(output, node.Value, string(scalar.Number))
	default:
		// A string, and the kinds JSON names only as the text they were written as.
		return appendString(output, scalar.Text)
	}
}

// spliceNumber appends number, an already-validated number value.Classify read,
// to output as raw JSON, refusing it if it is not a JSON number. appendScalar is
// the one caller that splices a numeric literal straight into a document rather
// than an ir.Value field, so DecimalLiteral's contract (its text always renders as a
// JSON-valid number) is checked here.
//
// NewDecimalLiteral enforces that contract itself, so the check is unreachable through
// appendScalar and tests call this directly. It stays because dropping it would
// turn a future regression in DecimalLiteral into a document carrying a construct JSON
// cannot name without a report (GitHub #45).
func spliceNumber(output jsontext.Value, source, number string) (jsontext.Value, error) {
	if !jsontext.Value(number).IsValid() {
		return nil, fmt.Errorf("numeric literal %q renders as %q, which is not JSON", source, number)
	}
	return append(output, number...), nil
}

// sequence appends a YAML sequence to output as a JSON array, in source order.
// Elements inherit dropObject only when the sequence itself is in dropObject
// mode (such as allOf, oneOf, anyOf, prefixItems, parameters, or servers).
func (c *rawConv) sequence(output jsontext.Value, node *yaml.Node, depth int, mode dropMode) (jsontext.Value, error) {
	elemMode := dropNone
	if mode == dropObject {
		elemMode = dropObject
	}
	output = append(output, '[')
	for i, child := range node.Content {
		if i > 0 {
			output = append(output, ',')
		}
		var err error
		if elemMode != dropNone {
			c.path = append(c.path, strconv.Itoa(i))
		}
		output, err = c.node(output, child, depth+1, elemMode)
		if elemMode != dropNone {
			c.path = c.path[:len(c.path)-1]
		}
		if err != nil {
			return nil, err
		}
	}
	return append(output, ']'), nil
}

// member renders pair, a mapping's member, onto output: a vendor extension on
// an extensible mapping whose value no JSON holds is left out with its pointer
// and cause recorded, reporting whether it wrote. Extension values always
// render in dropNone mode, and any dropped records are rolled back if an outer
// extension aborts or fails.
func (c *rawConv) member(output jsontext.Value, pair yamltree.Pair, depth int, mode dropMode) (jsontext.Value, bool, error) {
	if mode != dropNone {
		c.path = append(c.path, pair.Key)
		defer func() { c.path = c.path[:len(c.path)-1] }()
	}
	extensible := mode == dropObject || mode == dropExtensibleMap
	if extensible && strings.HasPrefix(pair.Key, "x-") {
		droppedMark := len(c.dropped)
		rendered, err := c.node(nil, pair.Val, depth+1, dropNone)
		if err != nil {
			c.dropped = append(c.dropped[:droppedMark], DroppedExtension{
				Pointer: jsonpointer.Append("", c.path...),
				Cause:   err.Error(),
			})
			return output, false, nil
		}
		if output, err = appendString(output, pair.Key); err != nil {
			c.dropped = c.dropped[:droppedMark]
			return nil, false, fmt.Errorf("mapping key: %w", err)
		}
		return append(append(output, ':'), rendered...), true, nil
	}
	out, err := c.writeMember(output, pair, depth, memberValueMode(mode, pair.Key, pair.Val))
	return out, true, err
}

// memberValueMode returns the dropMode for a non-extension member's value
// inside a mapping in mode.
func memberValueMode(mode dropMode, key string, val *yaml.Node) dropMode {
	switch mode {
	case dropObject:
		return childDropMode(key, val)
	case dropChildren, dropExtensibleMap:
		return dropObject
	case dropCallbackMap:
		return dropExtensibleMap
	default:
		return dropNone
	}
}

// writeMember renders pair, key and value, onto output under valueMode.
func (c *rawConv) writeMember(output jsontext.Value, pair yamltree.Pair, depth int, valueMode dropMode) (jsontext.Value, error) {
	var err error
	if output, err = appendString(output, pair.Key); err != nil {
		return nil, fmt.Errorf("mapping key: %w", err)
	}
	output = append(output, ':')
	return c.node(output, pair.Val, depth+1, valueMode)
}

// mapping appends a YAML mapping to output as a JSON object of the members the
// parser reads, each key once (MappingPairs), in the byte order of their keys,
// as the IR's determinism invariant asks of every map it serializes. Of several
// members that fail to convert, the first by key is reported.
//
// A key written twice is held at the copy the model reads: the mapping's own
// last, and a merge source's first (docs/parser-library.md#duplicate-key), so
// a kept value agrees with the typed IR read beside it. A key written through
// an alias is the key it names (GitHub #1072).
func (c *rawConv) mapping(output jsontext.Value, node *yaml.Node, depth int, mode dropMode) (jsontext.Value, error) {
	pairs := c.view.MappingPairs(node)
	if c.view.Exhausted() {
		return nil, fmt.Errorf("mapping merges through `<<` deeper than %d levels", yamltree.MergeDepthLimit)
	}
	sorted := slices.SortedFunc(slices.Values(pairs), func(a, b yamltree.Pair) int {
		return strings.Compare(a.Key, b.Key)
	})

	output = append(output, '{')
	wrote := false
	for _, pair := range sorted {
		mark := len(output)
		if wrote {
			output = append(output, ',')
		}
		out, written, err := c.member(output, pair, depth, mode)
		if err != nil {
			return nil, err
		}
		if !written {
			output = output[:mark]
			continue
		}
		output, wrote = out, true
	}
	return append(output, '}'), nil
}

// appendString appends text to output as a JSON string with RFC 8785's minimal
// escaping, matching the IR's canonical form. Text that is not valid UTF-8
// fails the conversion rather than reaching the IR as U+FFFD, which a source
// could also have written itself.
func appendString(output jsontext.Value, text string) (jsontext.Value, error) {
	quoted, err := jsontext.AppendQuote(output, text)
	if err != nil {
		return nil, fmt.Errorf("string %q: %w", text, err)
	}
	return quoted, nil
}

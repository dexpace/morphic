// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"io"
	"slices"
	"strings"
)

// maxRenderingDepth is the nesting CanonicalRendering reads, the depth
// RawFromNode renders to: the decoder refuses a value nested past it, as
// jsontext's own limit.
const maxRenderingDepth = maxRawDepth

// fastCanonicalDepth bounds the zero-allocation fast-path scan for compact
// canonical JSON (common RawFromNode outputs) before falling back to the
// iterative decoder.
const fastCanonicalDepth = 4

// errTrailingJSON signals valid JSON followed by extra tokens or bytes.
var errTrailingJSON = errors.New("trailing data after JSON value")

// errMaxRenderingDepth signals JSON nested deeper than maxRenderingDepth.
var errMaxRenderingDepth = errors.New("JSON nesting exceeds maxRenderingDepth")

// CanonicalRendering returns value with each object's members ordered by their
// written key bytes and every other token kept verbatim (so `1` and `1.0` stay
// distinct). Non-JSON input renders as itself behind a NUL byte, matching only
// identical bytes.
//
// This stays iterative rather than calling jsontext.AppendFormat or
// jsontext.Value.Canonicalize: AppendFormat with ReorderRawObjects has
// quadratic CPU and >2.5x allocation growth in nesting depth and orders decoded
// rather than written keys; Canonicalize follows RFC 8785 (JCS), folding `1.0`
// to `1` and ordering keys by UTF-16 code units rather than written bytes.
func CanonicalRendering(value jsontext.Value) string {
	if isCanonicalCompact(value, fastCanonicalDepth) {
		return string(value)
	}
	nodes, err := readRendering(value)
	if err != nil {
		return "\x00" + string(value)
	}
	var out strings.Builder
	out.Grow(len(value))
	writeRendering(&out, value, nodes)
	return out.String()
}

// RenderedAlike reports whether a and b render alike (CanonicalRendering), as
// two written values of one keyword are compared.
func RenderedAlike(a, b jsontext.Value) bool {
	if isCanonicalCompact(a, fastCanonicalDepth) && isCanonicalCompact(b, fastCanonicalDepth) {
		return bytes.Equal(a, b)
	}
	return CanonicalRendering(a) == CanonicalRendering(b)
}

// isCanonicalCompact reports whether raw is a single compact, valid JSON value
// within depth using printable ASCII unescaped strings and strictly byte-sorted
// object keys, so string(raw) is already its exact CanonicalRendering.
func isCanonicalCompact(raw []byte, depth int) bool {
	offset, ok := scanCanonicalValue(raw, 0, depth)
	return ok && offset == len(raw)
}

// scanCanonicalValue scans one compact canonical JSON value starting at offset,
// returning the next byte offset and whether it matched the fast path.
func scanCanonicalValue(raw []byte, offset, depth int) (int, bool) {
	if offset >= len(raw) {
		return 0, false
	}
	switch raw[offset] {
	case '"':
		return scanPlainString(raw, offset)
	case '{':
		if depth == 0 {
			return 0, false
		}
		return scanCanonicalObject(raw, offset, depth-1)
	case '[':
		if depth == 0 {
			return 0, false
		}
		return scanCanonicalArray(raw, offset, depth-1)
	case 't', 'f', 'n':
		return scanCanonicalKeyword(raw, offset)
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return scanCanonicalNumber(raw, offset)
	default:
		return 0, false
	}
}

// scanPlainString matches a JSON string containing only unescaped printable
// ASCII bytes (0x20..0x7e without '"' or '\\'), ensuring decoded and written
// key bytes are identical.
func scanPlainString(raw []byte, offset int) (int, bool) {
	if offset >= len(raw) || raw[offset] != '"' {
		return 0, false
	}
	for i := offset + 1; i < len(raw); i++ {
		byteValue := raw[i]
		if byteValue == '"' {
			return i + 1, true
		}
		if byteValue < 0x20 || byteValue > 0x7e || byteValue == '\\' {
			return 0, false
		}
	}
	return 0, false
}

// scanCanonicalObject matches a compact JSON object whose plain-ASCII keys are
// strictly increasing in written byte order (guaranteeing both canonical order
// and duplicate-key absence).
func scanCanonicalObject(raw []byte, offset, depth int) (int, bool) {
	offset++
	if offset < len(raw) && raw[offset] == '}' {
		return offset + 1, true
	}
	var prevKey []byte
	for {
		keyStart := offset
		var ok bool
		offset, ok = scanPlainString(raw, offset)
		if !ok || offset >= len(raw) || raw[offset] != ':' {
			return 0, false
		}
		key := raw[keyStart:offset]
		if len(prevKey) > 0 && bytes.Compare(prevKey, key) >= 0 {
			return 0, false
		}
		prevKey = key
		offset, ok = scanCanonicalValue(raw, offset+1, depth)
		if !ok || offset >= len(raw) {
			return 0, false
		}
		if raw[offset] == '}' {
			return offset + 1, true
		}
		if raw[offset] != ',' {
			return 0, false
		}
		offset++
	}
}

// scanCanonicalArray matches a compact JSON array of canonical elements.
func scanCanonicalArray(raw []byte, offset, depth int) (int, bool) {
	offset++
	if offset < len(raw) && raw[offset] == ']' {
		return offset + 1, true
	}
	for {
		var ok bool
		offset, ok = scanCanonicalValue(raw, offset, depth)
		if !ok || offset >= len(raw) {
			return 0, false
		}
		if raw[offset] == ']' {
			return offset + 1, true
		}
		if raw[offset] != ',' {
			return 0, false
		}
		offset++
	}
}

// scanCanonicalKeyword matches the JSON literals true, false, and null.
func scanCanonicalKeyword(raw []byte, offset int) (int, bool) {
	for _, literal := range [3]string{"true", "false", "null"} {
		if len(raw)-offset >= len(literal) && string(raw[offset:offset+len(literal)]) == literal {
			return offset + len(literal), true
		}
	}
	return 0, false
}

// scanCanonicalNumber matches an RFC 8259 JSON number starting at offset.
func scanCanonicalNumber(raw []byte, offset int) (int, bool) {
	if raw[offset] == '-' {
		offset++
		if offset >= len(raw) {
			return 0, false
		}
	}
	switch {
	case raw[offset] == '0':
		offset++
	case raw[offset] >= '1' && raw[offset] <= '9':
		offset = scanDigits(raw, offset+1)
	default:
		return 0, false
	}
	if offset < len(raw) && raw[offset] == '.' {
		next := scanDigits(raw, offset+1)
		if next == offset+1 {
			return 0, false
		}
		offset = next
	}
	if offset < len(raw) && (raw[offset] == 'e' || raw[offset] == 'E') {
		offset++
		if offset < len(raw) && (raw[offset] == '+' || raw[offset] == '-') {
			offset++
		}
		next := scanDigits(raw, offset)
		if next == offset {
			return 0, false
		}
		offset = next
	}
	return offset, true
}

// scanDigits advances past consecutive ASCII decimal digits starting at offset.
func scanDigits(raw []byte, offset int) int {
	for offset < len(raw) && raw[offset] >= '0' && raw[offset] <= '9' {
		offset++
	}
	return offset
}

// renderingNode is one value a rendering reads: a scalar's bytes in the
// input, or a container's members, an object's in name order, each member of
// an object with its name's bytes.
type renderingNode struct {
	members []int
	value   [2]int
	name    [2]int
	kind    jsontext.Kind
}

// readRendering reads the one JSON value value starts with into nodes, the
// value first, each container's members after it, refusing values nested past
// maxRenderingDepth or followed by trailing tokens or bytes.
func readRendering(value jsontext.Value) ([]renderingNode, error) {
	decoder := jsontext.NewDecoder(bytes.NewReader(value))
	var nodes []renderingNode
	var open []int
	for {
		if kind := decoder.PeekKind(); kind == '}' || kind == ']' {
			if _, err := decoder.ReadToken(); err != nil {
				return nil, err
			}
			sortMembers(value, nodes, open[len(open)-1])
			open = open[:len(open)-1]
			if len(open) == 0 {
				return nodes, checkTrailingEOF(decoder)
			}
			continue
		}
		node, err := readRenderingNode(decoder, nodes, open)
		if err != nil {
			return nil, err
		}
		at := len(nodes)
		if len(open) > 0 {
			parent := open[len(open)-1]
			nodes[parent].members = append(nodes[parent].members, at)
		}
		nodes = append(nodes, node)
		if node.kind == '{' || node.kind == '[' {
			open = append(open, at)
			continue
		}
		if len(open) == 0 {
			return nodes, checkTrailingEOF(decoder)
		}
	}
}

// checkTrailingEOF verifies no tokens or non-whitespace bytes follow the first
// JSON value read from decoder.
func checkTrailingEOF(decoder *jsontext.Decoder) error {
	_, err := decoder.ReadToken()
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return err
	}
	return errTrailingJSON
}

// readRenderingNode reads the value decoder reads next, the member of the
// innermost container open names, with its name where that is an object: a
// container's opening token, or a scalar's bytes.
func readRenderingNode(decoder *jsontext.Decoder, nodes []renderingNode, open []int) (renderingNode, error) {
	var node renderingNode
	if len(open) > 0 && nodes[open[len(open)-1]].kind == '{' {
		name, err := decoder.ReadValue()
		if err != nil {
			return renderingNode{}, err
		}
		node.name = spanOf(decoder, name)
	}
	node.kind = decoder.PeekKind()
	if node.kind == '{' || node.kind == '[' {
		if len(open) >= maxRenderingDepth {
			return renderingNode{}, errMaxRenderingDepth
		}
		_, err := decoder.ReadToken()
		return node, err
	}
	raw, err := decoder.ReadValue()
	node.value = spanOf(decoder, raw)
	return node, err
}

// spanOf is the place in its input of raw, the bytes decoder read last.
func spanOf(decoder *jsontext.Decoder, raw jsontext.Value) [2]int {
	end := int(decoder.InputOffset())
	return [2]int{end - len(raw), end}
}

// sortMembers puts the members of the node at index at in name order where
// it is an object.
func sortMembers(value jsontext.Value, nodes []renderingNode, at int) {
	if nodes[at].kind != '{' {
		return
	}
	slices.SortStableFunc(nodes[at].members, func(a, b int) int {
		return bytes.Compare(value[nodes[a].name[0]:nodes[a].name[1]], value[nodes[b].name[0]:nodes[b].name[1]])
	})
}

// writeRendering writes nodes, read from value, to out: each container's
// members in their order, an object member's name before it.
func writeRendering(out *strings.Builder, value jsontext.Value, nodes []renderingNode) {
	type frame struct{ node, next int }
	var stack []frame
	enter := func(at int) {
		node := nodes[at]
		if node.name[1] > 0 {
			out.Write(value[node.name[0]:node.name[1]])
			out.WriteByte(':')
		}
		if node.kind != '{' && node.kind != '[' {
			out.Write(value[node.value[0]:node.value[1]])
			return
		}
		out.WriteByte(byte(node.kind))
		stack = append(stack, frame{node: at})
	}
	enter(0)
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		members := nodes[top.node].members
		if top.next == len(members) {
			out.WriteByte(byte(nodes[top.node].kind) + 2)
			stack = stack[:len(stack)-1]
			continue
		}
		if top.next > 0 {
			out.WriteByte(',')
		}
		top.next++
		enter(members[top.next-1])
	}
}

// wholeMembers returns the member names of whole, a JSON object, as written,
// and its members by name, each as written; none where whole is no object.
func wholeMembers(whole jsontext.Value) ([]string, map[string]jsontext.Value) {
	members := map[string]jsontext.Value{}
	if len(whole) == 0 {
		return nil, members
	}
	decoder := jsontext.NewDecoder(bytes.NewReader(whole))
	if token, err := decoder.ReadToken(); err != nil || token.Kind() != '{' {
		return nil, members
	}
	var names []string
	for decoder.PeekKind() == '"' {
		token, err := decoder.ReadToken()
		if err != nil {
			return names, members
		}
		name := token.String()
		names = append(names, name)
		value, err := decoder.ReadValue()
		if err != nil {
			return names, members
		}
		members[name] = value.Clone()
	}
	return names, members
}

// orderedBy returns keywords in the order written names them, those it names
// none of last, as given.
func orderedBy(keywords, written []string) []string {
	out := slices.Clone(keywords)
	if len(out) < 2 || len(written) == 0 {
		return out
	}
	positions := make(map[string]int, len(written))
	for i, name := range slices.Backward(written) {
		positions[name] = i
	}
	rankOf := func(keyword string) int {
		if index, ok := positions[keyword]; ok {
			return index
		}
		return len(written)
	}
	slices.SortStableFunc(out, func(a, b string) int {
		return rankOf(a) - rankOf(b)
	})
	return out
}

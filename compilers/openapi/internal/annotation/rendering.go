// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"bytes"
	"encoding/json/jsontext"
	"slices"
	"strings"
)

// maxRenderingDepth bounds the nesting CanonicalRendering reads, the depth
// RawFromNode renders to.
const maxRenderingDepth = maxRawDepth

// CanonicalRendering is value as two writings of one keyword are compared:
// its JSON with each object's members in name order, every other token as
// written, so `1` and `1.0` stay two values and an array keeps its order. A
// value that is no JSON renders as itself, alike only to the same bytes. It
// reads value once and writes each byte of it once.
func CanonicalRendering(value jsontext.Value) string {
	nodes, err := readRendering(value)
	if err != nil {
		return "\x00" + string(value)
	}
	var out strings.Builder
	out.Grow(len(value))
	writeRendering(&out, value, nodes)
	return out.String()
}

// RenderedAlike reports whether a and b render alike (CanonicalRendering):
// the one comparer of two writings of a keyword.
func RenderedAlike(a, b jsontext.Value) bool {
	return CanonicalRendering(a) == CanonicalRendering(b)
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
// value first, each container's members after it, and refuses one nested past
// maxRenderingDepth.
func readRendering(value jsontext.Value) ([]renderingNode, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(value))
	var nodes []renderingNode
	var open []int
	for {
		if kind := dec.PeekKind(); kind == '}' || kind == ']' {
			if _, err := dec.ReadToken(); err != nil {
				return nil, err
			}
			sortMembers(value, nodes, open[len(open)-1])
			open = open[:len(open)-1]
			if len(open) == 0 {
				return nodes, nil
			}
			continue
		}
		node, err := readRenderingNode(dec, nodes, open)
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
			return nodes, nil
		}
	}
}

// readRenderingNode reads the value dec reads next, the member of the
// innermost container open names, with its name where that is an object: a
// container's opening token, or a scalar's bytes.
func readRenderingNode(dec *jsontext.Decoder, nodes []renderingNode, open []int) (renderingNode, error) {
	if len(open) > maxRenderingDepth {
		return renderingNode{}, errRenderingTooDeep
	}
	var node renderingNode
	if len(open) > 0 && nodes[open[len(open)-1]].kind == '{' {
		name, err := dec.ReadValue()
		if err != nil {
			return renderingNode{}, err
		}
		node.name = spanOf(dec, name)
	}
	node.kind = dec.PeekKind()
	if node.kind == '{' || node.kind == '[' {
		_, err := dec.ReadToken()
		return node, err
	}
	raw, err := dec.ReadValue()
	node.value = spanOf(dec, raw)
	return node, err
}

// spanOf is the place in its input of raw, the bytes dec read last.
func spanOf(dec *jsontext.Decoder, raw jsontext.Value) [2]int {
	end := int(dec.InputOffset())
	return [2]int{end - len(raw), end}
}

// sortMembers puts the members of the node at index at in name order where
// it is an object, the order of two written alike kept.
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

// errRenderingTooDeep refuses a value nested past maxRenderingDepth.
var errRenderingTooDeep = renderingError("value nests past the rendering depth")

// renderingError is an error a rendering refuses a value with.
type renderingError string

// Error returns the refusal's text.
func (e renderingError) Error() string { return string(e) }

// wholeMembers returns the members of whole, a JSON object, by name, each as
// written; empty where whole is no object.
func wholeMembers(whole jsontext.Value) map[string]jsontext.Value {
	out := map[string]jsontext.Value{}
	if len(whole) == 0 {
		return out
	}
	dec := jsontext.NewDecoder(bytes.NewReader(whole))
	if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '{' {
		return out
	}
	for dec.PeekKind() == '"' {
		token, err := dec.ReadToken()
		if err != nil {
			return out
		}
		name := token.String()
		value, err := dec.ReadValue()
		if err != nil {
			return out
		}
		out[name] = value.Clone()
	}
	return out
}

// orderedBy returns keywords in the order whole, a JSON object, writes them,
// those it writes none of last, as given.
func orderedBy(keywords []string, whole jsontext.Value) []string {
	written := memberNames(whole)
	out := slices.Clone(keywords)
	slices.SortStableFunc(out, func(a, b string) int {
		return rank(written, a) - rank(written, b)
	})
	return out
}

// rank is keyword's index in names, past every one where it is none of them.
func rank(names []string, keyword string) int {
	if i := slices.Index(names, keyword); i >= 0 {
		return i
	}
	return len(names)
}

// memberNames returns the member names of whole, a JSON object, as written.
func memberNames(whole jsontext.Value) []string {
	if len(whole) == 0 {
		return nil
	}
	dec := jsontext.NewDecoder(bytes.NewReader(whole))
	if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '{' {
		return nil
	}
	var names []string
	for dec.PeekKind() == '"' {
		token, err := dec.ReadToken()
		if err != nil {
			return names
		}
		names = append(names, token.String())
		if dec.SkipValue() != nil {
			return names
		}
	}
	return names
}

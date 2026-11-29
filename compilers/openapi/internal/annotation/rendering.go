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
// value that is no JSON renders as itself, alike only to the same bytes.
func CanonicalRendering(value jsontext.Value) string {
	dec := jsontext.NewDecoder(bytes.NewReader(value))
	var out strings.Builder
	if err := canonicalValue(dec, &out, 0); err != nil {
		return "\x00" + string(value)
	}
	return out.String()
}

// RenderedAlike reports whether a and b render alike (CanonicalRendering):
// the one comparer of two writings of a keyword.
func RenderedAlike(a, b jsontext.Value) bool {
	return CanonicalRendering(a) == CanonicalRendering(b)
}

// canonicalValue writes the value dec reads next to out, depth deep.
func canonicalValue(dec *jsontext.Decoder, out *strings.Builder, depth int) error {
	if depth > maxRenderingDepth {
		return errRenderingTooDeep
	}
	switch dec.PeekKind() {
	case '{':
		return canonicalObject(dec, out, depth)
	case '[':
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		out.WriteByte('[')
		for n := 0; dec.PeekKind() != ']'; n++ {
			if n > 0 {
				out.WriteByte(',')
			}
			if err := canonicalValue(dec, out, depth+1); err != nil {
				return err
			}
		}
		_, err := dec.ReadToken()
		out.WriteByte(']')
		return err
	default:
		raw, err := dec.ReadValue()
		out.Write(raw)
		return err
	}
}

// canonicalObject writes the object dec reads next to out, its members in
// name order.
func canonicalObject(dec *jsontext.Decoder, out *strings.Builder, depth int) error {
	if _, err := dec.ReadToken(); err != nil {
		return err
	}
	type member struct{ name, value string }
	var members []member
	for dec.PeekKind() != '}' {
		name, err := dec.ReadValue()
		if err != nil {
			return err
		}
		var rendered strings.Builder
		if err := canonicalValue(dec, &rendered, depth+1); err != nil {
			return err
		}
		members = append(members, member{name: string(name), value: rendered.String()})
	}
	if _, err := dec.ReadToken(); err != nil {
		return err
	}
	slices.SortStableFunc(members, func(a, b member) int { return strings.Compare(a.name, b.name) })
	out.WriteByte('{')
	for n, m := range members {
		if n > 0 {
			out.WriteByte(',')
		}
		out.WriteString(m.name)
		out.WriteByte(':')
		out.WriteString(m.value)
	}
	out.WriteByte('}')
	return nil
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

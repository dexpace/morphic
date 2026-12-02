// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapitest

import (
	"maps"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"
)

// Row is one schema written in several spellings, each a component's text.
type Row struct {
	Name      string
	Spellings map[string]string
}

// writing is what a placement writes: the keywords of a body, and parts,
// each a group of keywords a placement may keep together or put apart.
type writing struct {
	body  string
	parts []string
	// hasBody says a body stands in every placement, an empty one among them.
	hasBody bool
	// reverse writes every list of parts and of entries in the other order,
	// the body's entry last.
	reverse bool
}

// placement is one way to write a writing: where its body and its parts
// stand relative to an allOf. A placement is added here and every family
// built on Spellings reads it.
type placement struct {
	name string
	// needsBody and needsPair say the placement writes nothing new without a
	// body, or without two parts to put apart.
	needsBody, needsPair bool
	// partOnEntry says the parts stand on an entry of an allOf, not in the
	// mapping that holds the allOf.
	partOnEntry bool
	// at is where the parts written together stand in a schema with a body,
	// as a pointer from the schema, empty where beside the body or apart.
	at    string
	write func(w writing) string
}

// placements are the spellings in the order each name is claimed: where
// several write one schema, the first of them names it. Families that spell
// something else keep their own, for that reason: a principal beside a group
// (inline_principal_position_test.go), the body kinds of a typed value set
// (union_typed_value_set_test.go), the key a discriminator's mapping is kept
// under (variant_dead_route_test.go), and an entry held to its own pointer
// (ref_conjunction_entry_test.go, entry_value_set_position_test.go,
// union_alone_entry_test.go).
var placements = []placement{
	{name: "Flat", write: func(w writing) string { return mapping(w.body, w.unit()) }},
	{name: "Entry", partOnEntry: true, at: "/allOf/1", write: func(w writing) string { return w.allOf(w.bodyThen(braced(w.unit()))...) }},
	{name: "UnionEntry", partOnEntry: true, at: "/allOf/0", write: func(w writing) string { return mapping(w.body, "allOf: ["+braced(w.unit())+"]") }},
	{name: "OneEntry", partOnEntry: true, at: "/allOf/0", write: func(w writing) string { return w.allOf(mapping(w.body, w.unit())) }},
	{name: "Beside", needsBody: true, write: func(w writing) string { return mapping("allOf: ["+braced(w.body)+"]", w.unit()) }},
	{name: "EntryRev", needsBody: true, partOnEntry: true, at: "/allOf/0", write: func(w writing) string { return w.allOf(braced(w.unit()), braced(w.body)) }},
	{name: "Deep", partOnEntry: true, at: "/allOf/1/allOf/0", write: func(w writing) string { return w.allOf(w.bodyThen("{allOf: [" + braced(w.unit()) + "]}")...) }},
	{name: "OneEntryUnionEntry", partOnEntry: true, at: "/allOf/0/allOf/0", write: func(w writing) string {
		return w.allOf(mapping(w.body, "allOf: ["+braced(w.unit())+"]"))
	}},
	{name: "Split", needsPair: true, partOnEntry: true, write: func(w writing) string { return w.allOf(w.bodyThen(w.entries()...)...) }},
	{name: "SplitRev", needsPair: true, partOnEntry: true, write: func(w writing) string {
		r := w.reversed()
		return r.allOf(w.bodyThen(r.entries()...)...)
	}},
	{name: "SplitRevBefore", needsPair: true, partOnEntry: true, write: func(w writing) string {
		return w.allOf(append(w.reversed().entries(), w.bodyThen()...)...)
	}},
	{name: "DeepTwice", partOnEntry: true, at: "/allOf/1/allOf/0/allOf/0", write: func(w writing) string {
		return w.allOf(w.bodyThen("{allOf: [{allOf: [" + braced(w.unit()) + "]}]}")...)
	}},
	{name: "SplitDeep", needsPair: true, partOnEntry: true, write: func(w writing) string {
		return w.allOf(w.bodyThen(w.allOf(w.entries()...))...)
	}},
	{name: "EntryPartsRev", needsPair: true, partOnEntry: true, write: func(w writing) string {
		return w.allOf(w.bodyThen(braced(w.reversed().unit()))...)
	}},
	{name: "FlatPartsRev", needsPair: true, write: func(w writing) string { return mapping(w.body, w.reversed().unit()) }},
	{name: "Mixed", needsPair: true, write: func(w writing) string { return w.besideOne(w.parts[0], w.parts[1:]) }},
	{name: "MixedRev", needsPair: true, write: func(w writing) string {
		return w.besideOne(w.parts[len(w.parts)-1], w.parts[:len(w.parts)-1])
	}},
}

// Spellings writes body and parts in every placement, by name: flat, on
// entries of an allOf in either order, beside an allOf holding the other, one
// allOf deeper, and, where there are two parts or more, each part apart. body
// is the keywords of one schema, none for parts alone and "{}" for a body
// that says nothing; one written in braces is taken as written. A text a placement shares with an earlier one is
// written under the first name alone.
func Spellings(body string, parts ...string) map[string]string {
	return dedupe(body, parts, false)
}

// Reversed is Spellings with every list of parts and of entries in the other
// order, the body's entry last, which a family reads in both orders to hold
// that the order of what is written decides nothing.
func Reversed(body string, parts ...string) map[string]string {
	return dedupe(body, parts, true)
}

// dedupe writes body and parts in each placement, a text once.
func dedupe(body string, parts []string, reverse bool) map[string]string {
	out := map[string]string{}
	seen := map[string]bool{}
	for _, p := range placements {
		text, ok := p.written(body, parts, reverse)
		if !ok || seen[text] {
			continue
		}
		seen[text] = true
		out[p.name] = text
	}
	return out
}

// Placements is Spellings with a text two placements share written under
// each of their names, so what one writes with parts and what it writes with
// none can be held side by side by name.
func Placements(body string, parts ...string) map[string]string {
	out := map[string]string{}
	for _, p := range placements {
		if text, ok := p.written(body, parts, false); ok {
			out[p.name] = text
		}
	}
	return out
}

// written is the placement's text for body and parts, and false where it
// writes nothing new for them.
func (p placement) written(body string, parts []string, reverse bool) (string, bool) {
	w := writing{body: unbraced(body), parts: slices.Clone(parts), hasBody: body != "", reverse: reverse}
	if (p.needsBody && !w.hasBody) || (p.needsPair && len(w.parts) < 2) {
		return "", false
	}
	return p.write(w), true
}

// PartsOnEntry reports whether the placement named writes the parts on an
// entry of an allOf rather than beside it, so where a keyword is kept or
// reported is on that entry. Mixed and MixedRev write one part each way, and
// a name no placement has is none.
func PartsOnEntry(name string) bool {
	at := slices.IndexFunc(placements, func(p placement) bool { return p.name == name })
	return at >= 0 && placements[at].partOnEntry
}

// PartsAt is where the parts of the placement named stand, written together,
// as a pointer from the schema, in a schema with a body or without one: empty
// where they stand in the schema itself, and for a placement that puts them
// apart or that no placement has.
func PartsAt(name string, hasBody bool) string {
	at := slices.IndexFunc(placements, func(p placement) bool { return p.name == name })
	if at < 0 {
		return ""
	}
	pointer := placements[at].at
	if !hasBody {
		return strings.Replace(pointer, "/allOf/1", "/allOf/0", 1)
	}
	return pointer
}

// Except is spellings without the placements named, which the family calling
// it does not hold to the first, and for the reason it states: a placement
// is excused where it is, so the next placement added reaches the family
// unless the family says otherwise, and the reason can be read there.
func Except(spellings map[string]string, reason string, names ...string) map[string]string {
	if reason == "" {
		panic("openapitest: a placement excused for no reason")
	}
	out := maps.Clone(spellings)
	for _, name := range names {
		delete(out, name)
	}
	return out
}

// Rows writes each named case, a body and its union keywords, in every
// spelling Spellings gives. A union written as a oneOf then an anyOf is two
// parts, which Spellings puts apart.
func Rows(cases map[string][2]string) []Row {
	rows := make([]Row, 0, len(cases))
	for name, written := range cases {
		rows = append(rows, Row{Name: name, Spellings: Spellings(written[0], SplitKeywords(written[1])...)})
	}
	slices.SortFunc(rows, func(a, b Row) int { return strings.Compare(a.Name, b.Name) })
	return rows
}

// ExceptRows is rows with each row's spellings less those named, as Except
// leaves them.
func ExceptRows(rows []Row, reason string, names ...string) []Row {
	out := make([]Row, 0, len(rows))
	for _, row := range rows {
		out = append(out, Row{Name: row.Name, Spellings: Except(row.Spellings, reason, names...)})
	}
	return out
}

// SplitKeywords splits union, the text of the keywords oneOf and anyOf written
// "oneOf: [...], anyOf: [...]", at the second keyword, and returns union alone
// where it does not write both in that order.
func SplitKeywords(union string) []string {
	at := strings.Index(union, "], anyOf: ")
	if !strings.HasPrefix(union, "oneOf: ") || at < 0 {
		return []string{union}
	}
	return []string{union[:at+1], union[at+3:]}
}

// WritesBesideRef reports whether spelling, a schema's text, writes a $ref
// beside another keyword in one mapping, which a 3.0 document reads as a later
// version's construct.
func WritesBesideRef(spelling string) bool {
	var root yaml.Node
	if yaml.Unmarshal([]byte(spelling), &root) != nil {
		return false
	}
	pending := []*yaml.Node{&root}
	for len(pending) > 0 {
		node := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		pending = append(pending, node.Content...)
		if node.Kind != yaml.MappingNode || len(node.Content) < 4 {
			continue
		}
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == "$ref" {
				return true
			}
		}
	}
	return false
}

// unit is every part, written together.
func (w writing) unit() string {
	if w.reverse {
		return strings.Join(w.reversed().parts, ", ")
	}
	return strings.Join(w.parts, ", ")
}

// reversed is the writing with its parts in the other order.
func (w writing) reversed() writing {
	parts := slices.Clone(w.parts)
	slices.Reverse(parts)
	return writing{body: w.body, parts: parts, hasBody: w.hasBody, reverse: w.reverse}
}

// entries is each part on an entry of its own.
func (w writing) entries() []string {
	out := make([]string, 0, len(w.parts))
	for _, part := range w.parts {
		out = append(out, braced(part))
	}
	return out
}

// bodyThen is the body's entry, if there is a body, then entries.
func (w writing) bodyThen(entries ...string) []string {
	if !w.hasBody {
		return entries
	}
	return append([]string{braced(w.body)}, entries...)
}

// allOf is an allOf of entries, alone in its mapping.
func (w writing) allOf(entries ...string) string {
	return "{" + w.allOfKeyword(entries...) + "}"
}

// allOfKeyword is the allOf keyword of entries, in reverse where w is.
func (w writing) allOfKeyword(entries ...string) string {
	if w.reverse {
		entries = slices.Clone(entries)
		slices.Reverse(entries)
	}
	return "allOf: [" + strings.Join(entries, ", ") + "]"
}

// besideOne writes first beside an allOf of the body and each of rest on an
// entry.
func (w writing) besideOne(first string, rest []string) string {
	moved := writing{body: w.body, parts: rest, hasBody: w.hasBody, reverse: w.reverse}
	return mapping(moved.allOfKeyword(moved.bodyThen(moved.entries()...)...), first)
}

// mapping is the keywords given, none of them empty, in one mapping.
func mapping(keywords ...string) string {
	return "{" + strings.Join(slices.DeleteFunc(slices.Clone(keywords), func(k string) bool { return k == "" }), ", ") + "}"
}

// braced is keywords as the mapping of one schema.
func braced(keywords string) string { return "{" + keywords + "}" }

// unbraced is keywords without the braces of the mapping holding them.
func unbraced(keywords string) string {
	if inner, ok := strings.CutPrefix(keywords, "{"); ok {
		return strings.TrimSuffix(inner, "}")
	}
	return keywords
}

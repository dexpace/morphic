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
// GitHub #2427 tracks expressing these e2e spelling rows as case-harness data
// under internal/harness/openapicases.
type Row struct {
	Spellings map[string]string
	Name      string
}

// writing is what a placement writes: the keywords of the rest, and parts,
// each a group of keywords a placement may keep together or put apart.
type writing struct {
	rest  string
	parts []string
	// hasRest says a rest is written in every placement, an empty one among
	// them.
	hasRest bool
	// reverse writes every list of parts and of entries in the other order,
	// the rest's entry last.
	reverse bool
}

// placement is one way to write a writing: where its rest and its parts
// sit relative to an allOf. A placement is added here and every family
// built on Spellings reads it.
type placement struct {
	write func(spec writing) string
	name  string
	// at is where the parts written together sit in a schema with a rest,
	// as a pointer from the schema, empty where beside the rest or apart.
	at string
	// needsRest and needsPair say the placement writes nothing new without a
	// rest, or without two parts to put apart.
	needsRest, needsPair bool
	// partOnEntry says the parts sit on an entry of an allOf, not in the
	// mapping that holds the allOf.
	partOnEntry bool
}

// placements are the spellings in the order each name is claimed: where
// several write one schema, the first of them names it. Families that spell
// something else keep their own, for that reason: a principal beside a group
// (inline_principal_position_test.go), the rest kinds of a typed value set
// (union_typed_value_set_test.go), the key a discriminator's mapping is kept
// under (variant_dead_route_test.go), and an entry held to its own pointer
// (ref_conjunction_entry_test.go, entry_value_set_position_test.go,
// union_alone_entry_test.go).
var placements = []placement{
	{name: "Flat", write: func(spec writing) string { return mapping(spec.rest, spec.unit()) }},
	{name: "Entry", partOnEntry: true, at: "/allOf/1", write: func(spec writing) string { return spec.allOf(spec.restThen(braced(spec.unit()))...) }},
	{name: "UnionEntry", partOnEntry: true, at: "/allOf/0", write: func(spec writing) string { return mapping(spec.rest, "allOf: ["+braced(spec.unit())+"]") }},
	{name: "OneEntry", partOnEntry: true, at: "/allOf/0", write: func(spec writing) string { return spec.allOf(mapping(spec.rest, spec.unit())) }},
	{name: "Beside", needsRest: true, write: func(spec writing) string { return mapping("allOf: ["+braced(spec.rest)+"]", spec.unit()) }},
	{name: "EntryRev", needsRest: true, partOnEntry: true, at: "/allOf/0", write: func(spec writing) string { return spec.allOf(braced(spec.unit()), braced(spec.rest)) }},
	{name: "Deep", partOnEntry: true, at: "/allOf/1/allOf/0", write: func(spec writing) string {
		return spec.allOf(spec.restThen("{allOf: [" + braced(spec.unit()) + "]}")...)
	}},
	{name: "OneEntryUnionEntry", partOnEntry: true, at: "/allOf/0/allOf/0", write: func(spec writing) string {
		return spec.allOf(mapping(spec.rest, "allOf: ["+braced(spec.unit())+"]"))
	}},
	{name: "Split", needsPair: true, partOnEntry: true, write: func(spec writing) string { return spec.allOf(spec.restThen(spec.entries()...)...) }},
	{name: "SplitRev", needsPair: true, partOnEntry: true, write: func(spec writing) string {
		reversed := spec.reversed()
		return reversed.allOf(spec.restThen(reversed.entries()...)...)
	}},
	{name: "SplitRevBefore", needsPair: true, partOnEntry: true, write: func(spec writing) string {
		return spec.allOf(append(spec.reversed().entries(), spec.restThen()...)...)
	}},
	{name: "DeepTwice", partOnEntry: true, at: "/allOf/1/allOf/0/allOf/0", write: func(spec writing) string {
		return spec.allOf(spec.restThen("{allOf: [{allOf: [" + braced(spec.unit()) + "]}]}")...)
	}},
	{name: "SplitDeep", needsPair: true, partOnEntry: true, write: func(spec writing) string {
		return spec.allOf(spec.restThen(spec.allOf(spec.entries()...))...)
	}},
	{name: "EntryPartsRev", needsPair: true, partOnEntry: true, write: func(spec writing) string {
		return spec.allOf(spec.restThen(braced(spec.reversed().unit()))...)
	}},
	{name: "FlatPartsRev", needsPair: true, write: func(spec writing) string { return mapping(spec.rest, spec.reversed().unit()) }},
	{name: "Mixed", needsPair: true, write: func(spec writing) string { return spec.besideOne(spec.parts[0], spec.parts[1:]) }},
	{name: "MixedRev", needsPair: true, write: func(spec writing) string {
		return spec.besideOne(spec.parts[len(spec.parts)-1], spec.parts[:len(spec.parts)-1])
	}},
}

// Spellings writes rest and parts in every placement, by name: flat, on entries
// of an allOf in either order, beside an allOf holding the other, one allOf
// deeper, and, where there are two parts or more, each part apart. rest is the
// keywords of one schema, none for parts alone and "{}" for a rest that says
// nothing; one written in braces is taken as written. A text a placement shares
// with an earlier one is written under the first name alone.
func Spellings(rest string, parts ...string) map[string]string {
	return dedupe(rest, parts, false)
}

// Reversed is Spellings with every list of parts and of entries in the other
// order, the rest's entry last, which a family reads in both orders to hold
// that the order of what is written decides nothing.
func Reversed(rest string, parts ...string) map[string]string {
	return dedupe(rest, parts, true)
}

// dedupe writes rest and parts in each placement, a text once.
func dedupe(rest string, parts []string, reverse bool) map[string]string {
	out := map[string]string{}
	seen := map[string]bool{}
	for _, entry := range placements {
		text, ok := entry.written(rest, parts, reverse)
		if !ok || seen[text] {
			continue
		}
		seen[text] = true
		out[entry.name] = text
	}
	return out
}

// Placements is Spellings with a text two placements share written under
// each of their names, so what one writes with parts and what it writes with
// none can be held side by side by name.
func Placements(rest string, parts ...string) map[string]string {
	out := map[string]string{}
	for _, entry := range placements {
		if text, ok := entry.written(rest, parts, false); ok {
			out[entry.name] = text
		}
	}
	return out
}

// written is the placement's text for rest and parts, and false where it
// writes nothing new for them.
func (p placement) written(rest string, parts []string, reverse bool) (string, bool) {
	spec := writing{rest: unbraced(rest), parts: slices.Clone(parts), hasRest: rest != "", reverse: reverse}
	if (p.needsRest && !spec.hasRest) || (p.needsPair && len(spec.parts) < 2) {
		return "", false
	}
	return p.write(spec), true
}

// PartsOnEntry reports whether the placement named writes the parts on an
// entry of an allOf rather than beside it, so where a keyword is kept or
// reported is on that entry. Mixed and MixedRev write one part each way, and
// a name no placement has is none.
func PartsOnEntry(name string) bool {
	at := slices.IndexFunc(placements, func(entry placement) bool { return entry.name == name })
	return at >= 0 && placements[at].partOnEntry
}

// PartsAt is where the parts of the placement named sit, written together,
// as a pointer from the schema, in a schema with a rest or without one: empty
// where they sit in the schema itself, and for a placement that puts them
// apart or that no placement has.
func PartsAt(name string, hasRest bool) string {
	at := slices.IndexFunc(placements, func(entry placement) bool { return entry.name == name })
	if at < 0 {
		return ""
	}
	pointer := placements[at].at
	if !hasRest {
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

// Rows writes each named case, a rest and its union keywords, in every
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
	return writing{rest: w.rest, parts: parts, hasRest: w.hasRest, reverse: w.reverse}
}

// entries is each part on an entry of its own.
func (w writing) entries() []string {
	out := make([]string, 0, len(w.parts))
	for _, part := range w.parts {
		out = append(out, braced(part))
	}
	return out
}

// restThen is the rest's entry, if there is a rest, then entries.
func (w writing) restThen(entries ...string) []string {
	if !w.hasRest {
		return entries
	}
	return append([]string{braced(w.rest)}, entries...)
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

// besideOne writes first beside an allOf of the rest and each of parts on an
// entry.
func (w writing) besideOne(first string, parts []string) string {
	moved := writing{rest: w.rest, parts: parts, hasRest: w.hasRest, reverse: w.reverse}
	return mapping(moved.allOfKeyword(moved.restThen(moved.entries()...)...), first)
}

// mapping is the keywords given, none of them empty, in one mapping.
func mapping(keywords ...string) string {
	return "{" + strings.Join(slices.DeleteFunc(slices.Clone(keywords), func(keyword string) bool { return keyword == "" }), ", ") + "}"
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

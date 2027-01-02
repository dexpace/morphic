// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapicases

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/dexpace/morphic/internal/harness"
	"github.com/dexpace/morphic/ir"
)

// The spellings of a use of a named target T saying K, every keyword the case
// writes beside the use, moved as one unit; then those writing K beside the
// target's typed baseSchema B, split across allOf entries, and those writing a
// case's construct and second split across the outer schema and an entry.
const (
	// beside writes {$ref: T, K}.
	beside = "beside"
	// wrap writes {allOf: [{$ref: T}], K}, the spelling the others equal.
	wrap = "wrap"
	// entry writes {allOf: [{$ref: T}, {K}]}.
	entry = "entry"
	// entryFirst writes {allOf: [{K}, {$ref: T}]}.
	entryFirst = "entryFirst"
	// nested writes {allOf: [{allOf: [{$ref: T}, {K}]}]}.
	nested = "nested"
	// besideEntry writes {allOf: [{$ref: T, K}]}, beside as an allOf's entry.
	besideEntry = "besideEntry"

	// keywordOnEntry writes {B, allOf: [{K}]}.
	keywordOnEntry = "keywordOnEntry"
	// bothOnEntries writes {allOf: [{B}, {K}]}.
	bothOnEntries = "bothOnEntries"
	// kindOnEntry writes {K, allOf: [{B}]}, a member of B grouped with K
	// staying beside it.
	kindOnEntry = "kindOnEntry"

	// secondOnEntry writes {allOf: [{$ref: T}, {second}], construct}, at full
	// alone, as the other split-constructs spellings are.
	secondOnEntry = "secondOnEntry"
	// constructOnEntry writes {allOf: [{$ref: T}, {construct}], second}.
	constructOnEntry = "constructOnEntry"
	// inlineSecondOnEntry writes {B, construct, allOf: [{second}]}.
	inlineSecondOnEntry = "inlineSecondOnEntry"
	// inlineConstructOnEntry writes {B, second, allOf: [{construct}]}.
	inlineConstructOnEntry = "inlineConstructOnEntry"
)

// useSpellings returns the spellings writing a single-unit use of a named
// target, which the suite's group cases use.
func useSpellings() []string {
	return []string{beside, wrap, entry, entryFirst, nested, besideEntry}
}

// spellingKind is what a spelling writes at the position. Its zero value,
// useKind, is the default for spellings that reference a named target.
type spellingKind uint8

// The kinds of spelling.
const (
	// useKind is the zero default, writing a use of the named target.
	useKind spellingKind = iota
	// inlineBaseKind writes the target's baseSchema directly.
	inlineBaseKind
	// inlineAllOfSplitKind splits a typed target baseSchema across allOf entries.
	inlineAllOfSplitKind
	// inlineSplitConstructsKind writes a typed target baseSchema with a case's
	// construct and second construct split across the outer schema and an
	// entry.
	inlineSplitConstructsKind
	// splitConstructsKind writes a use of the target with those two split
	// across the outer schema and an entry.
	splitConstructsKind
)

// spellingFacts is everything the product knows of one spelling, in one place:
// what it writes, the spelling it must equal and the rule making the two one,
// and where the case leaving a construct out is written.
type spellingFacts struct {
	// partner and rule are the spelling this one must equal and the rule that
	// makes the two one; empty for wrap and inline, the two the others equal.
	partner, rule string
	// absent is the spelling the case leaving the construct out is written
	// in, where it is the same for every case; empty where it is not.
	absent string
	kind   spellingKind
	// writesWrapEmpty says that, given no keyword, the spelling writes wrap's
	// document: the spellings writing the keywords in an entry of their own or
	// beside the reference's entry.
	writesWrapEmpty bool
}

// spellingTable holds the facts of every spelling. A spelling added is added
// here, and nowhere else says what it is.
var spellingTable = map[string]spellingFacts{
	beside:      {kind: useKind, partner: wrap, rule: "ref-use-site"},
	wrap:        {kind: useKind},
	entry:       {kind: useKind, partner: wrap, rule: "allof-inline-residue", writesWrapEmpty: true},
	entryFirst:  {kind: useKind, partner: entry, rule: "allof-classification", writesWrapEmpty: true},
	nested:      {kind: useKind, partner: entry, rule: "allof-classification"},
	besideEntry: {kind: useKind, partner: entry, rule: "ref-use-site", writesWrapEmpty: true},

	inline:         {kind: inlineBaseKind},
	keywordOnEntry: {kind: inlineAllOfSplitKind, partner: inline, rule: "allof-inline-residue"},
	bothOnEntries:  {kind: inlineAllOfSplitKind, partner: inline, rule: "allof-refinement"},
	kindOnEntry:    {kind: inlineAllOfSplitKind, partner: inline, rule: "allof-refinement"},

	secondOnEntry:          {kind: splitConstructsKind, partner: wrap, rule: "allof-inline-residue", absent: entry},
	constructOnEntry:       {kind: splitConstructsKind, partner: wrap, rule: "allof-inline-residue", absent: wrap},
	inlineSecondOnEntry:    {kind: inlineSplitConstructsKind, partner: inline, rule: "allof-inline-residue", absent: keywordOnEntry},
	inlineConstructOnEntry: {kind: inlineSplitConstructsKind, partner: inline, rule: "allof-inline-residue", absent: inline},
}

// isInlineAllOfSplit reports whether spelling splits a typed target baseSchema
// across allOf entries.
func isInlineAllOfSplit(spelling string) bool {
	return spellingTable[spelling].kind == inlineAllOfSplitKind
}

// isInlineSplitConstructs reports whether spelling writes a typed target
// baseSchema with its two constructs split across the outer schema and an
// allOf entry.
func isInlineSplitConstructs(spelling string) bool {
	return spellingTable[spelling].kind == inlineSplitConstructsKind
}

// isSplitConstructs reports whether spelling places a case's construct and
// second construct split across the outer schema and an allOf entry.
func isSplitConstructs(spelling string) bool {
	return spellingTable[spelling].kind == splitConstructsKind || isInlineSplitConstructs(spelling)
}

// isInlineBaseSpelling reports whether spelling writes the target's baseSchema
// directly rather than referencing a named target component.
func isInlineBaseSpelling(spelling string) bool {
	return spellingTable[spelling].kind == inlineBaseKind || isInlineAllOfSplit(spelling) || isInlineSplitConstructs(spelling)
}

// GroupAnchorKeywords returns, for each keyword of versionName that depends on
// an anchor within the same schema object by JSON Schema or OpenAPI 3.0, the
// anchor keywords it moves with. versionName is an OpenAPI minor or patch
// version ("3.0", "3.0.x", "3.1", "3.1.x", "3.2", "3.2.x"); any other value
// panics.
func GroupAnchorKeywords(versionName string) map[string][]string {
	switch {
	case versionName == "3.0" || strings.HasPrefix(versionName, "3.0."):
		return map[string][]string{
			"additionalProperties": {"properties"},
			"exclusiveMaximum":     {"maximum"},
			"exclusiveMinimum":     {"minimum"},
			"nullable":             {"type"},
		}
	case versionName == "3.1" || strings.HasPrefix(versionName, "3.1.") ||
		versionName == "3.2" || strings.HasPrefix(versionName, "3.2."):
		return map[string][]string{
			"additionalProperties": {"properties", "patternProperties"},
			"items":                {"prefixItems"},
			"minContains":          {"contains"},
			"maxContains":          {"contains"},
			"then":                 {"if"},
			"else":                 {"if"},
			"contentSchema":        {"contentMediaType"},
		}
	default:
		panic(fmt.Sprintf("openapicases: unknown OpenAPI version %q for GroupAnchorKeywords", versionName))
	}
}

// besideOnly is the keywords the constructs table says stay beside the use,
// which no spelling moves onto an allOf entry: the keyword changes what the
// use names, or identifies or configures the schema it is written in
// (docs/compilers/openapi.md#allof-inline-residue). It is the table's own
// classification, read once.
var besideOnly = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for _, row := range constructs() {
		out[row.keyword] = row.placement != scopeAnySpelling
	}
	return out
})

// hasBesideOnlyKeyword reports whether any member in members is a keyword that
// stays beside the use.
func hasBesideOnlyKeyword(members object) bool {
	return slices.ContainsFunc(members, func(objectMember member) bool { return besideOnly()[objectMember.name] })
}

// targetSchema is the component every reference spelling writes the target as,
// and the use names.
const targetSchema = "T"

// rulePrefix is how a rule making two spellings one is cited.
const rulePrefix = "docs/compilers/openapi.md#"

// partnerOf returns the spelling s must equal and the rule making the two one,
// and false for wrap and inline, the two the others equal: inline, which names
// no target, is the partner of the spellings writing baseSchema.
func partnerOf(s string) (partner, rule string, ok bool) {
	facts := spellingTable[s]
	return facts.partner, facts.rule, facts.partner != ""
}

// spelt returns the schema a case writes at its position: for inline,
// schemaTarget's baseSchema with fragment's members and entries merged in; for
// an inline allOf-split spelling (docs/compilers/openapi.md#allof-inline-residue,
// docs/compilers/openapi.md#allof-refinement), that baseSchema split across
// allOf entries without parting a group from its anchor or moving a keyword
// that stays beside the use; for a split-constructs spelling, the two
// constructs placed beside and on an entry under the same rule; otherwise a
// use of the target in spelling.
func (c cases) spelt(fragment keywordFragment, spelling string, schemaTarget target, specVersion version) (object, bool) {
	switch {
	case spelling == inline:
		return schemaTarget.baseSchema.with(slices.Concat(fragment.members, allOfOf(fragment.entries))), true
	case isInlineAllOfSplit(spelling):
		return speltInlineAllOfSplit(fragment, spelling, schemaTarget, specVersion)
	case isSplitConstructs(spelling):
		return speltSplitConstructs(fragment, spelling, schemaTarget, specVersion)
	}
	if len(fragment.members) == 0 && spellingTable[spelling].writesWrapEmpty {
		return nil, false
	}
	switch fragment.placement {
	case scopeInlineOnly:
		return nil, false
	case scopeInlineOrBeside:
		if spelling != beside {
			return nil, false
		}
	default:
	}
	return spell(spelling, object{{"$ref", "#/components/schemas/" + targetSchema}}, fragment.members, fragment.entries)
}

// speltInlineAllOfSplit writes a typed target baseSchema split across allOf
// entries without parting a group keyword from its anchor or moving a keyword
// that stays beside the use.
func speltInlineAllOfSplit(fragment keywordFragment, spelling string, schemaTarget target, specVersion version) (object, bool) {
	if fragment.firstCount == 0 || fragment.placement == scopeInlineOnly || hasBesideOnlyKeyword(fragment.members) {
		return nil, false
	}
	remainingBase := withoutReplaced(schemaTarget.baseSchema, fragment.members)
	if !slices.ContainsFunc(remainingBase, named("type")) {
		return nil, false
	}
	anchors := GroupAnchorKeywords(specVersion.name)
	var use object
	switch spelling {
	case keywordOnEntry:
		if partedGroup(anchors, remainingBase, fragment.members) {
			return nil, false
		}
		use = slices.Concat(remainingBase, allOfOf(slices.Concat(fragment.entries, []any{fragment.members})))
	case bothOnEntries:
		if partedGroup(anchors, remainingBase, fragment.members) {
			return nil, false
		}
		entries := slices.Concat([]any{remainingBase}, fragment.entries, []any{fragment.members})
		// inline merges nested allOf entries' properties before the outer schema's
		// own properties, so place an allOf construct ahead of remainingBase to
		// keep Model.Properties in the same order.
		if slices.ContainsFunc(fragment.members, named("allOf")) {
			entries = slices.Concat(fragment.entries, []any{fragment.members, remainingBase})
		}
		use = object{{"allOf", entries}}
	case kindOnEntry:
		entryMembers, outerMembers := splitKindOnEntry(anchors, remainingBase, fragment.members, specVersion)
		use = slices.Concat(outerMembers, allOfOf(slices.Concat([]any{entryMembers}, fragment.entries)))
	}
	return use, !repeats(use)
}

// splitKindOnEntry partitions remainingBase and fragmentMembers for
// kindOnEntry: a non-type baseSchema member tied by a group to fragmentMembers
// stays beside it on the outer object, and a 3.0 nullable moves with type into
// the entry.
func splitKindOnEntry(anchors map[string][]string, remainingBase, fragmentMembers object, specVersion version) (entryMembers, outerMembers object) {
	var stayed object
	for _, objectMember := range remainingBase {
		if objectMember.name != "type" && partedGroup(anchors, object{objectMember}, fragmentMembers) {
			stayed = append(stayed, objectMember)
			continue
		}
		entryMembers = append(entryMembers, objectMember)
	}
	outerMembers = slices.Concat(stayed, fragmentMembers)
	if !specVersion.dialect {
		if i := slices.IndexFunc(outerMembers, named("nullable")); i >= 0 {
			entryMembers = append(entryMembers, outerMembers[i])
			outerMembers = slices.Delete(slices.Clone(outerMembers), i, i+1)
		}
	}
	return entryMembers, outerMembers
}

// speltSplitConstructs writes a construct and a second construct split across
// the outer schema and an allOf entry, without parting a group from its anchor,
// and only where the unit allows any spelling: no keyword that stays beside the
// use is written onto an entry.
func speltSplitConstructs(fragment keywordFragment, spelling string, schemaTarget target, specVersion version) (object, bool) {
	firstMembers := fragment.members[:fragment.firstCount]
	secondMembers := fragment.members[fragment.firstCount:]
	if len(firstMembers) == 0 || len(secondMembers) == 0 {
		return nil, false
	}
	anchors := GroupAnchorKeywords(specVersion.name)
	if isInlineSplitConstructs(spelling) {
		return speltInlineSplitConstructs(fragment, spelling, schemaTarget, anchors, firstMembers, secondMembers)
	}
	if fragment.placement != scopeAnySpelling || partedGroup(anchors, firstMembers, secondMembers) {
		return nil, false
	}
	ref := object{{"$ref", "#/components/schemas/" + targetSchema}}
	var outer, inner object
	if spelling == secondOnEntry {
		outer, inner = firstMembers, secondMembers
	} else {
		outer, inner = secondMembers, firstMembers
	}
	use := slices.Concat(object{{"allOf", []any{ref, inner}}}, outer)
	return use, !repeats(use)
}

// speltInlineSplitConstructs writes a typed target baseSchema with one
// construct beside the allOf and the other on an entry.
func speltInlineSplitConstructs(fragment keywordFragment, spelling string, schemaTarget target, anchors map[string][]string, firstMembers, secondMembers object) (object, bool) {
	if fragment.placement == scopeInlineOnly {
		return nil, false
	}
	remainingBase := withoutReplaced(schemaTarget.baseSchema, fragment.members)
	if !slices.ContainsFunc(remainingBase, named("type")) {
		return nil, false
	}
	var outer, inner object
	if spelling == inlineSecondOnEntry {
		outer, inner = slices.Concat(remainingBase, firstMembers), secondMembers
	} else {
		outer, inner = slices.Concat(remainingBase, secondMembers), firstMembers
	}
	if hasBesideOnlyKeyword(inner) || partedGroup(anchors, outer, inner) {
		return nil, false
	}
	use := slices.Concat(outer, allOfOf([]any{inner}))
	return use, !repeats(use)
}

// withoutReplaced returns baseSchema without any member whose name override
// writes.
func withoutReplaced(baseSchema, override object) object {
	out := make(object, 0, len(baseSchema))
	for _, objectMember := range baseSchema {
		if !slices.ContainsFunc(override, named(objectMember.name)) {
			out = append(out, objectMember)
		}
	}
	return out
}

// partedGroup reports whether a and b place a dependent keyword of anchors
// apart from one of its anchors.
func partedGroup(anchors map[string][]string, a, b object) bool {
	return hasAnchorIn(anchors, a, b) || hasAnchorIn(anchors, b, a)
}

// hasAnchorIn reports whether any member of dependents depends on an anchor
// named in others.
func hasAnchorIn(anchors map[string][]string, dependents, others object) bool {
	for _, objectMember := range dependents {
		for _, anchor := range anchors[objectMember.name] {
			if slices.ContainsFunc(others, named(anchor)) {
				return true
			}
		}
	}
	return false
}

// placementScopeAt returns the placementScope of the construct at index i of
// the construct axis; none, saying nothing, allows any spelling.
func (c cases) placementScopeAt(i int) placementScope {
	if i == 0 {
		return scopeAnySpelling
	}
	return c.constructs[(i-1)/2].placement
}

// spell returns the use of the target ref names saying members in spelling s,
// the allOf entries follow right after ref, and false where s cannot write it:
// members names the keyword s writes the use with. Both products write their
// uses through it.
func spell(s string, ref, members object, follow []any) (object, bool) {
	var use object
	switch s {
	case beside:
		use = slices.Concat(ref, members, allOfOf(follow))
	case wrap:
		use = slices.Concat(object{{"allOf", slices.Concat([]any{ref}, follow)}}, members)
	case entry, entryFirst, nested:
		use = object{{"allOf", allOfEntries(s, ref, members, follow)}}
	case besideEntry:
		first := slices.Concat(ref, members)
		if repeats(first) {
			return nil, false
		}
		use = object{{"allOf", slices.Concat([]any{first}, follow)}}
	default:
		return nil, false
	}
	return use, !repeats(use)
}

// allOfOf returns the member writing entries as an allOf, and none for no
// entry.
func allOfOf(entries []any) object {
	if len(entries) == 0 {
		return nil
	}
	return object{{"allOf", entries}}
}

// allOfEntries is the allOf an entry spelling writes: the reference, then
// follow, and, when members writes a keyword, an entry of it, last or, for
// entryFirst, first; nested writes them one allOf deeper.
func allOfEntries(s string, ref, members object, follow []any) []any {
	out := slices.Concat([]any{ref}, follow)
	switch {
	case len(members) == 0:
	case s == entryFirst:
		out = slices.Concat([]any{members}, out)
	default:
		out = append(out, members)
	}
	if s == nested {
		out = []any{object{{"allOf", out}}}
	}
	return out
}

// repeats reports whether members names one member twice.
func repeats(members object) bool {
	seen := make(map[string]bool, len(members))
	for _, objectMember := range members {
		if seen[objectMember.name] {
			return true
		}
		seen[objectMember.name] = true
	}
	return false
}

// equivalence is what the case at, writing fragment, must equal: its partner
// spelling, nil for a spelling with none or whose partner writes nothing.
// Beside a $ref at 3.0 each keyword expects the warning it draws there.
func (c cases) equivalence(at []int, fragment keywordFragment) *harness.EquivalenceSpec {
	s := c.spellings[at[5]]
	partner, rule, ok := partnerOf(s)
	if !ok {
		return nil
	}
	if partner == entry && len(fragment.members) == 0 {
		partner = wrap // an entry saying nothing is wrap's document, which wrap writes
	}
	if divergesUnderNullableInference(s, fragment.members) {
		return nil
	}
	if _, writes := c.spelt(fragment, partner, c.targets[at[1]], c.versions[at[0]]); !writes {
		return nil
	}
	to := slices.Clone(at)
	to[5] = slices.Index(c.spellings, partner)
	use := c.positions[at[4]].pointer
	eq := &harness.EquivalenceSpec{To: to, Rule: rulePrefix + rule, Relocate: relocation(use)}
	if c.versions[at[0]].dialect {
		return eq
	}
	switch s {
	case beside:
		eq.ExpectedDiagnostics, eq.ReplacedDiagnostics = besideRef(use, slices.Concat(fragment.members, allOfOf(fragment.entries)), use, fragment.members)
	case besideEntry:
		eq.ExpectedDiagnostics, eq.ReplacedDiagnostics = besideRef(use+"/allOf/0", fragment.members, use+"/allOf/"+strconv.Itoa(1+len(fragment.entries)), fragment.members)
	default:
	}
	return eq
}

// besideRef returns the reports a 3.0 use expects where it writes members
// beside a $ref in the schema at, its partner writing them in the schema at
// theirs: each draws the warning a later minor's keyword draws, and a
// nullable: true, which the partner warns has no effect where no type is
// written with it (docs/compilers/openapi.md#nullable), draws no second there.
func besideRef(at string, members object, theirs string, unit object) (expected, replaced []harness.ExpectedDiagnostic) {
	for _, objectMember := range members {
		expected = append(expected, laterVersion(jsontext.Pointer(at).AppendToken(objectMember.name)))
		if objectMember.name == "nullable" && objectMember.value == raw("true") && !typed(unit) {
			replaced = append(replaced, harness.ExpectedDiagnostic{Severity: ir.SeverityWarning,
				Code: "openapi/validation/no-effect", Pointer: jsontext.Pointer(theirs).AppendToken(objectMember.name)})
		}
	}
	return expected, replaced
}

// divergesUnderNullableInference reports whether the nullable-inference policy
// reads a 3.0 nullable in members differently in spelling s and its partner,
// so the two are not equivalent: on an allOf entry it folds into the position
// only from an entry writing no properties
// (docs/compilers/openapi.md#allof-inline-residue), and a nullable: true
// beside a $ref admits null for the whole reference, inferred, where beside a
// type on an entry it is declared (docs/compilers/openapi.md#nullable).
func divergesUnderNullableInference(s string, members object) bool {
	i := slices.IndexFunc(members, named("nullable"))
	if i < 0 {
		return false
	}
	properties := slices.ContainsFunc(members, named("properties"))
	switch s {
	case entry:
		return properties
	case besideEntry:
		return members[i].value == raw("true") && (properties || typed(members))
	default:
		return false
	}
}

// typed reports whether members write a type, a type written null being none:
// beside one a 3.0 nullable: true has an effect
// (docs/compilers/openapi.md#nullable).
func typed(members object) bool {
	return slices.ContainsFunc(members, func(objectMember member) bool {
		return objectMember.name == "type" && objectMember.value != "null" && objectMember.value != raw(`"null"`)
	})
}

// laterVersion is the warning a 3.0 keyword beside a $ref draws at at.
func laterVersion(at jsontext.Pointer) harness.ExpectedDiagnostic {
	return harness.ExpectedDiagnostic{Severity: ir.SeverityWarning, Code: "openapi/later-version-construct", Pointer: at}
}

// relocation returns the Relocate of a use at pointer use, or of every use
// beneath it where use ends in "/": each allOf index following use in a string
// holding it, and following an unmodeled name's "openapi:" prefix, erased.
func relocation(use string) func(string) string {
	if use == "" {
		panic("openapicases: a relocation of no use")
	}
	return func(s string) string {
		if rest, ok := strings.CutPrefix(s, "openapi:"); ok {
			return "openapi:" + strings.TrimPrefix(eraseAllOf("/"+rest), "/")
		}
		from := 0
		for range strings.Count(s, use) {
			end := from + strings.Index(s[from:], use) + len(use)
			if end == len(s) || s[end] == '/' || strings.HasSuffix(use, "/") {
				return s[:end] + eraseAllOf(s[end:])
			}
			from = end
		}
		return s
	}
}

// eraseAllOf returns path, a pointer, with each "/allOf/<index>" pair of its
// tokens left out, and each "/allOf/-/<index>", the entry a composed key
// minted for a variant that entry distributes names.
func eraseAllOf(path string) string {
	tokens := strings.Split(path, "/")
	out := tokens[:0:0]
	for i := 0; i < len(tokens); i++ {
		if tokens[i] == "allOf" && i+2 < len(tokens) && tokens[i+1] == "-" && isIndex(tokens[i+2]) {
			i += 2
			continue
		}
		if tokens[i] == "allOf" && i+1 < len(tokens) && isIndex(tokens[i+1]) {
			i++
			continue
		}
		out = append(out, tokens[i])
	}
	return strings.Join(out, "/")
}

// isIndex reports whether token is an array index: digits alone.
func isIndex(token string) bool {
	return token != "" && strings.Trim(token, "0123456789") == ""
}

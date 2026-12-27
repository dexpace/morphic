// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// maxCatchAllSummaryNames bounds the lexicographically smallest declared and
// required property names cached per schema for closed catch-all checks, so
// deep closed hierarchies scale linearly instead of walking every ancestor per
// level.
const maxCatchAllSummaryNames = 32

// composedMembers is what the conjuncts of a composition declare of members:
// each member's declarations by name, and the names they require.
type composedMembers struct {
	declared map[string][]*schemaast.NormalizedSchema
	required map[string]bool
}

// newComposedMembers returns a set declaring and requiring no member.
func newComposedMembers() composedMembers {
	return composedMembers{declared: map[string][]*schemaast.NormalizedSchema{}, required: map[string]bool{}}
}

// memberSummary is the bounded per-schema summary of declared and required
// property names across a schema's composition, settled once per run via
// walkComponentsIn.
type memberSummary struct {
	declared     []string
	required     []string
	moreDeclared bool
	moreRequired bool
}

// memberSummaryIndex holds settled memberSummaries for one compilation run.
type memberSummaryIndex struct {
	of    map[*schemaast.Schema]memberSummary
	walks componentWalkPool[*schemaast.Schema]
}

// memberSummaryIndexOf returns the run's memberSummaryIndex.
func memberSummaryIndexOf(loweringContext schemactx.Context) *memberSummaryIndex {
	return &schemaRunStoresOf(loweringContext).memberSummaries
}

// memberSummaryOf returns the bounded composition member summary for schema,
// computing each reachable schema once per run in component order.
func memberSummaryOf(loweringContext schemactx.Context, schema *schemaast.Schema) memberSummary {
	if !stated(schema) {
		return memberSummary{}
	}
	index := memberSummaryIndexOf(loweringContext)
	if summary, settled := index.of[schema]; settled {
		return summary
	}
	edges := map[*schemaast.Schema][]*schemaast.Schema{}
	walkComponentsIn(&index.walks, schema,
		func(from *schemaast.Schema) []*schemaast.Schema {
			next := compositionChildSchemas(loweringContext, from)
			edges[from] = next
			return next
		},
		func(next *schemaast.Schema) bool { _, settled := index.of[next]; return settled },
		func(component closedComponent[*schemaast.Schema]) {
			summary := summarizeComponent(component.members, edges, index.of)
			for _, member := range component.members {
				index.of[member] = summary
				delete(edges, member)
			}
		})
	return index.of[schema]
}

// compositionChildSchemas returns the stated schemas that schema composes: its
// direct $ref target, or each stated entry of its flattened allOf (resolved
// through $ref when an entry writes one).
func compositionChildSchemas(loweringContext schemactx.Context, schema *schemaast.Schema) []*schemaast.Schema {
	schemaStatement := loweringContext.Statements().Read(schema)
	if schemaStatement.Ref != nil {
		if target, _ := declaredOf(loweringContext, schemaStatement); target != nil && stated(target.Schema) {
			return []*schemaast.Schema{target.Schema}
		}
		return nil
	}
	var out []*schemaast.Schema
	for _, entry := range schemaStatement.Entries {
		if !stated(entry.Schema) {
			continue
		}
		if entry.Ref != nil {
			if target, _ := declaredOf(loweringContext, loweringContext.Statements().Read(entry.Schema)); target != nil && stated(target.Schema) {
				out = append(out, target.Schema)
			}
			continue
		}
		out = append(out, entry.Schema)
	}
	return out
}

// summarizeComponent combines own and already-settled child declared/required
// names for a strongly connected component, capped at maxCatchAllSummaryNames.
func summarizeComponent(members []*schemaast.Schema, edges map[*schemaast.Schema][]*schemaast.Schema,
	settled map[*schemaast.Schema]memberSummary,
) memberSummary {
	var declared, required []string
	var moreDeclared, moreRequired bool
	for _, member := range members {
		object := member.ObjectKeywords()
		for _, sub := range object.Properties {
			declared = append(declared, sub.Name)
		}
		required = append(required, object.Required...)
		for _, child := range edges[member] {
			if childSummary, ok := settled[child]; ok {
				declared = append(declared, childSummary.declared...)
				required = append(required, childSummary.required...)
				moreDeclared = moreDeclared || childSummary.moreDeclared
				moreRequired = moreRequired || childSummary.moreRequired
			}
		}
	}
	declared, moreDeclared = boundSortedNames(declared, moreDeclared)
	required, moreRequired = boundSortedNames(required, moreRequired)
	return memberSummary{declared: declared, required: required, moreDeclared: moreDeclared, moreRequired: moreRequired}
}

// boundSortedNames sorts and deduplicates names, truncating to
// maxCatchAllSummaryNames and reporting whether names overflowed that cap.
func boundSortedNames(names []string, overflow bool) ([]string, bool) {
	if len(names) == 0 {
		return nil, overflow
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) > maxCatchAllSummaryNames {
		return slices.Clone(names[:maxCatchAllSummaryNames]), true
	}
	return names, overflow
}

// add records what schemaStatement declares and requires, through its flattened
// allOf and each $ref it or an entry writes, each schema read once (seen): the
// set of schemas a document holds bounds the walk.
func (m composedMembers) add(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, seen map[*schemaast.Schema]bool) {
	stack := []*schemaast.NormalizedSchema{schemaStatement}
	for len(stack) > 0 {
		next := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if next == nil || seen[next.Schema] {
			continue
		}
		seen[next.Schema] = true
		if target, _ := declaredOf(loweringContext, next); target != nil {
			stack = append(stack, target)
			continue
		}
		if !stated(next.Schema) {
			continue
		}
		m.addOwn(loweringContext, next.Schema)
		for _, entry := range loweringContext.Statements().Read(next.Schema).Entries {
			stack = append(stack, loweringContext.Statements().Read(entry.Schema))
		}
	}
}

// addOwn records the members schema's own object declares and requires.
func (m composedMembers) addOwn(loweringContext schemactx.Context, schema *schemaast.Schema) {
	for _, property := range schema.ObjectKeywords().Properties {
		m.declared[property.Name] = append(m.declared[property.Name], loweringContext.Statements().Subschema(property))
	}
	for _, name := range schema.ObjectKeywords().Required {
		m.required[name] = true
	}
}

// membersOfConjunction is what the composition of schema declares and
// requires, every conjunct outside its unions: schema's own object, each entry
// of its flattened allOf and what each $ref among them names.
func membersOfConjunction(loweringContext schemactx.Context, schema *schemaast.Schema) composedMembers {
	out := newComposedMembers()
	seen := map[*schemaast.Schema]bool{}
	out.addOwn(loweringContext, schema)
	seen[schema] = true
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		out.add(loweringContext, loweringContext.Statements().Read(entry.Schema), seen)
	}
	return out
}

// catchAllScope is what a catch-all source reads of the members a model holds:
// those its own object does not declare and none of its patterns may match,
// which it applies to as well, sorted, and those of them another conjunct
// requires that it refuses. appliesMore and rejectedMore mark lists truncated
// past maxCatchAllSummaryNames.
type catchAllScope struct {
	appliesTo, rejected       []string
	appliesMore, rejectedMore bool
}

// catchAllScopeOf returns catchAll's scope over members, the members the model
// it types holds: the additionalProperties of catchAll's object applies to
// every member its properties and patternProperties leave (JSON Schema 2020-12
// §10.3.2.3), refusing a required one where it is false, or where the member's
// declarations share no kind with what it admits.
func catchAllScopeOf(loweringContext schemactx.Context, catchAll catchAllSource, members composedMembers) catchAllScope {
	object := catchAll.schema.ObjectKeywords()
	own := ownPropertyNames(object.Properties)
	cache := patternCacheOf(loweringContext)
	additionalProperties := loweringContext.Statements().Subschema(object.AdditionalProperties)
	var out catchAllScope
	for _, name := range slices.Sorted(maps.Keys(members.declared)) {
		if own[name] || patternMayMatch(cache, object.PatternProperties, name) {
			continue
		}
		out.appliesTo = append(out.appliesTo, name)
		if members.required[name] && rejects(loweringContext, additionalProperties, members.declared[name]) {
			out.rejected = append(out.rejected, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(members.required)) {
		if _, declared := members.declared[name]; !declared && !own[name] && additionalProperties.Form.IsFalseSchema() &&
			!patternMayMatch(cache, object.PatternProperties, name) {
			out.rejected = append(out.rejected, name)
		}
	}
	return out
}

// closedCatchAllScopeFromSummary computes catchAllScope in O(1) from schema's
// bounded memberSummary when additionalProperties is false and no
// patternProperties are written, returning false when own hides too many
// summary entries and a full walk is needed.
func closedCatchAllScopeFromSummary(loweringContext schemactx.Context, catchAll catchAllSource, schema *schemaast.Schema) (catchAllScope, bool) {
	object := catchAll.schema.ObjectKeywords()
	if !loweringContext.Statements().Subschema(object.AdditionalProperties).Form.IsFalseSchema() || len(object.PatternProperties) > 0 {
		return catchAllScope{}, false
	}
	own := ownPropertyNames(object.Properties)
	summary := memberSummaryOf(loweringContext, schema)
	rejected := filterNotOwn(summary.required, own)
	if len(rejected) >= maxNamedMembers || !summary.moreRequired {
		applies := filterNotOwn(summary.declared, own)
		if len(rejected) > 0 || len(applies) >= maxNamedMembers || !summary.moreDeclared {
			return catchAllScope{
				appliesTo: applies, rejected: rejected,
				appliesMore: summary.moreDeclared, rejectedMore: summary.moreRequired,
			}, true
		}
	}
	return catchAllScope{}, false
}

// ownPropertyNames returns the wire names properties declares.
func ownPropertyNames(properties []schemaast.Subschema) map[string]bool {
	out := make(map[string]bool, len(properties))
	for _, property := range properties {
		out[property.Name] = true
	}
	return out
}

// filterNotOwn returns the names of list not present in own.
func filterNotOwn(list []string, own map[string]bool) []string {
	var out []string
	for _, name := range list {
		if !own[name] {
			out = append(out, name)
		}
	}
	return out
}

// rejects reports whether additionalProperties refuses a member whose
// declarations are decls.
func rejects(loweringContext schemactx.Context, additionalProperties *schemaast.NormalizedSchema, decls []*schemaast.NormalizedSchema) bool {
	if additionalProperties.Form.IsFalseSchema() {
		return true
	}
	if additionalProperties.Form != schemaast.FormObject {
		return false
	}
	admits, _ := lowersTo(loweringContext, additionalProperties)
	return slices.ContainsFunc(decls, func(decl *schemaast.NormalizedSchema) bool {
		kinds, inferred := lowersTo(loweringContext, decl)
		return !inferred && kinds&admits == 0
	})
}

// patternMayMatch reports whether any pattern of patternProperties admits name
// or cannot be proved to reject it (MatchValid or MatchUnknown, e.g. ECMA
// lookaheads or over-budget patterns), evaluated through cache.
func patternMayMatch(cache *ir.PatternCache, patternProperties []schemaast.Subschema, name string) bool {
	return slices.ContainsFunc(patternProperties, func(sub schemaast.Subschema) bool {
		return cache.Match(sub.Name, name) != ir.MatchInvalid
	})
}

// patternMatches reports whether any pattern of patternProperties definitely
// matches name (MatchValid), evaluated through cache.
func patternMatches(cache *ir.PatternCache, patternProperties []schemaast.Subschema, name string) bool {
	return slices.ContainsFunc(patternProperties, func(sub schemaast.Subschema) bool {
		return cache.Match(sub.Name, name) == ir.MatchValid
	})
}

// namedCatchAllMembers formats names for a catch-all diagnostic, showing at
// most maxNamedMembers names and summarizing the rest so deep hierarchies keep
// diagnostic messages bounded.
func namedCatchAllMembers(names []string, overflow bool) string {
	if len(names) <= maxNamedMembers && !overflow {
		return strings.Join(names, ", ")
	}
	if overflow {
		return strings.Join(names[:min(len(names), maxNamedMembers)], ", ") + ", and more"
	}
	return strings.Join(names[:maxNamedMembers], ", ") + ", and " + strconv.Itoa(len(names)-maxNamedMembers) + " more"
}

// diagCatchAllScope keeps verbatim on unmodeled, and reports
// (keepCatchAllKeyword), each catch-all keyword of catchAll whose scope reaches
// a member the model holds beside its own object's
// (docs/compilers/openapi.md#additional-properties): the model is the closed
// subtype its author means. readMembers is asked only where catchAll reads
// members, as it reads the whole composition below the model.
func diagCatchAllScope(loweringContext schemactx.Context, unmodeled *ir.Unmodeled, catchAll catchAllSource, readMembers composedMembersReader) []ir.Diagnostic {
	return diagCatchAllScopeFor(loweringContext, unmodeled, catchAll, nil, readMembers)
}

// memoizedMembersReader returns a composedMembersReader caching readMembers's
// first call.
func memoizedMembersReader(readMembers composedMembersReader) composedMembersReader {
	var members composedMembers
	loaded := false
	return func() composedMembers {
		if !loaded {
			members, loaded = readMembers(), true
		}
		return members
	}
}

// diagCatchAllScopeFor is diagCatchAllScope using schema's bounded
// memberSummary when available so closed hierarchies avoid O(n^2) walks.
func diagCatchAllScopeFor(loweringContext schemactx.Context, unmodeled *ir.Unmodeled, catchAll catchAllSource, schema *schemaast.Schema,
	readMembers composedMembersReader,
) []ir.Diagnostic {
	if !readsMembers(loweringContext, catchAll) {
		return nil
	}
	read := memoizedMembersReader(readMembers)
	var diags []ir.Diagnostic
	additionalProperties := loweringContext.Statements().Subschema(catchAll.schema.ObjectKeywords().AdditionalProperties)
	if additionalPropertiesRejects(additionalProperties) {
		var scope catchAllScope
		if schema != nil {
			if fast, ok := closedCatchAllScopeFromSummary(loweringContext, catchAll, schema); ok {
				scope = fast
			} else {
				scope = catchAllScopeOf(loweringContext, catchAll, read())
			}
		} else {
			scope = catchAllScopeOf(loweringContext, catchAll, read())
		}
		diags = append(diags, keepCatchAllKeyword(loweringContext, unmodeled, catchAll, "additionalProperties", scope)...)
	}
	if len(catchAll.schema.ObjectKeywords().PatternProperties) > 0 {
		if matched := patternMatched(loweringContext, catchAll.schema, read()); len(matched) > 0 {
			diags = append(diags, keepCatchAllKeyword(loweringContext, unmodeled, catchAll, "patternProperties", catchAllScope{appliesTo: matched})...)
		}
	}
	return diags
}

// readsMembers reports whether catchAll writes a catch-all keyword reading the
// members its model holds.
func readsMembers(loweringContext schemactx.Context, catchAll catchAllSource) bool {
	if catchAll.schema == nil {
		return false
	}
	object := catchAll.schema.ObjectKeywords()
	return additionalPropertiesRejects(loweringContext.Statements().Subschema(object.AdditionalProperties)) || len(object.PatternProperties) > 0
}

// additionalPropertiesRejects reports whether additionalProperties may refuse a
// member: true and a schema saying nothing of an instance refuse none.
func additionalPropertiesRejects(additionalProperties *schemaast.NormalizedSchema) bool {
	return additionalProperties.Form.IsFalseSchema() || additionalProperties.Form == schemaast.FormObject && !additionalProperties.WritesOnlyIdentifierAndMetaKeywords()
}

// patternMatched returns, sorted, the members of members and schema's own
// properties that a pattern of schema's patternProperties definitely matches.
func patternMatched(loweringContext schemactx.Context, schema *schemaast.Schema, members composedMembers) []string {
	patterns := schema.ObjectKeywords().PatternProperties
	cache := patternCacheOf(loweringContext)
	names := slices.Collect(maps.Keys(members.declared))
	for _, property := range schema.ObjectKeywords().Properties {
		names = append(names, property.Name)
	}
	var out []string
	for _, name := range slices.Compact(slices.Sorted(slices.Values(names))) {
		if patternMatches(cache, patterns, name) {
			out = append(out, name)
		}
	}
	return out
}

// keepCatchAllKeyword keeps keyword, written by catchAll, verbatim on unmodeled
// where scope names a member it reads beside its own object's, and reports it
// once at the keyword.
func keepCatchAllKeyword(loweringContext schemactx.Context, unmodeled *ir.Unmodeled, catchAll catchAllSource, keyword string, scope catchAllScope,
) []ir.Diagnostic {
	if len(scope.appliesTo) == 0 && len(scope.rejected) == 0 {
		return nil
	}
	at := jsonpointer.Append(catchAll.at, keyword)
	_, diags := keepSchemaKeyword(loweringContext, unmodeled, catchAll.schema, keyword, ir.ReasonDegradedLowering, catchAll.at)
	if len(scope.rejected) > 0 {
		return append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, at,
			"%s refuses %s, which another conjunct requires, so no instance satisfies this schema; the model "+
				"closes as written, and the keyword is kept verbatim under Unmodeled — declare the required property or relax %s",
			keyword, namedCatchAllMembers(scope.rejected, scope.rejectedMore), keyword))
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, at,
		"%s also applies to %s, which the composition brings and its own object does not declare; the model "+
			"takes it as the closed subtype written, and it is kept verbatim under Unmodeled", keyword, namedCatchAllMembers(scope.appliesTo, scope.appliesMore)))
}

// diagClosedTargets is the one warning the composition of schema, written at
// pointer, draws where a model a $ref entry brings is closed by its own
// additionalProperties and declares no member another conjunct requires: no
// instance satisfies the two (docs/compilers/openapi.md#additional-properties).
func diagClosedTargets(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, entries []allOfEntry) []ir.Diagnostic {
	required := map[string]bool{}
	for _, name := range schema.ObjectKeywords().Required {
		required[name] = true
	}
	for _, entry := range entries {
		if entry.schema.Ref == nil && stated(entry.schema.Schema) {
			for _, name := range entry.schema.ObjectKeywords().Required {
				required[name] = true
			}
		}
	}
	if len(required) == 0 {
		return nil
	}
	sortedRequired := slices.Sorted(maps.Keys(required))
	for _, entry := range entries {
		target, _ := declaredOf(loweringContext, entry.schema)
		if target == nil || !stated(target.Schema) || !loweringContext.Statements().Subschema(target.ObjectKeywords().AdditionalProperties).Form.IsFalseSchema() {
			continue
		}
		if refused := refusedByClosedTarget(loweringContext, target, sortedRequired); len(refused) > 0 {
			_, ref := refSpelling(entry.schema)
			return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, pointer,
				"%s is closed by its own additionalProperties and declares no %s, which another conjunct of this allOf "+
					"requires, so no instance satisfies this schema — declare the required property in the referenced schema or relax its additionalProperties",
				ref, namedCatchAllMembers(refused, false))}
		}
	}
	return nil
}

// refusedByClosedTarget returns the sorted names of sortedRequired that target,
// a schema declaring additionalProperties: false, does not declare, consulting
// target's bounded memberSummary first.
func refusedByClosedTarget(loweringContext schemactx.Context, target *schemaast.NormalizedSchema, sortedRequired []string) []string {
	summary := memberSummaryOf(loweringContext, target.Schema)
	var full composedMembers
	loaded := false
	isDeclared := func(name string) bool {
		if _, found := slices.BinarySearch(summary.declared, name); found {
			return true
		}
		if !summary.moreDeclared || len(summary.declared) > 0 && name < summary.declared[len(summary.declared)-1] {
			return false
		}
		if !loaded {
			full = newComposedMembers()
			full.add(loweringContext, target, map[*schemaast.Schema]bool{})
			loaded = true
		}
		_, declared := full.declared[name]
		return declared
	}
	var refused []string
	for _, name := range sortedRequired {
		if !isDeclared(name) {
			refused = append(refused, name)
		}
	}
	return refused
}

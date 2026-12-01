// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// composedMembers is what the conjuncts of a composition declare of members:
// each member's declarations by name, and the names they require.
type composedMembers struct {
	declared map[string][]*statement.Statement
	required map[string]bool
}

// newComposedMembers returns a set declaring and requiring no member.
func newComposedMembers() composedMembers {
	return composedMembers{declared: map[string][]*statement.Statement{}, required: map[string]bool{}}
}

// add records what st declares and requires, through its flattened allOf and
// each $ref it or an entry writes, each schema read once (seen): the set of
// schemas a document holds bounds the walk.
func (m composedMembers) add(loweringContext lowering.Ctx, st *statement.Statement, seen map[*statement.Schema]bool) {
	stack := []*statement.Statement{st}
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
func (m composedMembers) addOwn(loweringContext lowering.Ctx, schema *statement.Schema) {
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
func membersOfConjunction(loweringContext lowering.Ctx, schema *statement.Schema) composedMembers {
	out := newComposedMembers()
	seen := map[*statement.Schema]bool{}
	out.addOwn(loweringContext, schema)
	seen[schema] = true
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		out.add(loweringContext, loweringContext.Statements().Read(entry.Schema), seen)
	}
	return out
}

// closureReach is what a closure reads of the members a model holds: those
// its own object does not declare and none of its patterns matches, which it
// applies to as well, sorted, and those of them another conjunct requires that
// it refuses.
type closureReach struct {
	unread, refused []string
}

// reachOf returns closure's reach over members, the members the model it types
// holds: the additionalProperties of closure's object applies to every member
// its properties and patternProperties leave (JSON Schema 2020-12 §10.3.2.3),
// refusing a required one where it is false, or where the member's
// declarations share no kind with what it admits.
func reachOf(loweringContext lowering.Ctx, closure closure, members composedMembers) closureReach {
	object := closure.schema.ObjectKeywords()
	own := map[string]bool{}
	for _, property := range object.Properties {
		own[property.Name] = true
	}
	patterns := compiledPatterns(object.PatternProperties)
	ap := loweringContext.Statements().Subschema(object.AdditionalProperties)
	var out closureReach
	for _, name := range slices.Sorted(maps.Keys(members.declared)) {
		if own[name] || slices.ContainsFunc(patterns, func(pattern *regexp.Regexp) bool { return pattern.MatchString(name) }) {
			continue
		}
		out.unread = append(out.unread, name)
		if members.required[name] && refuses(loweringContext, ap, members.declared[name]) {
			out.refused = append(out.refused, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(members.required)) {
		if _, declared := members.declared[name]; !declared && !own[name] && ap.Truth.ReadsFalse() &&
			!slices.ContainsFunc(patterns, func(pattern *regexp.Regexp) bool { return pattern.MatchString(name) }) {
			out.refused = append(out.refused, name)
		}
	}
	return out
}

// refuses reports whether ap, an additionalProperties, refuses a member whose
// declarations are decls: false refuses every one, and a schema one whose
// declarations share no kind with what it admits.
func refuses(loweringContext lowering.Ctx, ap *statement.Statement, decls []*statement.Statement) bool {
	if ap.Truth.ReadsFalse() {
		return true
	}
	if ap.Truth != statement.Stated {
		return false
	}
	admits, _ := lowersTo(loweringContext, ap)
	return slices.ContainsFunc(decls, func(decl *statement.Statement) bool {
		kinds, inferred := lowersTo(loweringContext, decl)
		return !inferred && kinds&admits == 0
	})
}

// compiledPatterns returns the patterns of patternProperties that compile, as
// Go reads them; one that does not matches no member.
func compiledPatterns(patternProperties []statement.Subschema) []*regexp.Regexp {
	out := make([]*regexp.Regexp, 0, len(patternProperties))
	for _, sub := range patternProperties {
		if pattern, err := regexp.Compile(sub.Name); err == nil {
			out = append(out, pattern)
		}
	}
	return out
}

// diagClosureReach is what closure keeps and says of its reach over the
// members the model it types holds
// (docs/compilers/openapi.md#additional-properties): the model is the closed
// subtype its author means, so the keyword is also kept verbatim, degraded,
// on unmodeled, with one info naming what it did not read; where it refuses
// a required member, one unsatisfiable-schema warning in place of the info. A
// patternProperties is kept where a declared member matches one of its
// patterns, and an additionalProperties refusing nothing says nothing.
// membersOf is asked only where closure reads members (readsMembers), as it
// reads the whole composition below the model.
func diagClosureReach(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, closure closure, membersOf func() composedMembers) []ir.Diagnostic {
	if !readsMembers(loweringContext, closure) {
		return nil
	}
	members := membersOf()
	var diags []ir.Diagnostic
	ap := loweringContext.Statements().Subschema(closure.schema.ObjectKeywords().AdditionalProperties)
	if typesClosure(ap) {
		reach := reachOf(loweringContext, closure, members)
		diags = append(diags, keepClosureKeyword(loweringContext, unmodeled, closure, "additionalProperties", reach)...)
	}
	if matched := patternMatched(closure.schema, members); len(matched) > 0 {
		diags = append(diags, keepClosureKeyword(loweringContext, unmodeled, closure, "patternProperties", closureReach{unread: matched})...)
	}
	return diags
}

// readsMembers reports whether closure reads the members its model holds: its
// schema writes an additionalProperties refusing one (typesClosure) or a
// patternProperties.
func readsMembers(loweringContext lowering.Ctx, closure closure) bool {
	if closure.schema == nil {
		return false
	}
	object := closure.schema.ObjectKeywords()
	return typesClosure(loweringContext.Statements().Subschema(object.AdditionalProperties)) || len(object.PatternProperties) > 0
}

// typesClosure reports whether ap, an additionalProperties, refuses a member:
// false, or a schema typing the instances it applies to; true and {} refuse
// none.
func typesClosure(ap *statement.Statement) bool {
	return ap.Truth.ReadsFalse() || ap.Truth == statement.Stated && !ap.WritesOnlyIdentifierAndMetaKeywords()
}

// patternMatched returns the members of members, sorted, a pattern schema's
// patternProperties writes matches, its own among them.
func patternMatched(schema *statement.Schema, members composedMembers) []string {
	patterns := compiledPatterns(schema.ObjectKeywords().PatternProperties)
	if len(patterns) == 0 {
		return nil
	}
	names := slices.Collect(maps.Keys(members.declared))
	for _, property := range schema.ObjectKeywords().Properties {
		names = append(names, property.Name)
	}
	var out []string
	for _, name := range slices.Compact(slices.Sorted(slices.Values(names))) {
		if slices.ContainsFunc(patterns, func(pattern *regexp.Regexp) bool { return pattern.MatchString(name) }) {
			out = append(out, name)
		}
	}
	return out
}

// keepClosureKeyword keeps keyword, written by closure, verbatim on unmodeled
// where reach names a member it reads beside its own object's, and reports it
// once at the keyword: unsatisfiable where it refuses a required member, an
// info naming the members otherwise.
func keepClosureKeyword(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, closure closure, keyword string, reach closureReach,
) []ir.Diagnostic {
	if len(reach.unread) == 0 && len(reach.refused) == 0 {
		return nil
	}
	at := closure.at + ids.Ptr(keyword)
	_, diags := preserveSchemaKeyword(loweringContext, unmodeled, closure.schema, keyword, ir.ReasonDegradedLowering, closure.at)
	if len(reach.refused) > 0 {
		return append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, at,
			"%s refuses %s, which another conjunct requires, so no instance satisfies this schema; the model "+
				"closes as written, and the keyword is kept verbatim under Unmodeled", keyword, strings.Join(reach.refused, ", ")))
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, at,
		"%s also applies to %s, which the composition brings and its own object does not declare; the model "+
			"takes it as the closed subtype written, and it is kept verbatim under Unmodeled", keyword, strings.Join(reach.unread, ", ")))
}

// diagClosedTargets is the one warning the composition of schema, written at
// pointer, draws where a model a $ref entry brings is closed by its own
// additionalProperties and declares no member another conjunct requires: no
// instance satisfies the two (docs/compilers/openapi.md#additional-properties).
func diagClosedTargets(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition) []ir.Diagnostic {
	required := map[string]bool{}
	for _, name := range schema.ObjectKeywords().Required {
		required[name] = true
	}
	for _, entry := range comp.entries {
		if entry.schema.Ref == nil && stated(entry.schema.Schema) {
			for _, name := range entry.schema.ObjectKeywords().Required {
				required[name] = true
			}
		}
	}
	for _, entry := range comp.entries {
		target, _ := declaredOf(loweringContext, entry.schema)
		if target == nil || !stated(target.Schema) || !loweringContext.Statements().Subschema(target.ObjectKeywords().AdditionalProperties).Truth.ReadsFalse() {
			continue
		}
		members := newComposedMembers()
		members.add(loweringContext, target, map[*statement.Schema]bool{})
		var refused []string
		for _, name := range slices.Sorted(maps.Keys(required)) {
			if _, declared := members.declared[name]; !declared {
				refused = append(refused, name)
			}
		}
		if len(refused) > 0 {
			_, ref := refSpelling(entry.schema)
			return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, comp.pointer,
				"%s is closed by its own additionalProperties and declares no %s, which another conjunct of this allOf "+
					"requires, so no instance satisfies this schema", ref, strings.Join(refused, ", "))}
		}
	}
	return nil
}

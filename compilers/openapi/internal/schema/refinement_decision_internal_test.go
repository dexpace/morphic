// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
)

// TestRefinementOf_AnUnrefinedSchemaHoldsNothing pins that a schema whose allOf
// composes, or may not refine, gives its readers no refinement to read.
func TestRefinementOf_AnUnrefinedSchemaHoldsNothing(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec(`    Obj: {type: object, properties: {a: {type: string}}}
    T: {allOf: [{$ref: '#/components/schemas/Obj'}, {properties: {b: {type: string}}}]}
    U: {type: string}
`))
	for _, name := range []string{"T", "U"} {
		refinement, refined := refinementOf(lowerer.Ctx, StatedIn(lowerer, componentSchema(t, lowerer, name)), jsontext.Pointer("/components/schemas/"+name))
		assert.False(t, refined, name)
		assert.Empty(t, refinement.comp.entries, "%s: no entry list is built", name)
		assert.Nil(t, refinement.principal, name)
	}
}

// TestAllOfEntries_HoldTheStatementAnIndexReads pins that the statement a
// reader of the decision with no pointer takes for an index is the entry
// allOfEntries holds there.
func TestAllOfEntries_HoldTheStatementAnIndexReads(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec(`    Port: {type: integer}
    T: {allOf: [{description: d}, {$ref: '#/components/schemas/Port'}]}
`))
	schema := StatedIn(lowerer, componentSchema(t, lowerer, "T"))
	got := lowerer.Ctx.Statements().Read(lowerer.Ctx.Statements().Read(schema).Entries[1].Schema)
	require.NotNil(t, got)
	assert.Same(t, allOfEntries(lowerer.Ctx, schema, "").entries[1].schema, got)
	assert.NotNil(t, got.Ref, "the entry at 1 is the $ref")
}

// TestNamedEntry_NamesNoEntryForNoneOrTheKeywordsBesideTheAllOf pins the
// entry a decision's principal or ref names: none where the decision names no
// conjunct, whatever its place says, or the keywords beside the allOf, which
// every reader of a decision's entries reads as choosing no entry.
func TestNamedEntry_NamesNoEntryForNoneOrTheKeywordsBesideTheAllOf(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		at        unmodeled.ConjunctIndex
		named     bool
		wantIndex int
		wantEntry bool
	}{
		{name: "none named", at: unmodeled.EntryConjunct(2)},
		{name: "the keywords beside the allOf", at: unmodeled.BesideAllOf, named: true},
		{name: "an entry", at: unmodeled.EntryConjunct(2), named: true, wantIndex: 2, wantEntry: true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			index, isEntry := namedEntry(testCase.at, testCase.named)
			require.Equal(t, testCase.wantEntry, isEntry)
			if isEntry {
				assert.Equal(t, testCase.wantIndex, index)
			}
		})
	}
}

// TestCarriedAt_ReadsWhereASchemaIsWritten pins which positions a carrier
// holds by where the bindings place the schema: a property a schema lists,
// and a parameter's or a header's schema, its content's included, but not a
// component, a list's element, a schema keyed `schema` beneath a component
// named as a carrier's collection is, nor a schema no binding places.
func TestCarriedAt_ReadsWhereASchemaIsWritten(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, `openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /x:
    get:
      parameters:
        - {name: q, in: query, schema: {type: string}}
        - {name: c, in: query, content: {application/json: {schema: {type: string}}}}
      responses: {"204": {description: ok, headers: {X-A: {schema: {type: string}}}}}
components:
  schemas:
    H: {type: object, properties: {p: {type: string}}}
    L: {type: array, items: {type: string}}
    parameters: {type: object, $defs: {schema: {type: string}}}
    headers: {type: object, patternProperties: {schema: {type: string}}}
`)
	for at, want := range map[jsontext.Pointer]bool{
		"/components/schemas/H/properties/p":                           true,
		"/paths/~1x/get/parameters/0/schema":                           true,
		"/paths/~1x/get/parameters/1/content/application~1json/schema": true,
		"/paths/~1x/get/responses/204/headers/X-A/schema":              true,
		"/components/schemas/H":                                        false,
		"/components/schemas/L/items":                                  false,
		"/components/schemas/parameters/$defs/schema":                  false,
		"/components/schemas/headers/patternProperties/schema":         false,
	} {
		schemaStatement := lowerer.Ctx.Statements().At(reftable.DocumentPointer{Pointer: at})
		require.Equal(t, schemaast.FormObject, schemaStatement.Form, "%s is written", at)
		assert.Equal(t, want, carriedAt(lowerer.Ctx, schemaStatement.Schema), at)
	}
	jsonSchema := &oas3.JSONSchema[oas3.Referenceable]{}
	assert.False(t, carriedAt(lowerer.Ctx, StandaloneSchema(jsonSchema.GetSchema())), "a schema no binding places is held by none")
}

// fixedSet is the value set of string members.
func fixedSet(members ...string) admitted {
	values := make(map[string]kindSet, len(members))
	for _, member := range members {
		values[member] = kindString
	}
	return admitted{kinds: kindString, fixed: true, values: values}
}

// inlineEntryConjunct is a conjunct of an inline allOf entry admitting read.
func inlineEntryConjunct(read admitted) conjunct {
	return conjunct{entry: &allOfEntry{schema: &schemaast.NormalizedSchema{Schema: &schemaast.Schema{}}}, read: read}
}

// TestValueSetsIntersect_ASetAReferenceStatesIntersectsNothing pins that a
// value set a $ref conjunct's target states keeps inline sets sharing members
// from lowering to the Enum of them, the principal an inline set: that Enum is
// the inline sets' alone.
func TestValueSetsIntersect_ASetAReferenceStatesIntersectsNothing(t *testing.T) {
	t.Parallel()
	ref := conjunct{entry: &allOfEntry{schema: &schemaast.NormalizedSchema{Schema: &schemaast.Schema{
		Ref: &schemaast.Reference{Keyword: "$ref", Text: "#/components/schemas/T"},
	}}}, read: fixedSet("b", "c", "d")}
	conjuncts := []conjunct{inlineEntryConjunct(fixedSet("a", "b")), inlineEntryConjunct(fixedSet("b", "c")), ref}
	chooser := conjunctChooser{reader: &admissionReader{}}
	require.True(t, chooser.valueSetsIntersect(conjuncts[:2], fixedSet("b"), &conjuncts[0]), "the inline sets alone intersect")
	assert.False(t, chooser.valueSetsIntersect(conjuncts, fixedSet("b"), &conjuncts[0]))
}

// TestValueSetsIntersect_NoInlineSetIntersectsNothing pins that an intersection
// stating members, no inline conjunct stating a set, is no Enum of shared
// members: fewer than two sets share none.
func TestValueSetsIntersect_NoInlineSetIntersectsNothing(t *testing.T) {
	t.Parallel()
	conjuncts := []conjunct{{read: admitted{kinds: kindAny}}, inlineEntryConjunct(admitted{kinds: kindString})}
	assert.False(t, (conjunctChooser{reader: &admissionReader{}}).valueSetsIntersect(conjuncts, fixedSet("a"), &conjuncts[1]))
}

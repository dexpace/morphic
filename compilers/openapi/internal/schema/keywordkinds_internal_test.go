// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
)

// TestKeywordAppliesTo_ReadsEveryValueBoundAndTheContentVocabularyByItsKind
// holds each keyword annotation.Constraints and scalarEncoding read to a kind
// narrower than every kind, as the applies-to table reads it, so a bound the
// table reads as applying to every kind fails here.
func TestKeywordAppliesTo_ReadsEveryValueBoundAndTheContentVocabularyByItsKind(t *testing.T) {
	t.Parallel()
	for _, keyword := range slices.Concat(valueConstraintKeywords, contentKeywords) {
		kinds := typeformat.InstanceKindsKeywordAppliesTo(keyword, nil)
		assert.NotZero(t, kinds, keyword)
		assert.NotEqual(t, kindAny, kinds, keyword)
	}
	assert.Equal(t, kindAny, typeformat.InstanceKindsKeywordAppliesTo("description", nil))
	assert.Equal(t, kindString, typeformat.InstanceKindsKeywordAppliesTo("format", jsontext.Value(`"uuid"`)))
}

// TestBoundsFor_ReadsEachBoundForTheKindsItAppliesTo holds the table, the groups
// boundsFor maps kinds to and the groups annotation.Constraints reads to one
// another: each value bound is read by a reader of the kinds the table gives
// it, and by no reader of every other kind.
func TestBoundsFor_ReadsEachBoundForTheKindsItAppliesTo(t *testing.T) {
	t.Parallel()
	for _, keyword := range valueConstraintKeywords {
		literal := "2"
		if keyword == "pattern" {
			literal = "'^a'"
		}
		schemaObject := openapitest.SchemaFromYAML(t.Context(), t, keyword+": "+literal+"\n").GetSchema()
		kinds := typeformat.InstanceKindsKeywordAppliesTo(keyword, nil)
		read, _, _ := annotation.Constraints(StandaloneSchema(schemaObject), boundsFor(kinds), false, "/p", provenance.DocLocator{})
		assert.NotNil(t, read, keyword)
		unread, _, _ := annotation.Constraints(StandaloneSchema(schemaObject), boundsFor(everyKindButNull&^kinds), false, "/p", provenance.DocLocator{})
		assert.Nil(t, unread, keyword)
	}
}

// TestDeclaredInstanceTypes_ReadsTheTypesASchemaDeclares pins what a position
// reads bounds for: the kinds of the types it declares, null aside, so none
// where it declares null alone, and every kind but null where it declares none
// or a spelling no dialect defines.
func TestDeclaredInstanceTypes_ReadsTheTypesASchemaDeclares(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]kindSet{
		"description: d\n":                 everyKindButNull,
		"type: 'null'\n":                   0,
		"type: ['null']\n":                 0,
		"type: strin\n":                    everyKindButNull,
		"type: [string, 'null']\n":         kindString,
		"type: [integer, object]\n":        kindInteger | kindObject,
		"type: [number, array, boolean]\n": kindNumber | kindArray | kindBoolean,
	} {
		schemaObject := openapitest.SchemaFromYAML(t.Context(), t, body).GetSchema()
		assert.Equal(t, want, declaredInstanceTypes(StandaloneSchema(schemaObject)), body)
	}
}

// TestTypeKinds_ReadsOneListedType pins a variant's kinds: its type's, and
// every kind but null for a spelling no dialect defines.
func TestTypeKinds_ReadsOneListedType(t *testing.T) {
	t.Parallel()
	assert.Equal(t, kindString, kindsOfTypeNameOrAny("string"))
	assert.Equal(t, kindNumber, kindsOfTypeNameOrAny("number"))
	assert.Equal(t, everyKindButNull, kindsOfTypeNameOrAny("strin"))
}

// TestTaken_AKeywordTheTableDoesNotListAppliesToEveryKind pins the default of
// taken: a keyword applying to no kind in particular is read by every reader
// of a kind.
func TestTaken_AKeywordTheTableDoesNotListAppliesToEveryKind(t *testing.T) {
	t.Parallel()
	assert.True(t, taken(kindBoolean, "description"))
	assert.False(t, taken(kindString|kindObject, "minimum"))
	assert.True(t, taken(kindInteger, "minimum"))
}

// TestWritesBound_FindsABoundOnTheSchemaOrAnInlineEntry pins when a schema's
// bounds are read at all: a value or collection bound on the schema, on an inline
// entry or on an entry of a nested allOf counts, wherever the entry sits. One
// beside an entry's own $ref is that entry's, and does not.
func TestWritesBound_FindsABoundOnTheSchemaOrAnInlineEntry(t *testing.T) {
	t.Parallel()
	const obj = "{$ref: '#/components/schemas/Obj'}"
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec("    Obj: {type: object}\n"))
	for _, testCase := range []struct {
		name, body string
		want       bool
	}{
		{"no bound anywhere", "allOf: [" + obj + ", {properties: {a: {}}}]\n", false},
		{"a bound beside an entry's own $ref, the rest of that entry", "allOf: [{$ref: '#/components/schemas/Obj', minLength: 1}]\n", true},
		{"a value bound on the schema", "allOf: [" + obj + "]\nminLength: 1\n", true},
		{"a collection bound on the schema", "allOf: [" + obj + "]\nmaxItems: 2\n", true},
		{"a value bound on the first entry", "allOf: [{minimum: 1}, " + obj + "]\n", true},
		{"a value bound on a later entry", "allOf: [" + obj + ", {properties: {a: {}}}, {minLength: 1}]\n", true},
		{"a collection bound on a later entry", "allOf: [" + obj + ", {properties: {a: {}}}, {uniqueItems: true}]\n", true},
		{"a bound on an entry of a nested allOf", "allOf: [" + obj + ", {allOf: [{pattern: '^a'}]}]\n", true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			schemaObject := openapitest.SchemaFromYAML(t.Context(), t, testCase.body).GetSchema()
			assert.Equal(t, testCase.want, writesBound(lowerer.Ctx, StandaloneSchema(schemaObject)))
		})
	}
}

// TestBoundKinds_ReadsEachShapeWhole pins the kinds a bound beside each of
// budgetShapes is read by, each a thousand wide or long or 300 deep: a read of any size is
// decided, a null branch adds no kind, and a chain of dynamic references is read
// to the schema it expands to. A cycle of $refs and a $ref landing on no schema
// each admit every kind, as {} does, so neither cuts the read: Dangling admits
// every kind, and Mixed and All, which conjoin them with strings, a string.
func TestBoundKinds_ReadsEachShapeWhole(t *testing.T) {
	t.Parallel()
	serviceContext := servicectxtest.Context(t, openapitest.ComponentSpecVer("3.1.0", budgetShapes(1000)), servicectx.Policy{})
	for name, want := range map[string]kindSet{
		"AllOf": kindString, "AnyOf": kindString, "Nulls": kindString, "Trues": everyKindButNull, "D0": kindString,
		"Deep": kindString, "Dangling": everyKindButNull, "Mixed": kindString, "All": kindString,
	} {
		admission := admissionOf(serviceContext.Context, heldAt(serviceContext.Context, jsontext.Pointer("/components/schemas/"+name)))
		assert.Equal(t, want, admission.kinds, name)
	}
}

// budgetShapes declares the shapes TestBoundKinds_ReadsEachShapeWhole reads,
// each n wide or long, or deep to n levels or 300, which the load reads: entries and branches of each kind, null branches of
// each spelling, a chain of dynamic references, an inline allOf in an anyOf in
// an allOf whose levels each write a union too, and all of them at one
// position beside a $ref and a union of its own.
func budgetShapes(n int) string {
	kinds := []string{"{$ref: '#/components/schemas/Str'}", "{type: string}", "{description: d}", "true",
		"{$ref: '#/components/schemas/Nowhere'}", "{$ref: '#/components/schemas/Cyc'}"}
	nullKinds := []string{"{type: 'null'}", "{type: ['null']}", "{enum: [null]}", "{const: null}"}
	var mixed, nulls, chain strings.Builder
	for i := range n {
		mixed.WriteString(kinds[i%len(kinds)] + ", ")
		nulls.WriteString(nullKinds[i%len(nullKinds)] + ", ")
		fmt.Fprintf(&chain, "    D%d: {$dynamicAnchor: d%d, $dynamicRef: '#d%d'}\n", i, i, i+1)
	}
	deep := "{type: string}"
	for i := range min(n, 300) {
		if i%2 == 0 {
			deep = "{allOf: [" + deep + "], anyOf: [{type: string}]}"
		} else {
			deep = "{anyOf: [" + deep + ", {type: string}]}"
		}
	}
	refs := strings.Repeat("{$ref: '#/components/schemas/Str'}, ", n)
	return "    Str: {type: string}\n    Cyc: {$ref: '#/components/schemas/Cyc2'}\n    Cyc2: {$ref: '#/components/schemas/Cyc'}\n" +
		"    AllOf: {allOf: [" + refs + "]}\n    AnyOf: {anyOf: [" + refs + "]}\n" +
		"    Nulls: {anyOf: [{$ref: '#/components/schemas/Str'}, " + nulls.String() + "]}\n" +
		"    Trues: {allOf: [" + strings.Repeat("true, ", n) + "]}\n" +
		"    Dangling: {anyOf: [" + strings.Repeat("{$ref: '#/components/schemas/Nowhere'}, ", n) + "]}\n" +
		"    Mixed: {allOf: [" + mixed.String() + "]}\n" + chain.String() +
		fmt.Sprintf("    D%d: {$dynamicAnchor: d%d, type: string}\n", n, n) + "    Deep: " + deep + "\n" +
		"    All: {allOf: [{$ref: '#/components/schemas/Deep'}, {$ref: '#/components/schemas/Mixed'}, " +
		"{$ref: '#/components/schemas/D0'}], $ref: '#/components/schemas/Str', anyOf: [{$ref: '#/components/schemas/Nulls'}]}\n"
}

// TestBoundKinds_ACycleLeavesTheOwnTypeToDecide pins a bound beside a cycle of
// dynamic references or of $refs, or beside a $ref landing on no schema: each
// admits every kind and cuts no read, so the bound is read by the position's
// own type, every bound where it writes none.
func TestBoundKinds_ACycleLeavesTheOwnTypeToDecide(t *testing.T) {
	t.Parallel()
	serviceContext := servicectxtest.Context(t, openapitest.ComponentSpecVer("3.1.0", `    A: {$dynamicAnchor: a, $dynamicRef: '#b', minimum: 1}
    B: {$dynamicAnchor: b, $dynamicRef: '#a'}
    R: {allOf: [{$ref: '#/components/schemas/R'}], type: integer, minLength: 1}
    Dangling: {allOf: [{$ref: '#/components/schemas/Nowhere'}], minLength: 1}
`), servicectx.Policy{})
	for name, want := range map[string]kindSet{"A": everyKindButNull, "R": kindInteger, "Dangling": everyKindButNull} {
		schemaStatement := heldAt(serviceContext.Context, jsontext.Pointer("/components/schemas/"+name))
		assert.Equal(t, want, boundKinds(serviceContext.Context, schemaStatement.Schema), name)
	}
}

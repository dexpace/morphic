// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// emptyBeside is a spelling of `enum: []` beside another value set: where its
// one finding sits below the schema, and the key and value the other set
// is kept under.
type emptyBeside struct{ at, key, kept string }

// TestEmptyEnum_BesideASetIsTheClosedEmptyEnumOfItsValues holds `enum: []`
// beside `const: a` or `enum: [a]`, flat, on two entries, and one beside the
// allOf and the other on its entry, each in both orders: the empty enum lies
// within the other set, so the position is the closed empty Enum its values
// type, the node `{type: string, enum: []}` lowers to, keeping the other set
// verbatim under its conjunct's key, and the one finding is the empty enum's,
// where it is written (docs/compilers/openapi.md#enum-const).
func TestEmptyEnum_BesideASetIsTheClosedEmptyEnumOfItsValues(t *testing.T) {
	t.Parallel()
	equivalent, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {type: string, enum: []}\n"))
	want, ok := typeByName(equivalent, "S").(*ir.Enum)
	require.True(t, ok)
	for schema, testCase := range map[string]emptyBeside{
		"{enum: [], const: a}":                              {"", "openapi:const", `"a"`},
		"{const: a, enum: []}":                              {"", "openapi:const", `"a"`},
		"{allOf: [{enum: []}, {const: a}]}":                 {"/allOf/0", "openapi:const", `"a"`},
		"{allOf: [{const: a}, {enum: []}]}":                 {"/allOf/1", "openapi:const", `"a"`},
		"{const: a, allOf: [{enum: []}]}":                   {"/allOf/0", "openapi:const", `"a"`},
		"{allOf: [{enum: []}], const: a}":                   {"/allOf/0", "openapi:const", `"a"`},
		"{enum: [], allOf: [{const: a}]}":                   {"", "openapi:const", `"a"`},
		"{allOf: [{const: a}], enum: []}":                   {"", "openapi:const", `"a"`},
		"{allOf: [{enum: [], const: a}]}":                   {"/allOf/0", "openapi:const", `"a"`},
		"{allOf: [{const: a, enum: []}]}":                   {"/allOf/0", "openapi:const", `"a"`},
		"{allOf: [{enum: []}, {const: a}], description: d}": {"/allOf/0", "openapi:const", `"a"`},
		"{allOf: [{enum: []}, {enum: [a]}]}":                {"/allOf/0", "openapi:allOf/1", `{"enum": ["a"]}`},
		"{allOf: [{enum: [a]}, {enum: []}]}":                {"/allOf/1", "openapi:allOf/0", `{"enum": ["a"]}`},
		"{enum: [], allOf: [{enum: [a]}]}":                  {"", "openapi:allOf/0", `{"enum": ["a"]}`},
		"{allOf: [{enum: [a]}], enum: []}":                  {"", "openapi:allOf/0", `{"enum": ["a"]}`},
		"{enum: [a], allOf: [{enum: []}]}":                  {"/allOf/0", "openapi:enum", `["a"]`},
		"{allOf: [{enum: []}], enum: [a]}":                  {"/allOf/0", "openapi:enum", `["a"]`},
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+schema+"\n"))
		enum, ok := typeByName(doc, "S").(*ir.Enum)
		require.True(t, ok, "%s: got %T", schema, typeByName(doc, "S"))
		assert.Empty(t, cmp.Diff(want, enum, cmpopts.IgnoreFields(ir.TypeCommon{}, "Docs", "Unmodeled")), "%s (-want +got)", schema)
		require.Equal(t, []string{testCase.key}, unmodeledKeys(enum.Unmodeled), schema)
		assert.JSONEq(t, testCase.kept, string(enum.Unmodeled[testCase.key].Value), schema)
		require.Len(t, diags, 1, "%s: %+v", schema, diags)
		assert.Equal(t, diag.EmptyEnum, diags[0].Code, schema)
		assert.Equal(t, "/components/schemas/S"+testCase.at, string(diags[0].Provenance.Pointer), schema)
	}
}

// TestEmptyEnum_BesideAConstTypedByNoPrimitiveIsTheTopType holds `enum: []`
// beside a const a primitive types and one none does, flat and beside the
// allOf: the closed empty Enum is typed as a Literal of the value is, the top
// type for a list or an object, and keeps the const as written.
func TestEmptyEnum_BesideAConstTypedByNoPrimitiveIsTheTopType(t *testing.T) {
	t.Parallel()
	for schema, want := range map[string]ir.PrimitiveKind{
		"{enum: [], const: 1}":                   ir.PrimitiveNumber,
		"{allOf: [{enum: []}, {const: 1}]}":      ir.PrimitiveNumber,
		"{enum: [], const: true}":                ir.PrimitiveBool,
		"{enum: [], allOf: [{const: true}]}":     ir.PrimitiveBool,
		"{enum: [], const: [1]}":                 ir.PrimitiveAny,
		"{enum: [], allOf: [{const: [1]}]}":      ir.PrimitiveAny,
		"{const: [1], allOf: [{enum: []}]}":      ir.PrimitiveAny,
		"{allOf: [{const: {a: 1}}, {enum: []}]}": ir.PrimitiveAny,
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+schema+"\n"))
		enum, ok := typeByName(doc, "S").(*ir.Enum)
		require.True(t, ok, "%s: got %T", schema, typeByName(doc, "S"))
		assert.Equal(t, want, enum.ValueType, schema)
		assert.Empty(t, enum.Members, schema)
		assert.Equal(t, []string{"openapi:const"}, unmodeledKeys(enum.Unmodeled), schema)
		assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.EmptyEnum, ir.SeverityWarning), schema)
		assert.Len(t, diags, 1, "%s: %+v", schema, diags)
	}
}

// TestEmptyEnum_BesideSetsSharingNoneStaysApart holds `enum: []` beside sets
// that share no member among themselves: the empty enum is no one fact there,
// so every set is kept, the empty one included, under the warning that the
// conjuncts share no value.
func TestEmptyEnum_BesideSetsSharingNoneStaysApart(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Apart: {allOf: [{enum: []}, {enum: [a]}, {enum: [b]}]}\n"))
	enum, ok := typeByName(doc, "Apart").(*ir.Enum)
	require.True(t, ok, "got %T", typeByName(doc, "Apart"))
	assert.Empty(t, enum.Members)
	assert.ElementsMatch(t, []string{"openapi:allOf/0", "openapi:allOf/1", "openapi:allOf/2"}, unmodeledKeys(enum.Unmodeled))
	assert.Equal(t, []ir.Severity{ir.SeverityWarning}, severitiesAt(diags, diag.UnsatisfiableSchema, "/components/schemas/Apart"))
}

// emptyEnumTargets are the schemas an empty enum beside a $ref to them lies within,
// by name, each with the flat twin typing the closed empty Enum alike.
var emptyEnumTargets = map[string]struct{ body, equivalent string }{
	"S":  {"{type: string}", "{type: string, enum: []}"},
	"SE": {"{type: string, enum: [a, b]}", "{type: string, enum: []}"},
	"O":  {"{type: object, properties: {a: {type: string}}}", "{type: object, enum: []}"},
}

// TestEmptyEnum_BesideARefIsTheClosedEmptyEnumOfItsTarget holds `enum: []`
// beside a $ref to a schema stating a type or a set, on an entry in either
// order, beside the allOf and beside the $ref, either key first: the empty
// enum lies within the target, so the position is the closed empty Enum the
// target's values or type type, as the flat twin is, the target saying its
// own, so nothing is kept at the position, and the one finding is the empty
// enum's, where it is written (docs/compilers/openapi.md#enum-const).
func TestEmptyEnum_BesideARefIsTheClosedEmptyEnumOfItsTarget(t *testing.T) {
	t.Parallel()
	for name, target := range emptyEnumTargets {
		ref := "{$ref: '#/components/schemas/" + name + "'}"
		equivalent, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+target.equivalent+"\n"))
		want, ok := typeByName(equivalent, "S").(*ir.Enum)
		require.True(t, ok, name)
		for schema, at := range map[string]string{
			"{allOf: [" + ref + ", {enum: []}]}":                    "/allOf/1",
			"{allOf: [{enum: []}, " + ref + "]}":                    "/allOf/0",
			"{allOf: [" + ref + "], enum: []}":                      "",
			"{enum: [], allOf: [" + ref + "]}":                      "",
			"{$ref: '#/components/schemas/" + name + "', enum: []}": "",
			"{enum: [], $ref: '#/components/schemas/" + name + "'}": "",
		} {
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    "+name+": "+target.body+"\n    P: "+schema+"\n"))
			enum, ok := typeByName(doc, "P").(*ir.Enum)
			require.True(t, ok, "%s: got %T", schema, typeByName(doc, "P"))
			assert.Empty(t, cmp.Diff(want, enum, cmpopts.IgnoreFields(ir.TypeCommon{}, "ID", "Name", "Provenance")), "%s (-want +got)", schema)
			require.Len(t, diags, 1, "%s: %+v", schema, diags)
			assert.Equal(t, diag.EmptyEnum, diags[0].Code, schema)
			assert.Equal(t, "/components/schemas/P"+at, string(diags[0].Provenance.Pointer), schema)
		}
	}
}

// TestEmptyEnum_TheEntrySpellingLowersAsBesideTheAllOf holds the reproduction
// of GitHub #2066: an empty enum on an allOf entry beside a $ref to an object
// or a string lowers as the same enum beside the allOf does, the closed empty
// Enum keeping nothing, with the empty enum's warning alone, and an entry's
// enum with members is still chosen keeping the $ref it narrows.
func TestEmptyEnum_TheEntrySpellingLowersAsBesideTheAllOf(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    O: {type: object, properties: {a: {type: string}}}
    S: {type: string}
    EntryObj: {allOf: [{$ref: '#/components/schemas/O'}, {enum: []}]}
    WrapObj: {allOf: [{$ref: '#/components/schemas/O'}], enum: []}
    EntryStr: {allOf: [{$ref: '#/components/schemas/S'}, {enum: []}]}
    WrapStr: {allOf: [{$ref: '#/components/schemas/S'}], enum: []}
    EntryFull: {allOf: [{$ref: '#/components/schemas/S'}, {enum: [a]}]}
`))
	for _, pair := range [][2]string{{"EntryObj", "WrapObj"}, {"EntryStr", "WrapStr"}} {
		entry, ok := typeByName(doc, pair[0]).(*ir.Enum)
		require.True(t, ok, "%s: got %T", pair[0], typeByName(doc, pair[0]))
		wrap, ok := typeByName(doc, pair[1]).(*ir.Enum)
		require.True(t, ok, "%s: got %T", pair[1], typeByName(doc, pair[1]))
		assert.Empty(t, cmp.Diff(wrap, entry, cmpopts.IgnoreFields(ir.TypeCommon{}, "ID", "Name", "Provenance")), "%s (-want +got)", pair[0])
		assert.Empty(t, entry.Unmodeled, pair[0])
	}
	full, ok := typeByName(doc, "EntryFull").(*ir.Enum)
	require.True(t, ok, "got %T", typeByName(doc, "EntryFull"))
	assert.Len(t, full.Members, 1)
	assert.Equal(t, []string{"openapi:$ref"}, unmodeledKeys(full.Unmodeled))
	codes := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		codes = append(codes, diagnostic.Code)
	}
	assert.ElementsMatch(t, []string{diag.EmptyEnum, diag.EmptyEnum, diag.EmptyEnum, diag.EmptyEnum, diag.DegradedConstruct}, codes,
		"one empty-enum per empty enum, and the info for EntryFull's narrowed $ref alone")
}

// TestEmptyEnum_BesideARefStatingNoKindKeepsTheRef holds `enum: []` beside a
// $ref to a schema stating no kind, and to one naming nothing: the target
// says nothing the empty enum lies within, so the $ref is kept as written,
// with its own report.
func TestEmptyEnum_BesideARefStatingNoKindKeepsTheRef(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Any: {}
    P: {allOf: [{$ref: '#/components/schemas/Any'}, {enum: []}]}
    G: {allOf: [{$ref: '#/components/schemas/Missing'}, {enum: []}]}
`))
	for _, name := range []string{"P", "G"} {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		require.True(t, ok, "%s: got %T", name, typeByName(doc, name))
		assert.Equal(t, []string{"openapi:$ref"}, unmodeledKeys(enum.Unmodeled), name)
	}
	assert.NotEmpty(t, diagsAtPointer(diags, diag.DegradedConstruct, "/components/schemas/P/allOf/0"))
}

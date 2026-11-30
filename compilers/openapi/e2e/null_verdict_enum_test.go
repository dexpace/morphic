// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// nullTypedEnumSpec writes a `type` of null alone beside an enum listing other
// values: as a oneOf branch beside a $ref, with its twin writing the type
// alone, as an anyOf branch with the type as a list, and standing alone,
// listing null and not; and #619's reading of every other type as a control.
const nullTypedEnumSpec = `openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    X: {type: object, properties: {a: {type: string}}}
    P: {oneOf: [{$ref: '#/components/schemas/X'}, {type: 'null', enum: [null, a]}]}
    PTwin: {oneOf: [{$ref: '#/components/schemas/X'}, {type: 'null'}]}
    Q: {anyOf: [{$ref: '#/components/schemas/X'}, {type: ['null'], enum: [null, 1]}]}
    QTwin: {anyOf: [{$ref: '#/components/schemas/X'}, {type: ['null']}]}
    Alone: {type: 'null', enum: [null, a]}
    Nothing: {type: 'null', enum: [a]}
    Mixed: {type: string, enum: [a, 1]}
    Holder:
      type: object
      properties:
        p: {$ref: '#/components/schemas/P'}
        pTwin: {$ref: '#/components/schemas/PTwin'}
        q: {$ref: '#/components/schemas/Q'}
        qTwin: {$ref: '#/components/schemas/QTwin'}
        al: {$ref: '#/components/schemas/Alone'}
        no: {$ref: '#/components/schemas/Nothing'}
`

// TestNullVerdict_ATypeOfNullAloneDecidesOverItsEnum pins GitHub #1906's
// decision: a `type` of null alone decides over the enum beside it. Listing
// null, the schema admits null alone, so a union branch written so is the
// union's null, as its twin writing the type alone is, and a schema standing
// alone is the closed Enum with no member behind a nullable reference; not
// listing it, the schema admits nothing. Either way the members the type
// excludes are kept verbatim and reported: a lifted branch's under its entry
// key at the union's position, a schema's under openapi:enum, its info saying
// the type decides. Every other type keeps its members as written.
func TestNullVerdict_ATypeOfNullAloneDecidesOverItsEnum(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, nullTypedEnumSpec)
	openapitest.RequireNoErrorDiags(t, diags)
	properties := holderProperties(t, doc)
	for _, pair := range [][2]string{{"P", "PTwin"}, {"Q", "QTwin"}} {
		name, twin := pair[0], pair[1]
		alias, ok := doc.Types[componentID(name)].(*ir.Scalar)
		require.True(t, ok, "%s collapses to its $ref, the branch being the union's null", name)
		twinAlias, ok := doc.Types[componentID(twin)].(*ir.Scalar)
		require.True(t, ok, twin)
		assert.Equal(t, twinAlias.Base, alias.Base, "%s as %s", name, twin)
		assert.NotContains(t, alias.Unmodeled, "openapi:enum", "%s keeps the branch's enum under its entry key", name)
	}
	for _, tc := range []struct{ name, key, excluded string }{
		{"P", "openapi:oneOf/1", `"a"`}, {"Q", "openapi:anyOf/1", "1"},
	} {
		kept, ok := doc.Types[componentID(tc.name)].Common().Unmodeled[tc.key]
		require.True(t, ok, "%s keeps the lifted branch's enum under %s", tc.name, tc.key)
		assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason, tc.name)
		assert.Contains(t, string(kept.Value), tc.excluded, "%s: the member the type excludes is kept", tc.name)
	}
	assert.NotContains(t, doc.Types[componentID("X")].Common().Unmodeled, "openapi:enum", "the target keeps nothing of the branch")
	assert.Equal(t, nullOf(properties["pTwin"].Type), nullOf(properties["p"].Type))
	assert.Equal(t, nullOf(properties["qTwin"].Type), nullOf(properties["q"].Type))

	for _, tc := range []struct {
		name     string
		nullable bool
	}{{"Alone", true}, {"Nothing", false}} {
		enum, ok := doc.Types[componentID(tc.name)].(*ir.Enum)
		require.True(t, ok, tc.name)
		assert.True(t, enum.Closed, tc.name)
		assert.Empty(t, enum.Members, "%s: the type excludes every member but null", tc.name)
		require.Contains(t, enum.Unmodeled, "openapi:enum", tc.name)
		assert.Equal(t, ir.ReasonDegradedLowering, enum.Unmodeled["openapi:enum"].Reason, tc.name)
		assert.NotContains(t, enum.Unmodeled, "openapi:type", "%s: the type is read", tc.name)
		info := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/"+tc.name)
		assert.Contains(t, info, "decides over it, so this position is the null type", tc.name)
		assert.NotContains(t, info, "no home for enum", "%s: an Enum the null type is says what it keeps", tc.name)
	}
	assert.Equal(t, ir.TypeRef{Target: componentID("Alone"), Nullable: true}, properties["al"].Type)
	assert.Equal(t, ir.TypeRef{Target: componentID("Nothing")}, properties["no"].Type)

	for _, pointer := range []string{"/components/schemas/P/oneOf/1/enum/1", "/components/schemas/Q/anyOf/1/enum/1",
		"/components/schemas/Alone/enum/1", "/components/schemas/Nothing/enum/0"} {
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, pointer), "%s is reported", pointer)
	}

	mixed, ok := doc.Types[componentID("Mixed")].(*ir.Union)
	require.True(t, ok, "members of two kinds lower to a union of their literals")
	assert.Len(t, mixed.Variants, 2, "every other type lowers its members as written")
}

// repeatedNullSpec writes a null repeated in an enum: alone, beside a member,
// in a union of literals, at a property, on an allOf entry, at 3.0's
// nullable, and beside a type excluding null; and a repeated member as a
// control.
const repeatedNullSpec = `    E: {enum: [null, null]}
    F: {enum: [a, null, null]}
    Literals: {enum: [a, 1, null, null]}
    Entry: {allOf: [{enum: [b, null, null]}]}
    Excl: {type: string, enum: [a, null, null]}
    Same: {enum: [a, a]}
    Holder: {type: object, properties: {r: {enum: [null, null]}}}
`

// TestNullVerdict_ARepeatedNullIsReportedAsWhatHoldsIt pins GitHub #1903: a
// null repeated in an enum is reported as the reference admitting null once,
// not as an occurrence kept, at every position and at 3.0; where a keyword
// excludes null only the drop is reported; a repeated member is still kept.
func TestNullVerdict_ARepeatedNullIsReportedAsWhatHoldsIt(t *testing.T) {
	t.Parallel()
	_, diags := parseVerified(t, openapitest.ComponentSpec(repeatedNullSpec))
	_, diags30 := parseVerified(t, openapitest.ComponentSpecVer("3.0.3",
		"    N: {type: string, nullable: true, enum: [a, null, null]}\n"))
	for _, tc := range []struct {
		findings []ir.Diagnostic
		pointer  string
	}{
		{diags, "/components/schemas/E/enum/1"}, {diags, "/components/schemas/F/enum/2"},
		{diags, "/components/schemas/Literals/enum/3"}, {diags, "/components/schemas/Entry/allOf/0/enum/2"},
		{diags, "/components/schemas/Holder/properties/r/enum/1"}, {diags30, "/components/schemas/N/enum/2"},
	} {
		message := openapitest.DiagMessageAt(t, tc.findings, diag.DuplicateEnumValue, ir.SeverityWarning, tc.pointer)
		assert.Contains(t, message, "admits null once", tc.pointer)
		assert.NotContains(t, message, "kept", tc.pointer)
	}
	assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DuplicateEnumValue, "/components/schemas/Excl/enum/2"),
		"a null the type excludes is reported dropped alone")
	for _, pointer := range []string{"/components/schemas/Excl/enum/1", "/components/schemas/Excl/enum/2"} {
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, pointer), "%s is dropped", pointer)
	}
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DuplicateEnumValue, ir.SeverityWarning,
		"/components/schemas/Same/enum/1"), "every occurrence is kept", "a repeated member is kept")
}

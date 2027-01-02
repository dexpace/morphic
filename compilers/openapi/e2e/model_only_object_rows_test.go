// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestModelOnlyObject_TheBottomKeepsEachKeywordUnderItsOwnKey holds the
// closed Model with no member that kinds sharing none lower to: each keyword
// the position writes is kept under its plain key and each entry under its
// entry key, reported as admitting no instance.
func TestModelOnlyObject_TheBottomKeepsEachKeywordUnderItsOwnKey(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, admissionSpec("3.1.0", "",
		"B3: {type: object, properties: {b: {type: string}}, allOf: [{type: string, maxLength: 2}]}"))
	bottom := requireModelOf(t, doc, "B3")
	assert.Empty(t, bottom.Properties, "no member")
	assert.Equal(t, ir.AdditionalClosed, bottom.AdditionalPropertiesMode)
	for _, key := range []string{"openapi:type", "openapi:properties", "openapi:allOf/0"} {
		assert.Contains(t, bottom.Unmodeled, key)
	}
	assert.Equal(t, []ir.Severity{ir.SeverityWarning}, diagsAt(diags, diag.UnsatisfiableSchema, "/components/schemas/B3"))
}

// TestModelOnlyObject_ACutReadOfAnArrayIsAList holds an allOf of more array
// entries than the choice compares, each saying more than its kind: the kinds,
// read whole, are an array alone, so the position is a List keeping each
// conjunct verbatim, with one report at the position.
func TestModelOnlyObject_ACutReadOfAnArrayIsAList(t *testing.T) {
	t.Parallel()
	entries := strings.TrimSuffix(strings.Repeat("{type: array, minItems: 1}, ", 65), ", ")
	doc, diags := parseFull(t, admissionSpec("3.1.0", "", "L: {allOf: ["+entries+"]}"))
	list := openapitest.RequireKind[*ir.List](t, typeByName(doc, "L"), "got")
	assert.Len(t, list.Unmodeled, 65, "each conjunct is kept")
	for key, entry := range list.Unmodeled {
		assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, key)
	}
	assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, diag.DegradedConstruct, "/components/schemas/L"))
}

// petHierarchy is a discriminator hierarchy whose members compose its union:
// a cycle through oneOf.
const petHierarchy = `openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Pet:
      oneOf: [{$ref: '#/components/schemas/Cat'}, {$ref: '#/components/schemas/Dog'}]
      discriminator: {propertyName: kind}
    Cat: {allOf: [{$ref: '#/components/schemas/Pet'}, {properties: {kind: {type: string}, purrs: {type: boolean}}}]}
    Dog: {allOf: [{$ref: '#/components/schemas/Pet'}, {properties: {kind: {type: string}, barks: {type: boolean}}}]}
`

// TestModelOnlyObject_ACycleThroughAUnionComposesAsThePolicyReads holds the
// members of a discriminator hierarchy, each an allOf of the union and of
// properties naming no type: their kinds are those the kind-inference policy
// reads off the properties, an object, so under the default policy each
// composes a Model, and with the policy off, which reads no kind, neither is.
func TestModelOnlyObject_ACycleThroughAUnionComposesAsThePolicyReads(t *testing.T) {
	t.Parallel()
	on, _ := compileKindInference(t, "pets", petHierarchy, false)
	off, _ := compileKindInference(t, "pets", petHierarchy, true)
	for _, name := range []string{"Cat", "Dog"} {
		_, composed := typeByName(on, name).(*ir.Model)
		assert.True(t, composed, "%s composes under the default policy: got %T", name, typeByName(on, name))
		_, composedOff := typeByName(off, name).(*ir.Model)
		assert.False(t, composedOff, "%s is no Model with the policy off", name)
	}
}

// TestModelOnlyObject_AnUnreadableConstInATargetReadsAsTheTopType holds a $ref
// to a schema whose const no reading converts: the const is no conjunct of
// the reading, so the reference reads as the top type's kinds and the other
// conjunct decides, a string a use of the string and an object a Model.
func TestModelOnlyObject_AnUnreadableConstInATargetReadsAsTheTopType(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, admissionSpec("3.1.0", "",
		"T: {const: .nan}",
		"S: {allOf: [{$ref: '#/components/schemas/T'}, {type: string, maxLength: 3}]}",
		"O: {allOf: [{$ref: '#/components/schemas/T'}, {type: object, properties: {a: {type: string}}}]}",
	))
	requireScalarOver(t, doc, "S", ir.PrimitiveTypeID(ir.PrimitiveString))
	_, composed := typeByName(doc, "O").(*ir.Model)
	assert.True(t, composed, "the object decides: got %T", typeByName(doc, "O"))
}

// TestModelOnlyObject_AReferenceNamingNothingBesideAnIDKeepsTheID holds a
// $ref, a $dynamicRef and a $recursiveRef that lead nowhere, each beside an
// $id and a bound: each lowers as its twin without the reference does, the
// $id kept alike, the reference kept beside it.
func TestModelOnlyObject_AReferenceNamingNothingBesideAnIDKeepsTheID(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, "openapi: 3.1.0\njsonSchemaDialect: 'https://json-schema.org/draft/2019-09/schema'\n"+
		strings.TrimPrefix(admissionSpec("3.1.0", "",
			"Twin: {$id: 'https://x.example/twin', minLength: 2}",
			"Ref: {$id: 'https://x.example/ref', $ref: '#/components/schemas/Ghost', minLength: 2}",
			"Dynamic: {$id: 'https://x.example/dynamic', $dynamicRef: '#nothing', minLength: 2}",
			"Recursive: {$id: 'https://x.example/recursive', $recursiveRef: '#', minLength: 2}",
		), "openapi: 3.1.0\n"))
	twin := requireScalarOver(t, doc, "Twin", ir.PrimitiveTypeID(ir.PrimitiveAny))
	want := openapitest.RequireEntry(t, twin.Common().Unmodeled, "openapi:$id")
	for _, name := range []string{"Ref", "Dynamic", "Recursive"} {
		got := requireScalarOver(t, doc, name, ir.PrimitiveTypeID(ir.PrimitiveAny))
		assert.Equal(t, twin.Constraints, got.Constraints, name)
		id := openapitest.RequireEntry(t, got.Unmodeled, "openapi:$id")
		assert.Equal(t, want.Reason, id.Reason, name)
		assert.JSONEq(t, `"https://x.example/`+strings.ToLower(name)+`"`, string(id.Value), name)
		assert.Len(t, got.Unmodeled, 2, "%s keeps the $id and its reference: %v", name, got.Unmodeled)
	}
}

// TestModelOnlyObject_ValueSetsSharingNoMemberAdmitNothing holds two value sets
// the read shows share no member, in either order of the entries and with one
// beside the allOf: of one value type, the closed empty Enum of that type; of
// two, the closed Model with no member. Each is reported as admitting no
// instance.
func TestModelOnlyObject_ValueSetsSharingNoMemberAdmitNothing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a, b string
		enum bool
	}{{"[a]", "[b]", true}, {"[a]", "[1]", false}} {
		for _, spelling := range []string{
			"{allOf: [{enum: " + tc.a + "}, {enum: " + tc.b + "}]}",
			"{allOf: [{enum: " + tc.b + "}, {enum: " + tc.a + "}]}",
			"{enum: " + tc.a + ", allOf: [{enum: " + tc.b + "}]}",
			"{enum: " + tc.b + ", allOf: [{enum: " + tc.a + "}]}",
		} {
			doc, diags := parseFull(t, admissionSpec("3.1.0", "", "V: "+spelling))
			assert.Equal(t, []ir.Severity{ir.SeverityWarning},
				diagsAt(diags, diag.UnsatisfiableSchema, "/components/schemas/V"), spelling)
			if tc.enum {
				enum, ok := typeByName(doc, "V").(*ir.Enum)
				if assert.True(t, ok, "%s: got %T", spelling, typeByName(doc, "V")) {
					assert.Empty(t, enum.Members, spelling)
					assert.True(t, enum.Closed, spelling)
					assert.Equal(t, ir.PrimitiveString, enum.ValueType, spelling)
				}
				continue
			}
			model, ok := typeByName(doc, "V").(*ir.Model)
			if assert.True(t, ok, "%s: got %T", spelling, typeByName(doc, "V")) {
				assert.Empty(t, model.Properties, spelling)
				assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode, spelling)
			}
		}
	}
}

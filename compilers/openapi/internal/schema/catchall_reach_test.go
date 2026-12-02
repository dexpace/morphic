// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestCatchAllReach_WhatItRefusesOfComposedMembersIsSaid holds a closure over
// the members a composition brings
// (docs/compilers/openapi.md#additional-properties): a typed catch-all refusing
// a required member's type, or false refusing a required member, admits no
// instance, warned at the keyword; one refusing a member no conjunct requires
// draws the info; a closure refusing a name only an entry requires, declared
// nowhere and matching no pattern, warns too; a pattern is kept where a
// composed member matches it and is silent where none does; and a closed model
// a $ref brings, declaring no member another entry requires, draws one warning
// at the position.
func TestCatchAllReach_WhatItRefusesOfComposedMembersIsSaid(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    N: {type: object, properties: {n: {type: integer}}}
    Shut: {type: object, properties: {s: {type: string}}, additionalProperties: false}
    TypedRequired: {allOf: [{$ref: '#/components/schemas/N'}, {required: [n]}], additionalProperties: {type: string}}
    TypedOptional: {allOf: [{$ref: '#/components/schemas/N'}], additionalProperties: {type: string}}
    Undeclared: {allOf: [{$ref: '#/components/schemas/N'}, {required: [z]}], additionalProperties: false}
    Matched: {allOf: [{$ref: '#/components/schemas/N'}], patternProperties: {'^n': {type: integer}}}
    Unmatched: {allOf: [{$ref: '#/components/schemas/N'}], patternProperties: {'^q': {type: integer}}}
    ClosedTarget: {allOf: [{$ref: '#/components/schemas/Shut'}, {required: [t]}]}
    FalseRequired: {allOf: [{$ref: '#/components/schemas/N'}, {required: [n]}], additionalProperties: false}
    PatternMissed: {allOf: [{$ref: '#/components/schemas/N'}, {required: [z]}], additionalProperties: false, patternProperties: {'^q': {}}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, want := range map[string]struct {
		code, at string
		kept     string
	}{
		"TypedRequired": {diag.UnsatisfiableSchema, "/additionalProperties", "openapi:additionalProperties"},
		"TypedOptional": {diag.DegradedConstruct, "/additionalProperties", "openapi:additionalProperties"},
		"Undeclared":    {diag.UnsatisfiableSchema, "/additionalProperties", "openapi:additionalProperties"},
		"FalseRequired": {diag.UnsatisfiableSchema, "/additionalProperties", "openapi:additionalProperties"},
		"PatternMissed": {diag.UnsatisfiableSchema, "/additionalProperties", "openapi:additionalProperties"},
		"Matched":       {diag.DegradedConstruct, "/patternProperties", "openapi:patternProperties"},
	} {
		at := "/components/schemas/" + name + want.at
		assert.True(t, openapitest.HasDiagCodeAt(diags, want.code, at), "%s: %s at %s", name, want.code, at)
		assert.Contains(t, typeByName(doc, name).Common().Unmodeled, want.kept, name)
	}
	assert.NotContains(t, typeByName(doc, "Unmatched").Common().Unmodeled, "openapi:patternProperties",
		"a pattern no member matches is silent")
	assert.Empty(t, diagsAtPointer(diags, diag.DegradedConstruct, "/components/schemas/Unmatched/patternProperties"))
	closed := diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/ClosedTarget")
	require.Len(t, closed, 1, "the closed target refuses the member the entry requires")
	assert.Contains(t, closed[0].Message, "#/components/schemas/Shut")
	assert.Equal(t, ir.SeverityWarning, closed[0].Severity)
}

// TestUnionByKind_ATypeListBranchSplitsOverItsKinds holds a body beside a union
// of an object and a type list of a string and an integer: the body
// distributes by kind, the object branch's variant composing the members, and
// the type list's a Union of its kinds, the string holding the body's string
// bound and the integer its own primitive.
func TestUnionByKind_ATypeListBranchSplitsOverItsKinds(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Obj: {type: object, properties: {a: {type: string}}}
    U: {properties: {p: {type: string}}, minLength: 2, oneOf: [{$ref: '#/components/schemas/Obj'}, {type: [string, integer]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok, "U distributes by kind; got %T", typeByName(doc, "U"))
	require.Len(t, union.Variants, 2)
	split, ok := doc.Types[union.Variants[1].Type.Target].(*ir.Union)
	require.True(t, ok, "the type list's variant is a Union of its kinds; got %T", doc.Types[union.Variants[1].Type.Target])
	require.Len(t, split.Variants, 2)
	text, ok := doc.Types[split.Variants[0].Type.Target].(*ir.Scalar)
	require.True(t, ok, "the string kind holds the body's string bound")
	require.NotNil(t, text.Constraints)
	assert.Equal(t, int64(2), *text.Constraints.MinLength)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInteger), split.Variants[1].Type.Target, "no body keyword applies to the integer")
}

// TestUnionByKind_ATypeListHoldingAnObjectSplitsOverItsKinds holds a body
// naming no kind beside a union of a type list of an object and a string and
// an integer: the list's variant is a Union of its kinds, the object's a model
// composing the body's member over the list's own object, the string's the
// body's string bound over the list's own string, keeping its own bound, and
// the Union saying what the list says; the integer is its primitive. A $ref
// to the branch lowers it apart, read whole, keeping none of its bounds.
func TestUnionByKind_ATypeListHoldingAnObjectSplitsOverItsKinds(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    R: {$ref: '#/components/schemas/U/oneOf/0'}
    U:
      properties: {a: {type: string}}
      minLength: 3
      oneOf: [{type: [object, string], maxLength: 9, description: listed}, {type: integer}]
`))
	openapitest.RequireNoErrorDiags(t, diags)
	branch, ok := doc.Types["type/anonymous/components/schemas/U/oneOf/0"].(*ir.Union)
	require.True(t, ok, "the $ref'd branch lowers at its own pointer")
	assert.Empty(t, branch.Unmodeled, "and reads its bounds there")
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok, "U distributes by kind; got %T", typeByName(doc, "U"))
	require.Len(t, union.Variants, 2)
	assert.Empty(t, union.Unmodeled, "every keyword of the body has its kind's variant")
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInteger), union.Variants[1].Type.Target)
	split, ok := doc.Types[union.Variants[0].Type.Target].(*ir.Union)
	require.True(t, ok, "the type list's variant is a Union of its kinds; got %T", doc.Types[union.Variants[0].Type.Target])
	assert.Equal(t, "listed", split.Docs.Description, "the Union says what the list says")
	require.Len(t, split.Variants, 2)
	object, ok := doc.Types[split.Variants[0].Type.Target].(*ir.Model)
	require.True(t, ok, "the object kind composes the body; got %T", doc.Types[split.Variants[0].Type.Target])
	require.Len(t, object.Properties, 1)
	assert.Equal(t, "a", object.Properties[0].Name.Source)
	require.NotNil(t, object.Base, "over the list's own object")
	assert.Nil(t, object.Constraints, "the body's string bound is no object's")
	text, ok := doc.Types[split.Variants[1].Type.Target].(*ir.Scalar)
	require.True(t, ok, "the string kind holds the body's string bound")
	require.NotNil(t, text.Constraints)
	assert.Equal(t, int64(3), *text.Constraints.MinLength)
	require.NotNil(t, text.Base)
	own, ok := doc.Types[text.Base.Target].(*ir.Scalar)
	require.True(t, ok, "over the list's own string, which keeps its bound; got %T", doc.Types[text.Base.Target])
	require.NotNil(t, own.Constraints)
	assert.Equal(t, int64(9), *own.Constraints.MaxLength)
}

// TestUnionByKind_NoSourcePointerNamesATypesNode holds that the node a split
// type list lowers a type to, standing at /type/-/<index> beneath the
// variant's key, is named by no pointer the source writes: a $ref to it
// resolves to nothing, reported, at a component and a property alike
// (docs/ir/identity.md#the-id-grammar).
func TestUnionByKind_NoSourcePointerNamesATypesNode(t *testing.T) {
	t.Parallel()
	const typesNode = "'#/components/schemas/U/oneOf/0/type/-/0'"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    R: {$ref: `+typesNode+`}
    H: {type: object, properties: {r: {$ref: `+typesNode+`}}}
    U:
      properties: {a: {type: string}}
      minLength: 3
      oneOf: [{type: [object, string]}, {type: integer}]
`))
	require.Contains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/U/oneOf/0/type/-/0"), "the split stands its object there")
	for _, at := range []string{"/components/schemas/R", "/components/schemas/H/properties/r"} {
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnresolvedRef, at), "%s names nothing", at)
	}
	holder, ok := typeByName(doc, "H").(*ir.Model)
	require.True(t, ok)
	require.Len(t, holder.Properties, 1)
	assert.NotEqual(t, ir.TypeID("type/anonymous/components/schemas/U/oneOf/0/type/-/0"), holder.Properties[0].Type.Target,
		"no reference reaches the split's node")
}

// TestCatchAllReach_EveryBranchRefusedLeavesTheModel holds a union every
// branch of which requires a member the closure beside it refuses, beside the
// object or beside an allOf of it: the position is the closed model keeping
// the union, with one warning naming each branch and the members it requires
// (docs/compilers/openapi.md#union-beside-structure).
func TestCatchAllReach_EveryBranchRefusedLeavesTheModel(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Flat: {type: object, properties: {a: {type: string}}, additionalProperties: false, oneOf: [{required: [z]}, {required: [y]}]}
    Beside: {allOf: [{type: object, properties: {a: {type: string}}}], additionalProperties: false, oneOf: [{required: [z]}, {required: [y]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Flat", "Beside"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s is the closed model; got %T", name, typeByName(doc, name))
		assert.Equal(t, ir.ReasonDegradedLowering, model.Unmodeled["openapi:oneOf"].Reason, name)
		warned := diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name)
		require.Len(t, warned, 1, name)
		assert.Contains(t, warned[0].Message, "oneOf/0: z; oneOf/1: y", name)
	}
}

// TestUnionBeside_WhatAnEntryWritesStandsWithTheUnion holds what an inline
// allOf entry writes beside a union at the schema: its discriminator routes
// the union, its bound is the string branch's under the split by kind, and
// its type naming null leaves null alone beside a $ref to null
// (docs/compilers/openapi.md#union-beside-structure).
func TestUnionBeside_WhatAnEntryWritesStandsWithTheUnion(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Obj: {type: object, properties: {a: {type: string}}}
    Null: {type: 'null'}
    Routed: {allOf: [{discriminator: {propertyName: k}}], oneOf: [{$ref: '#/components/schemas/Obj'}]}
    Split: {allOf: [{minLength: 2}], properties: {p: {type: string}}, oneOf: [{$ref: '#/components/schemas/Obj'}, {type: string}]}
    NullLeft: {allOf: [{type: ['null']}], oneOf: [{$ref: '#/components/schemas/Null'}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	routed, ok := typeByName(doc, "Routed").(*ir.Union)
	require.True(t, ok, "Routed is its union; got %T", typeByName(doc, "Routed"))
	require.NotNil(t, routed.Discriminator)
	assert.Equal(t, "k", routed.Discriminator.PropertyName)

	split, ok := typeByName(doc, "Split").(*ir.Union)
	require.True(t, ok, "Split distributes by kind; got %T", typeByName(doc, "Split"))
	require.Len(t, split.Variants, 2)
	text, ok := doc.Types[split.Variants[1].Type.Target].(*ir.Scalar)
	require.True(t, ok, "the string kind holds the entry's bound")
	require.NotNil(t, text.Constraints)
	assert.Equal(t, int64(2), *text.Constraints.MinLength)
	assert.Empty(t, split.Unmodeled, "the bound is read, so nothing is kept")

	nullLeft, ok := typeByName(doc, "NullLeft").(*ir.Enum)
	require.True(t, ok, "NullLeft is null alone; got %T", typeByName(doc, "NullLeft"))
	assert.Empty(t, nullLeft.Members)
	assert.Contains(t, nullLeft.Unmodeled, "openapi:oneOf")
}

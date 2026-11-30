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

// TestClosureReach_WhatItRefusesOfComposedMembersIsSaid holds a closure over
// the members a composition brings (docs/compilers/openapi.md#additional-properties):
// a typed catch-all refusing a required member's type admits no instance,
// warned at the keyword; one refusing a member no conjunct requires draws the
// info; a closure refusing a name only an entry requires, declared nowhere,
// warns too; a pattern is kept where a composed member matches it and is
// silent where none does; and a closed model a $ref brings, declaring no
// member another entry requires, draws one warning at the position.
func TestClosureReach_WhatItRefusesOfComposedMembersIsSaid(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    N: {type: object, properties: {n: {type: integer}}}
    Shut: {type: object, properties: {s: {type: string}}, additionalProperties: false}
    TypedRequired: {allOf: [{$ref: '#/components/schemas/N'}, {required: [n]}], additionalProperties: {type: string}}
    TypedOptional: {allOf: [{$ref: '#/components/schemas/N'}], additionalProperties: {type: string}}
    Undeclared: {allOf: [{$ref: '#/components/schemas/N'}, {required: [z]}], additionalProperties: false}
    Matched: {allOf: [{$ref: '#/components/schemas/N'}], patternProperties: {'^n': {type: integer}}}
    Unmatched: {allOf: [{$ref: '#/components/schemas/N'}], patternProperties: {'^q': {type: integer}}}
    ClosedTarget: {allOf: [{$ref: '#/components/schemas/Shut'}, {required: [t]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, want := range map[string]struct {
		code, at string
		kept     string
	}{
		"TypedRequired": {diag.UnsatisfiableSchema, "/additionalProperties", "openapi:additionalProperties"},
		"TypedOptional": {diag.DegradedConstruct, "/additionalProperties", "openapi:additionalProperties"},
		"Undeclared":    {diag.UnsatisfiableSchema, "/additionalProperties", "openapi:additionalProperties"},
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

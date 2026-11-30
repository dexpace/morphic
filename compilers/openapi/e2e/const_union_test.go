// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// This file is a package-level suite, not a per-source-file test: it holds the
// compiler and pass.ConstUnions together to one lowering rule, so it has no
// single source file to pair with.
package e2e_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pass"
)

// TestStringConstUnion_NormalizesToItsEnumSpelling holds the union of string
// values the compiler keeps to the Enum pass.ConstUnions makes of it
// (docs/compilers/openapi.md#string-const-union): for consts, one-member enums,
// a branch of several values only the union names and a union of one value or
// of several, the one the same values written as an enum lower to, member for
// member, each holding what its branch says of its value. No branch type is
// left behind, and a union whose branch of several values another schema names
// or says something of them all, names a component or keeps a constraint
// stays.
func TestStringConstUnion_NormalizesToItsEnumSpelling(t *testing.T) {
	t.Parallel()
	doc, _ := parseCorpus(t, "string-const-union")
	got, diags := pass.ConstUnions{}.Run(t.Context(), doc)
	require.Empty(t, diags)
	spelled := compileComponentSpec(t, openapitest.ComponentSpec(`
    Color: {type: string, enum: [red, green]}
    Level: {type: string, enum: [low, high]}
    Tier: {type: string, enum: [free, pro, enterprise]}
    Direction: {type: string, enum: [up, down]}
    Compass: {type: string, enum: [north, south, east]}
`))

	said := map[string][]ir.EnumMember{
		"Color":     {{Docs: ir.Docs{Summary: "Red", Description: "The colour red."}}, {Deprecation: &ir.Deprecation{}}},
		"Level":     {{Docs: ir.Docs{Description: "Low."}}, {}},
		"Tier":      {{}, {}, {}},
		"Direction": {{}, {}},
		"Compass":   {{}, {}, {}},
	}
	for name, facts := range said {
		enum, ok := got.Types[componentID(name)].(*ir.Enum)
		require.True(t, ok, "%s is an enum", name)
		want, ok := spelled.Types[componentID(name)].(*ir.Enum)
		require.True(t, ok)
		assert.Equal(t, want.ValueType, enum.ValueType, name)
		assert.Equal(t, want.Closed, enum.Closed, name)
		require.Len(t, enum.Members, len(facts), name)
		for i, enumMember := range want.Members {
			enumMember.Docs, enumMember.Deprecation = facts[i].Docs, facts[i].Deprecation
			assert.Empty(t, cmp.Diff(enumMember, enum.Members[i]), "%s member %d", name, i)
		}
		assert.Equal(t, doc.Types[componentID(name)].Common().Provenance, enum.Provenance,
			"%s keeps the union's provenance", name)
	}

	for _, kept := range []string{"Size", "Fit", "Plan", "Shade", "Pinned"} {
		assert.Same(t, doc.Types[componentID(kept)], got.Types[componentID(kept)], "%s stays", kept)
	}
	for id := range got.Types {
		for _, name := range []string{"Color", "Level", "Tier", "Direction", "Compass"} {
			assert.False(t, strings.HasPrefix(string(id), string(componentID(name))+"/"),
				"%s's branch type %s is left behind", name, id)
		}
	}
}

// TestStringConstUnion_ABoundBesideTheSetFoldsIntoTheEnum pins a bound written
// beside a union of string consts: the compiled Union holds it, and
// pass.ConstUnions folds the union into the Enum its enum spelling is, the
// bound in the Enum's Constraints (GitHub #2004), as the enum spelling's Enum
// holds it. Neither carrier holds it, each leaving it to the node it names
// (docs/compilers/openapi.md#string-const-union, GitHub #1924, #1988).
func TestStringConstUnion_ABoundBesideTheSetFoldsIntoTheEnum(t *testing.T) {
	t.Parallel()
	doc := compileComponentSpec(t, openapitest.ComponentSpec(`
    Union: {oneOf: [{const: a}, {const: bb}], maxLength: 1}
    Enum: {type: string, enum: [a, bb], maxLength: 1}
    H:
      type: object
      properties:
        u: {oneOf: [{const: a}, {const: bb}], maxLength: 1}
        e: {type: string, enum: [a, bb], maxLength: 1}
`))
	want := &ir.Constraints{MaxLength: new(int64(1))}
	for _, id := range []ir.TypeID{componentID("Union"), "type/anonymous/components/schemas/H/properties/u"} {
		union, ok := doc.Types[id].(*ir.Union)
		require.True(t, ok, "%s compiles to a union, got %T", id, doc.Types[id])
		assert.Equal(t, want, union.Constraints, id)
	}
	got, diags := pass.ConstUnions{}.Run(t.Context(), doc)
	require.Empty(t, diags)

	for _, id := range []ir.TypeID{componentID("Union"), "type/anonymous/components/schemas/H/properties/u"} {
		enum, ok := got.Types[id].(*ir.Enum)
		require.True(t, ok, "%s folds into an enum, got %T", id, got.Types[id])
		assert.Equal(t, ir.PrimitiveString, enum.ValueType, id)
		require.Len(t, enum.Members, 2, id)
		assert.Equal(t, []string{"a", "bb"}, []string{enum.Members[0].Value.String, enum.Members[1].Value.String}, id)
		assert.Equal(t, want, enum.Constraints, id)
		assert.Empty(t, enum.Unmodeled, id)
	}
	for _, id := range []ir.TypeID{componentID("Enum"), "type/anonymous/components/schemas/H/properties/e"} {
		enum, ok := got.Types[id].(*ir.Enum)
		require.True(t, ok, "%s is an enum, got %T", id, got.Types[id])
		assert.Equal(t, want, enum.Constraints, id)
		assert.Empty(t, enum.Unmodeled, id)
	}
	model, ok := typeByName(got, "H").(*ir.Model)
	require.True(t, ok)
	for _, wire := range []string{"u", "e"} {
		property, ok := propertyByWire(model, wire)
		require.True(t, ok)
		assert.Nil(t, property.Constraints, wire)
	}
}

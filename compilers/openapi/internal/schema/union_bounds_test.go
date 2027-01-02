// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestUnionBounds_ClosedValueSetVariantsRefusedOrAdmittedByConstraints verifies
// that a closed union whose variants are all closed finite value sets warns
// openapi/unsatisfiable-schema when its own constraints refuse every variant
// value, and stays quiet when any variant admits a value or bounds are crossed.
func TestUnionBounds_ClosedValueSetVariantsRefusedOrAdmittedByConstraints(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name              string
		schemas           string
		wantUnsatisfiable bool
	}{
		{
			name: "literal_variants_all_refused",
			schemas: `    First: {const: "a"}
    Second: {const: "bb"}
    Target:
      minLength: 5
      oneOf:
        - {$ref: '#/components/schemas/First'}
        - {$ref: '#/components/schemas/Second'}
`,
			wantUnsatisfiable: true,
		},
		{
			name: "closed_enum_variants_all_refused",
			schemas: `    First: {enum: ["a", "bb"]}
    Second: {enum: ["c", "dd"]}
    Target:
      minLength: 5
      oneOf:
        - {$ref: '#/components/schemas/First'}
        - {$ref: '#/components/schemas/Second'}
`,
			wantUnsatisfiable: true,
		},
		{
			name: "closed_enum_variant_admits_member",
			schemas: `    First: {enum: ["a", "longenough"]}
    Second: {enum: ["c"]}
    Target:
      minLength: 5
      oneOf:
        - {$ref: '#/components/schemas/First'}
        - {$ref: '#/components/schemas/Second'}
`,
			wantUnsatisfiable: false,
		},
		{
			name: "nullable_variant_admits_null",
			schemas: `    First: {enum: ["a", null]}
    Second: {const: "bb"}
    Target:
      minLength: 5
      oneOf:
        - {$ref: '#/components/schemas/First'}
        - {$ref: '#/components/schemas/Second'}
`,
			wantUnsatisfiable: false,
		},
		{
			name: "crossed_bounds_deferred_to_validate",
			schemas: `    First: {const: "a"}
    Second: {const: "bb"}
    Target:
      minLength: 10
      maxLength: 5
      oneOf:
        - {$ref: '#/components/schemas/First'}
        - {$ref: '#/components/schemas/Second'}
`,
			wantUnsatisfiable: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", tc.schemas))
			_, isUnion := typeByName(doc, "Target").(*ir.Union)
			require.True(t, isUnion, "Target should lower as *ir.Union")
			unsatPointers := openapitest.PointersOf(diags, diag.UnsatisfiableSchema)
			if tc.wantUnsatisfiable {
				assert.Contains(t, unsatPointers, jsontext.Pointer("/components/schemas/Target"))
				return
			}
			assert.NotContains(t, unsatPointers, jsontext.Pointer("/components/schemas/Target"))
		})
	}
}

// TestValueSetFilter_AllMembersRefusedDerivesFallbackValueType verifies that a
// filtered union of value sets with zero admitted members keeps the homogeneous
// primitive kind of its refused members, honours a declared type, and falls
// back to any when untyped refused members mix scalar kinds.
func TestValueSetFilter_AllMembersRefusedDerivesFallbackValueType(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", `    Homogeneous:
      minLength: 5
      oneOf:
        - {const: "a"}
        - {const: "bb"}
    KindFiltered:
      type: string
      anyOf:
        - {const: 1}
        - {const: true}
    Heterogeneous:
      minLength: 5
      minimum: 10
      anyOf:
        - {const: 1}
        - {const: "a"}
`)
	doc, _ := parseFull(t, spec)

	homogeneous := openapitest.RequireKind[*ir.Enum](t, typeByName(doc, "Homogeneous"), "Homogeneous should lower as *ir.Enum")
	assert.Empty(t, homogeneous.Members)
	assert.Equal(t, ir.PrimitiveString, homogeneous.ValueType)

	kindFiltered := openapitest.RequireKind[*ir.Enum](t, typeByName(doc, "KindFiltered"),
		"KindFiltered should lower as *ir.Enum")
	assert.Empty(t, kindFiltered.Members)
	assert.Equal(t, ir.PrimitiveString, kindFiltered.ValueType)

	heterogeneous := openapitest.RequireKind[*ir.Enum](t, typeByName(doc, "Heterogeneous"),
		"Heterogeneous should lower as *ir.Enum")
	assert.Empty(t, heterogeneous.Members)
	assert.Equal(t, ir.PrimitiveAny, heterogeneous.ValueType)
}

// TestEntryDiscriminator_DisagreeingAgreeingAndOuterPrecedence verifies that
// disagreeing inline allOf discriminators leave neither chosen identically in
// either order, agreeing inline discriminators choose one without duplicate
// warnings, and an outer discriminator reports holding the keyword itself.
func TestEntryDiscriminator_DisagreeingAgreeingAndOuterPrecedence(t *testing.T) {
	t.Parallel()
	forwardSpec := openapitest.ComponentSpecVer("3.1.0", `    Model:
      allOf:
        - type: object
          discriminator: {propertyName: kind}
          properties: {kind: {type: string}}
        - type: object
          discriminator: {propertyName: tag}
          properties: {tag: {type: string}}
`)
	reverseSpec := openapitest.ComponentSpecVer("3.1.0", `    Model:
      allOf:
        - type: object
          discriminator: {propertyName: tag}
          properties: {tag: {type: string}}
        - type: object
          discriminator: {propertyName: kind}
          properties: {kind: {type: string}}
`)
	forwardDoc, _ := parseFull(t, forwardSpec)
	reverseDoc, _ := parseFull(t, reverseSpec)
	forwardModel := openapitest.RequireKind[*ir.Model](t, typeByName(forwardDoc, "Model"))
	reverseModel := openapitest.RequireKind[*ir.Model](t, typeByName(reverseDoc, "Model"))
	assert.Nil(t, forwardModel.Discriminator)
	assert.Nil(t, reverseModel.Discriminator)
	assert.Len(t, forwardModel.Unmodeled, 2)
	assert.Len(t, reverseModel.Unmodeled, 2)

	agreeingSpec := openapitest.ComponentSpecVer("3.1.0", `    Model:
      allOf:
        - type: object
          discriminator: {propertyName: kind}
          properties: {kind: {type: string}}
        - type: object
          discriminator: {propertyName: kind}
          properties: {extra: {type: string}}
`)
	agreeingDoc, agreeingDiags := parseFull(t, agreeingSpec)
	agreeingModel := openapitest.RequireKind[*ir.Model](t, typeByName(agreeingDoc, "Model"))
	require.NotNil(t, agreeingModel.Discriminator)
	assert.NotEmpty(t, agreeingModel.Discriminator.Property)
	assert.Empty(t, openapitest.PointersOf(agreeingDiags, diag.DegradedConstruct))

	outerSpec := openapitest.ComponentSpecVer("3.1.0", `    Model:
      type: object
      discriminator: {propertyName: kind}
      properties: {kind: {type: string}}
      allOf:
        - type: object
          discriminator: {propertyName: tag}
          properties: {tag: {type: string}}
`)
	outerDoc, outerDiags := parseFull(t, outerSpec)
	outerModel := openapitest.RequireKind[*ir.Model](t, typeByName(outerDoc, "Model"))
	require.NotNil(t, outerModel.Discriminator)
	assert.NotEmpty(t, outerModel.Discriminator.Property)
	foundNodeReason := false
	for _, diagnostic := range outerDiags {
		if strings.Contains(diagnostic.Message, "the node this allOf lowered to already holds a keyword") {
			foundNodeReason = true
		}
	}
	assert.True(t, foundNodeReason, "expected node-holds-keyword wording in diagnostics: %+v", outerDiags)
}

// TestEnum_MalformedExclusiveBoundSkipsRedundantRead verifies that a malformed
// boolean exclusiveMinimum on a 3.1 enum emits only invalid-exclusive-bound
// without a secondary degraded-construct or unmodeled-construct diagnostic.
func TestEnum_MalformedExclusiveBoundSkipsRedundantRead(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", `    Count:
      type: number
      enum: [1, 2]
      exclusiveMinimum: true
`)
	_, diags := parseFull(t, spec)
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/Count/exclusiveMinimum"},
		openapitest.PointersOf(diags, diag.InvalidExclusiveBound))
	assert.Empty(t, openapitest.PointersOf(diags, diag.DegradedConstruct))
	assert.Empty(t, openapitest.PointersOf(diags, diag.UnmodeledConstruct))
}

// TestAllOf_NonObjectBesideFalseSchemaLowersAsBottom verifies that a non-object
// schema conjoined with an inline false entry lowers to the closed empty bottom
// model with unsatisfiable-schema and false-schema diagnostics alone.
func TestAllOf_NonObjectBesideFalseSchemaLowersAsBottom(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", `    Impossible:
      allOf:
        - {type: string}
        - false
`)
	doc, diags := parseFull(t, spec)
	model := openapitest.RequireKind[*ir.Model](t, typeByName(doc, "Impossible"),
		"Impossible should lower as closed empty bottom *ir.Model")
	assert.Empty(t, model.Properties)
	assert.Contains(t, openapitest.PointersOf(diags, diag.UnsatisfiableSchema), jsontext.Pointer("/components/schemas/Impossible"))
	assert.Contains(t, openapitest.PointersOf(diags, diag.FalseSchema), jsontext.Pointer("/components/schemas/Impossible/allOf/1"))
	assert.Empty(t, openapitest.PointersOf(diags, diag.DegradedConstruct))
}

// TestDiscriminatorRoutes_ConstrainedStringTagRefusesComponentName verifies
// that a subtype whose tag property carries a string constraint or formatted
// string primitive refusing its component name moves that route to
// DecodeOnlyRoutes and marks the base discriminator inferred, while a
// non-string object tag stays routed.
func TestDiscriminatorRoutes_ConstrainedStringTagRefusesComponentName(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", `    Pet:
      type: object
      discriminator: {propertyName: kind}
      properties: {kind: {type: string}}
      required: [kind]
    Dog:
      allOf:
        - {$ref: '#/components/schemas/Pet'}
        - type: object
          properties:
            kind: {type: string, pattern: '^pet_'}
    Cat:
      allOf:
        - {$ref: '#/components/schemas/Pet'}
        - type: object
          properties:
            kind: {type: string, format: uuid}
    Fish:
      allOf:
        - {$ref: '#/components/schemas/Pet'}
        - type: object
          properties:
            kind: {type: object, properties: {code: {type: string}}}
`)
	doc, _ := parseFull(t, spec)
	pet := openapitest.RequireKind[*ir.Model](t, typeByName(doc, "Pet"))
	require.NotNil(t, pet.Discriminator)
	assert.Equal(t, map[string]ir.TypeID{
		"Pet":  componentID("Pet"),
		"Fish": componentID("Fish"),
	}, pet.Discriminator.Mapping)
	assert.Equal(t, map[string]ir.TypeID{
		"Dog": componentID("Dog"),
		"Cat": componentID("Cat"),
	}, pet.Discriminator.DecodeOnlyRoutes)
	assert.Equal(t, ir.Inferred("discriminator-inference"), pet.Provenance.Inferred)
}

// TestPatternCache_ReserveBudgetIsDeclarationOrderIndependent verifies that more
// large patterns than DefaultPatternCompileBudget admits lower identically and
// emit the same unsatisfiable-schema findings regardless of declaration order.
func TestPatternCache_ReserveBudgetIsDeclarationOrderIndependent(t *testing.T) {
	t.Parallel()
	const count = 24
	largeBody := strings.Repeat("a{900}", 15)
	buildSpec := func(reverse bool) string {
		var builder strings.Builder
		for step := range count {
			index := step
			if reverse {
				index = count - 1 - step
			}
			pattern := fmt.Sprintf("^p%02d%s$", index, largeBody)
			fmt.Fprintf(&builder, "    S%02d:\n      type: string\n      pattern: %q\n      enum: [\"x\"]\n", index, pattern)
		}
		return openapitest.ComponentSpecVer("3.1.0", builder.String())
	}
	forwardDoc, forwardDiags := parseFull(t, buildSpec(false))
	reverseDoc, reverseDiags := parseFull(t, buildSpec(true))
	assert.Empty(t, cmp.Diff(forwardDoc.Types, reverseDoc.Types, cmpopts.IgnoreFields(ir.Provenance{}, "Position")),
		"pattern admission should not depend on declaration order (-want +got)")
	forwardUnsat := openapitest.PointersOf(forwardDiags, diag.UnsatisfiableSchema)
	reverseUnsat := openapitest.PointersOf(reverseDiags, diag.UnsatisfiableSchema)
	slices.Sort(forwardUnsat)
	slices.Sort(reverseUnsat)
	assert.NotEmpty(t, forwardUnsat, "budget-admitted patterns should flag refused enum members")
	assert.Empty(t, cmp.Diff(forwardUnsat, reverseUnsat), "unsatisfiable pointers should match across declaration orders (-want +got)")
}

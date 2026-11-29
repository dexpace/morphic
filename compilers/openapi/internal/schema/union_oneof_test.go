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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

func TestOneOf_WithDiscriminator(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Cat:
      type: object
      properties:
        petType: {type: string}
    Dog:
      type: object
      properties:
        petType: {type: string}
    Pet:
      oneOf:
        - {$ref: "#/components/schemas/Cat"}
        - {$ref: "#/components/schemas/Dog"}
      discriminator:
        propertyName: petType
        mapping:
          cat: "#/components/schemas/Cat"
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	pet, ok := doc.Types[componentID("Pet")].(*ir.Union)
	require.True(t, ok, "Pet should be a union")
	assert.True(t, pet.Exclusive, "oneOf is exclusive")
	assert.True(t, pet.WireTagged, "the discriminator's tag property names the variant (docs/ir/unions.md)")
	require.Len(t, pet.Variants, 2, "both variants present")
	require.NotNil(t, pet.Discriminator)
	assert.Equal(t, "petType", pet.Discriminator.PropertyName)
	assert.Equal(t, map[string]ir.TypeID{"cat": "type/openapi/components/schemas/Cat", "Dog": "type/openapi/components/schemas/Dog"},
		pet.Discriminator.Mapping, "the mapping holds the route it implies to the variant it leaves out")
}

func TestAnyOf_IsNonExclusiveUnion(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    U:
      anyOf:
        - {type: string}
        - {type: integer}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := doc.Types[componentID("U")].(*ir.Union)
	require.True(t, ok, "U should be a union")
	assert.False(t, union.Exclusive, "anyOf is non-exclusive")
	assert.False(t, union.WireTagged, "with no discriminator, validation infers the variant")
	require.Len(t, union.Variants, 2)
}

func TestOneOf_NullVariantCollapses(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        p:
          oneOf:
            - {type: string}
            - {type: "null"}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := doc.Types[componentID("S")].(*ir.Model)
	require.True(t, ok)
	require.Len(t, model.Properties, 1)
	assert.Equal(t, ir.TypeRef{Target: "type/primitive/string", Nullable: true}, model.Properties[0].Type)
	for id, def := range doc.Types {
		_, isUnion := def.(*ir.Union)
		assert.False(t, isUnion, "null-variant oneOf must not produce a union node: %s", id)
	}
}

func TestOneOf_ThreeVariantsWithNullStripsNullLiftsNullable(t *testing.T) {
	t.Parallel()
	// A oneOf with two non-null branches plus a null branch stays a Union of the
	// two non-null variants (the null branch is NOT emitted as an `any` variant),
	// and the enclosing ref becomes Nullable.
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        p:
          oneOf:
            - {type: string}
            - {type: integer}
            - {type: "null"}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := doc.Types[componentID("S")].(*ir.Model)
	require.Len(t, model.Properties, 1)
	ref := model.Properties[0].Type
	assert.True(t, ref.Nullable, "the null branch lifts onto the enclosing ref")

	union, ok := doc.Types[ref.Target].(*ir.Union)
	require.True(t, ok, "the non-null branches form a Union")
	require.Len(t, union.Variants, 2, "the null branch is stripped, not emitted as a variant")
	for _, variant := range union.Variants {
		assert.NotEqual(t, ir.TypeID("type/primitive/any"), variant.Type.Target,
			"no variant degraded to any")
	}
}

func TestAnyOf_ThreeVariantsWithNull(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    N:
      anyOf:
        - {type: string}
        - {type: integer}
        - {type: 'null'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	union := typeByName(doc, "N").(*ir.Union)
	assert.Len(t, union.Variants, 2, "null branch stripped from variants")
	assert.False(t, union.Exclusive, "anyOf is not exclusive")
}

// TestOneOf_CoDeclaredCompositionDistributes is the regression from
// reference-learnings §B11: an allOf composition co-declared with a oneOf used
// to survive while the union was dropped to Unmodeled. Both must survive, and
// the shape that says so is a Union whose every variant carries the composition
// — `Base ∧ (A | B)` written as `(Base ∧ A) | (Base ∧ B)`.
func TestOneOf_CoDeclaredCompositionDistributes(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Base: {type: object, properties: {id: {type: string}}}
    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    Combo:
      allOf: [{$ref: '#/components/schemas/Base'}]
      oneOf:
        - {$ref: '#/components/schemas/A'}
        - {$ref: '#/components/schemas/B'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	union, ok := typeByName(doc, "Combo").(*ir.Union)
	require.True(t, ok, "the union is the schema's value, not a preserved sibling")
	assert.True(t, union.Exclusive, "oneOf stays exclusive")
	require.Len(t, union.Variants, 2)
	assert.Empty(t, union.Unmodeled, "distribution loses nothing, so nothing is kept verbatim")

	for i, branch := range []string{"A", "B"} {
		model := doc.Types[union.Variants[i].Type.Target].(*ir.Model)
		require.NotNil(t, model.Base, "the enclosing allOf's sole $ref stays Base (docs/compilers/openapi.md#allof-classification)")
		assert.Equal(t, componentID("Base"), model.Base.Target)
		require.Len(t, model.Mixins, 1, "the branch joins as a mixin, the composition already having a base")
		assert.Equal(t, componentID(branch), model.Mixins[0].Target)
		assert.Equal(t, ir.CanonicalWords(branch), union.Variants[i].Name.Hint,
			"the variant is named after its branch, in the neutral words every name channel carries")
	}
	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.CompositionLowering, ir.SeverityInfo),
		"the reshaping is reported once; got %+v", diags)
}

// TestAnyOf_CoDeclaredPropertiesDistributeAsBase covers the other classification
// arm: with no enclosing composition to take Base, the branch takes it, and an
// anyOf stays non-exclusive through distribution.
func TestAnyOf_CoDeclaredPropertiesDistributeAsBase(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    Combo:
      type: object
      required: [kind]
      additionalProperties: false
      properties: {kind: {type: string}}
      anyOf:
        - {$ref: '#/components/schemas/A'}
        - {$ref: '#/components/schemas/B'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	union, ok := typeByName(doc, "Combo").(*ir.Union)
	require.True(t, ok)
	assert.False(t, union.Exclusive, "anyOf stays non-exclusive")
	require.Len(t, union.Variants, 2)

	model := doc.Types[union.Variants[0].Type.Target].(*ir.Model)
	require.NotNil(t, model.Base, "with nothing composed yet, the branch becomes Base")
	assert.Equal(t, componentID("A"), model.Base.Target)
	assert.Empty(t, model.Mixins)
	require.Len(t, model.Properties, 1, "the body's own properties ride on every variant")
	assert.Equal(t, "kind", model.Properties[0].WireName)
	assert.True(t, model.Properties[0].Required, "so does its required list")
	assert.Equal(t, ir.AdditionalClosed, model.Additional, "and its openness")
}

// TestOneOf_CoDeclaredVariantNotStolenByRefToBranch is the regression for the
// pointer collision: the composed variants used to be interned at the branch
// pointers, which a $ref elsewhere in the document denotes too. Whichever
// lowered first took the pointer, so an unrelated reference could leave one
// variant a bare alias of its branch while its siblings carried the body — the
// disagreement docs/ir/models.md#composition-beside-a-union forbids, decided by
// declaration order.
func TestOneOf_CoDeclaredVariantNotStolenByRefToBranch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		branch        int
		outsiderFirst bool
	}{
		{"outsider declared first", 0, true},
		{"outsider declared last", 0, false},
		{"ref to the second branch", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, comboRefStealSpec(tc.branch, tc.outsiderFirst))
			openapitest.RequireNoErrorDiags(t, diags)

			union, ok := typeByName(doc, "Combo").(*ir.Union)
			require.True(t, ok)
			require.Len(t, union.Variants, 2)
			for i, branch := range []string{"A", "B"} {
				model, ok := doc.Types[union.Variants[i].Type.Target].(*ir.Model)
				require.True(t, ok, "variant %d keeps the composed body", i)
				require.NotNil(t, model.Base)
				assert.Equal(t, componentID("Base"), model.Base.Target)
				require.Len(t, model.Mixins, 1)
				assert.Equal(t, componentID(branch), model.Mixins[0].Target)
			}

			// The outside reference gets the branch schema, which is what its
			// pointer names — never the conjunction the variant stands for.
			outsider, ok := typeByName(doc, "Outsider").(*ir.Model)
			require.True(t, ok)
			require.Len(t, outsider.Properties, 1)
			assert.Equal(t, componentID([]string{"A", "B"}[tc.branch]), useTargetOf(t, doc.Types[outsider.Properties[0].Type.Target]),
				"the branch pointer hoists the node a use of the branch's target owns")
		})
	}
}

// TestOneOf_CoDeclaredDistributionIsOrderIndependent states the property over
// the whole compiled document: the same components in two declaration orders
// compile to the same IR. Each case permutes a site the distribution shares
// with something outside it: an outside $ref aimed at either union branch, and
// the discriminated base whose route keeps the schema its subtype.
//
// These cases permute only components that emit no diagnostics, since
// diagnostics are appended in traversal order and so differ in order even when
// they match. The registry is also compared on its own, with nothing excluded.
func TestOneOf_CoDeclaredDistributionIsOrderIndependent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// spec writes the document with the permuted component declared first.
		spec func(first bool) string
	}{
		{"outside ref at the first branch", func(f bool) string { return comboRefStealSpec(0, f) }},
		{"outside ref at the second branch", func(f bool) string { return comboRefStealSpec(1, f) }},
		{"discriminated base", comboDiscriminatedSpec},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			first, diags := parseFull(t, tc.spec(true))
			openapitest.RequireNoErrorDiags(t, diags)
			last, diags := parseFull(t, tc.spec(false))
			openapitest.RequireNoErrorDiags(t, diags)

			assert.Empty(t, cmp.Diff(first, last, orderInvariantIR()...),
				"declaring the permuted component before or after the union must not change the IR")
			assert.Empty(t, cmp.Diff(first.Types, last.Types), "nor any name hint in the registry")
		})
	}
}

// TestOneOf_InlineCoDeclaredDistributionHasNoImplicitDiscriminatorValue extends
// GitHub #517 to a union beside an allOf subtype: the enclosing schema is
// hoisted inline (a property, not a component), so it has no name a route could
// answer to, and it distributes (routedSubtype) with no variant tagged. The
// property key "Combo" as a tag is a value the document never assigned, and one
// a component named Combo would also answer to.
func TestOneOf_InlineCoDeclaredDistributionHasNoImplicitDiscriminatorValue(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Pet:
      type: object
      required: [kind]
      properties:
        kind: {type: string}
      discriminator:
        propertyName: kind
    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    Kennel:
      type: object
      properties:
        Combo:
          allOf:
            - $ref: '#/components/schemas/Pet'
          oneOf:
            - $ref: '#/components/schemas/A'
            - $ref: '#/components/schemas/B'
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	union, ok := doc.Types[ir.TypeID("type/anonymous/components/schemas/Kennel/properties/Combo")].(*ir.Union)
	require.True(t, ok, "the co-declared oneOf hoists a union at the inline property")
	require.Len(t, union.Variants, 2)
	for i := range union.Variants {
		model, ok := doc.Types[union.Variants[i].Type.Target].(*ir.Model)
		require.True(t, ok)
		assert.Empty(t, model.DiscriminatorValue,
			"variant %d has no mapping entry and its enclosing schema has no name to fall back to", i)
	}
}

// TestOneOf_CoDeclaredAdditionalPropertiesHintNamesTheBody covers the naming of
// the one node every variant shares. additionalProperties is declared once, on
// the enclosing schema, and lowers at its pointer — so the first variant to
// reach it must not stamp its own branch name on the shared node.
func TestOneOf_CoDeclaredAdditionalPropertiesHintNamesTheBody(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    Combo:
      type: object
      properties: {kind: {type: string}}
      additionalProperties: {type: object, properties: {v: {type: string}}}
      oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	union := typeByName(doc, "Combo").(*ir.Union)
	model, ok := doc.Types[union.Variants[0].Type.Target].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, model.AdditionalProperties)
	assert.Equal(t, "combo_value", doc.Types[model.AdditionalProperties.Value.Target].Common().Name.Hint)
}

// TestOneOf_CoDeclaredBranchNoObjectSatisfiesIsNoVariant pins a branch
// referencing a scalar or an enum beside a body admitting objects alone: no
// instance satisfies the two, so it is no variant
// (docs/compilers/openapi.md#union-beside-structure). The Union keeps it
// verbatim under its path, the schema draws one warning naming each and none
// at the branch, and the object's variant holds the property count. The
// components the branches name still lower as themselves.
func TestOneOf_CoDeclaredBranchNoObjectSatisfiesIsNoVariant(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Scalar: {type: string, minLength: 2}
    Choice: {enum: [a, b]}
    A: {type: object, properties: {a: {type: string}}}
    Combo:
      type: object
      properties: {kind: {type: string}}
      minProperties: 1
      oneOf: [{$ref: '#/components/schemas/Scalar'}, {$ref: '#/components/schemas/Choice'}, {$ref: '#/components/schemas/A'}]
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	union, ok := typeByName(doc, "Combo").(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 1, "the object's branch alone is a variant")
	for i, want := range []string{"Scalar", "Choice"} {
		key := fmt.Sprintf("openapi:oneOf/%d", i)
		require.Contains(t, union.Unmodeled, key)
		assert.JSONEq(t, `{"$ref":"#/components/schemas/`+want+`"}`, string(union.Unmodeled[key].Value))
		assert.Equal(t, ir.ReasonDegradedLowering, union.Unmodeled[key].Reason)
		assert.Empty(t, diagsAtPointer(diags, diag.DegradedConstruct, fmt.Sprintf("/components/schemas/Combo/oneOf/%d", i)))
	}
	reports := diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/Combo")
	require.Len(t, reports, 1)
	assert.Equal(t, ir.SeverityWarning, reports[0].Severity)
	assert.Contains(t, reports[0].Message, "(oneOf/0: string, oneOf/1: string)")
	object, ok := doc.Types[union.Variants[0].Type.Target].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, object.Base)
	assert.Equal(t, componentID("A"), object.Base.Target)
	assert.Empty(t, object.Unmodeled)
	require.NotNil(t, object.Constraints)
	require.NotNil(t, object.Constraints.MinProperties)
	assert.Equal(t, int64(1), *object.Constraints.MinProperties)
	assert.IsType(t, &ir.Scalar{}, doc.Types[componentID("Scalar")])
	assert.IsType(t, &ir.Enum{}, doc.Types[componentID("Choice")])
}

// TestOneOf_CoDeclaredTypeListBranchComposesItsObject pins a branch naming a
// schema whose type list holds an object: its variant composes the list's
// object variant, as an allOf entry naming it does, unless the branch writes a
// keyword beside its $ref, which its own node holds over the whole list; then
// the variant keeps the branch.
func TestOneOf_CoDeclaredTypeListBranchComposesItsObject(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Mixed: {type: [object, string], properties: {m: {type: string}}}
    Bare:
      type: object
      properties: {a: {type: string}}
      oneOf: [{$ref: '#/components/schemas/Mixed'}]
    Beside:
      type: object
      properties: {a: {type: string}}
      oneOf: [{$ref: '#/components/schemas/Mixed', description: the branch}]
`))
	openapitest.RequireNoErrorDiags(t, diags)

	for name, want := range map[string]ir.TypeID{"Bare": "type/anonymous/components/schemas/Mixed/type/0", "Beside": ""} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, name)
		model, ok := doc.Types[union.Variants[0].Type.Target].(*ir.Model)
		require.True(t, ok, name)
		if want == "" {
			assert.Nil(t, model.Base, name)
			assert.Contains(t, model.Unmodeled, "openapi:oneOf/0", name)
			continue
		}
		require.NotNil(t, model.Base, name)
		assert.Equal(t, want, model.Base.Target)
		assert.IsType(t, &ir.Model{}, doc.Types[want], "the object variant is a model")
		assert.Empty(t, model.Unmodeled, name)
	}
}

// TestOneOf_CoDeclaredBranchIsKeptWithoutAnExtensionNoJSONHolds pins a branch
// the variant keeps verbatim, being no object alone, that writes an extension
// whose value converts to no JSON: the branch is kept without the extension,
// which draws its own warning at the branch, and the variant is as without it,
// with no error.
func TestOneOf_CoDeclaredBranchIsKeptWithoutAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	doc := requireKeptWithoutExtension(t, schema.LowerSpec, openapitest.ComponentSpec(`    A: {type: object, properties: {a: {type: string}}}
    Combo:
      type: object
      properties: {kind: {type: string}}
      oneOf: [{$ref: '#/components/schemas/A'}, {anyOf: [{type: object}, {type: string}]`+unconvertibleExtension+`}]
`), unconvertibleExtension, "/components/schemas/Combo/oneOf/1")

	union, ok := typeByName(doc, "Combo").(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 2)
	model, ok := doc.Types[union.Variants[1].Type.Target].(*ir.Model)
	require.True(t, ok)
	assert.Nil(t, model.Base)
	require.Contains(t, model.Unmodeled, "openapi:oneOf/1", "the branch is kept")
	assert.JSONEq(t, `{"anyOf":[{"type":"object"},{"type":"string"}]}`, string(model.Unmodeled["openapi:oneOf/1"].Value))
}

// TestOneOf_CoDeclaredBranchOnALoopKeepsItsRef pins a branch whose $ref enters
// a loop of $refs. The loop reaches no schema, so it admits every kind, as {}
// does: the branch is not an object alone, so the variant takes no Base and
// keeps the $ref verbatim, as it keeps a branch $ref to {}. The variant still
// holds the body and the property count.
func TestOneOf_CoDeclaredBranchOnALoopKeepsItsRef(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    A: {type: object, properties: {a: {type: string}}}
    Loop1: {$ref: '#/components/schemas/Loop2'}
    Loop2: {$ref: '#/components/schemas/Loop1'}
    Combo:
      type: object
      properties: {kind: {type: string}}
      minProperties: 1
      oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/Loop1'}]
`))
	require.True(t, openapitest.HasDiag(diags, diag.CyclicRef), "the loop is reported where it is")
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/Combo/oneOf/1"),
		"not an object alone")

	union, ok := typeByName(doc, "Combo").(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 2)
	model, ok := doc.Types[union.Variants[1].Type.Target].(*ir.Model)
	require.True(t, ok)
	assert.Nil(t, model.Base, "a loop is no object to compose")
	require.Len(t, model.Properties, 1)
	assert.Equal(t, "kind", model.Properties[0].WireName)
	require.Contains(t, model.Unmodeled, "openapi:oneOf/1")
	kept := model.Unmodeled["openapi:oneOf/1"]
	assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason)
	assert.JSONEq(t, `{"$ref":"#/components/schemas/Loop1"}`, string(kept.Value))
	require.NotNil(t, model.Constraints)
	require.NotNil(t, model.Constraints.MinProperties)
	assert.Equal(t, int64(1), *model.Constraints.MinProperties)
}

// TestOneOf_CoDeclaredUnresolvableBranchIsNotDistributed covers the branches
// that are $ref-shaped but name nothing this compilation can resolve. Each
// would otherwise half-distribute — the variant carrying the body while its
// branch vanished — so all of them keep the verbatim lowering, and each still
// reports the broken reference, an inline branch beside it reporting none. On
// an allOf entry, such a union stays with its entry.
//
// It drives the lowering alone (lowerSpecOnly), so the report checked is the
// lowering's own, at the branch pointer, with the reason the bindings give. A
// full compile keeps the load phase's report of the same $ref instead; see
// TestCompile_AResolutionFailureIsReportedOnceAtItsRef.
func TestOneOf_CoDeclaredUnresolvableBranchIsNotDistributed(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    A: {type: object, properties: {a: {type: string}}}
    Undeclared:
      type: object
      properties: {kind: {type: string}}
      oneOf: [{$ref: '#/components/schemas/Ghost'}, {$ref: '#/components/schemas/A'}]
    CrossDocument:
      type: object
      properties: {kind: {type: string}}
      oneOf: [{$ref: 'other.yaml#/components/schemas/A'}]
    EmptyRef:
      type: object
      properties: {kind: {type: string}}
      oneOf: [{$ref: ''}]
    NoSuchPointer:
      type: object
      properties: {kind: {type: string}}
      oneOf: [{$ref: '#/components/schemas/A/properties/missing'}]
    BesideInline:
      type: object
      properties: {kind: {type: string}}
      oneOf: [{$ref: '#/components/schemas/Ghost'}, {type: object, properties: {b: {type: string}}}]
    OnABranch:
      allOf:
        - oneOf: [{$ref: '#/components/schemas/Ghost'}, {$ref: '#/components/schemas/A'}]
        - {type: object, properties: {kind: {type: string}}}
`)
	doc, diags := lowerSpecOnly(t, spec)

	ghost := `"#/components/schemas/Ghost" is unresolved: it names nothing in the document it points into`
	for name, why := range map[string]string{
		"Undeclared":    ghost,
		"CrossDocument": `"other.yaml#/components/schemas/A" is unresolved: it names another document, and external references are not read`,
		"EmptyRef":      `"" is unresolved: it names a position that holds no schema`,
		"NoSuchPointer": `"#/components/schemas/A/properties/missing" is unresolved: it names nothing in the document it points into`,
		"BesideInline":  ghost,
	} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s keeps its structural body rather than becoming a union", name)
		entry, ok := model.Unmodeled["openapi:oneOf"]
		require.True(t, ok, "%s keeps every branch verbatim", name)
		assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, "%s", name)
		assert.Contains(t,
			openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/"+name),
			"names no referent this compilation resolves", name)
		// One error per offending branch, at the branch itself.
		assert.Equal(t, "union branch $ref "+why+"; the branch is kept verbatim",
			openapitest.DiagMessageAt(t, diags, diag.UnresolvedRef, ir.SeverityError, "/components/schemas/"+name+"/oneOf/0"),
			name)
	}
	beside := []jsontext.Pointer{"/components/schemas/Undeclared/oneOf/1", "/components/schemas/BesideInline/oneOf/1"}
	for _, diagnostic := range diags {
		assert.NotContains(t, beside, diagnostic.Provenance.Pointer,
			"the branch beside the broken one is no broken reference, so nothing is reported against it")
	}

	onABranch, ok := typeByName(doc, "OnABranch").(*ir.Model)
	require.True(t, ok, "a branch's union naming nothing distributes nowhere; got %T", typeByName(doc, "OnABranch"))
	assert.Contains(t, onABranch.Unmodeled, "openapi:oneOf", "the union is kept under its keyword")
}

// TestOneOf_CoDeclaredBranchAfterASkippedOneIsReported pins that a branch
// diagUnresolvedBranches skips, for being written inline, naming a referent or
// lying on a loop of $refs, leaves the branches after it reported: the skip
// moves to the next branch rather than ending the walk. Each row holds the
// lowering's whole list: the skipped branch draws nothing of its own.
func TestOneOf_CoDeclaredBranchAfterASkippedOneIsReported(t *testing.T) {
	t.Parallel()
	type report struct {
		Code     string
		Severity ir.Severity
		Pointer  jsontext.Pointer
	}
	want := []report{
		{diag.UnresolvedRef, ir.SeverityError, "/components/schemas/Z/oneOf/1"},
		{diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/Z"},
	}
	tests := []struct{ name, skipped string }{
		{"after one written inline", "{type: object, properties: {b: {type: string}}}"},
		{"after one naming a referent", "{$ref: '#/components/schemas/A'}"},
		{"after one on a loop", "{$ref: '#/components/schemas/Z/oneOf/0'}"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, diags := lowerSpecOnly(t, openapitest.ComponentSpec(`    A: {type: object, properties: {a: {type: string}}}
    Z:
      type: object
      properties: {kind: {type: string}}
      oneOf: [`+tc.skipped+`, {$ref: '#/components/schemas/Ghost'}]
`))
			got := make([]report, 0, len(diags))
			for _, diagnostic := range diags {
				got = append(got, report{diagnostic.Code, diagnostic.Severity, diagnostic.Provenance.Pointer})
			}
			assert.Equal(t, want, got, "the whole list, in order; got %+v", diags)
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnresolvedRef, ir.SeverityError, "/components/schemas/Z/oneOf/1"),
				"Ghost", "the branch after the skipped one")
		})
	}
}

// TestOneOf_CoDeclaredNotDistributedReasons pins the shapes distribution
// declines, each kept verbatim under ReasonDegradedLowering
// (docs/compilers/openapi.md#union-beside-structure): a union no branch of
// which shares a kind with a const draws the one report that the conjuncts
// share no value, and a discriminator routing to subtypes says its own
// reason. A oneOf beside an anyOf distributes, the anyOf passed over kept
// once on the Union (GitHub #2054).
// TestOneOf_CoDeclaredUnresolvableBranchIsNotDistributed and
// TestUnion_ASubtypeADiscriminatorRoutesToStaysASubtype pin two more.
func TestOneOf_CoDeclaredNotDistributedReasons(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    A: {type: object, properties: {a: {type: string}}}
    NotAModel:
      const: fixed
      oneOf: [{$ref: '#/components/schemas/A'}]
    BothCombinators:
      type: object
      properties: {kind: {type: string}}
      oneOf: [{$ref: '#/components/schemas/A'}]
      anyOf: [{$ref: '#/components/schemas/A'}]
    Discriminated:
      type: object
      properties: {kind: {type: string}}
      discriminator: {propertyName: kind}
      oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/Sub'}]
    Sub: {allOf: [{$ref: '#/components/schemas/Discriminated'}]}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	notAModel, ok := typeByName(doc, "NotAModel").Common().Unmodeled["openapi:oneOf"]
	require.True(t, ok, "NotAModel keeps its union verbatim")
	assert.Equal(t, ir.ReasonDegradedLowering, notAModel.Reason)
	assert.Len(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/NotAModel"), 1,
		"every branch is dead, which the one report says")
	for _, diagnostic := range diags {
		if diagnostic.Provenance.Pointer == "/components/schemas/NotAModel" {
			assert.NotContains(t, diagnostic.Message, "the body is not a model", "the union is kept for its dead branches")
		}
	}
	for name, reason := range map[string]string{
		"Discriminated": "the discriminator beside it routes to branches composing this schema, its subtypes, which distributing them into a union would undo",
	} {
		entry, ok := typeByName(doc, name).Common().Unmodeled["openapi:oneOf"]
		require.True(t, ok, "%s keeps its union verbatim", name)
		assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, "%s", name)
		assert.Contains(t,
			openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/"+name),
			reason, name)
	}
	both, ok := typeByName(doc, "BothCombinators").(*ir.Union)
	require.True(t, ok, "the oneOf distributes")
	for _, model := range variantModels(t, doc, "BothCombinators") {
		assert.NotContains(t, model.Unmodeled, "openapi:anyOf", "no variant keeps the anyOf")
	}
	assert.Contains(t, both.Unmodeled, "openapi:anyOf", "the Union keeps it once")
	// One more is settling's, once the registry is whole: Discriminated's
	// discriminator routes to A, no subtype of its model, so it stays beside
	// the union it was written for.
	assert.Contains(t,
		openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
			"/components/schemas/Discriminated/discriminator"),
		"not a subtype of the model holding it")
	infos := 0
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.DegradedConstruct && diagnostic.Severity == ir.SeverityInfo &&
			diagnostic.Provenance.Pointer != "/components/schemas/NotAModel" {
			infos++
		}
	}
	assert.Equal(t, 3, infos, "the pair, the declined discriminated shape and the kept discriminator once each; got %+v", diags)
}

// restatingTargets declares the components the restating cases' $refs name.
const restatingTargets = `    Target: {type: object, properties: {t: {type: string}}}
    Other: {type: object, properties: {o: {type: string}}}
    Mid: {allOf: [{$ref: '#/components/schemas/Target'}]}
    Targets: {type: array, items: {$ref: '#/components/schemas/Target'}}
`

// TestOneOf_CoDeclaredRestatingBranchDeclaresNoShape holds a branch that says
// nothing of shape the body does not to the bare form: the union is kept under
// validation_only, and nothing reports a degradation. A branch may narrow or
// document the body, repeat its type or a property it declares or composes, or
// write what the body already holds, beside a `type` or bare alike, and through
// an `allOf` or a `$ref` the declarations compose.
func TestOneOf_CoDeclaredRestatingBranchDeclaresNoShape(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ version, schema, keyword string }{
		"SameType": {"3.1.0", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      oneOf:
        - {required: [a], properties: {a: {type: string}}}
        - {required: [b], properties: {b: {type: string}}}
`, "openapi:oneOf"},
		"AnyOf": {"3.1.0", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      anyOf:
        - {required: [a], properties: {a: {type: string}}}
        - {required: [b], properties: {b: {type: string}}}
`, "openapi:anyOf"},
		"BodyDocumentsTheProperty": {"3.1.0", `      type: object
      properties: {a: {type: string, description: d, title: t}}
      oneOf: [{required: [a], properties: {a: {type: string}}}]
`, "openapi:oneOf"},
		"RedactionByFormat": {"3.1.0", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string, format: password}}}, {required: [b]}]
`, "openapi:oneOf"},
		"RedactionByExtension": {"3.1.0", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string, x-sensitive: true}}}, {required: [b]}]
`, "openapi:oneOf"},
		"BodyNarrowsTheProperty": {"3.1.0", `      type: object
      properties: {a: {type: string, format: uri, minLength: 1}}
      oneOf: [{required: [a], properties: {a: {type: string}}}]
`, "openapi:oneOf"},
		"RestatesTheFormat": {"3.1.0", `      type: object
      properties: {a: {type: string, format: uri, description: d}}
      oneOf: [{required: [a], properties: {a: {type: string, format: uri}}}]
`, "openapi:oneOf"},
		"RestatesTheRef": {"3.1.0", `      type: object
      properties: {a: {$ref: '#/components/schemas/Target', description: d}}
      oneOf: [{required: [a], properties: {a: {$ref: '#/components/schemas/Target'}}}]
`, "openapi:oneOf"},
		"WrittenAlike": {"3.1.0", `      type: object
      properties: {a: {type: array, items: {type: string}, description: d}}
      oneOf: [{required: [a], properties: {a: {type: array, items: {type: string}, description: d}}}]
`, "openapi:oneOf"},
		// The body's `items: false` admits no element, so a branch's items
		// leaves nothing more to say of one.
		"ElementsTheBodyForbids": {"3.1.0", `      type: object
      properties: {a: {type: array, items: false}}
      oneOf: [{required: [a], properties: {a: {items: {type: string}}}}]
`, "openapi:oneOf"},
		"RestatesTheNullableType": {"3.0.3", `      type: object
      properties: {a: {type: string, nullable: true, description: d}}
      oneOf: [{required: [a], properties: {a: {type: string, nullable: true}}}]
`, "openapi:oneOf"},
		"RestatesTheBodysType": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: object, required: [a], properties: {a: {type: string}}}]
`, "openapi:oneOf"},
		"RestatesTheBodysTypeAlone": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: object, required: [a]}]
`, "openapi:oneOf"},
		"AliasedProperty": {"3.1.0", `      type: object
      properties: {a: &str {type: string}}
      oneOf: [{required: [a], properties: {a: *str}}]
`, "openapi:oneOf"},
		"MergedKeyword": {"3.1.0", `      type: object
      properties: {a: {type: string, description: d}}
      oneOf: [{required: [a], properties: {a: {<<: {type: string}}}}]
`, "openapi:oneOf"},
		"BranchDocumentsItself": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{title: t, description: d, required: [a], properties: {a: {type: string}}}]
`, "openapi:oneOf"},
		"NullBranchBeside": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: 'null'}, {required: [a], properties: {a: {type: string}}}]
`, "openapi:oneOf"},
		"BranchRestatesTheNullableType": {"3.0.3", `      type: object
      nullable: true
      properties: {a: {type: string}}
      oneOf: [{type: object, nullable: true, required: [a]}]
`, "openapi:oneOf"},
		"AliasedBranch": {"3.1.0", `      type: object
      x-branch: &b {required: [a], properties: {a: {type: string}}}
      properties: {a: {type: string}}
      oneOf: [*b]
`, "openapi:oneOf"},
		"MergedBranch": {"3.1.0", `      type: object
      x-branch: &b {required: [a], properties: {a: {type: string}}}
      properties: {a: {type: string}}
      oneOf: [{<<: *b}]
`, "openapi:oneOf"},
		"NotBesideRestatement": {"3.1.0", `      type: object
      properties: {html: {type: string, description: d}, url: {type: string, description: d}}
      oneOf:
        - required: [url]
          type: object
          properties: {html: {type: string}, url: {type: string}}
          not: {required: [html], type: object, properties: {html: {type: string}}}
        - required: [html]
          type: object
          properties: {html: {type: string}, url: {type: string}}
          not: {required: [url], type: object, properties: {url: {type: string}}}
`, "openapi:oneOf"},
		"NotBesideTheBodysType": {"3.0.3", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      oneOf: [{type: object, required: [a], not: {required: [b]}}]
`, "openapi:oneOf"},
		"NotInAnAnyOf": {"3.1.0", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      anyOf: [{required: [a], properties: {a: {type: string}}, not: {required: [b]}}]
`, "openapi:anyOf"},
		"NotHoldingAUnion": {"3.1.0", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      oneOf: [{type: object, required: [a], not: {anyOf: [{required: [b]}, {type: object}]}}]
`, "openapi:oneOf"},
		"NotHoldingShapeTheBodyLacks": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, not: {properties: {z: {type: array, items: {type: string}}}}}]
`, "openapi:oneOf"},
		"NotBeingABoolean": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, not: true}]
`, "openapi:oneOf"},
		"AliasedNot": {"3.1.0", `      type: object
      x-not: &n {required: [b]}
      properties: {a: {type: string}, b: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, not: *n}]
`, "openapi:oneOf"},
		"NotBesideANonModelBody": {"3.1.0", `      type: string
      oneOf: [{type: string, not: {const: a}}]
`, "openapi:oneOf"},
		"PropertyNarrowedByAConstraint": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string, minLength: 1}}}]
`, "openapi:oneOf"},
		"ConstraintTheBodyAlsoWrites": {"3.1.0", `      type: object
      properties: {a: {type: string, minLength: 1, description: d}}
      oneOf: [{required: [a], properties: {a: {type: string, minLength: 1}}}]
`, "openapi:oneOf"},
		"ConstTheBodyAlsoWrites": {"3.1.0", `      type: object
      properties: {kind: {type: string, const: x, description: d}}
      oneOf: [{required: [kind], properties: {kind: {type: string, const: x}}}]
`, "openapi:oneOf"},
		"EnumTheBodyAlsoWrites": {"3.1.0", `      type: object
      properties: {a: {type: string, enum: [x, y], description: d}}
      oneOf: [{required: [a], properties: {a: {type: string, enum: [x, y]}}}]
`, "openapi:oneOf"},
		"ItemsTheBodyAlsoWrites": {"3.1.0", `      type: object
      properties: {a: {type: array, items: {type: string}, description: d}}
      oneOf: [{required: [a], properties: {a: {type: array, items: {type: string}}}}]
`, "openapi:oneOf"},
		"KeywordTheModelHasNoFieldForTheBodyAlsoWrites": {"3.1.0", `      type: object
      properties: {a: {type: object, dependentRequired: {p: [q]}, description: d}}
      oneOf: [{required: [a], properties: {a: {type: object, dependentRequired: {p: [q]}}}}]
`, "openapi:oneOf"},
		"KeywordTheModelHasNoFieldFor": {"3.1.0", `      type: object
      properties: {a: {type: object}}
      oneOf: [{required: [a], properties: {a: {type: object, dependentRequired: {p: [q]}}}}]
`, "openapi:oneOf"},
		"PropertyWidenedToNull": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: [string, 'null']}}}]
`, "openapi:oneOf"},
		"PropertyNullableInTheBody": {"3.0.3", `      type: object
      properties: {a: {type: string, nullable: true}}
      oneOf: [{required: [a], properties: {a: {type: string}}}]
`, "openapi:oneOf"},
		"PropertyNullableInTheBranch": {"3.0.3", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string, nullable: true}}}]
`, "openapi:oneOf"},
		"TrueInTheBranch": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: true}}]
`, "openapi:oneOf"},
		"BranchTypeWiderThanTheBodys": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: [object, 'null'], required: [a]}]
`, "openapi:oneOf"},
		"BranchTypeBesideAnUntypedBody": {"3.1.0", `      properties: {a: {type: string}}
      oneOf: [{type: object, required: [a]}]
`, "openapi:oneOf"},
		"BranchTypeBesideNullableBody": {"3.0.3", `      type: object
      nullable: true
      properties: {a: {type: string}}
      oneOf: [{type: object, required: [a]}]
`, "openapi:oneOf"},
		"TrueInBoth": {"3.1.0", `      type: object
      properties: {a: true}
      oneOf: [{required: [a], properties: {a: true}}]
`, "openapi:oneOf"},
		"NullTypeBesideRestatement": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: 'null', properties: {a: {type: string}}}]
`, "openapi:oneOf"},
		"NullTypeListBesideRestatement": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: ['null'], properties: {a: {type: string}}, not: {required: [a]}}]
`, "openapi:oneOf"},
		"AliasedBranchNarrowing": {"3.1.0", `      type: object
      x-branch: &b {required: [a], minProperties: 2, properties: {a: {type: string}}}
      properties: {a: {type: string}}
      oneOf: [*b]
`, "openapi:oneOf"},
		"MergedBranchNarrowing": {"3.1.0", `      type: object
      x-branch: &b {minProperties: 2}
      properties: {a: {type: string}}
      oneOf: [{<<: *b, required: [a], properties: {a: {type: string}}}]
`, "openapi:oneOf"},
		"NotBesideMinLength": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, minLength: 1, not: {required: [b]}}]
`, "openapi:oneOf"},
		"NotBesideANarrowedProperty": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string, minLength: 1}}, not: {required: [b]}}]
`, "openapi:oneOf"},
		"NotInsideARestatedProperty": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string, not: {const: x}}}}]
`, "openapi:oneOf"},
		"NotTheBodyAlsoWrites": {"3.1.0", `      type: object
      properties: {a: {type: string, not: {const: x}, minLength: 1}}
      oneOf: [{required: [a], properties: {a: {type: string, not: {const: x}}}}]
`, "openapi:oneOf"},
		"MinPropertiesBesideRestatement": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, minProperties: 2}]
`, "openapi:oneOf"},
		"CommentBesideTheBodysType": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: object, required: [a], $comment: c}]
`, "openapi:oneOf"},
		"DeprecatedBesideTheBodysType": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: object, required: [a], deprecated: true}]
`, "openapi:oneOf"},
		"ExtensionBesideTheBodysType": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: object, required: [a], x-note: c}]
`, "openapi:oneOf"},
		"PropertyTheBodyComposes": {"3.1.0", `      allOf: [{$ref: '#/components/schemas/Target'}]
      oneOf: [{required: [t], properties: {t: {type: string}}}]
`, "openapi:oneOf"},
		"MinLengthBesideANonModelsType": {"3.1.0", `      type: string
      oneOf: [{type: string, minLength: 1}, {type: string, maxLength: 3}]
`, "openapi:oneOf"},
		"MinLengthAndNotBesideANonModelsType": {"3.1.0", `      type: string
      oneOf: [{type: string, minLength: 1, not: {const: a}}]
`, "openapi:oneOf"},
		"BoundedBesideTheBodysType": {"3.1.0", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      oneOf:
        - {type: object, required: [a], minProperties: 1}
        - {type: object, required: [b], maxProperties: 3}
`, "openapi:oneOf"},
		"AnnotatedBesideTheBodysType": {"3.1.0", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      oneOf:
        - {type: object, required: [a], $comment: c, examples: [{a: x}]}
        - {type: object, required: [b], deprecated: true, x-note: n}
`, "openapi:oneOf"},
		"ValidationLogicBesideTheBodysType": {"3.1.0", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      oneOf: [{type: object, required: [a], dependentRequired: {a: [b]}, propertyNames: {maxLength: 3}, if: {required: [a]}, then: {required: [b]}}]
`, "openapi:oneOf"},
		"UnevaluatedPropertiesHoldingASchema": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: object, required: [a], unevaluatedProperties: {type: string}}]
`, "openapi:oneOf"},
		"PropertyDocumentedAsTheBodyDocumentsIt": {"3.1.0", `      type: object
      properties: {a: {type: string, format: uri, description: The page.}, b: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string, description: The page.}}}, {required: [b]}]
`, "openapi:oneOf"},
		"PropertyDocumentedOtherwise": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string, title: t, description: other, deprecated: true}}}]
`, "openapi:oneOf"},
		"FalseInTheBranch": {"3.1.0", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      oneOf: [{required: [a], properties: {b: false}}, {required: [b]}]
`, "openapi:oneOf"},
		"RestatesTheBodysEnum": {"3.1.0", `      type: string
      enum: [x, y]
      oneOf: [{enum: [x, y], minLength: 1}]
`, "openapi:oneOf"},
		"RestatesTheBodysFormat": {"3.1.0", `      type: string
      format: uri
      oneOf: [{type: string, format: uri, maxLength: 9}]
`, "openapi:oneOf"},
		"RestatesTheBodysItems": {"3.1.0", `      type: array
      items: {type: string}
      oneOf: [{type: array, items: {type: string}, minItems: 1}]
`, "openapi:oneOf"},
		"ComposedThroughTwoRefs": {"3.1.0", `      allOf: [{$ref: '#/components/schemas/Mid'}]
      oneOf: [{required: [t], properties: {t: {type: string}}}]
`, "openapi:oneOf"},
		"ComposedInline": {"3.1.0", `      allOf: [{properties: {a: {type: string}}}]
      oneOf: [{required: [a], properties: {a: {type: string}}}]
`, "openapi:oneOf"},
		"ComposedInANestedAllOf": {"3.1.0", `      allOf: [{allOf: [{$ref: '#/components/schemas/Target'}]}]
      oneOf: [{required: [t], properties: {t: {type: string}}}]
`, "openapi:oneOf"},
		"ComposedTypeRestated": {"3.1.0", `      allOf: [{$ref: '#/components/schemas/Target'}]
      oneOf: [{type: object, required: [t]}]
`, "openapi:oneOf"},
		"ComposedDeclarationSaysMore": {"3.1.0", `      allOf: [{properties: {a: {type: string, format: uri, minLength: 1}}}]
      oneOf: [{required: [a], properties: {a: {type: string}}}]
`, "openapi:oneOf"},
		"RestatesTheComposedDeclaration": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      allOf: [{properties: {a: {type: string, format: uri}}}]
      oneOf: [{required: [a], properties: {a: {type: string, format: uri}}}]
`, "openapi:oneOf"},
		"NestedPropertiesWrittenAlike": {"3.1.0", `      type: object
      properties: {a: {type: object, properties: {x: {type: string}}}}
      oneOf: [{required: [a], properties: {a: {type: object, properties: {x: {type: string}}}}}]
`, "openapi:oneOf"},
		"NullKeywordReadsAsLeftOut": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], items: null, readOnly: null, prefixItems: null}]
`, "openapi:oneOf"},
		"ComposedBesideABooleanConjunct": {"3.1.0", `      allOf: [true, {$ref: '#/components/schemas/Target'}]
      oneOf: [{required: [t], properties: {t: {type: string}}}]
`, "openapi:oneOf"},
		"PropertyTheBodyForbids": {"3.1.0", `      type: object
      properties: {a: false, b: {type: string}}
      oneOf: [{required: [b], properties: {a: {type: string, format: uri}}}]
`, "openapi:oneOf"},
		"NestedPropertyNarrowedByAKeywordTheModelHasNoFieldFor": {"3.1.0", `      type: object
      properties: {a: {type: object, properties: {x: {type: object}}}}
      oneOf:
        - required: [a]
          properties: {a: {type: object, properties: {x: {type: object, dependentRequired: {p: [q]}}}}}
`, "openapi:oneOf"},
		"TypeTheBodysRefHolds": {"3.1.0", `      type: object
      properties: {a: {$ref: '#/components/schemas/Target'}}
      oneOf: [{required: [a], properties: {a: {type: object}}}]
`, "openapi:oneOf"},
		"TypeBesideARefWhoseSiblingsAdmitNothing": {"3.0.3", `      type: object
      properties: {a: {$ref: '#/components/schemas/Target', type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}}]
`, "openapi:oneOf"},
		"TypeAndFormatTwoDeclarationsSayTogether": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      allOf: [{properties: {a: {format: uri}}}]
      oneOf: [{required: [a], properties: {a: {type: string, format: uri}}}]
`, "openapi:oneOf"},
		"PropertyWrittenAsTheFirstOfTwoDeclarations": {"3.1.0", `      type: object
      properties: {a: {type: object, additionalProperties: {type: string}}}
      allOf: [{properties: {a: {description: d}}}]
      oneOf: [{required: [a], properties: {a: {type: object, additionalProperties: {type: string}}}}]
`, "openapi:oneOf"},
		"PropertyWrittenAsTheSecondOfTwoDeclarations": {"3.1.0", `      type: object
      properties: {a: {description: d}}
      allOf: [{properties: {a: {type: object, additionalProperties: {type: string}}}}]
      oneOf: [{required: [a], properties: {a: {type: object, additionalProperties: {type: string}}}}]
`, "openapi:oneOf"},
		"RefTheDeclarationWrapsInAnAllOf": {"3.1.0", `      type: object
      properties: {a: {allOf: [{$ref: '#/components/schemas/Target'}], description: d}}
      oneOf: [{required: [a], properties: {a: {$ref: '#/components/schemas/Target'}}}]
`, "openapi:oneOf"},
		"RefTheBranchWrapsInAnAllOf": {"3.1.0", `      type: object
      properties: {a: {$ref: '#/components/schemas/Target'}}
      oneOf: [{required: [a], properties: {a: {allOf: [{$ref: '#/components/schemas/Target'}]}}}]
`, "openapi:oneOf"},
		"RefTheDeclarationReachesThroughAnotherRef": {"3.1.0", `      type: object
      properties: {a: {$ref: '#/components/schemas/Mid'}}
      oneOf: [{required: [a], properties: {a: {$ref: '#/components/schemas/Target'}}}]
`, "openapi:oneOf"},
		"NotBesideAllOf": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], allOf: [{properties: {a: {type: string}}}], not: {required: [b]}}]
`, "openapi:oneOf"},
		"BranchConjunctsEachNarrowing": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{allOf: [{required: [a]}, {properties: {a: {minLength: 1}}}, true]}, {required: [a]}]
`, "openapi:oneOf"},
		"PropertyConjunctsRestatingItAndItsElement": {"3.1.0", `      type: object
      properties: {a: {$ref: '#/components/schemas/Targets'}}
      anyOf:
        - required: [a]
          properties:
            a: {allOf: [{$ref: '#/components/schemas/Targets'}, {type: array, minItems: 1, items: {type: object, required: [t]}}]}
`, "openapi:anyOf"},
		"NestedPropertyRestated": {"3.1.0", `      type: object
      properties: {a: {type: object, properties: {x: {type: string, minLength: 1}}}}
      oneOf: [{required: [a], properties: {a: {type: object, properties: {x: {type: string}}}}}]
`, "openapi:oneOf"},
		"NestedPropertyTheDeclarationComposes": {"3.1.0", `      type: object
      properties: {a: {allOf: [{properties: {x: {type: string}}}]}}
      oneOf: [{required: [a], properties: {a: {properties: {x: {type: string}}}}}]
`, "openapi:oneOf"},
		"NestedPropertyThroughTheDeclarationsRef": {"3.1.0", `      type: object
      properties: {a: {$ref: '#/components/schemas/Target'}}
      oneOf: [{required: [a], properties: {a: {properties: {t: {type: string, minLength: 1}}}}}]
`, "openapi:oneOf"},
		"ElementNarrowedInAProperty": {"3.1.0", `      type: object
      properties: {a: {type: array, items: {type: string}}}
      oneOf: [{required: [a], properties: {a: {type: array, items: {type: string, minLength: 1}}}}]
`, "openapi:oneOf"},
		"ElementNarrowedInTheBranch": {"3.1.0", `      type: array
      items: {type: string}
      oneOf: [{items: {type: string, minLength: 1}}, {minItems: 2}]
`, "openapi:oneOf"},
		"ElementTwoDeclarationsSayTogether": {"3.1.0", `      type: object
      properties: {a: {type: array, items: {type: string}}}
      allOf: [{properties: {a: {items: {format: uri}}}}]
      oneOf: [{required: [a], properties: {a: {items: {type: string, format: uri}}}}]
`, "openapi:oneOf"},
		"ElementTheBodyComposes": {"3.1.0", `      allOf: [{$ref: '#/components/schemas/Targets'}]
      oneOf: [{items: {type: object, required: [t]}}]
`, "openapi:oneOf"},
		"KeywordsNothingComparesWrittenAlike": {"3.1.0", `      type: object
      properties: {a: {type: object, additionalProperties: {type: string}, readOnly: true}}
      oneOf: [{required: [a], properties: {a: {type: object, additionalProperties: {type: string}, readOnly: true}}}]
`, "openapi:oneOf"},
		"ComposedInOpenAPI30": {"3.0.3", `      allOf: [{$ref: '#/components/schemas/Target'}]
      oneOf: [{required: [t], properties: {t: {type: string}}}, {required: [t], properties: {t: {type: string, nullable: true}}}]
`, "openapi:oneOf"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.ComponentSpecVer(tc.version, restatingTargets+"    S:\n"+tc.schema)
			doc, diags := schema.LowerSpec(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)

			entry, ok := typeByName(doc, "S").Common().Unmodeled[tc.keyword]
			require.True(t, ok, "the union is kept verbatim")
			assert.Equal(t, ir.ReasonValidationOnly, entry.Reason)
			// The body's own declarations may draw reports of their own, at their
			// own pointers, so only the union's are counted.
			assert.Equal(t, []jsontext.Pointer{"/components/schemas/S"},
				slices.DeleteFunc(openapitest.PointersOf(diags, diag.ValidationOnlyKeyword), func(pointer jsontext.Pointer) bool {
					return pointer != "/components/schemas/S"
				}), "%+v", diags)
			assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/S"),
				"%+v", diags)
		})
	}
}

// nodeTwice declares the $dynamicAnchor node twice, after the schema a case
// writes, so a $dynamicRef naming it is irreducible: the target depends on the
// evaluation path.
const nodeTwice = "    N1: {$dynamicAnchor: node}\n    N2: {$dynamicAnchor: node}\n"

// TestOneOf_CoDeclaredBranchSayingMoreDeclaresShape holds a branch that says
// something of shape the body does not to distribution, and pins each
// way of doing so a looser comparison would read as a restatement: a type, a
// value set, a format, an element or a referent the body's declarations do not
// hold, a property none of them declares, or a keyword declaring shape, such as
// `readOnly` or `prefixItems`, bare or beside a repeated `type`, or any of
// these in an `allOf` conjunct, a `$ref` conjunct of the branch among them. A
// branch no instance of the body satisfies keeps its union whole.
func TestOneOf_CoDeclaredBranchSayingMoreDeclaresShape(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ version, schema, reading string }{
		"OtherType": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: integer}}}]
`, readDistributed},
		"UndeclaredProperty": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {z: {type: string}}}]
`, readDistributed},
		"LaterPropertyDiffers": {"3.1.0", `      type: object
      properties: {a: {type: string}, b: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}, b: {type: integer}}}]
`, readDistributed},
		"LaterBranchDeclaresShape": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf:
        - {required: [a], properties: {a: {type: string}}}
        - {properties: {z: {type: string}}}
`, readDistributed},
		"AnyOfBranchDeclaresShape": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      anyOf: [{required: [a], properties: {z: {type: string}}}]
`, readDistributed},
		"ConstBesideTheType": {"3.1.0", `      type: object
      properties: {kind: {type: string}}
      oneOf: [{properties: {kind: {type: string, const: x}}}]
`, readDistributed},
		"EnumBesideTheType": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string, enum: [x, y]}}}]
`, readDistributed},
		"KeywordReadingItsSiblings": {"3.1.0", `      type: object
      properties: {a: {type: object, properties: {x: {type: string}}, additionalProperties: false}}
      oneOf: [{required: [a], properties: {a: {additionalProperties: false}}}]
`, readDistributed},
		"OtherRef": {"3.1.0", `      type: object
      properties: {a: {$ref: '#/components/schemas/Target'}}
      oneOf: [{required: [a], properties: {a: {$ref: '#/components/schemas/Other'}}}]
`, readDistributed},
		"RefConjunctOfTheBranch": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{allOf: [{$ref: '#/components/schemas/Target'}]}, {required: [a]}]
`, readDistributed},
		"ConjunctDeclaringAnotherProperty": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{allOf: [{required: [a]}, {properties: {z: {type: string}}}]}]
`, readDistributed},
		"PropertyConjunctOfAnotherType": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {allOf: [{type: integer}]}}}]
`, readDistributed},
		"PropertyConjunctSayingMore": {"3.1.0", `      type: object
      properties: {a: {$ref: '#/components/schemas/Target'}}
      oneOf: [{required: [a], properties: {a: {allOf: [{$ref: '#/components/schemas/Target'}, {properties: {z: {type: string}}}]}}}]
`, readDistributed},
		"PropertyConjunctRefLandingElsewhere": {"3.1.0", `      type: object
      properties: {a: {$ref: '#/components/schemas/Target'}}
      oneOf: [{required: [a], properties: {a: {allOf: [{$ref: '#/components/schemas/Other'}]}}}]
`, readDistributed},
		"BooleanInTheBody": {"3.1.0", `      type: object
      properties: {a: true}
      oneOf: [{required: [a], properties: {a: {type: string}}}]
`, readDistributed},
		"CatchAllBesideRestatement": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, additionalProperties: false}]
`, readDistributed},
		"NestedUnionBesideRestatement": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, oneOf: [{required: [a]}]}]
`, readDistributed},
		"AnyOfBesideRestatement": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, anyOf: [{required: [a]}]}]
`, readDistributed},
		"AnyOfBesideBareBranch": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], anyOf: [{required: [a]}]}]
`, readDistributed},
		"OneOfBesideBareBranch": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], oneOf: [{required: [a]}]}]
`, readDistributed},
		"NotBesideItems": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, items: {type: string}, not: {required: [b]}}]
`, readDistributed},
		"NotBesideFormat": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, format: uri, not: {required: [b]}}]
`, readDistributed},
		"NotBesideConst": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, const: {a: x}, not: {required: [b]}}]
`, readDistributed},
		"NotBesideEnum": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: {type: string}}, enum: [{a: x}], not: {required: [b]}}]
`, readDistributed},
		"NotBesideACatchAll": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], additionalProperties: false, not: {required: [b]}}]
`, readDistributed},
		"NotBesideANestedUnion": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], oneOf: [{required: [a]}], not: {required: [b]}}]
`, readDistributed},
		"NotBesideAnotherType": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: string, not: {const: x}}]
`, string(ir.ReasonDegradedLowering)},
		"NotBesideAnUndeclaredProperty": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {z: {type: string}}, not: {required: [b]}}]
`, readDistributed},
		"AliasedBranchWithNotSayingMore": {"3.1.0", `      type: object
      x-branch: &b {required: [a], properties: {a: {type: string}}, format: uri, not: {required: [b]}}
      properties: {a: {type: string}}
      oneOf: [*b]
`, readDistributed},
		"DynamicRefBesideRestatement": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{properties: {a: {type: string}}, $dynamicRef: '#node'}]
` + nodeTwice, readDistributed},
		"NestedPropertySaysMore": {"3.1.0", `      type: object
      properties: {a: {type: object, properties: {x: {type: string}}}}
      oneOf: [{required: [a], properties: {a: {type: object, properties: {x: {type: integer}}}}}]
`, readDistributed},
		"NestedPropertyTheBodyLacks": {"3.1.0", `      type: object
      properties: {a: {type: object, properties: {x: {type: string}}}}
      oneOf: [{required: [a], properties: {a: {type: object, properties: {z: {type: string}}}}}]
`, readDistributed},
		"ElementSaysMore": {"3.1.0", `      type: object
      properties: {a: {type: array, items: {type: string}}}
      oneOf: [{required: [a], properties: {a: {type: array, items: {type: string, format: uuid}}}}]
`, readDistributed},
		"FormatNeitherDeclarationSays": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      allOf: [{properties: {a: {format: uri}}}]
      oneOf: [{required: [a], properties: {a: {type: string, format: date}}}]
`, readDistributed},
		"ItemsInABareBranch": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], items: {type: string}}]
`, readDistributed},
		"PrefixItemsInABareBranch": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], prefixItems: [{type: string}]}]
`, readDistributed},
		"DynamicRefAlone": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{$dynamicRef: '#node'}, {required: [a]}]
` + nodeTwice, readDistributed},
		"FormatInABareBranch": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], format: uri}]
`, readDistributed},
		"UnevaluatedPropertiesClosing": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], unevaluatedProperties: false}]
`, readDistributed},
		"ReadOnlyBesideTheBodysType": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: object, required: [a], readOnly: true}]
`, readDistributed},
		"DefaultBesideTheBodysType": {"3.1.0", `      type: object
      properties: {a: {type: string}}
      oneOf: [{type: object, required: [a], default: {a: x}}]
`, readDistributed},
		"ComposedDeclarationDiffers": {"3.1.0", `      allOf: [{$ref: '#/components/schemas/Target'}]
      oneOf: [{required: [t], properties: {t: {type: integer}}}]
`, readDistributed},
		"ComposedReachesNoDeclaration": {"3.1.0", `      allOf: [{$ref: '#/components/schemas/Target'}]
      oneOf: [{properties: {z: {type: string}}}]
`, readDistributed},
		"ComposedRefDiffers": {"3.1.0", `      allOf: [{properties: {a: {$ref: '#/components/schemas/Target'}}}]
      oneOf: [{required: [a], properties: {a: {$ref: '#/components/schemas/Other'}}}]
`, readDistributed},
		"DeclaredInAComposedUnion": {"3.1.0", `      type: object
      allOf: [{anyOf: [{properties: {a: {type: string}}}, {required: [b]}]}]
      oneOf: [{required: [a], properties: {a: {type: string}}}]
`, readDistributed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.ComponentSpecVer(tc.version, restatingTargets+"    S:\n"+tc.schema)
			doc, diags := schema.LowerSpec(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)

			assert.Equal(t, tc.reading, unionReading(doc, "S"))
			assert.False(t, openapitest.HasDiagCodeAt(diags, diag.ValidationOnlyKeyword, "/components/schemas/S"),
				"%+v", diags)
		})
	}
}

// TestOneOf_CoDeclaredRestatementReadsReferencesAgainstTheirBase holds a
// property written alike to a declaration the body composes from under another
// $id to distribution: `node.json` there names another schema, so S's branch
// says what Spelled's spells out.
func TestOneOf_CoDeclaredRestatementReadsReferencesAgainstTheirBase(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    A: {$id: 'https://ex.test/a/node.json', type: string}
    B: {$id: 'https://ex.test/b/node.json', type: integer}
    Other:
      $id: 'https://ex.test/a/other.json'
      properties: {a: {type: object, properties: {x: {$ref: 'node.json'}}}}
    S:
      $id: 'https://ex.test/b/s.json'
      allOf: [{$ref: 'https://ex.test/a/other.json'}]
      oneOf: [{required: [a], properties: {a: {type: object, properties: {x: {$ref: 'node.json'}}}}}]
    Spelled:
      $id: 'https://ex.test/b/spelled.json'
      allOf: [{$ref: 'https://ex.test/a/other.json'}]
      oneOf: [{required: [a], properties: {a: {type: object, properties: {x: {$ref: 'https://ex.test/b/node.json'}}}}}]
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"S", "Spelled"} {
		assert.Equal(t, readDistributed, unionReading(doc, name), name)
	}
}

// TestOneOf_CoDeclaredBranchSayingMoreBesideANonModel holds a branch that
// writes a keyword declaring shape the body does not hold, where the body is no
// model to distribute into, to the union alone: a branch conjoins with the
// body's kind, so one writing a format alone is its flat twin writing the
// body's `type` too, as a bare `items` or `prefixItems` says array as the
// kind-inference policy reads it (GitHub #2108).
func TestOneOf_CoDeclaredBranchSayingMoreBesideANonModel(t *testing.T) {
	t.Parallel()
	for name, schemaText := range map[string]string{
		"ItemsBesideTheType": `      type: array
      oneOf:
        - {type: array, items: {$ref: '#/components/schemas/Target'}}
        - {type: array, items: {$ref: '#/components/schemas/Other'}}
`,
		"FormatBesideTheType": `      type: string
      oneOf: [{type: string, format: date}, {type: string, format: uri}]
`,
		"ItemsBesideANot": `      type: array
      oneOf: [{type: array, items: {type: string}, not: {minItems: 2}}]
`,
		"FormatBesideANot": `      type: string
      oneOf: [{type: string, format: date, not: {const: a}}]
`,
		"ConstBesideANot": `      type: string
      oneOf: [{type: string, const: a, not: {const: b}}]
`,
		"ItemsInABareBranch": `      type: array
      oneOf:
        - {items: {$ref: '#/components/schemas/Target'}}
        - {items: {$ref: '#/components/schemas/Other'}}
`,
		"PrefixItemsInABareBranch": `      type: array
      oneOf:
        - {prefixItems: [{$ref: '#/components/schemas/Target'}]}
        - {prefixItems: [{$ref: '#/components/schemas/Other'}]}
`,
		"FormatInABareBranch": `      type: string
      oneOf: [{format: date}, {format: uri}]
`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.ComponentSpecVer("3.1.0", restatingTargets+"    S:\n"+schemaText)
			doc, diags := schema.LowerSpec(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			assert.Equal(t, readAlone, unionReading(doc, "S"))
		})
	}
}

// TestOneOf_CoDeclaredBranchKeywordIsJudgedAloneAsBesideTheType holds every
// keyword of the 2020-12 vocabularies, and OpenAPI's own, to one verdict in a
// branch written alone and in one beside the body's `type`, and that verdict to
// whether the keyword declares shape. The list below is the decision for each
// keyword as the vocabulary table writes it, beside a body writing no element.
// $schema, $vocabulary and an $id with no relative reference beneath it name
// or configure the schema and say nothing of the value, so none is listed
// (GitHub #1859).
func TestOneOf_CoDeclaredBranchKeywordIsJudgedAloneAsBesideTheType(t *testing.T) {
	t.Parallel()
	declaresShape := []string{
		"$ref", "$dynamicRef", "allOf", "anyOf", "oneOf", "prefixItems",
		"items", "patternProperties", "additionalProperties", "unevaluatedProperties", "enum", "const",
		"default", "readOnly", "writeOnly", "format", "contentEncoding", "contentMediaType", "contentSchema",
		"discriminator", "xml", "unknownKeyword",
	}
	cases := []vocabCase{
		{keyword: "unevaluatedProperties holding a schema", write: "unevaluatedProperties: {type: string}", schemas: objectSchema},
		{keyword: "discriminator", write: "discriminator: {propertyName: p}", schemas: objectSchema},
		{keyword: "xml", write: "xml: {name: n}", schemas: objectSchema},
		{keyword: "externalDocs", write: "externalDocs: {url: 'https://example.com'}", schemas: objectSchema},
		{keyword: "example", write: "example: {p: x}", schemas: objectSchema},
		{keyword: "nullable", write: "nullable: true", schemas: objectSchema},
		{keyword: "x-note", write: "x-note: n", schemas: objectSchema},
		{keyword: "unknownKeyword", write: "unknownKeyword: 1", schemas: objectSchema},
	}
	readings := map[bool]string{false: string(ir.ReasonValidationOnly), true: readDistributed}
	keywords := slices.DeleteFunc(append(vocabularyCases(), cases...), func(tc vocabCase) bool {
		return tc.keyword == "type" // what a branch repeats the body with
	})
	for _, tc := range keywords {
		t.Run(tc.keyword, func(t *testing.T) {
			t.Parallel()
			_, others, _ := strings.Cut(tc.schemas, "\n")
			want := readings[slices.Contains(declaresShape, tc.keyword)]
			for _, branch := range []string{"{" + tc.write + "}", "{type: object, " + tc.write + "}"} {
				spec := openapitest.ComponentSpecVer("3.1.0", others+"    S:\n"+
					"      type: object\n      properties: {p: {type: string}}\n"+
					"      oneOf: ["+branch+", {required: [p]}]\n")
				doc, diags := schema.LowerSpec(t, spec)
				openapitest.RequireNoErrorDiags(t, diags)
				assert.Equal(t, want, unionReading(doc, "S"), "%s", branch)
			}
		})
	}
}

// TestOneOf_CoDeclaredUnionReadPastItsBudgetDeclaresShape holds a union read
// past a budget, in its body or in value sets its branches write together, to
// the degraded lowering: a reading cut short says nothing, and a value set cut
// short would otherwise read as admitting nothing, which every keyword restates.
// What a verdict does not need is not read: a branch writing only what is
// judged without the body leaves it unread, one restating the body's own
// keywords reads nothing it composes, one nesting nothing reads no declarations
// below it, and a place many branches restate is read once.
func TestOneOf_CoDeclaredUnionReadPastItsBudgetDeclaresShape(t *testing.T) {
	t.Parallel()
	var onePlace, oneNestedPlace, declared, booleans string
	for i := range schema.MaxAdmissionReads + 1 {
		onePlace += fmt.Sprintf("{required: [a], properties: {a: {type: string, minLength: %d}}}, ", i)
		oneNestedPlace += fmt.Sprintf("{properties: {o: {properties: {b: {type: string, minLength: %d}}}}}, ", i)
		declared += fmt.Sprintf("p%d: {type: string}, ", i)
		booleans += fmt.Sprintf("p%d: true, ", i)
	}
	members := make([]string, schema.MaxAdmissionMembers+1)
	for i := range members {
		members[i] = fmt.Sprintf("m%d", i)
	}
	halfMembers := strings.Join(members[:schema.MaxAdmissionMembers/2+1], ", ")
	conjuncts := "      allOf: [" + strings.Repeat("{description: c}, ", schema.MaxAdmissionReads) + "{description: c}]\n"
	// 80 conjuncts, 62 declaring `a`: reading what `a` nests would take the
	// verdict past the read budget, which reading only what it needs does not.
	var elsewhere string
	for i := range 18 {
		elsewhere += fmt.Sprintf("{properties: {z%d: {type: string}}}, ", i)
	}
	validation := string(ir.ReasonValidationOnly)
	for name, tc := range map[string]struct {
		schema string
		want   string
		why    string
	}{
		"ConjunctsPastTheReadBudget": {
			"      type: object\n      properties: {a: {type: string}}\n" +
				strings.Replace(conjuncts, "{description: c}]", "{properties: {b: {type: string}}}]", 1) +
				"      oneOf: [{properties: {b: {type: string, minLength: 1}}}]\n",
			readDistributed, "",
		},
		"OwnTypeBesideConjunctsPastTheReadBudget": {
			"      type: object\n      properties: {a: {type: string}}\n" + conjuncts +
				"      oneOf: [{type: object, required: [a]}]\n",
			validation, "",
		},
		"TypeAgainstAValueSetPastTheMemberBudget": {
			"      type: string\n      enum: [" + strings.Join(members, ", ") + "]\n" +
				"      oneOf: [{type: integer}]\n",
			string(ir.ReasonDegradedLowering), "",
		},
		"PropertyNestingNothingReadsNoNestedDeclarations": {
			"      type: object\n      properties: {a: {type: string}}\n      allOf: [" + elsewhere +
				strings.Repeat("{properties: {a: {type: string}}}, ", 61) + "{properties: {a: {type: string}}}]\n" +
				"      oneOf: [{required: [a], properties: {a: {type: string, minLength: 1}}}]\n",
			validation, "",
		},
		"TypeReadsNoDeclarations": {
			"      type: object\n      properties: {a: {type: string}}\n      allOf: [" +
				strings.Repeat("{description: c}, ", 199) + "{description: c}]\n" +
				"      oneOf: [{type: object, required: [a]}]\n",
			validation, "",
		},
		"BareBranchLeavesTheBodyUnread": {
			"      type: object\n      properties: {a: {type: string}}\n" + conjuncts +
				"      oneOf: [{required: [a]}]\n",
			validation, "",
		},
		"BranchesRestatingOnePropertyReadItOnce": {
			"      type: object\n      properties: {a: {type: string}}\n" +
				"      oneOf: [" + onePlace + "{required: [a]}]\n",
			validation, "",
		},
		"BranchesRestatingOneNestedPropertyReadItOnce": {
			"      type: object\n      properties: {o: {type: object, properties: {b: {type: string}}}}\n" +
				"      oneOf: [" + oneNestedPlace + "{required: [o]}]\n",
			validation, "",
		},
		"BooleanPropertiesReadNoDeclarations": {
			"      type: object\n      properties: {" + declared + "a: {type: string}}\n" +
				"      oneOf: [{properties: {" + booleans + "a: true}}, {required: [a]}]\n",
			validation, "",
		},
		"ABranchValueSetWithinTheMemberBudget": {
			"      type: object\n      properties: {a: {enum: [m0]}}\n" +
				"      oneOf: [{required: [a], properties: {a: {enum: [" + halfMembers + "]}}}]\n",
			validation, "",
		},
		"BranchValueSetsPastTheMemberBudgetTogether": {
			"      type: object\n      properties: {a: {enum: [m0]}}\n" +
				"      oneOf: [{required: [a], properties: {a: {enum: [" + halfMembers + "]}}}, " +
				"{properties: {a: {enum: [" + halfMembers + "]}}}]\n",
			readDistributed, "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", "    S:\n"+tc.schema))
			openapitest.RequireNoErrorDiags(t, diags)

			assert.Equal(t, tc.want, unionReading(doc, "S"))
			if name == "TypeAgainstAValueSetPastTheMemberBudget" {
				assert.Len(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/S"), 1,
					"the integer branch shares no kind with the string, so every branch is dead")
			}
			if tc.why != "" {
				assert.Contains(t,
					openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/S"),
					tc.why)
			}
		})
	}
}

// TestOneOf_CoDeclaredRestatementOfTheBodyItselfOutlastsItsComposition pins a
// branch restating only what the body itself writes, a property or its type,
// beside a composition of any length: the body's own reading settles it, so the
// union stays validation logic, where one restating what only the composition
// declares is read through it, and past the read budget declares shape
// (GitHub #1423).
func TestOneOf_CoDeclaredRestatementOfTheBodyItselfOutlastsItsComposition(t *testing.T) {
	t.Parallel()
	branches := map[string]string{
		"own property": "{required: [a], properties: {a: {type: string}}}",
		"own type":     "{type: object, required: [a]}",
		"composed":     "{required: [b], properties: {b: {type: integer}}}",
	}
	for _, links := range []int{50, 100, 128, 130, 300} {
		for shape, branch := range branches {
			t.Run(fmt.Sprintf("%s at %d links", shape, links), func(t *testing.T) {
				t.Parallel()
				doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", "    S:\n      type: object\n"+
					"      properties: {a: {type: string}}\n      allOf: [{$ref: '#/components/schemas/C1'}]\n"+
					"      oneOf: ["+branch+", {required: [b]}]\n"+chainOf(links, "C")))
				openapitest.RequireNoErrorDiags(t, diags)
				want := string(ir.ReasonValidationOnly)
				if shape == "composed" && links > 50 {
					want = readDistributed
				}
				assert.Equal(t, want, unionReading(doc, "S"))
			})
		}
	}
}

// TestOneOf_CoDeclaredOwnReadingSettlesInAnyBranchOrder pins that the body's own
// reading settles its branches as a set, in every order of them: where it runs
// out it settles none, however many it read first, and where it finishes it
// settles each it can, the first declaring shape included, spending nothing the
// whole reading then lacks (GitHub #1423).
func TestOneOf_CoDeclaredOwnReadingSettlesInAnyBranchOrder(t *testing.T) {
	t.Parallel()
	restating := func(from, to int) string {
		var properties []string
		for i := from; i < to; i++ {
			properties = append(properties, fmt.Sprintf("p%d: {type: string, minLength: 1}", i))
		}
		return "{properties: {" + strings.Join(properties, ", ") + "}}"
	}
	own := make([]string, 0, 260)
	for i := range 260 {
		own = append(own, fmt.Sprintf("p%d: {type: string}", i))
	}
	body := "    S:\n      type: object\n      properties: {b: {type: string}, " + strings.Join(own, ", ") + "}\n" +
		"      allOf: [{$ref: '#/components/schemas/C1'}]\n"
	for name, tc := range map[string]struct {
		branches [2]string
		want     string
	}{
		"running out": {[2]string{restating(0, 200), restating(200, 260)}, readDistributed},
		"finishing":   {[2]string{"{properties: {c: {type: integer, minimum: 1}}}", restating(0, 200)}, string(ir.ReasonValidationOnly)},
	} {
		for _, order := range [][2]int{{0, 1}, {1, 0}} {
			t.Run(fmt.Sprintf("%s, branch %d first", name, order[0]), func(t *testing.T) {
				t.Parallel()
				doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", body+
					"      oneOf: ["+tc.branches[order[0]]+", "+tc.branches[order[1]]+"]\n"+
					strings.Replace(chainOf(30, "C"), "properties: {b: {type: integer}}", "properties: {c: {type: integer}}", 1)))
				openapitest.RequireNoErrorDiags(t, diags)
				assert.Equal(t, tc.want, unionReading(doc, "S"))
			})
		}
	}
}

// chainOf declares links schemas named prefix and their index from 1, each
// composing the next, the last an object with an integer property b.
func chainOf(links int, prefix string) string {
	var out strings.Builder
	for i := 1; i < links; i++ {
		fmt.Fprintf(&out, "    %s%d: {allOf: [{$ref: '#/components/schemas/%s%d'}]}\n", prefix, i, prefix, i+1)
	}
	fmt.Fprintf(&out, "    %s%d: {type: object, properties: {b: {type: integer}}}\n", prefix, links)
	return out.String()
}

// TestOneOf_CoDeclaredShapelessBranchesAreValidationLogicAtEachPosition holds
// a union whose branches declare no shape to one verdict at a property, an
// element, a parameter, a request body and a response body, and one whose
// branch declares shape to the other: a branch ruling out the other's property,
// one narrowing and documenting beside the body's type, one repeating what the
// body composes, and one typing elements.
func TestOneOf_CoDeclaredShapelessBranchesAreValidationLogicAtEachPosition(t *testing.T) {
	t.Parallel()
	const body = `type: object, properties: {a: {type: string}, b: {type: string}}, `
	unions := map[string]struct {
		union string
		code  string
	}{
		"Not": {"{" + body + "oneOf: [" +
			"{required: [a], properties: {a: {type: string}}, not: {required: [b]}}, " +
			"{required: [b], properties: {b: {type: string}}, not: {required: [a]}}]}", diag.ValidationOnlyKeyword},
		"Narrowing": {"{" + body + "oneOf: [" +
			"{type: object, required: [a], minProperties: 1, x-note: n}, " +
			"{type: object, required: [b], maxProperties: 3, deprecated: true}]}", diag.ValidationOnlyKeyword},
		"Composed": {"{allOf: [{$ref: '#/components/schemas/Base'}], oneOf: [" +
			"{required: [a], properties: {a: {type: string}}}, " +
			"{required: [b], properties: {b: {type: string, description: d}}}]}", diag.ValidationOnlyKeyword},
		"Items": {"{" + body + "oneOf: [{required: [a], items: {type: string}}, {required: [b]}]}",
			diag.CompositionLowering},
	}
	for name, u := range unions {
		for _, version := range []string{"3.0.3", "3.1.0", "3.2.0"} {
			t.Run(name+"/"+version, func(t *testing.T) {
				t.Parallel()
				doc, _ := parseFull(t, unionAtEachPosition(version, u.union))
				openapitest.RequireNoErrorDiags(t, doc.Diagnostics)

				var got []string
				for _, diagnostic := range doc.Diagnostics {
					if diagnostic.Code == u.code {
						got = append(got, string(diagnostic.Provenance.Pointer))
					}
				}
				assert.ElementsMatch(t, []string{
					"/components/schemas/Holder/properties/one",
					"/components/schemas/Holder/properties/many/items",
					"/paths/~1z/post/parameters/0/schema",
					"/paths/~1z/post/requestBody/content/application~1json/schema",
					"/paths/~1z/post/responses/200/content/application~1json/schema",
				}, got, "%+v", doc.Diagnostics)
			})
		}
	}
}

// unionAtEachPosition is a document writing union at every position a schema
// is written: a property, an `items`, a parameter, a request body and a
// response body.
func unionAtEachPosition(version, union string) string {
	return `openapi: ` + version + `
info: {title: t, version: "1"}
paths:
  /z:
    post:
      operationId: render
      parameters:
        - {name: q, in: query, schema: ` + union + `}
      requestBody:
        content:
          application/json: {schema: ` + union + `}
      responses:
        "200":
          description: ok
          content:
            application/json: {schema: ` + union + `}
components:
  schemas:
    Base: {type: object, properties: {a: {type: string}, b: {type: string}}}
    Holder:
      type: object
      properties:
        one: ` + union + `
        many: {type: array, items: ` + union + `}
`
}

// comboRefStealSpec is the co-declared union of Base with A|B, plus one $ref
// aimed at a union branch's own pointer. The two orders of the same four
// components must lower identically: the branch pointer denotes the branch
// schema in both, and the variants are Morphic's own nodes in both.
func comboRefStealSpec(branch int, outsiderFirst bool) string {
	outsider := fmt.Sprintf(
		"    Outsider: {type: object, properties: {x: {$ref: '#/components/schemas/Combo/oneOf/%d'}}}\n", branch)
	combo := `    Base: {type: object, properties: {id: {type: string}}}
    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    Combo:
      allOf: [{$ref: '#/components/schemas/Base'}]
      oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]
`
	if outsiderFirst {
		return openapitest.ComponentSpec(outsider + combo)
	}
	return openapitest.ComponentSpec(combo + outsider)
}

// comboDiscriminatedSpec is the union A|B co-declared with an allOf subtype of
// a discriminated Base, whose mapping routes to it and so keeps it a subtype,
// and the base and the schemas naming it are permutable against each other —
// components lower in source order.
func comboDiscriminatedSpec(baseFirst bool) string {
	base := `    Base:
      type: object
      properties: {kind: {type: string}}
      discriminator:
        propertyName: kind
        mapping: {combo: '#/components/schemas/Combo'}
`
	rest := `    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    Combo:
      allOf: [{$ref: '#/components/schemas/Base'}]
      oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]
`
	if baseFirst {
		return openapitest.ComponentSpec(base + rest)
	}
	return openapitest.ComponentSpec(rest + base)
}

// TestOneOf_ABranchPropertyWrittenNullDeclaresNoShape pins a union branch
// writing a property as no schema, which states nothing of its values
// (docs/compilers/openapi.md#null-schema), beside a body declaring the
// property: the branch leaves nothing more to say of it, so the union is kept
// verbatim as validation-only, and the load phase's error at the null is the
// only one.
func TestOneOf_ABranchPropertyWrittenNullDeclaresNoShape(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    S:
      type: object
      properties: {a: {type: string}}
      oneOf: [{required: [a], properties: {a: null}}]
`))
	entry, ok := typeByName(doc, "S").Common().Unmodeled["openapi:oneOf"]
	require.True(t, ok, "the union is kept verbatim")
	assert.Equal(t, ir.ReasonValidationOnly, entry.Reason)
	var errs []jsontext.Pointer
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityError {
			errs = append(errs, diagnostic.Provenance.Pointer)
		}
	}
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/S/oneOf/0/properties/a"}, errs)
}

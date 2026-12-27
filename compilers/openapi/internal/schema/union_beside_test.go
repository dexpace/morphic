// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/ir"
)

// TestOneOf_CoDeclaredKeywordsEveryBranchSaysLeaveTheUnionAlone pins the body
// that adds nothing to its branches (docs/compilers/openapi.md#union-beside-structure):
// a `type` naming every kind they admit, and a `format`, `enum`, `const` or
// `items` each is held to, leave the union alone, keeping and reporting
// nothing, beside a discriminator too. A `format` not every branch says stays
// beside the union; branches declaring no shape and a discriminator routing
// to a branch composing the body keep the body. Beside a string, a null
// branch is dead, the one live branch the position's node keeping its union,
// and branches of a format alone conjoin with it, a Union of the encodings.
func TestOneOf_CoDeclaredKeywordsEveryBranchSaysLeaveTheUnionAlone(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    V4: {type: string, format: ipv4}
    V6: {type: string, format: ipv6}
    A: {type: object, properties: {a: {type: string}}}
    Bare: {anyOf: [{$ref: '#/components/schemas/V4'}, {$ref: '#/components/schemas/V6'}]}
    Typed: {type: string, anyOf: [{$ref: '#/components/schemas/V4'}, {$ref: '#/components/schemas/V6'}]}
    Formatted: {type: string, format: ipv4, anyOf: [{$ref: '#/components/schemas/V4'}, {type: string, format: ipv4, maxLength: 15}]}
    Valued: {enum: [a, b, c], oneOf: [{type: string, enum: [a]}, {type: string, enum: [b, c]}]}
    CA: {type: string, const: a}
    EA: {type: string, enum: [a], description: an a}
    Constant: {const: a, anyOf: [{$ref: '#/components/schemas/CA'}, {$ref: '#/components/schemas/EA'}]}
    Listed:
      type: array
      items: {type: string}
      anyOf: [{type: array, items: {type: string, format: uuid}}, {type: array, items: {type: string, format: date}}]
    Objects: {type: object, oneOf: [{$ref: '#/components/schemas/A'}, {type: object, properties: {b: {type: string}}}]}
    NullAdmitted: {type: [string, 'null'], oneOf: [{$ref: '#/components/schemas/V4'}, {type: 'null'}]}
    FormatNotSaid: {type: string, format: ipv4, anyOf: [{type: string}, {$ref: '#/components/schemas/V4'}]}
    NullLeftOut: {type: string, oneOf: [{$ref: '#/components/schemas/V4'}, {type: 'null'}]}
    Untyped: {type: string, anyOf: [{format: ipv4}, {format: ipv6}]}
    Shapeless: {type: string, oneOf: [{type: string, pattern: '^a'}, {type: string, pattern: '^b'}]}
    Discriminated:
      type: object
      discriminator: {propertyName: kind}
      oneOf: [{$ref: '#/components/schemas/A'}]
    DiscriminatedBase:
      type: object
      discriminator: {propertyName: kind}
      oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/Sub'}]
    Sub: {allOf: [{$ref: '#/components/schemas/DiscriminatedBase'}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)

	bare, ok := typeByName(doc, "Bare").(*ir.Union)
	require.True(t, ok)
	typed, ok := typeByName(doc, "Typed").(*ir.Union)
	require.True(t, ok, "a type every branch says leaves the union alone")
	assert.Equal(t, bare.Variants, typed.Variants, "as its bare spelling lowers")
	for _, name := range []string{"Typed", "Formatted", "Valued", "Constant", "Listed", "Objects", "Discriminated"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s lowers to its union; got %T", name, typeByName(doc, name))
		assert.Empty(t, union.Unmodeled, "%s keeps nothing: each keyword beside it is said", name)
		assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/"+name), name)
		assert.False(t, openapitest.HasDiagCodeAt(diags, diag.CompositionLowering, "/components/schemas/"+name), name)
	}

	alias, ok := typeByName(doc, "NullAdmitted").(*ir.Scalar)
	require.True(t, ok, "the union alone collapses to its one other branch")
	assert.Equal(t, &ir.TypeRef{Target: componentID("V4"), Nullable: true}, alias.Base)

	discriminated := typeByName(doc, "Discriminated").(*ir.Union)
	require.NotNil(t, discriminated.Discriminator, "the discriminator routes the union")
	assert.Equal(t, "kind", discriminated.Discriminator.PropertyName)

	formatNotSaid, ok := typeByName(doc, "FormatNotSaid").(*ir.Union)
	require.True(t, ok, "the type is said, so the union is the position")
	assert.Contains(t, formatNotSaid.Unmodeled, "openapi:format", "and the format no branch but one says stays beside it")

	for name, reading := range map[string]ir.UnmodeledReason{
		"Shapeless": ir.ReasonValidationOnly, "DiscriminatedBase": ir.ReasonDegradedLowering,
	} {
		assert.Equal(t, string(reading), unionReading(doc, name), "%s keeps its body", name)
	}
	nullLeftOut, ok := typeByName(doc, "NullLeftOut").(*ir.Scalar)
	require.True(t, ok, "the union's one live branch is the position's node")
	assert.Equal(t, &ir.TypeRef{Target: componentID("V4")}, nullLeftOut.Base)
	assert.Equal(t, string(ir.ReasonDegradedLowering), unionReading(doc, "NullLeftOut"), "the union holding the dead null is kept")
	assert.Equal(t, readDistributed, unionReading(doc, "Untyped"), "a Union of the encodings conjoined with the string")
}

// TestOneOf_CoDeclaredInlineBranchIsConjoinedByItsNode pins that a union
// beside a model body distributes across an inline branch as across a $ref one
// (docs/compilers/openapi.md#union-beside-structure): the branch lowers at its
// own pointer, which an outside $ref to it finds too, and each variant composes
// the body with that node, one redeclaring a property of the body among them,
// whose variant takes the narrower declaration. A branch admitting no object
// is no variant: the Union keeps it verbatim, the schema warning of it. A bare
// null branch is no variant, and a body writing `type: object` leaves the
// reference to the position non-nullable.
func TestOneOf_CoDeclaredInlineBranchIsConjoinedByItsNode(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Shape:
      type: object
      properties: {id: {type: string}, kind: {type: string}}
      oneOf:
        - {type: object, properties: {radius: {type: number}}}
        - {properties: {kind: {type: string, enum: [square]}, side: {type: number}}, required: [side]}
        - {type: string}
    Outside: {$ref: '#/components/schemas/Shape/oneOf/0'}
    WithNull:
      type: object
      properties: {id: {type: string}}
      oneOf: [{type: object, properties: {radius: {type: number}}}, {type: 'null'}]
`))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, validated(t, doc), "the document must validate")

	shape, ok := typeByName(doc, "Shape").(*ir.Union)
	require.True(t, ok, "the union is the value")
	require.Len(t, shape.Variants, 2, "no instance of the body is a string")
	assert.JSONEq(t, `{"type":"string"}`, string(shape.Unmodeled["openapi:oneOf/2"].Value), "the branch is kept")
	assert.Equal(t, ir.ReasonDegradedLowering, shape.Unmodeled["openapi:oneOf/2"].Reason)
	assert.Len(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/Shape"), 1, "one warning")
	branches := []ir.TypeID{"type/anonymous/components/schemas/Shape/oneOf/0", "type/anonymous/components/schemas/Shape/oneOf/1"}
	for i := range shape.Variants {
		model, ok := doc.Types[shape.Variants[i].Type.Target].(*ir.Model)
		require.True(t, ok, "variant %d is a composed model", i)
		require.Len(t, model.Properties, 2, "the body rides on variant %d", i)
		kind := model.Properties[1]
		if i == 1 {
			// The branch pins kind, narrower than the body's string, so the
			// variant declares the member as its branch does, under an identity
			// of its own (docs/compilers/openapi.md#allof-redeclared-property).
			assert.Equal(t, ir.PropertyID("property/composed/components/schemas/Shape/oneOf/1/allOf/allOf/properties/kind"), kind.ID)
			assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Shape/oneOf/1/properties/kind"), kind.Type.Target)
		} else {
			assert.Equal(t, ir.PropertyID("property/openapi/components/schemas/Shape/properties/kind"), kind.ID,
				"under the one identity the body declares it with")
		}
		require.NotNil(t, model.Base)
		assert.Equal(t, branches[i], model.Base.Target, "variant %d conjoins its branch", i)
	}
	redeclaring, ok := doc.Types[branches[1]].(*ir.Model)
	require.True(t, ok, "the branch redeclaring kind is a model of its own")
	assert.Equal(t, "kind", redeclaring.Properties[0].WireName)

	assert.Equal(t, branches[0], useTargetOf(t, typeByName(doc, "Outside")), "an outside $ref finds the branch node, not the variant")

	withNull, ok := typeByName(doc, "WithNull").(*ir.Union)
	require.True(t, ok, "the union distributes past its null branch")
	require.Len(t, withNull.Variants, 1)
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/WithNull/oneOf/0"),
		doc.Types[withNull.Variants[0].Type.Target].(*ir.Model).Base.Target)
}

// TestOneOf_CoDeclaredBareRequiredConjoinsObjectBranches pins a body writing
// `required` with no type beside branches that admit only an object or null:
// each variant requires the names of its branch, which keeps its null, an
// `items` beside it among what the union keeps, and a branch read past the
// reading's caps still names its kind. A branch declaring an object over Cyc,
// a loop of one hop and reported as one, distributes, and a branch of another
// kind, which no body keyword applies to, is its own node beside the object's
// composed variant (docs/compilers/openapi.md#union-beside-structure, GitHub
// #2046).
func TestOneOf_CoDeclaredBareRequiredConjoinsObjectBranches(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    A: {type: object, properties: {a: {type: string}}}
    Required: {required: [a, b], oneOf: [{$ref: '#/components/schemas/A'}]}
    Nullable:
      required: [a]
      anyOf: [{$ref: '#/components/schemas/A'}, {type: [object, 'null'], properties: {c: {type: string}}}]
    BesideString: {required: [a], oneOf: [{$ref: '#/components/schemas/A'}, {type: string}]}
    BesideItems: {required: [a], items: {type: string}, oneOf: [{$ref: '#/components/schemas/A'}]}
    PastTheCaps: {required: [a], oneOf: [{$ref: '#/components/schemas/A'}, {type: object, allOf: [{$ref: '#/components/schemas/D0'}]}]}
    Cyc: {allOf: [{$ref: '#/components/schemas/Cyc'}]}
    OnACycle: {required: [a], oneOf: [{$ref: '#/components/schemas/A'}, {type: object, allOf: [{$ref: '#/components/schemas/Cyc'}]}]}
`+deepChain(300)))
	var errs []string
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityError {
			errs = append(errs, diagnostic.Code+" "+string(diagnostic.Provenance.Pointer))
		}
	}
	assert.Equal(t, []string{diag.CyclicRef + " /components/schemas/Cyc"}, errs, "the one error is Cyc's loop of a hop to itself")

	required, ok := typeByName(doc, "Required").(*ir.Union)
	require.True(t, ok)
	require.Len(t, required.Variants, 1)
	model, ok := doc.Types[required.Variants[0].Type.Target].(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, []string{"a", "b"}, model.RequiredProperties)
	require.NotNil(t, model.Base)
	assert.Equal(t, componentID("A"), model.Base.Target)

	nullable, ok := typeByName(doc, "Nullable").(*ir.Union)
	require.True(t, ok)
	require.Len(t, nullable.Variants, 2)
	assert.False(t, nullable.Variants[0].Type.Nullable)
	assert.True(t, nullable.Variants[1].Type.Nullable, "a required list leaves the branch's null alone")

	for name, variants := range map[string]int{"BesideItems": 1, "PastTheCaps": 2} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, name)
		assert.Len(t, union.Variants, variants, name)
		assert.Equal(t, name == "BesideItems", keepsKey(union.Unmodeled, "openapi:items"), name)
	}
	// A branch that is a declared object distributes though it composes a
	// reference loop: the loop is the top type and cuts nothing.
	assert.Equal(t, "distributed", unionReading(doc, "OnACycle"))
	besideString, ok := typeByName(doc, "BesideString").(*ir.Union)
	require.True(t, ok, "the body distributes by kind")
	require.Len(t, besideString.Variants, 2)
	object, ok := doc.Types[besideString.Variants[0].Type.Target].(*ir.Model)
	require.True(t, ok, "the object branch composes the body")
	require.NotNil(t, object.Base)
	assert.Equal(t, componentID("A"), object.Base.Target)
	assert.Equal(t, []string{"a"}, object.RequiredProperties)
	assert.False(t, strings.HasPrefix(string(besideString.Variants[1].Type.Target), "type/composed/"),
		"no body keyword applies to the string branch, which is its own node")
	assert.False(t, slices.ContainsFunc(diags, func(diagnostic ir.Diagnostic) bool {
		return diagnostic.Provenance.Pointer == jsontext.Pointer("/components/schemas/BesideString") &&
			strings.Contains(diagnostic.Message, "the rest is not a model")
	}), "%+v", diags)
}

// keepsKey reports whether unmodeled keeps an entry under key.
func keepsKey(unmodeled ir.Unmodeled, key string) bool {
	_, ok := unmodeled[key]
	return ok
}

// deepChain declares D0 to Dn, each an allOf naming the next and Dn an object,
// a chain whose read runs past what one reading of a schema may read.
func deepChain(n int) string {
	var builder strings.Builder
	for i := range n {
		fmt.Fprintf(&builder, "    D%d: {allOf: [{$ref: '#/components/schemas/D%d'}]}\n", i, i+1)
	}
	fmt.Fprintf(&builder, "    D%d: {type: object}\n", n)
	return builder.String()
}

// TestOneOf_CoDeclaredBesideAComposingAllOfDistributes pins that an allOf that
// composes is a body a union beside it distributes across, as one that refines
// is not (docs/compilers/openapi.md#allof-refinement): two $refs, or an inline
// branch an object, lower to a union of models composed over each branch, in
// either declaration order.
func TestOneOf_CoDeclaredBesideAComposingAllOfDistributes(t *testing.T) {
	t.Parallel()
	for _, doc := range discriminatedOrders(t, "3.1.0", `    TwoRefs:
      allOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]
      oneOf: [{$ref: '#/components/schemas/C'}, {$ref: '#/components/schemas/D'}]
    Inline:
      allOf: [{type: object, properties: {a: {type: string}}}]
      anyOf: [{$ref: '#/components/schemas/C'}, {$ref: '#/components/schemas/D'}]
`, `    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    C: {type: object, properties: {c: {type: string}}}
    D: {type: object, properties: {d: {type: string}}}
`) {
		for _, name := range []string{"TwoRefs", "Inline"} {
			assert.Equal(t, readDistributed, unionReading(doc, name), name)
		}
	}
}

// TestAllOf_AUnionEntryDistributesAsBesideTheAllOf pins a oneOf or anyOf
// written as an inline allOf entry, which distributes as the same union beside
// the allOf does (docs/compilers/openapi.md#union-beside-structure): the
// variants match the beside spelling's, inline branches conjoined by their own
// nodes, the entry keeps nothing, another folds onto the union, a null branch
// is no variant, and an unexpanded $dynamicRef stays beside it. Of a oneOf and
// an anyOf declaring shape, the oneOf distributes in either order. One
// declaring none, the anyOf, one beside the schema's union, one past the flattening
// depth and one beside a $ref stay with their entry; an enum beside decides.
func TestAllOf_AUnionEntryDistributesAsBesideTheAllOf(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    Branch:
      allOf:
        - {type: object, anyOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}
        - {type: object, required: [id], properties: {id: {type: string}}}
    Beside:
      type: object
      required: [id]
      properties: {id: {type: string}}
      anyOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]
    Inline:
      allOf:
        - oneOf: [{type: object, properties: {x: {type: string}}}, {type: object, properties: {y: {type: string}}}]
        - {properties: {enabled: {type: boolean}}}
    WithShapeless:
      allOf:
        - oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]
        - anyOf: [{required: [a]}, {required: [b]}]
        - {type: object, properties: {c: {type: string}}}
    Outside: {$ref: '#/components/schemas/Inline/allOf/0/oneOf/1'}
    Shapeless:
      allOf:
        - anyOf: [{required: [p]}, {required: [q]}]
        - {type: object, properties: {p: {type: string}, q: {type: string}}}
    Two:
      allOf:
        - oneOf: [{$ref: '#/components/schemas/A'}]
        - anyOf: [{$ref: '#/components/schemas/B'}]
        - {type: object, properties: {c: {type: string}}}
    TwoRev:
      allOf:
        - anyOf: [{$ref: '#/components/schemas/B'}]
        - oneOf: [{$ref: '#/components/schemas/A'}]
        - {type: object, properties: {c: {type: string}}}
    BesideToo:
      allOf:
        - oneOf: [{$ref: '#/components/schemas/A'}]
        - {type: object, properties: {c: {type: string}}}
      anyOf: [{$ref: '#/components/schemas/B'}]
    NullBranch:
      allOf:
        - oneOf: [{$ref: '#/components/schemas/A'}, {type: 'null'}]
        - {type: object, properties: {c: {type: string}}}
    Annotated:
      allOf:
        - oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]
        - {description: mine, properties: {c: {type: string}}}
    AnnotatedBeside:
      allOf:
        - {description: mine, properties: {c: {type: string}}}
      oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]
    Node: {$dynamicAnchor: node, type: object, properties: {n: {type: string}}}
    DynamicRef:
      $dynamicRef: '#node'
      allOf:
        - oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]
        - {type: object, properties: {c: {type: string}}}
    RefBranch:
      allOf:
        - {$ref: '#/components/schemas/A', oneOf: [{$ref: '#/components/schemas/B'}]}
        - {type: object, properties: {c: {type: string}}}
    EnumBeside:
      type: string
      enum: [x, y]
      allOf: [{oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}]
    Capped:
      allOf:
        - `+strings.Repeat("{allOf: [", schemaast.MaxFlattenDepth)+
		`{allOf: [{type: object}], oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}`+
		strings.Repeat("]}", schemaast.MaxFlattenDepth)+`
        - {type: object, properties: {c: {type: string}}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, validated(t, doc), "the document must validate")

	branch, beside := variantModels(t, doc, "Branch"), variantModels(t, doc, "Beside")
	require.Len(t, branch, 2)
	for i := range branch {
		require.NotNil(t, branch[i].Base)
		assert.Equal(t, beside[i].Base, branch[i].Base, "variant %d conjoins the branch the beside spelling's does", i)
		require.Len(t, branch[i].Properties, 1)
		assert.Equal(t, "id", branch[i].Properties[0].WireName)
		assert.True(t, branch[i].Properties[0].Required)
		assert.Empty(t, branch[i].Unmodeled, "the branch keeps nothing: its union is the variants' to give")
	}
	assert.Contains(t,
		openapitest.DiagMessageAt(t, diags, diag.CompositionLowering, ir.SeverityInfo, "/components/schemas/Branch"),
		"written on an allOf entry")

	nullBranch := variantModels(t, doc, "NullBranch")
	require.Len(t, nullBranch, 1, "the null branch is no variant")
	require.NotNil(t, nullBranch[0].Base)
	assert.Equal(t, componentID("A"), nullBranch[0].Base.Target)

	inline := variantModels(t, doc, "Inline")
	require.Len(t, inline, 2)
	for i, model := range inline {
		require.NotNil(t, model.Base)
		assert.Equal(t, ir.TypeID(fmt.Sprintf("type/anonymous/components/schemas/Inline/allOf/0/oneOf/%d", i)), model.Base.Target)
	}
	assert.Equal(t, inline[1].Base.Target, useTargetOf(t, typeByName(doc, "Outside")), "an outside $ref finds the branch node")

	withShapeless, ok := typeByName(doc, "WithShapeless").(*ir.Union)
	require.True(t, ok)
	assert.Equal(t, ir.ReasonValidationOnly, withShapeless.Unmodeled["openapi:anyOf"].Reason,
		"the union declaring no shape is kept once, on the Union, as validation logic")
	for _, model := range variantModels(t, doc, "WithShapeless") {
		assert.Empty(t, model.Unmodeled, "a variant keeps nothing of its own")
	}

	shapeless, ok := typeByName(doc, "Shapeless").(*ir.Model)
	require.True(t, ok, "Shapeless stays a model; got %T", typeByName(doc, "Shapeless"))
	assert.Contains(t, shapeless.Unmodeled, "openapi:anyOf", "Shapeless keeps its union")
	// Past the flattening depth the kinds' own read is cut, so the position is
	// the top type keeping its allOf whole, the union inside it.
	capped, ok := typeByName(doc, "Capped").(*ir.Scalar)
	require.True(t, ok, "Capped is the top type; got %T", typeByName(doc, "Capped"))
	require.NotNil(t, capped.Base)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveAny), capped.Base.Target)
	assert.Contains(t, capped.Unmodeled, "openapi:allOf", "Capped keeps its allOf whole")
	for name, anyOf := range map[string]string{"Two": "openapi:anyOf", "TwoRev": "openapi:anyOf"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s distributes its oneOf; got %T", name, typeByName(doc, name))
		assert.True(t, union.Exclusive, name)
		assert.Equal(t, []string{anyOf}, slices.Sorted(maps.Keys(union.Unmodeled)), "%s keeps its anyOf once, on the Union", name)
		for _, model := range variantModels(t, doc, name) {
			require.NotNil(t, model.Base)
			assert.Equal(t, componentID("A"), model.Base.Target, name)
			assert.Empty(t, model.Unmodeled, name)
		}
	}
	// An entry's union beside its $ref is the position's, as one on an entry
	// of its own is: it distributes across what the rest composes.
	refBranch := variantModels(t, doc, "RefBranch")
	require.Len(t, refBranch, 1)
	require.NotNil(t, refBranch[0].Base)
	assert.Equal(t, componentID("A"), refBranch[0].Base.Target)

	enum, ok := typeByName(doc, "EnumBeside").(*ir.Enum)
	require.True(t, ok, "the enum beside the allOf decides it; got %T", typeByName(doc, "EnumBeside"))
	assert.Contains(t, enum.Unmodeled, "openapi:oneOf", "each conjunct the value set was chosen over is kept under its keyword")
	annotated, ok := typeByName(doc, "Annotated").(*ir.Union)
	require.True(t, ok)
	assert.Equal(t, "mine", annotated.Docs.Description, "another branch folds onto the union, as beside the allOf")
	besideDocs := typeByName(doc, "AnnotatedBeside").Common().Docs
	assert.Equal(t, besideDocs, annotated.Docs)
	for _, model := range variantModels(t, doc, "Annotated") {
		assert.Empty(t, model.Unmodeled, "a branch folding whole is kept on no variant")
	}
	dynamic, ok := typeByName(doc, "DynamicRef").(*ir.Union)
	require.True(t, ok, "beside a $dynamicRef it keeps unexpanded, the entry union distributes as beside the allOf")
	assert.Contains(t, dynamic.Unmodeled, "openapi:$dynamicRef")
	besideToo, ok := typeByName(doc, "BesideToo").(*ir.Union)
	require.True(t, ok)
	assert.True(t, besideToo.Exclusive, "the entry's oneOf is chosen over the anyOf beside the allOf")
	assert.Contains(t, besideToo.Unmodeled, "openapi:anyOf", "which is kept once, under its keyword")
}

// TestAllOf_ADiscriminatedEntryUnionDistributesAsBeside pins a union on an allOf
// entry beside a discriminator, on its entry or beside the allOf
// (docs/compilers/openapi.md#union-beside-structure): it distributes as the
// same union beside the body does, the discriminator routing the composed
// variants, a mapping's entries and the routes implied by name alike, its
// branch keeping nothing, in either declaration order. A schema composing it
// that the union does not list carries no tag. Two discriminators written
// alike are one, routing the union; one routing to branches composing the
// schema keeps the union whole with its branch, the model holding the
// schema's own (GitHub #1698).
func TestAllOf_ADiscriminatedEntryUnionDistributesAsBeside(t *testing.T) {
	t.Parallel()
	const cardBank = "oneOf: [{$ref: '#/components/schemas/Card'}, {$ref: '#/components/schemas/Bank'}]"
	const method = "discriminator: {propertyName: method}"
	for _, doc := range discriminatedOrders(t, "3.1.0", `    Payment:
      allOf:
        - {type: object, properties: {amount: {type: integer}}}
        - {`+cardBank+`, `+method+`}
    Refund:
      `+method+`
      allOf:
        - {type: object, properties: {amount: {type: integer}}}
        - {`+cardBank+`}
    Mapped:
      allOf:
        - {type: object, properties: {amount: {type: integer}}}
        - {`+cardBank+`, discriminator: {propertyName: method, mapping: {card: '#/components/schemas/Card'}}}
    Both:
      `+method+`
      allOf:
        - {type: object, properties: {amount: {type: integer}}}
        - {`+cardBank+`, `+method+`}
    Root:
      `+method+`
      allOf:
        - {type: object, properties: {method: {type: string}}}
        - {oneOf: [{$ref: '#/components/schemas/Sub1'}, {$ref: '#/components/schemas/Sub2'}]}
    Sub: {allOf: [{$ref: '#/components/schemas/Refund'}]}
`, `    Beside: {type: object, properties: {amount: {type: integer}}, `+cardBank+`, `+method+`}
    Sub1: {allOf: [{$ref: '#/components/schemas/Root'}, {properties: {one: {type: string}}}]}
    Sub2: {allOf: [{$ref: '#/components/schemas/Root'}, {properties: {two: {type: string}}}]}
    Card: {type: object, required: [method], properties: {method: {type: string}, last4: {type: string}}}
    Bank: {type: object, required: [method], properties: {method: {type: string}, iban: {type: string}}}
`) {
		want := routedBases(t, doc, "Beside")
		require.Equal(t, map[string]ir.TypeID{"Card": componentID("Card"), "Bank": componentID("Bank")}, want)
		for _, name := range []string{"Payment", "Refund"} {
			assert.Equal(t, want, routedBases(t, doc, name), name)
			for _, model := range variantModels(t, doc, name) {
				assert.Empty(t, model.Unmodeled, "%s: the branch gives its union and discriminator up", name)
			}
		}
		assert.Equal(t, map[string]ir.TypeID{"card": componentID("Card"), "Bank": componentID("Bank")},
			routedBases(t, doc, "Mapped"), "a mapping entry routes beside the route a name implies")
		// Two discriminators written alike are one writing, beside the
		// union beside it.
		both, ok := typeByName(doc, "Both").(*ir.Union)
		require.True(t, ok, "Both distributes; got %T", typeByName(doc, "Both"))
		require.NotNil(t, both.Discriminator)
		root, ok := typeByName(doc, "Root").(*ir.Model)
		require.True(t, ok, "Root keeps its union; got %T", typeByName(doc, "Root"))
		require.NotNil(t, root.Discriminator)
		assert.Contains(t, root.Unmodeled, "openapi:oneOf")
		assert.Equal(t, "Sub1", typeByName(doc, "Sub1").(*ir.Model).DiscriminatorValue, "a subtype the union lists")
		sub, ok := typeByName(doc, "Sub").(*ir.Model)
		require.True(t, ok)
		assert.Empty(t, sub.DiscriminatorValue, "a schema the union does not list narrows it, untagged")
	}
}

// TestAllOf_AHierarchyBaseEntryUnionHoldsItsDiscriminatorToItsRoutes pins a
// union on an allOf entry whose schema's discriminator routes to a branch
// composing the schema (docs/compilers/openapi.md#union-beside-structure): the
// union is kept under its keyword. Mixed's entry routing to Cat, no subtype, is
// kept alone, its routes to itself and Puppy typed; ByName's route to Cat by
// the name its branch names is set aside alike, its routes to itself and Kitten
// typed. The document validates in either declaration order.
func TestAllOf_AHierarchyBaseEntryUnionHoldsItsDiscriminatorToItsRoutes(t *testing.T) {
	t.Parallel()
	for _, doc := range discriminatedOrders(t, "3.1.0", `    Mixed:
      discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}
      allOf:
        - {type: object, properties: {kind: {type: string}}}
        - oneOf: [{$ref: '#/components/schemas/Puppy'}, {$ref: '#/components/schemas/Cat'}]
    ByName:
      discriminator: {propertyName: kind}
      allOf:
        - {type: object, properties: {kind: {type: string}}}
        - oneOf: [{$ref: '#/components/schemas/Kitten'}, {$ref: '#/components/schemas/Cat'}]
`, `    Puppy:
      allOf: [{$ref: '#/components/schemas/Mixed'}, {type: object, properties: {age: {type: integer}}}]
    Kitten:
      allOf: [{$ref: '#/components/schemas/ByName'}, {type: object, properties: {age: {type: integer}}}]
    Cat: {type: object, properties: {kind: {type: string}, meow: {type: boolean}}}
`) {
		mixed, ok := typeByName(doc, "Mixed").(*ir.Model)
		require.True(t, ok, "Mixed is a hierarchy's base; got %T", typeByName(doc, "Mixed"))
		require.NotNil(t, mixed.Discriminator, "Mixed keeps the routes to itself and Puppy")
		assert.Equal(t, map[string]ir.TypeID{"Puppy": componentID("Puppy"), "Mixed": componentID("Mixed")}, mixed.Discriminator.Mapping)
		assert.NotContains(t, mixed.Unmodeled, "openapi:discriminator", "the discriminator is not kept whole")
		assert.Contains(t, mixed.Unmodeled, "openapi:oneOf", "Mixed: the union is kept under its keyword")
		assert.Len(t, diagsAtPointer(doc.Diagnostics, diag.UnmodeledConstruct, "/components/schemas/Mixed/discriminator/mapping/cat"), 1,
			"the entry routing to Cat, no subtype, is kept alone and reported")
		byName, ok := typeByName(doc, "ByName").(*ir.Model)
		require.True(t, ok, "ByName is a hierarchy's base; got %T", typeByName(doc, "ByName"))
		require.NotNil(t, byName.Discriminator, "ByName keeps the routes to itself and Kitten")
		assert.Equal(t, map[string]ir.TypeID{"Kitten": componentID("Kitten"), "ByName": componentID("ByName")}, byName.Discriminator.Mapping)
		assert.NotContains(t, byName.Unmodeled, "openapi:discriminator", "the discriminator is not kept whole")
		assert.Contains(t, byName.Unmodeled, "openapi:oneOf", "ByName: the union is kept under its keyword")
		assert.Len(t, diagsAtPointer(doc.Diagnostics, diag.UnmodeledConstruct, "/components/schemas/ByName/allOf/1/oneOf/1"), 1,
			"the branch naming Cat, no subtype, routes nothing, and is reported")
	}
}

// TestAllOf_ADiscriminatedEntryUnionReportsItsMappingAtTheEntry pins where a
// mapping entry of a discriminator written on an allOf entry that names no
// schema is reported: at the mapping entry, under the allOf entry writing it.
func TestAllOf_ADiscriminatedEntryUnionReportsItsMappingAtTheEntry(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Payment:
      allOf:
        - {type: object, properties: {amount: {type: integer}}}
        - oneOf: [{$ref: '#/components/schemas/Card'}, {$ref: '#/components/schemas/Bank'}]
          discriminator: {propertyName: method, mapping: {gone: '#/components/schemas/Gone'}}
    Card: {type: object, properties: {last4: {type: string}}}
    Bank: {type: object, properties: {iban: {type: string}}}
`))
	assert.Len(t, diagsAtPointer(diags, diag.UnresolvedRef, "/components/schemas/Payment/allOf/1/discriminator/mapping/gone"), 1, "%+v", diags)
}

// TestAllOf_AnEntryDiscriminatorKeepsWhatNoFieldHolds pins where the extensions
// and undefined keys of a discriminator an allOf entry writes beside its union
// go: a branch has no node, so they ride on the Union holding the discriminator,
// the position's own scoped by their path from it, a routed subtype's minted
// Union's by the keyword, each reported as such a key is anywhere.
func TestAllOf_AnEntryDiscriminatorKeepsWhatNoFieldHolds(t *testing.T) {
	t.Parallel()
	const cardBank = "oneOf: [{$ref: '#/components/schemas/Card'}, {$ref: '#/components/schemas/Bank'}]"
	const disc = "discriminator: {propertyName: method, x-note: kept, extra: 1}"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Payment:
      allOf: [{type: object, properties: {amount: {type: integer}}}, {`+cardBank+`, `+disc+`}]
    Pet:
      type: object
      properties: {kind: {type: string}}
      discriminator: {propertyName: kind}
    Dog:
      allOf: [{$ref: '#/components/schemas/Pet'}, {`+cardBank+`, `+disc+`}]
    Card: {type: object, required: [method], properties: {method: {type: string}}}
    Bank: {type: object, required: [method], properties: {method: {type: string}}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for id, scope := range map[ir.TypeID]string{
		componentID("Payment"):                               "openapi:allOf/1/discriminator/",
		"type/composed/components/schemas/Dog/allOf/1/oneOf": "openapi:discriminator/",
	} {
		union, ok := doc.Types[id].(*ir.Union)
		require.True(t, ok, "%s is a union; got %T", id, doc.Types[id])
		require.NotNil(t, union.Discriminator, id)
		assert.Equal(t, ir.ReasonVendorExtension, union.Unmodeled[scope+"x-note"].Reason, id)
		assert.Equal(t, ir.ReasonOutOfScope, union.Unmodeled[scope+"extra"].Reason, id)
	}
	for _, name := range []string{"Payment", "Dog"} {
		assert.Len(t, diagsAtPointer(diags, diag.UnknownObjectKey, "/components/schemas/"+name+"/allOf/1/discriminator/extra"), 1, name)
	}
}

// routedBases spells the mapping of the union the component name lowers to by
// the Base of the composed variant each tag routes to.
func routedBases(t *testing.T, doc *ir.Document, name string) map[string]ir.TypeID {
	t.Helper()
	union, ok := typeByName(doc, name).(*ir.Union)
	require.True(t, ok, "%s is a union; got %T", name, typeByName(doc, name))
	require.NotNil(t, union.Discriminator, name)
	assert.True(t, union.WireTagged, name)
	out := map[string]ir.TypeID{}
	for tag, target := range union.Discriminator.Mapping {
		model, ok := doc.Types[target].(*ir.Model)
		require.True(t, ok, "%s routes %q to a composed variant", name, tag)
		require.NotNil(t, model.Base)
		out[tag] = model.Base.Target
	}
	return out
}

// TestUnion_ARoutedSubtypeKeepsAUnionItPassesOverOnItsMixin pins that a
// subtype a discriminator routes to keeps the union its conjunction passes
// over on the Union it composes as a mixin, wherever that union is written, on
// an entry of its own, beside the allOf, on an entry beside the union the
// allOf chooses or with that union on one entry: degraded with an info where
// its branches declare shape, and
// as validation logic where they restate the body, its provenance and its
// report where it is written, the Model keeping nothing of either
// (docs/compilers/openapi.md#union-beside-structure).
func TestUnion_ARoutedSubtypeKeepsAUnionItPassesOverOnItsMixin(t *testing.T) {
	t.Parallel()
	const (
		sounds  = "oneOf: [{properties: {meow: {type: string}}}, {properties: {purr: {type: string}}}]"
		shapes  = "anyOf: [{properties: {fins: {type: integer}}}, {properties: {gills: {type: integer}}}]"
		restate = "anyOf: [{type: object}, {properties: {kind: {type: string}}}]"
	)
	for _, doc := range discriminatedOrders(t, "3.1.0", `    Dog: {allOf: [{$ref: '#/components/schemas/Pet'}, {`+sounds+`}, {`+shapes+`}]}
    Cat: {allOf: [{$ref: '#/components/schemas/Pet'}, {`+sounds+`}], `+shapes+`}
    Bird: {allOf: [{$ref: '#/components/schemas/Pet'}, {`+restate+`}], `+sounds+`}
    Fox: {allOf: [{$ref: '#/components/schemas/Pet'}, {`+sounds+`, `+restate+`}]}
`, `    Pet:
      type: object
      required: [kind]
      properties: {kind: {type: string}}
      discriminator: {propertyName: kind}
`) {
		for name, testCase := range map[string]struct {
			union, kept string
			reason      ir.UnmodeledReason
		}{
			"Dog":  {"/components/schemas/Dog/allOf/1/oneOf", "/components/schemas/Dog/allOf/2", ir.ReasonDegradedLowering},
			"Cat":  {"/components/schemas/Cat/allOf/1/oneOf", "/components/schemas/Cat", ir.ReasonDegradedLowering},
			"Bird": {"/components/schemas/Bird/oneOf", "/components/schemas/Bird/allOf/1", ir.ReasonValidationOnly},
			"Fox":  {"/components/schemas/Fox/allOf/1/oneOf", "/components/schemas/Fox/allOf/1", ir.ReasonValidationOnly},
		} {
			model, ok := typeByName(doc, name).(*ir.Model)
			require.True(t, ok, "%s stays a model", name)
			assert.Empty(t, model.Unmodeled, "%s keeps nothing of either union", name)
			require.NotEmpty(t, model.Mixins, name)
			union, ok := doc.Types[model.Mixins[len(model.Mixins)-1].Target].(*ir.Union)
			require.True(t, ok, "%s composes its oneOf", name)
			assert.Equal(t, jsontext.Pointer(testCase.union), union.Provenance.Pointer, name)
			require.Contains(t, union.Unmodeled, "openapi:anyOf", "%s's Union keeps the anyOf", name)
			kept := union.Unmodeled["openapi:anyOf"]
			assert.Equal(t, testCase.reason, kept.Reason, name)
			assert.Equal(t, jsontext.Pointer(testCase.kept+"/anyOf"), kept.Provenance.Pointer, "%s keeps it where it is written", name)
			code := diag.DegradedConstruct
			if testCase.reason == ir.ReasonValidationOnly {
				code = diag.ValidationOnlyKeyword
			}
			assert.Contains(t, reportedAt(doc.Diagnostics), "info "+code+" "+testCase.kept, "%s reports it where it is written", name)
		}
	}
}

// TestUnion_ARoutedSubtypeComposesItsUnionAsAMixin pins a union beside or on an
// allOf entry of a schema a discriminated ancestor routes to, by a mapping key
// or its name (docs/compilers/openapi.md#union-beside-structure). Distributed,
// the schema would be a union, no subtype of the ancestor, so it stays a tagged
// model under it, naming as its last Mixin a Union minted for the union, the
// node a component holding the union would be. The model keeps nothing of the
// union, what a branch writes beside it merges, a discriminator beside it routes
// the Union, and the document validates, in either order (GitHub #1694).
func TestUnion_ARoutedSubtypeComposesItsUnionAsAMixin(t *testing.T) {
	t.Parallel()
	const sizes = "oneOf: [{$ref: '#/components/schemas/Small'}, {$ref: '#/components/schemas/Big'}]"
	for _, doc := range discriminatedOrders(t, "3.1.0", `    Dog: {allOf: [{$ref: '#/components/schemas/Pet'}], `+sizes+`}
    Cat:
      allOf: [{$ref: '#/components/schemas/Pet'}]
      oneOf: [{properties: {meow: {type: string}}}, {properties: {purr: {type: string}}}]
    Bird: {allOf: [{$ref: '#/components/schemas/Pet'}, {`+sizes+`}]}
    Fish:
      allOf:
        - $ref: '#/components/schemas/Pet'
        - {properties: {fins: {type: integer}}, anyOf: [{properties: {gills: {type: integer}}}, {$ref: '#/components/schemas/Big'}]}
    Hound:
      discriminator: {propertyName: size}
      allOf: [{$ref: '#/components/schemas/Pet'}, {`+sizes+`}]
    Lab: {allOf: [{$ref: '#/components/schemas/Pet'}, {$ref: '#/components/schemas/Collar'}], `+sizes+`}
    Wolf:
      discriminator: {propertyName: size, x-pack: true}
      allOf: [{$ref: '#/components/schemas/Pet'}]
      `+sizes+`
    Kennel: {allOf: [{$ref: '#/components/schemas/Dog'}, {properties: {name: {type: string}}}]}
    Outside: {$ref: '#/components/schemas/Bird/allOf/1'}
    Holder:
      type: object
      properties:
        hamster: {allOf: [{$ref: '#/components/schemas/Pet'}], `+sizes+`}
`, `    Pet:
      type: object
      required: [kind]
      properties: {kind: {type: string}}
      discriminator:
        propertyName: kind
        mapping:
          dog: '#/components/schemas/Dog'
          bird: '#/components/schemas/Bird'
          '': '#/components/schemas/Holder/properties/hamster'
    Small: {type: object, properties: {size: {type: integer}}}
    Big: {type: object, properties: {weight: {type: integer}}}
    Sizes: {`+sizes+`}
    Collar: {type: object, properties: {tag: {type: string}}}
`) {
		sizes := typeByName(doc, "Sizes").(*ir.Union)
		for name, testCase := range map[ir.TypeID]struct {
			tag, at string
			own     []string
		}{
			componentID("Dog"): {"dog", "/components/schemas/Dog/oneOf", nil}, componentID("Cat"): {"Cat", "/components/schemas/Cat/oneOf", nil},
			componentID("Bird"):  {"bird", "/components/schemas/Bird/allOf/1/oneOf", nil},
			componentID("Fish"):  {"Fish", "/components/schemas/Fish/allOf/1/anyOf", []string{"fins"}},
			componentID("Hound"): {"Hound", "/components/schemas/Hound/allOf/1/oneOf", nil},
			componentID("Lab"):   {"Lab", "/components/schemas/Lab/oneOf", nil},
			"type/anonymous/components/schemas/Holder/properties/hamster": {"", "/components/schemas/Holder/properties/hamster/oneOf", nil},
		} {
			model, ok := doc.Types[name].(*ir.Model)
			require.True(t, ok, "%s stays a model; got %T", name, doc.Types[name])
			require.NotNil(t, model.Base, name)
			assert.Equal(t, componentID("Pet"), model.Base.Target, "%s is a subtype of Pet", name)
			assert.Equal(t, testCase.tag, model.DiscriminatorValue, name)
			assert.Empty(t, model.Unmodeled, "%s keeps nothing of its union", name)
			assert.Nil(t, model.Discriminator, name)
			assert.Equal(t, testCase.own, wireNames(model.Properties), "%s merges what the branch writes beside its union", name)
			require.NotEmpty(t, model.Mixins, name)
			mixin := model.Mixins[len(model.Mixins)-1].Target
			assert.Equal(t, ir.TypeID("type/composed"+testCase.at), mixin, "%s names its union, minted where the keyword is", name)
			union, ok := doc.Types[mixin].(*ir.Union)
			require.True(t, ok, "%s's mixin is a union; got %T", name, doc.Types[mixin])
			assert.Equal(t, jsontext.Pointer(testCase.at), union.Provenance.Pointer, name)
			if testCase.at != "/components/schemas/Cat/oneOf" && testCase.at != "/components/schemas/Fish/allOf/1/anyOf" {
				assert.Equal(t, sizes.Variants, union.Variants, "%s's union is what a component holding it is", name)
			}
		}
		assert.Equal(t, componentID("Collar"), typeByName(doc, "Lab").(*ir.Model).Mixins[0].Target,
			"the $refs the source writes classify first")
		hound := doc.Types["type/composed/components/schemas/Hound/allOf/1/oneOf"].(*ir.Union)
		require.NotNil(t, hound.Discriminator, "a discriminator beside the union routes the Union")
		assert.Equal(t, "size", hound.Discriminator.PropertyName)
		wolf := typeByName(doc, "Wolf").(*ir.Model)
		assert.Equal(t, ir.ReasonVendorExtension, wolf.Unmodeled["openapi:discriminator/x-pack"].Reason,
			"what the schema's own discriminator adds rides on its node")
		wolfUnion := doc.Types["type/composed/components/schemas/Wolf/oneOf"].(*ir.Union)
		require.NotNil(t, wolfUnion.Discriminator)
		assert.Empty(t, wolfUnion.Unmodeled, "and only there")
		assert.True(t, ir.IsSubtype(doc, componentID("Kennel"), componentID("Pet")), "through Dog")
		assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Bird/allOf/1"), useTargetOf(t, typeByName(doc, "Outside")),
			"an outside $ref names the branch itself")
	}
}

// TestUnion_ARoutedSubtypeSharedByTwoOperationsComposesItsUnionOnce pins a
// routed subtype written in a request body two operations share, so its
// position lowers once for each: the first composes the union, and the second
// finds it, minting nothing and composing nothing more.
func TestUnion_ARoutedSubtypeSharedByTwoOperationsComposesItsUnionOnce(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /a:
    post:
      requestBody: {$ref: '#/components/requestBodies/PetBody'}
      responses: {'204': {description: ok}}
  /b:
    put:
      requestBody: {$ref: '#/components/requestBodies/PetBody'}
      responses: {'204': {description: ok}}
components:
  requestBodies:
    PetBody:
      content:
        application/json:
          schema:
            allOf:
              - $ref: '#/components/schemas/Pet'
              - oneOf: [{$ref: '#/components/schemas/Small'}, {$ref: '#/components/schemas/Big'}]
  schemas:
    Pet:
      type: object
      required: [kind]
      properties: {kind: {type: string}}
      discriminator:
        propertyName: kind
        mapping: {body: '#/components/requestBodies/PetBody/content/application~1json/schema'}
    Small: {type: object, properties: {size: {type: integer}}}
    Big: {type: object, properties: {weight: {type: integer}}}
`)
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, validated(t, doc))
	body, ok := doc.Types["type/anonymous/components/requestBodies/PetBody/content/application~1json/schema"].(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, "body", body.DiscriminatorValue)
	assert.Equal(t, []ir.TypeRef{{Target: "type/composed/components/requestBodies/PetBody/content/application~1json/schema/allOf/1/oneOf"}},
		body.Mixins, "one union, composed once")
}

// wireNames lists the wire names of properties, nil for none.
func wireNames(properties []ir.Property) []string {
	if len(properties) == 0 {
		return nil
	}
	out := make([]string, 0, len(properties))
	for _, property := range properties {
		out = append(out, property.WireName)
	}
	return out
}

// TestUnion_AnEntryUnionNoRouteNamesDistributesAsBeside pins a union on an
// allOf entry of a schema below a discriminated base, which is routed or not at
// its position (docs/compilers/openapi.md#union-beside-structure): where no
// route names it, it distributes as the same union beside the allOf does, in
// either declaration order, and where a mapping key or the name of its
// component routes to it, it stays a tagged model composing the union as a
// mixin (GitHub #1695). Each distributed variant is a subtype of Pet no route
// names, which validation notes.
func TestUnion_AnEntryUnionNoRouteNamesDistributesAsBeside(t *testing.T) {
	t.Parallel()
	const sizes = "oneOf: [{$ref: '#/components/schemas/Small'}, {$ref: '#/components/schemas/Big'}]"
	told := slices.Repeat([]string{"pass/discriminator-unmapped-variant"}, 4)
	for _, doc := range discriminatedOrdersTold(t, "3.1.0", `    Pet:
      type: object
      properties: {kind: {type: string}}
      discriminator:
        propertyName: kind
        mapping: {gerbil: '#/components/schemas/Holder/properties/gerbil'}
`, `    Small: {type: object, properties: {size: {type: integer}}}
    Big: {type: object, properties: {weight: {type: integer}}}
    Fish:
      allOf: [{$ref: '#/components/schemas/Pet'}, {`+sizes+`}]
    Holder:
      type: object
      properties:
        beside: {allOf: [{$ref: '#/components/schemas/Pet'}], `+sizes+`}
        branch: {allOf: [{$ref: '#/components/schemas/Pet'}, {`+sizes+`}]}
        gerbil: {allOf: [{$ref: '#/components/schemas/Pet'}, {`+sizes+`}]}
`, told) {
		beside, ok := doc.Types["type/anonymous/components/schemas/Holder/properties/beside"].(*ir.Union)
		require.True(t, ok, "beside the allOf, the union distributes")
		branch, ok := doc.Types["type/anonymous/components/schemas/Holder/properties/branch"].(*ir.Union)
		require.True(t, ok, "and on its branch, got %T", doc.Types["type/anonymous/components/schemas/Holder/properties/branch"])
		require.Len(t, branch.Variants, len(beside.Variants))
		for i := range beside.Variants {
			want, got := doc.Types[beside.Variants[i].Type.Target].(*ir.Model), doc.Types[branch.Variants[i].Type.Target].(*ir.Model)
			require.NotNil(t, got, "variant %d is a composed model", i)
			assert.Equal(t, want.Base, got.Base, "variant %d", i)
			assert.Equal(t, want.Mixins, got.Mixins, "variant %d", i)
			assert.Empty(t, got.DiscriminatorValue, "variant %d is no routed subtype", i)
		}
		for id, tag := range map[ir.TypeID]string{componentID("Fish"): "Fish", "type/anonymous/components/schemas/Holder/properties/gerbil": "gerbil"} {
			model, ok := doc.Types[id].(*ir.Model)
			require.True(t, ok, "%s, a schema a route names, stays a model; got %T", id, doc.Types[id])
			assert.Equal(t, tag, model.DiscriminatorValue, id)
			require.Len(t, model.Mixins, 1, id)
			_, isUnion := doc.Types[model.Mixins[0].Target].(*ir.Union)
			assert.True(t, isUnion, "%s composes its union", id)
		}
	}
}

// TestUnion_ASchemaNoRouteNamesDistributesBesideItsAllOf pins a union beside
// the allOf of a component composing a schema whose discriminator is written
// beside a union that does not list it (docs/compilers/openapi.md#union-beside-structure):
// no route names the component (docs/compilers/openapi.md#discriminator-value),
// so the union distributes over its composition, its variants untagged, where
// one the union lists stays a tagged subtype composing its union. Each is read
// in both declaration orders.
func TestUnion_ASchemaNoRouteNamesDistributesBesideItsAllOf(t *testing.T) {
	t.Parallel()
	const sizes = "      oneOf: [{$ref: '#/components/schemas/Small'}, {$ref: '#/components/schemas/Big'}]\n"
	const rest = "    Small: {type: object, properties: {size: {type: integer}}}\n" +
		"    Big: {type: object, properties: {weight: {type: integer}}}\n" +
		"    Stored:\n      allOf: [{$ref: '#/components/schemas/Rule'}, {properties: {id: {type: string}}}]\n" + sizes
	for name, testCase := range map[string]struct {
		base   string
		listed bool // whether the union Rule's discriminator is written beside lists Listed
	}{
		"beside a union": {"    Rule:\n      discriminator: {propertyName: action}\n" +
			"      oneOf: [{$ref: '#/components/schemas/Block'}, {$ref: '#/components/schemas/Log'}]\n" + pinnedRules, false},
		"beside a hierarchy's union": {"    Rule:\n      type: object\n      properties: {action: {type: string}}\n" +
			"      discriminator: {propertyName: action}\n      oneOf: [{$ref: '#/components/schemas/Listed'}]\n" +
			"    Listed:\n      allOf: [{$ref: '#/components/schemas/Rule'}, {properties: {note: {type: string}}}]\n" + sizes, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, doc := range taggedOrders(t, testCase.base, rest) {
				union, ok := typeByName(doc, "Stored").(*ir.Union)
				require.True(t, ok, "Stored distributes; got %T", typeByName(doc, "Stored"))
				for _, model := range variantModels(t, doc, "Stored") {
					assert.Equal(t, componentID("Rule"), model.Base.Target, "each variant composes Rule")
					assert.Empty(t, model.DiscriminatorValue, "and no variant is tagged")
				}
				assert.Len(t, union.Variants, 2)
				if !testCase.listed {
					continue
				}
				listed, ok := typeByName(doc, "Listed").(*ir.Model)
				require.True(t, ok, "Listed stays a model; got %T", typeByName(doc, "Listed"))
				assert.Equal(t, "Listed", listed.DiscriminatorValue, "a component the union lists is routed by name")
				assert.Empty(t, listed.Unmodeled, "and composes its union")
				require.NotEmpty(t, listed.Mixins)
				assert.Equal(t, ir.TypeID("type/composed/components/schemas/Listed/oneOf"), listed.Mixins[len(listed.Mixins)-1].Target)
			}
		})
	}
}

// TestOneOf_CoDeclaredTypeReadsNullableByItsDialect pins the null a `type`
// beside a union is compared with (docs/compilers/openapi.md#union-beside-structure):
// a `nullable: true` beside it adds null where the dialect defines the keyword,
// so in 3.0 the type says a branch admitting null, and in 3.1 the policy alone
// reads it in, which it says. In both the branches, each a $ref, declare shape
// against the string, so the union is the Union of the two references.
func TestOneOf_CoDeclaredTypeReadsNullableByItsDialect(t *testing.T) {
	t.Parallel()
	for version, testCase := range map[string]struct {
		nullString string
		inferred   bool
	}{
		"3.0.3": {"{type: string, nullable: true}", false},
		"3.1.0": {"{type: [string, 'null']}", true},
	} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer(version, `    V4: {type: string, format: ipv4}
    N: `+testCase.nullString+`
    S: {type: string, nullable: true, oneOf: [{$ref: '#/components/schemas/V4'}, {$ref: '#/components/schemas/N'}]}
`))
		openapitest.RequireNoErrorDiags(t, diags)
		union, ok := typeByName(doc, "S").(*ir.Union)
		require.True(t, ok, "%s: S is the Union of its branches", version)
		assert.Len(t, union.Variants, 2, version)
		assert.Equal(t, testCase.inferred, openapitest.HasDiagCodeAt(diags, diag.InferredNullable, "/components/schemas/S/nullable"),
			"%s: the null is read in by the policy alone", version)
	}
}

// variantModels returns the composed models the component name's Union
// distributes its body across, in variant order.
func variantModels(t *testing.T, doc *ir.Document, name string) []*ir.Model {
	t.Helper()
	union, ok := typeByName(doc, name).(*ir.Union)
	require.True(t, ok, "%s is a union; got %T", name, typeByName(doc, name))
	out := make([]*ir.Model, 0, len(union.Variants))
	for _, variant := range union.Variants {
		model, ok := doc.Types[variant.Type.Target].(*ir.Model)
		require.True(t, ok, "%s variant %s is a composed model", name, variant.Type.Target)
		out = append(out, model)
	}
	return out
}

// TestOneOf_CoDeclaredDiscriminatorRoutesTheComposedVariants pins a
// discriminator beside a union none of whose branches composes the body beside
// it (docs/compilers/openapi.md#union-beside-structure): the body distributes,
// and the discriminator routes each variant composed over a branch. A mapping
// target or the default naming a branch's component routes to its variant, and
// a variant no entry routes takes the component name its branch names, the
// route OpenAPI implies, unless another branch names it too or an entry spells
// that key. An inline branch names none, so its variant takes no route.
func TestOneOf_CoDeclaredDiscriminatorRoutesTheComposedVariants(t *testing.T) {
	t.Parallel()
	const variants = "    A: {type: object, properties: {kind: {type: string}}}\n" +
		"    B: {type: object, properties: {kind: {type: string}}}\n"
	body := func(discriminator, branches string) string {
		return "    U:\n      type: object\n      properties: {note: {type: string}}\n" +
			"      discriminator: " + discriminator + "\n      oneOf: [" + branches + "]\n"
	}
	const ab = "{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}"
	cases := []struct {
		name, version, discriminator, branches string
		want                                   map[string]int // tag -> variant index
		fallback                               int            // the default's variant, -1 for none
	}{
		{"mapped", "3.1.0", "{propertyName: kind, mapping: {a: '#/components/schemas/A', b: B}}", ab,
			map[string]int{"a": 0, "b": 1}, -1},
		{"unmapped", "3.1.0", "{propertyName: kind}", ab, map[string]int{"A": 0, "B": 1}, -1},
		{"mapped in part", "3.1.0", "{propertyName: kind, mapping: {a: '#/components/schemas/A'}}", ab,
			map[string]int{"a": 0, "B": 1}, -1},
		{"a key spelled for another", "3.1.0", "{propertyName: kind, mapping: {B: '#/components/schemas/A'}}", ab,
			map[string]int{"B": 0}, -1},
		{"one component twice", "3.1.0", "{propertyName: kind}",
			"{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}",
			map[string]int{"B": 2}, -1},
		{"an inline branch", "3.1.0", "{propertyName: kind}",
			"{$ref: '#/components/schemas/A'}, {type: object, properties: {kind: {type: string}}}",
			map[string]int{"A": 0}, -1},
		{"default", "3.2.0", "{propertyName: kind, mapping: {a: A}, defaultMapping: '#/components/schemas/B'}", ab,
			map[string]int{"a": 0, "B": 1}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			union := body(c.discriminator, c.branches)
			for _, src := range []string{union + variants, variants + union} {
				doc, diags := parseFull(t, openapitest.ComponentSpecVer(c.version, src))
				openapitest.RequireNoErrorDiags(t, diags)
				assert.Empty(t, routeFindings(t, doc), "every route names a variant")
				union, ok := typeByName(doc, "U").(*ir.Union)
				require.True(t, ok, "the body distributes; got %T", typeByName(doc, "U"))
				require.NotNil(t, union.Discriminator)
				want := make(map[string]ir.TypeID, len(c.want))
				for tag, i := range c.want {
					want[tag] = union.Variants[i].Type.Target
				}
				assert.Equal(t, want, union.Discriminator.Mapping)
				if c.fallback >= 0 {
					assert.Equal(t, union.Variants[c.fallback].Type.Target, union.Discriminator.Default)
				}
				assert.Empty(t, union.Unmodeled, "the union homes the discriminator")
				assert.Empty(t, union.Provenance.Inferred, "a route OpenAPI implies is no inference")
				for _, variant := range union.Variants {
					model, ok := doc.Types[variant.Type.Target].(*ir.Model)
					require.True(t, ok)
					assert.Empty(t, model.DiscriminatorValue, "the union's mapping holds the tag")
				}
			}
		})
	}
}

// TestOneOf_CoDeclaredDiscriminatorImpliesNoRouteIntoAnotherDocument pins
// that the route OpenAPI implies for a composed variant is the name of a
// component in the document writing the union: a branch naming another
// document's component takes none, though the union's own document declares
// one of the same name.
func TestOneOf_CoDeclaredDiscriminatorImpliesNoRouteIntoAnotherDocument(t *testing.T) {
	t.Parallel()
	doc, diags, _ := compileBeside(t,
		map[string]string{"other.yaml": "components:\n  schemas:\n    Cat: {type: object, properties: {kind: {type: string}}}\n"},
		`openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    U:
      type: object
      properties: {note: {type: string}}
      discriminator: {propertyName: kind}
      oneOf: [{$ref: './other.yaml#/components/schemas/Cat'}, {$ref: '#/components/schemas/Dog'}]
    Cat: {type: object, properties: {meow: {type: string}}}
    Dog: {type: object, properties: {kind: {type: string}}}
`)
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok, "the body distributes; got %T", typeByName(doc, "U"))
	require.Len(t, union.Variants, 2)
	require.NotNil(t, union.Discriminator)
	assert.Equal(t, map[string]ir.TypeID{"Dog": union.Variants[1].Type.Target}, union.Discriminator.Mapping)
}

// TestUnionBeside_DeadAndConjoinedBranchesAreKeptAndNamed holds three
// readings of a union beside a body: branches writing formats conjoin with a
// string, a format the IR reads off a string keeping that wire type; a null
// branch an anyOf beside an object excludes null is dead, kept under its
// index and named as null; and the node of null alone keeps what the allOf
// beside it writes that it reads none of, a $ref among it
// (docs/compilers/openapi.md#union-beside-structure).
func TestUnionBeside_DeadAndConjoinedBranchesAreKeptAndNamed(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    Null: {type: 'null'}
    Wire: {type: string, oneOf: [{format: int64}, {format: uuid}]}
    DeadNull: {type: object, properties: {a: {type: string}}, oneOf: [{$ref: '#/components/schemas/A'}, {type: 'null', title: n}], anyOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}
    NullAlone: {allOf: [{$ref: '#/components/schemas/Null'}, true, {description: d, maxLength: 3}], oneOf: [{type: 'null'}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	wire, ok := typeByName(doc, "Wire").(*ir.Union)
	require.True(t, ok, "Wire is the Union of its encodings; got %T", typeByName(doc, "Wire"))
	require.Len(t, wire.Variants, 2)
	encoded, ok := doc.Types[wire.Variants[0].Type.Target].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, encoded.Encoding)
	require.NotNil(t, encoded.Encoding.WireType)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), encoded.Encoding.WireType.Target)

	dead, ok := typeByName(doc, "DeadNull").(*ir.Union)
	require.True(t, ok, "DeadNull distributes its live branch; got %T", typeByName(doc, "DeadNull"))
	assert.Len(t, dead.Variants, 1)
	assert.Contains(t, dead.Unmodeled, "openapi:oneOf/1")
	warned := diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/DeadNull")
	require.Len(t, warned, 1)
	assert.Contains(t, warned[0].Message, "oneOf/1: null")

	alone, ok := typeByName(doc, "NullAlone").(*ir.Enum)
	require.True(t, ok, "NullAlone is null alone; got %T", typeByName(doc, "NullAlone"))
	for _, key := range []string{"openapi:$ref", "openapi:maxLength", "openapi:oneOf"} {
		assert.Contains(t, alone.Unmodeled, key)
	}
}

// TestUnionBeside_ABoundedFormatBranchIsAScalarOfItsPrimitive holds a branch
// writing a format and a bound beside a string: its variant is a Scalar of the
// primitive the format selects, with no Encoding where the format names none,
// keeping a length of the date's text verbatim as the branch written with the
// string does, since a length binds no date
// (docs/compilers/openapi.md#union-beside-structure,
// docs/compilers/openapi.md#constraints).
func TestUnionBeside_ABoundedFormatBranchIsAScalarOfItsPrimitive(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Dates: {type: string, oneOf: [{format: date, maxLength: 10}, {format: uuid}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "Dates").(*ir.Union)
	require.True(t, ok, "Dates is the Union of its encodings; got %T", typeByName(doc, "Dates"))
	require.Len(t, union.Variants, 2)
	bounded, ok := doc.Types[union.Variants[0].Type.Target].(*ir.Scalar)
	require.True(t, ok, "the bounded branch is a Scalar of its own")
	require.NotNil(t, bounded.Base)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveDate), bounded.Base.Target)
	assert.Nil(t, bounded.Encoding)
	assert.Nil(t, bounded.Constraints)
	assert.Equal(t, ir.ReasonUnimplemented, bounded.Unmodeled["openapi:maxLength"].Reason)
	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.UnmodeledConstruct, ir.SeverityInfo))
}

// TestUnionBeside_AConjoinedBranchKeepsWhatItDeclares holds a branch conjoined
// with the string beside its union to its own node holding what it declares,
// as the branch's node would: its docs, deprecation, examples, extensions and
// a key no dialect defines, and a format's branch writing a description a node
// of its own rather than the shared primitive
// (docs/compilers/openapi.md#union-beside-structure).
func TestUnionBeside_AConjoinedBranchKeepsWhatItDeclares(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    U:
      type: string
      oneOf:
        - {minLength: 1, description: dd, deprecated: true, examples: [abc], x-y: 2, foo: 1}
        - {format: uuid, description: an id}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok, "U is the Union of its branches; got %T", typeByName(doc, "U"))
	require.Len(t, union.Variants, 2)
	bounded, ok := doc.Types[union.Variants[0].Type.Target].(*ir.Scalar)
	require.True(t, ok, "the bounded branch is a Scalar of its own")
	assert.Equal(t, "dd", bounded.Docs.Description)
	assert.NotNil(t, bounded.Deprecation)
	assert.Len(t, bounded.Examples, 1)
	assert.Contains(t, bounded.Unmodeled, "openapi:x-y")
	assert.Contains(t, bounded.Unmodeled, "openapi:foo")
	described, ok := doc.Types[union.Variants[1].Type.Target].(*ir.Scalar)
	require.True(t, ok, "the described format's branch is a node of its own; got %T", doc.Types[union.Variants[1].Type.Target])
	assert.Equal(t, "an id", described.Docs.Description)
	require.NotNil(t, described.Base)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveUUID), described.Base.Target)
}

// TestUnionBeside_ABodyNamingNoKindGoesToBranchesOfNoObjectByKind holds a body
// naming no kind beside a union of an array and a string, flat, beside an
// allOf and on an entry: each branch takes the body's keywords of its kind, a
// Scalar over the string holding the minLength and the array its own node,
// and the properties, applying to no kind the union admits, is kept verbatim
// once with an info (docs/compilers/openapi.md#union-beside-structure).
func TestUnionBeside_ABodyNamingNoKindGoesToBranchesOfNoObjectByKind(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{$ref: '#/components/schemas/Arr'}, {$ref: '#/components/schemas/Str'}]"
	const body = "properties: {a: {type: string}}, minLength: 1"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Arr: {type: array, items: {type: string}}
    Str: {type: string}
    Flat: {`+body+`, `+union+`}
    Beside: {allOf: [{`+body+`}], `+union+`}
    Entry: {allOf: [{`+body+`}, {`+union+`}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, at := range map[string]string{"Flat": "", "Beside": "/allOf/0", "Entry": "/allOf/0"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s is split by kind; got %T", name, typeByName(doc, name))
		require.Len(t, union.Variants, 2, name)
		assert.Equal(t, componentID("Arr"), union.Variants[0].Type.Target, name)
		scalar, ok := doc.Types[union.Variants[1].Type.Target].(*ir.Scalar)
		require.True(t, ok, "%s: the string's variant is a Scalar", name)
		require.NotNil(t, scalar.Base, name)
		assert.Equal(t, componentID("Str"), scalar.Base.Target, name)
		require.NotNil(t, scalar.Constraints, name)
		assert.Equal(t, int64(1), *scalar.Constraints.MinLength, name)
		kept, ok := union.Unmodeled["openapi:properties"]
		require.True(t, ok, "%s keeps the properties", name)
		assert.Equal(t, jsontext.Pointer("/components/schemas/"+name+at+"/properties"), kept.Provenance.Pointer, name)
		assert.Len(t, diagsAtPointer(diags, diag.DegradedConstruct, "/components/schemas/"+name+at), 1, name)
	}
}

// TestUnionBeside_AnItemsBranchBesideAStringLives holds a branch writing items
// beside a string, which every string satisfies, to a live branch in every
// spelling: the Union of the string and a Scalar of a string keeping the
// items, flat, beside an allOf of the string and on an entry in either order
// (docs/compilers/openapi.md#union-beside-structure).
func TestUnionBeside_AnItemsBranchBesideAStringLives(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{type: string}, {items: {type: integer}}]"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Flat: {type: string, `+union+`}
    Beside: {allOf: [{type: string}], `+union+`}
    Entry: {allOf: [{type: string}, {`+union+`}]}
    EntryRev: {allOf: [{`+union+`}, {type: string}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Flat", "Beside", "Entry", "EntryRev"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s is the Union of its live branches; got %T", name, typeByName(doc, name))
		require.Len(t, union.Variants, 2, name)
		assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), union.Variants[0].Type.Target, name)
		scalar, ok := doc.Types[union.Variants[1].Type.Target].(*ir.Scalar)
		require.True(t, ok, "%s: the items branch is a string's Scalar", name)
		assert.Contains(t, scalar.Unmodeled, "openapi:items", name)
		assert.Empty(t, warningsUnder(diags, name), name)
	}
}

// TestUnionBeside_AnEntryObjectOrNullReadsItsNullAsFlat holds an object or
// null on an entry beside a union of a string, which shares no kind with it,
// to the flat spelling's lowering: the Model keeping the union, the string
// dead, with the one warning at the schema, and the reference admitting null
// alike (docs/compilers/openapi.md#union-beside-structure).
func TestUnionBeside_AnEntryObjectOrNullReadsItsNullAsFlat(t *testing.T) {
	t.Parallel()
	const body = "type: [object, 'null'], properties: {a: {type: string}}"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Flat: {`+body+`, oneOf: [{type: string}]}
    Entry: {allOf: [{`+body+`}], oneOf: [{type: string}]}
    Holder:
      type: object
      properties:
        f: {$ref: '#/components/schemas/Flat'}
        e: {$ref: '#/components/schemas/Entry'}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Flat", "Entry"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s is its body; got %T", name, typeByName(doc, name))
		assert.Equal(t, ir.ReasonDegradedLowering, model.Unmodeled["openapi:oneOf"].Reason, name)
		warned := warningsUnder(diags, name)
		require.Len(t, warned, 1, name)
		assert.Equal(t, "/components/schemas/"+name, string(warned[0].Provenance.Pointer), name)
	}
	holder, ok := typeByName(doc, "Holder").(*ir.Model)
	require.True(t, ok)
	properties := openapitest.PropertiesByWire(holder.Properties)
	assert.Equal(t, properties["f"].Type.Nullable, properties["e"].Type.Nullable, "the null reads alike")
}

// TestUnion_SeveralOneOfsReadEachAgainstTheRest holds two oneOfs on one
// conjunction, which no rule chooses between, on two entries in either order
// and one beside the allOf, to the kinds they share, each union kept and each
// naming at its keyword the branch sharing no kind with the other, and two
// sharing no value to the one report that the conjuncts share none
// (docs/compilers/openapi.md#union-beside-structure).
func TestUnion_SeveralOneOfsReadEachAgainstTheRest(t *testing.T) {
	t.Parallel()
	const integer, boolean = "oneOf: [{type: string}, {type: integer}]", "oneOf: [{type: string}, {type: boolean}]"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Entries: {allOf: [{"+integer+"}, {"+boolean+"}]}\n"+
		"    EntriesRev: {allOf: [{"+boolean+"}, {"+integer+"}]}\n"+
		"    Beside: {"+integer+", allOf: [{"+boolean+"}]}\n"+
		"    BesideRev: {"+boolean+", allOf: [{"+integer+"}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Entries", "EntriesRev", "Beside", "BesideRev"} {
		scalar, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, "%s is the string both admit; got %T", name, typeByName(doc, name))
		require.NotNil(t, scalar.Base)
		assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), scalar.Base.Target, name)
		warned := warningsUnder(diags, name)
		require.Len(t, warned, 2, "%s: each union names its dead branch", name)
		var dead []string
		for _, diagnostic := range warned {
			assert.True(t, strings.HasSuffix(string(diagnostic.Provenance.Pointer), "/oneOf"), name)
			dead = append(dead, diagnostic.Message[strings.Index(diagnostic.Message, "(")+1:strings.Index(diagnostic.Message, ")")])
		}
		assert.ElementsMatch(t, []string{"oneOf/1: integer", "oneOf/1: boolean"}, dead, name)
	}
	_, disjoint := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    Disjoint: {allOf: [{"+integer+"}, {oneOf: [{type: boolean}, {type: 'null'}]}]}\n"))
	warned := warningsUnder(disjoint, "Disjoint")
	require.Len(t, warned, 1, "unions sharing no value draw the one report that the conjuncts share none")
	assert.False(t, strings.HasSuffix(string(warned[0].Provenance.Pointer), "/oneOf"), warned[0].Message)
}

// TestUnionBeside_AnEntrysTypeAndFormatLowerAsTheirFlatTwin holds a body's
// type and format, beside a union its node keeps or conjoins, to what the flat
// spelling makes of them in every spelling, the type alone on an entry among
// them, at 3.0 and 3.1: an array's type is read, keeping the union alone, and
// a string's format no conjoined Union holds is kept with an info, never
// dropped (docs/compilers/openapi.md#union-beside-structure).
func TestUnionBeside_AnEntrysTypeAndFormatLowerAsTheirFlatTwin(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		arrays := openapitest.Spellings("type: array, items: {type: integer}", "oneOf: [{type: array, maxItems: 5}, {type: boolean}]")
		arrays["KindOnEntry"] = "{items: {type: integer}, oneOf: [{type: array, maxItems: 5}, {type: boolean}], allOf: [{type: array}]}"
		formats := openapitest.Spellings("type: string, format: date-time", "oneOf: [{format: uuid}, {format: date}]")
		var written strings.Builder
		for name, spelled := range arrays {
			written.WriteString("    A" + name + ": " + spelled + "\n")
		}
		for name, spelled := range formats {
			written.WriteString("    F" + name + ": " + spelled + "\n")
		}
		doc, diags := parseFull(t, openapitest.ComponentSpecVer(version, written.String()))
		openapitest.RequireNoErrorDiags(t, diags)
		for name := range arrays {
			list, ok := typeByName(doc, "A"+name).(*ir.List)
			require.True(t, ok, "%s A%s: got %T", version, name, typeByName(doc, "A"+name))
			assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInteger), list.ElementType.Target, name)
			assert.Equal(t, []string{"openapi:oneOf"}, slices.Sorted(maps.Keys(list.Unmodeled)), "%s A%s keeps the union alone", version, name)
		}
		for name := range formats {
			union, ok := typeByName(doc, "F"+name).(*ir.Union)
			require.True(t, ok, "%s F%s: got %T", version, name, typeByName(doc, "F"+name))
			require.Len(t, union.Variants, 2, name)
			kept, ok := union.Unmodeled["openapi:format"]
			require.True(t, ok, "%s F%s keeps the body's format", version, name)
			assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason, name)
		}
	}
}

// TestUnionBeside_ADiscriminatorBesideADistributingAllOfIsKeptAsWhereItDoesNot
// holds a discriminator written beside an allOf whose entry writes the union
// and a discriminator of its own: the Union is routed by the entry's, and the
// one beside the allOf is kept on it verbatim, its route resolved and one info
// said at the schema, whether the union distributes over the allOf, another
// entry declaring members, or is alone, in either declaration order. It was
// dropped where the union distributes, with no report.
func TestUnionBeside_ADiscriminatorBesideADistributingAllOfIsKeptAsWhereItDoesNot(t *testing.T) {
	t.Parallel()
	const entry = "        - oneOf: [{$ref: '#/components/schemas/Cat'}, {$ref: '#/components/schemas/Dog'}]\n" +
		"          discriminator: {propertyName: kind}\n"
	const beside = "      discriminator: {propertyName: kind, mapping: {c: '#/components/schemas/Cat'}}\n"
	const rest = "    Cat: {type: object, properties: {kind: {type: string}, lives: {type: integer}}}\n" +
		"    Dog: {type: object, properties: {kind: {type: string}, bark: {type: boolean}}}\n"
	for _, c := range []struct{ name, members string }{
		{"distributing over the allOf", "        - {type: object, properties: {kind: {type: string}}}\n"},
		{"alone", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			pet := "    Pet:\n      allOf:\n" + c.members + entry + beside
			for _, doc := range discriminatedOrders(t, "3.1.0", pet, rest) {
				union, ok := typeByName(doc, "Pet").(*ir.Union)
				require.True(t, ok, "Pet is the Union; got %T", typeByName(doc, "Pet"))
				require.NotNil(t, union.Discriminator)
				assert.NotContains(t, union.Discriminator.Mapping, "c", "the entry's discriminator routes the Union")
				kept, held := union.Unmodeled["openapi:discriminator"]
				require.True(t, held, "the discriminator beside the allOf is kept; got %v", union.Unmodeled)
				assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason)
				assert.JSONEq(t, `{"propertyName": "kind", "mapping": {"c": "#/components/schemas/Cat"}}`, string(kept.Value))
				assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"/mapping/c": componentID("Cat")}, kept.Targets)
				said := reportsAt(doc.Diagnostics, "/components/schemas/Pet")
				assert.Equal(t, 1, countContaining(said, "holds the discriminator its inline allOf entry writes"), "%v", said)
			}
		})
	}
}

// countContaining counts the messages holding text.
func countContaining(messages []string, text string) int {
	count := 0
	for _, message := range messages {
		if strings.Contains(message, text) {
			count++
		}
	}
	return count
}

// TestUnionBeside_ADiscriminatorOnAnEntryIsAsWrittenFlat holds a
// discriminator on an allOf entry, the union beside the allOf or on another
// entry, in either order of the entries, at 3.0 and 3.1, to the flat
// spelling's Union routed by it; two entries writing it alike to that one, and
// two disagreeing to none, each entry kept, in either order alike
// (docs/compilers/openapi.md#union-beside-structure).
func TestUnionBeside_ADiscriminatorOnAnEntryIsAsWrittenFlat(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{$ref: '#/components/schemas/X'}, {$ref: '#/components/schemas/Y'}]"
	disc := func(name string) string { return "{discriminator: {propertyName: " + name + "}}" }
	routed := map[string]string{
		"Flat":         "{" + union + ", discriminator: {propertyName: kind}}",
		"OnEntry":      "{" + union + ", allOf: [{description: d}, " + disc("kind") + "]}",
		"OnEntryFirst": "{" + union + ", allOf: [" + disc("kind") + ", {description: d}]}",
		"Beside":       "{allOf: [{" + union + "}], discriminator: {propertyName: kind}}",
		"OnOther":      "{allOf: [{" + union + "}, " + disc("kind") + "]}",
		"OnOtherFirst": "{allOf: [" + disc("kind") + ", {" + union + "}]}",
		"Alike":        "{allOf: [{" + union + "}, " + disc("kind") + ", " + disc("kind") + "]}",
	}
	apart := map[string]string{
		"Apart":    "{allOf: [{" + union + "}, " + disc("kind") + ", " + disc("type") + "]}",
		"ApartRev": "{allOf: [{" + union + "}, " + disc("type") + ", " + disc("kind") + "]}",
	}
	for _, version := range []string{"3.0.3", "3.1.0"} {
		written := "    X: {type: object, properties: {kind: {type: string}, type: {type: string}}}\n" +
			"    Y: {type: object, properties: {kind: {type: string}, type: {type: string}}}\n"
		for name, spelled := range routed {
			written += "    " + name + ": " + spelled + "\n"
		}
		for name, spelled := range apart {
			written += "    " + name + ": " + spelled + "\n"
		}
		doc, diags := parseFull(t, openapitest.ComponentSpecVer(version, written))
		openapitest.RequireNoErrorDiags(t, diags)
		for name := range routed {
			union, ok := typeByName(doc, name).(*ir.Union)
			require.True(t, ok, "%s %s: got %T", version, name, typeByName(doc, name))
			require.NotNil(t, union.Discriminator, "%s %s", version, name)
			assert.Equal(t, "kind", union.Discriminator.PropertyName, "%s %s", version, name)
			assert.Empty(t, union.Unmodeled, "%s %s keeps nothing", version, name)
		}
		for name := range apart {
			union, ok := typeByName(doc, name).(*ir.Union)
			require.True(t, ok, "%s %s: got %T", version, name, typeByName(doc, name))
			assert.Nil(t, union.Discriminator, "%s %s: disagreeing entries route nothing", version, name)
			assert.Equal(t, []string{"openapi:allOf/1", "openapi:allOf/2"}, slices.Sorted(maps.Keys(union.Unmodeled)), "%s %s", version, name)
		}
	}
}

// TestUnionBeside_ASplitDistributionRefusesKeepsTheBodysBoundsAsItsFlatTwin
// holds a union of an object and another kind beside a body that is no Model,
// which a branch naming nothing resolved keeps from being split by kind: the
// body's bound is no split branch's, so the node keeps it as the same union
// written beside the bound keeps it, on an entry as flat. Read as split by
// kind, the entry's bound was dropped with no report.
func TestUnionBeside_ASplitDistributionRefusesKeepsTheBodysBoundsAsItsFlatTwin(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{$ref: '#/components/schemas/Missing'}, {type: object}, {type: string}]"
	doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Flat: {minLength: 1, properties: {a: {type: string}}, "+union+"}\n"+
		"    OnEntry: {allOf: [{minLength: 1, properties: {a: {type: string}}}, {"+union+"}]}\n"))
	for _, name := range []string{"Flat", "OnEntry"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s: got %T", name, typeByName(doc, name))
		assert.Equal(t, []string{"openapi:minLength", "openapi:oneOf"}, slices.Sorted(maps.Keys(model.Unmodeled)), name)
	}
}

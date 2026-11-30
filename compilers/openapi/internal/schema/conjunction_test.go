// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestDialect_AnIdentifierBesideAReferenceIsReadForNothing pins that a schema
// of a draft-07 dialect writing an $id and a description beside its $ref, one
// conjunction of the two, still reads the $id as its dialect does beside a
// $ref: for nothing.
func TestDialect_AnIdentifierBesideAReferenceIsReadForNothing(t *testing.T) {
	t.Parallel()
	_, diags := schema.LowerSpec(t, `openapi: 3.1.0
jsonSchemaDialect: 'http://json-schema.org/draft-07/schema#'
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    T: {type: string}
    U: {$ref: '#/components/schemas/T', $id: 'https://example.com/u', description: d}
`)
	assert.Contains(t,
		openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/U/$id"),
		"is read for nothing, as this schema's dialect ignores the keywords beside a $ref")
}

// TestRefinement_AReferenceAValueSetNarrowsIsKeptAsWritten pins that a const
// object beside a $ref to an object, a value set narrowing it, keeps the
// reference under openapi:$ref, as written, and says so of this schema.
func TestRefinement_AReferenceAValueSetNarrowsIsKeptAsWritten(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Obj: {type: object, properties: {a: {type: string}}}
    A: {$ref: '#/components/schemas/Obj', const: {a: x}}
`))
	lit, ok := typeByName(doc, "A").(*ir.Literal)
	require.True(t, ok, "the const is the value")
	require.Len(t, lit.Unmodeled, 1)
	entry := lit.Unmodeled["openapi:$ref"]
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.JSONEq(t, `"#/components/schemas/Obj"`, string(entry.Value))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/A"),
		"the value set of this schema narrows this $ref")
}

// TestVariantHint_AUseDeclaringAMemberIsNamedByItsPosition pins that a union
// variant writing a member beside its $ref, or on an entry beside it, a model
// of its own, is named by its position, and one writing only a note beside it
// by its target.
func TestVariantHint_AUseDeclaringAMemberIsNamedByItsPosition(t *testing.T) {
	t.Parallel()
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Obj: {type: object, properties: {a: {type: string}}}
    U:
      oneOf:
        - {$ref: '#/components/schemas/Obj', properties: {b: {type: string}}}
        - {$ref: '#/components/schemas/Obj', description: d}
        - {allOf: [{$ref: '#/components/schemas/Obj'}, {required: [a]}]}
`))
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 3)
	assert.Equal(t, "variant_0", union.Variants[0].Name.Hint, "the member makes it no use of Obj alone")
	assert.Equal(t, "obj", union.Variants[1].Name.Hint)
	assert.Equal(t, "variant_2", union.Variants[2].Name.Hint, "nor does a member an entry declares")
}

// TestValueSet_AnEmptyEnumBesideAReferenceKeepsTheReference pins the value set
// that leaves no value beside a $ref and an allOf, as beside an allOf alone:
// no set to lower, so the election keeps the conjuncts it passed over, each
// $ref by reference text, wherever written, and reports both keywords.
func TestValueSet_AnEmptyEnumBesideAReferenceKeepsTheReference(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    S: {enum: [], $ref: '#/components/schemas/A', allOf: [{$ref: '#/components/schemas/B'}]}
`))
	en, ok := typeByName(doc, "S").(*ir.Enum)
	require.True(t, ok, "got %T", typeByName(doc, "S"))
	assert.ElementsMatch(t, []string{"openapi:$ref/0", "openapi:$ref/1"}, unmodeledKeys(en.Unmodeled))
	assert.JSONEq(t, `"#/components/schemas/A"`, string(en.Unmodeled["openapi:$ref/0"].Value))
	assert.JSONEq(t, `"#/components/schemas/B"`, string(en.Unmodeled["openapi:$ref/1"].Value))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/S"),
		"declares $ref and allOf beside its enum")
}

// useTargetOf is the type td, the node a position owns over what its $ref
// names, is a use of: the Base of the Model over an object, declaring no member,
// or of the Scalar alias over anything else.
func useTargetOf(t *testing.T, td ir.TypeDef) ir.TypeID {
	t.Helper()
	switch n := td.(type) {
	case *ir.Model:
		require.NotNil(t, n.Base)
		require.Empty(t, n.Properties, "a use declares no member of its own")
		return n.Base.Target
	case *ir.Scalar:
		require.NotNil(t, n.Base)
		return n.Base.Target
	default:
		require.Failf(t, "no use", "%T is no use of what it names", n)
		return ""
	}
}

// TestUnion_ABranchSayingNothingButARefIsItsTarget pins that a union branch
// writing an empty entry beside one $ref says nothing of it: the variant is the
// target, named for it, and the branch hoists no node.
func TestUnion_ABranchSayingNothingButARefIsItsTarget(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Pet: {type: object, properties: {name: {type: string}}}
    U: {oneOf: [{allOf: [{}, {$ref: '#/components/schemas/Pet'}]}, {type: string}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 2)
	assert.Equal(t, componentID("Pet"), union.Variants[0].Type.Target)
	assert.Equal(t, "pet", union.Variants[0].Name.Hint)
	assert.NotContains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/U/oneOf/0"))
}

// TestComponent_AnAllOfOfOneRefOverAnObjectIsTheModelThatOwnsIt pins that a
// component writing an allOf of one $ref to an object, an empty entry beside it
// or none, saying nothing else, is the Model over that object, as the bare $ref
// is, and one over a string the alias over it.
func TestComponent_AnAllOfOfOneRefOverAnObjectIsTheModelThatOwnsIt(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Obj: {type: object, properties: {a: {type: string}}}
    Str: {type: string}
    W: {allOf: [{$ref: '#/components/schemas/Obj'}]}
    E: {allOf: [{}, {$ref: '#/components/schemas/Obj'}]}
    V: {allOf: [{$ref: '#/components/schemas/Str'}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"W", "E"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s: got %T", name, typeByName(doc, name))
		assert.Equal(t, componentID("Obj"), useTargetOf(t, model), name)
	}
	scalar, ok := typeByName(doc, "V").(*ir.Scalar)
	require.True(t, ok, "got %T", typeByName(doc, "V"))
	assert.Equal(t, componentID("Str"), useTargetOf(t, scalar))
	assert.NotContains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/W/allOf/0"))
}

// TestAllOf_TwoDiscriminatedBasesElectAndTagAlikeInEitherOrder pins the Base
// and the tag of a schema composing two $refs whose discriminators each map
// it: the base is one whose mapping routes the schema, of those the least
// reference text, and its hierarchy gives the tag, whichever entry and
// whichever declaration is written first. A base whose mapping does not route
// the schema yields to one whose does, whatever their texts.
func TestAllOf_TwoDiscriminatedBasesElectAndTagAlikeInEitherOrder(t *testing.T) {
	t.Parallel()
	a := "    A: {type: object, properties: {k: {type: string}}, discriminator: {propertyName: k, mapping: {sa: '#/components/schemas/S'}}}\n"
	b := "    B: {type: object, properties: {k: {type: string}}, discriminator: {propertyName: k, mapping: {sb: '#/components/schemas/S'}}}\n"
	quietA := "    A: {type: object, properties: {k: {type: string}}, discriminator: {propertyName: k}}\n"
	ab := "    S: {allOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}\n"
	ba := "    S: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/A'}]}\n"
	for name, tc := range map[string]struct{ src, base, mixin, tag string }{
		"both route, A first":          {a + b + ab, "A", "B", "sa"},
		"both route, B first":          {a + b + ba, "A", "B", "sa"},
		"both route, S declared first": {ab + b + a, "A", "B", "sa"},
		"only B routes, A first":       {quietA + b + ab, "B", "A", "sb"},
	} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", tc.src))
		openapitest.RequireNoErrorDiags(t, diags)
		model, ok := typeByName(doc, "S").(*ir.Model)
		require.True(t, ok, name)
		require.NotNil(t, model.Base, name)
		assert.Equal(t, componentID(tc.base), model.Base.Target, name)
		require.Len(t, model.Mixins, 1, name)
		assert.Equal(t, componentID(tc.mixin), model.Mixins[0].Target, name)
		assert.Equal(t, tc.tag, model.DiscriminatorValue, name)
	}
}

// TestAllOf_AClosureBesideARefClosesAsInEverySpelling pins that a closure
// written beside a $ref, beside an allOf of it, beside the $ref in an entry
// or on an entry of its own closes the model over the target alike: it also
// applies to the member the target brings, so it is kept verbatim under one
// key, where written, with one info naming that member.
func TestAllOf_AClosureBesideARefClosesAsInEverySpelling(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    T: {type: object, properties: {a: {type: string}}}
    Beside: {$ref: '#/components/schemas/T', additionalProperties: false}
    Wrap: {allOf: [{$ref: '#/components/schemas/T'}], additionalProperties: false}
    EntryBeside: {allOf: [{$ref: '#/components/schemas/T', additionalProperties: false}]}
    EntryApart: {allOf: [{$ref: '#/components/schemas/T'}, {additionalProperties: false}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Beside", "Wrap", "EntryBeside", "EntryApart"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, name)
		require.NotNil(t, model.Base, name)
		assert.Equal(t, componentID("T"), model.Base.Target, name)
		assert.Equal(t, ir.AdditionalClosed, model.Additional, name)
		assert.Equal(t, []string{"openapi:additionalProperties"}, unmodeledKeys(model.Unmodeled), name)
		at := model.Unmodeled["openapi:additionalProperties"].Provenance.Pointer
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, string(at)), "applies to a", name)
	}
}

// TestUnion_ANoteBesideAVariantsRefRidesOnItsBranchNode pins a oneOf variant
// writing a description beside its $ref, distributed across a body beside the
// union: the variant composes the branch's own node, the model over the target
// holding the note, and the body's members, and is named for the target.
func TestUnion_ANoteBesideAVariantsRefRidesOnItsBranchNode(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Mixed: {type: object, properties: {m: {type: string}}}
    U:
      oneOf:
        - {$ref: '#/components/schemas/Mixed', description: the mixed variant}
      type: object
      properties: {p: {type: string}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 1)
	assert.Equal(t, "mixed", union.Variants[0].Name.Hint)
	variant, ok := doc.Types[union.Variants[0].Type.Target].(*ir.Model)
	require.True(t, ok)
	require.Len(t, variant.Properties, 1)
	assert.Equal(t, "p", variant.Properties[0].WireName)
	require.NotNil(t, variant.Base)
	branch, ok := doc.Types[variant.Base.Target].(*ir.Model)
	require.True(t, ok, "the branch's own node")
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/U/oneOf/0"), branch.ID)
	assert.Equal(t, componentID("Mixed"), useTargetOf(t, branch))
	assert.Equal(t, "the mixed variant", branch.Docs.Description)
}

// TestConjunction_AUnionOfNullAloneIsAVariant pins a union lowered alone whose
// one branch is itself a union admitting null alone, inline or named: the
// reference lifts no such branch, so it stays a variant behind a nullable
// reference, and null is admitted (docs/compilers/openapi.md#union-null-only).
func TestConjunction_AUnionOfNullAloneIsAVariant(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    N: {anyOf: [{type: 'null'}]}
    Inline: {anyOf: [{anyOf: [{type: 'null'}]}]}
    Named: {oneOf: [{$ref: '#/components/schemas/N'}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Inline", "Named"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s stays a union; got %T", name, typeByName(doc, name))
		require.Len(t, union.Variants, 1, name)
		assert.True(t, union.Variants[0].Type.Nullable, "%s admits null through its variant", name)
	}
}

// TestConjunction_ABoundBesideAKeptUnionOverARefIsReadOnce pins a bound
// written beside a union one branch of which shares no kind with the $ref to a
// string it conjoins with, beside the allOf or on its entry: the alias the
// position owns to keep the union holds the bound, which is not also kept. A
// collection bound beside a $ref to an array, which the alias does not hold,
// is kept (docs/compilers/openapi.md#union-beside-structure).
func TestConjunction_ABoundBesideAKeptUnionOverARefIsReadOnce(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    T: {type: string}
    Beside: {allOf: [{$ref: '#/components/schemas/T'}], minLength: 1, oneOf: [{type: string, maxLength: 5}, {type: boolean}]}
    Entry: {allOf: [{$ref: '#/components/schemas/T'}, {minLength: 1, oneOf: [{type: string, maxLength: 5}, {type: boolean}]}]}
    L: {type: array, items: {type: string}}
    Listed: {allOf: [{$ref: '#/components/schemas/L'}], maxItems: 3, oneOf: [{type: array, maxItems: 5}, {type: boolean}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Beside", "Entry"} {
		node, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, "%s is the alias of T; got %T", name, typeByName(doc, name))
		require.NotNil(t, node.Constraints, name)
		assert.Equal(t, int64(1), *node.Constraints.MinLength, name)
		assert.NotContains(t, node.Unmodeled, "openapi:minLength", "%s reads the bound, so keeps none", name)
		assert.Contains(t, node.Unmodeled, "openapi:oneOf", name)
	}
	listed := typeByName(doc, "Listed")
	assert.Equal(t, ir.ReasonDegradedLowering, listed.Common().Unmodeled["openapi:maxItems"].Reason, "the bound is kept, not dropped")
}

// TestConjunction_AnEntryUnionNoBranchOfWhichLivesWarnsOnce holds the one
// warning a union on an allOf entry draws where none of its branches lives: a
// oneOf whose two null branches share the rest's null, which it refuses, its
// other branch dead, names the dead one; and one every branch of which
// requires a member the closure beside the allOf refuses names each branch
// (docs/compilers/openapi.md#union-beside-structure).
func TestConjunction_AnEntryUnionNoBranchOfWhichLivesWarnsOnce(t *testing.T) {
	t.Parallel()
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    NullTwice: {allOf: [{type: [string, 'null']}, {oneOf: [{type: 'null'}, {enum: [null]}, {type: integer}]}]}
    Refused: {allOf: [{type: object, properties: {a: {type: string}}}, {oneOf: [{required: [z]}, {required: [y]}]}], additionalProperties: false}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, words := range map[string]string{
		"NullTwice": "but its null ones admits a value the rest of the allOf admits (allOf/1/oneOf/2: integer)",
		"Refused":   "(allOf/1/oneOf/0: z; allOf/1/oneOf/1: y)",
	} {
		warned := diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name)
		require.Len(t, warned, 1, name)
		assert.Contains(t, warned[0].Message, words, name)
	}
}

// TestConjunction_UnionsNoElectionPicksAreKept holds two readings of unions
// the conjunction does not lower: two oneOfs, which elect none, are kept,
// each a conjunct, the position lowering as the keywords beside them say;
// and an anyOf the schema writes beside a oneOf an entry writes, elected over
// it, narrowing the body, is kept once on the Union as validation logic
// (docs/compilers/openapi.md#competing-keywords).
func TestConjunction_UnionsNoElectionPicksAreKept(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    TwoOneOfs: {oneOf: [{type: string}, {type: integer}], allOf: [{oneOf: [{type: string}, {type: boolean}]}]}
    OwnPassed: {allOf: [{oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}], type: object, properties: {a: {type: string}}, anyOf: [{required: [a]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	two := typeByName(doc, "TwoOneOfs")
	for _, key := range []string{"openapi:oneOf", "openapi:allOf/0"} {
		assert.Equal(t, ir.ReasonDegradedLowering, two.Common().Unmodeled[key].Reason, key)
	}
	passed, ok := typeByName(doc, "OwnPassed").(*ir.Union)
	require.True(t, ok, "OwnPassed distributes the oneOf; got %T", typeByName(doc, "OwnPassed"))
	assert.Equal(t, ir.ReasonValidationOnly, passed.Unmodeled["openapi:anyOf"].Reason)
	for _, variant := range passed.Variants {
		assert.NotContains(t, doc.Types[variant.Type.Target].Common().Unmodeled, "openapi:anyOf", "no variant keeps it")
	}
}

// TestConjunction_ANullOnlyConjunctionIsTheNullType holds a conjunction whose
// kinds meet in null alone, one conjunct writing a union, to the null type in
// every spelling: the closed empty Enum a `type: 'null'` lowers to, never a
// Model, keeping the union once with its one report, an object branch dead
// beside it among them (docs/compilers/openapi.md#union-null-only).
func TestConjunction_ANullOnlyConjunctionIsTheNullType(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Entry: {allOf: [{oneOf: [{type: string}, {type: 'null'}]}, {type: [integer, 'null']}]}
    Beside: {allOf: [{type: [integer, 'null']}], oneOf: [{type: string}, {type: 'null'}]}
    Flat: {type: [integer, 'null'], oneOf: [{type: string}, {type: 'null'}]}
    ObjectEntry: {allOf: [{oneOf: [{type: object, properties: {a: {type: string}}}, {type: 'null'}]}, {type: [integer, 'null']}]}
    ObjectBeside: {allOf: [{type: [integer, 'null']}], oneOf: [{type: object, properties: {a: {type: string}}}, {type: 'null'}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, at := range map[string]string{
		"Entry": "/allOf/0/oneOf", "Beside": "/oneOf", "Flat": "/oneOf", "ObjectEntry": "/allOf/0/oneOf", "ObjectBeside": "/oneOf",
	} {
		node, ok := typeByName(doc, name).(*ir.Enum)
		require.True(t, ok, "%s is the null type; got %T", name, typeByName(doc, name))
		assert.True(t, node.Closed, name)
		assert.Empty(t, node.Members, name)
		kept, ok := node.Unmodeled["openapi:oneOf"]
		require.True(t, ok, "%s keeps its union", name)
		assert.Equal(t, jsontext.Pointer("/components/schemas/"+name+at), kept.Provenance.Pointer, name)
		assert.Len(t, node.Unmodeled, 1, "%s keeps the union once", name)
	}
}

// TestConjunction_ANarrowingUnionNoElectionLowersIsValidationLogic holds a
// union that narrows what its position declares and that the position does
// not lower from to validation logic: two oneOfs beside a $ref, which elect
// neither, and an anyOf on an entry beside the oneOf a union written alone
// elects (docs/compilers/openapi.md#competing-keywords).
func TestConjunction_ANarrowingUnionNoElectionLowersIsValidationLogic(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Str: {type: string}
    BesideRef: {allOf: [{$ref: '#/components/schemas/Str'}, {oneOf: [{maxLength: 3}]}], oneOf: [{minLength: 1}]}
    OnEntry: {oneOf: [{type: string}, {type: integer}], allOf: [{anyOf: [{minLength: 1}, {maximum: 3}]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, key := range map[string]string{"BesideRef": "openapi:oneOf", "OnEntry": "openapi:anyOf"} {
		assert.Equal(t, ir.ReasonValidationOnly, typeByName(doc, name).Common().Unmodeled[key].Reason, name)
	}
	_, isUnion := typeByName(doc, "OnEntry").(*ir.Union)
	assert.True(t, isUnion, "OnEntry is the union written alone")
}

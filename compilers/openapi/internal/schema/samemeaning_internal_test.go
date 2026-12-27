// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// meaningFixture lowers schemas, one document's components, settles them, and
// returns the walk asking DeclarationsAdmitAlike of them, with its registry, and where each
// named component is written.
func meaningFixture(t *testing.T, schemas string) (modelFields, ir.TypeRegistry, func(string) ir.Provenance) {
	t.Helper()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", schemas))
	lowerer.Diags.AppendAll(LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas()))
	doc := lowerer.Document(t)
	membersOf(lowerer.Ctx).registry = doc.Types
	at := func(name string) ir.Provenance {
		return lowerer.Ctx.Place().At(jsontext.Pointer("/components/schemas/" + name))
	}
	shared := budget.New(budget.AtMost(maxMeaningPairs))
	return modelFields{loweringContext: lowerer.Ctx, types: lowerer.Types, meaningBudget: &shared}, doc.Types, at
}

// TestDeclarationsAdmitAlike_DeclarationsAreAlikeWhereTheyAdmitAlike pins Alike read on what
// each declaration admits, in one document, so against one base: two nodes
// alike but for where they sit are alike, as are two texts written alike,
// two models naming themselves alike, and a model, an alias of it adding
// nothing and an inline copy of it; two with different bounds, value sets
// or kinds, an alias adding a bound beside a copy or its base, two keeping
// text apart under a member spelt id or docs, or one lowered beside one
// not, are not, nor is a site no document places.
func TestDeclarationsAdmitAlike_DeclarationsAreAlikeWhereTheyAdmitAlike(t *testing.T) {
	t.Parallel()
	fields, _, at := meaningFixture(t, `    P3: {type: string, maxLength: 3}
    Q3: {type: string, maxLength: 3}
    P5: {type: string, maxLength: 5}
    E1: {type: string, enum: [a, b]}
    E2: {type: string, enum: [a, b]}
    E3: {type: string, enum: [a, c]}
    L1: {type: object, properties: {next: {$ref: '#/components/schemas/L1'}}}
    L2: {type: object, properties: {next: {$ref: '#/components/schemas/L2'}}}
    N1: {type: string, not: {$ref: '#/components/schemas/E1'}}
    N2: {type: string, not: {$ref: '#/components/schemas/E1'}}
    H: {type: object, properties: {a: {type: string, not: {$ref: '#/components/schemas/E1'}}, b: {type: string, not: {$ref: '#/components/schemas/E1'}}}}
    M3: {type: object, properties: {p: {$ref: '#/components/schemas/P3'}}}
    MQ: {type: object, properties: {p: {$ref: '#/components/schemas/Q3'}}}
    M5: {type: object, properties: {p: {$ref: '#/components/schemas/P5'}}}
    Obj: {type: object, properties: {x: {type: string}}}
    Alias: {$ref: '#/components/schemas/Obj'}
    Bounded: {allOf: [{$ref: '#/components/schemas/Obj'}], maxProperties: 3}
    Holder: {type: object, properties: {copy: {type: object, properties: {x: {type: string}}}}}
    I1: {type: object, not: {properties: {id: {const: 1}}}}
    I1b: {type: object, not: {properties: {id: {const: 1}}}}
    I2: {type: object, not: {properties: {id: {const: 2}}}}
    D1: {type: object, not: {properties: {docs: {const: 1}}}}
    D2: {type: object, not: {properties: {docs: {const: 2}}}}
`)
	property := func(name string) ir.Provenance {
		provenance := at("H")
		provenance.Pointer += jsontext.Pointer("/properties/" + name + "/not")
		return provenance
	}
	copied := at("Holder")
	copied.Pointer += "/properties/copy"
	nowhere := at("P3")
	nowhere.Source = 99
	for name, testCase := range map[string]struct {
		a, b ir.Provenance
		want bool
	}{
		"alike nodes placed apart":             {at("P3"), at("Q3"), true},
		"one base, different bounds":           {at("P3"), at("P5"), false},
		"value sets alike":                     {at("E1"), at("E2"), true},
		"value sets apart":                     {at("E1"), at("E3"), false},
		"kinds apart":                          {at("P3"), at("E1"), false},
		"models naming themselves alike":       {at("L1"), at("L2"), true},
		"models naming nodes alike":            {at("M3"), at("MQ"), true},
		"models naming nodes apart":            {at("M3"), at("M5"), false},
		"a model and an alias adding nothing":  {at("Obj"), at("Alias"), true},
		"the alias and an inline copy":         {at("Alias"), copied, true},
		"the model and an inline copy":         {at("Obj"), copied, true},
		"an alias adding a bound and a copy":   {at("Bounded"), copied, false},
		"an alias adding a bound and its base": {at("Bounded"), at("Obj"), false},
		"nodes keeping one reference alike":    {at("N1"), at("N2"), true},
		"text written alike, unlowered":        {property("a"), property("b"), true},
		"a lowered node beside unlowered text": {at("N1"), property("a"), false},
		"a site no document places":            {nowhere, at("P3"), false},
		"kept text alike under a member id":    {at("I1"), at("I1b"), true},
		"kept text apart under a member id":    {at("I1"), at("I2"), false},
		"kept text apart under a member docs":  {at("D1"), at("D2"), false},
	} {
		assert.Equal(t, testCase.want, fields.DeclarationsAdmitAlike(testCase.a, testCase.b), name)
	}
}

// TestSameMeaning_ShowsNothingPastItsBoundOrOfANodeThatDoesNotEncode pins the
// limits of a judgment: past the pairs it may compare, and for a node whose
// encoding fails, it shows nothing, so the two are not alike; a node the
// registry does not hold is not alike either.
func TestSameMeaning_ShowsNothingPastItsBoundOrOfANodeThatDoesNotEncode(t *testing.T) {
	t.Parallel()
	fields, reg, _ := meaningFixture(t, "    P3: {type: string, maxLength: 3}\n    Q3: {type: string, maxLength: 3}\n")
	found := loweredNodes{at: fields.types.Lookup, lookup: reg.Lookup}
	p3, q3 := ir.TypeID("type/openapi/components/schemas/P3"), ir.TypeID("type/openapi/components/schemas/Q3")

	zero := budget.New(budget.AtMost(0))
	spent := newSameMeaningWithBudget(fields.loweringContext, found, &zero)
	assert.False(t, spent.admitAlike([][2]ir.TypeID{{p3, q3}}), "past the bound")
	assert.True(t, newSameMeaning(fields.loweringContext, found).admitAlike([][2]ir.TypeID{{p3, q3}}), "within it")
	assert.False(t, newSameMeaning(fields.loweringContext, found).admitAlike([][2]ir.TypeID{{p3, "type/ghost"}}), "a node the registry lacks")

	odd := *reg[q3].(*ir.Scalar)
	odd.Unmodeled = ir.Unmodeled{"openapi:x": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`{`)}}
	reg["type/odd"] = &odd
	assert.False(t, newSameMeaning(fields.loweringContext, found).admitAlike([][2]ir.TypeID{{p3, "type/odd"}}), "a node that does not encode")

	stray := *reg[q3].(*ir.Scalar)
	stray.Unmodeled = ir.Unmodeled{"openapi:not": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"$ref":"#/x"}`),
		Provenance: ir.Provenance{Source: 99, Pointer: "/x"}}}
	equivalent := stray
	reg["type/stray"], reg["type/twin"] = &stray, &equivalent
	assert.False(t, newSameMeaning(fields.loweringContext, found).admitAlike([][2]ir.TypeID{{"type/stray", "type/twin"}}), "an entry kept where no document places it")
}

// TestBareAliasChain_EndsAtItsEndOrAtTheBound pins the chain of bare aliases a
// judgment reads: from a node, each alias adding nothing to the node it names,
// up to the first node that adds something, and of a chain longer than the
// judgment's bound, the nodes the bound's steps reach.
func TestBareAliasChain_EndsAtItsEndOrAtTheBound(t *testing.T) {
	t.Parallel()
	reg := ir.TypeRegistry{"type/end": &ir.Scalar{ID: "type/end", Base: &ir.TypeRef{Target: "type/primitive/string", Nullable: true}}}
	chainID := func(step int) ir.TypeID { return ir.TypeID("type/alias/" + strconv.Itoa(step)) }
	for step := range maxMeaningPairs + 2 {
		reg[chainID(step)] = &ir.Scalar{ID: chainID(step), Base: &ir.TypeRef{Target: chainID(step + 1)}}
	}
	reg["type/short"] = &ir.Scalar{ID: "type/short", Base: &ir.TypeRef{Target: "type/end"}}
	fresh := func() *sameMeaning {
		b := budget.New(budget.AtMost(maxMeaningPairs))
		return &sameMeaning{nodes: loweredNodes{lookup: reg.Lookup}, comparisons: &b}
	}

	assert.Equal(t, []ir.TypeID{"type/short", "type/end"}, slices.Collect(fresh().bareAliasChain("type/short")))
	end, ok := fresh().throughBareAliases("type/short")
	assert.True(t, ok)
	assert.Equal(t, ir.TypeID("type/end"), end)
	assert.Len(t, slices.Collect(fresh().bareAliasChain(chainID(0))), maxMeaningPairs+1, "a chain past the bound")
	_, ok = fresh().throughBareAliases(chainID(0))
	assert.False(t, ok, "a chain past the bound exhausts the budget")
}

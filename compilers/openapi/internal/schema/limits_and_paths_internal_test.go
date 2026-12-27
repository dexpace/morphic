// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// TestLimits_ExactBoundariesPinFourInternalCaps pins maxRefHops,
// maxValueSetSchemas, maxUnevaluatedScope, and maxUnionedSets at N and N+1.
func TestLimits_ExactBoundariesPinFourInternalCaps(t *testing.T) {
	t.Parallel()
	t.Run("maxRefHops", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 64, maxRefHops)
		var builder strings.Builder
		for i := range maxRefHops + 1 {
			next := fmt.Sprintf("H%d", i+1)
			if i == maxRefHops {
				next = "Missing"
			}
			fmt.Fprintf(&builder, "    H%d: {$ref: '#/components/schemas/%s'}\n", i, next)
		}
		serviceContext := servicectxtest.Context(t, openapitest.ComponentSpecVer("3.1.0", builder.String()), servicectx.Policy{})
		at := slices.Collect(refChain(serviceContext.Context, heldAt(serviceContext.Context, "/components/schemas/H1")))
		past := slices.Collect(refChain(serviceContext.Context, heldAt(serviceContext.Context, "/components/schemas/H0")))
		assert.Nil(t, at[len(at)-1].statement, "at maxRefHops unresolved chain reaches missing target")
		assert.NotNil(t, past[len(past)-1].statement, "past maxRefHops unresolved chain stops before missing target")
		assert.Len(t, past, maxRefHops+1)
		assert.False(t, leadsBackTo(serviceContext.Context, heldAt(serviceContext.Context, jsontext.Pointer(fmt.Sprintf("/components/schemas/H%d", maxRefHops))),
			heldAt(serviceContext.Context, "/components/schemas/H0").Schema))
	})
	t.Run("maxValueSetSchemas", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 256, maxValueSetSchemas)
		branches := func(n int) string {
			parts := make([]string, n)
			for i := range parts {
				parts[i] = fmt.Sprintf("{const: v%d}", i)
			}
			return "[" + strings.Join(parts, ", ") + "]"
		}
		spec := openapitest.ComponentSpecVer("3.1.0",
			"    At: {oneOf: "+branches(maxValueSetSchemas)+"}\n    Past: {oneOf: "+branches(maxValueSetSchemas+1)+"}\n")
		serviceContext := servicectxtest.Context(t, spec, servicectx.Policy{})
		assert.True(t, pureValueSets(serviceContext.Context, heldAt(serviceContext.Context, "/components/schemas/At").ChoiceKeywords().OneOf))
		assert.False(t, pureValueSets(serviceContext.Context, heldAt(serviceContext.Context, "/components/schemas/Past").ChoiceKeywords().OneOf))
	})
	t.Run("maxUnevaluatedScope", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 256, maxUnevaluatedScope)
		branches := func(n int) string {
			parts := make([]string, n)
			for i := range parts {
				parts[i] = fmt.Sprintf("{type: object, properties: {t: {const: v%d}}, required: [t]}", i)
			}
			return "[" + strings.Join(parts, ", ") + "]"
		}
		spec := openapitest.ComponentSpecVer("3.1.0",
			"    At: {oneOf: "+branches(maxUnevaluatedScope)+"}\n    Past: {oneOf: "+branches(maxUnevaluatedScope+1)+"}\n")
		serviceContext := servicectxtest.Context(t, spec, servicectx.Policy{})
		assert.True(t, oneOfExclusive(serviceContext.Context, heldAt(serviceContext.Context, "/components/schemas/At").Schema))
		assert.False(t, oneOfExclusive(serviceContext.Context, heldAt(serviceContext.Context, "/components/schemas/Past").Schema))
	})
	t.Run("maxUnionedSets", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 8, maxUnionedSets)
		makeUnion := func(branches int) admitted {
			cur := admitted{kinds: kindString, fixed: true, values: map[string]kindSet{"v0": kindString}}
			for i := 1; i < branches; i++ {
				cur = cur.or(admitted{kinds: kindString, fixed: true, values: map[string]kindSet{fmt.Sprintf("v%d", i): kindString}})
			}
			return cur
		}
		at := makeUnion(maxUnionedSets + 1)
		past := makeUnion(maxUnionedSets + 2)
		assert.Len(t, at.unionedSets, maxUnionedSets, "at maxUnionedSets keeps sets apart")
		assert.Nil(t, past.unionedSets, "past maxUnionedSets merges into one map")
		assert.Len(t, past.values, maxUnionedSets+2)
	})
	t.Run("maxMemberJudgments", func(t *testing.T) {
		t.Parallel()
		serviceContext := servicectxtest.Context(t, openapitest.ComponentSpecVer("3.1.0", "    S: {type: string}\n"), servicectx.Policy{})
		schemaNode := heldAt(serviceContext.Context, "/components/schemas/S").Schema
		_, at := restMemberFilterOf(serviceContext.Context, schemaNode, conjunctionRest{kinds: kindString}, maxMemberJudgments)
		_, past := restMemberFilterOf(serviceContext.Context, schemaNode, conjunctionRest{kinds: kindString}, maxMemberJudgments+1)
		assert.True(t, at, "at maxMemberJudgments builds filter")
		assert.False(t, past, "past maxMemberJudgments refuses filter")
	})
}

// TestFuncReachGraph_CoversCyclesSinksAndInternalTreeNodes pins every branch of
// funcReachGraph.reaches across cycles, sinks, disjoint components, and
// internal tree nodes feeding into a sink or cycle.
func TestFuncReachGraph_CoversCyclesSinksAndInternalTreeNodes(t *testing.T) {
	t.Parallel()
	nodes := make([]*schemaast.NormalizedSchema, 9)
	for i := range nodes {
		nodes[i] = &schemaast.NormalizedSchema{}
	}
	edges := map[*schemaast.NormalizedSchema]*schemaast.NormalizedSchema{
		nodes[0]: nodes[1], nodes[1]: nodes[2],
		nodes[3]: nodes[4], nodes[4]: nodes[5], nodes[5]: nodes[4],
		nodes[6]: nodes[4], nodes[7]: nodes[8], nodes[8]: nodes[2],
	}
	graph := newFuncReachGraph(func(s *schemaast.NormalizedSchema) *schemaast.NormalizedSchema { return edges[s] })
	assert.True(t, graph.reaches(nodes[0], nodes[0]), "self")
	assert.True(t, graph.reaches(nodes[0], nodes[1]), "ancestor to internal tree node")
	assert.True(t, graph.reaches(nodes[0], nodes[2]), "tree to sink")
	assert.False(t, graph.reaches(nodes[1], nodes[0]), "descendant does not reach ancestor")
	assert.False(t, graph.reaches(nodes[7], nodes[1]), "sibling branch does not reach internal node")
	assert.True(t, graph.reaches(nodes[3], nodes[5]), "tail to cycle")
	assert.True(t, graph.reaches(nodes[6], nodes[4]), "other tail to cycle")
	assert.False(t, graph.reaches(nodes[4], nodes[3]), "cycle does not reach tail")
	assert.False(t, graph.reaches(nodes[0], nodes[4]), "different components")
}

// TestSameMeaning_MaxMeaningPairsExactBoundaryAndSharedFoldBudget pins
// maxMeaningPairs at N and N+1, bare-alias budget exhaustion in admitAlike,
// shared fold budgets, and ir.IsMetadataJSONField ignoring examples and xml.
func TestSameMeaning_MaxMeaningPairsExactBoundaryAndSharedFoldBudget(t *testing.T) {
	t.Parallel()
	reg := ir.TypeRegistry{}
	makeChain := func(prefix string, length int) ir.TypeID {
		for i := range length {
			id := ir.TypeID("type/" + prefix + strconv.Itoa(i))
			next := ir.PrimitiveTypeID(ir.PrimitiveString)
			if i+1 < length {
				next = ir.TypeID("type/" + prefix + strconv.Itoa(i+1))
			}
			reg[id] = &ir.List{ID: id, ElementType: ir.TypeRef{Target: next}}
		}
		return ir.TypeID("type/" + prefix + "0")
	}
	aAt, bAt := makeChain("a", maxMeaningPairs), makeChain("b", maxMeaningPairs)
	aPast, bPast := makeChain("c", maxMeaningPairs+1), makeChain("d", maxMeaningPairs+1)
	found := loweredNodes{at: func(string) (ir.TypeID, bool) { return "", false }, lookup: reg.Lookup}
	serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
	assert.True(t, newSameMeaning(serviceContext.Context, found).admitAlike([][2]ir.TypeID{{aAt, bAt}}), "at maxMeaningPairs")
	assert.False(t, newSameMeaning(serviceContext.Context, found).admitAlike([][2]ir.TypeID{{aPast, bPast}}), "past maxMeaningPairs")

	// Shared budget across calls exhausts on the second call, and bare-alias
	// hops charge the same budget inside admitAlike.
	small := budget.New(budget.AtMost(1))
	reg["type/s1"] = &ir.Scalar{
		ID: "type/s1", Base: &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)},
		Constraints: &ir.Constraints{MaxLength: new(int64(3))},
		Examples:    []ir.Example{{Value: &ir.Value{Kind: ir.ValueString, String: "ab"}}},
		XML:         &ir.XMLHints{Name: "s1"},
	}
	reg["type/s2"] = &ir.Scalar{
		ID: "type/s2", Base: &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)},
		Constraints: &ir.Constraints{MaxLength: new(int64(3))},
		XML:         &ir.XMLHints{Name: "other"},
	}
	assert.True(t, newSameMeaningWithBudget(serviceContext.Context, found, &small).admitAlike([][2]ir.TypeID{{"type/s1", "type/s2"}}),
		"examples and xml are placing members ignored by admitAlike")
	assert.False(t, newSameMeaningWithBudget(serviceContext.Context, found, &small).admitAlike([][2]ir.TypeID{{"type/s1", "type/s2"}}))

	reg["type/bare1"] = &ir.Scalar{ID: "type/bare1", Base: &ir.TypeRef{Target: "type/s1"}}
	reg["type/bare2"] = &ir.Scalar{ID: "type/bare2", Base: &ir.TypeRef{Target: "type/s2"}}
	zero := budget.New(budget.AtMost(0))
	assert.False(t, newSameMeaningWithBudget(serviceContext.Context, found, &zero).admitAlike([][2]ir.TypeID{{"type/bare1", "type/bare2"}}),
		"bare-alias hop exhausts budget inside admitAlike")
}

// TestEnumBoundsReader_CompilesPatternOncePerRun pins that boundsRefuseEveryMember
// shares patternCacheOf so repeated enum members compile a pattern once.
func TestEnumBoundsReader_CompilesPatternOncePerRun(t *testing.T) {
	t.Parallel()
	serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
	cache := patternCacheOf(serviceContext.Context)
	before := cache.BudgetLeft()
	reader := enumBoundsReader(serviceContext.Context)
	cons := &ir.Constraints{Pattern: "^[a-z]{3}$"}
	assert.Equal(t, ir.MatchValid, reader.CheckConstraints(cons, ir.Value{Kind: ir.ValueString, String: "abc"}))
	afterFirst := cache.BudgetLeft()
	assert.Less(t, afterFirst, before, "first check compiles pattern")
	for i := range 10 {
		assert.Equal(t, ir.MatchInvalid, reader.CheckConstraints(cons, ir.Value{Kind: ir.ValueString, String: strconv.Itoa(i)}))
	}
	assert.Equal(t, afterFirst, cache.BudgetLeft(), "subsequent checks reuse cached pattern")
}

// TestCatchAllSummary_FallbackPathsAndClosedTargetRefusal pins memberSummaryOf
// across chained $refs, unresolved $refs, boolean entries, own-property hiding,
// and closed-target declared/refused lookups.
func TestCatchAllSummary_FallbackPathsAndClosedTargetRefusal(t *testing.T) {
	t.Parallel()
	baseProps := make([]string, 0, 36)
	ownProps := make([]string, 0, 30)
	baseReq := make([]string, 36)
	for i := range 36 {
		name := fmt.Sprintf("a%02d", i)
		baseProps = append(baseProps, name+": {type: string}")
		baseReq[i] = name
		if i < 30 {
			ownProps = append(ownProps, name+": {type: string}")
		}
	}
	spec := openapitest.ComponentSpecVer("3.1.0", fmt.Sprintf(`    Base:
      type: object
      properties: {%s}
      required: [%s]
      additionalProperties: false
    BaseAlias: {$ref: '#/components/schemas/Base'}
    BrokenAlias: {$ref: '#/components/schemas/Missing'}
    WithRefsAndBool:
      allOf:
        - true
        - {$ref: '#/components/schemas/BaseAlias'}
        - {$ref: '#/components/schemas/BrokenAlias'}
    Sub:
      allOf:
        - {$ref: '#/components/schemas/Base'}
        - type: object
          properties: {%s}
          required: [a00, z_missing]
          additionalProperties: false
    SubDeclared:
      allOf:
        - {$ref: '#/components/schemas/Base'}
        - type: object
          required: [a00, a35]
`, strings.Join(baseProps, ", "), strings.Join(baseReq, ", "), strings.Join(ownProps, ", ")))
	lowerer, _ := LoweredFor(t, spec)
	diags := LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas())
	assert.Empty(t, memberSummaryOf(lowerer.Ctx, nil).declared)
	assert.NotEmpty(t, memberSummaryOf(lowerer.Ctx, heldAt(lowerer.Ctx, "/components/schemas/WithRefsAndBool").Schema).declared)
	assert.NotEmpty(t, openapitest.PointersOf(diags, diag.UnsatisfiableSchema))
}

// TestValueSetBranches_ScalarTypesAdmitValueAndKindFiltering pins
// scalarTypesAdmitValue across nil types, scalar types, and non-scalar types,
// and pins recordUnreadValues skipping an unrenderable keyword node.
func TestValueSetBranches_ScalarTypesAdmitValueAndKindFiltering(t *testing.T) {
	t.Parallel()
	str := ir.Value{Kind: ir.ValueString, String: "hi"}
	num := ir.Value{Kind: ir.ValueNumber, Number: ir.DecimalLiteral("3")}
	assert.True(t, scalarTypesAdmitValue(nil, str))
	assert.True(t, scalarTypesAdmitValue([]schemaast.JSONSchemaTypeName{schemaast.KindObject, schemaast.KindString}, str))
	assert.False(t, scalarTypesAdmitValue([]schemaast.JSONSchemaTypeName{schemaast.KindObject, schemaast.KindArray}, str))
	assert.True(t, scalarTypesAdmitValue([]schemaast.JSONSchemaTypeName{schemaast.KindInteger}, num))
	assert.False(t, scalarTypesAdmitValue([]schemaast.JSONSchemaTypeName{schemaast.KindBoolean}, num))

	serviceContext := servicectxtest.Context(t, openapitest.ComponentSpecVer("3.1.0", "    Bad: {enum: [.nan]}\n"), servicectx.Policy{})
	seen, collides := map[string]ir.RawValue{}, map[string]bool{}
	recordUnreadValues(heldAt(serviceContext.Context, "/components/schemas/Bad").Schema, []string{"enum"}, seen, collides)
	assert.Empty(t, seen)
	assert.Empty(t, collides)
}

// TestModelRoutes_NamesAnotherImplementsAndCancellation pins namesAnother,
// Model.Implements traversal in tagreadings/declarationRefuses, and prompt
// context cancellation across fixedTagsOfRouted and routeName.
func TestModelRoutes_NamesAnotherImplementsAndCancellation(t *testing.T) {
	t.Parallel()
	counts := map[string]int{"Cat": 1, "Dup": 2}
	assert.False(t, namesAnother(counts, "Cat", "Cat"))
	assert.True(t, namesAnother(counts, "Dog", "Cat"))
	assert.True(t, namesAnother(counts, "Dup", "Dup"))
	assert.False(t, namesAnother(counts, "Cat", "Bird"))

	iface := &ir.Model{
		ID: "type/iface",
		Properties: []ir.Property{{
			WireName: "kind",
			Type:     ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)},
			Constraints: &ir.Constraints{
				Pattern: "^ok$",
			},
		}},
	}
	base := &ir.Model{ID: "type/base", Discriminator: &ir.Discriminator{PropertyName: "kind"}}
	sub := &ir.Model{ID: "type/sub", Base: &ir.TypeRef{Target: "type/base"}, Implements: []ir.TypeRef{{Target: "type/iface"}}}
	reg := ir.TypeRegistry{"type/base": base, "type/sub": sub, "type/iface": iface}
	aliases := ir.NewAliasChainIndex(reg.Lookup)

	serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
	stored := &storedDiscriminator{loweringContext: serviceContext.Context, model: base, pointer: "/components/schemas/Base",
		discriminator: &schemaast.Discriminator{PropertyName: "kind"}}
	table := newRouteTable(stored, irfacts.New(&ir.Document{Types: reg}), reg, aliases)
	assert.True(t, table.refusesName("type/sub", "Sub"), "Implements property pattern refuses component name")

	// Diamond, single-parent reuse, collapsed length bounds, distinct patterns,
	// and non-collapsible alias extraProperties in constrainedTagProperties.
	ifaceTwo := &ir.Model{ID: "type/ifaceTwo", Implements: []ir.TypeRef{{Target: "type/iface"}}}
	unconstrained := &ir.Model{ID: "type/unconstrained", Properties: []ir.Property{{WireName: "kind", Type: ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}}}}
	diamond := &ir.Model{ID: "type/diamond", Base: &ir.TypeRef{Target: "type/sub"}, Implements: []ir.TypeRef{{Target: "type/ifaceTwo"}}, Mixins: []ir.TypeRef{{Target: "type/unconstrained"}}}
	minLength := int64(4)
	maxLength := int64(2)
	aliasScalar := &ir.Scalar{ID: "type/aliasTag", Base: &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{Pattern: "^A[0-9]"}}
	boundedParent := &ir.Model{ID: "type/boundedParent", Properties: []ir.Property{{
		WireName: "kind", Type: ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{MinLength: &minLength, Pattern: "^A"},
	}}}
	maxBounded := &ir.Model{ID: "type/maxBounded", Properties: []ir.Property{{
		WireName: "kind", Type: ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{MaxLength: &maxLength},
	}}}
	boundedChild := &ir.Model{
		ID:   "type/boundedChild",
		Base: &ir.TypeRef{Target: "type/boundedParent"},
		Properties: []ir.Property{
			{WireName: "kind", Type: ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{Pattern: "z$"}},
			{WireName: "kind", Type: ir.TypeRef{Target: "type/aliasTag"}},
		},
	}
	boundedLeaf := &ir.Model{ID: "type/boundedLeaf", Base: &ir.TypeRef{Target: "type/boundedChild"}}
	reg[ir.PrimitiveTypeID(ir.PrimitiveString)] = &ir.Primitive{ID: ir.PrimitiveTypeID(ir.PrimitiveString), PrimitiveKind: ir.PrimitiveString}
	reg["type/ifaceTwo"], reg["type/unconstrained"], reg["type/diamond"] = ifaceTwo, unconstrained, diamond
	reg["type/aliasTag"], reg["type/boundedParent"], reg["type/boundedChild"], reg["type/boundedLeaf"] = aliasScalar, boundedParent, boundedChild, boundedLeaf
	reg["type/maxBounded"] = maxBounded
	diamondContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
	diamondStored := &storedDiscriminator{loweringContext: diamondContext.Context, model: base, pointer: "/components/schemas/Base",
		discriminator: &schemaast.Discriminator{PropertyName: "kind"}}
	diamondTable := newRouteTable(diamondStored, irfacts.New(&ir.Document{Types: reg}), reg, ir.NewAliasChainIndex(reg.Lookup))
	assert.True(t, diamondTable.refusesName("type/diamond", "Diamond"))
	assert.True(t, diamondTable.refusesName("type/boundedLeaf", "Az"), "collapsed MinLength refuses short tag")
	assert.True(t, diamondTable.refusesName("type/maxBounded", "Sub"), "MaxLength on plain string tag refuses longer tag")
	assert.False(t, diamondTable.refusesName("type/maxBounded", "Su"), "MaxLength on plain string tag admits shorter tag")
	assert.True(t, diamondTable.refusesName("type/boundedLeaf", "Abcd"), "second distinct pattern refuses tag")
	assert.True(t, diamondTable.refusesName("type/boundedLeaf", "Abcdz"), "extraProperties alias pattern refuses non-digit tag")
	assert.False(t, diamondTable.refusesName("type/boundedLeaf", "A1cdz"), "tag satisfying collapsed bounds, both patterns, and alias is admitted")

	// Cancelled inside byEntry loop, byName loop (with empty byEntry), routeName
	// (with DiscriminatorInference off), and stored.settle returning nil on cancel.
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	tableByEntry := newRouteTable(stored, irfacts.New(&ir.Document{Types: reg}), reg, aliases)
	tableByEntry.byEntry["type/sub"] = true
	assert.False(t, tableByEntry.route(cancelled))
	tableByName := newRouteTable(stored, irfacts.New(&ir.Document{Types: reg}), reg, aliases)
	tableByName.byName["type/sub"] = "Sub"
	assert.False(t, tableByName.route(cancelled))
	assert.Empty(t, base.Discriminator.Mapping)

	offContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{
		Schema: schemactx.Policy{DiscriminatorInference: schemactx.DiscriminatorInference{Disabled: true}},
	})
	storedOff := &storedDiscriminator{loweringContext: offContext.Context, model: base, schema: &schemaast.Schema{}, pointer: "/components/schemas/Base",
		discriminator: &schemaast.Discriminator{PropertyName: "kind"}}
	tableOff := newRouteTable(storedOff, irfacts.New(&ir.Document{Types: reg}), reg, aliases)
	tableOff.byName["type/sub"] = "Sub"
	assert.False(t, tableOff.route(&ctxtest.Countdown{Context: t.Context(), Left: 0}))
	assert.Empty(t, base.Discriminator.Mapping)

	cancelledDiags, cancelledMap := storedOff.settle(&ctxtest.Countdown{Context: t.Context(), Left: 0}, irfacts.New(&ir.Document{Types: reg}), reg, aliases)
	assert.Empty(t, cancelledDiags)
	assert.Nil(t, cancelledMap)

	cancelSpec := openapitest.ComponentSpecVer("3.1.0", `    Base:
      type: object
      discriminator: {propertyName: kind, mapping: {sub: '#/components/schemas/Sub'}}
      properties: {kind: {type: string}}
    Sub: {allOf: [{$ref: '#/components/schemas/Base'}]}
`)
	cancelLowerer, _ := LoweredFor(t, cancelSpec)
	LowerComponentSchemas(t.Context(), cancelLowerer.Ctx, cancelLowerer.Types, cancelLowerer.Schemas())
	cancelDoc := cancelLowerer.Document(t)
	cancelDisc := modelDiscriminatorsOf(cancelLowerer.Ctx)
	for _, storedEntry := range cancelDisc.stored {
		diagsOut, mapOut := storedEntry.settle(cancelled, irfacts.New(cancelDoc), cancelDoc.Types, ir.NewAliasChainIndex(cancelDoc.Types.Lookup))
		assert.Empty(t, diagsOut)
		assert.Nil(t, mapOut)
	}

	// Verify modelTag on non-model target and pure-model cycle in settleModelComponent.
	memo := tagSetMemoOf(serviceContext.Context)
	types := aliasedTypes{registry: reg, aliases: aliases}
	assert.Equal(t, anything(), memo.modelTag(types, ir.PrimitiveTypeID(ir.PrimitiveString), "kind"))

	cycA := &ir.Model{ID: "type/ca", Base: &ir.TypeRef{Target: "type/cb"}}
	cycB := &ir.Model{ID: "type/cb", Base: &ir.TypeRef{Target: "type/ca"}}
	cycReg := ir.TypeRegistry{"type/ca": cycA, "type/cb": cycB}
	cycTypes := aliasedTypes{registry: cycReg, aliases: ir.NewAliasChainIndex(cycReg.Lookup)}
	assert.Equal(t, anything(), memo.modelTag(cycTypes, "type/ca", "kind"))
	require.Equal(t, jsontext.Pointer("/components/schemas/Base"), stored.pointer)
}

// TestScaling_LinearGrowthOnCyclesDiscriminatorsAndFallbackChains pins linear
// marginal growth via costtest for narrowCycleKinds, modelroutes tag readings,
// and bare-$ref fallback chains.
func TestScaling_LinearGrowthOnCyclesDiscriminatorsAndFallbackChains(t *testing.T) {
	t.Parallel()
	t.Run("narrowCycleKinds", func(t *testing.T) {
		t.Parallel()
		sizes := [3]int{40, 80, 160}
		var counts [3]int
		for i, count := range sizes {
			var builder strings.Builder
			for step := range count {
				extra := ""
				if step == 0 {
					extra = ", {type: object, properties: {x: {type: string}}}"
				}
				fmt.Fprintf(&builder, "    R%d: {allOf: [{$ref: '#/components/schemas/R%d'}%s]}\n", step, (step+1)%count, extra)
			}
			serviceContext := servicectxtest.Context(t, openapitest.ComponentSpecVer("3.1.0", builder.String()), servicectx.Policy{})
			admissionOf(serviceContext.Context, heldAt(serviceContext.Context, "/components/schemas/R0"))
			counts[i] = admissionStore(serviceContext.Context).cycleReads
		}
		costtest.AssertMarginalGrowth(t, sizes, counts, "cycle member reads")
	})
	t.Run("modelRoutesTagReadings", func(t *testing.T) {
		t.Parallel()
		sizes := [3]int{20, 40, 80}
		var counts [3]int
		for i, count := range sizes {
			var builder strings.Builder
			builder.WriteString("    D0: {type: object, discriminator: {propertyName: kind}, properties: {kind: {type: string, minLength: 1}}, required: [kind]}\n")
			for step := 1; step <= count; step++ {
				fmt.Fprintf(&builder, "    D%d: {allOf: [{$ref: '#/components/schemas/D%d'}, {type: object, properties: {p%d: {type: string}, kind: {type: string, minLength: 1}}}]}\n",
					step, step-1, step)
			}
			lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", builder.String()))
			LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas())
			lowerer.Document(t)
			counts[i] = tagSetMemoOf(lowerer.Ctx).reads
		}
		costtest.AssertMarginalGrowth(t, sizes, counts, "discriminator tag readings")
	})
	t.Run("fallbackBareRefChain", func(t *testing.T) {
		t.Parallel()
		sizes := [3]int{40, 80, 160}
		var counts [3]int
		for i, count := range sizes {
			var builder strings.Builder
			builder.WriteString("    Leaf: {type: string, description: leaf}\n")
			builder.WriteString("    Broken: {$ref: '#/components/schemas/Missing'}\n")
			for step := range count {
				target := "Leaf"
				if step > 0 {
					target = fmt.Sprintf("H%d", step-1)
				}
				fmt.Fprintf(&builder, "    H%d: {$ref: '#/components/schemas/%s'}\n", step, target)
			}
			serviceContext := servicectxtest.Context(t, openapitest.ComponentSpecVer("3.1.0", builder.String()), servicectx.Policy{})
			assert.Empty(t, fallbackAnnotationsOf(serviceContext.Context, heldAt(serviceContext.Context, "/components/schemas/Broken")).Referents)
			for step := range count {
				use := fallbackAnnotationsOf(serviceContext.Context, heldAt(serviceContext.Context, jsontext.Pointer(fmt.Sprintf("/components/schemas/H%d", step))))
				assert.Len(t, use.Referents, 1)
			}
			store := &schemaRunStoresOf(serviceContext.Context).fallback
			counts[i] = store.hops
			assert.Equal(t, 1, store.reads, "count=%d: readLent runs once for Leaf across entire bare-ref chain", count)
		}
		costtest.AssertMarginalGrowth(t, sizes, counts, "cached bare-ref hops")
	})
	t.Run("componentWalkPoolResetsOversizedEdgeMap", func(t *testing.T) {
		t.Parallel()
		var pool componentWalkPool[int]
		const vertexCount = maxPooledWalkEdges + 16
		settled := make([]bool, vertexCount)
		walkComponentsIn(&pool, 0,
			func(v int) []int {
				if v+1 < vertexCount {
					return []int{v + 1}
				}
				return nil
			},
			func(v int) bool { return settled[v] },
			func(component closedComponent[int]) {
				for _, member := range component.members {
					settled[member] = true
				}
			},
		)
		require.Len(t, pool.idle, 1)
		assert.Equal(t, 0, pool.idle[0].peakEdges, "oversized edge map is replaced rather than retained across walks")
	})
}

// TestUnionBoundsReading_EdgeCases pins unionBoundsReading.Settle on a
// non-union target and on a closed union pointing to an open enum or nullable
// variant.
func TestUnionBoundsReading_EdgeCases(t *testing.T) {
	t.Parallel()
	serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
	openEnum := &ir.Enum{
		ID:        "type/open",
		ValueType: ir.PrimitiveString,
		Closed:    false,
		Members:   []ir.EnumMember{{Value: ir.Value{Kind: ir.ValueString, String: "a"}}},
	}
	literal := &ir.Literal{
		ID:    "type/lit",
		Value: ir.Value{Kind: ir.ValueString, String: "a"},
	}
	minLength := int64(5)
	openUnion := &ir.Union{
		ID:          "type/union-open",
		Closed:      true,
		Constraints: &ir.Constraints{MinLength: &minLength},
		Variants:    []ir.Variant{{Type: ir.TypeRef{Target: "type/open"}}},
	}
	nullableUnion := &ir.Union{
		ID:          "type/union-null",
		Closed:      true,
		Constraints: &ir.Constraints{MinLength: &minLength},
		Variants:    []ir.Variant{{Type: ir.TypeRef{Target: "type/lit", Nullable: true}}},
	}
	registry := ir.TypeRegistry{
		"type/open":       openEnum,
		"type/lit":        literal,
		"type/union-open": openUnion,
		"type/union-null": nullableUnion,
	}
	aliases := ir.NewAliasChainIndex(registry.Lookup)

	assert.Empty(t, unionBoundsReading{loweringContext: serviceContext.Context, id: "type/lit", pointer: "/components/schemas/Lit"}.Apply(t.Context(), registry, aliases))
	assert.Empty(t, unionBoundsReading{loweringContext: serviceContext.Context, id: "type/union-open", pointer: "/components/schemas/Open"}.Apply(t.Context(), registry, aliases))
	assert.Empty(t, unionBoundsReading{loweringContext: serviceContext.Context, id: "type/union-null", pointer: "/components/schemas/Null"}.Apply(t.Context(), registry, aliases))
}

// TestAdmissionBudgets_ExhaustionFallsBackCleanly pins judgment-budget
// exhaustion handling in declarationRefuses, judgeMembers, and
// restMemberFilter.rejects so over-budget checks stop boundedly without false
// refusals.
func TestAdmissionBudgets_ExhaustionFallsBackCleanly(t *testing.T) {
	t.Parallel()
	const heavyPattern = "^a{990}[a-z0-9]+$"
	prefix := strings.Repeat("a", 990)

	t.Run("declarationRefuses", func(t *testing.T) {
		t.Parallel()
		base := &ir.Model{ID: "type/base", Discriminator: &ir.Discriminator{PropertyName: "kind"}}
		registry := ir.TypeRegistry{"type/base": base}
		implements := make([]ir.TypeRef, 0, 5)
		extraImplements := make([]ir.TypeRef, 0, 5)
		for index := range 5 {
			pattern := fmt.Sprintf("^a{%d}[a-z0-9]+$", 990-index)
			id := ir.TypeID(fmt.Sprintf("type/parent-%d", index))
			registry[id] = &ir.Model{
				ID: id,
				Properties: []ir.Property{{
					WireName:    "kind",
					Type:        ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)},
					Constraints: &ir.Constraints{Pattern: pattern},
				}},
			}
			implements = append(implements, ir.TypeRef{Target: id})

			aliasID := ir.TypeID(fmt.Sprintf("type/alias-%d", index))
			registry[aliasID] = &ir.Scalar{
				ID:          aliasID,
				Base:        &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)},
				Constraints: &ir.Constraints{Pattern: pattern},
			}
			extraID := ir.TypeID(fmt.Sprintf("type/extra-parent-%d", index))
			registry[extraID] = &ir.Model{
				ID: extraID,
				Properties: []ir.Property{{
					WireName: "kind",
					Type:     ir.TypeRef{Target: aliasID},
				}},
			}
			extraImplements = append(extraImplements, ir.TypeRef{Target: extraID})
		}
		registry["type/sub"] = &ir.Model{
			ID:         "type/sub",
			Base:       &ir.TypeRef{Target: "type/base"},
			Implements: implements,
		}
		registry["type/sub-extra"] = &ir.Model{
			ID:         "type/sub-extra",
			Base:       &ir.TypeRef{Target: "type/base"},
			Implements: extraImplements,
		}
		aliases := ir.NewAliasChainIndex(registry.Lookup)
		serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
		stored := &storedDiscriminator{
			loweringContext: serviceContext.Context,
			model:           base,
			pointer:         "/components/schemas/Base",
			discriminator:   &schemaast.Discriminator{PropertyName: "kind"},
		}
		table := newRouteTable(stored, irfacts.New(&ir.Document{Types: registry}), registry, aliases)
		assert.False(t, table.refusesName("type/sub", prefix+"x"))
		assert.False(t, table.refusesName("type/sub-extra", prefix+"x"))
	})

	t.Run("judgeMembers_and_restMemberFilter", func(t *testing.T) {
		t.Parallel()
		var members strings.Builder
		for index := range 20 {
			if index > 0 {
				members.WriteString(", ")
			}
			fmt.Fprintf(&members, "%q", fmt.Sprintf("%s%02d", prefix, index))
		}
		spec := openapitest.ComponentSpecVer("3.1.0", fmt.Sprintf(`    BesideUnion:
      enum: [%s]
      anyOf:
        - {type: string, pattern: %q}
        - {type: integer}
    FilteredByRest:
      type: string
      pattern: %q
      anyOf:
        - {enum: [%s]}
        - {const: %q}
`, members.String(), heavyPattern, heavyPattern, members.String(), prefix+"zz"))
		lowerer, _ := LoweredFor(t, spec)
		LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas())
		doc := lowerer.Document(t)
		assert.NotNil(t, doc.Types["type/openapi/components/schemas/BesideUnion"])
		assert.NotNil(t, doc.Types["type/openapi/components/schemas/FilteredByRest"])
	})
}

// TestModelRoutes_SubtypeTagUnionAndOrderInvariance pins subtypeTagReading's
// constrained-tag refusal and lazy admission reader, *ir.Union constrained
// string tag routing to DecodeOnlyRoutes, maxRouteTagDeclarations cap
// boundaries, diamond deduplication, repeated-constraint collapsing, and
// order-invariance across reversed allOf and cyclic SCC entry orders.
func TestModelRoutes_SubtypeTagUnionAndOrderInvariance(t *testing.T) {
	t.Parallel()

	t.Run("subtypeTagReading and Union constrained string tag", func(t *testing.T) {
		t.Parallel()
		spec := openapitest.ComponentSpecVer("3.1.0", `    Pet:
      type: object
      discriminator: {propertyName: kind}
      properties: {kind: {type: string}}
      required: [kind]
    Plain:
      allOf:
        - {$ref: '#/components/schemas/Pet'}
        - {type: object, properties: {name: {type: string}}}
    Dog:
      allOf:
        - {$ref: '#/components/schemas/Pet'}
        - {type: object, properties: {kind: {type: string, pattern: '^pet_'}}}
    Bird:
      allOf:
        - {$ref: '#/components/schemas/Pet'}
        - type: object
          properties:
            kind:
              oneOf:
                - {type: string, pattern: '^bird_'}
                - {type: string, maxLength: 2}
    Sparrow:
      allOf:
        - {$ref: '#/components/schemas/Pet'}
        - type: object
          properties:
            kind:
              oneOf:
                - {type: string, pattern: '^S'}
                - {type: string, maxLength: 2}
`)
		lowerer, _ := LoweredFor(t, spec)
		LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas())
		registry, diags := lowerer.Types.Finish(t.Context())
		openapitest.RequireNoErrorDiags(t, diags)

		pet, ok := registry["type/openapi/components/schemas/Pet"].(*ir.Model)
		require.True(t, ok)
		require.NotNil(t, pet.Discriminator)
		assert.Equal(t, map[string]ir.TypeID{
			"Pet":     "type/openapi/components/schemas/Pet",
			"Plain":   "type/openapi/components/schemas/Plain",
			"Sparrow": "type/openapi/components/schemas/Sparrow",
		}, pet.Discriminator.Mapping)
		assert.Equal(t, map[string]ir.TypeID{
			"Dog":  "type/openapi/components/schemas/Dog",
			"Bird": "type/openapi/components/schemas/Bird",
		}, pet.Discriminator.DecodeOnlyRoutes)

		dog, ok := registry["type/openapi/components/schemas/Dog"].(*ir.Model)
		require.True(t, ok)
		assert.Empty(t, dog.DiscriminatorValue, "subtypeTagReading must clear DiscriminatorValue when pattern rejects component name")
		assert.Equal(t, ir.Inferred("discriminator-inference"), dog.Provenance.Inferred)

		bird, ok := registry["type/openapi/components/schemas/Bird"].(*ir.Model)
		require.True(t, ok)
		assert.Empty(t, bird.DiscriminatorValue, "subtypeTagReading must clear DiscriminatorValue when constrained string Union rejects component name")
		assert.Equal(t, ir.Inferred("discriminator-inference"), bird.Provenance.Inferred)

		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.InferredDiscriminator, "/components/schemas/Dog"))
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.InferredDiscriminator, "/components/schemas/Bird"))

		// Unconstrained hierarchy must not allocate store.admission at all.
		unconstrainedSpec := openapitest.ComponentSpecVer("3.1.0", `    Root:
      type: object
      discriminator: {propertyName: kind}
      properties: {kind: {type: string}}
    Leaf: {allOf: [{$ref: '#/components/schemas/Root'}]}
`)
		plainLowerer, _ := LoweredFor(t, unconstrainedSpec)
		LowerComponentSchemas(t.Context(), plainLowerer.Ctx, plainLowerer.Types, plainLowerer.Schemas())
		_, plainDiags := plainLowerer.Types.Finish(t.Context())
		openapitest.RequireNoErrorDiags(t, plainDiags)
		assert.Nil(t, modelDiscriminatorsOf(plainLowerer.Ctx).admission,
			"unconstrained tag hierarchy must not allocate a value admission reader")
	})

	t.Run("declaration cap boundary and reversed allOf order-invariance", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []string{"patterns", "extras"} {
			for _, parentCount := range []int{maxRouteTagDeclarations, maxRouteTagDeclarations + 1} {
				var forwardResult, reverseResult bool
				for _, reverse := range []bool{false, true} {
					base := &ir.Model{ID: "type/base", Discriminator: &ir.Discriminator{PropertyName: "kind"}}
					registry := ir.TypeRegistry{
						"type/base":                            base,
						ir.PrimitiveTypeID(ir.PrimitiveString): &ir.Primitive{ID: ir.PrimitiveTypeID(ir.PrimitiveString), PrimitiveKind: ir.PrimitiveString},
					}
					implements := make([]ir.TypeRef, 0, parentCount)
					for i := range parentCount {
						pattern := fmt.Sprintf("^(?:Sub|p%03d)$", i)
						if i == parentCount-1 {
							pattern = "^reject$"
						}
						parentID := ir.TypeID(fmt.Sprintf("type/p%03d", i))
						if kind == "patterns" {
							registry[parentID] = &ir.Model{
								ID: parentID,
								Properties: []ir.Property{{
									ID:          ir.PropertyID(fmt.Sprintf("property/p%03d/kind", i)),
									WireName:    "kind",
									Type:        ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)},
									Constraints: &ir.Constraints{Pattern: pattern},
								}},
							}
						} else {
							aliasID := ir.TypeID(fmt.Sprintf("type/a%03d", i))
							registry[aliasID] = &ir.Scalar{
								ID:          aliasID,
								Base:        &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)},
								Constraints: &ir.Constraints{Pattern: pattern},
							}
							registry[parentID] = &ir.Model{
								ID: parentID,
								Properties: []ir.Property{{
									ID:       ir.PropertyID(fmt.Sprintf("property/p%03d/kind", i)),
									WireName: "kind",
									Type:     ir.TypeRef{Target: aliasID},
								}},
							}
						}
						implements = append(implements, ir.TypeRef{Target: parentID})
					}
					if reverse {
						slices.Reverse(implements)
					}
					registry["type/sub"] = &ir.Model{ID: "type/sub", Base: &ir.TypeRef{Target: "type/base"}, Implements: implements}
					serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
					stored := &storedDiscriminator{
						loweringContext: serviceContext.Context,
						model:           base,
						pointer:         "/components/schemas/Base",
						discriminator:   &schemaast.Discriminator{PropertyName: "kind"},
					}
					table := newRouteTable(stored, irfacts.New(&ir.Document{Types: registry}), registry, ir.NewAliasChainIndex(registry.Lookup))
					refused := table.refusesName("type/sub", "Sub")
					if reverse {
						reverseResult = refused
					} else {
						forwardResult = refused
					}
				}
				assert.Equal(t, forwardResult, reverseResult, "%s count=%d must be allOf-order invariant", kind, parentCount)
				assert.Equal(t, parentCount == maxRouteTagDeclarations, forwardResult, "%s count=%d boundary", kind, parentCount)
			}
		}
	})

	t.Run("cyclic SCC entry order-invariance and diamond deduplication", func(t *testing.T) {
		t.Parallel()
		buildCycleRegistry := func() ir.TypeRegistry {
			aliasA := &ir.Scalar{ID: "type/aliasA", Base: &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{Pattern: "^[A-Z]"}}
			aliasB := &ir.Scalar{ID: "type/aliasB", Base: &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{Pattern: "^Sub"}}
			cycleZero := &ir.Model{
				ID:   "type/c0",
				Base: &ir.TypeRef{Target: "type/c1"},
				Properties: []ir.Property{
					{ID: "property/c0/kind", WireName: "kind", Type: ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{Pattern: "^S"}},
					{ID: "property/c0/kind2", WireName: "kind", Type: ir.TypeRef{Target: "type/aliasA"}},
				},
			}
			cycleOne := &ir.Model{
				ID:   "type/c1",
				Base: &ir.TypeRef{Target: "type/c2"},
				Properties: []ir.Property{
					{ID: "property/c1/kind", WireName: "kind", Type: ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{Pattern: "^Sub"}},
					{ID: "property/c1/kind2", WireName: "kind", Type: ir.TypeRef{Target: "type/aliasB"}},
				},
			}
			cycleTwo := &ir.Model{
				ID:   "type/c2",
				Base: &ir.TypeRef{Target: "type/c0"},
				Properties: []ir.Property{
					{ID: "property/c2/kind", WireName: "kind", Type: ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{Pattern: "^only$"}},
				},
			}
			// Diamond with duplicate patterns/extras across branches and
			// single-parent repeated pattern/alias collapsing.
			grandparent := &ir.Model{
				ID: "type/gp",
				Properties: []ir.Property{
					{ID: "property/gp/p", WireName: "kind", Type: ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{Pattern: "^[A-Z]"}},
					{ID: "property/gp/a", WireName: "kind", Type: ir.TypeRef{Target: "type/aliasA"}},
				},
			}
			branchLeft := &ir.Model{
				ID:   "type/left",
				Base: &ir.TypeRef{Target: "type/gp"},
				Properties: []ir.Property{
					{ID: "property/left/p", WireName: "kind", Type: ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{Pattern: "^Sub"}},
					{ID: "property/left/a", WireName: "kind", Type: ir.TypeRef{Target: "type/aliasB"}},
				},
			}
			branchRight := &ir.Model{
				ID:   "type/right",
				Base: &ir.TypeRef{Target: "type/gp"},
				Properties: []ir.Property{
					{ID: "property/right/p", WireName: "kind", Type: ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{Pattern: "^Sub"}},
					{ID: "property/right/a", WireName: "kind", Type: ir.TypeRef{Target: "type/aliasB"}},
				},
			}
			diamondTop := &ir.Model{
				ID:         "type/diamondTop",
				Base:       &ir.TypeRef{Target: "type/left"},
				Implements: []ir.TypeRef{{Target: "type/right"}},
			}
			repeatedChild := &ir.Model{
				ID:   "type/repeatedChild",
				Base: &ir.TypeRef{Target: "type/gp"},
				Properties: []ir.Property{
					{ID: "property/rep/p", WireName: "kind", Type: ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}, Constraints: &ir.Constraints{Pattern: "^[A-Z]"}},
					{ID: "property/rep/a", WireName: "kind", Type: ir.TypeRef{Target: "type/aliasA"}},
				},
			}
			return ir.TypeRegistry{
				ir.PrimitiveTypeID(ir.PrimitiveString): &ir.Primitive{ID: ir.PrimitiveTypeID(ir.PrimitiveString), PrimitiveKind: ir.PrimitiveString},
				"type/aliasA":                          aliasA,
				"type/aliasB":                          aliasB,
				"type/c0":                              cycleZero,
				"type/c1":                              cycleOne,
				"type/c2":                              cycleTwo,
				"type/gp":                              grandparent,
				"type/left":                            branchLeft,
				"type/right":                           branchRight,
				"type/diamondTop":                      diamondTop,
				"type/repeatedChild":                   repeatedChild,
			}
		}

		reg1, reg2 := buildCycleRegistry(), buildCycleRegistry()
		ctx1 := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
		ctx2 := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
		store1, store2 := modelDiscriminatorsOf(ctx1.Context), modelDiscriminatorsOf(ctx2.Context)
		aliases1, aliases2 := ir.NewAliasChainIndex(reg1.Lookup), ir.NewAliasChainIndex(reg2.Lookup)

		refusedFromC0 := store1.refusesTag(ctx1.Context, reg1, aliases1, "type/c0", "kind", "Sub")
		refusedFromC2 := store2.refusesTag(ctx2.Context, reg2, aliases2, "type/c2", "kind", "Sub")
		assert.True(t, refusedFromC0)
		assert.Equal(t, refusedFromC0, refusedFromC2)
		node1 := store1.constrainedTagProperties(reg1, aliases1, "type/c0", "kind")
		node2 := store2.constrainedTagProperties(reg2, aliases2, "type/c2", "kind")
		assert.Equal(t, ir.TypeID("type/c0"), node1.id)
		assert.Equal(t, node1.id, node2.id)
		assert.Equal(t, node1.ownPatterns, node2.ownPatterns)

		assert.False(t, store1.refusesTag(ctx1.Context, reg1, aliases1, "type/diamondTop", "kind", "Sub"))
		repeatedNode := store1.constrainedTagProperties(reg1, aliases1, "type/repeatedChild", "kind")
		assert.Empty(t, repeatedNode.ownPatterns, "repeated single-parent pattern collapses to parent")
		assert.Empty(t, repeatedNode.ownExtras, "repeated single-parent extra collapses to parent")
		assert.False(t, store1.refusesTag(ctx1.Context, reg1, aliases1, "type/repeatedChild", "kind", "Sub"))
	})
}

// TestModelRoutes_ConstrainedTagHierarchyAllocationsGrowLinearly pins that
// settling discriminator routes and subtype tag readings over an n-deep chain
// of models constraining kind allocates linearly in n across collapsed length
// bounds, distinct patterns, and distinct alias scalars. Not parallel so
// GOMAXPROCS(1) and runtime.MemStats measure this test's allocations alone.
func TestModelRoutes_ConstrainedTagHierarchyAllocationsGrowLinearly(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })

	for _, scenario := range []struct {
		name  string
		build func(count int) string
	}{
		{
			name: "collapsed length bounds",
			build: func(count int) string {
				var builder strings.Builder
				builder.WriteString("    D0: {type: object, discriminator: {propertyName: kind}, properties: {kind: {type: string, minLength: 1}}, required: [kind]}\n")
				for step := 1; step <= count; step++ {
					fmt.Fprintf(&builder, "    D%d: {allOf: [{$ref: '#/components/schemas/D%d'}, {type: object, properties: {p%d: {type: string}, kind: {type: string, minLength: 1}}}]}\n",
						step, step-1, step)
				}
				return openapitest.ComponentSpecVer("3.1.0", builder.String())
			},
		},
		{
			name: "distinct patterns",
			build: func(count int) string {
				var builder strings.Builder
				builder.WriteString("    D0: {type: object, discriminator: {propertyName: kind}, properties: {kind: {type: string, pattern: '^(?:D[0-9]+|p0)$'}}, required: [kind]}\n")
				for step := 1; step <= count; step++ {
					fmt.Fprintf(&builder, "    D%d: {allOf: [{$ref: '#/components/schemas/D%d'}, {type: object, properties: {p%d: {type: string}, kind: {type: string, pattern: '^(?:D[0-9]+|p%d)$'}}}]}\n",
						step, step-1, step, step)
				}
				return openapitest.ComponentSpecVer("3.1.0", builder.String())
			},
		},
		{
			name: "distinct aliases",
			build: func(count int) string {
				var builder strings.Builder
				builder.WriteString("    A0: {type: string, pattern: '^(?:D[0-9]+|a0)$'}\n")
				builder.WriteString("    D0: {type: object, discriminator: {propertyName: kind}, properties: {kind: {$ref: '#/components/schemas/A0'}}, required: [kind]}\n")
				for step := 1; step <= count; step++ {
					fmt.Fprintf(&builder, "    A%d: {type: string, pattern: '^(?:D[0-9]+|a%d)$'}\n", step, step)
					fmt.Fprintf(&builder, "    D%d: {allOf: [{$ref: '#/components/schemas/D%d'}, {type: object, properties: {p%d: {type: string}, kind: {$ref: '#/components/schemas/A%d'}}}]}\n",
						step, step-1, step, step)
				}
				return openapitest.ComponentSpecVer("3.1.0", builder.String())
			},
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			sizes := [3]int{40, 80, 160}
			var bytes [3]int
			for i, count := range sizes {
				spec := scenario.build(count)
				best := 0
				for attempt := range 3 {
					lowerer, _ := LoweredFor(t, spec)
					LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas())
					var before, after runtime.MemStats
					runtime.ReadMemStats(&before)
					_, diags := lowerer.Types.Finish(t.Context())
					runtime.ReadMemStats(&after)
					openapitest.RequireNoErrorDiags(t, diags)
					allocated := int(after.TotalAlloc - before.TotalAlloc)
					if attempt == 0 || allocated < best {
						best = allocated
					}
				}
				bytes[i] = best
			}
			costtest.AssertMarginalGrowth(t, sizes, bytes, scenario.name+" settlement bytes")
		})
	}
}

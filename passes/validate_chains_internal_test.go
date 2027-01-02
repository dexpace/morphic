// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// defaultsDownAChain is a chain of n aliases over integer, the far one
// bounding it by a maximum of 5, and a model holding a property of each alias
// defaulting to 7, which every alias's bound refuses.
func defaultsDownAChain(count int) *ir.Document {
	integer := ir.PrimitiveTypeID(ir.PrimitiveInteger)
	types := ir.TypeRegistry{integer: &ir.Primitive{ID: integer, PrimitiveKind: ir.PrimitiveInteger}}
	model := &ir.Model{ID: "type/M"}
	base := integer
	for i := range count {
		id := ir.TypeID(fmt.Sprintf("type/I%d", i))
		alias := &ir.Scalar{ID: id, Base: &ir.TypeRef{Target: base}}
		if i == 0 {
			alias.Constraints = &ir.Constraints{Max: new(ir.DecimalLiteral("5"))}
		}
		types[id], base = alias, id
		model.Properties = append(model.Properties, ir.Property{
			ID: ir.PropertyID(fmt.Sprintf("property/M/p%d", i)), WireName: fmt.Sprintf("p%d", i),
			Type: ir.TypeRef{Target: id}, Default: &ir.Value{Kind: ir.ValueNumber, Number: "7"},
		})
	}
	types[model.ID] = model
	return &ir.Document{IRVersion: ir.IRVersion, Types: types}
}

// TestCheckValues_ReadsEachChainOnceAcrossManyDefaults pins the run's memo of a
// document's alias chains: a default on every alias of a chain of 1,000, 2,000
// and 4,000 aliases, each refused by the far alias's maximum, reads the chain's
// aliases in lookups growing linearly, each read once for the run however many
// defaults reach it.
func TestCheckValues_ReadsEachChainOnceAcrossManyDefaults(t *testing.T) {
	t.Parallel()
	sizes := [3]int{1000, 2000, 4000}
	var counts [3]int
	for i, n := range sizes {
		doc := defaultsDownAChain(n)
		reads := 0
		lookup := func(id ir.TypeID) (ir.TypeDef, bool) {
			reads++
			typeDef, held := doc.Types[id]
			return typeDef, held
		}
		chains := newAliasChainsOver(doc.Types, lookup)
		admission := newValueAdmission(lookup, chains.index, nil)

		diags, err := checkValues(t.Context(), doc, chains, admission, &wireShapeCache{chains: chains}, liveTypeIDs(doc))
		require.NoError(t, err)

		require.Len(t, diags, n, "%d aliases: every default lies outside the far alias's maximum", n)
		for _, diagnostic := range diags {
			require.Equal(t, "pass/invalid-default-value", diagnostic.Code)
		}
		counts[i] = reads
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "alias lookups")
}

// TestAliasChains_JudgeTheKeywordsTheirSetsAgreeOn pins what a position over a
// chain of two aliases is held to, three sets of bounds intersected as
// ir.ConstraintIntersection intersects them: the lengths they agree on,
// whatever their patterns, which no one value states. Its own maximum crossing
// the far alias's minimum admits no string, and a default too long for its own
// maximum lies outside its bounds; its own pattern refuses a default, worded by
// the type as the patterns disagree, and the chain's judge nothing.
func TestAliasChains_JudgeTheKeywordsTheirSetsAgreeOn(t *testing.T) {
	t.Parallel()
	text := ir.PrimitiveTypeID(ir.PrimitiveString)
	doc := &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{
		text:      &ir.Primitive{ID: text, PrimitiveKind: ir.PrimitiveString},
		"type/A1": &ir.Scalar{ID: "type/A1", Base: &ir.TypeRef{Target: text}, Constraints: &ir.Constraints{MinLength: new(int64(3)), Pattern: "^a"}},
		"type/A2": &ir.Scalar{ID: "type/A2", Base: &ir.TypeRef{Target: "type/A1"}, Constraints: &ir.Constraints{Pattern: "^c"}},
	}}
	chains := newAliasChains(doc)
	admission := newValueAdmission(doc.Types.Lookup, chains.index, nil)
	check := boundsCheck{types: doc.Types, chains: chains, counts: chains.counts}

	crossing := &ir.Constraints{MaxLength: new(int64(2)), Pattern: "^b"}
	assert.Equal(t, "bounds admit no string: none has at least 3 characters and at most 2",
		check.unsatisfiable(crossing, "type/A2", shapeNotChecked))
	site := valueSite{
		chains: chains, admission: admission, node: "property/p",
		ref: ir.TypeRef{Target: "type/A2"}, own: &ir.Constraints{MaxLength: new(int64(4)), Pattern: "^b"},
	}
	assert.Equal(t, "lies outside the bounds declared for it", site.validateValue(&ir.Value{Kind: ir.ValueString, String: "abcde"}))
	assert.Equal(t, "is no value type/A2 admits", site.validateValue(&ir.Value{Kind: ir.ValueString, String: "zzz"}),
		"the position's own pattern")
	assert.Empty(t, site.validateValue(&ir.Value{Kind: ir.ValueString, String: "bzz"}), "the chain's patterns, which disagree")
}

// TestAliasChains_LeaveAKeywordTheirSetsConflictOnOut pins both readings passes
// makes of a chain's bounds, each of the keywords its sets agree on: two
// maximums no one value states, the nearer alias's 5 and the farther one's,
// which no Decimal reads, neither intersect a position's minimum of 10 into
// bounds admitting no number nor word the finding on a number the type refuses.
func TestAliasChains_LeaveAKeywordTheirSetsConflictOnOut(t *testing.T) {
	t.Parallel()
	small := ir.PrimitiveTypeID(ir.PrimitiveUint8)
	doc := &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{
		small:       &ir.Primitive{ID: small, PrimitiveKind: ir.PrimitiveUint8},
		"type/near": &ir.Scalar{ID: "type/near", Base: &ir.TypeRef{Target: "type/far"}, Constraints: &ir.Constraints{Max: new(ir.DecimalLiteral("5"))}},
		"type/far":  &ir.Scalar{ID: "type/far", Base: &ir.TypeRef{Target: small}, Constraints: &ir.Constraints{Max: new(ir.DecimalLiteral("1p4"))}},
	}}
	chains := newAliasChains(doc)
	admission := newValueAdmission(doc.Types.Lookup, chains.index, nil)
	check := boundsCheck{types: doc.Types, chains: chains, counts: chains.counts}

	assert.Empty(t, check.unsatisfiable(&ir.Constraints{Min: new(ir.DecimalLiteral("10"))}, "type/near", shapeNotChecked))
	site := valueSite{chains: chains, admission: admission, node: "property/p", ref: ir.TypeRef{Target: "type/near"}}
	assert.Equal(t, "is no value type/near admits", site.validateValue(&ir.Value{Kind: ir.ValueNumber, Number: "300"}))
}

// TestNewValueAdmission_StartsWithMaxValueJudgments pins the default judgment
// budget wired by newValueAdmission to the exact documented cap (1 << 22).
func TestNewValueAdmission_StartsWithMaxValueJudgments(t *testing.T) {
	t.Parallel()
	types := ir.TypeRegistry{}
	admission := newValueAdmission(types.Lookup, ir.NewAliasChainIndex(types.Lookup), nil)
	assert.Equal(t, 1<<22, maxValueJudgments)
	assert.Equal(t, 1<<22, admission.judgments)
}

// TestMemberCountReader_SkipsPropertyCountBoundsWhenNoTypeWritesCounts holds
// the cold path of memberCountReader: when neither a Model nor a Scalar
// declares MinProperties or MaxProperties (typed-nil entries included),
// writesMemberCount stays false and memberCountReader.of returns model's own
// Constraints without querying PropertyCountBounds. Once a Scalar alias writes
// MinProperties, writesMemberCount is true and composition is queried.
func TestMemberCountReader_SkipsPropertyCountBoundsWhenNoTypeWritesCounts(t *testing.T) {
	t.Parallel()
	subOwn := &ir.Constraints{MinLength: new(int64(1))}
	sub := &ir.Model{ID: "type/Sub", Base: &ir.TypeRef{Target: "type/Base"}, Constraints: subOwn}
	coldTypes := ir.TypeRegistry{
		"type/Base":      &ir.Model{ID: "type/Base"},
		"type/Sub":       sub,
		"type/NilModel":  (*ir.Model)(nil),
		"type/NilScalar": (*ir.Scalar)(nil),
	}
	reads := 0
	counting := func(types ir.TypeRegistry) ir.TypeLookup {
		return func(id ir.TypeID) (ir.TypeDef, bool) {
			reads++
			typeDef, held := types[id]
			return typeDef, held
		}
	}
	cold := newAliasChainsOver(coldTypes, counting(coldTypes))
	require.False(t, cold.counts.writesMemberCount)
	reads = 0
	assert.Same(t, subOwn, cold.counts.of("type/Sub", sub))
	assert.Zero(t, reads, "cold path skips PropertyCountBounds lookups")

	aliasMin := new(int64(2))
	warmSub := &ir.Model{ID: "type/Sub", Base: &ir.TypeRef{Target: "type/BoundedAlias"}}
	warmTypes := ir.TypeRegistry{
		"type/Base":         &ir.Model{ID: "type/Base"},
		"type/BoundedAlias": &ir.Scalar{ID: "type/BoundedAlias", Base: &ir.TypeRef{Target: "type/Base"}, Constraints: &ir.Constraints{MinProperties: aliasMin}},
		"type/Sub":          warmSub,
		"type/NilMap":       (*ir.Map)(nil),
		"type/BoundedMap":   &ir.Map{ID: "type/BoundedMap", Constraints: &ir.Constraints{MinProperties: aliasMin}},
	}
	assert.False(t, hasMemberCountBounds((*ir.Map)(nil)))
	assert.True(t, hasMemberCountBounds(warmTypes["type/BoundedMap"]))
	warm := newAliasChainsOver(warmTypes, counting(warmTypes))
	require.True(t, warm.counts.writesMemberCount)
	reads = 0
	got := warm.counts.of("type/Sub", warmSub)
	require.NotNil(t, got)
	require.NotNil(t, got.MinProperties)
	assert.Equal(t, int64(2), *got.MinProperties)
	assert.Positive(t, reads, "warm path reads PropertyCountBounds")
}

// TestValueAdmission_CheckConstraintsReturnsUnknownAfterExhaustion pins the
// fast-return branch of constraintsAdmit once unjudged is already recorded.
func TestValueAdmission_CheckConstraintsReturnsUnknownAfterExhaustion(t *testing.T) {
	t.Parallel()
	types := ir.TypeRegistry{}
	admission := newValueAdmission(types.Lookup, ir.NewAliasChainIndex(types.Lookup), nil)
	admission.judgments = 0
	bounds := &ir.Constraints{MaxLength: new(int64(1))}
	val := ir.Value{Kind: ir.ValueString, String: "ab"}
	assert.Equal(t, ir.MatchUnknown, admission.constraintsAdmit(bounds, val, "type/e", ir.Provenance{}))
	require.NotNil(t, admission.unjudged)
	assert.Equal(t, ir.MatchUnknown, admission.constraintsAdmit(bounds, val, "type/e", ir.Provenance{}))
}

// TestHierarchyWalk_VisitChildrenSkipsUnlistedSubtype pins that
// hierarchyWalk.visitChildren ignores a direct subtype absent from live rather
// than indexing into live with BinarySearch's insertion point.
func TestHierarchyWalk_VisitChildrenSkipsUnlistedSubtype(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{
		IRVersion: ir.IRVersion,
		Types: ir.TypeRegistry{
			"type/base": &ir.Model{
				ID:            "type/base",
				Discriminator: &ir.Discriminator{PropertyName: "kind"},
			},
			"type/sub": &ir.Model{
				ID:   "type/sub",
				Base: &ir.TypeRef{Target: "type/base"},
			},
		},
	}
	live := []ir.TypeID{"type/base"}
	var walk hierarchyWalk
	walk.start(len(live))
	walk.holds[0] = true
	walk.down(irfacts.New(doc), live)
	assert.Empty(t, walk.order)
}

// TestValueAdmission_ReservesPatternBudgetLazily pins that newValueAdmission
// defers PatternCache.ReserveBudget until the first value or constraint admission,
// so constructing admission does no pattern sorting or scanning when no value
// check runs.
func TestValueAdmission_ReservesPatternBudgetLazily(t *testing.T) {
	t.Parallel()
	const patternCount = 24
	largeBody := strings.Repeat("a{900}", 15)
	declared := make([]string, 0, patternCount)
	for index := range patternCount {
		declared = append(declared, fmt.Sprintf("^(?:ok%02d|%s)$", index, largeBody))
	}
	types := ir.TypeRegistry{
		"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
	}

	admission := newValueAdmission(types.Lookup, ir.NewAliasChainIndex(types.Lookup), declared)
	require.Equal(t, ir.DefaultPatternCompileBudget, admission.patterns.BudgetLeft(),
		"newValueAdmission must not eagerly spend pattern compile budget")
	require.Len(t, admission.declaredPatterns, patternCount)

	// First admission triggers ReserveBudget once and releases declaredPatterns.
	got := admission.admits(ir.TypeRef{Target: "type/primitive/string"}, nil, ir.Value{Kind: ir.ValueString, String: "x"}, "property/p", ir.Provenance{})
	assert.Equal(t, ir.MatchValid, got)
	assert.Nil(t, admission.declaredPatterns)
	assert.Less(t, admission.patterns.BudgetLeft(), ir.DefaultPatternCompileBudget,
		"first admission must pre-admit declared patterns")
}

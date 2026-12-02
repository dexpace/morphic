// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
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
			alias.Constraints = &ir.Constraints{Max: new(ir.BigVal("5"))}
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
	var counts [3]int
	for i, n := range []int{1000, 2000, 4000} {
		doc := defaultsDownAChain(n)
		reads := 0
		chains := newAliasChainsOver(doc.Types, func(id ir.TypeID) (ir.TypeDef, bool) {
			reads++
			typeDef, held := doc.Types[id]
			return typeDef, held
		})

		diags := checkValues(doc, chains, liveTypeIDs(doc))

		require.Len(t, diags, n, "%d aliases: every default lies outside the far alias's maximum", n)
		for _, diagnostic := range diags {
			require.Equal(t, "pass/default-outside-type", diagnostic.Code)
		}
		counts[i] = reads
	}
	assert.LessOrEqual(t, float64(counts[2]-counts[1]), 2.5*float64(counts[1]-counts[0]),
		"lookups at 1,000, 2,000 and 4,000 aliases: %v", counts)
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

	crossing := &ir.Constraints{MaxLength: new(int64(2)), Pattern: "^b"}
	assert.Equal(t, "bounds admit no string: none has at least 3 characters and at most 2",
		chains.unsatisfiable(crossing, "type/A2", shapeNotChecked))
	site := valueSite{chains: chains, node: "property/p", ref: ir.TypeRef{Target: "type/A2"}, own: &ir.Constraints{MaxLength: new(int64(4)), Pattern: "^b"}}
	assert.Equal(t, "lies outside the bounds declared for it", site.fits(&ir.Value{Kind: ir.ValueString, String: "abcde"}))
	assert.Equal(t, "is no value type/A2 admits", site.fits(&ir.Value{Kind: ir.ValueString, String: "zzz"}),
		"the position's own pattern")
	assert.Empty(t, site.fits(&ir.Value{Kind: ir.ValueString, String: "bzz"}), "the chain's patterns, which disagree")
}

// TestAliasChains_LeaveAKeywordTheirSetsConflictOnOut pins both readings pass
// makes of a chain's bounds, each of the keywords its sets agree on: two
// maximums no one value states, the nearer alias's 5 and the farther one's,
// which no Decimal reads, neither intersect a position's minimum of 10 into
// bounds admitting no number nor word the finding on a number the type refuses.
func TestAliasChains_LeaveAKeywordTheirSetsConflictOnOut(t *testing.T) {
	t.Parallel()
	small := ir.PrimitiveTypeID(ir.PrimitiveUint8)
	doc := &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{
		small:       &ir.Primitive{ID: small, PrimitiveKind: ir.PrimitiveUint8},
		"type/near": &ir.Scalar{ID: "type/near", Base: &ir.TypeRef{Target: "type/far"}, Constraints: &ir.Constraints{Max: new(ir.BigVal("5"))}},
		"type/far":  &ir.Scalar{ID: "type/far", Base: &ir.TypeRef{Target: small}, Constraints: &ir.Constraints{Max: new(ir.BigVal("1p4"))}},
	}}
	chains := newAliasChains(doc)

	assert.Empty(t, chains.unsatisfiable(&ir.Constraints{Min: new(ir.BigVal("10"))}, "type/near", shapeNotChecked))
	site := valueSite{chains: chains, node: "property/p", ref: ir.TypeRef{Target: "type/near"}}
	assert.Equal(t, "is no value type/near admits", site.fits(&ir.Value{Kind: ir.ValueNumber, Number: "300"}))
}

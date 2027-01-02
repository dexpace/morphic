// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"go/constant"
	"go/types"
	"reflect"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
)

// allUnionBesideRest is every concrete unionBesideRest variant (with one
// representative per grouped shape). A variant or shape left out fails
// TestSealedOutcomes_HandWrittenListsAreComplete.
var allUnionBesideRest = []unionBesideRest{
	unionNoneLowered{},
	unionAlone{},
	unionLeavesNullAlone{},
	unionLeavesNoBranch{},
	unionConjoined{},
	unionSaysNothing{},
	unionMembersFilteredByRest{},
	unionLiftsNull{},
	unionKeptByRest{shape: keptRestDegraded},
	unionKeptByRest{shape: keptRestWithDeadBranch},
	unionKeptByRest{shape: keptRestAsValidation},
	unionComposedWithRest{shape: composedDistributed},
	unionComposedWithRest{shape: composedSplitByKind},
	unionComposedWithRest{shape: composedValidationOnly},
	unionComposedWithRest{shape: composedUnresolvedBranch},
	unionComposedWithRest{shape: composedHierarchyBase},
	unionComposedWithRest{shape: composedRoutedSubtype},
}

// besideRestOfNoFamily are the variants each of which its readers ask for by
// itself, in no family a predicate names.
var besideRestOfNoFamily = []unionBesideRest{
	unionNoneLowered{}, unionLeavesNoBranch{}, unionSaysNothing{}, unionMembersFilteredByRest{}, unionLiftsNull{},
}

// TestSealedOutcomes_HandWrittenListsAreComplete holds each sealed lowering
// outcome interface (GitHub #2426) to the concrete types carrying its unexported
// marker method and holds the grouped shape enums to every declared constant.
func TestSealedOutcomes_HandWrittenListsAreComplete(t *testing.T) {
	t.Parallel()
	pkg, err := decls.Load("github.com/dexpace/morphic/compilers/openapi/internal/schema")
	require.NoError(t, err)

	sums := []struct {
		marker string
		listed []string
	}{
		{
			marker: "unionBesideRest",
			listed: []string{
				"unionAlone", "unionComposedWithRest", "unionConjoined", "unionKeptByRest",
				"unionLeavesNoBranch", "unionLeavesNullAlone", "unionLiftsNull",
				"unionMembersFilteredByRest", "unionNoneLowered", "unionSaysNothing",
			},
		},
		{
			marker: "refinementDecision",
			listed: []string{
				"composedBottomDecision", "composedDecision", "refinedDecision",
				"refinedKeepingAllOfWholeDecision", "refinedNullIntersectionDecision",
			},
		},
		{
			marker: "conjunctionChoice",
			listed: []string{"chosenConjunctionUnion", "noLoweredUnion"},
		},
		{
			marker: "besideRefOutcome",
			listed: []string{
				"besideRefConjunctIsPrincipal", "besideRefKept", "besideRefNone",
				"besideRefRestates", "besideRefRestricts",
			},
		},
		{
			marker: "unionKeyOutcome",
			listed: []string{"unionKeyByRefinement", "unionKeyKept", "unionKeyRead"},
		},
		{
			marker: "branchOverlap",
			listed: []string{"branchDisjoint", "branchNullForPolicy", "branchSharesKind", "branchSharesOnlyNull"},
		},
	}
	for _, sum := range sums {
		declared := pkg.TypesDeclaring(sum.marker)
		slices.Sort(declared)
		slices.Sort(sum.listed)
		assert.Empty(t, cmp.Diff(declared, sum.listed), "%s implementations (-declared +listed)", sum.marker)
	}

	assertEnumValues := func(typeName string, listed []int64) {
		t.Helper()
		named, nameErr := pkg.Named(typeName)
		require.NoError(t, nameErr)
		var declared []int64
		for declaredConst := range pkg.Objects[*types.Const]() {
			if !types.Identical(declaredConst.Type(), named) {
				continue
			}
			value, exact := constant.Int64Val(declaredConst.Val())
			require.True(t, exact, declaredConst.Name())
			declared = append(declared, value)
		}
		slices.Sort(declared)
		slices.Sort(listed)
		assert.Empty(t, cmp.Diff(declared, listed), "%s constants (-declared +listed)", typeName)
	}
	assertEnumValues("unionKeptShape", []int64{int64(keptRestDegraded), int64(keptRestWithDeadBranch), int64(keptRestAsValidation)})
	assertEnumValues("unionComposedShape", []int64{
		int64(composedDistributed), int64(composedSplitByKind), int64(composedValidationOnly),
		int64(composedUnresolvedBranch), int64(composedHierarchyBase), int64(composedRoutedSubtype),
	})

	var unionTypes []string
	for _, outcome := range allUnionBesideRest {
		name := reflect.TypeOf(outcome).Name()
		if !slices.Contains(unionTypes, name) {
			unionTypes = append(unionTypes, name)
		}
	}
	declaredUnion := pkg.TypesDeclaring("unionBesideRest")
	slices.Sort(declaredUnion)
	slices.Sort(unionTypes)
	assert.Empty(t, cmp.Diff(declaredUnion, unionTypes), "allUnionBesideRest covers every unionBesideRest variant (-declared +listed)")
}

// TestUnionBesideRest_EachIsInOneFamily holds every variant to exactly one
// family the readers switch on: lowered alone, beside a rest it would be
// distributed across, kept by a rest that is no object, or asked for by
// itself. A variant added in none falls through every reader's switch
// unhandled, and one in two answers two lowerings.
func TestUnionBesideRest_EachIsInOneFamily(t *testing.T) {
	t.Parallel()
	for _, besideRest := range allUnionBesideRest {
		families := 0
		for _, in := range []bool{
			unionLoweredAloneOutcome(besideRest),
			unionBesideComposedRest(besideRest),
			unionKeptByNonObjectRest(besideRest),
			slices.Contains(besideRestOfNoFamily, besideRest),
		} {
			if in {
				families++
			}
		}
		assert.Equal(t, 1, families, "unionBesideRest %T (%+v)", besideRest, besideRest)
	}
	assert.True(t, unionWidened(unionLiftsNull{}))
	assert.True(t, unionWidened(unionLeavesNullAlone{widened: true}))
	assert.False(t, unionWidened(unionAlone{}))
	assert.Equal(t, ir.PrimitiveBool, refSetsPrimitive(kindBoolean))
	assert.Equal(t, ir.PrimitiveNumber, refSetsPrimitive(kindNumber))
}

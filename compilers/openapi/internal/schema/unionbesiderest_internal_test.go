// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"go/constant"
	"go/types"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
)

// allUnionBesideRest is every unionBesideRest. A value left out fails
// TestUnionBesideRest_HandWrittenListIsComplete.
var allUnionBesideRest = []unionBesideRest{
	unionNoneLowered, unionAlone, unionLeavesNullAlone, unionLeavesNoBranch, unionConjoined, unionSaysNothing,
	unionMembersFilteredByRest, unionLiftsNull, unionKeptByRest, unionKeptWithDeadBranch, unionKeptAsValidation, unionDistributed,
	unionSplitByKind, unionValidationOnly, unionUnresolvedBranch, unionHierarchyBase, unionRoutedSubtype,
}

// besideRestOfNoFamily are the values each of which its readers ask for by
// itself, in no family a predicate names.
var besideRestOfNoFamily = []unionBesideRest{
	unionNoneLowered, unionLeavesNoBranch, unionSaysNothing, unionMembersFilteredByRest, unionLiftsNull,
}

// TestUnionBesideRest_HandWrittenListIsComplete holds allUnionBesideRest to the
// constants the package declares of unionBesideRest, so the family test below
// sees every one.
func TestUnionBesideRest_HandWrittenListIsComplete(t *testing.T) {
	t.Parallel()
	pkg, err := decls.Load("github.com/dexpace/morphic/compilers/openapi/internal/schema")
	require.NoError(t, err)
	named, err := pkg.Named("unionBesideRest")
	require.NoError(t, err)
	var declared []int64
	for declaredConst := range pkg.Objects[*types.Const]() {
		if !types.Identical(declaredConst.Type(), named) {
			continue
		}
		value, exact := constant.Int64Val(declaredConst.Val())
		require.True(t, exact, declaredConst.Name())
		declared = append(declared, value)
	}
	listed := make([]int64, 0, len(allUnionBesideRest))
	for _, besideRest := range allUnionBesideRest {
		listed = append(listed, int64(besideRest))
	}
	slices.Sort(declared)
	slices.Sort(listed)
	assert.Empty(t, cmp.Diff(declared, listed), "allUnionBesideRest names every declared value once (-declared +listed)")
}

// TestUnionBesideRest_EachIsInOneFamily holds every value to exactly one
// family the readers switch on: lowered alone, beside a body it would be
// distributed across, kept by a body that is no object, or asked for by
// itself. A value added in none falls through every reader's switch
// unhandled, and one in two answers two lowerings.
func TestUnionBesideRest_EachIsInOneFamily(t *testing.T) {
	t.Parallel()
	for _, besideRest := range allUnionBesideRest {
		families := 0
		for _, in := range []bool{besideRest.loweredAlone(), besideRest.besideComposedRest(), besideRest.keptByRest(),
			slices.Contains(besideRestOfNoFamily, besideRest)} {
			if in {
				families++
			}
		}
		assert.Equal(t, 1, families, "unionBesideRest %d", besideRest)
	}
}

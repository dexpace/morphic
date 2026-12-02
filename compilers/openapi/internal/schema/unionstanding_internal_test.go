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

// allUnionStandings is every unionStanding. A standing left out fails
// TestUnionStanding_HandWrittenListIsComplete.
var allUnionStandings = []unionStanding{
	unionNoneElected, unionStandsAlone, unionLeavesNullAlone, unionLeavesNoBranch, unionConjoined, unionSaysNothing,
	unionMeetsBody, unionLiftsNull, unionKeptByBody, unionDeadBesideBody, unionKeptAsValidation, unionDistributed,
	unionSplitByKind, unionValidationOnly, unionUnresolvedBranch, unionHierarchyBase, unionRoutedSubtype,
}

// standingsOfNoFamily are the standings each of which its readers ask for by
// itself, in no family a predicate names.
var standingsOfNoFamily = []unionStanding{
	unionNoneElected, unionLeavesNoBranch, unionSaysNothing, unionMeetsBody, unionLiftsNull,
}

// TestUnionStanding_HandWrittenListIsComplete holds allUnionStandings to the
// constants the package declares of unionStanding, so the family test below
// sees every one.
func TestUnionStanding_HandWrittenListIsComplete(t *testing.T) {
	t.Parallel()
	pkg, err := decls.Load("github.com/dexpace/morphic/compilers/openapi/internal/schema")
	require.NoError(t, err)
	named, err := pkg.Named("unionStanding")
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
	listed := make([]int64, 0, len(allUnionStandings))
	for _, standing := range allUnionStandings {
		listed = append(listed, int64(standing))
	}
	slices.Sort(declared)
	slices.Sort(listed)
	assert.Empty(t, cmp.Diff(declared, listed), "allUnionStandings names every declared standing once (-declared +listed)")
}

// TestUnionStanding_EachStandsInOneFamily holds every standing to exactly one
// family the readers switch on: lowered alone, beside a body it would be
// distributed across, kept by a body that is no object, or asked for by
// itself. A standing added in none falls through every reader's switch
// unhandled, and one in two answers two lowerings.
func TestUnionStanding_EachStandsInOneFamily(t *testing.T) {
	t.Parallel()
	for _, standing := range allUnionStandings {
		families := 0
		for _, in := range []bool{standing.loweredAlone(), standing.besideComposedBody(), standing.keptByBody(),
			slices.Contains(standingsOfNoFamily, standing)} {
			if in {
				families++
			}
		}
		assert.Equal(t, 1, families, "standing %d", standing)
	}
}

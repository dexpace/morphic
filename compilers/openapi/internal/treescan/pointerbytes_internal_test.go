// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package treescan

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// TestPointerAmplification_RefusesPastTheAllowanceAndNotAtIt pins the bound's edge: a
// document spelling exactly its allowance passes, and one byte less of
// allowance refuses it as diag.PointerAmplification at the document, naming
// what it spells, the allowance and what it writes. Thirty mappings nest under
// 40-byte keys: the mapping at level i spells 41i, its key 41(i+1), and the
// scalar at the bottom 41*30.
func TestPointerAmplification_RefusesPastTheAllowanceAndNotAtIt(t *testing.T) {
	t.Parallel()
	idx := indexOf(t, []byte(nested(strings.Repeat("k", 40), 30)+"\n"))
	const pointers, written = 41*435 + 41*465 + 41*30, 30 + 30*41 + 2
	require.Equal(t, pointers, idx.PointerBytes())
	require.Equal(t, written, idx.Written())
	whole := ir.Provenance{Source: 3}
	_, refused := pointerAmplificationWithin(whole, idx, idx.PointerBytes())
	assert.False(t, refused, "a document at its allowance is admitted")

	diagnostic, refused := pointerAmplificationWithin(whole, idx, idx.PointerBytes()-1)
	require.True(t, refused)
	assert.Equal(t, diag.PointerAmplification, diagnostic.Code)
	assert.Equal(t, ir.SeverityError, diagnostic.Severity)
	assert.Equal(t, whole, diagnostic.Provenance, "a finding about the whole document")
	assert.Equal(t, fmt.Sprintf("the JSON pointers naming the document's nodes total %d bytes, "+
		"past the %d-byte allowance for the %d bytes it writes", pointers, pointers-1, written), diagnostic.Message)
}

// TestPointerAmplification_ReadsTheRatioAndItsFloor pins the allowance CheckPointerAmplification reads: a
// small document is granted the floor however deep it nests, the ratio binds
// past it, and an allowance past math.MaxInt holds there.
func TestPointerAmplification_ReadsTheRatioAndItsFloor(t *testing.T) {
	t.Parallel()
	assert.Equal(t, minPointerBytes, PointerAllowance(0))
	assert.Equal(t, minPointerBytes, PointerAllowance(minPointerBytes/maxPointerAmplification))
	assert.Equal(t, minPointerBytes+maxPointerAmplification, PointerAllowance(minPointerBytes/maxPointerAmplification+1))
	assert.Equal(t, math.MaxInt, PointerAllowance(math.MaxInt/maxPointerAmplification+1))

	deep := indexOf(t, []byte(nested("k", MaxNesting)+"\n"))
	require.Greater(t, deep.PointerBytes(), maxPointerAmplification*deep.Written(), "the ratio alone would refuse it")
	_, refused := CheckPointerAmplification(ir.Provenance{}, deep)
	assert.False(t, refused, "the floor admits a small document nested to the bound")
}

// TestPointerAmplification_LeavesARecursiveAnchorToItsOwnRefusal pins that a document
// holding a recursive anchor is not judged on its pointers, which the index
// counts one turn round the anchor, as CheckNestingDepth leaves it.
func TestPointerAmplification_LeavesARecursiveAnchorToItsOwnRefusal(t *testing.T) {
	t.Parallel()
	idx := indexOf(t, []byte("x: &a "+strings.Repeat("{k: ", 3)+"*a"+strings.Repeat("}", 3)+"\n"))
	require.NotEmpty(t, idx.AnchorCycles())
	_, refused := pointerAmplificationWithin(ir.Provenance{}, idx, 0)
	assert.False(t, refused)
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
)

// TestUnevaluated_OneOfExclusiveAndRequiredTagsMemoize pins ReadOncePerRun
// memoization for both oneOfExclusive and requiredTags so bypassing either
// cache fails immediately, and pins tagsApart symmetry across swapped equal-
// length tag lists.
func TestUnevaluated_OneOfExclusiveAndRequiredTagsMemoize(t *testing.T) {
	t.Parallel()
	var branches strings.Builder
	branches.WriteString("[")
	for i := range 128 {
		if i > 0 {
			branches.WriteString(", ")
		}
		fmt.Fprintf(&branches, "{type: object, required: [t], properties: {t: {const: v%03d}}}", i)
	}
	branches.WriteString("]")
	spec := openapitest.ComponentSpecVer("3.1.0", ""+
		"    SharedBranch: {type: object, required: [k], properties: {k: {const: a}}}\n"+
		"    OneOfA: {oneOf: [{$ref: '#/components/schemas/SharedBranch'}, {type: object, required: [k], properties: {k: {const: b}}}]}\n"+
		"    OneOfB: {oneOf: [{$ref: '#/components/schemas/SharedBranch'}, {type: object, required: [k], properties: {k: {const: c}}}]}\n"+
		"    Wide: {oneOf: "+branches.String()+"}\n")

	serviceContext := servicectxtest.Context(t, spec, servicectx.Policy{})
	wideSchema := heldAt(serviceContext.Context, "/components/schemas/Wide").Schema
	oneOfASchema := heldAt(serviceContext.Context, "/components/schemas/OneOfA").Schema
	oneOfBSchema := heldAt(serviceContext.Context, "/components/schemas/OneOfB").Schema
	sharedBranch := heldAt(serviceContext.Context, "/components/schemas/SharedBranch").Schema

	assert.True(t, oneOfExclusive(serviceContext.Context, wideSchema))
	wideMissed := false
	cachedWide := schemactx.Memoize(serviceContext.Context, oneOfExclusiveKey{wideSchema}, func() bool {
		wideMissed = true
		return false
	})
	assert.False(t, wideMissed, "oneOfExclusive must store its result in ReadOncePerRun")
	assert.True(t, cachedWide)

	assert.True(t, oneOfExclusive(serviceContext.Context, oneOfASchema))
	assert.True(t, oneOfExclusive(serviceContext.Context, oneOfBSchema))
	branchMissed := false
	cachedBranch := schemactx.Memoize(serviceContext.Context, requiredTagsKey{sharedBranch}, func() branchRequiredTags {
		branchMissed = true
		return branchRequiredTags{}
	})
	assert.False(t, branchMissed, "requiredTags must store its result in ReadOncePerRun")
	require.Len(t, cachedBranch.ordered, 1)

	firstTags := requiredTags(serviceContext.Context, sharedBranch)
	secondTags := requiredTags(serviceContext.Context, sharedBranch)
	require.Len(t, firstTags.ordered, 1)
	require.Len(t, secondTags.ordered, 1)
	assert.Same(t, &firstTags.ordered[0], &secondTags.ordered[0], "requiredTags must return the memoized slice")
	assert.Empty(t, requiredTags(serviceContext.Context, nil).ordered)

	// Pre-seeded cache values prove both helpers read from ReadOncePerRun rather
	// than recomputing on every call.
	seededExclusive := servicectxtest.Context(t, spec, servicectx.Policy{})
	seededWide := heldAt(seededExclusive.Context, "/components/schemas/Wide").Schema
	schemactx.Memoize(seededExclusive.Context, oneOfExclusiveKey{seededWide}, func() bool { return false })
	assert.False(t, oneOfExclusive(seededExclusive.Context, seededWide), "oneOfExclusive must return memoized verdict")

	seededTags := servicectxtest.Context(t, spec, servicectx.Policy{})
	seededOneOfA := heldAt(seededTags.Context, "/components/schemas/OneOfA").Schema
	seededBranch := heldAt(seededTags.Context, "/components/schemas/SharedBranch").Schema
	schemactx.Memoize(seededTags.Context, requiredTagsKey{seededBranch}, func() branchRequiredTags { return branchRequiredTags{} })
	assert.False(t, oneOfExclusive(seededTags.Context, seededOneOfA), "requiredTags must return memoized tag set")
}

// TestUnevaluated_TagsApartIsSymmetric pins that tagsApart spends identical
// budget and returns the same verdict regardless of argument order for equal-
// length differing-name and unequal-length tag sets.
func TestUnevaluated_TagsApartIsSymmetric(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", ""+
		"    Left: {type: object, required: [a, shared], properties: {a: {const: x}, shared: {enum: [m1, m2, m3]}}}\n"+
		"    Right: {type: object, required: [b, shared], properties: {b: {const: y}, shared: {enum: [m4, m5, m6]}}}\n")
	serviceContext := servicectxtest.Context(t, spec, servicectx.Policy{})
	left := requiredTags(serviceContext.Context, heldAt(serviceContext.Context, "/components/schemas/Left").Schema)
	right := requiredTags(serviceContext.Context, heldAt(serviceContext.Context, "/components/schemas/Right").Schema)

	forwardSteps := budget.New(budget.AtMost(maxOneOfExclusiveSteps))
	reverseSteps := budget.New(budget.AtMost(maxOneOfExclusiveSteps))
	assert.True(t, tagsApart(left, right, &forwardSteps))
	assert.True(t, tagsApart(right, left, &reverseSteps))
	assert.Equal(t, forwardSteps.Spent(), reverseSteps.Spent(), "equal-length tie-break must be symmetric")
	assert.Equal(t, 4, forwardSteps.Spent())
}

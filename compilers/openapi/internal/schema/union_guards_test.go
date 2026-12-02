// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestValueSetsIntersect_ARefPrincipalLowersNoIntersection holds the choice to
// the $ref it chooses where value sets beside it share members, none lying
// within the other: the position is a use of the $ref, keeping each set, and no
// Enum of what the sets share, which the intersection of inline sets alone
// lowers to (valueSetsIntersect).
func TestValueSetsIntersect_ARefPrincipalLowersNoIntersection(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Str: {type: string}
    S: {allOf: [{$ref: '#/components/schemas/Str'}, {enum: [a, b]}, {enum: [b, c]}]}
`))
	scalar, ok := typeByName(doc, "S").(*ir.Scalar)
	require.True(t, ok, "a use of the $ref: got %T", typeByName(doc, "S"))
	require.NotNil(t, scalar.Base)
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Str"), scalar.Base.Target)
	assert.Equal(t, []string{"openapi:allOf/1", "openapi:allOf/2"}, slices.Sorted(maps.Keys(scalar.Unmodeled)), "each set is kept")
}

// TestUnionCollapses_AUnionLeavingNullAloneCollapsesNot holds a union of one
// branch beside a null one, on an allOf entry, whose branches share nothing
// with the rest but null, none dead, to the null alone it leaves: the
// position is the Enum of null, and a type the rest writes is read by it,
// where read as a collapse to the one non-null branch the type was kept too
// (unionCollapses).
func TestUnionCollapses_AUnionLeavingNullAloneCollapsesNot(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    S: {allOf: [{type: [string, 'null'], pattern: '^a'}, {anyOf: [{type: [integer, 'null']}, {type: 'null'}]}]}\n"))
	enum, ok := typeByName(doc, "S").(*ir.Enum)
	require.True(t, ok, "null alone: got %T", typeByName(doc, "S"))
	assert.Equal(t, []string{"openapi:anyOf", "openapi:pattern"}, slices.Sorted(maps.Keys(enum.Unmodeled)))
}

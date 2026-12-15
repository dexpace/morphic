// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestCheckUnreferencedAnonymousTypes_DeepCleanTreeCostsNoAllocation holds
// checkUnreferencedAnonymousTypes to allocating nothing during visits even on a
// deeply nested value tree whose rendered path exceeds 512 bytes. It is not run
// in parallel: AllocsPerRun measures the process.
func TestCheckUnreferencedAnonymousTypes_DeepCleanTreeCostsNoAllocation(t *testing.T) {
	const (
		rootID ir.TypeID = "type/a/Root"
		deepID ir.TypeID = "type/anonymous/deep"
		leafID ir.TypeID = "type/anonymous/leaf"
	)
	node := &ir.ConstructorValue{Scalar: leafID}
	for range 60 {
		node = &ir.ConstructorValue{
			Scalar: rootID,
			Args:   []ir.Value{{Kind: ir.ValueConstructor, Constructor: node}},
		}
	}
	doc := &ir.Document{
		Types: ir.TypeRegistry{
			rootID: &ir.Model{
				ID: rootID,
				Properties: []ir.Property{{
					ID:   "property/a/Root/deep",
					Type: ir.TypeRef{Target: deepID},
				}},
			},
			deepID: &ir.Model{
				ID:        deepID,
				Anonymous: true,
				Properties: []ir.Property{{
					ID:      "property/anonymous/deep/value",
					Default: &ir.Value{Kind: ir.ValueConstructor, Constructor: node},
				}},
			},
			leafID: &ir.Model{
				ID:        leafID,
				Anonymous: true,
			},
		},
	}
	check := checkUnreferencedAnonymousTypes(doc)
	assert.Empty(t, irtest.AllocatingVisits(doc, check.visitor()))
	assert.Empty(t, check.report(declarations{}), "leaf is reached through deep constructor chain")
}

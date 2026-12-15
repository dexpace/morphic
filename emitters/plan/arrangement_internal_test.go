// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/ir"
)

// unionChain returns a registry of the unions unionLink(0) to
// unionLink(length-1), each of a string and the next, the last of the string
// alone.
func unionChain(length int) ir.TypeRegistry {
	types := ir.TypeRegistry{"type/string": &ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString}}
	for index := range length {
		union := &ir.Union{ID: unionLink(index), Variants: []ir.Variant{{Type: ir.TypeRef{Target: "type/string"}}}}
		if index < length-1 {
			union.Variants = append(union.Variants, ir.Variant{Type: ir.TypeRef{Target: unionLink(index + 1)}})
		}
		types[union.ID] = union
	}
	return types
}

// unionLink returns the ID of the union at index of a unionChain.
func unionLink(index int) ir.TypeID { return ir.TypeID(fmt.Sprintf("type/link/%d", index)) }

// readerOf returns the arrangement reader of types, planned under the zero
// policy.
func readerOf(t *testing.T, types ir.TypeRegistry) *arrangementReader {
	t.Helper()
	plans, diagnostics := typePlans(types, Policy{})
	require.Empty(t, diagnostics)
	return newArrangementReader(types, plans)
}

// TestArrangementReader_ReadsEachTypeOnce asks for one union parameter twice
// and holds the second ask to reading nothing: each variant's leaf and each
// end's shapes, the union's among them, are remembered. Two lists of one union
// of leaves read it once: the second reads only itself.
func TestArrangementReader_ReadsEachTypeOnce(t *testing.T) {
	t.Parallel()
	types := ir.TypeRegistry{
		"type/string": &ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
		"type/model": &ir.Model{ID: "type/model", Properties: []ir.Property{
			{ID: "type/model/a", Type: ir.TypeRef{Target: "type/string"}},
		}},
		"type/either": &ir.Union{ID: "type/either", Variants: []ir.Variant{
			{Type: ir.TypeRef{Target: "type/string"}}, {Type: ir.TypeRef{Target: "type/model"}},
		}},
		"type/leaves": &ir.Union{ID: "type/leaves", Variants: []ir.Variant{
			{Type: ir.TypeRef{Target: "type/string"}}, {Type: ir.TypeRef{Target: "type/leaves"}},
		}},
		"type/list-a": &ir.List{ID: "type/list-a", ElementType: ir.TypeRef{Target: "type/leaves"}},
		"type/list-b": &ir.List{ID: "type/list-b", ElementType: ir.TypeRef{Target: "type/leaves"}},
	}
	reader := readerOf(t, types)
	binding := &ir.HTTPParamBinding{Location: ir.HTTPLocationQuery, Style: "form"}

	require.False(t, reader.text(binding, "type/either"))
	first := reader.reads
	require.Positive(t, first)
	require.False(t, reader.text(binding, "type/either"))

	assert.Equal(t, first, reader.reads, "the second ask reads nothing")

	require.False(t, reader.text(binding, "type/list-a"))
	afterFirstList := reader.reads
	require.False(t, reader.text(binding, "type/list-b"))
	assert.Equal(t, afterFirstList+1, reader.reads, "the second list reads itself alone")
}

// TestArrangementReader_BoundsAWalkThroughUnions holds one walk through union
// variants to maxArrangementReads distinct types, the first counted: a chain
// reading exactly that many is a leaf, and one reading one more is none.
func TestArrangementReader_BoundsAWalkThroughUnions(t *testing.T) {
	t.Parallel()
	// A chain of length unions reads them and the string.
	atBound := readerOf(t, unionChain(maxArrangementReads-1))
	pastBound := readerOf(t, unionChain(maxArrangementReads))

	assert.True(t, atBound.leaf(unionLink(0)), "a walk reading the bound's number of types")
	assert.Equal(t, maxArrangementReads, atBound.reads)
	assert.False(t, pastBound.leaf(unionLink(0)), "a walk reading one type past the bound")
	assert.True(t, pastBound.leaf(unionLink(1)), "the same types from one link on")
}

// arrangementReadsAt returns the types the walk of size operations reads,
// operation i binding a parameter of link i of a chain one longer.
func arrangementReadsAt(t *testing.T, size int) int {
	t.Helper()
	types := unionChain(size + 1)
	operations := make([]ir.Operation, 0, size)
	for index := range size {
		id := ir.ParameterID(fmt.Sprintf("param/%d", index))
		operations = append(operations, ir.Operation{
			ID:     ir.OperationID(fmt.Sprintf("operation/%d", index)),
			Params: []ir.Parameter{{ID: id, Type: ir.TypeRef{Target: unionLink(index)}}},
			Bindings: ir.OperationBindings{HTTP: []ir.HTTPBinding{{Method: "GET", URITemplate: "/x", ParamBindings: []ir.HTTPParamBinding{
				{Param: id, Location: ir.HTTPLocationQuery, WireName: "p", Style: "form"},
			}}}},
		})
	}
	doc := &ir.Document{Types: types, Services: []ir.Service{{Groups: []ir.OperationGroup{{ID: "group/one", Operations: operations}}}}}
	walk := operationWalk{arrangements: readerOf(t, types)}
	require.False(t, ir.ForEachOperationAt(doc, walk.plan), "the walk reads the whole document")
	return walk.arrangements.reads
}

// TestOperationWalk_ArrangementCostGrowsWithTheOperations counts the types
// the arrangement reads for n, 2n and 4n operations, each binding a parameter
// of its own link of one chain of unions, and holds their growth to the
// operations': the bound caps each walk, where reading each link to the
// chain's end would take the square of n.
func TestOperationWalk_ArrangementCostGrowsWithTheOperations(t *testing.T) {
	t.Parallel()
	const n = 1000
	require.Greater(t, n, 2*maxArrangementReads, "the chain outgrows the bound")
	sizes := [3]int{n, 2 * n, 4 * n}
	counts := [3]int{arrangementReadsAt(t, sizes[0]), arrangementReadsAt(t, sizes[1]), arrangementReadsAt(t, sizes[2])}

	costtest.AssertMarginalGrowth(t, sizes, counts, "types read")
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
)

// TestReachWalk_GenerationWrapClearsStaleSlots pins that wrapping the walk
// generation counter clears stale entries before reusing generation 1, so a
// resource marked in an earlier cycle is not mistaken for reached after wrap.
func TestReachWalk_GenerationWrapClearsStaleSlots(t *testing.T) {
	t.Parallel()
	first := DocumentPointer{Pointer: "/first"}
	second := DocumentPointer{Pointer: "/second"}
	graph := reach{
		out:   [][]uint32{{1}, nil},
		index: map[DocumentPointer]uint32{first: 0, second: 1},
		work:  &work{ctx: t.Context(), steps: budget.New(budget.Unbounded())},
		known: true,
	}
	walk := newReachWalk(graph)
	walk.generation = math.MaxUint32
	walk.held[1] = reacherSlot{generation: 1, first: 0, count: 1}

	walk.walk(graph, []DocumentPointer{second})

	assert.Equal(t, uint32(1), walk.generation)
	assert.False(t, walk.reached(graph, second), "stale generation 1 slot is cleared on wrap")

	walk.walk(graph, []DocumentPointer{first, second})
	assert.True(t, walk.reached(graph, second), "first reaches second after wrap")
}

// TestReachWalk_UnindexedOriginsAndResourcesAreSafe pins that origins and
// queried resources absent from the edge index, including the zero pointer,
// are ignored during the walk and reported as not reached.
func TestReachWalk_UnindexedOriginsAndResourcesAreSafe(t *testing.T) {
	t.Parallel()
	first := DocumentPointer{Pointer: "/first"}
	second := DocumentPointer{Pointer: "/second"}
	isolated := DocumentPointer{Pointer: "/isolated"}
	graph := reach{
		out:   [][]uint32{{1}, nil},
		index: map[DocumentPointer]uint32{first: 0, second: 1},
		work:  &work{ctx: t.Context(), steps: budget.New(budget.Unbounded())},
		known: true,
	}
	reached := graph.reachers([]DocumentPointer{{}, isolated, first, second})

	assert.False(t, reached(DocumentPointer{}))
	assert.False(t, reached(isolated))
	assert.False(t, reached(first))
	assert.True(t, reached(second))
}

// TestReachOf_SortsAndDeduplicatesOutOfOrderEdges pins that reachOf sorts each
// resource's outgoing adjacency slice in comparePositions order and collapses
// non-adjacent duplicate edges.
func TestReachOf_SortsAndDeduplicatesOutOfOrderEdges(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.1.0
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    A: {$id: 'https://example.test/a', type: string}
    M: {$id: 'https://example.test/m', type: string}
    Z: {$id: 'https://example.test/z', type: string}
`
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(spec), &root))

	workValue := &work{ctx: t.Context(), steps: budget.New(budget.Unbounded())}
	docsValue := newDocs(&root, Config{Self: "spec.yaml"}, workValue)
	resourcesValue := resources{docs: docsValue}
	ids := newIdentifiers(resourcesValue.document(Source))
	basesValue := newBases(resourcesValue, ids)

	pointerA := DocumentPointer{Doc: Source, Pointer: "/components/schemas/A"}
	pointerM := DocumentPointer{Doc: Source, Pointer: "/components/schemas/M"}
	pointerZ := DocumentPointer{Doc: Source, Pointer: "/components/schemas/Z"}
	sourceRoot := DocumentPointer{Doc: Source}

	binderValue := &binder{docs: docsValue, work: workValue, ids: ids}
	table := &ReferenceTargetTable{
		bases: basesValue,
		entryList: []ReferenceSite{
			{Site: sourceRoot, Hop: Hop{Status: Resolved, Target: pointerZ}},
			{Site: sourceRoot, Hop: Hop{Status: Resolved, Target: pointerA}},
			{Site: sourceRoot, Hop: Hop{Status: Resolved, Target: pointerZ}},
			{Site: sourceRoot, Hop: Hop{Status: Resolved, Target: pointerM}},
		},
	}

	graph := reachOf(binderValue, table)
	require.True(t, graph.known)
	byID := make([]DocumentPointer, len(graph.index))
	for pointer, id := range graph.index {
		byID[id] = pointer
	}
	rootID, ok := graph.index[sourceRoot]
	require.True(t, ok)
	got := make([]DocumentPointer, 0, len(graph.out[rootID]))
	for _, targetID := range graph.out[rootID] {
		got = append(got, byID[targetID])
	}
	assert.Equal(t, []DocumentPointer{pointerA, pointerM, pointerZ}, got)
}

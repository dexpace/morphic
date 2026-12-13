// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"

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

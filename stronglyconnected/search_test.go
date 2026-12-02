// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package stronglyconnected_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/stronglyconnected"
)

// recordingVisitor reads a graph of named vertices whose edges may lead to a
// name it holds no edges for, which the search does not walk, and records
// every call a search makes.
type recordingVisitor struct {
	edges  map[string][]string
	asked  []string
	left   []string
	closed [][]string
}

// Edge returns from's edge at index, followed where it leads to a vertex the
// visitor holds.
func (visitor *recordingVisitor) Edge(from string, index int) (to string, follow, more bool) {
	visitor.asked = append(visitor.asked, fmt.Sprintf("%s/%d", from, index))
	if index == len(visitor.edges[from]) {
		return "", false, false
	}
	to = visitor.edges[from][index]
	_, follow = visitor.edges[to]
	return to, follow, true
}

// LeaveVertex records vertex as left.
func (visitor *recordingVisitor) LeaveVertex(vertex string) {
	visitor.left = append(visitor.left, vertex)
}

// CloseComponent records a copy of members.
func (visitor *recordingVisitor) CloseComponent(members []string) {
	visitor.closed = append(visitor.closed, slices.Clone(members))
}

// TestSearch_ReadsEachEdgeOnceInOrder pins what a search asks of its visitor:
// each index of each vertex it meets once, in order, up to the first past the
// last edge, none of a vertex an edge leads to that the visitor says is not
// followed, and none of a vertex met already.
func TestSearch_ReadsEachEdgeOnceInOrder(t *testing.T) {
	t.Parallel()
	visitor := &recordingVisitor{edges: map[string][]string{
		"a": {"b", "outside", "c"},
		"b": {"a"},
		"c": {"b"},
	}}

	stronglyconnected.NewSearch[string](visitor).From("a")

	assert.Equal(t, []string{"a/0", "b/0", "b/1", "a/1", "a/2", "c/0", "c/1", "a/3"}, visitor.asked)
}

// TestSearch_TellsEachVertexLeftAndEachComponentClosed pins the order of what a
// search tells: each vertex as it leaves it, in post-order, which a component's
// members are not in, and each component once its first vertex met is left,
// after every component its edges reach, its members in the order met.
func TestSearch_TellsEachVertexLeftAndEachComponentClosed(t *testing.T) {
	t.Parallel()
	visitor := &recordingVisitor{edges: map[string][]string{
		"a": {"b"},
		"b": {"c", "d"},
		"c": {"a"},
		"d": {"d"},
	}}

	stronglyconnected.NewSearch[string](visitor).From("a")

	assert.Equal(t, []string{"c", "d", "b", "a"}, visitor.left)
	assert.Equal(t, [][]string{{"d"}, {"a", "b", "c"}}, visitor.closed)
}

// TestSearch_WalksFromEachRootOnce pins a search's memory across walks: a root
// met by an earlier walk is skipped, and a later walk meets only what no
// earlier one did, an edge to a vertex an earlier walk closed leading nowhere
// new.
func TestSearch_WalksFromEachRootOnce(t *testing.T) {
	t.Parallel()
	visitor := &recordingVisitor{edges: map[string][]string{
		"a": {"b"},
		"b": {},
		"c": {"a", "c"},
	}}
	search := stronglyconnected.NewSearch[string](visitor)

	search.From("a")
	search.From("b")
	search.From("c")

	assert.Equal(t, [][]string{{"b"}, {"a"}, {"c"}}, visitor.closed)
	assert.Equal(t, []string{"a/0", "b/0", "a/1", "c/0", "c/1", "c/2"}, visitor.asked)
}

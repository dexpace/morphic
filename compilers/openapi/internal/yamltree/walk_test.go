// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package yamltree_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/compilers/openapi/internal/ynode"
)

// trace records a walk: each visit as the node's value at its depth, and each
// leave marked with a slash.
type trace []string

func (tr *trace) visit(step yamltree.Step) func(node *yaml.Node, depth int) yamltree.Step {
	return func(node *yaml.Node, depth int) yamltree.Step {
		*tr = append(*tr, strings.Repeat(".", depth)+label(node))
		return step
	}
}

func (tr *trace) leave(node *yaml.Node, depth int) {
	*tr = append(*tr, strings.Repeat(".", depth)+"/"+label(node))
}

// label names a node for a trace: a scalar by its value, anything else by its
// kind.
func label(node *yaml.Node) string {
	switch node.Kind {
	case yaml.ScalarNode:
		return node.Value
	case yaml.MappingNode:
		return "map"
	case yaml.SequenceNode:
		return "seq"
	default:
		return "alias"
	}
}

// TestWalk_VisitsInDocumentOrderAndLeavesAfterChildren pins the order: each
// node before its children, which come in Content order, and each node's leave
// once its children are done, a node holding none left at once.
func TestWalk_VisitsInDocumentOrderAndLeavesAfterChildren(t *testing.T) {
	t.Parallel()
	root := ynode.Map(ynode.Scalar("k"), ynode.Seq(ynode.Scalar("a"), ynode.Scalar("b")))
	var tr trace

	out := yamltree.Walk{Nodes: 10, Visit: tr.visit(yamltree.Descend), Leave: tr.leave}.Run(t.Context(), root)

	assert.Equal(t, trace{"map", ".k", "./k", ".seq", "..a", "../a", "..b", "../b", "./seq", "/map"}, tr)
	assert.Equal(t, yamltree.Outcome{Visited: 5}, out)
}

// TestWalk_PruneAndStop pins the two answers that cut a walk short on purpose:
// a pruned node's children go unvisited and it is never left, and a stop ends
// the walk there, reported as Stopped rather than Cut.
func TestWalk_PruneAndStop(t *testing.T) {
	t.Parallel()
	root := ynode.Seq(ynode.Seq(ynode.Scalar("hidden")), ynode.Scalar("after"))

	var pruned trace
	out := yamltree.Walk{Nodes: 10, Leave: pruned.leave, Visit: func(node *yaml.Node, depth int) yamltree.Step {
		pruned.visit(yamltree.Descend)(node, depth)
		if depth == 1 && node.Kind == yaml.SequenceNode {
			return yamltree.Prune
		}
		return yamltree.Descend
	}}.Run(t.Context(), root)
	assert.Equal(t, trace{"seq", ".seq", ".after", "./after", "/seq"}, pruned)
	assert.Equal(t, yamltree.Outcome{Visited: 3}, out)

	var stopped trace
	out = yamltree.Walk{Nodes: 10, Visit: stopped.visit(yamltree.Stop)}.Run(t.Context(), root)
	assert.Equal(t, trace{"seq"}, stopped)
	assert.Equal(t, yamltree.Outcome{Visited: 1, Stopped: true}, out)
}

// TestWalk_BoundsAreReported pins the two bounds: a tree of exactly
// Nodes nodes is walked whole, one node more is Cut there, and a bound below
// one visits none; a node past Depth is not visited, its siblings are, and the
// walk says it was Cut.
func TestWalk_BoundsAreReported(t *testing.T) {
	t.Parallel()
	root := ynode.Seq(ynode.Seq(ynode.Scalar("deep")), ynode.Scalar("shallow"))

	assert.Equal(t, yamltree.Outcome{Visited: 4}, yamltree.Walk{Nodes: 4}.Run(t.Context(), root))
	assert.Equal(t, yamltree.Outcome{Visited: 3, Cut: true}, yamltree.Walk{Nodes: 3}.Run(t.Context(), root))
	assert.Equal(t, yamltree.Outcome{Cut: true}, yamltree.Walk{Nodes: 0}.Run(t.Context(), root))

	var tr trace
	out := yamltree.Walk{Nodes: 10, Depth: 1, Visit: tr.visit(yamltree.Descend)}.Run(t.Context(), root)
	assert.Equal(t, trace{"seq", ".seq", ".shallow"}, tr)
	assert.Equal(t, yamltree.Outcome{Visited: 3, Cut: true}, out)
}

// TestWalk_AnAliasIsALeafOrItsTarget pins the alias rule: as a leaf, an alias
// is visited as itself and what it names only where that is written; naming
// for its target, the target is visited in its place each time, and an alias
// naming nothing is visited as itself.
func TestWalk_AnAliasIsALeafOrItsTarget(t *testing.T) {
	t.Parallel()
	target := ynode.Seq(ynode.Scalar("x"))
	root := ynode.Seq(target, ynode.Alias(target), ynode.Alias(nil))

	var leaf trace
	yamltree.Walk{Nodes: 10, Visit: leaf.visit(yamltree.Descend)}.Run(t.Context(), root)
	assert.Equal(t, trace{"seq", ".seq", "..x", ".alias", ".alias"}, leaf)

	var copies trace
	yamltree.Walk{Nodes: 10, Aliases: yamltree.AliasTarget, Visit: copies.visit(yamltree.Descend)}.Run(t.Context(), root)
	assert.Equal(t, trace{"seq", ".seq", "..x", ".seq", "..x", ".alias"}, copies)
}

// TestWalk_SkipsWhatNoParseProduces pins the walk on trees built by hand: a
// nil root and a nil child are not visited, and an unset Visit descends
// everywhere, which counts the nodes.
func TestWalk_SkipsWhatNoParseProduces(t *testing.T) {
	t.Parallel()
	assert.Equal(t, yamltree.Outcome{}, yamltree.Walk{Nodes: 10}.Run(t.Context(), nil))
	assert.Equal(t, yamltree.Outcome{Visited: 2}, yamltree.Walk{Nodes: 10}.Run(t.Context(), ynode.Map(ynode.Scalar("a"), nil)))
}

// TestWalk_DeepAndWideTreesAreIterative holds the walk to the inputs a reader
// of untrusted text meets: thousands of levels, which a recursive walk would
// meet one stack frame at a time, and a mapping wide enough that a walk
// re-reading it per node would show. Both are walked whole, at their depth.
func TestWalk_DeepAndWideTreesAreIterative(t *testing.T) {
	t.Parallel()
	const levels = 100_000
	deep := ynode.Scalar("leaf")
	for range levels {
		deep = ynode.Seq(deep)
	}
	deepest := 0
	out := yamltree.Walk{Nodes: levels + 1, Visit: func(_ *yaml.Node, depth int) yamltree.Step {
		deepest = max(deepest, depth)
		return yamltree.Descend
	}}.Run(t.Context(), deep)
	require.Equal(t, yamltree.Outcome{Visited: levels + 1}, out)
	assert.Equal(t, levels, deepest)

	wide := ynode.Map()
	for range levels {
		wide.Content = append(wide.Content, ynode.Scalar("k"), ynode.Scalar("v"))
	}
	assert.Equal(t, yamltree.Outcome{Visited: 2*levels + 1}, yamltree.Walk{Nodes: 2*levels + 1}.Run(t.Context(), wide))
}

// TestWalk_StopsOnceItsContextIsDone pins a walk's context: asked before the
// first node and then once every AskEvery nodes, so a cancel ends a walk
// within that many, which reports itself Cut, as running out of its bound
// does. A walk handed a done context visits nothing.
func TestWalk_StopsOnceItsContextIsDone(t *testing.T) {
	t.Parallel()
	items := make([]*yaml.Node, 4*yamltree.AskEvery)
	for i := range items {
		items[i] = ynode.Scalar("x")
	}
	root := ynode.Seq(items...)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	assert.Equal(t, yamltree.Outcome{Cut: true}, yamltree.Walk{Nodes: len(items) + 1}.Run(cancelled, root))

	ctx, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	out := yamltree.Walk{Nodes: len(items) + 1, Visit: func(node *yaml.Node, _ int) yamltree.Step {
		if node.Kind == yaml.ScalarNode {
			stop()
		}
		return yamltree.Descend
	}}.Run(ctx, root)
	assert.Equal(t, yamltree.Outcome{Visited: yamltree.AskEvery, Cut: true}, out,
		"cancelled at the second node, the walk stopped at the next ask")
}

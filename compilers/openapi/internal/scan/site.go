// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package scan

import (
	"context"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
)

// Least returns the node of nodes whose JSON pointer in root's tree, as
// Pointers gives it, is least, token by token (lessTokens): the site a refusal with several
// candidates names, which no reordering of the source's declarations moves
// (GitHub #912). A node with none, under a `<<` merge key or a non-scalar key,
// ranks after every node with one. Of nodes sharing a pointer, as a repeated
// key's values can, or having none, the first given wins; nil for no nodes.
//
// Indexing the tree once, under ctx, and climbing from each node, it costs the
// tree's size however deep the nodes sit.
func Least(ctx context.Context, root *yaml.Node, nodes []*yaml.Node) *yaml.Node {
	if len(nodes) <= 1 {
		if len(nodes) == 0 {
			return nil
		}
		return nodes[0]
	}
	steps := placesIn(ctx, root)
	top := nodeview.DocumentRoot(root)
	want := map[*yaml.Node]int{} // each held node, and where nodes first gives it
	for i, node := range nodes {
		_, seen := want[node]
		if edge, held := steps[node]; held && !seen && (edge.holder != nil || node == top) {
			want[node] = i
		}
	}

	under := pathsTo(steps, nodes, want)
	// The nodes sharing the least pointer so far, a level further down each
	// turn; a repeated key gives one level more than one. Every path under
	// leads to a wanted node, so only a set holding none runs out of levels.
	for level := []*yaml.Node{top}; len(level) > 0; level = leastSteps(steps, level, under, want) {
		if at, found := firstWanted(level, want); found {
			return at
		}
	}
	return nodes[0]
}

// firstWanted returns, of level's nodes, which share one pointer that is then
// less than every pointer below them, the wanted one given first.
func firstWanted(level []*yaml.Node, want map[*yaml.Node]int) (*yaml.Node, bool) {
	var first *yaml.Node
	for _, node := range level {
		if index, wanted := want[node]; wanted && (first == nil || index < want[first]) {
			first = node
		}
	}
	return first, first != nil
}

// pathsTo maps each node on the path from the top of the tree to a wanted
// node to the nodes one step below it on such paths, each once, in the order
// nodes reaches them. Each climb stops at a node an earlier one marked, so the
// climbs together read each node once.
func pathsTo(steps map[*yaml.Node]step, nodes []*yaml.Node, want map[*yaml.Node]int) map[*yaml.Node][]*yaml.Node {
	under := map[*yaml.Node][]*yaml.Node{}
	climbed := map[*yaml.Node]bool{}
	for _, node := range nodes {
		if _, wanted := want[node]; !wanted {
			continue
		}
		for at := node; !climbed[at]; at = steps[at].holder {
			climbed[at] = true
			holder := steps[at].holder
			if holder == nil {
				break
			}
			under[holder] = append(under[holder], at)
		}
	}
	return under
}

// leastSteps returns, of the nodes one step below those of level, which share
// one pointer, the ones under which the least pointer lies. Their pointers
// share everything up to the step, so the step's token decides, compared as
// lessTokens compares one, and of one token a wanted node comes first, its own
// pointer a prefix of every other under it.
func leastSteps(steps map[*yaml.Node]step, level []*yaml.Node, under map[*yaml.Node][]*yaml.Node,
	want map[*yaml.Node]int,
) []*yaml.Node {
	var least []*yaml.Node
	var leastToken string
	leastWanted := false
	for _, at := range level {
		for _, node := range under[at] {
			token := steps[node].token
			_, wanted := want[node]
			order := provenance.ComparePointers(jsonpointer.Append("", token), jsonpointer.Append("", leastToken))
			switch {
			case least == nil || order < 0 || order == 0 && wanted && !leastWanted:
				least, leastToken, leastWanted = append(least[:0], node), token, wanted
			case order == 0 && wanted == leastWanted:
				least = append(least, node)
			}
		}
	}
	return least
}

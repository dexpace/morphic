// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package scan

import (
	"context"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/sourcetreestats"
	"github.com/dexpace/morphic/ir"
)

// MaxNesting bounds how deeply a document may nest, as
// sourcetreestats.Measurements.Nesting counts it. What the parser pays per node
// grows with the node's depth (docs/parser-library.md#nesting-cost), so a
// schema thousands of levels deep cost seconds and gigabytes before the schema
// walk's own bound refused it (GitHub #905).
//
// Real specs nest far less: the deepest of the 1,839 OpenAPI 3 documents the
// real-world sweep read in October 2026 nests 21 levels. Anything the lowering
// lowers in full fits beneath it (TestMaxNesting_AdmitsWhatTheLoweringLowersInFull).
// It bounds levels, not their keys' bytes, which every node's pointer repeats
// and PointerAmplification bounds (GitHub #931). It is a limit on a shape, not
// a budget.
const MaxNesting = 1024

// Nesting refuses a document nested past MaxNesting before the parser builds
// it (docs/parser-library.md#nesting-cost), as a diag.SourceTooDeep error
// anchored at the least of the sites deepSites finds, or reports nothing for
// one within it. The index must cover the tree the parser will be handed,
// untruncated.
//
// A document holding a recursive anchor the index finds is left to the
// anchor-cycle refusal: it nests without end, and the index's count of one
// turn round it is no fact to refuse on or to find a site for. One below the
// index's tracked depth, which it misses, nests past MaxNesting anyway.
func Nesting(ctx context.Context, tree provenance.Tree, idx sourcetreestats.Measurements) (ir.Diagnostic, bool) {
	return nestingWithin(ctx, tree, idx, MaxNesting)
}

// nestingWithin is Nesting under a bound of limit levels, so a test can cross
// it without a document a thousand levels deep.
func nestingWithin(ctx context.Context, tree provenance.Tree, idx sourcetreestats.Measurements, limit int) (ir.Diagnostic, bool) {
	if idx.Nesting() <= limit || len(idx.AnchorCycles()) > 0 {
		return ir.Diagnostic{}, false
	}
	root := idx.Root()
	return diag.Newf(ir.SeverityError, diag.SourceTooDeep, tree.Node(Least(ctx, root, deepSites(ctx, root, limit))),
		"document nests %d levels deep with its aliases expanded, past the %d-level bound", idx.Nesting(), limit), true
}

// placed is one node of the walk deepSites takes, and the levels from the top
// of the tree down to it, its own included.
type placed struct {
	node  *yaml.Node
	level int
}

// deepSites returns where the tree under root first nests past limit, one site
// per way down, or none for a tree within it: a mapping or sequence one level
// past it; an alias whose target carries the nesting past it, at the alias,
// since its target is no part of it; or a node whose part under a `<<` merge
// key or a non-scalar key does, the deepest position there with a pointer.
//
// It descends only into what passes the bound, so a refused document costs
// one measure of the tree, under ctx, and one walk of part of it.
func deepSites(ctx context.Context, root *yaml.Node, limit int) []*yaml.Node {
	top := nodeview.DocumentRoot(root)
	if sourcetreestats.Level(top) > limit {
		return []*yaml.Node{top}
	}
	measure := sourcetreestats.NewMeasure(sourcetreestats.MaxIndexedNodes)
	if measure.Of(ctx, top) <= limit {
		return nil
	}
	var sites []*yaml.Node
	stack := []placed{{node: top, level: sourcetreestats.Level(top)}}
	// The walk asks ctx through the measure alone: each node it takes was
	// measured first, and once cancelled the measure answers at once.
	for len(stack) > 0 {
		at := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		passed := false
		eachChild(at.node, func(node *yaml.Node, _ string, held bool) {
			if node == nil || at.level+measure.Of(ctx, node) <= limit {
				return
			}
			passed = true
			switch {
			case !held:
				sites = append(sites, at.node)
			case at.level == limit:
				sites = append(sites, node)
			default:
				stack = append(stack, placed{node: node, level: at.level + sourcetreestats.Level(node)})
			}
		})
		if !passed {
			sites = append(sites, at.node) // an alias, or a node the parser makes no child of: no part of it passes
		}
	}
	return sites
}

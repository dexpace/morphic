// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package treescan

import (
	"context"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
)

// MaxIndexedNodes bounds how many nodes one index walks. It is the explicit
// loop limit, not a memory guard: the tree is already materialized by the
// decode, and the index holds what it reports, not a record per node. It sits
// far above any document that could have been decoded.
//
// A document past it is refused by the caller rather than half-counted: a
// truncated count would understate the alias-expansion allowance derived from
// it and could refuse a document on a bound it never crossed.
const MaxIndexedNodes = 1 << 24 // 16,777,216

// maxTrackedDepth bounds how deep the ancestor path is tracked, and so how deep
// a recursive anchor is still recognized. It is this package's own bound on its
// own walk, deliberately equal to the one the recursive anchor descent it
// replaces carried, so a document the old walk stopped tracking at is the same
// document this one stops tracking at. Nodes below it are still counted; they
// are simply not candidates for an anchor cycle, exactly as before.
const maxTrackedDepth = 10000

// TreeSummary is what one walk over a decoded source tree found.
//
// A zero TreeSummary is the answer for a document with no content: no root, no
// nodes, no nesting, no anchor cycle, no tagged mapping, nothing truncated.
// That is the same answer Build returns for an empty document, so a caller
// never has to tell the two apart.
type TreeSummary struct {
	root           *yaml.Node
	nodes          int
	nesting        int
	written        int
	pointers       int
	text, expanded int
	anchorCycles   []*yaml.Node
	taggedMappings []*yaml.Node
	truncated      bool
}

// Build walks the tree under root once, measuring what each alias names as it
// meets it, and returns what it found. root may be a document node or the
// content node itself; either way the index is rooted at the content, which is
// the node every consumer scans from.
//
// maxNodes is the caller's bound on the walk — MaxIndexedNodes in the compiler,
// smaller in a test that drives the truncated path. A non-positive bound indexes
// nothing and reports Truncated, which is the safe direction: it never claims a
// count it did not reach. So does a walk ctx stopped.
func Build(ctx context.Context, root *yaml.Node, maxNodes int) TreeSummary {
	content := yamltree.DocumentRoot(root)
	if content == nil {
		return TreeSummary{}
	}
	if maxNodes <= 0 {
		return TreeSummary{root: content, truncated: true}
	}

	idx := TreeSummary{root: content}
	idx.walk(ctx, maxNodes)
	return idx
}

// Root is the node the index was built over — the content of a document node,
// or the node itself — or nil for an empty document.
func (x TreeSummary) Root() *yaml.Node { return x.root }

// Nodes is how many nodes the tree declares, before any alias is substituted. An
// alias counts as one and its target is not counted again through it, which is
// what makes this the document's own size rather than its expansion. It is
// meaningful only when Truncated is false.
func (x TreeSummary) Nodes() int { return x.nodes }

// Nesting is how many mappings and sequences the deepest path down the tree
// passes through once every alias is expanded, which is the tree the parser
// builds (see DepthMeasurer). A scalar or empty document nests 0. It is meaningful
// only when Truncated is false and AnchorCycles is empty: an alias back into
// its own ancestor expands without end, and counts here as far as one turn.
func (x TreeSummary) Nesting() int { return x.nesting }

// Written is how many bytes the tree's nodes write before any alias is
// substituted: each node's own text and one byte for the node, so a mapping's
// keys count and a document's layout does not. It is meaningful only when
// Truncated is false.
func (x TreeSummary) Written() int { return x.written }

// AliasText is how many bytes of scalar text the tree's aliases add to it: its
// text with every alias substituted, less what its scalars write once each. A tree with no alias adds none,
// however its escapes decode (GitHub #1429).
func (x TreeSummary) AliasText() int { return max(x.expanded-x.text, 0) }

// PointerBytes is how many bytes the JSON pointers naming the tree's nodes total,
// every alias expanded: for each node, the keys and indexes on the way to it
// from the root, each with a '/'. A compile names each node it reads by its
// pointer, and the IR's IDs embed them, so this grows with each node's depth
// times its keys' lengths, which neither Nesting nor Nodes bounds. It saturates
// at math.MaxInt and is meaningful as Nesting is.
func (x TreeSummary) PointerBytes() int { return x.pointers }

// AnchorCycles lists, in document order, every alias whose target is one of
// its own ancestors — a recursive YAML anchor that expands without bound.
// Legal anchor reuse, where an alias names a node that is not an ancestor, is
// not one.
func (x TreeSummary) AnchorCycles() []*yaml.Node { return slices.Clone(x.anchorCycles) }

// MapTag is the tag yaml.v3 resolves every mapping to, and the one tag the
// speakeasy parser accepts on a mapping at a modelled position. A parse never
// leaves a mapping's tag empty, so a mapping reaches the parser with any other
// tag only when the source wrote one: a local `!content:`, or a standard tag
// naming another type (`!!str`, `!!set`).
const MapTag = "!!map"

// TaggedMappings lists, in document order, every mapping whose tag is not
// MapTag. The parser degrades one at a plain object position to a type-mismatch
// finding, but at a reference position whose model is a struct (a request body,
// a response, a parameter) it leaves the model unbuilt and dereferences it, on
// a goroutine of its own where no recover in this compiler reaches
// (docs/parser-library.md#tagged-mapping-panic, GitHub #474). The caller
// refuses the document on this answer before the parser sees it.
//
// A tag on a scalar or sequence is not this question: neither faults the
// parser (docs/compilers/openapi.md#values).
func (x TreeSummary) TaggedMappings() []*yaml.Node { return slices.Clone(x.taggedMappings) }

// Truncated reports whether the walk stopped at its node bound or its context.
// Every other answer is then a partial one and must not be read as a fact about
// the document.
func (x TreeSummary) Truncated() bool { return x.truncated }

// walker is one walk's working state: the ancestors of the node being visited,
// each node still open with the shape of its children finished so far, and the
// measure an alias's target is taken from.
type walker struct {
	x         *TreeSummary
	ancestors map[*yaml.Node]bool
	open      []openNode
	measure   *DepthMeasurer
}

// openNode is a node the walk has entered and not left: the shape of the
// children it has finished, and the index in its Content of the next.
type openNode struct {
	n     *yaml.Node
	shape shape
	next  int
}

// walk visits every node once, in document order, counting and measuring as
// it goes, and recording every alias naming an ancestor and every mapping
// whose tag is not MapTag.
//
// The raw parse tree is a tree: aliasing adds only edges this walk never
// follows, so no node is reached twice and the ancestor set is exactly the path
// from the root. An alias nests as its target, which the measure takes once.
// The walk is bounded by maxNodes (yamltree.Walk), and it never stops at a
// finding, or one answer would hide another.
func (x *TreeSummary) walk(ctx context.Context, maxNodes int) {
	treeWalker := walker{x: x, ancestors: map[*yaml.Node]bool{}, measure: NewDepthMeasurer(maxNodes)}
	visit := func(node *yaml.Node, depth int) yamltree.Step { return treeWalker.visit(ctx, node, depth) }
	out := yamltree.Walk{Nodes: maxNodes, Visit: visit, Leave: treeWalker.leave}.Run(ctx, x.root)
	x.nodes = out.Visited
	x.truncated = out.Cut || treeWalker.measure.Truncated()
}

// visit records what node answers, at depth below the root. An alias is a leaf:
// yaml.v3 gives it empty Content, and its target is not its child, so it is
// finished here as the nesting of what it names, measured under ctx. Any other
// node is opened, for leave to close once its children are measured.
func (w *walker) visit(ctx context.Context, node *yaml.Node, depth int) yamltree.Step {
	w.x.recordTag(node)
	w.x.written = budget.SaturatingSum(w.x.written, len(node.Value)+1)
	w.x.text = budget.SaturatingSum(w.x.text, scalarText(node))
	tracked := depth <= maxTrackedDepth
	if node.Kind == yaml.AliasNode {
		if tracked {
			w.x.recordAlias(node, w.ancestors)
		}
		w.finish(w.measure.shapeOf(ctx, node))
		return yamltree.Prune
	}
	if tracked {
		w.ancestors[node] = true
	}
	w.open = append(w.open, openNode{n: node, shape: shape{nodes: 1, text: scalarText(node)}})
	return yamltree.Descend
}

// leave closes node once its children are measured.
func (w *walker) leave(node *yaml.Node, depth int) {
	if depth <= maxTrackedDepth {
		delete(w.ancestors, node)
	}
	done := w.open[len(w.open)-1].shape
	w.open = w.open[:len(w.open)-1]
	done.nesting += Level(node)
	w.finish(done)
}

// finish hands a finished node's shape to the node holding it, under the
// pointer that node's Content index gives it, or to the index when it is the
// root. The walk visits no nil child, so the index skips those first.
func (w *walker) finish(childShape shape) {
	if len(w.open) == 0 {
		w.x.nesting, w.x.pointers, w.x.expanded = childShape.nesting, childShape.pointers, childShape.text
		return
	}
	top := &w.open[len(w.open)-1]
	for top.next < len(top.n.Content) && top.n.Content[top.next] == nil {
		top.next++
	}
	top.shape = top.shape.holding(childShape, edge(top.n, top.next))
	top.next++
}

// recordTag keeps every mapping whose tag is not MapTag. The comparison is the
// parser's own — the raw tag against the one spelling — rather than yaml.v3's
// ShortTag, which would read an empty tag as MapTag and pass a node the parser
// would still fault on.
func (x *TreeSummary) recordTag(node *yaml.Node) {
	if node.Kind == yaml.MappingNode && node.Tag != MapTag {
		x.taggedMappings = append(x.taggedMappings, node)
	}
}

// recordAlias keeps an alias whose target is on the current path.
func (x *TreeSummary) recordAlias(alias *yaml.Node, ancestors map[*yaml.Node]bool) {
	if alias.Kind == yaml.AliasNode && alias.Alias != nil && ancestors[alias.Alias] {
		x.anchorCycles = append(x.anchorCycles, alias)
	}
}

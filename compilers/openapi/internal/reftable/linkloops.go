// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// linkGraph is the graph a loop of links is read over: each position writing
// a $ref, whose successor is where its hop lands, none where it lands nowhere,
// and each pure link, a schema writing nothing but an allOf of such positions
// and keys saying nothing of the instance, whose successors are its entries.
// links marks the pure links, and order lists every node as the table reads
// them, so the walk turns on no map order.
type linkGraph struct {
	successors map[DocumentPointer][]DocumentPointer
	links      map[DocumentPointer]bool
	order      []DocumentPointer
}

// closeLinkLoops records each loop a chain of pure links closes in the pass
// b, bare $refs among them (docs/compilers/openapi.md#reference-cycles): a set
// of the graph's nodes, a pure link among them, none of which leads out of it,
// so it never reaches a schema. Each is a loop as a chain of bare $refs is, and
// every chain into it ends there as one into such a chain does. A loop of bare
// $refs alone is the chains' own (closeLoop). Only the pass that stands reads
// them (run).
func closeLinkLoops(b *binder, referenceTargetTable *ReferenceTargetTable) {
	graph, read := linkGraphOf(b, referenceTargetTable)
	if !read || len(graph.links) == 0 {
		return
	}
	onLoop := map[DocumentPointer]bool{}
	for _, members := range closedComponents(graph) {
		if !slices.ContainsFunc(members, func(member DocumentPointer) bool { return graph.links[member] }) {
			continue
		}
		for _, member := range members {
			onLoop[member] = true
		}
		b.loops = append(b.loops, Loop{Members: slices.SortedFunc(slices.Values(linkLoopMembers(graph, members)), b.docs.compare)})
	}
	if len(onLoop) == 0 {
		return
	}
	for site, referenceSite := range referenceTargetTable.entries {
		if chain, ends := endsOnLinkLoop(referenceSite.Chain, site, onLoop); ends {
			referenceSite.Chain = chain
			referenceTargetTable.entries[site] = referenceSite
		}
	}
	for site, chain := range b.chains {
		if chain, ends := endsOnLinkLoop(chain, site, onLoop); ends {
			b.chains[site] = chain
		}
	}
}

// linkLoopMembers returns the members of a loop of links a report names: each
// but the entries of a pure link among them, which the link stands for.
func linkLoopMembers(graph linkGraph, members []DocumentPointer) []DocumentPointer {
	in := make(map[DocumentPointer]bool, len(members))
	for _, member := range members {
		in[member] = true
	}
	return slices.DeleteFunc(slices.Clone(members), func(member DocumentPointer) bool {
		holder, isEntry := allOfHolder(member)
		return isEntry && in[holder] && graph.links[holder]
	})
}

// endsOnLinkLoop returns the chain of the $ref at site where onLoop's loops
// of links settle it: a member of one lies on it, and a chain ending on one,
// a pure link being a schema a bare chain ends on, leads into it.
func endsOnLinkLoop(chain Chain, site DocumentPointer, onLoop map[DocumentPointer]bool) (Chain, bool) {
	switch {
	case onLoop[site]:
		return Chain{Status: Cyclic, PositionLiesOnReferenceCycle: true}, true
	case chain.Status == Resolved && onLoop[chain.End]:
		return Chain{Status: Cyclic}, true
	default:
		return Chain{}, false
	}
}

// linkGraphOf reads the graph of referenceTargetTable's settled sites and the
// pure links whose entries they are, the path to each holder of an entry and
// each node a step of the work, and reports whether the work let it read them
// all: a budget running out on the way leaves the graph unread. A table
// holding no allOf entry has no link, and its graph costs nothing.
func linkGraphOf(b *binder, referenceTargetTable *ReferenceTargetTable) (linkGraph, bool) {
	graph := linkGraph{successors: map[DocumentPointer][]DocumentPointer{}, links: map[DocumentPointer]bool{}}
	seen := map[DocumentPointer]bool{}
	for site := range referenceTargetTable.entries {
		if holder, ok := allOfHolder(site); ok {
			seen[holder] = true
		}
	}
	if len(seen) == 0 {
		return graph, true
	}
	for _, holder := range slices.SortedFunc(maps.Keys(seen), b.docs.compare) {
		if entries, ok := pureLinkEntries(b, referenceTargetTable, holder); ok {
			graph.successors[holder], graph.links[holder] = entries, true
		}
	}
	for site, referenceSite := range referenceTargetTable.entries {
		var next []DocumentPointer
		if referenceSite.Hop.Status == Resolved {
			next = []DocumentPointer{referenceSite.Hop.Target}
		}
		graph.successors[site] = next
	}
	for node := range graph.successors {
		graph.order = append(graph.order, node)
	}
	slices.SortFunc(graph.order, b.docs.compare)
	return graph, b.work.spend(len(graph.order))
}

// allOfHolder returns the schema whose allOf lists site as an entry, false
// where site is no allOf entry.
func allOfHolder(site DocumentPointer) (DocumentPointer, bool) {
	if _, err := strconv.Atoi(site.Pointer.LastToken()); err != nil || site.Pointer.Parent().LastToken() != "allOf" {
		return DocumentPointer{}, false
	}
	return DocumentPointer{Doc: site.Doc, Pointer: site.Pointer.Parent().Parent()}, true
}

// pureLinkEntries returns the entries of the schema at holder where it is a
// pure link: it writes an allOf each entry of which is a position writing a
// $ref, and nothing else but keys saying nothing of the instance
// (saysNothingOfALink) and keys whose value is not read, as one its keyword
// equates with its absence, read in the dialect holder is read in.
func pureLinkEntries(b *binder, referenceTargetTable *ReferenceTargetTable, holder DocumentPointer) ([]DocumentPointer, bool) {
	var items []*yaml.Node
	var rules *specrules.SchemaRules
	for _, pair := range b.docs.list[holder.Doc].view.MappingPairs(b.docs.node(holder)) {
		switch {
		case pair.Key == "allOf":
			items = sequenceItems(pair.Val)
		case saysNothingOfALink(pair.Key):
		default:
			if rules == nil {
				rules = new(dialectRule(b.docs, holder.Doc, dialectAbove(b.docs, b.ids, holder)).Schema)
			}
			if rules.ReadsValue(pair.Key, pair.Val) {
				return nil, false
			}
		}
	}
	// A site written beneath holder's allOf makes it a list holding one, so
	// a holder never lists none.
	entries := make([]DocumentPointer, len(items))
	for i := range items {
		entries[i] = DocumentPointer{Doc: holder.Doc, Pointer: holder.Pointer.AppendToken("allOf").AppendToken(strconv.Itoa(i))}
		if _, isSite := referenceTargetTable.entries[entries[i]]; !isSite {
			return nil, false
		}
	}
	return entries, true
}

// saysNothingOfALink reports whether key, written beside a link's allOf, says
// nothing of the instance: a note, an identifier or meta keyword (an `$id`, a
// `$schema`, an anchor, `$vocabulary`, `$defs`, `definitions`) or an
// extension. A loop of links writing them is still a loop, and each keeps what
// it writes as a bare loop's member does (docs/compilers/openapi.md#reference-cycles).
func saysNothingOfALink(key string) bool {
	slot := specrules.SlotOf(key)
	return slot == specrules.SlotNotes || slot == specrules.SlotResource || strings.HasPrefix(key, "x-")
}

// sequenceItems returns the items of val, its alias followed, where it is a
// sequence, and none otherwise.
func sequenceItems(val *yaml.Node) []*yaml.Node {
	if val = nodeview.Deref(val); val == nil || val.Kind != yaml.SequenceNode {
		return nil
	}
	return val.Content
}

// componentWalk is Tarjan's walk of a linkGraph's strongly connected
// components, kept iterative so no document's depth bounds the stack: each
// node's index and low link, the nodes on the walk's stack, and the closed
// components found, those none of whose members leads out of them or nowhere.
type componentWalk struct {
	graph   linkGraph
	index   map[DocumentPointer]int
	low     map[DocumentPointer]int
	onStack map[DocumentPointer]bool
	stack   []DocumentPointer
	closed  [][]DocumentPointer
}

// walkFrame is a node the walk has entered and the place in its successors it
// reads next.
type walkFrame struct {
	node DocumentPointer
	next int
}

// closedComponents returns each strongly connected component of graph every
// member of which leads only to members of it, in the order the walk closes
// them from graph's ordered nodes.
func closedComponents(graph linkGraph) [][]DocumentPointer {
	walk := &componentWalk{graph: graph, index: map[DocumentPointer]int{}, low: map[DocumentPointer]int{}, onStack: map[DocumentPointer]bool{}}
	for _, root := range graph.order {
		if _, seen := walk.index[root]; !seen {
			walk.from(root)
		}
	}
	return walk.closed
}

// from walks every node root reaches that the walk has not entered, each edge
// once, closing each component whose root it leaves.
func (w *componentWalk) from(root DocumentPointer) {
	frames := []walkFrame{w.enter(root)}
	for len(frames) > 0 {
		top := &frames[len(frames)-1]
		successors := w.graph.successors[top.node]
		if top.next < len(successors) {
			next := successors[top.next]
			top.next++
			if frame, entered := w.step(top.node, next); entered {
				frames = append(frames, frame)
			}
			continue
		}
		node := top.node
		frames = frames[:len(frames)-1]
		if len(frames) > 0 {
			parent := frames[len(frames)-1].node
			w.low[parent] = min(w.low[parent], w.low[node])
		}
		if w.low[node] == w.index[node] {
			w.pop(node)
		}
	}
}

// step reads the edge from node to next: a node not entered is entered, and
// one on the stack lowers node's low link. A position that is no node of the
// graph, a schema saying more than a link, is no edge the walk follows.
func (w *componentWalk) step(node, next DocumentPointer) (walkFrame, bool) {
	if _, isNode := w.graph.successors[next]; !isNode {
		return walkFrame{}, false
	}
	if _, seen := w.index[next]; !seen {
		return w.enter(next), true
	}
	if w.onStack[next] {
		w.low[node] = min(w.low[node], w.index[next])
	}
	return walkFrame{}, false
}

// enter gives node its index and pushes it on the walk's stack.
func (w *componentWalk) enter(node DocumentPointer) walkFrame {
	w.index[node], w.low[node] = len(w.index), len(w.index)
	w.onStack[node] = true
	w.stack = append(w.stack, node)
	return walkFrame{node: node}
}

// pop takes the component rooted at root off the stack, and keeps it where
// every member leads somewhere and only to members.
func (w *componentWalk) pop(root DocumentPointer) {
	i := len(w.stack) - 1
	for w.stack[i] != root {
		i--
	}
	members := slices.Clone(w.stack[i:])
	w.stack = w.stack[:i]
	in := make(map[DocumentPointer]bool, len(members))
	for _, member := range members {
		w.onStack[member] = false
		in[member] = true
	}
	for _, member := range members {
		successors := w.graph.successors[member]
		if len(successors) == 0 || slices.ContainsFunc(successors, func(next DocumentPointer) bool { return !in[next] }) {
			return
		}
	}
	w.closed = append(w.closed, members)
}

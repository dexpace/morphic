// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/stronglyconnected"
)

// pureReferenceGraph is the graph a loop of pure references is read over: each
// position writing a $ref, whose successor is where its hop lands, none where
// it lands nowhere, and each pure reference, a schema writing nothing but an
// allOf of such positions and keys saying nothing of the instance, whose
// successors are its entries. pureReferences marks the pure references, and
// order lists every node as the table reads them, so the walk turns on no map
// order.
type pureReferenceGraph struct {
	successors     map[DocumentPointer][]DocumentPointer
	pureReferences map[DocumentPointer]bool
	order          []DocumentPointer
}

// closePureReferenceLoops records each loop a chain of pure references closes
// in the pass b, bare $refs among them
// (docs/compilers/openapi.md#reference-cycles): a set of the graph's nodes, a
// pure reference among them, none of which leads out of it, so it never reaches
// a schema. Each is a loop as a chain of bare $refs is, and every chain into it
// ends there as one into such a chain does. A loop of bare $refs alone is the
// chains' own (closeLoop). Only the pass that remains reads them (run).
func closePureReferenceLoops(binder *binder, referenceTargetTable *ReferenceTargetTable) {
	graph, read := pureReferenceGraphOf(binder, referenceTargetTable)
	if !read || len(graph.pureReferences) == 0 {
		return
	}
	onLoop := map[DocumentPointer]bool{}
	for _, members := range closedComponents(graph) {
		if !slices.ContainsFunc(members, func(member DocumentPointer) bool { return graph.pureReferences[member] }) {
			continue
		}
		for _, member := range members {
			onLoop[member] = true
		}
		binder.loops = append(binder.loops, Loop{Members: slices.SortedFunc(slices.Values(pureReferenceLoopMembers(graph, members)), binder.docs.compare)})
	}
	if len(onLoop) == 0 {
		return
	}
	for site, referenceSite := range referenceTargetTable.referenceSites {
		if chain, ends := endsOnPureReferenceLoop(referenceSite.Chain, site, onLoop); ends {
			referenceSite.Chain = chain
			referenceTargetTable.referenceSites[site] = referenceSite
		}
	}
	for site, chain := range binder.chains {
		if chain, ends := endsOnPureReferenceLoop(chain, site, onLoop); ends {
			binder.chains[site] = chain
		}
	}
}

// pureReferenceLoopMembers returns the members of a loop of pure references a
// report names: each but the entries of a pure reference among them, which the
// pure reference names.
func pureReferenceLoopMembers(graph pureReferenceGraph, members []DocumentPointer) []DocumentPointer {
	in := make(map[DocumentPointer]bool, len(members))
	for _, member := range members {
		in[member] = true
	}
	return slices.DeleteFunc(slices.Clone(members), func(member DocumentPointer) bool {
		holder, isEntry := allOfHolder(member)
		return isEntry && in[holder] && graph.pureReferences[holder]
	})
}

// endsOnPureReferenceLoop returns the chain of the $ref at site where onLoop's
// loops of pure references settle it: a member of one lies on it, and a chain
// ending on one, a pure reference being a schema a bare chain ends on, leads
// into it.
func endsOnPureReferenceLoop(chain Chain, site DocumentPointer, onLoop map[DocumentPointer]bool) (Chain, bool) {
	switch {
	case onLoop[site]:
		return Chain{Status: Cyclic, PositionLiesOnReferenceCycle: true}, true
	case chain.Status == Resolved && onLoop[chain.End]:
		return Chain{Status: Cyclic}, true
	default:
		return Chain{}, false
	}
}

// pureReferenceGraphOf reads the graph of referenceTargetTable's settled sites
// and the pure references above them, the path to each holder of an entry and
// each node a step of the work, and reports whether the work let it read them
// all: a budget running out on the way leaves the graph unread. A table holding
// no allOf entry has no pure reference, and its graph costs nothing.
func pureReferenceGraphOf(binder *binder, referenceTargetTable *ReferenceTargetTable) (pureReferenceGraph, bool) {
	graph := pureReferenceGraph{successors: map[DocumentPointer][]DocumentPointer{}, pureReferences: map[DocumentPointer]bool{}}
	holders := pureReferenceHolders(binder, referenceTargetTable)
	if len(holders) == 0 {
		return graph, true
	}
	for _, holder := range holders {
		if conjuncts, ok := pureReferenceConjuncts(binder, referenceTargetTable, graph.pureReferences, holder); ok {
			graph.successors[holder], graph.pureReferences[holder] = conjuncts, true
		}
	}
	for site, referenceSite := range referenceTargetTable.referenceSites {
		var next []DocumentPointer
		if referenceSite.Hop.Status == Resolved {
			next = []DocumentPointer{referenceSite.Hop.Target}
		}
		graph.successors[site] = next
	}
	for node := range graph.successors {
		graph.order = append(graph.order, node)
	}
	slices.SortFunc(graph.order, binder.docs.compare)
	return graph, binder.work.spend(len(graph.order))
}

// pureReferenceHolders returns every schema whose allOf lists a site of
// referenceTargetTable, or lists such a schema, deepest first, so a holder is
// read after each holder its entries are.
func pureReferenceHolders(binder *binder, referenceTargetTable *ReferenceTargetTable) []DocumentPointer {
	seen := map[DocumentPointer]bool{}
	for site := range referenceTargetTable.referenceSites {
		for holder, ok := allOfHolder(site); ok && !seen[holder]; holder, ok = allOfHolder(holder) {
			seen[holder] = true
		}
	}
	return slices.SortedFunc(maps.Keys(seen), func(holder, otherHolder DocumentPointer) int {
		if order := cmp.Compare(pointerDepth(otherHolder), pointerDepth(holder)); order != 0 {
			return order
		}
		return binder.docs.compare(holder, otherHolder)
	})
}

// pointerDepth counts the tokens of documentPointer's pointer.
func pointerDepth(documentPointer DocumentPointer) int {
	return strings.Count(string(documentPointer.Pointer), "/")
}

// allOfHolder returns the schema whose allOf lists site as an entry, false
// where site is no allOf entry.
func allOfHolder(site DocumentPointer) (DocumentPointer, bool) {
	if _, err := strconv.Atoi(site.Pointer.LastToken()); err != nil || site.Pointer.Parent().LastToken() != "allOf" {
		return DocumentPointer{}, false
	}
	return DocumentPointer{Doc: site.Doc, Pointer: site.Pointer.Parent().Parent()}, true
}

// pureReferenceConjuncts returns the conjuncts of the schema at holder where it
// is a pure reference: it writes an allOf and nothing else but keys saying
// nothing (saysNothingAt), and each entry of the allOf is a pure reference that
// pureReferences already holds, a position writing a $ref beside which it
// writes only keys saying nothing, as a 3.0 $ref's siblings are read too, or a
// schema saying nothing (schemaSaysNothingAt). The conjuncts are the entries of
// the first two kinds, at least one.
func pureReferenceConjuncts(binder *binder, referenceTargetTable *ReferenceTargetTable, pureReferences map[DocumentPointer]bool,
	holder DocumentPointer,
) ([]DocumentPointer, bool) {
	var items []*yaml.Node
	for _, pair := range binder.docs.list[holder.Doc].view.MappingPairs(binder.docs.node(holder)) {
		if pair.Key == "allOf" {
			items = sequenceItems(pair.Val)
		} else if !saysNothingAt(binder, holder, pair) {
			return nil, false
		}
	}
	var conjuncts []DocumentPointer
	for i, item := range items {
		entry := allOfEntryAt(holder, i)
		referenceSite, isSite := referenceTargetTable.referenceSites[entry]
		switch {
		case pureReferences[entry]:
			conjuncts = append(conjuncts, entry)
		case isSite && writesOnlyKeysSayingNothingBeside(binder, entry, item, referenceSite.Keyword):
			conjuncts = append(conjuncts, entry)
		case !isSite && schemaSaysNothingAt(binder, entry, item):
		default:
			return nil, false
		}
	}
	return conjuncts, len(conjuncts) > 0
}

// writesOnlyKeysSayingNothingBeside reports whether the mapping node at at writes
// nothing beside its reference keyword but keys saying nothing.
func writesOnlyKeysSayingNothingBeside(binder *binder, at DocumentPointer, node *yaml.Node, keyword string) bool {
	for _, pair := range binder.docs.list[at.Doc].view.MappingPairs(node) {
		if pair.Key != keyword && !saysNothingAt(binder, at, pair) {
			return false
		}
	}
	return true
}

// saysNothingCandidate is a schema node schemaSaysNothingAt reads and where it
// is written.
type saysNothingCandidate struct {
	at   DocumentPointer
	node *yaml.Node
}

// schemaSaysNothingAt reports whether the schema node at at says nothing of the
// instance: `true`, or a mapping writing only keys saying nothing and an allOf
// every entry of which says nothing, each node read a step of the work.
func schemaSaysNothingAt(binder *binder, at DocumentPointer, node *yaml.Node) bool {
	stack := []saysNothingCandidate{{at: at, node: node}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !binder.work.spend(1) {
			return false
		}
		entries, saysNothing := saysNothingEntries(binder, top)
		if !saysNothing {
			return false
		}
		stack = append(stack, entries...)
	}
	return true
}

// saysNothingEntries reports whether candidate's node says nothing beside its
// allOf, being `true` or a mapping writing only keys saying nothing, and
// returns the entries of that allOf, each of which must say nothing too.
func saysNothingEntries(binder *binder, candidate saysNothingCandidate) ([]saysNothingCandidate, bool) {
	schema := nodeview.Deref(candidate.node)
	switch {
	case schema != nil && schema.Kind == yaml.ScalarNode && schema.ShortTag() == "!!bool" && schema.Value == "true":
		return nil, true
	case schema == nil || schema.Kind != yaml.MappingNode:
		return nil, false
	}
	var entries []saysNothingCandidate
	for _, pair := range binder.docs.list[candidate.at.Doc].view.MappingPairs(schema) {
		if pair.Key != "allOf" {
			if !saysNothingAt(binder, candidate.at, pair) {
				return nil, false
			}
			continue
		}
		list := nodeview.Deref(pair.Val)
		if list == nil || list.Kind != yaml.SequenceNode {
			return nil, false
		}
		for i, item := range list.Content {
			entries = append(entries, saysNothingCandidate{at: allOfEntryAt(candidate.at, i), node: item})
		}
	}
	return entries, true
}

// allOfEntryAt returns the position of the entry at index i of the allOf the
// schema at holder writes.
func allOfEntryAt(holder DocumentPointer, i int) DocumentPointer {
	return DocumentPointer{Doc: holder.Doc, Pointer: holder.Pointer.AppendToken("allOf").AppendToken(strconv.Itoa(i))}
}

// saysNothingAt reports whether pair, written in the schema at at, says nothing
// of the instance: a key saying nothing of a pure reference
// (saysNothingOfAPureReference), or one whose value is not read, as one its
// keyword equates with its absence, in the dialect at is read in.
func saysNothingAt(binder *binder, at DocumentPointer, pair nodeview.Pair) bool {
	if saysNothingOfAPureReference(pair.Key) {
		return true
	}
	return !dialectRule(binder.docs, at.Doc, dialectAbove(binder.docs, binder.ids, at)).Schema.ReadsValue(pair.Key, pair.Val)
}

// saysNothingOfAPureReference reports whether key, written beside a pure
// reference's allOf or a pure reference's $ref, says nothing of the instance: a
// note, an identifier or meta keyword (an `$id`, a `$schema`, an anchor,
// `$vocabulary`, `$defs`, `definitions`) or an extension. A loop of pure
// references writing them is still a loop, and each keeps what it writes as a
// bare loop's member does (docs/compilers/openapi.md#reference-cycles).
func saysNothingOfAPureReference(key string) bool {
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

// closedComponents returns each strongly connected component of graph every
// member of which leads only to members of it, in the order they close,
// searched from graph's ordered nodes. A position that is no node of the graph,
// a schema saying more than a pure reference, is no edge the search follows.
func closedComponents(graph pureReferenceGraph) [][]DocumentPointer {
	vertex := make(map[DocumentPointer]int, len(graph.order))
	for v, node := range graph.order {
		vertex[node] = v
	}
	adjacency := make([][]int, len(graph.order))
	for v, node := range graph.order {
		for _, next := range graph.successors[node] {
			if w, isNode := vertex[next]; isNode {
				adjacency[v] = append(adjacency[v], w)
			}
		}
	}
	var closed [][]DocumentPointer
	for _, component := range stronglyconnected.Components(adjacency) {
		members := make([]DocumentPointer, len(component))
		for k, v := range component {
			members[k] = graph.order[v]
		}
		if leadsOnlyWithin(graph, members) {
			closed = append(closed, members)
		}
	}
	return closed
}

// leadsOnlyWithin reports whether every one of members leads somewhere, and
// only to members.
func leadsOnlyWithin(graph pureReferenceGraph, members []DocumentPointer) bool {
	in := make(map[DocumentPointer]bool, len(members))
	for _, member := range members {
		in[member] = true
	}
	for _, member := range members {
		successors := graph.successors[member]
		if len(successors) == 0 || slices.ContainsFunc(successors, func(next DocumentPointer) bool { return !in[next] }) {
			return false
		}
	}
	return true
}

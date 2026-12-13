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

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/stronglyconnected"
)

// pureReferenceScanner reads the pure-reference graph over a pass's settled
// schema sites and documents.
type pureReferenceScanner struct {
	docs           *documentSet
	ids            *identifiers
	work           *workBudget
	referenceSites map[DocumentPointer]ReferenceSite
}

// pureReferenceGraph is the graph a loop of pure references is read over: a
// position writing a $ref leads where its hop lands, and a pure reference, a
// schema writing only an allOf of such positions and keys saying nothing of
// the instance, leads to its entries. order lists every node sorted, so the
// walk turns on no map order.
type pureReferenceGraph struct {
	successors     map[DocumentPointer][]DocumentPointer
	pureReferences map[DocumentPointer]bool
	order          []DocumentPointer
}

// pureReferenceClosure holds the closed strongly connected components of a
// pureReferenceGraph: loops lists each cyclic closed component containing a
// pure reference, onCycle marks every node on such a loop, and closed marks
// every node in any closed component (cyclic loops and non-cyclic dead
// wrappers that lead only into closed components).
type pureReferenceClosure struct {
	onCycle map[DocumentPointer]bool
	closed  map[DocumentPointer]bool
	loops   [][]DocumentPointer
}

// closeLoops records each loop pure references close, bare $refs among them
// (docs/compilers/openapi.md#reference-cycles): a cyclic component containing
// a pure reference none of whose successors escape closed components. Every
// chain into any closed component ends Cyclic, as one into a loop of bare
// $refs does; a loop of bare $refs alone is closeLoop's.
func (s pureReferenceScanner) closeLoops(chains map[DocumentPointer]Chain, loops *[]Loop) {
	graph, read := s.graphOf()
	if !read || len(graph.pureReferences) == 0 {
		return
	}
	closure := closedComponents(graph)
	for _, members := range closure.loops {
		*loops = append(*loops, Loop{Members: slices.SortedFunc(slices.Values(pureReferenceLoopMembers(graph, members)), s.docs.compare)})
	}
	if len(closure.closed) == 0 {
		return
	}
	for site, referenceSite := range s.referenceSites {
		if updated, ends := endsOnPureReferenceLoop(referenceSite.Chain, site, closure.onCycle, closure.closed); ends {
			referenceSite.Chain = updated
			s.referenceSites[site] = referenceSite
		}
	}
	for site, existing := range chains {
		if updated, ends := endsOnPureReferenceLoop(existing, site, closure.onCycle, closure.closed); ends {
			chains[site] = updated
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

// endsOnPureReferenceLoop returns the Cyclic chain of the $ref at site where
// site lies on a cyclic pure-reference loop (onCycle) or its resolved chain
// ends on a closed component (closed).
func endsOnPureReferenceLoop(chain Chain, site DocumentPointer, onCycle, closed map[DocumentPointer]bool) (Chain, bool) {
	switch {
	case onCycle[site]:
		return Chain{Status: Cyclic, PositionLiesOnReferenceCycle: true}, true
	case chain.Status == Resolved && closed[chain.End]:
		return Chain{Status: Cyclic}, true
	default:
		return Chain{}, false
	}
}

// graphOf reads the graph of s's reference sites and the pure references above
// them, each node a step of the work, and reports false where the budget runs
// out. A table holding no allOf entry costs nothing.
func (s pureReferenceScanner) graphOf() (pureReferenceGraph, bool) {
	graph := pureReferenceGraph{successors: map[DocumentPointer][]DocumentPointer{}, pureReferences: map[DocumentPointer]bool{}}
	holders := s.holders()
	if len(holders) == 0 {
		return graph, true
	}
	for _, holder := range holders {
		if conjuncts, ok := s.conjuncts(graph.pureReferences, holder); ok {
			graph.successors[holder], graph.pureReferences[holder] = conjuncts, true
		}
	}
	for site, referenceSite := range s.referenceSites {
		var next []DocumentPointer
		if referenceSite.Hop.Status == Resolved {
			next = []DocumentPointer{referenceSite.Hop.Target}
		}
		graph.successors[site] = next
	}
	graph.order = make([]DocumentPointer, 0, len(graph.successors))
	for node := range graph.successors {
		graph.order = append(graph.order, node)
	}
	sortByKeys(graph.order, positionSortKeyWriterOf(s.docs).append)
	return graph, s.work.spend(len(graph.order))
}

// holders returns every schema whose allOf lists a site of s, or lists such a
// schema, deepest first, so a holder is read after each holder its entries
// are.
func (s pureReferenceScanner) holders() []DocumentPointer {
	seen := map[DocumentPointer]bool{}
	for site := range s.referenceSites {
		for holder, ok := allOfHolder(site); ok && !seen[holder]; holder, ok = allOfHolder(holder) {
			seen[holder] = true
		}
	}
	return slices.SortedFunc(maps.Keys(seen), func(holder, otherHolder DocumentPointer) int {
		if order := cmp.Compare(pointerDepth(otherHolder), pointerDepth(holder)); order != 0 {
			return order
		}
		return s.docs.compare(holder, otherHolder)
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

// conjuncts returns the entries of holder's allOf where holder is a pure
// reference: each entry a pure reference already found, a $ref with only keys
// saying nothing beside it, as a 3.0 $ref's siblings are read too, or a schema
// saying nothing, which it leaves out. It returns at least one.
func (s pureReferenceScanner) conjuncts(pureReferences map[DocumentPointer]bool, holder DocumentPointer) ([]DocumentPointer, bool) {
	var items []*yaml.Node
	for _, pair := range s.docs.at(holder.Doc).view.MappingPairs(s.docs.node(holder)) {
		if pair.Key == "allOf" {
			items = sequenceItems(pair.Val)
		} else if !s.saysNothingAt(holder, pair) {
			return nil, false
		}
	}
	var conjuncts []DocumentPointer
	for i, item := range items {
		entry := allOfEntryAt(holder, i)
		referenceSite, isSite := s.referenceSites[entry]
		switch {
		case pureReferences[entry]:
			conjuncts = append(conjuncts, entry)
		case isSite && s.writesOnlyKeysSayingNothingBeside(entry, item, referenceSite.Keyword):
			conjuncts = append(conjuncts, entry)
		case !isSite && s.schemaSaysNothingAt(entry, item):
		default:
			return nil, false
		}
	}
	return conjuncts, len(conjuncts) > 0
}

// writesOnlyKeysSayingNothingBeside reports whether the mapping node at
// schemaPointer writes nothing beside its reference keyword but keys saying
// nothing.
func (s pureReferenceScanner) writesOnlyKeysSayingNothingBeside(schemaPointer DocumentPointer, node *yaml.Node, keyword string) bool {
	for _, pair := range s.docs.at(schemaPointer.Doc).view.MappingPairs(node) {
		if pair.Key != keyword && !s.saysNothingAt(schemaPointer, pair) {
			return false
		}
	}
	return true
}

// saysNothingCandidate is a schema node schemaSaysNothingAt reads and where it
// is written.
type saysNothingCandidate struct {
	node *yaml.Node
	at   DocumentPointer
}

// schemaSaysNothingAt reports whether the schema node at schemaPointer says
// nothing of the instance: `true`, or a mapping writing only keys saying
// nothing and an allOf every entry of which says nothing, each node read a
// step of the work.
func (s pureReferenceScanner) schemaSaysNothingAt(schemaPointer DocumentPointer, node *yaml.Node) bool {
	stack := []saysNothingCandidate{{at: schemaPointer, node: node}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !s.work.spend(1) {
			return false
		}
		nested, saysNothing := s.saysNothingEntries(top)
		if !saysNothing {
			return false
		}
		stack = append(stack, nested...)
	}
	return true
}

// saysNothingEntries reports whether candidate's node says nothing beside its
// allOf, being a truthy boolean schema (`true`, `True`, `TRUE`) or a mapping
// writing only keys saying nothing, and returns the entries of that allOf,
// each of which must say nothing too.
func (s pureReferenceScanner) saysNothingEntries(candidate saysNothingCandidate) ([]saysNothingCandidate, bool) {
	schema := nodeview.Deref(candidate.node)
	switch {
	case isTrueBoolScalar(schema):
		return nil, true
	case schema == nil || schema.Kind != yaml.MappingNode:
		return nil, false
	}
	var nested []saysNothingCandidate
	for _, pair := range s.docs.at(candidate.at.Doc).view.MappingPairs(schema) {
		if pair.Key != "allOf" {
			if !s.saysNothingAt(candidate.at, pair) {
				return nil, false
			}
			continue
		}
		list := nodeview.Deref(pair.Val)
		if list == nil || list.Kind != yaml.SequenceNode {
			return nil, false
		}
		for i, item := range list.Content {
			nested = append(nested, saysNothingCandidate{at: allOfEntryAt(candidate.at, i), node: item})
		}
	}
	return nested, true
}

// isTrueBoolScalar reports whether node is a YAML boolean scalar whose value
// parses as true (`true`, `True`, `TRUE`).
func isTrueBoolScalar(node *yaml.Node) bool {
	if node == nil || node.Kind != yaml.ScalarNode || node.ShortTag() != "!!bool" {
		return false
	}
	truth, err := strconv.ParseBool(node.Value)
	return err == nil && truth
}

// allOfEntryAt returns the position of the entry at index of the allOf the
// schema at holder writes.
func allOfEntryAt(holder DocumentPointer, index int) DocumentPointer {
	return DocumentPointer{Doc: holder.Doc, Pointer: jsonpointer.Append(holder.Pointer, "allOf", strconv.Itoa(index))}
}

// saysNothingAt reports whether pair, written in the schema at schemaPointer,
// says nothing of the instance: a key saysNothingOfAPureReference admits, or
// one whose value schemaPointer's dialect does not read.
func (s pureReferenceScanner) saysNothingAt(schemaPointer DocumentPointer, pair nodeview.Pair) bool {
	if saysNothingOfAPureReference(pair.Key) {
		return true
	}
	return !s.docs.dialectRule(schemaPointer.Doc, dialectAbove(s.docs, s.ids.dialects, schemaPointer)).Schema.ReadsValue(pair.Key, pair.Val)
}

// saysNothingOfAPureReference reports whether key, beside a pure reference's
// allOf or $ref, says nothing of the instance: a note, an identifier or meta
// keyword, or an extension. A loop writing them is still a loop
// (docs/compilers/openapi.md#reference-cycles).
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

// pureReferenceAdjacency builds the directed adjacency list over graph.order;
// a successor that is not a node in graph (a schema saying more than a pure
// reference) is omitted as an edge.
func pureReferenceAdjacency(graph pureReferenceGraph) [][]int {
	vertex := make(map[DocumentPointer]int, len(graph.order))
	for index, node := range graph.order {
		vertex[node] = index
	}
	adjacency := make([][]int, len(graph.order))
	for index, node := range graph.order {
		for _, next := range graph.successors[node] {
			if nextIndex, isNode := vertex[next]; isNode {
				adjacency[index] = append(adjacency[index], nextIndex)
			}
		}
	}
	return adjacency
}

// closedComponents processes strongly connected components of graph in reverse
// topological order so every callee component settles before its callers: a
// component closes when every member has at least one successor and every
// successor stays in the component or already closed. Only cyclic closed
// components containing a pure reference emit a loop and mark onCycle; every
// node in a closed component (cyclic or non-cyclic dead wrapper) is added to
// closed.
func closedComponents(graph pureReferenceGraph) pureReferenceClosure {
	adjacency := pureReferenceAdjacency(graph)
	closedVertex := make([]bool, len(graph.order))
	componentOf := make([]int, len(graph.order))
	out := pureReferenceClosure{onCycle: map[DocumentPointer]bool{}, closed: map[DocumentPointer]bool{}}
	for index, component := range stronglyconnected.Components(adjacency) {
		compID := index + 1
		for _, node := range component {
			componentOf[node] = compID
		}
		if !componentCloses(graph, adjacency, component, compID, componentOf, closedVertex) {
			continue
		}
		isCyclic := len(component) > 1 || slices.Contains(adjacency[component[0]], component[0])
		members := make([]DocumentPointer, len(component))
		hasPureRef := false
		for k, node := range component {
			closedVertex[node] = true
			member := graph.order[node]
			members[k] = member
			out.closed[member] = true
			hasPureRef = hasPureRef || graph.pureReferences[member]
		}
		if isCyclic && hasPureRef {
			for _, member := range members {
				out.onCycle[member] = true
			}
			out.loops = append(out.loops, members)
		}
	}
	return out
}

// componentCloses reports whether every vertex in component has at least one
// successor, every successor is a vertex of graph, and every successor stays
// within component (componentOf[next] == compID) or already lies in
// closedVertex.
func componentCloses(graph pureReferenceGraph, adjacency [][]int, component []int, compID int,
	componentOf []int, closedVertex []bool,
) bool {
	for _, node := range component {
		successors := graph.successors[graph.order[node]]
		if len(successors) == 0 || len(adjacency[node]) != len(successors) {
			return false
		}
		for _, next := range adjacency[node] {
			if componentOf[next] != compID && !closedVertex[next] {
				return false
			}
		}
	}
	return true
}

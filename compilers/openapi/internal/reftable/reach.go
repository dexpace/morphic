// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"maps"
	"slices"
)

// reach is which schema resource leads to which, over every document a
// table reached: an edge from a resource to each resource nested directly in
// it, and from the resource holding a reference site, a $ref's, a static
// $dynamicRef's or a discriminator mapping value's, to the resource its hop
// lands in. A resource evaluation passes through on its way to another is in
// that one's dynamic scope (JSON Schema 2019-09 §8.2.4.2, 2020-12 §8.2.3.2).
// known is false where a resource on the way was not placed, as a merge past
// the bound may hide one.
type reach struct {
	// nodes numbers each resource an edge leaves or lands on, and edges lists,
	// by number, the resources each leads to, in position order.
	nodes map[DocumentPointer]int
	edges [][]int
	work  *work
	known bool
}

// reachOf builds the graph over what the pass b settled into
// referenceTargetTable, placing each position through referenceTargetTable's
// bases, in the order referenceTargetTable lists them, so where the budget runs
// out depends on no order of reading. Past the budget, or once the binding's
// context is done, it links nothing more and is not known.
func reachOf(b *binder, referenceTargetTable *ReferenceTargetTable) reach {
	reachValue := reach{work: b.work, known: true}
	out := map[DocumentPointer][]DocumentPointer{}
	cut := false
	place := func(documentPointer DocumentPointer) DocumentPointer {
		if cut = cut || b.work.over(); cut {
			return DocumentPointer{}
		}
		in, known := referenceTargetTable.bases.holding(documentPointer)
		reachValue.known = reachValue.known && known
		return in.root
	}
	link := func(from, to DocumentPointer) {
		inFrom, inTo := place(from), place(to)
		reachValue.known = reachValue.known && !cut
		if !cut && inFrom != inTo {
			out[inFrom] = append(out[inFrom], inTo)
		}
	}
	for _, res := range b.ids.resources {
		if res.root.Pointer != "" && b.docs.reached[res.root.Doc] {
			link(DocumentPointer{Doc: res.root.Doc, Pointer: res.root.Pointer.Parent()}, res.root)
		}
	}
	for _, referenceSite := range referenceTargetTable.entryList {
		if referenceSite.Hop.Status == Resolved {
			link(referenceSite.Site, referenceSite.Hop.Target)
		}
	}
	for _, mappingKey := range slices.SortedFunc(maps.Keys(referenceTargetTable.mappings), mappingOrder(b.docs)) {
		if mapping := referenceTargetTable.mappings[mappingKey]; mapping.Hop.Status == Resolved {
			link(mapping.At, mapping.Hop.Target)
		}
	}
	reachValue.nodes, reachValue.edges = numbered(out)
	return reachValue
}

// numbered numbers each resource out names, as an edge's start or its end, and
// lists by number the resources each leads to, in position order and once
// each: a walk then steps by number, with no position to hash.
func numbered(out map[DocumentPointer][]DocumentPointer) (map[DocumentPointer]int, [][]int) {
	nodes := make(map[DocumentPointer]int, len(out))
	number := func(documentPointer DocumentPointer) int {
		n, numberedBefore := nodes[documentPointer]
		if !numberedBefore {
			n = len(nodes)
			nodes[documentPointer] = n
		}
		return n
	}
	targets := make(map[int][]int, len(out))
	for at, to := range out {
		slices.SortFunc(to, comparePositions)
		to = slices.Compact(to)
		numbers := make([]int, len(to))
		for i, documentPointer := range to {
			numbers[i] = number(documentPointer)
		}
		targets[number(at)] = numbers
	}
	edges := make([][]int, len(nodes))
	for n, numbers := range targets {
		edges[n] = numbers
	}
	return nodes, edges
}

// reachWalk walks a reach graph from origins (from) and answers, of the last
// walk, whether another origin reached a resource (reachedByAnother). The next
// walk empties what the last touched, and only that, so a walk for each of
// many names costs what its own steps do. It holds the origins met at each
// resource by the resource's number.
type reachWalk struct {
	graph reach
	held  []heldOrigins
	queue []reachVisit
}

// reachVisit is a resource a walk reached, and the origin it carried there,
// each by its number.
type reachVisit struct{ at, origin int }

// newReachWalk returns a walk of graph that has walked from no origin.
func newReachWalk(graph reach) *reachWalk {
	return &reachWalk{graph: graph, held: make([]heldOrigins, len(graph.nodes))}
}

// from walks the graph from origins, resources, forgetting the last walk.
// Each resource keeps at most two distinct origins, which is enough to tell
// one other than itself, so each edge is walked at most twice for each
// resource it leaves, and each walk of one is a step of the binding's budget:
// past it, the walk stops short and the budget says so. A graph not known is
// not walked, and an origin no edge leaves or lands on reaches nothing.
func (w *reachWalk) from(origins []DocumentPointer) {
	for _, visit := range w.queue {
		w.held[visit.at] = heldOrigins{}
	}
	w.queue = w.queue[:0]
	if !w.graph.known {
		// What no verdict rests on, as it is not known, is not walked.
		return
	}
	for _, documentPointer := range origins {
		if n, linked := w.graph.nodes[documentPointer]; linked {
			w.add(n, n)
		}
	}
	for taken := 0; taken < len(w.queue) && !w.graph.work.over(); taken++ {
		visit := w.queue[taken]
		for _, to := range w.graph.edges[visit.at] {
			if !w.graph.work.spend(1) {
				break
			}
			w.add(to, visit.origin)
		}
	}
}

// add holds origin at the resource at and queues the visit, unless at holds
// origin or two origins already. Every resource held is queued, so the queue
// names what the next walk empties.
func (w *reachWalk) add(at, origin int) {
	if grown, added := w.held[at].with(origin); added {
		w.held[at] = grown
		w.queue = append(w.queue, reachVisit{at: at, origin: origin})
	}
}

// reachedByAnother reports whether the last walk reached resource from an
// origin other than resource itself. A resource no edge lands on is reached
// by none.
func (w *reachWalk) reachedByAnother(resource DocumentPointer) bool {
	n, linked := w.graph.nodes[resource]
	return linked && w.held[n].other(n)
}

// heldOrigins are the distinct origins a reachWalk met at a resource, by
// number, at most two, in the order it met them.
type heldOrigins struct {
	first, second, count int
}

// with returns held with origin added, and whether it was added: it is not
// where held already has two origins, or has origin.
func (held heldOrigins) with(origin int) (heldOrigins, bool) {
	switch {
	case held.count == 0:
		held.first = origin
	case held.count == 1 && held.first != origin:
		held.second = origin
	default:
		return held, false
	}
	held.count++
	return held, true
}

// other reports whether held has an origin other than resource.
func (held heldOrigins) other(resource int) bool {
	return held.count > 0 && held.first != resource || held.count > 1 && held.second != resource
}

// sharedNames returns each $dynamicAnchor name more than one document
// declares, sorted, each with the documents declaring it: a reference to a
// name one document alone declares needs no walk.
func sharedNames(ids *identifiers) map[string][]dynamicKey {
	out := map[string][]dynamicKey{}
	for dynamicKey := range ids.dynamic {
		out[dynamicKey.name] = append(out[dynamicKey.name], dynamicKey)
	}
	for name, keys := range out {
		if len(keys) < 2 {
			delete(out, name)
			continue
		}
		slices.SortFunc(keys, func(dynamicKeyValue, otherDynamicKey dynamicKey) int {
			return int(dynamicKeyValue.doc) - int(otherDynamicKey.doc)
		})
	}
	return out
}

// dynamicReach is, for each document's declarations of a name several
// documents declare, whether a resource of another document declaring the
// name reaches the resource holding the first (by), and where that is not
// known: the walk was cut, or a declaration's resource was not placed.
type dynamicReach struct {
	by      map[dynamicKey]bool
	unknown map[dynamicKey]bool
}

// dynamicReachOf walks reachValue once for each name shared declares, its
// declaring resources the origins, in name order, so where the budget runs out
// depends on no order of reading (JSON Schema 2020-12 §8.2.3.2: the outermost
// resource of the dynamic scope declaring the name wins). Once the graph is not
// known, the budget is spent or the binding's context is done, nothing more is
// known.
func dynamicReachOf(ids *identifiers, b *bases, reachValue reach, shared map[string][]dynamicKey) dynamicReach {
	out := dynamicReach{by: map[dynamicKey]bool{}, unknown: map[dynamicKey]bool{}}
	stopped := !reachValue.known
	place := func(documentPointer DocumentPointer) (DocumentPointer, bool) {
		if stopped = stopped || reachValue.work.over(); stopped {
			return DocumentPointer{}, false
		}
		res, placed := b.holding(documentPointer)
		return res.root, placed
	}
	walk := newReachWalk(reachValue)
	for _, name := range slices.Sorted(maps.Keys(shared)) {
		keys := shared[name]
		first := map[dynamicKey]DocumentPointer{}
		var origins []DocumentPointer
		known := true
		for _, dynamicKey := range keys {
			site := slices.MinFunc(ids.dynamic[dynamicKey], comparePositions)
			for _, at := range ids.dynamic[dynamicKey] {
				root, placed := place(at)
				known = known && placed
				origins = append(origins, root)
				if at == site {
					first[dynamicKey] = root
				}
			}
		}
		if stopped {
			origins = nil
		}
		walk.from(origins)
		for _, dynamicKey := range keys {
			out.by[dynamicKey], out.unknown[dynamicKey] = walk.reachedByAnother(first[dynamicKey]), !known
		}
	}
	return out
}

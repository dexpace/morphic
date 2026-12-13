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
	index map[DocumentPointer]uint32
	work  *work
	out   [][]uint32
	known bool
}

// reacherSlot holds the first origin ID reaching a resource in generation and
// how many distinct origins, up to two, reached it. It holds no pointers so
// the garbage collector skips the slice.
type reacherSlot struct {
	generation uint32
	first      uint32
	count      uint8
}

// reachVisit is one queued pair of a resource ID and an origin ID reaching it.
type reachVisit struct {
	at     uint32
	origin uint32
}

// reachWalk holds the reusable pointer-free scratch buffers for walking a reach
// graph across one or more origin sets.
type reachWalk struct {
	held       []reacherSlot
	queue      []reachVisit
	generation uint32
}

// newReachWalk allocates scratch buffers sized to graph's resources.
func newReachWalk(graph reach) reachWalk {
	return reachWalk{held: make([]reacherSlot, len(graph.out))}
}

// add records origin as reaching at in the current generation, up to two
// distinct origins per resource, and queues the pair when newly recorded.
func (w *reachWalk) add(at, origin uint32) {
	slot := &w.held[at]
	if slot.generation != w.generation {
		slot.generation = w.generation
		slot.first = origin
		slot.count = 1
		w.queue = append(w.queue, reachVisit{at: at, origin: origin})
		return
	}
	if slot.count == 1 && slot.first != origin {
		slot.count = 2
		w.queue = append(w.queue, reachVisit{at: at, origin: origin})
	}
}

// walk runs one breadth-first walk of graph from origins, keeping at most two
// distinct origins per resource and charging each edge step to graph's budget.
// A graph not known is not walked.
func (w *reachWalk) walk(graph reach, origins []DocumentPointer) {
	w.generation++
	if w.generation == 0 {
		clear(w.held)
		w.generation = 1
	}
	w.queue = w.queue[:0]
	if !graph.known {
		return
	}
	for _, origin := range origins {
		if id, ok := graph.index[origin]; ok {
			w.add(id, id)
		}
	}
	for head := 0; head < len(w.queue) && !graph.work.over(); head++ {
		visit := w.queue[head]
		for _, next := range graph.out[visit.at] {
			if !graph.work.spend(1) {
				break
			}
			w.add(next, visit.origin)
		}
	}
}

// reached reports whether the last walk reached resource from an origin other
// than itself.
func (w *reachWalk) reached(graph reach, resource DocumentPointer) bool {
	id, ok := graph.index[resource]
	if !ok {
		return false
	}
	slot := w.held[id]
	return slot.generation == w.generation && (slot.first != id || slot.count == 2)
}

// reachBuilder collects resource edges into a dense uint32 adjacency list
// while tracking whether every endpoint was placed within the budget.
type reachBuilder struct {
	index map[DocumentPointer]uint32
	bases *bases
	work  *work
	nodes []DocumentPointer
	out   [][]uint32
	known bool
	cut   bool
}

// intern returns the dense uint32 ID for documentPointer, assigning one if new.
func (b *reachBuilder) intern(documentPointer DocumentPointer) uint32 {
	if id, ok := b.index[documentPointer]; ok {
		return id
	}
	id := uint32(len(b.nodes))
	b.index[documentPointer] = id
	b.nodes = append(b.nodes, documentPointer)
	b.out = append(b.out, nil)
	return id
}

// place resolves documentPointer to its enclosing resource root unless cut.
func (b *reachBuilder) place(documentPointer DocumentPointer) DocumentPointer {
	if b.cut = b.cut || b.work.over(); b.cut {
		return DocumentPointer{}
	}
	in, placed := b.bases.holding(documentPointer)
	b.known = b.known && placed
	return in.root
}

// link adds a directed edge between the resources holding from and to.
func (b *reachBuilder) link(from, to DocumentPointer) {
	inFrom, inTo := b.place(from), b.place(to)
	b.known = b.known && !b.cut
	if !b.cut && inFrom != inTo {
		fromID, toID := b.intern(inFrom), b.intern(inTo)
		b.out[fromID] = append(b.out[fromID], toID)
	}
}

// reachOf builds the graph over what the pass b settled into
// referenceTargetTable, placing each position through referenceTargetTable's
// bases, in the order referenceTargetTable lists them, so where the budget runs
// out depends on no order of reading. Past the budget, or once the binding's
// context is done, it links nothing more and is not known.
func reachOf(b *binder, referenceTargetTable *ReferenceTargetTable) reach {
	builder := reachBuilder{
		index: map[DocumentPointer]uint32{},
		bases: referenceTargetTable.bases,
		work:  b.work,
		known: true,
	}
	for _, res := range b.ids.resources {
		if res.root.Pointer != "" && b.docs.reached[res.root.Doc] {
			builder.link(DocumentPointer{Doc: res.root.Doc, Pointer: res.root.Pointer.Parent()}, res.root)
		}
	}
	for _, referenceSite := range referenceTargetTable.entryList {
		if referenceSite.Hop.Status == Resolved {
			builder.link(referenceSite.Site, referenceSite.Hop.Target)
		}
	}
	for _, mappingKey := range slices.SortedFunc(maps.Keys(referenceTargetTable.mappings), mappingOrder(b.docs)) {
		if mapping := referenceTargetTable.mappings[mappingKey]; mapping.Hop.Status == Resolved {
			builder.link(mapping.At, mapping.Hop.Target)
		}
	}
	for id, targets := range builder.out {
		slices.SortFunc(targets, func(left, right uint32) int {
			return comparePositions(builder.nodes[left], builder.nodes[right])
		})
		builder.out[id] = slices.Compact(targets)
	}
	return reach{out: builder.out, index: builder.index, work: b.work, known: builder.known}
}

// reachers returns whether a resource is reached by an origin other than
// itself, along the graph's edges, origins being resources. Each resource
// keeps at most two distinct origins, which is enough to tell one other than
// itself, so each edge is walked at most twice for each resource it leaves,
// and each walk is a step of the binding's budget: past it, the walk stops
// short and the budget says so. A graph not known is not walked.
func (r reach) reachers(origins []DocumentPointer) func(resource DocumentPointer) bool {
	walk := newReachWalk(r)
	walk.walk(r, origins)
	return func(resource DocumentPointer) bool {
		return walk.reached(r, resource)
	}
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
	if len(shared) == 0 {
		return dynamicReach{}
	}
	out := dynamicReach{
		by:      make(map[dynamicKey]bool, len(shared)*2),
		unknown: make(map[dynamicKey]bool, len(shared)*2),
	}
	walk := newReachWalk(reachValue)
	stopped := !reachValue.known
	place := func(documentPointer DocumentPointer) (DocumentPointer, bool) {
		if stopped = stopped || reachValue.work.over(); stopped {
			return DocumentPointer{}, false
		}
		res, placed := b.holding(documentPointer)
		return res.root, placed
	}
	var first, origins []DocumentPointer
	for _, name := range slices.Sorted(maps.Keys(shared)) {
		keys := shared[name]
		first, origins = first[:0], origins[:0]
		known := true
		for _, dynamicKey := range keys {
			site := slices.MinFunc(ids.dynamic[dynamicKey], comparePositions)
			var firstRoot DocumentPointer
			for _, at := range ids.dynamic[dynamicKey] {
				root, placed := place(at)
				known = known && placed
				origins = append(origins, root)
				if at == site {
					firstRoot = root
				}
			}
			first = append(first, firstRoot)
		}
		if stopped {
			origins = origins[:0]
		}
		walk.walk(reachValue, origins)
		for i, dynamicKey := range keys {
			out.by[dynamicKey], out.unknown[dynamicKey] = walk.reached(reachValue, first[i]), !known
		}
	}
	return out
}

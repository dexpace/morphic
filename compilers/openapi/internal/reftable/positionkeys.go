// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
)

// positionKeys writes the bytes a position sorts by as a table reads it
// (compareNamed): the rank of its document, the source's first and any
// other's by its name, then its pointer's sort key
// (provenance.AppendPointerSortKey) and a 0x00, below the first byte of any
// token's key, so what a key writes after a position is read only where the
// positions are alike.
type positionKeys struct {
	// ranks is each document's rank, by DocID, and pointers each pointer's
	// key, written once a table.
	ranks    []uint64
	pointers *pointerKeys
}

// pointerKeys is the sort key of each pointer a table sorts a position at
// (provenance.AppendPointerSortKey), written once into written and found by
// its span, so a position several sorts order is keyed once. Nothing guards
// it, as the table is read on one goroutine.
type pointerKeys struct {
	written []byte
	spans   map[jsontext.Pointer][2]int
}

// newPointerKeys is a pointerKeys holding no key yet.
func newPointerKeys() *pointerKeys { return &pointerKeys{spans: map[jsontext.Pointer][2]int{}} }

// of returns pointer's key, writing it the first time it is asked for. A key
// returned before is not written to again, though written may move.
func (cache *pointerKeys) of(pointer jsontext.Pointer) []byte {
	span, written := cache.spans[pointer]
	if !written {
		start := len(cache.written)
		cache.written = provenance.AppendPointerSortKey(cache.written, pointer)
		span = [2]int{start, len(cache.written)}
		cache.spans[pointer] = span
	}
	return cache.written[span[0]:span[1]]
}

// positionKeysOf returns the keys of positions in the documents d holds now.
func positionKeysOf(d *docs) positionKeys {
	return newPositionKeys(len(d.list), d.name, d.sortKeys)
}

// SortPositions sorts positions as referenceTargetTable reads them
// (PositionOrder), writing each one's key once a table.
func SortPositions(referenceTargetTable *ReferenceTargetTable, positions []DocumentPointer) {
	keys := newPositionKeys(len(referenceTargetTable.docs), func(id DocID) string { return referenceTargetTable.docs[id].Name },
		referenceTargetTable.sortKeys)
	sortByKeys(positions, keys.append)
}

// newPositionKeys returns the keys of positions in documents DocIDs below
// count name, each named by name, their pointers' read from pointers. Two
// documents are never named alike, as a table opens each name once.
func newPositionKeys(count int, name func(DocID) string, pointers *pointerKeys) positionKeys {
	others := make([]DocID, 0, count)
	for id := range count {
		if DocID(id) != Source {
			others = append(others, DocID(id))
		}
	}
	slices.SortFunc(others, func(a, b DocID) int { return cmp.Compare(name(a), name(b)) })
	ranks := make([]uint64, count)
	for rank, id := range others {
		ranks[id] = uint64(rank) + 1
	}
	return positionKeys{ranks: ranks, pointers: pointers}
}

// append appends to key the key of documentPointer.
func (keys positionKeys) append(key []byte, documentPointer DocumentPointer) []byte {
	key = binary.BigEndian.AppendUint64(key, keys.ranks[documentPointer.Doc])
	return append(append(key, keys.pointers.of(documentPointer.Pointer)...), 0)
}

// appendObject appends to key the key of the reference object of kind at at:
// its position's, then its kind's, as reference objects sort.
func (keys positionKeys) appendObject(key []byte, at DocumentPointer, kind RefKind) []byte {
	return append(keys.append(key, at), byte(kind))
}

// appendReference appends to key the key of reference's object (appendObject).
func (keys positionKeys) appendReference(key []byte, reference Reference) []byte {
	return keys.appendObject(key, reference.Site, reference.Kind)
}

// keyedItem is an item of a sort beside the key it sorts by.
type keyedItem[T any] struct {
	key  []byte
	item T
}

// sortByKeys sorts items by the bytes keyOf appends for each, written once an
// item, so a sort compares bytes where reading two positions at every
// comparison costs their tokens. Items with alike keys keep no order between
// them, as slices.SortFunc keeps none.
func sortByKeys[T any](items []T, keyOf func(key []byte, item T) []byte) {
	if len(items) < 2 {
		return
	}
	ends := make([]int, len(items))
	var written []byte
	for i, item := range items {
		written = keyOf(written, item)
		ends[i] = len(written)
	}
	keyed := make([]keyedItem[T], len(items))
	start := 0
	for i, item := range items {
		keyed[i] = keyedItem[T]{key: written[start:ends[i]], item: item}
		start = ends[i]
	}
	slices.SortFunc(keyed, func(a, b keyedItem[T]) int { return bytes.Compare(a.key, b.key) })
	for i := range keyed {
		items[i] = keyed[i].item
	}
}

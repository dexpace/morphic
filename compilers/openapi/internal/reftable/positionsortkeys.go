// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
)

// positionSortKeyWriter writes the bytes a position sorts by as compareNamed
// orders it: its document's rank, the source first and others by name, then
// jsonpointer.AppendPointerSortKey and a 0x00, below any token's first byte, so
// bytes written after a position count only where positions are alike.
type positionSortKeyWriter struct {
	// ranks is each document's rank, by DocID.
	ranks []uint64
}

// positionSortKeyWriterOf returns the key writer of the documents docs holds
// now, reusing its cached ranks while no new document has opened.
func positionSortKeyWriterOf(docs *documentSet) positionSortKeyWriter {
	if len(docs.sortKeys.ranks) != docs.count() {
		docs.sortKeys = newPositionSortKeyWriter(docs.count(), docs.name)
	}
	return docs.sortKeys
}

// sortByPositionKeys sorts items using docs's cached position sort keys when
// cached ranks are current or items is at least as large as the open document
// set; otherwise it falls back to compare so incremental single-document opens
// do not re-rank every open document on each small round.
func sortByPositionKeys[T any](docs *documentSet, items []T,
	keyOf func(keys positionSortKeyWriter, key []byte, item T) []byte,
	compare func(a, b T) int,
) {
	if len(items) < 2 {
		return
	}
	if len(docs.sortKeys.ranks) != docs.count() && len(items) < docs.count() {
		slices.SortFunc(items, compare)
		return
	}
	keys := positionSortKeyWriterOf(docs)
	sortByKeys(items, func(key []byte, item T) []byte { return keyOf(keys, key, item) })
}

// SortPositions sorts positions as PositionOrder(referenceTargetTable) orders
// them, writing each one's key once.
func SortPositions(referenceTargetTable *ReferenceTargetTable, positions []DocumentPointer) {
	if len(positions) < 2 {
		return
	}
	keys := newPositionSortKeyWriter(referenceTargetTable.DocumentCount(), func(id DocID) string { return referenceTargetTable.Document(id).Name })
	sortByKeys(positions, keys.append)
}

// newPositionSortKeyWriter returns the key writer of the documents DocIDs below
// count name. Two documents are never named alike, as a table opens each name
// once.
func newPositionSortKeyWriter(count int, name func(DocID) string) positionSortKeyWriter {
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
	return positionSortKeyWriter{ranks: ranks}
}

// append appends to key the key of documentPointer.
func (keys positionSortKeyWriter) append(key []byte, documentPointer DocumentPointer) []byte {
	key = binary.BigEndian.AppendUint64(key, keys.ranks[documentPointer.Doc])
	return append(jsonpointer.AppendPointerSortKey(key, documentPointer.Pointer), 0)
}

// appendObject appends to key the key of the reference object of kind at site:
// its position's, then its kind's, as reference objects sort.
func (keys positionSortKeyWriter) appendObject(key []byte, site DocumentPointer, kind RefKind) []byte {
	return append(keys.append(key, site), byte(kind))
}

// appendReference appends to key the key of reference's object (appendObject).
func (keys positionSortKeyWriter) appendReference(key []byte, reference ObjectRef) []byte {
	return keys.appendObject(key, reference.Site, reference.Kind)
}

// keyedItem is an item of a sort beside the key it sorts by.
type keyedItem[T any] struct {
	key  []byte
	item T
}

// sortByKeys sorts items by the bytes keyOf appends for each, written once an
// item rather than read from two positions at every comparison. It is not
// stable.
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

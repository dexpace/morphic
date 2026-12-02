// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
)

// positionSortKeyWriter writes the bytes a position sorts by as a table reads it
// (compareNamed): the rank of its document, the source's first and any
// other's by its name, then its pointer's sort key
// (provenance.AppendPointerSortKey) and a 0x00, below the first byte of any
// token's key, so what a key writes after a position is read only where the
// positions are alike.
type positionSortKeyWriter struct {
	// ranks is each document's rank, by DocID.
	ranks []uint64
}

// positionSortKeyWriterOf returns the keys of positions in the documents d holds now.
func positionSortKeyWriterOf(docs *docs) positionSortKeyWriter {
	return newPositionSortKeyWriter(len(docs.list), docs.name)
}

// SortPositions sorts positions as referenceTargetTable reads them
// (PositionOrder), writing each one's key once a sort.
func SortPositions(referenceTargetTable *ReferenceTargetTable, positions []DocumentPointer) {
	keys := newPositionSortKeyWriter(len(referenceTargetTable.docs), func(id DocID) string { return referenceTargetTable.docs[id].Name })
	sortByKeys(positions, keys.append)
}

// newPositionSortKeyWriter returns the keys of positions in documents DocIDs below
// count name, each named by name. Two documents are never named alike, as a
// table opens each name once.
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
	return append(provenance.AppendPointerSortKey(key, documentPointer.Pointer), 0)
}

// appendObject appends to key the key of the reference object of kind at at:
// its position's, then its kind's, as reference objects sort.
func (keys positionSortKeyWriter) appendObject(key []byte, at DocumentPointer, kind RefKind) []byte {
	return append(keys.append(key, at), byte(kind))
}

// appendReference appends to key the key of reference's object (appendObject).
func (keys positionSortKeyWriter) appendReference(key []byte, reference Reference) []byte {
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

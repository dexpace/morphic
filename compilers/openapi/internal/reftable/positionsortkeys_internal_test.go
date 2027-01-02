// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"
)

// TestSortByKeys_SortsReferenceObjectsByPositionAndThenKind pins the order of
// reference objects sorted by their keys (positionSortKeyWriter.appendObject):
// by position, as written, an object before one beneath its position whatever
// its kind, and of one position by kind.
func TestSortByKeys_SortsReferenceObjectsByPositionAndThenKind(t *testing.T) {
	t.Parallel()
	at := func(pointer string, kind RefKind) ObjectRef {
		return ObjectRef{Site: DocumentPointer{Doc: Source, Pointer: jsontext.Pointer(pointer)}, Kind: kind}
	}
	for name, want := range map[string][]ObjectRef{
		"an object before one beneath its position": {at("/P", RefResponse), at("/P/0", RefPathItem), at("/P/x", RefPathItem)},
		"of one position, by kind":                  {at("/P", RefParameter), at("/P", RefResponse)},
	} {
		keys := newPositionSortKeyWriter(1, func(DocID) string { return "" })
		got := make([]ObjectRef, len(want))
		for i := range want {
			got[i] = want[len(want)-1-i]
		}

		sortByKeys(got, keys.appendReference)

		assert.Equal(t, want, got, name)
	}
}

// TestSortByPositionKeys_MatchesCompareAndCachesRanks pins sortByPositionKeys
// across short slices, stale incremental small batches, and full batches that
// populate and reuse documentSet.sortKeys, as well as SortPositions on short
// slices and ReferencedDocument.Patterns.
func TestSortByPositionKeys_MatchesCompareAndCachesRanks(t *testing.T) {
	t.Parallel()
	var nilTable *ReferenceTargetTable
	var single []DocumentPointer
	SortPositions(nilTable, single)
	assert.Empty(t, single)

	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("openapi: 3.1.0\ncomponents:\n  schemas:\n    A:\n      type: string\n      pattern: '^z$'\n    B:\n      type: object\n      patternProperties:\n        '^a$': {type: string}\n        '^z$': {type: integer}\n"), &root))
	docs := newDocs(&root, Config{Self: "root.yaml"}, &workBudget{})
	docs.list = append(docs.list,
		&loadedDocument{name: "c.yaml"},
		&loadedDocument{name: "a.yaml"},
		&loadedDocument{name: "b.yaml"},
	)
	// Small batch (< docs.count()) with stale sortKeys takes the direct compare path without populating sortKeys.
	small := []DocumentPointer{{Doc: 1, Pointer: "/x"}, {Doc: 2, Pointer: "/a"}}
	sortByPositionKeys(docs, small, positionSortKeyWriter.append, docs.compare)
	assert.Equal(t, []DocumentPointer{{Doc: 2, Pointer: "/a"}, {Doc: 1, Pointer: "/x"}}, small)
	smallObjs := []objectKey{{at: DocumentPointer{Doc: 1, Pointer: "/x"}, kind: RefResponse}, {at: DocumentPointer{Doc: 2, Pointer: "/a"}, kind: RefParameter}}
	sortByPositionKeys(docs, smallObjs, func(keys positionSortKeyWriter, key []byte, entry objectKey) []byte {
		return keys.appendObject(key, entry.at, entry.kind)
	}, (&objects{res: &resolver{docs: docs}}).compareKey)
	assert.Empty(t, cmp.Diff(
		[]objectKey{{at: DocumentPointer{Doc: 2, Pointer: "/a"}, kind: RefParameter}, {at: DocumentPointer{Doc: 1, Pointer: "/x"}, kind: RefResponse}},
		smallObjs, cmp.AllowUnexported(objectKey{})), "small objects (-want +got)")
	assert.Empty(t, docs.sortKeys.ranks, "small stale batch does not rebuild full document rank table")

	// Batch of size >= docs.count() populates sortKeys and subsequent calls reuse it.
	full := []DocumentPointer{
		{Doc: 1, Pointer: "/z"},
		{Doc: 3, Pointer: "/m"},
		{Doc: 2, Pointer: "/a"},
		{Doc: Source, Pointer: "/s"},
	}
	sortByPositionKeys(docs, full, positionSortKeyWriter.append, docs.compare)
	assert.Equal(t, []DocumentPointer{
		{Doc: Source, Pointer: "/s"},
		{Doc: 2, Pointer: "/a"},
		{Doc: 3, Pointer: "/m"},
		{Doc: 1, Pointer: "/z"},
	}, full)
	assert.Len(t, docs.sortKeys.ranks, docs.count())

	bound := Build(t.Context(), docs.list[0].root, Config{Self: "root.yaml"})
	assert.Equal(t, []string{"^a$", "^z$"}, bound.Document(Source).Patterns)
}

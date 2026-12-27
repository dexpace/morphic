// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
)

// spelled is the namedEntry of a name the source spells as its words.
func spelled(words string) namedEntry { return namedEntry{words: words, source: words} }

// TestNameReader_PlacesANameByItselfWhereOnlyItsHashAgrees places names under
// one hash, which no two different names share in a run, so the sets that
// only a hash collision makes are held here rather than through NameCollisions.
func TestNameReader_PlacesANameByItselfWhereOnlyItsHashAgrees(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name                  string
		by                    comparison
		entries               []namedEntry
		wantLater, wantShared []int
	}{
		{"words as they are", byWords,
			[]namedEntry{spelled("pet"), spelled("set_up"), spelled("setup"), spelled("pet"), spelled("set_up")},
			[]int{3, 4, -1, -1, -1}, []int{0, 1}},
		{"words joined", byJoinedWords,
			[]namedEntry{spelled("pet"), spelled("set_up"), spelled("setup"), spelled("pet"), spelled("pets")},
			[]int{3, 2, -1, -1, -1}, []int{1, 0}},
		{"a spelling with no word character, as written and apart from one a hint gives words", byJoinedWords,
			[]namedEntry{{source: "_-"}, {source: "-"}, {words: "minus", source: "-"}, {source: "-"}},
			[]int{-1, 3, -1, -1}, []int{1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			count := len(tt.entries)
			nameReader := nameReader{entries: tt.entries, later: make([]int, count), last: make([]int, count), other: make([]int, count)}
			seen := map[uint64]int{}
			for i := range tt.entries {
				nameReader.later[i] = -1
				nameReader.place(tt.by, seen, 7, i)
			}

			assert.Empty(t, cmp.Diff(tt.wantLater, nameReader.later), "each entry's next entry named alike (-want +got)")
			assert.Empty(t, cmp.Diff(tt.wantShared, nameReader.shared), "each set's first entry, by its second (-want +got)")
		})
	}
}

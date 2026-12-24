// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"maps"
	"slices"
	"strings"
)

// maxWalkDepth bounds the segments of a held or listed path (checkDepth), and
// so a walk under a directory, which says whether the run's prunes and
// removals empty it: a walk descends only the directories a removal reaches,
// each above a held or listed path.
const maxWalkDepth = 1024

// step3Tree is the root as step 3 of applying leaves it
// (docs/emitters/write-integrate.md#every-write-is-planned-before-the-verdict):
// each pruned file gone, and each directory a removal reaches gone where
// everything under it is. Nothing is read or written: every directory a
// removal can reach lies on a path planning already listed.
type step3Tree struct {
	// files holds each file a prune removes.
	files map[listedEntry]bool
	// reached holds each directory a removal going up reaches, or one it
	// removes at a dropped path, which goes where it holds nothing left.
	reached map[*listing]bool
	// emptied holds, for each directory walked, whether nothing under it
	// stays; one not walked is taken to hold something.
	emptied map[*listing]bool
}

// listedEntry is one entry of a listing.
type listedEntry struct {
	directory *listing
	index     int
}

// newStep3Tree derives the tree from the prunes and the dropped paths, and
// walks each directory a removal reaches and each at a write's path. A
// removal going up from a path passes over a directory already gone and ends
// at anything that is no directory, a file standing in a directory's place
// among them.
func newStep3Tree(view *snapshot, prunes, dropped, writes []string) *step3Tree {
	tree := &step3Tree{files: make(map[listedEntry]bool), reached: make(map[*listing]bool), emptied: make(map[*listing]bool)}
	for _, spelled := range prunes {
		pruned := view.resolve(spelled)
		if pruned.kind == kindFile {
			tree.files[listedEntry{directory: pruned.parent, index: pruned.index}] = true
		}
		tree.reachAbove(pruned)
	}
	for _, spelled := range dropped {
		removed := view.resolve(spelled)
		if removed.directory != nil {
			tree.reached[removed.directory] = true
		}
		tree.reachAbove(removed)
	}
	walked := slices.Collect(maps.Keys(tree.reached))
	for _, spelled := range writes {
		if directory := view.resolve(spelled).directory; directory != nil {
			walked = append(walked, directory)
		}
	}
	// Deepest first, so each directory reads whether the reached directories
	// it holds are emptied rather than walking them again.
	slices.SortFunc(walked, func(a, b *listing) int { return b.depth - a.depth })
	for _, directory := range walked {
		tree.walk(directory)
	}
	return tree
}

// reachAbove records each directory a removal going up from what a path
// resolved to reaches: passing over the directories gone, every directory the
// path's directories stand at. One going up ends at a file or a link above the
// path, and reaching past it changes nothing: the directory holding that entry
// is emptied only where a prune removes it, which reaches the directory too.
// The marking up stops at one already reached, whose own directories were
// reached with it.
func (t *step3Tree) reachAbove(resolved resolution) {
	for directory := resolved.parent; directory != nil && directory.parent != nil && !t.reached[directory]; directory = directory.parent {
		t.reached[directory] = true
	}
}

// walk records whether anything under the directory stays once step 3 has
// run: a file no prune removes, a link, a directory no removal reaches, or one
// a removal reaches that something under it keeps. It reads the directory's
// own listing alone, each reached directory under it walked before it, and
// stops at the first entry that stays.
func (t *step3Tree) walk(directory *listing) {
	if _, walked := t.emptied[directory]; walked {
		return
	}
	for index := range directory.entries {
		if !t.removed(directory, index) {
			t.emptied[directory] = false
			return
		}
	}
	t.emptied[directory] = true
}

// removed reports whether step 3 removes the entry at index of directory.
func (t *step3Tree) removed(directory *listing, index int) bool {
	if beneath := directory.beneath[index]; beneath != nil {
		return t.reached[beneath] && t.emptied[beneath]
	}
	return t.files[listedEntry{directory: directory, index: index}]
}

// judgeStep3Tree refuses each write the tree step 3 leaves stands in the way
// of: a directory holding anything at its path and a file where it needs a
// directory; and each held path, written or fresh, a directory stands beside
// under another spelling of it, or anything under another spelling of a
// directory it passes through.
func (j *judgement) judgeStep3Tree() {
	writes := slices.Sorted(maps.Keys(j.writes))
	tree := newStep3Tree(j.view, j.prunes, j.dropped, writes)
	for _, spelled := range writes {
		if written := j.view.resolve(spelled); tree.inWriteWay(written) {
			j.refuse(spelled, written.actual)
		}
	}
	for _, other := range j.otherSpellings {
		if !tree.removed(other.directory.parent, other.directory.index) {
			j.refuse(other.held, other.directory.actual)
		}
	}
	j.judgeDirectoriesAbove(tree)
}

// inWriteWay reports whether step 3 leaves what a write's path resolved to in
// the write's way: anything where the path needs a directory, or a directory
// holding anything at the path itself. A file there is the generation's own,
// and a link refused the path before.
func (t *step3Tree) inWriteWay(written resolution) bool {
	switch written.kind {
	case kindNone, kindFile:
		return false
	case kindDirectory:
		return !t.emptied[written.directory]
	default:
		return !t.removed(written.parent, written.index)
	}
}

// directoryAbove is a directory held paths pass through on the tree step 3
// leaves: its listing, nil where nothing it holds stays there, and the actual
// path of what is in the way of every path through it, "" for nothing.
type directoryAbove struct {
	listing  *listing
	inTheWay string
}

// judgeDirectoriesAbove refuses each held path where step 3 leaves anything
// under another spelling of a directory the path passes through: written
// there, a volume that ignores case would land under the old spelling. Held
// paths are walked in byte order, so the paths under one directory follow one
// another and each directory is judged once.
func (j *judgement) judgeDirectoriesAbove(tree *step3Tree) {
	top := directoryAbove{listing: j.view.root}
	var above []directoryAbove
	var previous string
	for _, spelled := range slices.Sorted(maps.Keys(j.held)) {
		segments := strings.Split(spelled, "/")
		above = above[:sharedDirectories(previous, spelled)]
		for _, segment := range segments[len(above) : len(segments)-1] {
			holder := top
			if len(above) > 0 {
				holder = above[len(above)-1]
			}
			above = append(above, tree.directoryBeneath(j.fold, holder, segment))
		}
		if len(above) > 0 && above[len(above)-1].inTheWay != "" {
			j.refuse(spelled, above[len(above)-1].inTheWay)
		}
		previous = spelled
	}
}

// sharedDirectories returns how many of the directories two paths pass
// through, from the root down, they share.
func sharedDirectories(one, other string) int {
	var shared int
	for index := 0; index < min(len(one), len(other)) && one[index] == other[index]; index++ {
		if one[index] == '/' {
			shared++
		}
	}
	return shared
}

// directoryBeneath returns the directory segment names in holder, judging
// every entry of holder that folds as it does and is not its own name.
func (t *step3Tree) directoryBeneath(fold segmentFolder, holder directoryAbove, segment string) directoryAbove {
	if holder.listing == nil || holder.inTheWay != "" {
		return holder
	}
	own, isListed := holder.listing.lookup(segment)
	isNamed := isListed && holder.listing.names(own, segment)
	for _, index := range holder.listing.byFold[fold(segment)] {
		if (!isNamed || index != own) && !t.removed(holder.listing, index) {
			return directoryAbove{inTheWay: join(holder.listing.actual, holder.listing.entries[index].name)}
		}
	}
	if !isListed || t.removed(holder.listing, own) {
		return directoryAbove{}
	}
	return directoryAbove{listing: holder.listing.beneath[own]}
}

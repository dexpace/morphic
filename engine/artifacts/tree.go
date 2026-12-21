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
	view *snapshot
	// files holds each actual file a prune removes.
	files map[string]bool
	// reached holds each actual directory a removal going up reaches, or one
	// it removes at a dropped path, which goes where it holds nothing left.
	reached map[string]bool
	// emptied holds, for each directory walked, whether nothing under it
	// stays; one not walked is taken to hold something.
	emptied map[string]bool
}

// newStep3Tree derives the tree from the prunes and the dropped paths, and
// walks each directory a removal reaches and each at a write's path. A
// removal going up from a path passes over a directory already gone and ends
// at anything that is no directory, a file standing in a directory's place
// among them.
func newStep3Tree(view *snapshot, prunes, dropped, writes []string) *step3Tree {
	tree := &step3Tree{view: view, files: make(map[string]bool), reached: make(map[string]bool), emptied: make(map[string]bool)}
	for _, spelled := range prunes {
		if met := view.resolve(spelled); met.kind == kindFile {
			tree.files[met.actual] = true
		}
		tree.reachAbove(spelled)
	}
	for _, spelled := range dropped {
		if met := view.resolve(spelled); met.kind == kindDirectory {
			tree.reached[met.actual] = true
		}
		tree.reachAbove(spelled)
	}
	walked := slices.Collect(maps.Keys(tree.reached))
	for _, spelled := range writes {
		if met := view.resolve(spelled); met.kind == kindDirectory {
			walked = append(walked, met.actual)
		}
	}
	// Deepest first, so each directory reads whether the reached directories
	// it holds are emptied rather than walking them again.
	slices.SortFunc(walked, func(one, other string) int {
		if depth := strings.Count(other, "/") - strings.Count(one, "/"); depth != 0 {
			return depth
		}
		return strings.Compare(one, other)
	})
	for _, directory := range walked {
		tree.walk(directory)
	}
	return tree
}

// reachAbove records each directory a removal going up from spelled reaches:
// passing over the directories gone and ending at a file or a link, it reaches
// every directory the path's directories stand at, none where one of them is
// no directory. One walk down finds them, and the marking up stops at one
// already reached, whose own directories were reached with it.
func (t *step3Tree) reachAbove(spelled string) {
	parent, _ := split(spelled)
	deepest, blocked := t.view.deepestDirectory(parent)
	if blocked {
		return
	}
	for directory := deepest; directory != "" && !t.reached[directory]; directory, _ = split(directory) {
		t.reached[directory] = true
	}
}

// walk records whether anything under the actual directory stays once step 3
// has run: a file no prune removes, a link, a directory no removal reaches,
// or one a removal reaches that something under it keeps. It reads the
// directory's own listing alone, each reached directory under it walked
// before it, and stops at the first entry that stays.
func (t *step3Tree) walk(directory string) {
	if _, walked := t.emptied[directory]; walked {
		return
	}
	for _, listed := range t.view.listings[directory].entries {
		actual := join(directory, listed.name)
		removed := listed.kind == kindFile && t.files[actual] ||
			listed.kind == kindDirectory && t.reached[actual] && t.emptied[actual]
		if !removed {
			t.emptied[directory] = false
			return
		}
	}
	t.emptied[directory] = true
}

// removed reports whether step 3 removes what was met.
func (t *step3Tree) removed(met resolution) bool {
	switch met.kind {
	case kindFile, kindFileAbove:
		return t.files[met.actual]
	case kindDirectory:
		return t.reached[met.actual] && t.emptied[met.actual]
	default:
		return false
	}
}

// resolve returns what stands at spelled once step 3 has run.
func (t *step3Tree) resolve(spelled string) resolution {
	met := t.view.resolve(spelled)
	if t.removed(met) {
		return resolution{kind: kindNone}
	}
	return met
}

// judgeStep3Tree refuses each write the tree step 3 leaves stands in the way
// of: a directory holding anything at its path, a file where it needs a
// directory, a directory at a dropped listed spelling of it, a directory
// under another spelling of it that nothing lists, and anything under another
// spelling of a directory it passes through.
func (j *judgement) judgeStep3Tree() {
	writes := slices.Sorted(maps.Keys(j.writes))
	tree := newStep3Tree(j.view, j.prunes, j.dropped, writes)
	for _, spelled := range writes {
		if inTheWay, blocked := j.inWriteWay(tree, spelled); blocked {
			j.refuse(spelled, inTheWay)
		}
	}
	for _, directory := range j.otherSpellings {
		if tree.resolve(directory.actual).kind == kindDirectory {
			j.refuse(directory.held, directory.actual)
		}
	}
	for _, spelled := range slices.Sorted(maps.Keys(j.held)) {
		if _, refused := j.refused[spelled]; refused {
			continue
		}
		if inTheWay, blocked := j.otherSpellingAbove(tree, spelled); blocked {
			j.refuse(spelled, inTheWay)
		}
	}
}

// inWriteWay returns the actual path of what step 3 leaves at a write's path,
// or at a dropped listed spelling of it, where it is in the write's way.
func (j *judgement) inWriteWay(tree *step3Tree, spelled string) (string, bool) {
	switch met := tree.resolve(spelled); met.kind {
	case kindDirectory:
		if !tree.emptied[met.actual] {
			return met.actual, true
		}
	case kindNone, kindFile:
	default:
		return met.actual, true
	}
	for _, other := range j.groups[foldPath(j.fold, spelled)] {
		if met := tree.resolve(other); other != spelled && j.listed[other] && met.kind == kindDirectory {
			return met.actual, true
		}
	}
	return "", false
}

// otherSpellingAbove returns the actual path of anything step 3 leaves under
// another spelling of a directory the held path passes through: written
// there, a volume that ignores case would land under the old spelling.
func (j *judgement) otherSpellingAbove(tree *step3Tree, spelled string) (string, bool) {
	directory := ""
	segments := strings.Split(spelled, "/")
	for _, segment := range segments[:len(segments)-1] {
		listed := j.view.listings[directory]
		for _, index := range listed.byFold[j.fold(segment)] {
			other := listed.entries[index]
			if !j.view.sameSegment(directory, other.name, segment) &&
				!tree.removed(resolution{actual: join(directory, other.name), kind: other.kind}) {
				return join(directory, other.name), true
			}
		}
		met, ok := j.view.lookup(directory, segment)
		if !ok || met.kind != kindDirectory {
			return "", false
		}
		actual := join(directory, met.name)
		if tree.removed(resolution{actual: actual, kind: kindDirectory}) {
			return "", false
		}
		directory = actual
	}
	return "", false
}

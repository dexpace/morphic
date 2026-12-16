// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// maxWalkDepth bounds a walk under a directory, which says whether the run's
// prunes and removals empty it.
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
func newStep3Tree(view *snapshot, prunes, dropped, writes []string) (*step3Tree, error) {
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
	slices.Sort(walked)
	for _, directory := range walked {
		if err := tree.walk(directory); err != nil {
			return nil, err
		}
	}
	return tree, nil
}

// reachAbove records each directory a removal going up from spelled reaches.
func (t *step3Tree) reachAbove(spelled string) {
	for directory, _ := split(spelled); directory != ""; directory, _ = split(directory) {
		met := t.view.resolve(directory)
		switch met.kind {
		case kindDirectory:
			t.reached[met.actual] = true
		case kindNone:
		default:
			return
		}
	}
}

// walk records whether anything under the actual directory stays once step 3
// has run: a file no prune removes, a link, or a directory no removal
// reaches. It walks the directories a removal reaches on a stack of its own,
// stopping at the first entry that stays, and refuses a walk deeper than
// maxWalkDepth.
func (t *step3Tree) walk(directory string) error {
	type frame struct {
		directory string
		depth     int
	}
	stack := []frame{{directory: directory}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top.depth > maxWalkDepth {
			return fmt.Errorf("%.64q is more than %d directories deep under %.64q: %w",
				top.directory, maxWalkDepth, directory, errPastBounds)
		}
		for _, listed := range t.view.listings[top.directory].entries {
			actual := join(top.directory, listed.name)
			if listed.kind == kindFile && !t.files[actual] || listed.kind == kindDirectory && !t.reached[actual] ||
				listed.kind == kindLink {
				t.emptied[directory] = false
				return nil
			}
			if listed.kind == kindDirectory {
				stack = append(stack, frame{directory: actual, depth: top.depth + 1})
			}
		}
	}
	t.emptied[directory] = true
	return nil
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
func (j *judgement) judgeStep3Tree() error {
	writes := slices.Sorted(maps.Keys(j.writes))
	tree, err := newStep3Tree(j.view, j.prunes, j.dropped, writes)
	if err != nil {
		return err
	}
	for _, spelled := range writes {
		if j.inWriteWay(tree, spelled) {
			j.refused[spelled] = true
		}
	}
	for _, directory := range j.otherSpellings {
		if tree.resolve(directory.actual).kind == kindDirectory {
			j.refused[directory.held] = true
		}
	}
	for _, spelled := range slices.Sorted(maps.Keys(j.held)) {
		if !j.refused[spelled] && j.otherSpellingAbove(tree, spelled) {
			j.refused[spelled] = true
		}
	}
	return nil
}

// inWriteWay reports whether what step 3 leaves at a write's path, or at a
// dropped listed spelling of it, is in the write's way.
func (j *judgement) inWriteWay(tree *step3Tree, spelled string) bool {
	switch met := tree.resolve(spelled); met.kind {
	case kindDirectory:
		if !tree.emptied[met.actual] {
			return true
		}
	case kindNone, kindFile:
	default:
		return true
	}
	for _, other := range j.groups[j.foldPath(spelled)] {
		if other != spelled && j.listed[other] && tree.resolve(other).kind == kindDirectory {
			return true
		}
	}
	return false
}

// otherSpellingAbove reports whether anything step 3 leaves stands under another
// spelling of a directory the held path passes through: written there, a
// volume that ignores case would land under the old spelling.
func (j *judgement) otherSpellingAbove(tree *step3Tree, spelled string) bool {
	directory := ""
	segments := strings.Split(spelled, "/")
	for _, segment := range segments[:len(segments)-1] {
		listed := j.view.listings[directory]
		for _, index := range listed.byFold[j.fold(segment)] {
			other := listed.entries[index]
			if !j.view.sameSegment(directory, other.name, segment) &&
				!tree.removed(resolution{actual: join(directory, other.name), kind: other.kind}) {
				return true
			}
		}
		met, ok := j.view.lookup(directory, segment)
		if !ok || met.kind != kindDirectory {
			return false
		}
		actual := join(directory, met.name)
		if tree.removed(resolution{actual: actual, kind: kindDirectory}) {
			return false
		}
		directory = actual
	}
	return false
}

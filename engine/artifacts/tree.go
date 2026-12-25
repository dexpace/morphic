// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"maps"
	"slices"
	"strings"
)

// maxWalkDepth bounds the segments of a generated or tracked path
// (checkDepth), and so a walk under a directory, which says whether the run's
// prunes and removals empty it: a walk descends only the directories a removal
// reaches, each above a generated or tracked path.
const maxWalkDepth = 1024

// prunedTree is the root as applying prunes leaves it
// (docs/emitters/write-integrate.md#every-write-is-planned-before-the-verdict):
// each pruned file gone, and each directory a removal reaches gone where
// everything under it is. Nothing is read or written: every directory a
// removal can reach lies on a path planning already listed.
type prunedTree struct {
	// removedEntries holds each file a prune removes, and each entry a finding
	// names for its owner to move away, whatever it is.
	removedEntries map[listedEntry]bool
	// removalCandidates holds each directory a removal going up visits, or one
	// it removes at a dropped entry, which goes where it holds nothing left.
	removalCandidates map[*listing]bool
	// emptied holds, for each directory checked, whether nothing under it
	// stays; one not checked is taken to hold something.
	emptied map[*listing]bool
}

// listedEntry is one entry of a listing.
type listedEntry struct {
	directory *listing
	index     int
}

// newPrunedTree derives the tree from the removals, each a file prunes remove or
// what its owner is told to move away, and the droppedEntries, and checks each
// removal-candidate directory and each directory at a write's path. A removal
// going up from a path passes over a directory already gone and ends at anything
// that is no directory, a file in a directory's place among them.
func newPrunedTree(onDisk *snapshot, removals, droppedEntries, writes []string) *prunedTree {
	tree := &prunedTree{
		removedEntries:    make(map[listedEntry]bool),
		removalCandidates: make(map[*listing]bool),
		emptied:           make(map[*listing]bool),
	}
	for _, requestedPath := range removals {
		removed := onDisk.resolve(requestedPath)
		tree.removedEntries[listedEntry{directory: removed.parent, index: removed.index}] = true
		tree.markAncestors(removed)
	}
	for _, requestedPath := range droppedEntries {
		removed := onDisk.resolve(requestedPath)
		if removed.directory != nil {
			tree.removalCandidates[removed.directory] = true
		}
		tree.markAncestors(removed)
	}
	checked := slices.Collect(maps.Keys(tree.removalCandidates))
	for _, requestedPath := range writes {
		if directory := onDisk.resolve(requestedPath).directory; directory != nil {
			checked = append(checked, directory)
		}
	}
	// Deepest first, so each directory reads whether its candidate
	// subdirectories are emptied rather than checking them again.
	slices.SortFunc(checked, func(a, b *listing) int { return b.depth - a.depth })
	for _, directory := range checked {
		tree.checkEmptied(directory)
	}
	return tree
}

// markAncestors records each directory a removal going up from what a path
// resolved to visits: passing over the directories gone, every directory the
// path's directories exist at. One going up ends at a file or a symlink above
// the path, and going past it changes nothing: the directory holding that
// entry is emptied only where a prune removes it, which marks the directory
// too. Marking up stops at one already marked, whose own ancestors were marked
// with it.
func (t *prunedTree) markAncestors(resolved resolution) {
	for directory := resolved.parent; directory != nil && directory.parent != nil && !t.removalCandidates[directory]; directory = directory.parent {
		t.removalCandidates[directory] = true
	}
}

// checkEmptied records whether anything under the directory stays once prunes
// have run: a file no prune removes, a symlink, a directory not marked for
// removal, or a candidate directory that something under it keeps. It reads
// the directory's own listing alone, each candidate subdirectory checked before
// it, and stops at the first entry that stays.
func (t *prunedTree) checkEmptied(directory *listing) {
	if _, checked := t.emptied[directory]; checked {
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

// removed reports whether the entry at index of directory is gone once the
// prunes have run and its owner has moved away what the findings name.
func (t *prunedTree) removed(directory *listing, index int) bool {
	if t.removedEntries[listedEntry{directory: directory, index: index}] {
		return true
	}
	child := directory.subdirectories[index]
	return child != nil && t.removalCandidates[child] && t.emptied[child]
}

// emptyDirectories returns, by storedPath in byte order and each once, the
// directory at each of droppedEntries, or the deepest one above it where none is,
// that applying prunes leaves empty. Applying removes each with the ancestors
// that leaves empty: a path nothing is at names every directory it would pass
// through, and asking the volume for each costs the square of its depth.
func (t *prunedTree) emptyDirectories(onDisk *snapshot, droppedEntries []string) []string {
	var empty []string
	for _, requestedPath := range droppedEntries {
		at := onDisk.resolve(requestedPath)
		directory := at.directory
		if directory == nil {
			directory = at.parent
		}
		if t.removalCandidates[directory] && t.emptied[directory] {
			empty = append(empty, directory.storedPath)
		}
	}
	return sortedCopy(empty)
}

// reconcilePrunedTree refuses each write the post-prune tree blocks: a
// directory holding anything at its path and a file where it needs a
// directory; and each generated path, written or up to date, a colliding
// directory exists beside, or anything under a colliding ancestor directory. It
// then names the empty directories applying removes.
func (r *reconciler) reconcilePrunedTree() {
	writes := slices.Sorted(maps.Keys(r.writes))
	tree := r.prunedTree(writes)
	refusedBefore := len(r.refused)
	for _, requestedPath := range writes {
		if written := r.snapshot.resolve(requestedPath); tree.blocksWrite(written) {
			r.refuse(requestedPath, written.storedPath)
		}
	}
	for _, colliding := range r.collidingDirectories {
		if !tree.removed(colliding.directory.parent, colliding.directory.index) {
			r.refuse(colliding.generatedPath, colliding.directory.storedPath)
		}
	}
	if len(r.refused) > refusedBefore {
		tree = r.prunedTree(writes)
	}
	r.checkAncestorCollisions(tree)
	r.emptyDirectories = tree.emptyDirectories(r.snapshot, r.droppedEntries)
}

// prunedTree returns the tree the prunes leave once its owner has moved away
// what the findings so far name. A directory that alone keeps in the way of
// another path is no second finding: moving that is what lets both be written.
func (r *reconciler) prunedTree(writes []string) *prunedTree {
	removals := slices.Concat(r.prunes, slices.Collect(maps.Values(r.refused)), r.temporaryNamesInUse)
	return newPrunedTree(r.snapshot, removals, r.droppedEntries, writes)
}

// blocksWrite reports whether applying prunes leaves what a write's path
// resolved to blocking the write: anything where the path needs a directory,
// or a directory holding anything at the path itself. A file there is the
// generation's own, and a symlink refused the path before.
func (t *prunedTree) blocksWrite(written resolution) bool {
	switch written.kind {
	case kindNone, kindFile:
		return false
	case kindDirectory:
		return !t.emptied[written.directory]
	default:
		return !t.removed(written.parent, written.index)
	}
}

// ancestorDirectory is a directory generated paths pass through on the
// post-prune tree: its listing, nil where nothing it holds stays there, and
// the storedPath of what blocks every path through it, "" for nothing, beside
// which there is no listing.
type ancestorDirectory struct {
	listing      *listing
	blockingPath string
}

// checkAncestorCollisions refuses each generated path where applying prunes
// leaves anything under a colliding directory the path passes through: written
// there, a volume that ignores case would land under the colliding directory.
// Generated paths are walked in byte order, so paths under one directory
// follow one another and each directory is checked once.
func (r *reconciler) checkAncestorCollisions(tree *prunedTree) {
	top := ancestorDirectory{listing: r.snapshot.root}
	var above []ancestorDirectory
	var previous string
	for _, requestedPath := range slices.Sorted(maps.Keys(r.generated)) {
		segments := strings.Split(requestedPath, "/")
		above = above[:sharedDirectories(previous, requestedPath)]
		for _, segment := range segments[len(above) : len(segments)-1] {
			holder := top
			if len(above) > 0 {
				holder = above[len(above)-1]
			}
			above = append(above, tree.childDirectory(r.fold, holder, segment))
		}
		if len(above) > 0 && above[len(above)-1].blockingPath != "" {
			r.refuse(requestedPath, above[len(above)-1].blockingPath)
		}
		previous = requestedPath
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

// childDirectory returns the directory segment names in holder, checking every
// entry of holder that folds as it does and is not canonically equivalent.
func (t *prunedTree) childDirectory(fold segmentFolder, holder ancestorDirectory, segment string) ancestorDirectory {
	if holder.listing == nil {
		return holder
	}
	own, isListed := holder.listing.lookup(segment)
	equivalent := isListed && holder.listing.canonicallyEquivalent(own, segment)
	for _, index := range holder.listing.byFold[fold(segment)] {
		if (!equivalent || index != own) && !t.removed(holder.listing, index) {
			return ancestorDirectory{blockingPath: join(holder.listing.storedPath, holder.listing.entries[index].name)}
		}
	}
	if !isListed || t.removed(holder.listing, own) {
		return ancestorDirectory{}
	}
	return ancestorDirectory{listing: holder.listing.subdirectories[own]}
}

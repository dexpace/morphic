// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"maps"
	"slices"

	"github.com/dexpace/morphic/emitters"
)

// generatedArtifact is an artifact as the reconciler reads it: the digest its
// bytes take and the line its marker stands on.
type generatedArtifact struct {
	digest string
	header emitters.HeaderPlacement
}

// recordedDigests is what is recorded as the generation's at a tracked path:
// the digests either manifest records there, or any digest, at a temporary
// path a pending manifest records, since a killed write leaves bytes no record
// names.
type recordedDigests struct {
	digests   map[string]bool
	anyDigest bool
}

// recordedTemporaryOnly reports whether requestedPath is tracked only as a
// temporary path an earlier pending manifest records, with no generated
// artifact.
func recordedTemporaryOnly(generated map[string]generatedArtifact, recorded map[string]recordedDigests, requestedPath string) bool {
	_, isGenerated := generated[requestedPath]
	recordedAt := recorded[requestedPath]
	return !isGenerated && recordedAt.anyDigest && len(recordedAt.digests) == 0
}

// rewrites reports whether the plan writes requestedPath or finds it up to
// date, so what exists there once the run is cut is what planning read or the
// new artifact.
func (r *reconciler) rewrites(requestedPath string) bool {
	_, written := r.writes[requestedPath]
	return written || r.upToDate[requestedPath]
}

// holds reports whether digest is recorded as the generation's.
func (k recordedDigests) holds(digest string) bool { return k.anyDigest || k.digests[digest] }

// mergeRecordedDigests returns what is recorded of paths together, gathered
// into one set rather than a copy of what is recorded so far for each path,
// or, of one path alone, what is recorded of it.
func mergeRecordedDigests(recorded map[string]recordedDigests, paths []string) recordedDigests {
	if len(paths) == 1 {
		return recorded[paths[0]]
	}
	merged := recordedDigests{digests: make(map[string]bool)}
	for _, requestedPath := range paths {
		merged.anyDigest = merged.anyDigest || recorded[requestedPath].anyDigest
		maps.Copy(merged.digests, recorded[requestedPath].digests)
	}
	return merged
}

// observation is what existed at a path a decision turned on: its kind, and a
// file's digest, which applying reads again.
type observation struct {
	digest string
	kind   entryKind
}

// collidingDirectory is a directory existing under a colliding path of a
// generated path, tracked or not, reconciled on the post-prune tree.
type collidingDirectory struct {
	directory     resolution
	generatedPath string
}

// reconciler derives writes, prunes, edits and refusals over a snapshot of the
// root (docs/emitters/write-integrate.md#a-file-is-reconciled-by-its-digest).
// Its rules follow the model on GitHub #2247.
type reconciler struct {
	snapshot  *snapshot
	fold      segmentFolder
	generated map[string]generatedArtifact
	recorded  map[string]recordedDigests
	tracked   map[string]bool
	// recordedDigest holds the digest an edited tracked path keeps in the
	// manifest: the manifest's, else the least a pending manifest records.
	recordedDigest map[string]string

	nextManifestFiles map[string]string
	writes            map[string]string
	upToDate          map[string]bool
	// refused holds, for each generated path whose write is refused, the
	// storedPath of what blocks it, which a finding names.
	refused           map[string]string
	untrackedDigests  map[string]string
	prunedStoredPaths map[string]bool
	observed          map[string]observation
	prunes            []string
	droppedEntries    []string
	edited            []string
	// collidingDirectories holds each directory under a colliding path of a
	// generated path.
	collidingDirectories []collidingDirectory
}

// refuse refuses generatedPath's write for what exists at blockingPath, the
// first one met where several exist.
func (r *reconciler) refuse(generatedPath, blockingPath string) {
	if _, refused := r.refused[generatedPath]; !refused {
		r.refused[generatedPath] = blockingPath
	}
}

// read returns what exists at requestedPath and records it.
func (r *reconciler) read(requestedPath string) resolution {
	resolved := r.snapshot.resolve(requestedPath)
	seen := observation{kind: resolved.kind}
	if resolved.kind == kindFile {
		seen.digest = r.snapshot.files[resolved.storedPath].digest
	}
	r.observed[requestedPath] = seen
	return resolved
}

// write plans requestedPath's artifact written.
func (r *reconciler) write(requestedPath string) {
	r.writes[requestedPath] = r.generated[requestedPath].digest
	r.nextManifestFiles[requestedPath] = r.generated[requestedPath].digest
}

// markEdited leaves requestedPath as user-edited, reported, its manifest entry
// kept where a manifest records a digest for it.
func (r *reconciler) markEdited(requestedPath string) {
	r.edited = append(r.edited, requestedPath)
	if digest, ok := r.recordedDigest[requestedPath]; ok {
		r.nextManifestFiles[requestedPath] = digest
	}
}

// prune plans the file at storedPath removed under requestedPath, once
// whatever colliding paths resolve to it.
func (r *reconciler) prune(requestedPath, storedPath string) {
	if r.prunedStoredPaths[storedPath] {
		r.droppedEntries = append(r.droppedEntries, requestedPath)
		return
	}
	r.prunedStoredPaths[storedPath] = true
	r.prunes = append(r.prunes, requestedPath)
}

// reconcileFoldGroups gathers the generated and tracked paths, and what exists
// under colliding paths of a generated path that nothing tracks, into groups
// of paths folding alike, and reconciles each group in byte order of its fold.
func (r *reconciler) reconcileFoldGroups() {
	groups := make(map[string][]string, len(r.tracked)+len(r.generated))
	for requestedPath := range r.tracked {
		key := foldPath(r.fold, requestedPath)
		groups[key] = append(groups[key], requestedPath)
	}
	untracked := make(map[string]bool)
	for _, requestedPath := range slices.Sorted(maps.Keys(r.generated)) {
		key := foldPath(r.fold, requestedPath)
		if !r.tracked[requestedPath] {
			groups[key] = append(groups[key], requestedPath)
		}
		// The generated path is resolved once, not compared with each entry: a
		// listing can hold a million colliding names.
		own := r.snapshot.resolve(requestedPath)
		for _, found := range r.snapshot.entriesByFoldKey[key] {
			if r.tracked[found.storedPath] || own.canonicallyEquivalent && own.storedPath == found.storedPath {
				continue
			}
			groups[key] = append(groups[key], found.storedPath)
			untracked[found.storedPath] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		slices.Sort(groups[key])
		r.reconcileFoldGroup(groups[key], untracked)
	}
}

// reconcileFoldGroup reconciles the paths of one fold, in byte order: alone by
// the table where it is one path, and together otherwise, by what either
// manifest records of any of them. The generation holds one of them at most
// (emitters.CheckGeneration).
func (r *reconciler) reconcileFoldGroup(paths []string, untracked map[string]bool) {
	recorded := mergeRecordedDigests(r.recorded, paths)
	generatedIndex := slices.IndexFunc(paths, func(requestedPath string) bool {
		_, isGenerated := r.generated[requestedPath]
		return isGenerated
	})
	switch {
	case generatedIndex < 0:
		for _, requestedPath := range paths {
			r.reconcileOrphaned(requestedPath, recorded)
		}
	case len(paths) == 1:
		r.reconcileGenerated(paths[0], recorded)
	default:
		others := slices.Concat(paths[:generatedIndex], paths[generatedIndex+1:])
		r.reconcileCollisions(paths[generatedIndex], others, recorded, untracked)
	}
}

// reconcileGenerated reconciles a path the generation produces: the table's
// middle column. A directory and a file ancestor are reconciled on the
// post-prune tree.
func (r *reconciler) reconcileGenerated(requestedPath string, recorded recordedDigests) {
	artifact := r.generated[requestedPath]
	resolved := r.read(requestedPath)
	r.nextManifestFiles[requestedPath] = artifact.digest
	switch resolved.kind {
	case kindNone, kindDirectory, kindFileAncestor:
		r.write(requestedPath)
	case kindFile:
		file := r.snapshot.files[resolved.storedPath]
		switch {
		case file.digest == artifact.digest:
			r.upToDate[requestedPath] = true
		case recorded.holds(file.digest):
			r.write(requestedPath)
		case r.tracked[requestedPath]:
			r.markEdited(requestedPath)
		case artifact.header.Marked(file.head):
			r.write(requestedPath)
		default:
			r.refuse(requestedPath, resolved.storedPath)
		}
	default:
		r.refuse(requestedPath, resolved.storedPath)
	}
}

// reconcileOrphaned reconciles a tracked path the generation no longer
// produces: the table's right column. A symlink at or above it is user-owned,
// and so kept as edited.
func (r *reconciler) reconcileOrphaned(requestedPath string, recorded recordedDigests) {
	resolved := r.read(requestedPath)
	switch resolved.kind {
	case kindFile:
		if recorded.holds(r.snapshot.files[resolved.storedPath].digest) {
			r.prune(requestedPath, resolved.storedPath)
			return
		}
		r.markEdited(requestedPath)
	case kindOther, kindOtherAncestor:
		r.markEdited(requestedPath)
	default:
		r.droppedEntries = append(r.droppedEntries, requestedPath)
	}
}

// reconcileCollisions reconciles the colliding paths of one generated path,
// others being the rest. A file under any of the others is the generation's
// where its digest is up to date or recorded, or where it carries the marker
// and no tracked colliding path resolves to it. Any other file, or a symlink,
// refuses the write. Where one of the others holds a file, it is pruned and the
// generated path written, which holds the generated path's own file to the same
// rule; where none does, each path is reconciled by the table.
func (r *reconciler) reconcileCollisions(generatedPath string, others []string, recorded recordedDigests, untracked map[string]bool) {
	resolved := make(map[string]resolution, len(others)+1)
	trackedAt := make(map[string]bool)
	for _, requestedPath := range append([]string{generatedPath}, others...) {
		at := r.read(requestedPath)
		resolved[requestedPath] = at
		trackedAt[at.storedPath] = trackedAt[at.storedPath] || r.tracked[requestedPath]
	}
	blocks := func(requestedPath string) bool {
		at := resolved[requestedPath]
		return !mayReplace(r.snapshot.files, at, r.generated[generatedPath], recorded, trackedAt[at.storedPath])
	}
	if index := slices.IndexFunc(others, blocks); index >= 0 {
		r.refuse(generatedPath, resolved[others[index]].storedPath)
		return
	}
	// A colliding directory refuses the generated path where pruning leaves
	// it, whether the generated file is written or up to date: the manifest
	// drops that path, so the next run would refuse it as untracked.
	for _, requestedPath := range others {
		if at := resolved[requestedPath]; at.kind == kindDirectory {
			r.collidingDirectories = append(r.collidingDirectories, collidingDirectory{directory: at, generatedPath: generatedPath})
		}
	}
	if slices.ContainsFunc(others, func(requestedPath string) bool { return resolved[requestedPath].kind == kindFile }) {
		if blocks(generatedPath) {
			r.refuse(generatedPath, resolved[generatedPath].storedPath)
			return
		}
		r.pruneCollidingFiles(others, resolved)
		r.write(generatedPath)
		return
	}
	for _, requestedPath := range others {
		if !untracked[requestedPath] {
			r.reconcileOrphaned(requestedPath, recorded)
		}
	}
	r.reconcileGenerated(generatedPath, recorded)
}

// mayReplace reports whether what a colliding path of the generated artifact
// resolved to leaves the artifact's write free to replace it: a file of the
// generation's, or anything but a file, a symlink or one above the path.
// tracked says whether a tracked path resolves to the same stored entry.
func mayReplace(files map[string]fileRead, at resolution, artifact generatedArtifact, recorded recordedDigests, tracked bool) bool {
	switch at.kind {
	case kindOther, kindOtherAncestor:
		return false
	case kindFile:
		file := files[at.storedPath]
		return file.digest == artifact.digest || recorded.holds(file.digest) || !tracked && artifact.header.Marked(file.head)
	default:
		return true
	}
}

// pruneCollidingFiles prunes each file existing under the colliding paths,
// keeping the digest read at an untracked one, and drops each colliding entry.
func (r *reconciler) pruneCollidingFiles(others []string, resolved map[string]resolution) {
	for _, requestedPath := range others {
		at := resolved[requestedPath]
		if at.kind != kindFile {
			r.droppedEntries = append(r.droppedEntries, requestedPath)
			continue
		}
		if !r.tracked[requestedPath] {
			r.untrackedDigests[requestedPath] = r.snapshot.files[at.storedPath].digest
		}
		r.prune(requestedPath, at.storedPath)
	}
}

// removeEmptyCollidingDirectories plans removed each empty directory existing
// under a colliding path of a generated or tracked path, or of a directory one
// of those passes through: one a case-insensitive volume would resolve that
// path to.
func (r *reconciler) removeEmptyCollidingDirectories() {
	empty := emptyDirectoriesFound(r.snapshot)
	if len(empty) == 0 {
		return
	}
	paths := slices.Concat(slices.Collect(maps.Keys(r.generated)), slices.Collect(maps.Keys(r.tracked)))
	equivalent := canonicallyEquivalentDirectories(r.snapshot, r.fold, paths, empty)
	for _, key := range slices.Sorted(maps.Keys(empty)) {
		for _, storedPath := range empty[key] {
			if !equivalent[storedPath] {
				r.droppedEntries = append(r.droppedEntries, storedPath)
			}
		}
	}
}

// emptyDirectoriesFound returns each empty directory existing at a folded path
// a generated or tracked path passes through, by its storedPath, under that
// fold.
func emptyDirectoriesFound(snapshot *snapshot) map[string][]string {
	empty := make(map[string][]string)
	for key, entries := range snapshot.entriesByFoldKey {
		for _, found := range entries {
			if found.kind == kindDirectory && len(snapshot.listingAt(found.storedPath).entries) == 0 {
				empty[key] = append(empty[key], found.storedPath)
			}
		}
	}
	return empty
}

// canonicallyEquivalentDirectories returns the storedPath of each directory
// that a prefix of a path in paths matches canonically, of those prefixes
// folding to a path empty holds: each is resolved once, not compared with
// every colliding directory. Each path is folded once, and a prefix's fold is
// a slice of the path's, looked up only where its length is one of empty's: a
// set of every prefix costs a path's depth times its bytes.
func canonicallyEquivalentDirectories(snapshot *snapshot, fold segmentFolder, paths []string, empty map[string][]string) map[string]bool {
	lengths := make(map[int]bool, len(empty))
	for key := range empty {
		lengths[len(key)] = true
	}
	equivalent, resolved := make(map[string]bool), make(map[string]bool)
	ends := make([]prefixEnd, 0, maxWalkDepth)
	for _, requestedPath := range paths {
		var folded string
		folded, ends = foldedPrefixes(fold, requestedPath, ends[:0])
		for _, end := range ends {
			key, prefix := folded[:end.folded], requestedPath[:end.requested]
			if !lengths[len(key)] || len(empty[key]) == 0 || resolved[prefix] {
				continue
			}
			resolved[prefix] = true
			if directory := snapshot.resolve(prefix); directory.canonicallyEquivalent {
				equivalent[directory.storedPath] = true
			}
		}
	}
	return equivalent
}

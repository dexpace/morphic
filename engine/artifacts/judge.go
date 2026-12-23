// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"maps"
	"slices"

	"github.com/dexpace/morphic/emitters"
)

// heldArtifact is an artifact as the judge reads it: the digest its bytes
// take and the line its marker stands on.
type heldArtifact struct {
	digest string
	header emitters.HeaderPlacement
}

// knownDigests is what is known to be the generation's at a listed path: the
// digests either manifest records there, or every digest, at a temporary name
// a pending manifest records, since a killed write leaves bytes no record
// names.
type knownDigests struct {
	digests map[string]bool
	every   bool
}

// recordedTemporaryOnly reports whether spelled is listed only as a temporary
// name an earlier pending manifest records, held by no artifact.
func recordedTemporaryOnly(held map[string]heldArtifact, known map[string]knownDigests, spelled string) bool {
	_, isHeld := held[spelled]
	knownAt := known[spelled]
	return !isHeld && knownAt.every && len(knownAt.digests) == 0
}

// rewrites reports whether the plan writes spelled or finds it fresh, so
// what stands there once the run is cut is what planning read or the new
// artifact.
func (j *judgement) rewrites(spelled string) bool {
	_, written := j.writes[spelled]
	return written || j.fresh[spelled]
}

// holds reports whether digest is known to be the generation's.
func (k knownDigests) holds(digest string) bool { return k.every || k.digests[digest] }

// knownOfAll returns what is known of paths together, gathered into one set
// rather than a copy of what is known so far for each path, or, of one path
// alone, what is known of it.
func knownOfAll(known map[string]knownDigests, paths []string) knownDigests {
	if len(paths) == 1 {
		return known[paths[0]]
	}
	joined := knownDigests{digests: make(map[string]bool)}
	for _, spelled := range paths {
		joined.every = joined.every || known[spelled].every
		maps.Copy(joined.digests, known[spelled].digests)
	}
	return joined
}

// observation is what stood at a path a decision turned on: its kind, and a
// file's digest, which applying reads again.
type observation struct {
	digest string
	kind   entryKind
}

// directoryUnderOtherSpelling is a directory standing under another spelling
// of a held path, listed or not, judged on the tree step 3 leaves.
type directoryUnderOtherSpelling struct {
	directory resolution
	held      string
}

// judgement is what the judge decides, as it decides it, over a snapshot of
// the root (docs/emitters/write-integrate.md#a-file-is-judged-by-its-digest).
// Its rules follow the model on GitHub #2247.
type judgement struct {
	view   *snapshot
	fold   func(string) string
	held   map[string]heldArtifact
	known  map[string]knownDigests
	listed map[string]bool
	// kept holds the digest a kept listed path's entry keeps, the manifest's,
	// else the least a pending manifest records.
	kept map[string]string

	files  map[string]string
	writes map[string]string
	fresh  map[string]bool
	// refused holds, for each held path whose write is refused, the actual
	// path of what stands in its way, which a finding names.
	refused      map[string]string
	unlistedRead map[string]string
	prunedActual map[string]bool
	observed     map[string]observation
	prunes       []string
	dropped      []string
	edited       []string
	// otherSpellings holds each directory under another spelling of a held
	// path.
	otherSpellings []directoryUnderOtherSpelling
}

// refuse refuses held's write for what stands at the actual path in the way,
// the first one met where several are.
func (j *judgement) refuse(held, inTheWay string) {
	if _, refused := j.refused[held]; !refused {
		j.refused[held] = inTheWay
	}
}

// read returns what stands at spelled and records it.
func (j *judgement) read(spelled string) resolution {
	resolved := j.view.resolve(spelled)
	seen := observation{kind: resolved.kind}
	if resolved.kind == kindFile {
		seen.digest = j.view.files[resolved.actual].digest
	}
	j.observed[spelled] = seen
	return resolved
}

// write plans spelled's artifact written.
func (j *judgement) write(spelled string) {
	j.writes[spelled] = j.held[spelled].digest
	j.files[spelled] = j.held[spelled].digest
}

// keep leaves spelled as its owner edited it, reported, its entry kept where
// a manifest records a digest for it.
func (j *judgement) keep(spelled string) {
	j.edited = append(j.edited, spelled)
	if digest, ok := j.kept[spelled]; ok {
		j.files[spelled] = digest
	}
}

// prune plans the file at actual removed under spelled, once whatever
// spellings answer it.
func (j *judgement) prune(spelled, actual string) {
	if j.prunedActual[actual] {
		j.dropped = append(j.dropped, spelled)
		return
	}
	j.prunedActual[actual] = true
	j.prunes = append(j.prunes, spelled)
}

// judgeGroups gathers the held and listed paths, and what stands under
// another spelling of a held path that nothing lists, into groups of paths
// folding alike, and judges each group in byte order of its fold.
func (j *judgement) judgeGroups() {
	groups := make(map[string][]string, len(j.listed)+len(j.held))
	for spelled := range j.listed {
		key := foldPath(j.fold, spelled)
		groups[key] = append(groups[key], spelled)
	}
	unlisted := make(map[string]bool)
	for _, spelled := range slices.Sorted(maps.Keys(j.held)) {
		key := foldPath(j.fold, spelled)
		if !j.listed[spelled] {
			groups[key] = append(groups[key], spelled)
		}
		// The held path is resolved once, not compared with each entry: a
		// listing can hold a million names folding alike.
		own := j.view.resolve(spelled)
		for _, found := range j.view.found[key] {
			if j.listed[found.actual] || own.named && own.actual == found.actual {
				continue
			}
			groups[key] = append(groups[key], found.actual)
			unlisted[found.actual] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		slices.Sort(groups[key])
		j.judgeGroup(groups[key], unlisted)
	}
}

// judgeGroup judges the paths of one fold, in byte order: alone by the table
// where it is one path, and together otherwise, by what either manifest knows
// of any of them. The generation holds one of them at most
// (emitters.CheckGeneration).
func (j *judgement) judgeGroup(paths []string, unlisted map[string]bool) {
	known := knownOfAll(j.known, paths)
	held := slices.IndexFunc(paths, func(spelled string) bool { _, isHeld := j.held[spelled]; return isHeld })
	switch {
	case held < 0:
		for _, spelled := range paths {
			j.judgeDropped(spelled, known)
		}
	case len(paths) == 1:
		j.judgeHeld(paths[0], known)
	default:
		others := slices.Concat(paths[:held], paths[held+1:])
		j.judgeSpellings(paths[held], others, known, unlisted)
	}
}

// judgeHeld judges a path the generation holds: the table's middle column.
// A directory and a file above the path are judged on the tree step 3 leaves.
func (j *judgement) judgeHeld(spelled string, known knownDigests) {
	artifact := j.held[spelled]
	resolved := j.read(spelled)
	j.files[spelled] = artifact.digest
	switch resolved.kind {
	case kindNone, kindDirectory, kindFileAbove:
		j.write(spelled)
	case kindFile:
		file := j.view.files[resolved.actual]
		switch {
		case file.digest == artifact.digest:
			j.fresh[spelled] = true
		case known.holds(file.digest):
			j.write(spelled)
		case j.listed[spelled]:
			j.keep(spelled)
		case artifact.header.Marked(file.head):
			j.write(spelled)
		default:
			j.refuse(spelled, resolved.actual)
		}
	default:
		j.refuse(spelled, resolved.actual)
	}
}

// judgeDropped judges a listed path the generation drops: the table's right
// column. A link at or above it is its owner's, and so kept.
func (j *judgement) judgeDropped(spelled string, known knownDigests) {
	resolved := j.read(spelled)
	switch resolved.kind {
	case kindFile:
		if known.holds(j.view.files[resolved.actual].digest) {
			j.prune(spelled, resolved.actual)
			return
		}
		j.keep(spelled)
	case kindOther, kindOtherAbove:
		j.keep(spelled)
	default:
		j.dropped = append(j.dropped, spelled)
	}
}

// judgeSpellings judges the spellings of one held path, others being the rest:
// a file under any of them is the generation's where its digest is fresh or
// known, or where it carries the marker and no listed spelling answers with it.
// Any other file, or a link, refuses the write. A file of the generation's
// under another spelling is pruned and the held path written; where none
// stands, each spelling is judged by the table.
func (j *judgement) judgeSpellings(held string, others []string, known knownDigests, unlisted map[string]bool) {
	resolved := make(map[string]resolution, len(others)+1)
	listedAt := make(map[string]bool)
	paths := append([]string{held}, others...)
	for _, spelled := range paths {
		resolved[spelled] = j.read(spelled)
		listedAt[resolved[spelled].actual] = listedAt[resolved[spelled].actual] || j.listed[spelled]
	}
	for _, spelled := range paths {
		if at := resolved[spelled]; !mayReplace(j.view.files, at, j.held[held], known, listedAt[at.actual]) {
			j.refuse(held, at.actual)
			return
		}
	}
	// A directory under another spelling refuses the held path where step 3
	// leaves it, whether the held file is written or fresh: the manifest drops
	// that spelling, so the next run would refuse it as one nothing lists.
	for _, spelled := range others {
		if at := resolved[spelled]; at.kind == kindDirectory {
			j.otherSpellings = append(j.otherSpellings, directoryUnderOtherSpelling{directory: at, held: held})
		}
	}
	if slices.ContainsFunc(others, func(spelled string) bool { return resolved[spelled].kind == kindFile }) {
		j.pruneSpellings(others, resolved)
		j.write(held)
		return
	}
	for _, spelled := range others {
		if !unlisted[spelled] {
			j.judgeDropped(spelled, known)
		}
	}
	j.judgeHeld(held, known)
}

// mayReplace reports whether what a spelling of the held artifact's path
// resolved to leaves the artifact's write free to replace it: a file of the
// generation's, or anything but a file, a link or one above the path. listed
// says whether a listed spelling answers with the same entry.
func mayReplace(files map[string]fileRead, at resolution, artifact heldArtifact, known knownDigests, listed bool) bool {
	switch at.kind {
	case kindOther, kindOtherAbove:
		return false
	case kindFile:
		file := files[at.actual]
		return file.digest == artifact.digest || known.holds(file.digest) || !listed && artifact.header.Marked(file.head)
	default:
		return true
	}
}

// pruneSpellings prunes each file standing under the other spellings, keeping
// the digest read at one no manifest lists, and drops each other spelling.
func (j *judgement) pruneSpellings(others []string, resolved map[string]resolution) {
	for _, spelled := range others {
		at := resolved[spelled]
		if at.kind != kindFile {
			j.dropped = append(j.dropped, spelled)
			continue
		}
		if !j.listed[spelled] {
			j.unlistedRead[spelled] = j.view.files[at.actual].digest
		}
		j.prune(spelled, at.actual)
	}
}

// dropEmptySpellings plans removed each empty directory standing under
// another spelling of a path held or listed, or of a directory one of those
// passes through: one a volume that ignores case would answer that path with.
func (j *judgement) dropEmptySpellings() {
	empty := emptyDirectoriesFound(j.view)
	if len(empty) == 0 {
		return
	}
	paths := slices.Concat(slices.Collect(maps.Keys(j.held)), slices.Collect(maps.Keys(j.listed)))
	named := directoriesNamed(j.view, j.fold, paths, empty)
	for _, key := range slices.Sorted(maps.Keys(empty)) {
		for _, actual := range empty[key] {
			if !named[actual] {
				j.dropped = append(j.dropped, actual)
			}
		}
	}
}

// emptyDirectoriesFound returns each empty directory standing at a folded path
// a held or listed path passes through, by its actual path, under that fold.
func emptyDirectoriesFound(view *snapshot) map[string][]string {
	empty := make(map[string][]string)
	for key, entries := range view.found {
		for _, found := range entries {
			if found.kind == kindDirectory && len(view.listingAt(found.actual).entries) == 0 {
				empty[key] = append(empty[key], found.actual)
			}
		}
	}
	return empty
}

// directoriesNamed returns the actual path of each directory that a prefix of
// a path in paths names, of those prefixes folding to a path empty holds:
// each is resolved once, not compared with every directory folding alike. Each
// path is folded once, and a prefix's fold is a slice of the path's, looked up
// only where its length is one of empty's: a set of every prefix costs a
// path's depth times its bytes.
func directoriesNamed(view *snapshot, fold func(string) string, paths []string, empty map[string][]string) map[string]bool {
	lengths := make(map[int]bool, len(empty))
	for key := range empty {
		lengths[len(key)] = true
	}
	named, resolved := make(map[string]bool), make(map[string]bool)
	ends := make([]prefixEnd, 0, maxWalkDepth)
	for _, spelled := range paths {
		var folded string
		folded, ends = foldedPrefixes(fold, spelled, ends[:0])
		for _, end := range ends {
			key, prefix := folded[:end.folded], spelled[:end.spelled]
			if !lengths[len(key)] || len(empty[key]) == 0 || resolved[prefix] {
				continue
			}
			resolved[prefix] = true
			if directory := view.resolve(prefix); directory.named {
				named[directory.actual] = true
			}
		}
	}
	return named
}

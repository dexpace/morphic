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
func (j *judgement) recordedTemporaryOnly(spelled string) bool {
	_, held := j.held[spelled]
	known := j.known[spelled]
	return !held && known.every && len(known.digests) == 0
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
// rather than a copy of what is known so far for each path.
func knownOfAll(known map[string]knownDigests, paths []string) knownDigests {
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
	actual, held string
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
	// groups holds the paths judged together under each folded path.
	groups map[string][]string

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
	met := j.view.resolve(spelled)
	seen := observation{kind: met.kind}
	if met.kind == kindFile {
		seen.digest = j.view.files[met.actual].digest
	}
	j.observed[spelled] = seen
	return met
}

// digestAt returns the digest read at the actual file.
func (j *judgement) digestAt(actual string) string { return j.view.files[actual].digest }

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
	for spelled := range j.listed {
		j.groups[foldPath(j.fold, spelled)] = append(j.groups[foldPath(j.fold, spelled)], spelled)
	}
	unlisted := make(map[string]bool)
	for _, spelled := range slices.Sorted(maps.Keys(j.held)) {
		key := foldPath(j.fold, spelled)
		if !j.listed[spelled] {
			j.groups[key] = append(j.groups[key], spelled)
		}
		// A set of the group, not a scan of it for each entry: a listing can
		// hold a million names folding alike. No test counts the scan, which
		// allocates nothing; a scan grows with the square of the entries.
		member := make(map[string]bool, len(j.groups[key]))
		for _, grouped := range j.groups[key] {
			member[grouped] = true
		}
		for _, met := range j.view.found[key] {
			if member[met.actual] || j.view.sameName(met.actual, spelled) {
				continue
			}
			j.groups[key] = append(j.groups[key], met.actual)
			member[met.actual] = true
			unlisted[met.actual] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(j.groups)) {
		slices.Sort(j.groups[key])
		j.judgeGroup(j.groups[key], unlisted)
	}
}

// judgeGroup judges the paths of one fold, in byte order: alone by the table
// where it is one path, and together otherwise, by what either manifest knows
// of any of them.
func (j *judgement) judgeGroup(paths []string, unlisted map[string]bool) {
	var mine, olds []string
	for _, spelled := range paths {
		if _, held := j.held[spelled]; held {
			mine = append(mine, spelled)
			continue
		}
		olds = append(olds, spelled)
	}
	if len(paths) == 1 {
		if len(mine) == 1 {
			j.judgeHeld(paths[0], j.known[paths[0]])
		} else {
			j.judgeDropped(paths[0], j.known[paths[0]])
		}
		return
	}
	known := knownOfAll(j.known, paths)
	if len(mine) == 0 {
		for _, spelled := range olds {
			j.judgeDropped(spelled, known)
		}
		return
	}
	j.judgeSpellings(mine[0], olds, known, unlisted)
}

// judgeHeld judges a path the generation holds: the table's middle column.
// A directory and a file above the path are judged on the tree step 3 leaves.
func (j *judgement) judgeHeld(spelled string, known knownDigests) {
	artifact := j.held[spelled]
	met := j.read(spelled)
	j.files[spelled] = artifact.digest
	switch met.kind {
	case kindNone, kindDirectory, kindFileAbove:
		j.write(spelled)
	case kindFile:
		read := j.view.files[met.actual]
		switch {
		case read.digest == artifact.digest:
			j.fresh[spelled] = true
		case known.holds(read.digest):
			j.write(spelled)
		case j.listed[spelled]:
			delete(j.files, spelled)
			j.keep(spelled)
		case artifact.header.Marked(read.head):
			j.write(spelled)
			j.unlistedRead[spelled] = read.digest
		default:
			j.refuse(spelled, met.actual)
		}
	default:
		j.refuse(spelled, met.actual)
	}
}

// judgeDropped judges a listed path the generation drops: the table's right
// column. A link at or above it is its owner's, and so kept.
func (j *judgement) judgeDropped(spelled string, known knownDigests) {
	met := j.read(spelled)
	switch met.kind {
	case kindFile:
		if known.holds(j.digestAt(met.actual)) {
			j.prune(spelled, met.actual)
			return
		}
		j.keep(spelled)
	case kindLink, kindLinkAbove:
		j.keep(spelled)
	default:
		j.dropped = append(j.dropped, spelled)
	}
}

// judgeSpellings judges the spellings of one held path: a file under any of
// them is the generation's where its digest is fresh or known, or where it
// carries the marker and no listed spelling answers with it. Any other file,
// or a link, refuses the write. A file of the generation's under another
// spelling is pruned and the held path written; where none stands, each
// spelling is judged by the table.
func (j *judgement) judgeSpellings(held string, olds []string, known knownDigests, unlisted map[string]bool) {
	artifact := j.held[held]
	states := map[string]resolution{held: j.read(held)}
	listedAt := make(map[string]bool)
	for _, spelled := range olds {
		states[spelled] = j.read(spelled)
		if j.listed[spelled] {
			listedAt[states[spelled].actual] = true
		}
	}
	listedAt[states[held].actual] = listedAt[states[held].actual] || j.listed[held]
	for _, spelled := range append([]string{held}, olds...) {
		met := states[spelled]
		if met.kind == kindLink || met.kind == kindLinkAbove || met.kind == kindFile && !j.isGenerations(met, artifact, known, listedAt) {
			j.refuse(held, met.actual)
			return
		}
	}
	// A directory under another spelling refuses the held path where step 3
	// leaves it, whether the held file is written or fresh: the manifest drops
	// that spelling, so the next run would refuse it as one nothing lists.
	for _, spelled := range olds {
		if met := states[spelled]; met.kind == kindDirectory {
			j.otherSpellings = append(j.otherSpellings, directoryUnderOtherSpelling{actual: met.actual, held: held})
		}
	}
	if slices.ContainsFunc(olds, func(spelled string) bool { return states[spelled].kind == kindFile }) {
		j.pruneSpellings(olds, states)
		j.write(held)
		return
	}
	for _, spelled := range olds {
		if !unlisted[spelled] {
			j.judgeDropped(spelled, known)
		}
	}
	j.judgeHeld(held, known)
}

// isGenerations reports whether the file met under a spelling of the held
// artifact's path is the generation's.
func (j *judgement) isGenerations(met resolution, artifact heldArtifact, known knownDigests, listedAt map[string]bool) bool {
	read := j.view.files[met.actual]
	if read.digest == artifact.digest || known.holds(read.digest) {
		return true
	}
	return !listedAt[met.actual] && artifact.header.Marked(read.head)
}

// pruneSpellings prunes each file standing under the other spellings, keeping
// the digest read at one no manifest lists, and drops each other spelling.
func (j *judgement) pruneSpellings(olds []string, states map[string]resolution) {
	for _, spelled := range olds {
		met := states[spelled]
		if met.kind != kindFile {
			j.dropped = append(j.dropped, spelled)
			continue
		}
		if !j.listed[spelled] {
			j.unlistedRead[spelled] = j.digestAt(met.actual)
		}
		j.prune(spelled, met.actual)
	}
}

// dropEmptySpellings plans removed each empty directory standing under
// another spelling of a path held or listed, or of a directory one of those
// passes through: one a volume that ignores case would answer that path with.
func (j *judgement) dropEmptySpellings() {
	empty := j.emptyDirectoriesFound()
	if len(empty) == 0 {
		return
	}
	spellings := j.prefixesFoldingTo(empty)
	for _, key := range slices.Sorted(maps.Keys(empty)) {
		for _, actual := range empty[key] {
			if !slices.ContainsFunc(spellings[key], func(spelled string) bool { return j.view.sameName(actual, spelled) }) {
				j.dropped = append(j.dropped, actual)
			}
		}
	}
}

// emptyDirectoriesFound returns each empty directory standing at a folded path
// a held or listed path passes through, by its actual path, under that fold.
func (j *judgement) emptyDirectoriesFound() map[string][]string {
	empty := make(map[string][]string)
	for key, entries := range j.view.found {
		for _, met := range entries {
			if met.kind == kindDirectory && len(j.view.listings[met.actual].entries) == 0 {
				empty[key] = append(empty[key], met.actual)
			}
		}
	}
	return empty
}

// prefixesFoldingTo returns, under each folded path empty holds, the prefixes
// of the held and listed paths that fold to it. Each path is folded once, and
// a prefix's fold is a slice of the path's, looked up only where its length is
// one of empty's: a set of every prefix costs a path's depth times its bytes.
func (j *judgement) prefixesFoldingTo(empty map[string][]string) map[string][]string {
	lengths := make(map[int]bool, len(empty))
	for key := range empty {
		lengths[len(key)] = true
	}
	spellings := make(map[string][]string)
	gathered := make(map[string]bool)
	ends := make([]prefixEnd, 0, maxWalkDepth)
	for _, spelled := range slices.Concat(slices.Collect(maps.Keys(j.held)), slices.Collect(maps.Keys(j.listed))) {
		var folded string
		folded, ends = foldedPrefixes(j.fold, spelled, ends[:0])
		for _, end := range ends {
			key, prefix := folded[:end.folded], spelled[:end.spelled]
			if !lengths[len(key)] {
				continue
			}
			if _, holdsOne := empty[key]; !holdsOne || gathered[prefix] {
				continue
			}
			gathered[prefix] = true
			spellings[key] = append(spellings[key], prefix)
		}
	}
	return spellings
}

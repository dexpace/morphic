// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"path"
	"strings"

	"github.com/dexpace/morphic/pathfold"
)

// entryKind is what stands at a name. A symbolic link, and any entry that is
// neither a regular file nor a directory, is a link: its owner's, judged as
// one, and never read through.
type entryKind uint8

// The kinds of entry, and of what stands at a path a resolution reads.
const (
	kindNone entryKind = iota
	kindFile
	kindDirectory
	kindLink
	// kindFileAbove is a file where a directory of the path must be, and
	// kindLinkAbove a link there: the path itself was not reached.
	kindFileAbove
	kindLinkAbove
)

// entry is one name a directory's listing holds.
type entry struct {
	name string
	kind entryKind
}

// listing is a directory's entries in byte order of name, indexed by name and
// by fold, so a spelling is looked up once and not by a scan.
type listing struct {
	byName  map[string]int
	byFold  map[string][]int
	entries []entry
}

// newListing indexes entries, already in byte order of name, folding each
// name through fold.
func newListing(entries []entry, fold func(string) string) listing {
	indexed := listing{
		byName:  make(map[string]int, len(entries)),
		byFold:  make(map[string][]int, len(entries)),
		entries: entries,
	}
	for index, listed := range entries {
		indexed.byName[listed.name] = index
		key := fold(listed.name)
		indexed.byFold[key] = append(indexed.byFold[key], index)
	}
	return indexed
}

// fileRead is what was read of a file: its digest, and its first
// emitters.MaxHeaderBytes, where a marker would stand.
type fileRead struct {
	digest string
	head   []byte
}

// spelling is a segment as written, looked up in an actual directory.
type spelling struct {
	directory string
	segment   string
}

// snapshot is the description of a root that planning judges: every listing,
// answer and file read, keyed by the actual paths the listings name, "" the
// root. The judge reads nothing else, so a test feeds what any kind of volume
// answers. A path not read is absent.
type snapshot struct {
	listings map[string]listing
	// answers holds, for a spelling no listing holds exactly but some entry
	// folds as, the entry the volume answers it with: a volume joining the
	// two. A spelling it does not answer is not held.
	answers map[spelling]string
	files   map[string]fileRead
	// found holds, for each folded path a held or listed path or one of its
	// directories folds to, every entry standing at it, by actual path in byte
	// order.
	found map[string][]foundEntry
}

// foundEntry is an entry met at a folded path, by its actual path.
type foundEntry struct {
	actual string
	kind   entryKind
}

// resolution is what stands at a path as a volume answers it: the kind and
// the actual path of the entry met, the file or link above it for
// kindFileAbove and kindLinkAbove, and "" for kindNone.
type resolution struct {
	actual string
	kind   entryKind
}

// lookup returns the entry the volume answers segment with in the actual
// directory: one listed under that exact name, else the one the volume joins
// it with, else none.
func (s *snapshot) lookup(directory, segment string) (entry, bool) {
	listed, read := s.listings[directory]
	if !read {
		return entry{}, false
	}
	if index, ok := listed.byName[segment]; ok {
		return listed.entries[index], true
	}
	answer, ok := s.answers[spelling{directory: directory, segment: segment}]
	if !ok {
		return entry{}, false
	}
	return listed.entries[listed.byName[answer]], true
}

// resolve returns what stands at spelled, segment by segment off each
// directory's listing, as the volume answers each segment.
func (s *snapshot) resolve(spelled string) resolution {
	directory := ""
	segment, rest, more := strings.Cut(spelled, "/")
	for ; more; segment, rest, more = strings.Cut(rest, "/") {
		met, ok := s.lookup(directory, segment)
		if !ok {
			return resolution{kind: kindNone}
		}
		actual := join(directory, met.name)
		switch met.kind {
		case kindDirectory:
			directory = actual
		case kindLink:
			return resolution{actual: actual, kind: kindLinkAbove}
		default:
			return resolution{actual: actual, kind: kindFileAbove}
		}
	}
	met, ok := s.lookup(directory, segment)
	if !ok {
		return resolution{kind: kindNone}
	}
	return resolution{actual: join(directory, met.name), kind: met.kind}
}

// deepestDirectory returns the actual path of the deepest directory the
// segments of spelled reach, "" for the root, walking from the root as
// resolve does, and whether one of them stands at something other than a
// directory, a file or a link.
func (s *snapshot) deepestDirectory(spelled string) (string, bool) {
	directory := ""
	if spelled == "" {
		return directory, false
	}
	for segment := range strings.SplitSeq(spelled, "/") {
		met, ok := s.lookup(directory, segment)
		if !ok {
			return directory, false
		}
		if met.kind != kindDirectory {
			return directory, true
		}
		directory = join(directory, met.name)
	}
	return directory, false
}

// sameSegment reports whether listed, a name in the actual directory, is the
// name segment is spelled as: the same bytes, or the same decomposition where
// the volume answers segment with listed (docs/emitters/write-integrate.md).
// Two names in another letter case are two spellings on every volume.
func (s *snapshot) sameSegment(directory, listed, segment string) bool {
	if listed == segment {
		return true
	}
	if pathfold.Decompose(listed) != pathfold.Decompose(segment) {
		return false
	}
	answer, ok := s.answers[spelling{directory: directory, segment: segment}]
	return ok && answer == listed
}

// sameName reports whether the actual path is the path spelled, segment by
// segment, as sameSegment reads a segment. Each directory it asks about is a
// slice of actual, not a string of its own.
func (s *snapshot) sameName(actual, spelled string) bool {
	directory, actualRest, spelledRest := 0, actual, spelled
	// Each pass cuts one segment off each, and the last of either ends it.
	for {
		segment, actualMore, inActual := strings.Cut(actualRest, "/")
		written, spelledMore, inSpelled := strings.Cut(spelledRest, "/")
		if !s.sameSegment(actual[:directory], segment, written) {
			return false
		}
		if !inActual || !inSpelled {
			return inActual == inSpelled
		}
		directory = len(actual) - len(actualMore) - 1
		actualRest, spelledRest = actualMore, spelledMore
	}
}

// join returns segment under the actual directory, "" being the root.
func join(directory, segment string) string {
	if directory == "" {
		return segment
	}
	return directory + "/" + segment
}

// split returns the directory a path is in, "" for the root, and its name.
func split(spelled string) (string, string) {
	directory, name := path.Split(spelled)
	return strings.TrimSuffix(directory, "/"), name
}

// volumeName returns the name a volume reads an actual path by, "." being the
// root.
func volumeName(actual string) string {
	if actual == "" {
		return "."
	}
	return actual
}

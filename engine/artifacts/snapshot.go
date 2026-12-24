// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/dexpace/morphic/pathfold"
)

// entryKind is what exists at a name.
type entryKind uint8

// The kinds of entry, and of what exists at a path a resolution reads.
const (
	kindNone entryKind = iota
	kindFile
	kindDirectory
	// kindOther is an entry that is neither a regular file nor a directory: a
	// symbolic link, a FIFO, a socket or a device. It is user-owned, and never
	// read or read through.
	kindOther
	// kindFileAncestor is a file where a directory of the path must be, and
	// kindOtherAncestor any other entry there: the path itself was not reached.
	kindFileAncestor
	kindOtherAncestor
)

// matchLevel names one of the progressively coarser keys by which matchEntry
// narrows a multi-entry fold bucket before falling back to a full scan.
type matchLevel int

const (
	// matchDecompose matches entries sharing a segment's canonical
	// decomposition. It is the zero value so matching starts at the finest key.
	matchDecompose matchLevel = iota
	// matchUpperDecompose matches entries sharing a segment's uppercased
	// decomposition, keeping "ß" and "ẞ" apart as $UpCase volumes do.
	matchUpperDecompose
	// matchSimpleFoldDecompose matches entries sharing a segment's
	// simple-case-folded decomposition, joining single-rune folds such as
	// 'ſ'/'s', 'ς'/'σ', 'µ'/'μ', 'ι'/'ι', 'ß'/'ẞ' and 'ı'/'i' while keeping
	// "ß" apart from "ss".
	matchSimpleFoldDecompose
	matchLevelCount
)

// entry is one name a directory's listing holds.
type entry struct {
	name string
	kind entryKind
}

// listing is one directory of the root as planning read it: its entries in
// byte order of name, indexed by name and by fold, so a name is looked up once
// and not by a scan, and linked to its parent and subdirectories, so a path is
// walked by its segments alone, never spelling a prefix of it.
type listing struct {
	byName map[string]int
	byFold map[string][]int
	// byMatchLevel indexes each multi-entry fold key's candidates at each
	// match level, built lazily on first lookup.
	byMatchLevel [matchLevelCount]map[string]map[string][]int
	// aliases holds, for a segment no entry has literally but some entry folds
	// as, the entry index the volume resolves it to. A segment it resolves to
	// none is not held.
	aliases map[string]int
	// subdirectories holds the listing of each entry that is a directory
	// planning read.
	subdirectories map[int]*listing
	// lstatCache holds the FileInfo read for each entry resolveOnVolume
	// compares against, so several colliding names Lstat each candidate once.
	lstatCache map[int]fs.FileInfo
	// parent is the listing this directory is an entry of, nil for the root.
	parent *listing
	// storedPath is the directory's path as the listings store it, "" the
	// root's, and depth how many directories are above it.
	storedPath string
	entries    []entry
	depth      int
}

// segmentFolder folds one path segment as a volume compares names.
type segmentFolder func(string) string

// newListing indexes entries, already in byte order of name, folding each
// name through fold.
func newListing(entries []entry, fold segmentFolder) *listing {
	indexed := &listing{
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

// lookup returns the index of the entry the volume resolves segment to: one
// listed under that exact name, else the alias the volume resolves it to, else
// none, as for a directory planning did not read, a nil listing.
func (l *listing) lookup(segment string) (int, bool) {
	if l == nil {
		return 0, false
	}
	if index, ok := l.byName[segment]; ok {
		return index, true
	}
	index, ok := l.aliases[segment]
	return index, ok
}

// canonicallyEquivalent reports whether the entry at index has the same bytes
// or canonical decomposition as segment (docs/emitters/write-integrate.md).
// Two names differing in letter case are collisions on every volume.
func (l *listing) canonicallyEquivalent(index int, segment string) bool {
	name := l.entries[index].name
	return name == segment || pathfold.Decompose(name) == pathfold.Decompose(segment)
}

// folds returns the fold of each entry's name, a set of its own, empty for a
// nil listing.
func (l *listing) folds() map[string]bool {
	folds := make(map[string]bool)
	if l != nil {
		for folded := range l.byFold {
			folds[folded] = true
		}
	}
	return folds
}

// addSubdirectory attaches the listing of the subdirectory at index to l.
func (l *listing) addSubdirectory(index int, child *listing) {
	if l.subdirectories == nil {
		l.subdirectories = make(map[int]*listing)
	}
	l.subdirectories[index] = child
	child.parent, child.depth = l, l.depth+1
}

// foldsUnder returns, in byte order, each fold an entry of l takes that trie
// has a child under: read off the entries, so colliding directories each cost
// their own entries and not every child of the path they fold to.
func (l *listing) foldsUnder(trie *foldTrie) []string {
	var keys []string
	for key := range l.byFold {
		if _, ok := trie.childAt(key); ok {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// candidatesAtLevel returns the indices among candidates (all under foldKey)
// whose entry name shares segment's key at level, indexing foldKey once on
// first ask.
func (l *listing) candidatesAtLevel(level matchLevel, foldKey, segment string, candidates []int) []int {
	keyOf := matchKey(level)
	bucket := l.byMatchLevel[level][foldKey]
	if bucket == nil {
		if l.byMatchLevel[level] == nil {
			l.byMatchLevel[level] = make(map[string]map[string][]int)
		}
		bucket = make(map[string][]int, len(candidates))
		for _, index := range candidates {
			key := keyOf(l.entries[index].name)
			bucket[key] = append(bucket[key], index)
		}
		l.byMatchLevel[level][foldKey] = bucket
	}
	return bucket[keyOf(segment)]
}

// matchKey returns the key function for level. Each coarser level maps equal
// finer keys alike, so a level's matching indices form a sorted subsequence of
// the next level's.
func matchKey(level matchLevel) func(string) string {
	return [matchLevelCount]func(string) string{
		matchDecompose:           pathfold.Decompose,
		matchUpperDecompose:      upperDecompose,
		matchSimpleFoldDecompose: simpleFoldDecompose,
	}[level]
}

// upperDecompose returns name's canonical decomposition with each rune mapped
// through unicode.ToUpper.
func upperDecompose(name string) string {
	return strings.Map(unicode.ToUpper, pathfold.Decompose(name))
}

// simpleFoldDecompose returns name's canonical decomposition with each rune
// mapped through simpleFoldRune.
func simpleFoldDecompose(name string) string {
	return strings.Map(simpleFoldRune, pathfold.Decompose(name))
}

// simpleFoldRune returns the least rune in character's unicode.SimpleFold
// cycle after unicode.ToUpper. Every SimpleFold equivalence class is a finite
// cycle returning to its start, so the loop always terminates.
func simpleFoldRune(character rune) rune {
	start := unicode.ToUpper(character)
	lowest := start
	for folded := unicode.SimpleFold(start); folded != start; folded = unicode.SimpleFold(folded) {
		lowest = min(lowest, folded)
	}
	return lowest
}

// fileRead is what was read of a file: its digest, and its first
// emitters.MaxHeaderBytes, where a marker would stand.
type fileRead struct {
	digest string
	head   []byte
}

// snapshot is the description of a root that planning reconciles: every
// listing and file read. The reconciler reads nothing else, so a test feeds
// what any kind of volume returns. A path not read is absent.
type snapshot struct {
	// root is the root's own listing, nil for a root that does not exist yet.
	root *listing
	// files holds each file read, by its storedPath.
	files map[string]fileRead
	// entriesByFoldKey holds, for each folded path a generated or tracked path
	// or one of its directories folds to, every entry existing at it, by
	// storedPath in byte order.
	entriesByFoldKey map[string][]storedEntry
}

// storedEntry is an entry found at a folded path, by its storedPath.
type storedEntry struct {
	storedPath string
	kind       entryKind
}

// resolution is what exists at a path as a volume resolves it.
type resolution struct {
	// storedPath is the path of the entry the walk ended at as the listings
	// store it, the ancestor for kindFileAncestor and kindOtherAncestor, and
	// "" for kindNone.
	storedPath string
	// parent is the deepest directory the path's own directories reach, which
	// holds the entry at index where there is one.
	parent *listing
	// directory is the listing of the entry where it is a directory.
	directory *listing
	index     int
	kind      entryKind
	// canonicallyEquivalent reports that each segment is canonically
	// equivalent to the stored entry rather than a case collision.
	canonicallyEquivalent bool
}

// resolve returns what exists at requestedPath, segment by segment off each
// directory's listing, as the volume resolves each segment. It allocates
// nothing where every name is stored literally, whatever the depth.
func (s *snapshot) resolve(requestedPath string) resolution {
	at, exact := resolution{parent: s.root, canonicallyEquivalent: true}, true
	for start := 0; ; {
		segment, _, more := strings.Cut(requestedPath[start:], "/")
		index, ok := at.parent.lookup(segment)
		if !ok {
			return resolution{parent: at.parent, kind: kindNone}
		}
		next := at.parent.entries[index]
		end := start + len(segment)
		exact = exact && next.name == segment
		at.canonicallyEquivalent = at.canonicallyEquivalent && at.parent.canonicallyEquivalent(index, segment)
		if !more || next.kind != kindDirectory {
			at.index, at.kind, at.directory = index, next.kind, at.parent.subdirectories[index]
			at.storedPath = requestedPath[:end]
			if !exact {
				at.storedPath = join(at.parent.storedPath, next.name)
			}
			if more {
				at.kind = ancestorKind(next.kind)
			}
			return at
		}
		at.parent, start = at.parent.subdirectories[index], end+1
	}
}

// ancestorKind returns the kind of a resolution ending at an entry of kind
// where a directory must be.
func ancestorKind(kind entryKind) entryKind {
	if kind == kindFile {
		return kindFileAncestor
	}
	return kindOtherAncestor
}

// listingAt returns the listing of the directory requestedPath resolves to, ""
// the root, or nil where it resolves to no directory.
func (s *snapshot) listingAt(requestedPath string) *listing {
	if requestedPath == "" {
		return s.root
	}
	return s.resolve(requestedPath).directory
}

// join returns segment under storedDirectory, "" being the root.
func join(storedDirectory, segment string) string {
	if storedDirectory == "" {
		return segment
	}
	return storedDirectory + "/" + segment
}

// split returns the directory a path is in, "" for the root, and its name.
func split(requestedPath string) (string, string) {
	directory, name := path.Split(requestedPath)
	return strings.TrimSuffix(directory, "/"), name
}

// fsName returns the name a rootFS reads a stored path by, "." being the root.
func fsName(storedPath string) string {
	if storedPath == "" {
		return "."
	}
	return storedPath
}

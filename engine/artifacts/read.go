// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/pathfold"
	"github.com/dexpace/morphic/pathquote"
)

const (
	// maxListedEntries bounds the entries one directory's listing holds.
	maxListedEntries = 1 << 20
	// maxManifestBytes bounds what planning reads of either manifest, and so
	// what decoding one and reconciling its paths holds
	// (docs/emitters/write-integrate.md#what-the-manifest-records).
	maxManifestBytes = 64 << 20
)

// reader fills a snapshot from a rootFS, reading each directory once and each
// file once, by its storedPath, through one buffer made at its first file.
type reader struct {
	fsys     rootFS
	folds    map[string]string
	snapshot *snapshot
	buffer   []byte
}

// newReader returns a reader of fsys with an empty snapshot.
func newReader(fsys rootFS) *reader {
	return &reader{
		fsys: fsys, folds: make(map[string]string),
		snapshot: &snapshot{files: make(map[string]fileRead), entriesByFoldKey: make(map[string][]storedEntry)},
	}
}

// fold returns segment as pathfold folds it, folding each segment once.
func (r *reader) fold(segment string) string {
	folded, ok := r.folds[segment]
	if !ok {
		folded = pathfold.Fold(segment)
		r.folds[segment] = folded
	}
	return folded
}

// foldPath returns requestedPath folded segment by segment through fold, as a
// volume compares a path.
func foldPath(fold segmentFolder, requestedPath string) string {
	folded, _ := foldedPrefixes(fold, requestedPath, nil)
	return folded
}

// foldedPrefixes returns requestedPath folded as foldPath folds it, and
// appends to ends where each of its prefixes ends in requestedPath and in the
// fold, so a prefix's fold is a slice of the one string rather than a string
// of its own: spelling every prefix whole costs the path's depth times its
// bytes. A nil ends asks for the fold alone, where an empty one is filled.
func foldedPrefixes(fold segmentFolder, requestedPath string, ends []prefixEnd) (string, []prefixEnd) {
	var folded strings.Builder
	folded.Grow(len(requestedPath))
	var start int
	for segment := range strings.SplitSeq(requestedPath, "/") {
		if start > 0 {
			folded.WriteByte('/')
		}
		folded.WriteString(fold(segment))
		start += len(segment) + 1
		if ends != nil {
			ends = append(ends, prefixEnd{requested: start - 1, folded: folded.Len()})
		}
	}
	return folded.String(), ends
}

// prefixEnd is where a prefix of a path ends, in the path as requested and as
// folded.
type prefixEnd struct {
	requested, folded int
}

// list returns the listing of the stored directory. Exploration asks for each
// directory once.
func (r *reader) list(ctx context.Context, directory string) (*listing, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	directoryEntries, err := r.fsys.ReadDir(ctx, fsName(directory), maxListedEntries)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", pathquote.Quote(fsName(directory)), err)
	}
	entries := make([]entry, len(directoryEntries))
	for index, directoryEntry := range directoryEntries {
		entries[index] = entry{name: directoryEntry.Name(), kind: kindOf(directoryEntry.Type())}
	}
	listed := newListing(entries, r.fold)
	listed.storedPath = directory
	return listed, nil
}

// kindOf returns the kind of entry a mode's type bits describe.
func kindOf(mode fs.FileMode) entryKind {
	switch {
	case mode.IsRegular():
		return kindFile
	case mode.IsDir():
		return kindDirectory
	default:
		return kindOther
	}
}

// resolveOnVolume asks the volume what it resolves segment to in the directory
// listed, where no entry is stored literally under segment but some fold as it
// does, and records the answer. One matching none of them is the root changing
// while it is read.
func (r *reader) resolveOnVolume(ctx context.Context, listed *listing, segment string) error {
	if _, isStored := listed.byName[segment]; isStored {
		return nil
	}
	foldKey := r.fold(segment)
	candidates := listed.byFold[foldKey]
	if _, isAnswered := listed.aliases[segment]; isAnswered || len(candidates) == 0 {
		return nil
	}
	if listed.aliases == nil {
		listed.aliases = make(map[string]alias)
	}
	asked := join(listed.storedPath, segment)
	resolved, err := lstat(ctx, r.fsys, asked)
	if errors.Is(err, fs.ErrNotExist) {
		listed.aliases[segment] = alias{}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", pathquote.Quote(asked), err)
	}
	index, matched, err := r.matchEntry(ctx, listed, foldKey, segment, resolved, candidates)
	if err != nil {
		return err
	}
	if !matched {
		return fmt.Errorf("read %s: the volume resolves it to an entry its directory does not list", pathquote.Quote(asked))
	}
	listed.aliases[segment] = alias{index: index, found: true}
	return nil
}

// matchEntry finds the candidate index whose FileInfo SameFile matches
// resolved, narrowing multi-entry fold buckets through progressively coarser
// keys (decomposition, uppercased decomposition, simple-folded decomposition)
// before scanning any remaining candidates, checking each candidate at most
// once.
func (r *reader) matchEntry(ctx context.Context, listed *listing, foldKey, segment string, resolved fs.FileInfo, candidates []int) (int, bool, error) {
	if len(candidates) <= 1 {
		return r.matchCandidate(ctx, listed, resolved, candidates, nil)
	}
	var tried []int
	for level := range matchLevelCount {
		subset := listed.candidatesAtLevel(level, foldKey, segment, candidates)
		index, matched, err := r.matchCandidate(ctx, listed, resolved, subset, tried)
		if err != nil || matched {
			return index, matched, err
		}
		// Each coarser match level maps equal finer keys alike, so every
		// previously tried slice is a sorted subsequence of the next.
		tried = subset
	}
	return r.matchCandidate(ctx, listed, resolved, candidates, tried)
}

// matchCandidate returns the first entry index in candidates, skipping any in
// skipped (a sorted subsequence of candidates), whose FileInfo SameFile
// matches resolved.
func (r *reader) matchCandidate(ctx context.Context, listed *listing, resolved fs.FileInfo, candidates, skipped []int) (int, bool, error) {
	var skip int
	for _, index := range candidates {
		if skip < len(skipped) && skipped[skip] == index {
			skip++
			continue
		}
		candidate, err := r.candidateInfo(ctx, listed, index)
		if err != nil {
			return 0, false, err
		}
		if r.fsys.SameFile(resolved, candidate) {
			return index, true, nil
		}
	}
	return 0, false, nil
}

// candidateInfo returns the FileInfo of listed's entry at index, describing it
// once and keeping the result in listed.lstatCache for other colliding names.
func (r *reader) candidateInfo(ctx context.Context, listed *listing, index int) (fs.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if info, ok := listed.lstatCache[index]; ok {
		return info, nil
	}
	storedPath := join(listed.storedPath, listed.entries[index].name)
	info, err := r.fsys.Lstat(storedPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", pathquote.Quote(storedPath), err)
	}
	if listed.lstatCache == nil {
		listed.lstatCache = make(map[int]fs.FileInfo)
	}
	listed.lstatCache[index] = info
	return info, nil
}

// foldTrie is a trie of the folded paths the reads explore, each segment's
// children under their folded segments. Its key is a slice of the fold of the
// first path through it. Most have at most one child, so the map is made only
// for a second.
type foldTrie struct {
	// child is the first child, under its folded segment childKey, and
	// children each other one.
	childKey string
	child    *foldTrie
	children map[string]*foldTrie
	key      string
}

// childAt returns the child under the folded segment key. No segment is
// empty, so none matches the key of a child not set.
func (f *foldTrie) childAt(key string) (*foldTrie, bool) {
	if f.childKey == key {
		return f.child, true
	}
	child, ok := f.children[key]
	return child, ok
}

// addChild records child under the folded segment key.
func (f *foldTrie) addChild(key string, child *foldTrie) {
	if f.child == nil {
		f.childKey, f.child = key, child
		return
	}
	if f.children == nil {
		f.children = make(map[string]*foldTrie)
	}
	f.children[key] = child
}

// directoryVisit is a foldTrie visited at a stored directory: the one under
// parent at index, or the root, which has none.
type directoryVisit struct {
	trie       *foldTrie
	parent     *listing
	storedPath string
	index      int
}

// explore lists every directory each of paths passes through, under every
// colliding name, records what exists at each folded path in entriesByFoldKey,
// and then asks the volume what each path resolves to. Each stored directory is
// listed once: it folds to one folded path, and is visited once in its parent's
// listing.
func (r *reader) explore(ctx context.Context, paths []string) error {
	pending := []directoryVisit{{trie: r.buildFoldTrie(paths)}}
	for len(pending) > 0 {
		next := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		children, err := r.visit(ctx, next)
		if err != nil {
			return err
		}
		pending = append(pending, children...)
	}
	for _, requestedPath := range paths {
		if err := r.resolveSegments(ctx, requestedPath); err != nil {
			return err
		}
	}
	for key := range r.snapshot.entriesByFoldKey {
		slices.SortFunc(r.snapshot.entriesByFoldKey[key], func(a, b storedEntry) int {
			return strings.Compare(a.storedPath, b.storedPath)
		})
	}
	return nil
}

// resolveSegments walks requestedPath down the listings, asking the volume for
// each segment no entry has literally, once in each directory the path itself
// reaches: asking it in every directory folding as that one makes a product of
// the colliding directories and the names asked for in them.
func (r *reader) resolveSegments(ctx context.Context, requestedPath string) error {
	at := r.snapshot.root
	for segment := range strings.SplitSeq(requestedPath, "/") {
		if at == nil {
			return nil
		}
		if err := r.resolveOnVolume(ctx, at, segment); err != nil {
			return err
		}
		index, found := at.lookup(segment)
		if !found {
			return nil
		}
		at = at.subdirectories[index]
	}
	return nil
}

// buildFoldTrie returns the root of the fold trie covering every path in
// paths.
func (r *reader) buildFoldTrie(paths []string) *foldTrie {
	root := &foldTrie{}
	// ends is reused from one path to the next, as a path's ends are read
	// once.
	ends := make([]prefixEnd, 0, maxWalkDepth)
	for _, requestedPath := range paths {
		var folded string
		folded, ends = foldedPrefixes(r.fold, requestedPath, ends[:0])
		var start int
		at := root
		for _, end := range ends {
			segment := requestedPath[start:end.requested]
			key := r.fold(segment)
			child, ok := at.childAt(key)
			if !ok {
				child = &foldTrie{key: folded[:end.folded]}
				at.addChild(key, child)
			}
			at, start = child, end.requested+1
		}
	}
	return root
}

// visit lists the directory at was visited at, attaches the listing to its
// parent's and returns the subdirectories folding to a child of at's trie.
func (r *reader) visit(ctx context.Context, at directoryVisit) ([]directoryVisit, error) {
	listed, err := r.list(ctx, at.storedPath)
	if err != nil {
		return nil, err
	}
	if at.parent == nil {
		r.snapshot.root = listed
	} else {
		at.parent.addSubdirectory(at.index, listed)
	}
	var children []directoryVisit
	for _, key := range listed.foldsUnder(at.trie) {
		child, _ := at.trie.childAt(key)
		// What is at a temporary path collides with no path, since neither a
		// generation nor a manifest holds the name. It is asked for in every
		// colliding directory, as the plan may prune a file of one, and its
		// pending manifest then records a path beside the name there.
		if key == manifest.TemporaryName {
			if err = r.resolveOnVolume(ctx, listed, manifest.TemporaryName); err != nil {
				return nil, err
			}
			continue
		}
		for _, index := range listed.byFold[key] {
			candidate := listed.entries[index]
			storedPath := join(at.storedPath, candidate.name)
			r.snapshot.entriesByFoldKey[child.key] = append(r.snapshot.entriesByFoldKey[child.key],
				storedEntry{storedPath: storedPath, kind: candidate.kind})
			if candidate.kind == kindDirectory {
				children = append(children, directoryVisit{trie: child, parent: listed, storedPath: storedPath, index: index})
			}
		}
	}
	return children, nil
}

// readFiles reads each file a path resolves to, and each file existing under a
// colliding path of a generated path, which the reconciler reads as the
// path's.
func (r *reader) readFiles(ctx context.Context, generated, tracked []string) error {
	for _, requestedPath := range append(slices.Clone(generated), tracked...) {
		if resolved := r.snapshot.resolve(requestedPath); resolved.kind == kindFile {
			if err := r.readFile(ctx, resolved.storedPath); err != nil {
				return err
			}
		}
	}
	for _, requestedPath := range generated {
		for _, found := range r.snapshot.entriesByFoldKey[foldPath(r.fold, requestedPath)] {
			if found.kind != kindFile {
				continue
			}
			if err := r.readFile(ctx, found.storedPath); err != nil {
				return err
			}
		}
	}
	return nil
}

// readFile reads the stored file the first time it is asked for: its digest,
// streamed, and the bytes a marker would stand in.
func (r *reader) readFile(ctx context.Context, storedPath string) error {
	if _, read := r.snapshot.files[storedPath]; read {
		return nil
	}
	if r.buffer == nil {
		r.buffer = make([]byte, digestBufferBytes)
	}
	digest, head, err := digestOf(ctx, r.fsys, storedPath, r.buffer)
	if err != nil {
		return err
	}
	r.snapshot.files[storedPath] = fileRead{digest: digest, head: head}
	return nil
}

// digestBufferBytes is the buffer a file is streamed through, held once per
// read of a root rather than once per file.
const digestBufferBytes = 32 << 10

// digestOf streams the file name through a manifest.Digester by way of
// buffer, keeping its first emitters.MaxHeaderBytes, and asks ctx before
// opening and before each chunk, so a file of any size stops the read within
// one buffer of a cancel.
func digestOf(ctx context.Context, fsys rootFS, name string, buffer []byte) (string, []byte, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	digest, head, err := digestFile(ctx, fsys, name, buffer)
	if err != nil {
		return "", nil, fmt.Errorf("read %s: %w", pathquote.Quote(name), err)
	}
	return digest, head, nil
}

// digestFile opens name and streams it through a manifest.Digester by way of
// buffer, joining any close error so digestOf wraps every file error once.
func digestFile(ctx context.Context, fsys rootFS, name string, buffer []byte) (digest string, head []byte, err error) {
	file, err := fsys.Open(name)
	if err != nil {
		return "", nil, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	var digester manifest.Digester
	kept := headWriter{limit: emitters.MaxHeaderBytes}
	// contextReader hides the file too: an *os.File writes itself through a
	// buffer of its own, which CopyBuffer would let it do.
	if _, err = io.CopyBuffer(io.MultiWriter(&digester, &kept), contextReader(ctx, file), buffer); err != nil {
		return "", nil, err
	}
	return digester.Sum(), kept.bytes, nil
}

// readerFunc is a read a function makes.
type readerFunc func(p []byte) (int, error)

func (read readerFunc) Read(p []byte) (int, error) { return read(p) }

// contextReader returns source asking ctx before each read, so a read of any
// size stops within one read of a cancel. The OpenAPI compiler's doctree holds
// the same reader for its parser; neither package may import the other, and a
// type this small earns no package beneath both.
func contextReader(ctx context.Context, source io.Reader) io.Reader {
	return readerFunc(func(p []byte) (int, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		return source.Read(p)
	})
}

// headWriter keeps the first limit bytes written to it and accepts the rest.
type headWriter struct {
	bytes []byte
	limit int
}

func (w *headWriter) Write(p []byte) (int, error) {
	w.bytes = append(w.bytes, p[:min(len(p), w.limit-len(w.bytes))]...)
	return len(p), nil
}

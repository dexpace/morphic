// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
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
	// what decoding one and judging its paths holds
	// (docs/emitters/write-integrate.md#what-the-manifest-records).
	maxManifestBytes = 64 << 20
)

// reader fills a snapshot from a volume, reading each directory once and each
// file once, by its actual path, through one buffer made at its first file.
type reader struct {
	volume volume
	folds  map[string]string
	view   *snapshot
	buffer []byte
}

// newReader returns a reader of opened with an empty snapshot.
func newReader(opened volume) *reader {
	return &reader{
		volume: opened, folds: make(map[string]string),
		view: &snapshot{files: make(map[string]fileRead), found: make(map[string][]foundEntry)},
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

// foldPath returns spelled folded segment by segment through fold, as a
// volume compares a path.
func foldPath(fold segmentFolder, spelled string) string {
	folded, _ := foldedPrefixes(fold, spelled, nil)
	return folded
}

// foldedPrefixes returns spelled folded as foldPath folds it, and appends to
// ends where each of its prefixes ends in spelled and in the fold, so a
// prefix's fold is a slice of the one string rather than a string of its
// own: spelling every prefix whole costs the path's depth times its bytes.
func foldedPrefixes(fold segmentFolder, spelled string, ends []prefixEnd) (string, []prefixEnd) {
	var folded strings.Builder
	folded.Grow(len(spelled))
	var start int
	for segment := range strings.SplitSeq(spelled, "/") {
		if start > 0 {
			folded.WriteByte('/')
		}
		folded.WriteString(fold(segment))
		start += len(segment) + 1
		if ends != nil {
			ends = append(ends, prefixEnd{spelled: start - 1, folded: folded.Len()})
		}
	}
	return folded.String(), ends
}

// prefixEnd is where a prefix of a path ends, in the path as spelled and as
// folded.
type prefixEnd struct {
	spelled, folded int
}

// list returns the listing of the actual directory. Exploration asks for each
// directory once.
func (r *reader) list(ctx context.Context, directory string) (*listing, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	directoryEntries, err := r.volume.ReadDir(ctx, volumeName(directory), maxListedEntries)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", pathquote.Quote(volumeName(directory)), err)
	}
	entries := make([]entry, len(directoryEntries))
	for index, directoryEntry := range directoryEntries {
		entries[index] = entry{name: directoryEntry.Name(), kind: kindOf(directoryEntry.Type())}
	}
	listed := newListing(entries, r.fold)
	listed.actual = directory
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

// askVolume asks the volume what it answers segment with in the directory
// listed, where no entry is listed under segment but those at candidates fold
// as it does, and records the one it names. An answer that is none of them is
// the root changing while it is read.
func (r *reader) askVolume(ctx context.Context, listed *listing, foldKey, segment string, candidates []int) error {
	asked := join(listed.actual, segment)
	answered, err := lstat(ctx, r.volume, asked)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", pathquote.Quote(asked), err)
	}
	index, matched, err := r.matchEntry(ctx, listed, foldKey, segment, answered, candidates)
	if err != nil {
		return err
	}
	if !matched {
		return fmt.Errorf("read %s: the volume answers it with an entry its directory does not list", pathquote.Quote(asked))
	}
	if listed.joined == nil {
		listed.joined = make(map[string]int)
	}
	listed.joined[segment] = index
	return nil
}

// matchEntry finds the candidate index whose FileInfo SameFile joins with
// answered, narrowing multi-entry fold buckets through progressively coarser
// keys (decomposition, uppercased decomposition, simple-folded decomposition)
// before scanning any remaining candidates, checking each candidate at most
// once.
func (r *reader) matchEntry(ctx context.Context, listed *listing, foldKey, segment string, answered fs.FileInfo, candidates []int) (int, bool, error) {
	if len(candidates) <= 1 {
		return r.matchCandidate(ctx, listed, answered, candidates, nil)
	}
	var tried []int
	for level := range narrowCount {
		subset := listed.narrowCandidates(level, foldKey, segment, candidates)
		index, matched, err := r.matchCandidate(ctx, listed, answered, subset, tried)
		if err != nil || matched {
			return index, matched, err
		}
		// Each coarser narrowing key maps equal finer keys alike, so every
		// previously tried slice is a sorted subsequence of the next.
		tried = subset
	}
	return r.matchCandidate(ctx, listed, answered, candidates, tried)
}

// matchCandidate returns the first entry index in candidates, skipping any in
// skipped (a sorted subsequence of candidates), whose FileInfo SameFile joins
// with answered.
func (r *reader) matchCandidate(ctx context.Context, listed *listing, answered fs.FileInfo, candidates, skipped []int) (int, bool, error) {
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
		if r.volume.SameFile(answered, candidate) {
			return index, true, nil
		}
	}
	return 0, false, nil
}

// candidateInfo returns the FileInfo of listed's entry at index, describing it
// once and keeping the result in listed.infos for other spellings folding alike.
func (r *reader) candidateInfo(ctx context.Context, listed *listing, index int) (fs.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if info, ok := listed.infos[index]; ok {
		return info, nil
	}
	actual := join(listed.actual, listed.entries[index].name)
	info, err := r.volume.Lstat(actual)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", pathquote.Quote(actual), err)
	}
	if listed.infos == nil {
		listed.infos = make(map[int]fs.FileInfo)
	}
	listed.infos[index] = info
	return info, nil
}

// foldedPath is a folded path the reads explore: the segments paths spell its
// last segment with, and the folded paths one segment beneath it. Its key is a
// slice of the fold of the first path through it. Most have one spelling and at
// most one child, so each map is made only for a second.
type foldedPath struct {
	// child is the first child, under its folded segment childKey, and
	// children each other one.
	childKey string
	child    *foldedPath
	children map[string]*foldedPath
	// spelling is the first segment a path spells it with, and others each
	// other one.
	spelling string
	others   map[string]bool
	key      string
}

// childAt returns the child under the folded segment key. No segment is
// empty, so none matches the key of a child not set.
func (f *foldedPath) childAt(key string) (*foldedPath, bool) {
	if f.childKey == key {
		return f.child, true
	}
	child, ok := f.children[key]
	return child, ok
}

// addChild records child under the folded segment key.
func (f *foldedPath) addChild(key string, child *foldedPath) {
	if f.child == nil {
		f.childKey, f.child = key, child
		return
	}
	if f.children == nil {
		f.children = make(map[string]*foldedPath)
	}
	f.children[key] = child
}

// addSpelling records segment as a spelling of the folded path.
func (f *foldedPath) addSpelling(segment string) {
	switch {
	case f.spelling == "":
		f.spelling = segment
	case segment != f.spelling:
		if f.others == nil {
			f.others = make(map[string]bool)
		}
		f.others[segment] = true
	}
}

// spellings returns the segments paths spell the folded path with, in byte
// order.
func (f *foldedPath) spellings() []string {
	all := append(slices.Collect(maps.Keys(f.others)), f.spelling)
	slices.Sort(all)
	return all
}

// visit is a folded path met at an actual directory: the one beneath parent at
// index, or the root, which has none.
type visit struct {
	path   *foldedPath
	parent *listing
	actual string
	index  int
}

// explore lists every directory each of paths passes through, under every
// spelling that folds as its own, and records what stands at each folded
// path in found, asking the volume which entry it answers each spelling with.
// Each actual directory is listed once: it folds to one folded path, and is
// met once in its parent's listing.
func (r *reader) explore(ctx context.Context, paths []string) error {
	pending := []visit{{path: r.foldTogether(paths)}}
	for len(pending) > 0 {
		next := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		beneath, err := r.visit(ctx, next)
		if err != nil {
			return err
		}
		pending = append(pending, beneath...)
	}
	for key := range r.view.found {
		slices.SortFunc(r.view.found[key], func(a, b foundEntry) int { return strings.Compare(a.actual, b.actual) })
	}
	return nil
}

// foldTogether returns the root of the folded paths each of paths passes
// through.
func (r *reader) foldTogether(paths []string) *foldedPath {
	root := &foldedPath{}
	// ends is reused from one path to the next, as a path's ends are read
	// once.
	ends := make([]prefixEnd, 0, maxWalkDepth)
	for _, spelled := range paths {
		var folded string
		folded, ends = foldedPrefixes(r.fold, spelled, ends[:0])
		var start int
		at := root
		for _, end := range ends {
			segment := spelled[start:end.spelled]
			key := r.fold(segment)
			child, ok := at.childAt(key)
			if !ok {
				child = &foldedPath{key: folded[:end.folded]}
				at.addChild(key, child)
			}
			child.addSpelling(segment)
			at, start = child, end.spelled+1
		}
	}
	return root
}

// visit lists the directory at was met at, joins the listing to its parent's
// and returns the directories beneath it that fold as a child of at's path.
func (r *reader) visit(ctx context.Context, at visit) ([]visit, error) {
	listed, err := r.list(ctx, at.actual)
	if err != nil {
		return nil, err
	}
	if at.parent == nil {
		r.view.root = listed
	} else {
		at.parent.addBeneath(at.index, listed)
	}
	var beneath []visit
	for _, key := range listed.foldsUnder(at.path) {
		child, _ := at.path.childAt(key)
		candidates := listed.byFold[key]
		for _, segment := range child.spellings() {
			if _, exact := listed.byName[segment]; exact {
				continue
			}
			if err = r.askVolume(ctx, listed, key, segment, candidates); err != nil {
				return nil, err
			}
		}
		for _, index := range candidates {
			candidate := listed.entries[index]
			actual := join(at.actual, candidate.name)
			r.view.found[child.key] = append(r.view.found[child.key], foundEntry{actual: actual, kind: candidate.kind})
			if candidate.kind == kindDirectory {
				beneath = append(beneath, visit{path: child, parent: listed, actual: actual, index: index})
			}
		}
	}
	return beneath, nil
}

// readFiles reads each file a path resolves to, and each file standing under
// another spelling of a held path, which the judge reads as the path's.
func (r *reader) readFiles(ctx context.Context, held, listed []string) error {
	for _, spelled := range append(slices.Clone(held), listed...) {
		if resolved := r.view.resolve(spelled); resolved.kind == kindFile {
			if err := r.readFile(ctx, resolved.actual); err != nil {
				return err
			}
		}
	}
	for _, spelled := range held {
		for _, found := range r.view.found[foldPath(r.fold, spelled)] {
			if found.kind != kindFile {
				continue
			}
			if err := r.readFile(ctx, found.actual); err != nil {
				return err
			}
		}
	}
	return nil
}

// readFile reads the actual file the first time it is asked for: its digest,
// streamed, and the bytes a marker would stand in.
func (r *reader) readFile(ctx context.Context, actual string) error {
	if _, read := r.view.files[actual]; read {
		return nil
	}
	if r.buffer == nil {
		r.buffer = make([]byte, digestBufferBytes)
	}
	digest, head, err := digestOf(ctx, r.volume, actual, r.buffer)
	if err != nil {
		return err
	}
	r.view.files[actual] = fileRead{digest: digest, head: head}
	return nil
}

// digestBufferBytes is the buffer a file is streamed through, held once per
// read of a root rather than once per file.
const digestBufferBytes = 32 << 10

// digestOf streams the file name through a manifest.Digester by way of
// buffer, keeping its first emitters.MaxHeaderBytes, and asks ctx before
// opening and before each chunk, so a file of any size stops the read within
// one buffer of a cancel.
func digestOf(ctx context.Context, opened volume, name string, buffer []byte) (string, []byte, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	digest, head, err := digestFile(ctx, opened, name, buffer)
	if err != nil {
		return "", nil, fmt.Errorf("read %s: %w", pathquote.Quote(name), err)
	}
	return digest, head, nil
}

// digestFile opens name and streams it through a manifest.Digester by way of
// buffer, joining any close error so digestOf wraps every file error once.
func digestFile(ctx context.Context, opened volume, name string, buffer []byte) (digest string, head []byte, err error) {
	file, err := opened.Open(name)
	if err != nil {
		return "", nil, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	var digester manifest.Digester
	kept := headWriter{limit: emitters.MaxHeaderBytes}
	// stoppable hides the file too: an *os.File writes itself through a buffer
	// of its own, which CopyBuffer would let it do.
	if _, err = io.CopyBuffer(io.MultiWriter(&digester, &kept), stoppable(ctx, file), buffer); err != nil {
		return "", nil, err
	}
	return digester.Sum(), kept.bytes, nil
}

// readerFunc is a read a function makes.
type readerFunc func(p []byte) (int, error)

func (read readerFunc) Read(p []byte) (int, error) { return read(p) }

// stoppable returns source asking ctx before each read, so a read of any size
// stops within one read of a cancel. The OpenAPI compiler's doctree holds the
// same reader for its parser; neither package may import the other, and a
// type this small earns no package beneath both.
func stoppable(ctx context.Context, source io.Reader) io.Reader {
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

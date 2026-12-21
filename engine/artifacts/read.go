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
	// maxManifestBytes bounds what planning reads of either manifest: a file's
	// entry is its path and 121 bytes, so about 500,000 files of 11-byte
	// paths, and decoding allocates about 4.4 times what it reads.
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

// newReader returns a reader of volume with an empty snapshot.
func newReader(read volume) *reader {
	return &reader{
		volume: read, folds: make(map[string]string),
		view: &snapshot{
			listings: make(map[string]listing),
			answers:  make(map[spelling]string),
			files:    make(map[string]fileRead),
			found:    make(map[string][]foundEntry),
		},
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
func foldPath(fold func(string) string, spelled string) string {
	folded, _ := foldedPrefixes(fold, spelled, nil)
	return folded
}

// foldedPrefixes returns spelled folded as foldPath folds it, and appends to
// ends where each of its prefixes ends in spelled and in the fold, so a
// prefix's fold is a slice of the one string rather than a string of its
// own: spelling every prefix whole costs the path's depth times its bytes.
func foldedPrefixes(fold func(string) string, spelled string, ends []prefixEnd) (string, []prefixEnd) {
	var folded strings.Builder
	folded.Grow(len(spelled))
	start := 0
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

// list reads the listing of the actual directory into the snapshot.
// Exploration asks for each directory once.
func (r *reader) list(ctx context.Context, directory string) (listing, error) {
	if err := ctx.Err(); err != nil {
		return listing{}, err
	}
	dirEntries, err := r.volume.ReadDir(volumeName(directory), maxListedEntries)
	if err != nil {
		return listing{}, fmt.Errorf("list %s: %w", pathquote.Quote(volumeName(directory)), err)
	}
	entries := make([]entry, len(dirEntries))
	for index, dirEntry := range dirEntries {
		entries[index] = entry{name: dirEntry.Name(), kind: kindOf(dirEntry.Type())}
	}
	listed := newListing(entries, r.fold)
	r.view.listings[directory] = listed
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
		return kindLink
	}
}

// answer asks the volume what it answers segment with in the actual
// directory, where no entry is listed under segment but those at candidates
// fold as it does, and records the one it names. An answer that is none of
// them is the root changing while it is read.
func (r *reader) answer(directory, segment string, listed listing, candidates []int) error {
	answered, err := r.volume.Lstat(join(directory, segment))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", pathquote.Quote(join(directory, segment)), err)
	}
	for _, index := range candidates {
		name := listed.entries[index].name
		candidate, err := r.volume.Lstat(join(directory, name))
		if err != nil {
			return fmt.Errorf("read %s: %w", pathquote.Quote(join(directory, name)), err)
		}
		if r.volume.SameFile(answered, candidate) {
			r.view.answers[spelling{directory: directory, segment: segment}] = name
			return nil
		}
	}
	return fmt.Errorf("read %s: the volume answers it with an entry its directory does not list", pathquote.Quote(join(directory, segment)))
}

// node is a folded path the reads explore: the segments paths spell it with,
// and the folded segments beneath it. Its key is a slice of the fold of the
// first path through it. Most nodes have one spelling and at most one child,
// so each map is made only for a second.
type node struct {
	// child is the first child, under its folded segment childKey, and
	// children each other one.
	childKey string
	child    *node
	children map[string]*node
	// spelling is the first segment a path spells the node with, and others
	// each other one.
	spelling string
	others   map[string]bool
	key      string
}

// childAt returns the child under the folded segment key.
func (n *node) childAt(key string) (*node, bool) {
	if n.child != nil && n.childKey == key {
		return n.child, true
	}
	child, ok := n.children[key]
	return child, ok
}

// addChild records child under the folded segment key.
func (n *node) addChild(key string, child *node) {
	if n.child == nil {
		n.childKey, n.child = key, child
		return
	}
	if n.children == nil {
		n.children = make(map[string]*node)
	}
	n.children[key] = child
}

// childKeys returns the folded segments of the node's children, in byte order.
func (n *node) childKeys() []string {
	if n.child == nil {
		return nil
	}
	keys := append(slices.Collect(maps.Keys(n.children)), n.childKey)
	slices.Sort(keys)
	return keys
}

// addSpelling records segment as a spelling of the node.
func (n *node) addSpelling(segment string) {
	switch {
	case n.spelling == "":
		n.spelling = segment
	case segment != n.spelling:
		if n.others == nil {
			n.others = make(map[string]bool)
		}
		n.others[segment] = true
	}
}

// spellings returns the segments paths spell the node with, in byte order.
func (n *node) spellings() []string {
	all := append(slices.Collect(maps.Keys(n.others)), n.spelling)
	slices.Sort(all)
	return all
}

// visit is a node met at an actual directory.
type visit struct {
	at        *node
	directory string
}

// explore lists every directory each of paths passes through, under every
// spelling that folds as its own, and records what stands at each folded
// path in found, asking the volume which entry it answers each spelling with.
// Each actual directory is listed once: it folds to one node, and is met
// once in its parent's listing.
func (r *reader) explore(ctx context.Context, paths []string) error {
	root := &node{}
	// ends is reused from one path to the next, as a path's ends are read
	// once.
	ends := make([]prefixEnd, 0, maxWalkDepth)
	for _, spelled := range paths {
		var folded string
		folded, ends = foldedPrefixes(r.fold, spelled, ends[:0])
		at, start := root, 0
		for _, end := range ends {
			segment := spelled[start:end.spelled]
			key := r.fold(segment)
			child, ok := at.childAt(key)
			if !ok {
				child = &node{key: folded[:end.folded]}
				at.addChild(key, child)
			}
			child.addSpelling(segment)
			at, start = child, end.spelled+1
		}
	}
	pending := []visit{{at: root}}
	for len(pending) > 0 {
		next := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		found, err := r.visit(ctx, next)
		if err != nil {
			return err
		}
		pending = append(pending, found...)
	}
	for key := range r.view.found {
		slices.SortFunc(r.view.found[key], func(a, b foundEntry) int { return strings.Compare(a.actual, b.actual) })
	}
	return nil
}

// visit lists the directory a node was met at and returns the directories
// beneath it that fold as the node's children.
func (r *reader) visit(ctx context.Context, at visit) ([]visit, error) {
	listed, err := r.list(ctx, at.directory)
	if err != nil {
		return nil, err
	}
	var beneath []visit
	for _, key := range at.at.childKeys() {
		child, _ := at.at.childAt(key)
		candidates := listed.byFold[key]
		if len(candidates) == 0 {
			continue
		}
		for _, segment := range child.spellings() {
			if _, exact := listed.byName[segment]; exact {
				continue
			}
			if err := r.answer(at.directory, segment, listed, candidates); err != nil {
				return nil, err
			}
		}
		for _, index := range candidates {
			met := listed.entries[index]
			actual := join(at.directory, met.name)
			r.view.found[child.key] = append(r.view.found[child.key], foundEntry{actual: actual, kind: met.kind})
			if met.kind == kindDirectory {
				beneath = append(beneath, visit{at: child, directory: actual})
			}
		}
	}
	return beneath, nil
}

// readFiles reads each file a path resolves to, and each file standing under
// another spelling of a held path, which the judge reads as the path's.
func (r *reader) readFiles(ctx context.Context, held, listed []string) error {
	for _, spelled := range append(slices.Clone(held), listed...) {
		if met := r.view.resolve(spelled); met.kind == kindFile {
			if err := r.readFile(ctx, met.actual); err != nil {
				return err
			}
		}
	}
	for _, spelled := range held {
		for _, met := range r.view.found[foldPath(r.fold, spelled)] {
			if met.kind != kindFile {
				continue
			}
			if err := r.readFile(ctx, met.actual); err != nil {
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
	if err := ctx.Err(); err != nil {
		return err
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
// buffer, keeping its first emitters.MaxHeaderBytes, and asks ctx before each
// chunk, so a file of any size stops the read within one buffer of a cancel.
func digestOf(ctx context.Context, read volume, name string, buffer []byte) (digest string, head []byte, err error) {
	file, err := read.Open(name)
	if err != nil {
		return "", nil, fmt.Errorf("read %s: %w", pathquote.Quote(name), err)
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	var digester manifest.Digester
	kept := headWriter{limit: emitters.MaxHeaderBytes}
	// stoppable hides the file too: an *os.File writes itself through a buffer
	// of its own, which CopyBuffer would let it do.
	if _, err := io.CopyBuffer(io.MultiWriter(&digester, &kept), stoppable(ctx, file), buffer); err != nil {
		return "", nil, fmt.Errorf("read %s: %w", pathquote.Quote(name), err)
	}
	return digester.Sum(), kept.bytes, nil
}

// readerFunc is a read a function makes.
type readerFunc func(p []byte) (int, error)

func (read readerFunc) Read(p []byte) (int, error) { return read(p) }

// stoppable returns reader asking ctx before each read, so a read of any size
// stops within one read of a cancel. The OpenAPI compiler's doctree holds the
// same reader for its parser; neither package may import the other, and a
// type this small earns no package beneath both.
func stoppable(ctx context.Context, reader io.Reader) io.Reader {
	return readerFunc(func(p []byte) (int, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		return reader.Read(p)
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

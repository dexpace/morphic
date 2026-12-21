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
	// maxManifestBytes bounds what planning reads of either manifest: about
	// 600,000 files at the size one records each, and decoding allocates about
	// 4.4 times what it reads.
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
	segments := strings.Split(spelled, "/")
	for index, segment := range segments {
		segments[index] = fold(segment)
	}
	return strings.Join(segments, "/")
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
// and the folded segments beneath it.
type node struct {
	children  map[string]*node
	spellings map[string]bool
	key       string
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
	root := &node{children: make(map[string]*node)}
	for _, spelled := range paths {
		at := root
		for segment := range strings.SplitSeq(spelled, "/") {
			key := r.fold(segment)
			child, ok := at.children[key]
			if !ok {
				child = &node{children: make(map[string]*node), spellings: make(map[string]bool), key: join(at.key, key)}
				at.children[key] = child
			}
			child.spellings[segment] = true
			at = child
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
		slices.SortFunc(r.view.found[key], func(one, other foundEntry) int { return strings.Compare(one.actual, other.actual) })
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
	for _, key := range slices.Sorted(maps.Keys(at.at.children)) {
		child := at.at.children[key]
		candidates := listed.byFold[key]
		if len(candidates) == 0 {
			continue
		}
		for _, segment := range slices.Sorted(maps.Keys(child.spellings)) {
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
// stops within one read of a cancel.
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

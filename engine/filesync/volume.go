// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/dexpace/morphic/engine/internal/atomicfile"
	"github.com/dexpace/morphic/pathfmt"
)

// listingBatch is how many entries one read of a directory takes, so a
// directory is listed in bounded steps.
const listingBatch = 1024

// errLimitExceeded is wrapped where a root cannot be reconciled within
// planning's bounds: a listing of more than maxListedEntries, a path of more
// than maxWalkDepth segments, or a manifest or a write journal the plan
// would write past the maxManifestBytes planning reads back.
var errLimitExceeded = errors.New("the output root cannot be reconciled within its bounds")

// rootFS is what planning reads of an output root and applying does to it,
// every read and every operation through it, so a test hands one that fails
// or is cut at any call, or behaves as another kind of volume does. Each name
// is relative to the root and forward-slashed, "." the root. An error leaves
// the name out, for the caller to quote within its message's bound.
type rootFS interface {
	// Lstat describes name, not following a symlink at its last segment. A
	// name no entry of the volume can have, longer than it takes or holding a
	// NUL, does not exist: its error wraps fs.ErrNotExist.
	Lstat(name string) (fs.FileInfo, error)
	// ReadDir returns the directory name's entries sorted by name bytes, read
	// in batches of at most limit and one, asking ctx before each batch, and an
	// error wrapping errLimitExceeded past limit entries, so a limit of 0 reads
	// one entry at most.
	ReadDir(ctx context.Context, name string, limit int) ([]fs.DirEntry, error)
	// Open opens the file name for a streaming read.
	Open(name string) (io.ReadCloser, error)
	// SameFile reports whether two descriptions are of one file.
	SameFile(one, other fs.FileInfo) bool
	// Remove removes the file or the empty directory name, refusing a
	// directory holding anything.
	Remove(name string) error
	// Mkdir makes the directory name, its parent existing.
	Mkdir(name string) error
	// Replace replaces name with content through temporary, one segment in name's
	// directory, which must exist (atomicfile.ReplaceInRoot).
	Replace(ctx context.Context, name, temporary string, content []byte) error
	// Sync makes durable what the renames, removals and directories made in
	// the directory name changed, so a power loss cannot take them back.
	Sync(name string) error
	// Close releases the root.
	Close() error
}

// opener opens the output root at an absolute path. An error wrapping
// fs.ErrNotExist is a root that does not exist yet and can be made, which
// planning reads as empty.
type opener func(root string) (rootFS, error)

// creator makes the output root and each directory above it, as applying a
// changeset whose root Reconcile found absent does.
type creator func(root string) error

// newDirectoryPermissions is the mode a directory a write needs is made with,
// narrowed by the umask as a generated tree's other directories are: its
// files are an SDK, so the owner's umask decides who reads them.
const newDirectoryPermissions fs.FileMode = 0o777

// createRoot is the creator over the disk.
func createRoot(root string) error {
	return pathfmt.StripErrorPath(os.MkdirAll(root, newDirectoryPermissions))
}

// errDanglingSymlink reports a root that is, or lies under, a symlink whose
// target does not exist: making the root through it fails, since the symlink's
// name is taken, so it is refused before any root is written.
var errDanglingSymlink = errors.New("a dangling symlink blocks the output root; make the directory it leads to")

// openRoot is the opener over the disk: an os.Root, which refuses a symlink
// leading out of the root. What is no directory is refused before it is opened,
// since opening a FIFO waits for a writer, past any cancel. A trailing slash,
// which has the system refuse it in the one call, is no substitute: macOS can
// pass over it (os/root_test.go, go1.27.5). So a FIFO put there between the
// two calls still blocks, as in osRoot.Open. A root Stat cannot read is left to
// the open, whose error says why.
func openRoot(root string) (rootFS, error) {
	if info, err := os.Stat(root); err == nil && !info.IsDir() {
		return nil, errors.New("the output root is not a directory")
	}
	fsys, err := os.OpenRoot(root)
	if errors.Is(err, fs.ErrNotExist) {
		if symlink, dangles := danglingSymlink(root); dangles {
			return nil, fmt.Errorf("%s: %w", pathfmt.Quote(symlink), errDanglingSymlink)
		}
	}
	if err != nil {
		return nil, pathfmt.StripErrorPath(err)
	}
	return osRoot{root: fsys}, nil
}

// danglingSymlink returns the deepest name of root, an absolute path that does
// not exist, that does, and whether it is a symlink whose target does not
// exist. The walk up ends at the file system's root at the latest, which exists.
func danglingSymlink(root string) (string, bool) {
	at := filepath.Clean(root)
	for at != filepath.Dir(at) {
		if _, err := os.Lstat(at); err == nil {
			break
		}
		at = filepath.Dir(at)
	}
	_, err := os.Stat(at)
	return at, errors.Is(err, fs.ErrNotExist)
}

// osRoot is a rootFS over an os.Root.
type osRoot struct {
	root *os.Root
}

func (r osRoot) Lstat(name string) (fs.FileInfo, error) {
	info, err := r.root.Lstat(name)
	return info, lookupError(err)
}

// lookupError returns err, what an Lstat failed with, its path left out, and
// adds fs.ErrNotExist where no entry of the volume can have the name: a segment
// past NAME_MAX, which POSIX answers with ENAMETOOLONG, or one holding a NUL,
// which Go answers with EINVAL before any system call
// (syscall.ByteSliceFromString). No path is too long as a whole, since os.Root
// looks it up segment by segment. An operation's EINVAL can say something
// else, as a sync's does, so no other error is passed here.
func lookupError(err error) error {
	err = pathfmt.StripErrorPath(err)
	if errors.Is(err, syscall.ENAMETOOLONG) || errors.Is(err, syscall.EINVAL) {
		return fmt.Errorf("%w: %w", err, fs.ErrNotExist)
	}
	return err
}

func (r osRoot) ReadDir(ctx context.Context, name string, limit int) (entries []fs.DirEntry, err error) {
	directory, err := r.root.Open(name)
	if err != nil {
		return nil, pathfmt.StripErrorPath(err)
	}
	defer func() { err = errors.Join(err, pathfmt.StripErrorPath(directory.Close())) }()
	for {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		batch, readErr := directory.ReadDir(min(listingBatch, limit+1))
		entries = append(entries, batch...)
		if len(entries) > limit {
			return nil, fmt.Errorf("it holds more than %d entries: %w", limit, errLimitExceeded)
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, pathfmt.StripErrorPath(readErr)
		}
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}

// Open opens name to read, refusing what is no regular file by then: a
// listing found a file there, but another entry can exist there by the time
// it is opened, as engine/docloader's judgeOpened says of a spec. A FIFO swapped
// in before the open still blocks it, past a cancel: only a process racing
// the run can do that, never a generation, and the non-blocking open that
// would not wait is missing on the wasm ports the engine builds for.
func (r osRoot) Open(name string) (io.ReadCloser, error) {
	file, err := r.root.Open(name)
	if err != nil {
		return nil, pathfmt.StripErrorPath(err)
	}
	info, err := file.Stat()
	// A Stat of a file just opened fails only where the disk does, which no
	// test reaches, and it then returns no info to read.
	if err == nil && !info.Mode().IsRegular() {
		err = errors.New("it is no regular file by the time it is read")
	}
	if err != nil {
		return nil, errors.Join(pathfmt.StripErrorPath(err), pathfmt.StripErrorPath(file.Close()))
	}
	return pathlessFile{file: file}, nil
}

// pathlessFile wraps an open file so Read and Close errors leave out the raw
// OS path, for callers to quote within their message's bound.
type pathlessFile struct {
	file *os.File
}

func (f pathlessFile) Read(p []byte) (int, error) {
	read, err := f.file.Read(p)
	return read, pathfmt.StripErrorPath(err)
}

func (f pathlessFile) Close() error {
	return pathfmt.StripErrorPath(f.file.Close())
}

func (osRoot) SameFile(one, other fs.FileInfo) bool { return os.SameFile(one, other) }

func (r osRoot) Remove(name string) error { return pathfmt.StripErrorPath(r.root.Remove(name)) }

func (r osRoot) Mkdir(name string) error {
	return pathfmt.StripErrorPath(r.root.Mkdir(name, newDirectoryPermissions))
}

func (r osRoot) Replace(ctx context.Context, name, temporary string, content []byte) error {
	return atomicfile.ReplaceInRoot(ctx, r.root, name, temporary, func(written io.Writer) error {
		_, err := written.Write(content)
		return err
	})
}

func (r osRoot) Sync(name string) error { return syncDirectory(r.root.Open, name) }

// openDirectory is what syncDirectory does to the directory it opens.
type openDirectory interface {
	Sync() error
	Close() error
}

// syncDirectory opens the directory name through open, syncs it and closes it. A
// volume answering that it syncs no directory (EINVAL, ENOTSUP) is written
// without, as a volume that cannot make a rename durable leaves nothing to wait
// for.
func syncDirectory[Directory openDirectory](open func(name string) (Directory, error), name string) error {
	directory, err := open(name)
	if err != nil {
		return pathfmt.StripErrorPath(err)
	}
	if err = directory.Sync(); errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) {
		err = nil
	}
	return errors.Join(pathfmt.StripErrorPath(err), pathfmt.StripErrorPath(directory.Close()))
}

func (r osRoot) Close() error { return pathfmt.StripErrorPath(r.root.Close()) }

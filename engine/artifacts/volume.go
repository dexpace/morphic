// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// listingBatch is how many entries one read of a directory takes, so a
// directory is listed in bounded steps.
const listingBatch = 1024

// errPastBounds is wrapped where a root cannot be judged within planning's
// bounds: a listing of more than maxListedEntries, or a walk deeper than
// maxWalkDepth.
var errPastBounds = errors.New("the output root cannot be judged within its bounds")

// volume is what planning reads of an output root, every read through it, so
// a test hands one that fails at any call or answers as another kind of volume
// does. Each name is relative to the root and forward-slashed, "." the root.
type volume interface {
	// Lstat describes name, not following a link at its last segment.
	Lstat(name string) (fs.FileInfo, error)
	// ReadDir returns the directory name's entries sorted by name bytes, read
	// in batches, and an error wrapping errPastBounds past limit entries.
	ReadDir(name string, limit int) ([]fs.DirEntry, error)
	// Open opens the file name for a streaming read.
	Open(name string) (io.ReadCloser, error)
	// SameFile reports whether two descriptions are of one file.
	SameFile(one, other fs.FileInfo) bool
	// Close releases the root.
	Close() error
}

// opener opens the output root at an absolute path. An error wrapping
// fs.ErrNotExist is a root that does not exist yet, which planning reads as
// empty.
type opener func(root string) (volume, error)

// openRoot is the opener over the disk: an os.Root, which refuses a link
// leading out of the root.
func openRoot(root string) (volume, error) {
	opened, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	return rootVolume{root: opened}, nil
}

// rootVolume is a volume over an os.Root.
type rootVolume struct {
	root *os.Root
}

func (v rootVolume) Lstat(name string) (fs.FileInfo, error) { return v.root.Lstat(name) }

func (v rootVolume) ReadDir(name string, limit int) (entries []fs.DirEntry, err error) {
	directory, err := v.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, directory.Close()) }()
	for {
		batch, readErr := directory.ReadDir(listingBatch)
		entries = append(entries, batch...)
		if len(entries) > limit {
			return nil, fmt.Errorf("directory %.64q holds more than %d entries: %w", name, limit, errPastBounds)
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	slices.SortFunc(entries, func(one, other fs.DirEntry) int { return strings.Compare(one.Name(), other.Name()) })
	return entries, nil
}

func (v rootVolume) Open(name string) (io.ReadCloser, error) {
	file, err := v.root.Open(name)
	if err != nil {
		return nil, err
	}
	return file, nil
}

func (rootVolume) SameFile(one, other fs.FileInfo) bool { return os.SameFile(one, other) }

func (v rootVolume) Close() error { return v.root.Close() }

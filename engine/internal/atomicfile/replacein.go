// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package atomicfile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/dexpace/morphic/pathquote"
)

// file is what replaceIn writes a temporary file through: an *os.File, or a
// test's double that fails one of its operations.
type file interface {
	io.Writer
	Chmod(mode fs.FileMode) error
	Sync() error
	Close() error
}

// fileOperations are the calls replaceIn makes that create and publish a
// temporary file, handed in so a test can fail each without permission bits.
type fileOperations struct {
	// create makes temporary in directory exclusively, at permissions narrowed by the umask.
	create func(directory *os.Root, temporary string, permissions fs.FileMode) (file, error)
	// rename publishes temporary over base, both in directory.
	rename func(directory *os.Root, temporary, base string) error
}

// diskOperations returns the operations ReplaceInRoot makes on the disk.
func diskOperations() fileOperations {
	return fileOperations{create: createExclusive, rename: (*os.Root).Rename}
}

// createExclusive opens temporary in directory for writing, refusing a name
// that exists there, as diskOperations' create.
func createExclusive(directory *os.Root, temporary string, permissions fs.FileMode) (file, error) {
	created, err := directory.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, permissions)
	if err != nil {
		return nil, err
	}
	return created, nil
}

// ReplaceInRoot atomically replaces name, a clean path under root, with what
// fill writes, through temporary, a new segment beside it its caller picked
// (docs/emitters/write-integrate.md#every-write-is-planned-before-the-verdict):
// made at name's mode, or 0666 narrowed by the umask, filled, synced, closed
// and renamed over name; a failure removes it. ctx is asked before the
// creation and the rename. It syncs no directory, follows a link to a directory
// inside the root, replaces a link at name only where its target lies under its
// directory, and leaves other hard links the old content. Its errors leave
// name out, for the caller to quote.
func ReplaceInRoot(ctx context.Context, root *os.Root, name, temporary string, fill func(io.Writer) error) error {
	return replaceInRoot(ctx, root, name, temporary, fill, diskOperations())
}

// replaceInRoot is ReplaceInRoot with its operations handed in.
func replaceInRoot(ctx context.Context, root *os.Root, name, temporary string, fill func(io.Writer) error, operations fileOperations) error {
	switch {
	case name == "":
		return errors.New("no path to replace")
	case name == "." || !filepath.IsLocal(name) || filepath.Clean(name) != name:
		return errors.New("not a clean path under its root")
	case root == nil:
		return errors.New("no root to replace it under")
	}
	if err := checkReplaceArguments(ctx, filepath.Base(name), temporary, fill); err != nil {
		return err
	}
	directory, err := root.OpenRoot(filepath.Dir(name))
	if err != nil {
		return fmt.Errorf("open its directory: %w", pathquote.WithoutPath(err))
	}
	err = replaceInDirectory(ctx, directory, filepath.Base(name), temporary, fill, operations)
	return errors.Join(err, pathquote.WithoutPath(directory.Close()))
}

// checkReplaceArguments refuses the rest of a call ReplaceInRoot cannot carry
// out before anything is read or created: a temporary that is not one segment,
// or is base's own name, a nil fill, and a nil or done ctx.
func checkReplaceArguments(ctx context.Context, base, temporary string, fill func(io.Writer) error) error {
	switch {
	case temporary == "." || !filepath.IsLocal(temporary) || filepath.Base(temporary) != temporary:
		return fmt.Errorf("temporary name %s is not one segment", pathquote.Quote(temporary))
	case temporary == base:
		return fmt.Errorf("temporary name %s is the output's own", pathquote.Quote(temporary))
	case fill == nil:
		return errors.New("nothing to fill it with")
	case ctx == nil:
		return errors.New("no context to replace it under")
	}
	return ctx.Err()
}

// replaceInDirectory replaces base in directory through temporary: created at the mode
// base holds, filled and closed, then renamed over base once ctx is asked. A
// failure once temporary exists removes it, the errors joined.
func replaceInDirectory(ctx context.Context, directory *os.Root, base, temporary string, fill func(io.Writer) error, operations fileOperations) error {
	permissions, exists, err := modeOf(directory, base)
	if err != nil {
		return err
	}
	created, err := operations.create(directory, temporary, permissions)
	if err != nil {
		return fmt.Errorf("create %s: %w", pathquote.Quote(temporary), pathquote.WithoutPath(err))
	}
	if err = fillAndClose(created, exists, permissions, fill); err != nil {
		return errors.Join(err, pathquote.WithoutPath(directory.Remove(temporary)))
	}
	// The last point a cancellation can stop the replace: the rename publishes.
	if err = ctx.Err(); err != nil {
		return errors.Join(err, pathquote.WithoutPath(directory.Remove(temporary)))
	}
	if err = operations.rename(directory, temporary, base); err != nil {
		return errors.Join(fmt.Errorf("rename %s over it: %w", pathquote.Quote(temporary), pathquote.WithoutPath(err)), pathquote.WithoutPath(directory.Remove(temporary)))
	}
	return nil
}

// modeOf returns the permission bits base holds in directory, a link followed to
// its target's, and whether it exists; a base that does not exist takes
// newFilePerm.
func modeOf(directory *os.Root, base string) (fs.FileMode, bool, error) {
	info, err := directory.Stat(base)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return newFilePerm, false, nil
	case err != nil:
		return 0, false, fmt.Errorf("stat it: %w", pathquote.WithoutPath(err))
	}
	return info.Mode().Perm(), true, nil
}

// fillAndClose gives created an existing destination's mode exactly, before
// fill writes a byte, then fills, syncs and closes it. A failure before the
// close closes it too, the errors joined.
func fillAndClose(created file, exists bool, permissions fs.FileMode, fill func(io.Writer) error) error {
	if err := fillAndSync(created, exists, permissions, fill); err != nil {
		return errors.Join(err, pathquote.WithoutPath(created.Close()))
	}
	if err := created.Close(); err != nil {
		return fmt.Errorf("close: %w", pathquote.WithoutPath(err))
	}
	return nil
}

// fillAndSync is what fillAndClose does before the close: the mode, the fill,
// the sync.
func fillAndSync(created file, exists bool, permissions fs.FileMode, fill func(io.Writer) error) error {
	if exists {
		if err := created.Chmod(permissions); err != nil {
			return fmt.Errorf("chmod: %w", pathquote.WithoutPath(err))
		}
	}
	if err := fill(pathlessWriter{writer: created}); err != nil {
		return err
	}
	if err := created.Sync(); err != nil {
		return fmt.Errorf("sync: %w", pathquote.WithoutPath(err))
	}
	return nil
}

// pathlessWriter wraps an open file writer so Write errors leave out the raw
// OS path, while errors returned directly by fill stay untouched.
type pathlessWriter struct {
	writer io.Writer
}

func (w pathlessWriter) Write(p []byte) (int, error) {
	written, err := w.writer.Write(p)
	return written, pathquote.WithoutPath(err)
}

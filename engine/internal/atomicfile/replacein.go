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
)

// file is what replaceIn writes a temporary file through: an *os.File, or a
// test's double that fails one of its steps.
type file interface {
	io.Writer
	Chmod(mode fs.FileMode) error
	Sync() error
	Close() error
}

// steps are the calls replaceIn makes that create and publish a temporary
// file, handed in so a test can fail each without permission bits.
type steps struct {
	// create makes temporary in directory exclusively, at permissions narrowed by the umask.
	create func(directory *os.Root, temporary string, permissions fs.FileMode) (file, error)
	// rename publishes temporary over base, both in directory.
	rename func(directory *os.Root, temporary, base string) error
}

// diskSteps returns the steps ReplaceIn takes on the disk.
func diskSteps() steps {
	return steps{create: createExclusive, rename: (*os.Root).Rename}
}

// createExclusive opens temporary in directory for writing, refusing an entry standing
// there, as diskSteps' create.
func createExclusive(directory *os.Root, temporary string, permissions fs.FileMode) (file, error) {
	created, err := directory.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, permissions)
	if err != nil {
		return nil, err
	}
	return created, nil
}

// ReplaceIn atomically replaces name, a clean path under root, with what fill
// writes, through temporary, one segment its caller picked so a record made first
// names it (docs/emitters/write-integrate.md#every-write-is-planned-before-the-verdict).
// temporary is made where nothing stands in name's directory, at name's mode or
// else 0666 narrowed by the umask, then filled, synced, closed and renamed
// over name; a failure removes it. ctx is asked before the creation and the
// rename. It syncs no directory, follows a link to a directory inside the
// root, replaces a link at name only where its target shares its directory,
// and leaves other hard links the old content.
func ReplaceIn(ctx context.Context, root *os.Root, name, temporary string, fill func(io.Writer) error) error {
	return replaceIn(ctx, root, name, temporary, fill, diskSteps())
}

// replaceIn is ReplaceIn with its steps handed in.
func replaceIn(ctx context.Context, root *os.Root, name, temporary string, fill func(io.Writer) error, calls steps) error {
	switch {
	case name == "":
		return errors.New("replace output: no path to replace")
	case name == "." || !filepath.IsLocal(name) || filepath.Clean(name) != name:
		return fmt.Errorf("replace output %q: not a clean path under its root", name)
	case root == nil:
		return fmt.Errorf("replace output %q: no root to replace it under", name)
	}
	destination := filepath.Join(root.Name(), name)
	if err := checkCall(ctx, filepath.Base(name), temporary, fill); err != nil {
		return fmt.Errorf("replace output %q: %w", destination, err)
	}
	directory, err := root.OpenRoot(filepath.Dir(name))
	if err != nil {
		return fmt.Errorf("replace output %q: open its directory: %w", destination, err)
	}
	err = replaceInDirectory(ctx, directory, filepath.Base(name), temporary, fill, calls)
	if err != nil {
		err = fmt.Errorf("replace output %q: %w", destination, err)
	}
	return errors.Join(err, directory.Close())
}

// checkCall refuses the rest of a call ReplaceIn cannot carry out before
// anything is read or created: a temporary that is not one segment, or is base's
// own name, a nil fill, and a nil or done ctx.
func checkCall(ctx context.Context, base, temporary string, fill func(io.Writer) error) error {
	switch {
	case temporary == "" || temporary == "." || temporary == ".." || filepath.Base(temporary) != temporary:
		return fmt.Errorf("temporary name %q is not one segment", temporary)
	case temporary == base:
		return fmt.Errorf("temporary name %q is the output's own", temporary)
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
func replaceInDirectory(ctx context.Context, directory *os.Root, base, temporary string, fill func(io.Writer) error, calls steps) error {
	permissions, exists, err := modeOf(directory, base)
	if err != nil {
		return err
	}
	created, err := calls.create(directory, temporary, permissions)
	if err != nil {
		return fmt.Errorf("create %q: %w", temporary, err)
	}
	if err := fillAndClose(created, exists, permissions, fill); err != nil {
		return errors.Join(err, directory.Remove(temporary))
	}
	// The last point a cancellation can stop the replace: the rename publishes.
	if err := ctx.Err(); err != nil {
		return errors.Join(err, directory.Remove(temporary))
	}
	if err := calls.rename(directory, temporary, base); err != nil {
		return errors.Join(fmt.Errorf("rename %q over it: %w", temporary, err), directory.Remove(temporary))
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
		return 0, false, fmt.Errorf("stat it: %w", err)
	}
	return info.Mode().Perm(), true, nil
}

// fillAndClose gives created an existing destination's mode exactly, before
// fill writes a byte, then fills, syncs and closes it. A failure before the
// close closes it too, the errors joined.
func fillAndClose(created file, exists bool, permissions fs.FileMode, fill func(io.Writer) error) error {
	if err := filled(created, exists, permissions, fill); err != nil {
		return errors.Join(err, created.Close())
	}
	if err := created.Close(); err != nil {
		return fmt.Errorf("close: %w", err)
	}
	return nil
}

// filled is fillAndClose's steps before the close: the mode, the fill, the
// sync.
func filled(created file, exists bool, permissions fs.FileMode, fill func(io.Writer) error) error {
	if exists {
		if err := created.Chmod(permissions); err != nil {
			return fmt.Errorf("chmod: %w", err)
		}
	}
	if err := fill(created); err != nil {
		return err
	}
	if err := created.Sync(); err != nil {
		return fmt.Errorf("sync: %w", err)
	}
	return nil
}

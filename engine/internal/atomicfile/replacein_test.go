// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package atomicfile_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/engine/internal/atomicfile"
)

// errStep is the cause a failing step of a test's double returns.
var errStep = errors.New("step refused")

// openRoot opens a root at dir, closed when the test ends.
func openRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })
	return root
}

// failingFile is a temporary file whose step named by fails refuses, the
// real file's own close still made, so the file is closed either way.
type failingFile struct {
	atomicfile.File
	fails string
}

func (f failingFile) Chmod(mode fs.FileMode) error {
	if f.fails == "chmod" {
		return errStep
	}
	return f.File.Chmod(mode)
}

func (f failingFile) Sync() error {
	if f.fails == "sync" {
		return errStep
	}
	return f.File.Sync()
}

func (f failingFile) Close() error {
	err := f.File.Close()
	if f.fails == "close" {
		return errStep
	}
	return err
}

// creatingFailing returns a creation that makes the real file and hands
// back a double failing the step named.
func creatingFailing(fails string) func(*os.Root, string, fs.FileMode) (atomicfile.File, error) {
	create, _ := atomicfile.DiskSteps()
	return func(dir *os.Root, temp string, perm fs.FileMode) (atomicfile.File, error) {
		created, err := create(dir, temp, perm)
		if err != nil {
			return nil, err
		}
		return failingFile{File: created, fails: fails}, nil
	}
}

// TestReplaceIn_ReplacesAtomically pins the success path: a new name at the
// root's top, a new name in a directory under it, and an existing name, whose
// mode is kept, each hold the new bytes, with no temporary file left.
func TestReplaceIn_ReplacesAtomically(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, path string
		existing   fs.FileMode
	}{
		{name: "a new name at the top", path: "sdk.go"},
		{name: "a new name in a directory", path: filepath.Join("models", "pet.go")},
		{name: "an existing name", path: filepath.Join("models", "pet.go"), existing: 0o640},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			dest := filepath.Join(dir, tc.path)
			require.NoError(t, os.MkdirAll(filepath.Dir(dest), 0o755))
			if tc.existing != 0 {
				seed(t, dest, "stale\n", tc.existing)
			}

			require.NoError(t, atomicfile.ReplaceIn(t.Context(), openRoot(t, dir), tc.path, ".pet.go.0", writing("fresh\n")))

			assert.Equal(t, "fresh\n", contentOf(t, dest))
			assert.Equal(t, []string{filepath.Base(dest)}, entriesIn(t, filepath.Dir(dest)), "no temporary file survives")
			if tc.existing != 0 {
				assert.Equal(t, tc.existing, modeOf(t, dest), "the destination keeps its mode")
			}
		})
	}
}

// TestReplaceIn_NewFileTakesTheUmaskNarrowedMode pins that a destination that
// did not exist is made as os.Create makes one: 0666 narrowed by the umask,
// which the temporary file holds while it is filled too.
func TestReplaceIn_NewFileTakesTheUmaskNarrowedMode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var filling fs.FileMode
	fill := func(w io.Writer) error {
		filling = modeOf(t, filepath.Join(dir, ".ir.json.3"))
		return writing("new\n")(w)
	}

	require.NoError(t, atomicfile.ReplaceIn(t.Context(), openRoot(t, dir), "ir.json", ".ir.json.3", fill))

	assert.Equal(t, processCreationMode(t), filling)
	assert.Equal(t, processCreationMode(t), modeOf(t, filepath.Join(dir, "ir.json")))
}

// TestReplaceIn_ContentIsNeverWiderThanTheDestination pins that the new
// content is held at the destination's exact mode before the fill writes a
// byte, a mode the umask would narrow included.
func TestReplaceIn_ContentIsNeverWiderThanTheDestination(t *testing.T) {
	t.Parallel()
	for _, mode := range []fs.FileMode{0o400, 0o600, 0o640, 0o644, 0o666} {
		t.Run(mode.String(), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			dest := filepath.Join(dir, "ir.json")
			seed(t, dest, "old\n", mode)
			var filling fs.FileMode
			fill := func(w io.Writer) error {
				filling = modeOf(t, filepath.Join(dir, ".ir.json.0"))
				return writing("new\n")(w)
			}

			require.NoError(t, atomicfile.ReplaceIn(t.Context(), openRoot(t, dir), "ir.json", ".ir.json.0", fill))

			assert.Equal(t, mode, filling, "holding the destination's mode exactly while it is filled")
			assert.Equal(t, mode, modeOf(t, dest))
			assert.Equal(t, "new\n", contentOf(t, dest))
		})
	}
}

// TestReplaceIn_WritesThroughTheNameItIsGiven pins where the temporary file
// goes: under the name its caller picked, in the destination's own directory
// and not at the root's top, so a record made before the write names it.
func TestReplaceIn_WritesThroughTheNameItIsGiven(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	models := filepath.Join(dir, "models")
	require.NoError(t, os.Mkdir(models, 0o755))
	var modelsEntries, rootEntries []string
	fill := func(w io.Writer) error {
		modelsEntries, rootEntries = entriesIn(t, models), entriesIn(t, dir)
		return writing("new\n")(w)
	}

	require.NoError(t, atomicfile.ReplaceIn(t.Context(), openRoot(t, dir), filepath.Join("models", "pet.go"), ".pet.go.12", fill))

	assert.Equal(t, []string{".pet.go.12"}, modelsEntries)
	assert.Equal(t, []string{"models"}, rootEntries)
	assert.Equal(t, []string{"pet.go"}, entriesIn(t, models))
}

// TestReplaceIn_RefusesAnUnusableCall pins each call refused before anything
// is read or created, the fill not run.
func TestReplaceIn_RefusesAnUnusableCall(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := openRoot(t, dir)
	done, cancel := context.WithCancel(t.Context())
	cancel()
	filled := false
	fill := func(io.Writer) error { filled = true; return nil }
	dest := filepath.Join(dir, "ir.json")
	for _, tc := range []struct {
		name       string
		root       *os.Root
		path, temp string
		fill       func(io.Writer) error
		want       string
	}{
		{"no name", root, "", ".t", fill, "replace output: no path to replace"},
		{"a name leaving the root", root, "../ir.json", ".t", fill,
			`replace output "../ir.json": not a clean path under its root`},
		{"an absolute name", root, "/ir.json", ".t", fill,
			`replace output "/ir.json": not a clean path under its root`},
		{"a name not clean", root, "a/../ir.json", ".t", fill,
			`replace output "a/../ir.json": not a clean path under its root`},
		{"the root itself", root, ".", ".t", fill, `replace output ".": not a clean path under its root`},
		{"no root", nil, "ir.json", ".t", fill, `replace output "ir.json": no root to replace it under`},
		{"no temporary name", root, "ir.json", "", fill,
			fmt.Sprintf(`replace output %q: temporary name "" is not one segment`, dest)},
		{"a temporary name of two segments", root, "ir.json", "a/.t", fill,
			fmt.Sprintf(`replace output %q: temporary name "a/.t" is not one segment`, dest)},
		{"a temporary name of the directory", root, "ir.json", ".", fill,
			fmt.Sprintf(`replace output %q: temporary name "." is not one segment`, dest)},
		{"a temporary name of the parent", root, "ir.json", "..", fill,
			fmt.Sprintf(`replace output %q: temporary name ".." is not one segment`, dest)},
		{"the output's own name", root, "ir.json", "ir.json", fill,
			fmt.Sprintf(`replace output %q: temporary name "ir.json" is the output's own`, dest)},
		{"no fill", root, "ir.json", ".t", nil, fmt.Sprintf(`replace output %q: nothing to fill it with`, dest)},
	} {
		assert.EqualError(t, atomicfile.ReplaceIn(t.Context(), tc.root, tc.path, tc.temp, tc.fill), tc.want, tc.name)
	}
	var noContext context.Context // nil, to reach the guard
	assert.EqualError(t, atomicfile.ReplaceIn(noContext, root, "ir.json", ".t", fill),
		fmt.Sprintf(`replace output %q: no context to replace it under`, dest))
	err := atomicfile.ReplaceIn(done, root, "ir.json", ".t", fill)
	require.ErrorIs(t, err, context.Canceled)
	assert.EqualError(t, err, fmt.Sprintf(`replace output %q: context canceled`, dest))
	assert.False(t, filled, "the fill does not run for a refused call")
	assert.Empty(t, entriesIn(t, dir), "nothing is created for any")
}

// TestReplaceIn_RefusesATemporaryNameSomethingHolds pins the exclusive
// creation: a file, a directory, or a link, dangling or not, at the temporary
// name is refused and left as it was, never removed as the replace's own and
// never written through, and the destination too.
func TestReplaceIn_RefusesATemporaryNameSomethingHolds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		stand func(t *testing.T, temp string)
	}{
		{"a file", func(t *testing.T, temp string) { seed(t, temp, "owner's\n", 0o644) }},
		{"a directory", func(t *testing.T, temp string) { require.NoError(t, os.Mkdir(temp, 0o755)) }},
		{"a link to a file", func(t *testing.T, temp string) { require.NoError(t, os.Symlink("kept", temp)) }},
		{"a dangling link", func(t *testing.T, temp string) { require.NoError(t, os.Symlink("absent", temp)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			dest, temp := filepath.Join(dir, "ir.json"), filepath.Join(dir, ".ir.json.0")
			seed(t, dest, "old\n", 0o644)
			seed(t, filepath.Join(dir, "kept"), "kept\n", 0o644)
			tc.stand(t, temp)
			before, err := os.Lstat(temp)
			require.NoError(t, err)
			filled := false
			fill := func(io.Writer) error { filled = true; return nil }

			err = atomicfile.ReplaceIn(t.Context(), openRoot(t, dir), "ir.json", ".ir.json.0", fill)

			require.ErrorIs(t, err, fs.ErrExist)
			assert.ErrorContains(t, err, fmt.Sprintf(`replace output %q: create ".ir.json.0": `, dest))
			assert.False(t, filled)
			assert.Equal(t, "old\n", contentOf(t, dest))
			assert.Equal(t, "kept\n", contentOf(t, filepath.Join(dir, "kept")), "nothing is written through a link")
			assert.Equal(t, []string{".ir.json.0", "ir.json", "kept"}, entriesIn(t, dir))
			after, err := os.Lstat(temp)
			require.NoError(t, err)
			assert.True(t, os.SameFile(before, after), "what stands at the temporary name is left as it was")
		})
	}
}

// TestReplaceIn_NeedsItsDirectory pins that a destination's directory is never
// made: one missing is an error, and nothing is created.
func TestReplaceIn_NeedsItsDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join("models", "pet.go")

	err := atomicfile.ReplaceIn(t.Context(), openRoot(t, dir), path, ".pet.go.0", writing("new\n"))

	require.ErrorIs(t, err, fs.ErrNotExist)
	assert.ErrorContains(t, err, fmt.Sprintf(`replace output %q: open its directory: `, filepath.Join(dir, path)))
	assert.Empty(t, entriesIn(t, dir))
}

// TestReplaceIn_StaysInsideItsRoot pins that a link leaving the root, as the
// destination's directory or as the destination, is refused before anything
// is created, and what lies outside is untouched.
func TestReplaceIn_StaysInsideItsRoot(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	target := filepath.Join(outside, "ir.json")
	seed(t, target, "outside\n", 0o644)

	dir := t.TempDir()
	up, err := filepath.Rel(dir, outside)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(up, ".."), "the relative link goes up out of the root: %s", up)
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "out")))
	require.NoError(t, os.Symlink(up, filepath.Join(dir, "up")))
	require.NoError(t, os.Symlink(target, filepath.Join(dir, "ir.json")))
	root := openRoot(t, dir)

	for _, link := range []string{"out", "up"} {
		err = atomicfile.ReplaceIn(t.Context(), root, filepath.Join(link, "ir.json"), ".ir.json.0", writing("new\n"))
		assert.ErrorContains(t, err, fmt.Sprintf(`replace output %q: open its directory: `, filepath.Join(dir, link, "ir.json")))
	}

	err = atomicfile.ReplaceIn(t.Context(), root, "ir.json", ".ir.json.0", writing("new\n"))
	assert.ErrorContains(t, err, fmt.Sprintf(`replace output %q: stat it: `, filepath.Join(dir, "ir.json")))
	assert.NotErrorIs(t, err, fs.ErrNotExist)

	assert.Equal(t, "outside\n", contentOf(t, target))
	assert.Equal(t, []string{"ir.json"}, entriesIn(t, outside))
	assert.Equal(t, []string{"ir.json", "out", "up"}, entriesIn(t, dir), "no temporary file is made")
}

// TestReplaceIn_EachFailedStepLeavesTheOldContent pins every step that can
// fail once the call is admitted: the error names the destination and the
// cause, the destination keeps its bytes and mode, and the temporary file is
// removed, or never made where its creation failed.
func TestReplaceIn_EachFailedStepLeavesTheOldContent(t *testing.T) {
	t.Parallel()
	create, rename := atomicfile.DiskSteps()
	refusedCreate := func(*os.Root, string, fs.FileMode) (atomicfile.File, error) { return nil, errStep }
	refusedRename := func(*os.Root, string, string) error { return errStep }
	partial := func(w io.Writer) error {
		if _, err := w.Write([]byte("partial")); err != nil {
			return err
		}
		return errFill
	}
	for _, tc := range []struct {
		name   string
		create func(*os.Root, string, fs.FileMode) (atomicfile.File, error)
		rename func(*os.Root, string, string) error
		fill   func(io.Writer) error
		cause  error
		says   string
	}{
		{"the creation", refusedCreate, rename, writing("new\n"), errStep, `create ".ir.json.0": step refused`},
		{"the chmod", creatingFailing("chmod"), rename, writing("new\n"), errStep, "chmod: step refused"},
		{"the fill before a write", create, rename, func(io.Writer) error { return errFill }, errFill, "fill refused"},
		{"the fill after a write", create, rename, partial, errFill, "fill refused"},
		{"the sync", creatingFailing("sync"), rename, writing("new\n"), errStep, "sync: step refused"},
		{"the close", creatingFailing("close"), rename, writing("new\n"), errStep, "close: step refused"},
		{"the rename", create, refusedRename, writing("new\n"), errStep, `rename ".ir.json.0" over it: step refused`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			dest := filepath.Join(dir, "ir.json")
			seed(t, dest, "old\n", 0o640)

			err := atomicfile.ReplaceInWith(t.Context(), openRoot(t, dir), "ir.json", ".ir.json.0", tc.fill, tc.create, tc.rename)

			require.ErrorIs(t, err, tc.cause)
			assert.EqualError(t, err, fmt.Sprintf("replace output %q: %s", dest, tc.says))
			assert.Equal(t, "old\n", contentOf(t, dest))
			assert.Equal(t, fs.FileMode(0o640), modeOf(t, dest))
			assert.Equal(t, []string{"ir.json"}, entriesIn(t, dir), "no temporary file is left")
		})
	}
}

// TestReplaceIn_ADirectoryAtTheDestinationIsNotReplaced pins a rename the
// disk refuses: a directory holding a file takes no file renamed over it, the
// temporary file is removed and the directory kept.
func TestReplaceIn_ADirectoryAtTheDestinationIsNotReplaced(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dest := filepath.Join(dir, "ir.json")
	require.NoError(t, os.Mkdir(dest, 0o755))
	seed(t, filepath.Join(dest, "inside"), "kept\n", 0o644)

	err := atomicfile.ReplaceIn(t.Context(), openRoot(t, dir), "ir.json", ".ir.json.0", writing("new\n"))

	assert.ErrorContains(t, err, fmt.Sprintf(`replace output %q: rename ".ir.json.0" over it: `, dest))
	assert.Equal(t, []string{"ir.json"}, entriesIn(t, dir))
	assert.Equal(t, "kept\n", contentOf(t, filepath.Join(dest, "inside")))
}

// TestReplaceIn_AContextDoneDuringTheFillPublishesNothing pins the last point
// a cancellation stops the replace, the rename: a context that ends while the
// fill runs leaves the destination as it was, or absent, and no temporary file.
func TestReplaceIn_AContextDoneDuringTheFillPublishesNothing(t *testing.T) {
	t.Parallel()
	for _, exists := range []bool{true, false} {
		t.Run(fmt.Sprintf("destination exists %t", exists), func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			dir := t.TempDir()
			dest := filepath.Join(dir, "ir.json")
			if exists {
				seed(t, dest, "PREVIOUS\n", 0o644)
			}
			fill := func(w io.Writer) error {
				cancel()
				return writing("new\n")(w)
			}

			err := atomicfile.ReplaceIn(ctx, openRoot(t, dir), "ir.json", ".ir.json.0", fill)

			require.ErrorIs(t, err, context.Canceled)
			assert.EqualError(t, err, fmt.Sprintf("replace output %q: context canceled", dest))
			if !exists {
				assert.Empty(t, entriesIn(t, dir), "neither the destination nor the temporary file")
				return
			}
			assert.Equal(t, "PREVIOUS\n", contentOf(t, dest))
			assert.Equal(t, []string{"ir.json"}, entriesIn(t, dir))
		})
	}
}

// TestReplaceIn_ReportsAFailedCleanupWithTheCause pins that removing the
// temporary file, when it fails, is reported beside the cause rather than in
// its place: the fill takes the file away, so its removal finds nothing.
func TestReplaceIn_ReportsAFailedCleanupWithTheCause(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		end   func(cancel context.CancelFunc) error
		cause error
	}{
		{"fill fails", func(context.CancelFunc) error { return errFill }, errFill},
		{"context ends", func(cancel context.CancelFunc) error { cancel(); return nil }, context.Canceled},
		{"rename fails", func(context.CancelFunc) error { return nil }, errStep},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			dir := t.TempDir()
			dest := filepath.Join(dir, "ir.json")
			seed(t, dest, "old\n", 0o644)
			fill := func(io.Writer) error {
				require.NoError(t, os.Remove(filepath.Join(dir, ".ir.json.0")))
				return tc.end(cancel)
			}

			create, _ := atomicfile.DiskSteps()
			refusedRename := func(*os.Root, string, string) error { return errStep }
			err := atomicfile.ReplaceInWith(ctx, openRoot(t, dir), "ir.json", ".ir.json.0", fill, create, refusedRename)

			assert.ErrorContains(t, err, fmt.Sprintf("replace output %q: ", dest))
			assert.ErrorIs(t, err, tc.cause)
			assert.ErrorIs(t, err, fs.ErrNotExist, "the failed removal is reported with the cause")
			assert.Equal(t, "old\n", contentOf(t, dest))
		})
	}
}

// TestReplaceIn_CreatesItsTemporaryFileAtTheDestinationsMode pins the mode
// the temporary file is created at, before anything is written to it: the
// destination's, so no reader opening it in that window sees wider bits.
func TestReplaceIn_CreatesItsTemporaryFileAtTheDestinationsMode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seed(t, filepath.Join(dir, "ir.json"), "old\n", 0o640)
	create, rename := atomicfile.DiskSteps()
	var created fs.FileMode
	observing := func(directory *os.Root, temp string, perm fs.FileMode) (atomicfile.File, error) {
		file, err := create(directory, temp, perm)
		if err == nil {
			info, statErr := directory.Lstat(temp)
			require.NoError(t, statErr)
			created = info.Mode().Perm()
		}
		return file, err
	}

	require.NoError(t, atomicfile.ReplaceInWith(t.Context(), openRoot(t, dir), "ir.json", ".ir.json.0",
		writing("new\n"), observing, rename))
	assert.Equal(t, fs.FileMode(0o640), created, "created at the destination's mode, not the umask's")
}

// TestReplaceIn_ReplacedLinkTakesItsTargetsMode pins the mode kept for a link
// at name whose target shares its directory: the target's, as Replace keeps
// it, never the link's own bits.
func TestReplaceIn_ReplacedLinkTakesItsTargetsMode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seed(t, filepath.Join(dir, "target.json"), "PREVIOUS\n", 0o600)
	require.NoError(t, os.Symlink("target.json", filepath.Join(dir, "link.json")))

	require.NoError(t, atomicfile.ReplaceIn(t.Context(), openRoot(t, dir), "link.json", ".link.json.0", writing("fresh\n")))

	info, err := os.Lstat(filepath.Join(dir, "link.json"))
	require.NoError(t, err)
	assert.Zero(t, info.Mode()&os.ModeSymlink, "the link is replaced by a regular file")
	assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
	assert.Equal(t, "PREVIOUS\n", contentOf(t, filepath.Join(dir, "target.json")), "the target is untouched")
}

// TestReplaceIn_ReleasesItsHandles pins that the root opened at name's
// directory and the temporary file are both closed when ReplaceIn returns,
// whether it succeeded or a step failed.
func TestReplaceIn_ReleasesItsHandles(t *testing.T) {
	t.Parallel()
	create, rename := atomicfile.DiskSteps()
	refusedRename := func(*os.Root, string, string) error { return errStep }
	for _, tc := range []struct {
		name   string
		fill   func(io.Writer) error
		rename func(*os.Root, string, string) error
		wrap   func(atomicfile.File) atomicfile.File
		cause  error
	}{
		{name: "a replace that succeeds", fill: writing("new\n"), rename: rename},
		{name: "a fill that fails", fill: func(io.Writer) error { return errFill }, rename: rename, cause: errFill},
		{name: "a sync that fails", fill: writing("new\n"), rename: rename, cause: errStep,
			wrap: func(file atomicfile.File) atomicfile.File { return failingFile{File: file, fails: "sync"} }},
		{name: "a rename that fails", fill: writing("new\n"), rename: refusedRename, cause: errStep},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			seed(t, filepath.Join(dir, "ir.json"), "old\n", 0o644)
			var directory *os.Root
			var created atomicfile.File
			capturing := func(opened *os.Root, temp string, perm fs.FileMode) (atomicfile.File, error) {
				file, err := create(opened, temp, perm)
				directory, created = opened, file
				if tc.wrap != nil {
					return tc.wrap(file), err
				}
				return file, err
			}

			err := atomicfile.ReplaceInWith(t.Context(), openRoot(t, dir), "ir.json", ".ir.json.0", tc.fill, capturing, tc.rename)
			if tc.cause != nil {
				require.ErrorIs(t, err, tc.cause)
			} else {
				require.NoError(t, err)
			}
			require.NotNil(t, directory)
			_, statErr := directory.Stat(".")
			require.ErrorIs(t, statErr, os.ErrClosed, "the directory's root is closed")
			require.ErrorIs(t, created.Sync(), os.ErrClosed, "the temporary file is closed")
		})
	}
}

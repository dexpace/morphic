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
	"github.com/dexpace/morphic/pathquote"
)

// errStep is the cause a failing step of a test's double returns.
var errStep = errors.New("step refused")

// openRoot opens a root at directory, closed when the test ends.
func openRoot(t *testing.T, directory string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(directory)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })
	return root
}

// stubFailingFile is a temporary file whose step named by fails refuses, the
// real file's own close still made, so the file is closed either way.
type stubFailingFile struct {
	atomicfile.File

	err   error
	fails string
}

func (f stubFailingFile) failure() error {
	if f.err != nil {
		return f.err
	}
	return errStep
}

func (f stubFailingFile) Write(p []byte) (int, error) {
	if f.fails == "write" {
		return 0, f.failure()
	}
	return f.File.Write(p)
}

func (f stubFailingFile) Chmod(mode fs.FileMode) error {
	if f.fails == "chmod" {
		return f.failure()
	}
	return f.File.Chmod(mode)
}

func (f stubFailingFile) Sync() error {
	if f.fails == "sync" {
		return f.failure()
	}
	return f.File.Sync()
}

func (f stubFailingFile) Close() error {
	err := f.File.Close()
	if f.fails == "close" {
		return f.failure()
	}
	return err
}

// creatingFailing returns a creation that makes the real file and hands
// back a double failing the step named.
func creatingFailing(fails string) func(*os.Root, string, fs.FileMode) (atomicfile.File, error) {
	return creatingFailingWith(fails, errStep)
}

// creatingFailingWith returns a creation that makes the real file and hands
// back a double failing the step named with cause.
func creatingFailingWith(fails string, cause error) func(*os.Root, string, fs.FileMode) (atomicfile.File, error) {
	create, _ := atomicfile.DiskOperations()
	return func(directory *os.Root, temporary string, permissions fs.FileMode) (atomicfile.File, error) {
		created, err := create(directory, temporary, permissions)
		if err != nil {
			return nil, err
		}
		return stubFailingFile{File: created, fails: fails, err: cause}, nil
	}
}

// TestReplaceInRoot_ReplacesAtomically pins the success path: a new name at the
// root's top, a new name in a directory under it, and an existing name, whose
// mode is kept, each hold the new bytes, with no temporary file left.
func TestReplaceInRoot_ReplacesAtomically(t *testing.T) {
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
			directory := t.TempDir()
			destination := filepath.Join(directory, tc.path)
			require.NoError(t, os.MkdirAll(filepath.Dir(destination), 0o755))
			if tc.existing != 0 {
				seed(t, destination, "stale\n", tc.existing)
			}

			require.NoError(t, atomicfile.ReplaceInRoot(t.Context(), openRoot(t, directory), tc.path, ".pet.go.0", writing("fresh\n")))

			assert.Equal(t, "fresh\n", contentOf(t, destination))
			assert.Equal(t, []string{filepath.Base(destination)}, entriesIn(t, filepath.Dir(destination)), "no temporary file survives")
			if tc.existing != 0 {
				assert.Equal(t, tc.existing, modeOf(t, destination), "the destination keeps its mode")
			}
		})
	}
}

// TestReplaceInRoot_NewFileTakesTheUmaskNarrowedMode pins that a destination that
// did not exist is made as os.Create makes one: 0666 narrowed by the umask,
// which the temporary file holds while it is filled too.
func TestReplaceInRoot_NewFileTakesTheUmaskNarrowedMode(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	var filling fs.FileMode
	fill := func(writer io.Writer) error {
		filling = modeOf(t, filepath.Join(directory, ".ir.json.3"))
		return writing("new\n")(writer)
	}

	require.NoError(t, atomicfile.ReplaceInRoot(t.Context(), openRoot(t, directory), "ir.json", ".ir.json.3", fill))

	assert.Equal(t, processCreationMode(t), filling)
	assert.Equal(t, processCreationMode(t), modeOf(t, filepath.Join(directory, "ir.json")))
}

// TestReplaceInRoot_ContentIsNeverWiderThanTheDestination pins that the new
// content is held at the destination's exact mode before the fill writes a
// byte, a mode the umask would narrow included.
func TestReplaceInRoot_ContentIsNeverWiderThanTheDestination(t *testing.T) {
	t.Parallel()
	for _, mode := range []fs.FileMode{0o400, 0o600, 0o640, 0o644, 0o666} {
		t.Run(mode.String(), func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			destination := filepath.Join(directory, "ir.json")
			seed(t, destination, "old\n", mode)
			var filling fs.FileMode
			fill := func(writer io.Writer) error {
				filling = modeOf(t, filepath.Join(directory, ".ir.json.0"))
				return writing("new\n")(writer)
			}

			require.NoError(t, atomicfile.ReplaceInRoot(t.Context(), openRoot(t, directory), "ir.json", ".ir.json.0", fill))

			assert.Equal(t, mode, filling, "holding the destination's mode exactly while it is filled")
			assert.Equal(t, mode, modeOf(t, destination))
			assert.Equal(t, "new\n", contentOf(t, destination))
		})
	}
}

// TestReplaceInRoot_WritesThroughTheNameItIsGiven pins where the temporary file
// goes: under the name its caller picked, in the destination's own directory
// and not at the root's top, where its caller finds what a cut replace left.
func TestReplaceInRoot_WritesThroughTheNameItIsGiven(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	models := filepath.Join(directory, "models")
	require.NoError(t, os.Mkdir(models, 0o755))
	var modelsEntries, rootEntries []string
	fill := func(writer io.Writer) error {
		modelsEntries, rootEntries = entriesIn(t, models), entriesIn(t, directory)
		return writing("new\n")(writer)
	}

	require.NoError(t, atomicfile.ReplaceInRoot(t.Context(), openRoot(t, directory), filepath.Join("models", "pet.go"), ".pet.go.12", fill))

	assert.Equal(t, []string{".pet.go.12"}, modelsEntries)
	assert.Equal(t, []string{"models"}, rootEntries)
	assert.Equal(t, []string{"pet.go"}, entriesIn(t, models))
}

// TestReplaceInRoot_RefusesAnUnusableCall pins each call refused before anything
// is read or created, the fill not run.
func TestReplaceInRoot_RefusesAnUnusableCall(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	root := openRoot(t, directory)
	done, cancel := context.WithCancel(t.Context())
	cancel()
	var filled bool
	fill := func(io.Writer) error { filled = true; return nil }
	for _, tc := range []struct {
		name            string
		root            *os.Root
		path, temporary string
		fill            atomicfile.FillFunc
		want            string
	}{
		{"no name", root, "", ".t", fill, "no path to replace"},
		{"a name leaving the root", root, "../ir.json", ".t", fill, "not a clean path under its root"},
		{"an absolute name", root, "/ir.json", ".t", fill, "not a clean path under its root"},
		{"a name not clean", root, "a/../ir.json", ".t", fill, "not a clean path under its root"},
		{"the root itself", root, ".", ".t", fill, "not a clean path under its root"},
		{"no root", nil, "ir.json", ".t", fill, "no root to replace it under"},
		{"no temporary name", root, "ir.json", "", fill, `temporary name "" is not one segment`},
		{"a temporary name of two segments", root, "ir.json", "a/.t", fill, `temporary name "a/.t" is not one segment`},
		{"a temporary name of the directory", root, "ir.json", ".", fill, `temporary name "." is not one segment`},
		{"a temporary name of the parent", root, "ir.json", "..", fill, `temporary name ".." is not one segment`},
		{"a temporary name of the root", root, "ir.json", "/", fill, `temporary name "/" is not one segment`},
		{"the output's own name", root, "ir.json", "ir.json", fill, `temporary name "ir.json" is the output's own`},
		{"no fill", root, "ir.json", ".t", nil, "nothing to fill it with"},
	} {
		assert.EqualError(t, atomicfile.ReplaceInRoot(t.Context(), tc.root, tc.path, tc.temporary, tc.fill), tc.want, tc.name)
	}
	var noContext context.Context // nil, to reach the guard
	assert.EqualError(t, atomicfile.ReplaceInRoot(noContext, root, "ir.json", ".t", fill), "no context to replace it under")
	err := atomicfile.ReplaceInRoot(done, root, "ir.json", ".t", fill)
	require.ErrorIs(t, err, context.Canceled)
	assert.EqualError(t, err, "context canceled")
	assert.False(t, filled, "the fill does not run for a refused call")
	assert.Empty(t, entriesIn(t, directory), "nothing is created for any")
}

// TestReplaceInRoot_RefusesATemporaryNameSomethingHolds pins the exclusive
// creation: a file, a directory, or a link, dangling or not, at the temporary
// name is refused and left as it was, never removed as the replace's own and
// never written through, and the destination too.
func TestReplaceInRoot_RefusesATemporaryNameSomethingHolds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		stand func(t *testing.T, temporary string)
	}{
		{"a file", func(t *testing.T, temporary string) { seed(t, temporary, "owner's\n", 0o644) }},
		{"a directory", func(t *testing.T, temporary string) { require.NoError(t, os.Mkdir(temporary, 0o755)) }},
		{"a link to a file", func(t *testing.T, temporary string) { require.NoError(t, os.Symlink("kept", temporary)) }},
		{"a dangling link", func(t *testing.T, temporary string) { require.NoError(t, os.Symlink("absent", temporary)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			destination, temporary := filepath.Join(directory, "ir.json"), filepath.Join(directory, ".ir.json.0")
			seed(t, destination, "old\n", 0o644)
			seed(t, filepath.Join(directory, "kept"), "kept\n", 0o644)
			tc.stand(t, temporary)
			before, err := os.Lstat(temporary)
			require.NoError(t, err)
			var filled bool
			fill := func(io.Writer) error { filled = true; return nil }

			err = atomicfile.ReplaceInRoot(t.Context(), openRoot(t, directory), "ir.json", ".ir.json.0", fill)

			require.ErrorIs(t, err, fs.ErrExist)
			assert.ErrorContains(t, err, `create ".ir.json.0": `)
			assert.Equal(t, 1, strings.Count(err.Error(), ".ir.json.0"), "raw path from *fs.PathError is stripped: %v", err)
			assert.False(t, filled)
			assert.Equal(t, "old\n", contentOf(t, destination))
			assert.Equal(t, "kept\n", contentOf(t, filepath.Join(directory, "kept")), "nothing is written through a link")
			assert.Equal(t, []string{".ir.json.0", "ir.json", "kept"}, entriesIn(t, directory))
			after, err := os.Lstat(temporary)
			require.NoError(t, err)
			assert.True(t, os.SameFile(before, after), "what stands at the temporary name is left as it was")
		})
	}
}

// TestReplaceInRoot_NeedsItsDirectory pins that a destination's directory is never
// made: one missing is an error, and nothing is created.
func TestReplaceInRoot_NeedsItsDirectory(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()

	err := atomicfile.ReplaceInRoot(t.Context(), openRoot(t, directory), filepath.Join("models", "pet.go"), ".pet.go.0", writing("new\n"))

	require.ErrorIs(t, err, fs.ErrNotExist)
	assert.ErrorContains(t, err, "open its directory: ")
	assert.NotContains(t, err.Error(), "models", "the path is left to the caller's message")
	assert.Empty(t, entriesIn(t, directory))
}

// TestReplaceInRoot_StaysInsideItsRoot pins that a link leaving the root, as the
// destination's directory or as the destination, is refused before anything
// is created, and what lies outside is untouched.
func TestReplaceInRoot_StaysInsideItsRoot(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	target := filepath.Join(outside, "ir.json")
	seed(t, target, "outside\n", 0o644)

	directory := t.TempDir()
	up, err := filepath.Rel(directory, outside)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(up, ".."), "the relative link goes up out of the root: %s", up)
	require.NoError(t, os.Symlink(outside, filepath.Join(directory, "out")))
	require.NoError(t, os.Symlink(up, filepath.Join(directory, "up")))
	require.NoError(t, os.Symlink(target, filepath.Join(directory, "ir.json")))
	root := openRoot(t, directory)

	for _, link := range []string{"out", "up"} {
		err = atomicfile.ReplaceInRoot(t.Context(), root, filepath.Join(link, "ir.json"), ".tmp.0", writing("new\n"))
		require.Error(t, err)
		assert.ErrorContains(t, err, "open its directory: ")
		assert.NotContains(t, err.Error(), "ir.json", "the path is left to the caller's message")
	}

	err = atomicfile.ReplaceInRoot(t.Context(), root, "ir.json", ".tmp.0", writing("new\n"))
	require.Error(t, err)
	assert.ErrorContains(t, err, "stat it: ")
	assert.NotContains(t, err.Error(), "ir.json", "the path is left to the caller's message")
	assert.NotErrorIs(t, err, fs.ErrNotExist)

	assert.Equal(t, "outside\n", contentOf(t, target))
	assert.Equal(t, []string{"ir.json"}, entriesIn(t, outside))
	assert.Equal(t, []string{"ir.json", "out", "up"}, entriesIn(t, directory), "no temporary file is made")
}

// TestReplaceInRoot_EachFailedStepLeavesTheOldContent pins every step that can
// fail once the call is admitted: the error names the destination and the
// cause, the destination keeps its bytes and mode, and the temporary file is
// removed, or never made where its creation failed.
func TestReplaceInRoot_EachFailedStepLeavesTheOldContent(t *testing.T) {
	t.Parallel()
	create, rename := atomicfile.DiskOperations()
	refusedCreate := func(*os.Root, string, fs.FileMode) (atomicfile.File, error) { return nil, errStep }
	refusedRename := func(*os.Root, string, string) error { return errStep }
	partial := func(writer io.Writer) error {
		if _, err := writer.Write([]byte("partial")); err != nil {
			return err
		}
		return errFill
	}
	for _, tc := range []struct {
		name   string
		create func(*os.Root, string, fs.FileMode) (atomicfile.File, error)
		rename func(*os.Root, string, string) error
		fill   atomicfile.FillFunc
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
			directory := t.TempDir()
			destination := filepath.Join(directory, "ir.json")
			seed(t, destination, "old\n", 0o640)

			err := atomicfile.ReplaceInWith(t.Context(), openRoot(t, directory), "ir.json", ".ir.json.0", tc.fill, tc.create, tc.rename)

			require.ErrorIs(t, err, tc.cause)
			assert.EqualError(t, err, tc.says)
			assert.Equal(t, "old\n", contentOf(t, destination))
			assert.Equal(t, fs.FileMode(0o640), modeOf(t, destination))
			assert.Equal(t, []string{"ir.json"}, entriesIn(t, directory), "no temporary file is left")
		})
	}
}

// TestReplaceInRoot_ADirectoryAtTheDestinationIsNotReplaced pins a rename the
// disk refuses: a directory holding a file takes no file renamed over it, the
// temporary file is removed and the directory kept.
func TestReplaceInRoot_ADirectoryAtTheDestinationIsNotReplaced(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	destination := filepath.Join(directory, "ir.json")
	require.NoError(t, os.Mkdir(destination, 0o755))
	seed(t, filepath.Join(destination, "inside"), "kept\n", 0o644)

	err := atomicfile.ReplaceInRoot(t.Context(), openRoot(t, directory), "ir.json", ".tmp.0", writing("new\n"))

	require.Error(t, err)
	assert.ErrorContains(t, err, `rename ".tmp.0" over it: `)
	assert.NotContains(t, err.Error(), "ir.json", "the path is left to the caller's message")
	assert.Equal(t, []string{"ir.json"}, entriesIn(t, directory))
	assert.Equal(t, "kept\n", contentOf(t, filepath.Join(destination, "inside")))
}

// TestReplaceInRoot_AContextDoneDuringTheFillPublishesNothing pins the last point
// a cancellation stops the replace, the rename: a context that ends while the
// fill runs leaves the destination as it was, or absent, and no temporary file.
func TestReplaceInRoot_AContextDoneDuringTheFillPublishesNothing(t *testing.T) {
	t.Parallel()
	for _, exists := range []bool{true, false} {
		t.Run(fmt.Sprintf("destination exists %t", exists), func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			directory := t.TempDir()
			destination := filepath.Join(directory, "ir.json")
			if exists {
				seed(t, destination, "PREVIOUS\n", 0o644)
			}
			fill := func(writer io.Writer) error {
				cancel()
				return writing("new\n")(writer)
			}

			err := atomicfile.ReplaceInRoot(ctx, openRoot(t, directory), "ir.json", ".ir.json.0", fill)

			require.ErrorIs(t, err, context.Canceled)
			assert.EqualError(t, err, "context canceled")
			if !exists {
				assert.Empty(t, entriesIn(t, directory), "neither the destination nor the temporary file")
				return
			}
			assert.Equal(t, "PREVIOUS\n", contentOf(t, destination))
			assert.Equal(t, []string{"ir.json"}, entriesIn(t, directory))
		})
	}
}

// TestReplaceInRoot_ReportsAFailedCleanupWithTheCause pins that removing the
// temporary file, when it fails, is reported beside the cause rather than in
// its place: the fill takes the file away, so its removal finds nothing.
func TestReplaceInRoot_ReportsAFailedCleanupWithTheCause(t *testing.T) {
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
			directory := t.TempDir()
			destination := filepath.Join(directory, "ir.json")
			seed(t, destination, "old\n", 0o644)
			fill := func(io.Writer) error {
				require.NoError(t, os.Remove(filepath.Join(directory, ".ir.json.0")))
				return tc.end(cancel)
			}

			create, _ := atomicfile.DiskOperations()
			refusedRename := func(*os.Root, string, string) error { return errStep }
			err := atomicfile.ReplaceInWith(ctx, openRoot(t, directory), "ir.json", ".ir.json.0", fill, create, refusedRename)

			assert.ErrorIs(t, err, tc.cause)
			assert.ErrorIs(t, err, fs.ErrNotExist, "the failed removal is reported with the cause")
			assert.Equal(t, "old\n", contentOf(t, destination))
		})
	}
}

// TestReplaceInRoot_CreatesItsTemporaryFileAtTheDestinationsMode pins the mode
// the temporary file is created at, before anything is written to it: the
// destination's, so no reader opening it in that window sees wider bits.
func TestReplaceInRoot_CreatesItsTemporaryFileAtTheDestinationsMode(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	seed(t, filepath.Join(directory, "ir.json"), "old\n", 0o640)
	create, rename := atomicfile.DiskOperations()
	var created fs.FileMode
	observing := func(opened *os.Root, temporary string, permissions fs.FileMode) (atomicfile.File, error) {
		file, err := create(opened, temporary, permissions)
		if err == nil {
			info, statErr := opened.Lstat(temporary)
			require.NoError(t, statErr)
			created = info.Mode().Perm()
		}
		return file, err
	}

	require.NoError(t, atomicfile.ReplaceInWith(t.Context(), openRoot(t, directory), "ir.json", ".ir.json.0",
		writing("new\n"), observing, rename))
	assert.Equal(t, fs.FileMode(0o640), created, "created at the destination's mode, not the umask's")
}

// TestReplaceInRoot_ReplacedLinkTakesItsTargetsMode pins the mode kept for a link
// at name whose target shares its directory: the target's, as Replace keeps
// it, never the link's own bits.
func TestReplaceInRoot_ReplacedLinkTakesItsTargetsMode(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	seed(t, filepath.Join(directory, "target.json"), "PREVIOUS\n", 0o600)
	require.NoError(t, os.Symlink("target.json", filepath.Join(directory, "link.json")))

	require.NoError(t, atomicfile.ReplaceInRoot(t.Context(), openRoot(t, directory), "link.json", ".link.json.0", writing("fresh\n")))

	info, err := os.Lstat(filepath.Join(directory, "link.json"))
	require.NoError(t, err)
	assert.Zero(t, info.Mode()&os.ModeSymlink, "the link is replaced by a regular file")
	assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
	assert.Equal(t, "PREVIOUS\n", contentOf(t, filepath.Join(directory, "target.json")), "the target is untouched")
}

// TestReplaceInRoot_ReleasesItsHandles pins that the root opened at name's
// directory and the temporary file are both closed when ReplaceInRoot returns,
// whether it succeeded or a step failed.
func TestReplaceInRoot_ReleasesItsHandles(t *testing.T) {
	t.Parallel()
	create, rename := atomicfile.DiskOperations()
	refusedRename := func(*os.Root, string, string) error { return errStep }
	for _, tc := range []struct {
		name   string
		fill   atomicfile.FillFunc
		rename func(*os.Root, string, string) error
		wrap   func(atomicfile.File) atomicfile.File
		cause  error
	}{
		{name: "a replace that succeeds", fill: writing("new\n"), rename: rename},
		{name: "a fill that fails", fill: func(io.Writer) error { return errFill }, rename: rename, cause: errFill},
		{name: "a sync that fails", fill: writing("new\n"), rename: rename, cause: errStep,
			wrap: func(file atomicfile.File) atomicfile.File { return stubFailingFile{File: file, fails: "sync"} }},
		{name: "a rename that fails", fill: writing("new\n"), rename: refusedRename, cause: errStep},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			seed(t, filepath.Join(directory, "ir.json"), "old\n", 0o644)
			var handed *os.Root
			var created atomicfile.File
			capturing := func(opened *os.Root, temporary string, permissions fs.FileMode) (atomicfile.File, error) {
				file, err := create(opened, temporary, permissions)
				handed, created = opened, file
				if tc.wrap != nil {
					return tc.wrap(file), err
				}
				return file, err
			}

			err := atomicfile.ReplaceInWith(t.Context(), openRoot(t, directory), "ir.json", ".ir.json.0", tc.fill, capturing, tc.rename)
			if tc.cause != nil {
				require.ErrorIs(t, err, tc.cause)
			} else {
				require.NoError(t, err)
			}
			require.NotNil(t, handed)
			_, statErr := handed.Stat(".")
			require.ErrorIs(t, statErr, os.ErrClosed, "the directory's root is closed")
			require.ErrorIs(t, created.Sync(), os.ErrClosed, "the temporary file is closed")
		})
	}
}

// TestReplaceInRoot_BoundsTemporaryNameAndStripsOSPaths pins that a long
// temporary name is bounded through pathquote.Quote, in what
// checkReplaceArguments refuses and in each step's error, and that no error of
// a creation, a removal or a file operation spells its raw path.
func TestReplaceInRoot_BoundsTemporaryNameAndStripsOSPaths(t *testing.T) {
	t.Parallel()
	longTemporary := "." + strings.Repeat("a", pathquote.MaxRunes+16) + ".0"
	quoted := pathquote.Quote(longTemporary)

	t.Run("invalid temporary names are bounded", func(t *testing.T) {
		t.Parallel()
		root := openRoot(t, t.TempDir())
		nested := "dir/" + longTemporary

		err := atomicfile.ReplaceInRoot(t.Context(), root, "ir.json", nested, writing("new\n"))
		require.EqualError(t, err, fmt.Sprintf("temporary name %s is not one segment", pathquote.Quote(nested)))
		assert.NotContains(t, err.Error(), longTemporary)

		err = atomicfile.ReplaceInRoot(t.Context(), root, longTemporary, longTemporary, writing("new\n"))
		require.EqualError(t, err, fmt.Sprintf("temporary name %s is the output's own", quoted))
		assert.NotContains(t, err.Error(), longTemporary)
	})

	t.Run("existing temporary strips *fs.PathError path and bounds quote", func(t *testing.T) {
		t.Parallel()
		directory := t.TempDir()
		seed(t, filepath.Join(directory, longTemporary), "owner's\n", 0o644)

		err := atomicfile.ReplaceInRoot(t.Context(), openRoot(t, directory), "ir.json", longTemporary, writing("new\n"))
		require.ErrorIs(t, err, fs.ErrExist)
		assert.ErrorContains(t, err, fmt.Sprintf("create %s: ", quoted))
		assert.NotContains(t, err.Error(), longTemporary, "raw temporary path from OpenFile is stripped")
	})

	t.Run("cleanup removal strips *fs.PathError path", func(t *testing.T) {
		t.Parallel()
		create, _ := atomicfile.DiskOperations()
		refusedRename := func(*os.Root, string, string) error { return errStep }
		for _, tc := range []struct {
			end      func(cancel context.CancelFunc) error
			cause    error
			name     string
			wantText string
		}{
			{name: "fill fails", end: func(context.CancelFunc) error { return errFill }, cause: errFill},
			{name: "context ends", end: func(cancel context.CancelFunc) error { cancel(); return nil }, cause: context.Canceled},
			{name: "rename fails", end: func(context.CancelFunc) error { return nil }, cause: errStep, wantText: fmt.Sprintf("rename %s over it: ", quoted)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				ctx, cancel := context.WithCancel(t.Context())
				t.Cleanup(cancel)
				directory := t.TempDir()
				fill := func(io.Writer) error {
					require.NoError(t, os.Remove(filepath.Join(directory, longTemporary)))
					return tc.end(cancel)
				}

				err := atomicfile.ReplaceInWith(ctx, openRoot(t, directory), "ir.json", longTemporary, fill, create, refusedRename)
				require.ErrorIs(t, err, tc.cause)
				require.ErrorIs(t, err, fs.ErrNotExist)
				if tc.wantText != "" {
					assert.ErrorContains(t, err, tc.wantText)
				}
				assert.NotContains(t, err.Error(), longTemporary, "raw temporary path from Remove is stripped")
			})
		}
	})

	t.Run("file operations strip *fs.PathError path", func(t *testing.T) {
		t.Parallel()
		_, rename := atomicfile.DiskOperations()
		for _, tc := range []struct {
			fill      atomicfile.FillFunc
			cause     error
			name      string
			fails     string
			operation string
		}{
			{name: "chmod", fails: "chmod", operation: "chmod", fill: writing("new\n"), cause: errStep},
			{name: "write", fails: "write", operation: "write", fill: writing("new\n"), cause: errStep},
			{name: "sync", fails: "sync", operation: "sync", fill: writing("new\n"), cause: errStep},
			{name: "close", fails: "close", operation: "close", fill: writing("new\n"), cause: errStep},
			{name: "close after fill failure", fails: "close", operation: "close", fill: func(io.Writer) error { return errFill }, cause: errFill},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				directory := t.TempDir()
				seed(t, filepath.Join(directory, "ir.json"), "old\n", 0o640)
				pathErr := &fs.PathError{Op: tc.operation, Path: longTemporary, Err: errStep}

				err := atomicfile.ReplaceInWith(t.Context(), openRoot(t, directory), "ir.json", longTemporary, tc.fill, creatingFailingWith(tc.fails, pathErr), rename)
				require.ErrorIs(t, err, tc.cause)
				require.ErrorIs(t, err, errStep)
				assert.NotContains(t, err.Error(), longTemporary, "raw temporary path from %s is stripped", tc.operation)
			})
		}
	})

	t.Run("custom fill errors stay untouched", func(t *testing.T) {
		t.Parallel()
		directory := t.TempDir()
		customErr := &fs.PathError{Op: "encode", Path: "source/spec.yaml", Err: errFill}

		err := atomicfile.ReplaceInRoot(t.Context(), openRoot(t, directory), "ir.json", ".ir.json.0", func(io.Writer) error {
			return customErr
		})
		require.ErrorIs(t, err, errFill)
		assert.EqualError(t, err, customErr.Error())
	})
}

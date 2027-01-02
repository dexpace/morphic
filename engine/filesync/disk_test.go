// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/pathfmt"
)

// writeTree writes each file of files under directory, making each directory
// above it.
func writeTree(t *testing.T, directory string, files map[string]string) {
	t.Helper()
	for filePath, content := range files {
		at := filepath.Join(directory, filepath.FromSlash(filePath))
		require.NoError(t, os.MkdirAll(filepath.Dir(at), 0o755))
		require.NoError(t, os.WriteFile(at, []byte(content), 0o644))
	}
}

func TestReconcile_OnDiskPlansAFirstGenerationAndThenNothing(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	held := generationHolding(map[string]string{"a.go": "1", "models/b.go": "1"})
	planned, findings, err := filesync.Reconcile(t.Context(), directory, held, inputs)
	require.NoError(t, err)
	described := filesync.Describe(planned)
	assert.Equal(t, []string{"a.go", "models/b.go"}, writtenPaths(described))
	assert.Equal(t, []string{filesync.CodeManifestAbsent}, placed(findings))
	assert.True(t, described.RootExists)
	assert.Equal(t, directory, described.Root)
	assert.Equal(t, testTarget, described.Target)

	writeTree(t, directory, map[string]string{
		"a.go": marked("1"), "models/b.go": marked("1"), manifest.FileName: string(described.Manifest),
	})
	planned, findings, err = filesync.Reconcile(t.Context(), directory, held, inputs)
	require.NoError(t, err)
	assert.True(t, filesync.Describe(planned).NoOp)
	assert.Empty(t, findings)
}

func TestReconcile_OnDiskReadsARootNotYetMadeAsEmpty(t *testing.T) {
	t.Parallel()
	directory := filepath.Join(t.TempDir(), "sdk", "go")
	planned, findings, err := filesync.Reconcile(t.Context(), directory, generationHolding(map[string]string{"a.go": "1"}), inputs)
	require.NoError(t, err)
	assert.False(t, filesync.Describe(planned).RootExists)
	assert.Equal(t, []string{filesync.CodeManifestAbsent}, placed(findings))
	_, err = os.Stat(directory)
	assert.ErrorIs(t, err, os.ErrNotExist, "planning wrote nothing")
}

func TestReconcile_OnDiskRefusesARootThatIsAFile(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"sdk": "a file"})
	root := filepath.Join(directory, "sdk")
	_, findings, err := filesync.Reconcile(t.Context(), root, generationHolding(nil), inputs)
	require.ErrorContains(t, err, "not a directory")
	assert.Equal(t, 1, strings.Count(err.Error(), pathfmt.Quote(root)), "the root is named once: %v", err)
	assert.Equal(t, 1, strings.Count(err.Error(), "sdk"), "and not again in the system's error: %v", err)
	assert.Nil(t, findings)

	long := filepath.Join(directory, strings.Repeat("d", 200))
	writeTree(t, directory, map[string]string{strings.Repeat("d", 200): "a file"})
	_, _, err = filesync.Reconcile(t.Context(), long, generationHolding(nil), inputs)
	require.ErrorContains(t, err, "not a directory")
	assert.NotContains(t, err.Error(), long, "a long root is quoted within its bound alone")
}

// TestReconcile_OnDiskRefusesAWriteBesideAnOwnersDirectoryAtACollidingPath
// holds a generated Foo, beside a tracked foo and an owner's FOO/ holding a
// file, to engine/artifact-would-overwrite with nothing written, on a disk that
// tells the three apart: pruning foo and writing Foo would leave Foo beside
// FOO/, which no volume that ignores case can hold.
func TestReconcile_OnDiskRefusesAWriteBesideAnOwnersDirectoryAtACollidingPath(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	tracked := map[string]string{"foo": marked("1")}
	writeTree(t, directory, map[string]string{"foo": marked("1"), manifest.FileName: manifestOf(t, tracked)})
	if _, err := os.Stat(filepath.Join(directory, "FOO")); err == nil {
		t.Skip("the disk joins names folding alike, so it holds no FOO/ beside foo")
	}
	writeTree(t, directory, map[string]string{"FOO/mine.txt": "mine"})
	planned, findings, err := filesync.Reconcile(t.Context(), directory, generationHolding(map[string]string{"Foo": "2"}), inputs)
	require.NoError(t, err)
	assert.Equal(t, []string{filesync.CodeArtifactWouldOverwrite + " Foo"}, placed(findings))
	assert.True(t, filesync.Describe(planned).NoOp)
}

// TestReconcile_OnDiskMeetsASymlinkAsItself holds a symlink at or above a
// generated path to an error, and one at or above an orphaned path to a file
// kept as edited: nothing is written or pruned through either, though os.Root
// would follow the symlink above to a file with the digest the manifest
// records.
func TestReconcile_OnDiskMeetsASymlinkAsItself(t *testing.T) {
	t.Parallel()
	one := marked("1")
	for _, tc := range []struct {
		held     map[string]string
		tracked  map[string]string
		link     string
		name     string
		findings []string
		kept     []string
	}{
		{name: "a symlink at a generated path", link: "a.go", held: map[string]string{"a.go": "1"},
			findings: []string{filesync.CodeManifestAbsent, wouldOverwrite + "a.go"}},
		{name: "a symlink above a generated path", link: "models", held: map[string]string{"models/b/x.go": "1"},
			findings: []string{filesync.CodeManifestAbsent, wouldOverwrite + "models/b/x.go"}},
		{name: "a symlink at an orphaned path", link: "a.go", tracked: map[string]string{"a.go": one},
			findings: []string{fileEdited + "a.go"}, kept: []string{"a.go"}},
		{name: "a symlink above an orphaned path", link: "models", tracked: map[string]string{"models/b/x.go": one},
			findings: []string{fileEdited + "models/b/x.go"}, kept: []string{"models/b/x.go"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			writeTree(t, directory, map[string]string{"util/b/x.go": one, "util.go": one})
			pointsTo := "util"
			if tc.link == "a.go" {
				pointsTo = "util.go"
			}
			require.NoError(t, os.Symlink(pointsTo, filepath.Join(directory, tc.link)))
			if tc.tracked != nil {
				writeTree(t, directory, map[string]string{manifest.FileName: manifestOf(t, tc.tracked)})
			}
			planned, findings, err := filesync.Reconcile(t.Context(), directory, generationHolding(tc.held), inputs)
			require.NoError(t, err)
			described := filesync.Describe(planned)
			assert.Equal(t, tc.findings, placed(findings))
			assert.Equal(t, tc.kept, described.Edited)
			assert.Empty(t, described.Prunes)
			assert.Empty(t, described.Writes)
		})
	}
}

// TestReconcile_OnDiskReadsNoReservedNameThroughASymlink holds a symlink at
// each of the root's reserved names, leading to what a run would read there, to
// an error with nothing planned, as os.Root would follow each to the file.
func TestReconcile_OnDiskReadsNoReservedNameThroughASymlink(t *testing.T) {
	t.Parallel()
	one := marked("1")
	for reserved, content := range map[string]string{
		manifest.FileName:             manifestOf(t, map[string]string{"a.go": one}),
		manifest.PendingName:          pendingOf(t, map[string][]string{"a.go": {one}}),
		manifest.PendingTemporaryName: `{"sche`,
	} {
		t.Run(reserved, func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			writeTree(t, directory, map[string]string{"a.go": one, "elsewhere.json": content})
			require.NoError(t, os.Symlink("elsewhere.json", filepath.Join(directory, reserved)))
			planned, findings, err := filesync.Reconcile(t.Context(), directory, generationHolding(map[string]string{"b.go": "2"}), inputs)
			require.NoError(t, err)
			assert.Equal(t, []string{filesync.CodeManifestInvalid + " " + reserved}, placed(findings))
			assert.True(t, planned.Blocked())
		})
	}
}

// stubSavingOwner is a volume over the disk where an owner saves a file in
// directory once applying, its write journal landed, has asked method of it,
// the last call before its removal.
type stubSavingOwner struct {
	filesync.Volume

	root, directory, method string
}

// save has the owner save the file where method asked of name is the call.
func (v stubSavingOwner) save(method, name string) error {
	_, err := os.Stat(filepath.Join(v.root, manifest.PendingName))
	if isWriting := err == nil; isWriting && name == v.directory && method == v.method {
		return os.WriteFile(filepath.Join(v.root, name, "mine.txt"), []byte("mine"), 0o600)
	}
	return nil
}

func (v stubSavingOwner) Lstat(name string) (fs.FileInfo, error) {
	info, err := v.Volume.Lstat(name)
	return info, errors.Join(err, v.save("Lstat", name))
}

func (v stubSavingOwner) ReadDir(ctx context.Context, name string, limit int) ([]fs.DirEntry, error) {
	entries, err := v.Volume.ReadDir(ctx, name, limit)
	return entries, errors.Join(err, v.save("ReadDir", name))
}

// TestApply_OnDiskKeepsAFileSavedInADirectoryItFoundEmpty holds a directory a
// prune emptied, and one at a write's path, to staying where an owner saves a
// file in it between the last call made of it and its removal: the run stops
// there with the file kept, as a removal of a whole tree would not.
func TestApply_OnDiskKeepsAFileSavedInADirectoryItFoundEmpty(t *testing.T) {
	t.Parallel()
	one := marked("1")
	for name, tc := range map[string]struct {
		tracked             map[string]string
		empty, method, says string
	}{
		"above a prune":     {tracked: map[string]string{"old/gone.go": one}, empty: "old", method: "ReadDir", says: `remove "old": `},
		"at a write's path": {empty: "new.go", method: "Lstat", says: `the directory "new.go" holds something by now, in the way of writing it: `},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, tc.tracked)
			writeTree(t, root, map[string]string{manifest.FileName: manifestOf(t, tc.tracked)})
			require.NoError(t, os.MkdirAll(filepath.Join(root, tc.empty), 0o755))
			planned, _, err := filesync.Reconcile(t.Context(), root, generationHolding(map[string]string{"new.go": "1"}), inputs)
			require.NoError(t, err)
			open := func(rootPath string) (filesync.Volume, error) {
				opened, openErr := filesync.OpenRoot(rootPath)
				return stubSavingOwner{Volume: opened, root: rootPath, directory: tc.empty, method: tc.method}, openErr
			}
			require.ErrorContains(t, filesync.ApplyOn(t.Context(), open, filesync.CreateRoot, planned), tc.says)
			saved, err := os.ReadFile(filepath.Join(root, tc.empty, "mine.txt"))
			require.NoError(t, err)
			assert.Equal(t, "mine", string(saved))
		})
	}
}

// stubOwnerOnceLanded is a volume over the disk whose owner acts as soon as the
// write journal has landed.
type stubOwnerOnceLanded struct {
	filesync.Volume

	acts func() error
}

func (v stubOwnerOnceLanded) Replace(ctx context.Context, name, temporary string, content []byte) error {
	err := v.Volume.Replace(ctx, name, temporary, content)
	if err == nil && name == manifest.PendingName {
		err = v.acts()
	}
	return err
}

// TestApply_OnDiskFollowsNoSymlinkPutInADirectorysPlace holds a symlink its owner
// puts where a write needs a directory, or where a pruned file's was, once the
// writes have begun, to being left with what it leads to: os.Root follows one
// inside the root, so a write through it would land over the owner's file, and a
// directory it leads to that is empty would have it removed for one.
func TestApply_OnDiskFollowsNoSymlinkPutInADirectorysPlace(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		tracked, held map[string]string
		// from is where the owner puts the symlink, and leadsTo what to.
		from, leadsTo string
		refused       bool
	}{
		"where a write needs one": {held: map[string]string{"models/a.go": "1"}, from: "models", leadsTo: "util", refused: true},
		"where a pruned file's was": {tracked: map[string]string{"old/gone.go": marked("1")}, held: map[string]string{"new.go": "1"},
			from: "old", leadsTo: "empty"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, tc.tracked)
			writeTree(t, root, map[string]string{"util/a.go": "mine", manifest.FileName: manifestOf(t, tc.tracked)})
			require.NoError(t, os.Mkdir(filepath.Join(root, "empty"), 0o755))
			planned, _, err := filesync.Reconcile(t.Context(), root, generationHolding(tc.held), inputs)
			require.NoError(t, err)
			at := filepath.Join(root, tc.from)
			open := func(rootPath string) (filesync.Volume, error) {
				opened, openErr := filesync.OpenRoot(rootPath)
				return stubOwnerOnceLanded{Volume: opened, acts: func() error {
					return errors.Join(os.RemoveAll(at), os.Symlink(tc.leadsTo, at))
				}}, openErr
			}
			err = filesync.ApplyOn(t.Context(), open, filesync.CreateRoot, planned)
			if tc.refused {
				require.ErrorIs(t, err, filesync.ErrRootChanged)
			} else {
				require.NoError(t, err)
			}
			leadsTo, err := os.Readlink(at)
			require.NoError(t, err, "the symlink stays")
			assert.Equal(t, tc.leadsTo, leadsTo)
			assert.DirExists(t, filepath.Join(root, "empty"))
			saved, err := os.ReadFile(filepath.Join(root, "util", "a.go"))
			require.NoError(t, err)
			assert.Equal(t, "mine", string(saved))
		})
	}
}

// TestApply_OnDiskLetsTheUmaskNarrowADirectorysMode holds each directory
// applying makes, the root and those above it among them, to the mode the
// umask leaves of 0777, which is what os.Mkdir gives one beside them: an SDK
// is its owner's to share, so none is made private.
func TestApply_OnDiskLetsTheUmaskNarrowADirectorysMode(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(directory, "beside"), 0o777))
	planned, _, err := filesync.Reconcile(t.Context(), filepath.Join(directory, "out", "sdk"), generationHolding(map[string]string{"a/b/c.go": "1"}), inputs)
	require.NoError(t, err)
	require.NoError(t, filesync.Apply(t.Context(), planned))
	want, err := os.Stat(filepath.Join(directory, "beside"))
	require.NoError(t, err)
	for _, made := range []string{"out", "out/sdk", "out/sdk/a", "out/sdk/a/b"} {
		info, statErr := os.Stat(filepath.Join(directory, filepath.FromSlash(made)))
		require.NoError(t, statErr)
		assert.Equal(t, want.Mode(), info.Mode(), made)
	}
}

func TestReadDir_HoldsAListingToItsBound(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"c": "", "a": "", "b": ""})
	names, err := filesync.ReadDirOfRoot(t.Context(), directory, ".", 3)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b", "c"}, names, "in byte order of name")
	_, err = filesync.ReadDirOfRoot(t.Context(), directory, ".", 2)
	require.ErrorIs(t, err, filesync.ErrPastBounds)

	_, err = filesync.ReadDirOfRoot(t.Context(), directory, "a", 3)
	require.Error(t, err, "a file is no directory")
	_, err = filesync.ReadDirOfRoot(t.Context(), directory, "gone", 3)
	require.ErrorIs(t, err, os.ErrNotExist)
}

// TestReadDir_ListsADirectoryPastABatch holds a listing to every entry of a
// directory of as many files as one read of it takes, and of one more, in byte
// order, and to its bound where the last batch passes it by one.
func TestReadDir_ListsADirectoryPastABatch(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	var files []string
	for index := range 1025 {
		files = append(files, fmt.Sprintf("f%04d", index))
		require.NoError(t, os.WriteFile(filepath.Join(directory, files[index]), nil, 0o600))
		if len(files) < 1024 {
			continue
		}
		names, err := filesync.ReadDirOfRoot(t.Context(), directory, ".", len(files))
		require.NoError(t, err)
		assert.Equal(t, files, names)
		_, err = filesync.ReadDirOfRoot(t.Context(), directory, ".", len(files)-1)
		assert.ErrorIs(t, err, filesync.ErrPastBounds)
	}
}

// TestReadDir_StopsBetweenBatchesAfterACancel holds osRoot.ReadDir to
// checking ctx before each listingBatch read, so a cancel arriving after the
// first batch over a directory exceeding one batch ends with context.Canceled.
func TestReadDir_StopsBetweenBatchesAfterACancel(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	const fileCount = 1025
	for index := range fileCount {
		require.NoError(t, os.WriteFile(filepath.Join(directory, fmt.Sprintf("f%04d", index)), nil, 0o644))
	}
	ctx := &ctxtest.Countdown{Context: t.Context(), Left: 1}
	names, err := filesync.ReadDirOfRoot(ctx, directory, ".", filesync.MaxListedEntries)
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, names)
	assert.Equal(t, 2, ctx.Calls)
}

// stubOccupiedTemporary is a volume over the disk where each temporary file's
// name is taken as the write reaches it, past applying's own check.
type stubOccupiedTemporary struct {
	filesync.Volume

	root string
}

func (v stubOccupiedTemporary) Replace(ctx context.Context, name, temporary string, content []byte) error {
	if name != manifest.PendingName {
		if err := os.WriteFile(filepath.Join(v.root, filepath.Dir(name), temporary), nil, 0o644); err != nil {
			return err
		}
	}
	return v.Volume.Replace(ctx, name, temporary, content)
}

// TestApply_OnDiskNamesEachPathOnceWithinItsBound holds a root applying cannot
// make, one it cannot open and a write that fails on a real disk to naming
// each path once, by its tail: the system's error, and the atomic replace's,
// would write a long one again, whole.
func TestApply_OnDiskNamesEachPathOnceWithinItsBound(t *testing.T) {
	t.Parallel()
	directory, long := t.TempDir(), strings.Repeat("d", 200)
	held := generationHolding(map[string]string{long + "/f.txt": "1"})

	under := filepath.Join(directory, long, "sdk")
	plan, _, err := filesync.Reconcile(t.Context(), under, held, inputs)
	require.NoError(t, err)
	writeTree(t, directory, map[string]string{long: "a file"})
	err = filesync.Apply(t.Context(), plan)
	assert.EqualError(t, err, `apply "go" under `+pathfmt.Quote(under)+": open: not a directory")
	err = filesync.ApplyOn(t.Context(), absentRoot, filesync.CreateRoot, plan)
	assert.EqualError(t, err, `apply "go" under `+pathfmt.Quote(under)+": create the root: mkdir: not a directory")

	root := t.TempDir()
	plan, _, err = filesync.Reconcile(t.Context(), root, held, inputs)
	require.NoError(t, err)
	err = filesync.ApplyOn(t.Context(), func(rootPath string) (filesync.Volume, error) {
		opened, openErr := filesync.OpenRoot(rootPath)
		return stubOccupiedTemporary{Volume: opened, root: rootPath}, openErr
	}, filesync.CreateRoot, plan)
	assert.EqualError(t, err, `apply "go" under `+pathfmt.Quote(root)+": write "+pathfmt.Quote(long+"/f.txt")+
		`: create ".morphic.tmp": openat: file exists`)
}

// TestApply_OnDiskDropsARecordedPathNoVolumeHolds holds a path the manifest or
// a write journal records, and the volume cannot hold, to being dropped like
// another the generation leaves out: applying looks each up by name, where
// planning found nothing listed. Planning itself asks the volume for the last,
// 510 bytes long, as a listed name of 170 folds alike. A volume counting a name's
// characters and not its bytes, as APFS does, can hold that one and find the
// listed file there: Apple does not say whether it counts before it normalizes or
// after. The case is skipped on one that does.
func TestApply_OnDiskDropsARecordedPathNoVolumeHolds(t *testing.T) {
	t.Parallel()
	held := generationHolding(map[string]string{"a.go": "2"})
	const composed, decomposed, count = "\u0390", "\u03b9\u0308\u0301", 85
	for index, recorded := range append(slices.Clone(unholdablePaths), strings.Repeat(decomposed, count)) {
		for name, files := range map[string]map[string]string{
			"in the manifest": {
				"a.go": marked("1"), manifest.FileName: manifestOf(t, map[string]string{"a.go": marked("1"), recorded: "x"}),
			},
			"in a write journal": {
				"a.go": marked("1"), manifest.PendingName: pendingOf(t, map[string][]string{"a.go": {marked("1")}, recorded: {"x"}}),
			},
		} {
			files[strings.Repeat(composed, count)] = "mine"
			t.Run(fmt.Sprintf("%s/path %d", name, index), func(t *testing.T) {
				t.Parallel()
				directory := t.TempDir()
				writeTree(t, directory, files)
				_, lookupErr := os.Lstat(filepath.Join(directory, recorded))
				if lookupErr == nil {
					t.Skipf("this volume finds the owner's file under %q", recorded)
				}
				require.NotErrorIs(t, lookupErr, fs.ErrNotExist, "%q is refused for its name, not absent", recorded)
				planned, _, err := filesync.Reconcile(t.Context(), directory, held, inputs)
				require.NoError(t, err, "%q", recorded)
				require.NoError(t, filesync.Apply(t.Context(), planned), "%q", recorded)

				written, err := os.ReadFile(filepath.Join(directory, manifest.FileName))
				require.NoError(t, err)
				assert.Equal(t, map[string]string{"a.go": digestOf(marked("2"))}, manifestFiles(t, written), "%q", recorded)
				planned, findings, err := filesync.Reconcile(t.Context(), directory, held, inputs)
				require.NoError(t, err)
				assert.True(t, filesync.Describe(planned).NoOp, "%q", recorded)
				assert.Empty(t, findings, "%q", recorded)
			})
		}
	}
}

// absentRoot opens no root, as where nothing exists at its path.
func absentRoot(string) (filesync.Volume, error) { return nil, fs.ErrNotExist }

// TestReconcile_OnDiskRefusesARootThroughADanglingSymlink holds a root that is a
// symlink whose target does not exist, or lies under one, to an error naming
// the symlink before anything is written, as making the root through it would
// fail once other roots were; and one under a symlink to a directory that
// exists to a root like any other, made there.
func TestReconcile_OnDiskRefusesARootThroughADanglingSymlink(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(directory, "made"), 0o755))
	for link, leadsTo := range map[string]string{"dangling": "nothing", "chained": "dangling", "standing": "made"} {
		require.NoError(t, os.Symlink(leadsTo, filepath.Join(directory, link)))
	}
	held := generationHolding(map[string]string{"a.go": "1"})
	for _, tc := range []struct{ root, link string }{
		{"dangling", "dangling"}, {"dangling/sdk/go", "dangling"}, {"chained/sdk", "chained"},
	} {
		root := filepath.Join(directory, filepath.FromSlash(tc.root))
		_, findings, err := filesync.Reconcile(t.Context(), root, held, inputs)
		assert.EqualError(t, err, fmt.Sprintf(`plan "go" under %s: %s: a dangling symlink blocks the output root; make the directory it leads to`,
			pathfmt.Quote(root), pathfmt.Quote(filepath.Join(directory, tc.link))))
		assert.Nil(t, findings)
	}

	root := filepath.Join(directory, "standing", "sdk", "go")
	planned, _, err := filesync.Reconcile(t.Context(), root, held, inputs)
	require.NoError(t, err)
	require.NoError(t, filesync.Apply(t.Context(), planned))
	assert.FileExists(t, filepath.Join(directory, "made", "sdk", "go", "a.go"))
}

// TestReconcile_OnDiskRefusesAnUncleanedRoot holds Reconcile to refusing an
// uncleaned root before touching disk: a missing segment before ".." beside an
// existing directory holding owner's content, and a symlink before ".." beside
// a dangling one, both fail as not clean rather than resolving against disk.
func TestReconcile_OnDiskRefusesAnUncleanedRoot(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	writeTree(t, base, map[string]string{"out/mine.go": "mine"})
	require.NoError(t, os.MkdirAll(filepath.Join(base, "sub", "target"), 0o755))
	require.NoError(t, os.Symlink(filepath.Join("sub", "target"), filepath.Join(base, "link")))
	require.NoError(t, os.Symlink("nothing", filepath.Join(base, "dangling")))

	held := generationHolding(map[string]string{"mine.go": "1"})
	for _, tc := range []struct {
		name string
		root string
	}{
		{name: "missing segment before parent", root: base + "/ghost/../out"},
		{name: "symlink before parent to dangling", root: base + "/link/../dangling"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, findings, err := filesync.Reconcile(t.Context(), tc.root, held, inputs)
			require.ErrorContains(t, err, "the output root is not clean")
			assert.Nil(t, findings)
		})
	}
	content, err := os.ReadFile(filepath.Join(base, "out", "mine.go"))
	require.NoError(t, err)
	assert.Equal(t, "mine", string(content))
	_, err = os.Lstat(filepath.Join(base, "ghost"))
	assert.ErrorIs(t, err, fs.ErrNotExist)
}

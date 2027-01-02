// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"syscall"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/pathfmt"
)

// ErrRootChanged reports a root that changed since its writes were planned: a
// path reconciliation depended on no longer holds what was read there, a
// colliding entry came or went, or a directory blocking a write is no longer
// empty by the time it is written. Planning again reads the root as it is now.
var ErrRootChanged = errors.New("the output root changed since its writes were planned; run again to plan them afresh")

// Apply carries out planned's writes and prunes in the five steps of
// docs/emitters/write-integrate.md, deciding nothing, so a run interrupted
// after any operation recovers on the next run that writes. A no-op plan does
// nothing and does not create the root. A root changed since planning returns
// ErrRootChanged before any write; a zero Changeset, a nil or done ctx, and
// content whose digest changed since planning are caller mistakes. ctx is
// checked before each read, sync, and operation.
func Apply(ctx context.Context, planned Changeset) error {
	return applyOn(ctx, openRoot, createRoot, planned)
}

// applyOn is Apply reaching the root through open, creating it through
// create.
func applyOn(ctx context.Context, open opener, create creator, planned Changeset) error {
	if planned.root == "" {
		return errors.New("apply: a zero Changeset; only Reconcile builds one")
	}
	if err := planned.apply(ctx, open, create); err != nil {
		return fmt.Errorf("apply %q under %s: %w", planned.target, pathfmt.Quote(planned.root), err)
	}
	return nil
}

// apply is applyOn over a changeset Reconcile built, its errors naming neither
// the target nor the root.
func (c Changeset) apply(ctx context.Context, open opener, create creator) error {
	if ctx == nil {
		return errors.New("nil context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.noOp {
		return nil
	}
	if err := c.checkContent(ctx); err != nil {
		return err
	}
	fsys, err := c.openUnchanged(ctx, open, create)
	if err != nil {
		return err
	}
	return errors.Join(c.carryOut(ctx, fsys), fsys.Close())
}

// checkContent holds each write's bytes, shared with the generation, to the
// digest planned, checking ctx before each write: bytes the caller changed
// since to another digest were not reconciled by Reconcile. A change
// manifest.Digest normalizes away, such as a line ending, is written because
// the manifest records it identically.
func (c Changeset) checkContent(ctx context.Context) error {
	for _, write := range c.writes {
		if err := ctx.Err(); err != nil {
			return err
		}
		if manifest.Digest(write.content) != write.digest {
			return fmt.Errorf("the content of %s changed since its write was planned", pathfmt.Quote(write.path))
		}
	}
	return nil
}

// openUnchanged opens the root once step 1 finds every path planned on
// unchanged (docs/emitters/write-integrate.md): a root Reconcile found absent is
// created if still absent, and an existing one is verified again.
func (c Changeset) openUnchanged(ctx context.Context, open opener, create creator) (rootFS, error) {
	fsys, err := open(c.root)
	switch {
	case errors.Is(err, fs.ErrNotExist) && c.rootExists:
		return nil, fmt.Errorf("the root is gone: %w", ErrRootChanged)
	case errors.Is(err, fs.ErrNotExist):
		return c.createRoot(ctx, open, create)
	case err != nil:
		return nil, err
	}
	if err = c.readAgain(ctx, fsys); err != nil {
		return nil, errors.Join(err, fsys.Close())
	}
	return fsys, nil
}

// createRoot makes the root Reconcile found absent, one operation, and opens it.
func (c Changeset) createRoot(ctx context.Context, open opener, create creator) (rootFS, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := create(c.root); err != nil {
		return nil, fmt.Errorf("create the root: %w", err)
	}
	return open(c.root)
}

// readAgain reads every path reconciliation depended on as planning read it,
// and returns ErrRootChanged for the first, in byte order, holding something
// else. Files are read in byte order too, so the first of several that cannot
// be read is the one named.
func (c Changeset) readAgain(ctx context.Context, fsys rootFS) error {
	reserved, err := readReservedFiles(ctx, fsys)
	if err != nil {
		return err
	}
	again := reserved.observations()
	planned := slices.Sorted(maps.Keys(c.observed))
	paths := slices.DeleteFunc(slices.Clone(planned), func(requestedPath string) bool {
		_, isReserved := again[requestedPath]
		return isReserved
	})
	reads := newReader(fsys)
	if err = reads.explore(ctx, paths); err != nil {
		return err
	}
	for _, requestedPath := range paths {
		resolved := reads.snapshot.resolve(requestedPath)
		seen := observation{kind: resolved.kind}
		if resolved.kind == kindFile {
			if err = reads.readFile(ctx, resolved.storedPath); err != nil {
				return err
			}
			seen.digest = reads.snapshot.files[resolved.storedPath].digest
		}
		again[requestedPath] = seen
	}
	for _, requestedPath := range planned {
		if again[requestedPath] != c.observed[requestedPath] {
			return fmt.Errorf("%s no longer holds what was read there: %w", pathfmt.Quote(requestedPath), ErrRootChanged)
		}
	}
	return c.checkCollisions(reads.snapshot.entriesByFoldKey)
}

// checkCollisions returns ErrRootChanged for the first entry, in byte order of
// its folded path and then of its storedPath, that exists under a colliding
// path of a planned path where planning found none, or no longer exists where
// planning found one: on a case-sensitive volume, the paths readAgain reads
// are blind to another colliding entry created since.
func (c Changeset) checkCollisions(entriesByFoldKey map[string][]storedEntry) error {
	folded := slices.Collect(maps.Keys(entriesByFoldKey))
	for key := range c.entriesByFoldKey {
		if _, listedNow := entriesByFoldKey[key]; !listedNow {
			folded = append(folded, key)
		}
	}
	slices.Sort(folded)
	for _, key := range folded {
		if changed, differs := firstDifference(entriesByFoldKey[key], c.entriesByFoldKey[key]); differs {
			return fmt.Errorf("entry at %s, colliding with a planned path, changed since: %w", pathfmt.Quote(changed), ErrRootChanged)
		}
	}
	return nil
}

// firstDifference returns the storedPath of the first entry, in byte order,
// that one of two listings holds and the other does not, each in byte order of
// storedPath as explore leaves it. They hold the same entries up to where they
// first differ, so the lesser path there is missing from the other.
func firstDifference(one, other []storedEntry) (string, bool) {
	for index := range max(len(one), len(other)) {
		switch {
		case index == len(one):
			return other[index].storedPath, true
		case index == len(other):
			return one[index].storedPath, true
		case one[index] != other[index]:
			return min(one[index].storedPath, other[index].storedPath), true
		}
	}
	return "", false
}

// carryOut runs steps 2 to 5 on the opened root: the write journal written
// (removing any existing temporary file first), the prunes and empty-directory
// removals, the writes, then the manifest written and the write journal
// removed. Each manifest is synced before what it records is done, and steps
// 3 and 4 are synced before the manifest records them, so a power loss cannot
// roll back a record while its effects persist. So is the write journal's
// removal, since one a power loss brings back has the next run take a file its
// owner saved at a temporary path meanwhile for a leftover.
func (c Changeset) carryOut(ctx context.Context, fsys rootFS) error {
	for _, directory := range c.syncBeforePending {
		if err := makeDurable(ctx, fsys, directory); err != nil && !isNotExistOrNotDirectory(err) {
			return err
		}
	}
	if c.observed[manifest.PendingTemporaryName].kind == kindFile {
		if err := remove(ctx, fsys, manifest.PendingTemporaryName); err != nil {
			return err
		}
	}
	if err := replace(ctx, fsys, manifest.PendingName, manifest.PendingTemporaryName, c.pending); err != nil {
		return err
	}
	if err := makeDurable(ctx, fsys, "."); err != nil {
		return err
	}
	tracker := &syncTracker{rootFS: fsys, dirty: make(map[string]bool)}
	if err := applyPrunes(ctx, tracker, c.prunes, c.droppedDirectories); err != nil {
		return err
	}
	// Each directory a write passes through is looked up once in the run, not
	// once for each write under it, so lookups grow with the directories and
	// the writes, not with the writes times their depth. A symlink put in place
	// of one already looked up is therefore not caught here. os.Root still refuses
	// one leading out of the root, and the next plan catches one leading inside
	// it (docs/emitters/write-integrate.md, "Known limitations").
	checked := make(map[string]bool)
	for _, write := range c.writes {
		if err := writeArtifact(ctx, tracker, write, checked); err != nil {
			return err
		}
	}
	if err := tracker.syncDirty(ctx); err != nil {
		return err
	}
	if err := replace(ctx, fsys, manifest.FileName, manifest.PendingTemporaryName, c.manifest); err != nil {
		return err
	}
	if err := makeDurable(ctx, fsys, "."); err != nil {
		return err
	}
	if err := remove(ctx, fsys, manifest.PendingName); err != nil {
		return err
	}
	return makeDurable(ctx, fsys, ".")
}

// syncTracker wraps a rootFS to record each directory dirtied by a removal,
// directory creation, or replace, so they are synced together once rather than
// after each operation.
type syncTracker struct {
	rootFS

	dirty map[string]bool
}

func (t *syncTracker) Remove(name string) error {
	if err := t.rootFS.Remove(name); err != nil {
		return err
	}
	t.dirty[path.Dir(name)] = true
	return nil
}

func (t *syncTracker) Mkdir(name string) error {
	if err := t.rootFS.Mkdir(name); err != nil {
		return err
	}
	t.dirty[path.Dir(name)] = true
	return nil
}

func (t *syncTracker) Replace(ctx context.Context, name, temporary string, content []byte) error {
	if err := t.rootFS.Replace(ctx, name, temporary, content); err != nil {
		return err
	}
	t.dirty[path.Dir(name)] = true
	return nil
}

// syncDirty syncs each dirty directory, in byte order, skipping any that no
// longer exist: removed since, under its own name or a colliding one, its
// removal dirtied its parent directory, which is synced.
func (t *syncTracker) syncDirty(ctx context.Context) error {
	for _, directory := range slices.Sorted(maps.Keys(t.dirty)) {
		if err := makeDurable(ctx, t.rootFS, directory); err != nil && !isNotExistOrNotDirectory(err) {
			return err
		}
	}
	return nil
}

// makeDurable syncs directory name, checking ctx first.
func makeDurable(ctx context.Context, fsys rootFS, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := fsys.Sync(name); err != nil {
		return fmt.Errorf("sync %s: %w", pathfmt.Quote(name), err)
	}
	return nil
}

// applyPrunes removes each file the plan prunes, in byte order of path, where
// one still exists, each followed by the removal of empty ancestor directories;
// then removes each of droppedDirectories that is empty and any ancestor that
// leaves empty.
func applyPrunes(ctx context.Context, fsys rootFS, prunes, droppedDirectories []string) error {
	gone := make(map[string]bool)
	for _, requestedPath := range prunes {
		info, err := lstat(ctx, fsys, requestedPath)
		switch {
		case isNotExistOrNotDirectory(err):
		case err != nil:
			return fmt.Errorf("read %s: %w", pathfmt.Quote(requestedPath), err)
		case info.Mode().IsRegular():
			if err = remove(ctx, fsys, requestedPath); err != nil {
				return err
			}
		}
		directory, _ := split(requestedPath)
		if err = removeEmptyFrom(ctx, fsys, directory, gone); err != nil {
			return err
		}
	}
	for _, directory := range droppedDirectories {
		if err := removeEmptyFrom(ctx, fsys, directory, gone); err != nil {
			return err
		}
	}
	return nil
}

// removeEmptyFrom removes directory and each ancestor directory that is empty,
// deepest first, skipping any already gone and stopping at the first that is
// non-empty or not a directory, including a file in a directory's place. It
// records each path found absent or removed in gone so later walks reaching an
// ancestor already gone stop there.
func removeEmptyFrom(ctx context.Context, fsys rootFS, directory string, gone map[string]bool) error {
	for ; directory != ""; directory, _ = split(directory) {
		if gone[directory] {
			return nil
		}
		info, err := lstat(ctx, fsys, directory)
		if isNotExistOrNotDirectory(err) {
			gone[directory] = true
			continue
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", pathfmt.Quote(directory), err)
		}
		if !info.IsDir() {
			return nil
		}
		empty, err := isEmptyDirectory(ctx, fsys, directory)
		if err != nil || !empty {
			return err
		}
		if err = remove(ctx, fsys, directory); err != nil {
			return err
		}
		gone[directory] = true
	}
	return nil
}

// isNotExistOrNotDirectory reports whether err indicates that nothing exists
// at a path: either no entry, or a non-directory ancestor, which the OS
// reports as ENOTDIR rather than ENOENT.
func isNotExistOrNotDirectory(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// isEmptyDirectory reports whether the directory at name holds no entry,
// checking ctx first. It asks for limit 0, so the rootFS reads at most one
// entry before reporting non-empty, avoiding a full listing on prune.
func isEmptyDirectory(ctx context.Context, fsys rootFS, name string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	_, err := fsys.ReadDir(ctx, name, 0)
	switch {
	case errors.Is(err, errLimitExceeded):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("list %s: %w", pathfmt.Quote(name), err)
	}
	return true, nil
}

// writeArtifact writes one artifact (step 4): the empty directory planning found
// at its path, where there is one, is removed, then each parent directory its
// path needs is created shallow first, then the file is written through its
// temporary path. Planning refuses a write over a directory anything stays in,
// so one holding anything by then, even an empty directory, is ErrRootChanged
// and left as it is.
func writeArtifact(ctx context.Context, fsys rootFS, write plannedWrite, checked map[string]bool) error {
	info, err := lstat(ctx, fsys, write.path)
	switch {
	case err == nil && info.IsDir():
		err = remove(ctx, fsys, write.path)
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("the directory %s holds something by now, in the way of writing it: %w", pathfmt.Quote(write.path), ErrRootChanged)
		}
		if err != nil {
			return err
		}
	case err != nil && !isNotExistOrNotDirectory(err):
		return fmt.Errorf("read %s: %w", pathfmt.Quote(write.path), err)
	}
	if err = makeDirectoriesFor(ctx, fsys, write.path, checked); err != nil {
		return err
	}
	return replace(ctx, fsys, write.path, manifest.TemporaryName, write.content)
}

// makeDirectoriesFor creates each parent directory requestedPath needs, shallow
// first, where none exists; a file or symlink there is ErrRootChanged. It
// checks only directories not yet in checked, below the deepest recorded one,
// and records each it checks or creates.
func makeDirectoriesFor(ctx context.Context, fsys rootFS, requestedPath string, checked map[string]bool) error {
	var from int
	for directory, _ := split(requestedPath); directory != ""; directory, _ = split(directory) {
		if checked[directory] {
			from = len(directory) + 1
			break
		}
	}
	for end := from; end < len(requestedPath); end++ {
		if requestedPath[end] != '/' {
			continue
		}
		directory := requestedPath[:end]
		info, err := lstat(ctx, fsys, directory)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err = mkdir(ctx, fsys, directory); err != nil {
				return err
			}
		case err != nil:
			return fmt.Errorf("read %s: %w", pathfmt.Quote(directory), err)
		case !info.IsDir():
			return fmt.Errorf("%s is no directory, in the way of writing %s: %w", pathfmt.Quote(directory), pathfmt.Quote(requestedPath), ErrRootChanged)
		}
		checked[directory] = true
	}
	return nil
}

// lstat describes name, checking ctx first.
func lstat(ctx context.Context, fsys rootFS, name string) (fs.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return fsys.Lstat(name)
}

// remove is one operation: name removed, checking ctx first.
func remove(ctx context.Context, fsys rootFS, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := fsys.Remove(name); err != nil {
		return fmt.Errorf("remove %s: %w", pathfmt.Quote(name), err)
	}
	return nil
}

// mkdir is one operation: the directory name created, checking ctx first.
func mkdir(ctx context.Context, fsys rootFS, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := fsys.Mkdir(name); err != nil {
		return fmt.Errorf("make directory %s: %w", pathfmt.Quote(name), err)
	}
	return nil
}

// replace is one operation: name replaced with content through temporary,
// checking ctx first.
func replace(ctx context.Context, fsys rootFS, name, temporary string, content []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := fsys.Replace(ctx, name, temporary, content); err != nil {
		return fmt.Errorf("write %s: %w", pathfmt.Quote(name), err)
	}
	return nil
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"syscall"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/pathquote"
)

// ErrRootMoved reports a root that changed since its writes were planned: a
// path a decision turned on no longer holds what was read there, an entry
// under another spelling of one came or went, or a directory in a write's way
// holds something by the time it is written.
var ErrRootMoved = errors.New("the output root changed since its writes were planned")

// Apply carries out planned's writes and prunes in the five steps of
// docs/emitters/write-integrate.md, deciding nothing, so a run cut after any
// operation heals on the next run that writes. A plan that changes nothing
// does nothing, the root not created either. A root changed since it was
// planned is ErrRootMoved, met before any write; a zero Planned, a nil or
// done ctx and content whose digest changed since planning are the caller's
// mistakes. ctx is asked before each read, sync and operation.
func Apply(ctx context.Context, planned Planned) error {
	return applyOn(ctx, openRoot, createRoot, planned)
}

// applyOn is Apply reaching the root through open, creating it through
// create.
func applyOn(ctx context.Context, open opener, create creator, planned Planned) error {
	if planned.root == "" {
		return errors.New("apply: a zero Planned; only Plan builds one")
	}
	if err := planned.apply(ctx, open, create); err != nil {
		return fmt.Errorf("apply %q under %s: %w", planned.target, pathquote.Quote(planned.root), err)
	}
	return nil
}

// apply is applyOn over a plan Plan built, its errors naming neither the
// target nor the root.
func (p Planned) apply(ctx context.Context, open opener, create creator) error {
	if ctx == nil {
		return errors.New("nil context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.changesNothing {
		return nil
	}
	if err := p.checkContent(ctx); err != nil {
		return err
	}
	opened, err := p.openUnmoved(ctx, open, create)
	if err != nil {
		return err
	}
	return errors.Join(p.carryOut(ctx, opened), opened.Close())
}

// checkContent holds each write's bytes, shared with the generation, to the
// digest planned, ctx asked before each write: bytes the caller changed since
// to another digest are no write any plan judged. A change manifest.Digest
// normalizes away, such as a line ending's, is written, as the manifest records
// it alike.
func (p Planned) checkContent(ctx context.Context) error {
	for _, write := range p.writes {
		if err := ctx.Err(); err != nil {
			return err
		}
		if manifest.Digest(write.content) != write.digest {
			return fmt.Errorf("the content of %s changed since its write was planned", pathquote.Quote(write.path))
		}
	}
	return nil
}

// openUnmoved opens the root once step 1 finds every path planned on as it
// was read (docs/emitters/write-integrate.md): a root Plan found absent is
// created where it is absent still, and one standing is read again.
func (p Planned) openUnmoved(ctx context.Context, open opener, create creator) (volume, error) {
	opened, err := open(p.root)
	switch {
	case errors.Is(err, fs.ErrNotExist) && p.rootExists:
		return nil, fmt.Errorf("the root is gone: %w", ErrRootMoved)
	case errors.Is(err, fs.ErrNotExist):
		return p.createRoot(ctx, open, create)
	case err != nil:
		return nil, err
	}
	if err = p.readAgain(ctx, opened); err != nil {
		return nil, errors.Join(err, opened.Close())
	}
	return opened, nil
}

// createRoot makes the root Plan found absent, one operation, and opens it.
func (p Planned) createRoot(ctx context.Context, open opener, create creator) (volume, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := create(p.root); err != nil {
		return nil, fmt.Errorf("create the root: %w", err)
	}
	return open(p.root)
}

// readAgain reads every path a decision turned on as planning read it, and
// returns ErrRootMoved for the first, in byte order, holding something else.
func (p Planned) readAgain(ctx context.Context, opened volume) error {
	reserved, err := readRecords(ctx, opened)
	if err != nil {
		return err
	}
	again := map[string]observation{
		manifest.FileName:             {kind: reserved.manifest.kind, digest: reserved.manifest.digest},
		manifest.PendingName:          {kind: reserved.pending.kind, digest: reserved.pending.digest},
		manifest.PendingTemporaryName: {kind: reserved.temporary.kind, digest: reserved.temporary.digest},
	}
	var paths []string
	for _, spelled := range slices.Sorted(maps.Keys(p.observed)) {
		if _, isReserved := again[spelled]; !isReserved {
			paths = append(paths, spelled)
		}
	}
	reads := newReader(opened)
	if err = reads.explore(ctx, paths); err != nil {
		return err
	}
	for _, spelled := range paths {
		resolved := reads.view.resolve(spelled)
		seen := observation{kind: resolved.kind}
		if resolved.kind == kindFile {
			if err = reads.readFile(ctx, resolved.actual); err != nil {
				return err
			}
			seen.digest = reads.view.files[resolved.actual].digest
		}
		again[spelled] = seen
	}
	for _, spelled := range slices.Sorted(maps.Keys(p.observed)) {
		if again[spelled] != p.observed[spelled] {
			return fmt.Errorf("%s no longer holds what was read there: %w", pathquote.Quote(spelled), ErrRootMoved)
		}
	}
	return p.checkSpellings(reads.view.found)
}

// checkSpellings returns ErrRootMoved for the first entry, in byte order of its
// folded path and then of its own, that stands under a spelling of a path a
// decision turned on where planning found none, or no longer stands where
// planning found one: on a volume telling names apart, the paths readAgain
// reads are blind to another spelling made since.
func (p Planned) checkSpellings(found map[string][]foundEntry) error {
	folded := slices.Collect(maps.Keys(found))
	for key := range p.spellings {
		if _, listedNow := found[key]; !listedNow {
			folded = append(folded, key)
		}
	}
	slices.Sort(folded)
	for _, key := range folded {
		changed := entriesMissingFrom(found[key], p.spellings[key])
		changed = append(changed, entriesMissingFrom(p.spellings[key], found[key])...)
		if len(changed) > 0 {
			return fmt.Errorf("what stands at %s, a spelling of a path the plan judged, changed since: %w",
				pathquote.Quote(slices.Min(changed)), ErrRootMoved)
		}
	}
	return nil
}

// entriesMissingFrom returns the actual path of each entry of entries that
// other does not hold, through a set of other rather than a scan of it for
// each entry, since a listing can hold a million names folding alike.
func entriesMissingFrom(entries, other []foundEntry) []string {
	held := make(map[foundEntry]bool, len(other))
	for _, found := range other {
		held[found] = true
	}
	var missing []string
	for _, found := range entries {
		if !held[found] {
			missing = append(missing, found.actual)
		}
	}
	return missing
}

// carryOut runs steps 2 to 5 on the opened root: the pending manifest
// written, a file at its temporary name removed first; the prunes and
// removals; the writes; then the manifest written and the pending manifest
// removed. Each record is made durable before what it records is done, and
// what steps 3 and 4 changed before the manifest records it, so a power loss
// takes back no record while what it records stands.
func (p Planned) carryOut(ctx context.Context, opened volume) error {
	for _, directory := range p.syncBeforePending {
		if err := makeDurable(ctx, opened, directory); err != nil && !nothingStands(err) {
			return err
		}
	}
	if p.observed[manifest.PendingTemporaryName].kind == kindFile {
		if err := remove(ctx, opened, manifest.PendingTemporaryName); err != nil {
			return err
		}
	}
	if err := replace(ctx, opened, manifest.PendingName, manifest.PendingTemporaryName, p.pending); err != nil {
		return err
	}
	if err := makeDurable(ctx, opened, "."); err != nil {
		return err
	}
	changing := &changes{volume: opened, changed: make(map[string]bool)}
	if err := step3(ctx, changing, p.prunes, p.dropped); err != nil {
		return err
	}
	// Each directory a write passes through is read once in the run, not
	// once for each write under it, which keeps a deep tree's apply linear:
	// so a link put in place of one already read while the run writes is not
	// met here. os.Root still refuses one leading out of the root, and the
	// next plan meets one leading inside it as itself
	// (docs/emitters/write-integrate.md, "The gaps that stay").
	checked := make(map[string]bool)
	for _, write := range p.writes {
		if err := writeArtifact(ctx, changing, write, checked); err != nil {
			return err
		}
	}
	if err := changing.syncChanged(ctx); err != nil {
		return err
	}
	if err := replace(ctx, opened, manifest.FileName, path.Base(p.manifestTemporary), p.manifest); err != nil {
		return err
	}
	if err := makeDurable(ctx, opened, "."); err != nil {
		return err
	}
	return remove(ctx, opened, manifest.PendingName)
}

// changes is a volume recording each directory a removal, a directory made
// or a replace changed, so they are synced together once rather than after
// each operation.
type changes struct {
	volume

	changed map[string]bool
}

func (c *changes) Remove(name string) error {
	if err := c.volume.Remove(name); err != nil {
		return err
	}
	c.changed[parentOf(name)] = true
	return nil
}

func (c *changes) Mkdir(name string) error {
	if err := c.volume.Mkdir(name); err != nil {
		return err
	}
	c.changed[parentOf(name)] = true
	return nil
}

func (c *changes) Replace(ctx context.Context, name, temporary string, content []byte) error {
	if err := c.volume.Replace(ctx, name, temporary, content); err != nil {
		return err
	}
	c.changed[parentOf(name)] = true
	return nil
}

// syncChanged syncs each directory changed, in byte order, passing over one
// that no longer stands: removed since, under its spelling or another that
// folds alike, its removal changed the directory above it, which is synced.
func (c *changes) syncChanged(ctx context.Context) error {
	for _, directory := range slices.Sorted(maps.Keys(c.changed)) {
		if err := makeDurable(ctx, c.volume, directory); err != nil && !nothingStands(err) {
			return err
		}
	}
	return nil
}

// parentOf returns the directory holding name, "." for the root.
func parentOf(name string) string {
	directory, _ := split(name)
	return volumeName(directory)
}

// makeDurable makes what changed in the directory name durable, ctx asked
// first.
func makeDurable(ctx context.Context, opened volume, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := opened.Sync(name); err != nil {
		return fmt.Errorf("sync %s: %w", pathquote.Quote(name), err)
	}
	return nil
}

// step3 removes each file the plan prunes, in byte order of path, where one
// stands still, each followed by the removal of the directories above it left
// empty; then, at each path where the plan removes an empty directory or
// finds no file, the empty directory there and those above it left empty.
func step3(ctx context.Context, opened volume, prunes, dropped []string) error {
	gone := make(map[string]bool)
	for _, spelled := range prunes {
		info, err := lstat(ctx, opened, spelled)
		switch {
		case nothingStands(err):
		case err != nil:
			return fmt.Errorf("read %s: %w", pathquote.Quote(spelled), err)
		case info.Mode().IsRegular():
			if err = remove(ctx, opened, spelled); err != nil {
				return err
			}
		}
		directory, _ := split(spelled)
		if err = removeEmptyFrom(ctx, opened, directory, gone); err != nil {
			return err
		}
	}
	for _, spelled := range dropped {
		if err := removeEmptyFrom(ctx, opened, spelled, gone); err != nil {
			return err
		}
	}
	return nil
}

// removeEmptyFrom removes directory and each directory above it that holds
// nothing, deepest first, passing over one already gone and ending at the first
// that holds something or is no directory, a file standing in a directory's
// place among them. It records each path found absent or removed in gone so
// later walks reaching an ancestor already gone stop there.
func removeEmptyFrom(ctx context.Context, opened volume, directory string, gone map[string]bool) error {
	for ; directory != ""; directory, _ = split(directory) {
		if gone[directory] {
			return nil
		}
		info, err := lstat(ctx, opened, directory)
		if nothingStands(err) {
			gone[directory] = true
			continue
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", pathquote.Quote(directory), err)
		}
		if !info.IsDir() {
			return nil
		}
		empty, err := holdsNothing(ctx, opened, directory)
		if err != nil || !empty {
			return err
		}
		if err = remove(ctx, opened, directory); err != nil {
			return err
		}
		gone[directory] = true
	}
	return nil
}

// nothingStands reports whether err, from reading a name, says nothing stands
// there: no entry, or a file where a directory above it goes, which a volume
// reports as no directory rather than as none.
func nothingStands(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// holdsNothing reports whether the directory at name holds no entry, ctx asked
// first. It asks for none, so a volume reads at most one before saying the
// directory holds more, and a prune costs no listing of the directory it
// leaves.
func holdsNothing(ctx context.Context, opened volume, name string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	_, err := opened.ReadDir(ctx, name, 0)
	switch {
	case errors.Is(err, errPastBounds):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("list %s: %w", pathquote.Quote(name), err)
	}
	return true, nil
}

// writeArtifact writes one artifact (step 4): each directory standing at its
// path removed, deepest first, then each directory its path needs made,
// shallow first, then the file written through its temporary name. A
// directory holding anything but directories by then is ErrRootMoved.
func writeArtifact(ctx context.Context, opened volume, write plannedWrite, checked map[string]bool) error {
	info, err := lstat(ctx, opened, write.path)
	switch {
	case err == nil && info.IsDir():
		if err = removeDirectoryAt(ctx, opened, write.path); err != nil {
			return err
		}
	case err != nil && !nothingStands(err):
		return fmt.Errorf("read %s: %w", pathquote.Quote(write.path), err)
	}
	if err = makeDirectoriesFor(ctx, opened, write.path, checked); err != nil {
		return err
	}
	return replace(ctx, opened, write.path, path.Base(write.temporary), write.content)
}

// removeDirectoryAt removes the directory at spelled and every directory
// under it, deepest first, each by a removal refusing one holding anything,
// once a walk on its own stack, held to maxWalkDepth and maxListedEntries
// directories in all, finds nothing but directories there.
func removeDirectoryAt(ctx context.Context, opened volume, spelled string) error {
	type frame struct {
		directory string
		depth     int
	}
	var directories []frame
	stack := []frame{{directory: spelled}}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top.depth > maxWalkDepth {
			return fmt.Errorf("%s is more than %d directories deep: %w", pathquote.Quote(top.directory), maxWalkDepth, errPastBounds)
		}
		directories = append(directories, top)
		entries, err := opened.ReadDir(ctx, top.directory, maxListedEntries)
		if err != nil {
			return fmt.Errorf("list %s: %w", pathquote.Quote(top.directory), err)
		}
		for _, listed := range entries {
			if !listed.IsDir() {
				return fmt.Errorf("%s holds %s, in the way of a write: %w", pathquote.Quote(spelled), pathquote.Quote(listed.Name()), ErrRootMoved)
			}
			if len(directories)+len(stack) >= maxListedEntries {
				return fmt.Errorf("%s holds more than %d directories: %w", pathquote.Quote(spelled), maxListedEntries, errPastBounds)
			}
			stack = append(stack, frame{directory: top.directory + "/" + listed.Name(), depth: top.depth + 1})
		}
	}
	slices.SortFunc(directories, func(a, b frame) int {
		if a.depth != b.depth {
			return b.depth - a.depth
		}
		return strings.Compare(a.directory, b.directory)
	})
	for _, directory := range directories {
		if err := remove(ctx, opened, directory.directory); err != nil {
			return err
		}
	}
	return nil
}

// makeDirectoriesFor makes each directory spelled's path needs, shallow
// first, where nothing stands; a file or a link standing there is
// ErrRootMoved. It reads only the directories checked holds no record of,
// below the deepest it does, and records each it reads or makes.
func makeDirectoriesFor(ctx context.Context, opened volume, spelled string, checked map[string]bool) error {
	var from int
	for directory, _ := split(spelled); directory != ""; directory, _ = split(directory) {
		if checked[directory] {
			from = len(directory) + 1
			break
		}
	}
	for end := from; end < len(spelled); end++ {
		if spelled[end] != '/' {
			continue
		}
		directory := spelled[:end]
		info, err := lstat(ctx, opened, directory)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err = mkdir(ctx, opened, directory); err != nil {
				return err
			}
		case err != nil:
			return fmt.Errorf("read %s: %w", pathquote.Quote(directory), err)
		case !info.IsDir():
			return fmt.Errorf("%s is no directory, in the way of %s: %w", pathquote.Quote(directory), pathquote.Quote(spelled), ErrRootMoved)
		}
		checked[directory] = true
	}
	return nil
}

// lstat describes name, ctx asked first.
func lstat(ctx context.Context, opened volume, name string) (fs.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return opened.Lstat(name)
}

// remove is one operation: name removed, ctx asked first.
func remove(ctx context.Context, opened volume, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := opened.Remove(name); err != nil {
		return fmt.Errorf("remove %s: %w", pathquote.Quote(name), err)
	}
	return nil
}

// mkdir is one operation: the directory name made, ctx asked first.
func mkdir(ctx context.Context, opened volume, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := opened.Mkdir(name); err != nil {
		return fmt.Errorf("make directory %s: %w", pathquote.Quote(name), err)
	}
	return nil
}

// replace is one operation: name replaced with content through temporary, ctx
// asked first.
func replace(ctx context.Context, opened volume, name, temporary string, content []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := opened.Replace(ctx, name, temporary, content); err != nil {
		return fmt.Errorf("write %s: %w", pathquote.Quote(name), err)
	}
	return nil
}

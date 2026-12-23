// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/ir"
)

// TestInterrupted_EveryCutPointHealsOnTheDisk runs the sequences one run
// deep on the disk, which joins no names, over every scenario and root of
// TestInterrupted_EveryCutPointHeals: each run cut after any operation of
// the disk's volume, or between a write's temporary file and its rename,
// then finished and run once more. It runs with -full, as make interrupted
// does, and skips on a disk joining names that fold alike, as macOS's default
// does, which make interrupted reports as a sweep that did not run.
func TestInterrupted_EveryCutPointHealsOnTheDisk(t *testing.T) {
	if !*full {
		t.Skip("the disk is swept with -full, as make interrupted does")
	}
	t.Parallel()
	probe := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(probe, "a"), nil, 0o644))
	if _, err := os.Lstat(filepath.Join(probe, "A")); err == nil {
		t.Skip("the disk joins names folding alike, and the sweep models one that tells them apart")
	}
	encoded := encodeModelManifests(t)
	for _, swept := range modelScenarios() {
		t.Run(swept.name, func(t *testing.T) {
			t.Parallel()
			var sequences int
			for _, modelled := range rootsOf(swept.generations, encoded) {
				runs := &diskRuns{t: t, base: t.TempDir(), cache: make(map[string]sweepRun)}
				sequences += sweepRoot(t, sweep{generations: swept.generations, root: modelled}, runs, 1)
			}
			require.Positive(t, sequences)
			t.Logf("%d sequences", sequences)
		})
	}
}

// diskRuns makes each uninterrupted run on the disk once, reading the tree
// back after each of its operations, which is the tree a run cut there
// leaves.
type diskRuns struct {
	t     *testing.T
	cache map[string]sweepRun
	base  string
	made  int
}

func (r *diskRuns) run(start *memoryVolume, index int, held modelGeneration) sweepRun {
	r.t.Helper()
	key := start.key() + "\x00" + strconv.Itoa(index)
	if ran, ok := r.cache[key]; ok {
		return ran
	}
	r.made++
	directory := filepath.Join(r.base, strconv.Itoa(r.made))
	writeDiskTree(r.t, directory, start)
	generation, given := held.generationOf()
	planned, findings, err := artifacts.Plan(context.Background(), directory, generation, given)
	require.NoError(r.t, err)
	ran := sweepRun{plan: modelPlan{Description: artifacts.Describe(planned)}}
	ran.plan.refused = slices.ContainsFunc(findings, func(finding ir.Diagnostic) bool { return finding.Severity == ir.SeverityError })
	ran.status = statusRefused
	if !ran.plan.refused {
		recording := &recordingVolume{t: r.t, directory: directory}
		open := func(root string) (artifacts.Volume, error) {
			opened, err := artifacts.OpenRoot(root)
			recording.Volume = opened
			return recording, err
		}
		ran.status = statusDone
		if err := artifacts.ApplyOn(context.Background(), open, artifacts.CreateRoot, planned); err != nil {
			ran.status = statusFailed + ": " + err.Error()
			if errors.Is(err, artifacts.ErrRootMoved) {
				ran.status = statusMoved
			}
		}
		ran.points = recording.points
	}
	ran.tree = readDiskTree(r.t, directory)
	require.NoError(r.t, os.RemoveAll(directory))
	r.cache[key] = ran
	return ran
}

// recordingVolume is the disk's volume, reading the tree back after each
// operation applying does, and before each write's rename, where a kill
// leaves its temporary file.
type recordingVolume struct {
	artifacts.Volume
	t             *testing.T
	directory     string
	points        []cutPoint
	pendingLanded bool
}

func (v *recordingVolume) record() {
	v.points = append(v.points, cutPoint{tree: readDiskTree(v.t, v.directory), pendingLanded: v.pendingLanded})
}

func (v *recordingVolume) Remove(name string) error {
	err := v.Volume.Remove(name)
	if err == nil {
		v.record()
	}
	return err
}

func (v *recordingVolume) Mkdir(name string) error {
	err := v.Volume.Mkdir(name)
	if err == nil {
		v.record()
	}
	return err
}

func (v *recordingVolume) Replace(ctx context.Context, name, temporary string, content []byte) error {
	before := readDiskTree(v.t, v.directory)
	before.entries[join(parentOf(name), temporary)] = memoryEntry{content: content}
	v.points = append(v.points, cutPoint{tree: before, pendingLanded: v.pendingLanded})
	err := v.Volume.Replace(ctx, name, temporary, content)
	if err == nil {
		v.pendingLanded = v.pendingLanded || name == manifest.PendingName
		v.record()
	}
	return err
}

// writeDiskTree makes directory hold tree.
func writeDiskTree(t *testing.T, directory string, tree *memoryVolume) {
	t.Helper()
	require.NoError(t, os.MkdirAll(directory, 0o750))
	for _, actual := range slices.Sorted(maps.Keys(tree.entries)) {
		entry := tree.entries[actual]
		target := filepath.Join(directory, filepath.FromSlash(actual))
		if entry.mode.IsDir() {
			require.NoError(t, os.MkdirAll(target, 0o750))
			continue
		}
		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o750))
		require.NoError(t, os.WriteFile(target, entry.content, 0o600))
	}
}

// readDiskTree returns what directory holds as a volume joining no names.
func readDiskTree(t *testing.T, directory string) *memoryVolume {
	t.Helper()
	tree := newMemoryVolume(false)
	require.NoError(t, filepath.WalkDir(directory, func(at string, entry fs.DirEntry, err error) error {
		if err != nil || at == directory {
			return err
		}
		relative, err := filepath.Rel(directory, at)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			tree.entries[filepath.ToSlash(relative)] = memoryEntry{mode: fs.ModeDir}
			return nil
		}
		content, err := os.ReadFile(at)
		tree.entries[filepath.ToSlash(relative)] = memoryEntry{content: content}
		return err
	}))
	return tree
}

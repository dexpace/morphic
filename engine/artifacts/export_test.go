// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"context"
	"maps"
	"slices"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/ir"
)

// Volume exposes the seam planning reads a root through, so a test hands one
// that fails at any call or behaves as another kind of volume does.
type Volume = rootFS

// ErrPastBounds exposes the error a root past planning's bounds wraps.
var ErrPastBounds = errLimitExceeded

// The bounds planning holds a root to.
const (
	MaxListedEntries = maxListedEntries
	MaxWalkDepth     = maxWalkDepth
	MaxManifestBytes = maxManifestBytes
)

// SameManifest exposes the comparison deciding that a plan leaves the manifest
// as it was.
var SameManifest = sameManifest

// DirectoriesAbove exposes the directory-prefix collection that gathers every
// directory above forgotten pending paths.
var DirectoriesAbove = directoriesAbove

// SyncOpened exposes the directory sync helper that passes over volumes
// answering that they sync no directory.
var SyncOpened = syncOpened

// LookupError exposes what a failed lookup says to the external tests.
var LookupError = lookupError

// PlanOn is Plan reaching the root through open.
func PlanOn(ctx context.Context, open func(root string) (Volume, error), root string, generation emitters.Generation,
	inputs manifest.Inputs) (WritePlan, []ir.Diagnostic, error) {
	return planOn(ctx, open, root, generation, inputs)
}

// ReadDirOfRoot lists name under an os.Root opened at root, as planning does,
// at a bound of limit entries.
func ReadDirOfRoot(ctx context.Context, root, name string, limit int) ([]string, error) {
	fsys, err := openRoot(root)
	if err != nil {
		return nil, err
	}
	entries, err := fsys.ReadDir(ctx, name, limit)
	closeErr := fsys.Close()
	if err != nil {
		return nil, err
	}
	names := make([]string, len(entries))
	for index, listed := range entries {
		names[index] = listed.Name()
	}
	return names, closeErr
}

// Write is one write a plan holds.
type Write struct {
	Path, Digest, Temporary string
	Content                 []byte
}

// Observation is what a plan read at a path: "none", "file", "directory",
// "other", "file above" or "other above", and a file's digest.
type Observation struct {
	Kind, Digest string
}

// Description is everything a plan holds, for tests to read.
type Description struct {
	Observed                map[string]Observation
	Root, ManifestTemporary string
	Target                  emitters.TargetKey
	Manifest, Pending       []byte
	Writes                  []Write
	Prunes, Dropped, Edited []string
	PrunedTemporaries       []string
	SyncBeforePending       []string
	RootExists, NoOp        bool
}

// kindNames names each entry kind as Observation does.
var kindNames = map[entryKind]string{
	kindNone: "none", kindFile: "file", kindDirectory: "directory", kindOther: "other",
	kindFileAncestor: "file above", kindOtherAncestor: "other above",
}

// Describe returns what planned holds.
func Describe(planned WritePlan) Description {
	described := Description{
		Observed: make(map[string]Observation, len(planned.observed)),
		Root:     planned.root, ManifestTemporary: planned.manifestTemporary, Target: planned.target,
		Manifest: planned.manifest, Pending: planned.pending,
		Prunes: planned.prunes, Dropped: planned.droppedEntries, Edited: planned.edited, PrunedTemporaries: planned.prunedTemporaries,
		SyncBeforePending: planned.syncBeforePending, RootExists: planned.rootExists, NoOp: planned.noOp,
	}
	for _, at := range slices.Sorted(maps.Keys(planned.observed)) {
		seen := planned.observed[at]
		described.Observed[at] = Observation{Kind: kindNames[seen.kind], Digest: seen.digest}
	}
	for _, write := range planned.writes {
		described.Writes = append(described.Writes, Write{
			Path: write.path, Digest: write.digest, Temporary: write.temporary, Content: write.content,
		})
	}
	return described
}

// ApplyOn is Apply reaching the root through open, creating it through
// create.
func ApplyOn(ctx context.Context, open func(root string) (Volume, error), create func(root string) error,
	planned WritePlan) error {
	return applyOn(ctx, open, create, planned)
}

// OpenRoot is the opener over the disk.
func OpenRoot(root string) (Volume, error) { return openRoot(root) }

// CreateRoot is the creator over the disk.
func CreateRoot(root string) error { return createRoot(root) }

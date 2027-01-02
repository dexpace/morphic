// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathfmt"
	"github.com/dexpace/morphic/pathfold"
)

// Changeset is every write and prune of one generation under one output root,
// decided and not yet applied (docs/emitters/write-integrate.md). It holds the
// root path, the planned operations, and the observations they depend on, with
// no open root or file handles, so it needs no closing and two plans compare
// as data. Only Reconcile builds one. A Changeset is safe for concurrent reads
// while no caller modifies the artifact byte slices shared with its generation.
type Changeset struct {
	// observed holds what existed at each path reconciliation depended on, the
	// manifests and each temporary path among them, which applying verifies
	// again.
	observed map[string]observation
	// entriesByFoldKey holds, by folded path, the entries existing under every
	// colliding path reconciliation depended on, which applying lists again.
	entriesByFoldKey map[string][]storedEntry
	root             string
	target           emitters.TargetKey
	// manifest and pending are the encoded manifest the root holds once the
	// plan is applied, and the write journal written before its first write.
	manifest, pending []byte
	writes            []plannedWrite
	// prunes are the requested paths where applyPrunes removes a file,
	// droppedDirectories the directories it then removes where they are empty,
	// with each ancestor that leaves empty, and edited the tracked paths kept as
	// user-owned, each in byte order.
	prunes, droppedDirectories, edited []string
	// syncBeforePending are the directories planning read, where an earlier
	// write journal is there, synced before the new one lands: what planning
	// read there, an interrupted run changed, and the manifest or the journal
	// records it as it was read.
	syncBeforePending []string
	rootExists        bool
	// noOp marks a plan that leaves its root unchanged, including a refused
	// one; refused marks one that drew an error diagnostic, or whose generation
	// reported one and holds no artifact.
	noOp, refused bool
}

// plannedWrite is one artifact to write: its bytes, shared with the
// generation, and their digest.
type plannedWrite struct {
	path, digest string
	content      []byte
}

// Reconcile reads the output root and reconciles every write and prune of
// generation there without writing (docs/emitters/write-integrate.md). Its
// diagnostics are ordered by path then code and join the run's before its
// verdict. A changeset drawing an error writes and prunes nothing, and so does
// one of a generation an error stopped before it held an artifact. A
// non-absolute or uncleaned root, an invalid generation, empty inputs, or a
// nil or done ctx are caller mistakes; a file at root, a failed read, or
// exceeding limits are Go errors naming the target and root.
func Reconcile(ctx context.Context, root string, generation emitters.TargetOutput, inputs manifest.Inputs) (Changeset, []ir.Diagnostic, error) {
	return reconcileOn(ctx, openRoot, root, generation, inputs)
}

// reconcileOn is Reconcile reaching the root through open.
func reconcileOn(ctx context.Context, open opener, root string, generation emitters.TargetOutput, inputs manifest.Inputs) (Changeset, []ir.Diagnostic, error) {
	if err := checkReconcileArguments(ctx, root, generation, inputs); err != nil {
		// The key may be the fault, so it is cut as no registered one is.
		return Changeset{}, nil, fmt.Errorf("plan %.64q under %s: %w", generation.Target, pathfmt.Quote(root), err)
	}
	if stoppedShort(generation) {
		return Changeset{root: root, target: generation.Target, noOp: true, refused: true}, nil, nil
	}
	planned, findings, err := reconcileUnder(ctx, open, root, generation, inputs)
	if err != nil {
		return Changeset{}, nil, fmt.Errorf("plan %q under %s: %w", generation.Target, pathfmt.Quote(root), err)
	}
	return planned, findings, nil
}

// stoppedShort reports whether an error ended generation before it held an
// artifact (docs/emitters/emit/rules.md, "Nothing written, something said"): it
// says nothing of what the SDK holds, where a generation of no artifact that
// reports none says the SDK is empty.
func stoppedShort(generation emitters.TargetOutput) bool {
	return len(generation.Artifacts) == 0 && ir.HasError(generation.Diagnostics)
}

// reconcileUnder is reconcileOn once its arguments are checked, its errors naming
// neither the target nor the root.
func reconcileUnder(ctx context.Context, open opener, root string, generation emitters.TargetOutput, inputs manifest.Inputs) (planned Changeset, findings []ir.Diagnostic, err error) {
	planned = Changeset{root: root, target: generation.Target}
	fsys, err := open(root)
	if errors.Is(err, fs.ErrNotExist) {
		return planned.reconcile(ctx, nil, generation, inputs, reservedFiles{})
	}
	if err != nil {
		return Changeset{}, nil, err
	}
	defer func() { err = errors.Join(err, fsys.Close()) }()
	planned.rootExists = true
	reserved, err := readReservedFiles(ctx, fsys)
	if err != nil {
		return Changeset{}, nil, err
	}
	return planned.reconcile(ctx, fsys, generation, inputs, reserved)
}

// checkReconcileArguments refuses what a caller of Reconcile must not hand it.
func checkReconcileArguments(ctx context.Context, root string, generation emitters.TargetOutput, inputs manifest.Inputs) error {
	if ctx == nil {
		return errors.New("nil context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !filepath.IsAbs(root) {
		return errors.New("the output root is not absolute")
	}
	if filepath.Clean(root) != root {
		return errors.New("the output root is not clean")
	}
	if err := manifest.ValidateInputs(inputs); err != nil {
		return err
	}
	// A TargetOutput's fields are exported, so one built by hand meets the
	// contract's rules here rather than in a write they forbid.
	return emitters.ValidateTargetOutput(generation)
}

// reconcile decides the plan over reserved files at the root, reading the tree
// through fsys, nil for a root that does not exist yet.
func (c Changeset) reconcile(ctx context.Context, fsys rootFS, generation emitters.TargetOutput, inputs manifest.Inputs, reserved reservedFiles) (Changeset, []ir.Diagnostic, error) {
	c.observed = reserved.observations()
	prior, pending, refusals := decodeReservedFiles(c.root, generation.Target, reserved)
	if err := ctx.Err(); err != nil {
		return Changeset{}, nil, err
	}
	if len(refusals) > 0 {
		c.noOp, c.refused = true, true
		return c, refusals, nil
	}
	generated, err := generatedArtifacts(ctx, generation)
	if err != nil {
		return Changeset{}, nil, err
	}
	recorded, keptDigests := recordedOf(prior, pending)
	paths := pathsToRead(generated, recorded, pending)
	if err = paths.checkDepth(); err != nil {
		return Changeset{}, nil, err
	}
	reads := newReader(fsys)
	if fsys != nil {
		if err = readTree(ctx, reads, paths); err != nil {
			return Changeset{}, nil, err
		}
	}
	reconciled := reconcileTree(reads, generated, recorded, keptDigests, paths.leftovers)
	next := manifest.Manifest{
		SchemaVersion: manifest.SchemaVersion, Target: string(generation.Target), OptionsVersion: generation.Configuration.Version,
		Inputs: inputs, Files: filesOf(reconciled.nextManifestFiles),
	}
	c.noOp = reconciled.changesNothing() && pending == nil && reserved.temporary.kind == kindNone && prior != nil && sameManifest(*prior, next)
	record := pendingRecord(reconciled, prior, pending, generation.Target)
	if !c.noOp {
		reconciled.refuseTemporaryNamesInUse(temporaryPaths(maps.Keys(record.FileDigests)))
	}
	reconciled.reconcilePrunedTree()
	// Reconciliation reads the snapshot alone, sorting what readTree read and
	// passing over it a fixed number of times, so one ctx check after it stops
	// a plan cancelled during reconciliation.
	if err = ctx.Err(); err != nil {
		return Changeset{}, nil, err
	}
	maps.Copy(c.observed, reconciled.observed)
	c.entriesByFoldKey = reads.snapshot.entriesByFoldKey
	findings := planFindings(c.root, generation.Target, prior == nil, reconciled)
	if reconciled.isRefused() {
		c.noOp, c.refused = true, true
		return c, findings, nil
	}
	if c, err = c.decide(reconciled, generation, next, record, pending); err != nil {
		return Changeset{}, nil, err
	}
	return c, findings, nil
}

// treePaths is each path planning reads of the tree, each list in byte order:
// the generated ones, the ones the manifest or the journal records, the
// temporary path in each directory holding one of either, by which that of a
// colliding directory is read too, and those of the temporary paths beside a
// path the write journal records, where an interrupted write left its file.
type treePaths struct {
	generated, tracked, temporaries, leftovers []string
}

// pathsToRead returns the paths planning reads of the tree.
func pathsToRead(generated map[string]generatedArtifact, recorded digestSets, pending *manifest.WriteJournal) treePaths {
	paths := treePaths{generated: slices.Sorted(maps.Keys(generated)), tracked: slices.Sorted(maps.Keys(recorded))}
	paths.temporaries = temporaryPaths(slices.Values(slices.Concat(paths.generated, paths.tracked)))
	if pending != nil {
		paths.leftovers = temporaryPaths(maps.Keys(pending.FileDigests))
	}
	return paths
}

// checkDepth refuses a generated or tracked path of more segments than a walk
// reads (maxWalkDepth), in byte order: past it the root cannot be reconciled
// within planning's bounds, and reading it would cost the square of its depth.
func (t treePaths) checkDepth() error {
	paths := slices.Concat(t.generated, t.tracked)
	slices.Sort(paths)
	for _, requestedPath := range paths {
		if depth := strings.Count(requestedPath, "/") + 1; depth > maxWalkDepth {
			return fmt.Errorf("%s is %d segments deep, past the %d a walk reads: %w", pathfmt.Quote(requestedPath), depth, maxWalkDepth, errLimitExceeded)
		}
	}
	return nil
}

// generatedArtifacts returns each artifact of generation by its path, checking
// ctx before each artifact is digested.
func generatedArtifacts(ctx context.Context, generation emitters.TargetOutput) (map[string]generatedArtifact, error) {
	generated := make(map[string]generatedArtifact, len(generation.Artifacts))
	for _, artifact := range generation.Artifacts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		generated[artifact.Path] = generatedArtifact{digest: manifest.Digest(artifact.Content), header: artifact.Header}
	}
	return generated, nil
}

// recordedOf returns the digests the manifest and the write journal record
// for each path, which is the tracked paths' own set, and the digest each keeps
// in the next manifest where its file is kept as edited: the manifest's, else
// the least the write journal records.
func recordedOf(prior *manifest.Manifest, pending *manifest.WriteJournal) (recorded digestSets, keptDigests map[string]string) {
	recorded, keptDigests = make(digestSets), make(map[string]string)
	if pending != nil {
		for trackedPath, digests := range pending.FileDigests {
			for _, digest := range digests {
				recorded.add(trackedPath, digest)
			}
			keptDigests[trackedPath] = slices.Min(digests)
		}
	}
	if prior != nil {
		for _, file := range prior.Files {
			recorded.add(file.Path, file.Digest)
			keptDigests[file.Path] = file.Digest
		}
	}
	return recorded, keptDigests
}

// readTree reads every directory and file reconciliation depends on. What is at
// a temporary path is read whole only where it can be a leftover: any other
// file there is its owner's, whatever its bytes.
func readTree(ctx context.Context, reads *reader, paths treePaths) error {
	if err := reads.explore(ctx, slices.Concat(paths.generated, paths.tracked, paths.temporaries)); err != nil {
		return err
	}
	return reads.readFiles(ctx, paths.generated, slices.Concat(paths.tracked, paths.leftovers))
}

// reconcileTree reconciles each path by what reads holds of the tree, but for
// what applying the prunes leaves in a write's way, which
// reconciler.reconcilePrunedTree refuses.
func reconcileTree(reads *reader, generated map[string]generatedArtifact, recorded digestSets, keptDigests map[string]string, leftovers []string) *reconciler {
	reconciled := &reconciler{
		snapshot: reads.snapshot, fold: reads.fold, generated: generated, recorded: recorded, keptDigests: keptDigests,
		nextManifestFiles: make(map[string]string), writes: make(map[string]string),
		upToDate: make(map[string]bool), refused: make(map[string]string), untrackedDigests: make(map[string]string),
		prunedStoredPaths: make(map[string]bool), observed: make(map[string]observation),
	}
	reconciled.pruneLeftoverTemporaryFiles(leftovers)
	reconciled.reconcileFoldGroups()
	reconciled.removeEmptyCollidingDirectories()
	return reconciled
}

// decide returns c with reconciled's writes and prunes recorded, beside next,
// the manifest the root holds once applied, and record, the write journal
// written before them; pending is the one the root holds, nil for none.
func (c Changeset) decide(reconciled *reconciler, generation emitters.TargetOutput, next manifest.Manifest, record manifest.WriteJournal, pending *manifest.WriteJournal) (Changeset, error) {
	encoded, manifestErr := manifest.Encode(next)
	encodedPending, pendingErr := manifest.EncodeJournal(record)
	if err := errors.Join(checkEncoded(manifest.FileName, encoded, manifestErr), checkEncoded(manifest.PendingName, encodedPending, pendingErr)); err != nil {
		return Changeset{}, err
	}
	content := make(map[string][]byte, len(generation.Artifacts))
	for _, artifact := range generation.Artifacts {
		content[artifact.Path] = artifact.Content
	}
	for _, requestedPath := range slices.Sorted(maps.Keys(reconciled.writes)) {
		c.writes = append(c.writes, plannedWrite{
			path: requestedPath, digest: reconciled.writes[requestedPath], content: content[requestedPath],
		})
	}
	c.prunes, c.droppedDirectories = sortedCopy(reconciled.prunes), droppedDirectories(reconciled.snapshot, reconciled.droppedEntries)
	c.edited = sortedCopy(reconciled.edited)
	c.manifest, c.pending = encoded, encodedPending
	if pending != nil {
		c.syncBeforePending = directoriesRead(reconciled.snapshot)
	}
	return c, nil
}

// droppedDirectories returns, by storedPath in byte order and each once, the
// directory at each of droppedEntries, or the deepest one above it where none is,
// but for the root. Going up from there finds each directory a dropped path leaves
// empty: the path itself, where nothing is, names every directory it would pass
// through, and asking the volume for each costs the square of its depth.
func droppedDirectories(onDisk *snapshot, droppedEntries []string) []string {
	var directories []string
	for _, requestedPath := range droppedEntries {
		at := onDisk.resolve(requestedPath)
		directory := at.directory
		if directory == nil {
			directory = at.parent
		}
		if directory != onDisk.root {
			directories = append(directories, directory.storedPath)
		}
	}
	return sortedCopy(directories)
}

// sortedCopy returns paths in byte order, repeated ones once.
func sortedCopy(paths []string) []string {
	sorted := slices.Clone(paths)
	slices.Sort(sorted)
	return slices.Compact(sorted)
}

// filesOf returns a manifest's entries from each path's digest.
func filesOf(digests map[string]string) []manifest.File {
	files := make([]manifest.File, 0, len(digests))
	for _, trackedPath := range slices.Sorted(maps.Keys(digests)) {
		files = append(files, manifest.File{Path: trackedPath, Digest: digests[trackedPath]})
	}
	return files
}

// sameManifest reports whether two manifests state the same thing.
func sameManifest(one, other manifest.Manifest) bool {
	return one.SchemaVersion == other.SchemaVersion && one.Target == other.Target && one.OptionsVersion == other.OptionsVersion &&
		one.Inputs == other.Inputs && slices.Equal(one.Files, other.Files)
}

// pendingRecord returns the write journal a plan writes before its first
// write. At a path the plan writes or finds up to date it holds the manifest's
// digest, the one read there and the new one, forgetting what else an earlier
// write journal records there, since what planning read is made durable
// before the record lands. Every other digest an earlier one records is kept:
// runs interrupted while their paths change grow the record (#2623), and the
// temporary file one left beside a path it records is known for one until a run
// finishes.
func pendingRecord(reconciled *reconciler, prior *manifest.Manifest, pending *manifest.WriteJournal, target emitters.TargetKey) manifest.WriteJournal {
	digests := make(digestSets)
	if prior != nil {
		for _, file := range prior.Files {
			digests.add(file.Path, file.Digest)
		}
	}
	for trackedPath, digest := range reconciled.untrackedDigests {
		digests.add(trackedPath, digest)
	}
	for trackedPath := range reconciled.generated {
		if reconciled.willHoldArtifact(trackedPath) {
			if seen := reconciled.observed[trackedPath]; seen.kind == kindFile {
				digests.add(trackedPath, seen.digest)
			}
			digests.add(trackedPath, reconciled.generated[trackedPath].digest)
		}
	}
	pendingManifest := manifest.WriteJournal{SchemaVersion: manifest.SchemaVersion, Target: string(target), FileDigests: make(map[string][]string)}
	if pending != nil {
		digests.carry(pending, reconciled.willHoldArtifact)
	}
	for trackedPath, known := range digests {
		pendingManifest.FileDigests[trackedPath] = slices.Sorted(maps.Keys(known))
	}
	return pendingManifest
}

// digestSets holds, by path, the digests recorded there.
type digestSets map[string]map[string]bool

// add records digest at trackedPath.
func (d digestSets) add(trackedPath, digest string) {
	if d[trackedPath] == nil {
		d[trackedPath] = make(map[string]bool)
	}
	d[trackedPath][digest] = true
}

// carry adds each digest pending records at a path that will not hold the
// generation's artifact once the plan is applied.
func (d digestSets) carry(pending *manifest.WriteJournal, willHoldArtifact func(string) bool) {
	for trackedPath, recorded := range pending.FileDigests {
		if willHoldArtifact(trackedPath) {
			continue
		}
		for _, digest := range recorded {
			d.add(trackedPath, digest)
		}
	}
}

// directoriesRead returns each directory planning read, by the name a rootFS
// reads it, the root among them, in byte order. A directory gone by then is left
// out, its removal a change in the one that held it, and so is anything else in a
// directory's place, a symlink or a FIFO among them, which syncing would open.
func directoriesRead(onDisk *snapshot) []string {
	var directories []string
	unvisited := []*listing{onDisk.root}
	for len(unvisited) > 0 {
		next := unvisited[len(unvisited)-1]
		unvisited = append(unvisited[:len(unvisited)-1], slices.Collect(maps.Values(next.subdirectories))...)
		directories = append(directories, fsName(next.storedPath))
	}
	slices.Sort(directories)
	return directories
}

// checkEncoded returns err, what encoding the manifest name as encoded returned,
// or, where that is nil, a refusal of one that planning, which reads at most
// maxManifestBytes of it, could not read next time, before the verdict and so
// before any write.
func checkEncoded(name string, encoded []byte, err error) error {
	if err == nil && len(encoded) > maxManifestBytes {
		return fmt.Errorf("%s would hold %d bytes, past the %d MiB planning reads: %w", name, len(encoded), maxManifestBytes>>20, errLimitExceeded)
	}
	return err
}

// planFindings returns what reconciliation reports: the first generation, each
// edited file kept as user-owned, each refused write, and each temporary name
// its owner holds.
func planFindings(root string, target emitters.TargetKey, first bool, reconciled *reconciler) []ir.Diagnostic {
	var found []placedDiagnostic
	if first {
		found = append(found, newDiagnostic("", ir.SeverityInfo, CodeManifestAbsent, fmt.Sprintf(
			"the output root %s holds no manifest, so target %q generates there for the first time", pathfmt.Quote(root), target)))
	}
	for _, editedPath := range reconciled.edited {
		found = append(found, newDiagnostic(editedPath, ir.SeverityWarning, CodeFileEdited, fmt.Sprintf(
			"%s under the output root %s was edited by its owner, so it is kept as it is, neither written nor pruned", pathfmt.Quote(editedPath), pathfmt.Quote(root))))
	}
	for _, refusedPath := range slices.Sorted(maps.Keys(reconciled.refused)) {
		found = append(found, newDiagnostic(refusedPath, ir.SeverityError, CodeArtifactWouldOverwrite, wouldOverwrite(root, refusedPath, reconciled.refused[refusedPath])))
	}
	for _, storedPath := range sortedCopy(reconciled.temporaryNamesInUse) {
		found = append(found, newDiagnostic(storedPath, ir.SeverityError, CodeArtifactWouldOverwrite, fmt.Sprintf(
			"a run needs the name %s under the output root %s for a temporary file, and its owner holds it, "+
				"so nothing is written to the root; move or remove it to let the target write there", pathfmt.Quote(storedPath), pathfmt.Quote(root))))
	}
	return sortDiagnostics(found)
}

// wouldOverwrite returns the message of a write refused for what exists at
// blockingPath: the generated path alone where that is where it exists, and
// the colliding path too where it exists there, as a case-sensitive volume
// shows nothing at the generated path. A blocking path that differs from it in
// normalization alone prints as it does, so the message says it is another.
func wouldOverwrite(root, generatedPath, blockingPath string) string {
	if blockingPath == generatedPath {
		return fmt.Sprintf("writing %s under the output root %s would overwrite or pass through what its owner holds there, "+
			"so nothing is written to the root; move or remove it to let the target write there", pathfmt.Quote(generatedPath), pathfmt.Quote(root))
	}
	through := pathfmt.Quote(blockingPath)
	if !strings.HasPrefix(generatedPath+"/", blockingPath+"/") && strings.HasPrefix(pathfold.Decompose(generatedPath)+"/", pathfold.Decompose(blockingPath)+"/") {
		through += ", the same name in another Unicode normalization"
	}
	return fmt.Sprintf("writing %s under the output root %s would overwrite or pass through %s, which its owner holds there, "+
		"so nothing is written to the root; move or remove it to let the target write there", pathfmt.Quote(generatedPath), pathfmt.Quote(root), through)
}

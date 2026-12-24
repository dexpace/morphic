// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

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
	"github.com/dexpace/morphic/pathfold"
	"github.com/dexpace/morphic/pathquote"
)

// WritePlan is every write and prune of one generation under one output root,
// decided and not yet applied (docs/emitters/write-integrate.md). It holds the
// root path, the planned operations, and the observations they depend on, with
// no open root or file handles, so it needs no closing and two plans compare
// as data. Only Plan builds one. A WritePlan is safe for concurrent reads while
// no caller modifies the artifact byte slices shared with its generation.
type WritePlan struct {
	// observed holds what existed at each path reconciliation depended on, the
	// manifests, and each temporary path picked among them, which applying
	// verifies again.
	observed map[string]observation
	// entriesByFoldKey holds, by folded path, the entries existing under every
	// colliding path reconciliation depended on, which applying lists again.
	entriesByFoldKey map[string][]storedEntry
	root             string
	target           emitters.TargetKey
	// manifest and pending are the encoded manifest the root holds once the
	// plan is applied, and the pending manifest written before its first write.
	manifest, pending []byte
	writes            []plannedWrite
	// prunes and droppedEntries are the requested paths where applyPrunes
	// removes a file, and those where it removes an empty directory or finds
	// no file, in byte order; edited are the tracked paths kept as user-owned.
	prunes, droppedEntries, edited []string
	// prunedTemporaries are the prunes at a path recorded only as a temporary
	// path in an earlier pending manifest, not an SDK artifact.
	prunedTemporaries []string
	// manifestTemporary is the temporary path the manifest is written through.
	manifestTemporary string
	// syncBeforePending are the directories, existing or not, above each path
	// whose earlier digests the pending manifest forgets, synced before it
	// lands, so what planning read there is durable on power loss.
	syncBeforePending []string
	rootExists        bool
	// noOp marks a plan that leaves its root unchanged, including a refused
	// one; refused marks one that drew an error diagnostic.
	noOp, refused bool
}

// plannedWrite is one artifact to write: its bytes, shared with the
// generation, their digest, and the temporary path it is written through.
type plannedWrite struct {
	path, digest, temporary string
	content                 []byte
}

// Plan reads the output root and plans every write and prune of generation
// there without writing (docs/emitters/write-integrate.md). Its diagnostics
// are ordered by path then code and join the run's before its verdict. A plan
// drawing an error writes and prunes nothing. A non-absolute or uncleaned
// root, an invalid generation, empty inputs, or a nil or done ctx are caller
// mistakes; a file at root, a failed read, or exceeding planning limits are Go
// errors naming the target and root.
func Plan(ctx context.Context, root string, generation emitters.Generation, inputs manifest.Inputs) (WritePlan, []ir.Diagnostic, error) {
	return planOn(ctx, openRoot, root, generation, inputs)
}

// planOn is Plan reaching the root through open.
func planOn(ctx context.Context, open opener, root string, generation emitters.Generation, inputs manifest.Inputs) (WritePlan, []ir.Diagnostic, error) {
	if err := checkPlanArguments(ctx, root, generation, inputs); err != nil {
		// The key may be the fault, so it is cut as no registered one is.
		return WritePlan{}, nil, fmt.Errorf("plan %.64q under %s: %w", generation.Target, pathquote.Quote(root), err)
	}
	planned, findings, err := planUnder(ctx, open, root, generation, inputs)
	if err != nil {
		return WritePlan{}, nil, fmt.Errorf("plan %q under %s: %w", generation.Target, pathquote.Quote(root), err)
	}
	return planned, findings, nil
}

// planUnder is planOn once its arguments are checked, its errors naming
// neither the target nor the root.
func planUnder(ctx context.Context, open opener, root string, generation emitters.Generation, inputs manifest.Inputs) (planned WritePlan, findings []ir.Diagnostic, err error) {
	planned = WritePlan{root: root, target: generation.Target}
	fsys, err := open(root)
	if errors.Is(err, fs.ErrNotExist) {
		return planned.reconcile(ctx, nil, generation, inputs, reservedFiles{})
	}
	if err != nil {
		return WritePlan{}, nil, err
	}
	defer func() { err = errors.Join(err, fsys.Close()) }()
	planned.rootExists = true
	reserved, err := readReservedFiles(ctx, fsys)
	if err != nil {
		return WritePlan{}, nil, err
	}
	return planned.reconcile(ctx, fsys, generation, inputs, reserved)
}

// checkPlanArguments refuses what a caller of Plan must not hand it.
func checkPlanArguments(ctx context.Context, root string, generation emitters.Generation, inputs manifest.Inputs) error {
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
	if err := manifest.CheckInputs(inputs); err != nil {
		return err
	}
	// A Generation's fields are exported, so one built by hand meets the
	// contract's rules here rather than in a write they forbid.
	return emitters.CheckGeneration(generation)
}

// reconcile decides the plan over reserved files at the root, reading the tree
// through fsys, nil for a root that does not exist yet.
func (p WritePlan) reconcile(ctx context.Context, fsys rootFS, generation emitters.Generation, inputs manifest.Inputs, reserved reservedFiles) (WritePlan, []ir.Diagnostic, error) {
	p.observed = map[string]observation{
		manifest.FileName:             {kind: reserved.manifest.kind, digest: reserved.manifest.digest},
		manifest.PendingName:          {kind: reserved.pending.kind, digest: reserved.pending.digest},
		manifest.PendingTemporaryName: {kind: reserved.temporary.kind, digest: reserved.temporary.digest},
	}
	prior, pending, refusals := decodeReservedFiles(p.root, generation.Target, reserved)
	if err := ctx.Err(); err != nil {
		return WritePlan{}, nil, err
	}
	if len(refusals) > 0 {
		p.noOp, p.refused = true, true
		return p, refusals, nil
	}
	generated, err := generatedArtifacts(ctx, generation)
	if err != nil {
		return WritePlan{}, nil, err
	}
	recorded, tracked, recordedDigest := recordedOf(prior, pending)
	if err = checkDepth(generated, tracked); err != nil {
		return WritePlan{}, nil, err
	}
	reads := newReader(fsys)
	if fsys != nil {
		if err = readTree(ctx, reads, generated, tracked); err != nil {
			return WritePlan{}, nil, err
		}
	}
	reconciled := reconcileTree(reads, generated, recorded, tracked, recordedDigest)
	// Reconciliation reads the snapshot alone, sorting what readTree read and
	// passing over it a fixed number of times, so one ctx check after it stops
	// a plan cancelled during reconciliation.
	if err = ctx.Err(); err != nil {
		return WritePlan{}, nil, err
	}
	maps.Copy(p.observed, reconciled.observed)
	p.entriesByFoldKey = reads.snapshot.entriesByFoldKey
	findings := planFindings(p.root, generation.Target, prior == nil, reconciled.edited, reconciled.refused)
	if len(reconciled.refused) > 0 {
		p.noOp, p.refused = true, true
		return p, findings, nil
	}
	p, err = p.decide(ctx, reconciled, generation, inputs, prior, pending, reserved.temporary.kind == kindFile)
	if err != nil {
		return WritePlan{}, nil, err
	}
	return p, findings, nil
}

// checkDepth refuses a generated or tracked path of more segments than a walk
// reads (maxWalkDepth), in byte order: past it the root cannot be reconciled
// within planning's bounds, and reading it would cost the square of its depth.
func checkDepth(generated map[string]generatedArtifact, tracked map[string]bool) error {
	paths := slices.Concat(slices.Collect(maps.Keys(generated)), slices.Collect(maps.Keys(tracked)))
	slices.Sort(paths)
	for _, requestedPath := range paths {
		if depth := strings.Count(requestedPath, "/") + 1; depth > maxWalkDepth {
			return fmt.Errorf("%s is %d segments deep, past the %d a walk reads: %w", pathquote.Quote(requestedPath), depth, maxWalkDepth, errLimitExceeded)
		}
	}
	return nil
}

// generatedArtifacts returns each artifact of generation by its path, checking
// ctx before each artifact is digested.
func generatedArtifacts(ctx context.Context, generation emitters.Generation) (map[string]generatedArtifact, error) {
	generated := make(map[string]generatedArtifact, len(generation.Artifacts))
	for _, artifact := range generation.Artifacts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		generated[artifact.Path] = generatedArtifact{digest: manifest.Digest(artifact.Content), header: artifact.Header}
	}
	return generated, nil
}

// recordedOf returns the digests recorded in the manifest and pending manifest
// for each tracked path, treating a temporary path recorded in the pending
// manifest as matching any digest, and the digest an edited path keeps in the
// manifest.
func recordedOf(prior *manifest.Manifest, pending *manifest.Pending) (recorded map[string]recordedDigests, tracked map[string]bool, recordedDigest map[string]string) {
	recorded, tracked, recordedDigest = make(map[string]recordedDigests), make(map[string]bool), make(map[string]string)
	add := func(trackedPath, digest string) {
		digests := recorded[trackedPath]
		if digests.digests == nil {
			digests.digests = make(map[string]bool)
		}
		digests.digests[digest] = true
		recorded[trackedPath] = digests
		tracked[trackedPath] = true
	}
	if pending != nil {
		for trackedPath, digests := range pending.Known {
			for _, digest := range digests {
				add(trackedPath, digest)
			}
			recordedDigest[trackedPath] = slices.Min(digests)
		}
		for _, temporary := range pending.TemporaryFiles {
			digests := recorded[temporary]
			digests.anyDigest = true
			recorded[temporary] = digests
			tracked[temporary] = true
		}
	}
	if prior != nil {
		for _, file := range prior.Files {
			add(file.Path, file.Digest)
			recordedDigest[file.Path] = file.Digest
		}
	}
	return recorded, tracked, recordedDigest
}

// readTree reads every directory and file reconciliation depends on.
func readTree(ctx context.Context, reads *reader, generated map[string]generatedArtifact, tracked map[string]bool) error {
	generatedPaths := slices.Sorted(maps.Keys(generated))
	trackedPaths := slices.Sorted(maps.Keys(tracked))
	if err := reads.explore(ctx, slices.Concat(generatedPaths, trackedPaths)); err != nil {
		return err
	}
	return reads.readFiles(ctx, generatedPaths, trackedPaths)
}

// reconcileTree reconciles what reads holds of the tree.
func reconcileTree(reads *reader, generated map[string]generatedArtifact, recorded map[string]recordedDigests, tracked map[string]bool, recordedDigest map[string]string) *reconciler {
	reconciled := &reconciler{
		snapshot: reads.snapshot, fold: reads.fold, generated: generated, recorded: recorded, tracked: tracked, recordedDigest: recordedDigest,
		nextManifestFiles: make(map[string]string), writes: make(map[string]string),
		upToDate: make(map[string]bool), refused: make(map[string]string), untrackedDigests: make(map[string]string),
		prunedStoredPaths: make(map[string]bool), observed: make(map[string]observation),
	}
	reconciled.reconcileFoldGroups()
	reconciled.removeEmptyCollidingDirectories()
	if len(reconciled.refused) == 0 {
		reconciled.reconcilePrunedTree()
	}
	return reconciled
}

// decide returns p with reconciled's writes and prunes recorded, beside the
// manifest the root holds once applied, the pending manifest written before
// them, and each temporary path.
func (p WritePlan) decide(ctx context.Context, reconciled *reconciler, generation emitters.Generation, inputs manifest.Inputs, prior *manifest.Manifest, pending *manifest.Pending, pendingTemporaryExists bool) (WritePlan, error) {
	writes := slices.Sorted(maps.Keys(reconciled.writes))
	temporaries, err := temporaryNames(ctx, reconciled.snapshot, reconciled.fold, reconciled.generated, reconciled.recorded, reconciled.tracked, writes)
	if err != nil {
		return WritePlan{}, err
	}
	next := manifest.Manifest{
		Schema: manifest.Schema, Target: string(generation.Target), Options: generation.Configuration.Version,
		Inputs: inputs, Files: filesOf(reconciled.nextManifestFiles),
	}
	// A name is picked because nothing exists there, and the pending manifest
	// then records it as the generation's own, whatever its bytes.
	for _, temporary := range temporaries {
		p.observed[temporary] = observation{kind: reconciled.snapshot.resolve(temporary).kind}
	}
	pendingManifest, forgotten := pendingRecord(reconciled, prior, pending, generation.Target, temporaries)
	encoded, manifestErr := manifest.Encode(next)
	encodedPending, pendingErr := manifest.EncodePending(pendingManifest)
	if err = errors.Join(manifestErr, pendingErr, checkManifestSizes(encoded, encodedPending)); err != nil {
		return WritePlan{}, err
	}
	content := make(map[string][]byte, len(generation.Artifacts))
	for _, artifact := range generation.Artifacts {
		content[artifact.Path] = artifact.Content
	}
	for _, requestedPath := range writes {
		p.writes = append(p.writes, plannedWrite{
			path: requestedPath, digest: reconciled.writes[requestedPath], temporary: temporaries[requestedPath], content: content[requestedPath],
		})
	}
	p.prunes, p.droppedEntries = sortedCopy(reconciled.prunes), sortedCopy(reconciled.droppedEntries)
	p.edited = sortedCopy(reconciled.edited)
	p.prunedTemporaries = slices.DeleteFunc(slices.Clone(p.prunes), func(requestedPath string) bool {
		return !recordedTemporaryOnly(reconciled.generated, reconciled.recorded, requestedPath)
	})
	p.manifest, p.pending, p.manifestTemporary = encoded, encodedPending, temporaries[manifest.FileName]
	p.syncBeforePending = directoriesAbove(forgotten)
	p.noOp = len(writes) == 0 && len(p.prunes) == 0 && len(p.droppedEntries) == 0 && pending == nil &&
		!pendingTemporaryExists && prior != nil && sameManifest(*prior, next)
	return p, nil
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
	return one.Schema == other.Schema && one.Target == other.Target && one.Options == other.Options &&
		one.Inputs == other.Inputs && slices.Equal(one.Files, other.Files)
}

// pendingRecord returns the pending manifest a plan writes before its first
// write. At a path the plan writes or finds up to date it holds the manifest's
// digest, the one read there and the new one; it returns each such path where
// an earlier pending manifest records more, so what planning read there is made
// durable before the record forgets it. Every other digest and every temporary
// path an earlier one records is kept, beside each path this plan picks, so
// runs interrupted while their paths change grow the record (#2623).
func pendingRecord(reconciled *reconciler, prior *manifest.Manifest, pending *manifest.Pending, target emitters.TargetKey,
	temporaries map[string]string) (manifest.Pending, []string) {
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
		if reconciled.rewrites(trackedPath) {
			if seen := reconciled.observed[trackedPath]; seen.kind == kindFile {
				digests.add(trackedPath, seen.digest)
			}
			digests.add(trackedPath, reconciled.generated[trackedPath].digest)
		}
	}
	pendingManifest := manifest.Pending{Schema: manifest.Schema, Target: string(target), Known: make(map[string][]string)}
	var forgotten []string
	if pending != nil {
		forgotten = digests.carry(reconciled.rewrites, pending)
		pendingManifest.TemporaryFiles = slices.Clone(pending.TemporaryFiles)
	}
	for trackedPath, known := range digests {
		pendingManifest.Known[trackedPath] = slices.Sorted(maps.Keys(known))
	}
	pendingManifest.TemporaryFiles = sortedCopy(append(pendingManifest.TemporaryFiles, slices.Collect(maps.Values(temporaries))...))
	return pendingManifest, forgotten
}

// digestSets holds, by tracked path, the digests a pending manifest records there.
type digestSets map[string]map[string]bool

// add records digest at trackedPath.
func (d digestSets) add(trackedPath, digest string) {
	if d[trackedPath] == nil {
		d[trackedPath] = make(map[string]bool)
	}
	d[trackedPath][digest] = true
}

// carry adds each digest pending records at a path the plan does not
// rewrite, and returns each path it rewrites where pending records a digest
// d does not.
func (d digestSets) carry(rewrites func(string) bool, pending *manifest.Pending) []string {
	var forgotten []string
	for trackedPath, recorded := range pending.Known {
		rewritten := rewrites(trackedPath)
		for _, digest := range recorded {
			switch {
			case !rewritten:
				d.add(trackedPath, digest)
			case !d[trackedPath][digest]:
				forgotten = append(forgotten, trackedPath)
			}
		}
	}
	return forgotten
}

// directoriesAbove returns each directory above each path, by the name a
// rootFS reads it, the root among them, in byte order and each once.
func directoriesAbove(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	seen := map[string]bool{".": true}
	for _, requestedPath := range paths {
		for directory, _ := split(requestedPath); directory != "" && !seen[directory]; directory, _ = split(directory) {
			seen[directory] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// checkManifestSizes refuses a manifest or a pending manifest that planning,
// which reads at most maxManifestBytes of either, could not read next time,
// before the verdict and so before any write.
func checkManifestSizes(encoded, encodedPending []byte) error {
	for _, written := range []struct {
		name    string
		encoded []byte
	}{{manifest.FileName, encoded}, {manifest.PendingName, encodedPending}} {
		if len(written.encoded) > maxManifestBytes {
			return fmt.Errorf("%s would hold %d bytes, past the %d MiB planning reads: %w",
				written.name, len(written.encoded), maxManifestBytes>>20, errLimitExceeded)
		}
	}
	return nil
}

// temporaryNames picks the temporary path of each write, in byte order of
// path, and then of the manifest: the least number whose name folds unlike
// every name the directory's listing holds, every generated and tracked path
// in that directory, and every name already picked there. A temporary path an
// earlier pending manifest records takes its name only where something exists
// there, which the listing shows, so a repeatedly interrupted run picks the
// names already recorded rather than new ones.
func temporaryNames(ctx context.Context, snapshot *snapshot, fold segmentFolder, generated map[string]generatedArtifact, recorded map[string]recordedDigests, tracked map[string]bool, writes []string) (map[string]string, error) {
	taken := make(map[string]map[string]bool)
	take := func(requestedPath string) {
		directory, name := split(requestedPath)
		key := foldPath(fold, directory)
		if taken[key] == nil {
			taken[key] = snapshot.listingAt(directory).folds()
		}
		taken[key][fold(name)] = true
	}
	for _, requestedPath := range slices.Concat(slices.Collect(maps.Keys(generated)), slices.Collect(maps.Keys(tracked))) {
		if !recordedTemporaryOnly(generated, recorded, requestedPath) {
			take(requestedPath)
		}
	}
	take(manifest.FileName)
	names := make(map[string]string, len(writes)+1)
	for _, requestedPath := range append(slices.Clone(writes), manifest.FileName) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		directory, base := split(requestedPath)
		temporary, err := pickTemporaryName(ctx, taken[foldPath(fold, directory)], requestedPath, base)
		if err != nil {
			return nil, err
		}
		names[requestedPath] = temporary
	}
	return names, nil
}

// pickTemporaryName finds the least non-negative number whose temporary base
// name for requestedPath folds unlike every entry in inDirectory, checks ctx
// on collisions, marks its fold taken, and builds the full temporary path once.
func pickTemporaryName(ctx context.Context, inDirectory map[string]bool, requestedPath, base string) (string, error) {
	for number := int64(0); ; number++ {
		candidate, err := manifest.TemporaryPath(base, number)
		if err != nil {
			return "", err
		}
		folded := pathfold.Fold(candidate)
		if inDirectory[folded] {
			if err = ctx.Err(); err != nil {
				return "", err
			}
			continue
		}
		temporary, err := manifest.TemporaryPath(requestedPath, number)
		if err != nil {
			return "", err
		}
		inDirectory[folded] = true
		return temporary, nil
	}
}

// planFindings returns what reconciliation reports: the first generation, each
// edited file kept as user-owned, and each refused write.
func planFindings(root string, target emitters.TargetKey, first bool, edited []string, refused map[string]string) []ir.Diagnostic {
	var found []placedFinding
	if first {
		found = append(found, newFinding("", ir.SeverityInfo, CodeFirstGeneration, fmt.Sprintf(
			"the output root %s holds no manifest, so target %q generates there for the first time", pathquote.Quote(root), target)))
	}
	for _, editedPath := range sortedCopy(edited) {
		found = append(found, newFinding(editedPath, ir.SeverityWarning, CodeFileEdited, fmt.Sprintf(
			"%s under the output root %s was edited by its owner, so it is kept as it is, neither written nor pruned", pathquote.Quote(editedPath), pathquote.Quote(root))))
	}
	for _, pathRefused := range slices.Sorted(maps.Keys(refused)) {
		found = append(found, newFinding(pathRefused, ir.SeverityError, CodeArtifactWouldOverwrite, wouldOverwrite(root, pathRefused, refused[pathRefused])))
	}
	return sortFindings(found)
}

// wouldOverwrite returns the message of a write refused for what exists at
// blockingPath: the generated path alone where that is where it exists, and
// the colliding path too where it exists there, as a case-sensitive volume
// shows nothing at the generated path.
func wouldOverwrite(root, generatedPath, blockingPath string) string {
	if blockingPath == generatedPath {
		return fmt.Sprintf("writing %s under the output root %s would overwrite or pass through what its owner holds there, "+
			"so nothing is written to the root; move or remove it to let the target write there", pathquote.Quote(generatedPath), pathquote.Quote(root))
	}
	return fmt.Sprintf("writing %s under the output root %s would overwrite or pass through %s, which its owner holds there, "+
		"so nothing is written to the root; move or remove it to let the target write there", pathquote.Quote(generatedPath), pathquote.Quote(root), pathquote.Quote(blockingPath))
}

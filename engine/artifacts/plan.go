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

// Planned is every write and prune of one generation under one output root,
// decided and not yet done (docs/emitters/write-integrate.md). It holds the
// root's path, the decisions and what was read, and no open root or file, so
// it needs no closing and two plans of one root compare as data. Only Plan
// builds one, so what applying it carries out is what was judged. A Planned
// is safe for concurrent reads while no caller modifies the artifact byte
// slices shared with its generation.
type Planned struct {
	// observed holds what stood at each path a decision turned on, the
	// manifests' and each temporary name picked among them, which applying
	// reads again.
	observed map[string]observation
	// spellings holds, by folded path, the entries standing under every
	// spelling of a path a decision turned on, which applying lists again.
	spellings map[string][]foundEntry
	root      string
	target    emitters.TargetKey
	// manifest and pending are the encoded manifest the root holds once the
	// plan is applied, and the pending manifest written before its first write.
	manifest, pending []byte
	writes            []plannedWrite
	// prunes and dropped are the spelled paths step 3 removes a file at, and
	// those where it removes an empty directory or finds no file, in byte
	// order; kept are the listed paths kept as their owner's.
	prunes, dropped, kept []string
	// prunedTemporaries are the prunes at a path listed only as a temporary
	// name an earlier pending manifest records, so of no file of the SDK.
	prunedTemporaries []string
	// manifestTemporary is the temporary file the manifest is written through.
	manifestTemporary string
	// syncBeforePending are the directories, standing or not, above each path
	// whose earlier digests the pending manifest forgets, synced before it
	// lands, so what planning read there is what a power loss leaves.
	syncBeforePending []string
	rootExists        bool
	// changesNothing marks a plan that leaves its root as it was, a refused one
	// among them, and refused one that drew an error.
	changesNothing, refused bool
}

// plannedWrite is one artifact to write: its bytes, shared with the
// generation, their digest, and the temporary file it is written through.
type plannedWrite struct {
	path, digest, temporary string
	content                 []byte
}

// Plan reads the output root and decides every write and prune of generation
// there, writing nothing (docs/emitters/write-integrate.md). Its findings are
// the engine's, in byte order of path then code, and join the run's before its
// verdict. A plan drawing an error writes and prunes nothing. A root that is
// not absolute and clean, a generation emitters.CheckGeneration refuses, inputs
// with an empty field and a nil or done ctx are caller mistakes; a root that
// is a file, a failed read and a root or record past planning's bounds are Go
// errors. Each error names the target and root.
func Plan(ctx context.Context, root string, generation emitters.Generation, inputs manifest.Inputs) (Planned, []ir.Diagnostic, error) {
	return planOn(ctx, openRoot, root, generation, inputs)
}

// planOn is Plan reaching the root through open.
func planOn(ctx context.Context, open opener, root string, generation emitters.Generation, inputs manifest.Inputs) (Planned, []ir.Diagnostic, error) {
	if err := checkPlanArguments(ctx, root, generation, inputs); err != nil {
		// The key may be the fault, so it is cut as no registered one is.
		return Planned{}, nil, fmt.Errorf("plan %.64q under %s: %w", generation.Target, pathquote.Quote(root), err)
	}
	planned, findings, err := planUnder(ctx, open, root, generation, inputs)
	if err != nil {
		return Planned{}, nil, fmt.Errorf("plan %q under %s: %w", generation.Target, pathquote.Quote(root), err)
	}
	return planned, findings, nil
}

// planUnder is planOn once its arguments are checked, its errors naming
// neither the target nor the root.
func planUnder(ctx context.Context, open opener, root string, generation emitters.Generation, inputs manifest.Inputs) (planned Planned, findings []ir.Diagnostic, err error) {
	planned = Planned{root: root, target: generation.Target}
	opened, err := open(root)
	if errors.Is(err, fs.ErrNotExist) {
		return planned.judge(ctx, nil, generation, inputs, records{})
	}
	if err != nil {
		return Planned{}, nil, err
	}
	defer func() { err = errors.Join(err, opened.Close()) }()
	planned.rootExists = true
	recorded, err := readRecords(ctx, opened)
	if err != nil {
		return Planned{}, nil, err
	}
	return planned.judge(ctx, opened, generation, inputs, recorded)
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

// judge decides the plan over what recorded holds of the root, reading the tree
// through opened, nil for a root that does not exist yet.
func (p Planned) judge(ctx context.Context, opened volume, generation emitters.Generation, inputs manifest.Inputs, recorded records) (Planned, []ir.Diagnostic, error) {
	p.observed = map[string]observation{
		manifest.FileName:             {kind: recorded.manifest.kind, digest: recorded.manifest.digest},
		manifest.PendingName:          {kind: recorded.pending.kind, digest: recorded.pending.digest},
		manifest.PendingTemporaryName: {kind: recorded.temporary.kind, digest: recorded.temporary.digest},
	}
	prior, pending, refusals := decodeRecords(p.root, generation.Target, recorded)
	if err := ctx.Err(); err != nil {
		return Planned{}, nil, err
	}
	if len(refusals) > 0 {
		p.changesNothing, p.refused = true, true
		return p, refusals, nil
	}
	held, err := heldArtifacts(ctx, generation)
	if err != nil {
		return Planned{}, nil, err
	}
	known, listed, kept := knownOf(prior, pending)
	if err = checkDepth(held, listed); err != nil {
		return Planned{}, nil, err
	}
	reads := newReader(opened)
	if opened != nil {
		if err = readTree(ctx, reads, held, listed); err != nil {
			return Planned{}, nil, err
		}
	}
	judged := judgeTree(reads, held, known, listed, kept)
	// The judge reads the snapshot alone, sorting what readTree read and
	// passing over it a fixed number of times, so one ask after it stops a plan
	// a cancel met while it judged.
	if err = ctx.Err(); err != nil {
		return Planned{}, nil, err
	}
	maps.Copy(p.observed, judged.observed)
	p.spellings = reads.view.found
	findings := planFindings(p.root, generation.Target, prior == nil, judged.edited, judged.refused)
	if len(judged.refused) > 0 {
		p.changesNothing, p.refused = true, true
		return p, findings, nil
	}
	p, err = p.decide(ctx, judged, generation, inputs, prior, pending, recorded.temporary.kind == kindFile)
	if err != nil {
		return Planned{}, nil, err
	}
	return p, findings, nil
}

// checkDepth refuses a held or listed path of more segments than a walk
// reads (maxWalkDepth), in byte order: past it the root cannot be judged
// within planning's bounds, and reading it would cost the square of its depth.
func checkDepth(held map[string]heldArtifact, listed map[string]bool) error {
	paths := slices.Concat(slices.Collect(maps.Keys(held)), slices.Collect(maps.Keys(listed)))
	slices.Sort(paths)
	for _, spelled := range paths {
		if depth := strings.Count(spelled, "/") + 1; depth > maxWalkDepth {
			return fmt.Errorf("%s is %d segments deep, past the %d a walk reads: %w", pathquote.Quote(spelled), depth, maxWalkDepth, errPastBounds)
		}
	}
	return nil
}

// heldArtifacts returns each artifact of generation by its path, asking ctx
// before each artifact is digested.
func heldArtifacts(ctx context.Context, generation emitters.Generation) (map[string]heldArtifact, error) {
	held := make(map[string]heldArtifact, len(generation.Artifacts))
	for _, artifact := range generation.Artifacts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		held[artifact.Path] = heldArtifact{digest: manifest.Digest(artifact.Content), header: artifact.Header}
	}
	return held, nil
}

// knownOf returns what the manifest and the pending manifest know of each
// path they list, a temporary name the pending manifest records being a
// listed path whose every digest is known, and the digest a kept path's
// entry keeps.
func knownOf(prior *manifest.Manifest, pending *manifest.Pending) (known map[string]knownDigests, listed map[string]bool, kept map[string]string) {
	known, listed, kept = make(map[string]knownDigests), make(map[string]bool), make(map[string]string)
	add := func(listedPath, digest string) {
		digests := known[listedPath]
		if digests.digests == nil {
			digests.digests = make(map[string]bool)
		}
		digests.digests[digest] = true
		known[listedPath] = digests
		listed[listedPath] = true
	}
	if pending != nil {
		for listedPath, digests := range pending.Known {
			for _, digest := range digests {
				add(listedPath, digest)
			}
			kept[listedPath] = slices.Min(digests)
		}
		for _, temporary := range pending.TemporaryFiles {
			digests := known[temporary]
			digests.every = true
			known[temporary] = digests
			listed[temporary] = true
		}
	}
	if prior != nil {
		for _, file := range prior.Files {
			add(file.Path, file.Digest)
			kept[file.Path] = file.Digest
		}
	}
	return known, listed, kept
}

// readTree reads every directory and file the judge turns on.
func readTree(ctx context.Context, reads *reader, held map[string]heldArtifact, listed map[string]bool) error {
	heldPaths := slices.Sorted(maps.Keys(held))
	listedPaths := slices.Sorted(maps.Keys(listed))
	if err := reads.explore(ctx, slices.Concat(heldPaths, listedPaths)); err != nil {
		return err
	}
	return reads.readFiles(ctx, heldPaths, listedPaths)
}

// judgeTree judges what reads holds of the tree.
func judgeTree(reads *reader, held map[string]heldArtifact, known map[string]knownDigests, listed map[string]bool, kept map[string]string) *judgement {
	judged := &judgement{
		view: reads.view, fold: reads.fold, held: held, known: known, listed: listed, kept: kept,
		files: make(map[string]string), writes: make(map[string]string),
		fresh: make(map[string]bool), refused: make(map[string]string), unlistedRead: make(map[string]string),
		prunedActual: make(map[string]bool), observed: make(map[string]observation),
	}
	judged.judgeGroups()
	judged.dropEmptySpellings()
	if len(judged.refused) == 0 {
		judged.judgeStep3Tree()
	}
	return judged
}

// decide returns p with the judgement's writes and prunes recorded, beside the
// manifest the root holds once they are made, the pending manifest written
// before them and each temporary file's name.
func (p Planned) decide(ctx context.Context, judged *judgement, generation emitters.Generation, inputs manifest.Inputs, prior *manifest.Manifest, pending *manifest.Pending, temporaryLeft bool) (Planned, error) {
	writes := slices.Sorted(maps.Keys(judged.writes))
	temporaries, err := temporaryNames(ctx, judged.view, judged.fold, judged.held, judged.known, judged.listed, writes)
	if err != nil {
		return Planned{}, err
	}
	next := manifest.Manifest{
		Schema: manifest.Schema, Target: string(generation.Target), Options: generation.Configuration.Version,
		Inputs: inputs, Files: filesOf(judged.files),
	}
	// A name is picked because nothing is there, and the pending manifest then
	// records it as the generation's own, whatever its bytes.
	for _, temporary := range temporaries {
		p.observed[temporary] = observation{kind: judged.view.resolve(temporary).kind}
	}
	pendingManifest, forgotten := pendingRecord(judged, prior, pending, generation.Target, temporaries)
	encoded, manifestErr := manifest.Encode(next)
	encodedPending, pendingErr := manifest.EncodePending(pendingManifest)
	if err = errors.Join(manifestErr, pendingErr, checkRecordSizes(encoded, encodedPending)); err != nil {
		return Planned{}, err
	}
	content := make(map[string][]byte, len(generation.Artifacts))
	for _, artifact := range generation.Artifacts {
		content[artifact.Path] = artifact.Content
	}
	for _, spelled := range writes {
		p.writes = append(p.writes, plannedWrite{
			path: spelled, digest: judged.writes[spelled], temporary: temporaries[spelled], content: content[spelled],
		})
	}
	p.prunes, p.dropped = sortedCopy(judged.prunes), sortedCopy(judged.dropped)
	p.kept = sortedCopy(judged.edited)
	p.prunedTemporaries = slices.DeleteFunc(slices.Clone(p.prunes), func(spelled string) bool {
		return !recordedTemporaryOnly(judged.held, judged.known, spelled)
	})
	p.manifest, p.pending, p.manifestTemporary = encoded, encodedPending, temporaries[manifest.FileName]
	p.syncBeforePending = directoriesAbove(forgotten)
	p.changesNothing = len(writes) == 0 && len(p.prunes) == 0 && len(p.dropped) == 0 && pending == nil &&
		!temporaryLeft && prior != nil && sameManifest(*prior, next)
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
	for _, listedPath := range slices.Sorted(maps.Keys(digests)) {
		files = append(files, manifest.File{Path: listedPath, Digest: digests[listedPath]})
	}
	return files
}

// sameManifest reports whether two manifests state the same thing.
func sameManifest(one, other manifest.Manifest) bool {
	return one.Schema == other.Schema && one.Target == other.Target && one.Options == other.Options &&
		one.Inputs == other.Inputs && slices.Equal(one.Files, other.Files)
}

// pendingRecord returns the pending manifest a plan writes before its first
// write. At a path the plan writes or finds fresh it holds the manifest's
// digest, the one read there and the new one; it returns each such path where
// an earlier pending manifest records more, so what planning read there is made
// durable before the record forgets it. Every other digest and every temporary
// name an earlier one records is kept, beside each name this plan picks, so
// runs cut while their paths change grow the record (#2623).
func pendingRecord(judged *judgement, prior *manifest.Manifest, pending *manifest.Pending, target emitters.TargetKey,
	temporaries map[string]string) (manifest.Pending, []string) {
	digests := make(digestSets)
	if prior != nil {
		for _, file := range prior.Files {
			digests.add(file.Path, file.Digest)
		}
	}
	for listedPath, digest := range judged.unlistedRead {
		digests.add(listedPath, digest)
	}
	for listedPath := range judged.held {
		if judged.rewrites(listedPath) {
			if seen := judged.observed[listedPath]; seen.kind == kindFile {
				digests.add(listedPath, seen.digest)
			}
			digests.add(listedPath, judged.held[listedPath].digest)
		}
	}
	pendingManifest := manifest.Pending{Schema: manifest.Schema, Target: string(target), Known: make(map[string][]string)}
	var forgotten []string
	if pending != nil {
		forgotten = digests.carry(judged.rewrites, pending)
		pendingManifest.TemporaryFiles = slices.Clone(pending.TemporaryFiles)
	}
	for listedPath, known := range digests {
		pendingManifest.Known[listedPath] = slices.Sorted(maps.Keys(known))
	}
	pendingManifest.TemporaryFiles = sortedCopy(append(pendingManifest.TemporaryFiles, slices.Collect(maps.Values(temporaries))...))
	return pendingManifest, forgotten
}

// digestSets holds, by listed path, the digests a record knows there.
type digestSets map[string]map[string]bool

// add records digest at listedPath.
func (d digestSets) add(listedPath, digest string) {
	if d[listedPath] == nil {
		d[listedPath] = make(map[string]bool)
	}
	d[listedPath][digest] = true
}

// carry adds each digest pending records at a path the plan does not
// rewrite, and returns each path it rewrites where pending records a digest
// d does not.
func (d digestSets) carry(rewrites func(string) bool, pending *manifest.Pending) []string {
	var forgotten []string
	for listedPath, recorded := range pending.Known {
		rewritten := rewrites(listedPath)
		for _, digest := range recorded {
			switch {
			case !rewritten:
				d.add(listedPath, digest)
			case !d[listedPath][digest]:
				forgotten = append(forgotten, listedPath)
			}
		}
	}
	return forgotten
}

// directoriesAbove returns each directory above each path, by the name a
// volume reads it, the root among them, in byte order and each once.
func directoriesAbove(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	seen := map[string]bool{".": true}
	for _, spelled := range paths {
		for directory, _ := split(spelled); directory != "" && !seen[directory]; directory, _ = split(directory) {
			seen[directory] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// checkRecordSizes refuses a manifest or a pending manifest that planning,
// which reads at most maxManifestBytes of either, could not read next time,
// before the verdict and so before any write.
func checkRecordSizes(encoded, encodedPending []byte) error {
	for _, written := range []struct {
		name    string
		encoded []byte
	}{{manifest.FileName, encoded}, {manifest.PendingName, encodedPending}} {
		if len(written.encoded) > maxManifestBytes {
			return fmt.Errorf("%s would hold %d bytes, past the %d MiB planning reads: %w",
				written.name, len(written.encoded), maxManifestBytes>>20, errPastBounds)
		}
	}
	return nil
}

// temporaryNames picks the temporary file of each write, in byte order of
// path, and then of the manifest: the least number whose name folds unlike
// every name the directory's listing holds, every artifact and listed path
// in that directory, and every name already picked there. A temporary name an
// earlier pending manifest records takes its name only where something stands
// there, which the listing shows, so a run cut again and again picks the names
// the record holds rather than new ones. One of that many names and one more
// is free.
func temporaryNames(ctx context.Context, view *snapshot, fold segmentFolder, held map[string]heldArtifact, known map[string]knownDigests, listed map[string]bool, writes []string) (map[string]string, error) {
	taken := make(map[string]map[string]bool)
	take := func(spelled string) {
		directory, name := split(spelled)
		key := foldPath(fold, directory)
		if taken[key] == nil {
			taken[key] = view.listingAt(directory).folds()
		}
		taken[key][fold(name)] = true
	}
	for _, spelled := range slices.Concat(slices.Collect(maps.Keys(held)), slices.Collect(maps.Keys(listed))) {
		if !recordedTemporaryOnly(held, known, spelled) {
			take(spelled)
		}
	}
	take(manifest.FileName)
	names := make(map[string]string, len(writes)+1)
	for _, spelled := range append(slices.Clone(writes), manifest.FileName) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		directory, base := split(spelled)
		temporary, err := pickTemporaryName(ctx, taken[foldPath(fold, directory)], spelled, base)
		if err != nil {
			return nil, err
		}
		names[spelled] = temporary
	}
	return names, nil
}

// pickTemporaryName finds the least non-negative number whose temporary base
// name for spelled folds unlike every entry in inDirectory, checks ctx on
// collisions, marks its fold taken, and builds the full temporary path once.
func pickTemporaryName(ctx context.Context, inDirectory map[string]bool, spelled, base string) (string, error) {
	for number := int64(0); ; number++ {
		candidate, err := manifest.TemporaryFile(base, number)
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
		temporary, err := manifest.TemporaryFile(spelled, number)
		if err != nil {
			return "", err
		}
		inDirectory[folded] = true
		return temporary, nil
	}
}

// planFindings returns what the judgement reports: the first generation, each
// file kept as its owner's and each write refused.
func planFindings(root string, target emitters.TargetKey, first bool, edited []string, refused map[string]string) []ir.Diagnostic {
	var found []placedFinding
	if first {
		found = append(found, newFinding("", ir.SeverityInfo, CodeFirstGeneration, fmt.Sprintf(
			"the output root %s holds no manifest, so target %q generates there for the first time", pathquote.Quote(root), target)))
	}
	for _, kept := range sortedCopy(edited) {
		found = append(found, newFinding(kept, ir.SeverityWarning, CodeFileEdited, fmt.Sprintf(
			"%s under the output root %s was edited by its owner, so it is kept as it is, neither written nor pruned", pathquote.Quote(kept), pathquote.Quote(root))))
	}
	for _, pathRefused := range slices.Sorted(maps.Keys(refused)) {
		found = append(found, newFinding(pathRefused, ir.SeverityError, CodeArtifactWouldOverwrite, wouldOverwrite(root, pathRefused, refused[pathRefused])))
	}
	return sortFindings(found)
}

// wouldOverwrite returns the message of a write refused for what stands at
// inTheWay: the held path alone where that is where it stands, and the other
// spelling too where it stands there, as a volume telling names apart shows
// nothing at the held path.
func wouldOverwrite(root, held, inTheWay string) string {
	if inTheWay == held {
		return fmt.Sprintf("writing %s under the output root %s would overwrite or pass through what its owner holds there, "+
			"so nothing is written to the root; move or remove it to let the target write there", pathquote.Quote(held), pathquote.Quote(root))
	}
	return fmt.Sprintf("writing %s under the output root %s would overwrite or pass through %s, which its owner holds there, "+
		"so nothing is written to the root; move or remove it to let the target write there", pathquote.Quote(held), pathquote.Quote(root), pathquote.Quote(inTheWay))
}

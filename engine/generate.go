// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/engine/emit"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/engine/triage"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

// ErrTargetsWithoutProject reports a run naming targets beside no project,
// which is where each target's options and output root come from.
var ErrTargetsWithoutProject = errors.New("engine: a run naming targets needs a Project to configure them")

// errProjectDiagnosticsWithoutProject reports project diagnostics handed to a
// run beside no project: the caller's mistake, refused rather than ignored.
var errProjectDiagnosticsWithoutProject = errors.New("engine: ProjectDiagnostics beside no Project")

// Emitters returns the built-in targets, fresh values in registration order:
// the set New registers, empty until the first target lands. Future targets
// are added here and only here.
func Emitters() []emitters.Emitter {
	return []emitters.Emitter{}
}

// WithEmitters registers targets, in order, in place of the built-in targets,
// for a test or an embedder generating with targets of its own. The list is
// copied.
func WithEmitters(targets ...emitters.Emitter) Option {
	targets = slices.Clone(targets)
	return func(configValue *config) { configValue.emitters = targets }
}

// registerEmitters returns a registry holding targets, a target it refuses an
// error naming its position.
func registerEmitters(targets []emitters.Emitter) (*emitters.Registry, error) {
	registry := emitters.NewRegistry()
	for index, target := range targets {
		if err := registry.Register(target); err != nil {
			return nil, fmt.Errorf("engine: register emitter %d: %w", index, err)
		}
	}
	return registry, nil
}

// targetRun holds what a run naming targets generates with: the targets bound
// before its spec was read, the project with cleaned output roots, and the
// project diagnostics it was handed. The zero targetRun generates nothing.
type targetRun struct {
	// registry holds every target the engine registers, run or not.
	registry *emitters.Registry
	targets  emit.BoundTargets
	// project is the run's project, each output root cleaned: the root each
	// target's writes are planned under.
	project            project.Project
	projectDiagnostics []ir.Diagnostic
	generates          bool
}

// prepareGeneration checks what a run's generation needs before the spec is
// read (docs/emitters/contract/registry.md): project diagnostics only beside a
// project, held to project.CheckUpgradeReport and the IR's diagnostic rules;
// the project validated, and for a run naming targets its roots cleaned, as
// project.Validate compares them, and checked for overlaps after resolving
// symlinks, before emit.Configure binds each target. A ctx done by then ends it
// with no target configured.
func (e *Engine) prepareGeneration(ctx context.Context, options RunOptions) (targetRun, error) {
	if options.Project == nil {
		switch {
		case len(options.Targets) > 0:
			return targetRun{}, ErrTargetsWithoutProject
		case len(options.ProjectDiagnostics) > 0:
			return targetRun{}, errProjectDiagnosticsWithoutProject
		}
		return targetRun{}, nil
	}
	if err := project.CheckUpgradeReport(options.ProjectDiagnostics); err != nil {
		return targetRun{}, fmt.Errorf("engine: %w", err)
	}
	diagnostics := cloneProjectDiagnostics(options.ProjectDiagnostics)
	if violations := irverify.VerifyFindings(diagnostics, nil); len(violations) > 0 {
		return targetRun{}, &VerifyError{Stage: "project diagnostics", Violations: violations, Findings: true}
	}
	if err := project.Validate(*options.Project); err != nil {
		return targetRun{}, fmt.Errorf("engine: %w", err)
	}
	if len(options.Targets) == 0 {
		return targetRun{}, nil
	}
	cleaned := withRoots(*options.Project, filepath.Clean)
	if err := checkResolvedRoots(ctx, cleaned); err != nil {
		return targetRun{}, err
	}
	bound, err := emit.Configure(e.targets, cleaned, options.Targets)
	if err != nil {
		return targetRun{}, fmt.Errorf("engine: %w", err)
	}
	return targetRun{
		registry: e.targets, targets: bound, project: cleaned, projectDiagnostics: diagnostics,
		generates: true,
	}, nil
}

// cloneProjectDiagnostics returns a copy of diagnostics with every Related
// slice cleared. project.CheckUpgradeReport has already held each entry's
// Related slice to length zero, so clearing it breaks any spare backing-array
// capacity the caller retains.
func cloneProjectDiagnostics(diagnostics []ir.Diagnostic) []ir.Diagnostic {
	cloned := slices.Clone(diagnostics)
	for index := range cloned {
		cloned[index].Related = nil
	}
	return cloned
}

// generate judges result, the run's compile, and for a run naming targets
// generates them where that verdict, over the findings the compile and the
// passes left alone, did not fail it (docs/emitters/contract/registry.md): a
// run it fails is the compile it was. A run it passes appends project
// diagnostics, configure diagnostics, what emit.Run reports, and write-plan
// diagnostics, in that order, and is judged once more over the whole list; only
// a passing verdict keeps WritePlans. The document keeps its own findings.
func (e *Engine) generate(ctx context.Context, result *Result, planValue plan) (*Result, error) {
	gated, err := planValue.judge(result)
	if err != nil || gated.Failed || !planValue.targetRun.generates {
		return gated, err
	}
	generated, err := emit.Run(ctx, planValue.targetRun.targets, gated.Document)
	if err != nil {
		return nil, fmt.Errorf("engine: generate: %w", err)
	}
	writePlans, planningDiagnostics, err := planWrites(ctx, e.identity, planValue.targetRun.project, generated)
	if err != nil {
		return nil, err
	}
	gated.Diagnostics = slices.Concat(gated.Diagnostics, planValue.targetRun.projectDiagnostics,
		planValue.targetRun.targets.Diagnostics(), generated.Diagnostics, planningDiagnostics)
	gated.Generations = generated.Generations
	judged, err := planValue.judge(gated)
	// Every finding joined since the first verdict was held to the severities the
	// IR declares by what reported it, so no input is known to reach an error
	// here; one that did would hold no Result to read.
	if err != nil || judged.Failed {
		return judged, err
	}
	judged.WritePlans = writePlans
	return judged, nil
}

// checkResolvedRoots refuses cleaned, a project project.Validate admits, where
// two of its roots overlap once each is resolved through symlinks. Resolving a
// root reads the disk, and a project configures any number of them, so ctx is
// asked before each, and once more after the last.
func checkResolvedRoots(ctx context.Context, cleaned project.Project) error {
	resolved := withRoots(cleaned, func(root string) string {
		if ctx.Err() != nil {
			return root
		}
		return resolveSymlinks(root)
	})
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("engine: stop before the targets are configured: %w", err)
	}
	if err := project.Validate(resolved); err != nil {
		return fmt.Errorf("engine: the output roots, read through the symlinks they pass through: %w", err)
	}
	return nil
}

// withRoots returns projectValue with each target's output passed through
// rewrite, its targets copied.
func withRoots(projectValue project.Project, rewrite func(root string) string) project.Project {
	rewritten := projectValue
	rewritten.Targets = maps.Clone(projectValue.Targets)
	for key, target := range rewritten.Targets {
		target.Output = rewrite(target.Output)
		rewritten.Targets[key] = target
	}
	return rewritten
}

// maxSymlinks bounds the symlinks a root is resolved through: Linux follows 40
// in one lookup and macOS 32, so a root that needs more is one no write reaches.
const maxSymlinks = 40

// resolveSymlinks returns the clean absolute root resolved top down through
// each symlink it passes through, including dangling symlinks, since once
// something creates the target the root is there. From the first segment that
// does not exist, cannot be read, or exceeds maxSymlinks, the rest is kept as
// written.
func resolveSymlinks(root string) string {
	volume := filepath.VolumeName(root)
	resolved, pending := volume+string(filepath.Separator), reversedSegments(root[len(volume):])
	var hops int
	for len(pending) > 0 {
		segment := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		switch segment {
		case "", ".":
			continue
		case "..":
			resolved = filepath.Dir(resolved)
			continue
		}
		next := filepath.Join(resolved, segment)
		target, isSymlink, exists := readSymlink(next)
		switch {
		case !exists || hops == maxSymlinks:
			return asWritten(next, pending)
		case isSymlink:
			hops++
			if targetVolume := filepath.VolumeName(target); filepath.IsAbs(target) {
				resolved, target = targetVolume+string(filepath.Separator), target[len(targetVolume):]
			}
			pending = append(pending, reversedSegments(target)...)
		default:
			resolved = next
		}
	}
	return resolved
}

// readSymlink reports what is at name: whether anything there can be read,
// and whether it is a symlink, with the symlink target path.
func readSymlink(name string) (target string, isSymlink, exists bool) {
	info, err := os.Lstat(name)
	if err != nil {
		return "", false, false
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return "", false, true
	}
	target, err = os.Readlink(name)
	return target, true, err == nil
}

// reversedSegments returns path's segments, its last first, as a stack the
// walk takes its next segment from the end of.
func reversedSegments(path string) []string {
	segments := strings.Split(path, string(filepath.Separator))
	slices.Reverse(segments)
	return segments
}

// asWritten returns name followed by the segments pending, in the order the
// root writes them, cleaned.
func asWritten(name string, pending []string) string {
	rest := slices.Clone(pending)
	slices.Reverse(rest)
	return filepath.Join(append([]string{name}, rest...)...)
}

// unusedRules returns the rules of unmatched, those that matched no finding of
// a run that generated generations, that the run shows unused
// (docs/cli.md#triage): every one of a compile's code; of a code of
// generation, one a target that ran reports, and, once every target the
// project configures has run, one no other registered target reports. A rule
// left out may match on a run that generates more.
func (t targetRun) unusedRules(unmatched []triage.Rule, generations []emitters.Generation) []triage.Rule {
	ran := make(map[emitters.TargetKey]bool, len(generations))
	for _, generation := range generations {
		ran[generation.Target] = true
	}
	// A run generates none but targets its project configures, each once.
	everyTargetRan := len(ran) > 0 && len(ran) == len(t.project.Targets)

	var unused []triage.Rule
	for _, rule := range unmatched {
		target, generating := generationCode(rule.Code)
		_, registered := t.registry.Capabilities(target)
		if !generating || ran[target] || everyTargetRan && !registered {
			unused = append(unused, rule)
		}
	}
	return unused
}

// generationCode reports whether code is one only a run's generation reports:
// every target and shared package reports under emitters/
// (docs/emitters/contract/emitter.md#the-codes-a-target-reports), and the
// engine under engine/, except the codes it reports for a source it compiles.
// target is the key whose namespace a code under emitters/ is in, naming no
// target for a shared package's code or a code no target may report.
func generationCode(code string) (target emitters.TargetKey, generating bool) {
	switch code {
	case CodeUnrecognizedFormat, CodeNoCompilerForFormat:
		return "", false
	}
	if named, found := strings.CutPrefix(code, "emitters/"); found {
		key, _, _ := strings.CutLast(named, "/")
		return emitters.TargetKey(key), true
	}
	return "", strings.HasPrefix(code, "engine/")
}

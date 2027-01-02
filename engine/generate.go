// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/engine/generation"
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
	return nil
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

// targetRun holds what a run naming targets generates with: the targets
// configured before its spec was read, the project config with cleaned output
// roots, and the project diagnostics it was handed. The zero targetRun
// generates nothing.
type targetRun struct {
	// registry holds every target the engine registers, run or not.
	registry *emitters.Registry
	targets  generation.ConfiguredTargets
	// projectConfig is the run's project config, each output root cleaned: the
	// root each target's writes are reconciled under.
	projectConfig      project.Config
	projectDiagnostics []ir.Diagnostic
	generates          bool
}

// prepareGeneration checks what a run's generation needs before the spec is
// read (docs/emitters/contract/registry.md): project diagnostics only beside a
// project, held to project.ValidateUpgradeReport and the IR's diagnostic
// rules; the project validated, and for a run naming targets its roots
// cleaned, as project.Validate compares them, and checked for overlaps after
// resolving symlinks, before generation.Configure binds each target. ctx is
// asked before each root is resolved and each target configured.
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
	// A copy, so what the run reports is what it checked here, whatever the
	// caller writes to the slice while the targets configure and generate.
	diagnostics := slices.Clone(options.ProjectDiagnostics)
	if err := project.ValidateUpgradeReport(diagnostics); err != nil {
		return targetRun{}, fmt.Errorf("engine: %w", err)
	}
	if violations := irverify.VerifyDiagnostics(diagnostics, nil); len(violations) > 0 {
		return targetRun{}, &VerifyError{Stage: "project diagnostics", Violations: violations, FromDiagnostics: true}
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
	configured, err := generation.Configure(ctx, e.targets, cleaned, options.Targets)
	if err != nil {
		return targetRun{}, fmt.Errorf("engine: %w", err)
	}
	return targetRun{
		registry: e.targets, targets: configured, projectConfig: cleaned, projectDiagnostics: diagnostics,
		generates: true,
	}, nil
}

// generate evaluates result, the run's compile, and for a run naming targets
// generates them where that verdict, over the diagnostics the compile and the
// passes left alone, did not fail it (docs/emitters/contract/registry.md): a
// run it fails is the compile it was. A run it passes appends project
// diagnostics, configure diagnostics, what generation.Run reports, and
// reconciliation diagnostics, in that order, and is evaluated once more over
// the whole list; only a passing verdict keeps Changesets. The document keeps
// its own diagnostics.
func (e *Engine) generate(ctx context.Context, result *Result, run preparedRun) (*Result, error) {
	gated, err := run.evaluate(result, nil)
	if err != nil || gated.Failed || !run.targetRun.generates {
		return gated, err
	}
	generated, err := generation.Run(ctx, run.targetRun.targets, gated.Document)
	if err != nil {
		return nil, fmt.Errorf("engine: generate: %w", err)
	}
	changesets, reconcileDiagnostics, err := reconcileWrites(ctx, e.identity, run.targetRun.projectConfig, generated)
	if err != nil {
		return nil, err
	}
	gated.Diagnostics = slices.Concat(gated.Diagnostics, run.targetRun.projectDiagnostics,
		run.targetRun.targets.Diagnostics(), generated.Diagnostics, reconcileDiagnostics)
	gated.TargetOutputs = generated.TargetOutputs
	evaluated, err := run.evaluate(gated, changesets)
	// Every diagnostic joined since the first verdict was held to the
	// severities the IR declares by what reported it, so no input is known to
	// reach an error here; one that did would hold no Result to read.
	if err != nil || evaluated.Failed {
		return evaluated, err
	}
	evaluated.Changesets = changesets
	return evaluated, nil
}

// checkResolvedRoots refuses cleaned, a project config project.Validate admits,
// where two of its roots overlap once each is resolved through symlinks.
// Resolving a root reads the disk, and a project configures any number of
// them, so ctx is asked before each, and once more after the last.
func checkResolvedRoots(ctx context.Context, cleaned project.Config) error {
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

// withRoots returns projectConfig with each target's output passed through
// rewrite, its targets copied.
func withRoots(projectConfig project.Config, rewrite func(root string) string) project.Config {
	rewritten := projectConfig
	rewritten.Targets = maps.Clone(projectConfig.Targets)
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
// written. Generation is not built for Windows, so no volume leads a root
// (docs/emitters/write-integrate.md#where-generation-runs).
func resolveSymlinks(root string) string {
	fileSystemRoot := string(filepath.Separator)
	resolved, pending := fileSystemRoot, reversedSegments(root)
	var hops int
	for len(pending) > 0 {
		// Joining cleans, so an empty segment stays and ".." climbs from
		// resolved, which holds no symlink left to climb out of.
		next := filepath.Join(resolved, pending[len(pending)-1])
		pending = pending[:len(pending)-1]
		target, err := os.Readlink(next)
		switch {
		case hops == maxSymlinks, err != nil && !errors.Is(err, syscall.EINVAL):
			return asWritten(next, pending)
		case err != nil: // EINVAL: something stands at next, and it is no symlink.
			resolved = next
		default:
			hops++
			if filepath.IsAbs(target) {
				resolved = fileSystemRoot
			}
			pending = append(pending, reversedSegments(target)...)
		}
	}
	return resolved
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

// unusedRules returns the rules of unmatched, those that matched no diagnostic
// of a run that reconciled changesets, that the run shows unused
// (docs/cli.md#triage): every one of a compile's code; of a code of
// generation, one a target that ran reports, and, once every target the
// project configures has run, one no other registered target reports. A target
// whose changeset is blocked counts as not run: an error can end its
// generation, or its reconciliation before the root is read. A rule left out
// may match on a run that does more.
func (t targetRun) unusedRules(unmatched []triage.Rule, changesets []filesync.Changeset) []triage.Rule {
	ran := make(map[emitters.TargetKey]bool, len(changesets))
	for _, changeset := range changesets {
		if !changeset.Blocked() {
			ran[changeset.Target()] = true
		}
	}
	// A run has changesets for targets its project configures alone, one each.
	everyTargetRan := len(ran) > 0 && len(ran) == len(t.projectConfig.Targets)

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
// target is the key a code under emitters/ writes before its name: no target's
// for a shared package's code, and "" for a code with no name after a key.
func generationCode(code string) (target emitters.TargetKey, generating bool) {
	switch code {
	case CodeUnrecognizedFormat, CodeNoCompilerForFormat:
		return "", false
	}
	if named, found := strings.CutPrefix(code, "emitters/"); found {
		key, _, hasName := strings.CutLast(named, "/")
		if !hasName {
			return "", true
		}
		return emitters.TargetKey(key), true
	}
	return "", strings.HasPrefix(code, "engine/")
}

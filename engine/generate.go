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

// errProjectFindingsWithoutProject reports a project's report handed to a run
// beside no project: the caller's mistake, refused rather than ignored.
var errProjectFindingsWithoutProject = errors.New("engine: ProjectFindings beside no Project")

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

// generation is what a run naming targets generates by: the targets
// configured before its spec was read, and the project's report it was
// handed. The zero generation generates nothing.
type generation struct {
	bound emit.Configured
	// project is the run's project, each output root cleaned: the root each
	// target's writes are planned under.
	project         project.Project
	projectFindings []ir.Diagnostic
	generates       bool
}

// prepareGeneration checks what a run's generation needs before the spec is
// read (docs/emitters/contract/registry.md): the project's report only beside
// a project, held to project.CheckReport and to the IR's rules for findings;
// the project validated, and for a run naming targets its roots cleaned, as
// project.Validate compares them, and held apart once more through the links
// they pass through, before emit.Configure binds each target; so a caller's
// malformed input is refused rather than ignored, and the root a run writes
// is the root it held apart.
func (e *Engine) prepareGeneration(options RunOptions) (generation, error) {
	if options.Project == nil {
		switch {
		case len(options.Targets) > 0:
			return generation{}, ErrTargetsWithoutProject
		case len(options.ProjectFindings) > 0:
			return generation{}, errProjectFindingsWithoutProject
		}
		return generation{}, nil
	}
	if err := project.CheckReport(options.ProjectFindings); err != nil {
		return generation{}, fmt.Errorf("engine: %w", err)
	}
	findings := cloneProjectFindings(options.ProjectFindings)
	if violations := irverify.VerifyFindings(findings, nil); len(violations) > 0 {
		return generation{}, &VerifyError{Stage: "project report", Violations: violations, Findings: true}
	}
	if err := project.Validate(*options.Project); err != nil {
		return generation{}, fmt.Errorf("engine: %w", err)
	}
	if len(options.Targets) == 0 {
		return generation{}, nil
	}
	cleaned := withRoots(*options.Project, filepath.Clean)
	if err := project.Validate(withRoots(cleaned, throughLinks)); err != nil {
		return generation{}, fmt.Errorf("engine: the output roots, read through the links they pass through: %w", err)
	}
	bound, err := emit.Configure(e.targets, cleaned, options.Targets)
	if err != nil {
		return generation{}, fmt.Errorf("engine: %w", err)
	}
	return generation{
		bound: bound, project: cleaned, projectFindings: findings,
		generates: true,
	}, nil
}

// cloneProjectFindings returns a copy of findings with every Related slice
// cleared. project.CheckReport has already held each entry's Related slice to
// length zero, so clearing it breaks any spare backing-array capacity the
// caller retains.
func cloneProjectFindings(findings []ir.Diagnostic) []ir.Diagnostic {
	cloned := slices.Clone(findings)
	for index := range cloned {
		cloned[index].Related = nil
	}
	return cloned
}

// generate judges result, the run's compile, and for a run naming targets
// generates them where that verdict, over the findings the compile and the
// passes left alone, did not fail it (docs/emitters/contract/registry.md): a
// run it fails is the compile it was, naming no rule unused that only
// generating could have met. A run it passes appends the project's report,
// the configure findings, what emit.Run reports and what planning each
// target's writes reports, in that order, and is judged once more over the
// whole list; only a run that verdict leaves passing keeps its Writes. The
// document keeps its own findings.
func (e *Engine) generate(ctx context.Context, result *Result, planValue plan) (*Result, error) {
	gated, err := planValue.judge(result)
	if err != nil || !planValue.generation.generates {
		return gated, err
	}
	if gated.Failed {
		gated.UnusedRules = unusedByTheCompile(gated.UnusedRules)
		return gated, nil
	}
	generated, err := emit.Run(ctx, planValue.generation.bound, gated.Document)
	if err != nil {
		return nil, fmt.Errorf("engine: generate: %w", err)
	}
	writes, planningFindings, err := planWrites(ctx, e.identity, planValue.generation.project, generated)
	if err != nil {
		return nil, err
	}
	gated.Diagnostics = slices.Concat(gated.Diagnostics, planValue.generation.projectFindings,
		planValue.generation.bound.Findings(), generated.Diagnostics, planningFindings)
	gated.Generations = generated.Generations
	judged, err := planValue.judge(gated)
	// Every finding joined since the first verdict was held to the severities the
	// IR declares by what reported it, so no input is known to reach an error
	// here; one that did would hold no Result to read.
	if err != nil || judged.Failed {
		return judged, err
	}
	judged.Writes = writes
	return judged, nil
}

// withRoots returns configured with each target's output passed through
// rewrite, its targets copied.
func withRoots(configured project.Project, rewrite func(root string) string) project.Project {
	rewritten := configured
	rewritten.Targets = maps.Clone(configured.Targets)
	for key, target := range rewritten.Targets {
		target.Output = rewrite(target.Output)
		rewritten.Targets[key] = target
	}
	return rewritten
}

// maxLinkHops bounds the links a root is read through: Linux follows 40 in one
// lookup and macOS 32, so a root that needs more is one no write reaches.
const maxLinkHops = 40

// throughLinks returns the clean absolute root read top down through each link
// it passes through, one whose target does not exist yet included, since once
// something makes the target the root is there. From the first name that does
// not exist, cannot be read or follows maxLinkHops links, the rest is taken as
// written. Each name is read by the path above it, so names that exist cost the
// square of the path's length, which the file system's path limit bounds;
// those that do not cost their own.
func throughLinks(root string) string {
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
		target, isLink, exists := readName(next)
		switch {
		case !exists || hops == maxLinkHops:
			return asWritten(next, pending)
		case isLink:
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

// readName reports what is at name: whether anything there can be read,
// and whether it is a link, with the path the link names.
func readName(name string) (target string, isLink, exists bool) {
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

// unusedByTheCompile returns the rules of unused whose code a compile that
// failed a run naming targets could have reported.
func unusedByTheCompile(unused []triage.Rule) []triage.Rule {
	var ofTheCompile []triage.Rule
	for _, rule := range unused {
		if !onlyGeneratingReports(rule.Code) {
			ofTheCompile = append(ofTheCompile, rule)
		}
	}
	return ofTheCompile
}

// onlyGeneratingReports reports whether code is one only a run's generation
// reports: every target and shared package reports under emitters/
// (docs/emitters/contract/emitter.md#the-codes-a-target-reports), and the
// engine under engine/, but for the codes it reports of a source it compiles.
func onlyGeneratingReports(code string) bool {
	switch code {
	case CodeUnrecognizedFormat, CodeNoCompilerForFormat:
		return false
	}
	return strings.HasPrefix(code, "emitters/") || strings.HasPrefix(code, "engine/")
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/engine/emit"
	"github.com/dexpace/morphic/engine/project"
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
	configured      emit.Configured
	project         project.Project
	projectFindings []ir.Diagnostic
	generates       bool
}

// prepareGeneration checks what a run's generation needs before the spec is
// read (docs/emitters/contract/registry.md): the project's report only beside
// a project, held to project.CheckReport and to the IR's rules for findings;
// targets only beside a project, each configured by emit.Configure, which
// validates the project; and a project naming no target validated alone, so a
// caller's malformed input is refused rather than ignored.
func (e *Engine) prepareGeneration(opts RunOptions) (generation, error) {
	if opts.Project == nil {
		switch {
		case len(opts.Targets) > 0:
			return generation{}, ErrTargetsWithoutProject
		case len(opts.ProjectFindings) > 0:
			return generation{}, errProjectFindingsWithoutProject
		}
		return generation{}, nil
	}
	if err := project.CheckReport(opts.ProjectFindings); err != nil {
		return generation{}, fmt.Errorf("engine: %w", err)
	}
	if violations := irverify.VerifyFindings(opts.ProjectFindings, nil); len(violations) > 0 {
		return generation{}, &VerifyError{Stage: "project report", Violations: violations, Findings: true}
	}
	if len(opts.Targets) == 0 {
		if err := project.Validate(*opts.Project); err != nil {
			return generation{}, fmt.Errorf("engine: %w", err)
		}
		return generation{}, nil
	}
	configured, err := emit.Configure(e.targets, *opts.Project, opts.Targets)
	if err != nil {
		return generation{}, fmt.Errorf("engine: %w", err)
	}
	return generation{
		configured: configured, project: *opts.Project, projectFindings: slices.Clone(opts.ProjectFindings),
		generates: true,
	}, nil
}

// generate judges res, the run's compile, and for a run naming targets
// generates them where that verdict, over the findings the compile and the
// passes left alone, did not fail it (docs/emitters/contract/registry.md): a
// run it fails is the compile it was, which stopped short of every finding its
// targets and its writes report, so it names no rule unused. A run it passes
// appends the project's report, the configure findings, what emit.Run reports
// and what planning each target's writes reports, in that order, and is judged
// once more over the whole list; only a run that verdict leaves passing keeps
// its Writes. The document keeps its own findings.
func (e *Engine) generate(ctx context.Context, res *Result, planValue plan) (*Result, error) {
	gated, err := planValue.judge(res)
	if err != nil || !planValue.generation.generates {
		return gated, err
	}
	if gated.Failed {
		gated.UnusedRules = nil
		return gated, nil
	}
	generated, err := emit.Run(ctx, planValue.generation.configured, gated.Document)
	if err != nil {
		return nil, fmt.Errorf("engine: generate: %w", err)
	}
	writes, planned, err := planWrites(ctx, e.identity, planValue.generation.project, generated)
	if err != nil {
		return nil, err
	}
	gated.Diagnostics = slices.Concat(gated.Diagnostics, planValue.generation.projectFindings,
		planValue.generation.configured.Findings(), generated.Diagnostics, planned)
	gated.Generations = generated.Generations
	judged, err := planValue.judge(gated)
	if err != nil || judged.Failed {
		return judged, err
	}
	judged.Writes = writes
	return judged, nil
}

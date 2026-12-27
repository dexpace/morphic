// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package generation

import (
	"context"
	"errors"
	"fmt"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// Result is what a run's targets generated from one document. It is safe for
// concurrent reads while its slices are not changed.
type Result struct {
	// Generations holds each target's generation, in byte order of key.
	Generations []emitters.TargetOutput
	// PlanDigest is the digest of the plan every target was handed.
	PlanDigest string
	// DocumentDigest is plan.DocumentDigest of the document.
	DocumentDigest string
	// Diagnostics holds the plan's diagnostics, then each generation's, in key
	// order.
	Diagnostics []ir.Diagnostic
}

// builder is plan.Build's shape, which run is handed so a test can build a
// plan Build never returns.
type builder func(*ir.Document, *irfacts.Index, plan.Policy) (*plan.Plan, []ir.Diagnostic)

// Run generates each target configured holds from document, which it does not
// write. It refuses a nil or done ctx, the zero ConfiguredTargets and a nil
// document; digests document, an error ending the run before any target; builds
// its facts and its plan once, handing the same to every target
// (docs/emitters/contract/emitter.md#who-computes-the-plan); and runs each
// target in key order through ConfiguredTarget.Generate, asking ctx first. Any
// error, a breach or ctx's, ends the run with no result.
func Run(ctx context.Context, configured ConfiguredTargets, document *ir.Document) (Result, error) {
	return run(ctx, configured, document, plan.Build)
}

// run is Run building the plan through build.
func run(ctx context.Context, configured ConfiguredTargets, document *ir.Document, build builder) (Result, error) {
	if ctx == nil {
		return Result{}, errors.New("generation: run: nil context")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if len(configured.targets) == 0 {
		return Result{}, errors.New("generation: run: the zero ConfiguredTargets names no target")
	}
	if document == nil {
		return Result{}, errors.New("generation: run: nil document")
	}
	// The digest is a second canonical encoding beside the one Build hashes for
	// the plan's digest, and a large part of what a run costs here before its
	// targets do. Plan carries no digest, since a member of its own would move
	// its JSON shape and every plan golden (#2138).
	digest, err := plan.DocumentDigest(document)
	if err != nil {
		return Result{}, fmt.Errorf("generation: run: %w", err)
	}
	facts := irfacts.New(document)
	built, diagnostics := build(document, facts, configured.policy)
	if built == nil {
		return Result{}, errors.New("generation: run: no plan was built of the document")
	}
	// A document that digests has canonical JSON, so its plan has a digest.
	if built.Digest == "" {
		return Result{}, errors.New("generation: run: the plan of a document that digests has no digest")
	}

	input := emitters.Input{Doc: document, Facts: facts, Plan: built}
	generations := make([]emitters.TargetOutput, 0, len(configured.targets))
	for _, target := range configured.targets {
		if err = ctx.Err(); err != nil {
			return Result{}, err
		}
		generation, generateErr := target.Generate(ctx, input)
		if generateErr != nil {
			return Result{}, generateErr
		}
		generations = append(generations, generation)
		diagnostics = append(diagnostics, generation.Diagnostics...)
	}
	return Result{Generations: generations, PlanDigest: built.Digest, DocumentDigest: digest, Diagnostics: diagnostics}, nil
}

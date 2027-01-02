// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/panicguard"
	"github.com/dexpace/morphic/pathfold"
)

// TargetOutput is one target's output, held to the contract
// (docs/emitters/contract/emitter.md#the-checked-calls): the key and the
// configuration of the ConfiguredTarget that generated it, and the artifacts
// and findings its generator returned, copied once and checked. The caller owns
// every byte of it.
type TargetOutput struct {
	// Target is the key the generating target is registered under.
	Target TargetKey
	// Configuration is what the generator was configured with, as the
	// manifest records it.
	Configuration Configuration
	// Artifacts are the files the generation holds, in the order returned.
	Artifacts []Artifact
	// Diagnostics are the findings the generation reports, in the order said.
	Diagnostics []ir.Diagnostic
}

// Generate runs c's generator on input behind a barrier and holds what it
// returns to the contract (docs/emitters/contract/emitter.md#the-checked-calls).
// The zero ConfiguredTarget, a nil ctx and an input missing its document, facts
// or plan are caller mistakes. A ctx done before the call yields ctx's error as
// it is, the target not called. A panic in the target is a breach wrapping
// ErrContract, even where ctx is done; otherwise a ctx done once it returns
// yields ctx's error, its output dropped unjudged, and an output breaking a
// duty is a breach. Whatever fails, the TargetOutput is zero.
func (c ConfiguredTarget) Generate(ctx context.Context, input Input) (TargetOutput, error) {
	if c.generator == nil {
		return TargetOutput{}, errors.New("emitters: generate: the zero ConfiguredTarget names no target")
	}
	if ctx == nil {
		return TargetOutput{}, fmt.Errorf("emitters: generate %s: nil context", c.key)
	}
	if err := checkInput(input); err != nil {
		return TargetOutput{}, fmt.Errorf("emitters: generate %s: %w", c.key, err)
	}
	if err := ctx.Err(); err != nil {
		return TargetOutput{}, err
	}

	// The IR is read-only to a target, but nothing stops one writing it, so
	// the source table its findings are read against is copied before it
	// runs: a target appending a source, or rewriting one as an overlay,
	// cannot widen which sources its findings may name. An entry holds
	// strings alone, so the copy shares nothing a target can write.
	sources := slices.Clone(input.Doc.Sources)
	var output Output
	if caught := panicguard.Catch(func() { output = c.generator.Generate(ctx, input) }); caught != nil {
		return TargetOutput{}, contractf("emitters: generate %s: Generate: %w", c.key, caught)
	}
	if err := ctx.Err(); err != nil {
		return TargetOutput{}, err
	}
	// The target may keep what it returned and change it later, so the output
	// is copied before any check reads it, and the copy is what is checked and
	// returned.
	output = copyOutput(output)
	if err := checkOutput(c.key, output, sources); err != nil {
		return TargetOutput{}, contractf("emitters: generate %s: %w", c.key, err)
	}
	return TargetOutput{
		Target: c.key, Configuration: c.configuration,
		Artifacts: output.Artifacts, Diagnostics: output.Diagnostics,
	}, nil
}

// checkInput returns nil for an input holding the document, the facts and
// the plan, the three the engine computes before any target runs, and
// otherwise an error naming the first that is nil.
func checkInput(input Input) error {
	if input.Doc == nil {
		return errors.New("input has a nil Doc")
	}
	if input.Facts == nil {
		return errors.New("input has a nil Facts")
	}
	if input.Plan == nil {
		return errors.New("input has a nil Plan")
	}
	return nil
}

// copyOutput returns a deep copy of output: its artifacts, each Content copied
// too, and its findings, each Related list copied too. A target may keep what
// it returned and change it later, and what Generate checked must be what its
// caller holds.
func copyOutput(output Output) Output {
	artifacts := slices.Clone(output.Artifacts)
	for index := range artifacts {
		artifacts[index].Content = bytes.Clone(artifacts[index].Content)
	}
	return Output{Artifacts: artifacts, Diagnostics: copyDiagnostics(output.Diagnostics)}
}

// checkOutput returns nil for output the target keyed key may return from a
// generation over a document whose source table is sources, and otherwise an
// error naming a duty it breaks, which Generate reports as the target's
// breach (docs/emitters/contract/emitter.md#the-checked-calls). Every
// artifact's path is checked first, then every artifact's header, then the
// findings, then whether the output says what it wrote or why it wrote
// nothing, each check returning the first breach it finds, so an output
// breaking several duties names the same one on every run.
func checkOutput(key TargetKey, output Output, sources []ir.SourceInfo) error {
	if err := ValidateArtifacts(output.Artifacts); err != nil {
		return err
	}
	if err := validateDiagnostics(key, output.Diagnostics, sources); err != nil {
		return err
	}
	return checkNoArtifacts(key, output)
}

// ValidateArtifacts returns nil for artifacts ConfiguredTarget.Generate admits:
// each path one the emit rules admit, in byte order, no two folding alike and
// none beneath a file (docs/emitters/emit/rules.md), and each header at its
// placement. Otherwise it returns an error naming the first artifact to break
// a rule.
func ValidateArtifacts(artifacts []Artifact) error {
	if err := checkPaths(artifacts, pathfold.Fold); err != nil {
		return err
	}
	return checkHeaders(artifacts)
}

// ValidateGeneration returns nil for a target output whose target,
// configuration and artifacts are ones ConfiguredTarget.Generate returns: a key
// TargetKey.Validate admits, a version of 1 or later beside a canonical form,
// what ValidateArtifacts admits, and findings that follow the no-artifacts
// contract as checkNoArtifacts holds Generate's to it, without which an SDK a
// target forgot to write would read as one with nothing left in it. Otherwise
// it returns an error naming the rule broken. A caller holds a TargetOutput it
// did not get from Generate here; its findings are held to that contract alone.
func ValidateGeneration(generation TargetOutput) error {
	if err := generation.Target.Validate(); err != nil {
		return fmt.Errorf("target key: %w", err)
	}
	if err := checkConfiguration(generation.Configuration); err != nil {
		return err
	}
	if err := ValidateArtifacts(generation.Artifacts); err != nil {
		return err
	}
	return checkNoArtifacts(generation.Target, Output{Artifacts: generation.Artifacts, Diagnostics: generation.Diagnostics})
}

// checkNoArtifacts returns nil for output of the target keyed key that follows
// the no-artifacts contract (docs/emitters/emit/rules.md): beside an artifact,
// no finding is coded emitters/<key>/no-artifacts; with none, each finding so
// coded is a warning, and an error or such a warning says why. Otherwise it
// returns an error naming the rule broken.
func checkNoArtifacts(key TargetKey, output Output) error {
	if len(output.Artifacts) > 0 {
		return refuseNoArtifacts(key, output.Diagnostics, "a generation wrote an artifact")
	}
	code := noArtifactsCode(key)
	warned := false
	for index, diag := range output.Diagnostics {
		if diag.Code != code {
			continue
		}
		if diag.Severity != ir.SeverityWarning {
			return fmt.Errorf("diagnostic %d is coded %s at %s, where that code is a warning", index, code, diag.Severity)
		}
		warned = true
	}
	if !warned && !ir.HasError(output.Diagnostics) {
		return fmt.Errorf("no artifact was written, and neither an error nor a warning coded %s says why", code)
	}
	return nil
}

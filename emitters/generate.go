// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/dexpace/morphic/barrier"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathfold"
)

// Generation is one target's output, held to the contract
// (docs/emitters/contract/emitter.md#the-checked-calls): the key and the
// configuration of the Bound that generated it, and the artifacts and
// findings its generator returned, copied once and checked. The caller owns
// every byte of it.
type Generation struct {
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

// Generate runs b's generator on input behind a barrier and holds what it
// returns to the contract (docs/emitters/contract/emitter.md#the-checked-calls).
// The zero Bound, a nil ctx and an input missing its document, facts or plan
// are caller mistakes. A ctx done before the call yields ctx's error as it is,
// the target not called. A panic in the target is a breach wrapping
// ErrContract, even where ctx is done; otherwise a ctx done once it returns
// yields ctx's error, its output dropped unjudged, and an output breaking a
// duty is a breach. Whatever fails, the Generation is zero.
func (b Bound) Generate(ctx context.Context, input EmitterInput) (Generation, error) {
	if b.generator == nil {
		return Generation{}, errors.New("emitters: generate: the zero Bound names no target")
	}
	if ctx == nil {
		return Generation{}, fmt.Errorf("emitters: generate %s: nil context", b.key)
	}
	if err := checkInput(input); err != nil {
		return Generation{}, fmt.Errorf("emitters: generate %s: %w", b.key, err)
	}
	if err := ctx.Err(); err != nil {
		return Generation{}, err
	}

	// The IR is read-only to a target, but nothing stops one writing it, so
	// the source table its findings are read against is copied before it
	// runs: a target appending a source, or rewriting one as an overlay,
	// cannot widen which sources its findings may name. An entry holds
	// strings alone, so the copy shares nothing a target can write.
	sources := slices.Clone(input.Doc.Sources)
	var output EmitterOutput
	if caught := barrier.Catch(func() { output = b.generator.Generate(ctx, input) }); caught != nil {
		return Generation{}, contractf("emitters: generate %s: Generate: %w", b.key, caught)
	}
	if err := ctx.Err(); err != nil {
		return Generation{}, err
	}
	// The target may keep what it returned and change it later, so the output
	// is copied before any check reads it, and the copy is what is checked and
	// returned.
	output = copyOutput(output)
	if err := checkOutput(b.key, output, sources); err != nil {
		return Generation{}, contractf("emitters: generate %s: %w", b.key, err)
	}
	return Generation{
		Target: b.key, Configuration: b.configuration,
		Artifacts: output.Artifacts, Diagnostics: output.Diagnostics,
	}, nil
}

// checkInput returns nil for an input holding the document, the facts and
// the plan, the three the engine computes before any target runs, and
// otherwise an error naming the first that is nil.
func checkInput(input EmitterInput) error {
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
func copyOutput(output EmitterOutput) EmitterOutput {
	artifacts := slices.Clone(output.Artifacts)
	for index := range artifacts {
		artifacts[index].Content = bytes.Clone(artifacts[index].Content)
	}
	return EmitterOutput{Artifacts: artifacts, Diagnostics: copyDiagnostics(output.Diagnostics)}
}

// checkOutput returns nil for output the target keyed key may return from a
// generation over a document whose source table is sources, and otherwise an
// error naming a duty it breaks, which Generate reports as the target's
// breach (docs/emitters/contract/emitter.md#the-checked-calls). Every
// artifact's path is checked first, then every artifact's header, then the
// findings, then whether the output says what it wrote or why it wrote
// nothing, each check returning the first breach it finds, so an output
// breaking several duties names the same one on every run.
func checkOutput(key TargetKey, output EmitterOutput, sources []ir.SourceInfo) error {
	if err := CheckArtifacts(output.Artifacts); err != nil {
		return err
	}
	if err := checkFindings(key, output.Diagnostics, sources); err != nil {
		return err
	}
	return checkNoArtifacts(key, output)
}

// CheckArtifacts returns nil for artifacts Bound.Generate admits: each path
// one the emit rules admit, in byte order, no two folding alike and none
// beneath a file (docs/emitters/emit/rules.md), and each header at its
// placement. Otherwise it returns an error naming the first artifact to break
// a rule.
func CheckArtifacts(artifacts []Artifact) error {
	if err := checkPaths(artifacts, pathfold.Fold); err != nil {
		return err
	}
	return checkHeaders(artifacts)
}

// CheckGeneration returns nil for a generation whose target, configuration and
// artifacts are ones Bound.Generate returns: a key TargetKey.Validate admits, a
// version of 1 or later beside a canonical form, what CheckArtifacts admits, and
// findings that agree on whether there is an artifact: with none, one says why,
// or an SDK a target forgot to write would read as one with nothing left in it,
// and beside one, none is coded emitters/<key>/no-artifacts. Otherwise it returns
// an error naming the rule broken. A caller holds a Generation it did not get
// from Generate here; its findings are read for no other rule.
func CheckGeneration(generation Generation) error {
	if err := generation.Target.Validate(); err != nil {
		return fmt.Errorf("target key: %w", err)
	}
	if err := checkConfiguration(generation.Configuration); err != nil {
		return err
	}
	if err := CheckArtifacts(generation.Artifacts); err != nil {
		return err
	}
	return checkNoArtifacts(generation.Target, EmitterOutput{Artifacts: generation.Artifacts, Diagnostics: generation.Diagnostics})
}

// checkNoArtifacts returns nil for output of the target keyed key that follows
// the no-artifacts contract (docs/emitters/emit/rules.md): beside an artifact,
// no finding is coded emitters/<key>/no-artifacts; with none, each finding so
// coded is a warning, and an error or such a warning says why. Otherwise it
// returns an error naming the rule broken.
func checkNoArtifacts(key TargetKey, output EmitterOutput) error {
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

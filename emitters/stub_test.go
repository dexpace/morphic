// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irverify"
)

// emptySHA256 is the SHA-256 of zero bytes in lowercase hex, a digest of the
// shape every SourceInfo.Hash has.
const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// stubEmitter is a target answering what a test sets, configuring as its
// generator, diagnostics and err say. It panics in the method panicIn names,
// counts each read of its key and capabilities into the counter a test hands
// it, and records the configuration it receives where a test hands a place.
type stubEmitter struct {
	generator         emitters.Generator
	err               error
	capabilities      emitters.Capabilities
	targetCalls       *int
	capabilitiesCalls *int
	received          *[]byte
	target            emitters.TargetKey
	panicIn           string
	diagnostics       []ir.Diagnostic
}

// Target counts the read, then panics or answers the key set.
func (s stubEmitter) Target() emitters.TargetKey {
	countCall(s.targetCalls)
	if s.panicIn == "Target" {
		panic("stub panics in Target")
	}
	return s.target
}

// Capabilities counts the read, then panics or answers the capabilities set.
func (s stubEmitter) Capabilities() emitters.Capabilities {
	countCall(s.capabilitiesCalls)
	if s.panicIn == "Capabilities" {
		panic("stub panics in Capabilities")
	}
	return s.capabilities
}

// Configure records raw, then panics or returns the generator, the findings
// and the error set.
func (s stubEmitter) Configure(raw []byte) (emitters.Generator, []ir.Diagnostic, error) {
	if s.received != nil {
		*s.received = raw
	}
	if s.panicIn == "Configure" {
		panic("stub panics in Configure")
	}
	return s.generator, s.diagnostics, s.err
}

// stubGenerator is a generator answering the configuration a test sets,
// unless panicIn names Configuration, where it panics. It generates by calling
// generate where a test sets it, and otherwise by returning output.
type stubGenerator struct {
	generate      func(context.Context, emitters.EmitterInput) emitters.EmitterOutput
	configuration emitters.Configuration
	panicIn       string
	output        emitters.EmitterOutput
}

// Configuration panics, or answers the configuration set.
func (s stubGenerator) Configuration() emitters.Configuration {
	if s.panicIn == "Configuration" {
		panic("stub panics in Configuration")
	}
	return s.configuration
}

// Generate calls the generate set, or returns the output set, which the test
// still holds and may change once Generate has returned.
func (s stubGenerator) Generate(ctx context.Context, input emitters.EmitterInput) emitters.EmitterOutput {
	if s.generate != nil {
		return s.generate(ctx, input)
	}
	return s.output
}

// countCall adds one to counter, where a test handed one.
func countCall(counter *int) {
	if counter != nil {
		*counter++
	}
}

// registryOf returns a new registry holding each of targets, failing the test
// where it refuses one.
func registryOf(t *testing.T, targets ...emitters.Emitter) *emitters.Registry {
	t.Helper()
	registry := emitters.NewRegistry()
	for _, target := range targets {
		require.NoError(t, registry.Register(target))
	}
	return registry
}

// oneSourceDocument returns a fresh document irverify finds whole: compiled
// from one source and holding one service, so a finding at source 0 is in
// range and one at source 1 is not.
func oneSourceDocument() *ir.Document {
	return &ir.Document{
		IRVersion: ir.IRVersion,
		Sources:   []ir.SourceInfo{{Format: "openapi@3.1", Path: "pets.yaml", Hash: emptySHA256}},
		Services:  []ir.Service{{ID: "service/pets/pets", Name: ir.Naming{Source: "pets", Canonical: "pets"}}},
		IDSpaces:  map[string][]string{ir.IDKindService: {"pets"}},
	}
}

// inputOf returns the input the engine hands every target for doc: the facts
// it implies and the plan built from them, each computed once. It fails the
// test where irverify finds doc malformed or the plan reports a finding, so a
// row's input breaks nothing the row does not say.
func inputOf(t *testing.T, doc *ir.Document) emitters.EmitterInput {
	t.Helper()
	require.Empty(t, irverify.Verify(doc), "the test document is malformed")
	return plannedInput(t, doc)
}

// plannedInput returns the input for doc, with the facts it implies and the
// plan built from them, failing the test where the plan reports a finding. It
// leaves doc unverified, for its caller to hold to what irverify finds.
func plannedInput(t *testing.T, doc *ir.Document) emitters.EmitterInput {
	t.Helper()
	facts := irfacts.New(doc)
	built, diags := plan.Build(doc, facts, plan.Policy{})
	require.Empty(t, diags, "the plan reports a finding")
	return emitters.EmitterInput{Doc: doc, Facts: facts, Plan: built}
}

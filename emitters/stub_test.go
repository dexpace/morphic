// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/ir"
)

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

// stubGenerator is a generator answering the configuration a test sets. It
// panics in the method panicIn names.
type stubGenerator struct {
	configuration emitters.Configuration
	panicIn       string
}

// Configuration panics, or answers the configuration set.
func (s stubGenerator) Configuration() emitters.Configuration {
	if s.panicIn == "Configuration" {
		panic("stub panics in Configuration")
	}
	return s.configuration
}

// Generate returns no artifact and no finding.
func (stubGenerator) Generate(context.Context, emitters.EmitterInput) emitters.EmitterOutput {
	return emitters.EmitterOutput{}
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

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/ir"
)

// stubEmitter is a target answering what a test sets. It panics in the method
// panicIn names, and counts each read of its key and capabilities into the
// counter a test hands it.
type stubEmitter struct {
	capabilities      emitters.Capabilities
	targetCalls       *int
	capabilitiesCalls *int
	target            emitters.TargetKey
	panicIn           string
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

// Configure returns no generator, no findings and no error.
func (stubEmitter) Configure([]byte) (emitters.Generator, []ir.Diagnostic, error) {
	return nil, nil, nil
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

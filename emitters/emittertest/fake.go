// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emittertest

import (
	"context"
	"testing"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/ir"
)

// defaultKey is the key a Fake stating none is registered under.
const defaultKey emitters.TargetKey = "fake"

// Fake is a target whose configuration and generation are what a test hands
// it (docs/emitters/contract/emitter.md). Its zero value is a stable target
// keyed "fake" that configures at version 1 with the options {} and generates
// nothing, saying so.
type Fake struct {
	// Key is the key the target is registered under, "" being "fake".
	Key emitters.TargetKey
	// Capabilities is what the target declares, a zero Lifecycle being
	// stable.
	Capabilities emitters.Capabilities
	// Configure decodes the configuration a run hands the target into what its
	// generator reports, with the upgrade report. Nil configures every raw at
	// version 1 with the canonical options {}, reporting nothing.
	Configure func(raw []byte) (emitters.Configuration, []ir.Diagnostic, error)
	// Generate is the generation. Nil returns no artifact and the warning
	// emitters/<key>/no-artifacts, which says why.
	Generate func(ctx context.Context, input emitters.EmitterInput) emitters.EmitterOutput
}

// Emitter returns f as a target the registry registers. It reads f's fields
// when called and copies them, so a change to f afterwards reaches neither the
// target nor a generator it configured.
func (f Fake) Emitter() emitters.Emitter {
	if f.Key == "" {
		f.Key = defaultKey
	}
	if f.Capabilities.Lifecycle == "" {
		f.Capabilities.Lifecycle = emitters.LifecycleStable
	}
	return fakeEmitter{fake: f}
}

// fakeEmitter is a Fake whose key and lifecycle are filled.
type fakeEmitter struct {
	fake Fake
}

// Target returns the key the fake is registered under.
func (e fakeEmitter) Target() emitters.TargetKey { return e.fake.Key }

// Capabilities returns what the fake declares.
func (e fakeEmitter) Capabilities() emitters.Capabilities { return e.fake.Capabilities }

// Configure returns a generator reporting the configuration the fake's
// Configure decodes raw into, with its findings, or, where it refuses raw,
// no generator, its findings and its error, as it returned them.
func (e fakeEmitter) Configure(raw []byte) (emitters.Generator, []ir.Diagnostic, error) {
	configure := e.fake.Configure
	if configure == nil {
		configure = configureVersionOne
	}
	configuration, diags, err := configure(raw)
	if err != nil {
		return nil, diags, err
	}
	return fakeGenerator{key: e.fake.Key, configuration: configuration, generate: e.fake.Generate}, diags, nil
}

// configureVersionOne is a nil Configure: every raw configures at version 1
// with the canonical options {}, and nothing is reported.
func configureVersionOne([]byte) (emitters.Configuration, []ir.Diagnostic, error) {
	return emitters.Configuration{Version: 1, Canonical: "{}"}, nil, nil
}

// fakeGenerator is a fake configured: immutable, as the contract asks, since
// it holds only values and the function the test handed.
type fakeGenerator struct {
	generate      func(context.Context, emitters.EmitterInput) emitters.EmitterOutput
	key           emitters.TargetKey
	configuration emitters.Configuration
}

// Configuration returns what the fake's Configure decoded.
func (g fakeGenerator) Configuration() emitters.Configuration { return g.configuration }

// Generate returns what the fake's Generate returns for input, or, where it
// is nil, no artifact and the warning saying so.
func (g fakeGenerator) Generate(ctx context.Context, input emitters.EmitterInput) emitters.EmitterOutput {
	if g.generate != nil {
		return g.generate(ctx, input)
	}
	return emitters.EmitterOutput{Diagnostics: []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityWarning,
		"emitters/"+string(g.key)+"/no-artifacts", "the fake target was handed no Generate, so it writes nothing",
		ir.Provenance{Source: ir.NoSource})}}
}

// fataler is the part of testing.TB that Bind fails through, so a recording
// double reaches its failure branches.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

// Bind registers fake in a registry of its own and configures it with raw
// through Registry.Configure, the checked call, failing t where either refuses.
// It returns the Bound and drops the findings configuring reports; a test
// reading them calls Registry.Configure itself.
func Bind(t testing.TB, fake Fake, raw []byte) emitters.Bound {
	t.Helper()
	return bind(t, fake, raw)
}

// bind is Bind against the fataler surface.
func bind(t fataler, fake Fake, raw []byte) emitters.Bound {
	t.Helper()
	target := fake.Emitter()
	registry := emitters.NewRegistry()
	if err := registry.Register(target); err != nil {
		t.Fatalf("emittertest: bind: %v", err)
	}
	bound, _, err := registry.Configure(target.Target(), raw)
	if err != nil {
		t.Fatalf("emittertest: bind: %v", err)
	}
	return bound
}

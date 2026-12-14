// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/barrier"
	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/ir"
)

// boundOf returns the Bound of a stable target keyed go whose Configure
// returns generator, failing the test where Configure refuses it.
func boundOf(t *testing.T, generator stubGenerator) emitters.Bound {
	t.Helper()
	registry := registryOf(t, stubEmitter{target: "go", capabilities: stable, generator: generator})
	bound, diags, err := registry.Configure("go", []byte(emptyObject))
	require.NoError(t, err)
	require.Empty(t, diags)
	return bound
}

// panicsInGenerate is a generator's Generate that panics, so a row reaching
// the target fails as a breach.
func panicsInGenerate(context.Context, emitters.EmitterInput) emitters.EmitterOutput {
	panic("stub panics in Generate")
}

// warningAtTheSource returns a warning of the target keyed go at source 0,
// the one source oneSourceDocument holds: a finding a generation may report.
func warningAtTheSource() ir.Diagnostic {
	return ir.Diagnostic{
		Severity: ir.SeverityWarning, Code: "emitters/go/unsupported", Message: "stub finding",
		Provenance: ir.Provenance{Source: 0},
	}
}

// petOutput returns a fresh output every duty of a generation admits: one
// artifact, and a warning at source 0 with one related entry.
func petOutput() emitters.EmitterOutput {
	diag := warningAtTheSource()
	diag.Related = []ir.Related{relatedEntry()}
	return emitters.EmitterOutput{
		Artifacts:   []emitters.Artifact{{Path: "pets/pet.json", Content: []byte(`{"name":"pet"}`), Header: emitters.HeaderNone}},
		Diagnostics: []ir.Diagnostic{diag},
	}
}

// outputBreakingEveryDuty returns an output each duty of a generation
// refuses: paths out of order and one not clean, headers outside the
// placements, a finding at a severity the IR does not declare, coded outside
// the target's namespaces, not UTF-8 and at a source past the document's table, and one
// saying nothing was written beside artifacts.
func outputBreakingEveryDuty() emitters.EmitterOutput {
	return emitters.EmitterOutput{
		Artifacts: []emitters.Artifact{{Path: "b", Header: "top"}, {Path: "a//c", Header: ""}},
		Diagnostics: []ir.Diagnostic{
			{Severity: "fatal", Code: "openapi/x", Message: "\xff", Provenance: ir.Provenance{Source: 7}},
			{Severity: ir.SeverityWarning, Code: "emitters/go/no-artifacts", Message: "stub wrote nothing",
				Provenance: ir.Provenance{Source: ir.NoSource}},
		},
	}
}

// assertBreach asserts err is a breach of the target keyed go while
// generating, holding each of words and at most maxBreachLength bytes long,
// and that the generation beside it is zero: what a target returned beside a
// breach reaches no caller.
func assertBreach(t *testing.T, generation emitters.Generation, err error, words ...string) {
	t.Helper()
	require.ErrorIs(t, err, emitters.ErrContract)
	assert.Contains(t, err.Error(), "emitters: generate go: ")
	assert.LessOrEqual(t, len(err.Error()), maxBreachLength, "the breach quotes the target's text unbounded")
	for _, word := range words {
		assert.Contains(t, err.Error(), word)
	}
	assert.Zero(t, generation)
}

// TestGenerate_RefusesItsCallersMistake holds Generate to a plain error,
// wrapping no ErrContract, and a zero Generation for each mistake a caller
// can make: the zero Bound, a nil context, and an input whose document, facts
// or plan is nil. Each two adjacent mistakes report the earlier, and a
// mistake beside a context already done reports the mistake. The target
// panics, so a row reaching it fails as a breach.
func TestGenerate_RefusesItsCallersMistake(t *testing.T) {
	t.Parallel()
	bound := boundOf(t, stubGenerator{configuration: firstVersion, generate: panicsInGenerate})
	var noContext context.Context
	done, cancel := context.WithCancel(t.Context())
	cancel()
	const (
		zeroBoundMessage  = "emitters: generate: the zero Bound names no target"
		nilContextMessage = "emitters: generate go: nil context"
		nilDocMessage     = "emitters: generate go: input has a nil Doc"
		nilFactsMessage   = "emitters: generate go: input has a nil Facts"
		nilPlanMessage    = "emitters: generate go: input has a nil Plan"
	)
	noDoc := func(input *emitters.EmitterInput) { input.Doc = nil }
	noFacts := func(input *emitters.EmitterInput) { input.Facts = nil }
	noPlan := func(input *emitters.EmitterInput) { input.Plan = nil }
	tests := []struct {
		bound       emitters.Bound
		name        string
		want        string
		changes     []func(*emitters.EmitterInput)
		nilContext  bool
		doneContext bool
	}{
		{name: "the zero Bound", want: zeroBoundMessage},
		{name: "the zero Bound and a nil context", nilContext: true, want: zeroBoundMessage},
		{name: "a nil context", bound: bound, nilContext: true, want: nilContextMessage},
		{name: "a nil context and a nil Doc", bound: bound, nilContext: true, want: nilContextMessage,
			changes: []func(*emitters.EmitterInput){noDoc}},
		{name: "a nil Doc", bound: bound, want: nilDocMessage, changes: []func(*emitters.EmitterInput){noDoc}},
		{name: "a nil Doc and nil Facts", bound: bound, want: nilDocMessage,
			changes: []func(*emitters.EmitterInput){noDoc, noFacts}},
		{name: "nil Facts", bound: bound, want: nilFactsMessage, changes: []func(*emitters.EmitterInput){noFacts}},
		{name: "nil Facts and a nil Plan", bound: bound, want: nilFactsMessage,
			changes: []func(*emitters.EmitterInput){noFacts, noPlan}},
		{name: "a nil Plan", bound: bound, want: nilPlanMessage, changes: []func(*emitters.EmitterInput){noPlan}},
		{name: "a nil Plan and a context already done", bound: bound, doneContext: true, want: nilPlanMessage,
			changes: []func(*emitters.EmitterInput){noPlan}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			if tc.nilContext {
				ctx = noContext
			}
			if tc.doneContext {
				ctx = done
			}
			input := inputOf(t, oneSourceDocument())
			for _, change := range tc.changes {
				change(&input)
			}

			generation, err := tc.bound.Generate(ctx, input)

			require.Error(t, err)
			assert.NotErrorIs(t, err, emitters.ErrContract)
			assert.Equal(t, tc.want, err.Error())
			assert.Zero(t, generation)
		})
	}
}

// TestGenerate_ReturnsTheContextsErrorUnjudged holds a context done before
// the call to its error, with the target never called, and one done during
// the call to its error too, though the target returned an output every duty
// refuses: a generator cut short may have stopped anywhere, so nothing it
// returned is judged or kept. The error comes back as the context gave it,
// neither wrapped nor a breach.
func TestGenerate_ReturnsTheContextsErrorUnjudged(t *testing.T) {
	t.Parallel()
	tests := []struct {
		want         error
		name         string
		pastDeadline bool
		cancelBefore bool
		cancelDuring bool
	}{
		{name: "canceled before the call", want: context.Canceled, cancelBefore: true},
		{name: "past its deadline before the call", want: context.DeadlineExceeded, pastDeadline: true},
		{name: "canceled during the call", want: context.Canceled, cancelDuring: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var (
				ctx    context.Context
				cancel context.CancelFunc
			)
			if tc.pastDeadline {
				ctx, cancel = context.WithDeadline(t.Context(), time.Unix(0, 0))
			} else {
				ctx, cancel = context.WithCancel(t.Context())
			}
			t.Cleanup(cancel)
			if tc.cancelBefore {
				cancel()
			}
			var called bool
			generate := func(context.Context, emitters.EmitterInput) emitters.EmitterOutput {
				called = true
				if tc.cancelDuring {
					cancel()
				}
				return outputBreakingEveryDuty()
			}
			bound := boundOf(t, stubGenerator{configuration: firstVersion, generate: generate})

			generation, err := bound.Generate(ctx, inputOf(t, oneSourceDocument()))

			require.ErrorIs(t, err, tc.want)
			assert.Equal(t, tc.want.Error(), err.Error(), "the context's error came back wrapped")
			assert.NotErrorIs(t, err, emitters.ErrContract)
			assert.Zero(t, generation)
			assert.Equal(t, tc.cancelDuring, called, "whether the target was called")
		})
	}
}

// TestGenerate_RefusesAPanic holds a panic in the target's Generate to a
// breach naming the call and wrapping the panic, with a zero Generation, even
// where the target made the context done before panicking: a panic is the
// target's bug whatever the context says.
func TestGenerate_RefusesAPanic(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		cancels bool
	}{
		{name: "a panic"},
		{name: "a panic once the context is done", cancels: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			generate := func(ctx context.Context, input emitters.EmitterInput) emitters.EmitterOutput {
				if tc.cancels {
					cancel()
				}
				return panicsInGenerate(ctx, input)
			}
			bound := boundOf(t, stubGenerator{configuration: firstVersion, generate: generate})

			generation, err := bound.Generate(ctx, inputOf(t, oneSourceDocument()))

			if tc.cancels {
				require.ErrorIs(t, ctx.Err(), context.Canceled, "the row's context is not done")
			}
			assertBreach(t, generation, err, "emitters: generate go: Generate: ", "stub panics in Generate")
			assert.NotErrorIs(t, err, context.Canceled)
			var panicErr *barrier.PanicError
			require.ErrorAs(t, err, &panicErr, "the breach does not wrap the panic")
			assert.Equal(t, "stub panics in Generate", panicErr.Value())
		})
	}
}

// TestGenerate_ReturnsACopy holds the Generation apart from what the target
// returned: a target keeping its output and changing it once Generate has
// returned, an artifact's path and content and a finding's message and
// related entry among it, changes nothing the caller holds. What was checked
// is what is returned (docs/emitters/contract/emitter.md#the-checked-calls).
func TestGenerate_ReturnsACopy(t *testing.T) {
	t.Parallel()
	said := petOutput()
	bound := boundOf(t, stubGenerator{configuration: firstVersion, output: said})

	generation, err := bound.Generate(t.Context(), inputOf(t, oneSourceDocument()))
	require.NoError(t, err)
	said.Artifacts[0].Path = "changed.json"
	said.Artifacts[0].Content[0] = '['
	said.Diagnostics[0].Message = "changed once Generate returned"
	said.Diagnostics[0].Related[0].Role = ir.RelatedDecided
	said.Diagnostics[0].Related[0].Provenance = ir.Provenance{Source: 0, Node: "changed"}

	want := petOutput()
	assert.Empty(t, cmp.Diff(want.Artifacts, generation.Artifacts), "an artifact changed under the caller")
	assert.Empty(t, cmp.Diff(want.Diagnostics, generation.Diagnostics), "a finding changed under the caller")
}

// TestGenerate_ReturnsWhatTheTargetSaid holds the Generation of an output
// every duty admits to that output, under the key and the configuration the
// Bound holds, and the target to the context and the input its caller passed.
func TestGenerate_ReturnsWhatTheTargetSaid(t *testing.T) {
	t.Parallel()
	configuration := emitters.Configuration{Version: 2, Canonical: `{"package":"pets"}`}
	ctx := t.Context()
	input := inputOf(t, oneSourceDocument())
	var handedTheCallersContext bool
	var received emitters.EmitterInput
	generate := func(receivedContext context.Context, receivedInput emitters.EmitterInput) emitters.EmitterOutput {
		handedTheCallersContext, received = receivedContext == ctx, receivedInput
		return petOutput()
	}
	bound := boundOf(t, stubGenerator{configuration: configuration, generate: generate})

	generation, err := bound.Generate(ctx, input)

	require.NoError(t, err)
	said := petOutput()
	want := emitters.Generation{
		Target: "go", Configuration: configuration, Artifacts: said.Artifacts, Diagnostics: said.Diagnostics,
	}
	assert.Empty(t, cmp.Diff(want, generation))
	assert.True(t, handedTheCallersContext, "the target was handed another context")
	assert.Same(t, input.Doc, received.Doc, "the target was handed another document")
	assert.Same(t, input.Facts, received.Facts, "the target was handed other facts")
	assert.Same(t, input.Plan, received.Plan, "the target was handed another plan")
}

// TestGenerate_RefusesABreachOfTheFindings holds each finding a generation
// returns to irverify against the document's sources and to the namespaces
// the target may report: a breach naming the finding and the rule, with a
// zero Generation. The finding under test follows one every duty admits, so
// a check reading only the first finding admits it.
func TestGenerate_RefusesABreachOfTheFindings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		change func(*ir.Diagnostic)
		name   string
		words  string
	}{
		{name: "a code of another format", change: func(diag *ir.Diagnostic) { diag.Code = "openapi/x" },
			words: `diagnostic 1: code "openapi/x" is in neither emitters/go/ nor emitters/naming/`},
		{name: "a code naming two segments", change: func(diag *ir.Diagnostic) { diag.Code = "emitters/go/a/b" },
			words: `diagnostic 1: code "emitters/go/a/b": segment "a/b" holds "/"`},
		{name: "a severity the IR does not declare", change: func(diag *ir.Diagnostic) { diag.Severity = "fatal" },
			words: "finding breaks ir/unknown-severity at findings[1].Severity"},
		{name: "a provenance at source 1, past the table", change: func(diag *ir.Diagnostic) { diag.Provenance.Source = 1 },
			words: "finding breaks ir/provenance-source-out-of-range at findings[1].Provenance"},
		{name: "a related entry at source 1, past the table",
			change: withRelated(func(related *ir.Related) { related.Provenance.Source = 1 }),
			words:  "finding breaks ir/provenance-source-out-of-range at findings[1].Related[0].Provenance"},
		{name: "a message that is not UTF-8", change: func(diag *ir.Diagnostic) { diag.Message = "\xff" },
			words: "finding breaks ir/invalid-utf8 at findings[1].Message"},
		{name: "a code of a hundred unprintable runes",
			change: func(diag *ir.Diagnostic) { diag.Code = "emitters/go/" + strings.Repeat(unprintable, 100) },
			words:  `diagnostic 1: code "emitters/go/\U0010fffd`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			output := petOutput()
			diag := warningAtTheSource()
			tc.change(&diag)
			output.Diagnostics = append(output.Diagnostics, diag)
			bound := boundOf(t, stubGenerator{configuration: firstVersion, output: output})

			generation, err := bound.Generate(t.Context(), inputOf(t, oneSourceDocument()))

			assertBreach(t, generation, err, tc.words)
		})
	}
}

// TestGenerate_BreachLengthIsIndependentOfTheTargetsText holds a breach's
// length to the same number of bytes whether the code it quotes holds a
// hundred unprintable runes or ten thousand: what a target writes cannot size
// the message refusing it.
func TestGenerate_BreachLengthIsIndependentOfTheTargetsText(t *testing.T) {
	t.Parallel()
	breachLength := func(runes int) int {
		output := petOutput()
		diag := warningAtTheSource()
		diag.Code = "emitters/go/" + strings.Repeat(unprintable, runes)
		output.Diagnostics = append(output.Diagnostics, diag)
		bound := boundOf(t, stubGenerator{configuration: firstVersion, output: output})
		_, err := bound.Generate(t.Context(), inputOf(t, oneSourceDocument()))
		require.ErrorIs(t, err, emitters.ErrContract)
		return len(err.Error())
	}

	assert.Equal(t, breachLength(100), breachLength(10_000))
}

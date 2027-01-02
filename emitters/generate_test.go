// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
	"github.com/dexpace/morphic/panicguard"
)

// configuredTargetOf returns the ConfiguredTarget of a stable target keyed go
// whose Configure returns generator, failing the test where Configure refuses
// it.
func configuredTargetOf(t *testing.T, generator stubGenerator) emitters.ConfiguredTarget {
	t.Helper()
	registry := registryOf(t, stubEmitter{target: "go", capabilities: stable, generator: generator})
	configuredTarget, diags, err := registry.Configure("go", []byte(emptyObject))
	require.NoError(t, err)
	require.Empty(t, diags)
	return configuredTarget
}

// panicsInGenerate is a generator's Generate that panics, so a row reaching
// the target fails as a breach.
func panicsInGenerate(context.Context, emitters.Input) emitters.Output {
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
func petOutput() emitters.Output {
	diag := warningAtTheSource()
	diag.Related = []ir.Related{relatedEntry()}
	return emitters.Output{
		Artifacts:   []emitters.Artifact{{Path: "pets/pet.json", Content: []byte(`{"name":"pet"}`), Header: emitters.HeaderNone}},
		Diagnostics: []ir.Diagnostic{diag},
	}
}

// petOutputWith returns petOutput with one more finding for each of changes,
// after its own: warningAtTheSource with that change applied. A check reading
// only a generation's first finding admits each a row breaks.
func petOutputWith(changes ...func(*ir.Diagnostic)) emitters.Output {
	output := petOutput()
	for _, change := range changes {
		diag := warningAtTheSource()
		change(&diag)
		output.Diagnostics = append(output.Diagnostics, diag)
	}
	return output
}

// noSourceOutputWith returns petOutput's artifact and two warnings naming no
// source, the second with change applied: an output a generation over a
// document with no sources admits, but for what change breaks.
func noSourceOutputWith(change func(*ir.Diagnostic)) emitters.Output {
	diag := warningAtTheSource()
	diag.Provenance.Source = ir.NoSource
	changed := diag
	change(&changed)
	return emitters.Output{Artifacts: petOutput().Artifacts, Diagnostics: []ir.Diagnostic{diag, changed}}
}

// inputWithNoSources returns the input for oneSourceDocument with its source
// table emptied. irverify finds such a document malformed as
// ir/sources-absent alone, which inputOf refuses, but Generate verifies no
// document, so the findings of a target handed one are read against an empty
// table.
func inputWithNoSources(t *testing.T) emitters.Input {
	t.Helper()
	doc := oneSourceDocument()
	doc.Sources = nil
	violations := irverify.Verify(doc)
	require.Len(t, violations, 1, "the test document is malformed beyond its empty table")
	require.Equal(t, "ir/sources-absent", violations[0].Code)
	return plannedInput(t, doc)
}

// errorAtTheSource returns an error of the target keyed go at source 0, as a
// target reports a fault that kept it from writing.
func errorAtTheSource() ir.Diagnostic {
	diag := warningAtTheSource()
	diag.Severity, diag.Code = ir.SeverityError, "emitters/go/format-failed"
	return diag
}

// noArtifactsAt returns a finding of the target keyed go at source 0 and at
// severity, coded to say a generation wrote nothing.
func noArtifactsAt(severity ir.Severity) ir.Diagnostic {
	diag := warningAtTheSource()
	diag.Severity, diag.Code = severity, "emitters/go/no-artifacts"
	return diag
}

// relayedNoArtifacts returns a warning at source 0 coded
// emitters/ident/no-artifacts: a code the target keyed go may relay, ending
// as its own no-artifacts does, which says nothing of what it wrote.
func relayedNoArtifacts() ir.Diagnostic {
	diag := warningAtTheSource()
	diag.Code = "emitters/ident/no-artifacts"
	return diag
}

// outputBreakingEveryDuty returns an output each duty of a generation
// refuses: paths out of order and one not clean, headers outside the
// placements, a finding at a severity the IR does not declare, coded outside
// the target's namespaces, not UTF-8 and at a source past the document's table, and one
// saying nothing was written beside artifacts.
func outputBreakingEveryDuty() emitters.Output {
	return emitters.Output{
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
func assertBreach(t *testing.T, generation emitters.TargetOutput, err error, words ...string) {
	t.Helper()
	require.ErrorIs(t, err, emitters.ErrContract)
	assert.Contains(t, err.Error(), "emitters: generate go: ")
	assert.LessOrEqual(t, len(err.Error()), maxBreachLength, "the breach quotes the target's text unbounded")
	for _, word := range words {
		assert.Contains(t, err.Error(), word)
	}
	assert.Zero(t, generation)
}

// assertHoldsOneOf asserts err holds one of words, the words of each duty an
// input breaks, where it breaks more than one: which is named is no part of
// the contract. It asserts nothing where words is empty.
func assertHoldsOneOf(t *testing.T, err error, words []string) {
	t.Helper()
	if len(words) == 0 {
		return
	}
	assert.Truef(t, slices.ContainsFunc(words, func(word string) bool { return strings.Contains(err.Error(), word) }),
		"%q holds none of %q", err.Error(), words)
}

// TestGenerate_RefusesItsCallersMistake holds Generate to a plain error,
// wrapping no ErrContract, and a zero TargetOutput for each mistake a caller
// can make: the zero ConfiguredTarget, a nil context, and an input whose
// document, facts or plan is nil. A mistake beside a context already done
// reports the mistake, and the target panics, so a row reaching it fails as a
// breach. Where a check reads what one before it refuses, a row says why it
// pins their order.
func TestGenerate_RefusesItsCallersMistake(t *testing.T) {
	t.Parallel()
	configuredTarget := configuredTargetOf(t, stubGenerator{configuration: firstVersion, generate: panicsInGenerate})
	var noContext context.Context
	done, cancel := context.WithCancel(t.Context())
	cancel()
	const (
		zeroTargetMessage = "emitters: generate: the zero ConfiguredTarget names no target"
		nilContextMessage = "emitters: generate go: nil context"
		nilDocMessage     = "emitters: generate go: input has a nil Doc"
		nilFactsMessage   = "emitters: generate go: input has a nil Facts"
		nilPlanMessage    = "emitters: generate go: input has a nil Plan"
	)
	noDoc := func(input *emitters.Input) { input.Doc = nil }
	noFacts := func(input *emitters.Input) { input.Facts = nil }
	noPlan := func(input *emitters.Input) { input.Plan = nil }
	tests := []struct {
		configuredTarget emitters.ConfiguredTarget
		name             string
		want             string
		changes          []func(*emitters.Input)
		nilContext       bool
		doneContext      bool
	}{
		{name: "the zero ConfiguredTarget", want: zeroTargetMessage},
		{name: "the zero ConfiguredTarget and a context already done", doneContext: true, want: zeroTargetMessage},
		// The errors refusing a nil context and a nil input name the
		// ConfiguredTarget's key, which only a non-zero ConfiguredTarget has,
		// so the zero ConfiguredTarget is refused before either: after, each
		// would name no target.
		{name: "the zero ConfiguredTarget and a nil context", nilContext: true, want: zeroTargetMessage},
		{name: "the zero ConfiguredTarget and a nil Doc", want: zeroTargetMessage, changes: []func(*emitters.Input){noDoc}},
		// Reading the context's error calls it, so a nil one is refused first.
		{name: "a nil context", configuredTarget: configuredTarget, nilContext: true, want: nilContextMessage},
		// The checks of the output read the document's sources, so a nil Doc
		// is refused before the target runs and they read it.
		{name: "a nil Doc", configuredTarget: configuredTarget, want: nilDocMessage, changes: []func(*emitters.Input){noDoc}},
		{name: "nil Facts", configuredTarget: configuredTarget, want: nilFactsMessage, changes: []func(*emitters.Input){noFacts}},
		{name: "a nil Plan", configuredTarget: configuredTarget, want: nilPlanMessage, changes: []func(*emitters.Input){noPlan}},
		{name: "a nil Plan and a context already done", configuredTarget: configuredTarget, doneContext: true, want: nilPlanMessage,
			changes: []func(*emitters.Input){noPlan}},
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

			generation, err := tc.configuredTarget.Generate(ctx, input)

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
			generate := func(context.Context, emitters.Input) emitters.Output {
				called = true
				if tc.cancelDuring {
					cancel()
				}
				return outputBreakingEveryDuty()
			}
			configuredTarget := configuredTargetOf(t, stubGenerator{configuration: firstVersion, generate: generate})

			generation, err := configuredTarget.Generate(ctx, inputOf(t, oneSourceDocument()))

			require.ErrorIs(t, err, tc.want)
			assert.Equal(t, tc.want.Error(), err.Error(), "the context's error came back wrapped")
			assert.NotErrorIs(t, err, emitters.ErrContract)
			assert.Zero(t, generation)
			assert.Equal(t, tc.cancelDuring, called, "whether the target was called")
		})
	}
}

// TestGenerate_RefusesAPanic holds a panic in the target's Generate to a
// breach naming the call and wrapping the panic, with a zero TargetOutput, even
// where the target made the context done before panicking: a panic is the
// target's bug whatever the context says. A target panicking with its
// context's error gives a breach errors.Is reads as that error too, so a
// caller tests ErrContract first.
func TestGenerate_RefusesAPanic(t *testing.T) {
	t.Parallel()
	tests := []struct {
		panicked any
		name     string
		cancels  bool
		// withTheContextsError panics with ctx.Err(), once the target has
		// made ctx done, in place of the words panicsInGenerate panics with.
		withTheContextsError bool
	}{
		{name: "a panic", panicked: "stub panics in Generate"},
		{name: "a panic once the context is done", panicked: "stub panics in Generate", cancels: true},
		{name: "a panic with the context's error", panicked: context.Canceled, cancels: true, withTheContextsError: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			generate := func(ctx context.Context, input emitters.Input) emitters.Output {
				if tc.cancels {
					cancel()
				}
				if tc.withTheContextsError {
					panic(ctx.Err())
				}
				return panicsInGenerate(ctx, input)
			}
			configuredTarget := configuredTargetOf(t, stubGenerator{configuration: firstVersion, generate: generate})

			generation, err := configuredTarget.Generate(ctx, inputOf(t, oneSourceDocument()))

			if tc.cancels {
				require.ErrorIs(t, ctx.Err(), context.Canceled, "the row's context is not done")
			}
			assertBreach(t, generation, err, "emitters: generate go: Generate: ", fmt.Sprint(tc.panicked))
			if tc.withTheContextsError {
				assert.ErrorIs(t, err, context.Canceled, "the breach does not reach what the target panicked with")
			} else {
				assert.NotErrorIs(t, err, context.Canceled)
			}
			var panicErr *panicguard.PanicError
			require.ErrorAs(t, err, &panicErr, "the breach does not wrap the panic")
			assert.Equal(t, tc.panicked, panicErr.Value())
		})
	}
}

// TestGenerate_ReturnsACopy holds the TargetOutput apart from what the target
// returned: a target keeping its output and changing it once Generate has
// returned, an artifact's path and content and a finding's message and
// related entry among it, changes nothing the caller holds. What was checked
// is what is returned (docs/emitters/contract/emitter.md#the-checked-calls).
func TestGenerate_ReturnsACopy(t *testing.T) {
	t.Parallel()
	said := petOutput()
	configuredTarget := configuredTargetOf(t, stubGenerator{configuration: firstVersion, output: said})

	generation, err := configuredTarget.Generate(t.Context(), inputOf(t, oneSourceDocument()))
	require.NoError(t, err)
	said.Artifacts[0].Path = "changed.json"
	said.Artifacts[0].Content[0] = '['
	said.Diagnostics[0].Message = "changed once Generate returned"
	said.Diagnostics[0].Related[0].Role = ir.RelatedAffectedNode
	said.Diagnostics[0].Related[0].Provenance = ir.Provenance{Source: 0, Node: "changed"}

	want := petOutput()
	assert.Empty(t, cmp.Diff(want.Artifacts, generation.Artifacts), "an artifact changed under the caller")
	assert.Empty(t, cmp.Diff(want.Diagnostics, generation.Diagnostics), "a finding changed under the caller")
}

// sharingFields returns the path of each field of typ, through the structs and
// arrays it holds by value, whose value shares memory with a copy of it: a
// slice, a map, a pointer, an interface, a chan or a func. It stops at each,
// since what beneath one is shared is for the copy cloning it to decide. A
// struct holds no struct of its own type by value, so the walk ends.
func sharingFields(typ reflect.Type) []string {
	type pending struct {
		typ  reflect.Type
		path string
	}
	stack := []pending{{typ: typ}}
	var paths []string
	for len(stack) > 0 {
		next := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for field := range next.typ.Fields() {
			fieldPath := strings.TrimPrefix(next.path+"."+field.Name, ".")
			fieldType := typeHeldInPlace(field.Type)
			switch fieldType.Kind() {
			case reflect.Struct:
				stack = append(stack, pending{typ: fieldType, path: fieldPath})
			case reflect.Slice, reflect.Map, reflect.Pointer, reflect.Interface, reflect.Chan, reflect.Func,
				reflect.UnsafePointer:
				paths = append(paths, fieldPath)
			default:
			}
		}
	}
	slices.Sort(paths)
	return paths
}

// typeHeldInPlace returns the type whose values typ holds in place: an array's
// element, through every array it nests, or typ itself. A copy of an array
// copies its elements, so it shares what they share.
func typeHeldInPlace(typ reflect.Type) reflect.Type {
	for typ.Kind() == reflect.Array {
		typ = typ.Elem()
	}
	return typ
}

// TestCopyOutput_ClonesEachFieldThatSharesMemory holds the copies Generate and
// Configure make of what a target returns to every field that shares memory:
// an output's two lists, an artifact's Content and a finding's Related list,
// whose entries share none. A field that shares memory added to one of these
// types, as Artifact's Spans will be, reddens it until copyOutput or
// copyDiagnostics clones it and its row here names it. TestGenerate_ReturnsACopy
// holds each clone.
func TestCopyOutput_ClonesEachFieldThatSharesMemory(t *testing.T) {
	t.Parallel()
	tests := []struct {
		typ  reflect.Type
		want []string
	}{
		{typ: reflect.TypeFor[emitters.Output](), want: []string{"Artifacts", "Diagnostics"}},
		{typ: reflect.TypeFor[emitters.Artifact](), want: []string{"Content"}},
		{typ: reflect.TypeFor[ir.Diagnostic](), want: []string{"Related"}},
		{typ: reflect.TypeFor[ir.Related]()},
	}
	for _, tc := range tests {
		t.Run(tc.typ.Name(), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, sharingFields(tc.typ))
		})
	}
}

// TestGenerate_ReturnsWhatTheTargetSaid holds the TargetOutput of an output
// every duty admits to that output, under the key and the configuration the
// ConfiguredTarget holds, and the target to the context and the input its
// caller passed.
func TestGenerate_ReturnsWhatTheTargetSaid(t *testing.T) {
	t.Parallel()
	configuration := emitters.Configuration{Version: 2, Canonical: `{"package":"pets"}`}
	ctx := t.Context()
	input := inputOf(t, oneSourceDocument())
	var handedTheCallersContext bool
	var received emitters.Input
	generate := func(receivedContext context.Context, receivedInput emitters.Input) emitters.Output {
		handedTheCallersContext, received = receivedContext == ctx, receivedInput
		return petOutput()
	}
	configuredTarget := configuredTargetOf(t, stubGenerator{configuration: configuration, generate: generate})

	generation, err := configuredTarget.Generate(ctx, input)

	require.NoError(t, err)
	said := petOutput()
	want := emitters.TargetOutput{
		Target: "go", Configuration: configuration, Artifacts: said.Artifacts, Diagnostics: said.Diagnostics,
	}
	assert.Empty(t, cmp.Diff(want, generation))
	assert.True(t, handedTheCallersContext, "the target was handed another context")
	assert.Same(t, input.Doc, received.Doc, "the target was handed another document")
	assert.Same(t, input.Facts, received.Facts, "the target was handed other facts")
	assert.Same(t, input.Plan, received.Plan, "the target was handed another plan")
}

// TestGenerate_RefusesABreachOfTheFindings holds each finding a generation
// returns to irverify against the document's sources, even where it has none,
// and to the namespaces the target may report, then the output to saying what
// it wrote or why it wrote nothing: a breach naming the finding and the rule,
// with a zero TargetOutput. A finding under test follows one every duty admits,
// so a check reading only the first finding admits it. A no-artifacts
// finding at a severity of a thousand bytes is irverify's breach: the check of
// what is said, which would quote it whole, reads only what irverify admitted.
func TestGenerate_RefusesABreachOfTheFindings(t *testing.T) {
	t.Parallel()
	const nothingSaid = "no artifact was written, and neither an error nor a warning coded emitters/go/no-artifacts says why"
	tests := []struct {
		output emitters.Output
		name   string
		words  string
		// noSources reads the findings against a document with no sources,
		// whose input inputOf refuses to build.
		noSources bool
	}{
		{name: "a code of another format", output: petOutputWith(func(diag *ir.Diagnostic) { diag.Code = "openapi/x" }),
			words: `diagnostic 1: code "openapi/x" is in neither emitters/go/ nor emitters/ident/`},
		{name: "a code naming two segments", output: petOutputWith(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/a/b" }),
			words: `diagnostic 1: code "emitters/go/a/b": segment "a/b" holds "/"`},
		{name: "a code naming an empty segment", output: petOutputWith(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/" }),
			words: `diagnostic 1: code "emitters/go/": segment "" is empty`},
		{name: "a code naming an upper-case letter",
			output: petOutputWith(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/X" }),
			words:  `diagnostic 1: code "emitters/go/X": segment "X" holds "X"`},
		{name: "a code naming a segment beginning with a dash",
			output: petOutputWith(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/-x" }),
			words:  `diagnostic 1: code "emitters/go/-x": segment "-x" begins with "-"`},
		{name: "a severity the IR does not declare", output: petOutputWith(func(diag *ir.Diagnostic) { diag.Severity = "fatal" }),
			words: "finding breaks ir/unknown-severity at diagnostics[1].Severity"},
		{name: "a provenance at source 1, past the table",
			output: petOutputWith(func(diag *ir.Diagnostic) { diag.Provenance.Source = 1 }),
			words:  "finding breaks ir/provenance-source-out-of-range at diagnostics[1].Provenance"},
		{name: "a related entry at source 1, past the table",
			output: petOutputWith(withRelated(func(related *ir.Related) { related.Provenance.Source = 1 })),
			words:  "finding breaks ir/provenance-source-out-of-range at diagnostics[1].Related[0].Provenance"},
		{name: "a provenance at source 0, against no sources", noSources: true,
			output: noSourceOutputWith(func(diag *ir.Diagnostic) { diag.Provenance.Source = 0 }),
			words:  "finding breaks ir/provenance-source-out-of-range at diagnostics[1].Provenance"},
		{name: "a related entry at source 0, against no sources", noSources: true,
			output: noSourceOutputWith(withRelated(func(related *ir.Related) { related.Provenance.Source = 0 })),
			words:  "finding breaks ir/provenance-source-out-of-range at diagnostics[1].Related[0].Provenance"},
		{name: "a message that is not UTF-8", output: petOutputWith(func(diag *ir.Diagnostic) { diag.Message = "\xff" }),
			words: "finding breaks ir/invalid-utf8 at diagnostics[1].Message"},
		{name: "a code of a hundred unprintable runes",
			output: petOutputWith(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/" + strings.Repeat(unprintable, 100) }),
			words:  `diagnostic 1: code "emitters/go/\U0010fffd`},
		{name: "no-artifacts beside an artifact",
			output: petOutputWith(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/no-artifacts" }),
			words:  "diagnostic 1 is coded emitters/go/no-artifacts, but a generation wrote an artifact"},
		{name: "no artifact, an error, and no-artifacts at info",
			output: emitters.Output{Diagnostics: []ir.Diagnostic{errorAtTheSource(), noArtifactsAt(ir.SeverityInfo)}},
			words:  "diagnostic 1 is coded emitters/go/no-artifacts at info, where that code is a warning"},
		{name: "no artifact and no-artifacts at error",
			output: emitters.Output{Diagnostics: []ir.Diagnostic{noArtifactsAt(ir.SeverityError)}},
			words:  "diagnostic 0 is coded emitters/go/no-artifacts at error, where that code is a warning"},
		{name: "no artifact and no-artifacts at a severity of a thousand bytes",
			output: emitters.Output{Diagnostics: []ir.Diagnostic{noArtifactsAt(ir.Severity(strings.Repeat("x", 1000)))}},
			words:  "finding breaks ir/unknown-severity at diagnostics[0].Severity"},
		{name: "no artifact and nothing said", output: emitters.Output{}, words: nothingSaid},
		{name: "no artifact and a warning coded no-artifacts in another namespace",
			output: emitters.Output{Diagnostics: []ir.Diagnostic{relayedNoArtifacts()}}, words: nothingSaid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			configuredTarget := configuredTargetOf(t, stubGenerator{configuration: firstVersion, output: tc.output})
			var input emitters.Input
			if tc.noSources {
				input = inputWithNoSources(t)
			} else {
				input = inputOf(t, oneSourceDocument())
			}

			generation, err := configuredTarget.Generate(t.Context(), input)

			assertBreach(t, generation, err, tc.words)
		})
	}
}

// TestGenerate_ReadsTheSourceTableBeforeTheTargetRuns holds a generation's
// findings to the source table its document held before the target ran. The
// IR is read-only to a target, but a target writing it anyway, appending a
// source or rewriting one as an overlay, widens nothing its findings may
// name: a finding only the write admits is a breach, though irverify admits
// it against the table the target left.
func TestGenerate_ReadsTheSourceTableBeforeTheTargetRuns(t *testing.T) {
	t.Parallel()
	secondSource := ir.SourceInfo{Format: "openapi@3.1", Path: "more.yaml", Hash: emptySHA256}
	tests := []struct {
		write  func(*ir.Document)
		change func(*ir.Diagnostic)
		name   string
		words  string
		// sources are the sources the document holds past oneSourceDocument's.
		sources []ir.SourceInfo
	}{
		{name: "a source appended",
			write:  func(doc *ir.Document) { doc.Sources = append(doc.Sources, secondSource) },
			change: func(diag *ir.Diagnostic) { diag.Provenance.Source = 1 },
			words:  "finding breaks ir/provenance-source-out-of-range at diagnostics[1].Provenance"},
		{name: "a source rewritten as an overlay", sources: []ir.SourceInfo{secondSource},
			write:  func(doc *ir.Document) { doc.Sources[1].Format = "overlay@1.0.0" },
			change: func(diag *ir.Diagnostic) { diag.Provenance.WrittenBy = 1 },
			words:  "finding breaks ir/provenance-writer at diagnostics[1].Provenance.WrittenBy"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := oneSourceDocument()
			doc.Sources = append(doc.Sources, tc.sources...)
			generate := func(_ context.Context, input emitters.Input) emitters.Output {
				tc.write(input.Doc)
				return petOutputWith(tc.change)
			}
			configuredTarget := configuredTargetOf(t, stubGenerator{configuration: firstVersion, generate: generate})

			generation, err := configuredTarget.Generate(t.Context(), inputOf(t, doc))

			require.Empty(t, irverify.VerifyDiagnostics(petOutputWith(tc.change).Diagnostics, doc.Sources),
				"the finding breaks a rule against the table the target left")
			assertBreach(t, generation, err, tc.words)
		})
	}
}

// brokenEverywhere returns an output of count artifacts and count findings,
// each breaking a rule one artifact or one finding breaks alone, the rules
// taken in turn. Each artifact lies under a directory of its own, named by its
// index, so the paths sort by bytes.
func brokenEverywhere(count int) emitters.Output {
	artifacts := []emitters.Artifact{
		{Path: "a//b"}, {Path: `a\b`}, {Path: "con.x/y"}, {Path: "a<b"}, {Path: "a."}, {Path: "a\u0378"},
		{Path: "a\xff"}, {Path: strings.Repeat("日", 86) + "/y"}, {Path: "a" + strings.Repeat("\u0301", 31)},
		{Path: strings.Repeat("a", 256)}, {Path: "x.go", Header: "top"},
		{Path: "x.go", Header: emitters.HeaderFirstLine, Content: []byte("package x\n")},
	}
	changes := []func(*ir.Diagnostic){
		func(diag *ir.Diagnostic) { diag.Severity = "fatal" },
		func(diag *ir.Diagnostic) { diag.Code = "openapi/x" },
		func(diag *ir.Diagnostic) { diag.Code = "emitters/go/X" },
		func(diag *ir.Diagnostic) { diag.Code = "emitters/go/no-artifacts" },
		func(diag *ir.Diagnostic) { diag.Message = "\xff" },
		func(diag *ir.Diagnostic) { diag.Provenance.Source = 7 },
	}
	var output emitters.Output
	for index := range count {
		artifact := artifacts[index%len(artifacts)]
		artifact.Path = fmt.Sprintf("%02d/%s", index, artifact.Path)
		if artifact.Header == "" {
			artifact.Header = emitters.HeaderNone
		}
		diag := warningAtTheSource()
		changes[index%len(changes)](&diag)
		output.Artifacts, output.Diagnostics = append(output.Artifacts, artifact), append(output.Diagnostics, diag)
	}
	return output
}

// TestGenerate_NamesOneBreachOfMany holds an output breaking a rule at each of
// 64 artifacts and 64 findings to one breach: wrapping ErrContract, naming the
// target once on one line, at most maxBreachLength bytes, with a zero
// TargetOutput, and the same on a second run. A breach joining every one found
// would grow with the output.
func TestGenerate_NamesOneBreachOfMany(t *testing.T) {
	t.Parallel()
	configuredTarget := configuredTargetOf(t, stubGenerator{configuration: firstVersion, output: brokenEverywhere(64)})

	generation, err := configuredTarget.Generate(t.Context(), inputOf(t, oneSourceDocument()))
	_, again := configuredTarget.Generate(t.Context(), inputOf(t, oneSourceDocument()))

	assertBreach(t, generation, err)
	assert.Equal(t, 1, strings.Count(err.Error(), "emitters: generate go: "), "the breach names the target more than once")
	assert.NotContains(t, err.Error(), "\n", "the breach runs past one line")
	require.Error(t, again)
	assert.Equal(t, err.Error(), again.Error(), "a second run named another breach")
}

// TestGenerate_AdmitsWhatTheFindingsAllow holds a generation whose findings
// keep every rule to the artifacts and findings it returned: no artifact
// beside an error alone or the warning no-artifacts alone, and beside an
// artifact a finding naming no source, one at source 0 of a document holding
// one, one relayed from the ident package, and two whose codes only resemble
// the target's no-artifacts, which is matched whole: one beginning with it,
// and the ident package's no-artifacts, ending as it does.
func TestGenerate_AdmitsWhatTheFindingsAllow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		output emitters.Output
		name   string
	}{
		{name: "no artifact, with an error alone",
			output: emitters.Output{Diagnostics: []ir.Diagnostic{errorAtTheSource()}}},
		{name: "no artifact, with the warning no-artifacts alone",
			output: emitters.Output{Diagnostics: []ir.Diagnostic{noArtifactsAt(ir.SeverityWarning)}}},
		{name: "a finding naming no source",
			output: petOutputWith(func(diag *ir.Diagnostic) { diag.Provenance.Source = ir.NoSource })},
		{name: "a finding at source 0 of a document holding one",
			output: petOutputWith(func(diag *ir.Diagnostic) { diag.Provenance.Source = 0 })},
		{name: "a code relayed from the ident package",
			output: petOutputWith(func(diag *ir.Diagnostic) { diag.Code = "emitters/ident/collision" })},
		{name: "a code beginning with no-artifacts",
			output: petOutputWith(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/no-artifacts-x" })},
		{name: "no-artifacts relayed from the ident package",
			output: petOutputWith(func(diag *ir.Diagnostic) { diag.Code = "emitters/ident/no-artifacts" })},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			configuredTarget := configuredTargetOf(t, stubGenerator{configuration: firstVersion, output: tc.output})

			generation, err := configuredTarget.Generate(t.Context(), inputOf(t, oneSourceDocument()))

			require.NoError(t, err)
			want := emitters.TargetOutput{
				Target: "go", Configuration: firstVersion, Artifacts: tc.output.Artifacts, Diagnostics: tc.output.Diagnostics,
			}
			assert.Empty(t, cmp.Diff(want, generation))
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
		output := petOutputWith(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/" + strings.Repeat(unprintable, runes) })
		configuredTarget := configuredTargetOf(t, stubGenerator{configuration: firstVersion, output: output})
		_, err := configuredTarget.Generate(t.Context(), inputOf(t, oneSourceDocument()))
		require.ErrorIs(t, err, emitters.ErrContract)
		return len(err.Error())
	}

	assert.Equal(t, breachLength(100), breachLength(10_000))
}

// TestValidateTargetOutput_HoldsWhatGenerateReturns holds a generation built by
// hand to what ConfiguredTarget.Generate returns: a key the registry admits, a
// configuration Configure admits, artifacts keeping the emit rules, and a
// finding saying why where there is none, each refusal naming the rule, a key
// first.
func TestValidateTargetOutput_HoldsWhatGenerateReturns(t *testing.T) {
	t.Parallel()
	built := func(change func(generation *emitters.TargetOutput)) emitters.TargetOutput {
		generation := emitters.TargetOutput{Target: "go", Configuration: firstVersion,
			Artifacts: []emitters.Artifact{{Path: "a.txt", Content: []byte("a"), Header: emitters.HeaderNone}}}
		change(&generation)
		return generation
	}
	failing := warningAtTheSource()
	failing.Severity = ir.SeverityError
	for name, diag := range map[string]ir.Diagnostic{"a warning that there is no artifact": noArtifactsAt(ir.SeverityWarning), "an error": failing} {
		require.NoError(t, emitters.ValidateTargetOutput(built(func(generation *emitters.TargetOutput) {
			generation.Artifacts, generation.Diagnostics = nil, []ir.Diagnostic{diag}
		})), name)
	}
	require.NoError(t, emitters.ValidateTargetOutput(built(func(*emitters.TargetOutput) {})))
	for _, tc := range []struct {
		change func(generation *emitters.TargetOutput)
		name   string
		want   string
	}{
		{name: "no target", change: func(generation *emitters.TargetOutput) { generation.Target = "" },
			want: `target key: segment "" is empty`},
		{name: "a key no registry holds, before the version", want: `target key: segment "Bad Key" holds "B"`,
			change: func(generation *emitters.TargetOutput) {
				generation.Target, generation.Configuration.Version = "Bad Key", 0
			}},
		{name: "no version", change: func(generation *emitters.TargetOutput) { generation.Configuration.Version = 0 },
			want: "configuration version 0 is below 1"},
		{name: "no canonical form", change: func(generation *emitters.TargetOutput) { generation.Configuration.Canonical = "{ }" },
			want: "differs from its canonical form"},
		{name: "a path the rules refuse", change: func(generation *emitters.TargetOutput) { generation.Artifacts[0].Path = "../a" },
			want: "climbs above the output root"},
		{name: "no artifact and no reason", change: func(generation *emitters.TargetOutput) { generation.Artifacts = nil },
			want: "no artifact was written, and neither an error nor a warning coded emitters/go/no-artifacts says why"},
		{name: "no artifact and another warning", want: "no artifact was written, and neither",
			change: func(generation *emitters.TargetOutput) {
				generation.Artifacts, generation.Diagnostics = nil, []ir.Diagnostic{warningAtTheSource()}
			}},
		{name: "no artifact, and an info that there is none beside an error", want: "is coded emitters/go/no-artifacts at info, where that code is a warning",
			change: func(generation *emitters.TargetOutput) {
				generation.Artifacts, generation.Diagnostics = nil, []ir.Diagnostic{failing, noArtifactsAt(ir.SeverityInfo)}
			}},
		{name: "an artifact beside a warning that there is none", want: "a generation wrote an artifact",
			change: func(generation *emitters.TargetOutput) {
				generation.Diagnostics = []ir.Diagnostic{noArtifactsAt(ir.SeverityWarning)}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.ErrorContains(t, emitters.ValidateTargetOutput(built(tc.change)), tc.want)
		})
	}
}

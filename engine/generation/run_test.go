// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package generation_test

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/emittertest"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/engine/generation"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// recursiveDocument returns a fresh document of a model that holds itself and
// one it holds, with a source and a diagnostic of its own.
func recursiveDocument() *ir.Document {
	node := irtest.ModelOf("type/node", func(model *ir.Model) {
		model.Properties = []ir.Property{{
			ID: "type/node/next", Name: ir.NamingFor("next"), Type: ir.TypeRef{Target: "type/node"},
		}}
	})
	document := irtest.DocOf(node, irtest.ModelOf("type/leaf", nil))
	document.IRVersion = ir.IRVersion
	document.Name = "nodes"
	document.Sources = []ir.SourceInfo{{Path: "nodes.yaml"}}
	document.Diagnostics = []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityInfo, "test/note", "a note", ir.Provenance{})}
	return document
}

// generateLog records the input each target's generator was handed, by key.
type generateLog struct {
	keys   []emitters.TargetKey
	inputs []emitters.Input
}

// fake returns a stable fake keyed key whose generator records its input in
// log and returns one artifact and one finding of its own.
func (log *generateLog) fake(key emitters.TargetKey) emittertest.Fake {
	return emittertest.Fake{Key: key, Generate: func(_ context.Context, input emitters.Input) emitters.Output {
		log.keys = append(log.keys, key)
		log.inputs = append(log.inputs, input)
		return emitters.Output{
			Artifacts: []emitters.Artifact{{Path: string(key) + ".txt", Content: []byte(key), Header: emitters.HeaderNone}},
			Diagnostics: []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityInfo, "emitters/"+string(key)+"/note",
				"generated", ir.Provenance{Source: ir.NoSource})},
		}
	}}
}

// configuredOf configures fakes, keyed as named, under projectOf's project.
func configuredOf(t *testing.T, fakes ...emittertest.Fake) generation.ConfiguredTargets {
	t.Helper()
	keys := make([]emitters.TargetKey, 0, len(fakes))
	for _, fake := range fakes {
		keys = append(keys, fake.Key)
	}
	configured, err := generation.Configure(t.Context(), registryOf(t, fakes...), projectOf(t, keys...), keys)
	require.NoError(t, err)
	return configured
}

func TestRun_HandsEveryTargetFactsAndAPlanOfTheDocument(t *testing.T) {
	t.Parallel()
	var log generateLog
	configured := configuredOf(t, log.fake("b"), log.fake("a"), log.fake("c"))
	document := recursiveDocument()

	result, err := generation.Run(t.Context(), configured, document)
	require.NoError(t, err)
	require.Len(t, log.inputs, 3)
	assert.Equal(t, []emitters.TargetKey{"a", "b", "c"}, log.keys, "targets generate in byte order of key")

	first := log.inputs[0]
	for index, input := range log.inputs {
		assert.Same(t, document, input.Doc, "target %d is handed the document itself", index)
		assert.Same(t, first.Facts, input.Facts, "target %d shares the one facts index", index)
		assert.Same(t, first.Plan, input.Plan, "target %d shares the one plan", index)
	}
	assert.True(t, first.Facts.Recursive("type/node"), "the facts answer for the document")
	assert.False(t, first.Facts.Recursive("type/leaf"))
	assert.Equal(t, []ir.TypeID{"type/leaf", "type/node"}, sortedTypes(first.Plan),
		"the plan answers for the document")
	assert.Equal(t, configured.Policy(), first.Plan.Policy, "the plan is built under the project's policy")
	assert.Equal(t, first.Plan.Digest, result.PlanDigest)

	digest, err := plan.DocumentDigest(recursiveDocument())
	require.NoError(t, err)
	assert.Equal(t, digest, result.DocumentDigest)
}

// sortedTypes returns the type IDs built's types are keyed by, sorted.
func sortedTypes(built *plan.Plan) []ir.TypeID {
	return slices.Sorted(maps.Keys(built.Types))
}

func TestRun_ReturnsEachGenerationAndThePlansFindingsFirst(t *testing.T) {
	t.Parallel()
	var log generateLog
	configured := configuredOf(t, log.fake("b"), log.fake("a"))
	planNote := ir.NewDiagnostic(ir.SeverityInfo, "emitters/plan/note", "planned", ir.Provenance{Source: ir.NoSource})
	build := func(document *ir.Document, facts *irfacts.Index, policy plan.Policy) (*plan.Plan, []ir.Diagnostic) {
		built, diagnostics := plan.Build(document, facts, policy)
		return built, append(diagnostics, planNote)
	}

	result, err := generation.RunBuiltBy(t.Context(), configured, recursiveDocument(), build)
	require.NoError(t, err)
	require.Len(t, result.TargetOutputs, 2)
	assert.Equal(t, emitters.TargetKey("a"), result.TargetOutputs[0].Target)
	assert.Equal(t, emitters.TargetKey("b"), result.TargetOutputs[1].Target)
	assert.Equal(t, []byte("a"), result.TargetOutputs[0].Artifacts[0].Content)
	want := []ir.Diagnostic{planNote, result.TargetOutputs[0].Diagnostics[0], result.TargetOutputs[1].Diagnostics[0]}
	assert.Empty(t, cmp.Diff(want, result.Diagnostics), "the plan's findings, then each generation's in key order (-want +got)")
	assert.Equal(t, "emitters/a/note", result.Diagnostics[1].Code)
}

func TestRun_LeavesTheDocumentAsItFoundIt(t *testing.T) {
	t.Parallel()
	var log generateLog
	document := recursiveDocument()
	_, err := generation.Run(t.Context(), configuredOf(t, log.fake("a"), log.fake("b")), document)
	require.NoError(t, err)
	assert.Empty(t, cmp.Diff(recursiveDocument(), document), "the run wrote the document (-want +got)")
}

func TestRun_RefusesWhatItCannotRun(t *testing.T) {
	t.Parallel()
	done, cancel := context.WithCancel(t.Context())
	cancel()
	unencodable := recursiveDocument()
	unencodable.Name = "not UTF-8: \xff"
	for _, tc := range []struct {
		name     string
		done     bool
		zero     bool
		document *ir.Document
		want     error
		contains string
	}{
		{name: "a done context", done: true, document: recursiveDocument(), want: context.Canceled},
		{name: "the zero ConfiguredTargets", zero: true, document: recursiveDocument(), contains: "zero ConfiguredTargets"},
		{name: "a nil document", document: nil, contains: "nil document"},
		{name: "a document with no digest", document: unencodable,
			contains: `generation: run: digest the document: encode it as JSON: "/name": invalid JSON after byte `},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var log generateLog
			configured := configuredOf(t, log.fake("a"))
			if tc.zero {
				configured = generation.ConfiguredTargets{}
			}
			ctx := t.Context()
			if tc.done {
				ctx = done
			}
			result, err := generation.Run(ctx, configured, tc.document)
			require.Error(t, err)
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
			}
			assert.ErrorContains(t, err, tc.contains)
			assert.Empty(t, cmp.Diff(generation.Result{}, result), "(-want +got)")
			assert.Empty(t, log.keys, "no target generated")
		})
	}
}

func TestRun_RefusesANilContext(t *testing.T) {
	t.Parallel()
	var log generateLog
	var noContext context.Context
	result, err := generation.Run(noContext, configuredOf(t, log.fake("a")), recursiveDocument())
	require.ErrorContains(t, err, "nil context")
	assert.Empty(t, cmp.Diff(generation.Result{}, result), "(-want +got)")
	assert.Empty(t, log.keys)
}

func TestRun_RefusesNoPlanAndAPlanWithNoDigest(t *testing.T) {
	t.Parallel()
	var log generateLog
	build := func(document *ir.Document, facts *irfacts.Index, policy plan.Policy) (*plan.Plan, []ir.Diagnostic) {
		built, diagnostics := plan.Build(document, facts, policy)
		built.Digest = ""
		return built, diagnostics
	}
	result, err := generation.RunBuiltBy(t.Context(), configuredOf(t, log.fake("a")), recursiveDocument(), build)
	require.ErrorContains(t, err, "has no digest")
	assert.Empty(t, cmp.Diff(generation.Result{}, result), "(-want +got)")
	assert.Empty(t, log.keys)

	noPlan := func(*ir.Document, *irfacts.Index, plan.Policy) (*plan.Plan, []ir.Diagnostic) { return nil, nil }
	result, err = generation.RunBuiltBy(t.Context(), configuredOf(t, log.fake("a")), recursiveDocument(), noPlan)
	require.ErrorContains(t, err, "no plan was built", "no plan is refused, not a panic")
	assert.Empty(t, cmp.Diff(generation.Result{}, result), "(-want +got)")
	assert.Empty(t, log.keys)
}

func TestRun_EndsAtATargetsBreach(t *testing.T) {
	t.Parallel()
	var log generateLog
	panicking := emittertest.Fake{Key: "a", Generate: func(context.Context, emitters.Input) emitters.Output {
		panic("the target breaks")
	}}
	result, err := generation.Run(t.Context(), configuredOf(t, panicking, log.fake("b")), recursiveDocument())
	require.ErrorIs(t, err, emitters.ErrContract)
	assert.Empty(t, cmp.Diff(generation.Result{}, result), "no result (-want +got)")
	assert.Empty(t, log.keys, "no target after the breach generates")
}

// TestRun_StopsAtACancelAtEveryCheck puts a cancel at each check of the
// context the run makes, its own and Generate's, and holds each to an error
// and no result, until the run asks no more.
func TestRun_StopsAtACancelAtEveryCheck(t *testing.T) {
	t.Parallel()
	// The run asks once on entry, then before each of the two targets, and
	// Generate asks before and after each: 1 + 2×3.
	const checks = 1 + 2*3
	for left := range checks + 1 {
		var log generateLog
		ctx := &ctxtest.Countdown{Context: t.Context(), Left: left}
		result, err := generation.Run(ctx, configuredOf(t, log.fake("a"), log.fake("b")), recursiveDocument())
		if left == checks {
			require.NoError(t, err)
			assert.False(t, ctx.Canceled(), "the run asks the context %d times", checks)
			assert.Len(t, result.TargetOutputs, 2)
			continue
		}
		require.ErrorIs(t, err, context.Canceled, "a cancel at check %d", left+1)
		assert.Empty(t, cmp.Diff(generation.Result{}, result), "(-want +got)")
	}
}

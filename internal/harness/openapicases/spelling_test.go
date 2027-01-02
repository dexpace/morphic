// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapicases_test

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/internal/harness"
	"github.com/dexpace/morphic/internal/harness/openapicases"
	"github.com/dexpace/morphic/ir/irtest"
)

// spellingFile is the file listing what the spelling oracle finds, and
// spellingHeader the comment it opens with.
const (
	spellingFile   = "testdata/spelling.txt"
	spellingHeader = "What the spelling oracle finds at the core cases, and the reason each finding\n" +
		"stands: case name, what was found, reason (Reasons).\n"
)

// TestCore_SpellingsHoldTheRecord holds what the spelling oracle finds at the
// core cases to its baseline: a finding it does not list, one it lists with
// another signature, a line naming no finding and a line whose reason Reasons
// does not name each fail. -update rewrites the baseline, keeping each listed
// line's reason. No case faults.
func TestCore_SpellingsHoldTheRecord(t *testing.T) {
	results := slices.Concat(coreResults(t), groupResults(t))
	for _, result := range results {
		require.False(t, result.Faulted(), "%s: %s: %s", result.Spec, result.Outcome, result.Detail)
	}
	found := harness.Findings(results, harness.OracleSpelling)
	baseline, err := openapicases.Baseline(harness.OracleSpelling)
	require.NoError(t, err)

	if irtest.Update() {
		require.NoError(t, os.WriteFile(spellingFile, baseline.Write(spellingHeader, found), 0o644))
		return
	}
	unlisted, changed, stale, unreasoned := baseline.Compare(found, openapicases.Reasons())
	assert.Empty(t, unlisted, "a finding the baseline does not list: fix the compiler, or list it with its reason (-update)")
	assert.Empty(t, changed, changedAdvice)
	assert.Empty(t, stale, "a line whose finding is gone: delete it (-update)")
	assert.Empty(t, unreasoned, unreasonedAdvice)
}

// colliding are the groups whose own schema keeps two entries of an allOf
// whole, as "openapi:allOf/<index>" each. The relocation erases the index of
// every kept name, the group's own among them, so the two read as one name and
// the spelling oracle compares no spelling of the group.
var colliding = []string{
	"if-then-else.json%2Fnon-interference across combined schemas",
	"unevaluatedItems.json%2FunevaluatedItems depends on multiple nested contains",
	"unevaluatedProperties.json%2Fcousin unevaluatedProperties, true and false, false with properties",
}

// TestCore_ARelocationCollidesAtTheListedGroupsAlone holds the core cases the
// spelling oracle skips for a relocation that collides to colliding. No
// baseline lists that skip, so a case starting to draw it would otherwise go
// uncompared unseen. A case outside the core drawing it where the core case it
// projects to does not is held by nothing.
func TestCore_ARelocationCollidesAtTheListedGroupsAlone(t *testing.T) {
	collides := func(result harness.Result) bool {
		return slices.ContainsFunc(result.OracleResults, func(oracleResult harness.OracleResult) bool {
			return oracleResult.SkipReason == harness.SkipRelocationCollides
		})
	}
	for _, result := range coreResults(t) {
		assert.False(t, collides(result), result.Spec)
	}
	groups := map[string]bool{}
	for _, result := range groupResults(t) {
		if collides(result) {
			groups[strings.Split(result.Spec, "/")[1]] = true
		}
	}
	assert.Equal(t, colliding, slices.Sorted(maps.Keys(groups)))
}

// TestKindOnEntry_ClosureWithPropertiesEqualsFlat pins that keeping a body's
// properties beside additionalProperties: false while moving type: object to an
// allOf entry lowers to the same model as the flat schema.
func TestKindOnEntry_ClosureWithPropertiesEqualsFlat(t *testing.T) {
	t.Parallel()
	eng, err := engine.New(engine.WithCompilers(engine.Compilers()...), engine.WithPasses(engine.Passes()...))
	require.NoError(t, err)
	const flat = `{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":{},"components":{"schemas":{"C":{"type":"object","properties":{"a":{"type":"string"}},"additionalProperties":false}}}}`
	const split = `{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":{},"components":{"schemas":{"C":{"properties":{"a":{"type":"string"}},"additionalProperties":false,"allOf":[{"type":"object"}]}}}}`
	flatResult, err := eng.RunMemorySources(t.Context(), []compilers.Source{{Path: "openapi.json", Data: []byte(flat)}}, engine.RunOptions{Verify: true})
	require.NoError(t, err)
	splitResult, err := eng.RunMemorySources(t.Context(), []compilers.Source{{Path: "openapi.json", Data: []byte(split)}}, engine.RunOptions{Verify: true})
	require.NoError(t, err)
	assert.Empty(t, flatResult.Diagnostics)
	assert.Empty(t, splitResult.Diagnostics)
	assert.Equal(t, flatResult.Document.Types, splitResult.Document.Types)
}

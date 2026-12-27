// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/harness"
	"github.com/dexpace/morphic/internal/testspec"
)

// TestCheck_GivesEveryOracleAVerdict pins that a result accounts for every
// oracle, in the order Oracles lists them, whatever the spec: one that passes,
// one drawing an error, and one no compiler takes.
func TestCheck_GivesEveryOracleAVerdict(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, data string }{
		{"a spec that passes", testspec.OpenAPI30Empty},
		{"a spec drawing an error", testspec.OpenAPI31InvalidHeaderRequired},
		{"a source no compiler takes", "just some words\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := harness.Check(context.Background(), "spec.yaml", []byte(tc.data))

			oracles := make([]harness.Oracle, len(result.OracleResults))
			for i, oracleResult := range result.OracleResults {
				oracles[i] = oracleResult.Oracle
				assert.NotEqual(t, oracleResult.Evaluated(), oracleResult.Outcome == "", "%s: an outcome exactly when evaluated", oracleResult.Oracle)
			}
			assert.Equal(t, harness.Oracles(), oracles)
		})
	}
}

// TestSummary_CountsEachOraclesReach pins the summary's arithmetic and layout:
// per oracle, what it evaluated, failed and skipped, each skip by reason, most
// frequent first and alphabetical among equals, and a result lacking an
// oracle's entry counted as not reached by it.
func TestSummary_CountsEachOraclesReach(t *testing.T) {
	t.Parallel()
	ok := func(oracle harness.Oracle) harness.OracleResult {
		return harness.OracleResult{Oracle: oracle, Outcome: harness.OutcomeOK}
	}
	no := func(oracle harness.Oracle, why harness.SkipReason) harness.OracleResult {
		return harness.OracleResult{Oracle: oracle, SkipReason: why}
	}
	results := []harness.Result{
		{Spec: "a", OracleResults: []harness.OracleResult{
			ok(harness.OracleNoPanic), ok(harness.OracleInvariants),
			{Oracle: harness.OracleNoErrorDiagnostic, Outcome: harness.OutcomeErrorDiag, Detail: "x: y"},
			ok(harness.OracleRoundTrip), ok(harness.OracleDeterminism), ok(harness.OracleIdempotence),
			no(harness.OracleOrder, harness.SkipDuplicateKey), ok(harness.OracleSequenceOrder),
		}},
		{Spec: "b", OracleResults: []harness.OracleResult{
			ok(harness.OracleNoPanic), no(harness.OracleInvariants, harness.SkipNoDocument),
			ok(harness.OracleNoErrorDiagnostic), no(harness.OracleRoundTrip, harness.SkipNoDocument),
			ok(harness.OracleDeterminism), no(harness.OracleIdempotence, harness.SkipNoDocument),
			no(harness.OracleOrder, harness.SkipNothingToPermute),
			no(harness.OracleSequenceOrder, harness.SkipNothingToPermute),
		}},
		{Spec: "c", OracleResults: []harness.OracleResult{ok(harness.OracleNoPanic)}},
	}

	got := harness.Summary(results)

	// The name column is as wide as the longest oracle's name.
	row := func(name string, evaluated, failed, skipped int, why string) string {
		line := fmt.Sprintf("%-25s %9d %6d %7d", name, evaluated, failed, skipped)
		if why != "" {
			line += "  " + why
		}
		return line + "\n"
	}
	assert.Equal(t, ""+
		fmt.Sprintf("%-25s %9s %6s %7s\n", "oracle", "evaluated", "failed", "skipped")+
		row("no-panic", 3, 0, 0, "")+
		row("invariants", 1, 0, 2, "no document 1, not reached 1")+
		row("no-error-diagnostic", 2, 1, 1, "not reached 1")+
		row("round-trip", 1, 0, 2, "no document 1, not reached 1")+
		row("determinism", 2, 0, 1, "not reached 1")+
		row("idempotence", 1, 0, 2, "no document 1, not reached 1")+
		row("order-invariance", 0, 0, 3, "duplicate key 1, not reached 1, nothing to permute 1")+
		row("sequence-order-invariance", 1, 0, 2, "not reached 1, nothing to permute 1"),
		got)
}

// TestSummary_OrdersReasonsByHowOftenTheyDecline pins the order a row lists its
// reasons in, apart from the alphabet: the most frequent first.
func TestSummary_OrdersReasonsByHowOftenTheyDecline(t *testing.T) {
	t.Parallel()
	skipping := func(why harness.SkipReason) harness.Result {
		return harness.Result{OracleResults: []harness.OracleResult{{Oracle: harness.OracleOrder, SkipReason: why}}}
	}
	got := harness.Summary([]harness.Result{
		skipping(harness.SkipDuplicateKey),
		skipping(harness.SkipTooDeep), skipping(harness.SkipTooDeep),
	})
	assert.Contains(t, got, "too deep 2, duplicate key 1\n")
}

// TestReport_ListsEveryFindingOfAResult pins that a result's findings are each
// a line, in Check's order, and that a result finding nothing is one line of
// its outcome.
func TestReport_ListsEveryFindingOfAResult(t *testing.T) {
	t.Parallel()
	lines := reportLines(t, harness.Report([]harness.Result{
		{Spec: "a.yaml", Outcome: harness.OutcomeErrorDiag, Detail: "x/y: broken", OracleResults: []harness.OracleResult{
			{Oracle: harness.OracleNoPanic, Outcome: harness.OutcomeOK},
			{Oracle: harness.OracleNoErrorDiagnostic, Outcome: harness.OutcomeErrorDiag, Detail: "x/y: broken"},
			{Oracle: harness.OracleRoundTrip, SkipReason: harness.SkipNoDocument},
			{Oracle: harness.OracleOrder, Outcome: harness.OutcomeOrderDependent, Detail: "differs"},
		}},
		{Spec: "b.yaml", Outcome: harness.OutcomeOK, OracleResults: []harness.OracleResult{
			{Oracle: harness.OracleNoPanic, Outcome: harness.OutcomeOK},
		}},
	}))
	require.Len(t, lines, 3)
	assert.Equal(t, []string{
		"a.yaml error-diagnostic x/y: broken",
		"a.yaml order-dependent  differs",
		"b.yaml ok",
	}, lines)
}

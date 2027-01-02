// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/testspec"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/passes"
)

// TestOracle_EachFindsAnOutcomeOfItsOwn pins the table that names what each
// oracle finds: every oracle finds one outcome, no two the same, none of them
// OutcomeOK, and the table names nothing that is no oracle.
func TestOracle_EachFindsAnOutcomeOfItsOwn(t *testing.T) {
	t.Parallel()
	seen := map[Outcome]Oracle{}
	for _, oracle := range slices.Concat(Oracles(), CaseOracles()) {
		outcome, ok := failureOutcomes[oracle]
		require.True(t, ok, "%s finds nothing", oracle)
		assert.NotEqual(t, OutcomeOK, outcome, "%s finds ok", oracle)
		if other, dup := seen[outcome]; dup {
			t.Errorf("%s and %s both find %s", other, oracle, outcome)
		}
		seen[outcome] = oracle
	}
	assert.Len(t, failureOutcomes, len(seen), "the table names an oracle that is none")
}

// TestOracles_TheSequenceOrderOracleIsLast pins the oracle's place in the list
// and the outcome it finds: it follows the mapping order oracle, so the first
// finding Check meets is unchanged where only one of them finds.
func TestOracles_TheSequenceOrderOracleIsLast(t *testing.T) {
	t.Parallel()
	oracles := Oracles()
	require.GreaterOrEqual(t, len(oracles), 2)
	assert.Equal(t, []Oracle{OracleOrder, OracleSequenceOrder}, oracles[len(oracles)-2:])

	assert.Equal(t, OutcomeSequenceOrderDependent, failureOutcomes[OracleSequenceOrder])
	assert.Equal(t, Oracle("sequence-order-invariance"), OracleSequenceOrder)
	assert.Equal(t, Outcome("sequence-order-dependent"), OutcomeSequenceOrderDependent)
}

// TestOracleResult_InvalidConstructorArguments pins the constructors'
// assertions: a failure needs an oracle that fails and a detail to read, and a
// skip needs a reason.
func TestOracleResult_InvalidConstructorArguments(t *testing.T) {
	t.Parallel()
	assert.Panics(t, func() { failed("no-such-oracle", "detail") })
	assert.Panics(t, func() { failed(OracleOrder, "") })
	assert.Panics(t, func() { skipped(OracleOrder, "") })

	assert.Equal(t, OracleResult{Oracle: OracleOrder, Outcome: OutcomeOrderDependent, Detail: "d"}, failed(OracleOrder, "d"))
	assert.Equal(t, OracleResult{Oracle: OracleOrder, SkipReason: SkipTooDeep}, skipped(OracleOrder, SkipTooDeep))
	assert.Equal(t, passed(OracleOrder), OracleOrder.resultOf("ignored", true))
	assert.Equal(t, failed(OracleOrder, "d"), OracleOrder.resultOf("d", false))
}

// TestCheck_AnErrorDiagnosticStopsNoOracle pins #685: a spec drawing an error
// is held to every later oracle, and what each finds is reported beside the
// error, which stays the result's outcome.
func TestCheck_AnErrorDiagnosticStopsNoOracle(t *testing.T) {
	errorDiag := []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityError, "stub/broken", "the spec is wrong",
		ir.Provenance{Source: ir.NoSource})}
	compiles := 0
	swapCompile(t, func(context.Context, string, []byte, []passes.Pass) (*ir.Document, []ir.Diagnostic, error) {
		compiles++
		doc := soundDoc()
		doc.Diagnostics = errorDiag
		if compiles == 2 { // the determinism oracle's recompile
			doc.Name = "SecondCompile"
		}
		return doc, errorDiag, nil
	})

	result := Check(context.Background(), "spec", []byte("x"))

	assert.Equal(t, OutcomeErrorDiag, result.Outcome, result.Detail)
	assert.Equal(t, "stub/broken: the spec is wrong", result.Detail)
	assert.Equal(t, []Outcome{OutcomeErrorDiag, OutcomeNondeterministic}, failedIn(result))
	assert.Greater(t, compiles, 2, "the oracles after determinism compiled the spec too")
}

// TestCheck_ARefusalDeclinesWhatHoldsADocument pins what a refusal, an error
// and no document, leaves each oracle: those holding a document skip, and
// determinism and order-invariance compare the refusal's findings.
func TestCheck_ARefusalDeclinesWhatHoldsADocument(t *testing.T) {
	swapCompile(t, func(context.Context, string, []byte, []passes.Pass) (*ir.Document, []ir.Diagnostic, error) {
		return nil, []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityError, "stub/refused", "no",
			ir.Provenance{Source: ir.NoSource})}, nil
	})

	result := Check(context.Background(), "spec", []byte("a: 1\nb: 2\n"))

	assert.Equal(t, []OracleResult{
		passed(OracleNoPanic),
		skipped(OracleInvariants, SkipNoDocument),
		failed(OracleNoErrorDiagnostic, "stub/refused: no"),
		skipped(OracleRoundTrip, SkipNoDocument),
		passed(OracleDeterminism),
		skipped(OracleIdempotence, SkipNoDocument),
		passed(OracleOrder),
		skipped(OracleSequenceOrder, SkipNothingToPermute),
	}, result.OracleResults)
}

// TestCheck_ARefusedReencodingIsDeclined pins what the order oracle is told of
// the source: one that compiles to a document, rewritten to text the compile
// refuses, is the rewrite's failure, which a sweep counts, rather than two
// refusals that compare alike.
func TestCheck_ARefusedReencodingIsDeclined(t *testing.T) {
	const src = "a:\n  b: 1\n  c: 2\n" // indented otherwise than the encoder indents
	swapCompile(t, func(_ context.Context, _ string, data []byte, _ []passes.Pass) (*ir.Document, []ir.Diagnostic, error) {
		if string(data) == src {
			return soundDoc(), nil, nil
		}
		return nil, []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityError, "stub/refused", "no",
			ir.Provenance{Source: ir.NoSource})}, nil
	})

	result := Check(context.Background(), "spec", []byte(src))

	require.Len(t, result.OracleResults, len(Oracles()))
	assert.Equal(t, skipped(OracleOrder, SkipReencodingRefused), result.OracleResults[len(result.OracleResults)-2])
	assert.Equal(t, skipped(OracleSequenceOrder, SkipNothingToPermute), result.OracleResults[len(result.OracleResults)-1],
		"the source holds no sequence to swap, so the oracle never compiles a rewrite of it")
}

// TestCheck_AFaultEndingTheRunLeavesTheRestNotReached pins the oracle results
// of a run that ends early: a panic midway keeps the results given before it,
// a fault before the oracles leaves every one but no-panic not reached, and
// each result still holds one OracleResult per oracle.
func TestCheck_AFaultEndingTheRunLeavesTheRestNotReached(t *testing.T) {
	unreached := func(os ...Oracle) []OracleResult {
		vs := make([]OracleResult, 0, len(os))
		for _, oracle := range os {
			vs = append(vs, skipped(oracle, SkipNotReached))
		}
		return vs
	}
	t.Run("a panic in the determinism oracle's recompile", func(t *testing.T) {
		compiles := 0
		swapCompile(t, func(context.Context, string, []byte, []passes.Pass) (*ir.Document, []ir.Diagnostic, error) {
			compiles++
			if compiles > 1 {
				panic("recompile exploded")
			}
			return soundDoc(), nil, nil
		})

		result := Check(context.Background(), "spec", []byte("x"))

		require.Len(t, result.OracleResults, len(Oracles()))
		assert.Equal(t, OutcomePanic, result.OracleResults[0].Outcome)
		assert.Equal(t, result.OracleResults[0].Detail, result.Detail)
		assert.Equal(t, []OracleResult{passed(OracleInvariants), passed(OracleNoErrorDiagnostic), passed(OracleRoundTrip)},
			result.OracleResults[1:4])
		assert.Equal(t, unreached(OracleDeterminism, OracleIdempotence, OracleOrder, OracleSequenceOrder), result.OracleResults[4:])
	})
	t.Run("a Go error from the first compile", func(t *testing.T) {
		swapCompile(t, func(context.Context, string, []byte, []passes.Pass) (*ir.Document, []ir.Diagnostic, error) {
			return nil, nil, errors.New("compile boom")
		})

		result := Check(context.Background(), "spec", []byte("x"))

		assert.Equal(t, OutcomeError, result.Outcome)
		assert.Equal(t, append([]OracleResult{passed(OracleNoPanic)}, unreached(Oracles()[1:]...)...), result.OracleResults)
	})
	t.Run("a stage the verified run refuses", func(t *testing.T) {
		withPasses(t, faulting{first: func(own *ir.Document) *ir.Document {
			own.Types = ir.TypeRegistry{ir.TypeID("type/x/Key"): &ir.Any{ID: "type/x/Other"}}
			return own
		}})

		result := Check(context.Background(), "spec.yaml", []byte(testspec.OpenAPI31Ping))

		require.Len(t, result.OracleResults, len(Oracles()))
		assert.Equal(t, passed(OracleNoPanic), result.OracleResults[0])
		assert.Equal(t, OutcomeViolations, result.OracleResults[1].Outcome, "the engine's refusal is the invariants oracle's")
		assert.Equal(t, unreached(Oracles()[2:]...), result.OracleResults[2:], "the engine returns no document to evaluate")
	})
	t.Run("a caller's mistake", func(t *testing.T) {
		result := Check(context.Background(), "", []byte(testspec.OpenAPI30Empty))

		assert.Equal(t, OutcomeError, result.Outcome)
		assert.Equal(t, unreached(Oracles()...), result.OracleResults, "nothing ran, so not even no-panic evaluated")
	})
}

// TestDeterministic_ComparesARefusalsFindings pins what determinism holds a
// refusal to: the findings it returns in place of a document, which a rerun
// must return again.
func TestDeterministic_ComparesARefusalsFindings(t *testing.T) {
	refusal := func(code string) []ir.Diagnostic {
		return []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityError, code, "no", ir.Provenance{Source: ir.NoSource})}
	}
	for _, tc := range []struct {
		name      string
		recompile string
		ok        bool
	}{
		{"the same findings", "stub/refused", true},
		{"other findings", "stub/other", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			swapCompile(t, func(context.Context, string, []byte, []passes.Pass) (*ir.Document, []ir.Diagnostic, error) {
				return nil, refusal(tc.recompile), nil
			})

			detail, ok := deterministic(context.Background(), "s", []byte("x"), nil, refusal("stub/refused"))

			assert.Equal(t, tc.ok, ok, detail)
		})
	}
}

// failedIn is what each oracle that failed in result found, in Check's order.
func failedIn(result Result) []Outcome {
	var out []Outcome
	for _, oracleResult := range result.OracleResults {
		if oracleResult.Failed() {
			out = append(out, oracleResult.Outcome)
		}
	}
	return out
}

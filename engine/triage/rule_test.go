// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package triage_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/engine/triage"
	"github.com/dexpace/morphic/ir"
)

// override is a rule overriding the severity of every finding of code to sev.
func override(code string, sev ir.Severity) triage.Rule {
	return triage.Rule{Code: code, Severity: sev, Reason: "r"}
}

// TestNewRuleset_RefusesWhatNoRunCanApply pins each refusal to the clause that
// names it, so a check that stopped refusing one, or refused it for another
// reason, reddens its row.
func TestNewRuleset_RefusesWhatNoRunCanApply(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		rules []triage.Rule
		want  string
	}{
		{"no code", []triage.Rule{{Severity: ir.SeverityWarning, Reason: "r"}}, "names no code"},
		{"a wildcard", []triage.Rule{override("openapi/*", ir.SeverityInfo)}, "writes a wildcard"},
		{"a pointer that is no pointer",
			[]triage.Rule{{Code: "c", Pointer: "components", Severity: ir.SeverityInfo, Reason: "r"}},
			`pointer "components" is not an RFC 6901 JSON Pointer`},
		{"an escape escaping nothing",
			[]triage.Rule{{Code: "c", Pointer: "/a~2", Severity: ir.SeverityInfo, Reason: "r"}},
			"is not an RFC 6901 JSON Pointer"},
		{"two places",
			[]triage.Rule{{Code: "c", Pointer: "/a", Node: "service/x", Severity: ir.SeverityInfo, Reason: "r"}},
			"names a pointer and a node"},
		{"overrides and suppresses",
			[]triage.Rule{{Code: "c", Pointer: "/a", Severity: ir.SeverityInfo, Suppress: true, Reason: "r"}},
			"both overrides severity and suppresses"},
		{"suppresses everywhere", []triage.Rule{{Code: "c", Suppress: true, Reason: "r"}},
			"suppresses without naming a place"},
		{"does nothing", []triage.Rule{{Code: "c", Pointer: "/a", Reason: "r"}}, "neither overrides severity nor suppresses"},
		{"an unknown severity", []triage.Rule{override("c", "fatal")},
			`severity "fatal" is not one of error, warning, info`},
		{"no reason", []triage.Rule{{Code: "c", Severity: ir.SeverityInfo}}, "gives no reason"},
		{"a blank reason", []triage.Rule{{Code: "c", Severity: ir.SeverityInfo, Reason: " \t"}}, "gives no reason"},
		{"one place twice", []triage.Rule{
			{Code: "c", Pointer: "/a", Severity: ir.SeverityInfo, Reason: "r"},
			{Code: "c", Pointer: "/a", Suppress: true, Reason: "r"},
		}, "rule 1 (code \"c\"): rules the findings rule 0 rules"},
		{"one code twice", []triage.Rule{override("c", ir.SeverityInfo), override("d", ir.SeverityInfo), override("c", ir.SeverityError)},
			"rule 2 (code \"c\"): rules the findings rule 0 rules"},
		{"one node twice", []triage.Rule{
			{Code: "c", Node: "service/x", Severity: ir.SeverityInfo, Reason: "r"},
			{Code: "c", Node: "service/x", Severity: ir.SeverityError, Reason: "r"},
		}, "rules the findings rule 0 rules"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := triage.NewRuleset(tc.rules)
			require.ErrorIs(t, err, triage.ErrInvalidRule)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// TestNewRuleset_TakesEveryRuleItCanApply is the other side of each refusal: a
// rule one step from it is taken, so a check that refused too much reddens.
func TestNewRuleset_TakesEveryRuleItCanApply(t *testing.T) {
	t.Parallel()
	rules := []triage.Rule{
		override("c", ir.SeverityInfo),
		{Code: "c", Pointer: "/a~1b~0", Severity: ir.SeverityWarning, Reason: "r"},
		{Code: "c", Pointer: "/a", Suppress: true, Reason: "r"},
		{Code: "c", Node: "service/x", Suppress: true, Reason: "r"},
		{Code: "c", Node: "service/y", Severity: ir.SeverityError, Reason: "r"},
		override("d", ir.SeverityError),
	}
	_, err := triage.NewRuleset(rules)
	require.NoError(t, err)
	_, err = triage.NewRuleset(nil)
	require.NoError(t, err)
}

// TestNewRuleset_CopiesTheRules holds a ruleset to what it was built from: a
// caller writing into its list afterwards changes no severity.
func TestNewRuleset_CopiesTheRules(t *testing.T) {
	t.Parallel()
	rules := []triage.Rule{override("c", ir.SeverityInfo)}
	ruleset, err := triage.NewRuleset(rules)
	require.NoError(t, err)
	rules[0].Severity = ir.SeverityError

	findings, _ := ruleset.Apply([]ir.Diagnostic{{Severity: ir.SeverityError, Code: "c"}})
	require.Len(t, findings, 1)
	assert.Equal(t, ir.SeverityInfo, findings[0].Severity)
}

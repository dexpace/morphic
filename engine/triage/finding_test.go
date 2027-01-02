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

// finding is a diagnostic of code at sev, located by prov.
func finding(sev ir.Severity, code string, prov ir.Provenance) ir.Diagnostic {
	return ir.Diagnostic{Severity: sev, Code: code, Message: "m", Provenance: prov}
}

// ruled is what Apply made of one finding: its severity and the reason of the
// rule it met, "" for none.
type ruled struct {
	Severity   ir.Severity
	Suppressed bool
	Reason     string
}

// triaged returns what ruleset made of each of diags, failing the test unless
// each finding carries its diagnostic as it was reported.
func triaged(t *testing.T, ruleset triage.Ruleset, diags []ir.Diagnostic) ([]ruled, []triage.Rule) {
	t.Helper()
	findings, unused := ruleset.Apply(diags)
	require.Len(t, findings, len(diags), "a finding per diagnostic")
	got := make([]ruled, len(findings))
	for i, finding := range findings {
		require.Equal(t, diags[i], finding.Diagnostic, "finding %d carries its diagnostic as reported", i)
		got[i] = ruled{Severity: finding.Severity, Suppressed: finding.Suppressed}
		if finding.Rule != nil {
			got[i].Reason = finding.Rule.Reason
		}
	}
	return got, unused
}

// TestRuleset_ApplyMatchesTheMostPlacedRule pins which rule a finding meets: one
// at its pointer in the spec, then one at its node, then one naming its code
// alone, and none of another code.
func TestRuleset_ApplyMatchesTheMostPlacedRule(t *testing.T) {
	t.Parallel()
	ruleset, err := triage.NewRuleset([]triage.Rule{
		{Code: "c", Severity: ir.SeverityInfo, Reason: "wide"},
		{Code: "c", Pointer: "/a", Severity: ir.SeverityWarning, Reason: "at /a"},
		{Code: "c", Node: "service/x", Suppress: true, Reason: "on s/x"},
	})
	require.NoError(t, err)

	got, unused := triaged(t, ruleset, []ir.Diagnostic{
		finding(ir.SeverityError, "c", ir.Provenance{Pointer: "/a"}),
		finding(ir.SeverityError, "c", ir.Provenance{Pointer: "/b"}),
		finding(ir.SeverityError, "c", ir.Provenance{Source: ir.NoSource, Node: "service/x"}),
		finding(ir.SeverityError, "c", ir.Provenance{Pointer: "/a", Node: "service/x"}),
		finding(ir.SeverityError, "c", ir.Provenance{Pointer: "/b", Node: "service/x"}),
		finding(ir.SeverityError, "d", ir.Provenance{Pointer: "/a"}),
	})
	assert.Equal(t, []ruled{
		{ir.SeverityWarning, false, "at /a"},
		{ir.SeverityInfo, false, "wide"},
		{ir.SeverityError, true, "on s/x"},
		{ir.SeverityWarning, false, "at /a"},
		{ir.SeverityError, true, "on s/x"},
		{ir.SeverityError, false, ""},
	}, got)
	assert.Empty(t, unused)
}

// TestRuleset_ApplyPlacesAPointerInTheSpecAlone holds a pointer to the spec: the
// same pointer in another document, or on a finding naming no source, is
// another place, which only a rule naming the code alone rules.
func TestRuleset_ApplyPlacesAPointerInTheSpecAlone(t *testing.T) {
	t.Parallel()
	ruleset, err := triage.NewRuleset([]triage.Rule{
		{Code: "c", Pointer: "/a", Suppress: true, Reason: "in the spec"},
	})
	require.NoError(t, err)

	got, unused := triaged(t, ruleset, []ir.Diagnostic{
		finding(ir.SeverityError, "c", ir.Provenance{Source: 1, Pointer: "/a"}),
		finding(ir.SeverityError, "c", ir.Provenance{Source: ir.NoSource, Pointer: "/a"}),
	})
	assert.Equal(t, []ruled{{ir.SeverityError, false, ""}, {ir.SeverityError, false, ""}}, got)
	assert.Len(t, unused, 1, "a rule meeting no finding in the spec is unused")

	got, unused = triaged(t, ruleset, []ir.Diagnostic{
		finding(ir.SeverityError, "c", ir.Provenance{Pointer: "/a", WrittenBy: 1}),
	})
	assert.Equal(t, []ruled{{ir.SeverityError, true, "in the spec"}}, got,
		"a position an overlay wrote is still the spec's")
	assert.Empty(t, unused)
}

// TestRuleset_ApplyMatchesTheCodeExactly holds a code to its whole spelling: a
// rule names no code beneath it, nor one it is a prefix of.
func TestRuleset_ApplyMatchesTheCodeExactly(t *testing.T) {
	t.Parallel()
	ruleset, err := triage.NewRuleset([]triage.Rule{override("openapi/validation", ir.SeverityInfo)})
	require.NoError(t, err)

	got, unused := triaged(t, ruleset, []ir.Diagnostic{
		finding(ir.SeverityError, "openapi/validation/validation-required-field", ir.Provenance{}),
		finding(ir.SeverityError, "openapi/validatio", ir.Provenance{}),
		finding(ir.SeverityError, "OPENAPI/VALIDATION", ir.Provenance{}),
	})
	for i, ruledValue := range got {
		assert.Equal(t, ruled{ir.SeverityError, false, ""}, ruledValue, "finding %d", i)
	}
	assert.Len(t, unused, 1)
}

// TestRuleset_ApplyListsTheRulesNoFindingMet pins the unused list: each rule no
// finding met, in the order given, and none that met one, however many.
func TestRuleset_ApplyListsTheRulesNoFindingMet(t *testing.T) {
	t.Parallel()
	rules := []triage.Rule{
		override("unmet-first", ir.SeverityInfo),
		override("met", ir.SeverityInfo),
		{Code: "met", Pointer: "/x", Suppress: true, Reason: "unmet second"},
		override("unmet-third", ir.SeverityWarning),
	}
	ruleset, err := triage.NewRuleset(rules)
	require.NoError(t, err)

	_, unused := triaged(t, ruleset, []ir.Diagnostic{
		finding(ir.SeverityError, "met", ir.Provenance{Pointer: "/y"}),
		finding(ir.SeverityError, "met", ir.Provenance{Pointer: "/z"}),
	})
	assert.Equal(t, []triage.Rule{rules[0], rules[2], rules[3]}, unused)
}

// TestRuleset_ApplyLeavesAnUnruledFindingAsReported pins the zero ruleset, and a
// finding no rule meets, to its reported severity, an undeclared one included:
// judging it is the caller's.
func TestRuleset_ApplyLeavesAnUnruledFindingAsReported(t *testing.T) {
	t.Parallel()
	diags := []ir.Diagnostic{
		finding(ir.SeverityWarning, "c", ir.Provenance{}),
		finding("fatal", "c", ir.Provenance{}),
	}
	got, unused := triaged(t, triage.Ruleset{}, diags)
	assert.Equal(t, []ruled{{ir.SeverityWarning, false, ""}, {"fatal", false, ""}}, got)
	assert.Empty(t, unused)

	findings, unused := triage.Ruleset{}.Apply(nil)
	assert.Nil(t, findings)
	assert.Nil(t, unused)
}

// TestRuleset_ApplySharesNoRuleBetweenCalls holds each call's findings to rules
// of their own: writing through one call's Finding.Rule changes no other call.
func TestRuleset_ApplySharesNoRuleBetweenCalls(t *testing.T) {
	t.Parallel()
	ruleset, err := triage.NewRuleset([]triage.Rule{override("c", ir.SeverityInfo)})
	require.NoError(t, err)
	diags := []ir.Diagnostic{finding(ir.SeverityError, "c", ir.Provenance{})}

	first, _ := ruleset.Apply(diags)
	first[0].Rule.Severity = ir.SeverityError
	second, _ := ruleset.Apply(diags)
	assert.Equal(t, ir.SeverityInfo, second[0].Severity)
	assert.Equal(t, ir.SeverityInfo, second[0].Rule.Severity)
}

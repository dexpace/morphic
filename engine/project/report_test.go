// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package project_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/ir"
)

func TestValidateUpgradeReport_AdmitsOnlyTheUpgradeReports(t *testing.T) {
	t.Parallel()
	behind := func(code string) ir.Diagnostic {
		return ir.NewDiagnostic(ir.SeverityInfo, code, "moved", ir.Provenance{Source: ir.NoSource})
	}
	emptyRelated := behind(project.CodeConfigOutdated)
	emptyRelated.Related = make([]ir.Related, 0, 2)
	require.NoError(t, project.ValidateUpgradeReport(nil))
	require.NoError(t, project.ValidateUpgradeReport([]ir.Diagnostic{
		behind(project.CodeConfigOutdated), behind(plan.CodePolicyOutdated), emptyRelated,
	}))

	warning := behind(plan.CodePolicyOutdated)
	warning.Severity = ir.SeverityWarning
	sourced := behind(project.CodeConfigOutdated)
	sourced.Provenance.Source = 0
	namedNode := behind(project.CodeConfigOutdated)
	namedNode.Provenance.Node = "operation/listPets"
	longNode := behind(plan.CodePolicyOutdated)
	longNode.Provenance.Node = strings.Repeat("x", 100) + "/tail"
	withRelated := behind(plan.CodePolicyOutdated)
	withRelated.Related = []ir.Related{
		{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource, Node: "operation/listPets"}},
	}
	for _, tc := range []struct {
		name     string
		finding  ir.Diagnostic
		contains string
	}{
		{name: "another code", finding: behind("engine/other"), contains: "no upgrade report's code"},
		{name: "a target's", finding: behind("emitters/go/outdated-options-version"), contains: "no upgrade report's code"},
		{name: "a warning", finding: warning, contains: "not info"},
		{name: "a named source", finding: sourced, contains: "not ir.NoSource"},
		{name: "a named node", finding: namedNode, contains: `names node "operation/listPets", where an upgrade report reads no document`},
		{name: "a long node quoted by its tail", finding: longNode, contains: strconv.Quote("…" + strings.Repeat("x", 58) + "/tail")},
		{name: "related entries", finding: withRelated, contains: "carries 1 related entries, where an upgrade report names no place in a document"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := project.ValidateUpgradeReport([]ir.Diagnostic{behind(project.CodeConfigOutdated), tc.finding})
			require.ErrorContains(t, err, "project: upgrade report: finding 1 ")
			assert.ErrorContains(t, err, tc.contains)
		})
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package project

import (
	"fmt"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathfmt"
)

// ValidateUpgradeReport holds findings a caller hands a run beside a project
// config to what Decode reports: info findings naming no source, no node and no
// related entries, coded CodeConfigOutdated or plan.CodePolicyOutdated.
// Anything else is the caller's mistake, refused with an error naming the first
// finding that breaks it.
func ValidateUpgradeReport(findings []ir.Diagnostic) error {
	for index, finding := range findings {
		switch {
		case finding.Code != CodeConfigOutdated && finding.Code != plan.CodePolicyOutdated:
			return fmt.Errorf("project: upgrade report: finding %d is coded %.64q, no upgrade report's code", index, finding.Code)
		case finding.Severity != ir.SeverityInfo:
			return fmt.Errorf("project: upgrade report: finding %d is of severity %.64q, not info", index, finding.Severity)
		case finding.Provenance.Source != ir.NoSource:
			return fmt.Errorf("project: upgrade report: finding %d names source %d, not ir.NoSource", index, finding.Provenance.Source)
		case finding.Provenance.Node != "":
			return fmt.Errorf("project: upgrade report: finding %d names node %s, where an upgrade report reads no document",
				index, pathfmt.Quote(finding.Provenance.Node))
		case len(finding.Related) > 0:
			return fmt.Errorf("project: upgrade report: finding %d carries %d related entries, where an upgrade report names no place in a document",
				index, len(finding.Related))
		}
	}
	return nil
}

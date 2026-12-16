// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package project

import (
	"fmt"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
)

// CheckReport holds findings a caller hands a run beside a project to what
// Decode reports: info findings naming no source, coded CodeProjectBehind or
// plan.CodePolicyBehind. Anything else is the caller's mistake, refused with
// an error naming the first finding that breaks it.
func CheckReport(findings []ir.Diagnostic) error {
	for index, finding := range findings {
		switch {
		case finding.Code != CodeProjectBehind && finding.Code != plan.CodePolicyBehind:
			return fmt.Errorf("project report: finding %d is coded %.64q, no upgrade report's code", index, finding.Code)
		case finding.Severity != ir.SeverityInfo:
			return fmt.Errorf("project report: finding %d is of severity %.64q, not info", index, finding.Severity)
		case finding.Provenance.Source != ir.NoSource:
			return fmt.Errorf("project report: finding %d names source %d, not ir.NoSource", index, finding.Provenance.Source)
		}
	}
	return nil
}

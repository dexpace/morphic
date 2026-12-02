// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import "github.com/dexpace/morphic/ir"

// KeptReport is one report a keeping draws, paired by the keeping with the
// Unmodeled key of the entry it reports: a node's pending keeps draws it with
// that entry's pending keep, where the pending keep settles. A report of no
// entry the keeping keeps, its key "" or a key it holds no entry under, is left
// where it is drawn.
type KeptReport struct {
	Key        string
	Diagnostic ir.Diagnostic
}

// KeptReports is what keepings report, in the order drawn.
type KeptReports []KeptReport

// ReportsOf pairs each of diags, the reports of what one keeping keeps under
// key, with key, in order.
func ReportsOf(key string, diags ...ir.Diagnostic) KeptReports {
	out := make(KeptReports, len(diags))
	for i, diagnostic := range diags {
		out[i] = KeptReport{Key: key, Diagnostic: diagnostic}
	}
	return out
}

// Diagnostics returns the reports, in the order drawn, nil for none.
func (reports KeptReports) Diagnostics() []ir.Diagnostic {
	if len(reports) == 0 {
		return nil
	}
	out := make([]ir.Diagnostic, len(reports))
	for i, report := range reports {
		out[i] = report.Diagnostic
	}
	return out
}

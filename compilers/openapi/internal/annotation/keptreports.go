// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import "github.com/dexpace/morphic/ir"

// KeptReport is one report a keeping draws, paired with the Unmodeled key of
// the entry it reports, so PendingKeeps draws it where that entry's pending
// keep settles. A report keyed "" or by a key the keeping holds no entry under
// is left where it is drawn.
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

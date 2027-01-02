// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// TestCount_AKeptOrRefusedCountIsReportedOnce holds GitHub #1895's
// reproduction: a count no Constraints field states is kept or refused once,
// with one report naming it, whichever reader attempts it first. N, a number
// carried as text, keeps a count past 64 bits once under unimplemented with its
// info; N2, the same with a count past what a DecimalLiteral holds, and S, such a count
// on a node its position owns, each draw the one unpreservable error, at the
// count, and keep nothing.
func TestCount_AKeptOrRefusedCountIsReportedOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, schema string
		kept         ir.UnmodeledReason
		severity     ir.Severity
		code         string
	}{
		{"N", "{type: string, format: int64, maxLength: 100000000000000000000000}", ir.ReasonUnimplemented, ir.SeverityInfo, ""},
		{"N2", "{type: string, format: int64, maxLength: 1e1000000000000000000}", "", ir.SeverityError, diag.UnpreservableConstruct},
		{"S", "{type: string, format: x-f, maxLength: 1e1000000000000000000}", "", ir.SeverityError, diag.UnpreservableConstruct},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := compileAnnotationSpec(t, "count", admissionSpec("3.1.0", "", tc.name+": "+tc.schema))
			var reports []ir.Diagnostic
			for _, diagnostic := range diags {
				if strings.Contains(diagnostic.Message, "maxLength") {
					reports = append(reports, diagnostic)
				}
			}
			if !assert.Len(t, reports, 1, "one report names the count: %v", reports) {
				return
			}
			assert.Equal(t, tc.severity, reports[0].Severity)
			if tc.code != "" {
				assert.Equal(t, tc.code, reports[0].Code)
				assert.Equal(t, "/components/schemas/"+tc.name+"/maxLength", string(reports[0].Provenance.Pointer), "refused at the count")
			}
			kept := keptUnderKey(doc, "openapi:maxLength")
			if tc.kept == "" {
				assert.Empty(t, kept, "a refused count is kept nowhere")
				return
			}
			assert.Equal(t, []ir.UnmodeledReason{tc.kept}, kept, "the count is kept once, under the reason its report names")
		})
	}
}

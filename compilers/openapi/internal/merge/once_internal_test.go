// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// TestReportOnce_SaysEachFoldReportOnce pins what a run's member fold reports
// once pruning is done: reports alike but for the members they decided, under
// any code, are said once, where the first is, with how many and every member
// in ascending order; one deciding one member keeps it; two differing in what
// they say, where they sit or what they kept are two; a decided entry naming
// no member a model holds goes, and so does a report left deciding none; one
// about one declaration says how many models compose it; and every report
// deciding nothing stays, in order, repeats too.
func TestReportOnce_SaysEachFoldReportOnce(t *testing.T) {
	t.Parallel()
	types := ir.TypeRegistry{"type/M": &ir.Model{ID: "type/M", Properties: []ir.Property{{ID: "property/M"}, {ID: "property/N"}}},
		"type/O": &ir.Model{ID: "type/O", Properties: []ir.Property{{ID: "property/O"}}}, "type/S": &ir.Scalar{ID: "type/S"}}
	conflict := func(source int, message string) ir.Diagnostic {
		return ir.Diagnostic{Severity: ir.SeverityWarning, Code: diag.ConflictingRedecl, Message: message,
			Provenance: ir.Provenance{Source: source, Pointer: "/C/properties/p"}}
	}
	other := ir.Diagnostic{Severity: ir.SeverityInfo, Code: diag.DegradedConstruct, Message: "o",
		Provenance: ir.Provenance{Pointer: "/M/allOf/0", Node: "property/M"}}
	refusal := func(decided ...string) ir.Diagnostic {
		diagnostic := concerning(ir.Diagnostic{Severity: ir.SeverityInfo, Code: diag.DegradedConstruct, Message: "r",
			Provenance: ir.Provenance{Pointer: "/C/properties/p"}}, "", decided...)
		diagnostic.Related = diagnostic.Related[1:]
		return diagnostic
	}
	for name, tc := range map[string]struct{ in, want []ir.Diagnostic }{
		"none": {in: []ir.Diagnostic{other, other}, want: []ir.Diagnostic{other, other}},
		"one model": {
			in:   []ir.Diagnostic{concerning(conflict(0, "x"), "/K", "property/M")},
			want: []ir.Diagnostic{concerning(conflict(0, "x"), "/K", "property/M")},
		},
		"three models, listed in order": {
			in: []ir.Diagnostic{other, concerning(conflict(0, "x"), "/K", "property/O"), other, concerning(conflict(0, "x"), "/K", "property/M"),
				concerning(conflict(0, "x"), "/K", "property/N")},
			want: []ir.Diagnostic{other, concerning(conflict(0, "x; the same holds at each of 3 models composing both"), "/K",
				"property/M", "property/N", "property/O"), other},
		},
		"what they say differs": {
			in:   []ir.Diagnostic{concerning(conflict(0, "x"), "/K", "property/M"), concerning(conflict(0, "y"), "/K", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, "x"), "/K", "property/M"), concerning(conflict(0, "y"), "/K", "property/N")},
		},
		"where they sit differs": {
			in:   []ir.Diagnostic{concerning(conflict(0, "x"), "/K", "property/M"), concerning(conflict(1, "x"), "/K", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, "x"), "/K", "property/M"), concerning(conflict(1, "x"), "/K", "property/N")},
		},
		"what they kept differs": {
			in:   []ir.Diagnostic{concerning(conflict(0, "x"), "/K", "property/M"), concerning(conflict(0, "x"), "/L", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, "x"), "/K", "property/M"), concerning(conflict(0, "x"), "/L", "property/N")},
		},
		"a member pruning removed": {
			in: []ir.Diagnostic{concerning(conflict(0, "x"), "/K", "property/Gone"), concerning(conflict(0, "x"), "/K", "property/M"),
				concerning(conflict(0, "x"), "/K", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, "x; the same holds at each of 2 models composing both"), "/K", "property/M", "property/N")},
		},
		"a report deciding only what no model holds": {
			in:   []ir.Diagnostic{concerning(conflict(0, "x"), "/K", "property/Gone", "type/S"), other},
			want: []ir.Diagnostic{other},
		},
		"a report about one declaration": {
			in: []ir.Diagnostic{refusal("property/N"), refusal("property/M")},
			want: []ir.Diagnostic{{Severity: ir.SeverityInfo, Code: diag.DegradedConstruct, Message: "r; the same holds at each of 2 models composing it",
				Provenance: ir.Provenance{Pointer: "/C/properties/p"}, Related: refusal("property/M", "property/N").Related}},
		},
	} {
		if diff := cmp.Diff(tc.want, ReportOnce(tc.in, types)); diff != "" {
			t.Errorf("%s (-want +got):\n%s", name, diff)
		}
	}
}

// concerning is diagnostic concerning the declaration kept at kept and the
// members decided, in the order a fold and ReportOnce list them.
func concerning(diagnostic ir.Diagnostic, kept jsontext.Pointer, decided ...string) ir.Diagnostic {
	diagnostic.Related = []ir.Related{{Role: ir.RelatedKept, Provenance: ir.Provenance{Pointer: kept}}}
	for _, node := range decided {
		diagnostic.Related = append(diagnostic.Related, ir.Related{Role: ir.RelatedDecided, Provenance: ir.Provenance{Source: ir.NoSource, Node: node}})
	}
	return diagnostic
}

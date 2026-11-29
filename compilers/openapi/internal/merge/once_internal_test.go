// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// TestReportOnce_SaysEachFoldReportOnce pins what a run's member fold reports
// once pruning is done: reports alike but for the members they decided are
// said once, where the first is, with how many and every member in ascending
// order, a member two decided listed once; one deciding one member keeps it;
// two differing in what they say, where they sit or what they kept are two; a
// decided entry naming no member held goes, and so does a report left
// deciding none, but an error, kept with no decided entry; one about one
// declaration says how many models compose it; and every report deciding
// nothing stays, in order.
func TestReportOnce_SaysEachFoldReportOnce(t *testing.T) {
	t.Parallel()
	types := ir.TypeRegistry{"type/M": &ir.Model{ID: "type/M", Properties: []ir.Property{{ID: "property/M", WireName: "p"}, {ID: "property/N", WireName: "p"}}},
		"type/O": &ir.Model{ID: "type/O", Properties: []ir.Property{{ID: "property/O", WireName: "p"}}}, "type/S": &ir.Scalar{ID: "type/S"}}
	const (
		x       = `declarations of field "p" disagree`
		y       = `declarations of field "p" give its default differently`
		r       = `the merge cannot show that the type the declarations of field "p" merge to admits the default`
		several = `; the same holds at each of %d models composing field "p"`
	)
	conflict := func(source int, message string) ir.Diagnostic {
		return ir.Diagnostic{Severity: ir.SeverityWarning, Code: diag.ConflictingRedecl, Message: message,
			Provenance: ir.Provenance{Source: source, Pointer: "/C/properties/p"}}
	}
	other := ir.Diagnostic{Severity: ir.SeverityInfo, Code: diag.DegradedConstruct, Message: "o",
		Provenance: ir.Provenance{Pointer: "/M/allOf/0", Node: "property/M"}}
	refusal := func(decided ...string) ir.Diagnostic {
		diagnostic := concerning(ir.Diagnostic{Severity: ir.SeverityInfo, Code: diag.DegradedConstruct, Message: r,
			Provenance: ir.Provenance{Pointer: "/C/properties/p"}}, "", decided...)
		diagnostic.Related = diagnostic.Related[1:]
		return diagnostic
	}
	budgetError := func(decided ...string) ir.Diagnostic {
		diagnostic := concerning(ir.Diagnostic{Severity: ir.SeverityError, Code: diag.BudgetExceeded, Message: "b",
			Provenance: ir.Provenance{Pointer: "/C/properties/p"}}, "", decided...)
		diagnostic.Related = diagnostic.Related[1:]
		return diagnostic
	}
	for name, tc := range map[string]struct{ in, want []ir.Diagnostic }{
		"none": {in: []ir.Diagnostic{other, other}, want: []ir.Diagnostic{other, other}},
		"one model": {
			in:   []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/M")},
			want: []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/M")},
		},
		"three models, listed in order": {
			in: []ir.Diagnostic{other, concerning(conflict(0, x), "/K", "property/O"), other, concerning(conflict(0, x), "/K", "property/M"),
				concerning(conflict(0, x), "/K", "property/N")},
			want: []ir.Diagnostic{other, concerning(conflict(0, x+fmt.Sprintf(several, 3)), "/K",
				"property/M", "property/N", "property/O"), other},
		},
		"what they say differs": {
			in:   []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/M"), concerning(conflict(0, y), "/K", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/M"), concerning(conflict(0, y), "/K", "property/N")},
		},
		"where they sit differs": {
			in:   []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/M"), concerning(conflict(1, x), "/K", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/M"), concerning(conflict(1, x), "/K", "property/N")},
		},
		"what they kept differs": {
			in:   []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/M"), concerning(conflict(0, x), "/L", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/M"), concerning(conflict(0, x), "/L", "property/N")},
		},
		"one member decided twice": {
			in:   []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/M"), concerning(conflict(0, x), "/K", "property/M")},
			want: []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/M")},
		},
		"a member pruning removed": {
			in: []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/Gone"), concerning(conflict(0, x), "/K", "property/M"),
				concerning(conflict(0, x), "/K", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, x+fmt.Sprintf(several, 2)), "/K", "property/M", "property/N")},
		},
		"a report deciding only what no model holds": {
			in:   []ir.Diagnostic{concerning(conflict(0, x), "/K", "property/Gone", "type/S"), other},
			want: []ir.Diagnostic{other},
		},
		"an error deciding only what no model holds": {
			in:   []ir.Diagnostic{budgetError("property/Gone", "type/S"), other},
			want: []ir.Diagnostic{budgetError(), other},
		},
		"a report about one declaration": {
			in: []ir.Diagnostic{refusal("property/N"), refusal("property/M")},
			want: []ir.Diagnostic{{Severity: ir.SeverityInfo, Code: diag.DegradedConstruct, Message: r + fmt.Sprintf(several, 2),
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

// TestReportOnce_NamesTheFieldAMergedReportIsAbout pins how a report said once
// for two models names what they compose: by the field, whatever number of
// declarations it is about, so a budget report leaving one declaration
// unjudged, one leaving two and a disjoint-visibility report naming two all
// end alike. Each report is the fold's own, listed as deciding a member of
// each model.
func TestReportOnce_NamesTheFieldAMergedReportIsAbout(t *testing.T) {
	t.Parallel()
	types := ir.TypeRegistry{"type/M": &ir.Model{ID: "type/M", Properties: []ir.Property{{ID: "property/M", WireName: "data"}, {ID: "property/N", WireName: "data"}}}}
	pastTheBound := func(unjudged int) []declaration {
		decls := make([]declaration, 0, maxFoldDeclarations+unjudged)
		for range maxFoldDeclarations {
			decls = append(decls, declaration{property: declared("data", "type/primitive/string", "/A/data"), source: written(`{}`)})
		}
		for i := range unjudged {
			at := "/U" + strconv.Itoa(i) + "/data"
			decls = append(decls, declaration{property: declared("data", "type/primitive/string", at), source: written(`{}`)})
		}
		return decls
	}
	restricted := func(at string, lifecycle ir.Lifecycle) declaration {
		property := declared("data", "type/primitive/string", at)
		property.Visibility = ir.Visibility{Only: []ir.Lifecycle{lifecycle}}
		return declaration{property: property, source: written(`{}`)}
	}
	for name, tc := range map[string]struct {
		decls []declaration
		code  string
	}{
		"a budget report leaving one declaration unjudged": {decls: pastTheBound(1), code: diag.BudgetExceeded},
		"a budget report leaving two unjudged":             {decls: pastTheBound(2), code: diag.BudgetExceeded},
		"a disjoint-visibility report naming two declarations": {decls: []declaration{restricted("/A/data", ir.LifecycleRead),
			restricted("/B/data", ir.LifecycleCreate)}, code: diag.DisjointVisibility},
	} {
		stubbed, _ := stubMerger(membersRegistry())
		_, diags := stubbed.foldAt(tc.decls, "/M/allOf/properties/data", nil)
		reports := slices.DeleteFunc(diags, func(diagnostic ir.Diagnostic) bool { return diagnostic.Code != tc.code })
		require.Len(t, reports, 1, name)
		reports[0].Related = slices.Clip(reports[0].Related)

		got := ReportOnce(slices.Concat(deciding(slices.Clone(reports), "property/M"), deciding(slices.Clone(reports), "property/N")), types)

		require.Len(t, got, 1, name)
		assert.True(t, strings.HasSuffix(got[0].Message, `; the same holds at each of 2 models composing field "data"`), "%s: %s", name, got[0].Message)
	}
}

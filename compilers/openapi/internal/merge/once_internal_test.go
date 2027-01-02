// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"path"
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
// said once, where the first is, naming the field and each model holding a
// member, and listing every member once, in ascending order; two differing in
// what they say, where they sit or what they kept are two; a decided entry
// naming no member held goes, and so does a report left deciding none, but an
// error, kept naming no model; and every report deciding nothing stays, in
// order.
func TestReportOnce_SaysEachFoldReportOnce(t *testing.T) {
	t.Parallel()
	types := ir.TypeRegistry{"type/M": &ir.Model{ID: "type/M", Properties: []ir.Property{{ID: "property/M", WireName: "p"}, {ID: "property/N", WireName: "p"}}},
		"type/O": &ir.Model{ID: "type/O", Properties: []ir.Property{{ID: "property/O", WireName: "p"}}}, "type/S": &ir.Scalar{ID: "type/S"}}
	const (
		x = `: /K and /C/properties/p disagree: conflicting maximum (1 and 2)`
		y = `: /K and /C/properties/p give its default differently`
		r = `: the merge cannot show that the type its declarations merge to admits the default /C/properties/p gives`
	)
	field := func(models, rest string) string { return `field "p"` + models + rest }
	conflict := func(source int, message string) ir.Diagnostic {
		return ir.Diagnostic{Severity: ir.SeverityWarning, Code: diag.ConflictingRedeclaration, Message: message,
			Provenance: ir.Provenance{Source: source, Pointer: "/C/properties/p"}}
	}
	other := ir.Diagnostic{Severity: ir.SeverityInfo, Code: diag.DegradedConstruct, Message: "o",
		Provenance: ir.Provenance{Pointer: "/M/allOf/0", Node: "property/M"}}
	refusal := func(message string, decided ...string) ir.Diagnostic {
		diagnostic := concerning(ir.Diagnostic{Severity: ir.SeverityInfo, Code: diag.DegradedConstruct, Message: message,
			Provenance: ir.Provenance{Pointer: "/C/properties/p"}}, "", decided...)
		diagnostic.Related = diagnostic.Related[1:]
		return diagnostic
	}
	budgetError := func(message string, decided ...string) ir.Diagnostic {
		diagnostic := concerning(ir.Diagnostic{Severity: ir.SeverityError, Code: diag.BudgetExceeded, Message: message,
			Provenance: ir.Provenance{Pointer: "/C/properties/p"}}, "", decided...)
		diagnostic.Related = diagnostic.Related[1:]
		return diagnostic
	}
	for name, tc := range map[string]struct{ in, want []ir.Diagnostic }{
		"none": {in: []ir.Diagnostic{other, other}, want: []ir.Diagnostic{other, other}},
		"one model": {
			in:   []ir.Diagnostic{concerning(conflict(0, field("", x)), "/K", "property/M")},
			want: []ir.Diagnostic{concerning(conflict(0, field(" of /M", x)), "/K", "property/M")},
		},
		"three models, listed in order": {
			in: []ir.Diagnostic{other, concerning(conflict(0, field("", x)), "/K", "property/O"), other,
				concerning(conflict(0, field("", x)), "/K", "property/M"), concerning(conflict(0, field("", x)), "/K", "property/N")},
			want: []ir.Diagnostic{other, concerning(conflict(0, field(" of /M, /N and /O", x)), "/K",
				"property/M", "property/N", "property/O"), other},
		},
		"what they say differs": {
			in: []ir.Diagnostic{concerning(conflict(0, field("", x)), "/K", "property/M"), concerning(conflict(0, field("", y)), "/K", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, field(" of /M", x)), "/K", "property/M"),
				concerning(conflict(0, field(" of /N", y)), "/K", "property/N")},
		},
		"where they sit differs": {
			in: []ir.Diagnostic{concerning(conflict(0, field("", x)), "/K", "property/M"), concerning(conflict(1, field("", x)), "/K", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, field(" of /M", x)), "/K", "property/M"),
				concerning(conflict(1, field(" of /N in a.yaml", x)), "/K", "property/N")},
		},
		"what they kept differs": {
			in: []ir.Diagnostic{concerning(conflict(0, field("", x)), "/K", "property/M"), concerning(conflict(0, field("", x)), "/L", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, field(" of /M", x)), "/K", "property/M"),
				concerning(conflict(0, field(" of /N", x)), "/L", "property/N")},
		},
		"one member decided twice": {
			in:   []ir.Diagnostic{concerning(conflict(0, field("", x)), "/K", "property/M"), concerning(conflict(0, field("", x)), "/K", "property/M")},
			want: []ir.Diagnostic{concerning(conflict(0, field(" of /M", x)), "/K", "property/M")},
		},
		"a member pruning removed": {
			in: []ir.Diagnostic{concerning(conflict(0, field("", x)), "/K", "property/Gone"), concerning(conflict(0, field("", x)), "/K", "property/M"),
				concerning(conflict(0, field("", x)), "/K", "property/N")},
			want: []ir.Diagnostic{concerning(conflict(0, field(" of /M and /N", x)), "/K", "property/M", "property/N")},
		},
		"a report deciding only what no model holds": {
			in:   []ir.Diagnostic{concerning(conflict(0, field("", x)), "/K", "property/Gone", "type/S"), other},
			want: []ir.Diagnostic{other},
		},
		"an error deciding only what no model holds": {
			in:   []ir.Diagnostic{budgetError("b", "property/Gone", "type/S"), other},
			want: []ir.Diagnostic{budgetError("b"), other},
		},
		"a report not opening with the field": {
			in:   []ir.Diagnostic{budgetError("b", "property/N"), budgetError("b", "property/M")},
			want: []ir.Diagnostic{budgetError(field(" of /M and /N", ": b"), "property/M", "property/N")},
		},
		"a report about one declaration": {
			in:   []ir.Diagnostic{refusal(field("", r), "property/N"), refusal(field("", r), "property/M")},
			want: []ir.Diagnostic{refusal(field(" of /M and /N", r), "property/M", "property/N")},
		},
	} {
		if diff := cmp.Diff(tc.want, ReportOnce(tc.in, types, []ir.SourceInfo{{Path: "a.yaml"}, {Path: "b.yaml"}})); diff != "" {
			t.Errorf("%s (-want +got):\n%s", name, diff)
		}
	}
}

// TestReportOnce_NamesEachModelOnceByItsPlace pins how a report said once names
// the models holding its members: by their places, in the documents' order and
// then the pointers', whatever order their IDs list them in, each place once,
// though two models sit at it, and one in another document than the report's
// with that document's name.
func TestReportOnce_NamesEachModelOnceByItsPlace(t *testing.T) {
	t.Parallel()
	types := ir.TypeRegistry{"type/M": &ir.Model{ID: "type/M", Properties: []ir.Property{
		{ID: "property/A", WireName: "p"}, {ID: "property/B", WireName: "p"}, {ID: "property/C", WireName: "p"}, {ID: "property/D", WireName: "p"},
	}}}
	report := ir.Diagnostic{Severity: ir.SeverityWarning, Code: diag.ConflictingRedeclaration, Message: `field "p": x`,
		Provenance: ir.Provenance{Source: 0, Pointer: "/C/properties/p"}}
	decided := func(node string, source int, pointer jsontext.Pointer) ir.Diagnostic {
		diagnostic := report
		diagnostic.Related = []ir.Related{{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: source, Pointer: pointer, Node: node}}}
		return diagnostic
	}

	got := ReportOnce([]ir.Diagnostic{decided("property/A", 1, "/Y"), decided("property/B", 0, "/Z"), decided("property/C", 0, "/Y"),
		decided("property/D", 0, "/Y")}, types, []ir.SourceInfo{{Path: "a.yaml"}, {Path: "b.yaml"}})

	require.Len(t, got, 1)
	assert.Equal(t, `field "p" of /Y, /Z and /Y in b.yaml: x`, got[0].Message)
}

// concerning is diagnostic concerning the declaration kept at kept and the
// members decided, in the order a fold and ReportOnce list them, each at the
// place of a model named for it, property/M's at /M.
func concerning(diagnostic ir.Diagnostic, kept jsontext.Pointer, decided ...string) ir.Diagnostic {
	diagnostic.Related = []ir.Related{{Role: ir.RelatedPrevailing, Provenance: ir.Provenance{Pointer: kept}}}
	for _, node := range decided {
		model := jsontext.Pointer("/" + path.Base(node))
		diagnostic.Related = append(diagnostic.Related, ir.Related{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Pointer: model, Node: node}})
	}
	return diagnostic
}

// TestReportOnce_NamesTheFieldAMergedReportIsAbout pins how a report said once
// for two models names what they compose: by the field and the two models,
// whatever number of declarations it is about, so a budget report leaving one
// declaration unjudged, one leaving two and a disjoint-visibility report
// naming two all open alike. Each report is the fold's own, listed as deciding
// a member of each model.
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
		_, _, diags := stubbed.foldAt(tc.decls, "/M/allOf/properties/data", nil)
		reports := slices.DeleteFunc(diags, func(diagnostic ir.Diagnostic) bool { return diagnostic.Code != tc.code })
		require.Len(t, reports, 1, name)
		reports[0].Related = slices.Clip(reports[0].Related)

		got := ReportOnce(slices.Concat(deciding(slices.Clone(reports), "property/M", ptrAt("/M")),
			deciding(slices.Clone(reports), "property/N", ptrAt("/N"))), types, nil)

		require.Len(t, got, 1, name)
		assert.True(t, strings.HasPrefix(got[0].Message, `field "data" of /M and /N`), "%s: %s", name, got[0].Message)
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapi_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// foldReport is what a test reads of a report of the member fold: its
// severity, code and site, the node it names beside its place, and each entry
// of what it concerns, by role and place or node, and its message.
type foldReport struct {
	Severity ir.Severity
	Code     string
	At       string
	Node     string
	Related  []string
	Message  string
}

// foldReportsOf compiles src and returns its reports of the member fold, the
// two codes the fold reports a pair under, sorted by site and then message.
func foldReportsOf(t *testing.T, src string) []foldReport {
	t.Helper()
	_, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
	require.NoError(t, err)
	var out []foldReport
	for _, diagnostic := range diags {
		if diagnostic.Code != "openapi/degraded-construct" && diagnostic.Code != "openapi/conflicting-redeclaration" {
			continue
		}
		if !strings.HasPrefix(diagnostic.Message, "declarations of field") {
			continue
		}
		report := foldReport{Severity: diagnostic.Severity, Code: diagnostic.Code, At: string(diagnostic.Provenance.Pointer),
			Node: diagnostic.Provenance.Node, Message: diagnostic.Message}
		for _, related := range diagnostic.Related {
			report.Related = append(report.Related, string(related.Role)+" "+string(related.Provenance.Pointer)+related.Provenance.Node)
		}
		out = append(out, report)
	}
	slices.SortFunc(out, func(a, b foldReport) int { return strings.Compare(a.At+a.Message, b.At+b.Message) })
	return out
}

// foldSpec is a 3.1 document declaring schemas.
func foldSpec(schemas ...string) string {
	return openapitest.ComponentSpec("    " + strings.Join(schemas, "\n    ") + "\n")
}

// The schemas the probes below share: Base and Other each declare id with
// another description, and the models compose the two.
const (
	foldBase  = "Base: {type: object, properties: {id: {type: string, description: first}}}"
	foldOther = "Other: {type: object, properties: {id: {type: string, description: second}}}"
	foldAB    = "{allOf: [{$ref: '#/components/schemas/Base'}, {$ref: '#/components/schemas/Other'}]}"
	foldBA    = "{allOf: [{$ref: '#/components/schemas/Other'}, {$ref: '#/components/schemas/Base'}]}"
)

// composedID is the ID of the member a composed model's fold mints for wire.
func composedID(model, wire string) string {
	return "property/composed/components/schemas/" + model + "/allOf/properties/" + wire
}

// TestFoldReports_SitAtTheDeclarationAndAreSaidOnce pins what a report of the
// member fold names (docs/compilers/openapi.md#allof-redeclared-property): it
// sits where the declaration it is about is written, never at the entry
// bringing it, names no node beside that place, and carries the place of the
// declaration whose say was kept, the first written of those agreeing with it,
// and each member it decided, by ID. Reports alike but for what they decided
// are said once, after pruning, which drops a member the document no longer
// holds and a report left deciding none.
func TestFoldReports_SitAtTheDeclarationAndAreSaidOnce(t *testing.T) {
	t.Parallel()
	describedOnce := func(models ...string) foldReport {
		report := foldReport{Severity: ir.SeverityInfo, Code: "openapi/degraded-construct", At: "/components/schemas/Base/properties/id",
			Related: []string{"kept /components/schemas/Other/properties/id"},
			Message: `declarations of field "id" give its description differently; kept the one the declaration at ` +
				`/components/schemas/Other/properties/id gives over the one at /components/schemas/Base/properties/id, which ` +
				`stays declared on its model`}
		for _, model := range models {
			report.Related = append(report.Related, "decided "+composedID(model, "id"))
		}
		if len(models) > 1 {
			report.Message += "; the same holds at each of " + strconv.Itoa(len(models)) + " models composing both"
		}
		return report
	}
	conflictP := func(kept string) []foldReport {
		return []foldReport{{Severity: ir.SeverityWarning, Code: "openapi/conflicting-redeclaration", At: "/components/schemas/B/properties/p",
			Related: []string{"kept " + kept, "decided " + composedID("W", "p")},
			Message: `declarations of field "p" disagree: incompatible types type/primitive/string and type/primitive/integer; ` +
				`kept what the declaration at ` + kept + ` says over the one at /components/schemas/B/properties/p, which stays ` +
				`declared on its model`}}
	}
	const (
		stringP  = "{type: object, properties: {p: {type: string}}}"
		integerP = "{type: object, properties: {p: {type: integer}}}"
	)
	for _, tc := range []struct {
		name, src string
		want      []foldReport
	}{
		{name: "three models composing two declarations", want: []foldReport{describedOnce("A", "B", "C")},
			src: foldSpec(foldBase, foldOther, "A: "+foldAB, "B: "+foldAB, "C: "+foldAB)},
		{name: "the same, declared in the other order", want: []foldReport{describedOnce("A", "B", "C")},
			src: foldSpec("C: "+foldAB, "B: "+foldAB, "A: "+foldAB, foldOther, foldBase)},
		{name: "one model composing them the other way round", src: foldSpec(foldBase, foldOther, "A: "+foldAB, "B: "+foldBA, "C: "+foldAB),
			want: []foldReport{describedOnce("A", "C"), {Severity: ir.SeverityInfo, Code: "openapi/degraded-construct",
				At: "/components/schemas/Other/properties/id", Related: []string{"kept /components/schemas/Base/properties/id", "decided " + composedID("B", "id")},
				Message: `declarations of field "id" give its description differently; kept the one the declaration at ` +
					`/components/schemas/Base/properties/id gives over the one at /components/schemas/Other/properties/id, which ` +
					`stays declared on its model`}}},
		{name: "a member a part's composition settled, at the part", want: []foldReport{{Severity: ir.SeverityWarning,
			Code: "openapi/conflicting-redeclaration", At: "/components/schemas/W",
			Related: []string{"kept /components/schemas/R/properties/id", "decided " + composedID("V1", "id"), "decided " + composedID("V2", "id")},
			Message: `declarations of field "id" disagree: incompatible types type/primitive/integer and type/primitive/string; ` +
				`kept what the declaration at /components/schemas/R/properties/id says over the one at /components/schemas/W, which ` +
				`stays declared on its model; the same holds at each of 2 models composing both`}},
			src: foldSpec("P: {type: object, properties: {id: {type: string}}}", "Q: {type: object, properties: {id: {type: string}}}",
				"R: {type: object, properties: {id: {type: integer}}}",
				"W: {allOf: [{$ref: '#/components/schemas/P'}, {$ref: '#/components/schemas/Q'}]}",
				"V1: {allOf: [{$ref: '#/components/schemas/W'}, {$ref: '#/components/schemas/R'}]}",
				"V2: {allOf: [{$ref: '#/components/schemas/W'}, {$ref: '#/components/schemas/R'}]}")},
		{name: "the kept declaration is the first written of those agreeing", want: conflictP("/components/schemas/A/properties/p"),
			src: foldSpec("A: "+stringP, "B: "+integerP, "C: "+stringP,
				"W: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/C'}]}")},
		{name: "the same with the agreeing entries reversed", want: conflictP("/components/schemas/A/properties/p"),
			src: foldSpec("A: "+stringP, "B: "+integerP, "C: "+stringP,
				"W: {allOf: [{$ref: '#/components/schemas/C'}, {$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}")},
		{name: "a report deciding only a member pruning removed", src: foldSpec(
			"Lender: {type: string, description: Lent.}", "Lender2: {type: string, description: Other.}",
			"Both: {$defs: {Base: {type: object, properties: {f: {$ref: '#/components/schemas/Lender'}}}}, allOf: [{type: object, "+
				"additionalProperties: {type: object, allOf: [{$ref: '#/components/schemas/Both/$defs/Base'}, "+
				"{properties: {f: {$ref: '#/components/schemas/Lender2'}}}]}}, false]}")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tc.want, foldReportsOf(t, tc.src)); diff != "" {
				t.Errorf("fold reports (-want +got):\n%s", diff)
			}
		})
	}
}

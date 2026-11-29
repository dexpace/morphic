// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapi_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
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
			report.Message += "; the same holds at each of " + strconv.Itoa(len(models)) + ` models composing field "id"`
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
	// twelveEntries is an allOf of 12 inline entries, the first declaring p
	// an integer, the tenth and eleventh a string, and the rest another
	// member each, in that order or reversed.
	twelveEntries := func(reversed bool) string {
		entries := make([]string, 12)
		for i := range entries {
			entries[i] = "{type: object, properties: {q" + strconv.Itoa(i) + ": {type: string}}}"
		}
		entries[0], entries[9], entries[10] = integerP, stringP, stringP
		if reversed {
			slices.Reverse(entries)
		}
		return "{allOf: [" + strings.Join(entries, ", ") + "]}"
	}
	conflictInline := func(lost, kept, member string) []foldReport {
		const at = "/components/schemas/W/allOf/"
		return []foldReport{{Severity: ir.SeverityWarning, Code: "openapi/conflicting-redeclaration", At: at + lost + "/properties/p",
			Related: []string{"kept " + at + kept + "/properties/p", "decided property/openapi/components/schemas/W/allOf/" + member + "/properties/p"},
			Message: `declarations of field "p" disagree: incompatible types type/primitive/string and type/primitive/integer; ` +
				`kept what the declaration at ` + at + kept + `/properties/p says over the one at ` + at + lost + `/properties/p, ` +
				`which is kept verbatim under Unmodeled`}}
	}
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
				`stays declared on its model; the same holds at each of 2 models composing field "id"`}},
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
		{name: "the first written of agreeing entries, by index as a number", want: conflictInline("0", "9", "0"),
			src: foldSpec("W: " + twelveEntries(false))},
		{name: "the same with the entries reversed", want: conflictInline("11", "1", "1"),
			src: foldSpec("W: " + twelveEntries(true))},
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

// TestFoldReports_DisjointVisibilitySitsAtTheFirstWrittenRestriction pins the
// report of a member its declarations restrict to disjoint lifecycles: it sits
// at the first written, by source position and not by allOf order, of the
// declarations writing readOnly or writeOnly true, and its message names them
// in that order, so either order of the entries draws the same report.
func TestFoldReports_DisjointVisibilitySitsAtTheFirstWrittenRestriction(t *testing.T) {
	t.Parallel()
	restricted := func(name, keyword string) string {
		return name + ": {type: object, properties: {p: {type: string, " + keyword + ": true}}}"
	}
	pointer := func(name string) string { return "/components/schemas/" + name + "/properties/p" }
	for _, tc := range []struct {
		name        string
		schemas     []string
		entries     []string // M0's allOf as written
		restricting []string // in the order they are written
	}{
		{name: "two declarations", schemas: []string{restricted("D0", "readOnly"), restricted("D1", "writeOnly")},
			entries: []string{"D0", "D1"}, restricting: []string{"D0", "D1"}},
		{name: "three declarations, composed out of written order",
			schemas: []string{restricted("D0", "readOnly"), restricted("D1", "readOnly"), restricted("D2", "writeOnly")},
			entries: []string{"D2", "D0", "D1"}, restricting: []string{"D0", "D1", "D2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reversed := slices.Clone(tc.entries)
			slices.Reverse(reversed)
			messages := make([]string, 0, 2)
			for _, entries := range [][]string{tc.entries, reversed} {
				refs := make([]string, len(entries))
				for i, entry := range entries {
					refs[i] = "{$ref: '#/components/schemas/" + entry + "'}"
				}
				src := foldSpec(append(slices.Clone(tc.schemas), "M0: {allOf: ["+strings.Join(refs, ", ")+"]}")...)
				_, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
				require.NoError(t, err)
				reports := slices.DeleteFunc(slices.Clone(diags), func(diagnostic ir.Diagnostic) bool {
					return diagnostic.Code != "openapi/disjoint-visibility"
				})
				require.Len(t, reports, 1, "the member must be reported once, with entries %v", entries)
				assert.Equal(t, pointer(tc.restricting[0]), string(reports[0].Provenance.Pointer), "the site, with entries %v", entries)
				positions := make([]int, len(tc.restricting))
				for i, name := range tc.restricting {
					assert.Contains(t, reports[0].Message, pointer(name), "the message must name each restriction, with entries %v", entries)
					positions[i] = strings.Index(reports[0].Message, pointer(name))
				}
				assert.IsIncreasing(t, positions, "the message must name the restrictions as written, with entries %v", entries)
				messages = append(messages, reports[0].Message)
			}
			assert.Equal(t, messages[0], messages[1], "the message must not follow the order of the entries")
		})
	}
}

// budgetCutDeclaration declares p a string, the first of 66 alone describing
// it, so whether that one is judged shows in p's docs.
func budgetCutDeclaration(i int) string {
	description := ""
	if i == 0 {
		description = ", description: zero"
	}
	return "{type: object, properties: {p: {type: string" + description + "}}}"
}

// budgetCutComponents writes D00 to D65, each a budgetCutDeclaration, and the
// references naming them in the order they are written.
func budgetCutComponents() (schemas, targets []string) {
	for i := range 66 {
		name := fmt.Sprintf("D%02d", i)
		schemas = append(schemas, name+": "+budgetCutDeclaration(i))
		targets = append(targets, "#/components/schemas/"+name)
	}
	return schemas, targets
}

// budgetCutPrefixItems writes H, whose prefixItems are 66 budgetCutDeclaration
// items, and the references naming them in the order they are written, each
// by its index.
func budgetCutPrefixItems() (schemas, targets []string) {
	items := make([]string, 66)
	for i := range items {
		items[i] = budgetCutDeclaration(i)
		targets = append(targets, "#/components/schemas/H/prefixItems/"+strconv.Itoa(i))
	}
	return []string{"H: {type: array, prefixItems: [" + strings.Join(items, ", ") + "]}"}, targets
}

// TestFoldReports_TheBudgetCutFollowsTheSource pins which declarations of a
// member declared past the fold's budget are judged: the first 64 written, by
// source position and not by allOf order, an index compared as a number, the
// budget report sitting where the first one left unjudged is written, so
// either order of the entries judges the same declarations and reports alike.
func TestFoldReports_TheBudgetCutFollowsTheSource(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		declarations func() (schemas, targets []string)
		site         string
	}{
		{name: "components D00 to D65", declarations: budgetCutComponents, site: "/components/schemas/D64/properties/p"},
		{name: "items of a holder's prefixItems", declarations: budgetCutPrefixItems,
			site: "/components/schemas/H/prefixItems/64/properties/p"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			schemas, targets := tc.declarations()
			reversed := slices.Clone(targets)
			slices.Reverse(reversed)
			members := make([][]ir.Property, 0, 2)
			for _, entries := range [][]string{targets, reversed} {
				refs := make([]string, len(entries))
				for i, entry := range entries {
					refs[i] = "{$ref: '" + entry + "'}"
				}
				src := foldSpec(append(slices.Clone(schemas), "M0: {allOf: ["+strings.Join(refs, ", ")+"]}")...)
				doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
				require.NoError(t, err)
				reports := slices.DeleteFunc(slices.Clone(diags), func(diagnostic ir.Diagnostic) bool {
					return diagnostic.Code != "openapi/budget-exceeded"
				})
				require.Len(t, reports, 1, "the cut must be reported once, with M0's allOf from %s", entries[0])
				assert.Equal(t, tc.site, string(reports[0].Provenance.Pointer), "the site, with M0's allOf from %s", entries[0])
				model, isModel := doc.Types["type/openapi/components/schemas/M0"].(*ir.Model)
				require.True(t, isModel, "M0 must lower to a model")
				require.Len(t, model.Properties, 1, "M0 must fold its declarations to one member")
				members = append(members, model.Properties)
			}
			assert.Equal(t, "zero", members[0][0].Docs.Description, "the first written declaration must be judged")
			if diff := cmp.Diff(members[0], members[1]); diff != "" {
				t.Errorf("the member depends on the order of M0's allOf (-as written +reversed):\n%s", diff)
			}
		})
	}
}

// TestFoldReports_AMemberRestrictedBothWaysIsReportedByItsReader pins that a
// declaration writing readOnly and writeOnly true is reported where it is
// written, with nothing composed: the reader of the schema reports it, so the
// report decides no member of a fold.
func TestFoldReports_AMemberRestrictedBothWaysIsReportedByItsReader(t *testing.T) {
	t.Parallel()
	src := foldSpec("C: {type: object, properties: {p: {type: string, readOnly: true, writeOnly: true}}}")
	doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
	require.NoError(t, err)
	reports := slices.DeleteFunc(slices.Clone(diags), func(diagnostic ir.Diagnostic) bool {
		return diagnostic.Code != "openapi/disjoint-visibility"
	})
	require.Len(t, reports, 1, "the declaration must be reported once")
	assert.Equal(t, "/components/schemas/C/properties/p", string(reports[0].Provenance.Pointer))
	assert.Empty(t, reports[0].Related, "the report must decide no member of a fold")
	model, isModel := doc.Types["type/openapi/components/schemas/C"].(*ir.Model)
	require.True(t, isModel, "C must lower to a model")
	require.Len(t, model.Properties, 1)
	assert.Equal(t, ir.Visibility{InvisibleInEveryLifecycle: true}, model.Properties[0].Visibility)
}

// TestFoldReports_ADeclarationRestrictedBothWaysLeavesTheFoldNothingToReport
// pins that a fold reports disjoint lifecycles only where no declaration
// empties them alone: C, restricted both ways, draws its reader's report, and
// composing it with A and B, each restricted one way, draws no report of the
// fold in either order of the entries.
func TestFoldReports_ADeclarationRestrictedBothWaysLeavesTheFoldNothingToReport(t *testing.T) {
	t.Parallel()
	schemas := []string{"A: {type: object, properties: {p: {type: string, readOnly: true}}}",
		"B: {type: object, properties: {p: {type: string, writeOnly: true}}}",
		"C: {type: object, properties: {p: {type: string, readOnly: true, writeOnly: true}}}"}
	for _, entries := range []string{"A, B, C", "C, B, A"} {
		t.Run(entries, func(t *testing.T) {
			t.Parallel()
			refs := strings.Split(entries, ", ")
			for i, entry := range refs {
				refs[i] = "{$ref: '#/components/schemas/" + entry + "'}"
			}
			src := foldSpec(append(slices.Clone(schemas), "M0: {allOf: ["+strings.Join(refs, ", ")+"]}")...)
			doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
			require.NoError(t, err)
			reports := slices.DeleteFunc(slices.Clone(diags), func(diagnostic ir.Diagnostic) bool {
				return diagnostic.Code != "openapi/disjoint-visibility"
			})
			require.Len(t, reports, 1, "C's own report alone must be drawn")
			assert.Equal(t, "/components/schemas/C/properties/p", string(reports[0].Provenance.Pointer))
			assert.Empty(t, reports[0].Related, "the report must decide no member of a fold")
			model, isModel := doc.Types["type/openapi/components/schemas/M0"].(*ir.Model)
			require.True(t, isModel, "M0 must lower to a model")
			require.Len(t, model.Properties, 1, "M0 must fold its declarations to one member")
			assert.Equal(t, ir.Visibility{InvisibleInEveryLifecycle: true}, model.Properties[0].Visibility)
		})
	}
}

// TestFoldReports_ABudgetErrorOutlivesThePruningOfItsMember pins that pruning
// removes no error: Both's allOf holds false, so the member its
// additionalProperties model folds from 66 declarations is pruned, and the
// budget error at that fold stays, listing no member the document no longer
// holds.
func TestFoldReports_ABudgetErrorOutlivesThePruningOfItsMember(t *testing.T) {
	t.Parallel()
	entries := make([]string, 66)
	for i := range entries {
		entries[i] = "{properties: {f: {type: string, description: d" + strconv.Itoa(i) + "}}}"
	}
	src := foldSpec("Both: {allOf: [{type: object, additionalProperties: {type: object, allOf: [" + strings.Join(entries, ", ") + "]}}, false]}")
	doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
	require.NoError(t, err)
	held := map[ir.PropertyID]bool{}
	for _, typeDef := range doc.Types {
		if model, isModel := typeDef.(*ir.Model); isModel {
			for _, property := range model.Properties {
				held[property.ID] = true
			}
		}
	}
	reports := slices.DeleteFunc(slices.Clone(diags), func(diagnostic ir.Diagnostic) bool {
		return diagnostic.Code != "openapi/budget-exceeded"
	})
	require.Len(t, reports, 1, "the budget error must outlive pruning: %+v", diags)
	assert.Equal(t, ir.SeverityError, reports[0].Severity)
	for _, related := range reports[0].Related {
		if related.Role == ir.RelatedDecided {
			assert.True(t, held[ir.PropertyID(related.Provenance.Node)], "a decided entry names %s, which pruning removed", related.Provenance.Node)
		}
	}
}

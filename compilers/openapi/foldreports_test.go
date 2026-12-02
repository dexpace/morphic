// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapi_test

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// foldReport is what a test reads of a report of the member fold: its
// severity, code and site, the node it names beside its place, and each entry
// of what it concerns, by role, place and node, and its message.
type foldReport struct {
	Severity ir.Severity
	Code     string
	At       string
	Node     string
	Related  []string
	Message  string
}

// foldReportsOf compiles src and returns its reports of the member fold about
// a pair of declarations, each listing the place it kept, under the two codes
// the fold reports a pair under, sorted by site and then message.
func foldReportsOf(t *testing.T, src string) []foldReport {
	t.Helper()
	_, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
	require.NoError(t, err)
	var out []foldReport
	for _, diagnostic := range diags {
		if diagnostic.Code != "openapi/degraded-construct" && diagnostic.Code != "openapi/conflicting-redeclaration" {
			continue
		}
		if !slices.ContainsFunc(diagnostic.Related, func(related ir.Related) bool { return related.Role == ir.RelatedChosen }) {
			continue
		}
		report := foldReport{Severity: diagnostic.Severity, Code: diagnostic.Code, At: string(diagnostic.Provenance.Pointer),
			Node: diagnostic.Provenance.Node, Message: diagnostic.Message}
		for _, related := range diagnostic.Related {
			report.Related = append(report.Related, strings.TrimSpace(string(related.Role)+" "+string(related.Provenance.Pointer)+" "+related.Provenance.Node))
		}
		out = append(out, report)
	}
	slices.SortFunc(out, func(a, b foldReport) int { return strings.Compare(a.At+a.Message, b.At+b.Message) })
	return out
}

// modelsAt names models, each a component, as a report names those holding a
// member: by pointer, as a sentence lists them.
func modelsAt(models ...string) string {
	pointers := make([]string, len(models))
	for i, model := range models {
		pointers[i] = "/components/schemas/" + model
	}
	if len(pointers) < 2 {
		return strings.Join(pointers, "")
	}
	return strings.Join(pointers[:len(pointers)-1], ", ") + " and " + pointers[len(pointers)-1]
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
// declaration whose say was kept, the first written of those giving what it
// gives, a step it is a multiple of giving another, and each member it
// decided, by ID. Reports alike but for what they decided
// are said once, after pruning, which drops a member the document no longer
// holds and a report left deciding none.
func TestFoldReports_SitAtTheDeclarationAndAreSaidOnce(t *testing.T) {
	t.Parallel()
	describedOnce := func(models ...string) foldReport {
		report := foldReport{Severity: ir.SeverityInfo, Code: "openapi/degraded-construct", At: "/components/schemas/Base/properties/id",
			Related: []string{"chosen /components/schemas/Other/properties/id"},
			Message: `field "id" of ` + modelsAt(models...) + `: ` +
				`/components/schemas/Other/properties/id and /components/schemas/Base/properties/id give its description ` +
				`differently; kept the one the first gives, and the second stays declared on its model`}
		for _, model := range models {
			report.Related = append(report.Related, "decided /components/schemas/"+model+" "+composedID(model, "id"))
		}
		return report
	}
	conflictP := func(kept string) []foldReport {
		return []foldReport{{Severity: ir.SeverityWarning, Code: "openapi/conflicting-redeclaration", At: "/components/schemas/B/properties/p",
			Related: []string{"chosen " + kept, "decided /components/schemas/W " + composedID("W", "p")},
			Message: `field "p" of /components/schemas/W: ` + kept +
				` and /components/schemas/B/properties/p disagree: incompatible types string and integer; kept what the first says, ` +
				`and the second stays declared on its model`}}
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
	conflictInline := func(passedOver, chosen, member string) []foldReport {
		const at = "/components/schemas/W/allOf/"
		return []foldReport{{Severity: ir.SeverityWarning, Code: "openapi/conflicting-redeclaration", At: at + passedOver + "/properties/p",
			Related: []string{"chosen " + at + chosen + "/properties/p", "decided /components/schemas/W property/openapi/components/schemas/W/allOf/" + member + "/properties/p"},
			Message: `field "p" of /components/schemas/W: ` + at + chosen + `/properties/p and ` + at + passedOver + `/properties/p disagree: ` +
				`incompatible types string and integer; kept what the first says, and the second is kept verbatim under Unmodeled`}}
	}
	// Each step schema Dn declares f a number of step stepOf[n]: D0's is a step
	// D2's is a multiple of and D1's intersects in its own, and D1's and D2's
	// intersect in no common step the fold can find.
	fineStep := "1." + strings.Repeat("0", 598)
	stepOf := []string{"1e-599", fineStep + "3", fineStep + "1"}
	steps := make([]string, len(stepOf))
	for n, step := range stepOf {
		steps[n] = "D" + strconv.Itoa(n) + ": {type: object, properties: {f: {type: number, multipleOf: " + step + "}}}"
	}
	const (
		stepModel = "M: {allOf: [{$ref: '#/components/schemas/D0'}, {$ref: '#/components/schemas/D1'}, {$ref: '#/components/schemas/D2'}]}"
		reversed  = "M: {allOf: [{$ref: '#/components/schemas/D2'}, {$ref: '#/components/schemas/D1'}, {$ref: '#/components/schemas/D0'}]}"
	)
	// stepConflict is the report at the step schema Dlost, naming Dkept.
	stepConflict := func(passedOver, chosen int) []foldReport {
		at := func(n int) string { return "/components/schemas/D" + strconv.Itoa(n) + "/properties/f" }
		return []foldReport{{Severity: ir.SeverityWarning, Code: "openapi/conflicting-redeclaration", At: at(passedOver),
			Related: []string{"chosen " + at(chosen), "decided /components/schemas/M " + composedID("M", "f")},
			Message: `field "f" of /components/schemas/M: ` + at(chosen) + ` and ` +
				at(passedOver) + ` disagree: conflicting multipleOf (` + stepOf[chosen] + " and " + stepOf[passedOver] + "); kept what the first says, " +
				`and the second stays declared on its model`}}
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
				At: "/components/schemas/Other/properties/id", Related: []string{"chosen /components/schemas/Base/properties/id",
					"decided /components/schemas/B " + composedID("B", "id")},
				Message: `field "id" of /components/schemas/B: ` +
					`/components/schemas/Base/properties/id and /components/schemas/Other/properties/id give its description ` +
					`differently; kept the one the first gives, and the second stays declared on its model`}}},
		{name: "a member a part's composition settled, at the part", want: []foldReport{{Severity: ir.SeverityWarning,
			Code: "openapi/conflicting-redeclaration", At: "/components/schemas/W",
			Related: []string{"chosen /components/schemas/R/properties/id", "decided /components/schemas/V1 " + composedID("V1", "id"),
				"decided /components/schemas/V2 " + composedID("V2", "id")},
			Message: `field "id" of /components/schemas/V1 and /components/schemas/V2: ` +
				`/components/schemas/R/properties/id and /components/schemas/W disagree: incompatible types ` +
				`integer and string; kept what the first says, and the second stays declared on its model`}},
			src: foldSpec("P: {type: object, properties: {id: {type: string}}}", "Q: {type: object, properties: {id: {type: string}}}",
				"R: {type: object, properties: {id: {type: integer}}}",
				"W: {allOf: [{$ref: '#/components/schemas/P'}, {$ref: '#/components/schemas/Q'}]}",
				"V1: {allOf: [{$ref: '#/components/schemas/W'}, {$ref: '#/components/schemas/R'}]}",
				"V2: {allOf: [{$ref: '#/components/schemas/W'}, {$ref: '#/components/schemas/R'}]}")},
		{name: "two models composing one part through an alias", src: foldSpec("A: "+stringP, "B: "+integerP,
			"Alias: {$ref: '#/components/schemas/B'}", "M1: {allOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}",
			"M2: {allOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/Alias'}]}"),
			want: []foldReport{{Severity: ir.SeverityWarning, Code: "openapi/conflicting-redeclaration", At: "/components/schemas/A/properties/p",
				Related: []string{"chosen /components/schemas/B/properties/p", "decided /components/schemas/M1 " + composedID("M1", "p"),
					"decided /components/schemas/M2 " + composedID("M2", "p")},
				Message: `field "p" of /components/schemas/M1 and /components/schemas/M2: /components/schemas/B/properties/p and ` +
					`/components/schemas/A/properties/p disagree: incompatible types integer and string; kept what the first says, and the ` +
					`second stays declared on its model`}}},
		{name: "the kept declaration is the first written of those agreeing", want: conflictP("/components/schemas/A/properties/p"),
			src: foldSpec("A: "+stringP, "B: "+integerP, "C: "+stringP,
				"W: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/C'}]}")},
		{name: "the same with the agreeing entries reversed", want: conflictP("/components/schemas/A/properties/p"),
			src: foldSpec("A: "+stringP, "B: "+integerP, "C: "+stringP,
				"W: {allOf: [{$ref: '#/components/schemas/C'}, {$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}")},
		{name: "a step the kept one is a multiple of gives another", want: stepConflict(1, 2),
			src: foldSpec(steps[0], steps[1], steps[2], stepModel)},
		{name: "the same, the steps declared in the other order", want: stepConflict(1, 2),
			src: foldSpec(steps[2], steps[1], steps[0], stepModel)},
		{name: "the same, the entries reversed, keeping the intersected step", want: stepConflict(2, 1),
			src: foldSpec(steps[0], steps[1], steps[2], reversed)},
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

// TestFoldReports_NameWhatTheAuthorWrote pins each kind of report the member
// fold makes, on M1 and M2 composing B and C, one naming a component where the
// other writes its type inline: the field, the models holding it by pointer,
// the declarations, the kept one first, and what they give, a type by its
// source's name, a primitive by its kind and any other by its kind in words,
// never by an ID. Two copies giving a type's detail differently are reported
// only among a model's own declarations, so that row composes one model's.
func TestFoldReports_NameWhatTheAuthorWrote(t *testing.T) {
	t.Parallel()
	const (
		s     = "/components/schemas/"
		parts = "M1: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/C'}]}"
		twice = "M2: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/C'}]}"
		named = "Code: {type: integer, format: int32}"
	)
	held := func(inB, inC string) []string {
		return []string{"B: {type: object, properties: {x: " + inB + "}}", "C: {type: object, properties: {x: " + inC + "}}", parts, twice}
	}
	pair := func(code, chosen, passedOver, gives, chosenSaid, fate string) string {
		return code + " " + s + passedOver + `/properties/x: field "x" of ` + s + "M1 and " + s + "M2: " + s + chosen + "/properties/x and " + s +
			passedOver + "/properties/x " + gives + "; kept " + chosenSaid + ", and the second " + fate
	}
	const (
		conflict = "openapi/conflicting-redeclaration"
		degraded = "openapi/degraded-construct"
		says     = "what the first says"
		typed    = "the type the first gives"
		oneGiven = "the one the first gives"
		stays    = "stays declared on its model"
	)
	for _, tc := range []struct {
		name    string
		schemas []string
		want    []string
	}{
		{name: "incompatible types", schemas: append(held("{$ref: '#/components/schemas/Code'}", "{type: object, properties: {a: {type: string}}}"), named),
			want: []string{pair(conflict, "C", "B", `disagree: incompatible types an object and "Code"`, says, stays)}},
		{name: "a bound no one value states", schemas: held("{type: string, pattern: '^a'}", "{type: string, pattern: '^b'}"),
			want: []string{pair(conflict, "C", "B", `disagree: conflicting pattern ("^b" and "^a")`, says, stays)}},
		{name: "types whose values overlap", schemas: append(held("{$ref: '#/components/schemas/Look'}", "{type: string, enum: [b]}"),
			"Look: {type: string, pattern: '^(?=a)'}"),
			want: []string{pair(degraded, "C", "B", `give types an enum and "Look" whose values overlap but that the merge does not narrow to one`,
				typed, stays)}},
		{name: "types the merge cannot judge", schemas: append(held("{type: integer}", "{$ref: '#/components/schemas/Either'}"),
			"Either: {if: {minimum: 0}, then: {type: string, minLength: 1}, else: {type: string}}"),
			want: []string{pair(degraded, "C", "B", `give types "Either" and integer that the merge cannot show to share a value or to share none`,
				typed, stays)}},
		{name: "types the merge does not compare", schemas: append(held("{$ref: '#/components/schemas/U'}", "{type: string}"),
			"U: {anyOf: [{type: object}, {type: array}]}"),
			want: []string{pair(degraded, "C", "B", `give types string and "U" that the merge does not compare`, typed, stays)}},
		{name: "types annotated apart", schemas: append(held("{$ref: '#/components/schemas/Name', description: b}",
			"{type: string, enum: [a, b], description: c}"), "Name: {type: string, enum: [a, b]}"),
			want: []string{pair(degraded, "B", "C", `give types "Name" and an enum that admit the same values but are annotated apart`,
				typed, stays)}},
		{name: "a detail", schemas: append(held("{$ref: '#/components/schemas/Doc'}", "{type: string, description: inline}"),
			"Doc: {type: string, description: named}"),
			want: []string{pair(degraded, "C", "B", "give its description differently", oneGiven, stays)}},
		{name: "a key kept verbatim", schemas: held("{type: string, x-note: b}", "{type: string, x-note: c}"),
			want: []string{pair(degraded, "C", "B", "give its openapi:x-note differently", oneGiven, stays)}},
		{name: "a refused value", schemas: append(held("{$ref: '#/components/schemas/Name', default: b}", "{type: string, enum: [a]}"),
			"Name: {type: string, enum: [a, b]}"),
			want: []string{degraded + " " + s + `B/properties/x: field "x" of ` + s + "M1 and " + s + "M2: the merge " +
				"cannot show that the type its declarations merge to admits the default " + s + "B/properties/x gives; not adopted, and that " +
				"declaration " + stays}},
		{name: "disjoint lifecycles", schemas: append(held("{$ref: '#/components/schemas/Name', readOnly: true}",
			"{type: string, enum: [a, b], writeOnly: true}"), "Name: {type: string, enum: [a, b]}"),
			want: []string{"openapi/disjoint-visibility " + s + `B/properties/x: field "x" of ` + s + "M1 and " + s + "M2: its " +
				"declarations restrict it to disjoint lifecycles, " + s + "B/properties/x (read, delete and query) and " +
				s + "C/properties/x (create and update); the merged field is visible in none"}},
		{name: "a detail of a type it holds, among one model's own", schemas: []string{"S: {allOf: [" +
			"{type: object, properties: {x: {type: array, items: {type: integer}, minItems: 1}}}, " +
			"{type: object, properties: {x: {type: array, items: {type: integer, format: int32}, xml: {name: one}}}}, " +
			"{type: object, properties: {x: {type: array, items: {type: integer, format: int32}, xml: {name: other}}}}]}"},
			want: []string{degraded + " " + s + `S/allOf/1/properties/x: field "x" of ` + s + "S: " + s + "S/allOf/2/properties/x and " + s +
				"S/allOf/1/properties/x give the xml of a type it holds differently; kept the one the first gives, and the second is kept " +
				"verbatim under Unmodeled"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(foldSpec(tc.schemas...))}, compilers.Options{})
			require.NoError(t, err)
			var got []string
			for _, diagnostic := range diags {
				if slices.ContainsFunc(diagnostic.Related, func(related ir.Related) bool { return related.Role == ir.RelatedDecided }) {
					got = append(got, diagnostic.Code+" "+string(diagnostic.Provenance.Pointer)+": "+diagnostic.Message)
					assert.NotContains(t, diagnostic.Message, "type/", "a report names no type ID")
				}
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestFoldReports_AStepNamesOneDeclarationInEitherOrder pins what a fold of
// steps reports, its entries in either order. A step too long to intersect any
// other, beside 5 and 2, which intersect in 10, names the first written of
// those two as chosen and the 10 chosen, in one message, though the entries
// intersect them in another order. Two spellings of one long step are one
// value, no conflict, spelled as the first written.
func TestFoldReports_AStepNamesOneDeclarationInEitherOrder(t *testing.T) {
	t.Parallel()
	long := "1" + strings.Repeat("3", 512)
	stepSchema := func(name, step string) string {
		return name + ": {type: object, properties: {f: {type: number, multipleOf: " + step + "}}}"
	}
	model := func(entries ...string) string {
		refs := make([]string, len(entries))
		for i, entry := range entries {
			refs[i] = "{$ref: '#/components/schemas/" + entry + "'}"
		}
		return "M: {allOf: [" + strings.Join(refs, ", ") + "]}"
	}
	// tooLong's numerator passes the 1,024 digits a step intersection reads.
	tooLong := "1" + strings.Repeat("0", 1024) + "7"
	for _, tc := range []struct {
		name     string
		schemas  []string
		entries  []string
		at, kept string
		says     string
		step     ir.BigVal
	}{
		{name: "a step intersected after the conflict", entries: []string{"D0", "D1", "D2"}, at: "/components/schemas/D1/properties/f",
			kept: "chosen /components/schemas/D0/properties/f", says: "conflicting multipleOf (10 and " + tooLong + ")", step: "10",
			schemas: []string{stepSchema("D0", "5"), stepSchema("D1", tooLong), stepSchema("D2", "2")}},
		{name: "one long step spelled two ways", entries: []string{"D1", "D2"}, step: ir.BigVal(long),
			schemas: []string{stepSchema("D1", long), stepSchema("D2", long+".0")}},
	} {
		said := map[bool][]string{}
		for _, reversed := range []bool{false, true} {
			entries := slices.Clone(tc.entries)
			if reversed {
				slices.Reverse(entries)
			}
			src := foldSpec(append(slices.Clone(tc.schemas), model(entries...))...)
			doc, _, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
			require.NoError(t, err)

			reports := foldReportsOf(t, src)
			sites := make([]string, 0, len(reports))
			for _, report := range reports {
				sites = append(sites, report.At+" "+report.Related[0])
				said[reversed] = append(said[reversed], report.Message)
				assert.Contains(t, report.Message, tc.says, "%s, reversed %v", tc.name, reversed)
			}
			if tc.at == "" {
				assert.Empty(t, sites, "%s, reversed %v", tc.name, reversed)
			} else {
				assert.Equal(t, []string{tc.at + " " + tc.kept}, sites, "%s, reversed %v", tc.name, reversed)
			}
			composed, isModel := doc.Types["type/openapi/components/schemas/M"].(*ir.Model)
			require.True(t, isModel, tc.name)
			require.Len(t, composed.Properties, 1, tc.name)
			require.NotNil(t, composed.Properties[0].Constraints, tc.name)
			assert.Equal(t, tc.step, *composed.Properties[0].Constraints.MultipleOf, "%s, reversed %v", tc.name, reversed)
		}
		assert.Equal(t, said[false], said[true], "%s: the reports say the same in either order", tc.name)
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

// TestFoldReports_AReportSitsWhereThePassedOverValueIsDeclared pins where a
// report about a detail a field gives up sits, and names: at the declaration
// passed over for it where that declaration is written, even when its value
// comes through its $ref, and where the value is written only for a member a
// part's composition settles, which is written nowhere. The kept place it names
// writes the value kept. A place writes a value it holds or one its $ref
// reaches holds.
func TestFoldReports_AReportSitsWhereThePassedOverValueIsDeclared(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		schemas []string
		sites   []string
	}{
		{
			// A and B each compose C, which writes no description, with one of
			// their own, and M both with one of its own: each member A and B
			// settle is reported where its description is written, and C,
			// which writes none, draws no report.
			name: "a member a part's composition settles",
			schemas: []string{"C: {type: object, properties: {f: {type: string, maxLength: 5}}}",
				"A: {allOf: [{$ref: '#/components/schemas/C'}, {properties: {f: {description: a}}}]}",
				"B: {allOf: [{$ref: '#/components/schemas/C'}, {properties: {f: {description: b}}}]}",
				"M: {allOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}, {properties: {f: {type: string, description: m}}}]}"},
			sites: []string{"/components/schemas/A/allOf/1/properties/f", "/components/schemas/B/allOf/1/properties/f"},
		},
		{
			// P's domain takes its description from Dom, which its $ref names:
			// the report sits at the property, not at Dom.
			name: "a property describing itself through its $ref",
			schemas: []string{"Dom: {type: string, description: dom}",
				"P: {type: object, properties: {domain: {$ref: '#/components/schemas/Dom'}}}",
				"Q: {type: object, properties: {domain: {type: string, description: q}}}",
				"M: {allOf: [{$ref: '#/components/schemas/P'}, {$ref: '#/components/schemas/Q'}]}"},
			sites: []string{"/components/schemas/P/properties/domain"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := foldSpec(tc.schemas...)
			writesDescription := describedAt(t, src)

			reports := foldReportsOf(t, src)

			sites := make([]string, 0, len(reports))
			for _, report := range reports {
				sites = append(sites, report.At)
				assert.Contains(t, report.Message, "description", "the report speaks of the description")
				assert.Contains(t, report.Message, " and "+report.At+" give", "the report names where it sits as the place passed over")
				assert.True(t, writesDescription(report.At), "%s writes no description", report.At)
				for _, related := range report.Related {
					if chosen, isChosen := strings.CutPrefix(related, "chosen "); isChosen {
						assert.True(t, writesDescription(chosen), "the chosen place %s writes no description", chosen)
					}
				}
			}
			assert.Equal(t, tc.sites, sites)
		})
	}
}

// TestFoldReports_ARefusalSitsWhereEachValueIsWritten pins where a refusal of
// a member a part settled sits, and what it names: P's member takes its
// default from one declaration and its examples from one, and Q's enum admits
// neither, so each value is refused where it is written, in one report where
// one declaration writes both and in one each where two do.
func TestFoldReports_ARefusalSitsWhereEachValueIsWritten(t *testing.T) {
	t.Parallel()
	const (
		q       = "Q: {type: object, properties: {id: {type: string, enum: [z]}}}"
		m       = "M: {allOf: [{$ref: '#/components/schemas/P'}, {$ref: '#/components/schemas/Q'}]}"
		p       = "P: {allOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}"
		refusal = `: the merge cannot show that the type its declarations merge to admits the `
		suffix  = ` gives; not adopted, and that declaration stays declared on its model`
	)
	refused := func(what, at string) string {
		return at + `: field "id" of /components/schemas/M` + refusal + what + " " + at + suffix
	}
	for _, tc := range []struct {
		name    string
		schemas []string
		want    []string
	}{
		{name: "two declarations writing them", schemas: []string{"A: {type: object, properties: {id: {default: aa}}}",
			"B: {type: object, properties: {id: {examples: [bb]}}}", p, q, m},
			want: []string{refused("default", "/components/schemas/A/properties/id"), refused("examples", "/components/schemas/B/properties/id")}},
		{name: "one declaration writing both", schemas: []string{"A: {type: object, properties: {id: {default: aa, examples: [bb]}}}",
			"B: {type: object, properties: {id: {description: b}}}", p, q, m},
			want: []string{refused("default and examples", "/components/schemas/A/properties/id")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(foldSpec(tc.schemas...))}, compilers.Options{})
			require.NoError(t, err)
			var got []string
			for _, diagnostic := range diags {
				if strings.Contains(diagnostic.Message, refusal) {
					got = append(got, string(diagnostic.Provenance.Pointer)+": "+diagnostic.Message)
				}
			}
			slices.Sort(got)
			assert.Equal(t, tc.want, got, "%+v", diags)
		})
	}
}

// describedAt reads src and returns whether the schema at a pointer into it
// writes a description, itself or through the $ref it writes, read a bounded
// number of hops.
func describedAt(t *testing.T, src string) func(pointer string) bool {
	t.Helper()
	var source any
	require.NoError(t, yaml.Unmarshal([]byte(src), &source))
	at := func(pointer string) map[string]any {
		node := source
		for token := range strings.SplitSeq(strings.TrimPrefix(pointer, "/"), "/") {
			switch value := node.(type) {
			case map[string]any:
				node = value[token]
			case []any:
				index, err := strconv.Atoi(token)
				if err != nil || index >= len(value) {
					return nil
				}
				node = value[index]
			default:
				return nil
			}
		}
		schema, _ := node.(map[string]any)
		return schema
	}
	return func(pointer string) bool {
		for range 8 {
			schema := at(pointer)
			if _, writes := schema["description"]; writes {
				return true
			}
			ref, isRef := schema["$ref"].(string)
			if !isRef {
				return false
			}
			pointer = strings.TrimPrefix(ref, "#")
		}
		return false
	}
}

// TestFoldReports_AMemberWrittenNowhereIsNamedWhereItsFieldIsWritten pins the
// place a report names for a member W's composition settled from components
// alone, which no schema writes: a field the member takes from one
// declaration where that declaration writes it, and a field several give
// jointly at the one place the member's type is written. Each place a report
// names, its site among them, writes what the report speaks of.
func TestFoldReports_AMemberWrittenNowhereIsNamedWhereItsFieldIsWritten(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	for _, tc := range []struct {
		name, code string
		schemas    []string
		site       string
		named      []string
		writes     []string
	}{
		{
			// W takes its description from D alone, and is passed over for M's
			// own.
			name: "a field taken from one declaration", code: "openapi/degraded-construct",
			schemas: []string{"C: {type: object, properties: {f: {type: string, maxLength: 5}}}",
				"D: {type: object, properties: {f: {type: string, description: d}}}",
				"W: {allOf: [" + ref("C") + ", " + ref("D") + "]}",
				"M: {allOf: [" + ref("W") + ", {properties: {f: {type: string, description: m}}}]}"},
			site:   "/components/schemas/D/properties/f",
			named:  []string{"/components/schemas/M/allOf/1/properties/f", "/components/schemas/D/properties/f"},
			writes: []string{"description"},
		},
		{
			// T and V both make W's f read-only, and T alone writes its type.
			name: "a field several declarations give jointly", code: "openapi/disjoint-visibility",
			schemas: []string{"T: {type: object, properties: {f: {type: string, readOnly: true}}}",
				"V: {type: object, properties: {f: {readOnly: true, maxLength: 5}}}",
				"W: {allOf: [" + ref("T") + ", " + ref("V") + "]}",
				"A: {type: object, properties: {f: {type: string, writeOnly: true}}}",
				"M: {allOf: [" + ref("W") + ", " + ref("A") + "]}"},
			site:   "/components/schemas/A/properties/f",
			named:  []string{"/components/schemas/A/properties/f", "/components/schemas/T/properties/f"},
			writes: []string{"readOnly", "writeOnly"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := foldSpec(tc.schemas...)
			_, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
			require.NoError(t, err)
			reports := slices.DeleteFunc(slices.Clone(diags), func(diagnostic ir.Diagnostic) bool { return diagnostic.Code != tc.code })
			require.Len(t, reports, 1, "%+v", diags)
			report := reports[0]
			writes := writtenAt(t, src)

			assert.Equal(t, tc.site, string(report.Provenance.Pointer))
			for _, named := range tc.named {
				assert.True(t, namesPlace(report.Message, named), "the report names %s: %s", named, report.Message)
				assert.True(t, writes(named, tc.writes...), "%s writes none of %v", named, tc.writes)
			}
			assert.False(t, namesPlace(report.Message, "/components/schemas/W"), "the report names W, which writes none: %s", report.Message)
			for _, related := range report.Related {
				if related.Role == ir.RelatedChosen {
					assert.True(t, writes(string(related.Provenance.Pointer), tc.writes...), "the kept place writes none of %v", tc.writes)
				}
			}
		})
	}
}

// namesPlace reports whether message names the declaration at pointer, and not
// one beneath or beside it: after the field it opens with, the models holding
// it and the parts composing them, which name no declaration.
func namesPlace(message, pointer string) bool {
	_, said, _ := strings.Cut(message, ": ")
	return regexp.MustCompile(`(^|\s)` + regexp.QuoteMeta(pointer) + `([^/\w]|$)`).MatchString(said)
}

// writtenAt reads src and returns whether the schema at a pointer into it
// writes any of keywords, itself or through the $ref it writes, read a bounded
// number of hops.
func writtenAt(t *testing.T, src string) func(pointer string, keywords ...string) bool {
	t.Helper()
	var source any
	require.NoError(t, yaml.Unmarshal([]byte(src), &source))
	at := func(pointer string) map[string]any {
		node := source
		for token := range strings.SplitSeq(strings.TrimPrefix(pointer, "/"), "/") {
			switch value := node.(type) {
			case map[string]any:
				node = value[token]
			case []any:
				index, err := strconv.Atoi(token)
				if err != nil || index >= len(value) {
					return nil
				}
				node = value[index]
			default:
				return nil
			}
		}
		schema, _ := node.(map[string]any)
		return schema
	}
	return func(pointer string, keywords ...string) bool {
		for range 8 {
			schema := at(pointer)
			if slices.ContainsFunc(keywords, func(keyword string) bool { _, writes := schema[keyword]; return writes }) {
				return true
			}
			ref, isRef := schema["$ref"].(string)
			if !isRef {
				return false
			}
			pointer = strings.TrimPrefix(ref, "#")
		}
		return false
	}
}

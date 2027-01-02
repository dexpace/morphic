// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// disjointComponents are the schemas the cases below compose, written for 3.1.
// Props writes no type, so it admits a string though it constrains objects, and
// Yes is the boolean schema a $ref can land on.
const disjointComponents = `    List: {type: array, items: {type: string}}
    Str: {type: string}
    Obj: {type: object}
    Props: {properties: {a: {type: string}}}
    NullStr: {type: [string, "null"]}
    NullObj: {type: [object, "null"]}
    Alias: {$ref: '#/components/schemas/List'}
    Composed: {allOf: [{$ref: '#/components/schemas/List'}]}
    TypedComposed: {type: string, allOf: [{description: d}]}
    U: {oneOf: [{type: string}, {type: integer}]}
    NullComposed: {type: "null", allOf: [{description: d}]}
    Yes: true
`

// Short spellings of the $ref entries the cases compose.
const (
	refList   = `{$ref: '#/components/schemas/List'}`
	refString = `{$ref: '#/components/schemas/Str'}`
	refObj    = `{$ref: '#/components/schemas/Obj'}`
)

// disjointSpec is a document holding disjointComponents, extra, and S written
// as s.
func disjointSpec(s, extra string) string {
	return openapitest.ComponentSpec(disjointComponents + extra + "    S: " + s + "\n")
}

// disjointReports returns the warnings in diags that say conjuncts share no
// value.
func disjointReports(diags []ir.Diagnostic) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.UnsatisfiableSchema && diagnostic.Severity == ir.SeverityWarning &&
			strings.Contains(diagnostic.Message, "no value satisfies") {
			out = append(out, diagnostic)
		}
	}
	return out
}

// TestAllOf_DisjointConjunctsReportOnceAtTheSchema holds every spelling of an
// allOf whose conjuncts share no value to one warning at the schema, naming
// each conjunct that narrows the instance types, and to no other warning of
// the code in the document: an inline entry's own report is an info there.
func TestAllOf_DisjointConjunctsReportOnceAtTheSchema(t *testing.T) {
	t.Parallel()
	// own counts the warnings an entry draws of itself, apart from the report.
	own := map[string]int{
		"an entry the enum is chosen over that cannot be kept":   1,
		"an entry the const is chosen over beside a family kept": 1,
	}
	for _, testCase := range []struct {
		name, s, want string
	}{
		{"a type beside the allOf against a $ref",
			`{type: object, allOf: [` + refList + `]}`, "type: object, allOf/0: array"},
		{"two $refs",
			`{allOf: [` + refString + `, ` + refObj + `]}`, "allOf/0: string, allOf/1: object"},
		{"an allOf beside a $ref, which combines its conjunction",
			`{$ref: '#/components/schemas/Str', allOf: [` + refObj + `]}`, "$ref: string, allOf/0: object"},
		{"an inline entry against a $ref",
			`{allOf: [` + refObj + `, {type: string}]}`, "allOf/0: object, allOf/1: string"},
		{"an integer against a string",
			`{allOf: [{type: string}, {type: integer}]}`, "allOf/0: string, allOf/1: integer"},
		{"a number against an object",
			`{allOf: [{type: number}, ` + refObj + `]}`, "allOf/0: number, allOf/1: object"},
		{"a type beside the allOf against an inline entry",
			`{type: object, allOf: [{type: string}]}`, "type: object, allOf/0: string"},
		{"a type set against a $ref",
			`{type: [string, integer], allOf: [` + refObj + `]}`, "type: string or integer, allOf/0: object"},
		{"three entries overlapping pairwise and empty jointly",
			`{allOf: [{type: [string, integer]}, {type: [integer, boolean]}, {type: [boolean, string]}]}`,
			"allOf/0: string or integer, allOf/1: integer or boolean, allOf/2: string or boolean"},
		{"a $ref through an alias",
			`{allOf: [{$ref: '#/components/schemas/Alias'}, ` + refObj + `]}`, "allOf/0: array, allOf/1: object"},
		{"a $ref to a composition",
			`{allOf: [{$ref: '#/components/schemas/Composed'}, ` + refObj + `]}`, "allOf/0: array, allOf/1: object"},
		{"a $ref to a composition writing a type",
			`{allOf: [{$ref: '#/components/schemas/TypedComposed'}, ` + refObj + `]}`, "allOf/0: string, allOf/1: object"},
		{"boolean entries spend no budget",
			`{allOf: [` + strings.Repeat(`true, `, 300) + refString + `, ` + refObj + `]}`,
			"allOf/300: string, allOf/301: object"},
		{"a wide allOf the budget reaches",
			`{allOf: [` + strings.Repeat(`{description: d}, `, 200) + refString + `, ` + refObj + `]}`,
			"allOf/200: string, allOf/201: object"},
		{"a flattened wrapper",
			`{allOf: [{allOf: [` + refString + `, ` + refObj + `]}]}`,
			"allOf/0/allOf/0: string, allOf/0/allOf/1: object"},
		{"a flattened wrapper's own type",
			`{allOf: [{type: string, allOf: [` + refObj + `]}]}`, "allOf/0: string, allOf/0/allOf/0: object"},
		{"a nullable string against an object",
			`{allOf: [{$ref: '#/components/schemas/NullStr'}, ` + refObj + `]}`, "allOf/0: string, allOf/1: object"},
		{"an entry stating nothing goes unnamed",
			`{allOf: [` + refString + `, {description: d}, ` + refObj + `]}`, "allOf/0: string, allOf/2: object"},
		{"two nullable types beside an enum",
			`{allOf: [{type: [string, "null"]}, {type: [object, "null"]}, {enum: [a]}]}`,
			`allOf/0: string, allOf/1: object, allOf/2: enum ["a"]`},
		{"a union of a string and an integer", `{allOf: [{$ref: '#/components/schemas/U'}, {type: object}]}`,
			"allOf/0: string or integer, allOf/1: object"},
		{"a keyword beside a $ref", `{allOf: [{$ref: '#/components/schemas/Props', type: string}, {type: object}]}`,
			"allOf/0: string, allOf/1: object"},
		{"a keyword beside a $ref it contradicts", `{allOf: [{$ref: '#/components/schemas/Str', type: object}]}`,
			"allOf/0: object, allOf/0/$ref: string"},
		{"a keyword and an allOf beside a $ref they contradict",
			`{allOf: [{$ref: '#/components/schemas/Str', type: object, allOf: [{type: integer}]}]}`,
			"allOf/0: object, allOf/0/$ref: string, allOf/0/allOf/0: integer"},
		{"a null beside an enum", `{allOf: [{type: "null"}, {enum: [a]}]}`, `allOf/0: null, allOf/1: enum ["a"]`},
		{"a null beside a const", `{allOf: [{type: "null"}, {const: 1}]}`, "allOf/0: null, allOf/1: const 1"},
		{"a type of null beside entries stating nothing",
			`{allOf: [{$ref: '#/components/schemas/NullComposed'}, ` + refObj + `]}`, "allOf/0: null, allOf/1: object"},
		{"a distributed union with an inline branch",
			`{allOf: [` + refObj + `, {type: string}], oneOf: [` + refObj + `, ` + refList + `]}`,
			"allOf/0: object, allOf/1: string"},
		{"a distributed union",
			`{allOf: [` + refString + `, ` + refObj + `], oneOf: [` + refObj + `, ` + refList + `]}`,
			"allOf/0: string, allOf/1: object"},
		{"a union beside sharing no kind with a composition", `{allOf: [` + refObj + `], oneOf: [{type: string}, {type: integer}]}`,
			"oneOf: string or integer, allOf/0: object"},
		{"a union beside sharing no kind with a refinement", `{allOf: [` + refString + `], anyOf: [{type: integer}, {type: boolean}]}`,
			"anyOf: integer or boolean, allOf/0: string"},
		{"an allOf an enum passes over", `{enum: [a], allOf: [` + refString + `, ` + refObj + `]}`,
			`enum: ["a"], allOf/0: string, allOf/1: object`},
		{"an allOf a const passes over", `{type: string, const: a, allOf: [{type: integer}]}`,
			`type: string, const: "a", allOf/0: integer`},
		{"an allOf an enum passes over beside a union",
			`{enum: [a], oneOf: [{type: string}, {type: integer}], allOf: [` + refString + `, ` + refObj + `]}`,
			`enum: ["a"], oneOf: string or integer, allOf/0: string, allOf/1: object`},
		{"an entry the enum is chosen over that cannot be kept",
			`{enum: [a], allOf: [{type: string}, {type: integer, x-v: ` + unpreservableValue + `}]}`,
			`enum: ["a"], allOf/0: string, allOf/1: integer`},
		{"an entry the const is chosen over beside a family kept",
			`{const: a, enum: [a], allOf: [{type: string}, {type: integer, x-v: ` + unpreservableValue + `}]}`,
			`enum: ["a"], allOf/0: string, allOf/1: integer`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, _ := parseFull(t, disjointSpec(testCase.s, ""))

			reports := disjointReports(doc.Diagnostics)
			require.Len(t, reports, 1, "one report, wherever the conjuncts are written: %+v", doc.Diagnostics)
			assert.Equal(t, "/components/schemas/S", string(reports[0].Provenance.Pointer))
			assert.Contains(t, reports[0].Message, "("+testCase.want+")")
			assert.Equal(t, 1, openapitest.CountDiagsAt(doc.Diagnostics, diag.UnsatisfiableSchema, ir.SeverityWarning),
				"no other unsatisfiable-schema warning in the document: %+v", doc.Diagnostics)
			assert.Equal(t, own[testCase.name], openapitest.CountDiagsAt(doc.Diagnostics, diag.DegradedConstruct, ir.SeverityWarning),
				"no other degraded-construct warning in the document: %+v", doc.Diagnostics)
		})
	}
}

// TestAllOf_DisjointReportNamesWhatThePositionLoweredAs pins the report's
// lowered-as clause to the node it describes: the bottom its conjuncts sharing
// no kind lower to, or the value set a choice passed the allOf over for.
func TestAllOf_DisjointReportNamesWhatThePositionLoweredAs(t *testing.T) {
	t.Parallel()
	for written, shape := range map[string]string{
		`{type: string, allOf: [{type: integer}]}`:            "; lowered as the closed model with no member a false schema lowers to — ",
		`{type: string, enum: [a], allOf: [{type: integer}]}`: "; lowered as its enum — ",
		`{type: string, const: a, allOf: [{type: integer}]}`:  "; lowered as its const — ",
	} {
		doc, _ := parseFull(t, disjointSpec(written, ""))
		reports := disjointReports(doc.Diagnostics)
		require.Len(t, reports, 1, written)
		assert.Contains(t, reports[0].Message, shape, written)
	}
}

// TestAllOf_DisjointReportDrawsNothing holds the readings that must not report:
// a conjunct writing no type states nothing, and neither does a `true` or an
// unresolved $ref; a null both sides admit is a value they share; a lone
// conjunct narrowing the instance types contradicts nothing; and an allOf
// beside a $ref, which does not compose, is not read. A `false` entry, or a
// $ref landing on one, makes the schema a bottom drawing its own warning
// (TestAllOf_AFalseEntryMakesTheSchemaABottomOfItsOwn).
func TestAllOf_DisjointReportDrawsNothing(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, s, extra string
		// also is a code the case must still draw, which is what a case that
		// reports nothing about the conjuncts says about something else.
		also string
	}{
		{"an integer with a number", `{allOf: [{type: integer}, {type: number}]}`, "", ""},
		{"an object with an object", `{allOf: [` + refObj + `, {type: object}]}`, "", ""},
		{"a string with a schema writing no type",
			`{allOf: [` + refString + `, {$ref: '#/components/schemas/Props'}]}`, "", ""},
		{"a string with a constraint of strings", `{allOf: [` + refString + `, {maxLength: 3}]}`, "", ""},
		{"two nullable types",
			`{allOf: [{$ref: '#/components/schemas/NullStr'}, {$ref: '#/components/schemas/NullObj'}]}`, "", ""},
		{"a null with a nullable object",
			`{allOf: [{type: "null"}, {$ref: '#/components/schemas/NullObj'}]}`, "", ""},
		{"a type set holding the other's type", `{allOf: [{type: [string, object]}, ` + refObj + `]}`, "", ""},
		{"a schema composing itself", `{allOf: [{$ref: '#/components/schemas/Cy'}, ` + refObj + `]}`,
			"    Cy: {allOf: [{$ref: '#/components/schemas/Cy'}, {$ref: '#/components/schemas/Cy'}]}\n", ""},
		{"an unresolved $ref", `{allOf: [{$ref: '#/components/schemas/Ghost'}, ` + refObj + `]}`, "", ""},
		{"a $ref landing on a boolean", `{allOf: [{$ref: '#/components/schemas/Yes'}, ` + refObj + `]}`, "", ""},
		{"a null read past its budget",
			`{allOf: [` + strings.Repeat(`{$ref: '#/components/schemas/Props'}, `, 130) +
				`{$ref: '#/components/schemas/NullStr'}, {$ref: '#/components/schemas/NullObj'}]}`, "", ""},
		{"a null beside every other type", `{allOf: [{type: "null"}, {type: [string, number, boolean, array, object]}]}`, "", ""},
		{"a distributed union composing nothing",
			`{properties: {a: {type: string}}, oneOf: [` + refObj + `, ` + refList + `]}`, "", ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, _ := parseFull(t, disjointSpec(testCase.s, testCase.extra))

			assert.Empty(t, disjointReports(doc.Diagnostics))
			if testCase.also != "" {
				assert.True(t, openapitest.HasDiag(doc.Diagnostics, testCase.also),
					"the case still draws %s: %+v", testCase.also, doc.Diagnostics)
			}
		})
	}
}

// TestAllOf_AFalseEntryMakesTheSchemaABottomOfItsOwn holds an allOf writing a
// `false` entry, beside whatever else: no instance satisfies the schema, so it
// is a bottom, which draws its own warning at the position beside the entry's
// report that it matches nothing.
func TestAllOf_AFalseEntryMakesTheSchemaABottomOfItsOwn(t *testing.T) {
	t.Parallel()
	for name, s := range map[string]string{
		"a true and a false entry":                `{allOf: [true, false, ` + refObj + `]}`,
		"a null beside a false entry":             `{allOf: [{type: "null"}, false]}`,
		"two nullable types beside a false entry": `{allOf: [{type: [string, "null"]}, {type: [object, "null"]}, false]}`,
		"a type of null beside a false entry":     `{type: "null", allOf: [false]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, _ := parseFull(t, disjointSpec(s, ""))
			assert.True(t, openapitest.HasDiag(doc.Diagnostics, diag.FalseSchema), "the entry reports itself: %+v", doc.Diagnostics)
			warnings := diagsAtPointer(doc.Diagnostics, diag.UnsatisfiableSchema, "/components/schemas/S")
			require.Len(t, warnings, 1, "%+v", doc.Diagnostics)
			assert.Equal(t, ir.SeverityWarning, warnings[0].Severity)
		})
	}
}

// TestAllOf_AKeywordBesideARefIsReadAtEveryVersion holds a keyword beside a
// $ref entry in the reading at 3.0 as at 3.1, since the lowering applies it at
// both (docs/compilers/openapi.md#ref-use-site): an untyped target narrowed to
// a string beside an object shares no value. At 3.0 the keyword is also a later
// version's construct, which load reports.
func TestAllOf_AKeywordBesideARefIsReadAtEveryVersion(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		doc, _ := parseFull(t, openapitest.ComponentSpecVer(version, `    Props: {properties: {a: {type: string}}}
    S: {allOf: [{$ref: '#/components/schemas/Props', type: string}, {type: object}]}
`))
		reports := disjointReports(doc.Diagnostics)
		require.Len(t, reports, 1, version)
		assert.Contains(t, reports[0].Message, "(allOf/0: string, allOf/1: object)", version)
		assert.Equal(t, version == "3.0.3", openapitest.HasDiag(doc.Diagnostics, diag.LaterVersionConstruct), version)
	}
}

// TestAllOf_ComposingADisjointSchemaDrawsNoSecondReport holds a schema composing
// one whose conjuncts share no value to the one report of that contradiction,
// at the schema that writes it: Outer, whose one conjunct is Mid, is Mid and
// draws nothing. Outer2 conjoins Mid with an object, so it admits nothing
// either, and as a bottom of its own it draws its own warning naming Mid as
// admitting no value, so a reader of Outer2 alone learns that it is empty.
func TestAllOf_ComposingADisjointSchemaDrawsNoSecondReport(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, disjointSpec(`{allOf: [`+refList+`]}`, `    Mid: {allOf: [`+refString+`, `+refObj+`]}
    Outer: {allOf: [{$ref: '#/components/schemas/Mid'}]}
    Outer2: {allOf: [{$ref: '#/components/schemas/Mid'}, `+refObj+`]}
`))

	reports := disjointReports(doc.Diagnostics)
	require.Len(t, reports, 2, "%+v", doc.Diagnostics)
	assert.Equal(t, "/components/schemas/Mid", string(reports[0].Provenance.Pointer))
	assert.Contains(t, reports[0].Message, "(allOf/0: string, allOf/1: object)")
	assert.Equal(t, "/components/schemas/Outer2", string(reports[1].Provenance.Pointer))
	assert.Contains(t, reports[1].Message, "(allOf/0: no value, allOf/1: object)")
}

// TestAllOf_ANullBesideARefIsTheIdiomOrItsOwnBottom holds a type of null
// conjoined with one $ref, an object's or one landing on `false`. Under the
// nullable-inference policy the null widens the reference, so the position is
// the nullable reference to the target, with no report of its own. With the
// policy off the two share no value: the schema draws its own warning, naming
// a `false` target as admitting no value, whatever the target reports.
func TestAllOf_ANullBesideARefIsTheIdiomOrItsOwnBottom(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct{ target, extra, want string }{
		{"Obj", "", "(allOf/0: null, allOf/1: object)"},
		{"No", "    No: false\n", "(allOf/0: null, allOf/1: no value)"},
	} {
		spec := disjointSpec(`{allOf: [{type: "null"}, {$ref: '#/components/schemas/`+testCase.target+`'}]}`, testCase.extra)
		on, onDiags := compileNullable(t, spec, false)
		assert.Empty(t, disjointReports(onDiags), "%s: the null widens the reference", testCase.target)
		alias := openapitest.RequireKind[*ir.Scalar](t, typeByName(on, "S"), "%s: the position is the reference", testCase.target)
		require.NotNil(t, alias.Base, testCase.target)
		assert.Equal(t, inferred(componentID(testCase.target)), *alias.Base, testCase.target)
		off, offDiags := compileNullable(t, spec, true)
		require.NotNil(t, off)
		reports := disjointReports(offDiags)
		require.Len(t, reports, 1, "%+v", offDiags)
		assert.Equal(t, "/components/schemas/S", string(reports[0].Provenance.Pointer))
		assert.Contains(t, reports[0].Message, testCase.want)
	}
	_, diags := compileNullable(t, disjointSpec(`{allOf: [{type: "null"}, {$ref: '#/components/schemas/No'}]}`, "    No: false\n"), true)
	assert.True(t, openapitest.HasDiag(diags, diag.FalseSchema), "the target reports itself: %+v", diags)
}

// TestAllOf_DisjointInlineEntryReportsItsUnreadKeywordsAsInfo holds an inline
// string entry beside an object $ref, which share no kind: the position is the
// closed bottom, which keeps the inline entry whole under its entry key and the
// $ref under its own, and the schema's one warning is the only report, the
// entry drawing none of its own.
func TestAllOf_DisjointInlineEntryReportsItsUnreadKeywordsAsInfo(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, disjointSpec(`{allOf: [`+refObj+`, {type: string, maxLength: 3}]}`, ""))
	for _, diagnostic := range doc.Diagnostics {
		assert.NotEqual(t, jsontext.Pointer("/components/schemas/S/allOf/1"), diagnostic.Provenance.Pointer,
			"the entry draws no report: %s", diagnostic.Message)
	}
	require.Len(t, disjointReports(doc.Diagnostics), 1)
	model := openapitest.RequireKind[*ir.Model](t, typeByName(doc, "S"))
	assert.Equal(t, []string{"openapi:$ref", "openapi:allOf/1"}, unmodeledKeys(model.Unmodeled))
	assert.JSONEq(t, `{"type":"string","maxLength":3}`, string(model.Unmodeled["openapi:allOf/1"].Value), "the entry whole")
}

// TestAllOf_DisjointConjunctsFollowTheNullableReading holds the report to the
// reading of null the nullable-inference policy selects: a schema written
// `nullable: true` beside inline conjuncts that share no other value admits
// null while the policy is on, and does not once it is off. Beside two
// references the policy widens nothing, reading a null as one reference or
// null, so the report remains under either policy.
func TestAllOf_DisjointConjunctsFollowTheNullableReading(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.0.3", `    Str: {type: string}
    Obj: {type: object}
    S:
      allOf: [{type: string}, {type: object}]
      nullable: true
    R:
      allOf: [`+refString+`, `+refObj+`]
      nullable: true
`)

	on, onDiags := compileNullable(t, spec, false)
	require.NotNil(t, on)
	assert.Equal(t, []string{"/components/schemas/R"}, reportPointers(disjointReports(onDiags)),
		"the policy reads null in beside inline conjuncts, which both then share")
	assert.True(t, openapitest.HasDiagCodeAt(onDiags, diag.InferredNullable, "/components/schemas/S/nullable"), "and says it did: %+v", onDiags)
	assert.False(t, openapitest.HasDiagCodeAt(onDiags, diag.InferredNullable, "/components/schemas/R/nullable"), "beside two references it reads none in")

	off, offDiags := compileNullable(t, spec, true)
	require.NotNil(t, off)
	assert.Equal(t, []string{"/components/schemas/R", "/components/schemas/S"}, reportPointers(disjointReports(offDiags)),
		"as 3.0 defines nullable, the string and the object share nothing")
	assert.False(t, openapitest.HasDiag(offDiags, diag.InferredNullable))
}

// reportPointers is where each of reports sits, sorted.
func reportPointers(reports []ir.Diagnostic) []string {
	out := make([]string, 0, len(reports))
	for _, report := range reports {
		out = append(out, string(report.Provenance.Pointer))
	}
	slices.Sort(out)
	return out
}

// TestAllOf_DisjointConjunctsIgnoreDeclarationOrder holds the report to what
// the source writes, not to which component lowered first: the composing schema
// is declared before the schemas it names and then after them.
func TestAllOf_DisjointConjunctsIgnoreDeclarationOrder(t *testing.T) {
	t.Parallel()
	const (
		composing = "    S: {allOf: [{$ref: '#/components/schemas/Alias'}, {$ref: '#/components/schemas/Composed'}, " + refString + "]}\n"
		targets   = `    Str: {type: string}
    List: {type: array, items: {type: string}}
    Alias: {$ref: '#/components/schemas/List'}
    Composed: {allOf: [{type: object}]}
`
	)
	before, _ := parseFull(t, openapitest.ComponentSpec(composing+targets))
	after, _ := parseFull(t, openapitest.ComponentSpec(targets+composing))

	got, want := reported(disjointReports(before.Diagnostics)), reported(disjointReports(after.Diagnostics))
	require.Len(t, got, 1, "%+v", before.Diagnostics)
	assert.Contains(t, got[0], "(allOf/0: array, allOf/1: object, allOf/2: string)")
	assert.Empty(t, cmp.Diff(want, got), "the report does not depend on the declaration order (-want +got)")
}

// TestAllOf_DisjointConjunctsReportOnModelsAndOperations holds the report to
// where a schema is written on a model and on an operation: a property, array
// items, a query parameter, a request body and a response media type.
func TestAllOf_DisjointConjunctsReportOnModelsAndOperations(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, `openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /z:
    delete:
      operationId: removeZone
      parameters:
        - name: q
          in: query
          schema:
            allOf:
              - $ref: '#/components/schemas/Str'
              - $ref: '#/components/schemas/Obj'
      requestBody:
        content:
          application/json:
            schema:
              allOf:
                - $ref: '#/components/schemas/Str'
                - $ref: '#/components/schemas/Obj'
      responses:
        "400":
          description: bad request
          content:
            application/json:
              schema:
                allOf:
                  - $ref: '#/components/schemas/Str'
                  - $ref: '#/components/schemas/Obj'
components:
  schemas:
    List: {type: array, items: {type: string}}
    Str: {type: string}
    Obj: {type: object}
    Holder:
      type: object
      properties:
        errors:
          type: object
          allOf: [{$ref: '#/components/schemas/List'}]
        list:
          type: array
          items:
            allOf:
              - $ref: '#/components/schemas/Str'
              - $ref: '#/components/schemas/Obj'
`)

	reports := disjointReports(doc.Diagnostics)
	got := make([]string, 0, len(reports))
	for _, diagnostic := range reports {
		got = append(got, string(diagnostic.Provenance.Pointer))
	}
	assert.ElementsMatch(t, []string{
		"/components/schemas/Holder/properties/errors",
		"/components/schemas/Holder/properties/list/items",
		"/paths/~1z/delete/parameters/0/schema",
		"/paths/~1z/delete/requestBody/content/application~1json/schema",
		"/paths/~1z/delete/responses/400/content/application~1json/schema",
	}, got, "one report at each position: %+v", doc.Diagnostics)
}

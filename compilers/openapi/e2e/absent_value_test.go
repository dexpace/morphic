// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// absentValueFamily is one dialect a document's schemas are read in: the
// document's version, the jsonSchemaDialect it names ("" for its default), and
// the keywords it reads written at the value it equates with their absence.
// Draft 4 defines no readOnly, but the compiler reads one there as 2020-12
// does, and the reader of its true reads its false as left out.
type absentValueFamily struct {
	name, version, dialect string
	keywords               []string
}

// absentValueFamilies are the dialects of both families: OpenAPI 3.0's and
// draft 4's, whose exclusive bounds are flags and whose required holds an
// entry, and JSON Schema 2020-12's, at 3.1 and 3.2.
var absentValueFamilies = []absentValueFamily{
	{"3.0", "3.0.3", "", []string{"nullable: false", "readOnly: false", "writeOnly: false", "deprecated: false",
		"uniqueItems: false", "minLength: 0", "minItems: 0", "minProperties: 0", "exclusiveMinimum: false",
		"exclusiveMaximum: false", "pattern: ''"}},
	{"draft-04", "3.1.0", "http://json-schema.org/draft-04/schema#", []string{"uniqueItems: false", "minLength: 0",
		"minItems: 0", "minProperties: 0", "exclusiveMinimum: false", "exclusiveMaximum: false", "pattern: ''",
		"readOnly: false"}},
	{"3.1", "3.1.0", "", []string{"readOnly: false", "writeOnly: false", "deprecated: false", "uniqueItems: false",
		"minLength: 0", "minItems: 0.0", "minProperties: 0", "required: []", "pattern: ''"}},
	{"3.2", "3.2.0", "", []string{"readOnly: false", "writeOnly: false", "deprecated: false", "uniqueItems: false",
		"minLength: 0", "minItems: 0", "minProperties: 0", "required: []", "pattern: ''"}},
}

// absentValueBases are the schemas a keyword is written into alone: untyped,
// and beside each kind its value may bound, a number carrying the bound an
// exclusive flag modifies.
var absentValueBases = []string{
	"{}", "{type: string}", "{type: array, items: {type: string}}",
	"{type: object, properties: {a: {type: string}}}", "{type: number, minimum: 1, maximum: 9}",
}

// inDialect returns src, a document, naming dialect as its jsonSchemaDialect,
// or src itself for "".
func inDialect(src, dialect string) string {
	if dialect == "" {
		return src
	}
	head, rest, found := strings.Cut(src, "\n")
	if !found {
		return src
	}
	return head + "\njsonSchemaDialect: '" + dialect + "'\n" + rest
}

// withKeyword returns base, a one-line flow mapping, writing keyword too.
func withKeyword(base, keyword string) string {
	if base == "{}" {
		return "{" + keyword + "}"
	}
	return strings.TrimSuffix(base, "}") + ", " + keyword + "}"
}

// TestAbsentValue_ALoneValueLowersAsItsAbsence holds that a keyword written
// alone at the value its dialect equates with its absence says nothing: in
// either family of dialects, beside each kind and at a component, a property,
// an element and a parameter, the document lowers, keeps and reports as the
// same schema without the keyword does. A lone count floor of 0 holds no
// Constraints.
func TestAbsentValue_ALoneValueLowersAsItsAbsence(t *testing.T) {
	t.Parallel()
	for _, family := range absentValueFamilies {
		for _, keyword := range family.keywords {
			for _, base := range absentValueBases {
				t.Run(family.name+"/"+withKeyword(base, keyword), func(t *testing.T) {
					t.Parallel()
					doc, diags := parseVerified(t, inDialect(conjunctionSpec(family.version, withKeyword(base, keyword)), family.dialect))
					twin, twinDiags := parseVerified(t, inDialect(conjunctionSpec(family.version, base), family.dialect))
					assert.Equal(t, absentValueTree(t, twin, twinDiags), absentValueTree(t, doc, diags))
				})
			}
		}
	}
}

// absentValueSpelling is a keyword written beside a $ref to Obj in one
// placement, with its twin writing nothing in its place.
type absentValueSpelling struct{ name, written, twin string }

// absentValueSpellings are the placements of a keyword beside a $ref to Obj
// (openapitest.Placements), each with its twin: the keyword beside the $ref
// itself is a 3.1 construct, so at 3.0 the two placements writing it there
// are left out.
func absentValueSpellings(version, keyword string) []absentValueSpelling {
	const ref = "$ref: '#/components/schemas/Obj'"
	written, twins := openapitest.Placements(ref, keyword), openapitest.Placements(ref)
	var out []absentValueSpelling
	for _, name := range slices.Sorted(maps.Keys(written)) {
		if version == "3.0.3" && (name == "Flat" || name == "UnionEntry") {
			continue
		}
		out = append(out, absentValueSpelling{name, written[name], twins[name]})
	}
	return out
}

// absentValueTree is doc's types as their JSON encodes them, then its findings
// as text, sorted, but those saying a keyword beside a 3.0 $ref is read as
// 3.1 reads it, which are of the spelling.
func absentValueTree(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) string {
	t.Helper()
	findings := []string{}
	for _, d := range diags {
		if d.Code != "openapi/later-version-construct" {
			findings = append(findings, string(d.Severity)+" "+d.Code+" "+string(d.Provenance.Pointer)+" "+d.Message)
		}
	}
	slices.Sort(findings)
	raw, err := json.Marshal(doc.Types, json.Deterministic(true))
	require.NoError(t, err)
	return string(raw) + "\n" + strings.Join(findings, "\n")
}

// TestAbsentValue_AKeywordAtItsAbsentValueBesideARefLowersAsLeftOut holds
// that such a keyword written beside a $ref, in every spelling, says nothing
// there: each position is the reference, as the same schema with the keyword
// left out is, keeping and reporting nothing more. A nullable false beside an
// allOf of one $ref is among them.
func TestAbsentValue_AKeywordAtItsAbsentValueBesideARefLowersAsLeftOut(t *testing.T) {
	t.Parallel()
	obj := "Obj: {type: object, properties: {a: {type: string}}}"
	for _, family := range absentValueFamilies {
		if family.dialect != "" {
			continue // a draft 4 $ref ignores what is written beside it
		}
		for _, keyword := range family.keywords {
			for _, spelling := range absentValueSpellings(family.version, keyword) {
				t.Run(family.name+"/"+spelling.name+"/"+keyword, func(t *testing.T) {
					t.Parallel()
					doc, diags := parseVerified(t, conjunctionSpec(family.version, spelling.written, obj))
					twin, twinDiags := parseVerified(t, conjunctionSpec(family.version, spelling.twin, obj))
					assert.Equal(t, absentValueTree(t, twin, twinDiags), absentValueTree(t, doc, diags))
					for _, at := range conjunctionPositions[1:] {
						assert.Equal(t, componentID("Obj"), usedAt(t, doc, at), "the reference at %s", at)
					}
				})
			}
		}
	}
}

// TestAbsentValue_AnEmptyRequiredIsRefusedWhereTheDialectRequiresAnEntry holds
// the edge of the reading: OpenAPI 3.0 and draft 4 require `required` to hold
// an entry, so an empty one is no absent value there but the document's error,
// at the keyword, under either spelling of the dialect.
func TestAbsentValue_AnEmptyRequiredIsRefusedWhereTheDialectRequiresAnEntry(t *testing.T) {
	t.Parallel()
	for _, family := range absentValueFamilies[:2] {
		_, diags := parseFull(t, inDialect(admissionSpec(family.version, "", "R: {type: object, required: []}"),
			family.dialect))
		assert.Equal(t, []ir.Severity{ir.SeverityError},
			diagsAt(diags, "openapi/validation/validation-entry-count", "/components/schemas/R/required"), family.name)
	}
}

// TestAbsentValue_AnyOtherValueSaysSomething holds the limit of the reading:
// an applicator at its default, a nullable where the dialect defines no such
// keyword, an empty format, whose value is collected, and a floor above 0 each
// say something beside the $ref, so the position holds a node of its own.
func TestAbsentValue_AnyOtherValueSaysSomething(t *testing.T) {
	t.Parallel()
	obj := "Obj: {type: object, properties: {a: {type: string}}}"
	for _, keyword := range []string{"additionalProperties: true", "nullable: false", "format: ''", "minProperties: 1"} {
		doc, _ := parseVerified(t, conjunctionSpec("3.1.0", "{allOf: [{$ref: '#/components/schemas/Obj'}], "+keyword+"}", obj))
		for _, at := range conjunctionPositions {
			assert.NotEqual(t, componentID("Obj"), usedAt(t, doc, at), "%s says something at %s", keyword, at)
		}
	}
}

// TestAbsentValue_AnEmptyPatternIsLeftOutAtEveryPosition holds that `pattern:
// ""`, which matches every string, is read as left out wherever it is written,
// beside one type, beside a bound, untyped, beside a type list and beside a
// $ref, keeping and reporting nothing, while `format: ""`, an annotation whose
// value is collected, is kept.
func TestAbsentValue_AnEmptyPatternIsLeftOutAtEveryPosition(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, admissionSpec("3.1.0", "",
		"Str: {type: string}",
		"S: {type: string, pattern: ''}",
		"Bounded: {type: string, minLength: 1, pattern: ''}",
		"P: {pattern: ''}",
		"U: {type: [string, integer], pattern: ''}",
		"R: {$ref: '#/components/schemas/Str', pattern: ''}",
		"F: {type: string, format: ''}",
	))
	for _, name := range []string{"S", "Bounded", "P", "U", "R"} {
		at := jsontext.Pointer("/components/schemas/" + name)
		assert.Empty(t, keptUnder(doc, at), "%s keeps nothing", name)
		for _, d := range diags {
			assert.False(t, underPointer(string(d.Provenance.Pointer), string(at)), "%s reports nothing: %s", name, d.Message)
		}
	}
	scalar, ok := typeByName(doc, "S").(*ir.Scalar)
	require.True(t, ok)
	assert.Nil(t, scalar.Constraints, "S holds no pattern")
	bounded, ok := typeByName(doc, "Bounded").(*ir.Scalar)
	require.True(t, ok)
	assert.Equal(t, &ir.Constraints{MinLength: new(int64(1))}, bounded.Constraints)
	assert.Contains(t, keptUnder(doc, "/components/schemas/F"), jsontext.Pointer("/components/schemas/F/format"),
		"an empty format is kept")
}

// TestAbsentValue_AFalseFlagIsNoValueBesideATrueOne holds that readOnly or
// writeOnly written false by one writer of a node and true by another is the
// true alone, kept once at its writer and reported once, the false kept
// nowhere, in either order of two entries, and that the false alone keeps
// nothing.
func TestAbsentValue_AFalseFlagIsNoValueBesideATrueOne(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, admissionSpec("3.1.0", "",
		"PR: {allOf: [{type: string, readOnly: true}], readOnly: false}",
		"PW: {allOf: [{type: string, writeOnly: true}], writeOnly: false}",
		"PRE: {allOf: [{type: string, readOnly: true}, {readOnly: false}]}",
		"PRER: {allOf: [{type: string, readOnly: false}, {readOnly: true}]}",
		"Lone: {type: string, readOnly: false}",
	))
	for name, kept := range map[string]string{
		"PR": "/allOf/0/readOnly", "PW": "/allOf/0/writeOnly", "PRE": "/allOf/0/readOnly", "PRER": "/allOf/1/readOnly",
	} {
		at := jsontext.Pointer("/components/schemas/" + name)
		keyword := kept[strings.LastIndex(kept, "/")+1:]
		unmodeled := typeByName(doc, name).Common().Unmodeled
		require.Len(t, unmodeled, 1, "%s keeps the true once: %v", name, unmodeled)
		entry := unmodeledEntry(t, unmodeled, "openapi:"+keyword)
		assert.JSONEq(t, "true", string(entry.Value), name)
		assert.Equal(t, at+jsontext.Pointer(kept), entry.Provenance.Pointer, name)
		var reported []jsontext.Pointer
		for _, d := range diags {
			if underPointer(string(d.Provenance.Pointer), string(at)) {
				reported = append(reported, d.Provenance.Pointer)
			}
		}
		assert.Equal(t, []jsontext.Pointer{at + jsontext.Pointer(kept)}, reported, "%s reports the true once", name)
	}
	assert.Empty(t, typeByName(doc, "Lone").Common().Unmodeled, "a false alone keeps nothing")
	assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/Lone/readOnly"))
}

// TestAbsentValue_ARedeclaredMemberFoldsAFloorOfZeroAsNothing holds that a
// member one declaration bounds by a count floor of 0 and another not at all
// folds as two declarations bounding it by nothing do, in either order.
func TestAbsentValue_ARedeclaredMemberFoldsAFloorOfZeroAsNothing(t *testing.T) {
	t.Parallel()
	for _, member := range []string{"{type: string, minLength: 0}", "{type: array, items: {type: string}, minItems: 0}",
		"{type: object, minProperties: 0}"} {
		plain := member[:strings.LastIndex(member, ",")] + "}"
		declares := func(schema string) string { return "{type: object, properties: {p: " + schema + "}}" }
		doc, diags := parseVerified(t, admissionSpec("3.1.0", "",
			"Zero: {allOf: ["+declares(member)+", "+declares(plain)+"]}",
			"Orez: {allOf: ["+declares(plain)+", "+declares(member)+"]}",
			"None: {allOf: ["+declares(plain)+", "+declares(plain)+"]}",
		))
		none, ok := typeByName(doc, "None").(*ir.Model)
		require.True(t, ok)
		want, ok := propertyByWire(none, "p")
		require.True(t, ok)
		for _, name := range []string{"Zero", "Orez"} {
			model, ok := typeByName(doc, name).(*ir.Model)
			require.True(t, ok, name)
			got, ok := propertyByWire(model, "p")
			require.True(t, ok, name)
			assert.Equal(t, want.Constraints, got.Constraints, "%s %s", name, member)
			assert.Len(t, diagsUnder(diags, "/components/schemas/"+name+"/"), len(diagsUnder(diags, "/components/schemas/None/")),
				"%s %s reports as None does", name, member)
		}
	}
}

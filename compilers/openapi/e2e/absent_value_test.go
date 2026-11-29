// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// absentValueSpellings are the spellings of a keyword K beside a $ref to Obj,
// each with its twin writing nothing in K's place: beside an allOf of the
// $ref, on the $ref's entry, on an entry of its own, and, from 3.1, beside the
// $ref itself.
func absentValueSpellings(version, keyword string) [][2]string {
	const ref = "{$ref: '#/components/schemas/Obj'"
	out := [][2]string{
		{"{allOf: [" + ref + "}], " + keyword + "}", "{allOf: [" + ref + "}]}"},
		{"{allOf: [" + ref + ", " + keyword + "}]}", "{allOf: [" + ref + "}]}"},
		{"{allOf: [" + ref + "}, {" + keyword + "}]}", "{allOf: [" + ref + "}, {}]}"},
	}
	if version != "3.0.3" {
		out = append(out, [2]string{ref + ", " + keyword + "}", ref + "}"})
	}
	return out
}

// absentValueTree is doc's types as its JSON encodes them, and its findings
// but those of a keyword written beside a $ref at 3.0, which are of the
// spelling, sorted.
func absentValueTree(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) string {
	t.Helper()
	findings := []string{}
	for _, d := range diags {
		if d.Code != "openapi/later-version-construct" {
			findings = append(findings, d.Code+" "+string(d.Provenance.Pointer)+" "+d.Message)
		}
	}
	slices.Sort(findings)
	raw, err := json.Marshal(doc.Types, json.Deterministic(true))
	require.NoError(t, err)
	return string(raw) + "\n" + strings.Join(findings, "\n")
}

// TestAbsentValue_AKeywordAtItsAbsentValueLowersAsLeftOut holds that a
// keyword written beside a $ref at the value its dialect equates with its
// absence says nothing (docs/compilers/openapi.md#null-keywords): the position
// lowers as the same schema with the keyword left out does, keeping and
// reporting nothing more, at a component, a property, an items and a
// parameter, in every spelling.
func TestAbsentValue_AKeywordAtItsAbsentValueLowersAsLeftOut(t *testing.T) {
	t.Parallel()
	obj := "Obj: {type: object, properties: {a: {type: string}}}"
	for version, keywords := range map[string][]string{
		"3.0.3": {"nullable: false", "readOnly: false", "writeOnly: false", "deprecated: false", "uniqueItems: false",
			"minProperties: 0", "exclusiveMinimum: false", "pattern: ''"},
		"3.1.0": {"readOnly: false", "writeOnly: false", "deprecated: false", "uniqueItems: false", "minProperties: 0",
			"minLength: 0", "minItems: 0", "required: []", "pattern: ''"},
	} {
		for _, keyword := range keywords {
			for _, spelling := range absentValueSpellings(version, keyword) {
				t.Run(version+"/"+spelling[0], func(t *testing.T) {
					t.Parallel()
					doc, diags := parseVerified(t, conjunctionSpec(version, spelling[0], obj))
					twin, twinDiags := parseVerified(t, conjunctionSpec(version, spelling[1], obj))
					assert.Equal(t, absentValueTree(t, twin, twinDiags), absentValueTree(t, doc, diags))
					for _, at := range conjunctionPositions[1:] {
						assert.Equal(t, componentID("Obj"), usedAt(t, doc, at), "the reference at %s", at)
					}
				})
			}
		}
	}
}

// TestAbsentValue_AnyOtherValueSaysSomething holds the limit of that reading:
// an applicator at its default, and a nullable where no dialect of the
// document defines the keyword, each say something beside the $ref, so the
// position holds a node of its own (docs/compilers/openapi.md#null-keywords).
func TestAbsentValue_AnyOtherValueSaysSomething(t *testing.T) {
	t.Parallel()
	obj := "Obj: {type: object, properties: {a: {type: string}}}"
	for _, keyword := range []string{"additionalProperties: true", "nullable: false"} {
		doc, _ := parseVerified(t, conjunctionSpec("3.1.0", "{allOf: [{$ref: '#/components/schemas/Obj'}], "+keyword+"}", obj))
		for _, at := range conjunctionPositions {
			assert.NotEqual(t, componentID("Obj"), usedAt(t, doc, at), "%s says something at %s", keyword, at)
		}
	}
}

// TestAbsentValue_AnEmptyPatternIsLeftOutAtEveryPosition holds that `pattern:
// ""`, which matches every string, is read as left out wherever it is written,
// beside one type, untyped, beside a type list and beside a $ref, keeping and
// reporting nothing, while `format: ""`, an annotation whose value is
// collected, is kept (docs/compilers/openapi.md#null-keywords).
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
			assert.NotEqual(t, at, d.Provenance.Pointer, "%s reports nothing: %s", name, d.Message)
		}
	}
	scalar, ok := typeByName(doc, "S").(*ir.Scalar)
	require.True(t, ok)
	assert.Nil(t, scalar.Constraints, "S holds no pattern")
	assert.Contains(t, keptUnder(doc, "/components/schemas/F"), jsontext.Pointer("/components/schemas/F/format"),
		"an empty format is kept")
}

// TestAbsentValue_AFalseFlagIsNoValueBesideATrueOne holds that readOnly or
// writeOnly written false by one writer of a node and true by another is the
// true alone, kept once at its writer and reported once, the false kept
// nowhere, in either order of two entries, and that the false alone keeps
// nothing (docs/compilers/openapi.md#allof-inline-residue).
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
			if strings.HasPrefix(string(d.Provenance.Pointer), string(at)+"/") || d.Provenance.Pointer == at {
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
// folds as two declarations bounding it by nothing do, in either order
// (docs/compilers/openapi.md#allof-redeclared-property).
func TestAbsentValue_ARedeclaredMemberFoldsAFloorOfZeroAsNothing(t *testing.T) {
	t.Parallel()
	for _, member := range []string{"{type: string, minLength: 0}", "{type: array, items: {type: string}, minItems: 0}",
		"{type: object, minProperties: 0}"} {
		plain := member[:strings.LastIndex(member, ",")] + "}"
		declares := func(schema string) string { return "{type: object, properties: {p: " + schema + "}}" }
		doc, _ := parseVerified(t, admissionSpec("3.1.0", "",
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
		}
	}
}

// TestAbsentValue_ANullOnAKeyNoDialectDefinesIsAValue holds that a null
// written on a key no dialect defines is a value, which another writer of the
// node writing the key otherwise collides with: the compile draws no internal
// error and keeps both values (docs/compilers/openapi.md#null-keywords).
func TestAbsentValue_ANullOnAKeyNoDialectDefinesIsAValue(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, admissionSpec("3.1.0", "",
		"Z1: {allOf: [{type: string, foo: null}], foo: 1}",
		"ZF: {allOf: [{type: string, foo: 2}], foo: null}",
		"ZE: {allOf: [{type: string, foo: null}, {foo: 2}]}",
		"ZER: {allOf: [{type: string, foo: 2}, {foo: null}]}",
	))
	assertNoErrorDiags(t, diags)
	for name, other := range map[string]string{"Z1": "1", "ZF": "2", "ZE": "2", "ZER": "2"} {
		unmodeled := typeByName(doc, name).Common().Unmodeled
		values := make([]string, 0, len(unmodeled))
		for key, entry := range unmodeled {
			raw := string(entry.Value)
			if key != "openapi:foo" {
				raw = strings.TrimPrefix(strings.TrimSuffix(raw, "}"), `{"foo":`)
			}
			values = append(values, raw)
		}
		assert.ElementsMatch(t, []string{"null", other}, values, name)
	}
}

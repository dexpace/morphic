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

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// keptValuesOf returns, for each Unmodeled entry of unmodeled, the value it
// holds for keyword: the entry's own under the plain key, or the member of an
// entry holding a whole schema. A value is its JSON text.
func keptValuesOf(t *testing.T, unmodeled ir.Unmodeled, keyword string) []string {
	t.Helper()
	var out []string
	for key, entry := range unmodeled {
		if key == "openapi:"+keyword || strings.HasSuffix(key, "/"+keyword) && !strings.Contains(key, "allOf/") {
			out = append(out, string(entry.Value))
			continue
		}
		var members map[string]jsontext.Value
		if json.Unmarshal(entry.Value, &members) == nil {
			if value, held := members[keyword]; held {
				out = append(out, string(value))
			}
		}
	}
	slices.Sort(out)
	return out
}

// reportsNaming returns the findings of diags drawn at or under at whose
// message names keyword.
func reportsNaming(diags []ir.Diagnostic, at jsontext.Pointer, keyword string) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, d := range diags {
		under := underPointer(string(d.Provenance.Pointer), string(at))
		if under && slices.Contains(strings.FieldsFunc(d.Message, func(r rune) bool {
			return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-$", r)
		}), keyword) {
			out = append(out, d)
		}
	}
	return out
}

// TestPendingKeeps_TheRecordedDoubleKeepsHold holds the three places a value is
// kept twice on purpose: an entry kept whole holds every key it writes, so
// one the position writes alike is kept there and at the position; an
// extension the promotion policy reads is kept at each writer; and an entry
// inside a flattened entry kept whole is kept inside its copy and under its
// own path.
func TestPendingKeeps_TheRecordedDoubleKeepsHold(t *testing.T) {
	t.Parallel()
	doc, _ := parseVerified(t, admissionSpec("3.1.0", "",
		"A: {type: object, allOf: [{foo: 1, x-k: 1}, {x-k: 2}], foo: 1}",
		"B: {allOf: [{type: string, x-deprecated-reason: r, x-k: 1}, {x-k: 2}], x-deprecated-reason: r}",
		"C: {type: object, allOf: [{allOf: [false], x-k: 1}, {x-k: 2}]}",
	))
	a := typeByName(doc, "A").Common().Unmodeled
	assert.Equal(t, []string{"1", "1"}, keptValuesOf(t, a, "foo"), "inside the whole entry and at the position")
	assert.Contains(t, a, "openapi:foo")
	b := typeByName(doc, "B").Common().Unmodeled
	assert.Equal(t, []string{`"r"`, `"r"`}, keptValuesOf(t, b, "x-deprecated-reason"), "at each writer")
	assert.Contains(t, b, "openapi:x-deprecated-reason")
	c := typeByName(doc, "C").Common().Unmodeled
	assert.Equal(t, "false", string(openapitest.RequireEntry(t, c, "openapi:allOf/0/allOf/0").Value), "under its own path")
	var flattened map[string]any
	require.NoError(t, json.Unmarshal(openapitest.RequireEntry(t, c, "openapi:allOf/0").Value, &flattened))
	assert.Equal(t, []any{false}, flattened["allOf"], "and inside the flattened entry's copy")
}

// TestPendingKeeps_AnEntryKeptWholeIsReportedOnceNamingWhatItHolds holds an entry
// kept whole for one keyword that also writes a validation-only one: one
// Unmodeled entry holds both, and one report at the entry names both.
func TestPendingKeeps_AnEntryKeptWholeIsReportedOnceNamingWhatItHolds(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, admissionSpec("3.1.0", "",
		"T: {type: object, properties: {a: {type: string}}}",
		"Entry: {allOf: [{$ref: '#/components/schemas/T'}, {unevaluatedProperties: false, not: {required: [a]}}]}",
	))
	kept := typeByName(doc, "Entry").Common().Unmodeled
	require.Len(t, kept, 1, "one entry: %v", kept)
	var whole map[string]any
	require.NoError(t, json.Unmarshal(openapitest.RequireEntry(t, kept, "openapi:allOf/1").Value, &whole))
	assert.Contains(t, whole, "unevaluatedProperties")
	assert.Contains(t, whole, "not")
	reports := diagsUnder(diags, "/components/schemas/Entry")
	require.Len(t, reports, 1, "one report for the one entry: %+v", reports)
	assert.Equal(t, jsontext.Pointer("/components/schemas/Entry/allOf/1"), reports[0].Provenance.Pointer)
	assert.Contains(t, reports[0].Message, "unevaluatedProperties")
	assert.Contains(t, reports[0].Message, "not")
}

// TestPendingKeeps_AKeywordIsReportedAsItsFlatSpellingReportsIt holds one report
// per keyword kept, worded as the flat spelling words it: a union kept beside
// a value set is explained alike on an entry and beside the allOf, its dead
// branch and the member of the set it refuses too, and an entry's unknown
// keywords draw one report each, at the keyword, as written flat.
func TestPendingKeeps_AKeywordIsReportedAsItsFlatSpellingReportsIt(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, admissionSpec("3.1.0", "",
		"T: {type: string}",
		"Beside: {allOf: [{$ref: '#/components/schemas/T'}], enum: [a, b], oneOf: [{enum: [a]}, {type: integer}]}",
		"Entry: {allOf: [{$ref: '#/components/schemas/T'}, {enum: [a, b], oneOf: [{enum: [a]}, {type: integer}]}]}",
		"Flat: {type: object, k0a: 1, k0b: 1, k0c: 1}",
		"Split: {type: object, allOf: [{k0a: 1, k0b: 1, k0c: 1}, {k1a: 1, k1b: 1, k1c: 1}]}",
	))
	assert.Equal(t, unmodeledKeySet(typeByName(doc, "Beside").Common().Unmodeled),
		unmodeledKeySet(typeByName(doc, "Entry").Common().Unmodeled))
	beside := reportsNaming(diags, "/components/schemas/Beside", "oneOf")
	entry := reportsNaming(diags, "/components/schemas/Entry", "oneOf")
	messages := func(reports []ir.Diagnostic) []string {
		out := make([]string, 0, len(reports))
		for _, report := range reports {
			out = append(out, report.Message)
		}
		slices.Sort(out)
		return out
	}
	assert.Len(t, beside, 3, "the union's keep, its dead branch and the member it refuses")
	assert.Equal(t, messages(beside), messages(entry), "one sentence for one reason")

	flat := diagsAt(diags, diag.UnknownSchemaKeyword, "/components/schemas/Flat/k0a")
	for _, entry := range []string{"allOf/0/k0", "allOf/1/k1"} {
		for _, suffix := range []string{"a", "b", "c"} {
			at := "/components/schemas/Split/" + entry + suffix
			assert.Equal(t, flat, diagsAt(diags, diag.UnknownSchemaKeyword, at), at)
		}
	}
	assert.Len(t, diagsUnder(diags, "/components/schemas/Split"), 6, "one report per keyword kept")
}

// unmodeledKeySet lists unmodeled's keys, sorted.
func unmodeledKeySet(unmodeled ir.Unmodeled) []string {
	keys := make([]string, 0, len(unmodeled))
	for key := range unmodeled {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// TestPendingKeeps_AValueABuildKeepsIsReportedOnceUnderOneKey holds what an inline
// principal's build keeps, which an entry around it writes alike while the
// keywords beside the outer allOf write it otherwise: kept once with one
// report, as a passed-over union as a kept format, each under a key of the
// same shape, the position's own under the plain key.
func TestPendingKeeps_AValueABuildKeepsIsReportedOnceUnderOneKey(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, admissionSpec("3.1.0", "",
		"Build: {allOf: [{allOf: [{oneOf: [{type: string}, {type: integer}], anyOf: [{type: string}, {type: boolean}]}], "+
			"anyOf: [{type: string}, {type: boolean}]}], anyOf: [{type: string}, {type: number}]}",
		"Fmt: {allOf: [{allOf: [{type: string, format: byte, contentEncoding: base64url}], format: byte}], format: uuid}",
	))
	keyOf := func(name, keyword, inner string) string {
		t.Helper()
		var key string
		for k, entry := range typeByName(doc, name).Common().Unmodeled {
			if k != "openapi:"+keyword && strings.Contains(string(entry.Value), inner) {
				assert.Empty(t, key, "%s keeps the inner %s once", name, keyword)
				key = k
			}
		}
		return key
	}
	build, format := keyOf("Build", "anyOf", "boolean"), keyOf("Fmt", "format", "byte")
	assert.NotEmpty(t, build)
	assert.Equal(t, format, build, "one key shape whichever keyword the build keeps")
	assert.Len(t, reportsNaming(diags, "/components/schemas/Build/allOf/0", "anyOf"), 1, "one report for the one writing")
	assert.Len(t, reportsNaming(diags, "/components/schemas/Fmt/allOf/0", "format"), 1)
	assert.JSONEq(t, `[{"type":"string"},{"type":"number"}]`,
		string(openapitest.RequireEntry(t, typeByName(doc, "Build").Common().Unmodeled, "openapi:anyOf").Value))
}

// TestPendingKeeps_AnEntryKeptWholeTakesItsKeywordsReason holds an entry kept
// whole for a keyword another writer gives otherwise to the reason that keyword
// is kept under alone, on that entry or beside the allOf; on a number as text,
// two patterns, which intersect in no value.
func TestPendingKeeps_AnEntryKeptWholeTakesItsKeywordsReason(t *testing.T) {
	t.Parallel()
	paths := "paths:\n  /a:\n    get:\n      parameters:\n" +
		"        - {name: r, in: query, schema: {allOf: [{type: string}, {xml: {name: a}}], xml: {name: b}}}\n" +
		"        - {name: x, in: query, schema: {type: string, xml: {name: b}}}\n" +
		"      responses: {'200': {description: ok}}\n"
	doc, _ := parseVerified(t, admissionSpec("3.1.0", paths,
		"P: {allOf: [{type: string, dependentRequired: {a: [z]}}], dependentRequired: {b: [z]}}",
		"E: {allOf: [{type: string}, {dependentRequired: {a: [z]}}], dependentRequired: {b: [z]}}",
		"E1: {allOf: [{type: string}, {dependentRequired: {a: [z]}}]}",
		"PD: {allOf: [{type: string, default: a}], default: b}",
		"ED: {allOf: [{type: string}, {default: a}], default: b}",
		"D1: {allOf: [{type: string}, {default: a}]}",
		"ET: {allOf: [{type: string, format: int64}, {pattern: a}], pattern: b}",
		"T1: {allOf: [{type: string, format: int64}, {pattern: a}]}",
	))
	alone := func(name, key string) ir.UnmodeledReason {
		t.Helper()
		return openapitest.RequireEntry(t, typeByName(doc, name).Common().Unmodeled, key).Reason
	}
	for name, tc := range map[string]struct{ key, twin, twinKey string }{
		"P":  {"openapi:allOf/0", "E1", "openapi:dependentRequired"},
		"E":  {"openapi:allOf/1", "E1", "openapi:dependentRequired"},
		"PD": {"openapi:allOf/0", "D1", "openapi:default"},
		"ED": {"openapi:allOf/1", "D1", "openapi:default"},
		"ET": {"openapi:allOf/1", "T1", "openapi:pattern"},
	} {
		assert.Equal(t, alone(tc.twin, tc.twinKey), alone(name, tc.key), name)
	}
	operation := operationAt(t, doc, "GET", "/a")
	require.Len(t, operation.Params, 2)
	byName := map[string]ir.Unmodeled{}
	for _, param := range operation.Params {
		byName[param.Name.Source] = param.Unmodeled
	}
	assert.Equal(t, openapitest.RequireEntry(t, byName["x"], "openapi:schema/xml").Reason,
		openapitest.RequireEntry(t, byName["r"], "openapi:schema/allOf/1").Reason, "a parameter's xml")
}

// TestPendingKeeps_AKeywordWrittenAlikeIsKeptAndReportedOnce holds one writing of
// a keyword two writers of one node give alike to one keep and one report:
// at a property, a parameter and a header as at a component, where the
// principal is kept whole for an extension the conjuncts give otherwise; a
// 3.0 exclusive flag with no bound; and a default two entries write.
func TestPendingKeeps_AKeywordWrittenAlikeIsKeptAndReportedOnce(t *testing.T) {
	t.Parallel()
	const ev, nt, xm = "{allOf: [{type: string, x-v: 1, x-k: 1}, {x-k: 2}], x-v: 1}",
		"{allOf: [{type: string, not: {minLength: 1}, x-k: 1}, {x-k: 2}], not: {minLength: 1}}",
		"{allOf: [{type: string, xml: {name: a}, x-k: 1}, {x-k: 2}], xml: {name: a}}"
	paths := "paths:\n  /a:\n    get:\n      parameters:\n" +
		"        - {name: q, in: query, schema: " + ev + "}\n" +
		"        - {name: r, in: query, schema: " + nt + "}\n" +
		"        - {name: s, in: query, schema: " + xm + "}\n" +
		"      responses:\n        '200':\n          description: ok\n          headers:\n" +
		"            H: {schema: " + ev + "}\n"
	doc, diags := parseVerified(t, admissionSpec("3.1.0", paths,
		"TOP: "+ev, "PR: {type: object, properties: {p: "+ev+", n: "+nt+"}}"))
	operation := operationAt(t, doc, "GET", "/a")
	require.Len(t, operation.Params, 3)
	params := map[string]ir.Unmodeled{}
	for _, param := range operation.Params {
		params[param.Name.Source] = param.Unmodeled
	}
	holder := requireModelOf(t, doc, "PR")
	p := requireProperty(t, holder, "p")
	n := requireProperty(t, holder, "n")
	require.Len(t, operation.Responses, 1)
	require.Len(t, operation.Responses[0].Headers, 1)
	for _, tc := range []struct {
		name, keyword string
		kept          ir.Unmodeled
		at            jsontext.Pointer
	}{
		{"component", "x-v", typeByName(doc, "TOP").Common().Unmodeled, "/components/schemas/TOP"},
		{"property", "x-v", p.Unmodeled, "/components/schemas/PR/properties/p"},
		{"parameter", "x-v", params["q"], "/paths/~1a/get/parameters/0/schema"},
		{"header", "x-v", operation.Responses[0].Headers[0].Unmodeled, "/paths/~1a/get/responses/200/headers/H/schema"},
		{"property's not", "not", n.Unmodeled, "/components/schemas/PR/properties/n"},
		{"parameter's not", "not", params["r"], "/paths/~1a/get/parameters/1/schema"},
		{"parameter's xml", "xml", params["s"], "/paths/~1a/get/parameters/2/schema"},
	} {
		assert.Len(t, keptValuesOf(t, tc.kept, tc.keyword), 1, "%s keeps %s once: %v", tc.name, tc.keyword, tc.kept)
		assert.LessOrEqual(t, len(reportsNaming(diags, tc.at, tc.keyword)), 1, "%s reports %s at most once", tc.name, tc.keyword)
	}

	doc, diags = parseVerified(t, admissionSpec("3.0.3", "",
		"X: {allOf: [{type: number, exclusiveMinimum: true}], exclusiveMinimum: true}",
		"XM: {allOf: [{type: number, exclusiveMaximum: true}], exclusiveMaximum: true}",
	))
	for name, keyword := range map[string]string{"X": "exclusiveMinimum", "XM": "exclusiveMaximum"} {
		assert.Len(t, keptValuesOf(t, typeByName(doc, name).Common().Unmodeled, keyword), 1, name)
		assert.Len(t, reportsNaming(diags, jsontext.Pointer("/components/schemas/"+name), keyword), 1, "%s is warned of once", name)
	}

	doc, diags = parseVerified(t, admissionSpec("3.1.0", "", "EE: {allOf: [{type: string}, {default: a}, {default: a}]}"))
	assert.Equal(t, []string{`"a"`}, keptValuesOf(t, typeByName(doc, "EE").Common().Unmodeled, "default"))
	assert.Len(t, reportsNaming(diags, "/components/schemas/EE", "default"), 1, "reported once")
}

// TestPendingKeeps_AnEnumAConstPassesOverIsKeptAtEachConjunct holds the enum an inline
// principal's const passes over where another writer writes the const or an
// enum: kept, as written alone, at the plain key where it is the only enum,
// and beside the position's own under the principal's entry key.
func TestPendingKeeps_AnEnumAConstPassesOverIsKeptAtEachConjunct(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, admissionSpec("3.1.0", "",
		"Alone: {allOf: [{type: string, const: a, enum: [a, b]}]}",
		"Both: {allOf: [{type: string, const: a, enum: [a, b]}], const: a, enum: [a, c]}",
		"Const: {allOf: [{type: string, const: a, enum: [a, b]}], const: a}",
		"Enum: {allOf: [{type: string, const: a, enum: [a, b]}], enum: [a, c]}",
		"Entry: {allOf: [{type: string}, {const: a, enum: [a, b]}], const: a}",
		"Prop: {type: object, properties: {p: {allOf: [{type: string, const: a, enum: [a, b]}], const: a}}}",
	))
	alone := reportsNaming(diags, "/components/schemas/Alone", "enum")
	require.Len(t, alone, 1)
	for _, name := range []string{"Const", "Entry"} {
		kept := typeByName(doc, name).Common().Unmodeled
		assert.JSONEq(t, `["a","b"]`, string(openapitest.RequireEntry(t, kept, "openapi:enum").Value), name)
		reports := reportsNaming(diags, jsontext.Pointer("/components/schemas/"+name), "enum")
		if assert.Len(t, reports, 1, name) {
			assert.Equal(t, alone[0].Message, reports[0].Message, name)
		}
	}
	holder := requireModelOf(t, doc, "Prop")
	p := requireProperty(t, holder, "p")
	held := p.Unmodeled
	if literal, isNode := doc.Types[p.Type.Target]; isNode && len(literal.Common().Unmodeled) > 0 {
		held = literal.Common().Unmodeled
	}
	assert.Equal(t, []string{`["a","b"]`}, keptValuesOf(t, held, "enum"), "at a property")
	for name, position := range map[string]string{"Both": `["a","c"]`, "Enum": `["a","c"]`} {
		kept := typeByName(doc, name).Common().Unmodeled
		assert.JSONEq(t, position, string(openapitest.RequireEntry(t, kept, "openapi:enum").Value), "%s: the position's", name)
		var principal map[string]any
		require.NoError(t, json.Unmarshal(openapitest.RequireEntry(t, kept, "openapi:allOf/0").Value, &principal), name)
		assert.Equal(t, []any{"a", "b"}, principal["enum"], "%s: the principal's", name)
	}
}

// TestPendingKeeps_ANullOnAKeyNoDialectDefinesIsAValue holds a null written on a key
// no dialect defines as a value another writer's collides with, in either
// order of two entries and at a property: no internal error, each value kept
// once, the position's under the plain key and an entry's under its entry key,
// and two entries' each under its own, with one report per value kept.
func TestPendingKeeps_ANullOnAKeyNoDialectDefinesIsAValue(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, admissionSpec("3.1.0", "",
		"Z1: {allOf: [{type: string, foo: null}], foo: 1}",
		"ZF: {allOf: [{type: string, foo: 2}], foo: null}",
		"ZE: {allOf: [{type: string, foo: null}, {foo: 2}]}",
		"ZER: {allOf: [{type: string, foo: 2}, {foo: null}]}",
		"ZP: {type: object, properties: {p: {allOf: [{type: string, foo: null}], foo: 1}}}",
	))
	assertNoErrorDiags(t, diags)
	holder := requireModelOf(t, doc, "ZP")
	p := requireProperty(t, holder, "p")
	for _, tc := range []struct {
		name, plain string
		values      []string
		kept        ir.Unmodeled
		at          jsontext.Pointer
	}{
		{"Z1", "1", []string{"1", "null"}, typeByName(doc, "Z1").Common().Unmodeled, "/components/schemas/Z1"},
		{"ZF", "null", []string{"2", "null"}, typeByName(doc, "ZF").Common().Unmodeled, "/components/schemas/ZF"},
		{"ZE", "", []string{"2", "null"}, typeByName(doc, "ZE").Common().Unmodeled, "/components/schemas/ZE"},
		{"ZER", "", []string{"2", "null"}, typeByName(doc, "ZER").Common().Unmodeled, "/components/schemas/ZER"},
		{"ZP.p", "1", []string{"1", "null"}, p.Unmodeled, "/components/schemas/ZP/properties/p"},
	} {
		values := keptValuesOf(t, tc.kept, "foo")
		assert.Equal(t, tc.values, values, "%s keeps each value once", tc.name)
		plain, hasPlain := tc.kept["openapi:foo"]
		if tc.plain == "" {
			assert.False(t, hasPlain, "%s: no writer is outermost, so no plain key", tc.name)
		} else if assert.True(t, hasPlain, tc.name) {
			assert.Equal(t, tc.plain, string(plain.Value), "%s: the plain key holds the position's", tc.name)
		}
		assert.Len(t, reportsNaming(diags, tc.at, "foo"), len(values), "%s: one report per value kept", tc.name)
	}
}

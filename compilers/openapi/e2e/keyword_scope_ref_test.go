// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"maps"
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

// scalarTargets are the named scalars a format or a content keyword is
// written beside a $ref to: plain primitives, a string carrying an encoding of
// its own, and format primitives.
var scalarTargets = []string{
	"S: {type: string, maxLength: 36}",
	"I: {type: integer}",
	"SX: {type: string, format: x-other}",
	"SU: {type: string, format: uuid}",
	"I64: {type: integer, format: int64}",
	"I32: {type: integer, format: int32}",
	"D: {type: string, format: date}",
}

// besideRefOutcome is how a use beside a $ref to a scalar lowers: as a
// restriction of the reference carrying the keyword's Encoding, rooted at the
// primitive the keyword selects with the reference kept, as the reference
// alone, or as at the base, keeping the keyword.
type besideRefOutcome int

const (
	restrictsTheReference besideRefOutcome = iota
	choosesTheKeyword
	saysNothing
	keepsTheKeyword
)

// besideRefCase is one use, what its keyword reads as written flat over the
// target's JSON type, the component it names, the outcome, and where its one
// report is drawn when it draws one.
type besideRefCase struct {
	name, use, twin, target string
	outcome                 besideRefOutcome
	reportAt                string
}

// assertBesideRef compiles each case's use and twin beside the scalar targets,
// in version and in both declaration orders, and holds the use to its outcome.
func assertBesideRef(t *testing.T, version string, cases []besideRefCase) {
	t.Helper()
	for _, tc := range cases {
		schemas := append(slices.Clone(scalarTargets), "Use: "+tc.use, "Twin: "+tc.twin)
		t.Run(tc.name, func(t *testing.T) {
			inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
				doc, diags := compileUnrefused(t, admissionSpec(version, "", schemas...))
				use, ok := kindNode(t, doc, componentID("Use")).(*ir.Scalar)
				require.True(t, ok, "%s: a use of a scalar is a scalar", tc.name)
				require.NotNil(t, use.Base, tc.name)
				twin, ok := kindNode(t, doc, componentID("Twin")).(*ir.Scalar)
				require.True(t, ok, "%s: the twin is a scalar", tc.name)
				require.NotNil(t, twin.Base, tc.name)
				assertBesideRefOutcome(t, tc, use, twin, diags)
			})
		})
	}
}

// assertBesideRefOutcome holds use to the outcome tc names, against twin, the
// keyword written flat over the target's JSON type.
func assertBesideRefOutcome(t *testing.T, tc besideRefCase, use, twin *ir.Scalar, diags []ir.Diagnostic) {
	t.Helper()
	reports := degradedInfoPointers(diags)
	var under []string
	for _, pointer := range reports {
		if strings.HasPrefix(string(pointer), "/components/schemas/Use") {
			under = append(under, string(pointer))
		}
	}
	switch tc.outcome {
	case restrictsTheReference:
		assert.Equal(t, componentID(tc.target), use.Base.Target, "%s: a restriction of the reference", tc.name)
		assert.Equal(t, twinEncodingAt(twin.Encoding, "Use"), use.Encoding, "%s: carrying the Encoding the keyword reads as flat", tc.name)
		assert.Empty(t, keptOn(use), tc.name)
		assert.Empty(t, under, tc.name)
	case choosesTheKeyword:
		assert.Equal(t, twin.Base.Target, use.Base.Target, "%s: rooted at the primitive the keyword selects", tc.name)
		assert.Equal(t, twin.Encoding, use.Encoding, tc.name)
		assert.Equal(t, degradedKept("openapi:$ref"), keptOn(use), "%s: the reference kept as a passed-over conjunct", tc.name)
		assert.Equal(t, []string{tc.reportAt}, under, "%s: one report, where the $ref is written", tc.name)
	case saysNothing:
		assert.Equal(t, componentID(tc.target), use.Base.Target, "%s: the reference alone", tc.name)
		assert.Nil(t, use.Encoding, tc.name)
		assert.Empty(t, keptOn(use), tc.name)
		assert.Empty(t, under, tc.name)
	case keepsTheKeyword:
		assertKeptBesideRef(t, tc, use, diags, under)
	default:
		t.Fatalf("%s: no outcome %d", tc.name, tc.outcome)
	}
}

// twinEncodingAt returns enc, the twin's Encoding, as written at the component
// named: a content schema it holds is a node of the position writing it, so the
// use's sits at its own pointer where the twin's sits at the twin's.
func twinEncodingAt(enc *ir.Encoding, name string) *ir.Encoding {
	if enc == nil || enc.Schema == nil {
		return enc
	}
	out, schema := *enc, *enc.Schema
	schema.Target = ir.TypeID(strings.Replace(string(schema.Target), "/components/schemas/Twin/", "/components/schemas/"+name+"/", 1))
	out.Schema = &schema
	return &out
}

// assertKeptBesideRef holds use to a use of the reference keeping the one
// keyword written beside it, for want of a home, with one report saying so in
// the words a kept format draws: the shape is a Scalar, so no report says it
// has no Encoding field.
func assertKeptBesideRef(t *testing.T, tc besideRefCase, use *ir.Scalar, diags []ir.Diagnostic, under []string) {
	t.Helper()
	assert.Equal(t, componentID(tc.target), use.Base.Target, "%s: a use of the reference", tc.name)
	assert.Nil(t, use.Encoding, tc.name)
	kept := keptOn(use)
	require.Len(t, kept, 1, "%s: the keyword kept", tc.name)
	for key, reason := range kept {
		assert.Equal(t, ir.ReasonDegradedLowering, reason, "%s: %s is kept for want of a home", tc.name, key)
		message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, tc.reportAt)
		assert.Contains(t, message, "no home for "+strings.TrimPrefix(key, "openapi:"), tc.name)
		assert.NotContains(t, message, "no Encoding field", "%s: the shape is a Scalar", tc.name)
	}
	assert.Equal(t, []string{tc.reportAt}, under, tc.name)
}

// TestKeywordScope_AFormatBesideARefToAScalarReadsAsItsFlatTwin holds a format
// on a conjunct beside a $ref to a scalar to what its flat twin, the format
// over the target's JSON type, reads: a format selecting no primitive of its
// own restricts the reference with its Encoding unless the target carries
// another; one selecting another primitive over a plain one, or a narrower
// format primitive, is chosen and the reference kept as a passed-over conjunct;
// one the target's primitive already is, or a wider one, says nothing; and one
// neither within nor wider than the target's is kept as at the base
// (docs/compilers/openapi.md#allof-refinement).
func TestKeywordScope_AFormatBesideARefToAScalarReadsAsItsFlatTwin(t *testing.T) {
	t.Parallel()
	entry := func(target, format string) string {
		return "{allOf: [{$ref: '#/components/schemas/" + target + "'}, {format: " + format + "}]}"
	}
	first := func(target, format string) string {
		return "{allOf: [{format: " + format + "}, {$ref: '#/components/schemas/" + target + "'}]}"
	}
	at := func(i int) string { return fmt.Sprintf("/components/schemas/Use/allOf/%d", i) }
	cases := []besideRefCase{
		{"an encoding name over an integer", entry("I", "uuid"), "{type: integer, format: uuid}", "I", restrictsTheReference, ""},
		{"an unknown format over a string", entry("S", "x-fmt"), "{type: string, format: x-fmt}", "S", restrictsTheReference, ""},
		{"an encoding of another name", entry("SX", "x-fmt"), "{type: string, format: x-fmt}", "SX", keepsTheKeyword, at(1)},
		{"uuid over a string", entry("S", "uuid"), "{type: string, format: uuid}", "S", choosesTheKeyword, at(0)},
		{"uuid over a string, the $ref last", first("S", "uuid"), "{type: string, format: uuid}", "S", choosesTheKeyword, at(1)},
		{"int32 over an integer", entry("I", "int32"), "{type: integer, format: int32}", "I", choosesTheKeyword, at(0)},
		{"an int64 as text over a string", entry("S", "int64"), "{type: string, format: int64}", "S", choosesTheKeyword, at(0)},
		{"a restated primitive", entry("SU", "uuid"), "{type: string, format: uuid}", "SU", saysNothing, ""},
		{"a narrower format primitive", entry("I64", "int32"), "{type: integer, format: int32}", "I64", choosesTheKeyword, at(0)},
		{"a wider format primitive", entry("I32", "int64"), "{type: integer, format: int64}", "I32", saysNothing, ""},
		{"a format primitive neither within nor wider", entry("D", "date-time"), "{type: string, format: date-time}", "D",
			keepsTheKeyword, at(1)},
	}
	for _, version := range bothVersions {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			assertBesideRef(t, version, cases)
		})
	}
	t.Run("beside the $ref", func(t *testing.T) {
		t.Parallel()
		beside := func(target, format string) string {
			return "{$ref: '#/components/schemas/" + target + "', format: " + format + "}"
		}
		assertBesideRef(t, "3.1.0", []besideRefCase{
			{"an encoding name over an integer", beside("I", "uuid"), "{type: integer, format: uuid}", "I", restrictsTheReference, ""},
			{"uuid over a string", beside("S", "uuid"), "{type: string, format: uuid}", "S", choosesTheKeyword,
				"/components/schemas/Use"},
		})
	})
}

// TestKeywordScope_TheContentVocabularyBesideARefToAStringRestrictsIt holds
// `contentEncoding`, `contentMediaType` and `contentSchema` beside a $ref to a
// string, or beside an allOf of one, to a restriction of the reference
// carrying the Encoding they read as flat over a string, with nothing kept,
// where the base keeps them under unimplemented as written on a shape with no
// Encoding field (GitHub #2326); beside a target carrying an encoding of
// another name they are kept for want of a home, reported as a format there
// is.
func TestKeywordScope_TheContentVocabularyBesideARefToAStringRestrictsIt(t *testing.T) {
	t.Parallel()
	const ref = "$ref: '#/components/schemas/"
	assertBesideRef(t, "3.1.0", []besideRefCase{
		{"contentEncoding", "{" + ref + "S', contentEncoding: base64}", "{type: string, contentEncoding: base64}", "S",
			restrictsTheReference, ""},
		{"contentEncoding beside an allOf", "{allOf: [{" + ref + "S'}], contentEncoding: base64}",
			"{type: string, contentEncoding: base64}", "S", restrictsTheReference, ""},
		{"contentMediaType", "{" + ref + "S', contentMediaType: text/plain}", "{type: string, contentMediaType: text/plain}", "S",
			restrictsTheReference, ""},
		{"contentSchema", "{" + ref + "S', contentMediaType: application/json, contentSchema: {type: object}}",
			"{type: string, contentMediaType: application/json, contentSchema: {type: object}}", "S", restrictsTheReference, ""},
		{"an encoding of another name", "{" + ref + "SX', contentEncoding: base64}", "{type: string, contentEncoding: base64}", "SX",
			keepsTheKeyword, "/components/schemas/Use"},
		{"an encoding of another name beside an allOf", "{allOf: [{" + ref + "SX'}], contentEncoding: base64}",
			"{type: string, contentEncoding: base64}", "SX", keepsTheKeyword, "/components/schemas/Use"},
		{"an encoding of another name on an entry", "{allOf: [{" + ref + "SX'}, {contentEncoding: base64}]}",
			"{type: string, contentEncoding: base64}", "SX", keepsTheKeyword, "/components/schemas/Use/allOf/1"},
	})
}

// TestKeywordScope_AUUIDBesideARefToAStringIsAUUID holds GitHub #2107's
// minimal form of the golden spec's three sites: a property whose allOf
// conjoins a $ref to a string with an entry writing `format: uuid` is a uuid,
// the reference kept once as a passed-over conjunct with one report at its entry,
// where the base keeps the format.
func TestKeywordScope_AUUIDBesideARefToAStringIsAUUID(t *testing.T) {
	t.Parallel()
	const property = "{type: string, allOf: [{$ref: '#/components/schemas/U'}, {format: uuid, readOnly: true, type: string}]}"
	schemas := []string{
		"U: {type: string, maxLength: 36}",
		"P: {type: object, properties: {id: " + property + "}}",
		"F: {type: object, properties: {id: {type: string, maxLength: 36, format: uuid}}}",
	}
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.0.3", "", schemas...))
		requireErrorsAndWarnings(t, diags, nil)
		p, f := modelPropertyType(t, doc, "P", "id"), modelPropertyType(t, doc, "F", "id")
		assert.Equal(t, rootPrimitive(t, doc, f), rootPrimitive(t, doc, p), "P's id is the uuid F's is")
		var refs []unmodeledSite
		for _, site := range unmodeledSites(doc) {
			if strings.Contains(site.path, "components/schemas/P") && site.key == "openapi:$ref" {
				refs = append(refs, site)
			}
		}
		require.Len(t, refs, 1, "the reference is kept once")
		assert.Equal(t, ir.ReasonDegradedLowering, refs[0].entry.Reason)
		assert.Contains(t, string(refs[0].entry.Value), "#/components/schemas/U")
		assert.Empty(t, cmp.Diff([]string{"/components/schemas/P/properties/id/allOf/0"}, pointerTexts(degradedInfoPointers(diags))), "(-want +got)")
	})
}

// modelPropertyType returns the type the property wire of the model named
// refers to.
func modelPropertyType(t *testing.T, doc *ir.Document, model, wire string) ir.TypeID {
	t.Helper()
	holder, ok := kindNode(t, doc, componentID(model)).(*ir.Model)
	require.True(t, ok, "%s is a model", model)
	for _, property := range holder.Properties {
		if property.WireName == wire {
			return property.Type.Target
		}
	}
	require.Failf(t, "no property", "%s declares no %s", model, wire)
	return ""
}

// rootPrimitive follows id through the Bases of scalars to the node no scalar
// restricts, bounded by the document's size.
func rootPrimitive(t *testing.T, doc *ir.Document, id ir.TypeID) ir.TypeID {
	t.Helper()
	seen := map[ir.TypeID]bool{}
	for !seen[id] {
		seen[id] = true
		scalar, ok := doc.Types[id].(*ir.Scalar)
		if !ok || scalar.Base == nil {
			return id
		}
		id = scalar.Base.Target
	}
	require.Failf(t, "a loop of bases", "%s", slices.Sorted(maps.Keys(seen)))
	return ""
}

// pointerTexts renders pointers for a comparison with literals.
func pointerTexts[P ~string](pointers []P) []string {
	out := make([]string, 0, len(pointers))
	for _, pointer := range pointers {
		out = append(out, string(pointer))
	}
	return out
}

// TestKeywordScope_ARestrictionOfAReferenceIsAtEveryPosition holds a
// format selecting no primitive, and the content vocabulary, beside a $ref to
// a scalar, in both spellings, to the node the flat spelling builds at every
// place a use is written: a Scalar of the position's own over the reference,
// carrying the Encoding, a carrier keeping nothing of it. A carrier holds what
// else the position declares, so the node is hoisted for the Encoding alone.
func TestKeywordScope_ARestrictionOfAReferenceIsAtEveryPosition(t *testing.T) {
	t.Parallel()
	const target = "I: {type: integer}"
	const text = "S: {type: string}"
	for _, tc := range []struct {
		use, target string
		want        ir.Encoding
	}{
		{"{" + refTo("I") + ", format: uuid}", target, ir.Encoding{Name: "uuid"}},
		{"{allOf: [{" + refTo("I") + "}, {format: uuid}]}", target, ir.Encoding{Name: "uuid"}},
		{"{" + refTo("S") + ", contentEncoding: base64}", text, ir.Encoding{Name: "base64"}},
		{"{allOf: [{" + refTo("S") + "}], contentMediaType: text/plain}", text, ir.Encoding{MediaType: "text/plain"}},
	} {
		for _, site := range conjSites {
			doc, diags := compileUnrefused(t, site.write("3.1.0", tc.use, tc.target))
			var restriction *ir.Scalar
			for _, td := range doc.Types {
				if scalar, ok := td.(*ir.Scalar); ok && string(scalar.Provenance.Pointer) == site.pointer {
					restriction = scalar
				}
			}
			require.NotNil(t, restriction, "%s at %s: a node of the position's own", tc.use, site.name)
			require.NotNil(t, restriction.Base, "%s at %s", tc.use, site.name)
			assert.Equal(t, componentID(strings.SplitN(tc.target, ":", 2)[0]), restriction.Base.Target, "%s at %s", tc.use, site.name)
			assert.Equal(t, &tc.want, restriction.Encoding, "%s at %s", tc.use, site.name)
			assert.Empty(t, restriction.Unmodeled, "%s at %s", tc.use, site.name)
			assert.Empty(t, degradedInfoPointers(diags), "%s at %s: nothing is kept", tc.use, site.name)
		}
	}
}

// enumTargets are the enums a format is written beside a $ref to: a string's
// and an integer's, one writing a format of its own, and a link restricting
// the string's.
var enumTargets = []string{
	"E: {type: string, enum: [a, b]}",
	"IE: {type: integer, enum: [1, 2]}",
	"EF: {type: string, enum: [a, b], format: date}",
	"L: {allOf: [{$ref: '#/components/schemas/E'}, {format: email}]}",
}

// TestKeywordScope_AFormatBesideARefToAnEnumRestrictsIt holds a format
// selecting no primitive, on a conjunct beside a $ref to an enum, to a
// restriction of the reference carrying an Encoding naming the format, with
// nothing kept: the members stay the enum's, and the document holds no Enum the
// targets do not write. One selecting a primitive is kept, and so, through a
// link restricting the enum, is one of another name, while one of the link's
// name says nothing; beside an enum writing a format of its own one is kept, as
// at any use (docs/compilers/openapi.md#allof-refinement).
func TestKeywordScope_AFormatBesideARefToAnEnumRestrictsIt(t *testing.T) {
	t.Parallel()
	entry := func(target, beside string) string {
		return "{allOf: [{$ref: '#/components/schemas/" + target + "'}, " + beside + "]}"
	}
	cases := []struct {
		name, use, target string
		encoding          *ir.Encoding
		kept              bool
	}{
		{"email on an entry", entry("E", "{format: email}"), "E", &ir.Encoding{Name: "email"}, false},
		{"email, the $ref last", "{allOf: [{format: email}, {$ref: '#/components/schemas/E'}]}", "E", &ir.Encoding{Name: "email"}, false},
		{"beside a type naming the enum's", entry("E", "{type: string, format: email}"), "E", &ir.Encoding{Name: "email"}, false},
		{"an unknown format", entry("E", "{format: x-fmt}"), "E", &ir.Encoding{Name: "x-fmt"}, false},
		{"an unknown format over an integer enum", entry("IE", "{format: x-int}"), "IE", &ir.Encoding{Name: "x-int"}, false},
		{"uuid on an entry", entry("E", "{format: uuid}"), "E", nil, true},
		{"int64 over an integer enum", entry("IE", "{format: int64}"), "IE", nil, true},
		{"the name a link carries", entry("L", "{format: email}"), "L", nil, false},
		{"another name than a link carries", entry("L", "{format: hostname}"), "L", nil, true},
		{"beside an enum writing a format", entry("EF", "{format: uuid}"), "EF", nil, true},
	}
	for _, version := range bothVersions {
		for _, tc := range cases {
			t.Run(version+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				inBothOrders(t, append(slices.Clone(enumTargets), "Use: "+tc.use), func(t *testing.T, schemas []string) {
					doc, diags := parseVerified(t, admissionSpec(version, "", schemas...))
					openapitest.RequireNoErrorDiags(t, diags)
					link := requireComponentScalar(t, doc, "L", componentID("E"))
					assert.Equal(t, &ir.Encoding{Name: "email"}, link.Encoding, "the link restricts the enum")
					use := requireComponentScalar(t, doc, "Use", componentID(tc.target))
					assert.Equal(t, tc.encoding, use.Encoding)
					if tc.kept {
						assert.Equal(t, degradedKept("openapi:format"), keptOn(use), "the format kept, as at any use")
					} else {
						assert.Empty(t, keptOn(use))
					}
					assertEnumsAre(t, doc, "E", "IE", "EF")
				})
			})
		}
	}
}

// TestKeywordScope_AFormatBesideARefToAnEnumRestrictsItAtACarrier holds the
// restriction where the $ref is written beside the format, and at a property,
// whose carrier holds what else it declares: the node of the position's own,
// a Scalar over the enum carrying the Encoding, as at a component.
func TestKeywordScope_AFormatBesideARefToAnEnumRestrictsItAtACarrier(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, admissionSpec("3.1.0", "", append(slices.Clone(enumTargets),
		"Beside: {$ref: '#/components/schemas/E', format: email}",
		"Holder: {type: object, properties: {p: {allOf: [{$ref: '#/components/schemas/E'}, {format: email}]}}}")...))
	openapitest.RequireNoErrorDiags(t, diags)
	beside := requireComponentScalar(t, doc, "Beside", componentID("E"))
	assert.Equal(t, &ir.Encoding{Name: "email"}, beside.Encoding)
	assert.Empty(t, keptOn(beside))
	holder, ok := kindNode(t, doc, componentID("Holder")).(*ir.Model)
	require.True(t, ok)
	require.Len(t, holder.Properties, 1)
	property, ok := kindNode(t, doc, holder.Properties[0].Type.Target).(*ir.Scalar)
	require.True(t, ok, "the property names a node of its own")
	require.NotNil(t, property.Base)
	assert.Equal(t, componentID("E"), property.Base.Target)
	assert.Equal(t, &ir.Encoding{Name: "email"}, property.Encoding)
	assertEnumsAre(t, doc, "E", "IE", "EF")
}

// TestKeywordScope_AFormatSelectingAPrimitiveBesideARefToAnEnumIsKept holds a
// format the compiler gives a primitive of its own, one of each kind, beside a
// $ref to an enum of its type, flat, on an entry or beside the allOf: no
// Encoding is named after it, and the enum's members are not rooted at it, so
// the position is the use of the enum keeping the format, degraded_lowering,
// with one info worded as a kept format's is
// (docs/compilers/openapi.md#allof-refinement).
func TestKeywordScope_AFormatSelectingAPrimitiveBesideARefToAnEnumIsKept(t *testing.T) {
	t.Parallel()
	targets := []string{"E: {type: string, enum: [a, b]}", "IE: {type: integer, enum: [1, 2]}", "NE: {type: number, enum: [1.5, 2]}"}
	formats := map[string][]string{
		"E":  {"uuid", "uri", "date-time", "date", "time-local", "duration", "binary", "byte", "http-date", "int64"},
		"IE": {"int32", "int64", "uint8", "unixtime"},
		"NE": {"float", "double", "decimal", "int32"},
	}
	spellings := map[string]func(target, format string) (use, writer string){
		"flat": func(target, format string) (string, string) {
			return "{$ref: '#/components/schemas/" + target + "', format: " + format + "}", "/components/schemas/Use"
		},
		"entry": func(target, format string) (string, string) {
			return "{allOf: [{$ref: '#/components/schemas/" + target + "'}, {format: " + format + "}]}", "/components/schemas/Use/allOf/1"
		},
		"beside": func(target, format string) (string, string) {
			return "{allOf: [{$ref: '#/components/schemas/" + target + "'}], format: " + format + "}", "/components/schemas/Use"
		},
	}
	for _, version := range bothVersions {
		for spellingName, spell := range spellings {
			for target, written := range formats {
				for _, format := range written {
					t.Run(version+"/"+spellingName+"/"+target+"/"+format, func(t *testing.T) {
						t.Parallel()
						use, writer := spell(target, format)
						doc, diags := parseVerified(t, admissionSpec(version, "", append(slices.Clone(targets), "Use: "+use)...))
						openapitest.RequireNoErrorDiags(t, diags)
						scalar := requireComponentScalar(t, doc, "Use", componentID(target))
						assert.Nil(t, scalar.Encoding, "no Encoding is named after a recognized format")
						assert.Equal(t, degradedKept("openapi:format"), keptOn(scalar))
						assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, writer),
							"has no home for format")
						assertEnumsAre(t, doc, "E", "IE", "NE")
					})
				}
			}
		}
	}
}

// TestKeywordScope_AFormatBesideARefReadsKindsWithNullAside holds a format
// beside a $ref whose target, conjunct or position writes a type list naming
// null to the reading its 3.0 twin, `nullable: true`, gets, and one whose
// target is spelt through an allOf holding no $ref to its flat twin's: a format
// selecting no primitive restricts the reference, and uuid chooses its
// conjunct, keeping the $ref, flat, on an entry or beside the allOf
// (docs/compilers/openapi.md#allof-refinement).
func TestKeywordScope_AFormatBesideARefReadsKindsWithNullAside(t *testing.T) {
	t.Parallel()
	nullable := map[string]string{"3.0.3": "type: string, nullable: true", "3.1.0": "type: [string, 'null']"}
	ref := func(target string) string { return "$ref: '#/components/schemas/" + target + "'" }
	for _, version := range bothVersions {
		targets := []string{"S: {type: string}", "SN: {" + nullable[version] + "}", "TA: {allOf: [{type: string}, {maxLength: 3}]}"}
		for _, tc := range []struct {
			name, use, target string
			chosen            bool
		}{
			{"a nullable target, flat", "{" + ref("SN") + ", format: email}", "SN", false},
			{"a nullable target, on an entry", "{allOf: [{" + ref("SN") + "}, {format: email}]}", "SN", false},
			{"a nullable target, beside", "{allOf: [{" + ref("SN") + "}], format: email}", "SN", false},
			{"a nullable target choosing uuid", "{allOf: [{" + ref("SN") + "}, {format: uuid}]}", "SN", true},
			{"a nullable conjunct", "{allOf: [{" + ref("S") + "}, {" + nullable[version] + ", format: email}]}", "S", false},
			{"a nullable conjunct choosing uuid", "{allOf: [{" + ref("S") + "}, {" + nullable[version] + ", format: uuid}]}", "S", true},
			{"a nullable position", "{allOf: [{" + ref("S") + "}, {format: email}], " + nullable[version] + "}", "S", false},
			{"a target spelt through allOf, flat", "{" + ref("TA") + ", format: email}", "TA", false},
			{"a target spelt through allOf, on an entry", "{allOf: [{" + ref("TA") + "}, {format: email}]}", "TA", false},
			{"a target spelt through allOf, beside", "{allOf: [{" + ref("TA") + "}], format: email}", "TA", false},
			{"a target spelt through allOf choosing uuid", "{allOf: [{" + ref("TA") + "}, {format: uuid}]}", "TA", true},
		} {
			t.Run(version+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				doc, diags := parseVerified(t, admissionSpec(version, "", append(slices.Clone(targets), "Use: "+tc.use)...))
				openapitest.RequireNoErrorDiags(t, diags)
				if tc.chosen {
					scalar := requireComponentScalar(t, doc, "Use", ir.PrimitiveTypeID(ir.PrimitiveUUID))
					assert.Equal(t, degradedKept("openapi:$ref"), keptOn(scalar), "the $ref is kept")
					return
				}
				scalar := requireComponentScalar(t, doc, "Use", componentID(tc.target))
				assert.Equal(t, &ir.Encoding{Name: "email"}, scalar.Encoding, "the format restricts the reference")
				assert.Empty(t, keptOn(scalar))
			})
		}
	}
}

// assertEnumsAre holds the Enums doc holds to the components named.
func assertEnumsAre(t *testing.T, doc *ir.Document, names ...string) {
	t.Helper()
	var got []ir.TypeID
	for id, td := range doc.Types {
		if _, ok := td.(*ir.Enum); ok {
			got = append(got, id)
		}
	}
	want := make([]ir.TypeID, 0, len(names))
	for _, name := range names {
		want = append(want, componentID(name))
	}
	slices.Sort(got)
	slices.Sort(want)
	assert.Equal(t, want, got, "no member is copied")
}

// TestKeywordScope_TheContentVocabularyBesideARefToAnEnumLowersAsItsTwin
// holds contentEncoding and contentMediaType beside a $ref to an enum, on an
// entry or beside the $ref, to their flat twin, the keyword on the enum: an
// Enum has no Encoding field, so the twin keeps it verbatim, and the use keeps
// it under the same key and reason, carrying no Encoding
// (docs/compilers/openapi.md#allof-refinement).
func TestKeywordScope_TheContentVocabularyBesideARefToAnEnumLowersAsItsTwin(t *testing.T) {
	t.Parallel()
	for name, written := range map[string]string{"contentEncoding": "contentEncoding: base64", "contentMediaType": "contentMediaType: text/plain"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseVerified(t, admissionSpec("3.1.0", "", "E: {type: string, enum: [a, b]}",
				"Twin: {type: string, enum: [a, b], "+written+"}",
				"Entry: {allOf: [{$ref: '#/components/schemas/E'}, {"+written+"}]}",
				"Beside: {$ref: '#/components/schemas/E', "+written+"}"))
			openapitest.RequireNoErrorDiags(t, diags)
			twin, ok := kindNode(t, doc, componentID("Twin")).(*ir.Enum)
			require.True(t, ok, "the twin is an Enum")
			want := keptOn(twin)
			require.Equal(t, map[string]ir.UnmodeledReason{"openapi:" + name: ir.ReasonUnimplemented}, want, "the twin keeps the keyword")
			for _, use := range []string{"Entry", "Beside"} {
				scalar := requireComponentScalar(t, doc, use, componentID("E"))
				assert.Nil(t, scalar.Encoding, "%s carries no Encoding", use)
				assert.Equal(t, want, keptOn(scalar), "%s keeps what its twin keeps", use)
			}
			assertEnumsAre(t, doc, "E", "Twin")
		})
	}
}

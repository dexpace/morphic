// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// unhomedConstruct is the code of an info reporting a keyword kept verbatim
// because its position has no field for it.
const unhomedConstruct = "openapi/unhomed-construct"

// formatsBesideAnEncoding are the string formats a contentEncoding of another
// name passes over: those read from the text, each selecting a primitive of
// its own on a bare string, which beside the encoding names the text inside it
// rather than the decoded bytes, and iban, which names an encoding alone.
var formatsBesideAnEncoding = []string{
	"date-time", "date-time-local", "date", "time-local", "duration", "uuid", "uri",
	"http-date", "unixtime", "int64", "decimal", "iban",
}

// TestContentEncoding_AFormatReadFromTheTextIsKeptAndTheBaseStaysString holds
// GitHub #1908's reproduction to one reading for every format read from the
// text: beside a contentEncoding the base is string with no WireType, as
// contentEncoding alone lowers, the format kept verbatim under no_ir_home with
// one openapi/unhomed-construct info at it, at a component and at a property
// alike, a format naming an encoding alone as one read from the text.
func TestContentEncoding_AFormatReadFromTheTextIsKeptAndTheBaseStaysString(t *testing.T) {
	t.Parallel()
	for _, format := range formatsBesideAnEncoding {
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			schema := "{type: string, format: " + format + ", contentEncoding: base64}"
			doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "",
				"C: "+schema, "H: {type: object, properties: {p: "+schema+"}}"))
			for _, at := range []struct{ id, pointer string }{
				{string(componentID("C")), "/components/schemas/C"},
				{"type/anonymous/components/schemas/H/properties/p", "/components/schemas/H/properties/p"},
			} {
				scalar, ok := kindNode(t, doc, ir.TypeID(at.id)).(*ir.Scalar)
				require.True(t, ok, "%s is a scalar", at.id)
				require.NotNil(t, scalar.Base, at.id)
				assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), scalar.Base.Target, "%s: the base is the text", at.id)
				assert.Equal(t, &ir.Encoding{Name: "base64"}, scalar.Encoding, "%s: contentEncoding names the encoding, with no WireType", at.id)
				entry, kept := scalar.Unmodeled["openapi:format"]
				require.True(t, kept, "%s keeps the format", at.id)
				assert.Equal(t, ir.ReasonNoIRHome, entry.Reason, at.id)
				assert.JSONEq(t, `"`+format+`"`, string(entry.Value), at.id)
				assert.Equal(t, []string{unhomedConstruct}, infoCodesAt(diags, at.pointer+"/format"), "%s: one info for the kept format", at.id)
			}
			requireErrorsAndWarnings(t, diags, nil)
		})
	}
}

// TestContentEncoding_ABytesFormatKeepsBytes holds the other half of the
// reading: a format whose base is bytes keeps it beside a contentEncoding, and
// so does an integer, which takes no content vocabulary, keep its format's
// primitive. A bytes format beside an encoding of another name is kept as
// every passed-over format is.
func TestContentEncoding_ABytesFormatKeepsBytes(t *testing.T) {
	t.Parallel()
	doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "",
		"Byte: {type: string, format: byte, contentEncoding: base64}",
		"Bin: {type: string, format: binary, contentEncoding: base64}",
		"Url: {type: string, format: base64url, contentEncoding: base64url}",
		"Stamp: {type: integer, format: unixtime, contentEncoding: base64}",
		"Other: {type: string, format: byte, contentEncoding: base64url}",
	))
	requireErrorsAndWarnings(t, diags, nil)
	for name, base := range map[string]ir.PrimitiveKind{
		"Byte": ir.PrimitiveBytes, "Bin": ir.PrimitiveBytes, "Url": ir.PrimitiveBytes, "Stamp": ir.PrimitiveDatetimeOffset,
	} {
		scalar := requireComponentScalar(t, doc, name, ir.PrimitiveTypeID(base))
		assert.NotContains(t, scalar.Unmodeled, "openapi:format", name)
	}
	other := requireComponentScalar(t, doc, "Other", ir.PrimitiveTypeID(ir.PrimitiveBytes))
	assert.Equal(t, ir.ReasonNoIRHome, other.Unmodeled["openapi:format"].Reason)
	assert.Equal(t, []string{unhomedConstruct}, infoCodesAt(diags, "/components/schemas/Other/format"))
}

// TestContentEncoding_BesideAReferenceToATextReadScalarLowersAsItsFlatTwin
// holds the content vocabulary written beside a $ref to a scalar rooted at a
// primitive read from the text: the position lowers as its flat twin does,
// string under the encoding, and the reference is kept as a beaten $ref with
// one info, at the position where it is written beside the keyword or at the
// entry writing it, in either order of the components.
//
// It turns on the reading of the content vocabulary beside a $ref (over a
// string referent, a Scalar over the reference carrying the Encoding), which
// lands with the keyword-scope decisions.
func TestContentEncoding_BesideAReferenceToATextReadScalarLowersAsItsFlatTwin(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"T: {type: string, format: date-time}",
		"Beside: {$ref: '#/components/schemas/T', contentEncoding: base64}",
		"Entry: {allOf: [{$ref: '#/components/schemas/T'}], contentEncoding: base64}",
	}
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		requireErrorsAndWarnings(t, diags, nil)
		for name, refAt := range map[string]string{
			"Beside": "/components/schemas/Beside", "Entry": "/components/schemas/Entry/allOf/0",
		} {
			scalar := requireComponentScalar(t, doc, name, ir.PrimitiveTypeID(ir.PrimitiveString))
			assert.Equal(t, &ir.Encoding{Name: "base64"}, scalar.Encoding, name)
			assert.Equal(t, degradedKept("openapi:$ref"), keptOn(scalar), "%s keeps the beaten $ref alone", name)
			assert.Equal(t, []string{diag.DegradedConstruct}, infoCodesAt(diags, refAt), "%s: one info for the kept $ref", name)
		}
	})
}

// infoCodesAt returns the code of every info at the pointer, sorted.
func infoCodesAt(diags []ir.Diagnostic, pointer string) []string {
	var out []string
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityInfo && string(diagnostic.Provenance.Pointer) == pointer {
			out = append(out, diagnostic.Code)
		}
	}
	return out
}

// TestContentEncoding_OnAnotherConjunctReadsTheFormatAsFlat holds a format and
// a contentEncoding written on different conjuncts of an allOf to the schema
// writing both flat, in every order and at every site: the string is the
// encoding's text, the format kept verbatim where it is written with its
// info, the bounds those of the text, and nothing else kept or reported.
func TestContentEncoding_OnAnotherConjunctReadsTheFormatAsFlat(t *testing.T) {
	t.Parallel()
	assertLowersAsFlat(t, []flatTwin{
		{"a format read from the text", "{type: string, format: date-time, contentEncoding: base64}", onlyDialect, []string{
			"{allOf: [{type: string, format: date-time}, {contentEncoding: base64}]}",
			"{allOf: [{contentEncoding: base64}, {type: string, format: date-time}]}",
			"{allOf: [{type: string, format: date-time}], contentEncoding: base64}",
			"{allOf: [{type: string, contentEncoding: base64}, {format: date-time}]}",
		}},
		{"a format naming an encoding", "{type: string, format: x-fmt, contentEncoding: base64}", onlyDialect, []string{
			"{allOf: [{type: string, format: x-fmt}, {contentEncoding: base64}]}",
			"{allOf: [{type: string, contentEncoding: base64}, {format: x-fmt}]}",
		}},
		{"a number as text and its bounds", "{type: string, format: int64, contentEncoding: base64, maxLength: 3}", onlyDialect, []string{
			"{allOf: [{type: string, format: int64, maxLength: 3}, {contentEncoding: base64}]}",
			"{allOf: [{type: string, format: int64, maxLength: 3}], contentEncoding: base64}",
		}},
		{"a type list's text variant", "{type: [string, boolean], format: int64, contentEncoding: base64, maxLength: 3}", onlyDialect, []string{
			"{allOf: [{type: [string, boolean], format: int64, maxLength: 3}, {contentEncoding: base64}]}",
		}},
	}, reachSites())
}

// TestContentEncoding_SplitAcrossConjunctsNamingOneTypeLowersAsFlat holds the
// content vocabulary split across conjuncts that each write the same type to
// the schema writing it flat, at every site and in either order: no conjunct
// is the one the position lowers from, the vocabulary reaches any conjunct,
// and the type each writes the string node restates, so it is neither kept
// nor reported.
func TestContentEncoding_SplitAcrossConjunctsNamingOneTypeLowersAsFlat(t *testing.T) {
	t.Parallel()
	assertLowersAsFlat(t, []flatTwin{
		{"the vocabulary split", "{type: string, contentEncoding: base64, contentMediaType: text/plain}", onlyDialect, []string{
			"{allOf: [{type: string, contentEncoding: base64}, {type: string, contentMediaType: text/plain}]}",
			"{allOf: [{type: string, contentMediaType: text/plain}, {type: string, contentEncoding: base64}]}",
		}},
	}, reachSites())
}

// TestContentEncoding_BesideARefReadsTheContentOfEveryConjunctAndTheTarget
// holds the content vocabulary beside a $ref to its flat twin wherever it is
// written: split across conjuncts, or partly on the target or an alias on its
// chain, or on the conjuncts of a target written as an allOf holding no $ref,
// the Encoding names the contentEncoding with the media type and the content
// schema written anywhere, over string where the target's value is read from
// its text, the $ref kept, and as a restriction of a string, nothing kept; no
// content keyword is reported as having no Encoding field.
func TestContentEncoding_BesideARefReadsTheContentOfEveryConjunctAndTheTarget(t *testing.T) {
	t.Parallel()
	const ref = "$ref: '#/components/schemas/"
	media := &ir.Encoding{Name: "base64", MediaType: "text/plain"}
	cases := []struct {
		name, use, refAt string
		base             ir.TypeID
		enc              *ir.Encoding
	}{
		{"the target's media type", "{" + ref + "DTM', contentEncoding: base64}", "/components/schemas/Use", primitive(ir.PrimitiveString), media},
		{"a chain alias's media type", "{" + ref + "X', contentEncoding: base64}", "/components/schemas/Use", primitive(ir.PrimitiveString), media},
		{"the target's content schema", "{" + ref + "DTS', contentEncoding: base64}", "/components/schemas/Use", primitive(ir.PrimitiveString),
			&ir.Encoding{Name: "base64", MediaType: "application/json", Schema: &ir.TypeRef{Target: "type/anonymous/components/schemas/DTS/contentSchema"}}},
		{"split across entries", "{allOf: [{" + ref + "DT'}, {contentMediaType: text/plain}, {contentEncoding: base64}]}",
			"/components/schemas/Use/allOf/0", primitive(ir.PrimitiveString), media},
		{"split beside the allOf", "{allOf: [{" + ref + "DT'}, {contentMediaType: text/plain}], contentEncoding: base64}",
			"/components/schemas/Use/allOf/0", primitive(ir.PrimitiveString), media},
		{"split over a string", "{allOf: [{" + ref + "S'}, {contentMediaType: text/plain}, {contentEncoding: base64}]}", "",
			componentID("S"), media},
		{"a string's media type", "{" + ref + "SM', contentEncoding: base64}", "", componentID("SM"), media},
		{"a conjoined target read from its text", "{" + ref + "CDT', contentEncoding: base64}", "/components/schemas/Use",
			primitive(ir.PrimitiveString), &ir.Encoding{Name: "base64"}},
		{"a conjoined target's media type", "{" + ref + "CSM', contentEncoding: base64}", "", componentID("CSM"), media},
		{"a conjoined target's split vocabulary", "{" + ref + "CSEM', contentEncoding: base64}", "", componentID("CSEM"), media},
		{"a conjoined target's format and media type", "{" + ref + "CDTM', contentEncoding: base64}", "/components/schemas/Use",
			primitive(ir.PrimitiveString), media},
		{"a conjoined target's media type and format", "{" + ref + "CMDT', contentEncoding: base64}", "/components/schemas/Use",
			primitive(ir.PrimitiveString), media},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inBothOrders(t, []string{
				"DT: {type: string, format: date-time}", "S: {type: string}", "SM: {type: string, contentMediaType: text/plain}",
				"DTM: {type: string, format: date-time, contentMediaType: text/plain}",
				"DTS: {type: string, format: date-time, contentMediaType: application/json, contentSchema: {type: object}}",
				"X: {" + ref + "DT', contentMediaType: text/plain}", "CDT: {allOf: [{type: string}, {format: date-time}]}",
				"CSM: {allOf: [{type: string}, {contentMediaType: text/plain}]}",
				"CSEM: {allOf: [{type: string}, {contentEncoding: base64}, {contentMediaType: text/plain}]}",
				"CDTM: {allOf: [{type: string}, {format: date-time}, {contentMediaType: text/plain}]}",
				"CMDT: {allOf: [{contentMediaType: text/plain}, {format: date-time}, {type: string}]}", "Use: " + tc.use,
			}, func(t *testing.T, schemas []string) {
				doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
				requireErrorsAndWarnings(t, diags, nil)
				use, ok := kindNode(t, doc, componentID("Use")).(*ir.Scalar)
				require.True(t, ok)
				require.NotNil(t, use.Base)
				assert.Equal(t, tc.base, use.Base.Target)
				assert.Equal(t, tc.enc, use.Encoding)
				for _, diagnostic := range diags {
					assert.NotContains(t, diagnostic.Message, "no Encoding field", "%s", diagnostic.Provenance.Pointer)
				}
				if tc.refAt == "" {
					assert.Empty(t, keptOn(use), "a restriction keeps nothing")
					return
				}
				assert.Equal(t, degradedKept("openapi:$ref"), keptOn(use), "the beaten $ref alone is kept")
				assert.Equal(t, []string{diag.DegradedConstruct}, infoCodesAt(diags, tc.refAt))
			})
		})
	}
}

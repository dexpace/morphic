// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// unpreservableValue is a value that is legal YAML and that JSON cannot spell.
// It is the shortest reachable trigger for the conversion failure:
// annotation.RawFromNode refuses NaN, so any preserved payload containing one
// fails whole.
//
// The other reachable trigger, a mapping whose key is not a string, is covered
// directly in annotation.TestRawFromNode_RefusesWhatJSONCannotName. This one is
// used for the end-to-end fixtures because the loader accepts it in more
// positions.
const unpreservableValue = ".nan"

// unpreservableKey is a member no OpenAPI object or JSON Schema dialect
// defines, holding unpreservableValue. It is no vendor extension, since one of
// those whose value no JSON holds is left out wherever it is kept, and what
// held it kept without it (TestUnpreservable_AnExtensionIsLeftOutWhereverItIsKept).
const unpreservableKey = "foo: " + unpreservableValue

// TestUnpreservable_AnnouncementNeverOutrunsTheEntry is the regression test for
// GitHub #144: a diagnostic stating a construct was "kept verbatim under
// Unmodeled" must not be emitted when nothing was written.
//
// It asserts the pairing rather than one site's message, because the defect was
// a property of the idiom: every site that converts a node and then announces
// it shared the bug.
//
// Each case compiles a document whose preserved payload cannot convert, then
// requires that (a) no degradation diagnostic claims preservation, and (b) the
// unpreservable-construct error is reported in its place.
func TestUnpreservable_AnnouncementNeverOutrunsTheEntry(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		spec string
		// at is where the failing conversion happened. Requiring it pins that the
		// case reaches the site it is named for: without it a fixture that stopped
		// reaching its site would still satisfy the no-false-claim assertion, by
		// making no claim because it made no lowering.
		at string
	}{
		{
			// An entry with no cause to be kept whole keeps keyword by keyword,
			// so the value is refused at its keyword.
			name: "keyword of an allOf entry",
			spec: openapitest.ComponentSpec("    M:\n      allOf:\n" +
				"        - {" + unpreservableKey + "}\n"),
			at: "/components/schemas/M/allOf/0/foo",
		},
		{
			name: "response links",
			spec: openapitest.PathsSpec("  /x:\n    get:\n      responses:\n        \"200\":\n" +
				"          description: ok\n          links: {l: {operationId: g, parameters: {p: " + unpreservableValue + "}}}\n"),
			at: "/paths/~1x/get/responses/200/links/l",
		},
		{
			name: "use-bound keyword on a declaration",
			spec: openapitest.ComponentSpec("    R:\n      type: object\n" +
				"      default: " + unpreservableValue + "\n" +
				"      properties: {a: {type: string}}\n"),
			at: "/components/schemas/R/default",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseFull(t, tc.spec)

			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnpreservableConstruct, tc.at),
				"the case must reach the site it is named for: %+v", diags)
			assert.Empty(t, openapitest.MessagesSayingKept(diags),
				"nothing was written under Unmodeled, so nothing may announce that it was")
		})
	}
}

// TestUnpreservable_SchemaKeywordSites covers the preservation sites reached
// through a schema body rather than through an operation: the validation-only
// combination keywords, a union kept beside its structural siblings, and the
// applicators a contradictory schema declares that its node has no home for.
//
// They are separated from the table above because they share its property but
// not its shape — several write no diagnostic of their own when they succeed, so
// "no claim was made" is not the assertion that distinguishes them.
func TestUnpreservable_SchemaKeywordSites(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		at   string
	}{
		{
			name: "contains combination",
			body: "      type: array\n      contains: {" + unpreservableKey + "}\n",
			at:   "/components/schemas/S",
		},
		{
			name: "unevaluated combination",
			body: "      type: object\n      unevaluatedProperties: {" + unpreservableKey + "}\n",
			at:   "/components/schemas/S",
		},
		{
			// The structural sibling is unconvertible too, so this case has no
			// legitimately preserved construct to account for — the sibling is kept
			// verbatim when it converts, and a claim about it would be sound.
			name: "union beside a structural sibling",
			body: "      items: {type: string, " + unpreservableKey + "}\n" +
				"      oneOf: [{type: string, " + unpreservableKey + "}, {type: integer}]\n",
			at: "/components/schemas/S/oneOf",
		},
		{
			name: "applicator with no home on its node",
			body: "      enum: [a]\n      properties: {p: {type: integer, " + unpreservableKey + "}}\n",
			at:   "/components/schemas/S/properties",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseFull(t, openapitest.ComponentSpec("    S:\n"+tc.body))
			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnpreservableConstruct, tc.at),
				"the case must reach the site it is named for: %+v", diags)
			assert.Empty(t, openapitest.MessagesSayingKept(diags),
				"nothing was written under Unmodeled, so nothing may announce that it was")
		})
	}
}

// TestUnpreservable_ReportsTheFailureItself pins the other half: the construct
// that could not be carried is reported, at error severity, rather than lost in
// silence. Kept separate from the pairing test above because a fix that stopped
// announcing and also stopped reporting would satisfy that one.
func TestUnpreservable_ReportsTheFailureItself(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec("    M:\n      allOf:\n" +
		"        - {additionalProperties: false, " + unpreservableKey + "}\n")
	_, diags := parseFull(t, spec)

	diagnostic, ok := openapitest.FirstDiag(diags, diag.UnpreservableConstruct)
	require.True(t, ok, "the unconvertible construct is reported: %+v", diags)
	assert.Equal(t, ir.SeverityError, diagnostic.Severity,
		"a construct that reached the IR in no form at all is a losslessness failure, not a degradation")
	assert.Equal(t, jsontext.Pointer("/components/schemas/M/allOf/0/foo"), diagnostic.Provenance.Pointer,
		"the diagnostic locates the construct that was lost, not its owner")
	assert.Contains(t, diagnostic.Message, "no form at all")
}

// TestUnpreservable_AnExtensionIsLeftOutWhereverItIsKept holds each site above
// writing a vendor extension whose value no JSON holds, which the extension
// reader leaves out where it is written: wherever an entry or a keyword is
// kept, the extension alone is left out with its own warning, and what held it
// is kept and reported as its twin without the extension is, with no error.
func TestUnpreservable_AnExtensionIsLeftOutWhereverItIsKept(t *testing.T) {
	t.Parallel()
	const extension = ", x-t: " + unpreservableValue
	const schemas = "/components/schemas/S"
	for name, tc := range map[string]struct {
		spec string
		at   []string
	}{
		"allOf entry": {openapitest.ComponentSpec("    S:\n      allOf:\n        - {additionalProperties: false" + extension + "}\n"),
			[]string{schemas + "/allOf/0"}},
		"response links": {openapitest.PathsSpec("  /x:\n    get:\n      responses:\n        \"200\":\n" +
			"          description: ok\n          links: {l: {operationId: g" + extension + "}}\n"),
			[]string{"/paths/~1x/get/responses/200/links/l"}},
		"contains combination": {openapitest.ComponentSpec("    S:\n      type: array\n      contains: {type: string" + extension + "}\n"),
			[]string{schemas + "/contains"}},
		"unevaluated combination": {openapitest.ComponentSpec("    S:\n      type: object\n" +
			"      unevaluatedProperties: {type: string" + extension + "}\n"), []string{schemas + "/unevaluatedProperties"}},
		"if/then/else combination": {openapitest.ComponentSpec("    S:\n      type: object\n      if: {required: [a]}\n" +
			"      then: {required: [c]" + extension + "}\n      else: {required: [b]}\n"), []string{schemas + "/then"}},
		"union beside a structural sibling": {openapitest.ComponentSpec("    S:\n      items: {type: string" + extension + "}\n" +
			"      oneOf: [{type: string" + extension + "}, {type: integer}]\n"), []string{schemas + "/items", schemas + "/oneOf/0"}},
		"applicator with no home on its node": {openapitest.ComponentSpec("    S:\n      enum: [a]\n" +
			"      properties: {p: {type: integer" + extension + "}}\n"), []string{schemas + "/properties/p"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, len(tc.at), strings.Count(tc.spec, extension), "the spec writes the extension once at each site")
			doc, diags := parseFull(t, tc.spec)
			twin, twinDiags := parseFull(t, strings.ReplaceAll(tc.spec, extension, ""))

			_, refused := openapitest.FirstDiag(diags, diag.UnpreservableConstruct)
			assert.False(t, refused, "nothing is refused: %+v", diags)
			for _, at := range tc.at {
				assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, at),
					`extension "x-t" could not be serialized`, "the extension reports itself at %s", at)
			}
			others := slices.DeleteFunc(slices.Clone(diags), func(d ir.Diagnostic) bool {
				return d.Severity == ir.SeverityWarning && strings.Contains(d.Message, "could not be serialized")
			})
			assert.Empty(t, cmp.Diff(twinDiags, others, cmpopts.EquateEmpty()), "what holds it is reported as without the extension (-twin +got)")
			assert.Empty(t, cmp.Diff(twin.Types, doc.Types, cmpopts.EquateEmpty()), "what holds it is kept as without the extension (-twin +got)")
			assert.Empty(t, cmp.Diff(twin.Services, doc.Services, cmpopts.EquateEmpty()), "an operation's keeps too (-twin +got)")
		})
	}
}

// TestUnpreservable_AbsentConstructReportsNothing is the control for the two
// tests above: the same code path must report nothing when there is simply
// nothing to preserve, or the new error would fire on every well-formed
// document.
func TestUnpreservable_AbsentConstructReportsNothing(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpec("    T:\n      type: array\n      items: {type: string}\n"))
	_, ok := openapitest.FirstDiag(diags, diag.UnpreservableConstruct)
	assert.False(t, ok, "an absent construct is not an unpreservable one: %+v", diags)
}

// TestUnpreservable_CompositeFailsWhole pins the validation-only combination
// entries: a validation-only object that combines several keywords is presented
// as the verbatim source, so one unconvertible member fails the entry rather
// than silently omitting itself from an object still labelled verbatim.
func TestUnpreservable_CompositeFailsWhole(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec("    C:\n      type: object\n" +
		"      if: {required: [a]}\n" +
		"      then: {" + unpreservableKey + "}\n" +
		"      else: {required: [b]}\n")
	doc, diags := parseFull(t, spec)

	_, ok := openapitest.FirstDiag(diags, diag.UnpreservableConstruct)
	require.True(t, ok, "the unconvertible arm is reported: %+v", diags)
	for key, entry := range typeUnmodeled(t, doc, ids.DocumentIDNamespace{}.NamedType(jsonpointer.Append("", "components", "schemas", "C"))) {
		assert.NotContains(t, key, "if-then-else",
			"a combination missing an arm is not the verbatim source: %s", entry.Value)
	}
}

// typeUnmodeled returns the Unmodeled map of one interned type.
func typeUnmodeled(t *testing.T, doc *ir.Document, id ir.TypeID) ir.Unmodeled {
	t.Helper()
	td, ok := doc.Types[id]
	require.True(t, ok, "type %s is interned", id)
	return td.Common().Unmodeled
}

// TestKeep_AllReasonsReachable pins that every UnmodeledReason an OpenAPI
// document can provoke is produced by some lowering here, so a consumer
// switching on the enum meets no value this compiler can never emit. There is no
// longer an exception: ReasonOutOfScope was once only the Smithy and TypeSpec
// exclusions of docs/ir/boundaries.md#deliberate-exclusions, but the JSON
// Schema resource and dialect keywords land under it too
// (dialectAt, TestDialectKeywords_KeptOutOfScope), so S declares one.
//
// The reach is per reason, not per entry: an entry left at the zero reason is
// invisible here, and is irverify's "ir/empty-unmodeled-reason" to catch across
// the whole corpus rather than this one document's.
func TestKeep_AllReasonsReachable(t *testing.T) {
	t.Parallel()
	spec := `openapi: 3.1.0
info: {title: T, version: "1"}
components:
  schemas:
    S:
      type: object
      x-vendor: v
      $schema: 'https://json-schema.org/draft/2020-12/schema'
      not: {required: [b]}
      properties: {a: {type: string}}
      oneOf:
        - {required: [a]}
        - {required: [b]}
    T:
      type: object
      properties: {h: {type: string}}
      items: {type: integer}
paths:
  /p:
    post:
      operationId: p
      requestBody:
        content: {application/json: {schema: {type: string}}}
      responses:
        "204":
          description: ok
          links: {self: {operationId: p, requestBody: '$response.body#/id'}}
`
	doc, diags := parseFull(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	require.Len(t, doc.Services, 1, "the document declares one service")
	svc := doc.Services[0]

	// S witnesses vendor_extension, validation_only (its constraint-only union
	// combines `not` there) and out_of_scope (its $schema); T's items, which
	// its Model has no home for, is the only degraded_lowering witness here, so
	// it must not be folded into another case.
	seen := map[ir.UnmodeledReason]bool{}
	for _, name := range []string{"S", "T"} {
		for _, entry := range doc.Types[componentID(name)].Common().Unmodeled {
			seen[entry.Reason] = true
		}
	}
	// The unimplemented witness is a link reading a member of a body the 204 does
	// not describe, which no ir.LinkValue spells (docs/compilers/openapi.md#links).
	// It replaced the response's links map when ir.Response gained a field for
	// links, as that replaced a parameter's allowEmptyValue when the HTTP binding
	// gained its field, so this reason rides on what still has no typed home.
	responses := openapitest.FirstOperation(t, svc).Responses
	require.Len(t, responses, 1, "the operation must own the response writing links")
	for _, entry := range responses[0].Unmodeled {
		seen[entry.Reason] = true
	}

	for _, want := range []ir.UnmodeledReason{
		ir.ReasonVendorExtension, ir.ReasonValidationOnly,
		ir.ReasonDegradedLowering, ir.ReasonUnimplemented, ir.ReasonOutOfScope,
	} {
		assert.True(t, seen[want], "no entry carries reason %q", want)
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package unmodeled

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/ir"
)

// TestCombinedRaw_CombinesOnlyWhatIsWritten pins the three combining readers.
// Each keyword present goes into one object in the requested order, and a
// combination with nothing written yields nothing rather than an empty object.
// The keywords returned beside it are exactly the ones it holds, since those
// are what the entry's provenance is asked about (GitHub #534).
func TestCombinedRaw_CombinesOnlyWhatIsWritten(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		read func(*schemaast.Schema) (ir.RawValue, []string, error)
		want string
		keys []string
	}{
		{
			name: "every if/then/else arm", read: IfThenElseRaw,
			body: "if: {type: string}\nthen: {maxLength: 2}\nelse: {type: integer}\n",
			want: `{"if":{"type":"string"},"then":{"maxLength":2},"else":{"type":"integer"}}`,
			keys: []string{"if", "then", "else"},
		},
		{
			name: "only the arms written", read: IfThenElseRaw,
			body: "if: {type: string}\nelse: {type: integer}\n",
			want: `{"if":{"type":"string"},"else":{"type":"integer"}}`,
			keys: []string{"if", "else"},
		},
		{name: "no arms at all", read: IfThenElseRaw, body: "type: string\n"},
		{
			name: "contains with both bounds", read: ContainsRaw,
			body: "contains: {type: string}\nminContains: 1\nmaxContains: 3\n",
			want: `{"contains":{"type":"string"},"minContains":1,"maxContains":3}`,
			keys: []string{"contains", "minContains", "maxContains"},
		},
		{name: "no contains family", read: ContainsRaw, body: "type: array\n"},
		{
			name: "both unevaluated keywords", read: unevaluatedClosed,
			body: "unevaluatedProperties: {type: string}\nunevaluatedItems: {type: integer}\n",
			want: `{"unevaluatedProperties":{"type":"string"},"unevaluatedItems":{"type":"integer"}}`,
			keys: []string{"unevaluatedProperties", "unevaluatedItems"},
		},
		{
			name: "a false unevaluatedProperties the node holds as its closure is not kept",
			read: unevaluatedClosed, body: "unevaluatedProperties: false\n",
		},
		{name: "no unevaluated keywords", read: unevaluatedClosed, body: "type: object\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, keys, err := tc.read(standaloneSchema(schemaFromYAML(t, tc.body)))
			require.NoError(t, err)
			assert.Equal(t, tc.keys, keys, "the keywords combined, in the requested order")
			if tc.want == "" {
				assert.Nil(t, got, "nothing written yields no object")
				return
			}
			assert.Equal(t, tc.want, string(got), "members keep the requested order")
		})
	}
}

// TestCombinedRaw_AnUnconvertibleMemberFailsTheWhole pins the rule
// presentMembers exists for: an object labelled verbatim that omits without a report
// one of its keywords would restate GitHub #144 in miniature, so the
// combination errors instead. The error names the first member that failed, and
// every keyword written is still returned beside it, since the report that
// takes the place of the entry is attributed by them (GitHub #534).
func TestCombinedRaw_AnUnconvertibleMemberFailsTheWhole(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		body   string
		read   func(*schemaast.Schema) (ir.RawValue, []string, error)
		failed string
		keys   []string
	}{
		{
			name: "if/then/else", read: IfThenElseRaw,
			body:   "if: {type: string}\nthen: {const: .nan}\n",
			failed: "then", keys: []string{"if", "then"},
		},
		{
			name: "contains, with a keyword written after the one that fails", read: ContainsRaw,
			body:   "contains: {const: .nan}\nminContains: 1\n",
			failed: "contains", keys: []string{"contains", "minContains"},
		},
		{
			name: "unevaluated", read: unevaluatedClosed,
			body:   "unevaluatedProperties: {type: string}\nunevaluatedItems: {const: .nan}\n",
			failed: "unevaluatedItems", keys: []string{"unevaluatedProperties", "unevaluatedItems"},
		},
		{
			name:   "unevaluated, the keyword leaving it saying nothing failing, which names only the unevaluated one",
			read:   unevaluatedClosed,
			body:   "additionalProperties: {const: .nan}\nunevaluatedProperties: {type: string}\n",
			failed: "additionalProperties", keys: []string{"unevaluatedProperties"},
		},
		{
			name: "two members that fail", read: IfThenElseRaw,
			body:   "if: {const: .nan}\nelse: {const: .inf}\n",
			failed: "if", keys: []string{"if", "else"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, keys, err := tc.read(standaloneSchema(schemaFromYAML(t, tc.body)))
			require.Error(t, err, "the whole combination fails rather than dropping a member")
			assert.Nil(t, got)
			assert.True(t, strings.HasPrefix(err.Error(), tc.failed+": "),
				"the error names the first member that failed: %v", err)
			assert.Equal(t, tc.keys, keys, "every keyword written, whether or not it converted")
		})
	}
}

// TestUnevaluatedRaw_KeepsAKeywordSayingNothingBesideWhatLeavesItSo pins the
// unevaluated entry's members: a keyword the keyword written beside it leaves
// nothing to apply to is kept with that keyword, just before it, so the entry
// read at its position means what the source means, and a live keyword is kept
// alone. Only the unevaluated keywords are named, since the entry's provenance
// asks after them alone.
func TestUnevaluatedRaw_KeepsAKeywordSayingNothingBesideWhatLeavesItSo(t *testing.T) {
	t.Parallel()
	const (
		upFalse = "unevaluatedProperties: false\n"
		uiFalse = "unevaluatedItems: false\n"
	)
	tests := []struct {
		name, body string
		closure    bool
		listed     bool
		want       string
		keys       []string
	}{
		{"additionalProperties true", "additionalProperties: true\n" + upFalse, false, false,
			`{"additionalProperties":true,"unevaluatedProperties":false}`, []string{"unevaluatedProperties"}},
		{"additionalProperties empty", "additionalProperties: {}\n" + upFalse, false, false,
			`{"additionalProperties":{},"unevaluatedProperties":false}`, []string{"unevaluatedProperties"}},
		{"additionalProperties a schema, beside a schema", "additionalProperties: {type: integer}\nunevaluatedProperties: {type: string}\n",
			false, false, `{"additionalProperties":{"type":"integer"},"unevaluatedProperties":{"type":"string"}}`,
			[]string{"unevaluatedProperties"}},
		{"additionalProperties false", "additionalProperties: false\n" + upFalse, false, false,
			`{"additionalProperties":false,"unevaluatedProperties":false}`, []string{"unevaluatedProperties"}},
		{"a null additionalProperties is left out, so the keyword is live", "additionalProperties: null\n" + upFalse, false, false,
			`{"unevaluatedProperties":false}`, []string{"unevaluatedProperties"}},
		{"properties and patterns evaluate only what they name", "properties: {a: {}}\npatternProperties: {'^x': {}}\n" +
			"unevaluatedProperties: {type: string}\n", false, false, `{"unevaluatedProperties":{"type":"string"}}`,
			[]string{"unevaluatedProperties"}},
		{"items true", "items: true\n" + uiFalse, false, false,
			`{"items":true,"unevaluatedItems":false}`, []string{"unevaluatedItems"}},
		{"items a schema, past a prefix", "prefixItems: [{}]\nitems: {type: string}\n" + uiFalse, false, false,
			`{"items":{"type":"string"},"unevaluatedItems":false}`, []string{"unevaluatedItems"}},
		{"a null items is left out, so the keyword is live", "items: null\n" + uiFalse, false, false,
			`{"unevaluatedItems":false}`, []string{"unevaluatedItems"}},
		{"a prefix alone evaluates only itself", "prefixItems: [{}]\n" + uiFalse, false, false,
			`{"unevaluatedItems":false}`, []string{"unevaluatedItems"}},
		{"contains evaluates only what it matches", "contains: {type: string}\n" + uiFalse, false, false,
			`{"unevaluatedItems":false}`, []string{"unevaluatedItems"}},
		{"a draft's rest beside its listed tuple", "items: [{}]\nadditionalItems: {type: string}\n" + uiFalse, false, true,
			`{"additionalItems":{"type":"string"},"unevaluatedItems":false}`, []string{"unevaluatedItems"}},
		{"a draft's listed tuple with no rest", "items: [{}]\n" + uiFalse, false, true,
			`{"unevaluatedItems":false}`, []string{"unevaluatedItems"}},
		{"a draft's items schema evaluates every element", "items: {type: string}\nadditionalItems: false\n" + uiFalse, false, true,
			`{"items":{"type":"string"},"unevaluatedItems":false}`, []string{"unevaluatedItems"}},
		{"a list of items no tuple in this dialect", "items: [{}]\nadditionalItems: {type: string}\n" + uiFalse, false, false,
			`{"unevaluatedItems":false}`, []string{"unevaluatedItems"}},
		{"both, one saying nothing", "additionalProperties: true\n" + upFalse + uiFalse, false, false,
			`{"additionalProperties":true,"unevaluatedProperties":false,"unevaluatedItems":false}`,
			[]string{"unevaluatedProperties", "unevaluatedItems"}},
		{"a closure the node holds is left out", upFalse + uiFalse, true, false,
			`{"unevaluatedItems":false}`, []string{"unevaluatedItems"}},
		{"a closure the node does not hold is kept", upFalse, false, false,
			`{"unevaluatedProperties":false}`, []string{"unevaluatedProperties"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			schema := schemaFromYAMLUnvalidated(t, tc.body)
			got, keys, _, err := unevaluatedRaw(standaloneSchema(schema), unevaluatedKept(standaloneSchema(schema), LoweredUnevaluated{Closure: tc.closure}, Dialect{ListedTuple: tc.listed}))
			require.NoError(t, err)
			assert.Equal(t, tc.want, string(got), "each keyword saying nothing just after what leaves it so")
			assert.Equal(t, tc.keys, keys)
		})
	}
}

// TestClosesAfterComposition_OnlyWhereNoAdditionalPropertiesSitsBeside pins
// the one definition of a live closure: `unevaluatedProperties: false` with no
// additionalProperties written beside it, a null one being none.
func TestClosesAfterComposition_OnlyWhereNoAdditionalPropertiesSitsBeside(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]bool{
		"unevaluatedProperties: false\n":                                  true,
		"properties: {a: {}}\nunevaluatedProperties: false\n":             true,
		"additionalProperties: null\nunevaluatedProperties: false\n":      true,
		"additionalProperties: true\nunevaluatedProperties: false\n":      false,
		"additionalProperties: {}\nunevaluatedProperties: false\n":        false,
		"additionalProperties: false\nunevaluatedProperties: false\n":     false,
		"additionalProperties: {type: a}\nunevaluatedProperties: false\n": false,
		"unevaluatedProperties: true\n":                                   false,
		"unevaluatedProperties: {type: string}\n":                         false,
		"unevaluatedProperties: null\n":                                   false,
		"type: object\n":                                                  false,
	} {
		assert.Equal(t, want, ClosesAfterComposition(standaloneSchema(schemaFromYAMLUnvalidated(t, body))), "%s", body)
	}
}

// TestValidationOnlyAt_AnUnevaluatedKeywordSayingNothingNamesWhatLeavesItSo pins the
// entry's report: one per entry, its wording naming each keyword saying nothing
// and its sibling, and ending as every validation-only report does where the
// entry holds anything else.
func TestValidationOnlyAt_AnUnevaluatedKeywordSayingNothingNamesWhatLeavesItSo(t *testing.T) {
	t.Parallel()
	const (
		properties = "unevaluatedProperties beside additionalProperties applies to no property, " +
			"since additionalProperties evaluates each one it would"
		items = "unevaluatedItems beside items applies to no element, since items evaluates each one it would"
		plain = `validation-only keyword "unevaluated" kept verbatim under Unmodeled`
	)
	for body, want := range map[string]string{
		"unevaluatedProperties: false\n": plain,
		"properties: {a: {}}\npatternProperties: {'^x': {}}\nunevaluatedProperties: false\n":     plain,
		"prefixItems: [{}]\ncontains: {}\nunevaluatedItems: false\n":                             plain,
		"additionalProperties: true\nunevaluatedProperties: false\n":                             properties + "; both kept verbatim under Unmodeled",
		"items: true\nunevaluatedItems: false\n":                                                 items + "; both kept verbatim under Unmodeled",
		"additionalProperties: true\nunevaluatedProperties: false\nunevaluatedItems: false\n":    properties + "; " + plain,
		"unevaluatedProperties: false\nitems: true\nunevaluatedItems: false\n":                   items + "; " + plain,
		"additionalProperties: {}\nunevaluatedProperties: {}\nitems: {}\nunevaluatedItems: {}\n": properties + "; " + items + "; " + plain,
	} {
		got, _, diagsReports := ValidationOnlyAt(standaloneSchema(schemaFromYAML(t, body)), "/S", sourced(0), Dialect{}, PositionSchema, LoweredUnevaluated{})
		diags := diagsReports.Diagnostics()
		require.Contains(t, got, "openapi:unevaluated", "%s", body)
		// contains is an entry of its own, reported first.
		diags = slices.DeleteFunc(diags, func(diagnostic ir.Diagnostic) bool { return strings.Contains(diagnostic.Message, `"contains"`) })
		require.Len(t, diags, 1, "one report for the one entry: %s", body)
		assert.Equal(t, diag.ValidationOnlyKeyword, diags[0].Code)
		assert.Equal(t, ir.SeverityInfo, diags[0].Severity, "a keyword saying nothing is valid JSON Schema")
		assert.Equal(t, want, diags[0].Message, "%s", body)
	}
}

// TestValidationOnlyAt_AttributesAnEntrySayingNothingByItsUnevaluatedKeyword pins the
// entry's provenance once it holds the keyword leaving one saying nothing: that
// keyword is context the entry holds whoever wrote it, so an overlay is the
// entry's writer where it wrote the unevaluated keyword, whoever wrote the
// other.
func TestValidationOnlyAt_AttributesAnEntrySayingNothingByItsUnevaluatedKeyword(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "additionalProperties: true\nunevaluatedProperties: false\n")
	for name, tc := range map[string]struct {
		wrote []jsontext.Pointer
		want  int
	}{
		"both":                    {[]jsontext.Pointer{"/S/additionalProperties", "/S/unevaluatedProperties"}, 1},
		"the unevaluated keyword": {[]jsontext.Pointer{"/S/unevaluatedProperties"}, 1},
		"the other":               {[]jsontext.Pointer{"/S/additionalProperties"}, 0},
	} {
		got, _, _ := ValidationOnlyAt(standaloneSchema(schema), "/S", overlaid(tc.wrote...), Dialect{}, PositionSchema, LoweredUnevaluated{})
		require.Contains(t, got, "openapi:unevaluated", name)
		assert.Equal(t, ir.Provenance{Pointer: "/S", WrittenBy: tc.want}, got["openapi:unevaluated"].Provenance, name)
	}
}

// unevaluatedClosed is unevaluatedRaw for a 2020-12 schema whose node holds a
// false unevaluatedProperties as its closure, as a combining reader takes one.
func unevaluatedClosed(schema *schemaast.Schema) (ir.RawValue, []string, error) {
	raw, keys, _, err := unevaluatedRaw(schema, unevaluatedKept(schema, LoweredUnevaluated{Closure: true}, Dialect{}))
	return raw, keys, err
}

// TestJSONObject_PropagatesAQuoteFailure covers jsonObject's one failure mode:
// a member key that is not valid UTF-8. Every caller in this package passes a
// fixed JSON Schema keyword as the key, so no real schema reaches this — it is
// exercised directly, the same way rawjson_internal_test.go's
// TestSpliceNumber_RefusesANonJSONNumber exercises a check its own caller can
// no longer fail, guarding against a future member key that is not a
// compile-time constant.
func TestJSONObject_PropagatesAQuoteFailure(t *testing.T) {
	t.Parallel()
	got, err := jsonObject([]rawMember{{key: "\xff", val: ir.RawValue("1")}})

	require.Error(t, err)
	assert.Nil(t, got)
	assert.Contains(t, err.Error(), "invalid UTF-8")
}

// TestValidationOnlyAt_KeepsEveryKeywordOfTheFamily pins the validation-only
// family as a set. A keyword missing from this list is one the IR neither
// models nor keeps, which is the unreported-drop class of defect the family
// exists to prevent. Each entry is announced once, by the name it was kept
// under, whichever conjunct kept it.
func TestValidationOnlyAt_KeepsEveryKeywordOfTheFamily(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "type: object\n"+
		"not: {type: string}\n"+
		"if: {type: object}\nthen: {required: [a]}\n"+
		"dependentSchemas: {a: {required: [b]}}\n"+
		"dependentRequired: {a: [b]}\n"+
		"propertyNames: {pattern: '^x'}\n"+
		"contains: {type: string}\nminContains: 1\n"+
		"unevaluatedProperties: {type: string}\n")

	got, _, diagsReports := ValidationOnlyAt(standaloneSchema(schema), "/components/schemas/S", sourced(0), Dialect{}, PositionSchema, LoweredUnevaluated{})
	diags := diagsReports.Diagnostics()

	for _, key := range []string{
		"openapi:not", "openapi:if-then-else", "openapi:dependentSchemas",
		"openapi:dependentRequired", "openapi:propertyNames", "openapi:contains",
		"openapi:unevaluated",
	} {
		entry := openapitest.RequireEntry(t, got, key, "%s must be kept verbatim", key)
		assert.Equal(t, ir.ReasonValidationOnly, entry.Reason, "%s", key)
		assert.NotEmpty(t, entry.Value, "%s must carry bytes", key)
	}
	announced := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		announced = append(announced, diagnostic.Message)
	}
	labels := []string{
		"not", "if/then/else", "dependentSchemas", "dependentRequired", "propertyNames", "contains", "unevaluated",
	}
	want := make([]string, 0, len(labels))
	for _, label := range labels {
		want = append(want, fmt.Sprintf("validation-only keyword %q kept verbatim under Unmodeled", label))
	}
	assert.Equal(t, want, announced)
	assert.Len(t, got, len(announced), "no entry goes unannounced")
}

// TestValidationOnlyAt_KeepsADraftsDependenciesWhereItsDialectDefinesThem pins
// `dependencies`, which the drafts before 2019-09 define and 2019-09 split in
// two: kept and announced as a validation-only keyword where the flag says the
// schema's dialect defines it, and left to the unknown keywords otherwise.
func TestValidationOnlyAt_KeepsADraftsDependenciesWhereItsDialectDefinesThem(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "type: object\ndependencies: {a: [b], c: {required: [d]}}\n")
	got, _, diagsReports := ValidationOnlyAt(standaloneSchema(schema), "/components/schemas/S", sourced(0), Dialect{Dependencies: true}, PositionSchema, LoweredUnevaluated{})
	diags := diagsReports.Diagnostics()
	require.Contains(t, got, "openapi:dependencies")
	assert.Equal(t, ir.ReasonValidationOnly, got["openapi:dependencies"].Reason)
	require.Len(t, diags, 1)
	assert.Equal(t, `validation-only keyword "dependencies" kept verbatim under Unmodeled`, diags[0].Message)
	got, _, diagsReports = ValidationOnlyAt(standaloneSchema(schema), "/components/schemas/S", sourced(0), Dialect{}, PositionSchema, LoweredUnevaluated{})
	assert.Empty(t, got)
	assert.Empty(t, diagsReports)
}

// TestValidationOnlyAt_AnUnconvertibleKeywordIsReportedNotKept pins the error
// route through the combining readers: the keyword yields an error diagnostic
// and no entry, rather than an entry announcing a preservation that failed.
func TestValidationOnlyAt_AnUnconvertibleKeywordIsReportedNotKept(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "type: object\nnot: {const: .nan}\ncontains: {const: .nan}\n")

	got, unpreserved, diagsReports := ValidationOnlyAt(standaloneSchema(schema), "/components/schemas/S", sourced(0), Dialect{}, PositionSchema, LoweredUnevaluated{})
	diags := diagsReports.Diagnostics()

	assert.NotContains(t, got, "openapi:not")
	assert.NotContains(t, got, "openapi:contains")
	assert.Equal(t, []ir.Provenance{
		{Source: 0, Pointer: "/components/schemas/S/not"},
		{Source: 0, Pointer: "/components/schemas/S/contains"},
	}, unpreserved)
	require.GreaterOrEqual(t, len(diags), 2)
	for _, diagnostic := range diags {
		assert.Equal(t, ir.SeverityError, diagnostic.Severity, "an unconvertible keyword is an error")
	}
}

// TestValidationOnlyAt_AttributesTheEntryAtItsKeyword pins GitHub #522's
// enclosing-object rule from the other side: the kept entry is located at the
// keyword itself and names the overlay that rewrote it, while the
// announcement is located at the schema and stays with the base, because it
// reports on the schema declaring a validation-only keyword rather than on the
// keyword's own text.
func TestValidationOnlyAt_AttributesTheEntryAtItsKeyword(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "type: object\nnot: {type: integer}\n")

	got, _, diagsReports := ValidationOnlyAt(standaloneSchema(schema), "/components/schemas/S", overlaid("/components/schemas/S/not"), Dialect{}, PositionSchema, LoweredUnevaluated{})
	diags := diagsReports.Diagnostics()

	entry := openapitest.RequireEntry(t, got, "openapi:not")
	assert.Equal(t, ir.Provenance{Pointer: "/components/schemas/S/not", WrittenBy: 1}, entry.Provenance,
		"the kept entry names the overlay that rewrote the keyword")

	require.Len(t, diags, 1)
	assert.Equal(t, ir.Provenance{Source: 0, Pointer: "/components/schemas/S"}, diags[0].Provenance,
		"the announcement is located at the schema and stays with the base")
}

// TestValidationOnlyAt_AttributesAnUnconvertibleKeywordAtItsPointer is the
// failure half of the test above: a keyword the overlay rewrote into something
// that will not render is reported instead of kept, and the report is located
// at the keyword, so it names the overlay.
func TestValidationOnlyAt_AttributesAnUnconvertibleKeywordAtItsPointer(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "type: object\nnot: {const: .nan}\n")

	got, unpreserved, diagsReports := ValidationOnlyAt(standaloneSchema(schema), "/components/schemas/S", overlaid("/components/schemas/S/not"), Dialect{}, PositionSchema, LoweredUnevaluated{})
	diags := diagsReports.Diagnostics()

	assert.NotContains(t, got, "openapi:not", "a keyword that will not render is not kept")
	assert.Equal(t, []ir.Provenance{{Pointer: "/components/schemas/S/not", WrittenBy: 1}}, unpreserved)
	require.Len(t, diags, 1)
	assert.Equal(t, ir.SeverityError, diags[0].Severity)
	assert.Equal(t, ir.Provenance{Pointer: "/components/schemas/S/not", WrittenBy: 1}, diags[0].Provenance)
}

// TestValidationOnlyAt_AttributesACombinedEntryByItsKeywords pins GitHub #534:
// a combined entry — if/then/else, contains, unevaluated — has no position of
// its own, so it is attributed by exactly the keywords it combines, rather than
// by the schema alone. A single-keyword entry, and the note announcing each
// entry, are attributed by the position they are located at.
//
// The overlay writes no schema, and each row a different share of the keywords
// present: all, then each half. An entry names it only where it wrote every
// keyword combined, so one asking about a keyword too few, or an absent one,
// names the wrong writer in some row.
func TestValidationOnlyAt_AttributesACombinedEntryByItsKeywords(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "type: object\n"+
		"not: {type: integer}\n"+
		"if: {required: [name]}\nthen: {required: [tag]}\n"+
		"contains: {type: string}\nminContains: 1\n"+
		"unevaluatedProperties: false\nunevaluatedItems: {type: string}\n")
	// Not the absent else or maxContains, and not unevaluatedProperties: a false
	// one the node holds as its closure, which the unevaluated entry then does
	// not combine.
	for name, tc := range map[string]struct {
		wrote                         []jsontext.Pointer
		ifThen, contains, unevaluated int
	}{
		"every keyword":                     {[]jsontext.Pointer{"/S/if", "/S/then", "/S/contains", "/S/minContains", "/S/unevaluatedItems"}, 1, 1, 1},
		"if, contains and unevaluatedItems": {[]jsontext.Pointer{"/S/if", "/S/contains", "/S/unevaluatedItems"}, 0, 0, 1},
		"then and minContains":              {[]jsontext.Pointer{"/S/then", "/S/minContains"}, 0, 0, 0},
	} {
		got, _, diagsReports := ValidationOnlyAt(standaloneSchema(schema), "/S", overlaid(tc.wrote...), Dialect{}, PositionSchema, LoweredUnevaluated{Closure: true})
		diags := diagsReports.Diagnostics()

		for key, want := range map[string]ir.Provenance{
			"openapi:not":          {Source: 0, Pointer: "/S/not"},
			"openapi:if-then-else": {Pointer: "/S", WrittenBy: tc.ifThen},
			"openapi:contains":     {Pointer: "/S", WrittenBy: tc.contains},
			"openapi:unevaluated":  {Pointer: "/S", WrittenBy: tc.unevaluated},
		} {
			entry := openapitest.RequireEntry(t, got, key, "%s: %s is kept", name, key)
			assert.Equal(t, want, entry.Provenance, "%s: %s", name, key)
		}
		require.Len(t, diags, 4, "%s: one announcement per entry kept", name)
		for _, diagnostic := range diags {
			assert.Equal(t, ir.Provenance{Source: 0, Pointer: "/S"}, diagnostic.Provenance,
				"%s: a note is attributed by the schema alone: %s", name, diagnostic.Message)
		}
	}
}

// TestValidationOnlyAt_AttributesAnUnkeptCombinedEntryByItsKeywords is the
// failure half of the test above: a combined entry that will not render is
// reported instead of kept, and the report is attributed as the entry would have
// been, by every keyword written, the one that failed to convert included. Its
// rows split the keywords as that test's do.
func TestValidationOnlyAt_AttributesAnUnkeptCombinedEntryByItsKeywords(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "type: object\n"+
		"if: {required: [name]}\nthen: {const: .nan}\n"+
		"contains: {const: .nan}\nminContains: 1\n")
	for name, tc := range map[string]struct {
		wrote []jsontext.Pointer
		want  int
	}{
		"every keyword":        {[]jsontext.Pointer{"/S/if", "/S/then", "/S/contains", "/S/minContains"}, 1},
		"if and contains":      {[]jsontext.Pointer{"/S/if", "/S/contains"}, 0},
		"then and minContains": {[]jsontext.Pointer{"/S/then", "/S/minContains"}, 0},
	} {
		got, _, diagsReports := ValidationOnlyAt(standaloneSchema(schema), "/S", overlaid(tc.wrote...), Dialect{}, PositionSchema, LoweredUnevaluated{})
		diags := diagsReports.Diagnostics()

		assert.Empty(t, got, "%s: an entry that will not render is not kept", name)
		require.Len(t, diags, 2, name)
		for _, diagnostic := range diags {
			assert.Equal(t, ir.SeverityError, diagnostic.Severity, "%s: %s", name, diagnostic.Message)
			assert.Equal(t, ir.Provenance{Pointer: "/S", WrittenBy: tc.want}, diagnostic.Provenance, "%s: %s", name, diagnostic.Message)
		}
	}
}

// TestValidationOnlyAt_NeedsTheRawNode records a real limit of reading these
// purely: the validation-only keywords are preserved byte-faithfully from the
// source YAML, so the facet reads the schema's raw root node rather than its
// parsed fields. A schema built in Go carries no root node, so there is nothing
// to preserve — which is the correct answer, not a gap. The parsed-source path
// is covered by the retention suite.
func TestValidationOnlyAt_NeedsTheRawNode(t *testing.T) {
	t.Parallel()
	built := &oas3.Schema{Not: oas3.NewJSONSchemaFromSchema[oas3.Referenceable](&oas3.Schema{})}

	got, _, diagsReports := ValidationOnlyAt(standaloneSchema(built), "/p", sourced(0), Dialect{}, PositionSchema, LoweredUnevaluated{})
	diags := diagsReports.Diagnostics()

	assert.Nil(t, got, "no raw bytes to keep, so nothing is kept")
	assert.Empty(t, diags, "and nothing is announced for a keyword that was not kept")
}

// TestValidationOnlyAt_DependentRequiredCombinesItsSiblings pins the keyword
// the validation-only family was missing. dependentRequired is pure validation
// logic exactly as dependentSchemas is, and oas3.Schema has no field for it,
// which is the whole reason it was dropped where its sibling was kept.
func TestValidationOnlyAt_DependentRequiredCombinesItsSiblings(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "type: object\ndependentRequired:\n  a: [b]\n")

	got, _, diagsReports := ValidationOnlyAt(standaloneSchema(schema), "/components/schemas/S", sourced(7), Dialect{}, PositionSchema, LoweredUnevaluated{})
	diags := diagsReports.Diagnostics()

	entry := openapitest.RequireEntry(t, got, "openapi:dependentRequired", "dependentRequired must be kept verbatim")
	assert.JSONEq(t, `{"a":["b"]}`, string(entry.Value))
	assert.Equal(t, ir.ReasonValidationOnly, entry.Reason)
	assert.Equal(t, jsontext.Pointer("/components/schemas/S/dependentRequired"), entry.Provenance.Pointer)

	require.Len(t, diags, 1, "and is announced exactly once")
	assert.Equal(t, diag.ValidationOnlyKeyword, diags[0].Code)
	assert.Equal(t, 7, diags[0].Provenance.Source)
}

// TestExamplesRaw_CombinesTheTwoKeywords pins the object two schemas' examples are
// compared by: the keywords written, and none where neither is.
func TestExamplesRaw_CombinesTheTwoKeywords(t *testing.T) {
	t.Parallel()
	raw, keys, err := ExamplesRaw(standaloneSchema(schemaFromYAML(t, "example: 1\nexamples: [2]\n")))
	require.NoError(t, err)
	assert.JSONEq(t, `{"example":1,"examples":[2]}`, string(raw))
	assert.Equal(t, []string{"example", "examples"}, keys)

	raw, keys, err = ExamplesRaw(standaloneSchema(schemaFromYAML(t, "type: string\n")))
	require.NoError(t, err)
	assert.Nil(t, raw)
	assert.Empty(t, keys)
}

// TestValidationOnlyAt_AllOfEntrySkipsUnevaluated verifies that an allOf entry
// keeps standard validation-only keywords while skipping unevaluated*
// preservation, which belongs to the enclosing position schema.
func TestValidationOnlyAt_AllOfEntrySkipsUnevaluated(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "dependentRequired:\n  a: [b]\nunevaluatedProperties: false\n")

	got, unpreserved, reports := ValidationOnlyAt(standaloneSchema(schema), "/components/schemas/S/allOf/0",
		sourced(0), Dialect{}, AllOfEntrySchema, LoweredUnevaluated{})

	assert.Empty(t, unpreserved)
	assert.Contains(t, got, "openapi:dependentRequired")
	assert.NotContains(t, got, "openapi:unevaluated")
	require.Len(t, reports.Diagnostics(), 1)
	assert.Equal(t, diag.ValidationOnlyKeyword, reports.Diagnostics()[0].Code)
}

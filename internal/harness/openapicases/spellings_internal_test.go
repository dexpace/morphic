// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapicases

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/harness"
	"github.com/dexpace/morphic/ir"
)

// TestPositions_EachPointerNamesTheSchemaItPlaces resolves each position's
// pointer in the document its place writes: it is the schema placed.
func TestPositions_EachPointerNamesTheSchemaItPlaces(t *testing.T) {
	for _, position := range positions() {
		paths, schemas := position.place(object{{"x-mark", "here"}})
		data, err := encode(object{{"paths", paths}, {"components", object{{"schemas", schemas}}}})
		require.NoError(t, err)
		var v any
		require.NoError(t, json.Unmarshal(data, &v))
		for token := range jsontext.Pointer(position.pointer).Tokens() {
			switch node := v.(type) {
			case map[string]any:
				v = node[token]
			case []any:
				require.Equal(t, "0", token, position.name)
				v = node[0]
			default:
				t.Fatalf("%s: %q reaches no node", position.name, position.pointer)
			}
		}
		assert.Equal(t, map[string]any{"x-mark": "here"}, v, position.name)
	}
}

func TestRelocation_ErasesEachAllOfIndexAfterTheUse(t *testing.T) {
	use := "/components/schemas/C"
	relocate := relocation(use)
	for in, want := range map[string]string{
		"type/openapi/components/schemas/C/allOf/1/properties/x": "type/openapi/components/schemas/C/properties/x",
		use + "/allOf/0/allOf/1/minLength":                       use + "/minLength",
		use + "/allOf/1":                                         use,
		"/components/schemas/CX/allOf/1":                         "/components/schemas/CX/allOf/1",
		"/components/schemas/CX/allOf/1 " + use + "/allOf/2":     "/components/schemas/CX/allOf/1 " + use,
		use + "/allOf/x/allOf":                                   use + "/allOf/x/allOf",
		"openapi:allOf/1":                                        "openapi:",
		"openapi:schema/allOf/1":                                 "openapi:schema",
		"openapi:contentMediaType":                               "openapi:contentMediaType",
		"^a3":                                                    "^a3",
		"/components/schemas/CX":                                 "/components/schemas/CX",
	} {
		assert.Equal(t, want, relocate(in), in)
	}
	assert.PanicsWithValue(t, "openapicases: a relocation of no use", func() { relocation("") })

	beneath := relocation("/components/schemas/C/properties/")
	assert.Equal(t, "property/openapi/components/schemas/C/properties/t1", beneath("property/openapi/components/schemas/C/properties/t1/allOf/0"))
}

// TestRelocation_ReadsAnEntryDistributedKeyAsItsEntry holds the relocation to
// a composed key minted for a union an entry of the use's allOf distributes:
// "allOf/-/<k>" names entry k, and is erased as "allOf/<k>" is, so the
// variant a spelling writing the union on an entry keys apart lands on the
// one the spelling beside the allOf keys at the branch (GitHub #2101).
func TestRelocation_ReadsAnEntryDistributedKeyAsItsEntry(t *testing.T) {
	use := "/components/schemas/C"
	relocate := relocation(use)
	for in, want := range map[string]string{
		"type/composed/components/schemas/C/allOf/-/1/oneOf/0":         "type/composed/components/schemas/C/oneOf/0",
		"type/composed/components/schemas/C/allOf/-/0/allOf/0/oneOf/1": "type/composed/components/schemas/C/oneOf/1",
		use + "/allOf/-/2/anyOf/0":                                     use + "/anyOf/0",
		"type/composed/components/schemas/CX/allOf/-/1/oneOf/0":        "type/composed/components/schemas/CX/allOf/-/1/oneOf/0",
		"type/composed/components/schemas/C/allOf/-/x/oneOf/0":         "type/composed/components/schemas/C/allOf/-/x/oneOf/0",
	} {
		assert.Equal(t, want, relocate(in), in)
	}
}

// caseAt returns the coordinates of the case naming each axis's value by name.
func caseAt(t *testing.T, casesValue cases, names ...string) []int {
	t.Helper()
	axes := casesValue.Axes()
	out := make([]int, len(axes))
	for k, a := range axes {
		out[k] = slices.IndexFunc(a.Values, func(value harness.Value) bool { return value.Name == names[k] })
		require.GreaterOrEqual(t, out[k], 0, names[k])
	}
	return out
}

// TestWrite_EachSpellingNamesItsPartner pins the spellings a case writes and
// the partner each names: what stays beside the use, what no spelling but
// inline writes, an entry saying nothing, a 3.0 nullable: true the policy reads
// apart in two spellings, and the reports a 3.0 use states, a nullable:
// true's beside the allOf only where no type is written with it.
func TestWrite_EachSpellingNamesItsPartner(t *testing.T) {
	casesValue := New().(cases)
	for _, tc := range []struct {
		at      []string
		written bool
		partner string
	}{
		{[]string{"3.1.0", "string", "minLength", "none", "items", "entryFirst"}, true, entry},
		{[]string{"3.1.0", "string", "minLength", "none", "items", "nested"}, true, entry},
		{[]string{"3.1.0", "string", "minLength", "none", "items", "entry"}, true, wrap},
		{[]string{"3.1.0", "string", "minLength", "none", "items", "wrap"}, true, ""},
		{[]string{"3.1.0", "string", "minLength", "none", "items", "inline"}, true, ""},
		{[]string{"3.1.0", "string", "$comment", "none", "items", "beside"}, true, ""},
		{[]string{"3.1.0", "string", "$comment", "none", "items", "wrap"}, false, ""},
		{[]string{"3.1.0", "string", "$id", "none", "items", "beside"}, false, ""},
		{[]string{"3.1.0", "string", "$ref", "none", "items", "inline"}, true, ""},
		{[]string{"3.1.0", "string", "$ref", "none", "items", "beside"}, false, ""},
		{[]string{"3.1.0", "object", "allOf", "none", "items", "wrap"}, false, ""},
		{[]string{"3.1.0", "object", "allOf", "none", "items", "entry"}, true, ""},
		{[]string{"3.1.0", "object", "allOf", "none", "items", "nested"}, true, entry},
		{[]string{"3.1.0", "string", "none", "none", "items", "entry"}, false, ""},
		{[]string{"3.1.0", "string", "none", "none", "items", "nested"}, true, wrap},
		{[]string{"3.1.0", "string", "minLength", "none", "items", "besideEntry"}, true, entry},
		{[]string{"3.1.0", "string", "none", "none", "items", "besideEntry"}, false, ""},
		{[]string{"3.1.0", "string", "none", "secondRef", "items", "besideEntry"}, false, ""},
		{[]string{"3.1.0", "string", "$comment", "none", "items", "besideEntry"}, false, ""},
		{[]string{"3.0.3", "object", "nullable", "properties", "items", "entry"}, true, ""},
		{[]string{"3.0.3", "object", "nullable", "properties", "items", "besideEntry"}, true, ""},
		{[]string{"3.0.3", "object", "nullable", "properties", "items", "nested"}, true, entry},
		{[]string{"3.0.3", "object", "nullable~", "properties", "items", "entry"}, true, ""},
		{[]string{"3.0.3", "object", "nullable~", "properties", "items", "besideEntry"}, true, entry},
		{[]string{"3.0.3", "string", "nullable", "targetType", "items", "besideEntry"}, true, ""},
		{[]string{"3.0.3", "string", "nullable", "targetType", "items", "entry"}, true, wrap},
		{[]string{"3.0.3", "string", "nullable~", "targetType", "items", "besideEntry"}, true, entry},
	} {
		doc, ok := casesValue.Write(caseAt(t, casesValue, tc.at...))
		require.Equal(t, tc.written, ok, "%v", tc.at)
		if tc.partner == "" {
			assert.Nil(t, doc.Equal, "%v", tc.at)
			continue
		}
		require.NotNil(t, doc.Equal, "%v", tc.at)
		assert.Equal(t, tc.partner, casesValue.spellings[doc.Equal.To[5]], "%v", tc.at)
	}

	eq := func(names ...string) *harness.Equal {
		doc, ok := casesValue.Write(caseAt(t, casesValue, names...))
		require.True(t, ok)
		require.NotNil(t, doc.Equal)
		return doc.Equal
	}
	warning := func(code, pointer string) harness.Stated {
		return harness.Stated{Severity: ir.SeverityWarning, Code: code, Pointer: jsontext.Pointer(pointer)}
	}
	item := "/components/schemas/C/items"
	assert.Equal(t, []harness.Stated{warning("openapi/later-version-construct", item+"/maximum"),
		warning("openapi/later-version-construct", item+"/exclusiveMaximum")},
		eq("3.0.3", "integer", "exclusiveMaximum", "none", "items", "beside").Stated)
	nullable := eq("3.0.3", "string", "nullable", "none", "items", "beside")
	assert.Equal(t, []harness.Stated{warning("openapi/validation/validation-no-effect", item+"/nullable")}, nullable.Replaced)
	assert.Empty(t, eq("3.0.3", "string", "nullable~", "none", "items", "beside").Replaced, "nullable: false draws none")
	typed := eq("3.0.3", "string", "nullable", "targetType", "items", "beside")
	assert.Equal(t, []harness.Stated{warning("openapi/later-version-construct", item+"/nullable"),
		warning("openapi/later-version-construct", item+"/type")}, typed.Stated)
	assert.Empty(t, typed.Replaced, "a type beside nullable: true gives it its effect")
	assert.Empty(t, eq("3.0.3", "union", "type", "nullable", "items", "beside").Replaced, "nor is the type the second")
	assert.Equal(t, []harness.Stated{warning("openapi/later-version-construct", item+"/title"),
		warning("openapi/later-version-construct", item+"/allOf")},
		eq("3.0.3", "string", "title", "secondRef", "items", "beside").Stated, "a second $ref is an allOf beside it")
	onEntry := eq("3.0.3", "string", "nullable", "secondRef", "items", "besideEntry")
	assert.Equal(t, []harness.Stated{warning("openapi/later-version-construct", item+"/allOf/0/nullable")}, onEntry.Stated,
		"beside the $ref on its entry, and the second $ref an entry after it")
	assert.Equal(t, []harness.Stated{warning("openapi/validation/validation-no-effect", item+"/allOf/2/nullable")},
		onEntry.Replaced, "where the entry spelling writes it, after both references")
	assert.Empty(t, eq("3.1.0", "string", "minLength", "none", "items", "besideEntry").Stated, "3.1 admits it")
	assert.Empty(t, eq("3.1.0", "string", "minLength", "none", "items", "beside").Stated)
	assert.Equal(t, "docs/compilers/openapi.md#ref-use-site", nullable.Rule)
}

func TestSpell_RefusesAUseWritingAKeyTwice(t *testing.T) {
	ref := object{{"$ref", "#/components/schemas/T"}}
	_, ok := spell(beside, ref, object{{"$ref", "#/components/schemas/RefString"}}, nil)
	assert.False(t, ok)
	_, ok = spell(besideEntry, ref, object{{"$ref", "#/components/schemas/RefString"}}, nil)
	assert.False(t, ok, "the entry would write $ref twice")
	_, ok = spell(inline, ref, nil, nil)
	assert.False(t, ok, "inline writes the body, no use")
	use, ok := spell(nested, ref, object{{"title", "T"}}, nil)
	require.True(t, ok)
	got, err := encode(use)
	require.NoError(t, err)
	assert.JSONEq(t, `{"allOf": [{"allOf": [{"$ref": "#/components/schemas/T"}, {"title": "T"}]}]}`, string(got))
}

// TestGroups_EachSpellingNamesItsPartner pins a group's spellings: no inline,
// since a group's target is named by $ref alone, and each other one naming its
// partner, its uses relocated beneath the carriers the position writes.
func TestGroups_EachSpellingNamesItsPartner(t *testing.T) {
	groupCasesValue := Groups().(groupCases)
	require.NotContains(t, groupCasesValue.spellings, inline)
	want := map[string]string{"property": "/components/schemas/C/properties/",
		"parameter": "/paths/~1c/get/parameters/", "header": "/paths/~1c/get/responses/200/headers/"}
	for i, position := range groupCasesValue.positions {
		assert.Equal(t, want[position.name], carriersOf(position), position.name)
		for k, s := range groupCasesValue.spellings {
			doc, ok := groupCasesValue.Write([]int{0, 0, i, k})
			require.True(t, ok, "%s %s", position.name, s)
			partner, _, named := partnerOf(s)
			if !named {
				assert.Nil(t, doc.Equal, s)
				continue
			}
			require.NotNil(t, doc.Equal, s)
			assert.Equal(t, partner, groupCasesValue.spellings[doc.Equal.To[3]])
			assert.Equal(t, want[position.name]+"t0", doc.Equal.Relocate(want[position.name]+"t0/allOf/1"), "%s %s", position.name, s)
		}
	}
	_, ok := groupCasesValue.Write([]int{0, 0, 0, len(groupCasesValue.spellings)})
	assert.False(t, ok)
	groupCasesValue.spellings = append(groupCasesValue.spellings, inline)
	_, ok = groupCasesValue.Write([]int{0, 0, 0, len(groupCasesValue.spellings) - 1})
	assert.False(t, ok, "a spelling writing no use of a group's target writes nothing")
}

// TestSpellings_ABodySplitAcrossEntriesIsWrittenThreeWays pins the three body-split
// spellings of a typed target: keyword on an entry, both on entries, and kind
// on an entry, and that none is written for the union target or for none.
func TestSpellings_ABodySplitAcrossEntriesIsWrittenThreeWays(t *testing.T) {
	casesValue, ok := New().(cases)
	require.True(t, ok)
	for _, tc := range []struct {
		name string
		want string
	}{
		{"3.1.0/string/minLength/none/component/keywordOnEntry",
			`{"type":"string","allOf":[{"minLength":1}]}`},
		{"3.1.0/string/minLength/none/component/bothOnEntries",
			`{"allOf":[{"type":"string"},{"minLength":1}]}`},
		{"3.1.0/string/minLength/none/component/kindOnEntry",
			`{"minLength":1,"allOf":[{"type":"string"}]}`},
		{"3.1.0/object/minProperties/none/component/keywordOnEntry",
			`{"type":"object","properties":{"a":{"type":"string"}},"allOf":[{"minProperties":1}]}`},
		{"3.1.0/object/minProperties/none/component/bothOnEntries",
			`{"allOf":[{"type":"object","properties":{"a":{"type":"string"}}},{"minProperties":1}]}`},
		{"3.1.0/object/minProperties/none/component/kindOnEntry",
			`{"minProperties":1,"allOf":[{"type":"object","properties":{"a":{"type":"string"}}}]}`},
		{"3.1.0/array/items/none/component/keywordOnEntry",
			`{"type":"array","allOf":[{"items":{"type":"integer"}}]}`},
		{"3.1.0/array/items/none/component/bothOnEntries",
			`{"allOf":[{"type":"array"},{"items":{"type":"integer"}}]}`},
		{"3.1.0/array/items/none/component/kindOnEntry",
			`{"items":{"type":"integer"},"allOf":[{"type":"array"}]}`},
		{"3.1.0/object/allOf/none/component/keywordOnEntry",
			`{"type":"object","properties":{"a":{"type":"string"}},"allOf":[{"allOf":[{"type":"object","properties":{"q":{"type":"integer"}}}]}]}`},
		{"3.1.0/object/allOf/none/component/bothOnEntries",
			`{"allOf":[{"allOf":[{"type":"object","properties":{"q":{"type":"integer"}}}]},{"type":"object","properties":{"a":{"type":"string"}}}]}`},
		{"3.1.0/object/allOf/none/component/kindOnEntry", ""},
		{"3.1.0/union/title/none/component/keywordOnEntry", ""},
		{"3.1.0/union/title/none/component/bothOnEntries", ""},
		{"3.1.0/union/title/none/component/kindOnEntry", ""},
		{"3.1.0/string/none/none/component/keywordOnEntry", ""},
		{"3.1.0/string/none/none/component/bothOnEntries", ""},
		{"3.1.0/string/none/none/component/kindOnEntry", ""},
		{"3.1.0/string/title/typeNull/component/keywordOnEntry", ""},
	} {
		doc, writes := casesValue.Write(caseAt(t, casesValue, strings.Split(tc.name, "/")...))
		if tc.want == "" {
			assert.False(t, writes, tc.name)
			continue
		}
		require.True(t, writes, tc.name)
		var spec struct {
			Components struct {
				Schemas map[string]jsontext.Value `json:"schemas"`
			} `json:"components"`
		}
		require.NoError(t, json.Unmarshal(doc.Sources[0].Data, &spec), tc.name)
		got := spec.Components.Schemas[caseSchema]
		require.NoError(t, got.Compact(), tc.name)
		assert.Equal(t, tc.want, string(got), tc.name)
		assert.NotContains(t, spec.Components.Schemas, targetSchema, "%s writes no named target", tc.name)
	}
}

// TestPartnerOf_EachSplitSpellingNamesItsPartner holds the partner and
// rule of every body-split and apart spelling.
func TestPartnerOf_EachSplitSpellingNamesItsPartner(t *testing.T) {
	for _, tc := range []struct {
		spelling, partner, rule string
	}{
		{keywordOnEntry, inline, "allof-inline-residue"},
		{bothOnEntries, inline, "allof-refinement"},
		{kindOnEntry, inline, "allof-refinement"},
		{secondOnEntry, wrap, "allof-inline-residue"},
		{constructOnEntry, wrap, "allof-inline-residue"},
		{inlineSecondOnEntry, inline, "allof-inline-residue"},
		{inlineConstructOnEntry, inline, "allof-inline-residue"},
	} {
		partner, rule, ok := partnerOf(tc.spelling)
		require.True(t, ok, tc.spelling)
		assert.Equal(t, tc.partner, partner, tc.spelling)
		assert.Equal(t, tc.rule, rule, tc.spelling)
	}
}

// TestSpellings_AKeywordReadWithItsObjectIsNotSplit holds the keywords the
// constructs table keeps beside the use, a discriminator among them, to write
// no split, and one it moves, $vocabulary among them, to write each; a
// dependent parted from its body anchor writes kindOnEntry alone, leaving the
// body's anchor beside it; and 3.0 nullable moves with type.
func TestSpellings_AKeywordReadWithItsObjectIsNotSplit(t *testing.T) {
	casesValue, ok := New().(cases)
	require.True(t, ok)
	for _, tc := range []struct {
		name string
		want string
	}{
		{"3.1.0/object/unevaluatedProperties/none/component/keywordOnEntry", ""},
		{"3.1.0/object/unevaluatedProperties/none/component/bothOnEntries", ""},
		{"3.1.0/object/unevaluatedProperties/none/component/kindOnEntry", ""},
		{"3.1.0/array/unevaluatedItems/none/component/keywordOnEntry", ""},
		{"3.1.0/array/unevaluatedItems/none/component/bothOnEntries", ""},
		{"3.1.0/array/unevaluatedItems/none/component/kindOnEntry", ""},
		{"3.1.0/string/$comment/none/component/keywordOnEntry", ""},
		{"3.1.0/string/$vocabulary/none/component/keywordOnEntry",
			`{"type":"string","allOf":[{"$vocabulary":{"https://json-schema.org/draft/2020-12/vocab/core":true}}]}`},
		{"3.1.0/string/$vocabulary/none/component/bothOnEntries",
			`{"allOf":[{"type":"string"},{"$vocabulary":{"https://json-schema.org/draft/2020-12/vocab/core":true}}]}`},
		{"3.1.0/string/$vocabulary/none/component/kindOnEntry",
			`{"$vocabulary":{"https://json-schema.org/draft/2020-12/vocab/core":true},"allOf":[{"type":"string"}]}`},
		{"3.1.0/object/discriminator/none/component/keywordOnEntry", ""},
		{"3.1.0/object/discriminator/none/component/bothOnEntries", ""},
		{"3.1.0/object/discriminator/none/component/kindOnEntry", ""},
		{"3.1.0/object/additionalProperties/none/component/keywordOnEntry", ""},
		{"3.1.0/object/additionalProperties/none/component/bothOnEntries", ""},
		{"3.1.0/object/additionalProperties/none/component/kindOnEntry",
			`{"properties":{"a":{"type":"string"}},"additionalProperties":{"type":"integer"},"allOf":[{"type":"object"}]}`},
		{"3.1.0/array/prefixItems/none/component/keywordOnEntry", ""},
		{"3.1.0/array/prefixItems/none/component/bothOnEntries", ""},
		{"3.1.0/array/prefixItems/none/component/kindOnEntry",
			`{"items":{"type":"string"},"prefixItems":[{"type":"integer"}],"allOf":[{"type":"array"}]}`},
		{"3.1.0/map/properties/none/component/keywordOnEntry", ""},
		{"3.1.0/map/properties/none/component/bothOnEntries", ""},
		{"3.1.0/map/properties/none/component/kindOnEntry",
			`{"additionalProperties":{"type":"string"},"properties":{"p":{"type":"string"}},"allOf":[{"type":"object"}]}`},
		{"3.1.0/map/patternProperties/none/component/keywordOnEntry", ""},
		{"3.1.0/map/patternProperties/none/component/bothOnEntries", ""},
		{"3.1.0/map/patternProperties/none/component/kindOnEntry",
			`{"additionalProperties":{"type":"string"},"patternProperties":{"^a":{"type":"string"}},"allOf":[{"type":"object"}]}`},
		{"3.0.3/string/nullable/none/component/keywordOnEntry", ""},
		{"3.0.3/string/nullable/none/component/bothOnEntries", ""},
		{"3.0.3/string/nullable/none/component/kindOnEntry",
			`{"allOf":[{"type":"string","nullable":true}]}`},
		{"3.0.3/object/nullable/none/component/kindOnEntry",
			`{"allOf":[{"type":"object","properties":{"a":{"type":"string"}},"nullable":true}]}`},
		{"3.0.3/object/additionalProperties/nullable/component/kindOnEntry",
			`{"properties":{"a":{"type":"string"}},"additionalProperties":{"type":"integer"},"allOf":[{"type":"object","nullable":true}]}`},
		{"3.0.3/string/nullable/description/component/kindOnEntry", ""},
		{"3.0.3/string/description/nullable/component/kindOnEntry",
			`{"description":"D","allOf":[{"type":"string","nullable":true}]}`},
	} {
		doc, writes := casesValue.Write(caseAt(t, casesValue, strings.Split(tc.name, "/")...))
		if tc.want == "" {
			assert.False(t, writes, tc.name)
			continue
		}
		require.True(t, writes, tc.name)
		var spec struct {
			Components struct {
				Schemas map[string]jsontext.Value `json:"schemas"`
			} `json:"components"`
		}
		require.NoError(t, json.Unmarshal(doc.Sources[0].Data, &spec), tc.name)
		got := spec.Components.Schemas[caseSchema]
		require.NoError(t, got.Compact(), tc.name)
		assert.Equal(t, tc.want, string(got), tc.name)
	}
}

// TestGroupAnchorKeywords_MatchesVersionAndRejectsUnknown pins the group
// anchor maps for OpenAPI 3.0, 3.1 and 3.2 (both minor and patch strings) and
// confirms unknown versions panic rather than silently returning another dialect.
func TestGroupAnchorKeywords_MatchesVersionAndRejectsUnknown(t *testing.T) {
	t.Parallel()
	anchors30 := GroupAnchorKeywords("3.0")
	assert.Equal(t, anchors30, GroupAnchorKeywords("3.0.3"))
	assert.Equal(t, []string{"type"}, anchors30["nullable"])
	assert.Equal(t, []string{"properties"}, anchors30["additionalProperties"])
	assert.NotContains(t, anchors30, "items")

	anchors31 := GroupAnchorKeywords("3.1")
	assert.Equal(t, anchors31, GroupAnchorKeywords("3.1.0"))
	assert.Equal(t, anchors31, GroupAnchorKeywords("3.2"))
	assert.Equal(t, anchors31, GroupAnchorKeywords("3.2.0"))
	assert.Equal(t, []string{"properties", "patternProperties"}, anchors31["additionalProperties"])
	assert.Equal(t, []string{"prefixItems"}, anchors31["items"])
	assert.NotContains(t, anchors31, "nullable")

	assert.Panics(t, func() { GroupAnchorKeywords("") })
	assert.Panics(t, func() { GroupAnchorKeywords("2.0") })
}

// TestWrite_TwoSpellingsDifferInTheUseAlone holds each case naming a partner,
// at the component position, to that partner: the two documents differ in the
// case's own schema alone, and each says there the same conjuncts, the
// references in one order and every other keyword alike. So a pair compares
// how the use is spelt and nothing a spelling carries along with it, such as
// which of two references comes first, an order a composition's mixins keep
// (docs/compilers/openapi.md#allof-classification).
func TestWrite_TwoSpellingsDifferInTheUseAlone(t *testing.T) {
	t.Parallel()
	casesValue, ok := New().(cases)
	require.True(t, ok)
	each, err := harness.Each(casesValue)
	require.NoError(t, err)
	axes := casesValue.Axes()
	var pairs int
	var differ []string
	for _, at := range each {
		if casesValue.positions[at[4]].name != "component" {
			continue
		}
		doc, ok := casesValue.Write(at)
		if !ok || doc.Equal == nil {
			continue
		}
		partner, ok := casesValue.Write(doc.Equal.To)
		require.True(t, ok, "%v", at)
		pairs++
		if diff := gocmp.Diff(useOf(t, partner), useOf(t, doc)); diff != "" {
			differ = append(differ, nameOf(axes, at)+"\n"+diff)
		}
	}
	assert.Positive(t, pairs)
	assert.Empty(t, differ, "%d of %d pairs differ beyond the use's spelling", len(differ), pairs)
}

// nameOf returns the name of the case at: its value names joined by "/".
func nameOf(axes []harness.Axis, at []int) string {
	names := make([]string, len(axes))
	for k, a := range axes {
		names[k] = a.Values[at[k]].Name
	}
	return strings.Join(names, "/")
}

// said is what a document says, read for TestWrite_TwoSpellingsDifferInTheUseAlone:
// everything but the case's schema as it stands, and that schema as the
// conjuncts it says.
type said struct {
	Rest       any
	Refs, Unit []string
}

// useOf reads doc, a case at the component position, as said.
func useOf(t *testing.T, doc harness.CaseDocument) said {
	t.Helper()
	data := doc.Sources[0].Data
	var out said
	require.NoError(t, json.Unmarshal(data, &out.Rest))
	var spec struct {
		Components struct {
			Schemas map[string]jsontext.Value `json:"schemas"`
		} `json:"components"`
	}
	require.NoError(t, json.Unmarshal(data, &spec))
	rest, ok := out.Rest.(map[string]any)["components"].(map[string]any)["schemas"].(map[string]any)
	require.True(t, ok)
	delete(rest, caseSchema)
	conjuncts(t, jsontext.NewDecoder(bytes.NewReader(spec.Components.Schemas[caseSchema])), &out, 0)
	slices.Sort(out.Unit)
	return out
}

// conjuncts reads the schema dec holds next into out, depth allOf entries
// deep: each $ref in the order written, each allOf entry in the allOf's
// place, and every other member as its name and value.
func conjuncts(t *testing.T, dec *jsontext.Decoder, out *said, depth int) {
	t.Helper()
	require.Less(t, depth, maxDepth)
	tok, err := dec.ReadToken()
	require.NoError(t, err)
	require.Equal(t, jsontext.Kind('{'), tok.Kind())
	for dec.PeekKind() != '}' {
		tok, err := dec.ReadToken()
		require.NoError(t, err)
		switch name := tok.String(); name {
		case "$ref":
			ref, err := dec.ReadToken()
			require.NoError(t, err)
			out.Refs = append(out.Refs, ref.String())
		case "allOf":
			_, err := dec.ReadToken()
			require.NoError(t, err)
			for dec.PeekKind() != ']' {
				conjuncts(t, dec, out, depth+1)
			}
			_, err = dec.ReadToken()
			require.NoError(t, err)
		default:
			value, err := dec.ReadValue()
			require.NoError(t, err)
			require.NoError(t, value.Compact())
			out.Unit = append(out.Unit, name+"="+string(value))
		}
	}
	_, err = dec.ReadToken()
	require.NoError(t, err)
}

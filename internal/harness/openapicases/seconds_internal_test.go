// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapicases

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSeconds_EachNamesARowOrWritesItsOwn holds each second construct to one
// source of what it writes: a second named as a construct row writes that
// row's first value, and one writing its own is named as no row, so a reader
// of the axes tells the two apart by name.
func TestSeconds_EachNamesARowOrWritesItsOwn(t *testing.T) {
	rows := constructs()
	for _, sec := range seconds()[1:] {
		named := slices.ContainsFunc(rows, func(constructValue construct) bool { return constructValue.keyword == sec.name })
		assert.NotEqual(t, named, sec.own != nil, sec.name)
	}
	assert.Equal(t, none, seconds()[0].name)
}

// TestWrite_PlacesASecondBesideItsConstruct pins where a second construct is
// written, and the use of the component position each case writes: after its
// construct in one unit, a second $ref as the allOf entry right after the
// target's in every spelling, and nowhere it would not say a keyword of its
// own.
func TestWrite_PlacesASecondBesideItsConstruct(t *testing.T) {
	casesValue, ok := New().(cases)
	require.True(t, ok)
	for _, tc := range []struct{ name, use string }{
		{"3.0.3/string/minLength/description/component/beside",
			`{"$ref":"#/components/schemas/T","minLength":1,"description":"D"}`},
		{"3.0.3/string/minLength/description/component/entry",
			`{"allOf":[{"$ref":"#/components/schemas/T"},{"minLength":1,"description":"D"}]}`},
		{"3.0.3/object/minProperties/properties/component/beside",
			`{"$ref":"#/components/schemas/T","minProperties":1,"properties":{"p":{"type":"string"}}}`},
		{"3.0.3/string/none/targetType/component/beside", `{"$ref":"#/components/schemas/T","type":"string"}`},
		{"3.0.3/string/minLength/nullable/component/inline", `{"type":"string","minLength":1,"nullable":true}`},
		{"3.1.0/string/title/typeNull/component/inline", `{"type":["string","null"],"title":"T"}`},
		{"3.0.3/string/title/secondRef/component/beside",
			`{"$ref":"#/components/schemas/T","title":"T","allOf":[{"$ref":"#/components/schemas/S"}]}`},
		{"3.0.3/string/title/secondRef/component/wrap",
			`{"allOf":[{"$ref":"#/components/schemas/T"},{"$ref":"#/components/schemas/S"}],"title":"T"}`},
		{"3.0.3/string/title/secondRef/component/entry",
			`{"allOf":[{"$ref":"#/components/schemas/T"},{"$ref":"#/components/schemas/S"},{"title":"T"}]}`},
		{"3.0.3/string/title/secondRef/component/entryFirst",
			`{"allOf":[{"title":"T"},{"$ref":"#/components/schemas/T"},{"$ref":"#/components/schemas/S"}]}`},
		{"3.0.3/string/title/secondRef/component/nested",
			`{"allOf":[{"allOf":[{"$ref":"#/components/schemas/T"},{"$ref":"#/components/schemas/S"},{"title":"T"}]}]}`},
		{"3.0.3/string/title/secondRef/component/besideEntry",
			`{"allOf":[{"$ref":"#/components/schemas/T","title":"T"},{"$ref":"#/components/schemas/S"}]}`},
		{"3.0.3/string/title/secondRef/component/inline",
			`{"type":"string","title":"T","allOf":[{"$ref":"#/components/schemas/S"}]}`},
		{"3.0.3/string/none/secondRef/component/wrap",
			`{"allOf":[{"$ref":"#/components/schemas/T"},{"$ref":"#/components/schemas/S"}]}`},
		{"3.0.3/string/none/secondRef/component/entry", ""},  // wrap's document
		{"3.0.3/object/allOf/secondRef/component/entry", ""}, // a keyword the construct writes
		{"3.0.3/string/minLength/description/component/inline", `{"type":"string","minLength":1,"description":"D"}`},
		{"3.2.0/string/minLength/description/component/beside", ""},    // a version like another
		{"3.0.3/enum/minLength/description/component/beside", ""},      // a target like another
		{"3.0.3/string/minLength/properties/component/beside", ""},     // a row not said of the target
		{"3.0.3/union/title/targetType/component/beside", ""},          // a target writing no type
		{"3.0.3/string/title/typeNull/component/beside", ""},           // before 3.1, nullable says it
		{"3.0.3/string/writeOnly/readOnly/component/beside", ""},       // a construct it excludes
		{"3.0.3/union/type/enum/component/beside", ""},                 // a construct it excludes
		{"3.1.0/string/$id/secondRef/component/inline", ""},            // a construct it excludes
		{"3.0.3/string/description/description/component/beside", ""},  // a keyword the construct writes
		{"3.0.3/string/minLength/targetType/component/inline", ""},     // restating the body
		{"3.0.3/object/minProperties/properties/component/inline", ""}, // replacing a member of the body
		{"3.0.3/string/none/description/component/beside", ""},         // the row's own case
	} {
		doc, ok := casesValue.Write(caseAt(t, casesValue, strings.Split(tc.name, "/")...))
		if tc.use == "" {
			assert.False(t, ok, tc.name)
			continue
		}
		require.True(t, ok, tc.name)
		var spec struct {
			Components struct {
				Schemas map[string]jsontext.Value `json:"schemas"`
			} `json:"components"`
		}
		require.NoError(t, json.Unmarshal(doc.Sources[0].Data, &spec), tc.name)
		got := spec.Components.Schemas["C"]
		require.NoError(t, got.Compact(), tc.name)
		assert.Equal(t, tc.use, string(got), tc.name)
		if strings.Contains(tc.use, secondSchema) {
			assert.Contains(t, spec.Components.Schemas, secondSchema, "%s names the component it writes", tc.name)
		}
	}
}

// TestWrite_PanicsOnASecondOfNoRow holds a second named as no construct row
// and writing nothing of its own to a panic, which CheckCase reports, rather
// than a case written without it.
func TestWrite_PanicsOnASecondOfNoRow(t *testing.T) {
	casesValue, ok := New().(cases)
	require.True(t, ok)
	casesValue.seconds = []second{{name: none}, {name: "unwritten"}}
	assert.PanicsWithValue(t, `openapicases: second construct "unwritten" names no construct row and writes nothing`,
		func() { casesValue.Write([]int{0, 1, 1, 1, 0, 1}) })
}

// TestWrite_NamesTheTwoPartsOfAUnit pins the parts a case writing a construct
// and a second names: the construct with no second, and the second alone,
// which for a second named as a construct row is that row's case. A case
// writing one keyword, or naming no partner, names none.
func TestWrite_NamesTheTwoPartsOfAUnit(t *testing.T) {
	casesValue, ok := New().(cases)
	require.True(t, ok)
	parts := func(names ...string) [][]int {
		doc, ok := casesValue.Write(caseAt(t, casesValue, names...))
		require.True(t, ok, "%v", names)
		if doc.Equal == nil {
			return nil
		}
		return doc.Equal.Parts
	}
	at := func(name string) []int { return caseAt(t, casesValue, strings.Split(name, "/")...) }
	assert.Equal(t, [][]int{at("3.0.3/string/minLength/none/items/entry"), at("3.0.3/string/description/none/items/entry")},
		parts("3.0.3", "string", "minLength", "description", "items", "entry"))
	assert.Equal(t, [][]int{at("3.1.0/string/minLength/none/items/beside"), at("3.1.0/string/none/typeNull/items/beside")},
		parts("3.1.0", "string", "minLength", "typeNull", "items", "beside"))
	assert.Nil(t, parts("3.1.0", "string", "minLength", "none", "items", "beside"))
	assert.Nil(t, parts("3.1.0", "string", "none", "typeNull", "items", "beside"))
	assert.Nil(t, parts("3.1.0", "string", "minLength", "typeNull", "items", "inline"))
	assert.Equal(t, [][]int{at("3.1.0/object/anyOf/none/component/wrap"), at("3.1.0/object/oneOf/none/component/entry")},
		parts("3.1.0", "object", "anyOf", "oneOf", "component", "secondOnEntry"))
	assert.Equal(t, [][]int{at("3.1.0/object/anyOf/none/component/entry"), at("3.1.0/object/oneOf/none/component/wrap")},
		parts("3.1.0", "object", "anyOf", "oneOf", "component", "constructOnEntry"))
	assert.Equal(t, [][]int{at("3.1.0/object/anyOf/none/component/inline"), at("3.1.0/object/oneOf/none/component/keywordOnEntry")},
		parts("3.1.0", "object", "anyOf", "oneOf", "component", "inlineSecondOnEntry"))
	assert.Equal(t, [][]int{at("3.1.0/object/anyOf/none/component/keywordOnEntry"), at("3.1.0/object/oneOf/none/component/inline")},
		parts("3.1.0", "object", "anyOf", "oneOf", "component", "inlineConstructOnEntry"))
}

// TestSeconds_TheSecondConstructIsWrittenApartAtFull pins the full-only
// placements writing one construct beside an allOf and the other on an entry,
// and that none parts a group's keywords or moves a keyword that stays beside
// the use onto an entry.
func TestSeconds_TheSecondConstructIsWrittenApartAtFull(t *testing.T) {
	casesValue, ok := New().(cases)
	require.True(t, ok)
	for _, s := range []string{secondOnEntry, constructOnEntry, inlineSecondOnEntry, inlineConstructOnEntry} {
		i := slices.Index(casesValue.spellings, s)
		require.GreaterOrEqual(t, i, 0, s)
		assert.NotEmpty(t, casesValue.Axes()[5].Values[i].Like, "%s is full-only", s)
	}
	for _, tc := range []struct {
		name string
		want string
	}{
		{"3.1.0/object/anyOf/oneOf/component/secondOnEntry",
			`{"allOf":[{"$ref":"#/components/schemas/T"},{"oneOf":[{"type":"object","properties":{"b":{"type":"string"}}},{"type":"object","properties":{"c":{"type":"string"}}}]}],"anyOf":[{"type":"object","properties":{"b":{"type":"string"}}},{"type":"object","properties":{"c":{"type":"string"}}}]}`},
		{"3.1.0/object/anyOf/oneOf/component/constructOnEntry",
			`{"allOf":[{"$ref":"#/components/schemas/T"},{"anyOf":[{"type":"object","properties":{"b":{"type":"string"}}},{"type":"object","properties":{"c":{"type":"string"}}}]}],"oneOf":[{"type":"object","properties":{"b":{"type":"string"}}},{"type":"object","properties":{"c":{"type":"string"}}}]}`},
		{"3.1.0/string/minLength/description/component/inlineSecondOnEntry",
			`{"type":"string","minLength":1,"allOf":[{"description":"D"}]}`},
		{"3.1.0/string/minLength/description/component/inlineConstructOnEntry",
			`{"type":"string","description":"D","allOf":[{"minLength":1}]}`},
		{"3.1.0/object/additionalProperties/description/component/inlineSecondOnEntry",
			`{"type":"object","properties":{"a":{"type":"string"}},"additionalProperties":{"type":"integer"},"allOf":[{"description":"D"}]}`},
		{"3.1.0/object/additionalProperties/description/component/inlineConstructOnEntry", ""},  // parts additionalProperties from body's properties
		{"3.1.0/object/properties/additionalProperties/component/secondOnEntry", ""},            // parts additionalProperties from properties
		{"3.1.0/object/properties/additionalProperties/component/constructOnEntry", ""},         // parts additionalProperties from properties
		{"3.0.3/string/nullable/targetType/component/secondOnEntry", ""},                        // parts 3.0 nullable from type
		{"3.0.3/string/nullable/targetType/component/constructOnEntry", ""},                     // parts 3.0 nullable from type
		{"3.1.0/object/unevaluatedProperties/description/component/constructOnEntry", ""},       // a keyword that stays beside the use, onto an entry
		{"3.1.0/object/unevaluatedProperties/description/component/inlineConstructOnEntry", ""}, // a keyword that stays beside the use, onto an entry
		{"3.1.0/string/title/secondRef/component/secondOnEntry", ""},                            // secondRef writes no member
		{"3.1.0/string/minLength/none/component/secondOnEntry", ""},                             // no second
		{"3.1.0/string/none/targetType/component/secondOnEntry", ""},                            // no construct
		{"3.1.0/object/enum/oneOf/component/constructOnEntry", ""},                              // written by oneOf/enum/secondOnEntry
		{"3.1.0/object/enum~/oneOf/component/constructOnEntry",
			`{"allOf":[{"$ref":"#/components/schemas/T"},{"enum":[{"a":"y"}]}],"oneOf":[{"type":"object","properties":{"b":{"type":"string"}}},{"type":"object","properties":{"c":{"type":"string"}}}]}`},
		{"3.1.0/object/properties/enum/component/inlineConstructOnEntry",
			`{"type":"object","enum":[{"a":"x"}],"allOf":[{"properties":{"p":{"type":"string"}}}]}`},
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

// TestWrite_ATypeAdmittingNullCompilesWithoutTheNullablePolicy pins the
// options a case compiles under: a type admitting null turns the
// nullable-inference policy off, in every spelling, and nothing else does.
func TestWrite_ATypeAdmittingNullCompilesWithoutTheNullablePolicy(t *testing.T) {
	casesValue, ok := New().(cases)
	require.True(t, ok)
	for _, s := range []string{"inline", "beside", "wrap", "entry", "besideEntry"} {
		doc, ok := casesValue.Write(caseAt(t, casesValue, "3.1.0", "string", "minLength", "typeNull", "property", s))
		require.True(t, ok, s)
		assert.Equal(t, map[string]string{"nullable-inference": "false"}, doc.Options, s)
	}
	for _, names := range [][]string{
		{"3.1.0", "string", "minLength", "targetType", "property", "beside"},
		{"3.0.3", "string", "nullable", "none", "property", "beside"},
		{"3.0.3", "object", "nullable", "properties", "property", "entry"},
		{"3.1.0", "union", "type", "none", "property", "beside"},
	} {
		doc, ok := casesValue.Write(caseAt(t, casesValue, names...))
		require.True(t, ok, "%v", names)
		assert.Nil(t, doc.Options, "%v", names)
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package typeformat_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
)

// appliesTo is the kinds keyword constrains, its value written as JSON text.
func appliesTo(keyword, value string) typeformat.JSONInstanceKinds {
	if value == "" {
		return typeformat.InstanceKindsKeywordAppliesTo(keyword, nil)
	}
	return typeformat.InstanceKindsKeywordAppliesTo(keyword, jsontext.Value(value))
}

// TestInstanceKindsKeywordAppliesTo_EachSlotAppliesToItsKind holds a keyword
// of the number, text, array or object slot to that slot's kind, every
// keyword of one slot alike and no two slots sharing a kind, and any other
// keyword to every kind, which holds each slot's.
func TestInstanceKindsKeywordAppliesTo_EachSlotAppliesToItsKind(t *testing.T) {
	t.Parallel()
	slots := map[string][]string{
		"number": {"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf"},
		"text":   {"minLength", "maxLength", "pattern", "contentEncoding", "contentMediaType", "contentSchema"},
		"array":  {"items", "prefixItems", "contains", "minItems", "maxItems", "uniqueItems", "unevaluatedItems"},
		"object": {"properties", "patternProperties", "additionalProperties", "required", "minProperties", "maxProperties"},
	}
	every := appliesTo("title", "")
	kinds := map[string]typeformat.JSONInstanceKinds{}
	for slot, keywords := range slots {
		kinds[slot] = appliesTo(keywords[0], "")
		assert.NotZero(t, kinds[slot], slot)
		assert.Equal(t, kinds[slot], every&kinds[slot], "every kind holds the %s slot's", slot)
		for _, keyword := range keywords[1:] {
			assert.Equal(t, kinds[slot], appliesTo(keyword, ""), "%s applies as %s does", keyword, keywords[0])
		}
	}
	for first, firstKinds := range kinds {
		for second, secondKinds := range kinds {
			if first != second {
				assert.Zero(t, firstKinds&secondKinds, "%s and %s share no kind", first, second)
			}
		}
	}
	for _, keyword := range []string{"description", "const", "enum", "type", "oneOf", "not", "$ref", "unknownKeyword"} {
		assert.Equal(t, every, appliesTo(keyword, ""), keyword)
	}
	all := kinds["number"] | kinds["text"] | kinds["array"] | kinds["object"]
	assert.NotZero(t, every&^all, "every kind holds more than the four slots': a boolean and null")
}

// TestInstanceKindsKeywordAppliesTo_AFormatAppliesToItsRowsKinds holds a format
// to the JSON types of the rows listing its value, text too where an integer
// or number row lists it, as a number may be written as text, and to every
// kind where no row lists it or the value is no string.
func TestInstanceKindsKeywordAppliesTo_AFormatAppliesToItsRowsKinds(t *testing.T) {
	t.Parallel()
	text, number := appliesTo("minLength", ""), appliesTo("minimum", "")
	every := appliesTo("title", "")
	for _, format := range []string{`"date-time"`, `"uuid"`, `"date"`, `"binary"`, `"byte"`, `"http-date"`} {
		assert.Equal(t, text, appliesTo("format", format), format)
	}
	integral := appliesTo("format", `"int64"`)
	assert.Equal(t, integral, appliesTo("format", `"unixtime"`), "integer, number and text rows")
	assert.Equal(t, text, integral&text, "a number written as text")
	assert.Equal(t, number, integral&number)
	float := appliesTo("format", `"float"`)
	assert.Equal(t, text, float&text, "a number written as text")
	assert.Equal(t, integral, integral|float, "a number row alone lists float")
	assert.NotEqual(t, integral, float, "no integer row lists float")
	for _, format := range []string{`"email"`, `"x-custom"`} {
		assert.Equal(t, every, appliesTo("format", format), "%s: no row lists it", format)
	}
	assert.Equal(t, every, appliesTo("format", "1"), "a format written as no string names no row")
}

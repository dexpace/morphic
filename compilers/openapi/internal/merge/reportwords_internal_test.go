// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestTypeNamed_NamesATypeAsItsAuthorWroteIt pins how a report names a type:
// by the name its source gives it, quoted; a primitive by its kind; an alias
// by what its chain ends in; any other anonymous type, or one whose source
// gives no name, by its kind in words; and one the registry does not hold as
// a type, never by an ID.
func TestTypeNamed_NamesATypeAsItsAuthorWroteIt(t *testing.T) {
	t.Parallel()
	anonymous := ir.TypeCommon{Anonymous: true}
	reg := ir.TypeRegistry{
		"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
		"type/pet":              &ir.Model{ID: "type/pet", Name: ir.Naming{Source: "Pet"}},
		"type/unnamed":          &ir.Model{ID: "type/unnamed"},
		"type/object":           &ir.Model{TypeCommon: anonymous},
		"type/map":              &ir.MapT{TypeCommon: anonymous},
		"type/list":             &ir.List{TypeCommon: anonymous},
		"type/tuple":            &ir.Tuple{TypeCommon: anonymous},
		"type/union":            &ir.Union{TypeCommon: anonymous},
		"type/enum":             &ir.Enum{TypeCommon: anonymous},
		"type/literal":          &ir.Literal{TypeCommon: anonymous},
		"type/external":         &ir.External{TypeCommon: anonymous},
		"type/any":              &ir.Any{TypeCommon: anonymous},
		"type/opaque":           &ir.Scalar{TypeCommon: anonymous},
		"type/to-pet":           &ir.Scalar{ID: "type/to-pet", Anonymous: true, Base: &ir.TypeRef{Target: "type/pet"}},
		"type/short":            &ir.Scalar{ID: "type/short", Anonymous: true, Base: &ir.TypeRef{Target: "type/primitive/string"}},
		"type/to-list":          &ir.Scalar{ID: "type/to-list", Anonymous: true, Base: &ir.TypeRef{Target: "type/list"}},
	}
	stubbed, _ := stubMerger(reg)
	for id, want := range map[ir.TypeID]string{
		"type/primitive/string": "string",
		"type/pet":              `"Pet"`,
		"type/unnamed":          "an object",
		"type/object":           "an object",
		"type/map":              "a map",
		"type/list":             "a list",
		"type/tuple":            "a tuple",
		"type/union":            "a union",
		"type/enum":             "an enum",
		"type/literal":          "a constant",
		"type/external":         "an external type",
		"type/any":              "any value",
		"type/opaque":           "a scalar",
		"type/to-pet":           `"Pet"`,
		"type/short":            "string",
		"type/to-list":          "a list",
		"type/missing":          "a type",
	} {
		assert.Equal(t, want, typeNamed(stubbed.registryReader(), id), "%s", id)
	}
}

// TestPlaceName_NamesADocumentsRootByTheDocument pins how a report names a
// place: by its pointer where it is in the report's document or in none the
// sources list, followed by its document's name where it is in another, and a
// document's root, which the empty pointer names, by that name alone, or as
// the document root in the report's own.
func TestPlaceName_NamesADocumentsRootByTheDocument(t *testing.T) {
	t.Parallel()
	sources := []ir.SourceInfo{{Path: "root.yaml"}, {Path: "pet.yaml"}}
	for _, tc := range []struct {
		place ir.Provenance
		want  string
	}{
		{ir.Provenance{Source: 0, Pointer: "/components/schemas/B"}, "/components/schemas/B"},
		{ir.Provenance{Source: 1, Pointer: "/components/schemas/B"}, "/components/schemas/B in pet.yaml"},
		{ir.Provenance{Source: 0}, "the document root"},
		{ir.Provenance{Source: 1}, "pet.yaml"},
		{ir.Provenance{Source: 5, Pointer: "/B"}, "/B"},
		{ir.Provenance{Source: ir.NoSource}, "the document root"},
	} {
		assert.Equal(t, tc.want, placeName(sources, tc.place, 0), "%+v", tc.place)
	}
}

// TestFormatScalarValue_FormatsScalarsAndRefusesOthers pins FormatScalarValue:
// strings, symbols, numbers, booleans, and null format concisely with ok true,
// and non-scalar kinds return empty with ok false.
func TestFormatScalarValue_FormatsScalarsAndRefusesOthers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		value ir.Value
		want  string
		ok    bool
	}{
		{"string", ir.Value{Kind: ir.ValueString, String: "abc"}, `"abc"`, true},
		{"symbol", ir.Value{Kind: ir.ValueSymbol, String: "sym"}, `"sym"`, true},
		{"number", ir.Value{Kind: ir.ValueNumber, Number: "42"}, "42", true},
		{"bool", ir.Value{Kind: ir.ValueBool, Bool: true}, "true", true},
		{"null", ir.Value{Kind: ir.ValueNull}, "null", true},
		{"list", ir.Value{Kind: ir.ValueList}, "", false},
		{"object", ir.Value{Kind: ir.ValueObject}, "", false},
	} {
		got, ok := FormatScalarValue(tc.value)
		assert.Equal(t, tc.ok, ok, tc.name)
		assert.Equal(t, tc.want, got, tc.name)
	}
}

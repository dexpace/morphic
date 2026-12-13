// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestValidate_AnEnumsBoundsAreRead holds pass.Validate to the bounds an Enum
// holds (GitHub #2004): a default an open enum does not list is judged by its
// kind and against the enum's bounds, refused only past them or of another
// kind; a closed enum refuses one it does not list, within its bounds or not,
// and a listed value past its bounds, as the IR's admission reader does; a
// flags enum's unlisted value is not judged; and an enum whose own bounds
// cross admits no value, closed or open.
func TestValidate_AnEnumsBoundsAreRead(t *testing.T) {
	t.Parallel()
	members := []ir.EnumMember{{ID: "enum-member/a", Value: *text("a")}, {ID: "enum-member/bb", Value: *text("bb")}}
	enumOf := func(id ir.TypeID, closed bool, constraints *ir.Constraints) *ir.Enum {
		return &ir.Enum{ID: id, ValueType: ir.PrimitiveString, Closed: closed, Members: members, Constraints: constraints, Provenance: provAt(string(id))}
	}
	upToFour := lengths(0, 4)
	at := func(value *ir.Value, target ir.TypeID) *ir.Document {
		doc := modelOf(property("property/a/c", ir.TypeRef{Target: target}, defaulted(value)))
		flags := enumOf("type/flags", false, nil)
		flags.Flags = true
		for _, typeDef := range []ir.TypeDef{
			enumOf("type/open", false, upToFour), enumOf("type/bare", false, nil), enumOf("type/closed", true, upToFour),
			enumOf("type/tight", true, lengths(0, 1)), flags,
		} {
			doc.Types[typeDef.Common().ID] = typeDef
		}
		return doc
	}
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		// words are words of the one finding the default draws, or "" for none.
		words string
	}{
		{"a listed value of an open enum", at(text("bb"), "type/open"), ""},
		{"an unlisted value within an open enum's bounds", at(text("ccc"), "type/open"), ""},
		{"an unlisted value past an open enum's bounds", at(text("ccccc"), "type/open"), "default lies outside the bounds declared for it"},
		{"an unlisted value of an open enum with no bounds", at(text("anything"), "type/bare"), ""},
		{"a value of another kind for an open enum", at(number("1"), "type/open"), "default is a number"},
		{"an unlisted value within a closed enum's bounds", at(text("ccc"), "type/closed"), "default is not a member of enum type/closed"},
		{"a listed value past the enum's bounds", at(text("bb"), "type/tight"), "default lies outside the bounds declared for it"},
		{"an unlisted value of a flags enum, which may combine members", at(text("a|bb"), "type/flags"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := found(t, tc.doc, defaultCode)
			if tc.words == "" {
				assert.Empty(t, got)
				return
			}
			if assert.Len(t, got, 1) {
				assert.Equal(t, "property/a/c", got[0].node)
				assert.Contains(t, got[0].message, tc.words)
			}
		})
	}

	nullable := modelOf(property("property/a/n", ir.TypeRef{Target: "type/closed", Nullable: true}, defaulted(null())))
	nullable.Types["type/closed"] = enumOf("type/closed", true, upToFour)
	assert.Empty(t, found(t, nullable, defaultCode), "a null the reference admits is no value the enum judges")

	crossed := &ir.Constraints{MinLength: new(int64(3)), MaxLength: new(int64(1))}
	for _, closed := range []bool{false, true} {
		doc := valueDoc()
		doc.Types["type/x"] = enumOf("type/x", closed, crossed)
		assert.Empty(t, cmp.Diff([]finding{{"type/x", "bounds admit no string: none has at least 3 characters and at most 1"}},
			found(t, doc, "pass/bounds-admit-no-value"), cmp.AllowUnexported(finding{})), "closed: %t (-want +got)", closed)
	}
}

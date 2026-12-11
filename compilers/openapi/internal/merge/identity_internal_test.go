// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// declaredIn returns a declaration of string type at each pointer.
func declaredIn(pointers ...jsontext.Pointer) []declaration {
	decls := make([]declaration, 0, len(pointers))
	for _, pointer := range pointers {
		decls = append(decls, declaration{property: ir.Property{
			ID: ir.PropertyID("property/test" + pointer), WireName: "p", Provenance: ptrAt(pointer), Type: ir.TypeRef{Target: "type/primitive/string"},
		}, source: written(`{}`)})
	}
	return decls
}

// TestFieldSpan_NamesEachSetOfDeclarations pins the one key that tells two folds
// apart: the narrowest schema holding every declaration, then
// allOf/properties and the name, which no schema is written at. A model and a
// wrapper it flattens hold different sets in different schemas, so their keys
// differ, and the key is a function of the set, so no order of the
// declarations moves it. It reads tokens, so an index that prefixes another is
// no ancestor, and a property named allOf is no allOf.
func TestFieldSpan_NamesEachSetOfDeclarations(t *testing.T) {
	t.Parallel()
	const (
		a  = "/s/allOf/0/properties/p"
		b  = "/s/allOf/1/properties/p"
		in = "/s/allOf/0/allOf/0/properties/p"
		on = "/s/allOf/0/allOf/1/properties/p"
		x  = "/s/allOf/1/allOf/0/properties/p"
		y  = "/s/allOf/1/allOf/1/properties/p"
	)
	for _, tc := range []struct {
		name   string
		decls  []jsontext.Pointer
		schema jsontext.Pointer
	}{
		{"two entries", []jsontext.Pointer{a, b}, "/s"},
		{"an entry and the schema's own", []jsontext.Pointer{a, "/s/properties/p"}, "/s"},
		{"two entries of a wrapper", []jsontext.Pointer{in, on}, "/s/allOf/0"},
		{"that wrapper, then a later entry", []jsontext.Pointer{in, on, b}, "/s"},
		{"an entry, then a wrapper", []jsontext.Pointer{a, x, y}, "/s"},
		{"that wrapper alone", []jsontext.Pointer{x, y}, "/s/allOf/1"},
		{"two wrappers", []jsontext.Pointer{in, on, x, y}, "/s"},
		{"a wrapper's own beside its entry", []jsontext.Pointer{in, "/s/allOf/0/properties/p"}, "/s/allOf/0"},
		{"an index prefixing another", []jsontext.Pointer{"/s/allOf/1/properties/p", "/s/allOf/10/properties/p"}, "/s"},
		{
			"a schema under a property named allOf",
			[]jsontext.Pointer{"/s/properties/allOf/allOf/0/properties/p", "/s/properties/allOf/allOf/1/properties/p"},
			"/s/properties/allOf",
		},
		{"a declaration inside what the first spans", []jsontext.Pointer{"/s/properties/p", a}, "/s"},
	} {
		reversed := slices.Clone(tc.decls)
		slices.Reverse(reversed)
		for _, decls := range [][]jsontext.Pointer{tc.decls, reversed} {
			schema, key := fieldSpan(declaredIn(decls...))
			assert.Equal(t, tc.schema, schema, tc.name)
			assert.Equal(t, tc.schema+"/allOf/properties/p", key, tc.name)
		}
	}
}

// TestFold_AFieldAnotherModelCarriesTakesAnIdentityOfItsOwn pins when a field
// leaves its declarations' identity: where a node inside the schema holding
// every declaration holds the one it would keep, since that model's field is a
// different one. A node at that schema, or above it, folds these same
// declarations, so it is this one field. The minted identity is keyed on that
// schema, which no order moves; a kept one is the declaration whose pointer,
// allOf indices erased, is shortest, then least erased, then least as written.
func TestFold_AFieldAnotherModelCarriesTakesAnIdentityOfItsOwn(t *testing.T) {
	t.Parallel()
	const (
		first      = "/s/allOf/0/allOf/0/properties/p"
		next       = "/s/allOf/0/allOf/1/properties/p"
		later      = "/s/allOf/1/properties/p"
		key        = "/s/allOf/properties/p"
		wrapperKey = "/s/allOf/0/allOf/properties/p"
	)
	for _, tc := range []struct {
		name    string
		decls   []jsontext.Pointer
		nodes   []jsontext.Pointer
		id      ir.PropertyID
		pointer jsontext.Pointer
	}{
		{"no other node", []jsontext.Pointer{first, later}, nil, "property/test" + later, later},
		{"the same, written in the other order", []jsontext.Pointer{later, first}, nil, "property/test" + later, later},
		{"the entry holding the chosen one", []jsontext.Pointer{first, later}, []jsontext.Pointer{"/s/allOf/1"}, mintedProperty(key), key},
		{"an entry holding the other", []jsontext.Pointer{first, later}, []jsontext.Pointer{"/s/allOf/0/allOf/0"}, "property/test" + later, later},
		{"a wrapper around the other", []jsontext.Pointer{first, later}, []jsontext.Pointer{"/s/allOf/0"}, "property/test" + later, later},
		{"the schema holding every declaration", []jsontext.Pointer{first, later}, []jsontext.Pointer{"/s"}, "property/test" + later, later},
		{"a wrapper holding every declaration", []jsontext.Pointer{first, next}, []jsontext.Pointer{"/s/allOf/0"}, "property/test" + first, first},
		{"the same, written in the other order", []jsontext.Pointer{next, first}, []jsontext.Pointer{"/s/allOf/0"}, "property/test" + first, first},
		{"an entry inside that wrapper holding the chosen one", []jsontext.Pointer{first, next}, []jsontext.Pointer{"/s/allOf/0/allOf/0"}, mintedProperty(wrapperKey), wrapperKey},
	} {
		stubbed, _ := stubMerger(map[ir.TypeID]ir.TypeDef{"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString}})
		stubbed.walk.interned = tc.nodes

		got := stubbed.fold(declaredIn(tc.decls...))

		assert.Equal(t, tc.pointer, got.Provenance.Pointer, tc.name)
		assert.Equal(t, tc.id, got.ID, tc.name)
	}
}

// TestPropertyIndex_ADiscriminatorFollowsItsFieldToANewIdentity pins the one
// reference the walk takes off a field before it folds: a model's discriminator
// keeps naming the property, and one naming another field is left alone.
func TestPropertyIndex_ADiscriminatorFollowsItsFieldToANewIdentity(t *testing.T) {
	t.Parallel()
	const first, later = "/s/allOf/0/properties/p", "/s/allOf/1/properties/p"
	for _, tc := range []struct {
		name  string
		names ir.PropertyID
		want  ir.PropertyID
	}{
		{"the folded field", "property/test" + first, mintedProperty("/s/allOf/properties/p")},
		{"another field", "property/test/other", "property/test/other"},
	} {
		stubbed, _ := stubMerger(map[ir.TypeID]ir.TypeDef{"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString}})
		stubbed.walk.interned = []jsontext.Pointer{"/s/allOf/0"}
		model := &ir.Model{Discriminator: &ir.Discriminator{Property: tc.names}}
		idx, settle := indexOver(model, stubbed)
		for _, declaration := range declaredIn(first, later) {
			idx.MergeProperty(declaration.property, declaration.source, declaration.secretBy)
		}

		settle()

		assert.Equal(t, tc.want, model.Discriminator.Property, tc.name)
	}
}

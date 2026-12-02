// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestVariantNameRoute_ReadsANameBesideAnEmptyMappingAlone holds the one rule
// validation and the verifier read a variant's name route by: a union whose
// discriminator's Mapping is empty, nil or not, routes a variant by its
// type's source name, and nothing routes by name beside a Mapping holding an
// entry, on a union with no discriminator, or to a type that is missing or
// carries no name.
func TestVariantNameRoute_ReadsANameBesideAnEmptyMappingAlone(t *testing.T) {
	t.Parallel()
	named := &ir.Model{ID: "type/cat", Name: ir.Naming{Source: "Cat", Canonical: "cat"}}
	tagged := func(mapping map[string]ir.TypeID) *ir.Union {
		return &ir.Union{ID: "type/u", Discriminator: &ir.Discriminator{PropertyName: "kind", Mapping: mapping}}
	}
	var missing *ir.Model
	for _, c := range []struct {
		name    string
		union   *ir.Union
		typeDef ir.TypeDef
		want    string
	}{
		{"a named type beside a nil mapping", tagged(nil), named, "Cat"},
		{"a named type beside an empty mapping", tagged(map[string]ir.TypeID{}), named, "Cat"},
		{"a named type beside a mapping holding an entry", tagged(map[string]ir.TypeID{"c": "type/cat"}), named, ""},
		{"a type with no name", tagged(nil), &ir.Model{ID: "type/anonymous"}, ""},
		{"a type the registry does not hold", tagged(nil), nil, ""},
		{"a typed nil", tagged(nil), missing, ""},
		{"a union with no discriminator", &ir.Union{ID: "type/u"}, named, ""},
		{"no union", nil, named, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			name, byName := ir.VariantNameRoute(c.union, c.typeDef)
			assert.Equal(t, c.want, name)
			assert.Equal(t, c.want != "", byName)
		})
	}
}

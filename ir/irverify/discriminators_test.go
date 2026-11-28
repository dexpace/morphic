// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// codeRouteRepeated is the code of a tag one discriminator routes by two
// spellings.
const codeRouteRepeated = "ir/discriminator-route-repeated"

// TestVerify_ARouteSpeltTwiceIsAViolation holds a union's discriminator to one
// spelling of each tag's route. A decoder routes by Mapping, or by a variant's
// type name where Mapping is empty, then by DecodeOnlyRoutes, so a tag either
// of the first already routes makes its decode-only route a second spelling.
// unionOf's variants name types whose name is "Leaf".
func TestVerify_ARouteSpeltTwiceIsAViolation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		mapping    map[string]ir.TypeID
		decodeOnly map[string]ir.TypeID
		repeated   []string // the keys reported, in order
	}{
		{name: "disjoint keys", mapping: map[string]ir.TypeID{"cat": "type/x/Leaf"}, decodeOnly: map[string]ir.TypeID{"Cat": "type/x/Leaf"}},
		{name: "a key beside no mapping naming no variant's type", decodeOnly: map[string]ir.TypeID{"Cat": "type/x/Leaf"}},
		{name: "a key in both", mapping: map[string]ir.TypeID{"cat": "type/x/Leaf"}, decodeOnly: map[string]ir.TypeID{"cat": "type/x/Leaf"}, repeated: []string{"cat"}},
		{
			name:       "two keys in both, one apart",
			mapping:    map[string]ir.TypeID{"a": "type/x/Leaf", "b": "type/x/Leaf", "c": "type/x/Leaf"},
			decodeOnly: map[string]ir.TypeID{"a": "type/x/Leaf", "b": "type/x/Leaf", "d": "type/x/Leaf"},
			repeated:   []string{"a", "b"},
		},
		{name: "a variant's type name beside no mapping", decodeOnly: map[string]ir.TypeID{"Leaf": "type/x/Leaf"}, repeated: []string{"Leaf"}},
		{name: "a variant's type name beside an empty mapping", mapping: map[string]ir.TypeID{}, decodeOnly: map[string]ir.TypeID{"Leaf": "type/x/Leaf"}, repeated: []string{"Leaf"}},
		{name: "a variant's type name routed elsewhere", decodeOnly: map[string]ir.TypeID{"Leaf": "type/x/U"}, repeated: []string{"Leaf"}},
		{name: "a variant's type name beside a mapping keying others", mapping: map[string]ir.TypeID{"cat": "type/x/Leaf"}, decodeOnly: map[string]ir.TypeID{"Leaf": "type/x/Leaf"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := unionOf("type/x/Leaf")
			union, ok := doc.Types["type/x/U"].(*ir.Union)
			require.True(t, ok)
			union.WireTagged = true
			union.Discriminator = &ir.Discriminator{PropertyName: "kind", Mapping: tc.mapping, DecodeOnlyRoutes: tc.decodeOnly}

			got := unionViolations(t, doc, codeRouteRepeated)

			require.Len(t, got, len(tc.repeated), "one violation for each tag spelt twice")
			for i, key := range tc.repeated {
				assert.Equal(t, "types[type/x/U].Discriminator.DecodeOnlyRoutes["+key+"]", got[i].Path, "the violation locates the second spelling")
				assert.Contains(t, got[i].Message, `"`+key+`"`)
			}
		})
	}
}

// TestVerify_AVariantWhoseTypeIsUnnamedOrMissingRoutesNoName holds the
// type-name reading to the names a decoder can route by: a variant whose type
// has no name, or names no type of the registry, routes no tag, so the empty
// key and the key spelling the missing type's ID are each a route of their own.
func TestVerify_AVariantWhoseTypeIsUnnamedOrMissingRoutesNoName(t *testing.T) {
	t.Parallel()
	doc := unionOf("type/x/Leaf")
	union, ok := doc.Types["type/x/U"].(*ir.Union)
	require.True(t, ok)
	doc.Types["type/x/Leaf"].Common().Name = ir.Naming{}
	union.Variants = append(union.Variants, ir.Variant{Type: ir.TypeRef{Target: "type/x/Missing"}})
	union.WireTagged = true
	union.Discriminator = &ir.Discriminator{PropertyName: "kind", DecodeOnlyRoutes: map[string]ir.TypeID{
		"": "type/x/Leaf", "type/x/Missing": "type/x/Leaf", "Missing": "type/x/Leaf",
	}}

	assert.Empty(t, unionViolations(t, doc, codeRouteRepeated))
}

// TestVerify_AModelDiscriminatorsRoutesAreHeldToo holds a model's
// discriminator to one spelling of each tag too: a key both maps hold. A
// hierarchy routes by its subtypes' DiscriminatorValue, never by a type name,
// so beside no mapping a key spelling one is a route of its own.
func TestVerify_AModelDiscriminatorsRoutesAreHeldToo(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		mapping  map[string]ir.TypeID
		repeated bool
	}{
		{name: "a key in both", mapping: map[string]ir.TypeID{"Leaf": "type/x/Leaf"}, repeated: true},
		{name: "a type name beside no mapping"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := closedDoc(&ir.Model{
				ID:   "type/x/Base",
				Name: named("Base"),
				Discriminator: &ir.Discriminator{
					Property:         "property/x/Base/kind",
					Mapping:          tc.mapping,
					DecodeOnlyRoutes: map[string]ir.TypeID{"Leaf": "type/x/Leaf"},
				},
			})

			got := unionViolations(t, doc, codeRouteRepeated)

			if !tc.repeated {
				assert.Empty(t, got)
				return
			}
			require.Len(t, got, 1)
			assert.Equal(t, "types[type/x/Base].Discriminator.DecodeOnlyRoutes[Leaf]", got[0].Path)
		})
	}
}

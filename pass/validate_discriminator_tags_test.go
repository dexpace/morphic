// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// The types the hand-built tag cases share beside validDoc's.
const (
	integerType ir.TypeID = "type/primitive/integer"
	uuidType    ir.TypeID = "type/primitive/uuid"
)

// taggedUnion is validDoc holding the union type/u, which tags its variants by
// the property kind, inline, and routes each variant of the variants list
// under the key of its ID, beside the types listed.
func taggedUnion(types []ir.TypeDef, variants ...ir.TypeID) *ir.Document {
	doc := validDoc()
	doc.Types[integerType] = &ir.Primitive{ID: integerType, PrimitiveKind: ir.PrimitiveInteger}
	doc.Types[uuidType] = &ir.Primitive{ID: uuidType, PrimitiveKind: ir.PrimitiveUUID}
	for _, typeDef := range types {
		doc.Types[typeDef.Common().ID] = typeDef
	}
	union := &ir.Union{ID: "type/u", Exclusive: true, WireTagged: true, Closed: true,
		Discriminator: &ir.Discriminator{PropertyName: "kind", Mapping: map[string]ir.TypeID{}}}
	for _, id := range variants {
		union.Variants = append(union.Variants, ir.Variant{Type: ir.TypeRef{Target: id}})
		union.Discriminator.Mapping[string(id)] = id
	}
	doc.Types[union.ID] = union
	return doc
}

// catchAllOf is a reference to target, as a catch-all's value or key types.
func catchAllOf(target ir.TypeID) *ir.TypeRef { return &ir.TypeRef{Target: target} }

// TestValidate_AVariantsClosureIsReadAsItsCatchAllsTypesSay holds the
// variant-refuses-tag warning to the closure as docs/ir/models.md#catch-alls
// reads it, past the compiled cases of GitHub #1807: a catch-all is judged by
// its key type against the tag's name and by its value type against the tags
// routing to the variant, a pattern might match the name, and a closure after
// composition leaves a member a composed union or catch-all may evaluate.
func TestValidate_AVariantsClosureIsReadAsItsCatchAllsTypesSay(t *testing.T) {
	t.Parallel()
	stringOf := func(text string) ir.Value { return ir.Value{Kind: ir.ValueString, String: text} }
	for _, c := range []struct {
		name   string
		doc    func() *ir.Document
		warned bool
	}{
		{"a map whose key type refuses the tag's name", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.MapT{ID: "type/v", Key: catchAllOf(uuidType), Value: ir.TypeRef{Target: "type/primitive/string"}}}, "type/v")
		}, true},
		{"a map whose key and value types admit the tag", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.MapT{ID: "type/v", Value: ir.TypeRef{Target: "type/primitive/string"}}}, "type/v")
		}, false},
		{"a closed model whose catch-all writes a pattern", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", Additional: ir.AdditionalClosed,
				AdditionalProperties: &ir.AdditionalProperties{Patterns: []ir.PatternProperties{{Pattern: "^x", Value: ir.TypeRef{Target: integerType}}}}}}, "type/v")
		}, false},
		{"a catch-all refusing every tag routing to the variant", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", AdditionalProperties: &ir.AdditionalProperties{Value: catchAllOf("type/one")}},
				&ir.Literal{ID: "type/one", Value: stringOf("one"), ValueType: ir.PrimitiveString}}, "type/v")
		}, true},
		{"a catch-all admitting one tag routing to the variant", func() *ir.Document {
			doc := taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", AdditionalProperties: &ir.AdditionalProperties{Value: catchAllOf("type/one")}},
				&ir.Literal{ID: "type/one", Value: stringOf("one"), ValueType: ir.PrimitiveString}}, "type/v")
			doc.Types["type/u"].(*ir.Union).Discriminator.DecodeOnlyRoutes = map[string]ir.TypeID{"one": "type/v"}
			return doc
		}, false},
		{"a catch-all refusing every tag of the variant the default routes to", func() *ir.Document {
			doc := taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", AdditionalProperties: &ir.AdditionalProperties{Value: catchAllOf(integerType)}}}, "type/v")
			doc.Types["type/u"].(*ir.Union).Discriminator.Default = "type/v"
			return doc
		}, false},
		{"a catch-all beside an empty mapping, routing a nameless variant by no tag", func() *ir.Document {
			doc := taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", AdditionalProperties: &ir.AdditionalProperties{Value: catchAllOf(integerType)}}}, "type/v")
			doc.Types["type/u"].(*ir.Union).Discriminator.Mapping = nil
			return doc
		}, false},
		{"a catch-all beside an empty mapping, refusing the variant's type name", func() *ir.Document {
			doc := taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", Name: ir.Naming{Source: "V"},
				AdditionalProperties: &ir.AdditionalProperties{Value: catchAllOf(integerType)}}}, "type/v")
			doc.Types["type/u"].(*ir.Union).Discriminator.Mapping = nil
			return doc
		}, true},
		{"closed after composing a union", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", Additional: ir.AdditionalClosedAfterComposition,
				Mixins: []ir.TypeRef{{Target: "type/either"}}},
				&ir.Union{ID: "type/either", Closed: true, Variants: []ir.Variant{{Type: ir.TypeRef{Target: "type/m"}}}}}, "type/v")
		}, false},
		{"closed after composing a model that evaluates nothing", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", Additional: ir.AdditionalClosedAfterComposition,
				Base: &ir.TypeRef{Target: "type/m"}}}, "type/v")
		}, true},
		{"closed after composing a map, which evaluates every member", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", Additional: ir.AdditionalClosedAfterComposition,
				Base: &ir.TypeRef{Target: "type/strings"}}, &ir.MapT{ID: "type/strings", Value: ir.TypeRef{Target: "type/primitive/string"}}}, "type/v")
		}, false},
		{"closed, holding the tag through what it implements", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", Additional: ir.AdditionalClosed, Implements: []ir.TypeRef{{Target: "type/i"}}},
				&ir.Model{ID: "type/i", Abstract: true, Properties: []ir.Property{{ID: "property/i/kind", WireName: "kind",
					Type: ir.TypeRef{Target: "type/primitive/string"}}}}}, "type/v")
		}, false},
		{"closed, reached through an alias scalar", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/closed", Additional: ir.AdditionalClosed},
				&ir.Scalar{ID: "type/v", Base: &ir.TypeRef{Target: "type/closed"}}}, "type/v")
		}, true},
		{"composing types the registry holds as nil, before a closed one", func() *ir.Document {
			doc := taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", Base: &ir.TypeRef{Target: "type/gone"},
				Mixins: []ir.TypeRef{{Target: "type/void"}, {Target: "type/closed"}}},
				&ir.Model{ID: "type/closed", Additional: ir.AdditionalClosed}}, "type/v")
			doc.Types["type/gone"], doc.Types["type/void"] = (*ir.Model)(nil), (*ir.MapT)(nil)
			return doc
		}, true},
		{"composing one closed model twice, along a cycle", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", Base: &ir.TypeRef{Target: "type/closed"},
				Mixins: []ir.TypeRef{{Target: "type/closed"}}},
				&ir.Model{ID: "type/closed", Additional: ir.AdditionalClosed, Base: &ir.TypeRef{Target: "type/v"}}}, "type/v")
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			found := withCode(validated(t, c.doc()), refusesTag)
			if !c.warned {
				assert.Empty(t, found)
				return
			}
			require.Len(t, found, 1)
			assert.Equal(t, "type/u", found[0].Provenance.Node, "at the union holding the discriminator")
			assert.Contains(t, found[0].Message, "variant type/v ", "naming the variant")
		})
	}
}

// TestValidate_AVariantRefusingItsTagIsWarnedOnceWhereverItIsListed holds the
// warning to one per type a union lists, and to none where the tag rides in an
// envelope, whose value no closure of the variant reads.
func TestValidate_AVariantRefusingItsTagIsWarnedOnceWhereverItIsListed(t *testing.T) {
	t.Parallel()
	closed := []ir.TypeDef{&ir.Model{ID: "type/v", Additional: ir.AdditionalClosed}}
	twice := taggedUnion(closed, "type/v", "type/v")
	assert.Len(t, withCode(validated(t, twice), refusesTag), 1, "a type listed twice")

	inTwoUnions := taggedUnion(closed, "type/v")
	second := *inTwoUnions.Types["type/u"].(*ir.Union)
	second.ID = "type/u2"
	inTwoUnions.Types[second.ID] = &second
	found := withCode(validated(t, inTwoUnions), refusesTag)
	require.Len(t, found, 2, "a type two unions list, its flattening read once")
	assert.Equal(t, []string{"type/u", "type/u2"}, []string{found[0].Provenance.Node, found[1].Provenance.Node})

	enveloped := taggedUnion(closed, "type/v")
	enveloped.Types["type/u"].(*ir.Union).Discriminator.Envelope = "object"
	assert.Empty(t, withCode(validated(t, enveloped), refusesTag), "a tag in an envelope")
}

// TestValidate_AnUnroutedVariantIsReportedOnceAndNullAloneIsReadExactly holds
// the unrouted-variant info to one per type a union lists, and its exception
// to a variant admitting null and nothing else: a nullable reference to an
// enum with a member, or a reference to the empty enum that is not nullable,
// carries a tag.
func TestValidate_AnUnroutedVariantIsReportedOnceAndNullAloneIsReadExactly(t *testing.T) {
	t.Parallel()
	twice := routedUnion(nil, "")
	union := twice.Types["type/u"].(*ir.Union)
	union.Variants = append(union.Variants, union.Variants[1])
	assert.Len(t, withCode(validated(t, twice), unroutedVariant), 1, "a type listed twice")

	for name, enum := range map[string]struct {
		members  []ir.EnumMember
		nullable bool
	}{
		"a nullable reference to an enum with a member": {members: []ir.EnumMember{{ID: "enum-member/y/a", Value: ir.Value{Kind: ir.ValueString, String: "a"}}}, nullable: true},
		"a reference to the empty enum":                 {},
	} {
		doc := routedUnion(nil, "")
		doc.Types["type/y"] = &ir.Enum{ID: "type/y", ValueType: ir.PrimitiveString, Closed: true, Members: enum.members}
		doc.Types["type/u"].(*ir.Union).Variants[1].Type.Nullable = enum.nullable
		assert.Len(t, withCode(validated(t, doc), unroutedVariant), 1, name)
	}
}

// TestValidate_AnUnroutedSubtypeIsFoundAtAnyDepth holds the unrouted-variant
// info on a hierarchy to every model below the base along ir.Supertypes: a
// grandchild, one below an alias of an alias of a subtype, and one conforming through
// Implements, each reported in ID order, while a cycle leading back to the base
// leaves the base, which is no subtype of itself here, unreported.
func TestValidate_AnUnroutedSubtypeIsFoundAtAnyDepth(t *testing.T) {
	t.Parallel()
	doc := routedHierarchy()
	doc.Types["type/b"] = &ir.Model{ID: "type/b", Base: &ir.TypeRef{Target: "type/a/alias/alias"}}
	doc.Types["type/a/alias/alias"] = &ir.Scalar{ID: "type/a/alias/alias", Base: &ir.TypeRef{Target: "type/a/alias"}}
	doc.Types["type/a/alias"] = &ir.Scalar{ID: "type/a/alias", Base: &ir.TypeRef{Target: "type/a"}}
	doc.Types["type/c"] = &ir.Model{ID: "type/c", Base: &ir.TypeRef{Target: "type/b"}}
	doc.Types["type/d"] = &ir.Model{ID: "type/d", Implements: []ir.TypeRef{{Target: "type/base"}}}
	doc.Types["type/base"].(*ir.Model).Base = &ir.TypeRef{Target: "type/c"}

	found := withCode(validated(t, doc), unroutedVariant)
	named := make([]string, 0, len(found))
	for _, diagnostic := range found {
		assert.Equal(t, "type/base", diagnostic.Provenance.Node, "at the base holding the discriminator")
		named = append(named, strings.Fields(strings.SplitAfter(diagnostic.Message, "its subtype ")[1])[0])
	}
	assert.Equal(t, []string{"type/b:", "type/c:", "type/d:"}, named)
}

// unionsOfOneClosedVariant is n unions, each tagging by the property kind and
// listing one closed variant that composes a chain of n models, none of which
// declares the tag.
func unionsOfOneClosedVariant(count int) *ir.Document {
	types, bottom := chainedProperties(count)
	types["type/v"] = &ir.Model{ID: "type/v", Additional: ir.AdditionalClosed, Base: &ir.TypeRef{Target: bottom}}
	for i := range count {
		id := ir.TypeID(fmt.Sprintf("type/u%05d", i))
		types[id] = &ir.Union{ID: id, Exclusive: true, WireTagged: true, Closed: true,
			Variants:      []ir.Variant{{Type: ir.TypeRef{Target: "type/v"}}},
			Discriminator: &ir.Discriminator{PropertyName: "kind", Mapping: map[string]ir.TypeID{"v": "type/v"}}}
	}
	return &ir.Document{IRVersion: ir.IRVersion, Name: "t", Version: "1", Types: types}
}

// TestValidate_AVariantManyUnionsListIsFlattenedOnce holds the bytes the
// variant-refuses-tag check allocates to linear growth, as
// TestValidate_DiscriminatorRoutesCostLinearWork does for routes, where n
// unions list one variant whose composition is n models deep: its flattening
// is read once for the run, where reading it per union would grow with the
// square of n. It does not run in parallel, since the count is process-wide.
func TestValidate_AVariantManyUnionsListIsFlattenedOnce(t *testing.T) {
	var bytes [3]float64
	for k, n := range []int{250, 500, 1000} {
		_, bytes[k] = costAround(t, n, unionsOfOneClosedVariant, func(t *testing.T, size int, diags []ir.Diagnostic) {
			require.Len(t, withCode(diags, refusesTag), size, "each union must reach the variant's closure, or the sizes compare nothing")
		})
	}
	assert.LessOrEqual(t, bytes[2]-bytes[1], 2.5*(bytes[1]-bytes[0]), "bytes around 250, 500, 1000: %v", bytes)
}

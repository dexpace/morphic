// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes_test

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/passes"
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
	union := &ir.Union{
		ID: "type/u", Exclusive: true, WireTagged: true, Closed: true,
		Provenance:    ir.Provenance{Source: 1, Pointer: "/components/schemas/U"},
		Discriminator: &ir.Discriminator{PropertyName: "kind", Mapping: map[string]ir.TypeID{}},
	}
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
// discriminator-tag-not-admitted warning to the closure as docs/ir/models.md#catch-alls
// reads it, past the compiled cases of GitHub #1807: a catch-all is judged by
// its key type against the tag's name and by its value type against the tags
// routing to the variant, a pattern might match the name, and a closure after
// composition leaves a member a composed union, catch-all, or schema-bearing
// Unmodeled entry may evaluate.
func TestValidate_AVariantsClosureIsReadAsItsCatchAllsTypesSay(t *testing.T) {
	t.Parallel()
	stringOf := func(text string) ir.Value { return ir.Value{Kind: ir.ValueString, String: text} }
	for _, c := range []struct {
		name   string
		doc    func() *ir.Document
		warned bool
	}{
		{"a map whose key type refuses the tag's name", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Map{ID: "type/v", Key: catchAllOf(uuidType), Value: ir.TypeRef{Target: "type/primitive/string"}}}, "type/v")
		}, true},
		{"a map whose key and value types admit the tag", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Map{ID: "type/v", Value: ir.TypeRef{Target: "type/primitive/string"}}}, "type/v")
		}, false},
		{"a closed model whose catch-all writes a pattern", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosed,
				AdditionalProperties: &ir.AdditionalProperties{Patterns: []ir.PatternProperty{{Pattern: "^x", Value: ir.TypeRef{Target: integerType}}}}}}, "type/v")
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
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
				Mixins: []ir.TypeRef{{Target: "type/either"}}},
				&ir.Union{ID: "type/either", Closed: true, Variants: []ir.Variant{{Type: ir.TypeRef{Target: "type/m"}}}}}, "type/v")
		}, false},
		{"closed after composing a model that evaluates nothing", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
				Base: &ir.TypeRef{Target: "type/m"}}}, "type/v")
		}, true},
		{"closed after composition with validation-only Unmodeled entry (if-then-else)", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{
				ID: "type/v",
				Unmodeled: ir.Unmodeled{
					"openapi:if-then-else": {
						Reason: ir.ReasonValidationOnly,
						Value:  ir.RawValue(`{"if":{"required":["bark"]},"then":{"properties":{"kind":{"const":"dog"}}}}`),
					},
				},
				AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
			}}, "type/v")
		}, false},
		{"closed after composition composing a validation-only Unmodeled base model", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{
				&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Base: &ir.TypeRef{Target: "type/part"}},
				&ir.Model{
					ID:        "type/part",
					Unmodeled: ir.Unmodeled{"openapi:dependentSchemas": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{}`)}},
				},
			}, "type/v")
		}, false},
		{"closed after composition composing a degraded-lowering Unmodeled entry", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{
				&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Base: &ir.TypeRef{Target: "type/part"}},
				&ir.Model{
					ID:        "type/part",
					Unmodeled: ir.Unmodeled{"openapi:anyOf": {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`[]`)}},
				},
			}, "type/v")
		}, false},
		{"closed after composition with unimplemented Unmodeled entry still warns", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{
				ID:                       "type/v",
				Unmodeled:                ir.Unmodeled{"openapi:readOnly": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`true`)}},
				AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
			}}, "type/v")
		}, true},
		{"closed after composition composing an unimplemented Unmodeled base model still warns", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{
				&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Base: &ir.TypeRef{Target: "type/part"}},
				&ir.Model{
					ID:        "type/part",
					Unmodeled: ir.Unmodeled{"openapi:readOnly": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`true`)}},
				},
			}, "type/v")
		}, true},
		{"closed after composition with vendor extension Unmodeled entry still warns", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{
				ID:                       "type/v",
				Unmodeled:                ir.Unmodeled{"openapi:x-note": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`"hi"`)}},
				AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
			}}, "type/v")
		}, true},
		{"closed after composition composing a missing type still warns", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{
				ID:                       "type/v",
				AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
				Base:                     &ir.TypeRef{Target: "type/missing"},
			}}, "type/v")
		}, true},
		{"closed after composing a map, which evaluates every member", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
				Base: &ir.TypeRef{Target: "type/strings"}}, &ir.Map{ID: "type/strings", Value: ir.TypeRef{Target: "type/primitive/string"}}}, "type/v")
		}, false},
		{"closed, holding the tag through what it implements", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosed, Implements: []ir.TypeRef{{Target: "type/i"}}},
				&ir.Model{ID: "type/i", Abstract: true, Properties: []ir.Property{{ID: "property/i/kind", WireName: "kind",
					Type: ir.TypeRef{Target: "type/primitive/string"}}}}}, "type/v")
		}, false},
		{"closed, reached through an alias scalar", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/closed", AdditionalPropertiesMode: ir.AdditionalClosed},
				&ir.Scalar{ID: "type/v", Base: &ir.TypeRef{Target: "type/closed"}}}, "type/v")
		}, true},
		{"catch-all followed by closed model stops at first unconditional refuser", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{
				&ir.Model{
					ID:                   "type/v",
					AdditionalProperties: &ir.AdditionalProperties{Value: catchAllOf("type/primitive/string")},
					Base:                 &ir.TypeRef{Target: "type/closed"},
				},
				&ir.Model{ID: "type/closed", AdditionalPropertiesMode: ir.AdditionalClosed},
			}, "type/v")
		}, true},
		{"composing types the registry holds as nil, before a closed one", func() *ir.Document {
			doc := taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", Base: &ir.TypeRef{Target: "type/gone"},
				Mixins: []ir.TypeRef{{Target: "type/void"}, {Target: "type/closed"}}},
				&ir.Model{ID: "type/closed", AdditionalPropertiesMode: ir.AdditionalClosed}}, "type/v")
			doc.Types["type/gone"], doc.Types["type/void"] = (*ir.Model)(nil), (*ir.Map)(nil)
			return doc
		}, true},
		{"composing one closed model twice, along a cycle", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{&ir.Model{ID: "type/v", Base: &ir.TypeRef{Target: "type/closed"},
				Mixins: []ir.TypeRef{{Target: "type/closed"}}},
				&ir.Model{ID: "type/closed", AdditionalPropertiesMode: ir.AdditionalClosed, Base: &ir.TypeRef{Target: "type/v"}}}, "type/v")
		}, true},
		{"variant declares tag itself while composing a closed ancestor without it", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{
				&ir.Model{
					ID:   "type/v",
					Base: &ir.TypeRef{Target: "type/closed"},
					Properties: []ir.Property{{
						ID: "property/v/kind", WireName: "kind", Required: true,
						Type: ir.TypeRef{Target: "type/primitive/string"},
					}},
				},
				&ir.Model{ID: "type/closed", AdditionalPropertiesMode: ir.AdditionalClosed},
			}, "type/v")
		}, true},
		{"closed after composition composing an alias scalar with validation-only Unmodeled via Base", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{
				&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Base: &ir.TypeRef{Target: "type/alias"}},
				&ir.Scalar{
					ID:        "type/alias",
					Base:      &ir.TypeRef{Target: "type/m"},
					Unmodeled: ir.Unmodeled{"openapi:if-then-else": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{}`)}},
				},
			}, "type/v")
		}, false},
		{"closed after composition composing an alias scalar with degraded-lowering Unmodeled via Mixins", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{
				&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Mixins: []ir.TypeRef{{Target: "type/alias"}}},
				&ir.Scalar{
					ID:        "type/alias",
					Base:      &ir.TypeRef{Target: "type/m"},
					Unmodeled: ir.Unmodeled{"openapi:anyOf": {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`[]`)}},
				},
			}, "type/v")
		}, false},
		{"closed after composition composing an alias scalar with unimplemented Unmodeled via Base still warns", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{
				&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Base: &ir.TypeRef{Target: "type/alias"}},
				&ir.Scalar{
					ID:        "type/alias",
					Base:      &ir.TypeRef{Target: "type/m"},
					Unmodeled: ir.Unmodeled{"openapi:readOnly": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`true`)}},
				},
			}, "type/v")
		}, true},
		{"closed after composition composing an alias scalar with unimplemented Unmodeled via Mixins still warns", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{
				&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Mixins: []ir.TypeRef{{Target: "type/alias"}}},
				&ir.Scalar{
					ID:        "type/alias",
					Base:      &ir.TypeRef{Target: "type/m"},
					Unmodeled: ir.Unmodeled{"openapi:readOnly": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`true`)}},
				},
			}, "type/v")
		}, true},
		{"closed after composition composing a non-model primitive without evaluators still warns", func() *ir.Document {
			return taggedUnion([]ir.TypeDef{
				&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Base: &ir.TypeRef{Target: "type/primitive/string"}},
			}, "type/v")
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
			assert.Equal(t, ir.SeverityWarning, found[0].Severity)
			assert.Equal(t, ir.Provenance{Source: 1, Pointer: "/components/schemas/U", Node: "type/u"}, found[0].Provenance,
				"at the union holding the discriminator with its source provenance")
			assert.Contains(t, found[0].Message, "variant type/v ", "naming the variant")
			assert.Contains(t, found[0].Message, `; add "kind" to `, "naming an actionable remedy")
		})
	}
}

// TestValidate_AVariantRefusingItsTagIsWarnedOnceWhereverItIsListed holds the
// warning to one per type a union lists, and to none where the tag rides in an
// envelope, whose value no closure of the variant reads.
func TestValidate_AVariantRefusingItsTagIsWarnedOnceWhereverItIsListed(t *testing.T) {
	t.Parallel()
	closed := []ir.TypeDef{&ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosed}}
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

// TestValidate_SharedClosedAfterCompositionAndMultipleCatchAllVariantsReuseCaches
// exercises evaluatedMemo hits across distinct variants sharing one
// AdditionalClosedAfterComposition part and lazy per-union reverse-index reuse
// across multiple catch-all variants in one union.
func TestValidate_SharedClosedAfterCompositionAndMultipleCatchAllVariantsReuseCaches(t *testing.T) {
	t.Parallel()
	sharedClosed := taggedUnion([]ir.TypeDef{
		&ir.Model{ID: "type/shared", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition},
		&ir.Model{ID: "type/v1", Base: &ir.TypeRef{Target: "type/shared"}},
		&ir.Model{ID: "type/v2", Base: &ir.TypeRef{Target: "type/shared"}},
	}, "type/v1", "type/v2")
	assert.Len(t, withCode(validated(t, sharedClosed), refusesTag), 2)

	catchAlls := taggedUnion([]ir.TypeDef{
		&ir.Model{ID: "type/v1", AdditionalProperties: &ir.AdditionalProperties{Value: catchAllOf(integerType)}},
		&ir.Model{ID: "type/v2", AdditionalProperties: &ir.AdditionalProperties{Value: catchAllOf(integerType)}},
	}, "type/v1", "type/v2")
	assert.Len(t, withCode(validated(t, catchAlls), refusesTag), 2)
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
	types["type/v"] = &ir.Model{ID: "type/v", AdditionalPropertiesMode: ir.AdditionalClosed, Base: &ir.TypeRef{Target: bottom}}
	for i := range count {
		id := ir.TypeID(fmt.Sprintf("type/u%05d", i))
		types[id] = &ir.Union{ID: id, Exclusive: true, WireTagged: true, Closed: true,
			Variants:      []ir.Variant{{Type: ir.TypeRef{Target: "type/v"}}},
			Discriminator: &ir.Discriminator{PropertyName: "kind", Mapping: map[string]ir.TypeID{"v": "type/v"}}}
	}
	return &ir.Document{IRVersion: ir.IRVersion, Name: "t", Version: "1", Types: types}
}

// TestValidate_AVariantManyUnionsListIsFlattenedOnce holds the bytes the
// discriminator-tag-not-admitted check allocates to linear growth, as
// TestValidate_DiscriminatorRoutesCostLinearWork does for routes, where n
// unions list one variant whose composition is n models deep: its flattening
// is read once for the run, where reading it per union would grow with the
// square of n. It does not run in parallel, since the count is process-wide.
func TestValidate_AVariantManyUnionsListIsFlattenedOnce(t *testing.T) {
	sizes := [3]int{250, 500, 1000}
	var bytes [3]float64
	for k, n := range sizes {
		_, bytes[k] = costAround(t, n, unionsOfOneClosedVariant, func(t *testing.T, size int, diags []ir.Diagnostic) {
			require.Len(t, withCode(diags, refusesTag), size, "each union must reach the variant's closure, or the sizes compare nothing")
		})
	}
	costtest.AssertMarginalGrowth(t, sizes, bytes, "bytes")
}

// unionOfCatchAllVariants is one union with count catch-all variants and count
// mapping entries, each variant refusing its routed tag.
func unionOfCatchAllVariants(count int) *ir.Document {
	types := ir.TypeRegistry{
		integerType: &ir.Primitive{ID: integerType, PrimitiveKind: ir.PrimitiveInteger},
	}
	mapping := make(map[string]ir.TypeID, count)
	variants := make([]ir.Variant, 0, count)
	for i := range count {
		id := ir.TypeID(fmt.Sprintf("type/v%05d", i))
		types[id] = &ir.Model{
			ID:                   id,
			AdditionalProperties: &ir.AdditionalProperties{Value: catchAllOf(integerType)},
		}
		variants = append(variants, ir.Variant{Type: ir.TypeRef{Target: id}})
		mapping[fmt.Sprintf("tag%05d", i)] = id
	}
	types["type/u"] = &ir.Union{
		ID: "type/u", Exclusive: true, WireTagged: true, Closed: true,
		Variants:      variants,
		Discriminator: &ir.Discriminator{PropertyName: "kind", Mapping: mapping},
	}
	return &ir.Document{IRVersion: ir.IRVersion, Name: "t", Version: "1", Types: types}
}

// TestValidate_CatchAllUnionRoutesCostLinearWork holds checking a union of n
// catch-all variants and n mapping entries to linear allocation and byte
// growth around 125, 250, and 500 variants. It does not run in parallel, since
// both counts are process-wide.
func TestValidate_CatchAllUnionRoutesCostLinearWork(t *testing.T) {
	sizes := [3]int{125, 250, 500}
	var allocs, bytes [3]float64
	for k, count := range sizes {
		allocs[k], bytes[k] = costAround(t, count, unionOfCatchAllVariants, func(t *testing.T, size int, diags []ir.Diagnostic) {
			require.Len(t, withCode(diags, refusesTag), size, "each catch-all variant refuses its tag")
		})
	}
	costtest.AssertMarginalGrowth(t, sizes, allocs, "allocations")
	costtest.AssertMarginalGrowth(t, sizes, bytes, "bytes")
}

// TestValidate_ACancelInsideDiscriminatorChecksReportsNothing pins the per-type,
// per-variant, and post-loop ctx.Err asks inside checkDiscriminators and
// checkVariantTags, then cancels Validate at every ask to verify immediate
// cancellation with zero further ctx.Err calls after refusal.
func TestValidate_ACancelInsideDiscriminatorChecksReportsNothing(t *testing.T) {
	t.Parallel()
	measureDiscriminatorCalls := func(doc *ir.Document) int {
		t.Helper()
		counter := &ctxtest.Countdown{Context: t.Context(), Left: math.MaxInt}
		_, measureErr := passes.DiscriminatorFindings(counter, doc)
		require.NoError(t, measureErr)
		return counter.Calls
	}

	// Empty document (0 live types, 0 variants) isolates the post-loop ask
	// before checkUnroutedSubtypes.
	assert.Equal(t, 1, measureDiscriminatorCalls(&ir.Document{IRVersion: ir.IRVersion}),
		"post-loop ctx.Err check must run even with zero live types")

	buildDoc := func() *ir.Document {
		return taggedUnion([]ir.TypeDef{
			&ir.Model{ID: "type/v1", AdditionalPropertiesMode: ir.AdditionalClosed},
			&ir.Model{ID: "type/v2", AdditionalProperties: &ir.AdditionalProperties{Value: catchAllOf(integerType)}},
		}, "type/v1", "type/v2")
	}
	doc := buildDoc()
	baseCalls := measureDiscriminatorCalls(doc)
	assert.Equal(t, len(doc.Types)+2+1, baseCalls,
		"checkDiscriminators must ask ctx once per live type, once per inline-tagged variant, and once after the loop")

	extraVariantDoc := buildDoc()
	targetUnion, ok := extraVariantDoc.Types["type/u"].(*ir.Union)
	require.True(t, ok)
	targetUnion.Variants = append(targetUnion.Variants, ir.Variant{Type: ir.TypeRef{Target: "type/v1"}})
	assert.Equal(t, baseCalls+1, measureDiscriminatorCalls(extraVariantDoc),
		"adding one inline-tagged variant must add one per-variant ctx.Err check")

	extraTypeDoc := buildDoc()
	extraTypeDoc.Types["type/extra"] = &ir.Model{ID: "type/extra"}
	assert.Equal(t, baseCalls+1, measureDiscriminatorCalls(extraTypeDoc),
		"adding one live type must add one per-type ctx.Err check")

	for left := range baseCalls {
		ctx := &ctxtest.Countdown{Context: t.Context(), Left: left}
		got, cancelErr := passes.DiscriminatorFindings(ctx, doc)
		require.ErrorIs(t, cancelErr, context.Canceled, "discriminator cancel at check %d of %d", left+1, baseCalls)
		require.Nil(t, got, "discriminator check %d", left+1)
		require.Equal(t, left+1, ctx.Calls, "discriminator check %d: asked on after refusal", left+1)
	}

	whole := &ctxtest.Countdown{Context: t.Context(), Left: math.MaxInt}
	diags, err := passes.Validate(whole, doc)
	require.NoError(t, err)
	require.Len(t, withCode(diags, refusesTag), 2)

	for left := range whole.Calls {
		ctx := &ctxtest.Countdown{Context: t.Context(), Left: left}
		got, cancelErr := passes.Validate(ctx, doc)
		require.ErrorIs(t, cancelErr, context.Canceled, "cancelled at check %d of %d", left+1, whole.Calls)
		require.Nil(t, got, "check %d", left+1)
		require.Equal(t, left+1, ctx.Calls, "check %d: asked on after refusal", left+1)
	}
}

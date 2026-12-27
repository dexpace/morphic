// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"math"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/ir"
)

// admissionTypes is a registry holding the primitives the admission rows read
// and the given nodes, each under its own ID.
func admissionTypes(nodes ...ir.TypeDef) ir.TypeRegistry {
	registry := ir.TypeRegistry{}
	for _, kind := range []ir.PrimitiveKind{ir.PrimitiveString, ir.PrimitiveInteger, ir.PrimitiveBool, ir.PrimitiveAny} {
		registry[ir.PrimitiveTypeID(kind)] = &ir.Primitive{ID: ir.PrimitiveTypeID(kind), PrimitiveKind: kind}
	}
	for _, node := range nodes {
		registry[node.Common().ID] = node
	}
	return registry
}

// admissionLookupOf is registry's lookup, counting each call in reads where
// reads is not nil.
func admissionLookupOf(registry ir.TypeRegistry, reads *int) ir.TypeLookup {
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		if reads != nil {
			*reads++
		}
		node, ok := registry[id]
		return node, ok
	}
}

// readerOver is a value admission reader over registry and an alias index of
// its own, asking sourceFormats what ir cannot read.
func readerOver(registry ir.TypeRegistry, sourceFormats ir.FormatChecker) *ir.ValueChecker {
	lookup := admissionLookupOf(registry, nil)
	return ir.NewValueChecker(lookup, ir.NewAliasChainIndex(lookup), sourceFormats, nil)
}

// admitsOf judges value against ref with no position bounds and an unbounded
// limit.
func admitsOf(reader *ir.ValueChecker, ref ir.TypeRef, value ir.Value) ir.MatchResult {
	admission, _, _ := reader.Check(ref, nil, value, math.MaxInt)
	return admission
}

// admitsAt judges value against ref with own bounds and an unbounded limit.
func admitsAt(reader *ir.ValueChecker, ref ir.TypeRef, own *ir.Constraints, value ir.Value) ir.MatchResult {
	admission, _, _ := reader.Check(ref, own, value, math.MaxInt)
	return admission
}

func refTo(id ir.TypeID) ir.TypeRef                 { return ir.TypeRef{Target: id} }
func nullableTo(id ir.TypeID) ir.TypeRef            { return ir.TypeRef{Target: id, Nullable: true} }
func primitiveRef(kind ir.PrimitiveKind) ir.TypeRef { return refTo(ir.PrimitiveTypeID(kind)) }

func boolValue(b bool) ir.Value { return ir.Value{Kind: ir.ValueBool, Bool: b} }
func nullValue() ir.Value       { return ir.Value{Kind: ir.ValueNull} }

// objectOf is an object value holding each name beside the value after it.
func objectOf(namesAndValues ...any) ir.Value {
	object := ir.Value{Kind: ir.ValueObject}
	for i := 0; i+1 < len(namesAndValues); i += 2 {
		name, _ := namesAndValues[i].(string)
		value, _ := namesAndValues[i+1].(ir.Value)
		object.Object = append(object.Object, ir.ObjectField{Name: name, Value: value})
	}
	return object
}

// admissionUnion is a closed union of the variants, exclusive where oneOf.
func admissionUnion(id ir.TypeID, oneOf bool, variants ...ir.TypeRef) *ir.Union {
	union := &ir.Union{ID: id, Exclusive: oneOf, Closed: true}
	for _, variant := range variants {
		union.Variants = append(union.Variants, ir.Variant{Type: variant})
	}
	return union
}

// aliasOf is an alias scalar over base holding constraints.
func aliasOf(id ir.TypeID, base ir.TypeRef, constraints *ir.Constraints) *ir.Scalar {
	return &ir.Scalar{ID: id, Base: &base, Constraints: constraints}
}

// propertyOf is a property of the model owner, named and typed, required where
// required.
func propertyOf(owner ir.TypeID, name string, typ ir.TypeRef, required bool) ir.Property {
	return ir.Property{ID: ir.PropertyID("property/" + string(owner) + "/" + name), WireName: name, Type: typ, Required: required}
}

// TestValueAdmissionReader_CountsAUnionsVariants pins how a union answers from
// its variants: anyOf yes on any yes and no where every variant says no, oneOf
// yes where exactly one says yes and the rest no, and no where two say yes or
// none does, and unknown wherever a variant's unknown could decide.
func TestValueAdmissionReader_CountsAUnionsVariants(t *testing.T) {
	t.Parallel()
	short := aliasOf("type/short", primitiveRef(ir.PrimitiveString), &ir.Constraints{MaxLength: new(int64(3))})
	patterned := aliasOf("type/patterned", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^(?=a)"})
	registry := admissionTypes(short, patterned,
		admissionUnion("type/anyOf", false, primitiveRef(ir.PrimitiveString), primitiveRef(ir.PrimitiveInteger)),
		admissionUnion("type/oneOf", true, primitiveRef(ir.PrimitiveString), primitiveRef(ir.PrimitiveInteger)),
		admissionUnion("type/overlap", true, primitiveRef(ir.PrimitiveString), refTo("type/short")),
		admissionUnion("type/unread", true, primitiveRef(ir.PrimitiveString), refTo("type/patterned")),
		admissionUnion("type/unreadAny", false, refTo("type/patterned"), primitiveRef(ir.PrimitiveInteger)),
	)
	reader := readerOver(registry, nil)
	for _, tc := range []struct {
		name  string
		union ir.TypeID
		value ir.Value
		want  ir.MatchResult
	}{
		{"anyOf, one variant admitting", "type/anyOf", textValue("x"), ir.MatchValid},
		{"anyOf, none admitting", "type/anyOf", boolValue(true), ir.MatchInvalid},
		{"oneOf, exactly one admitting", "type/oneOf", numberValue("3"), ir.MatchValid},
		{"oneOf, none admitting", "type/oneOf", boolValue(true), ir.MatchInvalid},
		{"oneOf, two admitting", "type/overlap", textValue("ab"), ir.MatchInvalid},
		{"oneOf, one admitting and one refusing by its bound", "type/overlap", textValue("abcd"), ir.MatchValid},
		{"oneOf, an unread pattern beside a yes", "type/unread", textValue("ab"), ir.MatchUnknown},
		{"anyOf, an unread pattern beside a no", "type/unreadAny", textValue("ab"), ir.MatchUnknown},
		{"anyOf, a yes beside an unread pattern", "type/unreadAny", numberValue("3"), ir.MatchValid},
	} {
		assert.Equal(t, tc.want, admitsOf(reader, refTo(tc.union), tc.value), "%s", tc.name)
	}
}

// TestValueAdmissionReader_ReadsNullFromTheReferenceJudged pins where null is
// read: from the reference judged and a union's variant, never from a Base on
// an alias chain, and a chain ending at the top type admits null whatever the
// reference's bit says.
func TestValueAdmissionReader_ReadsNullFromTheReferenceJudged(t *testing.T) {
	t.Parallel()
	registry := admissionTypes(
		aliasOf("type/nullableBase", nullableTo(ir.PrimitiveTypeID(ir.PrimitiveString)), &ir.Constraints{MaxLength: new(int64(9))}),
		aliasOf("type/topAlias", primitiveRef(ir.PrimitiveAny), &ir.Constraints{MinLength: new(int64(5))}),
		admissionUnion("type/variantNull", true, nullableTo(ir.PrimitiveTypeID(ir.PrimitiveString)), primitiveRef(ir.PrimitiveInteger)),
	)
	reader := readerOver(registry, nil)
	for _, tc := range []struct {
		name string
		ref  ir.TypeRef
		want ir.MatchResult
	}{
		{"a string", primitiveRef(ir.PrimitiveString), ir.MatchInvalid},
		{"a nullable string", nullableTo(ir.PrimitiveTypeID(ir.PrimitiveString)), ir.MatchValid},
		{"an alias whose Base admits null", refTo("type/nullableBase"), ir.MatchInvalid},
		{"a nullable reference to that alias", nullableTo("type/nullableBase"), ir.MatchValid},
		{"an alias of the top type", refTo("type/topAlias"), ir.MatchValid},
		{"a union one of whose variants admits null", refTo("type/variantNull"), ir.MatchValid},
	} {
		assert.Equal(t, tc.want, admitsOf(reader, tc.ref, nullValue()), "%s", tc.name)
	}
}

// TestValueAdmissionReader_JudgesAValueByItsConstraints pins a bound or a
// pattern that excludes the value as a no, and a pattern outside the subset
// ir reads as unknown, which never refuses.
func TestValueAdmissionReader_JudgesAValueByItsConstraints(t *testing.T) {
	t.Parallel()
	registry := admissionTypes(
		aliasOf("type/short", primitiveRef(ir.PrimitiveString), &ir.Constraints{MaxLength: new(int64(3))}),
		aliasOf("type/patterned", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^a"}),
		aliasOf("type/lookahead", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^(?=a)"}),
		aliasOf("type/atLeast3", primitiveRef(ir.PrimitiveInteger), &ir.Constraints{Min: new(ir.DecimalLiteral("3"))}),
	)
	reader := readerOver(registry, nil)
	for _, tc := range []struct {
		name  string
		ref   ir.TypeRef
		value ir.Value
		want  ir.MatchResult
	}{
		{"a length within", refTo("type/short"), textValue("abc"), ir.MatchValid},
		{"a length past", refTo("type/short"), textValue("abcd"), ir.MatchInvalid},
		{"a pattern the value matches", refTo("type/patterned"), textValue("ab"), ir.MatchValid},
		{"a pattern the value does not match", refTo("type/patterned"), textValue("b"), ir.MatchInvalid},
		{"a pattern outside the subset, matched", refTo("type/lookahead"), textValue("ab"), ir.MatchUnknown},
		{"a pattern outside the subset, unmatched", refTo("type/lookahead"), textValue("b"), ir.MatchUnknown},
		{"a minimum met", refTo("type/atLeast3"), numberValue("3"), ir.MatchValid},
		{"a minimum missed", refTo("type/atLeast3"), numberValue("2"), ir.MatchInvalid},
		{"another kind", refTo("type/atLeast3"), textValue("3"), ir.MatchInvalid},
	} {
		assert.Equal(t, tc.want, admitsOf(reader, tc.ref, tc.value), "%s", tc.name)
	}
}

// compositionTypes is the composition the model rows judge: B, an open object
// typing a and every other member as a string; C composing it with c; D
// requiring an integer z; CB, closed after composition over B; BU, closed
// after composition declaring a; CB2, closed after composition over BU,
// declaring b; DB requiring an integer b; CM, closed after composition over a
// map of strings; CK, closed after composition keeping a dependentSchemas;
// VBar and VBaz, closed after composition over a part requiring bar or baz,
// and their anyOf and oneOf; and a model a heuristic shaped.
func compositionTypes() []ir.TypeDef {
	integer := primitiveRef(ir.PrimitiveInteger)
	text := primitiveRef(ir.PrimitiveString)
	model := func(id ir.TypeID, mode ir.AdditionalMode, base *ir.TypeRef, properties ...ir.Property) *ir.Model {
		return &ir.Model{ID: id, Base: base, AdditionalPropertiesMode: mode, Properties: properties}
	}
	b := model("type/B", ir.AdditionalUnspecified, nil, propertyOf("type/B", "a", integer, false))
	b.AdditionalProperties = &ir.AdditionalProperties{Value: &text}
	return []ir.TypeDef{
		b,
		model("type/C", ir.AdditionalUnspecified, new(refTo("type/B")), propertyOf("type/C", "c", primitiveRef(ir.PrimitiveBool), false)),
		model("type/D", ir.AdditionalUnspecified, nil, propertyOf("type/D", "z", integer, true)),
		model("type/DB", ir.AdditionalUnspecified, nil, propertyOf("type/DB", "b", integer, true)),
		model("type/CB", ir.AdditionalClosedAfterComposition, new(refTo("type/B"))),
		model("type/BU", ir.AdditionalClosedAfterComposition, nil, propertyOf("type/BU", "a", integer, false)),
		model("type/CB2", ir.AdditionalClosedAfterComposition, new(refTo("type/BU")), propertyOf("type/CB2", "b", integer, false)),
		model("type/Closed", ir.AdditionalClosed, nil, propertyOf("type/Closed", "a", integer, false)),
		&ir.Map{ID: "type/MapS", Value: text},
		model("type/CM", ir.AdditionalClosedAfterComposition, new(refTo("type/MapS"))),
		&ir.Model{ID: "type/CK", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Properties: []ir.Property{propertyOf("type/CK", "a", integer, false)},
			Unmodeled: ir.Unmodeled{"openapi:dependentSchemas": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"a":{"properties":{"z":{}}}}`)}}},
		model("type/BarPart", ir.AdditionalUnspecified, nil, propertyOf("type/BarPart", "bar", text, true)),
		model("type/BazPart", ir.AdditionalUnspecified, nil, propertyOf("type/BazPart", "baz", text, true)),
		model("type/VBar", ir.AdditionalClosedAfterComposition, new(refTo("type/BarPart")), propertyOf("type/VBar", "foo", text, false)),
		model("type/VBaz", ir.AdditionalClosedAfterComposition, new(refTo("type/BazPart")), propertyOf("type/VBaz", "foo", text, false)),
		admissionUnion("type/AnyV", false, refTo("type/VBar"), refTo("type/VBaz")),
		admissionUnion("type/OneV", true, refTo("type/VBar"), refTo("type/VBaz")),
		&ir.Model{ID: "type/Inferred", Provenance: ir.Provenance{Inferred: "kind-inference"},
			Properties: []ir.Property{propertyOf("type/Inferred", "a", integer, false)}},
		admissionUnion("type/CorD", true, refTo("type/C"), refTo("type/D")),
		admissionUnion("type/CB2orDB", true, refTo("type/CB2"), refTo("type/DB")),
	}
}

// TestValueAdmissionReader_JudgesAModelByItsComposition pins a Model judged as
// JSON Schema judges its composition: every model it composes along Base
// admits the object, each by its own closure over the members its own
// flattening declares none for, and a model closed after composition admits
// the members some model or map of its own composition evaluates.
func TestValueAdmissionReader_JudgesAModelByItsComposition(t *testing.T) {
	t.Parallel()
	reader := readerOver(admissionTypes(compositionTypes()...), nil)
	for _, tc := range []struct {
		name  string
		model ir.TypeID
		value ir.Value
		want  ir.MatchResult
	}{
		{"C refuses a member B's catch-all types as a string", "type/C", objectOf("z", numberValue("1")), ir.MatchInvalid},
		{"C refuses its own member by B's catch-all", "type/C", objectOf("c", boolValue(true)), ir.MatchInvalid},
		{"C admits a member B declares", "type/C", objectOf("a", numberValue("1")), ir.MatchValid},
		{"oneOf [C, D] admits what D alone admits", "type/CorD", objectOf("z", numberValue("1")), ir.MatchValid},
		{"D refuses an object missing its required member", "type/D", objectOf(), ir.MatchInvalid},
		{"CB admits a member B's catch-all evaluates", "type/CB", objectOf("a", numberValue("1"), "z", textValue("x")), ir.MatchValid},
		{"CB refuses one B's catch-all refuses", "type/CB", objectOf("z", numberValue("1")), ir.MatchInvalid},
		{"CB2 refuses a member BU's own composition does not evaluate", "type/CB2", objectOf("b", numberValue("1")), ir.MatchInvalid},
		{"so oneOf [CB2, DB] admits it, DB alone matching", "type/CB2orDB", objectOf("b", numberValue("1")), ir.MatchValid},
		{"and beside a member BU declares", "type/CB2orDB", objectOf("a", numberValue("1"), "b", numberValue("1")), ir.MatchValid},
		{"a closed model refuses a member it does not declare", "type/Closed", objectOf("x", numberValue("1")), ir.MatchInvalid},
		{"CM admits a member the map it composes evaluates", "type/CM", objectOf("z", textValue("s")), ir.MatchValid},
		{"and refuses one the map's catch-all refuses", "type/CM", objectOf("z", numberValue("1")), ir.MatchInvalid},
		{"BU, composing no catch-all, refuses a member it does not declare", "type/BU", objectOf("z", textValue("s")), ir.MatchInvalid},
		{"CK, keeping an applicator that may evaluate it, cannot tell", "type/CK", objectOf("a", numberValue("1"), "z", textValue("s")), ir.MatchUnknown},
		{"a model refuses what is no object", "type/D", numberValue("1"), ir.MatchInvalid},
		{"a model a heuristic shaped cannot tell of another kind", "type/Inferred", textValue("s"), ir.MatchUnknown},
		{"or of null", "type/Inferred", nullValue(), ir.MatchUnknown},
		{"nor of its own kind where a member is refused", "type/Inferred", objectOf("a", textValue("s")), ir.MatchInvalid},
		{"an anyOf whose variants each leave a member unevaluated cannot tell", "type/AnyV",
			objectOf("foo", textValue("f"), "bar", textValue("b"), "baz", textValue("z")), ir.MatchUnknown},
		{"a oneOf of them refuses it", "type/OneV", objectOf("foo", textValue("f"), "bar", textValue("b"), "baz", textValue("z")), ir.MatchInvalid},
		{"an anyOf every variant of which refuses another way refuses", "type/AnyV", objectOf("foo", textValue("f")), ir.MatchInvalid},
		{"an anyOf a variant of which evaluates every member admits", "type/AnyV", objectOf("foo", textValue("f"), "bar", textValue("b")), ir.MatchValid},
	} {
		assert.Equal(t, tc.want, admitsOf(reader, refTo(tc.model), tc.value), "%s", tc.name)
	}
}

// TestValueAdmissionReader_ReadsRequiredNamesAndCounts pins the members an
// object must hold, a declared one and one only Requires names, and the member
// counts the model's composition intersects (PropertyCountBounds).
func TestValueAdmissionReader_ReadsRequiredNamesAndCounts(t *testing.T) {
	t.Parallel()
	undeclared := &ir.Model{ID: "type/Undeclared", RequiredProperties: []string{"q"}}
	counted := &ir.Model{ID: "type/Counted", Constraints: &ir.Constraints{MaxProperties: new(int64(1))}}
	composing := &ir.Model{ID: "type/Composing", Base: new(refTo("type/Counted")),
		Constraints: &ir.Constraints{MinProperties: new(int64(1))}}
	reader := readerOver(admissionTypes(undeclared, counted, composing), nil)
	for _, tc := range []struct {
		name  string
		model ir.TypeID
		value ir.Value
		want  ir.MatchResult
	}{
		{"a name only Requires lists, absent", "type/Undeclared", objectOf(), ir.MatchInvalid},
		{"that name present", "type/Undeclared", objectOf("q", numberValue("1")), ir.MatchValid},
		{"more members than a count admits", "type/Counted", objectOf("a", numberValue("1"), "b", numberValue("2")), ir.MatchInvalid},
		{"a composed model's count intersected with its own, met", "type/Composing", objectOf("a", numberValue("1")), ir.MatchValid},
		{"the composed model's maximum, past", "type/Composing", objectOf("a", numberValue("1"), "b", numberValue("2")), ir.MatchInvalid},
		{"its own minimum, missed", "type/Composing", objectOf(), ir.MatchInvalid},
	} {
		assert.Equal(t, tc.want, admitsOf(reader, refTo(tc.model), tc.value), "%s", tc.name)
	}
}

// TestValueAdmissionReader_AnswersUnknownWhereAFactIsUnread pins the yes that
// becomes unknown: a member only a pattern's catch-all could match, a member a
// union in a composition closed after it might evaluate, and a validation-only
// or degraded entry kept by a composed model or by a member's declaration, so
// a oneOf beside them refuses nothing they alone would decide.
func TestValueAdmissionReader_AnswersUnknownWhereAFactIsUnread(t *testing.T) {
	t.Parallel()
	integer := primitiveRef(ir.PrimitiveInteger)
	kept := func(reason ir.UnmodeledReason) ir.Unmodeled {
		return ir.Unmodeled{"openapi:not": {Reason: reason, Value: ir.RawValue(`{"required":["b"]}`)}}
	}
	patterned := &ir.Model{ID: "type/Patterned", AdditionalPropertiesMode: ir.AdditionalClosed,
		AdditionalProperties: &ir.AdditionalProperties{Patterns: []ir.PatternProperty{{Pattern: "^x", Value: integer}}}}
	m1 := &ir.Model{ID: "type/M1", Properties: []ir.Property{propertyOf("type/M1", "m", integer, false)}}
	m2 := &ir.Model{ID: "type/M2", Properties: []ir.Property{propertyOf("type/M2", "n", integer, false)}}
	overUnion := &ir.Model{ID: "type/OverUnion", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
		Mixins: []ir.TypeRef{refTo("type/M1orM2")}}
	notB := &ir.Model{ID: "type/NotB", Unmodeled: kept(ir.ReasonValidationOnly),
		Properties: []ir.Property{propertyOf("type/NotB", "a", integer, false), propertyOf("type/NotB", "b", integer, false)}}
	overNotB := &ir.Model{ID: "type/OverNotB", Base: new(refTo("type/NotB"))}
	requiresB := &ir.Model{ID: "type/RequiresB", Properties: []ir.Property{propertyOf("type/RequiresB", "b", integer, true)}}
	carried := propertyOf("type/Carrier", "p", primitiveRef(ir.PrimitiveString), true)
	carried.Unmodeled = ir.Unmodeled{"openapi:not": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"const":"bad"}`)}}
	carrier := &ir.Model{ID: "type/Carrier", Properties: []ir.Property{carried}}
	plain := &ir.Model{ID: "type/Plain", Properties: []ir.Property{propertyOf("type/Plain", "p", primitiveRef(ir.PrimitiveString), true)}}
	degraded := aliasOf("type/Degraded", primitiveRef(ir.PrimitiveString), nil)
	degraded.Unmodeled = ir.Unmodeled{"openapi:maxLength": {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`3`)}}
	reader := readerOver(admissionTypes(patterned, m1, m2, overUnion, notB, overNotB, requiresB, carrier, plain, degraded,
		admissionUnion("type/M1orM2", false, refTo("type/M1"), refTo("type/M2")),
		admissionUnion("type/OverNotBorRequiresB", true, refTo("type/OverNotB"), refTo("type/RequiresB")),
		admissionUnion("type/CarrierOrPlain", true, refTo("type/Carrier"), refTo("type/Plain")),
	), nil)
	for _, tc := range []struct {
		name  string
		ref   ir.TypeID
		value ir.Value
		want  ir.MatchResult
	}{
		{"a member only a pattern matches", "type/Patterned", objectOf("xa", numberValue("1")), ir.MatchUnknown},
		{"a member only a variant of a composed union declares", "type/OverUnion", objectOf("m", numberValue("1")), ir.MatchUnknown},
		{"a validation-only entry on the model composed", "type/OverNotB", objectOf("b", numberValue("1")), ir.MatchUnknown},
		{"so oneOf beside it does not refuse", "type/OverNotBorRequiresB", objectOf("b", numberValue("1")), ir.MatchUnknown},
		{"a validation-only entry on a member's declaration", "type/Carrier", objectOf("p", textValue("bad")), ir.MatchUnknown},
		{"so oneOf beside that does not refuse", "type/CarrierOrPlain", objectOf("p", textValue("bad")), ir.MatchUnknown},
		{"a degraded entry on the node", "type/Degraded", textValue("abcd"), ir.MatchUnknown},
		{"a degraded entry still refuses another kind", "type/Degraded", numberValue("1"), ir.MatchInvalid},
	} {
		assert.Equal(t, tc.want, admitsOf(reader, refTo(tc.ref), tc.value), "%s", tc.name)
	}
}

// TestValueAdmissionReader_ReadsATopTypedMemberByItsAliasBounds pins a member of
// a type whose chain ends at the top type, read inside a judged value by its
// alias's bounds, so oneOf counts no false yes, and null under a member of the
// top type admitted.
func TestValueAdmissionReader_ReadsATopTypedMemberByItsAliasBounds(t *testing.T) {
	t.Parallel()
	registry := admissionTypes(
		aliasOf("type/P", primitiveRef(ir.PrimitiveAny), &ir.Constraints{MinLength: new(int64(5))}),
		&ir.Model{ID: "type/M1", Properties: []ir.Property{propertyOf("type/M1", "p", refTo("type/P"), true)}},
		&ir.Model{ID: "type/M2", Properties: []ir.Property{propertyOf("type/M2", "p", primitiveRef(ir.PrimitiveString), true)}},
		&ir.Model{ID: "type/Top", Properties: []ir.Property{propertyOf("type/Top", "p", primitiveRef(ir.PrimitiveAny), true)}},
		admissionUnion("type/M1orM2", true, refTo("type/M1"), refTo("type/M2")),
	)
	reader := readerOver(registry, nil)
	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/M1orM2"), objectOf("p", textValue("ab"))), "M1 refuses ab by P's minimum length")
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/M1orM2"), objectOf("p", textValue("abcdef"))), "both admit abcdef")
	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/Top"), objectOf("p", nullValue())), "null under a member of the top type")
}

// TestValueAdmissionReader_HoldsAValueToTheBoundsAnAliasChainAgreesOn pins an
// alias chain whose maximums no one value states, the nearer alias's 5 and the
// farther one's, which no Decimal reads: neither refuses a number, which the
// bound may still exclude, so one within the type answers unknown, past the
// nearer maximum or not, and one the type refuses answers no.
func TestValueAdmissionReader_HoldsAValueToTheBoundsAnAliasChainAgreesOn(t *testing.T) {
	t.Parallel()
	small := ir.PrimitiveTypeID(ir.PrimitiveUint8)
	reader := readerOver(admissionTypes(
		&ir.Primitive{ID: small, PrimitiveKind: ir.PrimitiveUint8},
		aliasOf("type/near", refTo("type/far"), &ir.Constraints{Max: new(ir.DecimalLiteral("5"))}),
		aliasOf("type/far", refTo(small), &ir.Constraints{Max: new(ir.DecimalLiteral("1p4"))}),
	), nil)

	assert.Equal(t, ir.MatchUnknown, admitsOf(reader, refTo("type/near"), numberValue("100")), "past the nearer maximum")
	assert.Equal(t, ir.MatchUnknown, admitsOf(reader, refTo("type/near"), numberValue("3")), "within it")
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/near"), numberValue("300")), "past the type")
}

// recordingSourceFormat is a source format answering answer for every kept
// entry and encoding, counting what it was asked.
type recordingSourceFormat struct {
	answer         ir.MatchResult
	entries, codes *int
}

// CheckEncoding is ir.FormatChecker.CheckEncoding.
func (sourceFormat recordingSourceFormat) CheckEncoding(*ir.Encoding, ir.Value) ir.MatchResult {
	*sourceFormat.codes++
	return sourceFormat.answer
}

// CheckUnmodeled is ir.FormatChecker.CheckUnmodeled.
func (sourceFormat recordingSourceFormat) CheckUnmodeled(string, ir.UnmodeledEntry, ir.Value) ir.MatchResult {
	*sourceFormat.entries++
	return sourceFormat.answer
}

// TestValueAdmissionReader_AsksTheSourceFormatWhatItCannotRead pins a kept
// unimplemented entry and an encoding ir does not read as the source format's:
// its yes and its no are facts read, and with no source format to ask each
// answers unknown, alone and as a variant of an anyOf or a oneOf, since no
// fact read says yes.
func TestValueAdmissionReader_AsksTheSourceFormatWhatItCannotRead(t *testing.T) {
	t.Parallel()
	keptLength := aliasOf("type/keptLength", primitiveRef(ir.PrimitiveString), nil)
	keptLength.Unmodeled = ir.Unmodeled{"openapi:maxLength": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`3`)}}
	encoded := aliasOf("type/encoded", primitiveRef(ir.PrimitiveString), nil)
	encoded.Encoding = &ir.Encoding{Name: "x-unread", WireType: new(primitiveRef(ir.PrimitiveString))}
	registry := admissionTypes(keptLength, encoded,
		admissionUnion("type/keptOrInteger", true, refTo("type/keptLength"), primitiveRef(ir.PrimitiveInteger)),
		admissionUnion("type/keptOrIntegerAny", false, refTo("type/keptLength"), primitiveRef(ir.PrimitiveInteger)))
	value := textValue("abcd")

	unasked := readerOver(registry, nil)
	assert.Equal(t, ir.MatchUnknown, admitsOf(unasked, refTo("type/keptLength"), value), "an entry no source format reads")
	assert.Equal(t, ir.MatchUnknown, admitsOf(unasked, refTo("type/encoded"), textValue("zzz")), "an encoding no source format reads")
	assert.Equal(t, ir.MatchUnknown, admitsOf(unasked, refTo("type/keptOrInteger"), value), "a oneOf of the entry")
	assert.Equal(t, ir.MatchUnknown, admitsOf(unasked, refTo("type/keptOrIntegerAny"), value), "an anyOf of the entry")

	for _, answer := range []ir.MatchResult{ir.MatchValid, ir.MatchInvalid} {
		entries, codes := 0, 0
		reader := readerOver(registry, recordingSourceFormat{answer: answer, entries: &entries, codes: &codes})
		assert.Equal(t, answer, admitsOf(reader, refTo("type/keptLength"), value), "the source format's %v on the entry", answer)
		assert.Equal(t, answer, admitsOf(reader, refTo("type/keptOrInteger"), value), "counted by the oneOf as read")
		assert.Equal(t, answer, admitsOf(reader, refTo("type/encoded"), value), "the source format's %v on the encoding", answer)
		assert.Positive(t, entries, "the kept entry is asked")
		assert.Positive(t, codes, "the encoding is asked")
	}
}

// nestedList is a value of depth lists, each holding the next, the innermost
// holding a string.
func nestedList(depth int) ir.Value {
	value := textValue("leaf")
	for range depth {
		value = ir.Value{Kind: ir.ValueList, List: []ir.Value{value}}
	}
	return value
}

// TestValueAdmissionReader_JudgesNoDeeperThanItsBound pins the value's depth
// as the reader's only recursion, held to 64 levels: a value nested 64 lists
// deep is judged and one 65 deep answers unknown.
func TestValueAdmissionReader_JudgesNoDeeperThanItsBound(t *testing.T) {
	t.Parallel()
	nested := &ir.List{ID: "type/nested", ElementType: refTo("type/listOrText")}
	registry := admissionTypes(nested,
		admissionUnion("type/listOrText", false, refTo("type/nested"), primitiveRef(ir.PrimitiveString)))
	reader := readerOver(registry, nil)
	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/listOrText"), nestedList(64)))
	assert.Equal(t, ir.MatchUnknown, admitsOf(reader, refTo("type/listOrText"), nestedList(65)))
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/nested"), boolValue(true)), "a shallow value is still refused")
}

// TestValueAdmissionReader_AnswersACycleOfUnionsAlikeInEveryOrder pins the
// cycle A anyOf [B, C], B anyOf [A, integer], C anyOf [B, string]: every member
// of a component holding a cycle answers unknown, whichever variant order or
// entry the walk takes, and a union outside it reads that answer.
func TestValueAdmissionReader_AnswersACycleOfUnionsAlikeInEveryOrder(t *testing.T) {
	t.Parallel()
	registry := admissionTypes(
		admissionUnion("type/A", false, refTo("type/B"), refTo("type/C")),
		admissionUnion("type/B", false, refTo("type/A"), primitiveRef(ir.PrimitiveInteger)),
		admissionUnion("type/C", false, refTo("type/B"), primitiveRef(ir.PrimitiveString)),
		admissionUnion("type/AC", false, refTo("type/A"), refTo("type/C")),
		admissionUnion("type/CA", false, refTo("type/C"), refTo("type/A")),
	)
	for _, value := range []ir.Value{textValue("x"), numberValue("1"), boolValue(true)} {
		answers := map[ir.TypeID]ir.MatchResult{}
		for _, id := range []ir.TypeID{"type/AC", "type/CA", "type/A", "type/B", "type/C"} {
			answers[id] = admitsOf(readerOver(registry, nil), refTo(id), value)
		}
		assert.Equal(t, answers["type/AC"], answers["type/CA"], "anyOf [A, C] and anyOf [C, A] on %v", value)
		for _, id := range []ir.TypeID{"type/A", "type/B", "type/C"} {
			assert.Equal(t, ir.MatchUnknown, answers[id], "%s on %v", id, value)
		}
	}
}

// chainTypes is a chain of n aliases over a bounded integer, I1 over I0 and
// each next over the one before, the shape many defaults over one chain read.
func chainTypes(count int) ir.TypeRegistry {
	registry := admissionTypes(aliasOf("type/I0", primitiveRef(ir.PrimitiveInteger), &ir.Constraints{Max: new(ir.DecimalLiteral("5"))}))
	for i := 1; i <= count; i++ {
		id := ir.TypeID(fmt.Sprintf("type/I%d", i))
		registry[id] = aliasOf(id, refTo(ir.TypeID(fmt.Sprintf("type/I%d", i-1))), nil)
	}
	return registry
}

// TestValueAdmissionReader_ReadsEachChainOnceForManyValues pins one reader
// judging a default on every link of a long chain: its lookups, the alias
// index's included, grow linearly in the chain, each link read once for the
// life of the reader.
func TestValueAdmissionReader_ReadsEachChainOnceForManyValues(t *testing.T) {
	t.Parallel()
	sizes := [3]int{1000, 2000, 4000}
	var costs [3]int
	for i, n := range sizes {
		registry := chainTypes(n)
		reads := 0
		lookup := admissionLookupOf(registry, &reads)
		reader := ir.NewValueChecker(lookup, ir.NewAliasChainIndex(lookup), nil, nil)
		for link := 1; link <= n; link++ {
			id := ir.TypeID(fmt.Sprintf("type/I%d", link))
			assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo(id), numberValue("7")), "%s refuses 7 by I0's maximum", id)
		}
		costs[i] = reads
	}
	costtest.AssertMarginalGrowth(t, sizes, costs, "chain lookups")
}

// unionOfModels is the oneOf type/U of n models, M_i requiring k_i, which
// the object holding k_i alone matches.
func unionOfModels(count int) ir.TypeRegistry {
	registry := admissionTypes()
	union := &ir.Union{ID: "type/U", Exclusive: true, Closed: true}
	for i := range count {
		id := ir.TypeID(fmt.Sprintf("type/M%d", i))
		registry[id] = &ir.Model{ID: id, Properties: []ir.Property{propertyOf(id, fmt.Sprintf("k%d", i), primitiveRef(ir.PrimitiveString), true)}}
		union.Variants = append(union.Variants, ir.Variant{Type: refTo(id)})
	}
	registry[union.ID] = union
	return registry
}

// TestValueAdmissionReader_ReadsEachModelOnceForManyValues pins one reader
// judging many values against a oneOf of many models: its lookups do not grow
// with the values, each model read once for the reader's life, where reading
// them again for each value would grow with the values times the models.
func TestValueAdmissionReader_ReadsEachModelOnceForManyValues(t *testing.T) {
	t.Parallel()
	const models = 50
	var costs [3]int
	for i, values := range []int{models, 2 * models, 4 * models} {
		reads := 0
		lookup := admissionLookupOf(unionOfModels(models), &reads)
		reader := ir.NewValueChecker(lookup, ir.NewAliasChainIndex(lookup), nil, nil)
		for j := range values {
			value := objectOf(fmt.Sprintf("k%d", j%models), textValue("x"))
			require.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/U"), value), "value %d", j)
		}
		costs[i] = reads
	}
	assert.Equal(t, costs[0], costs[2], "lookups for 50, 100 and 200 values over 50 models: %v", costs)
}

// TestValueAdmissionReader_RefusesAVariantLackingARequiredMemberAsItsModelWould
// pins a union's variant refused for a required member an object lacks
// (requiredBy) to the answer opening its model gives: the variant matching
// admits, an object lacking both is refused, as is one lacking a member a
// composed model's base requires, a variant read through an alias of its model
// refuses alike, a model whose composition holds
// an unflattened entry closing a cycle answers unknown, a model a heuristic
// shaped answers a string unknown, and a cyclic alias chain beside a refused
// variant leaves the union unknown; an object of more members than a scan
// reads is read alike.
func TestValueAdmissionReader_RefusesAVariantLackingARequiredMemberAsItsModelWould(t *testing.T) {
	t.Parallel()
	requiring := func(id ir.TypeID, member string) *ir.Model {
		return &ir.Model{ID: id, Properties: []ir.Property{propertyOf(id, member, primitiveRef(ir.PrimitiveString), true)}}
	}
	composed := requiring("type/C", "c")
	composed.Base = new(refTo("type/A"))
	cyclic := requiring("type/cyclic", "a")
	cyclic.Mixins = []ir.TypeRef{refTo("type/through-cycle")}
	inferred := requiring("type/inferred", "a")
	inferred.Provenance.Inferred = "kind-inference"
	assertAdmissions(t, admissionTypes(
		requiring("type/A", "a"), requiring("type/B", "b"),
		admissionUnion("type/A-or-B", true, refTo("type/A"), refTo("type/B")),
		composed, admissionUnion("type/C-or-B", true, refTo("type/C"), refTo("type/B")),
		aliasOf("type/A-alias", refTo("type/A"), nil), admissionUnion("type/A-alias-or-B", true, refTo("type/A-alias"), refTo("type/B")),
		cyclic, admissionUnion("type/through-cycle", false, refTo("type/cyclic")),
		inferred, admissionUnion("type/of-inferred", true, refTo("type/inferred")),
		aliasOf("type/loop-a", refTo("type/loop-b"), nil), aliasOf("type/loop-b", refTo("type/loop-a"), nil),
		admissionUnion("type/loop-or-A", true, refTo("type/loop-a"), refTo("type/A")),
	), []admissionRow{
		{"the variant whose member the object holds", refTo("type/A-or-B"), objectOf("a", textValue("x")), ir.MatchValid},
		{"an object lacking both", refTo("type/A-or-B"), objectOf(), ir.MatchInvalid},
		{"one lacking a member a composed model's base requires", refTo("type/C-or-B"), objectOf("c", textValue("x")), ir.MatchInvalid},
		{"one holding it", refTo("type/C-or-B"), objectOf("a", textValue("x"), "c", textValue("x")), ir.MatchValid},
		{"one A refuses through an alias of it", refTo("type/A-alias-or-B"), objectOf("b", textValue("x")), ir.MatchValid},
		{"a model closing a cycle", refTo("type/through-cycle"), objectOf(), ir.MatchUnknown},
		{"a string, at a model a heuristic shaped", refTo("type/of-inferred"), textValue("x"), ir.MatchUnknown},
		{"an object A refuses, beside a cyclic chain", refTo("type/loop-or-A"), objectOf(), ir.MatchUnknown},
		{"a larger object holding a", refTo("type/A-or-B"), manyMembers("a"), ir.MatchValid},
		{"a larger object holding neither", refTo("type/A-or-B"), manyMembers("z"), ir.MatchInvalid},
	})
}

// manyMembers is an object of more members than an object's scan reads,
// named m0 to m8, and name, each a string.
func manyMembers(name string) ir.Value {
	value := objectOf(name, textValue("x"))
	for i := range 9 {
		value.Object = append(value.Object, ir.ObjectField{Name: fmt.Sprintf("m%d", i), Value: textValue("x")})
	}
	return value
}

// TestValueAdmissionReader_JudgesAOneOfOfModelsInAllocationsItsVariantsDoNotGrow
// pins a variant refused for a required member an object lacks without its
// model opened: judging an object against a oneOf of 64 models, each requiring
// a member of its own, allocates no more than against one of 2, where opening
// each model grows the walk's state with the variants. It is not run in
// parallel: AllocsPerRun measures the process.
func TestValueAdmissionReader_JudgesAOneOfOfModelsInAllocationsItsVariantsDoNotGrow(t *testing.T) {
	var allocations [2]float64
	for i, models := range []int{2, 64} {
		reader := readerOver(unionOfModels(models), nil)
		value := objectOf("k1", textValue("x"))
		require.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/U"), value))
		allocations[i] = testing.AllocsPerRun(20, func() { _, _, _ = reader.Check(refTo("type/U"), nil, value, math.MaxInt) })
	}
	assert.Equal(t, allocations[0], allocations[1], "allocations against 2 and 64 variants")
}

// TestValueAdmissionReader_TakesAJudgmentForEachTypeAndValueNode pins what
// Admits counts: one judgment for a leaf, three for a oneOf of two primitives,
// the union and each variant, and three for a list of two integers, the list
// and each element. Within that many it answers as unbounded Admits does,
// spending them all, and one fewer stops it, unknown, as does a negative
// limit.
func TestValueAdmissionReader_TakesAJudgmentForEachTypeAndValueNode(t *testing.T) {
	t.Parallel()
	registry := admissionTypes(
		admissionUnion("type/int-or-text", true, primitiveRef(ir.PrimitiveInteger), primitiveRef(ir.PrimitiveString)),
		&ir.List{ID: "type/integers", ElementType: primitiveRef(ir.PrimitiveInteger)},
	)
	reader := readerOver(registry, nil)
	for _, tc := range []struct {
		row       admissionRow
		judgments int
	}{
		{admissionRow{"a leaf", primitiveRef(ir.PrimitiveString), textValue("a"), ir.MatchValid}, 1},
		{admissionRow{"a union", refTo("type/int-or-text"), numberValue("3"), ir.MatchValid}, 3},
		{admissionRow{"a list", refTo("type/integers"), listValueOf(numberValue("1"), textValue("2")), ir.MatchInvalid}, 3},
	} {
		admission, spent, ok := reader.Check(tc.row.ref, nil, tc.row.value, tc.judgments+2)
		assert.Equal(t, []any{tc.row.want, tc.judgments, true}, []any{admission, spent, ok}, "%s, with judgments to spare", tc.row.name)
		admission, spent, ok = reader.Check(tc.row.ref, nil, tc.row.value, tc.judgments)
		assert.Equal(t, []any{tc.row.want, tc.judgments, true}, []any{admission, spent, ok}, "%s, within them", tc.row.name)
		admission, spent, ok = reader.Check(tc.row.ref, nil, tc.row.value, tc.judgments-1)
		assert.Equal(t, []any{ir.MatchUnknown, tc.judgments - 1, false}, []any{admission, spent, ok}, "%s, one short", tc.row.name)
		admission, spent, ok = reader.Check(tc.row.ref, nil, tc.row.value, -1)
		assert.Equal(t, []any{ir.MatchUnknown, 0, false}, []any{admission, spent, ok}, "%s, below none", tc.row.name)
	}
}

// TestValueAdmissionReader_ReadsAnEnumsMembersOnce pins an enum's members
// read once for every value judged: a member listed after a first judgment is
// read neither by that reader nor by one it makes Fresh, which shares what it
// read of them, and a new reader reads it.
func TestValueAdmissionReader_ReadsAnEnumsMembersOnce(t *testing.T) {
	t.Parallel()
	enum := &ir.Enum{ID: "type/E", ValueType: ir.PrimitiveString, Closed: true, Members: []ir.EnumMember{{Value: textValue("red")}}}
	registry := admissionTypes(enum)
	reader := readerOver(registry, nil)
	require.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/E"), textValue("green")))

	enum.Members = append(enum.Members, ir.EnumMember{Value: textValue("green")})
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/E"), textValue("green")), "the members as the reader first read them")
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader.ResetModels(), refTo("type/E"), textValue("green")), "and as a Fresh reader shares them")
	assert.Equal(t, ir.MatchValid, admitsOf(readerOver(registry, nil), refTo("type/E"), textValue("green")), "a new reader reads them anew")
}

// nestedUnionTypes is the nesting of d unions, L_j oneOf [A_j, B_j], each a
// closed model declaring x of L_j+1 and a member named for its side, L_d an
// alias of string.
func nestedUnionTypes(d int) ir.TypeRegistry {
	registry := admissionTypes()
	for j := range d {
		next := refTo(ir.TypeID(fmt.Sprintf("type/L%d", j+1)))
		for _, side := range []string{"A", "B"} {
			id := ir.TypeID(fmt.Sprintf("type/%s%d", side, j))
			registry[id] = &ir.Model{ID: id, AdditionalPropertiesMode: ir.AdditionalClosed, Properties: []ir.Property{
				propertyOf(id, "x", next, false), propertyOf(id, side, primitiveRef(ir.PrimitiveString), false),
			}}
		}
		union := admissionUnion(ir.TypeID(fmt.Sprintf("type/L%d", j)), true,
			refTo(ir.TypeID(fmt.Sprintf("type/A%d", j))), refTo(ir.TypeID(fmt.Sprintf("type/B%d", j))))
		registry[union.ID] = union
	}
	id := ir.TypeID(fmt.Sprintf("type/L%d", d))
	registry[id] = aliasOf(id, primitiveRef(ir.PrimitiveString), nil)
	return registry
}

// TestValueAdmissionReader_JudgesNestedUnionsInLinearSteps pins the memo of a
// closed component's answers: nested unions over a nested value, every variant
// judged, which without it doubles the judgments at each level, read the
// registry linearly in the depth, and A_j alone admitting each level.
func TestValueAdmissionReader_JudgesNestedUnionsInLinearSteps(t *testing.T) {
	t.Parallel()
	sizes := [3]int{4, 8, 16}
	var costs [3]int
	for i, d := range sizes {
		value := textValue("leaf")
		for range d {
			value = objectOf("x", value, "A", textValue("a"))
		}
		reads := 0
		lookup := admissionLookupOf(nestedUnionTypes(d), &reads)
		reader := ir.NewValueChecker(lookup, ir.NewAliasChainIndex(lookup), nil, nil)
		assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/L0"), value), "B_j refuses the member A at each level")
		costs[i] = reads
	}
	costtest.AssertMarginalGrowth(t, sizes, costs, "nested union lookups")
}

// TestValueAdmissionReader_HoldsAModelAsItReadItUntilFresh pins what one reader
// holds between calls: a model as it first read it, so a member required since
// goes unread by the next call, while a Fresh reader reads it as it is, as it
// does an Unmodeled entry kept on the model since and a model registered in its
// place since.
func TestValueAdmissionReader_HoldsAModelAsItReadItUntilFresh(t *testing.T) {
	t.Parallel()
	model := &ir.Model{ID: "type/M", Properties: []ir.Property{propertyOf("type/M", "a", primitiveRef(ir.PrimitiveString), false)}}
	registry := admissionTypes(model, aliasOf("type/M-alias", refTo("type/M"), nil))
	reader := readerOver(registry, nil)
	value := objectOf("a", textValue("x"))
	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/M-alias"), value))

	model.Properties = append(model.Properties, propertyOf("type/M", "b", primitiveRef(ir.PrimitiveString), true))
	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/M-alias"), value), "the model as the reader first read it")
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader.ResetModels(), refTo("type/M-alias"), value), "a member required since")

	model.Properties = model.Properties[:1]
	model.Unmodeled = ir.Unmodeled{"not": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{}`)}}
	assert.Equal(t, ir.MatchUnknown, admitsOf(reader.ResetModels(), refTo("type/M-alias"), value), "an entry kept since")

	registry["type/M"] = &ir.Model{ID: "type/M", Properties: []ir.Property{propertyOf("type/M", "b", primitiveRef(ir.PrimitiveString), true)}}
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader.ResetModels(), refTo("type/M-alias"), value), "a model registered in its place since")
}

// TestValueAdmissionReader_JudgesAPositionsOwnBoundsBesideItsType pins Admits
// with position bounds: a value is judged against the type and against the
// bounds the position declares beside it, each binding a value of its kind, a
// pattern outside the subset ir reads leaving a yes unknown, over a leaf, an
// enum whose own bound refuses one of its members, and a list a walk of the
// value judges.
func TestValueAdmissionReader_JudgesAPositionsOwnBoundsBesideItsType(t *testing.T) {
	t.Parallel()
	registry := admissionTypes(
		&ir.Enum{ID: "type/capped", ValueType: ir.PrimitiveInteger, Closed: true,
			Members: []ir.EnumMember{{Value: numberValue("1")}, {Value: numberValue("2")}}, Constraints: &ir.Constraints{Max: new(ir.DecimalLiteral("1"))}},
		&ir.List{ID: "type/list", ElementType: primitiveRef(ir.PrimitiveInteger)},
		&ir.List{ID: "type/list-of-ghosts", ElementType: refTo("type/ghost")},
	)
	reader := readerOver(registry, nil)
	atMostOne := &ir.Constraints{Max: new(ir.DecimalLiteral("1"))}
	for _, tc := range []struct {
		name  string
		ref   ir.TypeRef
		own   *ir.Constraints
		value ir.Value
		want  ir.MatchResult
	}{
		{"within the position's bound", primitiveRef(ir.PrimitiveInteger), atMostOne, numberValue("1"), ir.MatchValid},
		{"past it, though the type admits it", primitiveRef(ir.PrimitiveInteger), atMostOne, numberValue("2"), ir.MatchInvalid},
		{"of a kind the type refuses, within it", primitiveRef(ir.PrimitiveInteger), atMostOne, textValue("1"), ir.MatchInvalid},
		{"a pattern the value matches", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^a"}, textValue("a"), ir.MatchValid},
		{"a pattern the value does not match", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^a"}, textValue("b"), ir.MatchInvalid},
		{"a pattern outside the subset ir reads", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^(?=a)"}, textValue("a"), ir.MatchUnknown},
		{"null at a nullable reference, which no bound binds", nullableTo(ir.PrimitiveTypeID(ir.PrimitiveString)),
			&ir.Constraints{MinLength: new(int64(1))}, nullValue(), ir.MatchValid},
		{"an enum's member its own bound refuses", refTo("type/capped"), nil, numberValue("2"), ir.MatchInvalid},
		{"the member it admits", refTo("type/capped"), nil, numberValue("1"), ir.MatchValid},
		{"a list within the position's count", refTo("type/list"), &ir.Constraints{MaxItems: new(int64(1))},
			listValueOf(numberValue("1")), ir.MatchValid},
		{"a list past it", refTo("type/list"), &ir.Constraints{MaxItems: new(int64(1))},
			listValueOf(numberValue("1"), numberValue("2")), ir.MatchInvalid},
		{"repeated items where the position holds them distinct", refTo("type/list"), &ir.Constraints{UniqueItems: true},
			listValueOf(numberValue("1"), numberValue("1e0")), ir.MatchInvalid},
		{"an element of a type the registry does not hold", refTo("type/list-of-ghosts"), nil,
			listValueOf(numberValue("1")), ir.MatchUnknown},
		{"a value of that type", refTo("type/ghost"), nil, numberValue("1"), ir.MatchUnknown},
	} {
		assert.Equal(t, tc.want, admitsAt(reader, tc.ref, tc.own, tc.value), tc.name)
	}
}

// TestValueAdmissionReader_JudgesALeafWithoutAllocating holds the claim that
// judging a value of a primitive, an alias bounding one, an enum or a literal
// allocates nothing of the reader's own, the path every scalar default of a
// document takes; a number spelled with a point is left out, as reading it
// (ir.DecimalLiteral.Decimal) allocates. It is not run in parallel: AllocsPerRun
// measures the process.
func TestValueAdmissionReader_JudgesALeafWithoutAllocating(t *testing.T) {
	registry := admissionTypes(
		aliasOf("type/short", primitiveRef(ir.PrimitiveString), &ir.Constraints{MaxLength: new(int64(5))}),
		&ir.Enum{ID: "type/colors", ValueType: ir.PrimitiveString, Closed: true,
			Members: []ir.EnumMember{{Value: textValue("red")}, {Value: textValue("green")}}},
		&ir.Literal{ID: "type/one", Value: numberValue("1")},
	)
	reader := readerOver(registry, nil)
	own := &ir.Constraints{MinLength: new(int64(1)), MaxLength: new(int64(10))}
	for _, row := range []admissionRow{
		{"a primitive", primitiveRef(ir.PrimitiveString), textValue("d"), ir.MatchValid},
		{"an alias bounding one", refTo("type/short"), textValue("d"), ir.MatchValid},
		{"an enum", refTo("type/colors"), textValue("green"), ir.MatchValid},
		{"a literal", refTo("type/one"), numberValue("1e0"), ir.MatchValid},
	} {
		require.Equal(t, row.want, admitsAt(reader, row.ref, own, row.value), row.name)
		allocations := testing.AllocsPerRun(20, func() { _, _, _ = reader.Check(row.ref, own, row.value, math.MaxInt) })
		assert.Zero(t, allocations, row.name)
	}
}

// TestValueAdmissionReader_ComparesTwoScalarsAsTheirSpellingsWould pins the
// comparison of a literal's or an enum member's scalar value with the value
// judged, made without spelling either: one kind and value alike, a number by
// its magnitude, and two kinds or two values apart, a number no Decimal holds
// left unknown.
func TestValueAdmissionReader_ComparesTwoScalarsAsTheirSpellingsWould(t *testing.T) {
	t.Parallel()
	registry := admissionTypes(
		&ir.Literal{ID: "type/text", Value: textValue("red")},
		&ir.Literal{ID: "type/number", Value: numberValue("1")},
		&ir.Literal{ID: "type/true", Value: boolValue(true)},
		&ir.Literal{ID: "type/null", Value: nullValue()},
	)
	assertAdmissions(t, registry, []admissionRow{
		{"the text", refTo("type/text"), textValue("red"), ir.MatchValid},
		{"another text", refTo("type/text"), textValue("green"), ir.MatchInvalid},
		{"the number spelled otherwise", refTo("type/number"), numberValue("1e0"), ir.MatchValid},
		{"another number", refTo("type/number"), numberValue("2"), ir.MatchInvalid},
		{"the text the number spells", refTo("type/number"), textValue("1"), ir.MatchInvalid},
		{"a number no Decimal holds", refTo("type/number"), numberValue("1p4"), ir.MatchUnknown},
		{"the bool", refTo("type/true"), boolValue(true), ir.MatchValid},
		{"the other bool", refTo("type/true"), boolValue(false), ir.MatchInvalid},
		{"null, the literal's value", refTo("type/null"), nullValue(), ir.MatchValid},
	})
}

// TestValueAdmissionReader_NilZeroAndLimitBounds pins nil/zero safety,
// CheckConstraints pattern-cache reuse, limit <= 0 guarding, and budget
// charging for UniqueItems canonicalization, container walks, and model
// fields/closures.
func TestValueAdmissionReader_NilZeroAndLimitBounds(t *testing.T) {
	t.Parallel()
	// Nil, zero, and nil-lookup readers behave like an empty registry and never panic.
	for name, reader := range map[string]*ir.ValueChecker{
		"nil reader":        nil,
		"zero reader":       {},
		"nil lookup reader": ir.NewValueChecker(nil, nil, nil, nil),
	} {
		admission, spent, ok := reader.Check(nullableTo("type/any"), &ir.Constraints{MinLength: new(int64(1))}, nullValue(), 0)
		assert.Equal(t, []any{ir.MatchValid, 0, true}, []any{admission, spent, ok}, "%s: nullable null at limit 0", name)

		admission, spent, ok = reader.Check(nullableTo("type/any"), nil, nullValue(), -1)
		assert.Equal(t, []any{ir.MatchUnknown, 0, false}, []any{admission, spent, ok}, "%s: nullable null at limit -1", name)

		admission, spent, ok = reader.Check(refTo("type/missing"), &ir.Constraints{MinLength: new(int64(3))}, textValue("a"), 10)
		assert.Equal(t, []any{ir.MatchInvalid, 0, true}, []any{admission, spent, ok}, "%s: own constraint refuses", name)

		admission, _, ok = reader.Check(refTo("type/missing"), &ir.Constraints{Pattern: "^a"}, textValue("b"), 10)
		assert.Equal(t, []any{ir.MatchInvalid, true}, []any{admission, ok}, "%s: own pattern refuses", name)

		assert.Equal(t, ir.MatchInvalid, reader.CheckConstraints(&ir.Constraints{Pattern: "^a"}, textValue("b")), "%s: CheckConstraints", name)
		assert.Equal(t, ir.MatchValid, admitsOf(reader.ResetModels(), nullableTo("type/any"), nullValue()), "%s: Fresh", name)
	}

	// limit == 0 rejects non-null values before compiling patterns.
	cache := ir.NewPatternCache(100)
	registry := admissionTypes(
		&ir.List{ID: "type/list", ElementType: primitiveRef(ir.PrimitiveAny)},
		&ir.Tuple{ID: "type/tuple", ElementTypes: []ir.TypeRef{primitiveRef(ir.PrimitiveInteger), primitiveRef(ir.PrimitiveInteger)}},
		&ir.Map{ID: "type/map", Value: primitiveRef(ir.PrimitiveInteger)},
		&ir.Literal{ID: "type/litList", Value: listValueOf(numberValue("1"), numberValue("2"))},
		&ir.Model{ID: "type/base", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
			Properties: []ir.Property{propertyOf("type/base", "a", primitiveRef(ir.PrimitiveString), false)}},
		&ir.Model{ID: "type/child", Base: new(refTo("type/base")), AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
			Properties: []ir.Property{
				propertyOf("type/child", "a", primitiveRef(ir.PrimitiveString), false),
				propertyOf("type/child", "b", primitiveRef(ir.PrimitiveString), false),
			}},
	)
	reader := ir.NewValueChecker(registry.Lookup, nil, nil, cache)
	admission, spent, ok := reader.Check(primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^a"}, textValue("a"), 0)
	assert.Equal(t, []any{ir.MatchUnknown, 0, false}, []any{admission, spent, ok}, "limit 0 skips work")
	assert.Equal(t, 100, cache.BudgetLeft(), "limit 0 does not compile pattern")

	// CheckConstraints reuses reader's PatternCache.
	assert.Equal(t, ir.MatchValid, reader.CheckConstraints(&ir.Constraints{Pattern: "^a"}, textValue("ab")))
	assert.Equal(t, 98, cache.BudgetLeft(), "CheckConstraints spends compile budget once")
	assert.Equal(t, ir.MatchInvalid, reader.CheckConstraints(&ir.Constraints{Pattern: "^a"}, textValue("b")))
	assert.Equal(t, 98, cache.BudgetLeft(), "CheckConstraints reuses cached pattern")

	// UniqueItems charges canonicalized nodes against the judgment limit.
	deep := listValueOf(nestedListValue(20), nestedListValue(20))
	admission, spent, ok = reader.Check(refTo("type/list"), &ir.Constraints{UniqueItems: true}, deep, 10)
	assert.Equal(t, []any{ir.MatchUnknown, 10, false}, []any{admission, spent, ok}, "UniqueItems halts on budget exhaustion")
	admission, _, ok = reader.Check(refTo("type/list"), &ir.Constraints{UniqueItems: true}, listValueOf(numberValue("1"), numberValue("1e0")), 10)
	assert.Equal(t, []any{ir.MatchInvalid, true}, []any{admission, ok}, "UniqueItems completes within budget")

	// Composite Literal canonicalization also respects judgment limit.
	admission, _, ok = reader.Check(refTo("type/litList"), nil, listValueOf(numberValue("1"), numberValue("2")), 2)
	assert.Equal(t, []any{ir.MatchUnknown, false}, []any{admission, ok}, "literal list canonicalization stops at budget")

	// Container mid-loop budget exhaustion (tuple and map).
	admission, _, ok = reader.Check(refTo("type/tuple"), nil, listValueOf(numberValue("1"), numberValue("2")), 2)
	assert.Equal(t, []any{ir.MatchUnknown, false}, []any{admission, ok}, "tuple stops mid-loop on budget")
	admission, _, ok = reader.Check(refTo("type/map"), nil, objectOf("x", numberValue("1"), "y", numberValue("2")), 2)
	assert.Equal(t, []any{ir.MatchUnknown, false}, []any{admission, ok}, "map stops mid-loop on budget")

	// Model memberAnswer charges declared, overridden, and composition closure checks,
	// and evaluatedAnswer memoizes across multiple undeclared fields.
	obj := objectOf("a", textValue("x"), "u1", textValue("y"), "u2", textValue("z"))
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/child"), obj), "closed after composition refuses undeclared fields")
	for limit := 1; limit <= 8; limit++ {
		admission, _, ok = reader.Check(refTo("type/child"), nil, obj, limit)
		if !ok {
			assert.Equal(t, ir.MatchUnknown, admission, "exhausted at limit %d", limit)
		}
	}
}

// TestValueAdmissionReader_AliasUnmodeledAndWireRewrite pins that an
// intermediate alias scalar carrying validation_only or degraded_lowering
// Unmodeled entries keeps AdditionalClosedAfterComposition from refusing
// undeclared members, whereas ReasonUnimplemented on a composed model or alias does
// not suppress MatchInvalid, and that an alias encoding rewriting WireType away
// from its Base turns a positive answer into MatchUnknown.
func TestValueAdmissionReader_AliasUnmodeledAndWireRewrite(t *testing.T) {
	t.Parallel()
	aliasWithValidation := aliasOf("type/aliasValidation", refTo("type/base"), nil)
	aliasWithValidation.Unmodeled = ir.Unmodeled{
		"openapi:if-then-else": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"if":{}}`)},
	}
	aliasWithDegraded := aliasOf("type/aliasDegraded", refTo("type/base"), nil)
	aliasWithDegraded.Unmodeled = ir.Unmodeled{
		"openapi:patternProperties": {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`{}`)},
	}
	aliasWithNoHome := aliasOf("type/aliasNoHome", refTo("type/base"), nil)
	aliasWithNoHome.Unmodeled = ir.Unmodeled{
		"openapi:readOnly": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`true`)},
	}
	baseWithNoHome := &ir.Model{
		ID:         "type/baseNoHome",
		Properties: []ir.Property{propertyOf("type/baseNoHome", "id", primitiveRef(ir.PrimitiveString), false)},
		Unmodeled:  ir.Unmodeled{"openapi:readOnly": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`true`)}},
	}
	baseWithDegraded := &ir.Model{
		ID:         "type/baseDegraded",
		Properties: []ir.Property{propertyOf("type/baseDegraded", "id", primitiveRef(ir.PrimitiveString), false)},
		Unmodeled:  ir.Unmodeled{"openapi:patternProperties": {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`{}`)}},
	}
	wireRewrite := aliasOf("type/wireRewrite", primitiveRef(ir.PrimitiveInteger), nil)
	wireRewrite.Encoding = &ir.Encoding{
		Name:     "decimal-string",
		WireType: new(primitiveRef(ir.PrimitiveString)),
	}
	registry := admissionTypes(
		&ir.Model{ID: "type/base", Properties: []ir.Property{propertyOf("type/base", "id", primitiveRef(ir.PrimitiveString), false)}},
		baseWithNoHome,
		baseWithDegraded,
		aliasWithValidation,
		aliasWithDegraded,
		aliasWithNoHome,
		&ir.Model{ID: "type/childValidation", Base: new(refTo("type/aliasValidation")), AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition},
		&ir.Model{ID: "type/childDegraded", Base: new(refTo("type/aliasDegraded")), AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition},
		&ir.Model{ID: "type/childModelDegraded", Base: new(refTo("type/baseDegraded")), AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition},
		&ir.Model{ID: "type/childNoHome", Base: new(refTo("type/aliasNoHome")), AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition},
		&ir.Model{ID: "type/childModelNoHome", Base: new(refTo("type/baseNoHome")), AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition},
		wireRewrite,
	)
	noSource := readerOver(registry, nil)
	extra := objectOf("id", textValue("1"), "extra", textValue("x"))
	assert.Equal(t, ir.MatchUnknown, admitsOf(noSource, refTo("type/childValidation"), objectOf("id", textValue("1"))),
		"validation_only on composed alias scalar prevents positive admission even with no extra members")
	assert.Equal(t, ir.MatchUnknown, admitsOf(noSource, refTo("type/childValidation"), extra),
		"validation_only on composed alias scalar prevents unevaluated refusal")
	assert.Equal(t, ir.MatchUnknown, admitsOf(noSource, refTo("type/childDegraded"), extra),
		"degraded_lowering on composed alias scalar prevents unevaluated refusal")
	assert.Equal(t, ir.MatchUnknown, admitsOf(noSource, refTo("type/childModelDegraded"), extra),
		"degraded_lowering on composed model prevents unevaluated refusal")
	assert.Equal(t, ir.MatchInvalid, admitsOf(noSource, refTo("type/childNoHome"), extra),
		"unimplemented on composed alias scalar does not suppress unevaluated refusal")
	assert.Equal(t, ir.MatchInvalid, admitsOf(noSource, refTo("type/childModelNoHome"), extra),
		"unimplemented on composed model does not suppress unevaluated refusal")
	var entries, codes int
	withSource := readerOver(registry, recordingSourceFormat{
		answer:  ir.MatchValid,
		entries: &entries,
		codes:   &codes,
	})
	assert.Equal(t, ir.MatchInvalid, admitsOf(withSource, refTo("type/childNoHome"), extra),
		"unimplemented on composed alias scalar with admitting source format still refuses undeclared member")
	assert.Equal(t, ir.MatchInvalid, admitsOf(withSource, refTo("type/childModelNoHome"), extra),
		"unimplemented on composed model with admitting source format still refuses undeclared member")
	assert.Equal(t, ir.MatchUnknown, admitsOf(withSource, refTo("type/wireRewrite"), numberValue("42")),
		"encoding whose WireType differs from scalar Base turns yes into unknown")
	assert.Positive(t, codes, "source format was consulted for the encoding before WireType uncertainty")
}

// TestValueAdmissionReader_RequiredMembersOnLargeObjects pins required-member
// lookup across the smallObject map-index threshold (>8 object members).
func TestValueAdmissionReader_RequiredMembersOnLargeObjects(t *testing.T) {
	t.Parallel()
	registry := admissionTypes(
		&ir.Model{ID: "type/req", RequiredProperties: []string{"k09", "missing"}},
	)
	fields := make([]ir.ObjectField, 0, 11)
	for i := range 10 {
		fields = append(fields, ir.ObjectField{Name: fmt.Sprintf("k%02d", i), Value: textValue("v")})
	}
	reader := readerOver(registry, nil)
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/req"), ir.Value{Kind: ir.ValueObject, Object: fields}),
		"large object missing a required member is refused")
	fields = append(fields, ir.ObjectField{Name: "missing", Value: textValue("v")})
	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/req"), ir.Value{Kind: ir.ValueObject, Object: fields}),
		"large object holding every required member is admitted")
}

// TestValueAdmissionReader_LargeObjectRequiredMembersScaleLinearly pins the
// smallObject map-index path for objects larger than eight members: warm
// admission allocates the member index once per call, so allocated bytes grow
// linearly across 50, 100 and 200 required members rather than staying flat
// (linear scan) or growing quadratically. It does not run in parallel, since
// MemStats totals are process-wide.
func TestValueAdmissionReader_LargeObjectRequiredMembersScaleLinearly(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	sizes := [3]int{50, 100, 200}
	var bytes [3]uint64
	for i, count := range sizes {
		required := make([]string, count)
		fields := make([]ir.ObjectField, count)
		for j := range count {
			name := fmt.Sprintf("k%03d", j)
			required[j] = name
			fields[j] = ir.ObjectField{Name: name, Value: textValue("v")}
		}
		registry := admissionTypes(&ir.Model{ID: "type/M", RequiredProperties: required})
		reader := readerOver(registry, nil)
		value := ir.Value{Kind: ir.ValueObject, Object: fields}
		require.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/M"), value), "warm up reader at %d members", count)
		var admission ir.MatchResult
		var ok bool
		bytes[i] = minAllocBytes(func() {
			admission, _, ok = reader.Check(refTo("type/M"), nil, value, math.MaxInt)
		})
		require.True(t, ok, "admits at %d members completed within budget", count)
		require.Equal(t, ir.MatchValid, admission, "object holding all %d required members is admitted", count)
	}
	costtest.AssertMarginalGrowth(t, sizes, bytes, "large-object member index bytes")
}

// deepModelChain builds a chain type/M0 <- type/M1 <- ... <- type/M{n-1} where
// each model declares one string property of its own and type/M0 is closed
// after composition.
func deepModelChain(count int) ir.TypeRegistry {
	registry := admissionTypes()
	for i := range count {
		id := ir.TypeID(fmt.Sprintf("type/M%d", i))
		chainModel := &ir.Model{
			ID:         id,
			Properties: []ir.Property{propertyOf(id, fmt.Sprintf("p%d", i), primitiveRef(ir.PrimitiveString), false)},
		}
		if i == 0 {
			chainModel.AdditionalPropertiesMode = ir.AdditionalClosedAfterComposition
		} else {
			chainModel.Base = new(refTo(ir.TypeID(fmt.Sprintf("type/M%d", i-1))))
		}
		registry[id] = chainModel
	}
	return registry
}

// diamondModelChain builds a chain of count diamond rungs
// type/D0 <- {type/L1, type/R1} <- type/D1 <- ... <- type/D{count} where D0 is
// closed after composition and each rung declares distinct string properties.
func diamondModelChain(rungs int) (ir.TypeRegistry, ir.TypeID, ir.Value) {
	registry := admissionTypes()
	text := primitiveRef(ir.PrimitiveString)
	fields := make([]ir.ObjectField, 0, 3*rungs+1)
	registry["type/D0"] = &ir.Model{
		ID:                       "type/D0",
		Properties:               []ir.Property{propertyOf("type/D0", "d0", text, false)},
		AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
	}
	fields = append(fields, ir.ObjectField{Name: "d0", Value: textValue("v")})
	for i := 1; i <= rungs; i++ {
		prev := ir.TypeID(fmt.Sprintf("type/D%d", i-1))
		leftID := ir.TypeID(fmt.Sprintf("type/L%d", i))
		rightID := ir.TypeID(fmt.Sprintf("type/R%d", i))
		joinID := ir.TypeID(fmt.Sprintf("type/D%d", i))
		leftProp := fmt.Sprintf("l%d", i)
		rightProp := fmt.Sprintf("r%d", i)
		joinProp := fmt.Sprintf("d%d", i)
		registry[leftID] = &ir.Model{
			ID:         leftID,
			Base:       new(refTo(prev)),
			Properties: []ir.Property{propertyOf(leftID, leftProp, text, false)},
		}
		registry[rightID] = &ir.Model{
			ID:         rightID,
			Base:       new(refTo(prev)),
			Properties: []ir.Property{propertyOf(rightID, rightProp, text, false)},
		}
		registry[joinID] = &ir.Model{
			ID:         joinID,
			Base:       new(refTo(leftID)),
			Mixins:     []ir.TypeRef{refTo(rightID)},
			Properties: []ir.Property{propertyOf(joinID, joinProp, text, false)},
		}
		fields = append(fields,
			ir.ObjectField{Name: leftProp, Value: textValue("v")},
			ir.ObjectField{Name: rightProp, Value: textValue("v")},
			ir.ObjectField{Name: joinProp, Value: textValue("v")},
		)
	}
	topID := ir.TypeID(fmt.Sprintf("type/D%d", rungs))
	return registry, topID, ir.Value{Kind: ir.ValueObject, Object: fields}
}

// forkedTreeModels builds a spine type/S0 <- ... <- type/S{count-1} with a
// forked leaf type/Leaf{i} extending each type/S{i}, returning the registry,
// the deepest leaf, and a full object holding every spine and leaf property.
func forkedTreeModels(count int) (ir.TypeRegistry, ir.TypeID, ir.Value) {
	registry := admissionTypes()
	text := primitiveRef(ir.PrimitiveString)
	fields := make([]ir.ObjectField, 0, count+1)
	for i := range count {
		spineID := ir.TypeID(fmt.Sprintf("type/S%d", i))
		spineProp := fmt.Sprintf("s%d", i)
		spine := &ir.Model{
			ID:         spineID,
			Properties: []ir.Property{propertyOf(spineID, spineProp, text, false)},
		}
		if i > 0 {
			spine.Base = new(refTo(ir.TypeID(fmt.Sprintf("type/S%d", i-1))))
		}
		registry[spineID] = spine
		leafID := ir.TypeID(fmt.Sprintf("type/Leaf%d", i))
		leafProp := fmt.Sprintf("leaf%d", i)
		registry[leafID] = &ir.Model{
			ID:         leafID,
			Base:       new(refTo(spineID)),
			Properties: []ir.Property{propertyOf(leafID, leafProp, text, false)},
		}
		fields = append(fields, ir.ObjectField{Name: spineProp, Value: textValue("v")})
	}
	deepestLeaf := ir.TypeID(fmt.Sprintf("type/Leaf%d", count-1))
	fields = append(fields, ir.ObjectField{Name: fmt.Sprintf("leaf%d", count-1), Value: textValue("v")})
	return registry, deepestLeaf, ir.Value{Kind: ir.ValueObject, Object: fields}
}

// twoChainsSharedProps builds two independent chains A0..A{count-1} and
// B0..B{count-1} that declare the same property wire names p0..p{count-1}.
func twoChainsSharedProps(count int) (ir.TypeRegistry, ir.Value) {
	registry := admissionTypes()
	text := primitiveRef(ir.PrimitiveString)
	fields := make([]ir.ObjectField, count)
	for _, prefix := range []string{"A", "B"} {
		for i := range count {
			id := ir.TypeID(fmt.Sprintf("type/%s%d", prefix, i))
			prop := fmt.Sprintf("p%d", i)
			node := &ir.Model{
				ID:         id,
				Properties: []ir.Property{propertyOf(id, prop, text, false)},
			}
			if i > 0 {
				node.Base = new(refTo(ir.TypeID(fmt.Sprintf("type/%s%d", prefix, i-1))))
			}
			registry[id] = node
			if prefix == "A" {
				fields[i] = ir.ObjectField{Name: prop, Value: textValue("v")}
			}
		}
	}
	return registry, ir.Value{Kind: ir.ValueObject, Object: fields}
}

// TestValueAdmissionReader_DeepModelChainObjectExamplesScaleLinearly pins that
// judging object examples on deep chains, ancestor queries from the chain tip,
// diamond chains, forked trees, and two chains sharing property names all scale
// linearly across n = 200, 400, 800 and stop immediately under a tight budget.
// It does not run in parallel because MemStats totals are process-wide.
func TestValueAdmissionReader_DeepModelChainObjectExamplesScaleLinearly(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	sizes := [3]int{200, 400, 800}

	t.Run("deep chain per model and tip ancestor queries", func(t *testing.T) {
		var lookupCosts [3]int
		var allocatedBytes [3]uint64
		for i, count := range sizes {
			registry := deepModelChain(count)
			examples := make([]ir.Value, count)
			for j := range count {
				examples[j] = objectOf("p0", textValue("v"), fmt.Sprintf("p%d", j), textValue("v"))
			}
			tipID := ir.TypeID(fmt.Sprintf("type/M%d", count-1))
			run := func() int {
				reads := 0
				lookup := admissionLookupOf(registry, &reads)
				reader := ir.NewValueChecker(lookup, ir.NewAliasChainIndex(lookup), nil, nil)
				for j := range count {
					id := ir.TypeID(fmt.Sprintf("type/M%d", j))
					want := ir.MatchInvalid
					if j == 0 {
						want = ir.MatchValid
					}
					require.Equal(t, want, admitsOf(reader, refTo(id), examples[j]), "model %s", id)
					require.Equal(t, want, admitsOf(reader, refTo(tipID), examples[j]), "tip %s with p%d", tipID, j)
				}
				return reads
			}
			lookupCosts[i] = run()
			allocatedBytes[i] = minAllocBytes(func() { _ = run() })
		}
		costtest.AssertMarginalGrowth(t, sizes, lookupCosts, "deep model chain lookups")
		costtest.AssertMarginalGrowth(t, sizes, allocatedBytes, "deep model chain allocated bytes")
	})

	t.Run("diamond full example", func(t *testing.T) {
		var allocatedBytes [3]uint64
		for i, count := range sizes {
			registry, topID, fullObject := diamondModelChain(count / 4)
			run := func() {
				reader := readerOver(registry, nil)
				require.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo(topID), fullObject), "diamond %d full object", count)
				admission, spent, ok := reader.ResetModels().Check(refTo(topID), nil, fullObject, 5)
				require.Equal(t, []any{ir.MatchUnknown, 5, false}, []any{admission, spent, ok}, "diamond %d tight limit", count)
			}
			allocatedBytes[i] = minAllocBytes(run)
		}
		costtest.AssertMarginalGrowth(t, sizes, allocatedBytes, "diamond full example allocated bytes")
	})

	t.Run("forked tree full example", func(t *testing.T) {
		var allocatedBytes [3]uint64
		for i, count := range sizes {
			registry, deepestLeaf, fullObject := forkedTreeModels(count)
			small := make([]ir.Value, count)
			for j := range count {
				small[j] = objectOf(fmt.Sprintf("s%d", j), textValue("v"), fmt.Sprintf("leaf%d", j), textValue("v"))
			}
			run := func() {
				reader := readerOver(registry, nil)
				for j := range count {
					leafID := ir.TypeID(fmt.Sprintf("type/Leaf%d", j))
					require.Equal(t, ir.MatchValid, admitsOf(reader, refTo(leafID), small[j]), "leaf %s", leafID)
				}
				require.Equal(t, ir.MatchValid, admitsOf(reader, refTo(deepestLeaf), fullObject), "deepest leaf full object")
				admission, spent, ok := reader.ResetModels().Check(refTo(deepestLeaf), nil, fullObject, 5)
				require.Equal(t, []any{ir.MatchUnknown, 5, false}, []any{admission, spent, ok}, "forked tree %d tight limit", count)
			}
			allocatedBytes[i] = minAllocBytes(run)
		}
		costtest.AssertMarginalGrowth(t, sizes, allocatedBytes, "forked tree full example allocated bytes")
	})

	t.Run("two chains shared properties", func(t *testing.T) {
		var allocatedBytes [3]uint64
		for i, count := range sizes {
			registry, fullObject := twoChainsSharedProps(count)
			small := make([]ir.Value, count)
			for j := range count {
				small[j] = objectOf("p0", textValue("v"), fmt.Sprintf("p%d", j), textValue("v"))
			}
			tipA := ir.TypeID(fmt.Sprintf("type/A%d", count-1))
			tipB := ir.TypeID(fmt.Sprintf("type/B%d", count-1))
			run := func() {
				reader := readerOver(registry, nil)
				for j := range count {
					require.Equal(t, ir.MatchValid, admitsOf(reader, refTo(ir.TypeID(fmt.Sprintf("type/A%d", j))), small[j]))
					require.Equal(t, ir.MatchValid, admitsOf(reader, refTo(ir.TypeID(fmt.Sprintf("type/B%d", j))), small[j]))
				}
				require.Equal(t, ir.MatchValid, admitsOf(reader, refTo(tipA), fullObject))
				require.Equal(t, ir.MatchValid, admitsOf(reader, refTo(tipB), fullObject))
				admission, spent, ok := reader.ResetModels().Check(refTo(tipA), nil, fullObject, 5)
				require.Equal(t, []any{ir.MatchUnknown, 5, false}, []any{admission, spent, ok}, "two chains %d tight limit", count)
			}
			allocatedBytes[i] = minAllocBytes(run)
		}
		costtest.AssertMarginalGrowth(t, sizes, allocatedBytes, "two chains shared properties allocated bytes")
	})
}

// TestValueAdmissionReader_JudgesDiamondCyclicAndLargeModelCompositions pins
// SCC-memoized composition and flattening across diamond graphs, cyclic models,
// forked branches, overridden properties, large own-property sets, duplicate
// edges, empty targets, and empty AdditionalProperties.
func TestValueAdmissionReader_JudgesDiamondCyclicAndLargeModelCompositions(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	integer := primitiveRef(ir.PrimitiveInteger)
	aliasToBase := aliasOf("type/aliasBase", refTo("type/A"), &ir.Constraints{MinProperties: new(int64(1))})
	plainAlias := aliasOf("type/plainAlias", refTo("type/A"), nil)
	mapTarget := &ir.Map{ID: "type/mapS", Value: text}
	// Diamond D -> {B, C} -> A, where A has Unmodeled, closure, required, and
	// an unflattened Map, and B/C also share the unflattened Map and override x.
	modelA := &ir.Model{
		ID:                       "type/A",
		Properties:               []ir.Property{propertyOf("type/A", "a", text, true), propertyOf("type/A", "shared", text, false)},
		Mixins:                   []ir.TypeRef{refTo("type/mapS"), refTo("type/mapS"), {}},
		Unmodeled:                ir.Unmodeled{"openapi:x-note": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`1`)}},
		AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
	}
	modelB := &ir.Model{
		ID:         "type/B",
		Base:       new(refTo("type/aliasBase")),
		Mixins:     []ir.TypeRef{refTo("type/plainAlias"), refTo("type/mapS")},
		Properties: []ir.Property{propertyOf("type/B", "b", text, true), propertyOf("type/B", "shared", text, false)},
	}
	modelC := &ir.Model{
		ID:         "type/C",
		Base:       new(refTo("type/A")),
		Properties: []ir.Property{propertyOf("type/C", "c", text, true), propertyOf("type/C", "shared", integer, false)},
	}
	modelD := &ir.Model{
		ID:     "type/D",
		Base:   new(refTo("type/B")),
		Mixins: []ir.TypeRef{refTo("type/C")},
	}
	// Cyclic models Cyc1 <-> Cyc2.
	cycleFirst := &ir.Model{ID: "type/Cyc1", Base: new(refTo("type/Cyc2")), Properties: []ir.Property{propertyOf("type/Cyc1", "u", text, true)}}
	cycleSecond := &ir.Model{ID: "type/Cyc2", Base: new(refTo("type/Cyc1")), Properties: []ir.Property{propertyOf("type/Cyc2", "v", text, false)}}
	// Large model (> smallObject own properties) with empty AdditionalProperties.
	largeProperties := make([]ir.Property, 10)
	for i := range largeProperties {
		largeProperties[i] = propertyOf("type/Large", fmt.Sprintf("f%d", i), text, false)
	}
	large := &ir.Model{ID: "type/Large", Properties: largeProperties, AdditionalProperties: &ir.AdditionalProperties{}}

	registry := admissionTypes(mapTarget, aliasToBase, plainAlias, modelA, modelB, modelC, modelD, cycleFirst, cycleSecond, large)
	reader := readerOver(registry, nil)

	// Diamond: missing required property stops branching walk early; conflicting
	// overrides across B (string) and C (integer) refuse both strings and ints.
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/D"), objectOf("a", textValue("x"), "b", textValue("x"))),
		"diamond missing required c is refused")
	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/D"), objectOf("a", textValue("x"), "b", textValue("x"), "c", textValue("x"))),
		"diamond holding all required members is admitted")
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/D"),
		objectOf("a", textValue("x"), "b", textValue("x"), "c", textValue("x"), "shared", textValue("x"))),
		"diamond evaluates every overridden declaration of shared")
	// Forked branch C queries property only B declares (different chainRoot)
	// and property only A declares.
	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/C"), objectOf("a", textValue("x"), "c", textValue("x"), "b", textValue("x"))),
		"forked branch C checks undeclared b through A's map catch-all")
	// Warm hit on multi-owner declaration cache and branching budget exhaustion.
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/D"),
		objectOf("a", textValue("x"), "b", textValue("x"), "c", textValue("x"), "shared", numberValue("1"))),
		"warm multi-owner lookup refuses mismatched type")
	_, _, ok := reader.Check(refTo("type/D"), nil,
		objectOf("a", textValue("x"), "b", textValue("x"), "c", textValue("x"), "shared", textValue("x")), 2)
	assert.False(t, ok, "diamond stops cleanly on short judgment budget")

	// Cyclic composition admits when cycle's required properties hold.
	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/Cyc1"), objectOf("u", textValue("x"), "v", textValue("y"))))
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/Cyc2"), objectOf("v", textValue("y"))))

	// Large own-property index (>8 properties) + empty AdditionalProperties.
	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/Large"), objectOf("f0", textValue("a"), "f9", textValue("b"), "extra", textValue("c"))))
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/Large"), objectOf("f0", numberValue("1"))))
}

// TestValueAdmissionReader_ForkedSiblingsDoNotShareChainDeclarations pins that
// closing forked sibling B before sibling C under shared base A never leaks
// B's property declarations onto C through chainRoot inheritance.
func TestValueAdmissionReader_ForkedSiblingsDoNotShareChainDeclarations(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	integer := primitiveRef(ir.PrimitiveInteger)
	registry := admissionTypes(
		&ir.Model{ID: "type/A", Properties: []ir.Property{propertyOf("type/A", "a", text, false)}},
		&ir.Model{ID: "type/B", Base: new(refTo("type/A")), Properties: []ir.Property{propertyOf("type/B", "b", integer, false)}},
		&ir.Model{ID: "type/C", Base: new(refTo("type/A"))},
	)
	reader := readerOver(registry, nil)
	bothStrings := objectOf("a", textValue("ok"), "b", textValue("ok"))
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/B"), bothStrings), "B closes first and refuses string for integer b")
	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/C"), bothStrings), "C closes second and does not inherit B's b declaration")
}

// TestUnmodeled_HasUnreadAssertion pins that HasUnmodeledConstraint returns true
// only when at least one entry has ReasonValidationOnly or
// ReasonDegradedLowering.
func TestUnmodeled_HasUnreadAssertion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		unmodeled ir.Unmodeled
		want      bool
	}{
		{"nil", nil, false},
		{"empty", ir.Unmodeled{}, false},
		{"vendor extension", ir.Unmodeled{"openapi:x-note": {Reason: ir.ReasonVendorExtension}}, false},
		{"no ir home", ir.Unmodeled{"openapi:readOnly": {Reason: ir.ReasonUnimplemented}}, false},
		{"out of scope", ir.Unmodeled{"smithy:waitable": {Reason: ir.ReasonOutOfScope}}, false},
		{"validation only", ir.Unmodeled{"openapi:if-then-else": {Reason: ir.ReasonValidationOnly}}, true},
		{"degraded lowering", ir.Unmodeled{"openapi:patternProperties": {Reason: ir.ReasonDegradedLowering}}, true},
		{"mixed with validation only", ir.Unmodeled{
			"openapi:x-note":       {Reason: ir.ReasonVendorExtension},
			"openapi:if-then-else": {Reason: ir.ReasonValidationOnly},
		}, true},
	} {
		assert.Equal(t, tc.want, tc.unmodeled.HasUnmodeledConstraint(), tc.name)
	}
}

// TestValueAdmissionReader_CompositionEvaluatesUndeclared pins every node kind,
// alias-chain form, and nil/uninitialized reader guard for
// CompositionEvaluatesUndeclared.
func TestValueAdmissionReader_CompositionEvaluatesUndeclared(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	validationEntry := ir.Unmodeled{"openapi:if-then-else": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{}`)}}
	degradedEntry := ir.Unmodeled{"openapi:patternProperties": {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`{}`)}}
	noHomeEntry := ir.Unmodeled{"openapi:readOnly": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`true`)}}

	aliasValidation := aliasOf("type/aliasValidation", refTo("type/plainClosed"), nil)
	aliasValidation.Unmodeled = validationEntry
	aliasNoHome := aliasOf("type/aliasNoHome", refTo("type/plainClosed"), nil)
	aliasNoHome.Unmodeled = noHomeEntry
	cycleA := aliasOf("type/cycleA", refTo("type/cycleB"), nil)
	cycleB := aliasOf("type/cycleB", refTo("type/cycleA"), nil)

	registry := admissionTypes(
		&ir.Model{ID: "type/plainClosed", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition},
		&ir.Model{ID: "type/modelNoHome", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Unmodeled: noHomeEntry},
		&ir.Model{ID: "type/modelValidation", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Unmodeled: validationEntry},
		&ir.Model{ID: "type/modelDegraded", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition, Unmodeled: degradedEntry},
		&ir.Model{ID: "type/modelCatchAll", AdditionalProperties: &ir.AdditionalProperties{Value: new(text)}},
		&ir.Model{ID: "type/modelPatternCatchAll", AdditionalProperties: &ir.AdditionalProperties{}},
		&ir.Union{ID: "type/union", Closed: true, Variants: []ir.Variant{{Type: refTo("type/plainClosed")}}},
		&ir.Map{ID: "type/map", Value: text},
		&ir.Model{ID: "type/modelComposesUnion", Mixins: []ir.TypeRef{refTo("type/union")}},
		&ir.Model{ID: "type/modelComposesMap", Mixins: []ir.TypeRef{refTo("type/map")}},
		&ir.Model{ID: "type/modelComposesAliasValidation", Base: new(refTo("type/aliasValidation"))},
		&ir.Scalar{ID: "type/opaquePlain"},
		&ir.Scalar{ID: "type/opaqueValidation", Unmodeled: validationEntry},
		&ir.Enum{ID: "type/enumPlain", ValueType: ir.PrimitiveString, Closed: true},
		&ir.Enum{ID: "type/enumDegraded", ValueType: ir.PrimitiveString, Closed: true, Unmodeled: degradedEntry},
		&ir.Model{ID: "type/modelComposesOpaqueValidation", Mixins: []ir.TypeRef{refTo("type/opaqueValidation")}},
		&ir.Model{ID: "type/modelComposesOpaquePlain", Mixins: []ir.TypeRef{refTo("type/opaquePlain")}},
		aliasValidation,
		aliasNoHome,
		cycleA,
		cycleB,
	)

	var nilReader *ir.ValueChecker
	assert.False(t, nilReader.CompositionEvaluatesUndeclared("type/union"), "nil reader returns false")
	assert.False(t, (&ir.ValueChecker{}).CompositionEvaluatesUndeclared("type/union"), "zero reader returns false")

	reader := readerOver(registry, nil)
	for _, tc := range []struct {
		id   ir.TypeID
		want bool
	}{
		{"type/missing", false},
		{"type/cycleA", false},
		{"type/union", true},
		{"type/map", true},
		{"type/plainClosed", false},
		{"type/modelNoHome", false},
		{"type/modelValidation", true},
		{"type/modelDegraded", true},
		{"type/modelCatchAll", true},
		{"type/modelPatternCatchAll", true},
		{"type/modelComposesUnion", true},
		{"type/modelComposesMap", true},
		{"type/modelComposesAliasValidation", true},
		{"type/modelComposesOpaqueValidation", true},
		{"type/modelComposesOpaquePlain", false},
		{"type/aliasValidation", true},
		{"type/aliasNoHome", false},
		{"type/opaquePlain", false},
		{"type/opaqueValidation", true},
		{"type/enumPlain", false},
		{"type/enumDegraded", true},
	} {
		assert.Equal(t, tc.want, reader.CompositionEvaluatesUndeclared(tc.id), "id %s", tc.id)
	}
}

// TestValueAdmissionReader_ModelAdmissionBudgetAndLargeObjectPaths pins budget
// exhaustion across every modelAdmission loop, multi-override chain walks,
// indexed large-object declaration collection with duplicate keys, and
// large-object closures.
func TestValueAdmissionReader_ModelAdmissionBudgetAndLargeObjectPaths(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	integer := primitiveRef(ir.PrimitiveInteger)

	// Model with unmodeled, alias chain, required members, and unflattened edges.
	unmodeledAlias := aliasOf("type/uAlias", refTo("type/uBase"), &ir.Constraints{MinProperties: new(int64(1))})
	uBase := &ir.Model{
		ID:                 "type/uBase",
		Unmodeled:          ir.Unmodeled{"openapi:x-a": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`1`)}},
		RequiredProperties: []string{"r1", "r2", "r3"},
		Mixins:             []ir.TypeRef{refTo("type/mapU1"), refTo("type/mapU2")},
		Properties:         []ir.Property{propertyOf("type/uBase", "r1", text, false)},
	}
	uChild := &ir.Model{
		ID:        "type/uChild",
		Base:      new(refTo("type/uAlias")),
		Unmodeled: ir.Unmodeled{"openapi:x-b": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`2`)}},
	}
	// Multi-override parent chain (P1 -> P2) feeding into diamond (DL, DR) ->
	// child chain (DM1 -> DM2) with closures, exercising every override and
	// walkMemberDeclarations budget path.
	p1 := &ir.Model{ID: "type/P1", Properties: []ir.Property{propertyOf("type/P1", "ov", text, false)}, AdditionalPropertiesMode: ir.AdditionalClosed}
	p2 := &ir.Model{ID: "type/P2", Base: new(refTo("type/P1")), Properties: []ir.Property{propertyOf("type/P2", "ov", text, false)}}
	dL := &ir.Model{ID: "type/DL", Base: new(refTo("type/P2")), Properties: []ir.Property{propertyOf("type/DL", "dl", text, false)}}
	dR := &ir.Model{ID: "type/DR", Base: new(refTo("type/P2")), Properties: []ir.Property{propertyOf("type/DR", "dr", text, false)}, AdditionalPropertiesMode: ir.AdditionalClosed}
	dM1 := &ir.Model{
		ID:                       "type/DM1",
		Base:                     new(refTo("type/DL")),
		Mixins:                   []ir.TypeRef{refTo("type/DR")},
		Properties:               []ir.Property{propertyOf("type/DM1", "ov", text, false)},
		AdditionalPropertiesMode: ir.AdditionalClosed,
	}
	dM2 := &ir.Model{ID: "type/DM2", Base: new(refTo("type/DM1")), Properties: []ir.Property{propertyOf("type/DM2", "ov", text, false)}}

	// Large own-property model (>10 properties) judged against a 10-field object
	// containing a duplicate wire name, plus catch-all Value closure.
	manyProps := make([]ir.Property, 15)
	for i := range manyProps {
		manyProps[i] = propertyOf("type/ManyOwn", fmt.Sprintf("k%d", i), text, false)
	}
	manyOwn := &ir.Model{
		ID:                   "type/ManyOwn",
		Properties:           manyProps,
		AdditionalProperties: &ir.AdditionalProperties{Value: new(text)},
	}
	// Empty-declaration child over closed base (tests closureModel != id with
	// len(declared) == 0 on a large object).
	closedBase := &ir.Model{
		ID:                       "type/ClosedBase",
		Properties:               []ir.Property{propertyOf("type/ClosedBase", "only", integer, false)},
		AdditionalPropertiesMode: ir.AdditionalClosed,
	}
	emptyChild := &ir.Model{ID: "type/EmptyChild", Base: new(refTo("type/ClosedBase"))}

	registry := admissionTypes(
		&ir.Map{ID: "type/mapU1", Value: text},
		&ir.Map{ID: "type/mapU2", Value: text},
		unmodeledAlias, uBase, uChild,
		p1, p2, dL, dR, dM1, dM2,
		manyOwn, closedBase, emptyChild,
	)

	// Sweep limits on uChild to cover unmodeled, alias, required, and unflattened
	// budget exhaustion cleanly.
	uObj := objectOf("r1", textValue("a"), "r2", textValue("b"), "r3", textValue("c"))
	assert.Equal(t, ir.MatchValid, admitsOf(readerOver(registry, nil), refTo("type/uChild"), uObj))
	for limit := 1; limit <= 16; limit++ {
		admission, spent, ok := readerOver(registry, nil).Check(refTo("type/uChild"), nil, uObj, limit)
		if !ok {
			assert.Equal(t, ir.MatchUnknown, admission, "uChild limit %d", limit)
			assert.Equal(t, limit, spent, "uChild limit %d spent", limit)
		}
	}

	// Sweep limits on P2 (single-chain override) and DM2 (diamond + parent &
	// child multi-overrides + closure walk) on cold readers.
	ovObj := objectOf("ov", textValue("ok"))
	assert.Equal(t, ir.MatchValid, admitsOf(readerOver(registry, nil), refTo("type/P2"), ovObj))
	assert.Equal(t, ir.MatchValid, admitsOf(readerOver(registry, nil), refTo("type/DM2"), ovObj))
	for limit := 1; limit <= 30; limit++ {
		for _, target := range []ir.TypeID{"type/P2", "type/DM2"} {
			admission, spent, ok := readerOver(registry, nil).Check(refTo(target), nil, ovObj, limit)
			if !ok {
				assert.Equal(t, ir.MatchUnknown, admission, "%s limit %d", target, limit)
				assert.Equal(t, limit, spent, "%s limit %d spent", target, limit)
			}
		}
	}
	// Closure declaration walk on DM2 with an undeclared small field swept on cold reader.
	extraObj := objectOf("dl", textValue("ok"))
	assert.Equal(t, ir.MatchInvalid, admitsOf(readerOver(registry, nil), refTo("type/DM2"), extraObj))
	for limit := 1; limit <= 20; limit++ {
		admission, _, ok := readerOver(registry, nil).Check(refTo("type/DM2"), nil, extraObj, limit)
		if !ok {
			assert.Equal(t, ir.MatchUnknown, admission, "DM2 extra limit %d", limit)
		}
	}

	// Large object with duplicate key on ManyOwn (>10 own properties + catch-all).
	largeWithDup := ir.Value{Kind: ir.ValueObject, Object: []ir.ObjectField{
		{Name: "k0", Value: textValue("a")},
		{Name: "k0", Value: textValue("b")},
		{Name: "k1", Value: textValue("c")},
		{Name: "k2", Value: textValue("d")},
		{Name: "k3", Value: textValue("e")},
		{Name: "k4", Value: textValue("f")},
		{Name: "k5", Value: textValue("g")},
		{Name: "k6", Value: textValue("h")},
		{Name: "extra1", Value: textValue("i")},
		{Name: "extra2", Value: textValue("j")},
	}}
	assert.Equal(t, ir.MatchValid, admitsOf(readerOver(registry, nil), refTo("type/ManyOwn"), largeWithDup))
	for limit := 1; limit <= 60; limit++ {
		admission, _, ok := readerOver(registry, nil).Check(refTo("type/ManyOwn"), nil, largeWithDup, limit)
		if !ok {
			assert.Equal(t, ir.MatchUnknown, admission, "ManyOwn limit %d", limit)
		}
	}

	// Large object with no declared fields on EmptyChild over ClosedBase, and
	// large object on diamond DM2 swept through every large-object budget point.
	assert.Equal(t, ir.MatchInvalid, admitsOf(readerOver(registry, nil), refTo("type/EmptyChild"), largeWithDup))
	dm2Large := ir.Value{Kind: ir.ValueObject, Object: []ir.ObjectField{
		{Name: "ov", Value: textValue("a")},
		{Name: "dl", Value: textValue("b")},
		{Name: "dr", Value: textValue("c")},
		{Name: "u1", Value: textValue("d")},
		{Name: "u2", Value: textValue("e")},
		{Name: "u3", Value: textValue("f")},
		{Name: "u4", Value: textValue("g")},
		{Name: "u5", Value: textValue("h")},
		{Name: "u6", Value: textValue("i")},
	}}
	assert.Equal(t, ir.MatchInvalid, admitsOf(readerOver(registry, nil), refTo("type/DM2"), dm2Large))
	for limit := 1; limit <= 60; limit++ {
		admission, _, ok := readerOver(registry, nil).Check(refTo("type/DM2"), nil, dm2Large, limit)
		if !ok {
			assert.Equal(t, ir.MatchUnknown, admission, "DM2 large limit %d", limit)
		}
	}

	// Two-rung diamond queried with a small object hits shared ancestors across
	// both branches inside a single walkMemberDeclarations traversal.
	twoRung, topTwoRung, _ := diamondModelChain(2)
	assert.Equal(t, ir.MatchValid, admitsOf(readerOver(twoRung, nil), refTo(topTwoRung), objectOf("d0", textValue("ok"))))
}

// minAllocBytes returns the fewest bytes allocated by f across three runs
// after a warm-up call. Callers pin GOMAXPROCS(1) via t.Cleanup.
func minAllocBytes(f func()) uint64 {
	f()
	var best uint64 = math.MaxUint64
	for range 3 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		f()
		runtime.ReadMemStats(&after)
		best = min(best, after.TotalAlloc-before.TotalAlloc)
	}
	return best
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// listValueOf is a list value holding values.
func listValueOf(values ...ir.Value) ir.Value { return ir.Value{Kind: ir.ValueList, List: values} }

// admissionRow is one value judged against one reference.
type admissionRow struct {
	name  string
	ref   ir.TypeRef
	value ir.Value
	want  ir.MatchResult
}

// assertAdmissions judges each row with a reader over registry and no source
// format.
func assertAdmissions(t *testing.T, registry ir.TypeRegistry, rows []admissionRow) {
	t.Helper()
	reader := readerOver(registry, nil)
	for _, row := range rows {
		assert.Equal(t, row.want, admitsOf(reader, row.ref, row.value), "%s", row.name)
	}
}

// TestValueAdmissionReader_JudgesEachKindOfContainer pins a list, a tuple and
// a map by their elements, members and keys, each held to its bounds: an
// element or a member its type refuses refuses the value, a tuple refuses an
// element past its positions where it has no rest, and a map judges each key
// against its key type.
func TestValueAdmissionReader_JudgesEachKindOfContainer(t *testing.T) {
	t.Parallel()
	integer, text := primitiveRef(ir.PrimitiveInteger), primitiveRef(ir.PrimitiveString)
	registry := admissionTypes(
		&ir.List{ID: "type/list", ElementType: integer,
			Constraints: &ir.Constraints{MaxItems: new(int64(2)), UniqueItems: true}},
		&ir.Tuple{ID: "type/pair", ElementTypes: []ir.TypeRef{integer, text}},
		&ir.Tuple{ID: "type/headed", ElementTypes: []ir.TypeRef{text}, Rest: &integer},
		&ir.Map{ID: "type/map", Value: integer, Constraints: &ir.Constraints{MinProperties: new(int64(1))}},
		&ir.Map{ID: "type/keyed", Key: new(refTo("type/shortKey")), Value: integer},
		aliasOf("type/shortKey", text, &ir.Constraints{MaxLength: new(int64(2))}),
	)
	assertAdmissions(t, registry, []admissionRow{
		{"a list of integers", refTo("type/list"), listValueOf(numberValue("1"), numberValue("2")), ir.MatchValid},
		{"a list holding a string", refTo("type/list"), listValueOf(textValue("x")), ir.MatchInvalid},
		{"a list past its maximum", refTo("type/list"), listValueOf(numberValue("1"), numberValue("2"), numberValue("3")), ir.MatchInvalid},
		{"a list repeating a value", refTo("type/list"), listValueOf(numberValue("1"), numberValue("1.0")), ir.MatchInvalid},
		{"no list at all", refTo("type/list"), numberValue("1"), ir.MatchInvalid},
		{"a pair", refTo("type/pair"), listValueOf(numberValue("1"), textValue("x")), ir.MatchValid},
		{"a pair with an element past its positions", refTo("type/pair"), listValueOf(numberValue("1"), textValue("x"), numberValue("2")), ir.MatchInvalid},
		{"a pair out of order", refTo("type/pair"), listValueOf(textValue("x"), numberValue("1")), ir.MatchInvalid},
		{"no tuple at all", refTo("type/pair"), textValue("x"), ir.MatchInvalid},
		{"a head and its rest", refTo("type/headed"), listValueOf(textValue("x"), numberValue("1"), numberValue("2")), ir.MatchValid},
		{"a map of integers", refTo("type/map"), objectOf("a", numberValue("1")), ir.MatchValid},
		{"a map below its minimum", refTo("type/map"), objectOf(), ir.MatchInvalid},
		{"a map holding a string", refTo("type/map"), objectOf("a", textValue("x")), ir.MatchInvalid},
		{"no map at all", refTo("type/map"), listValueOf(), ir.MatchInvalid},
		{"a key its key type admits", refTo("type/keyed"), objectOf("ab", numberValue("1")), ir.MatchValid},
		{"a key its key type refuses", refTo("type/keyed"), objectOf("abc", numberValue("1")), ir.MatchInvalid},
	})
}

// TestValueAdmissionReader_JudgesEnumsAndLiterals pins a value set: a closed
// enum admits a listed member, one magnitude spelled two ways among them, and
// refuses any other; an open one judges another by its value kind; both hold
// a value to their bounds; a flags enum may combine its members, so another
// value is unknown; and a literal admits its value alone.
func TestValueAdmissionReader_JudgesEnumsAndLiterals(t *testing.T) {
	t.Parallel()
	members := []ir.EnumMember{{Value: numberValue("1")}, {Value: numberValue("20")}}
	registry := admissionTypes(
		&ir.Enum{ID: "type/closed", ValueType: ir.PrimitiveInteger, Closed: true, Members: members,
			Constraints: &ir.Constraints{Max: new(ir.DecimalLiteral("10"))}},
		&ir.Enum{ID: "type/open", ValueType: ir.PrimitiveInteger, Members: members},
		&ir.Enum{ID: "type/flags", ValueType: ir.PrimitiveInteger, Closed: true, Flags: true, Members: members},
		&ir.Enum{ID: "type/symbols", ValueType: ir.PrimitiveString, Closed: true,
			Members: []ir.EnumMember{{Value: ir.Value{Kind: ir.ValueSymbol, String: "ok"}}}},
		&ir.Literal{ID: "type/literal", Value: objectOf("a", listValueOf(numberValue("1"), nullValue(), boolValue(true)))},
	)
	assertAdmissions(t, registry, []admissionRow{
		{"a listed member", refTo("type/closed"), numberValue("1.0"), ir.MatchValid},
		{"a listed member past the bound", refTo("type/closed"), numberValue("20"), ir.MatchInvalid},
		{"a value the closed enum does not list", refTo("type/closed"), numberValue("2"), ir.MatchInvalid},
		{"a value the open enum's kind admits", refTo("type/open"), numberValue("2"), ir.MatchValid},
		{"a value the open enum's kind refuses", refTo("type/open"), textValue("2"), ir.MatchInvalid},
		{"a value a flags enum might combine", refTo("type/flags"), numberValue("21"), ir.MatchUnknown},
		{"a member no JSON value spells", refTo("type/symbols"), textValue("ok"), ir.MatchUnknown},
		{"the literal's value, its members in another spelling", refTo("type/literal"),
			objectOf("a", listValueOf(numberValue("1e0"), nullValue(), boolValue(true))), ir.MatchValid},
		{"the literal's value but for a member", refTo("type/literal"),
			objectOf("a", listValueOf(numberValue("1"), nullValue(), boolValue(false))), ir.MatchInvalid},
		{"another value", refTo("type/literal"), objectOf("a", listValueOf()), ir.MatchInvalid},
		{"a value JSON does not spell", refTo("type/literal"), ir.Value{Kind: ir.ValueBytes, Bytes: []byte("x")}, ir.MatchUnknown},
	})
}

// TestValueAdmissionReader_JudgesEveryKeywordByItsKind pins each keyword on
// the value it bounds and on one it does not: a number's bounds and step, a
// precision ir does not read, a length on text and on bytes, a member count, a
// keyword of another kind admitting, and a value of no kind ir declares
// admitted by bounds and refused by every type.
func TestValueAdmissionReader_JudgesEveryKeywordByItsKind(t *testing.T) {
	t.Parallel()
	number := primitiveRef(ir.PrimitiveNumber)
	registry := admissionTypes(
		&ir.Primitive{ID: ir.PrimitiveTypeID(ir.PrimitiveNumber), PrimitiveKind: ir.PrimitiveNumber},
		&ir.Primitive{ID: ir.PrimitiveTypeID(ir.PrimitiveBytes), PrimitiveKind: ir.PrimitiveBytes},
		aliasOf("type/range", number, &ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("0")), ExclusiveMax: new(ir.DecimalLiteral("10")), MultipleOf: new(ir.DecimalLiteral("0.5"))}),
		aliasOf("type/unreadBound", number, &ir.Constraints{Min: new(ir.DecimalLiteral("1p4"))}),
		aliasOf("type/unreadStep", number, &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("1p4"))}),
		aliasOf("type/digits", number, &ir.Constraints{Precision: new(int64(3))}),
		aliasOf("type/octets", primitiveRef(ir.PrimitiveBytes), &ir.Constraints{MaxLength: new(int64(1))}),
		aliasOf("type/anyBounded", primitiveRef(ir.PrimitiveAny), &ir.Constraints{MaxLength: new(int64(1)), MaxProperties: new(int64(0))}),
	)
	assertAdmissions(t, registry, []admissionRow{
		{"inside the range on a step", refTo("type/range"), numberValue("2.5"), ir.MatchValid},
		{"at the exclusive minimum", refTo("type/range"), numberValue("0"), ir.MatchInvalid},
		{"at the exclusive maximum", refTo("type/range"), numberValue("10"), ir.MatchInvalid},
		{"off the step", refTo("type/range"), numberValue("2.25"), ir.MatchInvalid},
		{"a number no Decimal holds", refTo("type/range"), numberValue("1p4"), ir.MatchInvalid},
		{"a bound no Decimal holds", refTo("type/unreadBound"), numberValue("2"), ir.MatchUnknown},
		{"a step no Decimal holds", refTo("type/unreadStep"), numberValue("2"), ir.MatchUnknown},
		{"a precision ir does not read", refTo("type/digits"), numberValue("2"), ir.MatchUnknown},
		{"bytes ir holds no judge of", refTo("type/octets"), ir.Value{Kind: ir.ValueBytes, Bytes: []byte("ab")}, ir.MatchInvalid},
		{"bytes within their length, of a kind with no judge", refTo("type/octets"), ir.Value{Kind: ir.ValueBytes, Bytes: []byte("a")}, ir.MatchUnknown},
		{"a member count on an object", refTo("type/anyBounded"), objectOf("a", nullValue()), ir.MatchInvalid},
		{"a length on a number, which it does not bound", refTo("type/anyBounded"), numberValue("123"), ir.MatchValid},
		{"a value of no kind ir declares", refTo("type/anyBounded"), ir.Value{Kind: "unknown"}, ir.MatchValid},
		{"that value against a primitive", primitiveRef(ir.PrimitiveInteger), ir.Value{Kind: "unknown"}, ir.MatchInvalid},
	})
}

// TestValueAdmissionReader_JudgesWhatACompositionKeeps pins the facts of a
// composition beside its models' own: an alias between two models holds the
// object to its bounds, a member the composing model redeclares is admitted by
// the composed declaration too, a declaration's encoding and a model's kept
// unimplemented entry answer unknown with no source format to ask, a catch-all
// of patterns alone in a composition closed after it might evaluate a member,
// and a closure of no mode ir declares decides nothing.
func TestValueAdmissionReader_JudgesWhatACompositionKeeps(t *testing.T) {
	t.Parallel()
	integer, text := primitiveRef(ir.PrimitiveInteger), primitiveRef(ir.PrimitiveString)
	encoded := propertyOf("type/Encoded", "at", text, false)
	encoded.Encoding = &ir.Encoding{Name: "x-unread"}
	registry := admissionTypes(
		&ir.Model{ID: "type/Small"},
		&ir.Scalar{ID: "type/toSmall", Base: new(refTo("type/Small")),
			Constraints: &ir.Constraints{MaxProperties: new(int64(1))}},
		&ir.Model{ID: "type/Via", Base: new(refTo("type/toSmall"))},
		&ir.Model{ID: "type/Integral", Properties: []ir.Property{propertyOf("type/Integral", "a", integer, false)}},
		&ir.Model{ID: "type/Redeclared", Base: new(refTo("type/Integral")),
			Properties: []ir.Property{propertyOf("type/Redeclared", "a", primitiveRef(ir.PrimitiveAny), false)}},
		&ir.Model{ID: "type/Encoded", Properties: []ir.Property{encoded}},
		&ir.Model{ID: "type/Noted", Unmodeled: ir.Unmodeled{
			"openapi:x": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`1`)},
			"x-note":    {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`1`)},
		}},
		&ir.Model{ID: "type/Patterns", AdditionalPropertiesMode: ir.AdditionalClosed,
			AdditionalProperties: &ir.AdditionalProperties{Patterns: []ir.PatternProperty{{Pattern: "^x", Value: integer}}}},
		&ir.Model{ID: "type/AfterPatterns", AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition,
			Base: new(refTo("type/Patterns"))},
		&ir.Model{ID: "type/Odd", AdditionalPropertiesMode: "odd"},
	)
	assertAdmissions(t, registry, []admissionRow{
		{"within the bound an alias between models writes", refTo("type/Via"), objectOf("a", numberValue("1")), ir.MatchValid},
		{"past it", refTo("type/Via"), objectOf("a", numberValue("1"), "b", numberValue("2")), ir.MatchInvalid},
		{"a member both declarations admit", refTo("type/Redeclared"), objectOf("a", numberValue("1")), ir.MatchValid},
		{"one the composed declaration refuses", refTo("type/Redeclared"), objectOf("a", textValue("x")), ir.MatchInvalid},
		{"a member under an encoding no source format reads", refTo("type/Encoded"), objectOf("at", textValue("x")), ir.MatchUnknown},
		{"an object under a kept entry no source format reads", refTo("type/Noted"), objectOf(), ir.MatchUnknown},
		{"a member patterns alone might evaluate", refTo("type/AfterPatterns"), objectOf("y", numberValue("1")), ir.MatchUnknown},
		{"a member a closure of no declared mode governs", refTo("type/Odd"), objectOf("y", numberValue("1")), ir.MatchUnknown},
	})
}

// TestValueAdmissionReader_AnswersUnknownWhereNoTypeIsRead pins the types ir
// reads nothing of, and the references it cannot follow: an opaque scalar, an
// external type, a primitive of no kind ir declares, a reference naming no
// type, a cyclic alias chain, and a node the reader's lookup does not hold
// though its index does; and the top type and a variant keeping an entry
// beside its type.
func TestValueAdmissionReader_AnswersUnknownWhereNoTypeIsRead(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	registry := admissionTypes(
		&ir.Scalar{ID: "type/opaque"},
		&ir.External{ID: "type/external", Identity: "erlang:pid"},
		&ir.Primitive{ID: "type/primitive/nope", PrimitiveKind: "nope"},
		aliasOf("type/loopA", refTo("type/loopB"), nil), aliasOf("type/loopB", refTo("type/loopA"), nil),
		&ir.Any{ID: "type/any"},
		&ir.Union{ID: "type/keptVariant", Closed: true, Variants: []ir.Variant{{Type: text,
			Unmodeled: ir.Unmodeled{"openapi:not": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{}`)}}}}},
		aliasOf("type/twoPatterns", refTo("type/patternA"), &ir.Constraints{Pattern: "^b"}),
		aliasOf("type/patternA", primitiveRef(ir.PrimitiveAny), &ir.Constraints{Pattern: "^a", MaxLength: new(int64(1))}),
		&ir.List{ID: "type/encodedList", ElementType: text, Encoding: &ir.Encoding{Name: "packed"},
			Constraints: &ir.Constraints{UniqueItems: true}},
		aliasOf("type/patternedShort", text, &ir.Constraints{Pattern: "^a", MaxLength: new(int64(1))}),
		&ir.Literal{ID: "type/deep", Value: nestedList(70)},
	)
	assertAdmissions(t, registry, []admissionRow{
		{"an opaque scalar", refTo("type/opaque"), textValue("x"), ir.MatchUnknown},
		{"an external type", refTo("type/external"), textValue("x"), ir.MatchUnknown},
		{"a primitive of no kind ir declares", refTo("type/primitive/nope"), textValue("x"), ir.MatchUnknown},
		{"a reference naming no type", refTo("type/ghost"), textValue("x"), ir.MatchUnknown},
		{"a cyclic alias chain", refTo("type/loopA"), textValue("x"), ir.MatchUnknown},
		{"null against the top type's own node", refTo("type/any"), nullValue(), ir.MatchValid},
		{"a value against it", refTo("type/any"), textValue("x"), ir.MatchValid},
		{"a variant keeping a validation-only entry", refTo("type/keptVariant"), textValue("x"), ir.MatchUnknown},
		{"a text two patterns bound", refTo("type/twoPatterns"), textValue("a"), ir.MatchUnknown},
		{"a text past a length beside them", refTo("type/twoPatterns"), textValue("ab"), ir.MatchInvalid},
		{"a number two patterns do not bound", refTo("type/twoPatterns"), numberValue("1"), ir.MatchValid},
		{"a list under an encoding no source format reads", refTo("type/encodedList"), listValueOf(textValue("x")), ir.MatchUnknown},
		{"a list whose uniqueness cannot be read, holding a symbol its element type refuses", refTo("type/encodedList"),
			listValueOf(textValue("x"), ir.Value{Kind: ir.ValueSymbol, String: "x"}), ir.MatchInvalid},
		{"a text past a length beside a pattern", refTo("type/patternedShort"), textValue("ab"), ir.MatchInvalid},
		{"a literal nested past the bound", refTo("type/deep"), nestedList(70), ir.MatchUnknown},
		{"a literal against a list holding a value JSON does not spell", refTo("type/deep"),
			listValueOf(ir.Value{Kind: ir.ValueBytes}), ir.MatchUnknown},
		{"a literal against an object holding one", refTo("type/deep"),
			objectOf("a", ir.Value{Kind: ir.ValueBytes}), ir.MatchUnknown},
		{"a literal against a value of no kind ir declares", refTo("type/deep"), ir.Value{Kind: "unknown"}, ir.MatchUnknown},
	})

	lookup := admissionLookupOf(registry, nil)
	unheld := ir.NewValueChecker(func(ir.TypeID) (ir.TypeDef, bool) { return nil, false }, ir.NewAliasChainIndex(lookup), nil, nil)
	assert.Equal(t, ir.MatchUnknown, admitsOf(unheld, text, textValue("x")), "a node the reader's own lookup does not hold")
}

// countingSourceFormat answers yes for every encoding, counting how often it is
// asked.
type countingSourceFormat struct{ asked *int }

// CheckEncoding is ir.FormatChecker.CheckEncoding.
func (sourceFormat countingSourceFormat) CheckEncoding(*ir.Encoding, ir.Value) ir.MatchResult {
	*sourceFormat.asked++
	return ir.MatchValid
}

// CheckUnmodeled is ir.FormatChecker.CheckUnmodeled.
func (sourceFormat countingSourceFormat) CheckUnmodeled(string, ir.UnmodeledEntry, ir.Value) ir.MatchResult {
	return ir.MatchValid
}

// TestValueAdmissionReader_JudgesEachTypeOncePerValueNode pins the memo of a
// closed component's answers by what is judged rather than read: nested
// unions whose every variant reaches one encoded leaf ask the source format of
// it once for each of the two references naming it, at every depth, where
// judging each path again doubles the asks at every level.
func TestValueAdmissionReader_JudgesEachTypeOncePerValueNode(t *testing.T) {
	t.Parallel()
	var asks [3]int
	for i, d := range []int{4, 8, 16} {
		registry := nestedUnionTypes(d)
		leaf, ok := registry[ir.TypeID(fmt.Sprintf("type/L%d", d))].(*ir.Scalar)
		require.True(t, ok)
		leaf.Encoding = &ir.Encoding{Name: "x-leaf"}
		value := textValue("leaf")
		for range d {
			value = objectOf("x", value, "A", textValue("a"))
		}
		reader := readerOver(registry, countingSourceFormat{asked: &asks[i]})
		assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/L0"), value))
	}
	assert.Equal(t, [3]int{2, 2, 2}, asks, "the leaf is one value node, its type judged once beside each reference")
}

// TestValueAdmissionReader_AsksTheSourceFormatOnlyOfAnEncodingThatEncodes pins
// that an encoding naming no scheme, one stating only a media type, says what
// the value holds and not how it is written, so a scalar, list, or property
// under it asks the source format nothing, and one naming a scheme asks it
// once.
func TestValueAdmissionReader_AsksTheSourceFormatOnlyOfAnEncodingThatEncodes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		encoding *ir.Encoding
		asks     int
	}{
		{"a media type alone", &ir.Encoding{MediaType: "application/json"}, 0},
		{"a scheme", &ir.Encoding{Name: "base64", MediaType: "application/json"}, 1},
	} {
		registry := admissionTypes()
		registry["type/S"] = &ir.Scalar{ID: "type/S", Base: new(primitiveRef(ir.PrimitiveString)), Encoding: tc.encoding}
		registry["type/L"] = &ir.List{ID: "type/L", ElementType: primitiveRef(ir.PrimitiveString), Encoding: tc.encoding}
		encodedProp := propertyOf("type/M", "p", primitiveRef(ir.PrimitiveString), false)
		encodedProp.Encoding = tc.encoding
		registry["type/M"] = &ir.Model{ID: "type/M", Properties: []ir.Property{encodedProp}}
		for id, value := range map[ir.TypeID]ir.Value{
			"type/S": textValue("x"),
			"type/L": listValueOf(),
			"type/M": objectOf("p", textValue("x")),
		} {
			var asked int
			reader := readerOver(registry, countingSourceFormat{asked: &asked})
			assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo(id), value), "%s: %s", tc.name, id)
			assert.Equal(t, tc.asks, asked, "%s: %s", tc.name, id)
		}
	}
}

// TestValueAdmissionReader_AMemberOfACycleAnswersUnknownWhateverItsOwnAnswer
// pins that a type reaching itself answers unknown, though what it decides of
// the value itself is no: a union naming itself as a variant, held to a
// length the text breaks, is no more refused than a pair of unions naming each
// other.
func TestValueAdmissionReader_AMemberOfACycleAnswersUnknownWhateverItsOwnAnswer(t *testing.T) {
	t.Parallel()
	registry := admissionTypes()
	short := &ir.Union{ID: "type/Self", Closed: true, Constraints: &ir.Constraints{MinLength: new(int64(5))},
		Variants: []ir.Variant{{Type: refTo("type/Self")}}}
	registry[short.ID] = short
	for _, id := range []ir.TypeID{"type/Left", "type/Right"} {
		other := ir.TypeID("type/Right")
		if id == "type/Right" {
			other = "type/Left"
		}
		registry[id] = &ir.Union{ID: id, Closed: true, Constraints: &ir.Constraints{MinLength: new(int64(5))},
			Variants: []ir.Variant{{Type: refTo(other)}}}
	}
	for _, id := range []ir.TypeID{"type/Self", "type/Left"} {
		assert.Equal(t, ir.MatchUnknown, admitsOf(readerOver(registry, nil), refTo(id), textValue("ab")), id)
	}
}

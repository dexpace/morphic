// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

const (
	defaultCode = "pass/default-outside-type"
	exampleCode = "pass/example-outside-type"
)

// number is the number s, as written.
func number(text string) *ir.Value { return &ir.Value{Kind: ir.ValueNumber, Number: ir.BigVal(text)} }

// text is the string s.
func text(text string) *ir.Value { return &ir.Value{Kind: ir.ValueString, String: text} }

// null is the value null.
func null() *ir.Value { return &ir.Value{Kind: ir.ValueNull} }

// defaulted gives a property a default.
func defaulted(value *ir.Value) func(*ir.Property) {
	return func(property *ir.Property) { property.Default = value }
}

// exampled gives a property an example of each of vs.
func exampled(vs ...*ir.Value) func(*ir.Property) {
	return func(property *ir.Property) {
		for _, value := range vs {
			property.Examples = append(property.Examples, ir.Example{Value: value})
		}
	}
}

// TestValidate_ADefaultItsTypeDoesNotAdmitIsReported holds a default to the
// type of the position it sits at: its kind, an enum's members, a literal's
// value, null where the position admits none, the whole numbers of an integer
// and the bounds declared at the position. Each row is followed by the
// nearest default that is admitted, and so are a union one of whose variants
// admits it and the positions the check leaves alone: one encoded by its type
// or by the property, and a reference to a constant. A type whose encoding
// names no scheme encodes nothing, so a default of it is judged.
func TestValidate_ADefaultItsTypeDoesNotAdmitIsReported(t *testing.T) {
	t.Parallel()
	enum := &ir.Enum{ID: "type/e", ValueType: ir.PrimitiveString, Closed: true, Members: []ir.EnumMember{
		{ID: "enum-member/red", Value: *text("red")}, {ID: "enum-member/green", Value: *text("green")},
	}}
	literal := &ir.Literal{ID: "type/four", Value: *number("4")}
	wordLit := &ir.Literal{ID: "type/word", Value: *text("abcd"), ValueType: ir.PrimitiveString}
	wordAlias := &ir.Scalar{ID: "type/word-tight", Base: &ir.TypeRef{Target: "type/word"}, Constraints: lengths(0, 2)}
	wordEncodedAlias := &ir.Scalar{ID: "type/word-encoded", Base: &ir.TypeRef{Target: "type/word-tight"}, Encoding: &ir.Encoding{Name: "base64"}}
	list := &ir.List{ID: "type/l", ElementType: stringT}
	listEmptyEncoding := &ir.List{ID: "type/l-empty-enc", ElementType: stringT, Encoding: &ir.Encoding{}}
	listSchemeEncoding := &ir.List{ID: "type/l-csv", ElementType: stringT, Encoding: &ir.Encoding{Name: "csv"}}
	decimal := &ir.Scalar{ID: "type/dec", Base: &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveDecimal)}, Encoding: &ir.Encoding{Name: "string"}}
	described := &ir.Scalar{ID: "type/described", Base: &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveDecimal)},
		Encoding: &ir.Encoding{MediaType: "text/plain"}}
	union := &ir.Union{ID: "type/u", Variants: []ir.Variant{{Type: intT}, {Type: stringT}}}
	at := func(set func(*ir.Property), typ ir.TypeRef) *ir.Document {
		doc := modelOf(property("property/a/c", typ, set))
		for _, typeDef := range []ir.TypeDef{
			enum, literal, wordLit, wordAlias, wordEncodedAlias, list, listEmptyEncoding, listSchemeEncoding, decimal, described, union,
		} {
			doc.Types[typeDef.Common().ID] = typeDef
		}
		return doc
	}
	two := &ir.Value{Kind: ir.ValueList, List: []ir.Value{*text("a"), *text("b")}}
	one := &ir.Value{Kind: ir.ValueList, List: []ir.Value{*text("a")}}
	want := func(message string) []finding { return []finding{{"property/a/c", "default " + message}} }
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		want []finding
	}{
		{"a string for an integer", at(defaulted(text("5")), intT), want("is a string, and type/primitive/integer holds an integer")},
		{"a number for an integer", at(defaulted(number("5")), intT), nil},
		{"a whole number written with a fraction", at(defaulted(number("1.0")), intT), nil},
		{"a fraction for an integer", at(defaulted(number("1.5")), intT), want("is no integer, and type/primitive/integer holds one")},
		{"a bool for a string", at(defaulted(&ir.Value{Kind: ir.ValueBool, Bool: true}), stringT), want("is a bool, and type/primitive/string holds a string")},
		{"null for a type that admits none", at(defaulted(null()), boolT), want("is null, and type/primitive/bool is not nullable here")},
		{"null for a nullable form of it", at(func(property *ir.Property) { property.Default = null(); nullable(property) }, boolT), nil},
		{"a value outside an enum", at(defaulted(text("blue")), ir.TypeRef{Target: "type/e"}), want("is not a member of enum type/e")},
		{"a member of an enum", at(defaulted(text("green")), ir.TypeRef{Target: "type/e"}), nil},
		{"a number for an enum of strings", at(defaulted(number("1")), ir.TypeRef{Target: "type/e"}), want("is not a member of enum type/e")},
		{"a value other than a literal's", at(defaulted(number("5")), ir.TypeRef{Target: "type/four"}), want("is not the value of literal type/four")},
		{"a literal's value written another way", at(defaulted(number("4.0")), ir.TypeRef{Target: "type/four"}), nil},
		{"null for a nullable literal", at(func(property *ir.Property) { property.Default = null(); nullable(property) }, ir.TypeRef{Target: "type/four"}), nil},
		{"null for a non-nullable literal", at(defaulted(null()), ir.TypeRef{Target: "type/four"}), want("is not the value of literal type/four")},
		{"a literal matching its value but refused by position bounds", at(func(property *ir.Property) {
			property.Default = text("abcd")
			property.Constraints = lengths(0, 2)
		}, ir.TypeRef{Target: "type/word"}), want("lies outside the bounds declared for it")},
		{"a literal matching its value but refused by alias bounds", at(defaulted(text("abcd")), ir.TypeRef{Target: "type/word-tight"}),
			want("lies outside the bounds declared for it")},
		{"a literal with an encoded property bypasses position bounds", at(func(property *ir.Property) {
			property.Default = text("abcd")
			property.Constraints = lengths(0, 2)
			property.Encoding = &ir.Encoding{Name: "base64"}
		}, ir.TypeRef{Target: "type/word"}), nil},
		{"a literal behind an encoded alias bypasses alias bounds", at(defaulted(text("abcd")), ir.TypeRef{Target: "type/word-encoded"}), nil},
		{"below the minimum", at(func(property *ir.Property) {
			property.Default = number("1")
			property.Constraints = numeric("3", "", "", "")
		}, intT),
			want("lies outside the bounds declared for it")},
		{"at the minimum", at(func(property *ir.Property) {
			property.Default = number("3")
			property.Constraints = numeric("3", "", "", "")
		}, intT), nil},
		{"at an exclusive minimum", at(func(property *ir.Property) {
			property.Default = number("3")
			property.Constraints = numeric("", "3", "", "")
		}, intT),
			want("lies outside the bounds declared for it")},
		{"a string over its maximum length", at(func(property *ir.Property) { property.Default = text("ABC"); property.Constraints = lengths(0, 1) }, stringT),
			want("lies outside the bounds declared for it")},
		{"a string of its maximum length", at(func(property *ir.Property) { property.Default = text("A"); property.Constraints = lengths(0, 1) }, stringT), nil},
		{"a string of one character in two bytes", at(func(property *ir.Property) { property.Default = text("é"); property.Constraints = lengths(0, 1) }, stringT), nil},
		{"a list over its maximum", at(func(property *ir.Property) {
			property.Default = two
			property.Constraints = &ir.Constraints{MaxItems: new(int64(1))}
		},
			ir.TypeRef{Target: "type/l"}), want("lies outside the bounds declared for it")},
		{"a list of its maximum", at(func(property *ir.Property) {
			property.Default = one
			property.Constraints = &ir.Constraints{MaxItems: new(int64(1))}
		},
			ir.TypeRef{Target: "type/l"}), nil},
		{"a string for a list whose encoding names no scheme", at(defaulted(text("a,b")), ir.TypeRef{Target: "type/l-empty-enc"}),
			want("is a string, and type/l-empty-enc holds a list")},
		{"a string for a list whose encoding names a scheme", at(defaulted(text("a,b")), ir.TypeRef{Target: "type/l-csv"}), nil},
		{"a string for an encoded decimal", at(defaulted(text("1.5")), ir.TypeRef{Target: "type/dec"}), nil},
		{"a string for a decimal whose encoding names no scheme", at(defaulted(text("1.5")), ir.TypeRef{Target: "type/described"}),
			want("is a string, and type/described holds a number")},
		{"a string for an integer the property encodes", at(func(property *ir.Property) {
			property.Default = text("5")
			property.Encoding = &ir.Encoding{Name: "string"}
		}, intT), nil},
		{"a string for an integer whose property encoding names no scheme", at(func(property *ir.Property) {
			property.Default = text("5")
			property.Encoding = &ir.Encoding{}
		}, intT), want("is a string, and type/primitive/integer holds an integer")},
		{"a string for a header whose encoding names no scheme", func() *ir.Document {
			doc := valueDoc()
			doc.Services = []ir.Service{{ID: "service/x", Groups: []ir.OperationGroup{{ID: "operation-group/x", Operations: []ir.Operation{{
				ID: "operation/x", Responses: []ir.Response{{Headers: []ir.Header{{
					ID: "property/a/c", Type: intT, Encoding: &ir.Encoding{}, Default: text("5"), Provenance: provAt("property/a/c"),
				}}}},
			}}}}}}
			return doc
		}(), want("is a string, and type/primitive/integer holds an integer")},
		{"a string for a union, one of whose variants admits it", at(defaulted(text("x")), ir.TypeRef{Target: "type/u"}), nil},
		{"a string for a type holding anything", at(defaulted(text("x")), anyT), nil},
		{"a reference to a constant", at(defaulted(&ir.Value{Kind: ir.ValueRefKind, Ref: &ir.ValueRef{}}), intT), nil},
		{"a string for a type nothing declares", at(defaulted(text("x")), ir.TypeRef{Target: "type/ghost"}), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, found(t, tc.doc, defaultCode))
			assert.Empty(t, found(t, tc.doc, exampleCode), "a default is no example")
		})
	}
}

// TestValidate_APositionsValueIsJudgedByItsTypeAndItsOwnBounds holds a
// default to what the value admission reader reads of its position, the type
// and the bounds declared beside it: a fixed-width integer's range, a date's
// grammar, a step, distinct items, a list's elements and a minimum, each
// beside the nearest value admitted.
func TestValidate_APositionsValueIsJudgedByItsTypeAndItsOwnBounds(t *testing.T) {
	t.Parallel()
	int32T := ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveInt32)}
	dateT := ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveDate)}
	integers := &ir.List{ID: "type/ints", ElementType: intT}
	list := func(values ...*ir.Value) *ir.Value {
		listed := &ir.Value{Kind: ir.ValueList}
		for _, value := range values {
			listed.List = append(listed.List, *value)
		}
		return listed
	}
	at := func(typ ir.TypeRef, value *ir.Value, own *ir.Constraints) *ir.Document {
		doc := modelOf(property("property/a/c", typ, func(property *ir.Property) { property.Default, property.Constraints = value, own }))
		for _, typeDef := range []ir.TypeDef{integers,
			&ir.Primitive{ID: int32T.Target, PrimitiveKind: ir.PrimitiveInt32}, &ir.Primitive{ID: dateT.Target, PrimitiveKind: ir.PrimitiveDate}} {
			doc.Types[typeDef.Common().ID] = typeDef
		}
		return doc
	}
	ints := ir.TypeRef{Target: "type/ints"}
	want := func(message string) []finding { return []finding{{"property/a/c", "default " + message}} }
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		want []finding
	}{
		{"an int32 past its range", at(int32T, number("3000000000"), nil), want("is no value type/primitive/int32 admits")},
		{"an int32 at its range's end", at(int32T, number("2147483647"), nil), nil},
		{"a value off the position's step", at(intT, number("3"), &ir.Constraints{MultipleOf: big("2")}),
			want("lies outside the bounds declared for it")},
		{"a value on it", at(intT, number("4"), &ir.Constraints{MultipleOf: big("2")}), nil},
		{"a date its grammar refuses", at(dateT, text("2020-13-45"), nil), want("is no value type/primitive/date admits")},
		{"a date it admits", at(dateT, text("2020-12-31"), nil), nil},
		{"items the position holds distinct repeated", at(ints, list(number("1"), number("1")), &ir.Constraints{UniqueItems: true}),
			want("lies outside the bounds declared for it")},
		{"distinct items", at(ints, list(number("1"), number("2")), &ir.Constraints{UniqueItems: true}), nil},
		{"an element of another kind", at(ints, list(text("a")), nil), want("is no value type/ints admits")},
		{"an element of its kind", at(ints, list(number("1")), nil), nil},
		{"a value below the position's minimum", at(intT, number("-1"), numeric("0", "", "", "")),
			want("lies outside the bounds declared for it")},
		{"a value at it", at(intT, number("0"), numeric("0", "", "", "")), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, cmp.Diff(tc.want, found(t, tc.doc, defaultCode), cmp.AllowUnexported(finding{})), "default findings (-want +got)")
		})
	}
}

// TestValidate_AParametersDefaultIsHeldToItsType holds a parameter's default to
// its type at the parameter, as a property's is held at the property.
func TestValidate_AParametersDefaultIsHeldToItsType(t *testing.T) {
	t.Parallel()
	at := func(value *ir.Value) *ir.Document {
		doc := valueDoc()
		doc.Services = []ir.Service{{ID: "service/x", Groups: []ir.OperationGroup{{ID: "operation-group/x", Operations: []ir.Operation{{
			ID: "operation/x", Params: []ir.Parameter{{ID: "parameter/x/q", Type: intT, Default: value, Provenance: provAt("parameter/x/q")}},
		}}}}}}
		return doc
	}

	assert.Equal(t, []finding{{"parameter/x/q", "default is a string, and type/primitive/integer holds an integer"}},
		found(t, at(text("x")), defaultCode))
	assert.Empty(t, found(t, at(number("1")), defaultCode))
}

// TestValidate_AnExampleItsTypeDoesNotAdmitIsReported holds each example of a
// position, of a type and of an operation's scenario to what a default is held
// to, once for each example that fails and labelled by its name where it has
// one and its index where not. It leaves alone a type's null example, an absent
// one, and a content's examples, in a media type's format. A position's example
// is held apart from its default where it may be the value written in a style
// or a media type, or a null for the value left out, as
// TestValidate_AParametersSerializedExampleOfAListOrAnObjectIsAccepted,
// TestValidate_AParameterWrittenInAnEncodingHasNoKindJudged and
// TestValidate_ANullExampleOfAParameterLeftOutIsNotReported hold.
func TestValidate_AnExampleItsTypeDoesNotAdmitIsReported(t *testing.T) {
	t.Parallel()
	typeExamples := func(vs ...*ir.Value) *ir.Document {
		doc := valueDoc()
		list := &ir.List{ID: "type/l", ElementType: stringT, Provenance: provAt("type/l")}
		for _, value := range vs {
			list.Examples = append(list.Examples, ir.Example{Value: value})
		}
		doc.Types["type/l"] = list
		return doc
	}
	scenario := func(in ir.Example) *ir.Document {
		doc := valueDoc()
		doc.Services = []ir.Service{{ID: "service/x", Groups: []ir.OperationGroup{{ID: "operation-group/x", Operations: []ir.Operation{{
			ID: "operation/x", Provenance: provAt("operation/x"), Examples: []ir.Example{in},
			Params: []ir.Parameter{{ID: "parameter/x/q", Type: intT}},
		}}}}}}
		return doc
	}
	params := func(value *ir.Value) ir.Example {
		return ir.Example{Name: "s", Input: &ir.ScenarioInput{Params: map[ir.ParameterID]ir.Value{"parameter/x/q": *value}}}
	}
	badNamed := ir.Example{Name: "bad", Value: text("x")}
	contentExample := valueDoc()
	body := &ir.Payload{Contents: []ir.Content{{
		MediaType: "application/json", Type: ir.TypeRef{Target: "type/m"}, Examples: []ir.Example{{Value: text("a string on a model")}},
	}}}
	contentExample.Services = []ir.Service{{ID: "service/x", Groups: []ir.OperationGroup{{ID: "operation-group/x", Operations: []ir.Operation{
		{ID: "operation/x", Responses: []ir.Response{{Payload: body}}},
	}}}}}
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		want []finding
	}{
		{"a property's examples, one of which fails", func() *ir.Document {
			doc := modelOf(property("property/a/e", intT, func(property *ir.Property) {
				property.Examples = []ir.Example{{Value: number("7")}, badNamed}
			}))
			return doc
		}(), []finding{{"property/a/e", `example "bad" is a string, and type/primitive/integer holds an integer`}}},
		{"a property's examples, labelled by index", modelOf(property("property/a/e", intT, exampled(number("7"), text("x")))),
			[]finding{{"property/a/e", `example 1 is a string, and type/primitive/integer holds an integer`}}},
		{"a property's examples, all admitted", modelOf(property("property/a/e", intT, exampled(number("7"), number("8")))), nil},
		{"a type's example, a string for a list", typeExamples(text("a")),
			[]finding{{"type/l", "example 0 is a string, and type/l holds a list"}}},
		{"a type's example, null", typeExamples(null()), nil},
		{"a type's example, a list", typeExamples(&ir.Value{Kind: ir.ValueList, List: []ir.Value{*text("a")}}), nil},
		{"a scenario's parameter, a string for an integer", scenario(params(text("x"))),
			[]finding{{"operation/x", `scenario "s" parameter "parameter/x/q" is a string, and type/primitive/integer holds an integer`}}},
		{"a scenario's parameter, an integer", scenario(params(number("1"))), nil},
		{"a scenario's two parameters, each a string, in ID order", func() *ir.Document {
			doc := scenario(ir.Example{Name: "s", Input: &ir.ScenarioInput{Params: map[ir.ParameterID]ir.Value{
				"parameter/x/q": *text("x"), "parameter/x/a": *text("y"),
			}}})
			operation := &doc.Services[0].Groups[0].Operations[0]
			operation.Params = append(operation.Params, ir.Parameter{ID: "parameter/x/a", Type: intT})
			return doc
		}(), []finding{
			{"operation/x", `scenario "s" parameter "parameter/x/a" is a string, and type/primitive/integer holds an integer`},
			{"operation/x", `scenario "s" parameter "parameter/x/q" is a string, and type/primitive/integer holds an integer`},
		}},
		{"a scenario's parameter naming none the operation declares", scenario(ir.Example{Name: "s", Input: &ir.ScenarioInput{
			Params: map[ir.ParameterID]ir.Value{"parameter/x/none": *text("x")},
		}}), nil},
		{"a scenario's error, a string for an integer", scenario(ir.Example{Input: &ir.ScenarioInput{}, Error: &ir.ErrorExample{
			Type: intT, Content: *text("x"),
		}}), []finding{{"operation/x", "scenario 0 error is a string, and type/primitive/integer holds an integer"}}},
		{"a content's example, a string on a model", contentExample, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, found(t, tc.doc, exampleCode))
			assert.Empty(t, found(t, tc.doc, defaultCode), "an example is no default")
		})
	}
}

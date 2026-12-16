// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pass"
)

// listT, objectT and mapT are the list of strings, the model and the map of
// integers the rows of the serialized-example tests declare.
var (
	listT   = ir.TypeRef{Target: "type/l"}
	objectT = ir.TypeRef{Target: "type/o"}
	mapT    = ir.TypeRef{Target: "type/m"}
)

// structuredDoc is valueDoc holding listT, objectT and mapT.
func structuredDoc() *ir.Document {
	doc := valueDoc()
	doc.Types["type/l"] = &ir.List{ID: "type/l", ElementType: stringT, Provenance: provAt("type/l")}
	doc.Types["type/o"] = &ir.Model{ID: "type/o", Provenance: provAt("type/o")}
	doc.Types["type/m"] = &ir.MapT{ID: "type/m", Value: intT, Provenance: provAt("type/m")}
	return doc
}

// parameterOperation is structuredDoc holding one operation whose parameter
// parameter/x/q is of type listT, shaped by set, and whose HTTP bindings are
// bindings.
func parameterOperation(set func(*ir.Parameter), bindings ...ir.HTTPBinding) *ir.Document {
	doc := structuredDoc()
	parameter := ir.Parameter{ID: "parameter/x/q", Type: listT, Provenance: provAt("parameter/x/q")}
	set(&parameter)
	doc.Services = []ir.Service{{ID: "service/x", Groups: []ir.OperationGroup{{ID: "operation-group/x", Operations: []ir.Operation{{
		ID: "operation/x", Params: []ir.Parameter{parameter}, Bindings: ir.OperationBindings{HTTP: bindings},
		Provenance: provAt("operation/x"),
	}}}}}}
	return doc
}

// bindsQ is an HTTP binding of parameter/x/q in the query, shaped by set.
func bindsQ(set func(*ir.HTTPParamBinding)) ir.HTTPBinding {
	paramBinding := ir.HTTPParamBinding{Param: "parameter/x/q", Location: ir.HTTPLocationQuery, WireName: "q", Style: "form"}
	set(&paramBinding)
	return ir.HTTPBinding{Method: "GET", URITemplate: "/x{?q}", ParamBindings: []ir.HTTPParamBinding{paramBinding}}
}

// styled sets a parameter binding's style and explode.
func styled(style string, explode *bool) func(*ir.HTTPParamBinding) {
	return func(paramBinding *ir.HTTPParamBinding) { paramBinding.Style, paramBinding.Explode = style, explode }
}

// withExample gives a parameter the one example value.
func withExample(value *ir.Value) func(*ir.Parameter) {
	return func(parameter *ir.Parameter) { parameter.Examples = []ir.Example{{Value: value}} }
}

// ofType gives a parameter the type typ and the one example value.
func ofType(typ ir.TypeRef, value *ir.Value) func(*ir.Parameter) {
	return func(parameter *ir.Parameter) { parameter.Type, parameter.Examples = typ, []ir.Example{{Value: value}} }
}

// TestValidate_AParametersSerializedExampleOfAListOrAnObjectIsAccepted holds a
// scalar example of a list-typed or object-typed parameter to be the value
// written out where an HTTP binding writes the whole parameter in a style that
// can write that shape, as OpenAPI reads a parameter's example, or a content
// type serializes it, and to be judged everywhere else: under no binding, a
// style that writes no such shape or a binding of a member, as null, bytes, a
// symbol or the other structured shape, for a type of neither shape, as an
// example the type gives and as a scenario's input.
func TestValidate_AParametersSerializedExampleOfAListOrAnObjectIsAccepted(t *testing.T) {
	t.Parallel()
	asString := "example 0 is a string, and type/l holds a list"
	judged := []finding{{"parameter/x/q", asString}}
	objectJudged := []finding{{"parameter/x/q", "example 0 is a string, and type/o holds an object"}}
	on, off := new(true), new(false)
	list := &ir.Value{Kind: ir.ValueList, List: []ir.Value{*text("a"), *text("b")}}
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		want []finding
	}{
		{"a string under form", parameterOperation(withExample(text("a,b")), bindsQ(styled("form", off))), nil},
		{"a string under exploded form", parameterOperation(withExample(text("a")), bindsQ(styled("form", nil))), nil},
		{"a number under simple", parameterOperation(withExample(number("1")), bindsQ(styled("simple", nil))), nil},
		{"a bool under label", parameterOperation(withExample(&ir.Value{Kind: ir.ValueBool, Bool: true}), bindsQ(styled("label", nil))), nil},
		{"a string under matrix", parameterOperation(withExample(text(";q=a,b")), bindsQ(styled("matrix", nil))), nil},
		{"a string under cookie", parameterOperation(withExample(text("a")), bindsQ(styled("cookie", nil))), nil},
		{"a string under spaceDelimited", parameterOperation(withExample(text("a b")), bindsQ(styled("spaceDelimited", nil))), nil},
		{"a string under pipeDelimited, not exploded", parameterOperation(withExample(text("a|b")), bindsQ(styled("pipeDelimited", off))), nil},
		{"a string under pipeDelimited, exploded", parameterOperation(withExample(text("a")), bindsQ(styled("pipeDelimited", on))), judged},
		{"a string under spaceDelimited, exploded", parameterOperation(withExample(text("a")), bindsQ(styled("spaceDelimited", on))), judged},
		{"a string under deepObject", parameterOperation(withExample(text("a")), bindsQ(styled("deepObject", nil))), judged},
		{"a string under a style nothing defines", parameterOperation(withExample(text("a")), bindsQ(styled("csv", nil))), judged},
		{"a string under a content type", parameterOperation(withExample(text("a")), bindsQ(func(paramBinding *ir.HTTPParamBinding) {
			paramBinding.Style, paramBinding.ContentType = "", "application/json"
		})), nil},
		{"a string under no binding", parameterOperation(withExample(text("a"))), judged},
		{"a string where a binding writes a member", parameterOperation(withExample(text("a")), bindsQ(func(paramBinding *ir.HTTPParamBinding) {
			paramBinding.ParamPath = []ir.PropertyID{"property/m/a"}
		})), judged},
		{"a string where a Prefix binding spreads the parameter", parameterOperation(ofType(mapT, text("a,1")), bindsQ(func(paramBinding *ir.HTTPParamBinding) {
			paramBinding.Prefix = new("x-")
		})), []finding{{"parameter/x/q", "example 0 is a string, and type/m holds an object"}}},
		{"a string where a binding writes another parameter", parameterOperation(withExample(text("a")), bindsQ(func(paramBinding *ir.HTTPParamBinding) {
			paramBinding.Param = "parameter/x/other"
		})), judged},
		{"a string where a second binding writes it in a style", parameterOperation(withExample(text("a")),
			bindsQ(func(paramBinding *ir.HTTPParamBinding) {
				paramBinding.Style, paramBinding.ContentType = "", "application/json"
			}), bindsQ(styled("form", nil))), nil},
		{"a string where a second binding writes it in a style that writes no list", parameterOperation(withExample(text("a")),
			bindsQ(styled("form", nil)), bindsQ(styled("deepObject", nil))), nil},
		{"a list under form", parameterOperation(withExample(list), bindsQ(styled("form", nil))), nil},
		{"a list over its maximum under form", parameterOperation(func(parameter *ir.Parameter) {
			parameter.Examples = []ir.Example{{Value: list}}
			parameter.Constraints = &ir.Constraints{MaxItems: new(int64(1))}
		}, bindsQ(styled("form", nil))), []finding{{"parameter/x/q", "example 0 lies outside the bounds declared for it"}}},
		{"null under form", parameterOperation(withExample(null()), bindsQ(styled("form", nil))),
			[]finding{{"parameter/x/q", "example 0 is null, and type/l is not nullable here"}}},
		{"a string the parameter's list type gives under form", func() *ir.Document {
			doc := parameterOperation(func(*ir.Parameter) {}, bindsQ(styled("form", nil)))
			doc.Types["type/l"].Common().Examples = []ir.Example{{Value: text("a")}}
			return doc
		}(), []finding{{"type/l", asString}}},
		{"a string for an integer under form", parameterOperation(func(parameter *ir.Parameter) {
			parameter.Type, parameter.Examples = intT, []ir.Example{{Value: text("a")}}
		}, bindsQ(styled("form", nil))), []finding{{"parameter/x/q", "example 0 is a string, and type/primitive/integer holds an integer"}}},
		{"an object under form", parameterOperation(withExample(&ir.Value{Kind: ir.ValueObject}), bindsQ(styled("form", nil))),
			[]finding{{"parameter/x/q", "example 0 is an object, and type/l holds a list"}}},
		{"bytes under form", parameterOperation(withExample(&ir.Value{Kind: ir.ValueBytes, Bytes: []byte("a,b")}), bindsQ(styled("form", nil))),
			[]finding{{"parameter/x/q", "example 0 is bytes, and type/l holds a list"}}},
		{"a symbol under form", parameterOperation(withExample(&ir.Value{Kind: ir.ValueSymbol, String: "a"}), bindsQ(styled("form", nil))),
			[]finding{{"parameter/x/q", "example 0 is a symbol, and type/l holds a list"}}},
		{"a scenario's string input under form", func() *ir.Document {
			doc := parameterOperation(func(*ir.Parameter) {}, bindsQ(styled("form", off)))
			doc.Services[0].Groups[0].Operations[0].Examples = []ir.Example{{
				Name: "s", Input: &ir.ScenarioInput{Params: map[ir.ParameterID]ir.Value{"parameter/x/q": *text("a,b")}},
			}}
			return doc
		}(), []finding{{"operation/x", `scenario "s" parameter "parameter/x/q" is a string, and type/l holds a list`}}},
		{"a string of an object under form", parameterOperation(ofType(objectT, text("R,100,G,200")), bindsQ(styled("form", off))), nil},
		{"a string of an object under exploded form", parameterOperation(ofType(objectT, text("R=100&G=200")), bindsQ(styled("form", nil))), nil},
		{"a string of an object under label", parameterOperation(ofType(objectT, text(".R,100")), bindsQ(styled("label", nil))), nil},
		{"a string of an object under matrix", parameterOperation(ofType(objectT, text(";R=100")), bindsQ(styled("matrix", on))), nil},
		{"a string of an object under cookie", parameterOperation(ofType(objectT, text("R,100")), bindsQ(styled("cookie", off))), nil},
		{"a string of an object under deepObject", parameterOperation(ofType(objectT, text("q[R]=100")), bindsQ(styled("deepObject", on))), nil},
		{"a string of an object under deepObject, not exploded", parameterOperation(ofType(objectT, text("q[R]=100")),
			bindsQ(styled("deepObject", off))), nil},
		{"a string of an object under pipeDelimited, not exploded", parameterOperation(ofType(objectT, text("R|100")),
			bindsQ(styled("pipeDelimited", nil))), nil},
		{"a string of an object under spaceDelimited, exploded", parameterOperation(ofType(objectT, text("R 100")),
			bindsQ(styled("spaceDelimited", on))), objectJudged},
		{"a string of an object under a content type", parameterOperation(ofType(objectT, text("R,100")), bindsQ(func(paramBinding *ir.HTTPParamBinding) {
			paramBinding.Style, paramBinding.ContentType = "", "application/json"
		})), nil},
		{"a string of an object under no binding", parameterOperation(ofType(objectT, text("R,100"))), objectJudged},
		{"a string of a map under form", parameterOperation(ofType(mapT, text("R,100")), bindsQ(styled("form", nil))), nil},
		{"a number of an object under form", parameterOperation(ofType(objectT, number("5")), bindsQ(styled("form", nil))),
			[]finding{{"parameter/x/q", "example 0 is a number, and type/o holds an object"}}},
		{"a bool of a map under deepObject", parameterOperation(ofType(mapT, &ir.Value{Kind: ir.ValueBool, Bool: true}),
			bindsQ(styled("deepObject", on))), []finding{{"parameter/x/q", "example 0 is a bool, and type/m holds an object"}}},
		{"a number of an object under simple", parameterOperation(ofType(objectT, number("42")), bindsQ(styled("simple", nil))),
			[]finding{{"parameter/x/q", "example 0 is a number, and type/o holds an object"}}},
		{"a bool of a list of integers under form", itemOperation(intT, &ir.Value{Kind: ir.ValueBool, Bool: true}),
			[]finding{{"parameter/x/q", "example 0 is a bool, and type/i holds a list"}}},
		{"a number of a list of bools under form", itemOperation(boolT, number("7")),
			[]finding{{"parameter/x/q", "example 0 is a number, and type/i holds a list"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, found(t, tc.doc, exampleCode))
		})
	}
}

// itemOperation is parameterOperation under form whose parameter is of the
// list type/i, of element type element, with the one example value.
func itemOperation(element ir.TypeRef, value *ir.Value) *ir.Document {
	doc := parameterOperation(ofType(ir.TypeRef{Target: "type/i"}, value), bindsQ(styled("form", nil)))
	doc.Types["type/i"] = &ir.List{ID: "type/i", ElementType: element, Provenance: provAt("type/i")}
	return doc
}

// boundedItems is itemOperation whose list declares the bounds list and whose
// element is the alias type/s of base, declaring the bounds element.
func boundedItems(base ir.TypeRef, element, list *ir.Constraints, value *ir.Value) *ir.Document {
	doc := itemOperation(ir.TypeRef{Target: "type/s"}, value)
	doc.Types["type/i"] = &ir.List{ID: "type/i", ElementType: ir.TypeRef{Target: "type/s"}, Constraints: list, Provenance: provAt("type/i")}
	doc.Types["type/s"] = &ir.Scalar{ID: "type/s", Base: &base, Constraints: element, Provenance: provAt("type/s")}
	return doc
}

// TestValidate_ANumberOrABoolIsOneItemOfAListsText holds a number or a bool
// example of a list or a tuple a style writes to be its text only as its one
// item, since it holds no delimiter: accepted where the list holding it, or
// holding its text, goes unrefused as a value of the type, counts, whole
// numbers and bounds included, the position's own too, so an enum's, a
// literal's or a union's item may be either, and never where an item may be
// bytes, though its text may be bytes or another item type hold it (#2574). A
// string of a list of leaves is accepted.
func TestValidate_ANumberOrABoolIsOneItemOfAListsText(t *testing.T) {
	t.Parallel()
	asNumber := []finding{{"parameter/x/q", "example 0 is a number, and type/i holds a list"}}
	asBool := []finding{{"parameter/x/q", "example 0 is a bool, and type/i holds a list"}}
	on := &ir.Value{Kind: ir.ValueBool, Bool: true}
	header := func(value *ir.Value) *ir.Document {
		doc := headerOperation(func(header *ir.Header) {
			header.Type, header.Examples = ir.TypeRef{Target: "type/i"}, []ir.Example{{Value: value}}
		})
		doc.Types["type/i"] = &ir.List{ID: "type/i", ElementType: intT, Provenance: provAt("type/i")}
		return doc
	}
	five, two := ir.BigVal("5"), int64(2)
	decimalT := ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveDecimal)}
	enumT := ir.TypeRef{Target: "type/e"}
	bytesItems := func(value *ir.Value) *ir.Document {
		bytesID := ir.PrimitiveTypeID(ir.PrimitiveBytes)
		return holding(itemOperation(ir.TypeRef{Target: bytesID}, value), &ir.Primitive{ID: bytesID, PrimitiveKind: ir.PrimitiveBytes})
	}
	tupleOf := func(value *ir.Value, elements ...ir.TypeRef) *ir.Document {
		return holding(itemOperation(intT, value), &ir.Tuple{ID: "type/i", ElementTypes: elements, Provenance: provAt("type/i")},
			&ir.Primitive{ID: ir.PrimitiveTypeID(ir.PrimitiveBytes), PrimitiveKind: ir.PrimitiveBytes})
	}
	textUnion := unionOf("type/u", stringT, boolT)
	textUnion.Closed = true
	bytesUnion := unionOf("type/u", ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveBytes)}, boolT)
	bytesUnion.Closed = true
	bytesPrimitive := &ir.Primitive{ID: ir.PrimitiveTypeID(ir.PrimitiveBytes), PrimitiveKind: ir.PrimitiveBytes}
	bytesIntUnion := unionOf("type/u", ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveBytes)}, intT)
	bytesIntUnion.Closed = true
	enumOf := func(kind ir.PrimitiveKind, listed, value *ir.Value) *ir.Document {
		return holding(itemOperation(enumT, value), &ir.Enum{
			ID: "type/e", ValueType: kind, Members: []ir.EnumMember{{ID: "enum-member/e/7", Value: *listed}}, Closed: true,
			Provenance: provAt("type/e"),
		})
	}
	ownCounts := func(counts *ir.Constraints) *ir.Document {
		doc := itemOperation(intT, number("8"))
		doc.Services[0].Groups[0].Operations[0].Params[0].Constraints = counts
		return doc
	}
	literalT, unionT := ir.TypeRef{Target: "type/t"}, ir.TypeRef{Target: "type/u"}
	literal := &ir.Literal{ID: "type/t", Value: *on, ValueType: ir.PrimitiveBool, Provenance: provAt("type/t")}
	boolOrInt := unionOf("type/u", boolT, intT)
	boolOrInt.Closed = true
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		want []finding
	}{
		{"a number of a list of integers", itemOperation(intT, number("7")), nil},
		{"a number of a list of strings", itemOperation(stringT, number("7")), nil},
		{"a number of a list of anything", itemOperation(anyT, number("7")), nil},
		{"a number of a list of bytes", bytesItems(number("5")), asNumber},
		{"a bool of a list of bytes", bytesItems(on), asBool},
		// #2574: 1234 is base64 text, but an item that may be bytes is never a number's.
		{"a number spelling a list of bytes", bytesItems(number("1234")), asNumber},
		{"a bool of a list of bools", itemOperation(boolT, on), nil},
		{"a bool of a list of strings", itemOperation(stringT, on), nil},
		{"a bool of a list of numbers", itemOperation(decimalT, on), asBool},
		{"a fraction of a list of integers", itemOperation(intT, number("8.5")), asNumber},
		{"a fraction of a list of numbers", itemOperation(decimalT, number("8.5")), nil},
		{"a number within its item's maximum", boundedItems(intT, &ir.Constraints{Max: &five}, nil, number("5")), nil},
		{"a number over its item's maximum", boundedItems(intT, &ir.Constraints{Max: &five}, nil, number("8")), asNumber},
		{"a number under the list's minimum count", boundedItems(intT, nil, &ir.Constraints{MinItems: &two}, number("8")), asNumber},
		{"a number over the list's maximum count", boundedItems(intT, nil, &ir.Constraints{MaxItems: new(int64(0))}, number("8")), asNumber},
		{"a number within the list's counts", boundedItems(intT, nil, &ir.Constraints{MinItems: new(int64(1)), MaxItems: new(int64(1))}, number("8")), nil},
		{"a number under the position's own minimum count", ownCounts(&ir.Constraints{MinItems: &two}), asNumber},
		{"a number over the position's own maximum count", ownCounts(&ir.Constraints{MaxItems: new(int64(0))}), asNumber},
		{"a number within the position's own counts", ownCounts(&ir.Constraints{MinItems: new(int64(1)), MaxItems: new(int64(1))}), nil},
		{"a bool longer than its text item's maximum", boundedItems(stringT, &ir.Constraints{MaxLength: &two}, nil, on), asBool},
		{"true within its text item's maximum", boundedItems(stringT, &ir.Constraints{MaxLength: new(int64(4))}, nil, on), nil},
		{"false longer than its text item's maximum", boundedItems(stringT, &ir.Constraints{MaxLength: new(int64(4))}, nil,
			&ir.Value{Kind: ir.ValueBool}), asBool},
		{"a number within its text item's maximum", boundedItems(stringT, &ir.Constraints{MaxLength: &two}, nil, number("12")), nil},
		{"a number shorter than its text item's minimum", boundedItems(stringT, &ir.Constraints{MinLength: &two}, nil, number("1")), asNumber},
		{"a number of a list of anything under the list's minimum count", boundedItems(anyT, nil, &ir.Constraints{MinItems: &two}, number("8")), asNumber},
		{"a fraction of a header's list of integers", header(number("1.5")), []finding{{"property/x/h", "example 0 is a number, and type/i holds a list"}}},
		{"a number of a header's list of integers", header(number("1")), nil},
		{"a number of a list of an enum it is no member of", enumOf(ir.PrimitiveInteger, number("7"), number("8")), asNumber},
		{"a number of a list of an enum it is a member of", enumOf(ir.PrimitiveInteger, number("7"), number("7")), nil},
		{"a number of a list of an enum of the text it spells", enumOf(ir.PrimitiveString, text("7"), number("7")), nil},
		{"a number of a list of an enum of another text", enumOf(ir.PrimitiveString, text("8"), number("7")), asNumber},
		{"a bool of a list of the literal it is", holding(itemOperation(literalT, on), literal), nil},
		{"a number of a list of a literal it is not", holding(itemOperation(literalT, number("1")), literal), asNumber},
		{"a number of a list of a union holding it", holding(itemOperation(unionT, number("7")), boolOrInt), nil},
		{"a number of a list of a union holding none", holding(itemOperation(unionT, number("7.5")), boolOrInt), asNumber},
		{"a number of a list of a union holding its text", holding(itemOperation(unionT, number("7.5")), textUnion), nil},
		{"a number of a list of a union of bytes and a bool", holding(itemOperation(unionT, number("7")), bytesUnion, bytesPrimitive), asNumber},
		// #2574: the integers hold 7, but an item that may be bytes is never a number's.
		{"a number of a list of a union of bytes and integers", holding(itemOperation(unionT, number("7")), bytesIntUnion, bytesPrimitive), asNumber},
		{"a number of a tuple of a union of bytes and a bool", holding(tupleOf(number("7"), unionT), bytesUnion), asNumber},
		{"a number of a tuple of one integer", tupleOf(number("7"), intT), nil},
		{"a number of a tuple whose element refuses it", tupleOf(number("7.5"), intT), asNumber},
		// #2574: 7 is the integer prefix's item, but the tuple's next item may be bytes.
		{"a number of a tuple with a bytes element", tupleOf(number("7"), intT, ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveBytes)}),
			asNumber},
		{"a string of a list of integers", itemOperation(intT, text("a,b")), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, found(t, tc.doc, exampleCode))
		})
	}
}

// TestValidate_ABytesItemTakesNoNumberOrBoolAsItsOneItem holds the bytes guard
// (structure.oneItemList) to its reason in docs/ir/values.md, with a row for
// each keyword of ir.Constraints at raw and at base64 bytes: as a list value, a
// number or a bool goes unrefused wherever the keyword binds no value of its kind
// (ConstraintKeyword.Binds), whatever its text, and anything else is refused
// exactly where ir.ConstraintsAdmit refuses it; as the one item, every number
// and bool is reported (#2574).
func TestValidate_ABytesItemTakesNoNumberOrBoolAsItsOneItem(t *testing.T) {
	t.Parallel()
	wire := stringT
	encodings := []struct {
		name     string
		encoding *ir.Encoding
	}{{"raw", nil}, {"base64", &ir.Encoding{Name: "base64", WireType: &wire}}}
	forms := []struct {
		name, words string
		value       *ir.Value
	}{
		{"5", "a number", number("5")}, {"true", "a bool", &ir.Value{Kind: ir.ValueBool, Bool: true}},
		{"false", "a bool", &ir.Value{Kind: ir.ValueBool}}, {`"5"`, "", text("5")}, {`"true"`, "", text("true")},
		{`"12345678"`, "", text("12345678")}, {`"abc"`, "", text("abc")},
	}
	textAlone := 0
	for keyword := range ir.ConstraintKeywords() {
		bound := boundRefusingFive(t, keyword)
		if ir.ConstraintsAdmit(bound, *text("5")) == ir.AdmitsNo && ir.ConstraintsAdmit(bound, *number("5")) != ir.AdmitsNo {
			textAlone++
		}
		for _, encoding := range encodings {
			for _, form := range forms {
				refused := keyword.Binds(form.value.Kind) && ir.ConstraintsAdmit(bound, *form.value) == ir.AdmitsNo
				bytesItems(t, form.name, fmt.Sprintf("of %s bytes under %s", encoding.name, keyword), bound, encoding.encoding, form.value,
					form.words, refused)
			}
		}
	}
	assert.Positive(t, textAlone, "no bound refuses a number's text and not the number, so the guard has no reason")
}

// bytesItems runs value, named name, written as the list holding it, refused
// where refused says, and, where words names its kind, as its one item, at a
// list of the alias type/s of bytes, bounded by bound and written in encoding,
// which where says.
func bytesItems(t *testing.T, name, where string, bound *ir.Constraints, encoding *ir.Encoding, value *ir.Value, words string,
	refused bool) {
	t.Helper()
	ofItems := func(example *ir.Value) *ir.Document {
		bytesID := ir.PrimitiveTypeID(ir.PrimitiveBytes)
		return holding(itemOperation(ir.TypeRef{Target: "type/s"}, example), &ir.Primitive{ID: bytesID, PrimitiveKind: ir.PrimitiveBytes},
			&ir.Scalar{ID: "type/s", Base: &ir.TypeRef{Target: bytesID}, Encoding: encoding, Constraints: bound, Provenance: provAt("type/s")})
	}
	var want []finding
	if refused {
		want = []finding{{"parameter/x/q", "example 0 is no value type/i admits"}}
	}
	t.Run("["+name+"] "+where, func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, want, found(t, ofItems(&ir.Value{Kind: ir.ValueList, List: []ir.Value{*value}}), exampleCode))
	})
	if words == "" {
		return
	}
	t.Run(name+" as the one item "+where, func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []finding{{"parameter/x/q", "example 0 is " + words + ", and type/i holds a list"}}, found(t, ofItems(value), exampleCode))
	})
}

// boundRefusingFive returns constraints stating keyword alone, at a value
// refusing 5 or "5" where keyword binds either and ir judges it: precision and
// scale, which ir does not read, and patternMessage, which bounds nothing alone,
// refuse neither.
func boundRefusingFive(t *testing.T, keyword ir.ConstraintKeyword) *ir.Constraints {
	t.Helper()
	eight, one, zero := ir.BigVal("8"), ir.BigVal("1"), int64(0)
	switch keyword {
	case ir.ConstraintKeywordMin:
		return &ir.Constraints{Min: &eight}
	case ir.ConstraintKeywordExclusiveMin:
		return &ir.Constraints{ExclusiveMin: &eight}
	case ir.ConstraintKeywordMax:
		return &ir.Constraints{Max: &one}
	case ir.ConstraintKeywordExclusiveMax:
		return &ir.Constraints{ExclusiveMax: &one}
	case ir.ConstraintKeywordMultipleOf:
		return &ir.Constraints{MultipleOf: new(ir.BigVal("3"))}
	case ir.ConstraintKeywordPrecision:
		return &ir.Constraints{Precision: new(int64(1))}
	case ir.ConstraintKeywordScale:
		return &ir.Constraints{Scale: &zero}
	case ir.ConstraintKeywordMinLength:
		return &ir.Constraints{MinLength: new(int64(8))}
	case ir.ConstraintKeywordMaxLength:
		return &ir.Constraints{MaxLength: &zero}
	case ir.ConstraintKeywordMinItems:
		return &ir.Constraints{MinItems: new(int64(2))}
	case ir.ConstraintKeywordMaxItems:
		return &ir.Constraints{MaxItems: &zero}
	case ir.ConstraintKeywordMinProperties:
		return &ir.Constraints{MinProperties: new(int64(1))}
	case ir.ConstraintKeywordMaxProperties:
		return &ir.Constraints{MaxProperties: &zero}
	case ir.ConstraintKeywordPattern:
		return &ir.Constraints{Pattern: "^a"}
	case ir.ConstraintKeywordPatternMessage:
		return &ir.Constraints{PatternMessage: "a"}
	default:
		require.Failf(t, "a keyword this test states no bound of", "%s", keyword)
		return nil
	}
}

// TestValidate_ASerializedDefaultOfAListOrAnObjectIsReported holds a
// parameter's and a header's default to its type where its examples may be
// written out: a default is a value an emitter writes into code, not a wire
// form.
func TestValidate_ASerializedDefaultOfAListOrAnObjectIsReported(t *testing.T) {
	t.Parallel()
	parameter := parameterOperation(func(parameter *ir.Parameter) { parameter.Default = text("a,b") }, bindsQ(styled("form", nil)))
	objectParameter := parameterOperation(func(parameter *ir.Parameter) { parameter.Type, parameter.Default = objectT, text("R,100") },
		bindsQ(styled("form", nil)))
	header := headerOperation(func(header *ir.Header) { header.Default = text("a,b") })

	assert.Equal(t, []finding{{"parameter/x/q", "default is a string, and type/l holds a list"}}, found(t, parameter, defaultCode))
	assert.Equal(t, []finding{{"parameter/x/q", "default is a string, and type/o holds an object"}}, found(t, objectParameter, defaultCode))
	assert.Equal(t, []finding{{"property/x/h", "default is a string, and type/l holds a list"}}, found(t, header, defaultCode))
}

// TestValidate_AParameterWrittenInAnEncodingHasNoKindJudged holds a parameter
// a media type alone serializes, through its own Encoding or a binding writing
// it whole under a content type, to have the kind of its examples alone
// unjudged, since its default is a value of the type. One whose own Encoding
// names anything else has both judged until #2178 decides, as has one a
// content type writes only a member of. A content type's binding ahead of one
// writing no list still serializes the parameter.
func TestValidate_AParameterWrittenInAnEncodingHasNoKindJudged(t *testing.T) {
	t.Parallel()
	content := func(paramBinding *ir.HTTPParamBinding) {
		paramBinding.Style, paramBinding.ContentType = "", "application/json"
	}
	valued := func(parameter *ir.Parameter) {
		parameter.Examples, parameter.Default = []ir.Example{{Value: text("a,b")}}, text("a,b")
	}
	for _, tc := range []struct {
		name                         string
		doc                          *ir.Document
		exampleJudged, defaultJudged bool
	}{
		{"under a content type", parameterOperation(valued, bindsQ(content)), false, true},
		{"under a content type, then a style writing no list", parameterOperation(valued, bindsQ(content), bindsQ(styled("deepObject", nil))),
			false, true},
		{"under its own encoding", parameterOperation(func(parameter *ir.Parameter) {
			valued(parameter)
			parameter.Encoding = &ir.Encoding{Name: "http-date"}
		}), true, true},
		{"under its own encoding naming a media type alone", parameterOperation(func(parameter *ir.Parameter) {
			valued(parameter)
			parameter.Encoding = &ir.Encoding{MediaType: "application/json"}
		}), false, true},
		{"under its own encoding and a content type", parameterOperation(func(parameter *ir.Parameter) {
			valued(parameter)
			parameter.Encoding = &ir.Encoding{Name: "http-date"}
		}, bindsQ(content)), false, true},
		{"where a content type writes a member", parameterOperation(valued, bindsQ(func(paramBinding *ir.HTTPParamBinding) {
			content(paramBinding)
			paramBinding.ParamPath = []ir.PropertyID{"property/m/a"}
		})), true, true},
		{"where a content type writes another parameter", parameterOperation(valued, bindsQ(func(paramBinding *ir.HTTPParamBinding) {
			content(paramBinding)
			paramBinding.Param = "parameter/x/other"
		})), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var wantExample, wantDefault []finding
			if tc.exampleJudged {
				wantExample = []finding{{"parameter/x/q", "example 0 is a string, and type/l holds a list"}}
			}
			if tc.defaultJudged {
				wantDefault = []finding{{"parameter/x/q", "default is a string, and type/l holds a list"}}
			}
			assert.Equal(t, wantExample, found(t, tc.doc, exampleCode))
			assert.Equal(t, wantDefault, found(t, tc.doc, defaultCode))
		})
	}
}

// TestValidate_AHeaderWrittenInAnEncodingHasNoKindJudged holds a header whose
// Encoding names a media type alone, as one declared by content has, to have
// the kind of its examples alone unjudged, as a parameter a content type writes
// has, and one whose Encoding names a scheme the kind of neither. An Encoding
// naming no scheme and more than a media type encodes nothing, so both are
// judged. Its example is an object, which no style writes for a list.
func TestValidate_AHeaderWrittenInAnEncodingHasNoKindJudged(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                         string
		encoding                     *ir.Encoding
		exampleJudged, defaultJudged bool
	}{
		{"a media type alone", &ir.Encoding{MediaType: "application/json"}, false, true},
		{"a media type and a name", &ir.Encoding{MediaType: "application/json", Name: "base64"}, false, false},
		{"a media type and a schema", &ir.Encoding{MediaType: "application/json", Schema: &stringT}, true, true},
		{"a media type and a wire type", &ir.Encoding{MediaType: "application/json", WireType: &stringT}, true, true},
		{"a name alone", &ir.Encoding{Name: "http-date"}, false, false},
		{"nothing", &ir.Encoding{}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := headerOperation(func(header *ir.Header) {
				header.Encoding, header.Default = tc.encoding, text("a,b")
				header.Examples = []ir.Example{{Value: &ir.Value{Kind: ir.ValueObject}}}
			})
			var wantExample, wantDefault []finding
			if tc.exampleJudged {
				wantExample = []finding{{"property/x/h", "example 0 is an object, and type/l holds a list"}}
			}
			if tc.defaultJudged {
				wantDefault = []finding{{"property/x/h", "default is a string, and type/l holds a list"}}
			}
			assert.Equal(t, wantExample, found(t, doc, exampleCode))
			assert.Equal(t, wantDefault, found(t, doc, defaultCode))
		})
	}
}

// TestValidate_AnEncodingExcusesNoMemberAndNoNull holds a value written in an
// encoding, by a header's own Encoding, a media type alone or a content type
// writing the parameter whole, to be judged for an enum's members, a literal's
// value and null all the same, its default and its examples alike: an encoding
// excuses only the kind, whole numbers and bounds, until #2178 decides.
func TestValidate_AnEncodingExcusesNoMemberAndNoNull(t *testing.T) {
	t.Parallel()
	content := bindsQ(func(paramBinding *ir.HTTPParamBinding) {
		paramBinding.Style, paramBinding.ContentType = "", "application/json"
	})
	type written func(typ ir.TypeRef, value *ir.Value) *ir.Document
	parameter := func(encoding *ir.Encoding, bindings ...ir.HTTPBinding) written {
		return func(typ ir.TypeRef, value *ir.Value) *ir.Document {
			return parameterOperation(func(parameter *ir.Parameter) {
				parameter.Type, parameter.Encoding, parameter.Default = typ, encoding, value
				parameter.Examples = []ir.Example{{Value: value}}
			}, bindings...)
		}
	}
	header := func(encoding *ir.Encoding) written {
		return func(typ ir.TypeRef, value *ir.Value) *ir.Document {
			return headerOperation(func(header *ir.Header) {
				header.Type, header.Encoding, header.Default = typ, encoding, value
				header.Examples = []ir.Example{{Value: value}}
			})
		}
	}
	for _, position := range []struct {
		name string
		node string
		doc  written
	}{
		{"a parameter under a media type alone", "parameter/x/q", parameter(&ir.Encoding{MediaType: "application/json"})},
		{"a parameter under a content type", "parameter/x/q", parameter(nil, content)},
		{"a header under its own encoding", "property/x/h", header(&ir.Encoding{Name: "http-date"})},
		{"a header under a media type alone", "property/x/h", header(&ir.Encoding{MediaType: "text/plain"})},
	} {
		for _, value := range []struct {
			name  string
			typ   ir.TypeRef
			value *ir.Value
			why   string
		}{
			{"no member of an enum", ir.TypeRef{Target: "type/e"}, text("blue"), "is not a member of enum type/e"},
			{"another value than a literal's", ir.TypeRef{Target: "type/four"}, number("5"), "is not the value of literal type/four"},
			{"null where none is admitted", listT, null(), "is null, and type/l is not nullable here"},
		} {
			t.Run(position.name+", "+value.name, func(t *testing.T) {
				t.Parallel()
				doc := position.doc(value.typ, value.value)
				doc.Types["type/e"] = &ir.Enum{ID: "type/e", ValueType: ir.PrimitiveString, Closed: true, Members: []ir.EnumMember{
					{ID: "enum-member/red", Value: *text("red")},
				}, Provenance: provAt("type/e")}
				doc.Types["type/four"] = &ir.Literal{ID: "type/four", Value: *number("4"), Provenance: provAt("type/four")}
				assert.Equal(t, []finding{{position.node, "example 0 " + value.why}}, found(t, doc, exampleCode))
				assert.Equal(t, []finding{{position.node, "default " + value.why}}, found(t, doc, defaultCode))
			})
		}
	}
}

// headerOperation is structuredDoc holding one operation whose response
// declares the header property/x/h, of type listT, shaped by set.
func headerOperation(set func(*ir.Header)) *ir.Document {
	doc := structuredDoc()
	header := ir.Header{Property: property("property/x/h", listT, nil)}
	set(&header)
	doc.Services = []ir.Service{{ID: "service/x", Groups: []ir.OperationGroup{{ID: "operation-group/x", Operations: []ir.Operation{{
		ID: "operation/x", Responses: []ir.Response{{Headers: []ir.Header{header}}},
	}}}}}}
	return doc
}

// TestValidate_AHeadersSerializedExampleOfAListOrAnObjectIsAccepted holds a
// header's scalar example of a list or an object to be the value written out
// where its style can write that shape, simple where it states none, as a
// parameter's is, and a model property's, which has no style, to be judged.
func TestValidate_AHeadersSerializedExampleOfAListOrAnObjectIsAccepted(t *testing.T) {
	t.Parallel()
	judged := []finding{{"property/x/h", "example 0 is a string, and type/l holds a list"}}
	objectJudged := []finding{{"property/x/h", "example 0 is a string, and type/o holds an object"}}
	objectExample := func(style string, explode *bool) func(*ir.Header) {
		return func(header *ir.Header) {
			header.Type, header.Examples, header.Style, header.Explode = objectT, []ir.Example{{Value: text("R,100")}}, style, explode
		}
	}
	example := func(style string, explode *bool) func(*ir.Header) {
		return func(header *ir.Header) {
			header.Examples, header.Style, header.Explode = []ir.Example{{Value: text("a,b")}}, style, explode
		}
	}
	part := headerOperation(example("", nil))
	operation := &part.Services[0].Groups[0].Operations[0]
	operation.Request = &ir.Payload{Contents: []ir.Content{{
		MediaType: "multipart/form-data", Type: listT,
		Encoding: map[ir.PropertyID]ir.PartEncoding{"property/m/p": {Headers: operation.Responses[0].Headers}},
	}}}
	operation.Responses = nil
	commonError := headerOperation(example("", nil))
	commonError.Services[0].CommonErrors = []ir.ErrorCase{{Headers: commonError.Services[0].Groups[0].Operations[0].Responses[0].Headers}}
	commonError.Services[0].Groups[0].Operations[0].Responses = nil
	modelProperty := modelOf(property("property/x/h", listT, exampled(text("a,b"))))
	modelProperty.Types["type/l"] = &ir.List{ID: "type/l", ElementType: stringT, Provenance: provAt("type/l")}
	objectModel := modelOf(property("property/x/h", objectT, exampled(text("R,100"))))
	objectModel.Types["type/o"] = &ir.Model{ID: "type/o", Provenance: provAt("type/o")}
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		want []finding
	}{
		{"a response's header stating no style", headerOperation(example("", nil)), nil},
		{"a response's header under simple", headerOperation(example("simple", nil)), nil},
		{"a response's header under deepObject", headerOperation(example("deepObject", nil)), judged},
		{"a response's header under spaceDelimited, exploded", headerOperation(example("spaceDelimited", new(true))), judged},
		{"a part's header", part, nil},
		{"a common error's header", commonError, nil},
		{"a model's property", modelProperty, judged},
		{"a response's header of an object stating no style", headerOperation(objectExample("", nil)), nil},
		{"a response's header of an object under spaceDelimited, exploded", headerOperation(objectExample("spaceDelimited", new(true))), objectJudged},
		{"a model's property of an object", objectModel, objectJudged},
		{"a response's header of a map spread by a Prefix", headerOperation(func(header *ir.Header) {
			header.Type, header.Examples, header.Prefix = mapT, []ir.Example{{Value: text("a,1")}}, new("x-")
		}), []finding{{"property/x/h", "example 0 is a string, and type/m holds an object"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, found(t, tc.doc, exampleCode))
		})
	}
}

// holding is doc holding each of types under its own ID as well.
func holding(doc *ir.Document, types ...ir.TypeDef) *ir.Document {
	for _, typeDef := range types {
		doc.Types[typeDef.Common().ID] = typeDef
	}
	return doc
}

// unionOf is the union id whose variants are of the types variants.
func unionOf(id ir.TypeID, variants ...ir.TypeRef) *ir.Union {
	built := &ir.Union{ID: id, Provenance: provAt(string(id))}
	for i := range variants {
		built.Variants = append(built.Variants, ir.Variant{Type: variants[i]})
	}
	return built
}

// repeated is n copies of typ.
func repeated(typ ir.TypeRef, n int) []ir.TypeRef {
	out := make([]ir.TypeRef, n)
	for i := range out {
		out[i] = typ
	}
	return out
}

// literals is n string literals, each a leaf of its own, their IDs prefix and
// a number, and the references to them.
func literals(prefix string, n int) ([]ir.TypeRef, []ir.TypeDef) {
	refs, types := make([]ir.TypeRef, n), make([]ir.TypeDef, n)
	for i := range n {
		id := ir.TypeID(fmt.Sprintf("%s%d", prefix, i))
		refs[i], types[i] = ir.TypeRef{Target: id}, &ir.Literal{ID: id, Value: *text("a"), ValueType: ir.PrimitiveString, Provenance: provAt(string(id))}
	}
	return refs, types
}

// TestValidate_AStringIsTheTextOfLeavesAlone holds a string example to be a
// list's or an object's text only where its items or members are leaves, as
// a style arranges nothing deeper (docs/emitters/refine/text.md): a list or a
// tuple of leaves, a map of leaves, and a model whose flattened members and
// catch-alls are leaves, a union of leaves being one, however deep, up to the
// types one reading of a leaf takes (MaxLeafReads). A list or an object
// holding a list or an object has every such string judged.
func TestValidate_AStringIsTheTextOfLeavesAlone(t *testing.T) {
	t.Parallel()
	listJudged := []finding{{"parameter/x/q", "example 0 is a string, and type/i holds a list"}}
	objectJudged := []finding{{"parameter/x/q", "example 0 is a string, and type/n holds an object"}}
	unionT, innerT, wideT := ir.TypeRef{Target: "type/u"}, ir.TypeRef{Target: "type/v"}, ir.TypeRef{Target: "type/w"}
	itemsOf := func(element ir.TypeRef, types ...ir.TypeDef) *ir.Document {
		return holding(itemOperation(element, text("a,b")), types...)
	}
	tupleOf := func(rest *ir.TypeRef, elements ...ir.TypeRef) *ir.Document {
		return itemsOf(stringT, &ir.Tuple{ID: "type/i", ElementTypes: elements, Rest: rest, Provenance: provAt("type/i")})
	}
	modelHolding := func(set func(*ir.Model), types ...ir.TypeDef) *ir.Document {
		built := &ir.Model{ID: "type/n", Provenance: provAt("type/n")}
		set(built)
		doc := parameterOperation(ofType(ir.TypeRef{Target: "type/n"}, text("a,1")), bindsQ(styled("form", new(false))))
		return holding(doc, append(types, built)...)
	}
	memberOf := func(typ ir.TypeRef) func(*ir.Model) {
		return func(built *ir.Model) { built.Properties = []ir.Property{property("property/n/a", typ, nil)} }
	}
	withCatchAll := func(additional ir.AdditionalProperties) func(*ir.Model) {
		return func(built *ir.Model) { built.AdditionalProperties = &additional }
	}
	base := &ir.Model{ID: "type/b", Properties: []ir.Property{property("property/b/a", objectT, nil)}, Provenance: provAt("type/b")}
	enum := &ir.Enum{ID: "type/e", ValueType: ir.PrimitiveString, Members: []ir.EnumMember{{ID: "enum-member/e/a", Value: *text("a")}},
		Provenance: provAt("type/e")}
	external := &ir.External{ID: "type/x", Identity: "x", Provenance: provAt("type/x")}
	leafRefs, leafTypes := literals("type/c", pass.MaxLeafReads)
	literalTypes := func(n int) []ir.TypeDef { return slices.Clone(leafTypes[:n]) }
	// An alias is read as the type its chain ends at.
	aliasOf := func(list *ir.List) *ir.Document {
		return holding(parameterOperation(ofType(ir.TypeRef{Target: "type/s"}, text("a,b")), bindsQ(styled("form", new(false)))),
			list, &ir.Scalar{ID: "type/s", Base: &ir.TypeRef{Target: list.ID}, Provenance: provAt("type/s")})
	}
	// The registry key is what the model is read at, whatever ID it states.
	keyedApart := parameterOperation(ofType(ir.TypeRef{Target: "type/n"}, text("a,1")), bindsQ(styled("form", new(false))))
	keyedApart.Types["type/n"] = &ir.Model{
		ID: "type/elsewhere", Properties: []ir.Property{property("property/n/a", listT, nil)}, Provenance: provAt("type/n"),
	}
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		want []finding
	}{
		{"a list of models", itemsOf(objectT), listJudged},
		{"a list of lists", itemsOf(listT), listJudged},
		{"a list of maps", itemsOf(mapT), listJudged},
		{"a list of an enum", itemsOf(ir.TypeRef{Target: "type/e"}, enum), nil},
		{"a list of anything", itemsOf(anyT), nil},
		{"a list of an external type", itemsOf(ir.TypeRef{Target: "type/x"}, external), nil},
		{"a list of a union of leaves", itemsOf(unionT, unionOf("type/u", stringT, intT)), nil},
		{"a list of a union holding a list", itemsOf(unionT, unionOf("type/u", stringT, listT)), listJudged},
		{"a list of a union of a union of leaves", itemsOf(unionT, unionOf("type/u", innerT), unionOf("type/v", stringT)), nil},
		{"a list of a union of a union holding a model", itemsOf(unionT, unionOf("type/u", stringT, innerT), unionOf("type/v", objectT)),
			listJudged},
		{"a list of a union that is its own variant and a string", itemsOf(unionT, unionOf("type/u", unionT, stringT)), nil},
		{"a list of a union that is its own variant and a list", itemsOf(unionT, unionOf("type/u", unionT, listT)), listJudged},
		{"a list of a union of one leaf more times than types are read", itemsOf(unionT, unionOf("type/u", repeated(stringT, pass.MaxLeafReads)...)), nil},
		{"a list of a union of as many leaves as types are read", itemsOf(unionT, append(literalTypes(pass.MaxLeafReads-1), unionOf("type/u", leafRefs[:pass.MaxLeafReads-1]...))...), nil},
		{"a list of a union of itself and as many leaves as types are read", itemsOf(unionT, append(literalTypes(pass.MaxLeafReads-1),
			unionOf("type/u", append([]ir.TypeRef{unionT}, leafRefs[:pass.MaxLeafReads-1]...)...))...), nil},
		{"a list of a union of more leaves than types are read", itemsOf(unionT, append(literalTypes(pass.MaxLeafReads), unionOf("type/u", leafRefs[:pass.MaxLeafReads]...))...),
			listJudged},
		{"a list of a union of two unions sharing their leaves", itemsOf(unionT, append(literalTypes(pass.MaxLeafReads-3),
			unionOf("type/u", innerT, wideT), unionOf("type/v", leafRefs[:pass.MaxLeafReads-3]...), unionOf("type/w", leafRefs[:pass.MaxLeafReads-3]...))...), nil},
		{"a list of a union of two unions of more leaves than types are read", itemsOf(unionT, append(literalTypes(pass.MaxLeafReads-2),
			unionOf("type/u", innerT, wideT), unionOf("type/v", leafRefs[:pass.MaxLeafReads/2-1]...),
			unionOf("type/w", leafRefs[pass.MaxLeafReads/2-1:pass.MaxLeafReads-2]...))...), listJudged},
		{"a tuple of leaves", tupleOf(nil, stringT, intT), nil},
		{"a tuple holding a model", tupleOf(nil, stringT, objectT), listJudged},
		{"a tuple of leaves and a rest of leaves", tupleOf(&intT, stringT), nil},
		{"a tuple of leaves and a rest of lists", tupleOf(&listT, stringT), listJudged},
		{"a tuple holding a model and a rest of leaves", tupleOf(&intT, objectT), listJudged},
		{"a map of lists", holding(parameterOperation(ofType(ir.TypeRef{Target: "type/n"}, text("a,b")), bindsQ(styled("form", nil))),
			&ir.MapT{ID: "type/n", Value: listT, Provenance: provAt("type/n")}), objectJudged},
		{"a model of leaves", modelHolding(memberOf(intT)), nil},
		{"a model holding a list, keyed apart from its ID", keyedApart, objectJudged},
		{"an alias of a list of leaves", aliasOf(&ir.List{ID: "type/i", ElementType: stringT, Provenance: provAt("type/i")}), nil},
		{"an alias of a list of models", aliasOf(&ir.List{ID: "type/i", ElementType: objectT, Provenance: provAt("type/i")}),
			[]finding{{"parameter/x/q", "example 0 is a string, and type/s holds a list"}}},
		{"a model holding a list", modelHolding(memberOf(listT)), objectJudged},
		{"a model holding a model through its base", modelHolding(func(built *ir.Model) {
			built.Base = &ir.TypeRef{Target: "type/b"}
		}, base), objectJudged},
		{"a model composing a union", modelHolding(func(built *ir.Model) {
			built.Mixins = []ir.TypeRef{unionT}
		}, unionOf("type/u", stringT)), objectJudged},
		{"a model whose catch-all holds leaves", modelHolding(withCatchAll(ir.AdditionalProperties{Value: &stringT})), nil},
		{"a model whose catch-all holds lists", modelHolding(withCatchAll(ir.AdditionalProperties{Value: &listT})), objectJudged},
		{"a model whose pattern holds leaves", modelHolding(withCatchAll(ir.AdditionalProperties{Patterns: []ir.PatternProperties{
			{Pattern: "^a", Value: intT},
		}})), nil},
		{"a model whose pattern holds models", modelHolding(withCatchAll(ir.AdditionalProperties{Value: &stringT, Patterns: []ir.PatternProperties{
			{Pattern: "^a", Value: intT}, {Pattern: "^b", Value: objectT},
		}})), objectJudged},
		{"a model whose base's catch-all holds maps", modelHolding(func(built *ir.Model) {
			built.Base = &ir.TypeRef{Target: "type/b"}
		}, &ir.Model{ID: "type/b", AdditionalProperties: &ir.AdditionalProperties{Value: &mapT}, Provenance: provAt("type/b")}), objectJudged},
		{"a model holding a model under deepObject", holding(parameterOperation(ofType(ir.TypeRef{Target: "type/n"}, text("q[a]=1")),
			bindsQ(styled("deepObject", nil))), &ir.Model{
			ID: "type/n", Properties: []ir.Property{property("property/n/a", objectT, nil)}, Provenance: provAt("type/n"),
		}), objectJudged},
		{"a number of a list of lists", itemOperation(listT, number("1")), []finding{
			{"parameter/x/q", "example 0 is a number, and type/i holds a list"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, found(t, tc.doc, exampleCode))
		})
	}
}

// leafAskingDocument is valueDoc holding n operations, the ith binding one
// query parameter of the type parameterType(i) under form with n examples, the
// ith example(i), and the model type/n, which holds n members, the ith of the
// type memberType(i).
func leafAskingDocument(n int, parameterType, memberType func(i int) ir.TypeRef, example func(i int) *ir.Value) *ir.Document {
	doc := valueDoc()
	asked := &ir.Model{ID: "type/n", Provenance: provAt("type/n")}
	examples := make([]ir.Example, n)
	operations := make([]ir.Operation, n)
	for i := range n {
		asked.Properties = append(asked.Properties, property(fmt.Sprintf("property/n/p%d", i), memberType(i), nil))
		examples[i] = ir.Example{Value: example(i)}
	}
	for i := range operations {
		id := ir.ParameterID(fmt.Sprintf("parameter/x%d/q", i))
		operations[i] = ir.Operation{
			ID:     ir.OperationID(fmt.Sprintf("operation/x%d", i)),
			Params: []ir.Parameter{{ID: id, Type: parameterType(i), Examples: examples, Provenance: provAt(string(id))}},
			Bindings: ir.OperationBindings{HTTP: []ir.HTTPBinding{{
				Method: "GET", URITemplate: fmt.Sprintf("/x%d{?q}", i), ParamBindings: []ir.HTTPParamBinding{{
					Param: id, Location: ir.HTTPLocationQuery, WireName: "q", Style: "form",
				}},
			}}},
			Provenance: provAt(fmt.Sprintf("operation/x%d", i)),
		}
	}
	doc.Services = []ir.Service{{ID: "service/x", Groups: []ir.OperationGroup{{ID: "operation-group/x", Operations: operations}}}}
	doc.Types[asked.ID] = asked
	return doc
}

// TestValidate_ReadsEachTypeForLeavesOnce holds each type to be read once for
// the run for each thing asked of it, however many positions, examples and
// members ask: how each type a position names is arranged, how the model is
// written, and whether each distinct type its members are, and each variant,
// is a leaf, at n, 2n and 4n of each, so the work grows with the types and not
// with the product of what asks of them. An example that is the model's value
// asks nothing.
func TestValidate_ReadsEachTypeForLeavesOnce(t *testing.T) {
	t.Parallel()
	oneUnion := func(int) ir.TypeRef { return ir.TypeRef{Target: "type/u"} }
	theUnion := func(int) []ir.TypeDef { return []ir.TypeDef{unionOf("type/u", stringT, intT)} }
	written := func(i int) *ir.Value { return text(fmt.Sprintf("p0,v%d", i)) }
	theModel := func(int) ir.TypeRef { return ir.TypeRef{Target: "type/n"} }
	aUnionEach := func(i int) ir.TypeRef { return ir.TypeRef{Target: ir.TypeID(fmt.Sprintf("type/w%d", i))} }
	for _, tc := range []struct {
		name          string
		parameterType func(i int) ir.TypeRef
		member        func(i int) ir.TypeRef
		types         func(n int) []ir.TypeDef
		example       func(i int) *ir.Value
		want          func(n int) int
	}{
		{"members of one union", theModel, oneUnion, theUnion, written, func(int) int { return 3 }},
		{
			"members of a union each", theModel,
			func(i int) ir.TypeRef { return ir.TypeRef{Target: ir.TypeID(fmt.Sprintf("type/u%d", i))} },
			func(n int) []ir.TypeDef {
				unions := make([]ir.TypeDef, n)
				for i := range unions {
					unions[i] = unionOf(ir.TypeID(fmt.Sprintf("type/u%d", i)), stringT, intT)
				}
				return unions
			},
			written,
			func(n int) int { return n + 2 },
		},
		{
			"positions of a union each over the model", aUnionEach, oneUnion,
			func(n int) []ir.TypeDef {
				unions := theUnion(n)
				for i := range n {
					positionUnion := unionOf(aUnionEach(i).Target, theModel(i), boolT)
					positionUnion.Closed = true
					unions = append(unions, positionUnion)
				}
				return unions
			},
			written,
			func(n int) int { return n + 4 },
		},
		{
			"examples that are the model's value", theModel, oneUnion, theUnion,
			func(int) *ir.Value { return &ir.Value{Kind: ir.ValueObject} },
			func(int) int { return 0 },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, n := range []int{4, 8, 16} {
				doc := holding(leafAskingDocument(n, tc.parameterType, tc.member, tc.example), tc.types(n)...)
				require.Empty(t, found(t, doc, exampleCode), "each example is the model, as a value or written out")
				assert.Equal(t, tc.want(n), pass.LeafReads(t, doc), "%d positions, examples and members", n)
			}
		})
	}
}

// TestValidate_AUnionsExampleMayBeAVariantWrittenOut holds a scalar example of
// a union position a style writes to be a variant written out, where every
// variant is a leaf or a list, a tuple, a map or a model of leaves: a string
// where the style writes a shape a variant takes, and a number or a bool where
// the union leaves the list holding it, or its text, unrefused, and so does one
// of its list variants none of whose items may be bytes. A union holding more
// than leaves, a nested one among them, is judged.
func TestValidate_AUnionsExampleMayBeAVariantWrittenOut(t *testing.T) {
	t.Parallel()
	unionT, innerT := ir.TypeRef{Target: "type/u"}, ir.TypeRef{Target: "type/v"}
	ints, objects := ir.TypeRef{Target: "type/i"}, ir.TypeRef{Target: "type/j"}
	bytesID := ir.PrimitiveTypeID(ir.PrimitiveBytes)
	closed := func(id ir.TypeID, variants ...ir.TypeRef) *ir.Union {
		built := unionOf(id, variants...)
		built.Closed = true
		return built
	}
	unionOfAt := func(style string, value *ir.Value, variants ...ir.TypeRef) *ir.Document {
		return holding(parameterOperation(ofType(unionT, value), bindsQ(styled(style, new(false)))), closed("type/u", variants...),
			&ir.List{ID: "type/i", ElementType: intT, Provenance: provAt("type/i")},
			&ir.List{ID: "type/j", ElementType: objectT, Provenance: provAt("type/j")},
			&ir.List{ID: "type/b", ElementType: ir.TypeRef{Target: bytesID}, Provenance: provAt("type/b")},
			&ir.List{ID: "type/o", ElementType: boolT, Provenance: provAt("type/o")},
			&ir.Primitive{ID: bytesID, PrimitiveKind: ir.PrimitiveBytes},
			&ir.Scalar{ID: "type/a", Base: &ints, Provenance: provAt("type/a")},
			&ir.Scalar{ID: "type/z", Base: &ints, Constraints: &ir.Constraints{MinItems: new(int64(2))}, Provenance: provAt("type/z")},
			closed("type/v", ints, boolT))
	}
	judged := []finding{{"parameter/x/q", "example 0 is no value type/u admits"}}
	aliasOfUnion := holding(unionOfAt("form", text("1,2"), ints, mapT), &ir.Scalar{ID: "type/y", Base: &unionT, Provenance: provAt("type/y")})
	aliasOfUnion.Services[0].Groups[0].Operations[0].Params[0].Type = ir.TypeRef{Target: "type/y"}
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		want []finding
	}{
		{"a string of a list or a map of leaves", unionOfAt("form", text("1,2"), ints, mapT), nil},
		{"a string of a list of leaves or a bool", unionOfAt("form", text("1,2"), ints, boolT), nil},
		{"a string of a list of models or a bool", unionOfAt("form", text("1,2"), objects, boolT), judged},
		{"a string of a list or a map under deepObject", unionOfAt("deepObject", text("a"), ints, mapT), nil},
		{"a string of a map or a list under deepObject", unionOfAt("deepObject", text("a"), mapT, ints), nil},
		{"a string of a list or a bool under deepObject", unionOfAt("deepObject", text("a"), ints, boolT), judged},
		{"a string of a union holding a list", unionOfAt("form", text("1,2"), innerT, mapT), judged},
		{"a number one item of a list variant", unionOfAt("form", number("8"), ints, boolT), nil},
		{"a number no variant's item", unionOfAt("form", number("8.5"), ints, boolT), []finding{
			{"parameter/x/q", "example 0 is no value type/u admits"},
		}},
		{"a number of a list of bytes or integers", unionOfAt("form", number("8"), ir.TypeRef{Target: "type/b"}, ints), nil},
		{"a number of a list of integers or bytes", unionOfAt("form", number("8"), ints, ir.TypeRef{Target: "type/b"}), nil},
		{"a number of a list of bytes or a bool", unionOfAt("form", number("8"), ir.TypeRef{Target: "type/b"}, boolT), judged},
		{"a number of a list of integers or of bools", unionOfAt("form", number("8"), ints, ir.TypeRef{Target: "type/o"}), nil},
		{"a number over an alias's count of a list, or of bytes", unionOfAt("form", number("8"), ir.TypeRef{Target: "type/z"},
			ir.TypeRef{Target: "type/b"}), judged},
		{"a fraction of a list of bytes or integers", unionOfAt("form", number("8.5"), ir.TypeRef{Target: "type/b"}, ints), judged},
		{"a number of a map or a list under deepObject", unionOfAt("deepObject", number("8"), mapT, ints), judged},
		{"a string of an alias of a list or a bool", unionOfAt("form", text("1,2"), ir.TypeRef{Target: "type/a"}, boolT), nil},
		{"a number of an alias of a list or a bool", unionOfAt("form", number("8"), ir.TypeRef{Target: "type/a"}, boolT), nil},
		{"a number over an alias's count of a list or a bool", unionOfAt("form", number("8"), ir.TypeRef{Target: "type/z"}, boolT), judged},
		{"a string of an alias of a union of a list and a map", aliasOfUnion, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, found(t, tc.doc, exampleCode))
		})
	}
}

// TestValidate_ANumbersOneItemCostsWhatItsListDoes holds a number accepted as
// a list's one item to take no more value admission judgments than the list
// holding it written as a value: oneItem judges the site's own type once, not
// again as the list it names or the alias of one, and at a union the union and
// its list variant, not its map, which no list value is.
func TestValidate_ANumbersOneItemCostsWhatItsListDoes(t *testing.T) {
	t.Parallel()
	fewest := func(doc *ir.Document) int {
		t.Helper()
		require.Empty(t, found(t, doc, exampleCode), "the example is accepted, so its judgments are all spent")
		for judgments := range 64 {
			if len(withCode(pass.ValueFindingsWithin(doc, judgments), budgetCode)) == 0 {
				return judgments
			}
		}
		require.FailNow(t, "one example judged in so few judgments")
		return 0
	}
	asList := &ir.Value{Kind: ir.ValueList, List: []ir.Value{*number("8")}}
	asText := itemOperation(intT, number("8"))
	asValue := itemOperation(intT, asList)
	assert.Equal(t, fewest(asValue), fewest(asText))

	aliased := func(value *ir.Value) *ir.Document {
		doc := holding(itemOperation(intT, value), &ir.Scalar{ID: "type/a", Base: &ir.TypeRef{Target: "type/i"}, Provenance: provAt("type/a")})
		doc.Services[0].Groups[0].Operations[0].Params[0].Type = ir.TypeRef{Target: "type/a"}
		return doc
	}
	assert.Equal(t, fewest(aliased(asList)), fewest(aliased(number("8"))), "an alias of the list, judged once")

	mapOrList := unionOf("type/u", mapT, ir.TypeRef{Target: "type/i"})
	mapOrList.Closed = true
	ofUnion := func(value *ir.Value) *ir.Document {
		return holding(parameterOperation(ofType(ir.TypeRef{Target: "type/u"}, value), bindsQ(styled("form", new(false)))), mapOrList,
			&ir.List{ID: "type/i", ElementType: intT, Provenance: provAt("type/i")})
	}
	assert.Equal(t, fewest(ofUnion(asList))+fewest(asValue), fewest(ofUnion(number("8"))), "the union, then its list")
}

// oneItemOutcome is where a form of a number or a bool, as itself or as its
// text, ends in oneItem: refused by the type, admitted by a list oneItem names,
// unknown at one, whose item carries an assertion the reader does not read, or
// unrefused only by a list of bytes, which it names none of.
type oneItemOutcome int

// The outcomes a form of the one item may end in, and their number.
const (
	refusedByTheType oneItemOutcome = iota
	admittedByANamedList
	unknownAtANamedList
	unrefusedByBytesAlone
	oneItemOutcomes
)

// String names the outcome in a subtest's name.
func (outcome oneItemOutcome) String() string {
	return [...]string{"refused by the type", "admitted by a named list", "unknown at a named list", "unrefused by bytes alone"}[outcome]
}

// TestValidate_ANumberOrABoolIsOneItemWhereAListLeavesItUnrefused sweeps
// oneItem's branches: the outcome each form of the item, as itself or as its
// text, ends in, each pair a type gives; whether the type is ambiguous, by a
// count at the position refusing one item or an exclusive union of two lists
// alike; the slot the item fills; the lists named directly or through aliases;
// and where they sit, at the position or first or later in a union. Only a
// form a named list leaves unrefused is the item, and none under that count;
// that union refuses one its lists admit, not one they cannot judge.
func TestValidate_ANumberOrABoolIsOneItemWhereAListLeavesItUnrefused(t *testing.T) {
	t.Parallel()
	bytesT := ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveBytes)}
	on := &ir.Value{Kind: ir.ValueBool, Bool: true}
	// An item the reader cannot judge: it carries a not beside its base, which
	// the reader does not read, so what the base admits it answers unknown. The
	// OpenAPI compiler lowers an item schema holding a not so.
	unreadOf := func(id ir.TypeID, base ir.TypeRef) *ir.Scalar {
		return &ir.Scalar{ID: id, Base: &base, Provenance: provAt(string(id)),
			Unmodeled: ir.Unmodeled{"openapi:not": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"const":3}`)}}}
	}
	// The item types every row's document holds besides its lists.
	itemTypes := []ir.TypeDef{
		&ir.Primitive{ID: bytesT.Target, PrimitiveKind: ir.PrimitiveBytes},
		unreadOf("type/unread-number", intT), unreadOf("type/unread-bool", boolT), unreadOf("type/unread-text", stringT),
	}
	unreadText := ref("type/unread-text")
	kinds := []struct {
		name                   string
		value, text            *ir.Value
		element, unread, other ir.TypeRef
	}{
		{"a number", number("8"), text("8"), intT, ref("type/unread-number"), boolT},
		{"a bool", on, text("true"), boolT, ref("type/unread-bool"), intT},
	}
	reader := ir.NewValueAdmissionReader(holding(valueDoc(), itemTypes...).Types.Lookup, nil, nil, nil)
	answer := func(item ir.TypeRef, value *ir.Value) ir.Admission {
		admission, _, judged := reader.Admits(item, nil, *value, 64)
		require.True(t, judged, "%s judged within 64 judgments", item.Target)
		return admission
	}
	for _, kind := range kinds {
		for _, item := range []struct {
			ref         ir.TypeRef
			value, text ir.Admission
		}{
			{kind.element, ir.AdmitsYes, ir.AdmitsNo}, {kind.unread, ir.AdmitsUnknown, ir.AdmitsNo},
			{stringT, ir.AdmitsNo, ir.AdmitsYes}, {unreadText, ir.AdmitsNo, ir.AdmitsUnknown}, {kind.other, ir.AdmitsNo, ir.AdmitsNo},
			{bytesT, ir.AdmitsUnknown, ir.AdmitsUnknown},
		} {
			require.Equal(t, [2]ir.Admission{item.value, item.text}, [2]ir.Admission{answer(item.ref, kind.value), answer(item.ref, kind.text)},
				"%s and its text at %s, the answers its outcomes name", kind.name, item.ref.Target)
		}
	}
	// Every pair but one form refused and the other unrefused by bytes alone: a
	// list of bytes refuses neither form.
	var pairs []struct{ value, text oneItemOutcome }
	for value := range oneItemOutcomes {
		for text := range oneItemOutcomes {
			if min(value, text) == refusedByTheType && max(value, text) == unrefusedByBytesAlone {
				continue
			}
			pairs = append(pairs, struct{ value, text oneItemOutcome }{value, text})
		}
	}
	slots := map[string]func(id ir.TypeID, item, other ir.TypeRef) ir.TypeDef{
		"a list's element": func(id ir.TypeID, item, _ ir.TypeRef) ir.TypeDef {
			return &ir.List{ID: id, ElementType: item, Provenance: provAt(string(id))}
		},
		"a tuple's prefix": func(id ir.TypeID, item, _ ir.TypeRef) ir.TypeDef {
			return &ir.Tuple{ID: id, ElementTypes: []ir.TypeRef{item}, Provenance: provAt(string(id))}
		},
		"a tuple's rest": func(id ir.TypeID, item, _ ir.TypeRef) ir.TypeDef {
			return &ir.Tuple{ID: id, Rest: &item, Provenance: provAt(string(id))}
		},
		"a tuple's prefix beside a rest": func(id ir.TypeID, item, other ir.TypeRef) ir.TypeDef {
			return &ir.Tuple{ID: id, ElementTypes: []ir.TypeRef{item}, Rest: &other, Provenance: provAt(string(id))}
		},
	}
	// The rows each way of being ambiguous decides, a count at the position or
	// an exclusive union, where a named list holds a form: an axis value no
	// such row reaches would claim what no row shows.
	countAtPosition, exclusiveUnion := "a count at the position", "an exclusive union"
	decided := map[string]int{}
	for _, kind := range kinds {
		for _, pair := range pairs {
			for _, ambiguous := range []bool{false, true} {
				for slotName, slotted := range slots {
					for _, aliased := range []bool{false, true} {
						for _, placement := range []string{"at the position", "as a union's first variants", "as a union's later variants"} {
							// The items of the lists placed: one per form a named list
							// admits or cannot judge, its double where an exclusive union
							// is ambiguous, and bytes. At the position a count, not a
							// double, makes the type ambiguous.
							atPosition := placement == "at the position"
							var items []ir.TypeRef
							if pair.value == admittedByANamedList {
								items = append(items, kind.element)
							}
							if pair.value == unknownAtANamedList {
								items = append(items, kind.unread)
							}
							if pair.text == admittedByANamedList {
								items = append(items, stringT)
							}
							if pair.text == unknownAtANamedList {
								items = append(items, unreadText)
							}
							if ambiguous && !atPosition {
								items = append(items, items...)
							}
							if pair.value == unrefusedByBytesAlone || pair.text == unrefusedByBytesAlone {
								items = append(items, bytesT)
							}
							if (ambiguous && len(items) == 0) || (atPosition && len(items) > 1) {
								continue // no list to be ambiguous over, or more than one position
							}
							admitted := pair.value == admittedByANamedList || pair.text == admittedByANamedList
							unknown := pair.value == unknownAtANamedList || pair.text == unknownAtANamedList
							if ambiguous && (admitted || unknown) {
								way := exclusiveUnion
								if atPosition {
									way = countAtPosition
								}
								decided[way]++
							}
							if len(items) == 0 {
								items = []ir.TypeRef{kind.other}
							}
							name := fmt.Sprintf("%s, as itself %s, as its text %s, ambiguous %t, %s, aliased %t, %s",
								kind.name, pair.value, pair.text, ambiguous, slotName, aliased, placement)
							t.Run(name, func(t *testing.T) {
								t.Parallel()
								types := slices.Clone(itemTypes)
								var lists []ir.TypeRef
								for i, item := range items {
									listID, placedID := ir.TypeID(fmt.Sprintf("type/l%d", i)), ir.TypeID(fmt.Sprintf("type/l%d", i))
									if atPosition {
										listID, placedID = "type/p", "type/p"
									}
									if aliased {
										listID = ir.TypeID(fmt.Sprintf("type/s%d", i))
										types = append(types, &ir.Scalar{ID: placedID, Base: &ir.TypeRef{Target: listID}, Provenance: provAt(string(placedID))})
									}
									types = append(types, slotted(listID, item, kind.other))
									lists = append(lists, ir.TypeRef{Target: placedID})
								}
								var own *ir.Constraints
								if atPosition && ambiguous {
									own = &ir.Constraints{MinItems: new(int64(2))}
								}
								if !atPosition {
									lists = append(lists, ref("type/r"))
									if placement == "as a union's later variants" {
										slices.Reverse(lists)
									}
									variantsUnion := unionOf("type/p", lists...)
									variantsUnion.Closed, variantsUnion.Exclusive = true, ambiguous
									types = append(types, variantsUnion, &ir.List{ID: "type/r", ElementType: kind.other, Provenance: provAt("type/r")})
								}
								doc := holding(parameterOperation(func(parameter *ir.Parameter) {
									parameter.Type, parameter.Examples, parameter.Constraints = ref("type/p"), []ir.Example{{Value: kind.value}}, own
								}, bindsQ(styled("form", new(false)))), types...)
								// A count at the position refuses one item whatever its lists
								// answer. An exclusive union refuses a form two of its lists
								// admit, but cannot tell how many hold one they cannot judge.
								countRefuses := ambiguous && atPosition
								accepted := !countRefuses && ((admitted && !ambiguous) || unknown)
								assert.Equal(t, !accepted, len(found(t, doc, exampleCode)) != 0, "reported")
							})
						}
					}
				}
			}
		}
	}
	for _, way := range []string{countAtPosition, exclusiveUnion} {
		require.Positive(t, decided[way], "rows %s decides", way)
	}
}

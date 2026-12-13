// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// nullDoc returns doc, one structuredDoc built, holding also the enum type/e
// of "open" and "closed" and the literal type/four, the types a null example
// is judged against by membership rather than by kind.
func nullDoc(doc *ir.Document) *ir.Document {
	doc.Types["type/e"] = &ir.Enum{ID: "type/e", ValueType: ir.PrimitiveString, Provenance: provAt("type/e"), Members: []ir.EnumMember{
		{ID: "enum-member/open", Value: *text("open")}, {ID: "enum-member/closed", Value: *text("closed")},
	}}
	doc.Types["type/four"] = &ir.Literal{ID: "type/four", Value: *number("4"), Provenance: provAt("type/four")}
	return doc
}

// inForm is an HTTP binding writing parameter/x/q whole in the query, under
// form.
var inForm = bindsQ(styled("form", nil))

// nullParameter is nullDoc holding one operation whose parameter parameter/x/q
// is of type typ, required as required says, with a null example named
// "Optional" and the example set, a value of typ, named "Set", bound inForm.
func nullParameter(typ ir.TypeRef, required bool, set *ir.Value) *ir.Document {
	return nullDoc(parameterOperation(func(parameter *ir.Parameter) {
		parameter.Type, parameter.Required = typ, required
		parameter.Examples = []ir.Example{{Name: "Optional", Value: null()}, {Name: "Set", Value: set}}
	}, inForm))
}

// nullHeader is headerOperation's document with its header of type stringT,
// required as required says, written in encoding, and with a null example.
func nullHeader(required bool, encoding *ir.Encoding) *ir.Document {
	return headerOperation(func(header *ir.Header) {
		header.Type, header.Required, header.Encoding, header.Examples = stringT, required, encoding, []ir.Example{{Value: null()}}
	})
}

// headerBoundBy is nullHeader's document of a header that is not required,
// whose operation bind also binds.
func headerBoundBy(bind func(*ir.OperationBindings)) *ir.Document {
	doc := nullHeader(false, nil)
	bind(&doc.Services[0].Groups[0].Operations[0].Bindings)
	return doc
}

// nullableHeader is nullHeader's document with its header's type nullable.
func nullableHeader(required bool) *ir.Document {
	doc := nullHeader(required, nil)
	doc.Services[0].Groups[0].Operations[0].Responses[0].Headers[0].Type.Nullable = true
	return doc
}

// movedHeader is nullHeader's document with its header moved off the response
// by place, which gives the operation the headers somewhere else to be read.
func movedHeader(required bool, place func(*ir.Operation, []ir.Header)) *ir.Document {
	doc := nullHeader(required, nil)
	operation := &doc.Services[0].Groups[0].Operations[0]
	headers := operation.Responses[0].Headers
	operation.Responses = nil
	place(operation, headers)
	return doc
}

// nullExample gives a parameter of listT a null example, the requirement
// required and the encoding encoding.
func nullExample(required bool, encoding *ir.Encoding) func(*ir.Parameter) {
	return func(parameter *ir.Parameter) {
		parameter.Required, parameter.Encoding, parameter.Examples = required, encoding, []ir.Example{{Value: null()}}
	}
}

// boundBy is parameterOperation's document of a parameter with a null example,
// required as required says and bound inForm, whose operation bind also binds.
func boundBy(required bool, bind func(*ir.OperationBindings)) *ir.Document {
	doc := parameterOperation(nullExample(required, nil), inForm)
	bind(&doc.Services[0].Groups[0].Operations[0].Bindings)
	return doc
}

// TestValidate_ANullExampleOfAParameterLeftOutIsNotReported holds a null
// example of a header under any protocol, or of a parameter HTTP alone writes
// whole, not required and written in a style, its own encoding included, to be
// the value left out, unjudged in any wording (of a kind, an enum or a
// literal). Where a media type, the body or another protocol writes it, or no
// binding writes a parameter whole, it is judged, as are a required one's, a
// property's and a scenario's null input, which leaves a parameter out
// unnamed. A nullable type admits it everywhere.
// TestValidate_ANullDefaultOfAParameterLeftOutIsReported holds a null default.
func TestValidate_ANullExampleOfAParameterLeftOutIsNotReported(t *testing.T) {
	t.Parallel()
	enumT, literalT := ir.TypeRef{Target: "type/e"}, ir.TypeRef{Target: "type/four"}
	commonError := func(required bool) *ir.Document {
		doc := nullHeader(required, nil)
		doc.Services[0].CommonErrors = []ir.ErrorCase{{Headers: doc.Services[0].Groups[0].Operations[0].Responses[0].Headers}}
		doc.Services[0].Groups[0].Operations[0].Responses = nil
		return doc
	}
	scenario := nullDoc(parameterOperation(func(parameter *ir.Parameter) { parameter.Type = stringT }))
	scenario.Services[0].Groups[0].Operations[0].Examples = []ir.Example{{
		Name: "s", Input: &ir.ScenarioInput{Params: map[ir.ParameterID]ir.Value{"parameter/x/q": *null()}},
	}}
	content := bindsQ(func(pb *ir.HTTPParamBinding) { pb.Style, pb.ContentType = "", "application/json" })
	formContent := bindsQ(func(pb *ir.HTTPParamBinding) { pb.Style, pb.ContentType = "", "application/x-www-form-urlencoded" })
	encoding, mediaType := &ir.Encoding{Name: "string"}, &ir.Encoding{MediaType: "application/json"}
	member := bindsQ(func(pb *ir.HTTPParamBinding) { pb.ParamPath = []ir.PropertyID{"property/m"} })
	intoBody := func(location ir.HTTPLocation) ir.HTTPBinding {
		return bindsQ(func(pb *ir.HTTPParamBinding) { pb.Location, pb.Style = location, "" })
	}
	rpc := func(bindings *ir.OperationBindings) {
		bindings.RPC = &ir.RPCBinding{System: "jsonrpc", FullMethod: "x"}
	}
	message := func(bindings *ir.OperationBindings) {
		bindings.Message = &ir.MessageBinding{Channel: "channel/x", Direction: ir.MessageDirectionSend}
	}
	graphQL := func(bindings *ir.OperationBindings) {
		bindings.GraphQL = &ir.GraphQLBinding{Kind: "query", FieldPath: []string{"x"}}
	}
	otp := func(bindings *ir.OperationBindings) {
		bindings.OTP = &ir.OTPBinding{Behaviour: "gen_server", Kind: "call", Process: "channel/x"}
	}
	nullable := func(required bool) func(*ir.Parameter) {
		return func(parameter *ir.Parameter) {
			parameter.Type.Nullable, parameter.Required, parameter.Examples = true, required, []ir.Example{{Value: null()}}
		}
	}
	onDefault := func(operation *ir.Operation, headers []ir.Header) {
		operation.Default = &ir.Response{Headers: headers}
	}
	onError := func(operation *ir.Operation, headers []ir.Header) {
		operation.Errors = []ir.ErrorCase{{Headers: headers}}
	}
	onPart := func(operation *ir.Operation, headers []ir.Header) {
		operation.Request = &ir.Payload{Contents: []ir.Content{{Encoding: map[ir.PropertyID]ir.PartEncoding{"property/p": {Headers: headers}}}}}
	}
	onItem := func(operation *ir.Operation, headers []ir.Header) {
		operation.Request = &ir.Payload{Contents: []ir.Content{{ItemEncoding: &ir.PartEncoding{Headers: headers}}}}
	}
	nullOfList := []finding{{"parameter/x/q", "example 0 is null, and type/l is not nullable here"}}
	nullOfHeader := []finding{{"property/x/h", "example 0 is null, and type/primitive/string is not nullable here"}}
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		want []finding
	}{
		{"a parameter not required, of a string", nullParameter(stringT, false, text("abc")), nil},
		{"a parameter not required, of an enum", nullParameter(enumT, false, text("open")), nil},
		{"a parameter not required, of a literal", nullParameter(literalT, false, number("4")), nil},
		{"a parameter not required, of a list under form", nullDoc(parameterOperation(withExample(null()), bindsQ(styled("form", nil)))), nil},
		{"a parameter not required, in an encoding of its own", parameterOperation(nullExample(false, encoding), inForm), nil},
		{"a parameter not required, bound by nothing", parameterOperation(nullExample(false, nil)), nullOfList},
		{"a parameter not required, bound by a member alone", parameterOperation(nullExample(false, nil), member), nullOfList},
		{"a parameter not required, under a content type", parameterOperation(nullExample(false, nil), content), nullOfList},
		{"a parameter not required, under a content type with no null", parameterOperation(nullExample(false, nil), formContent), nullOfList},
		{"a parameter not required, in a media type of its own", parameterOperation(nullExample(false, mediaType), inForm), nullOfList},
		{"a parameter not required, into the body", parameterOperation(nullExample(false, nil), intoBody(ir.HTTPLocationBody)), nullOfList},
		{"a parameter not required, into a body property", parameterOperation(nullExample(false, nil), intoBody(ir.HTTPLocationBodyProperty)), nullOfList},
		{"a parameter not required, into the body and under form", parameterOperation(nullExample(false, nil), intoBody(ir.HTTPLocationBody), inForm), nullOfList},
		{"a parameter not required, under an RPC binding", boundBy(false, rpc), nullOfList},
		{"a parameter not required, under a message binding", boundBy(false, message), nullOfList},
		{"a parameter not required, under a GraphQL binding", boundBy(false, graphQL), nullOfList},
		{"a parameter not required, under an OTP binding", boundBy(false, otp), nullOfList},
		{"a parameter not required, of a nullable type", parameterOperation(nullable(false)), nil},
		{"a required parameter, of a nullable type", parameterOperation(nullable(true)), nil},
		{"a required parameter, under form", parameterOperation(nullExample(true, nil), inForm), nullOfList},
		{"a required parameter, under an RPC binding", boundBy(true, rpc), nullOfList},
		{"a required parameter, under a content type", parameterOperation(nullExample(true, nil), content), nullOfList},
		{"a required parameter, in an encoding of its own", parameterOperation(nullExample(true, encoding), inForm), nullOfList},
		{"a required parameter, in a media type of its own", parameterOperation(nullExample(true, mediaType), inForm), nullOfList},
		{"a required parameter, of a string", nullParameter(stringT, true, text("abc")),
			[]finding{{"parameter/x/q", `example "Optional" is null, and type/primitive/string is not nullable here`}}},
		{"a required parameter, of an enum", nullParameter(enumT, true, text("open")),
			[]finding{{"parameter/x/q", `example "Optional" is not a member of enum type/e`}}},
		{"a required parameter, of a literal", nullParameter(literalT, true, number("4")),
			[]finding{{"parameter/x/q", `example "Optional" is not the value of literal type/four`}}},
		{"a response's header not required", nullHeader(false, nil), nil},
		{"a response's header not required, declared by content", nullHeader(false, mediaType), nullOfHeader},
		{"a response's header not required, in an encoding of its own", nullHeader(false, encoding), nil},
		{"a response's header not required, under an RPC binding", headerBoundBy(rpc), nil},
		{"a response's header not required, under a message binding", headerBoundBy(message), nil},
		{"a response's header not required, under a GraphQL binding", headerBoundBy(graphQL), nil},
		{"a response's header not required, under an OTP binding", headerBoundBy(otp), nil},
		{"a response's header not required, of a nullable type", nullableHeader(false), nil},
		{"a required response's header, of a nullable type", nullableHeader(true), nil},
		{"a common error's header not required", commonError(false), nil},
		{"a default response's header not required", movedHeader(false, onDefault), nil},
		{"an error's header not required", movedHeader(false, onError), nil},
		{"a part's header not required", movedHeader(false, onPart), nil},
		{"an item encoding's header not required", movedHeader(false, onItem), nil},
		{"a required response's header", nullHeader(true, nil), nullOfHeader},
		{"a required response's header, declared by content", nullHeader(true, mediaType), nullOfHeader},
		{"a required response's header, in an encoding of its own", nullHeader(true, encoding), nullOfHeader},
		{"a required common error's header", commonError(true), nullOfHeader},
		{"a required default response's header", movedHeader(true, onDefault), nullOfHeader},
		{"a required error's header", movedHeader(true, onError), nullOfHeader},
		{"a required part's header", movedHeader(true, onPart), nullOfHeader},
		{"a required item encoding's header", movedHeader(true, onItem), nullOfHeader},
		{"a model's property not required", modelOf(property("property/a/e", stringT, exampled(null()))),
			[]finding{{"property/a/e", "example 0 is null, and type/primitive/string is not nullable here"}}},
		{"a scenario's input of a parameter not required", scenario,
			[]finding{{"operation/x", `scenario "s" parameter "parameter/x/q" is null, and type/primitive/string is not nullable here`}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, found(t, tc.doc, exampleCode))
		})
	}
}

// TestValidate_ANullDefaultOfAParameterLeftOutIsReported holds a null default
// of a parameter or a header that is not required to its type: a default is a
// value an emitter writes into code, so null is no reading of it as left out.
func TestValidate_ANullDefaultOfAParameterLeftOutIsReported(t *testing.T) {
	t.Parallel()
	parameter := parameterOperation(func(parameter *ir.Parameter) { parameter.Type, parameter.Default = stringT, null() })
	header := headerOperation(func(header *ir.Header) { header.Type, header.Default = stringT, null() })

	assert.Equal(t, []finding{{"parameter/x/q", "default is null, and type/primitive/string is not nullable here"}}, found(t, parameter, defaultCode))
	assert.Equal(t, []finding{{"property/x/h", "default is null, and type/primitive/string is not nullable here"}}, found(t, header, defaultCode))
	assert.Empty(t, found(t, parameter, exampleCode), "a default is no example")
}

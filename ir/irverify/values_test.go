// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

// valueDoc embeds value as the one property default of an otherwise sound
// document — a model referencing itself as its one property's type, the way
// decimalLiteralCarriers does, so nothing but value is open to question.
func valueDoc(value ir.Value) *ir.Document {
	model := &ir.Model{
		ID:   "type/x/M",
		Name: named("m"),
		Properties: []ir.Property{{
			ID:      "property/x/M/f",
			Name:    named("f"),
			Type:    ir.TypeRef{Target: "type/x/M"},
			Default: &value,
		}},
	}
	return &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{model.ID: model}}
}

// valueDocPath is the path valueDoc's Default value sits at, before any of the
// Value's own field segments.
const valueDocPath = "document.Types[type/x/M].Properties[0].Default"

// exampleDoc embeds ex as the one documentation example of an otherwise sound
// model — the Examples carrier docs/ir/values.md names beside Default. Each of
// an example's value fields is a carrier of its own, so the caller says which
// one holds the value.
func exampleDoc(ex ir.Example) *ir.Document {
	model := &ir.Model{
		ID:       "type/x/M",
		Name:     named("m"),
		Examples: []ir.Example{ex},
	}
	return &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{model.ID: model}}
}

// literalCarrierDoc embeds value as the constant value of an otherwise sound
// Literal type — the const/literal-value carrier.
func literalCarrierDoc(value ir.Value) *ir.Document {
	literal := &ir.Literal{ID: "type/x/L", Name: named("l"), Value: value}
	return &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{literal.ID: literal}}
}

// enumMemberCarrierDoc embeds value as the one member value of an otherwise
// sound Enum type.
func enumMemberCarrierDoc(value ir.Value) *ir.Document {
	enum := &ir.Enum{
		ID:        "type/x/E",
		Name:      named("e"),
		ValueType: ir.PrimitiveString,
		Members:   []ir.EnumMember{{Name: named("m"), Value: value}},
	}
	return &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{enum.ID: enum}}
}

// streamConditionCarrierDoc carries value as the value a request body member
// holds to ask for an operation's stream.
func streamConditionCarrierDoc(value ir.Value) *ir.Document {
	doc := otpCarrierDoc(ir.Value{Kind: ir.ValueNull})
	operation := &doc.Services[0].Groups[0].Operations[0]
	operation.Bindings = ir.OperationBindings{}
	operation.Request = &ir.Payload{}
	operation.ResponseStream = &ir.StreamDetail{Condition: &ir.StreamCondition{
		Input: ir.InputPath{Segments: []ir.PropertyID{"property/x/Body/stream"}}, Value: value,
	}}
	return doc
}

// linkConstantCarrierDoc gives the operation a response whose link passes value
// to the operation's own parameter.
func linkConstantCarrierDoc(value ir.Value) *ir.Document {
	doc := parameterCarrierDoc(ir.Value{Kind: ir.ValueNull})
	operation := &doc.Services[0].Groups[0].Operations[0]
	operation.Params[0].ID, operation.Params[0].Default = "parameter/x/Get/q", nil
	operation.Responses = []ir.Response{{Links: []ir.OperationLink{{
		Name: named("again"), Operation: operation.ID,
		Params: []ir.LinkParam{{Param: operation.Params[0].ID, Value: ir.LinkValue{Kind: ir.LinkConstant, Constant: &value}}},
	}}}}
	return doc
}

// otpCarrierDoc embeds value as the request tag of one OTP-bound operation,
// nested under one service and one group and reached through Document.Services
// rather than Document.Types, where a walk scoped to Types would never reach
// it.
func otpCarrierDoc(value ir.Value) *ir.Document {
	const ch ir.ChannelID = "c/x/Proc"
	operation := ir.Operation{
		ID:   "operation/x/Call",
		Name: named("call"),
		Bindings: ir.OperationBindings{OTP: &ir.OTPBinding{
			Behaviour:  "gen_server",
			Kind:       "call",
			Process:    ch,
			RequestTag: &value,
		}},
	}
	return &ir.Document{
		IRVersion: ir.IRVersion,
		Channels:  map[ir.ChannelID]ir.Channel{ch: {ID: ch, Name: named("proc")}},
		Services: []ir.Service{{
			ID:   "service/x/S",
			Name: named("s"),
			Groups: []ir.OperationGroup{{
				ID:         "operation-group/x/S/g",
				Name:       named("g"),
				Operations: []ir.Operation{operation},
			}},
		}},
	}
}

// parameterCarrierDoc embeds value as the default of one operation's one
// parameter, which like the OTP request tag is reached only through
// Document.Services.
func parameterCarrierDoc(value ir.Value) *ir.Document {
	operation := ir.Operation{
		ID:     "operation/x/Get",
		Name:   named("get"),
		Params: []ir.Parameter{{Name: named("q"), Default: &value}},
	}
	return &ir.Document{
		IRVersion: ir.IRVersion,
		Services: []ir.Service{{
			ID:   "service/x/S",
			Name: named("s"),
			Groups: []ir.OperationGroup{{
				ID:         "operation-group/x/S/g",
				Name:       named("g"),
				Operations: []ir.Operation{operation},
			}},
		}},
	}
}

// templateArgCarrierDoc embeds value as the one value argument of a model's
// template instantiation, a TypeSpec valueof parameter.
func templateArgCarrierDoc(value ir.Value) *ir.Document {
	model := &ir.Model{
		ID:            "type/x/M",
		Name:          named("m"),
		Instantiation: &ir.TemplateInstantiation{Template: "T", Args: []ir.TemplateArg{{Value: &value}}},
	}
	return &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{model.ID: model}}
}

// valueCarrierCase is one field the IR carries a Value in: a document that
// plants v there, and the path the walk reaches v at.
type valueCarrierCase struct {
	carrier string // "Type.Field", as irverify.ValueCarriers names it
	doc     func(value ir.Value) *ir.Document
	path    string
}

// valueCarrierCases lists every field the IR carries a Value in, which
// TestVerify_ValueCarrierCasesCoverEveryCarrier holds to the ir sources.
func valueCarrierCases() []valueCarrierCase {
	const example = "document.Types[type/x/M].Examples[0]"
	return []valueCarrierCase{
		{carrier: "Property.Default", doc: valueDoc, path: valueDocPath},
		{
			carrier: "Parameter.Default", doc: parameterCarrierDoc,
			path: "document.Services[0].Groups[0].Operations[0].Params[0].Default",
		},
		{carrier: "Example.Value", path: example + ".Value", doc: func(value ir.Value) *ir.Document {
			return exampleDoc(ir.Example{Name: "ex", Value: &value})
		}},
		{carrier: "Example.Headers", path: example + ".Headers", doc: func(value ir.Value) *ir.Document {
			return exampleDoc(ir.Example{Name: "ex", Headers: &value})
		}},
		{carrier: "ScenarioInput.Params", path: example + ".Input.Params[parameter/x/q]", doc: func(value ir.Value) *ir.Document {
			return exampleDoc(ir.Example{Name: "ex", Input: &ir.ScenarioInput{
				Params: map[ir.ParameterID]ir.Value{"parameter/x/q": value},
			}})
		}},
		{carrier: "ScenarioInput.Body", path: example + ".Input.Body", doc: func(value ir.Value) *ir.Document {
			return exampleDoc(ir.Example{Name: "ex", Input: &ir.ScenarioInput{Body: &value}})
		}},
		{carrier: "Example.Output", path: example + ".Output", doc: func(value ir.Value) *ir.Document {
			return exampleDoc(ir.Example{Name: "ex", Output: &value})
		}},
		{carrier: "ErrorExample.Content", path: example + ".Error.Content", doc: func(value ir.Value) *ir.Document {
			return exampleDoc(ir.Example{Name: "ex", Error: &ir.ErrorExample{Content: value}})
		}},
		{carrier: "Literal.Value", doc: literalCarrierDoc, path: "document.Types[type/x/L].Value"},
		{carrier: "EnumMember.Value", doc: enumMemberCarrierDoc, path: "document.Types[type/x/E].Members[0].Value"},
		{
			carrier: "OTPBinding.RequestTag", doc: otpCarrierDoc,
			path: "document.Services[0].Groups[0].Operations[0].Bindings.OTP.RequestTag",
		},
		{carrier: "TemplateArg.Value", doc: templateArgCarrierDoc, path: "document.Types[type/x/M].Instantiation.Args[0].Value"},
		{
			carrier: "StreamCondition.Value", doc: streamConditionCarrierDoc,
			path: "document.Services[0].Groups[0].Operations[0].ResponseStream.Condition.Value",
		},
		{
			carrier: "LinkValue.Constant", doc: linkConstantCarrierDoc,
			path: "document.Services[0].Groups[0].Operations[0].Responses[0].Links[0].Params[0].Value.Constant",
		},
	}
}

// valueCodes are the three codes checkValues can report (ir/irverify/values.go).
// Filtering to them is what lets a fixture in this file skip re-proving it
// satisfies every other structural rule Verify runs: its answer about naming,
// references or decimal literals is not this file's business.
var valueCodes = map[string]bool{
	"ir/unknown-value-kind":    true,
	"ir/value-missing-payload": true,
	"ir/value-stray-payload":   true,
}

// valueLoc is a Violation reduced to where it points, for cmp.Diff against a
// table's literal want. Message is free text, asserted separately with
// Contains only in the cases whose whole point is what it says.
type valueLoc struct {
	Code string
	Path string
}

// valueViolations runs Verify and keeps only the violations checkValues can
// produce, as both a cmp.Diff-able projection (locs) and the full Violations a
// case can still inspect for message content (full).
func valueViolations(doc *ir.Document) (locs []valueLoc, full []irverify.Violation) {
	for _, violation := range verifyDeclared(doc) {
		if !valueCodes[violation.Code] {
			continue
		}
		locs = append(locs, valueLoc{Code: violation.Code, Path: violation.Path})
		full = append(full, violation)
	}
	return locs, full
}

// TestVerify_StrayValuePayloadIsAViolation drives ir/value-stray-payload at
// every payload field ir.Value declares, including the issue's own reproducer:
// a string value carrying a list (GitHub #506). Each case sets exactly one
// field its kind does not select, so exactly one violation is expected.
func TestVerify_StrayValuePayloadIsAViolation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		value ir.Value
		field string // the payload field the kind does not select
	}{
		{
			name:  "string carrying a list (GitHub #506)",
			value: ir.Value{Kind: ir.ValueString, String: "hello", List: []ir.Value{{Kind: ir.ValueNull}}},
			field: "List",
		},
		{
			name:  "bool carrying a number",
			value: ir.Value{Kind: ir.ValueBool, Bool: true, Number: ir.DecimalLiteral("1")},
			field: "Number",
		},
		{
			name: "list carrying an object",
			value: ir.Value{
				Kind:   ir.ValueList,
				List:   []ir.Value{{Kind: ir.ValueNull}},
				Object: []ir.ObjectField{{Name: "a", Value: ir.Value{Kind: ir.ValueNull}}},
			},
			field: "Object",
		},
		{
			name:  "ref carrying a constructor call",
			value: ir.Value{Kind: ir.ValueReference, Ref: &ir.ValueRef{}, Constructor: &ir.ConstructorValue{}},
			field: "Constructor",
		},
		{
			name:  "number carrying a bool",
			value: ir.Value{Kind: ir.ValueNumber, Number: ir.DecimalLiteral("1"), Bool: true},
			field: "Bool",
		},
		{
			name:  "bytes carrying a string",
			value: ir.Value{Kind: ir.ValueBytes, Bytes: []byte{0x01}, String: "x"},
			field: "String",
		},
		{
			name: "object carrying bytes",
			value: ir.Value{
				Kind:   ir.ValueObject,
				Object: []ir.ObjectField{{Name: "a", Value: ir.Value{Kind: ir.ValueNull}}},
				Bytes:  []byte{0x01},
			},
			field: "Bytes",
		},
		{
			name:  "ctor carrying a ref",
			value: ir.Value{Kind: ir.ValueConstructor, Constructor: &ir.ConstructorValue{}, Ref: &ir.ValueRef{}},
			field: "Ref",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			locs, full := valueViolations(valueDoc(tc.value))
			want := []valueLoc{{Code: "ir/value-stray-payload", Path: valueDocPath + "." + tc.field}}
			assert.Empty(t, cmp.Diff(want, locs))
			require.Len(t, full, 1)
			assert.Contains(t, full[0].Message, string(tc.value.Kind))
			assert.Contains(t, full[0].Message, tc.field)
		})
	}
}

// TestVerify_NullValueWithPayloadIsAViolation holds ir.ValueNull to the same
// contract as every other kind even though it selects no field at all: with
// nothing selected, every payload that is set is stray, not just one of them.
func TestVerify_NullValueWithPayloadIsAViolation(t *testing.T) {
	t.Parallel()
	value := ir.Value{Kind: ir.ValueNull, Bool: true, String: "x"}
	locs, full := valueViolations(valueDoc(value))
	want := []valueLoc{
		{Code: "ir/value-stray-payload", Path: valueDocPath + ".Bool"},
		{Code: "ir/value-stray-payload", Path: valueDocPath + ".String"},
	}
	assert.Empty(t, cmp.Diff(want, locs))
	for _, viol := range full {
		assert.Contains(t, viol.Message, "null")
	}
}

// TestVerify_NullValueWithNoPayloadIsClean is the report-nothing half: null is
// a value in its own right, so an empty payload beside it raises no question at
// all, stray or missing.
func TestVerify_NullValueWithNoPayloadIsClean(t *testing.T) {
	t.Parallel()
	locs, _ := valueViolations(valueDoc(ir.Value{Kind: ir.ValueNull}))
	assert.Empty(t, locs)
}

// TestVerify_NonFiniteValuesCarryNoPayload holds inf, neginf and nan to the
// contract null keeps: each is a value of its own with no payload, so a bare one
// is clean and anything set beside it is stray.
func TestVerify_NonFiniteValuesCarryNoPayload(t *testing.T) {
	t.Parallel()
	for _, kind := range []ir.ValueKind{ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			bare, _ := valueViolations(valueDoc(ir.Value{Kind: kind}))
			stray, _ := valueViolations(valueDoc(ir.Value{Kind: kind, Number: "1"}))

			assert.Empty(t, bare, "a bare %s is a value of its own", kind)
			want := []valueLoc{{Code: "ir/value-stray-payload", Path: valueDocPath + ".Number"}}
			assert.Empty(t, cmp.Diff(want, stray), "a %s's digits are no part of it", kind)
		})
	}
}

// TestVerify_MissingValuePayloadIsAViolation drives ir/value-missing-payload at
// the three kinds whose zero payload is no value of that kind: a number with no
// digits, and a ref or ctor value with no reference or call at all.
func TestVerify_MissingValuePayloadIsAViolation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		value ir.Value
		field string
	}{
		{name: "number with no digits", value: ir.Value{Kind: ir.ValueNumber}, field: "Number"},
		{name: "ref with no reference", value: ir.Value{Kind: ir.ValueReference}, field: "Ref"},
		{name: "ctor with no call", value: ir.Value{Kind: ir.ValueConstructor}, field: "Constructor"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			locs, full := valueViolations(valueDoc(tc.value))
			want := []valueLoc{{Code: "ir/value-missing-payload", Path: valueDocPath + "." + tc.field}}
			assert.Empty(t, cmp.Diff(want, locs))
			require.Len(t, full, 1)
			assert.Contains(t, full[0].Message, string(tc.value.Kind))
			assert.Contains(t, full[0].Message, tc.field)
		})
	}
}

// TestVerify_ZeroIsValueKindsAreClean is the other half of the missing-payload
// rule: a bool, string, bytes, symbol, list or object value carries a real
// value at its zero payload (false, "", no bytes, the empty atom, [] and {}),
// so an empty one is not the defect the three kinds above report.
func TestVerify_ZeroIsValueKindsAreClean(t *testing.T) {
	t.Parallel()
	for _, kind := range []ir.ValueKind{
		ir.ValueBool, ir.ValueString, ir.ValueBytes,
		ir.ValueSymbol, ir.ValueList, ir.ValueObject,
	} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			locs, _ := valueViolations(valueDoc(ir.Value{Kind: kind}))
			assert.Empty(t, locs)
		})
	}
}

// TestVerify_UnknownValueKindIsAViolation drives ir/unknown-value-kind: a kind
// outside ValueKind's declared set selects nothing, so its payloads are not
// judged at all — one violation names the kind, regardless of how many
// payloads happen to be set beside it.
func TestVerify_UnknownValueKindIsAViolation(t *testing.T) {
	t.Parallel()

	t.Run("empty kind despite payloads set", func(t *testing.T) {
		t.Parallel()
		value := ir.Value{Kind: ir.ValueKind(""), Bool: true, String: "y", List: []ir.Value{{Kind: ir.ValueNull}}}
		locs, full := valueViolations(valueDoc(value))
		want := []valueLoc{{Code: "ir/unknown-value-kind", Path: valueDocPath + ".Kind"}}
		assert.Empty(t, cmp.Diff(want, locs))
		require.Len(t, full, 1)
		assert.Contains(t, full[0].Message, `""`)
	})

	t.Run("undeclared kind despite a payload set", func(t *testing.T) {
		t.Parallel()
		value := ir.Value{Kind: ir.ValueKind("weird"), List: []ir.Value{{Kind: ir.ValueNull}}}
		locs, full := valueViolations(valueDoc(value))
		want := []valueLoc{{Code: "ir/unknown-value-kind", Path: valueDocPath + ".Kind"}}
		assert.Empty(t, cmp.Diff(want, locs))
		require.Len(t, full, 1)
		assert.Contains(t, full[0].Message, `"weird"`)
	})

	// GitHub #400: a report must never repeat raw ill-formed bytes, so the
	// message has to stay valid UTF-8 even when the kind it quotes is not.
	t.Run("ill-formed kind keeps the message valid UTF-8 (GitHub #400)", func(t *testing.T) {
		t.Parallel()
		value := ir.Value{Kind: ir.ValueKind("\xff")}
		locs, full := valueViolations(valueDoc(value))
		want := []valueLoc{{Code: "ir/unknown-value-kind", Path: valueDocPath + ".Kind"}}
		assert.Empty(t, cmp.Diff(want, locs))
		require.Len(t, full, 1)
		assert.True(t, utf8.ValidString(full[0].Message), "message must not repeat the raw ill-formed bytes")
	})
}

// TestVerify_EmptyNonNilUnselectedSliceIsClean pins payloadSet's own contract:
// "set" means exactly what the encoder writes, and encoding/json/v2 omits a
// slice field whose length is zero regardless of nilness. Treating every
// non-nil slice as set would report a value the JSON form cannot distinguish
// from one that never populated the field at all.
func TestVerify_EmptyNonNilUnselectedSliceIsClean(t *testing.T) {
	t.Parallel()
	value := ir.Value{Kind: ir.ValueString, String: "x", List: []ir.Value{}}
	locs, _ := valueViolations(valueDoc(value))
	assert.Empty(t, locs)
}

// TestVerify_NestedStrayPayloadIsReportedAtItsPath proves the walk continues
// below a value rather than stopping at the first one it finds: the same stray
// payload is reported at its own nested path whether it sits inside a list
// element, an object member, or a constructor argument.
func TestVerify_NestedStrayPayloadIsReportedAtItsPath(t *testing.T) {
	t.Parallel()
	stray := ir.Value{Kind: ir.ValueBool, Bool: true, String: "x"}

	tests := []struct {
		name     string
		outer    ir.Value
		wantPath string
	}{
		{
			name:     "inside a list element",
			outer:    ir.Value{Kind: ir.ValueList, List: []ir.Value{stray}},
			wantPath: valueDocPath + ".List[0].String",
		},
		{
			name:     "inside an object member",
			outer:    ir.Value{Kind: ir.ValueObject, Object: []ir.ObjectField{{Name: "m", Value: stray}}},
			wantPath: valueDocPath + ".Object[0].Value.String",
		},
		{
			name:     "inside a constructor argument",
			outer:    ir.Value{Kind: ir.ValueConstructor, Constructor: &ir.ConstructorValue{Name: "f", Args: []ir.Value{stray}}},
			wantPath: valueDocPath + ".Constructor.Args[0].String",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			locs, _ := valueViolations(valueDoc(tc.outer))
			want := []valueLoc{{Code: "ir/value-stray-payload", Path: tc.wantPath}}
			assert.Empty(t, cmp.Diff(want, locs))
		})
	}
}

// TestVerify_ChecksEveryValueCarrier plants the same stray payload at every
// field the IR carries a Value in, as valueCarrierCases lists them, proving the
// walk reaches each one. GitHub #506's own hazard was a payload nothing looked
// at, and a carrier the walk does not reach would fail exactly that way:
// silently.
func TestVerify_ChecksEveryValueCarrier(t *testing.T) {
	t.Parallel()
	stray := ir.Value{Kind: ir.ValueBool, Bool: true, String: "x"}
	for _, tc := range valueCarrierCases() {
		t.Run(tc.carrier, func(t *testing.T) {
			t.Parallel()
			locs, _ := valueViolations(tc.doc(stray))
			want := []valueLoc{{Code: "ir/value-stray-payload", Path: tc.path + ".String"}}
			assert.Empty(t, cmp.Diff(want, locs))
		})
	}
}

// TestVerify_ValueCarrierCasesCoverEveryCarrier holds valueCarrierCases to the
// ir sources: every field declared to hold a Value has a case, and no case
// names a field that is gone. A carrier with no case is one no test shows the
// walk reaching, which a hand-kept list cannot notice on its own.
func TestVerify_ValueCarrierCasesCoverEveryCarrier(t *testing.T) {
	t.Parallel()
	cases := valueCarrierCases()
	carriers := make([]string, 0, len(cases))
	for _, tc := range cases {
		carriers = append(carriers, tc.carrier)
	}
	declared := irverify.ValueCarriers(t)
	require.NotEmpty(t, declared, "the ir sources must declare Value carriers")
	assert.ElementsMatch(t, declared, carriers,
		"valueCarrierCases must plant a value in exactly the fields the ir sources declare")
}

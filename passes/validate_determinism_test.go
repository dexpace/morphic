// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
	"github.com/dexpace/morphic/passes"
)

// twoFinding is a row of twoFindings: a document drawing two findings of code
// from one family, at the nodes want lists in the order they must come out.
type twoFinding struct {
	family string
	doc    func() *ir.Document
	code   string
	want   []string
	// once, when set, says why the family can report one finding of its code a
	// document, which is then all the row holds it to.
	once string
}

// operationsOf is validDoc holding an operation of each ID, in that order,
// built by mk: the way a family that reads operations draws two findings.
func operationsOf(mk func(id ir.OperationID) ir.Operation, ids ...ir.OperationID) *ir.Document {
	operations := make([]ir.Operation, 0, len(ids))
	for _, id := range ids {
		operations = append(operations, mk(id))
	}
	return docWithOperations(operations...)
}

// typesOf is validDoc holding the type typeOf makes of each of ids.
func typesOf(typeOf func(id ir.TypeID) ir.TypeDef, ids ...ir.TypeID) *ir.Document {
	doc := validDoc()
	for _, id := range ids {
		doc.Types[id] = typeOf(id)
	}
	return doc
}

// registryRow is the row of the family registryCases names, over the types
// t/z and t/b, declared in that order: the family ranges the registry, so its
// findings come out in ID order, t/b first.
func registryRow(name string) twoFinding {
	for _, tc := range registryCases() {
		if tc.name == name {
			return twoFinding{
				family: name, code: tc.code, want: []string{tc.at("type/b"), tc.at("type/z")},
				doc: func() *ir.Document { return typesOf(tc.typeOf, "type/z", "type/b") },
			}
		}
	}
	panic("no registry case " + name)
}

// twoFindings is one row per rule family Validate runs, in the order it runs
// them. A family added without a row fails the length check below, so the new
// family is held to one order the day it exists.
var twoFindings = []twoFinding{
	{family: "checkNilTypes", code: "ir/nil-type", want: []string{"types[type/b]", "types[type/z]"},
		doc: func() *ir.Document {
			return typesOf(func(ir.TypeID) ir.TypeDef { return (*ir.Model)(nil) }, "type/z", "type/b")
		}},
	{family: "checkDanglingRefs", code: "ir/dangling-type-ref",
		want: []string{"document.Types[type/b].Properties[0].Type.Target", "document.Types[type/z].Properties[0].Type.Target"},
		doc: func() *ir.Document {
			return typesOf(func(id ir.TypeID) ir.TypeDef {
				return &ir.Model{ID: id, Properties: []ir.Property{{ID: ir.PropertyID("property/" + id), WireName: "a", Type: ir.TypeRef{Target: "type/none"}}}}
			}, "type/z", "type/b")
		}},
	{family: "checkEmptyRefs", code: "ir/empty-channel-ref",
		want: []string{scenarioOperationPath + ".Bindings.Message.Channel", "document.Services[0].Groups[0].Operations[1].Bindings.Message.Channel"},
		doc: func() *ir.Document {
			return operationsOf(func(id ir.OperationID) ir.Operation {
				operation := ir.Operation{ID: id}
				operation.Bindings.Message = &ir.MessageBinding{Direction: ir.MessageDirectionSend}
				return operation
			}, "operation/z", "operation/b")
		}},
	{family: "checkGroupWalkTruncated", code: "ir/walk-truncated", want: []string{"document"},
		once: "a stopped walk of the groups is one finding, whatever its depth past the bound",
		doc: func() *ir.Document {
			return nestGroups(ir.MaxGroupDepth+1, ir.Operation{ID: "deep"})
		}},
	{family: "checkResponseIndices", code: "ir/response-index-out-of-range",
		want: []string{"op/bindings/http/0/successStatus/1", "op/bindings/http/0/successStatus/3"},
		doc:  func() *ir.Document { return operationWithSuccessStatus(map[int]int{3: 203, 1: 201}) }},
	{family: "checkEncodingKeys", code: "ir/encoding-key-unknown-property",
		want: []string{"op/request/contents/0/encoding/property/m/b", "op/request/contents/0/encoding/property/m/z"},
		doc: func() *ir.Document {
			doc := validDoc()
			requestContent(doc).Encoding = map[ir.PropertyID]ir.PartEncoding{"property/m/z": {}, "property/m/b": {}}
			return doc
		}},
	{family: "checkCatchAllEncodingKeys", code: "ir/encoding-key-unknown-catch-all",
		want: []string{"op/request/contents/0/catchAllEncoding/type/b", "op/request/contents/0/catchAllEncoding/type/z"},
		doc: func() *ir.Document {
			doc := validDoc()
			value := &ir.PartEncoding{HasFilename: true}
			// Two declared models holding no catch-all: a key naming no type is the
			// dangling check's.
			doc.Types["type/z"], doc.Types["type/b"] = &ir.Model{ID: "type/z"}, &ir.Model{ID: "type/b"}
			requestContent(doc).CatchAllEncoding = map[ir.TypeID]ir.CatchAllParts{"type/z": {Value: value}, "type/b": {Value: value}}
			return doc
		}},
	{family: "checkPayloadRequired", code: "ir/payload-required-outside-request",
		want: []string{"operation/z/responses/0", "operation/b/responses/0"},
		doc: func() *ir.Document {
			return operationsOf(func(id ir.OperationID) ir.Operation {
				payload := multipartPayload(nil)
				payload.Required = new(false)
				return ir.Operation{ID: id, Responses: []ir.Response{{Payload: &payload}}}
			}, "operation/z", "operation/b")
		}},
	{family: "checkPropertyIDRefs", code: "ir/dangling-property-ref",
		want: []string{
			"document.Services[0].Groups[0].Operations[0].Bindings.HTTP[0].ResponseBodyPath.Segments[0]",
			"document.Services[0].Groups[0].Operations[1].Bindings.HTTP[0].ResponseBodyPath.Segments[0]",
		},
		doc: func() *ir.Document {
			return operationsOf(func(id ir.OperationID) ir.Operation {
				operation := propertyPathOperation([]ir.PropertyID{"property/m/ghost"})
				operation.ID = id
				return operation
			}, "operation/z", "operation/b")
		}},
	registryRow("checkDiscriminators"),
	registryRow("checkRepeatedVariants"),
	registryRow("checkDuplicateWireNames"),
	registryRow("checkAmbiguousAliases"),
	registryRow("checkDuplicateMemberIDs"),
	{family: "checkParams", code: "pass/param-binding-mismatch",
		want: []string{"operation/z/bindings/http/0", "operation/b/bindings/http/0"},
		doc: func() *ir.Document {
			return operationsOf(func(id ir.OperationID) ir.Operation {
				operation := paramBindingOperation(id, ir.Parameter{ID: ir.ParameterID("parameter/" + id), Name: ir.Naming{Source: "q"}})
				operation.Bindings.HTTP[0].ParamBindings = append(operation.Bindings.HTTP[0].ParamBindings, operation.Bindings.HTTP[0].ParamBindings[0])
				return operation
			}, "operation/z", "operation/b")
		}},
	{family: "checkIdempotency", code: "pass/idempotency-token-mismatch",
		want: []string{"operation/z/idempotency", "operation/b/idempotency"},
		doc: func() *ir.Document {
			return operationsOf(func(id ir.OperationID) ir.Operation {
				return ir.Operation{ID: id, Idempotency: ir.Idempotency{Kind: ir.IdempotencyToken}}
			}, "operation/z", "operation/b")
		}},
	{family: "checkMessageBindings", code: "pass/message-not-in-channel",
		want: []string{"operation/z/bindings/message/messages/0", "operation/b/bindings/message/messages/0"},
		doc: func() *ir.Document {
			doc := messageBindingDoc("channel/a", []ir.MessageID{"message/a"}, nil)
			doc.Services[0].Groups[0].Operations = nil
			for _, id := range []ir.OperationID{"operation/z", "operation/b"} {
				operation := ir.Operation{ID: id}
				operation.Bindings.Message = &ir.MessageBinding{Channel: "channel/a", Messages: []ir.MessageID{"message/b"}}
				doc.Services[0].Groups[0].Operations = append(doc.Services[0].Groups[0].Operations, operation)
			}
			return doc
		}},
	{family: "checkOneWay", code: "pass/oneway-with-responses",
		want: []string{"operation/z", "operation/b"},
		doc: func() *ir.Document {
			return operationsOf(func(id ir.OperationID) ir.Operation {
				return ir.Operation{ID: id, OneWay: true, Responses: []ir.Response{{}}}
			}, "operation/z", "operation/b")
		}},
	{family: "checkDefaultResponses", code: "ir/default-response-conditions",
		want: []string{"operation/z/default", "operation/b/default"},
		doc: func() *ir.Document {
			return operationsOf(func(id ir.OperationID) ir.Operation {
				return ir.Operation{ID: id, Default: &ir.Response{}}
			}, "operation/z", "operation/b")
		}},
	registryRow("checkArgsOutsideGraphQL"),
	// The families that read what a source says, in the order Validate runs
	// them after the rest.
	{family: "checkBounds", code: boundsCode, want: []string{"type/b", "type/z"},
		doc: func() *ir.Document {
			return typesOf(func(id ir.TypeID) ir.TypeDef {
				return &ir.List{ID: id, ElementType: stringT, Constraints: &ir.Constraints{MinItems: new(int64(2)), MaxItems: new(int64(1))}}
			}, "type/z", "type/b")
		}},
	{family: "checkMembersOutsideBounds", code: memberBoundsCode, want: []string{"type/b", "type/z"},
		doc: func() *ir.Document {
			return typesOf(func(id ir.TypeID) ir.TypeDef {
				return &ir.Enum{ID: id, ValueType: ir.PrimitiveString, Closed: true, Constraints: &ir.Constraints{MaxLength: new(int64(1))},
					Members: []ir.EnumMember{{Value: *text("a")}, {Value: *text("bb")}}}
			}, "type/z", "type/b")
		}},
	{family: "checkValues", code: exampleCode, want: []string{"type/b", "type/z"},
		doc: func() *ir.Document {
			return typesOf(func(id ir.TypeID) ir.TypeDef {
				return &ir.List{ID: id, ElementType: stringT, Examples: []ir.Example{{Value: text("not a list")}}}
			}, "type/z", "type/b")
		}},
	{family: "checkCompositionCyclesAndInfiniteTypes", code: cycleCode, want: []string{"type/b", "type/z"},
		doc: func() *ir.Document {
			return typesOf(func(id ir.TypeID) ir.TypeDef { return composed(string(id), new(ref(string(id)))) }, "type/z", "type/b")
		}},
}

// TestValidate_EveryFamilyDrawsTwoFindingsInOneOrder holds each rule family to
// the order of its findings: a document drawing two of one code, at nodes
// declared in the reverse of their reported order, reports them as the row
// lists, and validated reads it determinismRuns times for one output. A range
// over a map in place of sorted keys fails here. A family without a row fails
// the length check; what the table cannot see is a range added inside a family
// whose tests never draw two findings from two keys of the ranged map.
func TestValidate_EveryFamilyDrawsTwoFindingsInOneOrder(t *testing.T) {
	t.Parallel()
	require.Len(t, twoFindings, passes.Families(), "each family takes a row, in the order Validate runs them")

	for i, row := range twoFindings {
		t.Run(row.family, func(t *testing.T) {
			t.Parallel()
			doc := row.doc()

			got := withCode(passes.FamilyFindings(t, doc, i), row.code)

			assert.Equal(t, row.want, pointers(got), "the findings, in the order they are reported")
			if row.once != "" {
				require.Len(t, got, 1, row.once)
			} else {
				require.GreaterOrEqual(t, len(got), 2, "a row holds a family to two findings")
				assert.Len(t, slices.Compact(pointers(got)), len(got), "no two findings at one node")
			}
			validated(t, doc)
		})
	}
}

// failures is a fataler recording what it is told, which stops the run as
// testing.T does.
type failures struct{ told []string }

func (f *failures) Helper() {}

func (f *failures) Fatalf(format string, _ ...any) {
	f.told = append(f.told, format)
	panic(f)
}

// TestReadRepeatedly_ReadsATwoFindingDocumentUntilItHasSaidSoEveryTime pins the
// helper every test reads Validate through: a read drawing one finding or none
// is made once, one drawing two is made determinismRuns times, and a reading
// that differs from the first fails the test.
func TestReadRepeatedly_ReadsATwoFindingDocumentUntilItHasSaidSoEveryTime(t *testing.T) {
	t.Parallel()
	finding := func(node string) ir.Diagnostic {
		return ir.NewDiagnostic(ir.SeverityWarning, "pass/x", "m", ir.Provenance{Node: node})
	}
	for _, tc := range []struct {
		name  string
		diags []ir.Diagnostic
		reads int
	}{
		{"no finding", nil, 1},
		{"one finding", []ir.Diagnostic{finding("a")}, 1},
		{"two findings", []ir.Diagnostic{finding("a"), finding("b")}, determinismRuns},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reads := 0

			got := readRepeatedly(&failures{}, func() []ir.Diagnostic { reads++; return tc.diags })

			assert.Equal(t, tc.reads, reads)
			assert.Equal(t, tc.diags, got)
		})
	}

	t.Run("a reading that differs", func(t *testing.T) {
		t.Parallel()
		reads, failures := 0, &failures{}
		flip := func() []ir.Diagnostic {
			reads++
			if reads == determinismRuns {
				return []ir.Diagnostic{finding("b"), finding("a")}
			}
			return []ir.Diagnostic{finding("a"), finding("b")}
		}

		assert.PanicsWithValue(t, failures, func() { readRepeatedly(failures, flip) })
		assert.Equal(t, determinismRuns, reads, "the last reading is the one that differs")
		assert.Len(t, failures.told, 1)
	})
}

// orderedPair returns [first, second], or [second, first] when reverse is true.
func orderedPair[T any](reverse bool, first, second T) []T {
	if reverse {
		return []T{second, first}
	}
	return []T{first, second}
}

// TestValidate_ValueChecksAreDeclarationOrderInvariantAtBudgetExhaustion sweeps
// every mapping-derived collection visited under maxValueJudgments and verifies
// that reversing declaration order yields identical findings at every judgment
// budget up to full completion.
func TestValidate_ValueChecksAreDeclarationOrderInvariantAtBudgetExhaustion(t *testing.T) {
	t.Parallel()
	targetUnion := ir.TypeRef{Target: "type/S"}
	refused := object()
	admitted := object("bar", number("2"))
	makeHeader := func(id string, value *ir.Value) ir.Header {
		return ir.Header{Property: property(id, targetUnion, defaulted(value))}
	}
	makePayload := func(mediaType, headerID string, value *ir.Value) *ir.Payload {
		return &ir.Payload{Contents: []ir.Content{{
			MediaType:    mediaType,
			Type:         targetUnion,
			ItemEncoding: &ir.PartEncoding{Headers: []ir.Header{makeHeader(headerID, value)}},
		}}}
	}
	makeParameter := func(id string, value *ir.Value) ir.Parameter {
		return ir.Parameter{ID: ir.ParameterID(id), Name: ir.Naming{Source: id}, Type: targetUnion, Default: value, Provenance: provAt(id)}
	}
	docWithService := func(services ...ir.Service) *ir.Document {
		doc := admissionDocOf()
		doc.Services = services
		return doc
	}
	docWithSingleOperation := func(operation ir.Operation) *ir.Document {
		return docWithService(ir.Service{ID: "service/a", Groups: []ir.OperationGroup{{ID: "group/a", Operations: []ir.Operation{operation}}}})
	}

	for _, tc := range []struct {
		name  string
		build func(reverse bool) *ir.Document
	}{
		{"Properties", func(reverse bool) *ir.Document {
			first := property("property/a/a", targetUnion, defaulted(refused))
			second := property("property/a/b", targetUnion, defaulted(admitted))
			return admissionDocOf(orderedPair(reverse, first, second)...)
		}},
		{"Services", func(reverse bool) *ir.Document {
			first := ir.Service{ID: "service/a", CommonErrors: []ir.ErrorCase{{Headers: []ir.Header{makeHeader("property/s/a", refused)}}}}
			second := ir.Service{ID: "service/b", CommonErrors: []ir.ErrorCase{{Headers: []ir.Header{makeHeader("property/s/b", admitted)}}}}
			return docWithService(orderedPair(reverse, first, second)...)
		}},
		{"Operations", func(reverse bool) *ir.Document {
			first := ir.Operation{ID: "operation/a", Provenance: provAt("operation/a"), Params: []ir.Parameter{makeParameter("parameter/a/p", refused)}}
			second := ir.Operation{ID: "operation/b", Provenance: provAt("operation/b"), Params: []ir.Parameter{makeParameter("parameter/b/p", admitted)}}
			return docWithService(ir.Service{ID: "service/a", Groups: []ir.OperationGroup{{ID: "group/a", Operations: orderedPair(reverse, first, second)}}})
		}},
		{"Params", func(reverse bool) *ir.Document {
			first := makeParameter("parameter/op/a", refused)
			second := makeParameter("parameter/op/b", admitted)
			return docWithSingleOperation(ir.Operation{ID: "operation/a", Params: orderedPair(reverse, first, second)})
		}},
		{"Headers", func(reverse bool) *ir.Document {
			first := makeHeader("property/h/a", refused)
			second := makeHeader("property/h/b", admitted)
			return docWithSingleOperation(ir.Operation{ID: "operation/a", Responses: []ir.Response{{Headers: orderedPair(reverse, first, second)}}})
		}},
		{"Encoding", func(reverse bool) *ir.Document {
			encoding := map[ir.PropertyID]ir.PartEncoding{
				"property/e/a": {Headers: []ir.Header{makeHeader("property/eh/a", refused)}},
				"property/e/b": {Headers: []ir.Header{makeHeader("property/eh/b", admitted)}},
			}
			if reverse {
				encoding = map[ir.PropertyID]ir.PartEncoding{
					"property/e/b": {Headers: []ir.Header{makeHeader("property/eh/b", admitted)}},
					"property/e/a": {Headers: []ir.Header{makeHeader("property/eh/a", refused)}},
				}
			}
			return docWithSingleOperation(ir.Operation{ID: "operation/a", Request: &ir.Payload{Contents: []ir.Content{{
				MediaType: "multipart/form-data", Type: targetUnion, Encoding: encoding,
			}}}})
		}},
		{"CommonErrors", func(reverse bool) *ir.Document {
			first := ir.ErrorCase{
				Name:       ir.Naming{Hint: "400"},
				Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 400, To: 400}}},
				Fault:      "client",
				Headers:    []ir.Header{makeHeader("property/ce/400", refused)},
			}
			second := ir.ErrorCase{
				Name:       ir.Naming{Hint: "404"},
				Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 404, To: 404}}},
				Fault:      "client",
				Headers:    []ir.Header{makeHeader("property/ce/404", admitted)},
			}
			return docWithService(ir.Service{ID: "service/a", CommonErrors: orderedPair(reverse, first, second)})
		}},
		{"Responses", func(reverse bool) *ir.Document {
			first := ir.Response{
				Name:       ir.Naming{Hint: "200"},
				Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 200, To: 200}}},
				Headers:    []ir.Header{makeHeader("property/r/200", refused)},
				Payload:    makePayload("application/json", "property/rp/200", refused),
			}
			second := ir.Response{
				Name:       ir.Naming{Hint: "201"},
				Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 201, To: 201}}},
				Headers:    []ir.Header{makeHeader("property/r/201", admitted)},
				Payload:    makePayload("application/json", "property/rp/201", admitted),
			}
			return docWithSingleOperation(ir.Operation{ID: "operation/a", Responses: orderedPair(reverse, first, second)})
		}},
		{"Errors", func(reverse bool) *ir.Document {
			first := ir.ErrorCase{
				Name:       ir.Naming{Hint: "400"},
				Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 400, To: 400}}},
				Fault:      "client",
				Headers:    []ir.Header{makeHeader("property/err/400", refused)},
				Payload:    makePayload("application/json", "property/errp/400", refused),
			}
			second := ir.ErrorCase{
				Name:       ir.Naming{Hint: "404"},
				Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 404, To: 404}}},
				Fault:      "client",
				Headers:    []ir.Header{makeHeader("property/err/404", admitted)},
				Payload:    makePayload("application/json", "property/errp/404", admitted),
			}
			return docWithSingleOperation(ir.Operation{ID: "operation/a", Errors: orderedPair(reverse, first, second)})
		}},
		{"Contents", func(reverse bool) *ir.Document {
			first := ir.Content{
				MediaType:    "application/json",
				Type:         targetUnion,
				ItemEncoding: &ir.PartEncoding{Headers: []ir.Header{makeHeader("property/c/json", refused)}},
			}
			second := ir.Content{
				MediaType:    "multipart/form-data",
				Type:         targetUnion,
				ItemEncoding: &ir.PartEncoding{Headers: []ir.Header{makeHeader("property/c/multipart", admitted)}},
			}
			return docWithSingleOperation(ir.Operation{ID: "operation/a", Request: &ir.Payload{Contents: orderedPair(reverse, first, second)}})
		}},
		{"named Examples on property", func(reverse bool) *ir.Document {
			first := ir.Example{Name: "a", Value: refused}
			second := ir.Example{Name: "b", Value: admitted}
			return admissionDocOf(property("property/a/ex", targetUnion, func(propertyItem *ir.Property) {
				propertyItem.Examples = orderedPair(reverse, first, second)
			}))
		}},
		{"named Examples on type", func(reverse bool) *ir.Document {
			doc := admissionDocOf()
			first := ir.Example{Name: "a", Value: refused}
			second := ir.Example{Name: "b", Value: admitted}
			doc.Types["type/S"].(*ir.Union).Examples = orderedPair(reverse, first, second)
			return doc
		}},
		{"scenario Examples", func(reverse bool) *ir.Document {
			parameter := ir.Parameter{ID: "parameter/op/p", Name: ir.Naming{Source: "p"}, Type: targetUnion, Provenance: provAt("parameter/op/p")}
			first := ir.Example{Name: "a", Input: &ir.ScenarioInput{Params: map[ir.ParameterID]ir.Value{parameter.ID: *refused}}}
			second := ir.Example{Name: "b", Input: &ir.ScenarioInput{Params: map[ir.ParameterID]ir.Value{parameter.ID: *admitted}}}
			return docWithSingleOperation(ir.Operation{
				ID: "operation/a", Provenance: provAt("operation/a"),
				Params:   []ir.Parameter{parameter},
				Examples: orderedPair(reverse, first, second),
			})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			forward, reversed := tc.build(false), tc.build(true)
			whole := passes.ValueFindingsWithin(forward, passes.MaxValueJudgments)
			require.NotEmpty(t, whole, "full budget must find the refused value")
			require.Empty(t, cmp.Diff(whole, passes.ValueFindingsWithin(reversed, passes.MaxValueJudgments)),
				"full budget findings (-forward +reversed)")

			sawBudget := false
			for judgments := 0; ; judgments++ {
				require.Less(t, judgments, 64, "budget loop should finish full judgment quickly")
				forwardFindings := passes.ValueFindingsWithin(forward, judgments)
				reversedFindings := passes.ValueFindingsWithin(reversed, judgments)
				assert.Empty(t, cmp.Diff(forwardFindings, reversedFindings),
					"at %d judgments (-forward +reversed)", judgments)
				if slices.Contains(irtest.DiagnosticCodes(forwardFindings), budgetCode) {
					sawBudget = true
				}
				if cmp.Diff(whole, forwardFindings) == "" {
					break
				}
			}
			assert.True(t, sawBudget, "sweep must exercise budget exhaustion")
		})
	}

	t.Run("unnamed Examples keep source order", func(t *testing.T) {
		t.Parallel()
		doc := admissionDocOf(property("property/a/ex", targetUnion, func(propertyItem *ir.Property) {
			propertyItem.Examples = []ir.Example{{Value: refused}, {Value: refused}}
		}))
		findings := passes.ValueFindingsWithin(doc, passes.MaxValueJudgments)
		require.Len(t, findings, 2)
		assert.Contains(t, findings[0].Message, "example 0 ")
		assert.Contains(t, findings[1].Message, "example 1 ")
	})
}

// TestValidate_PatternCacheReserveBudgetIsDeclarationOrderInvariant verifies that
// Validate pre-admits declared Constraints.Pattern regexes into its
// PatternCache in canonical sorted order without letting unused
// PatternProperty patterns starve real Constraints.Pattern checks.
func TestValidate_PatternCacheReserveBudgetIsDeclarationOrderInvariant(t *testing.T) {
	t.Parallel()
	const patternCount = 24
	largeBody := strings.Repeat("a{900}", 15)
	patternFor := func(index int) string {
		return fmt.Sprintf("^(?:ok%02d|%s)$", index, largeBody)
	}

	// Isolates PatternCache.ReserveBudget alone: Value.Object fields are judged in
	// slice order rather than sorted by eachPosition.
	t.Run("reversed default object keys (>16 large patterns)", func(t *testing.T) {
		t.Parallel()
		build := func(reverse bool) *ir.Document {
			doc := valueDoc()
			patternedModel := &ir.Model{ID: "type/patterned", Provenance: provAt("type/patterned")}
			fields := make([]ir.ObjectField, 0, patternCount)
			for step := range patternCount {
				index := step
				if reverse {
					index = patternCount - 1 - step
				}
				wire := fmt.Sprintf("p%02d", index)
				patternedModel.Properties = append(patternedModel.Properties, ir.Property{
					ID:          ir.PropertyID("property/patterned/" + wire),
					WireName:    wire,
					Type:        stringT,
					Constraints: &ir.Constraints{Pattern: patternFor(index)},
					Provenance:  provAt("property/patterned/" + wire),
				})
				value := fmt.Sprintf("ok%02d", index)
				if index < 5 {
					value = "bad"
				}
				fields = append(fields, ir.ObjectField{Name: wire, Value: *text(value)})
			}
			doc.Types[patternedModel.ID] = patternedModel
			doc.Types["type/holder"] = &ir.Model{
				ID: "type/holder",
				Properties: []ir.Property{{
					ID:         "property/holder/obj",
					WireName:   "obj",
					Type:       ir.TypeRef{Target: patternedModel.ID},
					Default:    &ir.Value{Kind: ir.ValueObject, Object: fields},
					Provenance: provAt("property/holder/obj"),
				}},
			}
			return doc
		}
		forwardDiags := validated(t, build(false))
		reversedDiags := validated(t, build(true))
		require.Len(t, withCode(forwardDiags, defaultCode), 1, "pre-admitted patterns must refuse the bad default")
		assert.Empty(t, cmp.Diff(forwardDiags, reversedDiags), "default object key order (-forward +reversed)")
	})

	// Exercises canonical response sorting together with PatternCache.ReserveBudget:
	// distinct status codes order the responses in eachPosition while ReserveBudget
	// selects the same compile-budgeted subset across declaration orders.
	t.Run("reversed responses (>16 large patterns)", func(t *testing.T) {
		t.Parallel()
		build := func(reverse bool) *ir.Document {
			doc := valueDoc()
			responses := make([]ir.Response, 0, patternCount)
			for step := range patternCount {
				index := step
				if reverse {
					index = patternCount - 1 - step
				}
				status := 200 + index
				headerID := fmt.Sprintf("property/h/%02d", index)
				responses = append(responses, ir.Response{
					Name:       ir.Naming{Hint: fmt.Sprintf("%d", status)},
					Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: status, To: status}}},
					Headers: []ir.Header{{
						ID:          ir.PropertyID(headerID),
						WireName:    fmt.Sprintf("X-H-%02d", index),
						Type:        stringT,
						Constraints: &ir.Constraints{Pattern: patternFor(index)},
						Default:     text("bad"),
						Provenance:  provAt(headerID),
					}},
				})
			}
			doc.Services = []ir.Service{{
				ID: "service/a",
				Groups: []ir.OperationGroup{{
					ID:         "group/a",
					Operations: []ir.Operation{{ID: "operation/a", Responses: responses}},
				}},
			}}
			return doc
		}
		forwardDiags := validatedOnce(t, build(false))
		reversedDiags := validatedOnce(t, build(true))
		refusals := withCode(forwardDiags, defaultCode)
		require.NotEmpty(t, refusals, "pre-admitted patterns must flag refused response header defaults")
		require.Less(t, len(refusals), patternCount, "compile budget must deny over-budget patterns so order invariance is exercised")
		assert.Empty(t, cmp.Diff(forwardDiags, reversedDiags), "response order (-forward +reversed)")
	})

	// PatternProperty.Pattern is never compiled or matched during admission,
	// so large key patterns that sort ahead of a real Constraints.Pattern must
	// not consume compile budget and suppress pass/invalid-default-value.
	t.Run("large pattern properties do not starve Constraints.Pattern defaults", func(t *testing.T) {
		t.Parallel()
		const unusedPatternCount = 22
		doc := valueDoc()
		patterns := make([]ir.PatternProperty, 0, unusedPatternCount)
		for index := range unusedPatternCount {
			patterns = append(patterns, ir.PatternProperty{
				Pattern: fmt.Sprintf("^(?:aa%02d|%s)$", index, largeBody),
				Value:   stringT,
			})
		}
		doc.Types["type/patternProperties"] = &ir.Model{
			ID:                   "type/patternProperties",
			AdditionalProperties: &ir.AdditionalProperties{Patterns: patterns},
		}
		doc.Types["type/holder"] = &ir.Model{
			ID: "type/holder",
			Properties: []ir.Property{{
				ID:          "property/holder/code",
				WireName:    "code",
				Type:        stringT,
				Constraints: &ir.Constraints{Pattern: fmt.Sprintf("^(?:zz|%s)$", largeBody)},
				Default:     text("bad"),
				Provenance:  provAt("property/holder/code"),
			}},
		}
		refusals := withCode(validated(t, doc), defaultCode)
		require.Len(t, refusals, 1, "unused pattern properties must not starve Constraints.Pattern")
		assert.Equal(t, "property/holder/code", refusals[0].Provenance.Node)
	})
}

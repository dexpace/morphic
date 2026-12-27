// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"reflect"
	"strconv"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchmap"
)

var (
	inputPathType    = reflect.TypeFor[ir.InputPath]()
	paginationType   = reflect.TypeFor[ir.Pagination]()
	streamDetailType = reflect.TypeFor[ir.StreamDetail]()
)

// interactionPath holds the types between an operation and each ir.InputPath,
// ir.Pagination or ir.StreamDetail below it, past operationPath, that
// checkInteractions has no case of its own for
// (TestOperationPath_ListsEveryCarrier).
var interactionPath = map[reflect.Type]bool{
	reflect.TypeFor[*ir.Pagination]():      true,
	reflect.TypeFor[*ir.InputPath]():       true,
	reflect.TypeFor[*ir.StreamDetail]():    true,
	reflect.TypeFor[*ir.StreamCondition](): true,
	reflect.TypeFor[ir.StreamCondition]():  true,
	// A link's request value reads the request of the operation answered.
	reflect.TypeFor[[]ir.Response]():      true,
	reflect.TypeFor[ir.Response]():        true,
	reflect.TypeFor[*ir.Response]():       true,
	reflect.TypeFor[[]ir.ErrorCase]():     true,
	reflect.TypeFor[ir.ErrorCase]():       true,
	reflect.TypeFor[[]ir.OperationLink](): true,
	reflect.TypeFor[ir.OperationLink]():   true,
	reflect.TypeFor[[]ir.LinkParam]():     true,
	reflect.TypeFor[ir.LinkParam]():       true,
	reflect.TypeFor[ir.LinkValue]():       true,
	reflect.TypeFor[*ir.LinkValue]():      true,
}

// checkInteractions asserts what starts and ends a page walk or a stream
// (docs/ir/interaction-patterns.md): every ir.InputPath names a value its
// operation's request carries, as does every scenario's Body, every pagination
// stop is one ir declares, listed once, a no_more stop beside the flag it
// reads, and no stream ends on empty data. An emitter switches on a stop to end
// its loop, so one it has no arm for is ir/unknown-page-stop.
//
// It prunes all but operationPath and interactionPath, for
// checkStreamingModes's reason. Operations never nest, so the one the walk last
// entered holds every input path it meets.
func checkInteractions(*ir.Document) walkCheck {
	var vs []Violation
	// Every pagination's stops are read through this one, so a list costs no
	// map of its own.
	var stops scratchmap.Map[ir.PageStop, int]
	bodyless := false // the operation the walk is in sends no request body
	return walkCheck{
		visit: func(value reflect.Value, at ir.WalkPath) bool {
			switch value.Type() {
			case operationType:
				operation, ok := reflect.TypeAssert[ir.Operation](value)
				bodyless = ok && operation.Request == nil
				if ok {
					vs = appendScenarioViolations(vs, &operation, at)
				}
				return true
			case inputPathType:
				if in, ok := reflect.TypeAssert[ir.InputPath](value); ok {
					vs = appendInputViolation(vs, in, bodyless, at)
				}
				return false
			case paginationType:
				if pg, ok := reflect.TypeAssert[ir.Pagination](value); ok {
					vs = appendStopViolations(vs, pg.Stop, at, &stops)
					vs = appendFlagViolation(vs, pg, at)
				}
				return true
			case streamDetailType:
				if sd, ok := reflect.TypeAssert[ir.StreamDetail](value); ok {
					vs = appendTerminatorViolation(vs, sd.Terminator, at)
				}
				return true
			default:
				return operationPath[value.Type()] || interactionPath[value.Type()]
			}
		},
		report: reporting(&vs),
	}
}

// appendInputViolation reports in, where the walk reached it, when it names no
// value of the request. With no parameter it roots in the request body, the
// body whole when it names no member either, so it needs an operation that
// sends one (ir/input-body-absent).
func appendInputViolation(vs []Violation, in ir.InputPath, bodyless bool, at ir.WalkPath) []Violation {
	if in.Param != nil || !bodyless {
		return vs
	}
	return append(vs, Violation{
		Code:    "ir/input-body-absent",
		Message: "input path reads the request body, and the operation sends none",
		Path:    at.String(),
	})
}

// appendScenarioViolations reports each scenario of operation, the operation at
// at, whose Body operation cannot take: one on an operation that sends no
// request, which has no content for it to be the value of
// (ir/input-body-absent), and one on an operation binding a parameter into its
// body, whole or by property, where the parameters state the body, so a Body
// states part of it twice (ir/duplicate-input-body). A path is spelled only for a
// report.
func appendScenarioViolations(vs []Violation, operation *ir.Operation, at ir.WalkPath) []Violation {
	twice := bindsIntoBody(operation)
	for i, ex := range operation.Examples {
		if ex.Input == nil || ex.Input.Body == nil || (operation.Request != nil && !twice) {
			continue
		}
		where := at.String() + ".Examples[" + strconv.Itoa(i) + "].Input.Body"
		if operation.Request == nil {
			vs = append(vs, Violation{
				Code:    "ir/input-body-absent",
				Message: "scenario sends a request body, and the operation sends none",
				Path:    where,
			})
		}
		if twice {
			vs = append(vs, Violation{
				Code:    "ir/duplicate-input-body",
				Message: "scenario states a request body beside a parameter bound into it, which states it already",
				Path:    where,
			})
		}
	}
	return vs
}

// bindsIntoBody reports whether any HTTP binding of operation binds a parameter
// into the request body, whole or by property.
func bindsIntoBody(operation *ir.Operation) bool {
	for _, binding := range operation.Bindings.HTTP {
		for _, pb := range binding.ParamBindings {
			if pb.Location == ir.HTTPLocationBody || pb.Location == ir.HTTPLocationBodyProperty {
				return true
			}
		}
	}
	return false
}

// appendTerminatorViolation reports an empty terminator of the stream at owner:
// compared with each frame's data, it would end the stream at any frame holding
// none, a keep-alive among them (ir/stream-terminator-empty).
func appendTerminatorViolation(vs []Violation, terminator *string, owner ir.WalkPath) []Violation {
	if terminator == nil || *terminator != "" {
		return vs
	}
	return append(vs, Violation{
		Code:    "ir/stream-terminator-empty",
		Message: "stream terminator is empty, so a frame holding no data would end the stream",
		Path:    owner.String() + ".Terminator",
	})
}

// appendFlagViolation reports each no_more stop of pg, the pagination at
// owner, where pg names no flag: the stop reads HasMore, so it ends the walk at
// nothing a pager can read (ir/page-stop-without-flag). A flag with no stop is
// legal, as TotalCount is with no total stop.
func appendFlagViolation(vs []Violation, pg ir.Pagination, owner ir.WalkPath) []Violation {
	if pg.HasMore != nil {
		return vs
	}
	for i, stop := range pg.Stop {
		if stop == ir.PageStopNoMore {
			vs = append(vs, Violation{
				Code:    "ir/page-stop-without-flag",
				Message: `pagination stops on "no_more" and names no flag to read`,
				Path:    owner.String() + ".Stop[" + strconv.Itoa(i) + "]",
			})
		}
	}
	return vs
}

// appendStopViolations reports each of stops, the Stop of the pagination at
// owner, that ir does not declare, and each repeat of one at its later index, as
// a set's repeat is (ir/set-entry-duplicate): it ends nothing more.
func appendStopViolations(vs []Violation, stops []ir.PageStop, owner ir.WalkPath,
	entries *scratchmap.Map[ir.PageStop, int],
) []Violation {
	if len(stops) == 0 {
		return vs // an empty Stop states no rule, and costs no map
	}
	first := entries.Acquire()
	for i, stop := range stops {
		where := owner.String() + ".Stop[" + strconv.Itoa(i) + "]"
		switch earlier, repeated := first[stop]; {
		case !stop.Valid():
			vs = append(vs, Violation{
				Code:    "ir/unknown-page-stop",
				Message: "pagination stops on undeclared condition " + strconv.Quote(string(stop)),
				Path:    where,
			})
		case repeated:
			vs = append(vs, Violation{
				Code:    "ir/set-entry-duplicate",
				Message: "set entry " + strconv.Quote(string(stop)) + " is listed here and at index " + strconv.Itoa(earlier),
				Path:    where,
			})
		default:
			first[stop] = i
		}
	}
	return vs
}

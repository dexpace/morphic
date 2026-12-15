// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"reflect"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

var (
	operationType   = reflect.TypeFor[ir.Operation]()
	operationFilter = ir.WalkFilter{Types: []reflect.Type{operationType}}
)

// checkIndices asserts every integer-index reference the IR carries addresses a
// declared entry: HTTPBinding.SuccessStatus's keys into the owning operation's
// Responses.
//
// Nothing in an int's type marks it as a reference, so checkReferentialIntegrity
// cannot reach these: the carriers are named here, and a new one must be too.
// Provenance.Source is checked in provenance.go.
//
// Reaching fields by name is unchecked by the compiler: a renamed
// ir.HTTPBinding.SuccessStatus would make the read below panic.
// indexCarrierFields fails when a name or shape drifts, and integerFields fails
// when the IR grows an integer field nobody has classified.
func checkIndices(*ir.Document) walkCheck {
	var vs []Violation
	var reader entryReader
	return walkCheck{
		filter: &operationFilter,
		visit: func(value reflect.Value, at ir.WalkPath) bool {
			if value.Kind() == reflect.Struct && value.Type() == operationType {
				vs = appendResponseIndexViolations(vs, &reader, value, at)
			}
			return true
		},
		report: reporting(&vs),
	}
}

// appendResponseIndexViolations appends to vs a violation per SuccessStatus key
// on one operation's HTTP bindings that addresses no response it declares;
// entryReader reads each SuccessStatus map. Keys need no sorting first:
// every violation carries its own key in Path, and Verify orders the whole
// result by (Code, Path) before returning it.
func appendResponseIndexViolations(vs []Violation, entryReader *entryReader, operation reflect.Value, at ir.WalkPath) []Violation {
	declared := operation.FieldByName("Responses").Len()
	bindings := operation.FieldByName("Bindings").FieldByName("HTTP")
	for i := range bindings.Len() {
		status := bindings.Index(i).FieldByName("SuccessStatus")
		held := entryReader.heldFor(status)
		for iter := status.MapRange(); iter.Next(); {
			key, _ := held.read(iter)
			if index := int(key.Int()); index < 0 || index >= declared {
				vs = append(vs, responseIndexViolation(index, declared, at, i))
			}
		}
	}
	return vs
}

// responseIndexViolation reports the SuccessStatus key index, on the binding-th
// HTTP binding of the operation at operation, as addressing none of its
// declared responses.
func responseIndexViolation(index, declared int, operation ir.WalkPath, binding int) Violation {
	return Violation{
		Code: "ir/response-index-out-of-range",
		Message: "response index " + strconv.Itoa(index) + " addresses none of the " +
			strconv.Itoa(declared) + " declared responses",
		Path: operation.String() + ".Bindings.HTTP[" + strconv.Itoa(binding) + "].SuccessStatus[" + strconv.Itoa(index) + "]",
	}
}

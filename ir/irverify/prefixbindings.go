// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// checkPrefixBindings asserts every parameter binding under a prefix spreads a
// map over the headers or the query parameters, naming no field of its own
// (docs/ir/http-binding.md#prefix-bindings). Another location is
// ir/prefix-binding-location, since no other carries a field per entry; a
// WireName beside the prefix is ir/prefix-binding-wire-name; and a binding of
// a whole parameter whose Type reaches no Map is ir/prefix-binding-not-map,
// since an emitter declares the input as a map. A member ParamPath names is
// left unread, as nothing here resolves a ParamPath.
func checkPrefixBindings(doc *ir.Document) walkCheck {
	return nodeCheck(operationHolders, func(vs []Violation, operation *ir.Operation, at ir.WalkPath) []Violation {
		return appendPrefixBindingViolations(vs, doc.Types, operation, at)
	})
}

// appendPrefixBindingViolations appends what is wrong with each binding under
// a prefix among operation's HTTP bindings, operation sitting at at.
func appendPrefixBindingViolations(vs []Violation, types ir.TypeRegistry, operation *ir.Operation, at ir.WalkPath,
) []Violation {
	for i := range operation.Bindings.HTTP {
		for j, pb := range operation.Bindings.HTTP[i].ParamBindings {
			if pb.Prefix == nil {
				continue
			}
			where := at.String() + ".Bindings.HTTP[" + strconv.Itoa(i) + "].ParamBindings[" + strconv.Itoa(j) + "]"
			vs = appendPrefixBindingViolation(vs, types, operation, &pb, where)
		}
	}
	return vs
}

// appendPrefixBindingViolation appends what is wrong with pb, a binding under
// a prefix of a parameter of operation, at where.
func appendPrefixBindingViolation(vs []Violation, types ir.TypeRegistry, operation *ir.Operation, pb *ir.HTTPParamBinding,
	where string,
) []Violation {
	if pb.Location != ir.HTTPLocationHeader && pb.Location != ir.HTTPLocationQuery {
		vs = append(vs, Violation{
			Code:    "ir/prefix-binding-location",
			Message: "binding under a prefix binds location " + strconv.Quote(string(pb.Location)) + ", which is neither header nor query",
			Path:    where + ".Location",
		})
	}
	if pb.WireName != "" {
		vs = append(vs, Violation{
			Code:    "ir/prefix-binding-wire-name",
			Message: "binding under a prefix also names the field " + strconv.Quote(pb.WireName),
			Path:    where + ".WireName",
		})
	}
	if ref, whole := wholeParamType(operation, pb); whole && !reachesMap(types, ref) {
		vs = append(vs, Violation{
			Code:    "ir/prefix-binding-not-map",
			Message: "binding under a prefix binds a parameter of type " + strconv.Quote(string(ref.Target)) + ", which is no map",
			Path:    where + ".Param",
		})
	}
	return vs
}

// wholeParamType returns the type of the parameter of operation pb binds, where
// pb binds it whole. It is false for a binding of a member, and for one naming
// no parameter of operation, which passes.Validate reports.
func wholeParamType(operation *ir.Operation, pb *ir.HTTPParamBinding) (ir.TypeRef, bool) {
	if len(pb.ParamPath) > 0 {
		return ir.TypeRef{}, false
	}
	for i := range operation.Params {
		if operation.Params[i].ID == pb.Param {
			return operation.Params[i].Type, true
		}
	}
	return ir.TypeRef{}, false
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"reflect"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

var headerType = reflect.TypeFor[ir.Header]()

// headerPath holds the types between a Document and each ir.Header, past
// operationPath: the responses and errors declaring headers, and the payloads
// whose part encodings do, a message's included
// (TestOperationPath_ListsEveryCarrier).
var headerPath = map[reflect.Type]bool{
	reflect.TypeFor[[]ir.Response]():                     true,
	reflect.TypeFor[ir.Response]():                       true,
	reflect.TypeFor[*ir.Response]():                      true,
	reflect.TypeFor[[]ir.ErrorCase]():                    true,
	reflect.TypeFor[ir.ErrorCase]():                      true,
	reflect.TypeFor[map[ir.MessageID]ir.Message]():       true,
	reflect.TypeFor[ir.Message]():                        true,
	reflect.TypeFor[*ir.Payload]():                       true,
	reflect.TypeFor[ir.Payload]():                        true,
	reflect.TypeFor[[]ir.Content]():                      true,
	reflect.TypeFor[ir.Content]():                        true,
	reflect.TypeFor[*ir.PartEncoding]():                  true,
	reflect.TypeFor[ir.PartEncoding]():                   true,
	reflect.TypeFor[map[ir.PropertyID]ir.PartEncoding](): true,
	reflect.TypeFor[map[ir.TypeID]ir.CatchAllParts]():    true,
	reflect.TypeFor[ir.CatchAllParts]():                  true,
	reflect.TypeFor[map[string]ir.PartEncoding]():        true,
	reflect.TypeFor[[]ir.Header]():                       true,
}

// checkPrefixHeaders asserts every header under a prefix is a map named by no
// field of its own (docs/ir/responses.md#prefix-headers). A Type reaching no
// Map is ir/prefix-header-not-map, since an emitter declares the header as a
// map, and a WireName beside the prefix is ir/prefix-header-wire-name, since
// the prefix and each key name its fields. The prefix is held to no field-name
// grammar, as no header's name is: reporting an ill-formed one is its
// compiler's, as the OpenAPI compiler reports a header's
// (docs/compilers/openapi.md#header-style).
//
// It prunes all but operationPath and headerPath, for checkStreamingModes's
// reason.
func checkPrefixHeaders(doc *ir.Document) walkCheck {
	var vs []Violation
	return walkCheck{
		visit: func(value reflect.Value, at ir.WalkPath) bool {
			if value.Type() != headerType {
				return operationPath[value.Type()] || headerPath[value.Type()]
			}
			if header, ok := reflect.TypeAssert[ir.Header](value); ok && header.Prefix != nil {
				vs = appendPrefixHeaderViolations(vs, doc, &header, at)
			}
			return false
		},
		report: reporting(&vs),
	}
}

// appendPrefixHeaderViolations appends what is wrong with header, a header
// under a prefix, at at.
func appendPrefixHeaderViolations(vs []Violation, doc *ir.Document, header *ir.Header, at ir.WalkPath) []Violation {
	if !reachesMap(doc.Types, header.Type) {
		vs = append(vs, Violation{
			Code:    "ir/prefix-header-not-map",
			Message: "header under a prefix has type " + strconv.Quote(string(header.Type.Target)) + ", which is no map",
			Path:    at.String() + ".Type",
		})
	}
	if header.WireName != "" {
		vs = append(vs, Violation{
			Code:    "ir/prefix-header-wire-name",
			Message: "header under a prefix also names the field " + strconv.Quote(header.WireName),
			Path:    at.String() + ".WireName",
		})
	}
	return vs
}

// reachesMap reports whether ref names a Map, directly or through decorators.
// A target the registry does not hold, or holds as nil, reports true, as
// ir/dangling-type-ref and ir/nil-type report those. The chain is followed once
// per registered type at most, so a cycle of decorators, which never reaches a
// map, ends and reports false.
func reachesMap(types ir.TypeRegistry, ref ir.TypeRef) bool {
	for range len(types) + 1 {
		typeDef, ok := types[ref.Target]
		if !ok || ir.IsNilTypeDef(typeDef) {
			return true
		}
		if _, isMap := typeDef.(*ir.Map); isMap {
			return true
		}
		base, decorates := ir.UnwrapDecorator(typeDef)
		if !decorates {
			return false
		}
		ref = base
	}
	return false
}

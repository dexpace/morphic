// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"reflect"

	"github.com/dexpace/morphic/ir"
)

var (
	keyedClasses = ir.RegistryIDTypes()
	structFilter = ir.WalkFilter{Kinds: ir.WalkStructs}
)

// checkDeclaredIDs asserts every node that declares an identity of its own
// carries one, and a well-formed one. An ID derives from the source pointer, so
// an empty or malformed one is a compiler bug; an empty one surfaces as a
// dangling reference at the referring site, not as the missing declaration.
//
// Nothing else reaches these nodes. The registry checks read a type, scheme,
// server, channel or message by its key, but an Operation, OperationGroup,
// Service or Property has none, and ir.IDDeclarations drops an empty ID before
// checkDuplicateIDs sees it (GitHub #289). Classes with a registry are skipped.
func checkDeclaredIDs(*ir.Document) walkCheck {
	var ids ir.IDLookup
	var vs []Violation
	return walkCheck{
		filter: &structFilter,
		visit: func(value reflect.Value, at ir.WalkPath) bool {
			class, id, declares := ids.DeclaredIDOf(value)
			if !declares || keyedClasses[class] {
				return true
			}
			vs = appendDeclaredIDViolations(vs, value, class, id, at)
			return true
		},
		report: reporting(&vs),
	}
}

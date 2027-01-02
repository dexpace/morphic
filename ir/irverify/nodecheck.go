// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"reflect"

	"github.com/dexpace/morphic/ir"
)

// The types a check looking for one type of node, or a few, enters on the way
// to one (ir.TypesHolding). Such a check is asked for no child of any other
// value: shown every value, one check of one field of one struct cost each
// verified compile 0.8%.
var (
	contentHolders     = ir.TypesHolding(contentType)
	headerHolders      = ir.TypesHolding(headerType)
	httpBindingHolders = ir.TypesHolding(httpBindingType)
	idempotencyHolders = ir.TypesHolding(idempotencyType)
	operationHolders   = ir.TypesHolding(operationType)
)

// nodeCheck is the check holding each T the walk reaches to what
// appendViolations reports of it and where it sits. holders are the types
// holding a T, the only ones it enters. It enters no T, so appendViolations
// reads what it checks of a nested node off the T itself.
func nodeCheck[T any](holders map[reflect.Type]bool,
	appendViolations func(vs []Violation, node *T, at ir.WalkPath) []Violation,
) walkCheck {
	var vs []Violation
	return walkCheck{
		visit: func(value reflect.Value, at ir.WalkPath) bool {
			if value.Type() != reflect.TypeFor[T]() {
				return holders[value.Type()]
			}
			if node, ok := reflect.TypeAssert[T](value); ok {
				vs = appendViolations(vs, &node, at)
			}
			return false
		},
		report: reporting(&vs),
	}
}

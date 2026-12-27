// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package planted

import "github.com/dexpace/morphic/ir"

// shade is an enum of this package, which exhaustive does not hold.
type shade int

const (
	light shade = iota
	dark
)

func plantKinds(k ir.ValueKind, s shade) int {
	switch k { // want "missing cases in expression switch: ir.ValueConstructor (exhaustive)"
	case ir.ValueNull, ir.ValueBool, ir.ValueString, ir.ValueNumber, ir.ValueBytes, ir.ValueSymbol,
		ir.ValueList, ir.ValueObject, ir.ValueReference, ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN:
		return 1
	default:
		return 0
	}
}

func plantLocalKinds(s shade) int {
	switch s {
	case light:
		return 1
	default:
		return 0
	}
}

// localSum is a sealed interface of this package, which exhaustive does not hold.
type localSum interface{ localSum() }

type (
	localA struct{}
	localB struct{}
)

func (*localA) localSum() {}
func (*localB) localSum() {}

func plantTypeDefSwitch(typeDef ir.TypeDef) int {
	switch typeDef.(type) { // want "missing cases in type switch: *ir.Any (exhaustive)"
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Union, *ir.Enum,
		*ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External:
		return 1
	default:
		return 0
	}
}

func plantLocalTypeSwitch(sum localSum) int {
	switch sum.(type) {
	case *localA:
		return 1
	default:
		return 0
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package typeformat

import "github.com/dexpace/morphic/ir"

// KindsOfValue returns the JSON instance kind value is, and false for a value
// no JSON instance spells: a symbol, bytes, a reference or a constructor. A
// number is an integer where its decimal has no fractional part, whatever its
// spelling, so 1.0 and 1e2 are integers, as JSON Schema Validation 2020-12
// §6.1.1 has them. Any other number is a number with a fraction, an infinity,
// NaN and a literal no Decimal holds among them.
func KindsOfValue(value ir.Value) (JSONInstanceKinds, bool) {
	switch value.Kind {
	case ir.ValueNull:
		return InstanceNull, true
	case ir.ValueBool:
		return InstanceBoolean, true
	case ir.ValueString:
		return InstanceString, true
	case ir.ValueNumber:
		if number, err := value.Number.Decimal(); err == nil && number.IsInt() {
			return InstanceInteger, true
		}
		return InstanceFraction, true
	case ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN:
		return InstanceFraction, true
	case ir.ValueList:
		return InstanceArray, true
	case ir.ValueObject:
		return InstanceObject, true
	case ir.ValueBytes, ir.ValueSymbol, ir.ValueReference, ir.ValueConstructor:
		return 0, false
	default:
		return 0, false
	}
}

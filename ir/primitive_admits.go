// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"strconv"

	"github.com/dexpace/morphic/rfc3339"
)

// Bounds of the fixed-width integers, as the decimal literals inRange compares.
const (
	int8Min   = "-128"
	int8Max   = "127"
	int16Min  = "-32768"
	int16Max  = "32767"
	int32Min  = "-2147483648"
	int32Max  = "2147483647"
	int64Min  = "-9223372036854775808"
	int64Max  = "9223372036854775807"
	uint8Max  = "255"
	uint16Max = "65535"
	uint32Max = "4294967295"
	uint64Max = "18446744073709551615"
)

// The IEEE 754 formats PrimitiveAdmits judges against: decimal128's digit
// budget and exponent range, and the width of each binary float.
const (
	decimal128Digits    = 34
	decimal128MaxMsdExp = 6144
	decimal128MinLowExp = -6176
	float32Bits         = 32
	float64Bits         = 64
)

// PrimitiveAdmits judges whether value is a value of the primitive kind
// primitiveKind, exactly, the one primitive admission check: a bounded read of
// a number rather than a conversion, so an exponent no machine type holds is
// refused, not overflowed. An IEEE 754 kind, a binary float or decimal128,
// admits the infinities and NaN too. It answers unknown for a kind it holds no
// judge of: bytes, whose values an encoding writes, and a kind ir does not
// declare.
//
// A null is not judged here: whether null is a value depends on the
// reference's nullability, not on a kind.
func PrimitiveAdmits(primitiveKind PrimitiveKind, value Value) Admission {
	switch primitiveKind {
	case PrimitiveAny:
		return AdmitsYes
	case PrimitiveBool:
		return admissionOf(value.Kind == ValueBool)
	case PrimitiveString:
		return admissionOf(value.Kind == ValueString)
	case PrimitiveInt8:
		return admissionOf(inRange(value, int8Min, int8Max))
	case PrimitiveInt16:
		return admissionOf(inRange(value, int16Min, int16Max))
	case PrimitiveInt32:
		return admissionOf(inRange(value, int32Min, int32Max))
	case PrimitiveInt64:
		return admissionOf(inRange(value, int64Min, int64Max))
	case PrimitiveUint8:
		return admissionOf(inRange(value, "0", uint8Max))
	case PrimitiveUint16:
		return admissionOf(inRange(value, "0", uint16Max))
	case PrimitiveUint32:
		return admissionOf(inRange(value, "0", uint32Max))
	case PrimitiveUint64:
		return admissionOf(inRange(value, "0", uint64Max))
	case PrimitiveInteger:
		decimal, ok := decimalOf(value)
		return admissionOf(ok && decimal.IsInt())
	case PrimitiveNumber, PrimitiveDecimal:
		_, ok := decimalOf(value)
		return admissionOf(ok)
	case PrimitiveFloat:
		_, ok := decimalOf(value)
		return admissionOf(ok || isNonFinite(value.Kind))
	case PrimitiveDecimal128:
		return admissionOf(admitsDecimal128(value))
	case PrimitiveFloat32:
		return admissionOf(admitsFloat(value, float32Bits))
	case PrimitiveFloat64:
		return admissionOf(admitsFloat(value, float64Bits))
	case PrimitiveDate:
		return admissionOf(value.Kind == ValueString && parses("2006-01-02", value.String))
	case PrimitiveTime:
		return admissionOf(value.Kind == ValueString && rfc3339.Parses(value.String, rfc3339.PartialTime))
	case PrimitiveDatetime:
		return admissionOf(value.Kind == ValueString && rfc3339.Parses(value.String, rfc3339.LocalDateTime))
	case PrimitiveDatetimeOffset:
		return admissionOf(value.Kind == ValueString && rfc3339.Parses(value.String, rfc3339.DateTime))
	case PrimitiveUUID:
		return admissionOf(value.Kind == ValueString && isUUID(value.String))
	case PrimitiveURL:
		return admissionOf(value.Kind == ValueString && isAbsoluteURI(value.String))
	case PrimitiveDuration:
		return admissionOf(value.Kind == ValueString && isDuration(value.String))
	case PrimitiveBytes:
		return AdmitsUnknown
	default:
		return AdmitsUnknown
	}
}

// admissionOf is a judged answer: yes where holds, no otherwise.
func admissionOf(holds bool) Admission {
	if holds {
		return AdmitsYes
	}
	return AdmitsNo
}

// decimalOf reads value as a number, reporting false for any other kind of
// value and for a number no Decimal holds: reading that as zero would admit it
// everywhere.
func decimalOf(value Value) (Decimal, bool) {
	if value.Kind != ValueNumber {
		return Decimal{}, false
	}
	decimal, err := value.Number.Decimal()
	return decimal, err == nil
}

// inRange reports whether value is an integral number from lo to hi inclusive.
// An end that reads as no number admits nothing.
func inRange(value Value, lo, hi BigVal) bool {
	decimal, ok := decimalOf(value)
	low, lowErr := lo.Decimal()
	high, highErr := hi.Decimal()
	return ok && lowErr == nil && highErr == nil && decimal.IsInt() && decimal.Cmp(low) >= 0 && decimal.Cmp(high) <= 0
}

// isNonFinite reports whether a value of kind is an infinity or NaN, which the
// IEEE 754 kinds alone hold (docs/ir/primitives.md#containment).
func isNonFinite(kind ValueKind) bool {
	return kind == ValueInfinity || kind == ValueNegativeInfinity || kind == ValueNaN
}

// admitsDecimal128 reports whether value fits IEEE 754 decimal128: an infinity
// or NaN, or a number of at most 34 significant digits, the leading one no
// higher than 10^6144 and the last no lower than 10^-6176.
func admitsDecimal128(value Value) bool {
	if isNonFinite(value.Kind) {
		return true
	}
	decimal, ok := decimalOf(value)
	if !ok {
		return false
	}
	if decimal.Sign() == 0 {
		return true
	}
	digits := int64(len(decimal.Digits()))
	lowest := decimal.Exponent() - (digits - 1)
	return digits <= decimal128Digits && decimal.Exponent() <= decimal128MaxMsdExp && lowest >= decimal128MinLowExp
}

// admitsFloat reports whether value is an infinity or NaN, or a number that
// rounds to a finite value of a binary float of the given width, which strconv
// settles exactly: rounding is allowed, as OpenAPI floats round, and a
// magnitude at or past the point where round-to-nearest overflows is a range
// error. The float it returns is not kept, so no value passes through one.
func admitsFloat(value Value, bits int) bool {
	if isNonFinite(value.Kind) {
		return true
	}
	decimal, ok := decimalOf(value)
	if !ok {
		return false
	}
	_, err := strconv.ParseFloat(decimal.String(), bits)
	return err == nil
}

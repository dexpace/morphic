// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"math/big"
	"strconv"
)

// maxMultipleDigits bounds the digits the multipleOf arithmetic reads
// (styleguide bounded-everything rule): the significant digits of a value and
// a step between them in [MultipleOfAdmits], and the numerator in lowest terms
// of each step and of their common multiple in a step intersection. Its cost
// grows with the square of them, and no step a document means has this many.
const maxMultipleDigits = 1024

// stepFactorsPerDigit bounds the powers of two and of five in a step's
// coefficient: a number of n decimal digits has fewer than 4n of either.
const stepFactorsPerDigit = 4

// maxStrippedExponent bounds the power of two or of five a step's coefficient
// carries beyond its numerator in lowest terms, as 2^-1500, written
// 5^1500e-1500, carries 5^1500. A common multiple carries no more of either
// than one of its steps, so this bound, like the numerator's, keeps a step
// intersection associative.
const maxStrippedExponent = stepFactorsPerDigit * maxMultipleDigits

// maxStepCoefficientDigits bounds the coefficient a step intersection reads
// before any big-integer arithmetic. A numerator within maxMultipleDigits
// times a power of two or five within maxStrippedExponent has fewer digits, so
// a longer coefficient passes one of those bounds and is refused unread.
const maxStepCoefficientDigits = stepFactorsPerDigit * maxMultipleDigits

// MultipleOfAdmits judges value against a multipleOf of step, exactly: yes
// where value is an integral multiple of step, no where it is not. It answers
// unknown for a step that is not positive, which divides nothing, and for
// literals of more than 1,024 significant digits between them, whose division
// it does not read.
func MultipleOfAdmits(step, value Decimal) Admission {
	if step.Sign() <= 0 || len(value.Digits())+len(step.Digits()) > maxMultipleDigits {
		return AdmitsUnknown
	}
	if isMultipleOf(value, step) {
		return AdmitsYes
	}
	return AdmitsNo
}

// isMultipleOf reports whether decimal is an integral multiple of the positive
// step. Read decimal as vc·10^vl and step as mc·10^ml: the coefficients are the
// digits, and vl and ml the exponents of their last digits.
//
// If vl < ml, decimal is never a multiple, since mc·10^(ml−vl) divides vc only
// if 10 divides vc, and it does not. Otherwise decimal is a multiple iff mc
// divides vc·10^k, with k = min(vl−ml, 4·len(step.Digits())): mc's powers of 2
// and 5 are each below 4 per digit, and the cofactor coprime to 10 is
// unaffected by the shift.
func isMultipleOf(decimal, step Decimal) bool {
	if decimal.Sign() == 0 {
		return true
	}
	shift := lowestExponent(decimal) - lowestExponent(step)
	if shift < 0 {
		return false
	}
	k := min(shift, int64(stepFactorsPerDigit*len(step.Digits())))
	return new(big.Int).Rem(scaled(decimal, k), coefficient(step)).Sign() == 0
}

// stepIntersection returns the step whose multiples are exactly the multiples
// of both x and y, the multipleOf two multipleOf values intersect to: one magnitude
// written twice, whatever its length, or whichever of them is a multiple of
// the other, as written, or else their least common multiple, a number
// neither wrote. It returns false where no step is read: a literal no Decimal
// holds, a step that is not positive, or a step or common multiple stepBound
// refuses, a bound each step an intersection takes in is held to as well, so
// the intersection is associative.
func stepIntersection(x, y BigVal) (BigVal, bool) {
	if x == y {
		return x, true
	}
	a, errA := x.Decimal()
	b, errB := y.Decimal()
	switch {
	case errA != nil || errB != nil:
		return "", false
	case a == b:
		return x, true
	case a.Sign() <= 0 || b.Sign() <= 0 || stepExceedsBound(a) || stepExceedsBound(b):
		return "", false
	case isMultipleOf(a, b):
		return x, true
	case isMultipleOf(b, a):
		return y, true
	}
	lcm, err := NewBigVal(leastCommonMultiple(a, b))
	leastCommonMultipleDecimal, errLeastCommonMultipleDecimal := lcm.Decimal()
	if err != nil || errLeastCommonMultipleDecimal != nil || stepExceedsBound(leastCommonMultipleDecimal) {
		return "", false
	}
	return lcm, true
}

// stepExceedsBound reports whether a step intersection refuses the positive
// decimal unread (stepBound).
func stepExceedsBound(decimal Decimal) bool {
	passes, _ := stepBound(decimal)
	return passes
}

// stepBound reports whether the positive decimal's numerator in lowest terms
// has more than maxMultipleDigits digits, or its coefficient carries a power of
// two or five past maxStrippedExponent beyond it, and the work it took: each
// coefficient digit made an integer and each division by five. A coefficient
// within the numerator's bound needs no division, and one past
// maxStepCoefficientDigits passes unread, so the work is bounded whatever the
// exponent.
func stepBound(decimal Decimal) (exceeds bool, work int) {
	low, digits := lowestExponent(decimal), len(decimal.Digits())
	switch {
	case low >= 0:
		return decimal.Exponent() >= maxMultipleDigits, 0
	case digits <= maxMultipleDigits:
		return false, 0
	case digits > maxStepCoefficientDigits:
		return true, 0
	}
	numerator, work := coefficient(decimal), digits
	twos := min(int64(numerator.TrailingZeroBits()), -low)
	if twos > maxStrippedExponent {
		return true, work
	}
	numerator.Rsh(numerator, uint(twos))
	five, quotient, remainder := big.NewInt(5), new(big.Int), new(big.Int)
	fives := int64(0)
	for ; fives < min(-low, maxStrippedExponent+1); fives++ {
		quotient.QuoRem(numerator, five, remainder)
		work++
		if remainder.Sign() != 0 {
			break
		}
		numerator.Set(quotient)
	}
	if fives > maxStrippedExponent {
		return true, work
	}
	return len(numerator.String()) > maxMultipleDigits, work
}

// leastCommonMultiple spells the least common multiple of two positive numbers.
// Read each as a coefficient and the exponent of its last digit, and count both
// in units of the lower exponent: a's coefficient grows by 10^shift. Past the
// powers of 2 and 5 in b's coefficient, fewer than 4 per digit, a further power
// of ten only scales the result, so k of them are multiplied out and the other
// shift-k stay in the exponent, which keeps a wide shift from being built.
func leastCommonMultiple(a, b Decimal) string {
	if lowestExponent(a) < lowestExponent(b) {
		a, b = b, a
	}
	shift := lowestExponent(a) - lowestExponent(b)
	k := min(shift, int64(stepFactorsPerDigit*len(b.Digits())))
	x, y := scaled(a, k), coefficient(b)
	gcd := new(big.Int).GCD(nil, nil, x, y)
	lcm := x.Mul(x.Quo(x, gcd), y).String()
	if exp := lowestExponent(a) - k; exp != 0 {
		lcm += "e" + strconv.FormatInt(exp, 10)
	}
	return lcm
}

// scaled returns decimal's coefficient times 10^k.
func scaled(decimal Decimal, k int64) *big.Int {
	scaled := coefficient(decimal)
	return scaled.Mul(scaled, new(big.Int).Exp(big.NewInt(10), big.NewInt(k), nil))
}

// coefficient returns decimal's significant digits as an integer.
func coefficient(decimal Decimal) *big.Int {
	parsed, _ := new(big.Int).SetString(decimal.Digits(), 10) // Digits is a digit run, by Decimal's invariant
	return parsed
}

// lowestExponent returns the power of ten decimal's last significant digit
// carries. decimal is not zero, and the result stays inside int64 because
// Decimal bounds the leading digit's exponent by MaxDecimalExp.
func lowestExponent(decimal Decimal) int64 {
	return decimal.Exponent() - int64(len(decimal.Digits())) + 1
}

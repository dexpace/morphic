// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// ConstraintsAdmitNoValue reports whether constraints, read alone, admit no
// value of kind (docs/ir/constraints.md#constraints): a number where the
// tighter lower end, of Min and ExclusiveMin, lies above the tighter upper
// end, of Max and ExclusiveMax, or meets it where either is exclusive; a
// string, symbol or bytes where MinLength passes MaxLength; a list where
// MinItems passes MaxItems; an object where MinProperties passes MaxProperties.
// A bound no Decimal holds is passed over, and no other kind is judged. An
// exclusive pair with no integer between, and a MultipleOf with no multiple in
// range, are not judged: Decimal compares and does no arithmetic.
func ConstraintsAdmitNoValue(constraints *Constraints, kind ValueKind) bool {
	if constraints == nil {
		return false
	}
	switch {
	case kind == ValueNumber:
		return numberRangeEmpty(constraints)
	case ConstraintKeywordMinLength.Binds(kind):
		return countsCross(constraints.MinLength, constraints.MaxLength)
	case ConstraintKeywordMinItems.Binds(kind):
		return countsCross(constraints.MinItems, constraints.MaxItems)
	case ConstraintKeywordMinProperties.Binds(kind):
		return countsCross(constraints.MinProperties, constraints.MaxProperties)
	default:
		return false
	}
}

// numberRangeEmpty reports whether the numeric ends constraints set leave no
// number between them (ConstraintsAdmitNoValue).
func numberRangeEmpty(constraints *Constraints) bool {
	low, lowSet, lowExclusive := tighterEnd(constraints.Min, constraints.ExclusiveMin, 1)
	high, highSet, highExclusive := tighterEnd(constraints.Max, constraints.ExclusiveMax, -1)
	if !lowSet || !highSet {
		return false
	}
	order := low.Cmp(high)
	return order > 0 || order == 0 && (lowExclusive || highExclusive)
}

// tighterEnd returns, of inclusive and exclusive, two ends of one side, the
// one admitting fewer numbers, whether either is set, and whether that one is
// exclusive: the greater of two lower ends, where toward is 1, and the lesser
// of two upper ends, where it is -1, the exclusive of two equal ends. An end
// no Decimal holds is passed over.
func tighterEnd(inclusive, exclusive *BigVal, toward int) (Decimal, bool, bool) {
	var end Decimal
	set, endExclusive := false, false
	for _, side := range [...]struct {
		bound     *BigVal
		exclusive bool
	}{{inclusive, false}, {exclusive, true}} {
		if side.bound == nil {
			continue
		}
		decimal, err := side.bound.Decimal()
		if err != nil {
			continue
		}
		order := decimal.Cmp(end) * toward
		if !set || order > 0 || order == 0 && side.exclusive {
			end, set, endExclusive = decimal, true, side.exclusive
		}
	}
	return end, set, endExclusive
}

// countsCross reports whether a minimum and a maximum count are both set and
// no count lies between them.
func countsCross(minimum, maximum *int64) bool {
	return minimum != nil && maximum != nil && *minimum > *maximum
}

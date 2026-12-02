// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// ConstraintsAdmitNoValue reports whether constraints, read alone, admit no
// value of kind (docs/ir/constraints.md#constraints): numeric ends that cross,
// or meet where either is exclusive, or a minimum count past its maximum. A
// bound no Decimal holds is passed over. An exclusive pair with no integer
// between, and a MultipleOf with no multiple in range, are not judged: Decimal
// compares and does no arithmetic.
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
// exclusive. toward is 1 for a lower side and -1 for an upper one; of two
// equal ends the exclusive one is tighter. An end no Decimal holds is passed
// over.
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

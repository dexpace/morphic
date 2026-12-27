// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// ConstraintsUnsatisfiable reports whether constraints, read alone, admit no
// value of kind (docs/ir/constraints.md#constraints): numeric ends that cross,
// or meet where either is exclusive, or a minimum count past its maximum. A
// bound no Decimal holds is passed over. An exclusive pair with no integer
// between, and a MultipleOf with no multiple in range, are not judged: Decimal
// compares and does no arithmetic.
func ConstraintsUnsatisfiable(constraints *Constraints, kind ValueKind) bool {
	if constraints == nil {
		return false
	}
	switch {
	case kind == ValueNumber:
		return numberRangeEmpty(constraints)
	case ConstraintKeywordMinLength.AppliesTo(kind):
		return countsCross(constraints.MinLength, constraints.MaxLength)
	case ConstraintKeywordMinItems.AppliesTo(kind):
		return countsCross(constraints.MinItems, constraints.MaxItems)
	case ConstraintKeywordMinProperties.AppliesTo(kind):
		return countsCross(constraints.MinProperties, constraints.MaxProperties)
	default:
		return false
	}
}

// numberRangeEmpty reports whether the numeric ends constraints set leave no
// number between them (ConstraintsUnsatisfiable).
func numberRangeEmpty(constraints *Constraints) bool {
	low, lowSet := tighterEnd(constraints.Min, constraints.ExclusiveMin, lowerSide)
	high, highSet := tighterEnd(constraints.Max, constraints.ExclusiveMax, upperSide)
	if !lowSet || !highSet {
		return false
	}
	order := low.value.Cmp(high.value)
	return order > 0 || order == 0 && (low.exclusive || high.exclusive)
}

// rangeSide is the side of a numeric range an end bounds. Its zero value names
// none.
type rangeSide uint8

// The sides of a numeric range.
const (
	// lowerSide is the side Min and ExclusiveMin bound.
	lowerSide rangeSide = iota + 1
	// upperSide is the side Max and ExclusiveMax bound.
	upperSide
)

// rangeEnd is one end of a numeric range: its value, and whether the range
// leaves that value out.
type rangeEnd struct {
	value     Decimal
	exclusive bool
}

// tighterEnd returns, of inclusive and exclusive, two ends of side, the one
// admitting fewer numbers, and false where neither is set. Of two equal ends
// the exclusive one is tighter. An end no Decimal holds is passed over.
func tighterEnd(inclusive, exclusive *DecimalLiteral, side rangeSide) (rangeEnd, bool) {
	var end rangeEnd
	set := false
	for _, candidate := range [...]struct {
		bound     *DecimalLiteral
		exclusive bool
	}{{inclusive, false}, {exclusive, true}} {
		if candidate.bound == nil {
			continue
		}
		decimal, err := candidate.bound.Decimal()
		if err != nil {
			continue
		}
		order := decimal.Cmp(end.value)
		if side == upperSide {
			order = -order
		}
		if !set || order > 0 || order == 0 && candidate.exclusive {
			end, set = rangeEnd{value: decimal, exclusive: candidate.exclusive}, true
		}
	}
	return end, set
}

// countsCross reports whether a minimum and a maximum count are both set and
// no count lies between them.
func countsCross(minimum, maximum *int64) bool {
	return minimum != nil && maximum != nil && *minimum > *maximum
}

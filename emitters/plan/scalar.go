// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"cmp"
	"fmt"

	"github.com/dexpace/morphic/ir"
)

// codeScalarBoundUnjoined reports a scalar whose MultipleOf or Pattern differs
// from one its Base chain states further on. Two moduli join only at their
// least common multiple, which ir.Decimal does no arithmetic to find, and two
// patterns at no single ECMA-262 pattern, so [ScalarChain.Constraints] keeps
// the nearer and drops the other.
const codeScalarBoundUnjoined = "emitters/plan/scalar-bound-unjoined"

// tightening is the direction a bound admits fewer values in, as the sign
// a comparison of the tighter with the looser returns.
type tightening int

// The two directions a bound tightens in.
const (
	// greatest tightens a floor, which admits fewer values as it rises.
	greatest tightening = 1
	// least tightens a ceiling, which admits fewer values as it falls.
	least tightening = -1
)

// ScalarChain is a scalar's Base chain walked to its root
// (docs/emitters/plan/types.md#a-scalars-chain).
type ScalarChain struct {
	// Constraints are those of every scalar on the chain, the scalar itself
	// first, joined, each bound compared by ir.Decimal; Root's own are not
	// among them. nil = no scalar on the chain states any. It is the
	// document's own where exactly one scalar states them, and the plan's own
	// where several do. A MultipleOf or Pattern differing from one further on
	// keeps the nearer, and the plan reports
	// emitters/plan/scalar-bound-unjoined.
	Constraints *ir.Constraints `json:"constraints,omitzero"`
	// Encoding is the first a scalar on the chain declares, walking from the
	// scalar itself, held whole as the document's own. nil = none does, and
	// Root's applies.
	Encoding *ir.Encoding `json:"encoding,omitzero"`
	// Root is the first type along the chain that is not a scalar, as the IR
	// names it: a primitive, or what an alias stands over. "" = the chain ends
	// at a scalar with no Base (opaque), at a type the registry does not hold,
	// or by returning to a scalar it passed; never a missing type.
	Root ir.TypeID `json:"root,omitempty"`
}

// unjoinedBound is a constraint a join kept the nearer value of, dropping the
// one further along the chain: keyword is its JSON Schema name.
type unjoinedBound struct {
	keyword, kept, dropped string
}

// ownChain returns what scalar itself states of its chain: its own
// constraints and encoding, and no root.
func ownChain(scalar *ir.Scalar) ScalarChain {
	return ScalarChain{Constraints: scalar.Constraints, Encoding: scalar.Encoding}
}

// joinChain returns the chain of a scalar stating near over a chain holding
// far: their constraints joined, the nearer encoding, and far's root. The
// zero ScalarChain joins as nothing on either side.
func joinChain(near, far ScalarChain) (ScalarChain, []unjoinedBound) {
	constraints, unjoined := joinConstraints(near.Constraints, far.Constraints)
	return ScalarChain{
		Constraints: constraints,
		Encoding:    cmp.Or(near.Encoding, far.Encoding),
		Root:        far.Root,
	}, unjoined
}

// joinConstraints conjoins near, a nearer scalar's, with far, and lists each
// MultipleOf or Pattern it kept near's of over a different far one. Either
// nil returns the other unchanged; otherwise the result is a struct of its
// own, aliasing no field of either. It is not pass's conjunction, which folds
// each side to one end and keeps no ir.Constraints.
func joinConstraints(near, far *ir.Constraints) (*ir.Constraints, []unjoinedBound) {
	if near == nil {
		return far, nil
	}
	if far == nil {
		return near, nil
	}
	joined := &ir.Constraints{
		Min:           copyOf(tighterBound(near.Min, far.Min, greatest)),
		ExclusiveMin:  copyOf(tighterBound(near.ExclusiveMin, far.ExclusiveMin, greatest)),
		Max:           copyOf(tighterBound(near.Max, far.Max, least)),
		ExclusiveMax:  copyOf(tighterBound(near.ExclusiveMax, far.ExclusiveMax, least)),
		Precision:     copyOf(tighterCount(near.Precision, far.Precision, least)),
		Scale:         copyOf(tighterCount(near.Scale, far.Scale, least)),
		MinLength:     copyOf(tighterCount(near.MinLength, far.MinLength, greatest)),
		MaxLength:     copyOf(tighterCount(near.MaxLength, far.MaxLength, least)),
		MinItems:      copyOf(tighterCount(near.MinItems, far.MinItems, greatest)),
		MaxItems:      copyOf(tighterCount(near.MaxItems, far.MaxItems, least)),
		UniqueItems:   near.UniqueItems || far.UniqueItems,
		MinProperties: copyOf(tighterCount(near.MinProperties, far.MinProperties, greatest)),
		MaxProperties: copyOf(tighterCount(near.MaxProperties, far.MaxProperties, least)),
	}
	multipleOf, unjoined := joinMultipleOf(near.MultipleOf, far.MultipleOf)
	joined.MultipleOf = copyOf(multipleOf)
	var unjoinedPattern []unjoinedBound
	joined.Pattern, joined.PatternMessage, unjoinedPattern = joinPattern(near, far)
	return joined, append(unjoined, unjoinedPattern...)
}

// tighterBound returns the tighter of near and far, the bound tightening as
// direction says, near on a tie. A bound that does not parse is passed over,
// as pass's are, since irverify reports it; near is kept where neither parses.
func tighterBound(near, far *ir.BigVal, direction tightening) *ir.BigVal {
	if near == nil || far == nil {
		return cmp.Or(near, far)
	}
	nearValue, nearErr := near.Decimal()
	farValue, farErr := far.Decimal()
	if farErr == nil && (nearErr != nil || tightening(farValue.Cmp(nearValue)) == direction) {
		return far
	}
	return near
}

// tighterCount returns the tighter of two counts, either of which may be
// unset, the count tightening as direction says, near on a tie.
func tighterCount(near, far *int64, direction tightening) *int64 {
	if near == nil || far == nil {
		return cmp.Or(near, far)
	}
	if tightening(cmp.Compare(*far, *near)) == direction {
		return far
	}
	return near
}

// joinMultipleOf returns near where far is unset, equal to it by ir.Decimal or
// does not parse, and far where near alone is unset or does not parse. Where
// the two differ it keeps near and lists far as dropped.
func joinMultipleOf(near, far *ir.BigVal) (*ir.BigVal, []unjoinedBound) {
	if near == nil || far == nil {
		return cmp.Or(near, far), nil
	}
	nearValue, nearErr := near.Decimal()
	farValue, farErr := far.Decimal()
	switch {
	case nearErr != nil && farErr == nil:
		return far, nil
	case nearErr != nil || farErr != nil || nearValue.Cmp(farValue) == 0:
		return near, nil
	default:
		return near, []unjoinedBound{{keyword: "multipleOf", kept: string(*near), dropped: string(*far)}}
	}
}

// joinPattern returns the Pattern of the nearer of near and far to state one,
// with that one's PatternMessage, which describes it, or far's where the two
// state one pattern and near no message. Where neither states a pattern, the
// message is the nearer's to state one. A far pattern differing from near's is
// listed as dropped.
func joinPattern(near, far *ir.Constraints) (pattern, message string, unjoined []unjoinedBound) {
	switch {
	case near.Pattern == "" && far.Pattern == "":
		return "", cmp.Or(near.PatternMessage, far.PatternMessage), nil
	case near.Pattern == "":
		return far.Pattern, far.PatternMessage, nil
	case far.Pattern == near.Pattern:
		return near.Pattern, cmp.Or(near.PatternMessage, far.PatternMessage), nil
	case far.Pattern != "":
		unjoined = []unjoinedBound{{keyword: "pattern", kept: near.Pattern, dropped: far.Pattern}}
	default:
		// far states no pattern.
	}
	return near.Pattern, near.PatternMessage, unjoined
}

// copyOf returns a pointer to a copy of what value points at, nil for nil, so
// a joined struct aliases no field of the document.
func copyOf[T any](value *T) *T {
	if value == nil {
		return nil
	}
	held := *value
	return &held
}

// scalarBoundUnjoined reports that scalar kept its own bound over the one
// unjoined names further along its chain, which the plan dropped.
func scalarBoundUnjoined(scalar *ir.Scalar, unjoined unjoinedBound) ir.Diagnostic {
	return ir.NewDiagnostic(ir.SeverityWarning, codeScalarBoundUnjoined,
		fmt.Sprintf("the scalar %s states the %s %q and its base chain %q further on, and one constraint holds "+
			"one %s, so the plan keeps the nearer and drops %q", scalar.ID, unjoined.keyword, unjoined.kept,
			unjoined.dropped, unjoined.keyword, unjoined.dropped),
		scalar.Provenance)
}

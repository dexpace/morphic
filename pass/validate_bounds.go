// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"fmt"

	"github.com/dexpace/morphic/ir"
)

// shape is the kind of value a position's type holds, as far as the checks of a
// value need to tell: what a bound applies to and what a value must be.
type shape uint8

const (
	// shapeNotChecked is a type the checks read no further: an enum, a literal,
	// a union, an external type, a scalar with no base, and one nothing
	// declares.
	shapeNotChecked shape = iota
	shapeNumber
	shapeInteger
	shapeText
	shapeBytes
	shapeBoolean
	shapeList
	shapeObject
	shapeAnything
)

// primitiveShape is the shape of a primitive of kind primitiveKind. Every kind
// has one: TestPrimitiveShapes_EveryPrimitiveKindHasARow holds the cases to the
// kinds ir declares.
func primitiveShape(primitiveKind ir.PrimitiveKind) shape {
	switch primitiveKind {
	case ir.PrimitiveFloat32, ir.PrimitiveFloat64, ir.PrimitiveFloat, ir.PrimitiveNumber, ir.PrimitiveDecimal, ir.PrimitiveDecimal128:
		return shapeNumber
	case ir.PrimitiveInt8, ir.PrimitiveInt16, ir.PrimitiveInt32, ir.PrimitiveInt64,
		ir.PrimitiveUint8, ir.PrimitiveUint16, ir.PrimitiveUint32, ir.PrimitiveUint64, ir.PrimitiveInteger:
		return shapeInteger
	case ir.PrimitiveString, ir.PrimitiveDate, ir.PrimitiveTime, ir.PrimitiveDatetime, ir.PrimitiveDatetimeOffset,
		ir.PrimitiveDuration, ir.PrimitiveURL, ir.PrimitiveUUID:
		return shapeText
	case ir.PrimitiveBytes:
		return shapeBytes
	case ir.PrimitiveBool:
		return shapeBoolean
	case ir.PrimitiveAny:
		return shapeAnything
	default:
		return shapeNotChecked
	}
}

// bounds is what one set of bounds holds a value to, the set every set the
// value is held to meets in (boundSets.bounds). The numeric ends are held as
// numbers and as written, for a message to quote; the counts and the step
// point at the set's own fields, so holding them allocates nothing.
type bounds struct {
	lo, hi                       ir.Decimal
	loText, hiText               ir.BigVal
	loSet, hiSet                 bool
	loOpen, hiOpen               bool
	minLen, maxLen               *int64
	minItems, maxItems           *int64
	minProperties, maxProperties *int64
	step                         *ir.BigVal
}

// boundsOf reads the bounds constraints declares, a nil set declaring none:
// of a bound and its exclusive form, the tighter. A numeric bound that does
// not parse is passed over: irverify reports it.
func boundsOf(constraints *ir.Constraints) bounds {
	var b bounds
	if constraints == nil {
		return b
	}
	b.raise(constraints.Min, false)
	b.raise(constraints.ExclusiveMin, true)
	b.lower(constraints.Max, false)
	b.lower(constraints.ExclusiveMax, true)
	b.minLen, b.maxLen = constraints.MinLength, constraints.MaxLength
	b.minItems, b.maxItems = constraints.MinItems, constraints.MaxItems
	b.minProperties, b.maxProperties = constraints.MinProperties, constraints.MaxProperties
	b.step = constraints.MultipleOf
	return b
}

// raise takes bigVal as the lower end where it is greater than the one held, or
// equal to it and exclusive.
func (b *bounds) raise(bigVal *ir.BigVal, open bool) {
	if bigVal == nil {
		return
	}
	decimal, err := bigVal.Decimal()
	if err != nil {
		return
	}
	if c := decimal.Cmp(b.lo); !b.loSet || c > 0 || (c == 0 && open) {
		b.lo, b.loText, b.loSet, b.loOpen = decimal, *bigVal, true, open
	}
}

// lower takes bigVal as the upper end where it is less than the one held, or
// equal to it and exclusive.
func (b *bounds) lower(bigVal *ir.BigVal, open bool) {
	if bigVal == nil {
		return
	}
	decimal, err := bigVal.Decimal()
	if err != nil {
		return
	}
	if c := decimal.Cmp(b.hi); !b.hiSet || c < 0 || (c == 0 && open) {
		b.hi, b.hiText, b.hiSet, b.hiOpen = decimal, *bigVal, true, open
	}
}

// empty reports whether the bounds b holds admit no value of shape shapeValue.
// A bound that does not apply to shapeValue is not judged.
func (b *bounds) empty(shapeValue shape) bool {
	switch shapeValue {
	case shapeNumber, shapeInteger:
		if !b.loSet || !b.hiSet {
			return false
		}
		c := b.lo.Cmp(b.hi)
		return c > 0 || (c == 0 && (b.loOpen || b.hiOpen))
	case shapeText, shapeBytes:
		return crossed(b.minLen, b.maxLen)
	case shapeList:
		return crossed(b.minItems, b.maxItems)
	case shapeObject:
		return crossed(b.minProperties, b.maxProperties)
	default:
		return false
	}
}

// crossed reports whether the minimum and maximum are both set and no count
// lies between them.
func crossed(minimum, maximum *int64) bool {
	return minimum != nil && maximum != nil && *minimum > *maximum
}

// describe says which values b admits none of, for a shape shapeValue that
// b.empty holds.
func (b *bounds) describe(shapeValue shape) string {
	switch shapeValue {
	case shapeText:
		return fmt.Sprintf("bounds admit no string: none has at least %d characters and at most %d", *b.minLen, *b.maxLen)
	case shapeBytes:
		return fmt.Sprintf("bounds admit no bytes: none has at least %d bytes and at most %d", *b.minLen, *b.maxLen)
	case shapeList:
		return fmt.Sprintf("bounds admit no list: none has at least %d items and at most %d", *b.minItems, *b.maxItems)
	case shapeObject:
		return fmt.Sprintf("bounds admit no object: none has at least %d members and at most %d", *b.minProperties, *b.maxProperties)
	default:
		lo, hi := "at least", "at most"
		if b.loOpen {
			lo = "above"
		}
		if b.hiOpen {
			hi = "below"
		}
		return fmt.Sprintf("bounds admit no number: none is %s %s and %s %s", lo, b.loText, hi, b.hiText)
	}
}

// unsatisfiable returns what own, the bounds declared at a position or a type,
// leaves no value of, or "" when it leaves one. The position's chain is the
// alias scalars its type reaches, read from target, or the shape self where it
// has none of its own (a list, a tuple, a model, a map). It is told where the
// contradiction completes: the chain alone already admitting no value is the
// type that holds the first part's to tell, so it is left to it.
func (chains *aliasChains) unsatisfiable(own *ir.Constraints, target ir.TypeID, self shape) string {
	if own == nil {
		return ""
	}
	var chain boundSets
	shapeValue := self
	if shapeValue == shapeNotChecked {
		shapeValue, _, _, chain = chains.settle(target)
	}
	if alone := chain.bounds(); alone.empty(shapeValue) {
		return ""
	}
	b := chain.then(boundSetsOf(own)).bounds()
	if !b.empty(shapeValue) {
		return ""
	}
	return b.describe(shapeValue)
}

// checkBounds reports each position and type whose bounds, together with those
// of the alias scalars its reference reaches, admit no value of the kind they
// apply to (pass/bounds-admit-no-value, docs/ir/constraints.md). It does not
// judge an exclusive pair with no integer between, nor a multiple none of the
// range holds: ir.Decimal compares and does no arithmetic.
func checkBounds(doc *ir.Document, chains *aliasChains, live []ir.TypeID) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for _, id := range live {
		td := doc.Types[id]
		if why := chains.typeUnsatisfiable(td); why != "" {
			diags = append(diags, diagAt("pass/bounds-admit-no-value", why,
				string(id), td.Common().Provenance))
		}
	}
	var keys []ir.PropertyID
	eachPosition(doc, live, &keys, func(positionValue *position) {
		if why := chains.unsatisfiable(positionValue.own, positionValue.typ.Target, shapeNotChecked); why != "" {
			diags = append(diags, diagAt("pass/bounds-admit-no-value", why, positionValue.node, positionValue.from))
		}
	})
	return diags
}

// typeUnsatisfiable is unsatisfiable for the bounds td declares itself: read
// with the chain typeBounds names, or, for a union, kind by kind
// (unionUnsatisfiable).
func (chains *aliasChains) typeUnsatisfiable(td ir.TypeDef) string {
	if union, isUnion := td.(*ir.Union); isUnion {
		return unionUnsatisfiable(union.Constraints)
	}
	own, target, self := typeBounds(td)
	return chains.unsatisfiable(own, target, self)
}

// unionShapes are the shapes a union's own bounds are judged for, one per kind
// of value a bound applies to: each bounds the values of its kind whichever
// variant holds one (docs/ir/unions.md#bounds-beside-a-union).
var unionShapes = [...]shape{shapeNumber, shapeText, shapeList, shapeObject}

// unionUnsatisfiable returns what own, a union's bounds, which no alias chain
// joins, leave no value of, for the first kind in unionShapes they admit none
// of, or "" where they admit a value of each kind.
func unionUnsatisfiable(own *ir.Constraints) string {
	if own == nil {
		return ""
	}
	b := boundsOf(own)
	for _, shape := range unionShapes {
		if b.empty(shape) {
			return b.describe(shape)
		}
	}
	return ""
}

// typeBounds returns the bounds td declares, and the chain they are read with:
// the base of a scalar, or the shape of a list, tuple, model or map, whose
// bounds apply to it alone.
func typeBounds(td ir.TypeDef) (*ir.Constraints, ir.TypeID, shape) {
	switch t := td.(type) {
	case *ir.Scalar:
		if t.Base != nil {
			return t.Constraints, t.Base.Target, shapeNotChecked
		}
	case *ir.List:
		return t.Constraints, "", shapeList
	case *ir.Tuple:
		return t.Constraints, "", shapeList
	case *ir.Model:
		return t.Constraints, "", shapeObject
	case *ir.MapT:
		return t.Constraints, "", shapeObject
	default:
		// no other type declares bounds a value is read against with a chain;
		// a union's are judged kind by kind (typeUnsatisfiable)
	}
	return nil, "", shapeNotChecked
}

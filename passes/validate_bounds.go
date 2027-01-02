// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

import (
	"fmt"

	"github.com/dexpace/morphic/ir"
)

// shape is the kind of value a position's type holds, as far as the checks of a
// value need to tell: what a bound applies to and what a value must be.
type shape uint8

const (
	// shapeNotChecked is a type the checks read no further: an enum, whose
	// values enumRefusal judges, a literal, a union, an external type, a scalar
	// with no base, and one nothing declares.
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

// bounds is what one set of bounds holds a value to, the intersection of every
// set the value is held to (boundSets.bounds), read off source. The numeric
// ends are held as numbers and as written, for a message to quote; the counts
// and the step point at the set's own fields, so holding them allocates
// nothing.
type bounds struct {
	source                       *ir.Constraints
	lo, hi                       ir.Decimal
	loText, hiText               ir.DecimalLiteral
	loSet, hiSet                 bool
	loExclusive, hiExclusive     bool
	minLen, maxLen               *int64
	minItems, maxItems           *int64
	minProperties, maxProperties *int64
	step                         *ir.DecimalLiteral
}

// boundsOf reads the bounds constraints declares, a nil set declaring none:
// of a bound and its exclusive form, the tighter. A numeric bound that does
// not parse is passed over: irverify reports it.
func boundsOf(constraints *ir.Constraints) bounds {
	read := bounds{source: constraints}
	if constraints == nil {
		return read
	}
	read.raise(constraints.Min, false)
	read.raise(constraints.ExclusiveMin, true)
	read.lower(constraints.Max, false)
	read.lower(constraints.ExclusiveMax, true)
	read.minLen, read.maxLen = constraints.MinLength, constraints.MaxLength
	read.minItems, read.maxItems = constraints.MinItems, constraints.MaxItems
	read.minProperties, read.maxProperties = constraints.MinProperties, constraints.MaxProperties
	read.step = constraints.MultipleOf
	return read
}

// raise takes decimalLiteral as the lower end where it is greater than the one held, or
// equal to it and exclusive.
func (b *bounds) raise(decimalLiteral *ir.DecimalLiteral, exclusive bool) {
	if decimalLiteral == nil {
		return
	}
	decimal, err := decimalLiteral.Decimal()
	if err != nil {
		return
	}
	if order := decimal.Cmp(b.lo); !b.loSet || order > 0 || (order == 0 && exclusive) {
		b.lo, b.loText, b.loSet, b.loExclusive = decimal, *decimalLiteral, true, exclusive
	}
}

// lower takes decimalLiteral as the upper end where it is less than the one held, or
// equal to it and exclusive.
func (b *bounds) lower(decimalLiteral *ir.DecimalLiteral, exclusive bool) {
	if decimalLiteral == nil {
		return
	}
	decimal, err := decimalLiteral.Decimal()
	if err != nil {
		return
	}
	if order := decimal.Cmp(b.hi); !b.hiSet || order < 0 || (order == 0 && exclusive) {
		b.hi, b.hiText, b.hiSet, b.hiExclusive = decimal, *decimalLiteral, true, exclusive
	}
}

// empty reports whether the bounds b holds admit no value of the given shape,
// as ir reads them (ir.ConstraintsUnsatisfiable).
func (b *bounds) empty(shape shape) bool {
	return ir.ConstraintsUnsatisfiable(b.source, shapeKind(shape))
}

// shapeKind is the kind of value a type of the given shape holds, of those
// bounds are written for, and none for any other shape.
func shapeKind(shape shape) ir.ValueKind {
	switch shape {
	case shapeNumber, shapeInteger:
		return ir.ValueNumber
	case shapeText:
		return ir.ValueString
	case shapeBytes:
		return ir.ValueBytes
	case shapeList:
		return ir.ValueList
	case shapeObject:
		return ir.ValueObject
	default:
		return ""
	}
}

// describe says which values b admits none of, for a shape that b.empty
// holds.
func (b *bounds) describe(shape shape) string {
	switch shape {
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
		if b.loExclusive {
			lo = "above"
		}
		if b.hiExclusive {
			hi = "below"
		}
		return fmt.Sprintf("bounds admit no number: none is %s %s and %s %s", lo, b.loText, hi, b.hiText)
	}
}

// boundsCheck checks a document's declared bounds and composed member counts
// using the run's alias-chain memo and member-count reader.
type boundsCheck struct {
	types  ir.TypeRegistry
	chains *aliasChains
	counts memberCountReader
}

// unsatisfiable returns what own, the bounds declared at a position or a type,
// leaves no value of, or "" when it leaves one. The position's chain is the
// alias scalars its type follows, read from target, or the shape self where it
// has none of its own (a list, a tuple, a model, a map). It is told where the
// contradiction completes: the chain alone already admitting no value is the
// type that holds the first part's to tell, so it is left to it.
func (check boundsCheck) unsatisfiable(own *ir.Constraints, target ir.TypeID, self shape) string {
	if own == nil {
		return ""
	}
	var chain boundSets
	valueShape := self
	if valueShape == shapeNotChecked {
		reading := check.chains.settle(target)
		valueShape, chain = reading.shape, reading.bounds
	}
	if alone := chain.bounds(); alone.empty(valueShape) {
		return ""
	}
	held := chain.then(boundSetsOf(own)).bounds()
	if !held.empty(valueShape) {
		return ""
	}
	return held.describe(valueShape)
}

// checkBounds reports each position and type whose bounds, together with those
// of the alias scalars its reference follows, admit no value of the kind they
// apply to, and each cycle of models composing one another whose member counts
// admit no object (pass/unsatisfiable-bounds, docs/ir/constraints.md). It
// does not judge an exclusive pair with no integer between, nor a multiple
// none of the range holds: ir.Decimal compares and does no arithmetic.
func checkBounds(doc *ir.Document, chains *aliasChains, live []ir.TypeID) []ir.Diagnostic {
	check := boundsCheck{types: doc.Types, chains: chains, counts: chains.counts}
	var diags []ir.Diagnostic
	for _, id := range live {
		typeDef := doc.Types[id]
		if why := check.typeUnsatisfiable(id, typeDef); why != "" {
			diags = append(diags, diagAt(CodeUnsatisfiableBounds, why,
				string(id), typeDef.Common().Provenance))
		}
	}
	diags = append(diags, check.crossedCompositionCycles(live)...)
	eachPosition(doc, live, func(position *position) bool {
		if why := check.unsatisfiable(position.own, position.typ.Target, shapeNotChecked); why != "" {
			diags = append(diags, diagAt(CodeUnsatisfiableBounds, why, position.node, position.from))
		}
		return true
	})
	return diags
}

// typeUnsatisfiable is unsatisfiable for the bounds typeDef, the type id
// names, declares itself: read with the chain typeBounds names, for a union
// kind by kind (unionUnsatisfiable), and for a model across its composition
// (modelUnsatisfiable).
func (check boundsCheck) typeUnsatisfiable(id ir.TypeID, typeDef ir.TypeDef) string {
	switch node := typeDef.(type) {
	case *ir.Union:
		return unionUnsatisfiable(node.Constraints)
	case *ir.Model:
		return check.modelUnsatisfiable(id, node)
	case *ir.Primitive, *ir.Scalar, *ir.Enum, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	own, target, self := typeBounds(typeDef)
	return check.unsatisfiable(own, target, self)
}

// modelUnsatisfiable returns what the member counts an instance of model, the
// type id names, intersects to leave no object of, or "" where they leave one,
// or where a model it composes, read through alias scalars, already leaves
// none, which that model tells, as a chain's first part is left to the type
// holding it.
func (check boundsCheck) modelUnsatisfiable(id ir.TypeID, model *ir.Model) string {
	held := boundsOf(check.counts.of(id, model))
	if !held.empty(shapeObject) {
		return ""
	}
	for _, part := range ir.ComposedOf(model) {
		composed := boundsOf(check.partCounts(part))
		if composed.empty(shapeObject) {
			return ""
		}
	}
	return held.describe(shapeObject)
}

// partCounts returns the member counts an instance of the model or map part
// names, through alias scalars, intersects to, nil where it names neither.
func (check boundsCheck) partCounts(part ir.TypeID) *ir.Constraints {
	reading := check.chains.settle(part)
	switch reading.end.(type) {
	case *ir.Model, *ir.Map:
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
		return nil
	default:
		return nil
	}
	held := reading.bounds.bounds()
	return &ir.Constraints{MinProperties: held.minProperties, MaxProperties: held.maxProperties}
}

// unionShapes are the shapes a union's own bounds are judged for, one per kind
// of value a bound applies to: each bounds the values of its kind whichever
// variant holds one (docs/ir/unions.md#bounds-beside-a-union).
var unionShapes = [...]shape{shapeNumber, shapeText, shapeList, shapeObject}

// unionUnsatisfiable returns what own, a union's bounds, which no alias chain
// intersects with, leave no value of, for the first kind in unionShapes they
// admit none of, or "" where they admit a value of each kind.
func unionUnsatisfiable(own *ir.Constraints) string {
	if own == nil {
		return ""
	}
	held := boundsOf(own)
	for _, valueShape := range unionShapes {
		if held.empty(valueShape) {
			return held.describe(valueShape)
		}
	}
	return ""
}

// typeBounds returns the bounds typeDef declares, and the chain they are read
// with: the base of a scalar, or the shape of a list, tuple, map or enum,
// whose bounds apply to it alone, an enum's to the values its ValueType holds.
func typeBounds(typeDef ir.TypeDef) (*ir.Constraints, ir.TypeID, shape) {
	switch node := typeDef.(type) {
	case *ir.Scalar:
		if node.Base != nil {
			return node.Constraints, node.Base.Target, shapeNotChecked
		}
	case *ir.List:
		return node.Constraints, "", shapeList
	case *ir.Tuple:
		return node.Constraints, "", shapeList
	case *ir.Map:
		return node.Constraints, "", shapeObject
	case *ir.Enum:
		return node.Constraints, "", primitiveShape(node.ValueType)
	case *ir.Primitive, *ir.Model, *ir.Union, *ir.Literal, *ir.External, *ir.Any:
		// no other type declares bounds a value is read against with a chain;
		// a union's are judged kind by kind and a model's across its
		// composition (typeUnsatisfiable)
	default:
	}
	return nil, "", shapeNotChecked
}

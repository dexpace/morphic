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

// admitsNone reports whether constraints admits no value of the given shape, as
// ir reads it (ir.ConstraintsUnsatisfiable), a nil set admitting every one.
func admitsNone(constraints *ir.Constraints, shape shape) bool {
	return ir.ConstraintsUnsatisfiable(constraints, shapeKind(shape))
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

// describeAdmitsNone says which values constraints admits none of, for a shape
// admitsNone holds of it.
func describeAdmitsNone(constraints *ir.Constraints, shape shape) string {
	switch shape {
	case shapeText:
		return fmt.Sprintf("bounds admit no string: none has at least %d characters and at most %d", *constraints.MinLength, *constraints.MaxLength)
	case shapeBytes:
		return fmt.Sprintf("bounds admit no bytes: none has at least %d bytes and at most %d", *constraints.MinLength, *constraints.MaxLength)
	case shapeList:
		return fmt.Sprintf("bounds admit no list: none has at least %d items and at most %d", *constraints.MinItems, *constraints.MaxItems)
	case shapeObject:
		return fmt.Sprintf("bounds admit no object: none has at least %d members and at most %d", *constraints.MinProperties, *constraints.MaxProperties)
	default:
		return "bounds admit no number: none is " +
			describeEnd(constraints.Min, constraints.ExclusiveMin, "at least ", "above ", 1) + " and " +
			describeEnd(constraints.Max, constraints.ExclusiveMax, "at most ", "below ", -1)
	}
}

// describeEnd says the tighter of inclusive and exclusive, the two forms of one
// end of a numeric range, as written: exclusive, after its word, where it lies
// at the other or past it in the direction tighter, and else inclusive after
// its own. A bound that does not parse is passed over: irverify reports it.
func describeEnd(inclusive, exclusive *ir.DecimalLiteral, inclusiveWord, exclusiveWord string, tighter int) string {
	inclusiveEnd, inclusiveSet := readEnd(inclusive)
	exclusiveEnd, exclusiveSet := readEnd(exclusive)
	if exclusiveSet && (!inclusiveSet || exclusiveEnd.Cmp(inclusiveEnd)*tighter >= 0) {
		return exclusiveWord + string(*exclusive)
	}
	return inclusiveWord + string(*inclusive)
}

// readEnd reads literal as a number, false where it is unset or is none.
func readEnd(literal *ir.DecimalLiteral) (ir.Decimal, bool) {
	if literal == nil {
		return ir.Decimal{}, false
	}
	end, err := literal.Decimal()
	return end, err == nil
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
	if admitsNone(chain.constraints(), valueShape) {
		return ""
	}
	held := chain.then(boundSetsOf(own)).constraints()
	if !admitsNone(held, valueShape) {
		return ""
	}
	return describeAdmitsNone(held, valueShape)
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
	held := check.counts.of(id, model)
	if !admitsNone(held, shapeObject) {
		return ""
	}
	for _, part := range ir.ComposedOf(model) {
		if admitsNone(check.partCounts(part), shapeObject) {
			return ""
		}
	}
	return describeAdmitsNone(held, shapeObject)
}

// partCounts returns the bounds, member counts among them, an instance of the
// model or map part names is held to, through alias scalars, nil where it names
// neither.
func (check boundsCheck) partCounts(part ir.TypeID) *ir.Constraints {
	reading := check.chains.settle(part)
	switch reading.end.(type) {
	case *ir.Model, *ir.Map:
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
		return nil
	default:
		return nil
	}
	return reading.bounds.constraints()
}

// unionShapes are the shapes a union's own bounds are judged for, one per kind
// of value a bound applies to: each bounds the values of its kind whichever
// variant holds one (docs/ir/unions.md#bounds-beside-a-union).
var unionShapes = [...]shape{shapeNumber, shapeText, shapeList, shapeObject}

// unionUnsatisfiable returns what own, a union's bounds, which no alias chain
// intersects with, leave no value of, for the first kind in unionShapes they
// admit none of, or "" where they admit a value of each kind.
func unionUnsatisfiable(own *ir.Constraints) string {
	for _, valueShape := range unionShapes {
		if admitsNone(own, valueShape) {
			return describeAdmitsNone(own, valueShape)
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

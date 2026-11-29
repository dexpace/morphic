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
	// shapeNotChecked is a type the checks read no further: an enum, whose
	// values enumFits judges, a literal, a union, an external type, a scalar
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

// maxAliasHops bounds how many alias scalars settle follows, so a cycle of
// aliases ends.
const maxAliasHops = 64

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

// bounds holds the tightest of each bound the positions of a chain of types
// declare together, so a value must meet every one. The numeric ends are held
// as numbers and as written, for a message to quote; the counts point at the
// document's own fields, so holding them allocates nothing.
type bounds struct {
	lo, hi                       ir.Decimal
	loText, hiText               ir.BigVal
	loSet, hiSet                 bool
	loOpen, hiOpen               bool
	minLen, maxLen               *int64
	minItems, maxItems           *int64
	minProperties, maxProperties *int64
}

// and conjoins the bounds constraints declares into b. A numeric bound that
// does not parse is passed over: irverify reports it.
func (b *bounds) and(constraints *ir.Constraints) {
	if constraints == nil {
		return
	}
	b.raise(constraints.Min, false)
	b.raise(constraints.ExclusiveMin, true)
	b.lower(constraints.Max, false)
	b.lower(constraints.ExclusiveMax, true)
	b.minLen, b.maxLen = greater(b.minLen, constraints.MinLength), lesser(b.maxLen, constraints.MaxLength)
	b.minItems, b.maxItems = greater(b.minItems, constraints.MinItems), lesser(b.maxItems, constraints.MaxItems)
	b.minProperties, b.maxProperties = greater(b.minProperties, constraints.MinProperties), lesser(b.maxProperties, constraints.MaxProperties)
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

// greater returns the greater of two minimums, either of which may be unset.
func greater(a, b *int64) *int64 {
	if a == nil || (b != nil && *b > *a) {
		return b
	}
	return a
}

// lesser returns the lesser of two maximums, either of which may be unset.
func lesser(a, b *int64) *int64 {
	if a == nil || (b != nil && *b < *a) {
		return b
	}
	return a
}

// settle follows alias scalars from target for at most maxAliasHops hops,
// conjoining what each declares into b, an enum's bounds and the member counts
// of a model's whole composition among them (memberCounts), and returns the
// shape the value is, the type the chain ends at, and whether a scalar or list
// on the way holds an encoding. The type is nil where the chain meets nothing
// declared or runs past the hops, and the shape then is shapeNotChecked.
func (r *boundReader) settle(target ir.TypeID, b *bounds) (shape, ir.TypeDef, bool) {
	encoded := false
	for range maxAliasHops {
		td := r.doc.Types[target]
		if ir.IsNilTypeDef(td) {
			return shapeNotChecked, nil, encoded
		}
		switch t := td.(type) {
		case *ir.Scalar:
			b.and(t.Constraints)
			encoded = encoded || t.Encoding != nil
			if t.Base == nil {
				return shapeNotChecked, td, encoded
			}
			target = t.Base.Target
		case *ir.Primitive:
			return primitiveShape(t.PrimitiveKind), td, encoded
		case *ir.List:
			b.and(t.Constraints)
			return shapeList, td, encoded || t.Encoding != nil
		case *ir.Tuple:
			b.and(t.Constraints)
			return shapeList, td, encoded
		case *ir.Model:
			b.and(r.memberCounts(target, t))
			return shapeObject, td, encoded
		case *ir.MapT:
			b.and(t.Constraints)
			return shapeObject, td, encoded
		case *ir.Enum:
			b.and(t.Constraints)
			return shapeNotChecked, td, encoded
		case *ir.Any:
			return shapeAnything, td, encoded
		default:
			return shapeNotChecked, td, encoded
		}
	}
	return shapeNotChecked, nil, encoded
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
func (r *boundReader) unsatisfiable(own *ir.Constraints, target ir.TypeID, self shape) string {
	if own == nil {
		return ""
	}
	var b bounds
	shapeValue := self
	if shapeValue == shapeNotChecked {
		shapeValue, _, _ = r.settle(target, &b)
	}
	if b.empty(shapeValue) {
		return ""
	}
	b.and(own)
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
func checkBounds(doc *ir.Document, live []ir.TypeID) []ir.Diagnostic {
	var diags []ir.Diagnostic
	reader := newBoundReader(doc)
	for _, id := range live {
		td := doc.Types[id]
		if why := reader.typeUnsatisfiable(id, td); why != "" {
			diags = append(diags, diagAt("pass/bounds-admit-no-value", why,
				string(id), td.Common().Provenance))
		}
	}
	var keys []ir.PropertyID
	eachPosition(doc, live, &keys, func(positionValue *position) {
		if why := reader.unsatisfiable(positionValue.own, positionValue.typ.Target, shapeNotChecked); why != "" {
			diags = append(diags, diagAt("pass/bounds-admit-no-value", why, positionValue.node, positionValue.from))
		}
	})
	return diags
}

// typeUnsatisfiable is unsatisfiable for the bounds td, the type id names,
// declares itself: read with the chain typeBounds names, for a union kind by
// kind (unionUnsatisfiable), and for a model across its composition
// (modelUnsatisfiable).
func (r *boundReader) typeUnsatisfiable(id ir.TypeID, td ir.TypeDef) string {
	switch t := td.(type) {
	case *ir.Union:
		return unionUnsatisfiable(t.Constraints)
	case *ir.Model:
		return r.modelUnsatisfiable(id, t)
	default:
		own, target, self := typeBounds(td)
		return r.unsatisfiable(own, target, self)
	}
}

// boundReader reads the bounds the types of one document declare for its
// checks, holding the member counts of each model's composition it has joined
// (memberCounts), so one join is read once a check.
type boundReader struct {
	doc *ir.Document
	// joined holds each join read, by the type naming its model.
	joined map[ir.TypeID]*ir.Constraints
	// counted says a model of doc writes a member count: where none does,
	// every join is its model's own, so no composition is read.
	counted bool
}

// newBoundReader returns the reader of doc's bounds.
func newBoundReader(doc *ir.Document) *boundReader {
	reader := &boundReader{doc: doc}
	for _, td := range doc.Types {
		model, isModel := td.(*ir.Model)
		if isModel && model != nil && model.Constraints != nil && (model.Constraints.MinProperties != nil || model.Constraints.MaxProperties != nil) {
			reader.counted = true
			break
		}
	}
	return reader
}

// memberCounts returns the member counts an instance of model, the type id
// names, meets: those of every model its composition joins along Base and
// Mixins, read through alias scalars (ir.Flattening.MemberCountBounds), and
// the model's own where it composes none or no model writes one, as that join
// then is its own.
func (r *boundReader) memberCounts(id ir.TypeID, model *ir.Model) *ir.Constraints {
	if !r.counted || model.Base == nil && len(model.Mixins) == 0 {
		return model.Constraints
	}
	if joined, read := r.joined[id]; read {
		return joined
	}
	if r.joined == nil {
		r.joined = map[ir.TypeID]*ir.Constraints{}
	}
	joined := ir.FlattenedProperties(r.doc.Types, id).MemberCountBounds
	r.joined[id] = joined
	return joined
}

// modelUnsatisfiable returns what the member counts an instance of model, the
// type id names, meets (memberCounts) leave no object of, or "" where they
// leave one, or where a model it composes, read through alias scalars, already
// leaves none, which that model tells, as a chain's first part is left to the
// type holding it.
func (r *boundReader) modelUnsatisfiable(id ir.TypeID, model *ir.Model) string {
	var b bounds
	b.and(r.memberCounts(id, model))
	if !b.empty(shapeObject) {
		return ""
	}
	for _, part := range ir.ComposedOf(model) {
		var composed bounds
		composed.and(r.partCounts(part))
		if composed.empty(shapeObject) {
			return ""
		}
	}
	return b.describe(shapeObject)
}

// partCounts returns the member counts an instance of the model part names,
// through alias scalars, meets, nil where it names none.
func (r *boundReader) partCounts(part ir.TypeID) *ir.Constraints {
	var b bounds
	_, td, _ := r.settle(part, &b)
	model, isModel := td.(*ir.Model)
	if !isModel || model == nil {
		return nil
	}
	return &ir.Constraints{MinProperties: b.minProperties, MaxProperties: b.maxProperties}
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
	var b bounds
	b.and(own)
	for _, shape := range unionShapes {
		if b.empty(shape) {
			return b.describe(shape)
		}
	}
	return ""
}

// typeBounds returns the bounds td declares, and the chain they are read with:
// the base of a scalar, or the shape of a list, tuple, map or enum, whose
// bounds apply to it alone, an enum's to the values its ValueType holds.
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
	case *ir.MapT:
		return t.Constraints, "", shapeObject
	case *ir.Enum:
		return t.Constraints, "", primitiveShape(t.ValueType)
	default:
		// no other type declares bounds a value is read against with a chain;
		// a union's are judged kind by kind and a model's across its
		// composition (typeUnsatisfiable)
	}
	return nil, "", shapeNotChecked
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// wireShapeCache memoizes per-type wire-shape analysis for one validation run:
// whether each type is scalar, what structured wire shape a serialization style
// can produce for each resolved type, and how a position's type serializes
// across unions and alias chains. reads counts cache misses across all three
// tables.
type wireShapeCache struct {
	chains           *aliasChains
	scalars          map[ir.TypeID]scalarInfo
	wireShapes       map[ir.TypeID]wireShapeInfo
	serializedShapes map[ir.TypeID]serializedShape
	reads            int
}

// scalarInfo records whether a type is scalar, as readScalarInfo reads one, and
// whether a value of it may be bytes (wireShapeInfo.singleItemList).
type scalarInfo struct {
	isScalar, mayBeBytes bool
}

// wireShapeInfo describes how a serialization style may encode a resolved type:
// the structured wire shapes it admits (zero if it holds non-scalar elements),
// and whether a list shape's elements may be bytes.
type wireShapeInfo struct {
	shapes     shapeSet
	bytesItems bool
}

// singleItemList reports whether a number or boolean may be the sole item of
// the list shape: a list or tuple of scalars none of whose items may be bytes,
// where the checker may admit either directly while rejecting its string form
// (docs/ir/values.md#values-held-to-their-type). The checker refuses no number
// or boolean at bytes by its kind, so a list whose items may be bytes takes
// none, though 1234 is base64 text (#2574).
func (info wireShapeInfo) singleItemList() bool {
	return info.shapes == shapeSetList && !info.bytesItems
}

// serializedShape describes how a serialization style may represent a
// position's type: the structured shapes a string may encode, and the list
// types (the type itself or its union variants) for which a number or boolean
// may represent a single-item list.
type serializedShape struct {
	shapes shapeSet
	lists  []ir.TypeID
}

// cachedRead returns read(target), memoized in *cache so each target is
// analyzed at most once per run.
func cachedRead[T any](c *wireShapeCache, cache *map[ir.TypeID]T, target ir.TypeID, read func(ir.TypeID) T) T {
	if answer, ok := (*cache)[target]; ok {
		return answer
	}
	if *cache == nil {
		*cache = map[ir.TypeID]T{}
	}
	c.reads++
	answer := read(target)
	(*cache)[target] = answer
	return answer
}

// isScalar reports whether target is a scalar type.
func (c *wireShapeCache) isScalar(target ir.TypeID) bool {
	return cachedRead(c, &c.scalars, target, c.readScalarInfo).isScalar
}

// mayBeBytes reports whether a value of scalar target may be bytes.
func (c *wireShapeCache) mayBeBytes(target ir.TypeID) bool {
	return cachedRead(c, &c.scalars, target, c.readScalarInfo).mayBeBytes
}

// wireShapeOf returns the memoized wireShapeInfo for resolved type end.
func (c *wireShapeCache) wireShapeOf(end ir.TypeID) wireShapeInfo {
	return cachedRead(c, &c.wireShapes, end, c.readWireShape)
}

// serializedShapeOf returns the memoized serializedShape for target.
func (c *wireShapeCache) serializedShapeOf(target ir.TypeID) serializedShape {
	return cachedRead(c, &c.serializedShapes, target, c.readSerializedShape)
}

// readSerializedShape computes how a style may serialize target: either as the
// resolved wire shape at the end of its alias chain, or across a union's
// variants.
func (c *wireShapeCache) readSerializedShape(target ir.TypeID) serializedShape {
	if union := c.chains.unionAt(target); union != nil {
		return c.unionSerializedShape(union)
	}
	info := c.wireShapeOf(c.chains.end(target))
	result := serializedShape{shapes: info.shapes}
	if info.singleItemList() {
		result.lists = []ir.TypeID{target}
	}
	return result
}

// unionSerializedShape computes the serializedShape of union, when every
// variant is either a scalar or a container of scalars
// (docs/emitters/refine/text.md#a-value-no-style-arranges). Any variant that
// holds nested containers leaves the union with no serialized shape.
func (c *wireShapeCache) unionSerializedShape(union *ir.Union) serializedShape {
	var joined serializedShape
	for i := range union.Variants {
		variant := union.Variants[i].Type.Target
		if c.isScalar(variant) {
			continue
		}
		info := c.wireShapeOf(c.chains.end(variant))
		if info.shapes == 0 {
			return serializedShape{}
		}
		joined.shapes |= info.shapes
		if info.singleItemList() {
			joined.lists = append(joined.lists, variant)
		}
	}
	return joined
}

// readWireShape determines the structured wire shape of resolved type end: a
// list for a list or tuple of scalars, or an object for a map of scalars or a
// model whose flattened properties and catch-all values are all scalars
// (modelHasScalarFields).
func (c *wireShapeCache) readWireShape(end ir.TypeID) wireShapeInfo {
	switch node := c.chains.types[end].(type) {
	case *ir.List:
		if c.isScalar(node.ElementType.Target) {
			return wireShapeInfo{shapes: shapeSetList, bytesItems: c.mayBeBytes(node.ElementType.Target)}
		}
	case *ir.Tuple:
		elements := node.ElementTypes
		if node.Rest != nil {
			elements = append(slices.Clip(elements), *node.Rest)
		}
		if !slices.ContainsFunc(elements, func(element ir.TypeRef) bool { return !c.isScalar(element.Target) }) {
			return wireShapeInfo{shapes: shapeSetList, bytesItems: slices.ContainsFunc(elements, func(element ir.TypeRef) bool {
				return c.mayBeBytes(element.Target)
			})}
		}
	case *ir.Map:
		if c.isScalar(node.Value.Target) {
			return wireShapeInfo{shapes: shapeSetObject}
		}
	case *ir.Model:
		if c.modelHasScalarFields(end) {
			return wireShapeInfo{shapes: shapeSetObject}
		}
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		// Scalar or union: readSerializedShape handles positions, and a nested
		// union variant prevents any serialized shape.
	default:
	}
	return wireShapeInfo{}
}

// modelHasScalarFields reports whether the flattened properties of model id,
// and the values of every catch-all it composes, are all scalar types. A model
// composing an entry that names no model holds what its consumer lowers, so it
// has other fields than scalar ones.
func (c *wireShapeCache) modelHasScalarFields(id ir.TypeID) bool {
	flattening := ir.FlattenedProperties(c.chains.types, id)
	if len(flattening.Unflattened) != 0 ||
		slices.ContainsFunc(flattening.Properties, func(member ir.FlatProperty) bool { return !c.isScalar(member.Property.Type.Target) }) {
		return false
	}
	for _, holder := range ir.CatchAllHolders(c.chains.types, id) {
		// A model's catch-alls are held by models alone.
		if model, ok := c.chains.types[holder].(*ir.Model); ok && !c.catchAllHasScalarValues(model.AdditionalProperties) {
			return false
		}
	}
	return true
}

// catchAllHasScalarValues reports whether the values catchAll admits, under
// both the default value schema and every pattern property, are scalar types.
func (c *wireShapeCache) catchAllHasScalarValues(catchAll *ir.AdditionalProperties) bool {
	return (catchAll.Value == nil || c.isScalar(catchAll.Value.Target)) &&
		!slices.ContainsFunc(catchAll.Patterns, func(pattern ir.PatternProperty) bool { return !c.isScalar(pattern.Value.Target) })
}

// maxWireShapeWalk bounds how many distinct types readScalarInfo visits, the
// root included, so a union reaching more is treated as non-scalar.
const maxWireShapeWalk = 256

// readScalarInfo reports whether target is scalar, its value travelling as one
// string, number or boolean
// (docs/emitters/refine/text.md#a-value-no-style-arranges): a type that settles
// to neither a list nor an object and is no union, the top type, an external
// type and an undeclared target among them, or a union of such types; and
// whether any reachable variant resolves to bytes. Cycles are broken via
// seen, and a union reaching more than maxWireShapeWalk distinct types is
// treated as non-scalar.
func (c *wireShapeCache) readScalarInfo(target ir.TypeID) scalarInfo {
	var pending, seen [maxWireShapeWalk]ir.TypeID
	pending[0], seen[0] = target, target
	read, count := 1, 1
	mayBeBytes := false
	for count > 0 {
		count--
		reading := c.chains.settle(pending[count])
		if reading.shape == shapeList || reading.shape == shapeObject {
			return scalarInfo{}
		}
		mayBeBytes = mayBeBytes || reading.shape == shapeBytes
		union, ok := reading.end.(*ir.Union)
		if !ok {
			continue
		}
		for i := range union.Variants {
			variant := union.Variants[i].Type.Target
			if slices.Contains(seen[:read], variant) {
				continue
			}
			if read == maxWireShapeWalk {
				return scalarInfo{}
			}
			seen[read], pending[count] = variant, variant
			read, count = read+1, count+1
		}
	}
	return scalarInfo{isScalar: true, mayBeBytes: mayBeBytes}
}

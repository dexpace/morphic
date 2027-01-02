// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"iter"
	"math"
	"slices"
)

// Supertypes returns the immediate supertypes of the model id names: its Base,
// then each Implements entry, each read through the alias scalars naming it,
// since a $ref carrying siblings composes the branch's own alias node, not the
// schema it points at (docs/ir/models.md#composition-entries). Mixins are
// absent on purpose: a mixin contributes members without making the model a
// member of anything, so it belongs to [ExposedProperties], not to subtype
// identity. An id naming no live model yields nil, and an unset reference is
// skipped.
func Supertypes(doc *Document, id TypeID) []TypeID {
	stepsLeft := math.MaxInt
	supers, _ := supertypes(nil, doc, id, &stepsLeft)
	return supers
}

// supertypes appends to dst the supertypes [Supertypes] returns, taking a step
// from *stepsLeft for each alias scalar it reads a reference through, and
// reports false when *stepsLeft ran out first.
func supertypes(dst []TypeID, doc *Document, id TypeID, stepsLeft *int) ([]TypeID, bool) {
	if doc == nil {
		return dst, true
	}
	model, ok := doc.Types[id].(*Model)
	if !ok || model == nil {
		return dst, true
	}
	if model.Base != nil {
		if dst, ok = appendSupertype(dst, doc, model.Base.Target, stepsLeft); !ok {
			return dst, false
		}
	}
	for _, typeRef := range model.Implements {
		if dst, ok = appendSupertype(dst, doc, typeRef.Target, stepsLeft); !ok {
			return dst, false
		}
	}
	return dst, true
}

// appendSupertype appends the type target names, read through its alias
// scalars, unless that is no type at all. It reports false when *stepsLeft ran
// out first.
func appendSupertype(dst []TypeID, doc *Document, target TypeID, stepsLeft *int) ([]TypeID, bool) {
	typeID, ok := aliasTarget(doc, target, stepsLeft)
	if ok && typeID != "" {
		dst = append(dst, typeID)
	}
	return dst, ok
}

// take spends a step of *stepsLeft, and reports false when none is left.
func take(stepsLeft *int) bool {
	if *stepsLeft <= 0 {
		return false
	}
	*stepsLeft--
	return true
}

// AliasBase returns the type the alias scalar id names, and false when id names
// no alias scalar: no Scalar, a typed nil, or one with no Base. An alias names
// its Base, and a chain of them for the type at its end (docs/ir/scalars.md).
func AliasBase(types TypeRegistry, id TypeID) (TypeID, bool) {
	scalar, ok := types[id].(*Scalar)
	if !ok || scalar == nil || scalar.Base == nil {
		return "", false
	}
	return scalar.Base.Target, true
}

// AppendCompositionEntries appends to dst the target of each composition entry
// of model, as written and an unset one included: its Base, then each of its
// Implements, then each of its Mixins, the order a flattening follows them in
// (docs/ir/models.md#the-flattening). [ComposedOf] leaves its Implements out.
func AppendCompositionEntries(dst []TypeID, model *Model) []TypeID {
	for index := 0; ; index++ {
		target, more := entry(model, index)
		if !more {
			return dst
		}
		dst = append(dst, target)
	}
}

// ComposedOf returns the composition edges of typeDef: a model's Base and then
// its Mixins, in order, and an alias scalar's Base. Implements is none, since
// conforming to an interface composes none of its values. Any other node, and a
// typed nil, composes nothing.
func ComposedOf(typeDef TypeDef) []TypeID {
	var parts []TypeID
	switch node := typeDef.(type) {
	case *Scalar:
		if node != nil && node.Base != nil {
			parts = append(parts, node.Base.Target)
		}
	case *Model:
		if node == nil {
			return nil
		}
		for index := range len(node.Mixins) + 1 {
			if part, more := composedPart(node, index); more {
				parts = append(parts, part)
			}
		}
	case *Primitive, *Union, *Enum, *List, *Map, *Tuple, *Literal, *External, *Any:
		// No other kind composes another.
	default:
	}
	return parts
}

// composedPart returns the target of model's part at index, in the order
// [ComposedOf] lists them, and false past the last.
func composedPart(model *Model, index int) (TypeID, bool) {
	if model.Base != nil {
		if index == 0 {
			return model.Base.Target, true
		}
		index--
	}
	if index < len(model.Mixins) {
		return model.Mixins[index].Target, true
	}
	return "", false
}

// aliasTarget follows a chain of alias scalars to the type it names
// (aliasChain), returning id unchanged when it names no alias, and taking a
// step from *stepsLeft for each scalar it reads through. A chain ending before
// an ID the registry lacks, or before the first type it meets twice, names that
// ID. It reports false when *stepsLeft ran out first.
func aliasTarget(doc *Document, id TypeID, stepsLeft *int) (TypeID, bool) {
	end := id
	for typeID, scalar := range aliasChain(doc.Types.Lookup, id) {
		if scalar == nil {
			return typeID, true
		}
		if !take(stepsLeft) {
			return "", false
		}
		end = scalar.Base.Target
	}
	return end, true
}

// aliasChain yields the types a chain from id passes, id first, each alias
// scalar with a Base beside its node, then the first type that is none,
// beside nil. It stops before an ID node finds nothing for, a typed nil among
// them, and before the first ID it meets twice, so a chain ending there ends
// on an alias, whose Base names that ID; its seen-set bounds it by the
// registry's size.
func aliasChain(lookup TypeLookup, id TypeID) iter.Seq2[TypeID, *Scalar] {
	return func(yield func(TypeID, *Scalar) bool) {
		var seen map[TypeID]bool
		for {
			typeDef, held := lookup(id)
			if !held || IsNilTypeDef(typeDef) || seen[id] {
				return
			}
			scalar, alias := typeDef.(*Scalar)
			if !alias || scalar.Base == nil {
				yield(id, nil)
				return
			}
			if !yield(id, scalar) {
				return
			}
			if seen == nil {
				seen = map[TypeID]bool{}
			}
			seen[id] = true
			id = scalar.Base.Target
		}
	}
}

// IsSubtype reports whether target is a declared subtype of base at any distance
// along [Supertypes], the transitive closure a base tagging a grandchild needs.
// The relation is not reflexive unless a cycle leads back, and target itself is
// not read through an alias (#844). A visited set ends the walk on a cyclic
// hierarchy.
//
// It is the relation's definition, walked afresh for one question. A caller
// asking many of one document asks irfacts.Index, which is held to it.
func IsSubtype(doc *Document, target, base TypeID) bool {
	sub, _, _ := IsSubtypeWithin(doc, target, base, math.MaxInt)
	return sub
}

// IsSubtypeWithin answers [IsSubtype] by the same walk, in at most limit steps:
// one for target and for each supertype it follows, and one for each alias
// scalar it reads a supertype through. spent is the steps it took, and ok is
// false when the walk needed more than limit and stopped without an answer.
func IsSubtypeWithin(doc *Document, target, base TypeID, limit int) (sub bool, spent int, ok bool) {
	stepsLeft := limit
	sub, ok = isSubtype(doc, target, base, &stepsLeft)
	return sub, limit - stepsLeft, ok
}

// walkedLists is how many type IDs a walked question's lists hold on the stack
// before they move to the heap: a hierarchy a few types deep and wide.
const walkedLists = 8

// isSubtype walks up from target, taking steps from *stepsLeft, until it meets
// base or runs out of supertypes or steps. Its lists start in arrays on the
// stack, and its set is a map that does not escape, which Go keeps there too
// while it is small, so a question about a shallow hierarchy allocates nothing.
func isSubtype(doc *Document, target, base TypeID, stepsLeft *int) (sub, ok bool) {
	var queued, found [walkedLists]TypeID
	seen := map[TypeID]bool{}
	queue := append(queued[:0], target)
	supers := found[:0]
	for len(queue) > 0 {
		id := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if !take(stepsLeft) {
			return false, false
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if supers, ok = supertypes(supers[:0], doc, id, stepsLeft); !ok {
			return false, false
		}
		if slices.Contains(supers, base) {
			return true, true
		}
		queue = append(queue, supers...)
	}
	return false, true
}

// ExposedProperties returns the property IDs the type root names exposes: its
// own plus those it composes in through Base, Implements and Mixins
// (docs/ir/models.md), the flat set an emitter renders. A root naming an alias
// scalar exposes the parts of the model the alias names, and one naming neither
// that nor a live model exposes none. A visited set ends the walk on a cyclic
// hierarchy.
//
// It is the relation's definition, walked afresh for one root. A caller asking
// many of one document asks irfacts.Index, which is held to it.
func ExposedProperties(doc *Document, root TypeID) map[PropertyID]bool {
	properties := map[PropertyID]bool{}
	stepsLeft := math.MaxInt
	exposedWalk(doc, root, &stepsLeft, func(propertyID PropertyID) bool {
		properties[propertyID] = true
		return false
	})
	return properties
}

// ExposesWithin answers whether [ExposedProperties] holds property by the same
// walk, which stops at the first type declaring property, in at most limit
// steps: one for root and for each part source it follows, and one for each
// property it reads. spent is the steps it took, and ok is false when the walk
// needed more than limit and stopped without an answer.
func ExposesWithin(doc *Document, root TypeID, property PropertyID, limit int) (exposed bool, spent int, ok bool) {
	stepsLeft := limit
	ok = exposedWalk(doc, root, &stepsLeft, func(propertyID PropertyID) bool {
		exposed = propertyID == property
		return exposed
	})
	return exposed, limit - stepsLeft, ok
}

// exposedWalk hands visit each property the types root leads to declare, taking
// steps from *stepsLeft, and stops when visit returns true. It reports false
// when *stepsLeft ran out first.
func exposedWalk(doc *Document, root TypeID, stepsLeft *int, visit func(PropertyID) bool) bool {
	if doc == nil {
		return true
	}
	// The queue starts on the stack, as isSubtype's lists do.
	var queued [walkedLists]TypeID
	seen := map[TypeID]bool{}
	queue := append(queued[:0], root)
	for len(queue) > 0 {
		id := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if !take(stepsLeft) {
			return false
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		typeDef := doc.Types[id]
		if IsNilTypeDef(typeDef) {
			continue // undeclared, or a typed nil.
		}
		var stop, ok bool
		if queue, stop, ok = partSources(queue, typeDef, stepsLeft, visit); stop || !ok {
			return ok
		}
	}
	return true
}

// partSources hands visit typeDef's own properties, taking a step from
// *stepsLeft for each, and appends the nodes the rest come from: a model's
// composition parents, an alias scalar's base. No other kind carries parts or
// says where to find them. stop reports that visit returned true, and ok false
// that *stepsLeft ran out first.
func partSources(dst []TypeID, typeDef TypeDef, stepsLeft *int, visit func(PropertyID) bool) (sources []TypeID, stop, ok bool) {
	switch node := typeDef.(type) {
	case *Model:
		for _, property := range node.Properties {
			if !take(stepsLeft) {
				return dst, false, false
			}
			if visit(property.ID) {
				return dst, true, true
			}
		}
		return AppendCompositionEntries(dst, node), false, true
	case *Scalar:
		if node.Base == nil {
			return dst, false, true // an opaque scalar names nothing.
		}
		return append(dst, node.Base.Target), false, true
	case *Primitive, *Union, *Enum, *List, *Map, *Tuple, *Literal, *External, *Any:
		// No other kind exposes parts.
	default:
	}
	return dst, false, true
}

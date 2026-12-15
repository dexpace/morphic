// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// leafReads is what writtenOut reads whether a value holds leaves alone
// through, kept for the run: whether each type is a leaf, and how a style may
// arrange each type a position names, each read once however many values,
// members and positions ask of it. reads counts the types read.
type leafReads struct {
	chains          *aliasChains
	leafAnswers     map[ir.TypeID]bool
	arrangedAnswers map[ir.TypeID]arrangement
	reads           int
}

// arrangement is how a style may arrange a value of a type: the structured
// shapes a text may write it as, none where it holds more than leaves, and
// whether an item of its list shape may be bytes, which no number or bool
// spells.
type arrangement struct {
	shapes     shapeSet
	bytesItems bool
}

// readOnce returns what read answers for target, remembered in *answers, which
// it makes on first use, so r reads each target once for the run.
func readOnce[T any](r *leafReads, answers *map[ir.TypeID]T, target ir.TypeID, read func(ir.TypeID) T) T {
	if answer, readBefore := (*answers)[target]; readBefore {
		return answer
	}
	if *answers == nil {
		*answers = map[ir.TypeID]T{}
	}
	r.reads++
	answer := read(target)
	(*answers)[target] = answer
	return answer
}

// leaf reports whether target is a leaf, as readLeaf reads one.
func (r *leafReads) leaf(target ir.TypeID) bool {
	return readOnce(r, &r.leafAnswers, target, r.readLeaf)
}

// arranged returns how a style may arrange the type target names, as
// readArranged reads it.
func (r *leafReads) arranged(target ir.TypeID) arrangement {
	return readOnce(r, &r.arrangedAnswers, target, r.readArranged)
}

// readArranged returns how a style may arrange the type target's alias chain
// ends at, read at its registry key, as structure reads it, or a union as
// unionArrangement does.
func (r *leafReads) readArranged(target ir.TypeID) arrangement {
	end := r.chains.end(target)
	if union, ok := r.chains.types[end].(*ir.Union); ok {
		return r.unionArrangement(union)
	}
	return r.structure(end)
}

// unionArrangement returns how a style may arrange a value of union, as a
// union each of whose variants is a leaf or a structure of leaves is arranged
// (docs/emitters/refine/text.md#a-value-no-style-arranges): as each shape its
// structured variants take. A variant that is neither, a union holding more
// than leaves among them, leaves it no arrangement.
func (r *leafReads) unionArrangement(union *ir.Union) arrangement {
	var joined arrangement
	for i := range union.Variants {
		variant := union.Variants[i].Type.Target
		if r.leaf(variant) {
			continue
		}
		structured := r.structure(r.chains.end(variant))
		if structured.shapes == 0 {
			return arrangement{}
		}
		joined.shapes |= structured.shapes
		joined.bytesItems = joined.bytesItems || structured.bytesItems
	}
	return joined
}

// structure returns how a style may arrange the type keyed end: as a list
// where it is a list or a tuple of leaves, and as an object where it is a map
// of leaves or a model whose flattened members, and the values of each
// catch-all its flattening reads, are leaves. A model composing an entry that
// names no model holds what its consumer lowers, so not leaves alone.
func (r *leafReads) structure(end ir.TypeID) arrangement {
	switch node := r.chains.types[end].(type) {
	case *ir.List:
		if r.leaf(node.ElementType.Target) {
			return arrangement{shapes: shapeSetList, bytesItems: r.bytes(node.ElementType.Target)}
		}
	case *ir.Tuple:
		elements := node.ElementTypes
		if node.Rest != nil {
			elements = append(slices.Clip(elements), *node.Rest)
		}
		if !slices.ContainsFunc(elements, func(element ir.TypeRef) bool { return !r.leaf(element.Target) }) {
			return arrangement{shapes: shapeSetList, bytesItems: slices.ContainsFunc(elements, func(element ir.TypeRef) bool {
				return r.bytes(element.Target)
			})}
		}
	case *ir.MapT:
		if r.leaf(node.Value.Target) {
			return arrangement{shapes: shapeSetObject}
		}
	case *ir.Model:
		if r.modelOfLeaves(end) {
			return arrangement{shapes: shapeSetObject}
		}
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		// a leaf, or a union, which readArranged reads
	default:
	}
	return arrangement{}
}

// bytes reports whether target settles to bytes.
func (r *leafReads) bytes(target ir.TypeID) bool {
	return r.chains.settle(target).shape == shapeBytes
}

// modelOfLeaves reports whether the flattened members of the model keyed id,
// and the values of each catch-all its flattening reads, are leaves.
func (r *leafReads) modelOfLeaves(id ir.TypeID) bool {
	flattening := ir.FlattenedProperties(r.chains.types, id)
	if len(flattening.Unflattened) != 0 ||
		slices.ContainsFunc(flattening.Properties, func(member ir.FlatProperty) bool { return !r.leaf(member.Property.Type.Target) }) {
		return false
	}
	for _, holder := range ir.CatchAllHolders(r.chains.types, id) {
		// A model's catch-alls are held by models alone.
		if model, ok := r.chains.types[holder].(*ir.Model); ok && !r.catchAllOfLeaves(model.AdditionalProperties) {
			return false
		}
	}
	return true
}

// catchAllOfLeaves reports whether the values catchAll admits, under a key no
// pattern matches and under each pattern, are leaves.
func (r *leafReads) catchAllOfLeaves(catchAll *ir.AdditionalProperties) bool {
	return (catchAll.Value == nil || r.leaf(catchAll.Value.Target)) &&
		!slices.ContainsFunc(catchAll.Patterns, func(pattern ir.PatternProperties) bool { return !r.leaf(pattern.Value.Target) })
}

// maxLeafReads bounds how many distinct types readLeaf reads, the first
// included, so a union reaching more is read as no leaf.
const maxLeafReads = 256

// readLeaf reports whether target is a leaf, a type whose value travels as one
// string, number or boolean (docs/emitters/refine/text.md#a-value-no-style-arranges):
// a type that settles to neither a list nor an object and is no union, and a
// union whose variants are leaves. Each type is read once however many paths
// reach it, so a cycle of unions ends, and a union reaching more than
// maxLeafReads distinct types is read as no leaf.
func (r *leafReads) readLeaf(target ir.TypeID) bool {
	var pending, seen [maxLeafReads]ir.TypeID
	pending[0], seen[0] = target, target
	read, count := 1, 1
	for count > 0 {
		count--
		reading := r.chains.settle(pending[count])
		if reading.shape == shapeList || reading.shape == shapeObject {
			return false
		}
		union, ok := reading.end.(*ir.Union)
		if !ok {
			continue
		}
		for i := range union.Variants {
			variant := union.Variants[i].Type.Target
			if slices.Contains(seen[:read], variant) {
				continue
			}
			if read == maxLeafReads {
				return false
			}
			seen[read], pending[count] = variant, variant
			read, count = read+1, count+1
		}
	}
	return true
}

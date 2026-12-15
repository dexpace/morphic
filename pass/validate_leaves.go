// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// leafReads is what writtenOut reads whether a value holds leaves alone
// through, kept for the run: whether each type is a leaf, and whether each
// type a position names holds leaves alone, each read once however many
// values, members and positions ask of it. reads counts the types read.
type leafReads struct {
	chains          *aliasChains
	leafAnswers     map[ir.TypeID]bool
	arrangedAnswers map[ir.TypeID]bool
	reads           int
}

// readOnce returns what read answers for target, remembered in *answers, which
// it makes on first use, so each target is read once for the run.
func (r *leafReads) readOnce(answers *map[ir.TypeID]bool, target ir.TypeID, read func(ir.TypeID) bool) bool {
	if answer, readBefore := (*answers)[target]; readBefore {
		return answer
	}
	if *answers == nil {
		*answers = map[ir.TypeID]bool{}
	}
	r.reads++
	answer := read(target)
	(*answers)[target] = answer
	return answer
}

// leaf reports whether target is a leaf, as readLeaf reads one.
func (r *leafReads) leaf(target ir.TypeID) bool {
	return r.readOnce(&r.leafAnswers, target, r.readLeaf)
}

// arranged reports whether the type target names holds leaves alone, as
// readArranged reads one.
func (r *leafReads) arranged(target ir.TypeID) bool {
	return r.readOnce(&r.arrangedAnswers, target, r.readArranged)
}

// readArranged reports whether the list, tuple, map or model target's alias
// chain ends at, read at its registry key, holds leaves alone, as a style
// needs to give it a text (docs/emitters/refine/text.md#a-value-no-style-arranges):
// a list's element, a tuple's elements and rest, a map's values, and a
// model's flattened members and the values of each catch-all its flattening
// reads. A model composing an entry that names no model holds what its
// consumer lowers, so not leaves alone.
func (r *leafReads) readArranged(target ir.TypeID) bool {
	end := r.chains.end(target)
	switch node := r.chains.types[end].(type) {
	case *ir.List:
		return r.leaf(node.ElementType.Target)
	case *ir.Tuple:
		return (node.Rest == nil || r.leaf(node.Rest.Target)) &&
			!slices.ContainsFunc(node.ElementTypes, func(element ir.TypeRef) bool { return !r.leaf(element.Target) })
	case *ir.MapT:
		return r.leaf(node.Value.Target)
	case *ir.Model, *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		// writtenOut asks only of a kind settle gives a list's or an object's
		// shape: those above, and a model, read below
	default:
	}
	_, isModel := r.chains.types[end].(*ir.Model)
	return isModel && r.modelOfLeaves(end)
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

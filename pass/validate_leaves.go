// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// leafReads is what writtenOut reads whether a value holds leaves alone
// through, kept for the run: whether each type is a leaf, how a style may
// write each type it is asked of, and how it may arrange each type a position
// names, each read once however many values, members and positions ask of it.
// reads counts the readings, one for each type and each of the three asked of
// it.
type leafReads struct {
	chains           *aliasChains
	leafAnswers      map[ir.TypeID]leafReading
	structureAnswers map[ir.TypeID]structure
	arrangedAnswers  map[ir.TypeID]arrangement
	reads            int
}

// leafReading is what readLeaf reads of a type: whether it is a leaf, and
// whether a value of it may be bytes (structure.oneItemList).
type leafReading struct {
	leaf, bytes bool
}

// structure is how a style may write a value of a type, as readStructure reads
// it: the structured shape a text may write it as, none where it holds more
// than leaves, and whether an item of its list shape may be bytes.
type structure struct {
	shapes     shapeSet
	bytesItems bool
}

// oneItemList reports whether a number or a bool may be the one item of the
// list shape read: a list or a tuple of leaves none of whose items may be
// bytes, at which the reader may leave either unrefused as itself while
// refusing its text (docs/ir/values.md#values-held-to-their-type). So a list
// whose items may be bytes takes none, though the bytes may hold its text, as
// base64 1234 is, or another item type hold it (#2574). Leaving out a map or a
// model, which refuses a list value, is an optimization.
func (read structure) oneItemList() bool {
	return read.shapes == shapeSetList && !read.bytesItems
}

// arrangement is how a style may arrange a value of a type a position names:
// the structured shapes a text may write it as, and lists, the types a number
// or a bool may be the one item of, the type itself or its union's variants.
type arrangement struct {
	shapes shapeSet
	lists  []ir.TypeID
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
	return readOnce(r, &r.leafAnswers, target, r.readLeaf).leaf
}

// mayBeBytes reports whether a value of target, a leaf, may be bytes, as
// readLeaf reads it.
func (r *leafReads) mayBeBytes(target ir.TypeID) bool {
	return readOnce(r, &r.leafAnswers, target, r.readLeaf).bytes
}

// structureOf returns how a style may write the type keyed end, as
// readStructure reads it.
func (r *leafReads) structureOf(end ir.TypeID) structure {
	return readOnce(r, &r.structureAnswers, end, r.readStructure)
}

// arranged returns how a style may arrange the type target names, as
// readArranged reads it.
func (r *leafReads) arranged(target ir.TypeID) arrangement {
	return readOnce(r, &r.arrangedAnswers, target, r.readArranged)
}

// readArranged returns how a style may arrange the type target names: as the
// structure its alias chain ends at, target itself the list a number or a bool
// may be the one item of, or as unionArrangement arranges a union.
func (r *leafReads) readArranged(target ir.TypeID) arrangement {
	if union := r.chains.unionAt(target); union != nil {
		return r.unionArrangement(union)
	}
	read := r.structureOf(r.chains.end(target))
	arranged := arrangement{shapes: read.shapes}
	if read.oneItemList() {
		arranged.lists = []ir.TypeID{target}
	}
	return arranged
}

// unionArrangement returns how a style may arrange a value of union, as a
// union each of whose variants is a leaf or a structure of leaves is arranged
// (docs/emitters/refine/text.md#a-value-no-style-arranges): as each shape its
// structured variants take, each such list variant a list a number or a bool
// may be the one item of. A variant that is neither, a union holding more than
// leaves among them, leaves it no arrangement.
func (r *leafReads) unionArrangement(union *ir.Union) arrangement {
	var joined arrangement
	for i := range union.Variants {
		variant := union.Variants[i].Type.Target
		if r.leaf(variant) {
			continue
		}
		read := r.structureOf(r.chains.end(variant))
		if read.shapes == 0 {
			return arrangement{}
		}
		joined.shapes |= read.shapes
		if read.oneItemList() {
			joined.lists = append(joined.lists, variant)
		}
	}
	return joined
}

// readStructure returns how a style may write the type keyed end: as a list
// where it is a list or a tuple of leaves, and as an object where it is a map
// of leaves or a model whose flattened members, and the values of each
// catch-all its flattening reads, are leaves. A model composing an entry that
// names no model holds what its consumer lowers, so not leaves alone.
func (r *leafReads) readStructure(end ir.TypeID) structure {
	switch node := r.chains.types[end].(type) {
	case *ir.List:
		if r.leaf(node.ElementType.Target) {
			return structure{shapes: shapeSetList, bytesItems: r.mayBeBytes(node.ElementType.Target)}
		}
	case *ir.Tuple:
		elements := node.ElementTypes
		if node.Rest != nil {
			elements = append(slices.Clip(elements), *node.Rest)
		}
		if !slices.ContainsFunc(elements, func(element ir.TypeRef) bool { return !r.leaf(element.Target) }) {
			return structure{shapes: shapeSetList, bytesItems: slices.ContainsFunc(elements, func(element ir.TypeRef) bool {
				return r.mayBeBytes(element.Target)
			})}
		}
	case *ir.MapT:
		if r.leaf(node.Value.Target) {
			return structure{shapes: shapeSetObject}
		}
	case *ir.Model:
		if r.modelOfLeaves(end) {
			return structure{shapes: shapeSetObject}
		}
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		// a leaf, or a union: readArranged reads a position's, and a variant
		// that is one leaves its union no arrangement
	default:
	}
	return structure{}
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

// readLeaf reads whether target is a leaf, a type whose value travels as one
// string, number or boolean (docs/emitters/refine/text.md#a-value-no-style-arranges):
// a type that settles to neither a list nor an object and is no union, and a
// union whose variants are leaves, and whether a value of a leaf may be bytes,
// any of those types settling to bytes. Each type is read once however many
// paths reach it, so a cycle of unions ends, and a union reaching more than
// maxLeafReads distinct types is read as no leaf.
func (r *leafReads) readLeaf(target ir.TypeID) leafReading {
	var pending, seen [maxLeafReads]ir.TypeID
	pending[0], seen[0] = target, target
	read, count := 1, 1
	mayBeBytes := false
	for count > 0 {
		count--
		reading := r.chains.settle(pending[count])
		if reading.shape == shapeList || reading.shape == shapeObject {
			return leafReading{}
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
			if read == maxLeafReads {
				return leafReading{}
			}
			seen[read], pending[count] = variant, variant
			read, count = read+1, count+1
		}
	}
	return leafReading{leaf: true, bytes: mayBeBytes}
}

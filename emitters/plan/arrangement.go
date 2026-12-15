// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// shapes is a set of the shapes a value of a type takes, as a style arranges
// them (docs/emitters/refine/text.md#a-value-no-style-arranges): a union holds
// each its variants take, and any other type one.
type shapes uint8

// The shapes a type takes.
const (
	// shapeLeaf is a leaf: a value that travels as one string, number or
	// boolean.
	shapeLeaf shapes = 1 << iota
	// shapeList is a list or a tuple of leaves.
	shapeList
	// shapeObject is a model of leaves.
	shapeObject
	// shapeMap is a map whose values are leaves.
	shapeMap
	// shapeDeeper is any other type, one no style arranges.
	shapeDeeper
	// everyShape admits every shape: a body's position, which ParamBind.Text
	// does not judge, or one whose media type serializes whatever it holds.
	everyShape = shapeLeaf | shapeList | shapeObject | shapeMap | shapeDeeper
)

// maxArrangementReads bounds the distinct types one walk through nested
// unions reads, the union itself among them, each read at its end; past it,
// the type is no leaf, since no sentence states a bound and nothing is guessed.
const maxArrangementReads = 256

// The styles a binding's Style names (docs/ir/http-binding.md).
const (
	styleSimple         = "simple"
	styleForm           = "form"
	styleLabel          = "label"
	styleMatrix         = "matrix"
	styleCookie         = "cookie"
	styleSpaceDelimited = "spaceDelimited"
	stylePipeDelimited  = "pipeDelimited"
	styleDeepObject     = "deepObject"
)

// arrangementReader decides whether a type has an arrangement, reading each
// type through the plan's aliases and scalar chains: whether it is a leaf and
// which shapes it takes. It remembers whether each type a walk starts from is
// a leaf and the shapes of each end it reads, so no question is answered
// twice in a run.
type arrangementReader struct {
	types       ir.TypeRegistry
	plans       map[ir.TypeID]TypePlan
	flattenings *ir.FlatteningReader
	// leaves holds whether each type a walk started from is a leaf; a type
	// read partway through a walk is not held, since the bound may cut it.
	leaves map[ir.TypeID]bool
	// shapes holds the shapes each end read takes: a union's, those its
	// variants take; any other type's, its one shape.
	shapes map[ir.TypeID]shapes
	// reads counts the types the walks have read: what they cost.
	reads int
}

// newArrangementReader returns the reader of types, whose plans typePlans
// built, none read yet.
func newArrangementReader(types ir.TypeRegistry, plans map[ir.TypeID]TypePlan) *arrangementReader {
	return &arrangementReader{
		types:       types,
		plans:       plans,
		flattenings: ir.NewFlatteningReader(types),
		leaves:      map[ir.TypeID]bool{},
		shapes:      map[ir.TypeID]shapes{},
	}
}

// text reports whether binding, of a parameter of parameterType, holds a value
// no style arranges: whether the type, or the member its ParamPath names,
// takes a shape [allowedShapes] does not admit. A path naming no member is
// read as the parameter's own type, as the text reads a fact "of its type,
// the member's its ParamPath names where it names one".
func (r *arrangementReader) text(binding *ir.HTTPParamBinding, parameterType ir.TypeID) bool {
	admitted, ownEnd := allowedShapes(binding)
	if admitted == everyShape {
		return false
	}
	id := parameterType
	if member, named := r.member(parameterType, binding.ParamPath); named {
		id = member
	}
	if ownEnd {
		return r.ownShape(id) != shapeMap
	}
	return r.shapesOf(id)&^admitted != 0
}

// allowedShapes returns the shapes binding's position admits, the first row
// that applies deciding, and whether a type is read by its own end alone, as a
// Prefix reads a union of maps as no map. A form field, a part, a field under
// RepeatsPerArrayItem and a text/plain content are not read: their rows land
// with OpPlan.RequestText (GitHub #2136). An empty Style no other row decides
// admits a leaf alone, as each position the text names that no style arranges
// does.
func allowedShapes(binding *ir.HTTPParamBinding) (admitted shapes, ownEnd bool) {
	switch {
	case binding.Location == ir.HTTPLocationBody || binding.Location == ir.HTTPLocationBodyProperty:
		// A body's contents, fields and parts are OpPlan.RequestText's.
		return everyShape, false
	case normalMediaType(binding.ContentType) == "text/plain":
		// A text/plain serialization is the value's text, which a list or an
		// object has only as a style arranges it.
		return shapeLeaf, false
	case binding.ContentType != "":
		// A parameter whose ContentType names a media type carries that media
		// type's serialization, querystring's included.
		return everyShape, false
	case binding.Prefix != nil:
		// A Prefix binding has one where its type is a map of leaves; a union
		// of maps is no map (GitHub #1817 proposes a map of lists).
		return shapeMap, true
	case binding.Location == ir.HTTPLocationHost:
		// A host label has one where its type is a leaf.
		return shapeLeaf, false
	}
	return styleShapes(binding), false
}

// styleShapes returns the shapes OpenAPI's style table (§4.12.6) gives a text
// under binding's Style and Explode, its location unread. A nil Explode reads
// as false, the default of every style it is read under.
func styleShapes(binding *ir.HTTPParamBinding) shapes {
	exploded := binding.Explode != nil && *binding.Explode
	switch binding.Style {
	case styleSimple, styleForm, styleLabel, styleMatrix, styleCookie:
		// The table excludes no shape under these.
		return shapeLeaf | shapeList | shapeObject | shapeMap
	case styleSpaceDelimited, stylePipeDelimited:
		if exploded {
			// A list or an object has none where either delimited style
			// explodes it.
			return 0
		}
		// A leaf has none under either delimited style.
		return shapeList | shapeObject | shapeMap
	case styleDeepObject:
		// A leaf and a list have none under deepObject, whose Explode is not
		// read.
		return shapeObject | shapeMap
	case "":
		// No style is stated: a leaf has its text with none.
		return shapeLeaf
	default:
		// The table gives no shape a text under a style it does not hold.
		return 0
	}
}

// end returns the type id ends at, read through TypePlan.Alias and a scalar
// chain's Root, and false where the read returns to a type it passed, as a
// decorator model over a scalar whose Base names it does. It takes at most a
// turn for each type of the registry, and one.
func (r *arrangementReader) end(id ir.TypeID) (ir.TypeID, bool) {
	var passed map[ir.TypeID]bool
	for turn := 0; ; turn++ {
		next := r.plans[id].Alias
		if scalar := r.plans[id].Scalar; next == "" && scalar != nil {
			next = scalar.Root
		}
		if next == "" {
			return id, true
		}
		if passed == nil {
			passed = map[ir.TypeID]bool{}
		}
		if passed[id] || turn > len(r.types) {
			return "", false
		}
		passed[id] = true
		id = next
	}
}

// leaf reports whether id is a leaf: a primitive, an enum, a literal, an
// External or an Any at its end, or a union all of whose variants are leaves,
// read through nested unions. An opaque scalar, a read ending at no type and a
// type the registry does not hold are no leaf: the text's list names none.
func (r *arrangementReader) leaf(id ir.TypeID) bool {
	if known, read := r.leaves[id]; read {
		return known
	}
	answer := r.readLeaf(id)
	r.leaves[id] = answer
	return answer
}

// readLeaf walks id and the variants of each union it ends at, reading at most
// [maxArrangementReads] distinct types, id among them, each at its end, and
// reports whether each is a leaf.
// A type past the bound is no leaf: nothing is guessed.
func (r *arrangementReader) readLeaf(id ir.TypeID) bool {
	seen := map[ir.TypeID]bool{}
	pending := []ir.TypeID{id}
	for len(pending) > 0 {
		at := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		end, ended := r.end(at)
		if !ended {
			return false
		}
		if seen[end] {
			continue
		}
		if len(seen) == maxArrangementReads {
			return false
		}
		seen[end] = true
		r.reads++
		variants, leafKind := leafVariants(r.types[end])
		if !leafKind {
			return false
		}
		for _, variant := range variants {
			pending = append(pending, variant.Type.Target)
		}
	}
	return true
}

// leafVariants returns the variants of typeDef where it is a union, and
// whether it is a kind a leaf may end at: a union, whose variants must be
// leaves too, or a primitive, an enum, a literal, an External or an Any.
func leafVariants(typeDef ir.TypeDef) ([]ir.Variant, bool) {
	if ir.IsNilTypeDef(typeDef) {
		return nil, false
	}
	var variants []ir.Variant
	leafKind := false
	switch typed := typeDef.(type) {
	case *ir.Union:
		variants, leafKind = typed.Variants, true
	case *ir.Primitive, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		leafKind = true
	case *ir.Model, *ir.Scalar, *ir.List, *ir.MapT, *ir.Tuple:
		// No other kind is a leaf: an opaque scalar among them.
	default:
	}
	return variants, leafKind
}

// shapesOf returns the shapes id takes: those of each variant where it ends at
// a union, and its end's one shape otherwise.
func (r *arrangementReader) shapesOf(id ir.TypeID) shapes {
	end, ended := r.end(id)
	if !ended {
		return shapeDeeper
	}
	return r.shapesAt(end)
}

// ownShape returns the one shape id takes at its own end, a union read as a
// leaf or as deeper rather than variant by variant.
func (r *arrangementReader) ownShape(id ir.TypeID) shapes {
	end, ended := r.end(id)
	if !ended {
		return shapeDeeper
	}
	if union, isUnion := r.types[end].(*ir.Union); isUnion && union != nil && !r.leaf(end) {
		return shapeDeeper
	}
	return r.shapesAt(end)
}

// shapesAt returns the shapes end, a type no alias or scalar chain reads
// further, takes, reading it once a run.
func (r *arrangementReader) shapesAt(end ir.TypeID) shapes {
	if known, read := r.shapes[end]; read {
		return known
	}
	r.reads++
	var taken shapes
	if union, isUnion := r.types[end].(*ir.Union); isUnion && union != nil {
		taken = r.variantShapes(union)
	} else {
		taken = r.structureShape(end)
	}
	r.shapes[end] = taken
	return taken
}

// variantShapes returns the shapes union's variants take: a leaf for each
// leaf, and for any other its own end's one shape, a list, an object or a
// map, else deeper, as a union holding a structure is none of these.
func (r *arrangementReader) variantShapes(union *ir.Union) shapes {
	var taken shapes
	for _, variant := range union.Variants {
		r.reads++
		if r.leaf(variant.Type.Target) {
			taken |= shapeLeaf
			continue
		}
		taken |= r.ownShape(variant.Type.Target)
	}
	return taken
}

// structureShape returns the shape end takes where it holds leaves alone: a
// leaf itself, a list whose element, a tuple whose elements and rest, a map
// whose value, or a model whose members and catch-all are leaves; else
// shapeDeeper. A map's key is not read, since a key travels as text.
func (r *arrangementReader) structureShape(end ir.TypeID) shapes {
	typeDef := r.types[end]
	if ir.IsNilTypeDef(typeDef) {
		return shapeDeeper
	}
	taken, ofLeaves := shapeDeeper, false
	switch typed := typeDef.(type) {
	case *ir.Primitive, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		taken, ofLeaves = shapeLeaf, true
	case *ir.List:
		taken, ofLeaves = shapeList, r.leaf(typed.ElementType.Target)
	case *ir.Tuple:
		taken, ofLeaves = shapeList, r.allLeaves(typed.ElementTypes) && (typed.Rest == nil || r.leaf(typed.Rest.Target))
	case *ir.MapT:
		taken, ofLeaves = shapeMap, r.leaf(typed.Value.Target)
	case *ir.Model:
		taken, ofLeaves = shapeObject, r.modelOfLeaves(end)
	case *ir.Scalar, *ir.Union:
		// An opaque scalar is deeper: no Root says what its value is. A
		// union's shapes are its variants', which shapesAt reads.
	default:
	}
	if !ofLeaves {
		return shapeDeeper
	}
	return taken
}

// allLeaves reports whether every type refs names is a leaf.
func (r *arrangementReader) allLeaves(refs []ir.TypeRef) bool {
	for _, ref := range refs {
		if !r.leaf(ref.Target) {
			return false
		}
	}
	return true
}

// modelOfLeaves reports whether the model id is one of leaves: it composes no
// entry naming no model, whose contribution the flattening does not hold; the
// type of the declaration each member takes is a leaf; and so is each value of
// the catch-all of every model [ir.CatchAllHolders] reads, a composed one's
// among them.
func (r *arrangementReader) modelOfLeaves(id ir.TypeID) bool {
	if len(r.plans[id].Unflattened) > 0 {
		return false
	}
	flattening := r.flattenings.Flatten(id)
	for i := range flattening.Properties {
		if !r.leaf(flattening.Properties[i].Property.Type.Target) {
			return false
		}
	}
	for _, holder := range ir.CatchAllHolders(r.types, id) {
		if model, isModel := r.types[holder].(*ir.Model); isModel && !r.catchAllOfLeaves(model.AdditionalProperties) {
			return false
		}
	}
	return true
}

// catchAllOfLeaves reports whether the value catchAll names for a key no
// pattern matches, where it names one, and each pattern's value are leaves.
func (r *arrangementReader) catchAllOfLeaves(catchAll *ir.AdditionalProperties) bool {
	if catchAll.Value != nil && !r.leaf(catchAll.Value.Target) {
		return false
	}
	for _, pattern := range catchAll.Patterns {
		if !r.leaf(pattern.Value.Target) {
			return false
		}
	}
	return true
}

// member returns the type of the member path names in id, following it a step
// at a time: each step's type must end at a model whose flattening holds a
// member declared at that PropertyID, whose type the next step reads. It
// returns false where a step names no such member, and id for an empty path.
func (r *arrangementReader) member(id ir.TypeID, path []ir.PropertyID) (ir.TypeID, bool) {
	current := id
	for _, step := range path {
		end, ended := r.end(current)
		if model, isModel := r.types[end].(*ir.Model); !ended || !isModel || model == nil {
			return "", false
		}
		members := r.flattenings.Flatten(end).Properties
		index := slices.IndexFunc(members, func(member ir.FlatProperty) bool { return member.Property.ID == step })
		if index < 0 {
			return "", false
		}
		current = members[index].Property.Type.Target
	}
	return current, true
}

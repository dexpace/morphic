// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// readKey names one reading of a type: what an instance of it holds at the
// property name where object is set, and otherwise what a value of it admits.
type readKey struct {
	id     ir.TypeID
	name   string
	object bool
}

// tagSetMemo remembers what the policy reads of a settled registry
// (schemactx.FixupStore), so a type many settlements ask about is read once a run.
// It reads a type's values, an alias's base, a union's variants and closure,
// and a model's members and composition. Of the settlements, only a fold
// changes any of that, a member's type, and a fold is a completion: it runs
// before every reading, and reports one stored before it as a compiler bug
// (settleMembers.Apply). A model swapped for its map
// (modelRouteSettlement.Apply) holds no member and composes nothing,
// admitting any value either way.
type tagSetMemo struct {
	read  map[readKey]tagSet
	walks componentWalkPool[readKey]
	reads int
}

// tagSetMemoOf returns the run's tagSetMemo, which every copy of
// loweringContext shares.
func tagSetMemoOf(loweringContext schemactx.Context) *tagSetMemo {
	return schemactx.FixupStore(loweringContext, func() *tagSetMemo {
		return &tagSetMemo{read: map[readKey]tagSet{}}
	})
}

// aliasedTypes is the registry a reading reads, and the index of its alias
// chains the settlements are handed (compilerkit.Fixup), through which it
// reads each chain once a run.
type aliasedTypes struct {
	registry ir.TypeRegistry
	aliases  *ir.AliasChainIndex
}

// stored reports whether r holds a reading, which no settlement rewriting
// what one reads may follow (settleMembers.Apply).
func (r *tagSetMemo) stored() bool { return len(r.read) > 0 }

// object returns what an instance of the object flat flattens holds at the
// property name: what its member admits (member, where declared says flat
// declares it, else any value), intersected with what each union it composes
// admits there (conjunctKeys).
func (r *tagSetMemo) object(types aliasedTypes, flat ir.FlattenedModel, member ir.FlatProperty, declared bool, name string) tagSet {
	got := anything()
	if declared {
		got = r.member(types, member)
	}
	for _, readKey := range conjunctKeys(types, flat, name) {
		got = intersectTagSets(got, r.fold(types, readKey))
	}
	return got
}

// modelTag returns what an instance of the model or union id names holds at
// property name, reading each reachable model and union once a run without
// flattening unrelated properties.
func (r *tagSetMemo) modelTag(types aliasedTypes, id ir.TypeID, name string) tagSet {
	if key, ok := instanceKey(types, id, name); ok {
		return r.fold(types, key)
	}
	return anything()
}

// member returns what every declaration of flatProperty admits, as an instance
// satisfies them all: the one it takes and those it overrides.
func (r *tagSetMemo) member(types aliasedTypes, flatProperty ir.FlatProperty) tagSet {
	for _, readKey := range memberKeys(types, flatProperty) {
		r.fold(types, readKey)
	}
	return r.memberOf(types, flatProperty)
}

// fold reads root and each reading it reaches not read yet, once a run, by
// walkComponentsIn rather than by recursion: Tarjan's strongly connected
// components, each read once the components it reaches are (readComponent), so
// a cycle reads alike from wherever it is entered. Each reading is entered
// once, which bounds the walk.
func (r *tagSetMemo) fold(types aliasedTypes, root readKey) tagSet {
	r.reads++
	if got, read := r.read[root]; read {
		return got
	}
	walkComponentsIn(&r.walks, root,
		func(key readKey) []readKey { return children(types, key) },
		func(key readKey) bool { _, read := r.read[key]; return read },
		func(component closedComponent[readKey]) { r.readComponent(types, component.members) })
	return r.read[root]
}

// maxComponentSweeps bounds the sweeps readComponent makes of a component of
// object readings holding a union (styleguide bounded-everything rule). A cycle
// of unions and the objects composing them is read in a few.
const maxComponentSweeps = 64

// readComponent reads the component whose first reading entered is its first
// member. Value readings name only value readings, so a component holds one
// kind. A union on a cycle of unions bounds nothing. A pure-model object
// component intersects every member's own declarations and outside composition
// targets in a single linear pass; one containing a union sweeps from any value
// down.
func (r *tagSetMemo) readComponent(types aliasedTypes, component []readKey) {
	if !component[0].object {
		cycle := make(map[readKey]bool, len(component))
		for _, readKey := range component {
			cycle[readKey] = true
		}
		for _, readKey := range component {
			r.read[readKey] = r.combine(types, readKey, cycle)
		}
		return
	}
	if !slices.ContainsFunc(component, func(key readKey) bool { return unionNode(types.registry, key.id) != nil }) {
		r.settleModelComponent(types, component)
		return
	}
	r.sweep(types, component)
}

// settleModelComponent computes the exact intersection for a strongly
// connected component containing models only: every member reaches every other
// member, so all members share one tagSet.
func (r *tagSetMemo) settleModelComponent(types aliasedTypes, component []readKey) {
	inComp := make(map[readKey]bool, len(component))
	for _, key := range component {
		inComp[key] = true
	}
	got := anything()
	for _, key := range component {
		r.reads++
		model := modelNode(types.registry, key.id)
		for _, propType := range modelOwnTagTypes(model, key.name) {
			r.reads++
			got = intersectTagSets(got, r.refOf(types, propType))
		}
		for _, compKey := range modelCompositionKeys(types, model, key.name) {
			r.reads++
			if !inComp[compKey] {
				got = intersectTagSets(got, r.read[compKey])
			}
		}
	}
	for _, key := range component {
		r.read[key] = got
	}
}

// sweep reads each member of the component of object readings off what the
// sweep before read, the first off any value, until a sweep changes none or
// maxComponentSweeps are made.
func (r *tagSetMemo) sweep(types aliasedTypes, component []readKey) {
	for _, readKey := range component {
		r.read[readKey] = anything()
	}
	next := make([]tagSet, len(component))
	for range maxComponentSweeps {
		for i, readKey := range component {
			next[i] = r.combine(types, readKey, nil)
		}
		changed := false
		for i, readKey := range component {
			if !sameSet(next[i], r.read[readKey]) {
				r.read[readKey], changed = next[i], true
			}
		}
		if !changed {
			return
		}
	}
}

// sameSet reports whether a and b admit the same.
func sameSet(a, b tagSet) bool {
	return a.closed == b.closed && a.null == b.null && slices.Equal(a.strings, b.strings)
}

// combine returns what the reading key admits once each reading it names is
// read, or is in its component and read as far as readComponent has. A value
// reading naming a union in cycle, its component, bounds nothing.
func (r *tagSetMemo) combine(types aliasedTypes, key readKey, cycle map[readKey]bool) tagSet {
	r.reads++
	if !key.object {
		union := unionNode(types.registry, key.id)
		sets := make([]tagSet, len(union.Variants))
		for i, variant := range union.Variants {
			if id := throughAliases(types.aliases, variant.Type.Target); cycle[readKey{id: id}] {
				return anything() // a union on a cycle of unions bounds nothing
			}
			sets[i] = r.refOf(types, variant.Type)
		}
		return closedUnionTagSets(union, sets)
	}
	if union := unionNode(types.registry, key.id); union != nil {
		sets := make([]tagSet, len(union.Variants))
		for i, variant := range union.Variants {
			sets[i] = anything()
			if readKey, ok := instanceKey(types, variant.Type.Target, key.name); ok {
				sets[i] = r.read[readKey]
			}
		}
		return closedUnionTagSets(union, sets)
	}
	got := anything()
	model := modelNode(types.registry, key.id) // a model's, as no object reading keys another node
	for _, propType := range modelOwnTagTypes(model, key.name) {
		got = intersectTagSets(got, r.refOf(types, propType))
	}
	for _, compKey := range modelCompositionKeys(types, model, key.name) {
		got = intersectTagSets(got, r.read[compKey])
	}
	return got
}

// closedUnionTagSets is unionTagSets over the variants of union, or any value
// for a union not closed.
func closedUnionTagSets(union *ir.Union, sets []tagSet) tagSet {
	if !union.Closed {
		return anything()
	}
	return unionTagSets(sets)
}

// refOf returns what a value typeRef names admits, read through alias scalars,
// with the null typeRef admits: what the value reading of a union holds, which
// fold must have read, and leaf's for any other node, read once a run, as many
// declarations name one Enum.
func (r *tagSetMemo) refOf(types aliasedTypes, typeRef ir.TypeRef) tagSet {
	id := throughAliases(types.aliases, typeRef.Target)
	keyRead := readKey{id: id}
	got, read := r.read[keyRead]
	if !read { // no union, which fold reads first
		got = leaf(types.registry[id])
		r.read[keyRead] = got
	}
	got.null = got.null || typeRef.Nullable
	return got
}

// memberOf returns what every declaration of flatProperty admits, each as refOf
// reads it.
func (r *tagSetMemo) memberOf(types aliasedTypes, flatProperty ir.FlatProperty) tagSet {
	got := r.refOf(types, flatProperty.Property.Type)
	for _, propertyDecl := range flatProperty.Overridden {
		got = intersectTagSets(got, r.refOf(types, propertyDecl.Property.Type))
	}
	return got
}

// children returns the readings keyRead names directly: a union's variants
// that are unions, for a value reading; and for an object reading, a union's
// variants that are models or unions, or a model's own tag property unions and
// its direct Base, Implements, and Mixins targets that are models or unions.
func children(types aliasedTypes, keyRead readKey) []readKey {
	var kids []readKey
	if union := unionNode(types.registry, keyRead.id); union != nil {
		for _, variant := range union.Variants {
			if !keyRead.object {
				if id := throughAliases(types.aliases, variant.Type.Target); unionNode(types.registry, id) != nil {
					kids = append(kids, readKey{id: id})
				}
			} else if kid, ok := instanceKey(types, variant.Type.Target, keyRead.name); ok {
				kids = append(kids, kid)
			}
		}
		return kids
	}
	model := modelNode(types.registry, keyRead.id) // a model's, as no object reading keys another node
	for _, propType := range modelOwnTagTypes(model, keyRead.name) {
		if id := throughAliases(types.aliases, propType.Target); unionNode(types.registry, id) != nil {
			kids = append(kids, readKey{id: id})
		}
	}
	return append(kids, modelCompositionKeys(types, model, keyRead.name)...)
}

// modelOwnTagTypes returns the declared Types of model's own properties whose
// effective wire name equals name.
func modelOwnTagTypes(model *ir.Model, name string) []ir.TypeRef {
	var out []ir.TypeRef
	for i := range model.Properties {
		if model.Properties[i].EffectiveWireName() == name {
			out = append(out, model.Properties[i].Type)
		}
	}
	return out
}

// modelCompositionKeys returns the object readings at name for each Base,
// Implements, and Mixins entry of model naming a model or union through alias
// scalars.
func modelCompositionKeys(types aliasedTypes, model *ir.Model, name string) []readKey {
	var keys []readKey
	addRef := func(ref ir.TypeRef) {
		if key, ok := instanceKey(types, ref.Target, name); ok {
			keys = append(keys, key)
		}
	}
	if model.Base != nil {
		addRef(*model.Base)
	}
	for _, impl := range model.Implements {
		addRef(impl)
	}
	for _, mixin := range model.Mixins {
		addRef(mixin)
	}
	return keys
}

// memberKeys returns the value readings of the unions flatProperty's
// declarations name.
func memberKeys(types aliasedTypes, flatProperty ir.FlatProperty) []readKey {
	var keys []readKey
	for _, typeRef := range append([]ir.TypeRef{flatProperty.Property.Type}, declTypes(flatProperty.Overridden)...) {
		if id := throughAliases(types.aliases, typeRef.Target); unionNode(types.registry, id) != nil {
			keys = append(keys, readKey{id: id})
		}
	}
	return keys
}

// declTypes returns the type each of decls declares.
func declTypes(decls []ir.PropertyDecl) []ir.TypeRef {
	types := make([]ir.TypeRef, len(decls))
	for i, propertyDecl := range decls {
		types[i] = propertyDecl.Property.Type
	}
	return types
}

// conjunctKeys returns the object readings at the property name of the unions
// flat's composition names, read through alias scalars. One not closed admits
// any value (closedUnionTagSets), which bounds nothing it is intersected with.
func conjunctKeys(types aliasedTypes, flat ir.FlattenedModel, name string) []readKey {
	var keys []readKey
	for _, id := range flat.Unflattened {
		target := throughAliases(types.aliases, id)
		if unionNode(types.registry, target) != nil {
			keys = append(keys, readKey{id: target, name: name, object: true})
		}
	}
	return keys
}

// instanceKey returns the object reading at the property name of the type id
// names, read through alias scalars, where it is a model or a union,
// which an instance of an object can be.
func instanceKey(types aliasedTypes, id ir.TypeID, name string) (readKey, bool) {
	target := throughAliases(types.aliases, id)
	typeDef := types.registry[target]
	return readKey{id: target, name: name, object: true}, isKind(typeDef, ir.KindModel) || isKind(typeDef, ir.KindUnion)
}

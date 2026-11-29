// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/ir"
)

// readKey names one reading of a type: what an instance of it holds at the
// property name where object is set, and otherwise what a value of it admits.
type readKey struct {
	id     ir.TypeID
	name   string
	object bool
}

// tagReadings remembers what the policy reads of a settled registry
// (lowering.Settled), so a type many settlements ask about is read once a run.
// It reads a type's values, an alias's base, a union's variants and closure,
// and a model's members and composition. Of the settlements, only a fold
// changes any of that, a member's type, and a fold is a completion: it runs
// before every reading, and reports one stored before it as a compiler bug
// (modelFields.Settle). A model swapped for its map (besideUnionDiscriminator)
// holds no member and composes nothing, admitting any value either way.
type tagReadings struct {
	read map[readKey]tagSet
	// c is the run's context, whose alias index the readings read chains
	// through (RunAliasChainIndex).
	c lowering.Ctx
}

// readingsOf returns the run's tagReadings, which every copy of loweringContext
// shares.
func readingsOf(loweringContext lowering.Ctx) *tagReadings {
	return lowering.Settled(loweringContext, func() *tagReadings {
		return &tagReadings{read: map[readKey]tagSet{}, c: loweringContext}
	})
}

// tagRegistry is the registry a reading reads, and the run's index of its
// alias chains (RunAliasChainIndex), through which it reads each chain once.
type tagRegistry struct {
	types   ir.TypeRegistry
	aliases *ir.AliasChainIndex
}

// over returns the registry reg as the readings read it.
func (r *tagReadings) over(reg ir.TypeRegistry) tagRegistry {
	return tagRegistry{types: reg, aliases: RunAliasChainIndex(r.c, reg)}
}

// stored reports whether r holds a reading, which no settlement rewriting
// what one reads may follow (modelFields.Settle).
func (r *tagReadings) stored() bool { return len(r.read) > 0 }

// object returns what an instance of the object flat flattens holds at the
// property name: what its member admits (member, or any value where ok is
// false, as it declares none), met with what each union it composes admits
// there (conjunctKeys).
func (r *tagReadings) object(reg ir.TypeRegistry, flat ir.Flattening, member ir.FlatProperty, ok bool, name string) tagSet {
	got := anything()
	if ok {
		got = r.member(reg, member)
	}
	for _, readKey := range conjunctKeys(r.over(reg), flat, name) {
		got = meet(got, r.fold(reg, readKey))
	}
	return got
}

// member returns what every declaration of flatProperty admits, as an instance
// meets them all: the one it takes and those it overrides.
func (r *tagReadings) member(reg ir.TypeRegistry, flatProperty ir.FlatProperty) tagSet {
	tags := r.over(reg)
	for _, readKey := range memberKeys(tags, flatProperty) {
		r.fold(reg, readKey)
	}
	return r.memberOf(tags, flatProperty)
}

// fold reads root and each reading it reaches not read yet, once a run, on
// stacks of its own rather than by recursion: Tarjan's strongly connected
// components, each read once the components it reaches are (readComponent),
// so a cycle reads alike from wherever it is entered. Each reading is entered
// once, which bounds the walk.
func (r *tagReadings) fold(types ir.TypeRegistry, root readKey) tagSet {
	if got, read := r.read[root]; read {
		return got
	}
	reg := r.over(types)
	componentWalkValue := componentWalk{index: map[readKey]int{}, low: map[readKey]int{}, opened: map[readKey]readFrame{}}
	componentWalkValue.enter(reg, root)
	for len(componentWalkValue.path) > 0 {
		readFrame := &componentWalkValue.path[len(componentWalkValue.path)-1]
		if readFrame.next < len(readFrame.kids) {
			kid := readFrame.kids[readFrame.next]
			readFrame.next++
			if _, read := r.read[kid]; read {
				continue
			}
			if _, seen := componentWalkValue.index[kid]; !seen {
				componentWalkValue.enter(reg, kid)
				continue
			}
			componentWalkValue.low[readFrame.key] = min(componentWalkValue.low[readFrame.key], componentWalkValue.index[kid]) // on the stack, as no component holding it is read
			continue
		}
		done := componentWalkValue.leave()
		if componentWalkValue.low[done.key] == componentWalkValue.index[done.key] {
			r.readComponent(reg, &componentWalkValue, done.key)
		}
	}
	return r.read[root]
}

// maxComponentSweeps bounds the sweeps readComponent makes of a component of
// object readings (styleguide bounded-everything rule). A cycle of unions and
// the objects composing them, as a union listing subtypes that compose it, is
// read in a few.
const maxComponentSweeps = 64

// readComponent reads the component whose first reading entered is root, off
// the walk's stack. Value readings name only value readings, so a component
// holds one kind. A union on a cycle of unions bounds nothing, as a value
// another member admits is taken as any. Object readings meet and join, which
// keep their order, so each sweep reads every member off the sweep before,
// from any value down: each is sound, the last is the answer, and none turns
// on the order of the members.
func (r *tagReadings) readComponent(reg tagRegistry, componentWalkValue *componentWalk, root readKey) {
	i := len(componentWalkValue.stack) - 1
	for componentWalkValue.stack[i] != root {
		i--
	}
	component := componentWalkValue.stack[i:]
	if root.object {
		r.sweep(reg, componentWalkValue, component)
	} else {
		cycle := make(map[readKey]bool, len(component))
		for _, readKey := range component {
			cycle[readKey] = true
		}
		for _, readKey := range component {
			r.read[readKey] = r.combine(reg, componentWalkValue.opened[readKey], cycle)
		}
	}
	for _, readKey := range component {
		delete(componentWalkValue.opened, readKey)
	}
	componentWalkValue.stack = componentWalkValue.stack[:i]
}

// sweep reads each member of the component of object readings off what the
// sweep before read, the first off any value, until a sweep changes none or
// maxComponentSweeps are made.
func (r *tagReadings) sweep(reg tagRegistry, componentWalkValue *componentWalk, component []readKey) {
	for _, readKey := range component {
		r.read[readKey] = anything()
	}
	next := make([]tagSet, len(component))
	for range maxComponentSweeps {
		for i, readKey := range component {
			next[i] = r.combine(reg, componentWalkValue.opened[readKey], nil)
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

// combine returns what the reading readFrameValue opened admits, once each
// reading it names is read, or is in its component and read as far as
// readComponent has. A value reading naming a union in cycle, its component,
// bounds nothing.
func (r *tagReadings) combine(reg tagRegistry, readFrameValue readFrame, cycle map[readKey]bool) tagSet {
	if !readFrameValue.key.object {
		union := unionNode(reg.types, readFrameValue.key.id)
		sets := make([]tagSet, len(union.Variants))
		for i, variant := range union.Variants {
			if id, _ := throughAliases(reg.aliases, variant.Type.Target); cycle[readKey{id: id}] {
				return anything() // a union on a cycle of unions bounds nothing
			}
			sets[i] = r.refOf(reg.types, variant.Type)
		}
		return closedJoin(union, sets)
	}
	if union := unionNode(reg.types, readFrameValue.key.id); union != nil {
		sets := make([]tagSet, len(union.Variants))
		for i, variant := range union.Variants {
			sets[i] = anything()
			if readKey, ok := instanceKey(reg, variant.Type.Target, readFrameValue.key.name); ok {
				sets[i] = r.read[readKey]
			}
		}
		return closedJoin(union, sets)
	}
	got := anything() // a model's, as no object reading keys another node
	if flatProperty, ok := flatMember(readFrameValue.flat, readFrameValue.key.name); ok {
		got = r.memberOf(reg, flatProperty)
	}
	for _, readKey := range conjunctKeys(reg, readFrameValue.flat, readFrameValue.key.name) {
		got = meet(got, r.read[readKey])
	}
	return got
}

// closedJoin is join over the variants of union, or any value for a union not
// closed.
func closedJoin(union *ir.Union, sets []tagSet) tagSet {
	if !union.Closed {
		return anything()
	}
	return join(sets)
}

// refOf returns what a value typeRef names admits, read through alias scalars,
// with the null typeRef or an alias it is read through admits: what the value
// reading of a union holds, which fold must have read, and leaf's for any other
// node, read once a run, as many declarations name one Enum.
func (r *tagReadings) refOf(types ir.TypeRegistry, typeRef ir.TypeRef) tagSet {
	reg := r.over(types)
	id, null := throughAliases(reg.aliases, typeRef.Target)
	readKeyValue := readKey{id: id}
	got, read := r.read[readKeyValue]
	if !read { // no union, which fold reads first
		got = leaf(reg.types[id])
		r.read[readKeyValue] = got
	}
	got.null = got.null || null || typeRef.Nullable
	return got
}

// memberOf returns what every declaration of flatProperty admits, each as refOf
// reads it.
func (r *tagReadings) memberOf(reg tagRegistry, flatProperty ir.FlatProperty) tagSet {
	got := r.refOf(reg.types, flatProperty.Property.Type)
	for _, propertyDecl := range flatProperty.Overridden {
		got = meet(got, r.refOf(reg.types, propertyDecl.Property.Type))
	}
	return got
}

// componentWalk is fold's state: Tarjan's index and low link of each reading
// entered, its stack, the path of readings being entered, and what each
// reading entered and not yet read named.
type componentWalk struct {
	index, low map[readKey]int
	stack      []readKey
	path       []readFrame
	opened     map[readKey]readFrame
}

// readFrame is a reading entered: the readings it names, how many of them the
// walk has visited, and, for an object reading of a model, its flattening.
type readFrame struct {
	key  readKey
	kids []readKey
	next int
	flat ir.Flattening
}

// enter numbers readKeyValue, stacks it, and puts what it names on the path.
func (w *componentWalk) enter(reg tagRegistry, readKeyValue readKey) {
	w.index[readKeyValue], w.low[readKeyValue] = len(w.index), len(w.index)
	w.stack = append(w.stack, readKeyValue)
	w.path = append(w.path, readFrame{key: readKeyValue, kids: nil})
	readFrameValue := &w.path[len(w.path)-1]
	readFrameValue.kids, readFrameValue.flat = children(reg, readKeyValue)
}

// leave takes the reading every kid of which is visited off the path, keeps
// what it named for its component, and passes its low link to its parent.
func (w *componentWalk) leave() readFrame {
	done := w.path[len(w.path)-1]
	w.path = w.path[:len(w.path)-1]
	w.opened[done.key] = done
	if len(w.path) > 0 {
		parent := w.path[len(w.path)-1].key
		w.low[parent] = min(w.low[parent], w.low[done.key])
	}
	return done
}

// children returns the readings readKeyValue names, and a model's flattening
// for an object reading of one: a union's variants that are unions, for a value
// reading; and for an object reading, a model's member's declarations that are
// unions and the closed unions it composes, or a union's variants that are
// models or unions.
func children(reg tagRegistry, readKeyValue readKey) ([]readKey, ir.Flattening) {
	var kids []readKey
	if union := unionNode(reg.types, readKeyValue.id); union != nil {
		for _, variant := range union.Variants {
			if !readKeyValue.object {
				if id, _ := throughAliases(reg.aliases, variant.Type.Target); unionNode(reg.types, id) != nil {
					kids = append(kids, readKey{id: id})
				}
			} else if kid, ok := instanceKey(reg, variant.Type.Target, readKeyValue.name); ok {
				kids = append(kids, kid)
			}
		}
		return kids, ir.Flattening{}
	}
	flat := ir.FlattenedProperties(reg.types, readKeyValue.id) // a model's, as no other reading keys another node
	if flatProperty, ok := flatMember(flat, readKeyValue.name); ok {
		kids = memberKeys(reg, flatProperty)
	}
	return append(kids, conjunctKeys(reg, flat, readKeyValue.name)...), flat
}

// memberKeys returns the value readings of the unions flatProperty's
// declarations name.
func memberKeys(reg tagRegistry, flatProperty ir.FlatProperty) []readKey {
	var keys []readKey
	for _, typeRef := range append([]ir.TypeRef{flatProperty.Property.Type}, declTypes(flatProperty.Overridden)...) {
		if id, _ := throughAliases(reg.aliases, typeRef.Target); unionNode(reg.types, id) != nil {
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
// any value (closedJoin), which bounds nothing it is met with.
func conjunctKeys(reg tagRegistry, flat ir.Flattening, name string) []readKey {
	var keys []readKey
	for _, id := range flat.Unflattened {
		target, _ := throughAliases(reg.aliases, id)
		if unionNode(reg.types, target) != nil {
			keys = append(keys, readKey{id: target, name: name, object: true})
		}
	}
	return keys
}

// instanceKey returns the object reading at the property name of the type id
// stands for, read through alias scalars, where it is a model or a union,
// which an instance of an object can be.
func instanceKey(reg tagRegistry, id ir.TypeID, name string) (readKey, bool) {
	target, _ := throughAliases(reg.aliases, id)
	td := reg.types[target]
	return readKey{id: target, name: name, object: true}, isKind(td, ir.KindModel) || isKind(td, ir.KindUnion)
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "reflect"

// typeHolders maps each type a [Document] reaches to the types holding a value
// of it directly, as the IR's Go types declare them. It is derived once, as the
// package starts, and never written. The finite set of types the package
// declares bounds the walk that derives it.
var typeHolders = typeHoldersFrom(reflect.TypeFor[*Document]())

// typeHoldersFrom derives typeHolders from root.
func typeHoldersFrom(root reflect.Type) map[reflect.Type][]reflect.Type {
	holders := map[reflect.Type][]reflect.Type{}
	pending := []reflect.Type{root}
	for len(pending) > 0 {
		holder := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, held := range heldTypes(holder) {
			if _, met := holders[held]; !met {
				pending = append(pending, held)
			}
			holders[held] = append(holders[held], holder)
		}
	}
	return holders
}

// heldTypes returns the types a value of type t holds directly. An interface
// holds what implements it: [TypeDef], the one interface a Document holds, is
// read through newTypeDefByKind, the single source of truth for kind dispatch.
func heldTypes(t reflect.Type) []reflect.Type {
	var held []reflect.Type
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		held = append(held, t.Elem())
	case reflect.Map:
		held = append(held, t.Key(), t.Elem())
	case reflect.Struct:
		for field := range t.Fields() {
			held = append(held, field.Type)
		}
	case reflect.Interface:
		for _, newTypeDef := range newTypeDefByKind {
			held = append(held, reflect.TypeOf(newTypeDef()))
		}
	default: // no other kind holds a value of another type
	}
	return held
}

// TypesHolding returns every type a [Document] reaches of which a value can
// hold, at any depth, a value of one of targets. A [Visitor] that looks for
// those alone asks for the children of no other value, and so is shown nothing
// beside the paths to them. It reads the IR's types rather than a list kept by
// hand, so a field that comes to hold a target is on a path the moment it
// exists. A target is among them only where it holds another.
func TypesHolding(targets ...reflect.Type) map[reflect.Type]bool {
	holding := map[reflect.Type]bool{}
	pending := append([]reflect.Type(nil), targets...)
	for len(pending) > 0 {
		held := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, holder := range typeHolders[held] {
			if !holding[holder] {
				holding[holder] = true
				pending = append(pending, holder)
			}
		}
	}
	return holding
}

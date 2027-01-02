// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"reflect"
	"slices"
	"strconv"
)

var (
	_ Visitor         = (*EmptyReferences)(nil)
	_ FilteredVisitor = (*EmptyReferences)(nil)
)

// EmptyReference is one position holding no ID where its position requires one.
type EmptyReference struct {
	// IDType is the Go type of the ID the position holds.
	IDType reflect.Type
	// Path locates the position, as [WalkDocument] spells it.
	Path string
	// locator is set for a Discriminator.Property that is empty while nothing
	// else locates the tag: what it lacks is a way to find the tag rather than
	// a property in particular, which Message says.
	locator bool
}

// Code is the diagnostic code of r: ir/empty-<noun>-ref, the noun naming its
// class as [EntityKindName] does.
func (r EmptyReference) Code() string {
	return "ir/empty-" + EntityKindName(r.IDType) + "-ref"
}

// Message says what is wrong at r, in the one wording every checker reports.
func (r EmptyReference) Message() string {
	if r.locator {
		return "discriminator names no tag property, and neither PropertyName nor TupleElementIndex locates the tag instead"
	}
	return EntityKindName(r.IDType) + " reference is empty, and this position has no empty form"
}

// EmptyReferences collects, as a [Visitor], every [EmptyReference] its walk
// reaches, so every checker reads one table of which positions admit an empty
// ID. A position the table does not list is held as a reference. A path is
// spelled only for an empty reference, so a sound value costs nothing once its
// type has been met. The zero EmptyReferences is ready for one walk on one
// goroutine.
//
// An entity's own ID, a registry's keys and TypeRef.Target are not read here:
// other checks hold them.
type EmptyReferences struct {
	fields  map[reflect.Type][]refField
	ranging entryStack
	found   []EmptyReference
}

// WalkFilter names the values Visit reads: structs alone, since every checked
// reference position is a struct field.
func (*EmptyReferences) WalkFilter() WalkFilter {
	return WalkFilter{Kinds: WalkStructs}
}

// Visit records each empty reference a field of value holds, where value is a
// struct, and asks for value's children either way.
func (e *EmptyReferences) Visit(value reflect.Value, at WalkPath) bool {
	if value.Kind() != reflect.Struct {
		return true
	}
	byType, seen := e.fields[value.Type()]
	if !seen {
		if e.fields == nil {
			e.fields = map[reflect.Type][]refField{}
		}
		byType = idFieldsOf(value.Type(), idClasses)
		e.fields[value.Type()] = byType
	}
	for _, refField := range byType {
		e.appendEmpty(value, refField, at)
	}
	return true
}

// List returns the empty references the walk reached, in the order it reached
// them, the entries of one map in key order.
func (e *EmptyReferences) List() []EmptyReference {
	return slices.Clone(e.found)
}

// appendEmpty records each empty ID the field refField of owner holds; at
// is where owner sits.
func (e *EmptyReferences) appendEmpty(owner reflect.Value, refField refField, at WalkPath) {
	field := owner.Field(refField.index)
	switch refField.shape {
	case idScalar:
		if field.String() == "" && !emptyAllowed(owner, refField.rule) {
			e.record(refField, fieldPath(at, refField), refField.rule == idLocator)
		}
	case idPointer:
		if !field.IsNil() && field.Elem().String() == "" {
			e.record(refField, fieldPath(at, refField), false)
		}
	case idSlice:
		for i := range field.Len() {
			if field.Index(i).String() == "" {
				e.record(refField, fieldPath(at, refField)+"["+strconv.Itoa(i)+"]", false)
			}
		}
	case idMapKey:
		if field.MapIndex(reflect.Zero(field.Type().Key())).IsValid() {
			e.record(refField, fieldPath(at, refField)+"[]"+MapKeySuffix, false)
		}
	case idMap:
		e.appendEmptyValues(field, refField, at)
	}
}

// appendEmptyValues records each empty ID the map value, the field refField of
// the struct at at, holds as a value, in key order, as the walk ranges the map.
func (e *EmptyReferences) appendEmptyValues(value reflect.Value, refField refField, at WalkPath) {
	if value.Len() == 0 {
		return
	}
	frame := e.ranging.push(value)
	for _, entry := range e.ranging.entries[frame.base:frame.end] {
		if entry.value.String() == "" {
			e.record(refField, fieldPath(at, refField)+"["+string(entry.appendLabel(nil))+"]", false)
		}
	}
	e.ranging.pop(frame)
}

// record keeps one empty reference of refField's class at path.
func (e *EmptyReferences) record(refField refField, path string, locator bool) {
	e.found = append(e.found, EmptyReference{IDType: refField.class, Path: path, locator: locator})
}

// fieldPath spells the field refField of the struct at structPath, as the
// walk spells it.
func fieldPath(structPath WalkPath, refField refField) string {
	return structPath.String() + "." + refField.name
}

// emptyAllowed reports whether an empty scalar at a position under rule is the
// position's documented "none".
func emptyAllowed(owner reflect.Value, rule idRule) bool {
	switch rule {
	case idOptional:
		return true
	case idLocator:
		return owner.FieldByName("PropertyName").String() != "" || !owner.FieldByName("TupleElementIndex").IsNil()
	case idRequired, idElsewhere:
		// A reference has no empty form, and idFieldsOf reads no position
		// another check holds.
	}
	return false
}

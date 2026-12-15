// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irtest

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/dexpace/morphic/ir"
)

// fillDepth is how many times Fill enters one struct type on a single path,
// which is how deep it nests ir.Value.
const fillDepth = 3

// Fill populates the value v points to, for a test that must reach every field
// the IR declares: each ir.TypeID gets an ID no other has, every pointer is
// allocated, and every slice and string-keyed map gets one element. Numbers,
// bools, byte slices, other maps and other strings are left zero. It fails the
// test unless v is a non-nil pointer.
func Fill(t *testing.T, target any) {
	t.Helper()
	fill(t, target)
}

// fill holds Fill's logic against the minimal testingT surface, so its refusal
// can be driven by a stub.
func fill(testingT testingT, target any) {
	testingT.Helper()
	rv := reflect.ValueOf(target)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		testingT.Fatalf("irtest: fill: want a non-nil pointer, got %T", target)
	}
	filler := &filler{stack: map[reflect.Type]int{}}
	filler.fill(rv.Elem())
}

// typeIDType is the reflect.Type of ir.TypeID.
var typeIDType = reflect.TypeFor[ir.TypeID]()

// filler is one Fill: the type IDs and map keys handed out so far, and how many
// times each struct type is entered on the current path.
type filler struct {
	next, keys int
	stack      map[reflect.Type]int
}

// id returns the next distinct type ID.
func (f *filler) id() string {
	f.next++
	return fmt.Sprintf("type/filled-%d", f.next)
}

// fill populates v by its kind.
func (f *filler) fill(value reflect.Value) {
	switch value.Kind() {
	case reflect.String:
		if value.Type() == typeIDType {
			value.SetString(f.id())
		}
	case reflect.Pointer:
		value.Set(reflect.New(value.Type().Elem()))
		f.fill(value.Elem())
	case reflect.Struct:
		f.fillStruct(value)
	case reflect.Slice:
		if value.Type().Elem().Kind() == reflect.Uint8 {
			return
		}
		value.Set(reflect.MakeSlice(value.Type(), 1, 1))
		f.fill(value.Index(0))
	case reflect.Map:
		f.fillMap(value)
	default:
		// Numbers, bools and the like carry no TypeID.
	}
}

// fillStruct populates v's exported fields, unless its type is already entered
// fillDepth times on this path.
func (f *filler) fillStruct(value reflect.Value) {
	structType := value.Type()
	if f.stack[structType] >= fillDepth {
		return
	}
	f.stack[structType]++
	defer func() { f.stack[structType]-- }()
	for i := range value.NumField() {
		if structType.Field(i).IsExported() {
			f.fill(value.Field(i))
		}
	}
}

// fillMap gives v one entry when its keys are strings, under a key no other map
// of the fill uses: a type ID when the key is one, and otherwise "keyN".
func (f *filler) fillMap(value reflect.Value) {
	if value.Type().Key().Kind() != reflect.String {
		return
	}
	key := reflect.New(value.Type().Key()).Elem()
	if key.Type() == typeIDType {
		key.SetString(f.id())
	} else {
		f.keys++
		key.SetString(fmt.Sprintf("key%d", f.keys))
	}
	element := reflect.New(value.Type().Elem()).Elem()
	f.fill(element)
	value.Set(reflect.MakeMap(value.Type()))
	value.SetMapIndex(key, element)
}

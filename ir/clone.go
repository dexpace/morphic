// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "reflect"

// cloneNode returns a deep copy of node, a non-nil pointer to a node or a
// TypeDef holding one, sharing no pointer, slice or map with it, or false for
// one nesting past [MaxWalkDepth] levels, where the copy stops. Map entries are
// read into ranging.
//
// The copy is by reflection, as [WalkDocument] is, so a field added to the IR is
// copied the moment it exists. Aliasing is kept: a pointer, a map, or a slice
// of one length node reaches twice is copied once, and a cycle comes out as the
// same cycle.
func cloneNode[N any](node N, ranging *entryStack) (N, bool) {
	cloner := cloner{copies: map[refKey]reflect.Value{}, ranging: ranging}
	nodeValue := reflect.ValueOf(node)
	out := reflect.New(nodeValue.Type()).Elem()
	cloner.fill(out, nodeValue, 0)
	var cloned N
	if cloner.truncated {
		return cloned, false
	}
	reflect.ValueOf(&cloned).Elem().Set(out) // out has node's concrete type
	return cloned, true
}

// cloner is one deep copy: the copy made of each reference it has met, keyed
// as the walk keys one, the stack holding the entries of the maps it is
// copying, and whether the depth cap cut it short.
//
// The stack is held by pointer: escape analysis does not tell fields apart, so
// a stack inside the cloner would move copies onto the heap with it.
type cloner struct {
	copies    map[refKey]reflect.Value
	ranging   *entryStack
	truncated bool
}

// fill sets dst, a settable value of value's type, to a copy of value sharing
// no reference with it. depth counts the steps from the root as [WalkDocument]
// counts them, and maps are copied in the walk's key order, so which path
// copies a shared reference, and so whether the cap cuts a copy, is fixed.
//
// No interface sits below a node an edit copies, which
// TestEditor_CopiesEveryIRTypeWhole holds the IR to, so one would be shared
// rather than copied.
func (c *cloner) fill(dst, value reflect.Value, depth int) {
	if depth > MaxWalkDepth {
		c.truncated = true
		return
	}
	switch value.Kind() {
	case reflect.Pointer:
		c.pointer(dst, value, depth)
	case reflect.Struct:
		c.fields(dst, value, depth)
	case reflect.Slice:
		c.slice(dst, value, depth)
	case reflect.Map:
		c.entries(dst, value, depth)
	default:
		dst.Set(value) // a value of any other kind the IR declares holds no reference
	}
}

// pointer copies what a non-nil pointer points at, once per pointer. The copy
// is recorded before its target is filled in, so a cycle back to it ends.
func (c *cloner) pointer(dst, value reflect.Value, depth int) {
	if value.IsNil() {
		dst.Set(value)
		return
	}
	key := refKey{typ: value.Type(), ptr: value.Pointer()}
	if made, met := c.copies[key]; met {
		dst.Set(made)
		return
	}
	out := reflect.New(value.Type().Elem())
	c.copies[key] = out
	dst.Set(out)
	c.fill(out.Elem(), value.Elem(), depth+1)
}

// fields copies a struct. Assigning it whole copies every field holding no
// reference, so only the others are filled again. Every field can be set,
// since TestEditor_CopiesEveryIRTypeWhole holds the IR to exporting each.
func (c *cloner) fields(dst, value reflect.Value, depth int) {
	dst.Set(value)
	// Indexed: ranging over v.Fields() puts the loop body on the heap for every
	// struct copied.
	for i := range value.NumField() {
		if field := dst.Field(i); holdsReference(field.Kind()) {
			c.fill(field, value.Field(i), depth+1)
		}
	}
}

// slice copies a non-nil slice into a new backing array of its length, once
// per slice the walk would key as one.
func (c *cloner) slice(dst, value reflect.Value, depth int) {
	if value.IsNil() {
		dst.Set(value)
		return
	}
	key := refKey{typ: value.Type(), ptr: value.Pointer(), n: value.Len()}
	if made, met := c.copies[key]; met {
		dst.Set(made)
		return
	}
	out := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
	c.copies[key] = out
	dst.Set(out)
	if !holdsReference(value.Type().Elem().Kind()) {
		reflect.Copy(out, value)
		return
	}
	for i := range value.Len() {
		c.fill(out.Index(i), value.Index(i), depth+1)
	}
}

// entries copies a non-nil map, once per map. A key is kept as it is, since
// every key type the IR declares is a string or an integer. Each value is
// filled into one holder, which SetMapIndex copies into the map: fill
// overwrites it whole, unless the depth cap cuts the copy, which is then
// discarded.
func (c *cloner) entries(dst, source reflect.Value, depth int) {
	if source.IsNil() {
		dst.Set(source)
		return
	}
	key := refKey{typ: source.Type(), ptr: source.Pointer()}
	if made, met := c.copies[key]; met {
		dst.Set(made)
		return
	}
	out := reflect.MakeMapWithSize(source.Type(), source.Len())
	c.copies[key] = out
	dst.Set(out)
	entryFrame := c.ranging.push(source)
	value := reflect.New(source.Type().Elem()).Elem()
	for i := entryFrame.base; i < entryFrame.end; i++ {
		// Indexed afresh: a nested map can move the stack while stacking its own.
		mapEntry := c.ranging.entries[i]
		c.fill(value, mapEntry.value, depth+1)
		out.SetMapIndex(mapEntry.key, value)
	}
	c.ranging.pop(entryFrame)
}

// holdsReference reports whether a value of kind k can hold a pointer, slice or
// map, and so has to be filled rather than assigned.
func holdsReference(k reflect.Kind) bool {
	switch k {
	case reflect.Pointer, reflect.Struct, reflect.Slice, reflect.Map:
		return true
	default:
		return false
	}
}

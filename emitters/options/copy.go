// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"encoding/json/v2"
	"fmt"
	"reflect"

	"github.com/dexpace/morphic/jsonerror"
)

// copyThroughJSON returns a copy of value sharing no map, slice or pointer with
// it, made through value's own JSON form, which is what a configuration is: what
// that form leaves out is no part of the copy, and a pointer it writes null at is
// nil. What value holds at its zero the copy holds at its zero too.
func copyThroughJSON[T any](value T) (T, error) {
	var copied T
	encoded, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		return copied, fmt.Errorf("copy defaults: %w", jsonerror.Describe(err))
	}
	if err = json.Unmarshal(encoded, &copied); err != nil {
		var zero T
		return zero, fmt.Errorf("copy defaults: %w", jsonerror.Describe(err))
	}
	keepZeros(reflect.ValueOf(&value).Elem(), reflect.ValueOf(&copied).Elem())
	return copied, nil
}

// copiedPair is one place of a value and of its copy. An entry of a map is
// settled in a copy of its own, as reflect sets none in place: where table is
// set, the pair is that copy, to be put back in table under key.
type copiedPair struct {
	value, copied reflect.Value
	table, key    reflect.Value
}

// keepZeros sets each place of copied to its zero where value holds a zero.
// Reading back what json writes of one can give another value: an empty list or
// map for a nil one, the text null for a nil raw value, and for a type encoding
// itself whatever its decoder makes of what its encoder writes. It walks what
// both hold on a stack of its own, a map's entry put back once what the entry
// holds is settled; copied is what json decoded, a tree, so the walk ends.
func keepZeros(value, copied reflect.Value) {
	pending := []copiedPair{{value: value, copied: copied}}
	for len(pending) > 0 {
		pair := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		switch {
		case pair.table.IsValid():
			pair.table.SetMapIndex(pair.key, pair.copied)
		case pair.value.IsZero() && pair.copied.CanSet():
			pair.copied.SetZero()
		default:
			pending = append(pending, pair.beneath()...)
		}
	}
}

// beneath returns the pairs beneath p that both sides hold: a member json leaves
// out and a type's own codec can each put less in the copy. What an interface
// holds is copied as the type json decodes, so it has no pairs.
func (p copiedPair) beneath() []copiedPair {
	var pairs []copiedPair
	switch p.value.Kind() {
	case reflect.Pointer:
		if !p.copied.IsNil() {
			pairs = append(pairs, copiedPair{value: p.value.Elem(), copied: p.copied.Elem()})
		}
	case reflect.Struct:
		for field, value := range p.value.Fields() {
			// Of the fields reflect does not set, json reads a struct embedded
			// under an unexported type's name, whose exported fields reflect sets.
			if field.IsExported() || (field.Anonymous && field.Type.Kind() == reflect.Struct) {
				pairs = append(pairs, copiedPair{value: value, copied: p.copied.FieldByIndex(field.Index)})
			}
		}
	case reflect.Array, reflect.Slice:
		for index := range min(p.value.Len(), p.copied.Len()) {
			pairs = append(pairs, copiedPair{value: p.value.Index(index), copied: p.copied.Index(index)})
		}
	case reflect.Map:
		for _, key := range p.value.MapKeys() {
			held := p.copied.MapIndex(key)
			if !held.IsValid() {
				continue
			}
			entry := reflect.New(held.Type()).Elem()
			entry.Set(held)
			pairs = append(pairs,
				copiedPair{copied: entry, table: p.copied, key: key},
				copiedPair{value: p.value.MapIndex(key), copied: entry})
		}
	default:
	}
	return pairs
}

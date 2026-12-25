// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"encoding"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"reflect"

	"github.com/dexpace/morphic/jsonerror"
)

// copyThroughJSON returns what json reads back of what it writes of value, its
// JSON form being what a configuration is, but that a nil list, map or raw value
// stays nil, except inside an interface or a type with a codec. json is handed no
// option that changes the form, since a type's codec is handed them in turn.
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
	restoreNils(reflect.ValueOf(&value).Elem(), reflect.ValueOf(&copied).Elem())
	return copied, nil
}

// copiedPlace is one place of a value and of its copy. reflect sets no entry of
// a map in place, so where table is set, copied is an entry taken out of it, to
// be put back under key.
type copiedPlace struct {
	value, copied reflect.Value
	table, key    reflect.Value
}

// restoreNils sets to nil what json read back of a nil list, map or raw value: an
// empty one, or the text null. It pairs places by field, index and key, and a
// codec can put what it reads anywhere, so it enters no type with one. Where the
// codec of a map's keys reads two of them back as each other, the most it does is
// make an empty value nil. It walks what both sides hold on a stack of its own,
// and json read copied as a tree, so the walk ends.
func restoreNils(value, copied reflect.Value) {
	withCodec := map[reflect.Type]bool{}
	pending := []copiedPlace{{value: value, copied: copied}}
	for len(pending) > 0 {
		place := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if place.table.IsValid() {
			place.table.SetMapIndex(place.key, place.copied)
			continue
		}
		goType := place.value.Type()
		if _, asked := withCodec[goType]; !asked {
			withCodec[goType] = hasCodec(goType)
		}
		switch {
		case withCodec[goType]:
		case place.isLostNil():
			place.copied.SetZero()
		default:
			pending = append(pending, place.beneath()...)
		}
	}
}

// hasCodec reports whether goType or a pointer to it has any of the methods json
// asks a type to write or read itself by. Raw JSON has them and is no such type:
// json writes and reads its text as it stands.
func hasCodec(goType reflect.Type) bool {
	if goType == reflect.TypeFor[jsontext.Value]() {
		return false
	}
	pointer := reflect.PointerTo(goType)
	return pointer.Implements(reflect.TypeFor[json.MarshalerTo]()) ||
		pointer.Implements(reflect.TypeFor[json.Marshaler]()) ||
		pointer.Implements(reflect.TypeFor[json.UnmarshalerFrom]()) ||
		pointer.Implements(reflect.TypeFor[json.Unmarshaler]()) ||
		pointer.Implements(reflect.TypeFor[encoding.TextAppender]()) ||
		pointer.Implements(reflect.TypeFor[encoding.TextMarshaler]()) ||
		pointer.Implements(reflect.TypeFor[encoding.TextUnmarshaler]())
}

// isLostNil reports whether value holds a nil list, map or raw value and copied
// what json reads back of one.
func (p copiedPlace) isLostNil() bool {
	if kind := p.value.Kind(); (kind != reflect.Slice && kind != reflect.Map) || !p.value.IsNil() {
		return false
	}
	isRaw := p.copied.Type() == reflect.TypeFor[jsontext.Value]()
	return p.copied.Len() == 0 || isRaw && string(p.copied.Bytes()) == "null"
}

// beneath returns the places beneath p that both sides hold and that can be nil
// or hold others: copied holds nothing at a member json does not write.
func (p copiedPlace) beneath() []copiedPlace {
	var places []copiedPlace
	switch kind := p.value.Kind(); kind {
	case reflect.Pointer:
		if !p.value.IsNil() && !p.copied.IsNil() {
			places = append(places, copiedPlace{value: p.value.Elem(), copied: p.copied.Elem()})
		}
	case reflect.Struct:
		for index := range p.value.NumField() {
			field := p.value.Type().Field(index)
			// Of the fields reflect does not set, json reads a struct embedded under
			// an unexported name, whose exported fields reflect does.
			isRead := field.IsExported() || field.Anonymous && field.Type.Kind() == reflect.Struct
			if isRead && isComposite(field.Type) {
				places = append(places, copiedPlace{value: p.value.Field(index), copied: p.copied.Field(index)})
			}
		}
	case reflect.Array, reflect.Slice:
		if isComposite(p.value.Type().Elem()) {
			for index := range min(p.value.Len(), p.copied.Len()) {
				places = append(places, copiedPlace{value: p.value.Index(index), copied: p.copied.Index(index)})
			}
		}
	case reflect.Map:
		if isComposite(p.value.Type().Elem()) {
			places = p.entries()
		}
	default:
	}
	return places
}

// isComposite reports whether a value of goType holds others, so bytes, numbers
// and strings cost a walk nothing for each. An interface holds what json chose a
// type for, so it is none.
func isComposite(goType reflect.Type) bool {
	switch goType.Kind() {
	case reflect.Array, reflect.Map, reflect.Pointer, reflect.Slice, reflect.Struct:
		return true
	default:
		return false
	}
}

// entries returns the entries both sides hold of the map p, each above what puts
// it back on the stack. A key read back as one the map does not hold has none.
func (p copiedPlace) entries() []copiedPlace {
	var places []copiedPlace
	for _, key := range p.value.MapKeys() {
		held := p.copied.MapIndex(key)
		if !held.IsValid() {
			continue
		}
		entry := reflect.New(held.Type()).Elem()
		entry.Set(held)
		places = append(places,
			copiedPlace{copied: entry, table: p.copied, key: key},
			copiedPlace{value: p.value.MapIndex(key), copied: entry})
	}
	return places
}

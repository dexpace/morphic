// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/dexpace/morphic/pathquote"
)

// ErrNullMember reports a member written null where the configuration admits no
// null.
var ErrNullMember = errors.New("member written null where no null is admitted")

// nullReading says where a decode admits a member written null.
type nullReading bool

const (
	// refuseEveryNull refuses each null json decodes, a pointer's among them:
	// a layer leaves out any member it does not set.
	refuseEveryNull nullReading = false
	// admitNullAtPointer admits a null where the member's type is a pointer,
	// which holds a value for none, and refuses every other.
	admitNullAtPointer nullReading = true
)

// DecodeLayer reads raw, a JSON object stating no version, over a copy of
// defaults made through their JSON form, leaving defaults unwritten: a map
// merges key by key, a struct member by member. A member that form omits, as
// one tagged "-", is not copied; defaults it cannot carry are an error. It
// refuses an unknown or repeated member, a name in another case, invalid UTF-8
// and each null json decodes, a pointer's or a jsontext.Value member's own. A
// null's error wraps ErrNullMember and names its JSON pointer; a null inside a
// jsontext.Value is kept. Any error returns the zero T.
func DecodeLayer[T any](defaults T, raw []byte) (T, error) {
	var zero T
	layer, err := copyThroughJSON(defaults)
	if err != nil {
		return zero, err
	}
	if err = decodeStrictly(raw, &layer, refuseEveryNull); err != nil {
		return zero, err
	}
	return layer, nil
}

// copyThroughJSON returns a copy of value sharing no map, slice or pointer with
// it, made through value's own JSON form, which is what a configuration is.
// It checks T first so unsupported unexported anonymous struct fields with
// explicit JSON names fail cleanly before either copyThroughJSON or
// decodeStrictly reaches reflection paths Go's encoding/json/v2 panics on.
func copyThroughJSON[T any](value T) (T, error) {
	var copied T
	if err := checkSupportedValue(value); err != nil {
		return copied, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return copied, fmt.Errorf("copy defaults: %w", err)
	}
	if err = json.Unmarshal(encoded, &copied); err != nil {
		var zero T
		return zero, fmt.Errorf("copy defaults: %w", err)
	}
	return copied, nil
}

// decodeStrictly decodes raw over value by the rules every configuration
// shares (docs/emitters/contract/options.md), admitting a null as nulls says,
// so DecodeLayer and Decode read a configuration by one set of options.
// Malformed JSON, invalid UTF-8 and repeated keys are syntactic faults refused
// at the first invalid token read in wire order; on a valid JSON object with
// several decoding faults (unknown members, wrong types or disallowed nulls),
// it refuses the first in RFC 8785's order of member name at every depth,
// whatever order its members are written in.
func decodeStrictly[T any](raw []byte, value *T, nulls nullReading) error {
	sorted, err := membersSorted(raw)
	if err != nil {
		return err
	}
	if err = checkSupportedValue(*value); err != nil {
		return err
	}
	err = json.Unmarshal(sorted, value,
		json.RejectUnknownMembers(true),
		json.MatchCaseInsensitiveNames(false),
		jsontext.AllowDuplicateNames(false),
		jsontext.AllowInvalidUTF8(false),
		json.WithUnmarshalers(json.UnmarshalFromFunc(func(decoder *jsontext.Decoder, destination any) error {
			return refuseNull(decoder, destination, nulls)
		})),
	)
	if err != nil {
		// json's own refusal of an unknown member quotes its name whole, a
		// length this package does not bound (#2622).
		return nullMemberByPointer(err)
	}
	return nil
}

// membersSorted returns a copy of raw with each object's members in RFC 8785's
// order of name and its numbers as written, or Canonicalize's error where raw
// is not valid JSON with unique UTF-8 member names.
func membersSorted(raw []byte) ([]byte, error) {
	sorted := jsontext.Value(bytes.Clone(raw))
	if err := sorted.Canonicalize(jsontext.CanonicalizeRawInts(false), jsontext.CanonicalizeRawFloats(false)); err != nil {
		return nil, err
	}
	return sorted, nil
}

// refuseNull refuses a null wherever json decodes a value, which it does not
// inside a jsontext.Value, unless nulls admits one at destination, a pointer
// to what json decodes into. Every other token it leaves to json's own
// decoding, which sets a pointer it admits a null at to nil.
func refuseNull(decoder *jsontext.Decoder, destination any, nulls nullReading) error {
	if decoder.PeekKind() != 'n' {
		return errors.ErrUnsupported
	}
	if nulls == admitNullAtPointer && reflect.TypeOf(destination).Elem().Kind() == reflect.Pointer {
		return errors.ErrUnsupported
	}
	return ErrNullMember
}

// nullMemberByPointer rewrites a null refusal to name the member's JSON
// pointer, bounded, since json's message names the type refuseNull reads,
// interface {}, rather than the member's. Every other error is returned as
// json gave it.
func nullMemberByPointer(err error) error {
	var semantic *json.SemanticError
	if !errors.As(err, &semantic) || !errors.Is(semantic.Err, ErrNullMember) {
		return err
	}
	return fmt.Errorf("%s: %w", pathquote.Quote(string(semantic.JSONPointer)), ErrNullMember)
}

// visitedValue identifies a pointer, map, or slice already walked so cyclic
// runtime values terminate without skipping longer slices sharing a backing
// array.
type visitedValue struct {
	goType  reflect.Type
	pointer uintptr
	length  int
}

// typeSupportChecker validates static Go types and runtime values behind
// interfaces against encoding/json/v2's unexported anonymous struct panic.
type typeSupportChecker struct {
	chosen     error
	seenTypes  map[reflect.Type]bool
	seenValues map[visitedValue]bool
}

// checkSupportedValue rejects any static type or runtime value behind an
// interface reachable from value that declares an unexported anonymous struct
// field with an explicit JSON name, which Go's encoding/json/v2 panics on when
// invoked with any-typed hooks or pointer field unmarshaling.
func checkSupportedValue(value any) error {
	root := reflect.ValueOf(value)
	if !root.IsValid() {
		return nil
	}
	checker := typeSupportChecker{seenTypes: make(map[reflect.Type]bool)}
	return checker.checkValue(root)
}

// recordError keeps the lexicographically least error across all reachable
// unsupported types so map iteration order cannot vary the result.
func (c *typeSupportChecker) recordError(err error) {
	if c.chosen == nil || err.Error() < c.chosen.Error() {
		c.chosen = err
	}
}

// checkValue walks root iteratively, validating each reached type statically
// and descending into containers and interfaces for dynamic concrete values.
// When multiple unsupported types exist, it returns the lexicographically
// least error so map iteration order cannot vary the result.
func (c *typeSupportChecker) checkValue(root reflect.Value) error {
	pending := []reflect.Value{root}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		c.checkType(current.Type())
		pending = c.appendValueChildren(current, pending)
	}
	return c.chosen
}

// checkType rejects any static type reachable from root that declares an
// unexported anonymous struct field with an explicit JSON name, walking every
// reachable type so shared seenTypes entries cannot drop a smaller error.
func (c *typeSupportChecker) checkType(root reflect.Type) {
	if c.seenTypes[root] {
		return
	}
	pending := []reflect.Type{root}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if c.seenTypes[current] {
			continue
		}
		c.seenTypes[current] = true
		switch current.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			pending = append(pending, current.Elem())
		case reflect.Map:
			pending = append(pending, current.Key(), current.Elem())
		case reflect.Struct:
			pending = c.checkStructFields(current, pending)
		}
	}
}

// appendValueChildren pushes any child values of current that can hold a
// dynamic value behind an interface onto pending, skipping already-visited
// pointers, slices, and maps.
func (c *typeSupportChecker) appendValueChildren(current reflect.Value, pending []reflect.Value) []reflect.Value {
	switch current.Kind() {
	case reflect.Interface:
		if !current.IsNil() {
			return append(pending, current.Elem())
		}
	case reflect.Pointer:
		if !current.IsNil() && isWalkableKind(current.Type().Elem().Kind()) &&
			c.markValue(current.Type(), current.Pointer(), 0) {
			return append(pending, current.Elem())
		}
	case reflect.Struct:
		return appendStructChildren(current, pending)
	case reflect.Slice:
		if current.Len() > 0 && isWalkableKind(current.Type().Elem().Kind()) &&
			c.markValue(current.Type(), current.Pointer(), current.Len()) {
			return appendSequenceChildren(current, pending)
		}
	case reflect.Array:
		if isWalkableKind(current.Type().Elem().Kind()) {
			return appendSequenceChildren(current, pending)
		}
	case reflect.Map:
		return c.appendMapChildren(current, pending)
	}
	return pending
}

// markValue records (goType, pointer, length) as visited and reports true if
// it had not been seen before.
func (c *typeSupportChecker) markValue(goType reflect.Type, pointer uintptr, length int) bool {
	key := visitedValue{goType: goType, pointer: pointer, length: length}
	if c.seenValues[key] {
		return false
	}
	if c.seenValues == nil {
		c.seenValues = make(map[visitedValue]bool)
	}
	c.seenValues[key] = true
	return true
}

// appendStructChildren pushes each JSON-visible field of structValue whose
// kind can hold a dynamic value behind an interface.
func appendStructChildren(structValue reflect.Value, pending []reflect.Value) []reflect.Value {
	structType := structValue.Type()
	for i := range structValue.NumField() {
		if isWalkableStructField(structType.Field(i)) {
			pending = append(pending, structValue.Field(i))
		}
	}
	return pending
}

// appendSequenceChildren pushes every element of a slice or array onto pending.
func appendSequenceChildren(sequence reflect.Value, pending []reflect.Value) []reflect.Value {
	for i := range sequence.Len() {
		pending = append(pending, sequence.Index(i))
	}
	return pending
}

// appendMapChildren pushes each walkable key and value of mapValue onto
// pending when mapValue is non-empty and not yet visited.
func (c *typeSupportChecker) appendMapChildren(mapValue reflect.Value, pending []reflect.Value) []reflect.Value {
	if mapValue.Len() == 0 {
		return pending
	}
	walkKey := isWalkableKind(mapValue.Type().Key().Kind())
	walkElement := isWalkableKind(mapValue.Type().Elem().Kind())
	if (!walkKey && !walkElement) || !c.markValue(mapValue.Type(), mapValue.Pointer(), 0) {
		return pending
	}
	for entries := mapValue.MapRange(); entries.Next(); {
		if walkKey {
			pending = append(pending, entries.Key())
		}
		if walkElement {
			pending = append(pending, entries.Value())
		}
	}
	return pending
}

// isWalkableStructField reports whether field is JSON-visible and can hold a
// nested runtime value behind an interface.
func isWalkableStructField(field reflect.StructField) bool {
	if field.Tag.Get("json") == "-" || !isWalkableKind(field.Type.Kind()) {
		return false
	}
	if field.IsExported() {
		return true
	}
	return field.Anonymous && indirectType(field.Type).Kind() == reflect.Struct
}

// isWalkableKind reports whether a Go value of kind can hold a nested runtime
// value behind an interface.
func isWalkableKind(kind reflect.Kind) bool {
	switch kind {
	case reflect.Interface, reflect.Pointer, reflect.Struct, reflect.Slice, reflect.Array, reflect.Map:
		return true
	default:
		return false
	}
}

// checkStructFields validates each JSON-visible field of structType, recording
// any unsupported unexported anonymous struct field error and appending all
// reachable child types to pending without returning early.
func (c *typeSupportChecker) checkStructFields(structType reflect.Type, pending []reflect.Type) []reflect.Type {
	for field := range structType.Fields() {
		tag := field.Tag.Get("json")
		if tag == "-" || (!field.IsExported() && !field.Anonymous) {
			continue
		}
		if field.IsExported() {
			pending = append(pending, field.Type)
			continue
		}
		embedded := indirectType(field.Type)
		if embedded.Kind() != reflect.Struct {
			continue
		}
		if name, _, _ := strings.Cut(tag, ","); name != "" {
			c.recordError(fmt.Errorf("type %s: unexported anonymous struct field %s cannot have explicit JSON name %q",
				structType, field.Name, name))
		}
		pending = append(pending, embedded)
	}
	return pending
}

// indirectType unwraps one unnamed pointer level, matching Go's embedding rule
// where only T and *T can be embedded.
func indirectType(fieldType reflect.Type) reflect.Type {
	if fieldType.Kind() == reflect.Pointer && fieldType.Name() == "" {
		return fieldType.Elem()
	}
	return fieldType
}

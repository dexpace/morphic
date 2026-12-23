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
	if err := checkSupportedType(reflect.TypeFor[T]()); err != nil {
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

// checkSupportedType rejects any type reachable from root that declares an
// unexported anonymous struct field with an explicit JSON name, which Go's
// encoding/json/v2 panics on when invoked with any-typed hooks or pointer
// field unmarshaling.
func checkSupportedType(root reflect.Type) error {
	if root == nil {
		return nil
	}
	seen := make(map[reflect.Type]bool)
	pending := []reflect.Type{root}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[current] {
			continue
		}
		seen[current] = true
		switch current.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			pending = append(pending, current.Elem())
		case reflect.Struct:
			var err error
			pending, err = checkStructFields(current, pending)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// checkStructFields validates each JSON-visible field of structType and appends
// its reachable child types to pending.
func checkStructFields(structType reflect.Type, pending []reflect.Type) ([]reflect.Type, error) {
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
			return nil, fmt.Errorf("type %s: unexported anonymous struct field %s cannot have explicit JSON name %q",
				structType, field.Name, name)
		}
		pending = append(pending, embedded)
	}
	return pending, nil
}

// indirectType unwraps one unnamed pointer level, matching Go's embedding rule
// where only T and *T can be embedded.
func indirectType(fieldType reflect.Type) reflect.Type {
	if fieldType.Kind() == reflect.Pointer && fieldType.Name() == "" {
		return fieldType.Elem()
	}
	return fieldType
}

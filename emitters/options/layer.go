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

	"github.com/dexpace/morphic/pathquote"
)

// ErrNullMember reports a member written null where the configuration admits no
// null.
var ErrNullMember = errors.New("member written null where no null is admitted")

// nullRule says where a decode admits a member written null.
type nullRule bool

const (
	// refuseEveryNull refuses each null json decodes, a pointer's among them:
	// a layer leaves out any member it does not set.
	refuseEveryNull nullRule = false
	// admitNullAtPointer admits a null where the member's type is a pointer,
	// which holds a value for none, and refuses every other.
	admitNullAtPointer nullRule = true
)

// DecodeLayer reads raw, a JSON object stating no version, over a copy of
// defaults made through their JSON form, leaving defaults unwritten: a map
// merges key by key, a struct member by member. What that form omits, as a
// member tagged "-", is not copied; defaults it cannot carry are an error. It
// refuses an unknown or repeated member, a name in another case, invalid UTF-8
// and each null json decodes, a pointer's or a jsontext.Value member's own
// among them, wrapping ErrNullMember. A jsontext.Value member is otherwise kept
// as raw writes it. Any error returns the zero T.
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
func copyThroughJSON[T any](value T) (T, error) {
	var copied T
	encoded, err := json.Marshal(value, json.Deterministic(true))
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
// so DecodeLayer and Decode read a configuration by one set of options. A
// jsontext.Value member keeps the bytes raw writes it in. A refused raw is
// refused for one fault whatever order its members are written in: the first
// invalid token, of malformed JSON, invalid UTF-8 and a repeated member, else,
// of an unknown member, a value of the wrong type and a refused null, the first
// in RFC 8785's order of member name at every depth.
func decodeStrictly[T any](raw []byte, value *T, nulls nullRule) error {
	err := unmarshalStrictly(raw, value, nulls)
	if err == nil {
		return nil
	}
	sorted := jsontext.Value(bytes.Clone(raw))
	if tokenErr := sorted.Canonicalize(jsontext.CanonicalizeRawInts(false), jsontext.CanonicalizeRawFloats(false)); tokenErr != nil {
		return tokenErr
	}
	// What value holds by now is of no use to a caller, so the fault is found by
	// decoding over it again. A type whose own codec reads the order of its
	// members can refuse raw and admit it sorted, and is refused for err.
	if first := unmarshalStrictly(sorted, value, nulls); first != nil {
		return first
	}
	return err
}

// unmarshalStrictly decodes raw over value, refusing an unknown or repeated
// member, a name in another case, invalid UTF-8 and each null nulls does not
// admit, at the first of them raw writes.
func unmarshalStrictly[T any](raw []byte, value *T, nulls nullRule) error {
	err := json.Unmarshal(raw, value,
		json.RejectUnknownMembers(true),
		json.MatchCaseInsensitiveNames(false),
		jsontext.AllowDuplicateNames(false),
		jsontext.AllowInvalidUTF8(false),
		json.WithUnmarshalers(json.UnmarshalFromFunc(func(decoder *jsontext.Decoder, destination any) error {
			return refuseNull(decoder, destination, nulls)
		})),
	)
	// json's own refusal of an unknown member quotes its name whole, a length
	// this package does not bound (#2622).
	return nullMemberByPointer(err)
}

// refuseNull refuses a null wherever json decodes a value, which it does not
// inside a jsontext.Value, unless nulls admits one at destination, a pointer
// to what json decodes into. Every other token it leaves to json's own
// decoding, which sets a pointer it admits a null at to nil.
func refuseNull(decoder *jsontext.Decoder, destination any, nulls nullRule) error {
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

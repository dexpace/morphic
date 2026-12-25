// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"reflect"

	"github.com/dexpace/morphic/jsonerror"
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
// defaults made through their JSON form: a map merges key by key, a struct
// member by member. A nil list or map stays nil; a member that form omits (one
// tagged "-") is not copied; defaults it cannot carry are an error. It refuses
// an unknown or repeated member, one in another case, invalid UTF-8 and,
// wrapping ErrNullMember, each null json decodes, a pointer's or
// jsontext.Value's own too. A jsontext.Value is otherwise kept as written. Any
// error returns the zero T. A T json/v2 panics on panics here.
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

// decodeStrictly decodes raw over value by the rules every configuration
// shares (docs/emitters/contract/options.md), admitting a null as nulls says,
// so DecodeLayer and Decode read a configuration by one set of options. A
// jsontext.Value member keeps the bytes raw writes it in. A refused raw is
// refused for one fault whatever order its members are written in: the first
// invalid token, of malformed JSON, invalid UTF-8 and a repeated member, else,
// of an unknown member, a value of the wrong type and a refused null, the first
// in byte order of member name at every depth.
func decodeStrictly[T any](raw []byte, value *T, nulls nullRule) error {
	err := unmarshalStrictly(raw, value, nulls)
	if err == nil {
		return nil
	}
	tree, tokenErr := readTree(raw)
	if tokenErr != nil {
		return tokenErr
	}
	// No input reaches textOf's error, so no branch returns it alone.
	sorted, firstErr := textOf(tree)
	if firstErr == nil {
		// What value holds by now is of no use to a caller, so the fault is found
		// by decoding over it again.
		firstErr = unmarshalStrictly(sorted, value, nulls)
	}
	// A type whose own codec reads the order of its members can refuse raw and
	// admit it sorted, and is refused for err.
	return cmp.Or(firstErr, err)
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
	return jsonerror.Describe(err)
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

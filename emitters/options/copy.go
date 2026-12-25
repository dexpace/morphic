// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"

	"github.com/dexpace/morphic/jsonerror"
)

// copyThroughJSON returns a copy of value sharing no map, slice or pointer with
// it, made through value's own JSON form, which is what a configuration is: a
// type writing itself is copied as what its codec reads back. A nil list or map
// is written null, and a null leaves its place at its zero, so nil stays nil.
// Version.Defaults says what a null costs.
//
// json.OmitZeroStructFields would lose what a value its type's IsZero calls zero
// holds, and let a decoder take a zero for a member left out.
func copyThroughJSON[T any](value T) (T, error) {
	var copied T
	encoded, err := json.Marshal(value, json.Deterministic(true), json.WithMarshalers(json.MarshalToFunc(writeNil)))
	if err != nil {
		return copied, fmt.Errorf("copy defaults: %w", jsonerror.Describe(err))
	}
	if err = json.Unmarshal(encoded, &copied, json.WithUnmarshalers(json.UnmarshalFromFunc(skipNull))); err != nil {
		var zero T
		return zero, fmt.Errorf("copy defaults: %w", jsonerror.Describe(err))
	}
	return copied, nil
}

// writeNil writes a null for a nil list or map, whatever its type's encoder makes
// of one, source being a pointer to it. Any other value it leaves to json.
func writeNil(encoder *jsontext.Encoder, source any) error {
	held := reflect.ValueOf(source).Elem()
	if kind := held.Kind(); (kind == reflect.Slice || kind == reflect.Map) && held.IsNil() {
		return encoder.WriteToken(jsontext.Null)
	}
	return errors.ErrUnsupported
}

// skipNull reads a null and writes nothing at its destination, which a copy holds
// at its zero. Any other value it leaves to json.
func skipNull(decoder *jsontext.Decoder, _ any) error {
	if decoder.PeekKind() != 'n' {
		return errors.ErrUnsupported
	}
	return decoder.SkipValue()
}

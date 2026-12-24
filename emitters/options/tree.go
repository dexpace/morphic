// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
)

// readTree reads text: an object as a map[string]any, a list as a []any, each
// member read so in turn, and any other value as the jsontext.Value it is
// written as, so a number keeps its digits.
func readTree(text jsontext.Value) (any, error) {
	var read any
	err := json.Unmarshal(text, &read, json.WithUnmarshalers(json.UnmarshalFromFunc(readScalar)))
	return read, err
}

// readScalar reads a value but an object or a list as it is written, leaving
// those to json, which reads what they hold through readScalar in turn.
func readScalar(decoder *jsontext.Decoder, read *any) error {
	if kind := decoder.PeekKind(); kind == '{' || kind == '[' {
		return errors.ErrUnsupported
	}
	written, err := decoder.ReadValue()
	*read = written.Clone()
	return err
}

// textOf returns the JSON text of what readTree read, nil for nothing: the
// members of each object in byte order of name at every depth, and no
// whitespace. It writes each value once, where jsontext's Canonicalize copies
// an object's body again at each unsorted level above it.
// readTree reads nothing json does not write back, so no text makes it fail;
// its error is passed on all the same.
func textOf(read any) (jsontext.Value, error) {
	switch value := read.(type) {
	case nil:
		return nil, nil
	case jsontext.Value:
		return value, nil
	default:
		return json.Marshal(value, json.Deterministic(true))
	}
}

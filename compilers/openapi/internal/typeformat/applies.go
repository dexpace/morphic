// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package typeformat

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// JSONInstanceKinds is a set of JSON instance kinds: integer, number, string,
// array, object, boolean, null. An integer and a number with a fraction are two
// kinds, as `integer` admits one of them and `number` both.
type JSONInstanceKinds uint8

// The JSON instance kinds a set holds.
const (
	// InstanceInteger is a number with no fraction.
	InstanceInteger JSONInstanceKinds = 1 << iota
	// InstanceNumber is a number with a fraction.
	InstanceNumber
	// InstanceString is a string.
	InstanceString
	// InstanceArray is an array.
	InstanceArray
	// InstanceObject is an object.
	InstanceObject
	// InstanceBoolean is true or false.
	InstanceBoolean
	// InstanceNull is null.
	InstanceNull

	// EveryInstanceKind holds every kind.
	EveryInstanceKind = InstanceInteger | InstanceNumber | InstanceString | InstanceArray | InstanceObject |
		InstanceBoolean | InstanceNull
)

// InstanceKindsKeywordAppliesTo is the kinds a keyword constrains: its
// specrules.SlotOf slot's kind (SlotNumber, SlotText, SlotArray, SlotObject);
// for format, the JSON types of the rows that list its value, text too for an
// integer or number row's, or every kind where no row does; and every kind for
// any other keyword. An instance of another kind satisfies such a keyword
// (JSON Schema Core 2020-12 §7.6.1).
func InstanceKindsKeywordAppliesTo(keyword string, value jsontext.Value) JSONInstanceKinds {
	switch specrules.SlotOf(keyword) {
	case specrules.SlotNumber:
		return InstanceInteger | InstanceNumber
	case specrules.SlotText:
		return InstanceString
	case specrules.SlotArray:
		return InstanceArray
	case specrules.SlotObject:
		return InstanceObject
	case specrules.SlotFormat:
		return formatAppliesTo(value)
	default:
		return EveryInstanceKind
	}
}

// formatAppliesTo returns the kinds of the rows of either table listing the
// format value, text too where an integer or number row lists it, since a
// number may be written as text; every kind where no row lists it, or the
// value is no string.
func formatAppliesTo(value jsontext.Value) JSONInstanceKinds {
	var format string
	if value == nil || value.Kind() != '"' || json.Unmarshal(value, &format) != nil {
		return EveryInstanceKind
	}
	var kinds JSONInstanceKinds
	for key := range formatTable {
		kinds |= rowKind(key, format)
	}
	for key := range encodedTable {
		kinds |= rowKind(key, format)
	}
	if kinds == 0 {
		return EveryInstanceKind
	}
	if kinds&(InstanceInteger|InstanceNumber) != 0 {
		kinds |= InstanceString
	}
	return kinds
}

// rowTypeKinds maps the JSON type a table row is written on to its kind.
var rowTypeKinds = map[string]JSONInstanceKinds{
	"integer": InstanceInteger,
	"number":  InstanceNumber,
	"string":  InstanceString,
}

// rowKind returns the kind of the JSON type a "type/format" key is written
// on where its format is format, and none for another key.
func rowKind(key, format string) JSONInstanceKinds {
	jsonType, rowFormat, ok := strings.Cut(key, "/")
	if !ok || rowFormat != format {
		return 0
	}
	return rowTypeKinds[jsonType]
}

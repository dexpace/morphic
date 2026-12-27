// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"strconv"
)

// EnumMemberText returns the text naming value as an enum member with no
// WireName (docs/emitters/refine/enums.md#a-member-on-the-wire): a string's or
// symbol's characters, a number's literal as the document writes it, not the
// plain notation a member carried as text travels in
// (docs/emitters/refine/text.md), true or false, bytes in standard base64. ok
// is false for a null, list, object, reference, constructor or non-finite
// value, which no member text names.
func EnumMemberText(value Value) (text string, ok bool) {
	switch value.Kind {
	case ValueString, ValueSymbol:
		return value.String, true
	case ValueNumber:
		return string(value.Number), true
	case ValueBool:
		return strconv.FormatBool(value.Bool), true
	case ValueBytes:
		return base64.StdEncoding.EncodeToString(value.Bytes), true
	case ValueNull, ValueList, ValueObject, ValueReference, ValueConstructor, ValueInfinity, ValueNegativeInfinity,
		ValueNaN:
		return "", false
	default:
		return "", false
	}
}

// EnumMemberNamed reports whether wireName, a member's wire name as
// Enum.FallbackMember holds one, names member: its WireName where it has one,
// else its value's EnumMemberText, compared exactly but for a number named by a
// JSON number, compared by value as JSON compares numbers, so 0.1 names a
// member holding 0.10 and +15 names none holding 15
// (docs/emitters/refine/enums.md#a-member-on-the-wire). An empty wireName
// names no member.
func EnumMemberNamed(member *EnumMember, wireName string) bool {
	if member == nil || wireName == "" {
		return false
	}
	if member.WireName != "" {
		return member.WireName == wireName
	}
	if member.Value.Kind == ValueNumber && isJSONNumber(wireName) {
		held, heldErr := member.Value.Number.Decimal()
		named, namedErr := ParseDecimal(wireName)
		if heldErr == nil && namedErr == nil {
			return held.Cmp(named) == 0
		}
	}
	text, ok := EnumMemberText(member.Value)
	return ok && text == wireName
}

// isJSONNumber reports whether text is one JSON number, space around it
// aside: ParseDecimal, read after it, refuses that.
func isJSONNumber(text string) bool {
	value := jsontext.Value(text)
	return value.Kind() == '0' && value.IsValid()
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestEnumMemberText_WritesEachKindAsItsWireForm holds each value kind to the
// text its member takes on the wire, and to none for a kind no member text
// names (docs/emitters/refine/enums.md#a-member-on-the-wire).
func TestEnumMemberText_WritesEachKindAsItsWireForm(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		value  ir.Value
		want   string
		wantOK bool
	}{
		{"string", ir.Value{Kind: ir.ValueString, String: "on"}, "on", true},
		{"symbol", ir.Value{Kind: ir.ValueSymbol, String: "ok"}, "ok", true},
		{"number, as written", ir.Value{Kind: ir.ValueNumber, Number: "0.10"}, "0.10", true},
		{"bool", ir.Value{Kind: ir.ValueBool, Bool: true}, "true", true},
		{"bytes, in standard base64", ir.Value{Kind: ir.ValueBytes, Bytes: []byte{0xfb, 0xff, 0xfe, 0x00}}, "+//+AA==", true},
		{"null", ir.Value{Kind: ir.ValueNull}, "", false},
		{"list", ir.Value{Kind: ir.ValueList}, "", false},
		{"object", ir.Value{Kind: ir.ValueObject}, "", false},
		{"reference", ir.Value{Kind: ir.ValueReference}, "", false},
		{"constructor", ir.Value{Kind: ir.ValueConstructor}, "", false},
		{"infinity", ir.Value{Kind: ir.ValueInfinity}, "", false},
		{"negative infinity", ir.Value{Kind: ir.ValueNegativeInfinity}, "", false},
		{"not a number", ir.Value{Kind: ir.ValueNaN}, "", false},
		{"a kind ir does not declare", ir.Value{Kind: "future"}, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ir.EnumMemberText(tc.value)
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestEnumMemberNamed_ReadsAWireNameAsTheMembersWireForm holds a wire name to
// naming a member by its WireName where it has one, else by its value's text,
// a number's by value; an empty name, or none, names nothing.
func TestEnumMemberNamed_ReadsAWireNameAsTheMembersWireForm(t *testing.T) {
	t.Parallel()
	number := func(text string) *ir.EnumMember {
		return &ir.EnumMember{Value: ir.Value{Kind: ir.ValueNumber, Number: ir.DecimalLiteral(text)}}
	}
	tests := []struct {
		name     string
		member   *ir.EnumMember
		wireName string
		want     bool
	}{
		{"a string by its text", &ir.EnumMember{Value: ir.Value{Kind: ir.ValueString, String: "on"}}, "on", true},
		{"a string by another text", &ir.EnumMember{Value: ir.Value{Kind: ir.ValueString, String: "on"}}, "On", false},
		{"a WireName, not the value it renames", &ir.EnumMember{
			WireName: "UNK", Value: ir.Value{Kind: ir.ValueString, String: "unknown"},
		}, "unknown", false},
		{"a WireName", &ir.EnumMember{WireName: "UNK", Value: ir.Value{Kind: ir.ValueString, String: "unknown"}}, "UNK", true},
		{"a WireName in another case", &ir.EnumMember{WireName: "UNK", Value: ir.Value{Kind: ir.ValueString, String: "unknown"}}, "unk", false},
		{"a source name is no wire name", &ir.EnumMember{
			Name: ir.NamingFor("unknown"), Value: ir.Value{Kind: ir.ValueString, String: "u"},
		}, "unknown", false},
		{"a number spelled alike", number("0.10"), "0.10", true},
		{"a number spelled otherwise", number("0.10"), "0.1", true},
		{"a number in an exponent", number("100"), "1e2", true},
		{"another number", number("0.10"), "0.2", false},
		{"a number in an exponent with a sign", number("100"), "1E+2", true},
		{"a number by a sign JSON does not write", number("15"), "+15", false},
		{"a number by a leading point", number("0.1"), ".1", false},
		{"a number by a trailing point", number("1"), "1.", false},
		{"a number by a leading zero", number("1"), "01", false},
		{"a number with space around it", number("15"), " 15", false},
		{"a number by a name no decimal reads", number("1"), "one", false},
		{"a number no decimal reads, by its text", number("0x1F"), "0x1F", true},
		{"a bool", &ir.EnumMember{Value: ir.Value{Kind: ir.ValueBool}}, "false", true},
		{"bytes by standard base64", &ir.EnumMember{Value: ir.Value{Kind: ir.ValueBytes, Bytes: []byte{0xfb, 0xff}}}, "+/8=", true},
		{"bytes by URL base64", &ir.EnumMember{Value: ir.Value{Kind: ir.ValueBytes, Bytes: []byte{0xfb, 0xff}}}, "-_8=", false},
		{"null names nothing", &ir.EnumMember{Value: ir.Value{Kind: ir.ValueNull}}, "null", false},
		{"an empty name, beside a null", &ir.EnumMember{Value: ir.Value{Kind: ir.ValueNull}}, "", false},
		{"an empty name, beside an empty string", &ir.EnumMember{Value: ir.Value{Kind: ir.ValueString}}, "", false},
		{"no member", nil, "on", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, ir.EnumMemberNamed(tc.member, tc.wireName))
		})
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestValidate_DuplicateEnumMemberIDIsAnError pins that two members of one enum
// may not share an ID, and that the same ID in two enums is no repeat: an
// emitter keys collision resolution by it within an enum.
func TestValidate_DuplicateEnumMemberIDIsAnError(t *testing.T) {
	t.Parallel()
	doc := validDoc()
	doc.Types["type/e"] = &ir.Enum{ID: "type/e", ValueType: ir.PrimitiveString, Closed: true, Members: []ir.EnumMember{
		{ID: "enum-member/x/e/string:a", Value: ir.Value{Kind: ir.ValueString, String: "a"}},
		{ID: "enum-member/x/e/string:b", Value: ir.Value{Kind: ir.ValueString, String: "b"}},
		{ID: "enum-member/x/e/string:a", Value: ir.Value{Kind: ir.ValueString, String: "a"}},
		{Value: ir.Value{Kind: ir.ValueString, String: "c"}},
		{Value: ir.Value{Kind: ir.ValueString, String: "d"}},
	}}
	doc.Types["type/f"] = &ir.Enum{ID: "type/f", ValueType: ir.PrimitiveString, Closed: true, Members: []ir.EnumMember{
		{ID: "enum-member/x/e/string:a", Value: ir.Value{Kind: ir.ValueString, String: "a"}},
	}}

	var at []string
	for _, diagnostic := range validated(t, doc) {
		if diagnostic.Code == "pass/duplicate-enum-member-id" {
			assert.Equal(t, ir.SeverityError, diagnostic.Severity)
			at = append(at, diagnostic.Provenance.Node)
		}
	}
	assert.Equal(t, []string{"type/e/members/2"}, at)
}

func TestValidate_DuplicateEnumValuesAreLegal(t *testing.T) {
	t.Parallel()
	doc := validDoc()
	doc.Types["type/e"] = &ir.Enum{
		ID:        "type/e",
		ValueType: ir.PrimitiveString,
		Members: []ir.EnumMember{
			{Name: ir.Naming{Source: "a"}, Value: ir.Value{Kind: ir.ValueString, String: "x"}},
			{Name: ir.Naming{Source: "b"}, Value: ir.Value{Kind: ir.ValueString, String: "x"}},
		},
	}
	assert.Empty(t, validated(t, doc))
}

// TestValidate_FlagsEnumMembersAreNotCheckedAgainstBounds pins that a Flags
// enum's Constraints bind the combined bitmask rather than individual bit
// constants (docs/ir/enums.md#bounds), so pass/enum-value-out-of-bounds
// skips Flags enums while still flagging equivalent non-Flags enums.
func TestValidate_FlagsEnumMembersAreNotCheckedAgainstBounds(t *testing.T) {
	t.Parallel()
	member := func(name, value string) ir.EnumMember {
		return ir.EnumMember{
			ID:    ir.EnumMemberID("enum-member/x/perms/" + name),
			Name:  ir.Naming{Source: name},
			Value: ir.Value{Kind: ir.ValueNumber, Number: ir.DecimalLiteral(value)},
		}
	}
	readMember := member("READ", "1")
	writeMember := member("WRITE", "2")
	execMember := member("EXEC", "4")
	minThree := &ir.Constraints{Min: new(ir.DecimalLiteral("3"))}

	for _, tc := range []struct {
		name     string
		flags    bool
		closed   bool
		members  []ir.EnumMember
		wantWarn bool
	}{
		{"closed flags enum with Min binding READ|WRITE", true, true, []ir.EnumMember{readMember, writeMember}, false},
		{"closed flags enum with partial individual members below Min", true, true, []ir.EnumMember{readMember, writeMember, execMember}, false},
		{"open flags enum with individual members below Min", true, false, []ir.EnumMember{readMember, writeMember}, false},
		{"non-flags control with partial members below Min warns", false, true, []ir.EnumMember{readMember, writeMember, execMember}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := validDoc()
			doc.Types["type/perms"] = &ir.Enum{
				ID:          "type/perms",
				ValueType:   ir.PrimitiveInteger,
				Closed:      tc.closed,
				Flags:       tc.flags,
				Constraints: minThree,
				Members:     tc.members,
			}
			got := withCode(validated(t, doc), memberBoundsCode)
			if tc.wantWarn {
				assert.Len(t, got, 1)
				return
			}
			assert.Empty(t, got)
		})
	}
}

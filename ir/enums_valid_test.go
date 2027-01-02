// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestEnumValid_TiesToConstBlock holds each bare string enum's Valid to the
// values its const block declares, read from the ir declarations rather than a
// list: nothing else rejects an undeclared value on deserialization. The empty
// string is Valid only where the method's doc comment names an empty default,
// and no invented spelling is, a near miss a compiler writes by hand among them.
// A case added to Valid for a value no constant declares cannot be caught, since
// a switch body is not enumerable at run time.
func TestEnumValid_TiesToConstBlock(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		valid      func(string) bool
		emptyValid bool
		undeclared []string
	}{
		{"AdditionalMode", validOf(ir.AdditionalMode.Valid), true, nil},
		{"AuthKind", validOf(ir.AuthKind.Valid), false, []string{"apiKey", "OAuth2"}},
		{"HTTPInbound", validOf(ir.HTTPInbound.Valid), true, []string{"Webhook", "callbacks", "push", "outbound"}},
		{"HTTPLocation", validOf(ir.HTTPLocation.Valid), false, nil},
		{"IdempotencyKind", validOf(ir.IdempotencyKind.Valid), true, nil},
		{"MessageDirection", validOf(ir.MessageDirection.Valid), false, nil},
		{"PageStop", validOf(ir.PageStop.Valid), false, []string{"Empty", "no-next", "never"}},
		{"PageStrategy", validOf(ir.PageStrategy.Valid), false, nil},
		{"PresenceKind", validOf(ir.PresenceKind.Valid), true, nil},
		{"PrimitiveKind", validOf(ir.PrimitiveKind.Valid), false, []string{"flt", "Float64", "datetimeOffset"}},
		{"Stability", validOf(ir.Stability.Valid), true, []string{"preview", "generally-available", "GA", "Beta", "deprecated"}},
		{"StreamingMode", validOf(ir.StreamingMode.Valid), true, []string{"none", "Server", "duplex"}},
		{"UnmodeledReason", validOf(ir.UnmodeledReason.Valid), false, []string{"totally_invented"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			declared := declaredConstsOfType(t, tc.name)
			require.NotEmpty(t, declared, "the ir sources must declare %s constants", tc.name)
			for _, declaredConst := range declared {
				assert.True(t, tc.valid(declaredConst.Value), "declared value %q must be Valid", declaredConst.Value)
			}

			assert.Equal(t, tc.emptyValid, tc.valid(""), "the empty string")
			for _, text := range append(tc.undeclared, "no-such-value") {
				assert.False(t, tc.valid(text), "an invented spelling, %q", text)
			}
		})
	}
}

// validOf returns valid asked of an enum's text.
func validOf[E ~string](valid func(E) bool) func(string) bool {
	return func(text string) bool { return valid(E(text)) }
}

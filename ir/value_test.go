// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"encoding/json/v2"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

func TestValue_JSONRoundTrip(t *testing.T) {
	t.Parallel()
	cases := map[string]ir.Value{
		"null":   {Kind: ir.ValueNull},
		"bool":   {Kind: ir.ValueBool, Bool: true},
		"string": {Kind: ir.ValueString, String: "hello"},
		"symbol": {Kind: ir.ValueSymbol, String: "ok"},
		"number": {Kind: ir.ValueNumber, Number: ir.DecimalLiteral("3.14")},
		"bytes":  {Kind: ir.ValueBytes, Bytes: []byte{0x01, 0x02}},
		"list": {Kind: ir.ValueList, List: []ir.Value{
			{Kind: ir.ValueNumber, Number: ir.DecimalLiteral("1")},
			{Kind: ir.ValueNumber, Number: ir.DecimalLiteral("2")},
		}},
		"empty list":   {Kind: ir.ValueList, List: []ir.Value{}},
		"empty object": {Kind: ir.ValueObject, Object: []ir.ObjectField{}},
		"empty bytes":  {Kind: ir.ValueBytes, Bytes: []byte{}},
		"object": {Kind: ir.ValueObject, Object: []ir.ObjectField{
			{Name: "b", Value: ir.Value{Kind: ir.ValueBool, Bool: false}},
			{Name: "a", Value: ir.Value{Kind: ir.ValueString, String: "x"}},
		}},
		"ref": {Kind: ir.ValueReference, Ref: &ir.ValueRef{Type: ir.TypeID("type/x"), Member: "M"}},
		"ctor": {Kind: ir.ValueConstructor, Constructor: &ir.ConstructorValue{
			Scalar: ir.TypeID("type/s"),
			Name:   "fromISO",
			Args:   []ir.Value{{Kind: ir.ValueString, String: "2024-05-06"}},
		}},
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			raw, err := json.Marshal(value)
			require.NoError(t, err)
			var got ir.Value
			require.NoError(t, json.Unmarshal(raw, &got))
			// Bytes/List/Object carry omitempty (the Value doc: an empty payload and
			// a nil one are the same value), so the "empty …" cases above marshal
			// indistinguishably from nil and decode back nil; EquateEmpty makes
			// that the pass condition instead of exact struct reproduction, which
			// would fail an empty-but-non-nil payload against the nil it decoded to.
			assert.Empty(t, cmp.Diff(value, got, cmpopts.EquateEmpty()), "JSON round-trip must reproduce the original value")
		})
	}
}

// TestValue_EmptyPayloadHasOneSpelling pins the Value doc comment on the wire:
// Kind already says which payload a value carries, so a nil payload and an
// empty one are the same value and write the same bytes. A round-trip compare
// cannot see this, since both decode to a nil payload either way.
func TestValue_EmptyPayloadHasOneSpelling(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		empty  ir.Value
		absent ir.Value
		want   string
	}{
		{"list", ir.Value{Kind: ir.ValueList, List: []ir.Value{}}, ir.Value{Kind: ir.ValueList}, `{"kind":"list"}`},
		{"object", ir.Value{Kind: ir.ValueObject, Object: []ir.ObjectField{}}, ir.Value{Kind: ir.ValueObject}, `{"kind":"object"}`},
		{"bytes", ir.Value{Kind: ir.ValueBytes, Bytes: []byte{}}, ir.Value{Kind: ir.ValueBytes}, `{"kind":"bytes"}`},
		{
			"ctor args",
			ir.Value{Kind: ir.ValueConstructor, Constructor: &ir.ConstructorValue{Args: []ir.Value{}}},
			ir.Value{Kind: ir.ValueConstructor, Constructor: &ir.ConstructorValue{}},
			`{"kind":"constructor","constructor":{}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, value := range []ir.Value{tt.empty, tt.absent} {
				raw, err := json.Marshal(value)
				require.NoError(t, err)
				assert.Equal(t, tt.want, string(raw))
			}
		})
	}
}

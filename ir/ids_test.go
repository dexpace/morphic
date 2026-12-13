// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"encoding/json/v2"
	"go/constant"
	"go/types"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestIDTypes_MarshalAsPlainJSONStrings pins ids.go's whole contract: every ID
// type is a bare string alias, so it must marshal as a plain JSON string, not
// as an object or array. If any of these were ever changed to a struct (to
// carry, say, a cached hash alongside the pointer), every consumer that treats
// an ID as a map key or does string equality would silently break, and this is
// the test that would catch the change at the wire-format boundary
// (docs/ir/identity.md: IDs are opaque but deterministic strings).
func TestIDTypes_MarshalAsPlainJSONStrings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		zero any
		full any
		want string
	}{
		{name: "TypeID", zero: ir.TypeID(""), full: ir.TypeID("type/openapi/components/schemas/User"), want: `"type/openapi/components/schemas/User"`},
		{name: "OperationID", zero: ir.OperationID(""), full: ir.OperationID("operation/openapi/paths/~1users/get"), want: `"operation/openapi/paths/~1users/get"`},
		{name: "ServiceID", zero: ir.ServiceID(""), full: ir.ServiceID("service/openapi/petstore"), want: `"service/openapi/petstore"`},
		{name: "GroupID", zero: ir.GroupID(""), full: ir.GroupID("operation-group/tags/pets"), want: `"operation-group/tags/pets"`},
		{name: "ParameterID", zero: ir.ParameterID(""), full: ir.ParameterID("parameter/openapi/paths/~1users/get/parameters/id/query"), want: `"parameter/openapi/paths/~1users/get/parameters/id/query"`},
		{name: "EnumMemberID", zero: ir.EnumMemberID(""), full: ir.EnumMemberID("enum-member/openapi/components/schemas/Status/string:active"), want: `"enum-member/openapi/components/schemas/Status/string:active"`},
		{name: "ChannelID", zero: ir.ChannelID(""), full: ir.ChannelID("c/asyncapi/user-signup"), want: `"c/asyncapi/user-signup"`},
		{name: "MessageID", zero: ir.MessageID(""), full: ir.MessageID("m/asyncapi/UserSignedUp"), want: `"m/asyncapi/UserSignedUp"`},
		{name: "AuthID", zero: ir.AuthID(""), full: ir.AuthID("auth/openapi/apiKey"), want: `"auth/openapi/apiKey"`},
		{name: "PropertyID", zero: ir.PropertyID(""), full: ir.PropertyID("property/openapi/components/schemas/User/properties/id"), want: `"property/openapi/components/schemas/User/properties/id"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			zeroRaw, err := json.Marshal(tt.zero)
			require.NoError(t, err)
			assert.Equal(t, `""`, string(zeroRaw), "zero-value %s must marshal as an empty JSON string", tt.name)

			fullRaw, err := json.Marshal(tt.full)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(fullRaw))
		})
	}
}

// TestTypeID_JSONRoundTrip pins that TypeID survives marshal/unmarshal, since
// it is the key type of Document.Types (TypeRegistry) and the target of every
// TypeRef; a lossy round-trip here would silently dangle every reference in
// the document.
func TestTypeID_JSONRoundTrip(t *testing.T) {
	t.Parallel()
	want := ir.TypeID("type/openapi/components/schemas/User")
	raw, err := json.Marshal(want)
	require.NoError(t, err)
	var got ir.TypeID
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, want, got)
}

// TestPropertyID_UsableAsMapKey pins that PropertyID (and by construction every
// ID type sharing its underlying string representation) can be used as a JSON
// object key, since Property lookups and PropertyPath segments depend on that.
func TestPropertyID_UsableAsMapKey(t *testing.T) {
	t.Parallel()
	m := map[ir.PropertyID]int{
		"property/z": 1,
		"property/a": 2,
	}
	// Deterministic(true) is explicit: v2 sorts map keys only on request. The
	// point of the test is that the keys can sort lexically (invariant #7), which
	// a Document asks for itself through canonicalOptions and a plain map cannot.
	raw, err := json.Marshal(m, json.Deterministic(true))
	require.NoError(t, err)
	assert.Equal(t, `{"property/a":2,"property/z":1}`, string(raw), "map keys sort lexically, matching invariant #7")
}

// TestWellFormedID_Shape pins the shape every synthetic ID must take. The rows
// are the ways a derivation can go wrong: a missing kind, a missing space, a
// missing separator, an empty segment.
//
// "type/anonaddr" is well-formed by shape on purpose. It is the malformed ID of
// #141, whose space/path separator went missing, but a space with no path is
// legal. Recording it states the limit of shape: what catches it is the ID
// agreeing with the pointer it was derived from, which irverify checks.
func TestWellFormedID_Shape(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		kind string
		id   string
		want bool
	}{
		{name: "kind, space and path", kind: ir.IDKindType, id: "type/openapi/components/schemas/User", want: true},
		{name: "space alone names one node", kind: ir.IDKindType, id: "type/primitive", want: true},
		{name: "a path with its own separators", kind: ir.IDKindProperty, id: "property/openapi/a/b/c", want: true},
		{name: "a lost separator still reads as a space", kind: ir.IDKindType, id: "type/anonaddr", want: true},
		{name: "multi-character kind", kind: ir.IDKindOperation, id: "operation/openapi/paths/~1x/get", want: true},

		{name: "empty", kind: ir.IDKindType, id: "", want: false},
		{name: "kind alone", kind: ir.IDKindType, id: "t", want: false},
		{name: "kind and separator, no space", kind: ir.IDKindType, id: "type/", want: false},
		{name: "empty space", kind: ir.IDKindType, id: "type//path", want: false},
		{name: "empty path", kind: ir.IDKindType, id: "type/openapi/", want: false},
		{name: "another kind's prefix", kind: ir.IDKindType, id: "operation/openapi/x", want: false},
		{name: "kind as a prefix of a longer word", kind: ir.IDKindType, id: "types/openapi/x", want: false},
		{name: "no separator after the kind", kind: ir.IDKindOperation, id: "openapi/x", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ir.WellFormedID(tc.kind, tc.id); got != tc.want {
				t.Errorf("WellFormedID(%q, %q) = %v, want %v", tc.kind, tc.id, got, tc.want)
			}
		})
	}
}

// TestPrimitiveTypeID_IsTheSharedScheme pins the spelling every compiler must
// reach for a primitive. These IDs are written into every golden IR snapshot
// and are the one identity two documents lowered from different formats have to
// agree on, so a change here is an unannounced breaking change across formats.
func TestPrimitiveTypeID_IsTheSharedScheme(t *testing.T) {
	t.Parallel()
	assert.Equal(t, ir.TypeID("type/primitive/string"), ir.PrimitiveTypeID(ir.PrimitiveString))
	assert.Equal(t, ir.TypeID("type/primitive/datetime_offset"), ir.PrimitiveTypeID(ir.PrimitiveDatetimeOffset),
		"a multi-word kind is spelled as its constant, not re-cased")
}

// TestPrimitiveTypeID_IsWellFormedAndInjective walks the whole primitive
// vocabulary rather than a sample of it. Two properties have to hold for every
// kind, and a sample cannot show either: the ID is one the grammar produces —
// irverify rejects every document otherwise — and distinct kinds do not
// collide, since two kinds sharing an ID would make the node reached for one of
// them depend on which was interned first.
func TestPrimitiveTypeID_IsWellFormedAndInjective(t *testing.T) {
	t.Parallel()
	byID := make(map[ir.TypeID]ir.PrimitiveKind, len(primitiveKindSpellings))
	for kind := range primitiveKindSpellings {
		id := ir.PrimitiveTypeID(kind)
		require.True(t, ir.WellFormedID(ir.IDKindType, string(id)),
			"%q is not an ID the grammar produces", id)

		space, ok := ir.IDSpace(ir.IDKindType, string(id))
		require.True(t, ok)
		assert.Equal(t, ir.IDSpacePrimitive, space, "%q is addressed outside the shared space", id)

		path, has := ir.IDPath(ir.IDKindType, string(id))
		require.True(t, has)
		assert.Equal(t, string(kind), path, "the path is the kind and nothing else")

		if other, clash := byID[id]; clash {
			t.Errorf("kinds %q and %q share the ID %q", kind, other, id)
		}
		byID[id] = kind
	}
	assert.Len(t, byID, len(primitiveKindSpellings), "every kind reaches an ID of its own")
}

// TestIDSpace_Extraction pins what an ID's space is, including the answers that
// are not one: a malformed ID has no space to report, and neither has an ID
// carrying another kind's prefix.
func TestIDSpace_Extraction(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		kind   string
		id     string
		want   string
		wantOK bool
	}{
		{
			name: "the segment before the path", kind: ir.IDKindType,
			id: "type/openapi/components/schemas/User", want: "openapi", wantOK: true,
		},
		{name: "a space-only ID is all space", kind: ir.IDKindType, id: "type/primitive", want: "primitive", wantOK: true},
		{name: "a path with its own separators", kind: ir.IDKindProperty, id: "property/openapi/a/b/c", want: "openapi", wantOK: true},
		{name: "an empty space reports none", kind: ir.IDKindType, id: "type//x"},
		{name: "an empty path reports none", kind: ir.IDKindType, id: "type/openapi/"},
		{name: "a wrong-kind ID reports none", kind: ir.IDKindType, id: "operation/openapi/x"},
		{name: "an empty ID reports none", kind: ir.IDKindType, id: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ir.IDSpace(tc.kind, tc.id)
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("IDSpace(%q, %q) = (%q, %v), want (%q, %v)",
					tc.kind, tc.id, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

// TestIDPath_Extraction pins what an ID's path is, including the two answers
// that are not a path: a malformed ID has none to report, and a space-only ID
// carries none by construction.
func TestIDPath_Extraction(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		kind    string
		id      string
		want    string
		wantHas bool
	}{
		{
			name: "everything after the space", kind: ir.IDKindType,
			id: "type/openapi/components/schemas/User", want: "components/schemas/User", wantHas: true,
		},
		{name: "a space-only ID carries no path", kind: ir.IDKindType, id: "type/primitive"},
		{name: "a malformed ID reports none", kind: ir.IDKindType, id: "type//x"},
		{name: "a wrong-kind ID reports none", kind: ir.IDKindType, id: "operation/openapi/x"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, has := ir.IDPath(tc.kind, tc.id)
			if got != tc.want || has != tc.wantHas {
				t.Errorf("IDPath(%q, %q) = (%q, %v), want (%q, %v)",
					tc.kind, tc.id, got, has, tc.want, tc.wantHas)
			}
		})
	}
}

// TestIDKinds_ListsEveryKindConstant holds the one hand-written list of kind
// prefixes to the constants this package declares. Document.IDSpaces is keyed by
// the list and irverify rejects a key outside it, so a kind added as a constant
// and not listed would make every document that declares its namespaces invalid.
func TestIDKinds_ListsEveryKindConstant(t *testing.T) {
	t.Parallel()
	var declared []string
	for c := range irDecls(t).Objects[*types.Const]() {
		if !strings.HasPrefix(c.Name(), "IDKind") {
			continue
		}
		require.Equal(t, constant.String, c.Val().Kind(), "%s is not a string constant", c.Name())
		declared = append(declared, constant.StringVal(c.Val()))
	}
	require.NotEmpty(t, declared, "the ir sources must declare kind constants")
	slices.Sort(declared)

	listed := ir.IDKinds()
	slices.Sort(listed)
	assert.Equal(t, declared, listed, "IDKinds must name every IDKind constant, once each")
}

// TestIDKinds_NoKindOpensAnother holds the kind list to the property that lets
// an ID's kind be read off its prefix: no kind followed by the separator opens
// another kind's prefix, and an ID of one kind is no well-formed ID of another.
// The pairs are of positions in the list, so two kinds spelled alike are a pair
// and fail it.
func TestIDKinds_NoKindOpensAnother(t *testing.T) {
	t.Parallel()
	kinds := ir.IDKinds()
	require.NotEmpty(t, kinds)
	for i := range kinds {
		for j := range kinds {
			if i == j {
				continue
			}
			assert.False(t, strings.HasPrefix(kinds[i]+ir.IDSeparator, kinds[j]+ir.IDSeparator),
				"kind %q (position %d) opens with kind %q (position %d)", kinds[i], i, kinds[j], j)
			assert.False(t, ir.WellFormedID(kinds[j], kinds[i]+ir.IDSeparator+"x"),
				"an ID of kind %q (position %d) must not be well-formed as kind %q (position %d)",
				kinds[i], i, kinds[j], j)
		}
	}
}

// TestIDKinds_ChannelAndMessageKindsAreListedInOrder pins the spelling of the
// two kinds that name the messaging registries and their place at the end of
// the list, after every kind that existed before them.
func TestIDKinds_ChannelAndMessageKindsAreListedInOrder(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "channel", ir.IDKindChannel)
	assert.Equal(t, "message", ir.IDKindMessage)

	kinds := ir.IDKinds()
	require.GreaterOrEqual(t, len(kinds), 2)
	assert.Equal(t, []string{ir.IDKindChannel, ir.IDKindMessage}, kinds[len(kinds)-2:])
	assert.True(t, ir.WellFormedID(ir.IDKindChannel, "channel/x/c"))
	assert.True(t, ir.WellFormedID(ir.IDKindMessage, "message/x/evt"))
	assert.False(t, ir.WellFormedID(ir.IDKindChannel, "message/x/evt"))
	assert.False(t, ir.WellFormedID(ir.IDKindMessage, "channel/x/c"))
	space, ok := ir.IDSpace(ir.IDKindMessage, "message/x/evt")
	assert.True(t, ok)
	assert.Equal(t, "x", space)
}

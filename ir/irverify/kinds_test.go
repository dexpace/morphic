// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

// primitiveKindDocument interns one primitive of kind at the ID that kind
// derives, so the document is sound in every way except the kind itself —
// checkPrimitiveIDs has nothing to say about it and only the new claim can
// fire.
func primitiveKindDocument(kind ir.PrimitiveKind) *ir.Document {
	id := ir.PrimitiveTypeID(kind)
	return &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{id: &ir.Primitive{
		ID:            id,
		Provenance:    ir.Provenance{Source: ir.NoSource},
		PrimitiveKind: kind,
	}}}
}

// TestVerify_UndeclaredPrimitiveKindIsAViolation is the case checkPrimitiveIDs
// is blind to: the ID is derived from the kind, so it agrees with it —
// consistently, and wrongly. An emitter switching on PrimitiveKind has no arm
// for any of these.
func TestVerify_UndeclaredPrimitiveKindIsAViolation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		kind ir.PrimitiveKind
	}{
		{name: "an invented kind", kind: "flt"},
		{name: "a re-cased declared kind", kind: "Float64"},
		{name: "a near miss on a declared kind", kind: "datetimeOffset"},
		{name: "not an identifier at all", kind: "¡no such kind¡"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := verifyDeclared(primitiveKindDocument(tc.kind))
			require.Len(t, got, 1, "the ID derives from the kind, so nothing else can be wrong")
			assert.Equal(t, "ir/unknown-primitive-kind", got[0].Code)
			assert.Equal(t, "types["+string(ir.PrimitiveTypeID(tc.kind))+"]", got[0].Path)
			assert.Contains(t, got[0].Message, string(tc.kind))
		})
	}
}

// TestVerify_NilTypeBesideAPrimitiveDoesNotPanic holds checkPrimitiveKinds to
// the report-only guarantee, at the nil shape that can actually break it.
//
// An untyped nil fails the *ir.Primitive assertion, so a check with no guard at
// all skips it and looks safe; a typed nil satisfies the assertion, and the kind
// read behind it is a real dereference. Planting only the untyped one leaves
// ir.IsNilTypeDef removable here with the whole suite green — which is what it
// was, until this case was written.
func TestVerify_NilTypeBesideAPrimitiveDoesNotPanic(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		entry ir.TypeDef
	}{
		{"an untyped nil entry", nil},
		{"a typed nil primitive", (*ir.Primitive)(nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := primitiveKindDocument("flt")
			doc.Types["type/x/Nil"] = tc.entry

			var got []irverify.Violation
			require.NotPanics(t, func() { got = verifyDeclared(doc) })
			assert.Contains(t, violationCodes(got), "ir/unknown-primitive-kind", "the bad kind is still reported")
			assert.Contains(t, violationCodes(got), "ir/nil-type", "the nil entry is reported by its own check")
		})
	}
}

// TestVerify_DeclaredPrimitiveKindIsClean is the other half of the proof: a
// check that cannot report nothing is no better than one that cannot fire. The
// documents differ from the ones above only in the kind, so nothing but the
// kind can be what the check reads.
func TestVerify_DeclaredPrimitiveKindIsClean(t *testing.T) {
	t.Parallel()
	for _, kind := range []ir.PrimitiveKind{ir.PrimitiveString, ir.PrimitiveFloat64, ir.PrimitiveDatetimeOffset, ir.PrimitiveAny} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, verifyDeclared(primitiveKindDocument(kind)))
		})
	}
}

// authDoc interns one auth scheme naming kind, keyed by and carrying a
// well-formed ID and a full naming, so nothing but the mechanism is open to
// question.
func authDoc(kind ir.AuthKind) *ir.Document {
	const id ir.AuthID = "auth/openapi/components/securitySchemes/token"
	return &ir.Document{IRVersion: ir.IRVersion, Auth: map[ir.AuthID]ir.AuthScheme{id: {
		ID: id, Name: named("token"), Kind: kind,
		Provenance: ir.Provenance{Source: ir.NoSource},
	}}}
}

// TestVerify_UndeclaredAuthKindIsAViolation covers the class the compiler's own
// report closed one instance of. The empty kind is the shape that reached the
// IR: a scheme interned naming no mechanism at all, indistinguishable from a
// sound one to every check that reads only a key and an ID.
func TestVerify_UndeclaredAuthKindIsAViolation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		kind ir.AuthKind
	}{
		{name: "no mechanism at all", kind: ""},
		{name: "a misspelled mechanism", kind: "api_key"},
		{name: "an invented mechanism", kind: "mtls-but-not-really"},
		{name: "a re-cased mechanism", kind: "OAuth2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := verifyDeclared(authDoc(tc.kind))
			require.Len(t, got, 1)
			assert.Equal(t, "ir/unknown-auth-kind", got[0].Code)
			assert.Equal(t, "auth[auth/openapi/components/securitySchemes/token]", got[0].Path)
		})
	}
}

// streamingDoc returns a clean document whose one operation has the given mode.
func streamingDoc(mode ir.StreamingMode) *ir.Document {
	doc := validDoc()
	doc.Services = []ir.Service{{
		ID:   "service/x/S",
		Name: named("svc"),
		Groups: []ir.OperationGroup{{
			ID:         "operation-group/x/S/g",
			Name:       named("g"),
			Operations: []ir.Operation{{ID: "operation/x/S/a", Name: named("a"), Streaming: mode}},
		}},
	}}
	return doc
}

// TestVerify_UndeclaredStreamingModeIsAViolation holds Operation.Streaming to the
// modes ir declares. "none" is the spelling the empty mode replaced, so a
// document still writing it is reported rather than read as a stream (GitHub
// #978).
func TestVerify_UndeclaredStreamingModeIsAViolation(t *testing.T) {
	t.Parallel()
	for _, mode := range []ir.StreamingMode{"none", "duplex", "Server"} {
		got := verifyDeclared(streamingDoc(mode))
		require.Len(t, got, 1, "%q", mode)
		assert.Equal(t, "ir/unknown-streaming-mode", got[0].Code, "%q", mode)
		assert.Equal(t, "document.Services[0].Groups[0].Operations[0].Streaming", got[0].Path, "%q", mode)
	}
}

// TestVerify_DeclaredStreamingModesAreClean is the report-nothing half: every
// declared mode verifies, the empty one included, since most operations do not
// stream.
func TestVerify_DeclaredStreamingModesAreClean(t *testing.T) {
	t.Parallel()
	for _, mode := range []ir.StreamingMode{ir.StreamingNone, ir.StreamingClient, ir.StreamingServer, ir.StreamingBidirectional} {
		assert.Empty(t, verifyDeclared(streamingDoc(mode)), "%q", mode)
	}
}

// TestVerify_DeclaredAuthKindIsClean holds the report-nothing half: the same
// document with a mechanism ir declares must yield nothing.
func TestVerify_DeclaredAuthKindIsClean(t *testing.T) {
	t.Parallel()
	for _, kind := range []ir.AuthKind{ir.AuthKindOAuth2, ir.AuthKindAPIKey, ir.AuthKindX509, ir.AuthKindCustom} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, verifyDeclared(authDoc(kind)))
		})
	}
}

// TestVerify_AnEnumsUndeclaredValueTypeIsAViolation holds an Enum's ValueType
// to the declared kinds as a primitive's kind is held, at the field. An empty
// one is undeclared too, since every member's value has a primitive.
func TestVerify_AnEnumsUndeclaredValueTypeIsAViolation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		vt    ir.PrimitiveKind
		paths []string
	}{
		{"an invented kind", "flt", []string{"types[type/x/E].ValueType"}},
		{"none", "", []string{"types[type/x/E].ValueType"}},
		{"a declared kind", ir.PrimitiveInt64, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := &ir.Document{Types: ir.TypeRegistry{"type/x/E": &ir.Enum{ID: "type/x/E", ValueType: tc.vt}}}

			assert.Equal(t, tc.paths, violationPaths(irverify.Verify(doc), "ir/unknown-primitive-kind"))
		})
	}
}

// TestVerify_ALiteralsUndeclaredValueTypeIsAViolation holds a Literal's
// ValueType to the declared kinds as a primitive's kind is held, at the field,
// while an empty one, which says no primitive types the value, is sound.
func TestVerify_ALiteralsUndeclaredValueTypeIsAViolation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		vt    ir.PrimitiveKind
		paths []string
	}{
		{"an invented kind", "flt", []string{"types[type/x/L].ValueType"}},
		{"a declared kind", ir.PrimitiveDate, nil},
		{"none", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := &ir.Document{Types: ir.TypeRegistry{"type/x/L": &ir.Literal{
				ID: "type/x/L", Value: ir.Value{Kind: ir.ValueString, String: "a"}, ValueType: tc.vt,
			}}}
			assert.Equal(t, tc.paths, violationPaths(irverify.Verify(doc), "ir/unknown-primitive-kind"))
		})
	}
}

// TestVerify_UndeclaredStabilityIsAViolation holds the check at both carriers a
// walk meets, nested groups included: the field is held by its type, so a
// carrier the check named by hand would be the one a new struct escapes.
func TestVerify_UndeclaredStabilityIsAViolation(t *testing.T) {
	t.Parallel()
	const operationPath = "document.Services[0].Groups[0].Operations[0].Stability"
	tests := []struct {
		name string
		edit func(*ir.Document)
		path string
	}{
		{"an operation", func(document *ir.Document) {
			document.Services[0].Groups[0].Operations[0].Stability = "preview"
		}, operationPath},
		{"a group", func(document *ir.Document) {
			document.Services[0].Groups[0].Stability = "GA"
		}, "document.Services[0].Groups[0].Stability"},
		{"a nested group", func(document *ir.Document) {
			document.Services[0].Groups[0].Groups = []ir.OperationGroup{{ID: "operation-group/x/nested", Stability: "Beta"}}
		}, "document.Services[0].Groups[0].Groups[0].Stability"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := singleOperationDocument(ir.Operation{ID: "operation/x/S/op"})
			tc.edit(doc)
			var got []string
			for _, violation := range irverify.Verify(doc) {
				if violation.Code == "ir/unknown-stability" {
					got = append(got, violation.Path)
				}
			}
			assert.Equal(t, []string{tc.path}, got)
		})
	}
}

// TestVerify_DeclaredStabilityIsClean is the other half: every declared tier
// passes, and so does the empty value, which states none and is the shape of
// most operations a compiler reads no tier for.
func TestVerify_DeclaredStabilityIsClean(t *testing.T) {
	t.Parallel()
	for _, tier := range []ir.Stability{ir.StabilityUnstated, ir.StabilityAlpha, ir.StabilityBeta, ir.StabilityStable} {
		t.Run(string(tier), func(t *testing.T) {
			t.Parallel()
			assert.NotContains(t, violationCodes(irverify.Verify(singleOperationDocument(ir.Operation{ID: "operation/x/S/op", Stability: tier}))),
				"ir/unknown-stability")
		})
	}
}

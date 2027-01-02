// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"encoding/json/v2"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// allReasons is the closed reason set from ir/unmodeled.go, listed by name so
// deleting or renaming a constant breaks the build here. ReasonOutOfScope is
// reached like the rest: the OpenAPI compiler's dialect walk writes it for the
// `$id`, `$schema` and `$vocabulary` keywords it keeps but the IR excludes on
// purpose (compilers/openapi/internal/annotation, dialectAt).
var allReasons = []ir.UnmodeledReason{
	ir.ReasonVendorExtension, ir.ReasonValidationOnly, ir.ReasonDegradedLowering,
	ir.ReasonUnimplemented, ir.ReasonOutOfScope,
}

// docWithUnmodeled hangs unmodeled off validDoc's model, an Unmodeled site the
// walk reaches through the Types registry.
func docWithUnmodeled(unmodeled ir.Unmodeled) *ir.Document {
	doc := validDoc()
	doc.Types["type/x/Model"].Common().Unmodeled = unmodeled
	return doc
}

// TestVerify_EveryDeclaredReasonIsClean pins the negative half of the reason
// check: none of the declared values may be reported, or the check would fail
// documents it exists to pass.
func TestVerify_EveryDeclaredReasonIsClean(t *testing.T) {
	unmodeled := ir.Unmodeled{}
	for _, unmodeledReason := range allReasons {
		unmodeled["openapi:"+string(unmodeledReason)] = ir.UnmodeledEntry{Reason: unmodeledReason, Value: ir.RawValue(`1`)}
	}
	assert.Empty(t, verifyDeclared(docWithUnmodeled(unmodeled)))
}

// TestVerify_EmptyUnmodeledReasonIsAViolation pins the defect every other check
// let through: an entry that round-trips clean and passes passes.Validate while
// carrying a reason no consumer's switch can route.
func TestVerify_EmptyUnmodeledReasonIsAViolation(t *testing.T) {
	doc := docWithUnmodeled(ir.Unmodeled{
		"openapi:x-rate-limit": {Value: ir.RawValue(`100`)},
	})
	got := verifyDeclared(doc)
	require.NotEmpty(t, got)
	assert.Equal(t, "ir/empty-unmodeled-reason", got[0].Code)
	assert.Equal(t, "document.Types[type/x/Model].Unmodeled[openapi:x-rate-limit]", got[0].Path)
}

// TestVerify_UnknownUnmodeledReasonIsAViolation covers the other way a bare
// string enum goes wrong: a value that deserializes happily but names no
// declared reason.
func TestVerify_UnknownUnmodeledReasonIsAViolation(t *testing.T) {
	doc := docWithUnmodeled(ir.Unmodeled{
		"openapi:x-rate-limit": {Reason: "totally_invented", Value: ir.RawValue(`100`)},
	})
	got := verifyDeclared(doc)
	require.NotEmpty(t, got)
	assert.Equal(t, "ir/unknown-unmodeled-reason", got[0].Code)
	assert.Contains(t, got[0].Message, "totally_invented")
}

// TestVerify_EmptyUnmodeledKeyIsAViolation checks the key half alone: a valid
// reason must not mask an unlookupable key.
func TestVerify_EmptyUnmodeledKeyIsAViolation(t *testing.T) {
	doc := docWithUnmodeled(ir.Unmodeled{
		"": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`1`)},
	})
	got := verifyDeclared(doc)
	require.Len(t, got, 1)
	assert.Equal(t, "ir/empty-unmodeled-key", got[0].Code)
	assert.Equal(t, `document.Types[type/x/Model].Unmodeled[""]`, got[0].Path)
}

// TestVerify_EmptyKeyAndReasonReportBoth pins that the two defects are checked
// independently, so a doubly-broken entry names both rather than stopping at
// the first.
func TestVerify_EmptyKeyAndReasonReportBoth(t *testing.T) {
	doc := docWithUnmodeled(ir.Unmodeled{"": {Value: ir.RawValue(`1`)}})
	codes := codesOf(verifyDeclared(doc))
	assert.Contains(t, codes, "ir/empty-unmodeled-key")
	assert.Contains(t, codes, "ir/empty-unmodeled-reason")
}

// TestVerify_UnmodeledIsCheckedBelowTheTopLevel confirms the check rides the
// generic walk rather than a hand-listed set of carriers: the same defect must
// be found on a nested Unmodeled map no registry walk would reach.
func TestVerify_UnmodeledIsCheckedBelowTheTopLevel(t *testing.T) {
	doc := validDoc()
	doc.Services = []ir.Service{{
		ID:   "service/x/S",
		Name: named("s"),
		Groups: []ir.OperationGroup{{
			ID:   "operation-group/x/S/g",
			Name: named("g"),
			Operations: []ir.Operation{{
				ID:        "operation/x/S/op",
				Name:      named("op"),
				Unmodeled: ir.Unmodeled{"openapi:x-internal": {Value: ir.RawValue(`true`)}},
			}},
		}},
	}}
	assert.Contains(t, codesOf(verifyDeclared(doc)), "ir/empty-unmodeled-reason")
}

// badPayloads is every shape of ir.RawValue that is not a JSON value. Empty is
// the one a nil guard lets through, nil is the one that marshals but does not
// come back equal, and the duplicate-name and invalid-UTF-8 entries are the
// two classes a jsontext reading refuses that the byte-level json.Valid it
// replaced did not.
var badPayloads = map[string]ir.RawValue{
	"malformed":      ir.RawValue(`{not json}`),
	"empty":          {}, // non-nil and zero length: the state a nil guard admits
	"nil":            nil,
	"duplicate name": ir.RawValue(`{"a":1,"a":2}`),
	"invalid UTF-8":  ir.RawValue([]byte("\"bad\xffutf8\"")),
}

// TestVerify_InvalidUnmodeledValueIsAViolation covers the field the unmodeled
// check used to skip: an entry whose key and reason are both fine, carrying
// bytes the document cannot be marshaled with.
func TestVerify_InvalidUnmodeledValueIsAViolation(t *testing.T) {
	for name, payload := range badPayloads {
		t.Run(name, func(t *testing.T) {
			doc := docWithUnmodeled(ir.Unmodeled{
				"openapi:x-rate-limit": {Reason: ir.ReasonVendorExtension, Value: payload},
			})
			got := verifyDeclared(doc)
			require.Len(t, got, 1)
			assert.Equal(t, "ir/invalid-raw-value", got[0].Code)
			assert.Equal(t, "document.Types[type/x/Model].Unmodeled[openapi:x-rate-limit]", got[0].Path)
			assert.Contains(t, got[0].Message, "unmodeled entry")
			// A nil payload encodes, as null; only the others stop the document.
			consequence := "cannot be marshaled"
			if payload == nil {
				consequence = "decodes back as the bytes null"
			}
			assert.Contains(t, got[0].Message, consequence)
		})
	}
}

// TestVerify_ValidUnmodeledValuesAreClean pins the negative half across the JSON
// value kinds a preserved construct can be, so the check cannot pass by
// rejecting everything.
func TestVerify_ValidUnmodeledValuesAreClean(t *testing.T) {
	unmodeled := ir.Unmodeled{}
	for i, raw := range []string{`null`, `true`, `12.5`, `"s"`, `[1,2]`, `{"a":{"b":[]}}`, ` 1 `} {
		unmodeled["openapi:x-"+string(rune('a'+i))] = ir.UnmodeledEntry{
			Reason: ir.ReasonVendorExtension,
			Value:  ir.RawValue(raw),
		}
	}
	assert.Empty(t, verifyDeclared(docWithUnmodeled(unmodeled)))
}

// rawConfigCarriers builds one document per field that carries an ir.RawConfig,
// each holding payload at that field, paired with the path the violation must
// name. RawConfig is the half of the escape hatch nothing guarded: no compiler
// writes one yet, and these five fields are where an AsyncAPI compiler will.
func rawConfigCarriers(payload ir.RawValue) map[string]struct {
	doc  *ir.Document
	path string
} {
	cfg := map[string]ir.RawConfig{"kafka": {"clientId": payload}}
	server := validDoc()
	server.Servers = map[ir.ServerID]ir.Server{
		"server/x/a": {ID: "server/x/a", Name: named("a"), URLTemplate: "https://x", Bindings: cfg},
	}
	channel := validDoc()
	channel.Channels = map[ir.ChannelID]ir.Channel{
		"channel/a": {ID: "channel/a", Name: named("a"), Bindings: cfg},
	}
	message := validDoc()
	message.Messages = map[ir.MessageID]ir.Message{
		"message/a": {ID: "message/a", Name: named("a"), Bindings: cfg},
	}
	operation := validDoc()
	operation.Channels = map[ir.ChannelID]ir.Channel{"channel/a": {ID: "channel/a", Name: named("a")}}
	operation.Services = []ir.Service{{ID: "service/x/S", Name: named("s"), Groups: []ir.OperationGroup{{
		ID:   "operation-group/x/S/g",
		Name: named("g"),
		Operations: []ir.Operation{{
			ID:   "operation/x/S/op",
			Name: named("op"),
			Bindings: ir.OperationBindings{Message: &ir.MessageBinding{
				Channel:   "channel/a",
				Direction: ir.MessageDirectionSend,
				Bindings:  cfg,
			}},
		}},
	}}}}
	protocol := validDoc()
	protocol.Services = []ir.Service{{
		ID:        "service/x/S",
		Name:      named("s"),
		Protocols: []ir.ProtocolDecl{{Name: "grpc", Options: ir.RawConfig{"clientId": payload}}},
	}}

	return map[string]struct {
		doc  *ir.Document
		path string
	}{
		"Server.Bindings":         {server, "document.Servers[server/x/a].Bindings[kafka][clientId]"},
		"Channel.Bindings":        {channel, "document.Channels[channel/a].Bindings[kafka][clientId]"},
		"Message.Bindings":        {message, "document.Messages[message/a].Bindings[kafka][clientId]"},
		"MessageBinding.Bindings": {operation, "document.Services[0].Groups[0].Operations[0].Bindings.Message.Bindings[kafka][clientId]"},
		"ProtocolDecl.Options":    {protocol, "document.Services[0].Protocols[0].Options[clientId]"},
	}
}

// TestVerify_InvalidRawConfigValueIsAViolation drives every RawConfig carrier in
// the IR with every payload shape that is not a JSON value.
func TestVerify_InvalidRawConfigValueIsAViolation(t *testing.T) {
	for payloadName, payload := range badPayloads {
		for carrier, tc := range rawConfigCarriers(payload) {
			t.Run(carrier+"/"+payloadName, func(t *testing.T) {
				got := verifyDeclared(tc.doc)
				require.Len(t, got, 1)
				assert.Equal(t, "ir/invalid-raw-value", got[0].Code)
				assert.Equal(t, tc.path, got[0].Path)
				assert.Contains(t, got[0].Message, "protocol config")
			})
		}
	}
}

// TestVerify_RawConfigEntryWithAnEmptyKeyIsSpelledAsTheWalkSpellsIt pins the
// path of a protocol config entry keyed "", which the walk renders as empty
// brackets. An Unmodeled entry so keyed spells "" quoted instead, because its
// empty key is a defect of its own.
func TestVerify_RawConfigEntryWithAnEmptyKeyIsSpelledAsTheWalkSpellsIt(t *testing.T) {
	doc := validDoc()
	doc.Servers = map[ir.ServerID]ir.Server{"server/x/a": {
		ID: "server/x/a", Name: named("a"), URLTemplate: "https://x", Bindings: map[string]ir.RawConfig{
			"kafka": {"": ir.RawValue(`{`)},
		},
	}}
	got := verifyDeclared(doc)
	require.Len(t, got, 1)
	assert.Equal(t, "ir/invalid-raw-value", got[0].Code)
	assert.Equal(t, "document.Servers[server/x/a].Bindings[kafka][]", got[0].Path)
}

// TestVerify_ValidRawConfigIsClean pins the negative half at every carrier: a
// declared protocol binding holding real JSON must pass everywhere.
func TestVerify_ValidRawConfigIsClean(t *testing.T) {
	for carrier, tc := range rawConfigCarriers(ir.RawValue(`{"a":1}`)) {
		t.Run(carrier, func(t *testing.T) {
			assert.Empty(t, verifyDeclared(tc.doc))
		})
	}
}

// TestVerify_InvalidRawValueIsWhatBreaksTheDocument ties the check to the
// invariant it protects rather than to its own definition of valid. Every
// payload but nil — malformed, empty, a duplicate name, invalid UTF-8 — fails
// json.Marshal for the whole document — one entry anywhere costs the entire
// artifact — and a nil payload marshals but decodes back as the four bytes
// "null", so the document no longer round-trips to an equal one (invariant #7).
func TestVerify_InvalidRawValueIsWhatBreaksTheDocument(t *testing.T) {
	for name, payload := range badPayloads {
		t.Run(name, func(t *testing.T) {
			doc := docWithUnmodeled(ir.Unmodeled{
				"openapi:x": {Reason: ir.ReasonVendorExtension, Value: payload},
			})
			require.Equal(t, []string{"ir/invalid-raw-value"}, codesOf(verifyDeclared(doc)))

			encoded, err := json.Marshal(doc)
			if payload == nil {
				require.NoError(t, err)
				var back ir.Document
				require.NoError(t, json.Unmarshal(encoded, &back))
				assert.Equal(t, ir.RawValue("null"),
					back.Types["type/x/Model"].Common().Unmodeled["openapi:x"].Value,
					"a nil payload does not come back as one")
				return
			}
			require.Error(t, err, "the whole document must fail to marshal")
		})
	}
}

// TestUnmodeledEntryFields_MatchTheIRShape guards the fields
// checkRawPayloads reads by name, the coupling the Go compiler cannot check.
// Reason is read as a string and Value as a byte slice, and Bytes() panics on
// the zero reflect.Value a rename would leave behind — so a rename in ir must
// fail here rather than inside Verify on the first document that carries an
// unmodeled entry.
func TestUnmodeledEntryFields_MatchTheIRShape(t *testing.T) {
	t.Parallel()
	entry := reflect.TypeFor[ir.UnmodeledEntry]()
	for field, kind := range map[string]reflect.Kind{
		"Reason":  reflect.String,
		"Value":   reflect.Slice,
		"Targets": reflect.Map,
	} {
		f, ok := entry.FieldByName(field)
		require.True(t, ok, "UnmodeledEntry has no field %s, which checkRawPayloads reads by name", field)
		assert.Equal(t, kind, f.Type.Kind(), "UnmodeledEntry.%s", field)
	}
	value, _ := entry.FieldByName("Value")
	assert.Equal(t, reflect.Uint8, value.Type.Elem().Kind(), "UnmodeledEntry.Value must stay a byte slice")
	assert.Equal(t, reflect.Uint8, reflect.TypeFor[ir.RawConfig]().Elem().Elem().Kind(),
		"RawConfig must stay a map of byte slices")
}

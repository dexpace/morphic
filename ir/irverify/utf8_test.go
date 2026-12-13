// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// utf8Carrier is one place in the document graph that can hold an ill-formed
// string, and what the repaired shape looks like once it does not.
type utf8Carrier struct {
	// name identifies the carrier in test output.
	name string
	// plant returns a document that is otherwise clean except for s at this
	// carrier's one position, plus the ir/invalid-utf8 paths s produces there.
	plant func(s string) (*ir.Document, []string)
	// repair is a well-formed, neutral replacement for s that also satisfies
	// whatever other rule this position enforces — the naming grammar for
	// Canonical and Hint, agreement with an existing alias list for the alias
	// carrier — so the repaired document has nothing left for any check to
	// report.
	repair string
	// others are the codes other than ir/invalid-utf8 the ill-formed string
	// draws at this position; empty where it draws none.
	others []string
}

// utf8Carriers covers the four carriers GitHub #507 named — a type's registry
// key and its own ID, a documentation string, a typed string value, the
// document's own title — and adds a diagnostic's message and its provenance
// pointer and node, an Unmodeled key, each Naming channel, and an alias. Each
// plant function builds a document that verifies clean apart from the one
// string under test — reusing validDoc, modelNamed and friends is what keeps
// that true without restating it per row.
func utf8Carriers() []utf8Carrier {
	return []utf8Carrier{
		{
			name: "type registry key and its node ID",
			plant: func(text string) (*ir.Document, []string) {
				id := ir.TypeID("type/x/" + text)
				model := &ir.Model{ID: id, Name: ir.Naming{Source: "Model", Canonical: "model"}}
				doc := &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{id: model}}
				path := "document.Types[" + string(id) + "]"
				return doc, []string{path + ".key", path + ".ID"}
			},
			repair: "M",
		},
		{
			name: "Docs.Description",
			plant: func(text string) (*ir.Document, []string) {
				doc := validDoc()
				doc.Docs.Description = text
				return doc, []string{"document.Docs.Description"}
			},
			repair: "fine",
		},
		{
			name: "a string Value.Str",
			plant: func(text string) (*ir.Document, []string) {
				doc := validDoc()
				doc.Types["type/x/L"] = &ir.Literal{
					ID:    "type/x/L",
					Name:  ir.Naming{Source: "l", Canonical: "l"},
					Value: ir.Value{Kind: ir.ValueString, String: text},
				}
				return doc, []string{"document.Types[type/x/L].Value.String"}
			},
			repair: "fine",
		},
		{
			name: "Document.Name",
			plant: func(text string) (*ir.Document, []string) {
				doc := validDoc()
				doc.Name = text
				return doc, []string{"document.Name"}
			},
			repair: "Fine API",
		},
		{
			name: "a diagnostic message",
			plant: func(text string) (*ir.Document, []string) {
				doc := validDoc()
				doc.Diagnostics = []ir.Diagnostic{
					// A leading, clean diagnostic built through the constructor pins
					// that the path addresses this entry by its own index rather than
					// the slice as a whole.
					ir.NewDiagnostic(ir.SeverityWarning, "openapi/validation", "clean", ir.Provenance{}),
					{Severity: ir.SeverityError, Code: "openapi/validation", Message: text},
				}
				return doc, []string{"document.Diagnostics[1].Message"}
			},
			repair: "also clean",
		},
		{
			name: "a diagnostic's provenance pointer",
			plant: func(text string) (*ir.Document, []string) {
				doc := validDoc()
				pointer := jsontext.Pointer("/components/schemas/" + text)
				doc.Diagnostics = []ir.Diagnostic{
					ir.NewDiagnostic(ir.SeverityError, "openapi/validation", "message", ir.Provenance{Pointer: pointer}),
				}
				return doc, []string{"document.Diagnostics[0].Provenance.Pointer"}
			},
			// NewDiagnostic sanitizes Message, not Provenance: a validator-derived
			// pointer reaches the document exactly as handed to it (GitHub #520).
			// The pointer is otherwise well-formed, so the empty others also pins
			// that ir/provenance-pointer-malformed leaves these bytes to this rule.
			repair: "Foo",
		},
		{
			name: "a diagnostic's provenance node",
			plant: func(text string) (*ir.Document, []string) {
				doc := validDoc()
				doc.Diagnostics = []ir.Diagnostic{
					ir.NewDiagnostic(ir.SeverityError, "ir/dangling-type-ref", "message",
						ir.Provenance{Source: ir.NoSource, Node: text}),
				}
				return doc, []string{"document.Diagnostics[0].Provenance.Node"}
			},
			// A pass spells its node from the walk, map keys included, and nothing
			// sanitizes it on the way in.
			repair: "type/x/Model",
		},
		{
			name: "an Unmodeled map key",
			plant: func(text string) (*ir.Document, []string) {
				doc := docWithUnmodeled(ir.Unmodeled{
					"openapi:" + text: {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`1`)},
				})
				return doc, []string{"document.Types[type/x/Model].Unmodeled[openapi:" + text + "].key"}
			},
			repair: "x-rate-limit",
		},
		{
			name: "Naming.Source",
			plant: func(text string) (*ir.Document, []string) {
				doc := modelNamed(ir.Naming{Source: text, Canonical: ir.CanonicalWords(text)})
				return doc, []string{"document.Types[type/x/M].Name.Source"}
			},
			repair: "good",
		},
		{
			name: "Naming.Canonical",
			plant: func(text string) (*ir.Document, []string) {
				return canonicalOnly(text), []string{"document.Types[type/x/M].Name.Canonical"}
			},
			repair: "good",
			others: []string{"ir/naming-cased", "ir/naming-not-words"},
		},
		{
			name: "Naming.Hint",
			plant: func(text string) (*ir.Document, []string) {
				return hintOnly(text), []string{"document.Types[type/x/M].Name.Hint"}
			},
			repair: "good",
			others: []string{"ir/naming-cased", "ir/naming-not-words"},
		},
		{
			name: "a Naming alias",
			plant: func(text string) (*ir.Document, []string) {
				doc := modelNamed(ir.Naming{Source: "m", Canonical: "m", Aliases: []string{"ok", text}})
				return doc, []string{"document.Types[type/x/M].Name.Aliases[1]"}
			},
			repair: "good",
		},
	}
}

// TestVerify_InvalidUTF8IsReported drives one ill-formed string through every
// carrier utf8Carriers names and pins GitHub #507: Verify reports
// ir/invalid-utf8 at the string's own walk path, the message quotes nothing and
// is itself readable, and the document fails to encode until the string is
// repaired, when Verify has nothing left to say.
//
// Canonical and Hint also draw ir/naming-cased and ir/naming-not-words, since
// the replacement rune is neither lowercase-idempotent nor a word character
// (GitHub #400), so those rows list them as others. Every row's other codes are
// compared exactly, so any further check firing on one turns it red.
func TestVerify_InvalidUTF8IsReported(t *testing.T) {
	t.Parallel()
	ill := string([]byte{'c', 'a', 'f', 0xe9})
	require.False(t, utf8.ValidString(ill), "the fixture has to be ill-formed to test anything")

	for _, utf8Carrier := range utf8Carriers() {
		t.Run(utf8Carrier.name, func(t *testing.T) {
			t.Parallel()
			doc, wantPaths := utf8Carrier.plant(ill)
			got := verifyDeclared(doc)

			var utf8Paths, others []string
			for _, violation := range got {
				if violation.Code != "ir/invalid-utf8" {
					others = append(others, violation.Code)
					continue
				}
				utf8Paths = append(utf8Paths, violation.Path)
				assert.NotContains(t, violation.Message, ill, "the report does not repeat the bad bytes")
				assert.True(t, utf8.ValidString(violation.Message), "the report is itself readable")
			}
			assert.ElementsMatch(t, wantPaths, utf8Paths)
			assert.ElementsMatch(t, utf8Carrier.others, others, "codes other than ir/invalid-utf8")

			_, err := json.Marshal(doc)
			require.Error(t, err, "a document holding one ill-formed string must not encode")

			clean, _ := utf8Carrier.plant(utf8Carrier.repair)
			assert.Empty(t, verifyDeclared(clean), "repairing the one bad string leaves nothing to report")
			_, err = json.Marshal(clean)
			require.NoError(t, err, "a document holding only well-formed strings must encode")
		})
	}
}

// TestVerify_RawPayloadUTF8IsNotDoublyReported pins the division of labour
// checkUTF8's own doc states: the walk skips byte sequences, so an ill-formed
// byte inside an Unmodeled or RawConfig payload is never reached by it. It is
// ir/invalid-raw-value's to report — the payload's jsontext reading already
// rejects invalid UTF-8 inside it — and reported once, not twice.
func TestVerify_RawPayloadUTF8IsNotDoublyReported(t *testing.T) {
	t.Parallel()
	doc := docWithUnmodeled(ir.Unmodeled{
		"openapi:x-rate-limit": {Reason: ir.ReasonVendorExtension, Value: badPayloads["invalid UTF-8"]},
	})
	assert.Equal(t, []string{"ir/invalid-raw-value"}, codesOf(verifyDeclared(doc)))
}

// TestVerify_ValidUTF8DiagnosticIsClean confirms a well-formed message — the
// only kind ir.NewDiagnostic can emit — raises no violation, even when its
// source text was ill-formed before coercion. Moved here from the removed
// diagnostics_test.go: it is the one diagnostic-specific claim that survives
// the fold into checkUTF8, since every carrier this file drives repairs by
// replacing the bad string directly rather than by routing it through a
// sanitizing constructor.
func TestVerify_ValidUTF8DiagnosticIsClean(t *testing.T) {
	t.Parallel()
	doc := validDoc()
	doc.Diagnostics = []ir.Diagnostic{
		ir.NewDiagnostic(ir.SeverityError, "openapi/validation", "bad \xe0\xa5 byte", ir.Provenance{}),
	}
	assert.NotContains(t, codesOf(verifyDeclared(doc)), "ir/invalid-utf8")
}

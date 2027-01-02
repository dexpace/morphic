// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

// enumCase is one wire enum the document holds to a declared set: where a
// fixture writes a value, the code and path a value outside the set draws, and
// the values inside it, each of which must draw none.
type enumCase struct {
	place   func(doc *ir.Document, value string)
	code    string
	path    string
	valid   []string
	invalid []string
}

// enumCases is one case per wire enum of the documents that irverify did not
// hold. An enum with an empty form that its field's comment lists as a value
// (AdditionalMode, PresenceKind, IdempotencyKind) holds "" among its valid
// values, and one whose comment gives a closed list with no empty form
// (HTTPLocation, MessageDirection, PageStrategy) draws the code for "".
func enumCases() map[string]enumCase {
	return map[string]enumCase{
		"AdditionalMode": {
			place: func(doc *ir.Document, v string) {
				doc.Types["type/x/M"].(*ir.Model).AdditionalPropertiesMode = ir.AdditionalMode(v)
			},
			code: "ir/unknown-additional-mode",
			path: "types[type/x/M].AdditionalPropertiesMode",
			valid: []string{
				string(ir.AdditionalUnspecified), string(ir.AdditionalClosed), string(ir.AdditionalClosedAfterComposition),
			},
			invalid: []string{"bogus"},
		},
		"PresenceKind": {
			place: func(doc *ir.Document, v string) {
				doc.Types["type/x/M"].(*ir.Model).Properties[0].Presence = ir.PresenceKind(v)
			},
			code: "ir/unknown-presence-kind",
			path: "types[type/x/M].Properties[0].Presence",
			valid: []string{
				string(ir.PresenceDefault), string(ir.PresenceImplicit), string(ir.PresenceExplicit), string(ir.PresenceRequired),
			},
			invalid: []string{"bogus"},
		},
		"HTTPLocation": {
			place: func(doc *ir.Document, v string) {
				scenarioOperation(doc).Bindings.HTTP[0].ParamBindings[0].Location = ir.HTTPLocation(v)
			},
			code: "ir/unknown-http-location",
			path: scenarioOperationPath + ".Bindings.HTTP[0].ParamBindings[0].Location",
			valid: []string{
				string(ir.HTTPLocationPath), string(ir.HTTPLocationQuery), string(ir.HTTPLocationQuerystring),
				string(ir.HTTPLocationHeader), string(ir.HTTPLocationCookie), string(ir.HTTPLocationBody),
				string(ir.HTTPLocationBodyProperty), string(ir.HTTPLocationHost),
			},
			invalid: []string{"bogus", ""},
		},
		"IdempotencyKind": {
			place: func(doc *ir.Document, v string) {
				operation := scenarioOperation(doc)
				operation.Idempotency = ir.Idempotency{Kind: ir.IdempotencyKind(v)}
				if ir.IdempotencyKind(v) == ir.IdempotencyToken {
					operation.Idempotency.TokenParam = "parameter/x/o/q"
				}
			},
			code: "ir/unknown-idempotency-kind",
			path: scenarioOperationPath + ".Idempotency.Kind",
			valid: []string{
				string(ir.IdempotencyUnknown), string(ir.IdempotencySafe), string(ir.IdempotencyIdempotent),
				string(ir.IdempotencyToken),
			},
			invalid: []string{"bogus"},
		},
		"MessageDirection": {
			place: func(doc *ir.Document, v string) {
				doc.Channels = map[ir.ChannelID]ir.Channel{"channel/x/c": {ID: "channel/x/c", Name: named("c")}}
				doc.IDSpaces[ir.IDKindChannel] = []string{"x"}
				scenarioOperation(doc).Bindings.Message = &ir.MessageBinding{
					Channel: "channel/x/c", Direction: ir.MessageDirection(v),
				}
			},
			code:    "ir/unknown-message-direction",
			path:    scenarioOperationPath + ".Bindings.Message.Direction",
			valid:   []string{string(ir.MessageDirectionSend), string(ir.MessageDirectionReceive)},
			invalid: []string{"bogus", ""},
		},
		"PageStrategy": {
			place: func(doc *ir.Document, v string) {
				scenarioOperation(doc).Pagination = &ir.Pagination{Strategy: ir.PageStrategy(v)}
			},
			code: "ir/unknown-page-strategy",
			path: scenarioOperationPath + ".Pagination.Strategy",
			valid: []string{
				string(ir.PageStrategyCursor), string(ir.PageStrategyOffset), string(ir.PageStrategyPage),
				string(ir.PageStrategyLinkHeader), string(ir.PageStrategyNextLink), string(ir.PageStrategyToken),
			},
			invalid: []string{"bogus", ""},
		},
		"RelatedRole": {
			place: func(doc *ir.Document, v string) {
				diagnostic := severityDiagnostic(string(ir.SeverityWarning))
				diagnostic.Related = []ir.Related{{Role: ir.RelatedRole(v), Provenance: ir.Provenance{Source: ir.NoSource, Node: "property/x/a"}}}
				doc.Diagnostics = []ir.Diagnostic{diagnostic}
			},
			code:    "ir/unknown-related-role",
			path:    "document.Diagnostics[0].Related[0].Role",
			valid:   []string{string(ir.RelatedPrevailing), string(ir.RelatedAffectedNode)},
			invalid: []string{"bogus", ""},
		},
		"Severity": {
			place: func(doc *ir.Document, v string) {
				doc.Diagnostics = []ir.Diagnostic{severityDiagnostic(v)}
			},
			code:    "ir/unknown-severity",
			path:    "document.Diagnostics[0].Severity",
			valid:   []string{string(ir.SeverityInfo), string(ir.SeverityWarning), string(ir.SeverityError)},
			invalid: []string{"bogus"},
		},
	}
}

// severityDiagnostic is a diagnostic of the given severity that is otherwise
// well formed.
func severityDiagnostic(severity string) ir.Diagnostic {
	return ir.Diagnostic{
		Severity: ir.Severity(severity), Code: "x/y", Message: "m",
		Provenance: ir.Provenance{Source: ir.NoSource},
	}
}

// TestVerify_UndeclaredEnumValueIsAViolation holds every wire enum of the
// documents to the set its documents declare, one row per value: each declared
// value passes where its field carries it, and a value outside the set draws the
// enum's code at the field, so a value added to the documents and not to the
// check, or the reverse, reddens here. Each row names the code and path the
// design states for it.
func TestVerify_UndeclaredEnumValueIsAViolation(t *testing.T) {
	t.Parallel()
	for name, tc := range enumCases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, value := range tc.valid {
				doc := scenarioBase()
				tc.place(doc, value)
				assert.Empty(t, scenarioCodes(doc, tc.code), "%q is a declared %s", value, name)
			}
			for _, value := range tc.invalid {
				doc := scenarioBase()
				tc.place(doc, value)
				assert.Equal(t, []string{tc.path}, scenarioCodes(doc, tc.code), "%q is no %s", value, name)
			}
		})
	}
}

// TestVerify_UndeclaredEnumValueCarriesItsMessage pins the wording of each
// code at the value that drew it, which names the value as the document wrote it.
func TestVerify_UndeclaredEnumValueCarriesItsMessage(t *testing.T) {
	t.Parallel()
	messages := map[string]string{
		"AdditionalMode":   `model carries undeclared additional mode "bogus"`,
		"PresenceKind":     `property carries undeclared presence "bogus"`,
		"HTTPLocation":     `parameter binding carries undeclared location "bogus"`,
		"IdempotencyKind":  `operation carries undeclared idempotency kind "bogus"`,
		"MessageDirection": `message binding carries undeclared direction "bogus"`,
		"PageStrategy":     `pagination names undeclared strategy "bogus"`,
		"Severity":         `diagnostic carries undeclared severity "bogus"`,
		"RelatedRole":      `diagnostic's related entry carries undeclared role "bogus"`,
	}
	cases := enumCases()
	assert.Len(t, messages, len(cases), "every enum case has a message row")
	for name, want := range messages {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tc := cases[name]
			doc := scenarioBase()
			tc.place(doc, "bogus")
			var got []string
			for _, violation := range verifyDeclared(doc) {
				if violation.Code == tc.code {
					got = append(got, violation.Message)
				}
			}
			assert.Equal(t, []string{want}, got)
		})
	}
}

// TestVerify_ModelEnumsAreReadOnEveryPropertyAndType pins that the model
// loop reads each property rather than the first, and each model rather than
// the first: a plant on a second property and one on a second model each draw
// the code at their own index.
func TestVerify_ModelEnumsAreReadOnEveryPropertyAndType(t *testing.T) {
	t.Parallel()
	doc := scenarioBase()
	model := doc.Types["type/x/M"].(*ir.Model)
	model.Properties = append(model.Properties, ir.Property{
		ID: "property/x/M/b", Name: named("b"), Type: ir.TypeRef{Target: "type/primitive/string"}, Presence: "bogus",
	})
	doc.Types["type/x/N"] = &ir.Model{ID: "type/x/N", Name: named("n"), AdditionalPropertiesMode: "bogus"}

	assert.Equal(t, []string{"types[type/x/M].Properties[1].Presence"}, scenarioCodes(doc, "ir/unknown-presence-kind"))
	assert.Equal(t, []string{"types[type/x/N].AdditionalPropertiesMode"}, scenarioCodes(doc, "ir/unknown-additional-mode"))
}

// TestVerifyDiagnostics_UndeclaredSeverityIsAViolation holds the same set on the
// findings a run reports before any document exists: ir/unknown-severity at
// diagnostics[<i>].Severity, and none for a declared one.
func TestVerifyDiagnostics_UndeclaredSeverityIsAViolation(t *testing.T) {
	t.Parallel()
	got := irverify.VerifyDiagnostics([]ir.Diagnostic{severityDiagnostic("bogus")}, nil)
	assert.Equal(t, []string{"diagnostics[0].Severity"}, violationPaths(got, "ir/unknown-severity"))

	for _, severity := range []ir.Severity{ir.SeverityInfo, ir.SeverityWarning, ir.SeverityError} {
		valid := irverify.VerifyDiagnostics([]ir.Diagnostic{severityDiagnostic(string(severity))}, nil)
		assert.Empty(t, violationPaths(valid, "ir/unknown-severity"), "%q is declared", severity)
	}
}

// TestVerify_IdempotencyAndWebhookChecksKeepTheirFindings pins what the two
// pruned checks keep reporting: a token paired with a kind that takes none, and
// an inbound value outside its set, each on its own carrier.
func TestVerify_IdempotencyAndWebhookChecksKeepTheirFindings(t *testing.T) {
	t.Parallel()
	doc := scenarioBase()
	operation := scenarioOperation(doc)
	operation.Idempotency = ir.Idempotency{Kind: ir.IdempotencySafe, TokenParam: "parameter/x/o/q"}
	operation.Bindings.HTTP[0].Inbound = "bogus"

	assert.Equal(t, []string{scenarioOperationPath + ".Idempotency"}, scenarioCodes(doc, "ir/idempotency-token"))
	assert.Equal(t, []string{scenarioOperationPath + ".Bindings.HTTP[0].Inbound"}, scenarioCodes(doc, "ir/unknown-http-inbound"))

	valid := scenarioBase()
	assert.Empty(t, scenarioCodes(valid, "ir/idempotency-token"))
	assert.Empty(t, scenarioCodes(valid, "ir/unknown-http-inbound"))
}

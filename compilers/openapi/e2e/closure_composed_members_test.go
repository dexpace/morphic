// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// composedMembersShared are the objects the closure cases compose, each
// member named so a message naming it is told from one that does not.
var composedMembersShared = []string{
	"Usr: {type: object, properties: {usrMember: {type: string}}}",
	"Req: {type: object, properties: {reqMember: {type: string}}, required: [reqMember]}",
}

// composedClosure is a closure written over members its own object does not
// declare, where the keyword sits, and what it does not read.
type composedClosure struct {
	name, schema, keyword string
	unread                []string
	check                 func(t *testing.T, model *ir.Model, at jsontext.Pointer)
}

// requireClosedModel holds a model to be closed with no catch-all.
func requireClosedModel(t *testing.T, model *ir.Model, at jsontext.Pointer) {
	t.Helper()
	assert.Equal(t, ir.AdditionalClosed, model.Additional, "closed at %s", at)
	assert.Nil(t, model.AdditionalProperties, "no catch-all at %s", at)
}

// requireBooleanCatchAll holds a model to hold a catch-all of booleans.
func requireBooleanCatchAll(t *testing.T, model *ir.Model, at jsontext.Pointer) {
	t.Helper()
	require.NotNil(t, model.AdditionalProperties, "a catch-all at %s", at)
	require.NotNil(t, model.AdditionalProperties.Value, at)
	assert.Equal(t, primitive(ir.PrimitiveBool), model.AdditionalProperties.Value.Target, at)
}

// TestAdditionalProperties_AClosureOverComposedMembersIsTypedKeptAndSaid holds
// that an additionalProperties closure, or its typed catch-all, over a model
// holding members its own object does not declare (a $ref target's, an
// entry's) stays typed, is also kept verbatim as degraded_lowering, and draws
// one info at the keyword naming the members it did not read: beside an allOf
// and on an entry, at every position, at 3.0 and 3.1, in both orders of the
// components (GitHub #2047).
func TestAdditionalProperties_AClosureOverComposedMembersIsTypedKeptAndSaid(t *testing.T) {
	t.Parallel()
	usr := "{$ref: '#/components/schemas/Usr'}"
	for _, tc := range []composedClosure{
		{"beside a $ref", "{allOf: [" + usr + "], additionalProperties: false}", "/additionalProperties",
			[]string{"usrMember"}, requireClosedModel},
		{"on an entry", "{allOf: [" + usr + ", {additionalProperties: false}]}", "/allOf/1/additionalProperties",
			[]string{"usrMember"}, requireClosedModel},
		{"a catch-all beside a $ref", "{allOf: [" + usr + "], additionalProperties: {type: boolean}}", "/additionalProperties",
			[]string{"usrMember"}, requireBooleanCatchAll},
		{"beside an inline entry", "{allOf: [{properties: {inlineMember: {type: string}}}], additionalProperties: false}",
			"/additionalProperties", []string{"inlineMember"}, requireClosedModel},
		{"beside its own members and a $ref", "{properties: {ownMember: {type: string}}, allOf: [" + usr + "], additionalProperties: false}",
			"/additionalProperties", []string{"usrMember"}, requireClosedModel},
	} {
		for _, version := range []string{"3.0.3", "3.1.0"} {
			t.Run(version+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				inBothMappingOrders(t, conjunctionSpec(version, tc.schema, composedMembersShared...), func(t *testing.T, spec string) {
					doc, diags := compileAnnotationSpec(t, "closure", spec)
					requireErrorsAndWarnings(t, diags, nil)
					for _, at := range conjunctionPositions {
						model := closureModelAt(t, doc, at)
						tc.check(t, model, at)
						kept := unmodeledEntry(t, model.Unmodeled, "openapi:additionalProperties")
						assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason, "the closure is kept at %s", at)
						keyword := string(at) + tc.keyword
						messages := messagesBeneath(diags, diag.DegradedConstruct, keyword)
						require.Len(t, messages, 1, "one info at %s", keyword)
						for _, member := range tc.unread {
							assert.Contains(t, messages[0], member, "the info names what the closure did not read")
						}
						assert.NotContains(t, messages[0], "ownMember", "a member of its own object it reads")
					}
				})
			})
		}
	}
}

// TestAdditionalProperties_AClosureOverItsOwnMembersOrRefusingNothingSaysNothing
// holds the controls: a closure over the members its own object declares,
// and additionalProperties true or {} beside a $ref, which refuse nothing
// another object declares, keep nothing and draw nothing (GitHub #2047).
func TestAdditionalProperties_AClosureOverItsOwnMembersOrRefusingNothingSaysNothing(t *testing.T) {
	t.Parallel()
	for name, schema := range map[string]string{
		"its own members": "{type: object, properties: {usrMember: {type: string}}, additionalProperties: false}",
		"true":            "{allOf: [{$ref: '#/components/schemas/Usr'}], additionalProperties: true}",
		"an empty schema": "{allOf: [{$ref: '#/components/schemas/Usr'}], additionalProperties: {}}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := compileAnnotationSpec(t, "says-nothing", conjunctionSpec("3.1.0", schema, composedMembersShared...))
			requireErrorsAndWarnings(t, diags, nil)
			for _, at := range conjunctionPositions {
				model := closureModelAt(t, doc, at)
				assert.NotContains(t, model.Unmodeled, "openapi:additionalProperties", "nothing is kept at %s", at)
				assert.Empty(t, messagesBeneath(diags, diag.DegradedConstruct, string(at)+"/additionalProperties"), at)
			}
		})
	}
}

// TestAdditionalProperties_AClosureRefusingARequiredMemberIsUnsatisfiable
// holds that a closure refusing a member another conjunct requires admits no
// instance: one unsatisfiable-schema finding at the keyword, in place of the
// info; and that where every branch of a union beside it requires such a
// member, every branch is dead and the position is the closed model the rest
// gives, keeping the union, with the one finding at the schema (GitHub #2047).
func TestAdditionalProperties_AClosureRefusingARequiredMemberIsUnsatisfiable(t *testing.T) {
	t.Parallel()
	const branches = "oneOf: [{properties: {x: {type: string}}, required: [x]}, {properties: {y: {type: string}}, required: [y]}]"
	refd := "oneOf: [{$ref: '#/components/schemas/Req'}, {properties: {y: {type: string}}, required: [y]}]"
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			doc, diags := compileAnnotationSpec(t, "refuses", admissionSpec(version, "", append(composedMembersShared,
				"Required: {type: object, allOf: [{$ref: '#/components/schemas/Req'}], additionalProperties: false}",
				"Plain: {type: object, additionalProperties: false, "+branches+"}",
				"Refd: {type: object, additionalProperties: false, "+refd+"}")...))
			const keyword = "/components/schemas/Required/additionalProperties"
			assert.Equal(t, 1, unsatisfiableAt(diags, keyword), "the closure admits no instance")
			assert.Empty(t, messagesBeneath(diags, diag.DegradedConstruct, keyword), "no info beside the finding")
			for _, name := range []string{"Plain", "Refd"} {
				model, ok := kindNode(t, doc, componentID(name)).(*ir.Model)
				require.True(t, ok, "%s is the model the rest gives", name)
				assert.Equal(t, ir.AdditionalClosed, model.Additional, name)
				assert.Equal(t, ir.ReasonDegradedLowering, keptOn(model)["openapi:oneOf"], name)
				assert.Equal(t, 1, countBeneath(diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/"+name), name)
				assert.Equal(t, 1, unsatisfiableAt(diags, "/components/schemas/"+name), "%s: at the schema", name)
			}
		})
	}
}

// TestAdditionalProperties_AClosedModelComposedBesideARequiredMemberIsReported
// holds the golden spec's three positions: an allOf of a $ref to a model its
// own closure closes, beside an entry requiring a member that model refuses,
// admits no instance, and draws one unsatisfiable-schema finding at the
// position, at a component and at a list's items, at 3.0 and 3.1, in both
// orders of the components. An entry declaring the member without requiring
// it, and a closed model declaring it, draw none (GitHub #2047).
func TestAdditionalProperties_AClosedModelComposedBesideARequiredMemberIsReported(t *testing.T) {
	t.Parallel()
	closed := []string{
		"Update: {type: object, properties: {pattern: {type: string}}, additionalProperties: false, minProperties: 1}",
		"Create: {type: object, properties: {pattern: {type: string}}, additionalProperties: false, required: [pattern]}",
		"Interrupt: {type: object, properties: {reboot: {type: object}}, additionalProperties: false, maxProperties: 1}",
		"Declares: {type: object, properties: {id: {type: string}}, additionalProperties: false}",
	}
	compose := func(target, entry string) string {
		return "{allOf: [{$ref: '#/components/schemas/" + target + "'}, " + entry + "]}"
	}
	const requiresID = "{properties: {id: {type: string}}, required: [id], type: object}"
	const declaresID = "{properties: {id: {type: string}}, type: object}"
	reported := map[string]string{
		"Patches": compose("Update", requiresID), "Puts": compose("Create", requiresID),
		"Result": "{type: object, allOf: [{$ref: '#/components/schemas/Interrupt'}, " +
			"{properties: {submitted_at: {type: string}}, required: [submitted_at], type: object}]}",
	}
	saysNothing := map[string]string{"Optional": compose("Create", declaresID), "Declared": compose("Declares", requiresID)}
	for _, version := range []string{"3.0.3", "3.1.0"} {
		for _, reversed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", version, reversed), func(t *testing.T) {
				t.Parallel()
				schemas := append([]string{}, closed...)
				for name, schema := range reported {
					schemas = append(schemas, name+": "+schema, "List"+name+": {type: array, items: "+schema+"}")
				}
				for name, schema := range saysNothing {
					schemas = append(schemas, name+": "+schema)
				}
				_, diags := compileAnnotationSpec(t, "golden", bothKeywordsDoc(version, "", reversed, schemas...))
				for name := range reported {
					for _, at := range []string{"/components/schemas/" + name, "/components/schemas/List" + name + "/items"} {
						assert.Equal(t, 1, unsatisfiableAt(diags, at), "one finding at %s", at)
						assert.Equal(t, 1, countBeneath(diags, diag.UnsatisfiableSchema, ir.SeverityWarning, at), "and no other at %s", at)
					}
				}
				for name := range saysNothing {
					assert.Zero(t, countBeneath(diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/"+name), name)
				}
			})
		}
	}
}

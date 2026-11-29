// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// closureUser is the object the cases write a $ref to.
const closureUser = "User: {type: object, properties: {id: {type: string}}}"

// closureRef is the $ref conjunct naming closureUser.
const closureRef = "{$ref: '#/components/schemas/User'}"

// closureOrder is an allOf's entries written in one order, and the index the
// entry a case is about is written at.
type closureOrder struct {
	list string
	at   int
}

// closureOrders writes target and each of others as the entries of an allOf,
// with target at every index, the others in the order given.
func closureOrders(target string, others ...string) []closureOrder {
	var out []closureOrder
	for at := 0; at <= len(others); at++ {
		entries := make([]string, 0, len(others)+1)
		entries = append(entries, others[:at]...)
		entries = append(entries, target)
		entries = append(entries, others[at:]...)
		out = append(out, closureOrder{list: "[" + strings.Join(entries, ", ") + "]", at: at})
	}
	return out
}

// closureModelAt returns the model the schema written at at lowers to.
func closureModelAt(t *testing.T, doc *ir.Document, at jsontext.Pointer) *ir.Model {
	t.Helper()
	model, ok := kindNode(t, doc, usedAt(t, doc, at)).(*ir.Model)
	require.True(t, ok, "a model at %s", at)
	return model
}

// requireClosureKeptAndSaid holds that model, which an additionalProperties
// types over members its own object does not declare, also keeps the keyword
// verbatim under its own key, its entries left out, as degraded_lowering, and
// that one info is drawn at keyword, naming the member id it did not read.
func requireClosureKeptAndSaid(t *testing.T, model *ir.Model, diags []ir.Diagnostic, keyword jsontext.Pointer) {
	t.Helper()
	kept := map[string]ir.UnmodeledReason{}
	for name, entry := range model.Unmodeled {
		kept[relocatedKey(name)] = entry.Reason
	}
	assert.Equal(t, ir.ReasonDegradedLowering, kept["openapi:additionalProperties"], "the closure is kept at %s", keyword)
	messages := messagesBeneath(diags, diag.DegradedConstruct, string(keyword))
	require.Len(t, messages, 1, "one info at %s", keyword)
	assert.Contains(t, messages[0], "id", "the info names the member the closure did not read")
}

// requireClosureKeptWhole holds that the entry of the allOf at at written at
// index is kept whole, for want of a home, as the one thing kept under at and
// the one thing reported there, and that the model it was lowered into is
// open: it carries neither the closure nor a catch-all.
func requireClosureKeptWhole(t *testing.T, doc *ir.Document, diags []ir.Diagnostic, at jsontext.Pointer, index int) {
	t.Helper()
	entry := at + jsontext.Pointer(fmt.Sprintf("/allOf/%d", index))
	assert.Equal(t, map[jsontext.Pointer]ir.UnmodeledReason{entry: ir.ReasonDegradedLowering},
		keptUnder(doc, at), "what is kept at %s", at)
	assert.Equal(t, []jsontext.Pointer{entry}, degradedUnder(diags, at), "what is reported at %s", at)
	model := closureModelAt(t, doc, at)
	assert.Equal(t, entryKept(fmt.Sprintf("openapi:allOf/%d", index)), keptOn(model), "what the model at %s keeps", at)
	assert.Equal(t, ir.AdditionalUnspecified, model.Additional, "the model at %s is open", at)
	assert.Nil(t, model.AdditionalProperties, "the model at %s has no catch-all", at)
}

// TestEntryClosure_AClosureThatIsNotTheOnlyDeclarationOfMembersIsKeptWhole
// holds that an entry writing a catch-all beside another entry requiring a
// member of another type, or patternProperties beside another entry's
// properties, is kept whole, under its index and for want of a home. The
// model holds the members of every conjunct and is open, in every order the
// entries are written in.
func TestEntryClosure_AClosureThatIsNotTheOnlyDeclarationOfMembersIsKeptWhole(t *testing.T) {
	t.Parallel()
	const properties = "{properties: {b: {type: string}}}"
	cases := []struct {
		name    string
		closure string
		others  []string
		own     string // what the position writes beside its allOf
		only31  bool
	}{
		{name: "a catch-all beside another entry's properties", closure: "{type: object, additionalProperties: {type: string}}",
			others: []string{"{type: object, properties: {b: {type: number}}, required: [b]}"}},
		{name: "patterns beside another entry's properties", closure: "{patternProperties: {'^x-': {type: string}}}",
			others: []string{closureRef, properties}, only31: true},
	}
	for _, tc := range cases {
		for _, version := range []string{"3.0.3", "3.1.0"} {
			if tc.only31 && version != "3.1.0" {
				continue
			}
			for _, order := range closureOrders(tc.closure, tc.others...) {
				t.Run(fmt.Sprintf("%s/%s/at-%d", version, tc.name, order.at), func(t *testing.T) {
					t.Parallel()
					schema := "{" + tc.own + "allOf: " + order.list + "}"
					inBothMappingOrders(t, conjunctionSpec(version, schema, closureUser), func(t *testing.T, spec string) {
						doc, diags := compileAnnotationSpec(t, "kept", spec)
						requireErrorsAndWarnings(t, diags, nil)
						for _, at := range conjunctionPositions {
							requireClosureKeptWhole(t, doc, diags, at, order.at)
						}
					})
				})
			}
		}
	}
}

// TestEntryClosure_AnEntrysClosureOverAnotherConjunctsMembersIsTypedAndKept
// holds that an entry writing additionalProperties: false, where another
// conjunct declares members (another entry, whichever side of it the entry
// is written on, or the position's own properties), closes the model, the
// closed subtype its author means, and also keeps the keyword verbatim with
// one info at it; and that where the other entry requires a member the
// closure refuses, the position admits no instance, one unsatisfiable-schema
// finding at the keyword in place of the info (GitHub #2047).
func TestEntryClosure_AnEntrysClosureOverAnotherConjunctsMembersIsTypedAndKept(t *testing.T) {
	t.Parallel()
	const closure = "{additionalProperties: false}"
	cases := []struct {
		name, own string
		others    []string
		refuses   bool
	}{
		{name: "beside another entry's properties", others: []string{closureRef, "{properties: {b: {type: string}}}"}},
		{name: "beside the position's own properties", others: []string{closureRef}, own: "properties: {b: {type: string}}, "},
		{name: "beside an entry requiring its member", others: []string{"{type: object, properties: {b: {type: string}}, required: [b]}"},
			refuses: true},
	}
	for _, tc := range cases {
		for _, version := range []string{"3.0.3", "3.1.0"} {
			for _, order := range closureOrders(closure, tc.others...) {
				t.Run(fmt.Sprintf("%s/%s/at-%d", version, tc.name, order.at), func(t *testing.T) {
					t.Parallel()
					schema := "{" + tc.own + "allOf: " + order.list + "}"
					inBothMappingOrders(t, conjunctionSpec(version, schema, closureUser), func(t *testing.T, spec string) {
						doc, diags := compileAnnotationSpec(t, "typed", spec)
						for _, at := range conjunctionPositions {
							keyword := at + jsontext.Pointer(fmt.Sprintf("/allOf/%d/additionalProperties", order.at))
							if tc.refuses {
								assert.Equal(t, 1, unsatisfiableAt(diags, string(keyword)), "at %s", keyword)
								assert.Empty(t, messagesBeneath(diags, diag.DegradedConstruct, string(keyword)), "no info at %s", keyword)
								continue
							}
							model := closureModelAt(t, doc, at)
							requireClosureClosed(t, model, string(at))
							requireClosureKeptAndSaid(t, model, diags, keyword)
						}
						if !tc.refuses {
							requireErrorsAndWarnings(t, diags, nil)
						}
					})
				})
			}
		}
	}
}

// TestEntryClosure_AClosureBesideTheAllOfOfAnObjectWritingItIsTyped holds that
// the closure written beside an allOf of a $ref, and the closure written
// beside the position's own properties, close the model, and, since the model
// holds the $ref target's members, which the object writing the closure does
// not declare, keep it verbatim and say so once at the keyword (GitHub #2047).
func TestEntryClosure_AClosureBesideTheAllOfOfAnObjectWritingItIsTyped(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			for name, schema := range map[string]string{
				"beside a ref":          "{allOf: [" + closureRef + "], additionalProperties: false}",
				"beside own properties": "{properties: {b: {type: string}}, additionalProperties: false, allOf: [" + closureRef + "]}",
			} {
				doc, diags := compileAnnotationSpec(t, "typed", conjunctionSpec(version, schema, closureUser))
				requireErrorsAndWarnings(t, diags, nil)
				for _, at := range conjunctionPositions {
					model := closureModelAt(t, doc, at)
					assert.Equal(t, ir.AdditionalClosed, model.Additional, "%s at %s", name, at)
					require.NotNil(t, model.Base, "%s at %s", name, at)
					assert.Equal(t, componentID("User"), model.Base.Target, "%s at %s", name, at)
					requireClosureKeptAndSaid(t, model, diags, at+"/additionalProperties")
				}
			}
		})
	}
}

// TestEntryClosure_AUseRepeatedLeavesTheModelOfTheClosureAlone holds that a
// closure on an entry, kept whole or typed, lowers to the same types
// whether one property uses the schema or several positions do.
func TestEntryClosure_AUseRepeatedLeavesTheModelOfTheClosureAlone(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		for name, schema := range map[string]string{
			"closure beside a declaring entry": "{allOf: [" + closureRef + ", {properties: {b: {type: string}}}, {additionalProperties: false}]}",
			"closure of the only entry":        "{allOf: [" + closureRef + ", {additionalProperties: false}]}",
		} {
			t.Run(version+"/"+name, func(t *testing.T) {
				t.Parallel()
				requireRepeatedUsesLeaveNodesAlone(t, version, schema, closureUser)
			})
		}
	}
}

// closureTyped is a closure written on an entry of an allOf, and what the
// model the position lowers to holds of it where the entry is the only
// conjunct declaring members, or none declares any.
type closureTyped struct {
	name       string
	closure    string   // the entry
	others     []string // the other entries
	base       bool     // the model's base is closureUser
	properties []string // the members the model declares, by wire name
	only31     bool     // patternProperties is a 3.1 keyword
	check      func(t *testing.T, model *ir.Model, at string)
}

// requireClosureClosed holds a model to be closed and to have no catch-all.
func requireClosureClosed(t *testing.T, model *ir.Model, at string) {
	t.Helper()
	assert.Equal(t, ir.AdditionalClosed, model.Additional, "closed at %s", at)
	assert.Nil(t, model.AdditionalProperties, "no catch-all at %s", at)
}

// requireClosurePatterns holds a model to hold the one pattern ^x- of strings.
func requireClosurePatterns(t *testing.T, model *ir.Model, at string) {
	t.Helper()
	assert.Equal(t, ir.AdditionalUnspecified, model.Additional, "open at %s", at)
	require.NotNil(t, model.AdditionalProperties, "a catch-all at %s", at)
	require.Len(t, model.AdditionalProperties.Patterns, 1, at)
	assert.Equal(t, "^x-", model.AdditionalProperties.Patterns[0].Pattern, at)
	assert.Equal(t, primitive(ir.PrimitiveString), model.AdditionalProperties.Patterns[0].Value.Target, at)
}

// requireCatchAllOfStrings holds a model to hold a catch-all of strings,
// whatever its openness.
func requireCatchAllOfStrings(t *testing.T, model *ir.Model, at string) {
	t.Helper()
	require.NotNil(t, model.AdditionalProperties, "a catch-all at %s", at)
	require.NotNil(t, model.AdditionalProperties.Value, at)
	assert.Equal(t, primitive(ir.PrimitiveString), model.AdditionalProperties.Value.Target, at)
}

// requireClosureValues holds a model to hold a catch-all of strings.
func requireClosureValues(t *testing.T, model *ir.Model, at string) {
	t.Helper()
	assert.Equal(t, ir.AdditionalUnspecified, model.Additional, "open at %s", at)
	require.NotNil(t, model.AdditionalProperties, "a catch-all at %s", at)
	require.NotNil(t, model.AdditionalProperties.Value, at)
	assert.Equal(t, primitive(ir.PrimitiveString), model.AdditionalProperties.Value.Target, at)
}

// closureOverRefCases are the entries whose additionalProperties is typed over
// the members of the $ref beside them, which their own object does not
// declare, so each is also kept and reported (GitHub #2047).
func closureOverRefCases() []closureTyped {
	return []closureTyped{
		{name: "a closure, no member declared", closure: "{additionalProperties: false}", others: []string{closureRef}, base: true, check: requireClosureClosed},
		{name: "a closure of an object, no member declared", closure: "{type: object, additionalProperties: false}", others: []string{closureRef}, base: true, check: requireClosureClosed},
		{
			name: "a closure declaring its own members", closure: "{properties: {b: {type: string}}, additionalProperties: false}",
			others: []string{closureRef}, base: true, properties: []string{"b"}, check: requireClosureClosed,
		},
		{name: "a catch-all, no member declared", closure: "{additionalProperties: {type: string}}", others: []string{closureRef}, base: true, check: requireClosureValues},
	}
}

// TestEntryClosure_AnEntrysClosureOverARefsMembersIsTypedKeptAndSaid holds that
// an entry writing additionalProperties beside a $ref closes the model or
// takes the catch-all, as beside the allOf, and, since the model holds the
// target's members, keeps the keyword verbatim with one info at it naming
// them, at every position, in both versions and in every order of the entries;
// and that a closure beside an entry requiring a member it refuses admits no
// instance, one unsatisfiable-schema finding at the keyword (GitHub #2047).
func TestEntryClosure_AnEntrysClosureOverARefsMembersIsTypedKeptAndSaid(t *testing.T) {
	t.Parallel()
	for _, tc := range closureOverRefCases() {
		for _, version := range []string{"3.0.3", "3.1.0"} {
			for _, order := range closureOrders(tc.closure, tc.others...) {
				t.Run(fmt.Sprintf("%s/%s/at-%d", version, tc.name, order.at), func(t *testing.T) {
					t.Parallel()
					inBothMappingOrders(t, conjunctionSpec(version, "{allOf: "+order.list+"}", closureUser), func(t *testing.T, spec string) {
						doc, diags := compileAnnotationSpec(t, "typed", spec)
						requireErrorsAndWarnings(t, diags, nil)
						for _, at := range conjunctionPositions {
							model := closureModelAt(t, doc, at)
							tc.check(t, model, string(at))
							require.NotNil(t, model.Base, "the base at %s", at)
							assert.Equal(t, componentID("User"), model.Base.Target, at)
							keyword := at + jsontext.Pointer(fmt.Sprintf("/allOf/%d/additionalProperties", order.at))
							requireClosureKeptAndSaid(t, model, diags, keyword)
						}
					})
				})
			}
		}
	}
	for _, order := range closureOrders("{type: object, additionalProperties: false}", "{required: [a]}") {
		_, diags := compileAnnotationSpec(t, "refused", conjunctionSpec("3.1.0", "{allOf: "+order.list+"}"))
		for _, at := range conjunctionPositions {
			keyword := at + jsontext.Pointer(fmt.Sprintf("/allOf/%d/additionalProperties", order.at))
			assert.Equal(t, 1, unsatisfiableAt(diags, string(keyword)), "a required member refused at %s", keyword)
		}
	}
}

// closureTypedCases are the entries that type the closure they write.
func closureTypedCases() []closureTyped {
	return []closureTyped{
		{
			name: "patterns, no member declared", closure: "{patternProperties: {'^x-': {type: string}}}",
			others: []string{closureRef}, base: true, only31: true, check: requireClosurePatterns,
		},
		{
			name: "patterns declaring their own members", closure: "{properties: {b: {type: string}}, patternProperties: {'^x-': {type: string}}}",
			others: []string{closureRef}, base: true, properties: []string{"b"}, only31: true, check: requireClosurePatterns,
		},
	}
}

// TestEntryClosure_AClosureOfTheOnlyEntryDeclaringMembersIsTyped holds that an
// entry writing patternProperties types it where it is the only conjunct
// declaring properties or patternProperties, or none does:
// the model closes, or takes the catch-all, as it does where the keyword is
// written beside the allOf, with nothing kept and nothing reported, at every
// position, in both versions the keyword exists in and in every order of the
// entries.
func TestEntryClosure_AClosureOfTheOnlyEntryDeclaringMembersIsTyped(t *testing.T) {
	t.Parallel()
	for _, tc := range closureTypedCases() {
		for _, version := range []string{"3.0.3", "3.1.0"} {
			if tc.only31 && version != "3.1.0" {
				continue
			}
			for _, order := range closureOrders(tc.closure, tc.others...) {
				t.Run(fmt.Sprintf("%s/%s/at-%d", version, tc.name, order.at), func(t *testing.T) {
					t.Parallel()
					inBothMappingOrders(t, conjunctionSpec(version, "{allOf: "+order.list+"}", closureUser), func(t *testing.T, spec string) {
						doc, diags := compileAnnotationSpec(t, "typed", spec)
						requireErrorsAndWarnings(t, diags, nil)
						for _, at := range conjunctionPositions {
							model := closureModelAt(t, doc, at)
							tc.check(t, model, string(at))
							if tc.base {
								require.NotNil(t, model.Base, "the base at %s", at)
								assert.Equal(t, componentID("User"), model.Base.Target, at)
							} else {
								assert.Nil(t, model.Base, "no base at %s", at)
							}
							var got []string
							for _, property := range model.Properties {
								got = append(got, property.WireName)
							}
							assert.Equal(t, tc.properties, got, "the members declared at %s", at)
							assert.Empty(t, keptUnder(doc, at), "nothing is kept at %s", at)
							assert.Empty(t, degradedUnder(diags, at), "nothing is reported at %s", at)
						}
					})
				})
			}
		}
	}
}

// TestEntryClosure_TheEntryAndTheBesideSpellingsAreOneModel holds that the
// closure, the catch-all and the patterns written on an entry give the model
// the beside spelling gives, the one declaring no member: the two documents
// are one but for the pointer each is written at.
func TestEntryClosure_TheEntryAndTheBesideSpellingsAreOneModel(t *testing.T) {
	t.Parallel()
	for _, keyword := range []struct {
		name, text string
		only31     bool
	}{
		{"closure", "additionalProperties: false", false},
		{"catch-all", "additionalProperties: {type: string}", false},
		{"patterns", "patternProperties: {'^x-': {type: string}}", true},
	} {
		for _, version := range []string{"3.0.3", "3.1.0"} {
			if keyword.only31 && version != "3.1.0" {
				continue
			}
			t.Run(fmt.Sprintf("%s/%s", version, keyword.name), func(t *testing.T) {
				t.Parallel()
				beside, _ := compileAnnotationSpec(t, "one", conjunctionSpec(version, "{allOf: ["+closureRef+"], "+keyword.text+"}", closureUser))
				entry, _ := compileAnnotationSpec(t, "one", conjunctionSpec(version, "{allOf: ["+closureRef+", {"+keyword.text+"}]}", closureUser))
				for _, at := range conjunctionPositions {
					want := closureModelAt(t, beside, at)
					got := closureModelAt(t, entry, at)
					assert.Equal(t, want.Additional, got.Additional, "openness at %s", at)
					assert.Equal(t, want.AdditionalProperties, got.AdditionalProperties, "catch-all at %s", at)
					assert.Equal(t, want.Base, got.Base, "base at %s", at)
				}
			})
		}
	}
}

// TestEntryClosure_ABesideClosureReadingAnotherConjunctsMembersIsTypedAndKept
// holds that a closure written beside an allOf whose entries declare the
// members, the position declaring none of its own, types the model, the
// closed subtype its author means, and, since it reads against the position's
// own properties alone, is also kept once under its own key and reported once
// (GitHub #2047).
func TestEntryClosure_ABesideClosureReadingAnotherConjunctsMembersIsTypedAndKept(t *testing.T) {
	t.Parallel()
	const properties = "{properties: {b: {type: string}}}"
	for _, tc := range []struct {
		name, besides, key string
		only31             bool
	}{
		{"closure", "additionalProperties: false", "openapi:additionalProperties", false},
		{"catch-all", "additionalProperties: {type: string}", "openapi:additionalProperties", false},
	} {
		typed := requireClosureClosed
		if tc.name == "catch-all" {
			typed = requireCatchAllOfStrings
		}
		for _, version := range []string{"3.0.3", "3.1.0"} {
			if tc.only31 && version != "3.1.0" {
				continue
			}
			for name, entries := range map[string]string{
				"an entry and a ref":      "[" + properties + ", " + closureRef + "]",
				"the same, the other way": "[" + closureRef + ", " + properties + "]",
				"one entry":               "[" + properties + "]",
			} {
				t.Run(fmt.Sprintf("%s/%s/%s", version, tc.name, name), func(t *testing.T) {
					t.Parallel()
					schema := "{allOf: " + entries + ", " + tc.besides + "}"
					inBothMappingOrders(t, conjunctionSpec(version, schema, closureUser), func(t *testing.T, spec string) {
						doc, diags := compileAnnotationSpec(t, "beside", spec)
						requireErrorsAndWarnings(t, diags, nil)
						for _, at := range conjunctionPositions {
							model := closureModelAt(t, doc, at)
							typed(t, model, string(at))
							assert.Equal(t, entryKept(tc.key), keptOn(model), "what the model keeps at %s", at)
							assert.Len(t, entryKeptUnder(doc, at), 1, "nothing else is kept at %s", at)
							assert.Len(t, degradedUnder(diags, at), 1, "one info at %s", at)
							assert.True(t, slices.ContainsFunc(model.Properties, func(property ir.Property) bool { return property.WireName == "b" }), at)
						}
					})
				})
			}
		}
	}
}

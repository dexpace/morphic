// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// TestEntryClosure_APatternBesideTheAllOfIsTypedWhateverItsEntriesDeclare
// holds that patternProperties written beside an allOf types the model's
// catch-all though an entry declares members: a pattern applies to every
// member name it matches and reads no properties keyword (JSON Schema 2020-12
// §10.3.2.2), so the members an entry declares change nothing it says. Where
// no declared member matches the pattern, the catch-all is exact: nothing is
// kept and nothing reported, in every order of the entries (GitHub #2047).
func TestEntryClosure_APatternBesideTheAllOfIsTypedWhateverItsEntriesDeclare(t *testing.T) {
	t.Parallel()
	for _, order := range closureOrders("{properties: {b: {type: string}}}", closureRef) {
		t.Run(fmt.Sprintf("at-%d", order.at), func(t *testing.T) {
			t.Parallel()
			schema := "{allOf: " + order.list + ", patternProperties: {'^x-': {type: string}}}"
			inBothMappingOrders(t, conjunctionSpec("3.1.0", schema, closureUser), func(t *testing.T, spec string) {
				doc, diags := compileAnnotationSpec(t, "pattern", spec)
				requireErrorsAndWarnings(t, diags, nil)
				for _, at := range conjunctionPositions {
					model := closureModelAt(t, doc, at)
					requireClosurePatterns(t, model, string(at))
					require.NotNil(t, model.AdditionalProperties.Value, "a key no pattern matches at %s", at)
					assert.Equal(t, primitive(ir.PrimitiveAny), model.AdditionalProperties.Value.Target, "is anything at %s", at)
					assert.True(t, slices.ContainsFunc(model.Properties, func(property ir.Property) bool { return property.WireName == "b" }), at)
					assert.Empty(t, keptUnder(doc, at), "nothing is kept at %s", at)
					assert.Empty(t, degradedUnder(diags, at), "nothing is reported at %s", at)
				}
			})
		})
	}
}

// TestEntryClosure_APatternMatchingADeclaredMemberIsKeptAndSaid holds that a
// patternProperties catch-all is inexact only where a member the model
// declares, its own object's or another conjunct's, matches a pattern, which
// the pattern constrains too and the model's catch-all does not: there it is
// typed, also kept verbatim as degraded_lowering, and one info at the keyword
// names the member; where none matches it is typed and says nothing. The flat
// spelling with its own member matching is kept and reported too, which the
// compiler did not do before (GitHub #2047).
func TestEntryClosure_APatternMatchingADeclaredMemberIsKeptAndSaid(t *testing.T) {
	t.Parallel()
	const pattern = "patternProperties: {'^x-': {type: string}}"
	for _, tc := range []struct {
		name, schema, keyword string
		matches               bool
	}{
		{"a composed member matching", "{allOf: [" + closureRef + ", {properties: {x-a: {type: string}}}], " + pattern + "}",
			"/patternProperties", true},
		{"its own member matching", "{type: object, properties: {x-a: {type: string}}, " + pattern + "}", "/patternProperties", true},
		{"an entry's pattern, a composed member matching", "{allOf: [{properties: {x-a: {type: string}}}, {" + pattern + "}]}",
			"/allOf/1/patternProperties", true},
		{"its own member not matching", "{type: object, properties: {b: {type: string}}, " + pattern + "}", "/patternProperties", false},
		{"an entry's pattern, no member matching", "{allOf: [" + closureRef + ", {properties: {b: {type: string}}}, {" + pattern + "}]}",
			"/allOf/2/patternProperties", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inBothMappingOrders(t, conjunctionSpec("3.1.0", tc.schema, closureUser), func(t *testing.T, spec string) {
				doc, diags := compileAnnotationSpec(t, "pattern", spec)
				requireErrorsAndWarnings(t, diags, nil)
				for _, at := range conjunctionPositions {
					model := closureModelAt(t, doc, at)
					requireClosurePatterns(t, model, string(at))
					keyword := string(at) + tc.keyword
					if !tc.matches {
						assert.Empty(t, keptUnder(doc, at), "nothing is kept at %s", at)
						assert.Empty(t, degradedUnder(diags, at), "nothing is reported at %s", at)
						continue
					}
					kept := map[string]ir.UnmodeledReason{}
					for key, entry := range model.Unmodeled {
						kept[relocatedKey(key)] = entry.Reason
					}
					assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:patternProperties": ir.ReasonDegradedLowering}, kept, at)
					messages := messagesBeneath(diags, diag.DegradedConstruct, keyword)
					require.Len(t, messages, 1, "one info at %s", keyword)
					assert.Contains(t, messages[0], "x-a", "the info names the member the pattern matches")
				}
			})
		})
	}
}

// TestEntryClosure_TheClosureBesideTheAllOfIsTheModelsBeforeAnEntrys holds
// that a closure beside the allOf types the model and one an entry writes is
// kept whole under its entry key, as degraded_lowering, with its info: the
// model's catch-all has one source, the position, whichever index the entry
// is written at. The position's catch-all, over the members of the $ref it
// does not declare, is also kept and reported at its keyword (GitHub #2047).
func TestEntryClosure_TheClosureBesideTheAllOfIsTheModelsBeforeAnEntrys(t *testing.T) {
	t.Parallel()
	for _, order := range closureOrders("{additionalProperties: false}", closureRef) {
		t.Run(fmt.Sprintf("at-%d", order.at), func(t *testing.T) {
			t.Parallel()
			schema := "{allOf: " + order.list + ", additionalProperties: {type: string}}"
			inBothMappingOrders(t, conjunctionSpec("3.0.3", schema, closureUser), func(t *testing.T, spec string) {
				doc, diags := compileAnnotationSpec(t, "both", spec)
				requireErrorsAndWarnings(t, diags, nil)
				for _, at := range conjunctionPositions {
					entry := at + jsontext.Pointer(fmt.Sprintf("/allOf/%d", order.at))
					model := closureModelAt(t, doc, at)
					requireClosureValues(t, model, string(at))
					assert.Equal(t, entryKept(fmt.Sprintf("openapi:allOf/%d", order.at), "openapi:additionalProperties"), keptOn(model),
						"the entry and the position's catch-all at %s", at)
					assert.ElementsMatch(t, []jsontext.Pointer{entry, at + "/additionalProperties"}, degradedUnder(diags, at),
						"one info each at %s", at)
				}
			})
		})
	}
}

// TestEntryClosure_TwoEntriesWritingAClosureTypeNeither holds that where two
// entries write additionalProperties, neither types the model: each reads
// against no member, so the model's catch-all would be what both admit, which
// no single schema the IR names states. Each entry is kept whole and reported,
// and the model is open, in both orders of the entries.
func TestEntryClosure_TwoEntriesWritingAClosureTypeNeither(t *testing.T) {
	t.Parallel()
	for _, order := range closureOrders("{type: object, additionalProperties: {type: string}}", "{type: object, additionalProperties: {minLength: 1}}") {
		t.Run(fmt.Sprintf("at-%d", order.at), func(t *testing.T) {
			t.Parallel()
			inBothMappingOrders(t, conjunctionSpec("3.1.0", "{allOf: "+order.list+"}"), func(t *testing.T, spec string) {
				doc, diags := compileAnnotationSpec(t, "two", spec)
				requireErrorsAndWarnings(t, diags, nil)
				for _, at := range conjunctionPositions {
					model := closureModelAt(t, doc, at)
					assert.Equal(t, ir.AdditionalUnspecified, model.Additional, "open at %s", at)
					assert.Nil(t, model.AdditionalProperties, "no catch-all at %s", at)
					assert.Equal(t, entryKept("openapi:allOf/0", "openapi:allOf/1"), keptOn(model), "both entries at %s", at)
					assert.Len(t, degradedUnder(diags, at), 2, "one info each at %s", at)
				}
			})
		})
	}
}

// TestEntryClosure_AFalseEntryKeepsTheCatchAllAnEntryTypes holds that a false
// entry makes the position a bottom, which draws its own warning, and keeps
// the catch-all value the entry beside it typed, since a closed model holds
// none: kept under its own key at the keyword, the false kept beside it, in
// both orders of the entries.
func TestEntryClosure_AFalseEntryKeepsTheCatchAllAnEntryTypes(t *testing.T) {
	t.Parallel()
	for _, order := range closureOrders("{additionalProperties: {type: string}}", "false") {
		t.Run(fmt.Sprintf("at-%d", order.at), func(t *testing.T) {
			t.Parallel()
			doc, diags := compileAnnotationSpec(t, "false", conjunctionSpec("3.1.0", "{allOf: "+order.list+"}"))
			bottoms := make([]wantFinding, 0, len(conjunctionPositions))
			for _, at := range conjunctionPositions {
				bottoms = append(bottoms, wantFinding{code: diag.UnsatisfiableSchema, pointer: string(at), contains: []string{"no value"}})
			}
			requireErrorsAndWarnings(t, diags, bottoms)
			for _, at := range conjunctionPositions {
				model := closureModelAt(t, doc, at)
				requireClosureClosed(t, model, string(at))
				closer := at + jsontext.Pointer(fmt.Sprintf("/allOf/%d/additionalProperties", order.at))
				kept := unmodeledEntry(t, model.Unmodeled, "openapi:additionalProperties")
				assert.Equal(t, closer, kept.Provenance.Pointer, "the value is kept where it is written at %s", at)
				assert.JSONEq(t, `{"type":"string"}`, string(kept.Value), at)
				assert.Contains(t, model.Unmodeled, fmt.Sprintf("openapi:allOf/%d", 1-order.at), "the false at %s", at)
			}
		})
	}
}

// TestEntryClosure_UnevaluatedPropertiesBesideTheClosingEntry holds what an
// unevaluatedProperties: false beside the allOf does where an entry closes the
// model. A catch-all the entry writes evaluates every member, so the keyword
// says nothing: the model takes the entry's openness and keeps the keyword as
// validation logic. A pattern alone leaves other members to it, so it closes
// the model after composition. Beside a closure over members its own object
// does not declare, which types the model and is also kept, it says nothing
// beside that closure, and both are kept (GitHub #2047).
func TestEntryClosure_UnevaluatedPropertiesBesideTheClosingEntry(t *testing.T) {
	t.Parallel()
	const up = ", unevaluatedProperties: false}"
	doc, diags := compileAnnotationSpec(t, "unevaluated", conjunctionSpec("3.1.0",
		"{type: object, allOf: [{additionalProperties: {type: integer}}]"+up,
	))
	requireErrorsAndWarnings(t, diags, nil)
	for _, at := range conjunctionPositions {
		mapT, ok := kindNode(t, doc, usedAt(t, doc, at)).(*ir.MapT)
		require.True(t, ok, "a map of the entry's catch-all at %s", at)
		assert.Equal(t, primitive(ir.PrimitiveInteger), mapT.Value.Target, at)
		assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:unevaluated": ir.ReasonValidationOnly}, keptOn(mapT), at)
	}

	doc, diags = compileAnnotationSpec(t, "patterns", conjunctionSpec("3.1.0",
		"{type: object, allOf: [{patternProperties: {'^x-': {type: string}}}]"+up))
	requireErrorsAndWarnings(t, diags, nil)
	for _, at := range conjunctionPositions {
		model := closureModelAt(t, doc, at)
		assert.Equal(t, ir.AdditionalClosedAfterComposition, model.Additional, at)
		require.NotNil(t, model.AdditionalProperties, at)
		assert.Nil(t, model.AdditionalProperties.Value, "a key no pattern matches is the composition's at %s", at)
		assert.Len(t, model.AdditionalProperties.Patterns, 1, at)
		assert.Empty(t, keptUnder(doc, at), at)
	}

	doc, diags = compileAnnotationSpec(t, "closed", conjunctionSpec("3.1.0",
		"{allOf: ["+closureRef+", {additionalProperties: false}]"+up, closureUser))
	requireErrorsAndWarnings(t, diags, nil)
	for _, at := range conjunctionPositions {
		model := closureModelAt(t, doc, at)
		requireClosureClosed(t, model, string(at))
		assert.Equal(t, map[string]ir.UnmodeledReason{
			"openapi:additionalProperties": ir.ReasonDegradedLowering, "openapi:unevaluated": ir.ReasonValidationOnly,
		}, keptOn(model), at)
	}

	doc, diags = compileAnnotationSpec(t, "kept", conjunctionSpec("3.1.0",
		"{allOf: [{type: object, properties: {a: {type: string}}}], additionalProperties: {type: integer}"+up))
	requireErrorsAndWarnings(t, diags, nil)
	for _, at := range conjunctionPositions {
		model := closureModelAt(t, doc, at)
		requireCatchAllOfIntegers(t, model, string(at))
		assert.Equal(t, map[string]ir.UnmodeledReason{
			"openapi:additionalProperties": ir.ReasonDegradedLowering,
			"openapi:unevaluated":          ir.ReasonValidationOnly,
		}, keptOn(model), at)
		assert.JSONEq(t, `{"additionalProperties":{"type":"integer"},"unevaluatedProperties":false}`,
			string(model.Unmodeled["openapi:unevaluated"].Value), "saying nothing beside the closure at %s", at)
	}
}

// TestEntryClosure_ARefEntrysOwnMembersAreDeclaredBesideTheClosure holds that
// properties written beside a $ref entry are members another schema object of
// the conjunction declares, which a closure beside the allOf does not read:
// the closure types the model, the closed subtype its author means, and is
// also kept and reported at the keyword (GitHub #2047).
func TestEntryClosure_ARefEntrysOwnMembersAreDeclaredBesideTheClosure(t *testing.T) {
	t.Parallel()
	const entry = "{$ref: '#/components/schemas/User', properties: {b: {type: string}}}"
	doc, diags := compileAnnotationSpec(t, "siblings", conjunctionSpec("3.1.0",
		"{allOf: ["+entry+"], additionalProperties: false}", closureUser))
	requireErrorsAndWarnings(t, diags, nil)
	for _, at := range conjunctionPositions {
		model := closureModelAt(t, doc, at)
		requireClosureClosed(t, model, string(at))
		requireClosureKeptAndSaid(t, model, diags, at+"/additionalProperties", "b")
	}
}

// TestEntryClosure_AClosureBesideAUnionReadsTheAllOfAlike holds that the body a
// union distributes into reads a closure as the allOf it writes says: an entry
// closing the model and a closure beside entries declaring members each close
// every variant, over members the closure's own object does not declare, so
// each is kept once, on the Union and on no variant, and reported once
// (GitHub #2047, #2054).
func TestEntryClosure_AClosureBesideAUnionReadsTheAllOfAlike(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]"
	components := []string{
		closureUser,
		"A: {type: object, properties: {a: {type: string}}}",
		"B: {type: object, properties: {b: {type: string}}}",
	}
	for _, tc := range []struct{ name, schema string }{
		{"an entry closing", "{allOf: [" + closureRef + ", {additionalProperties: false}], " + union + "}"},
		{"a closure kept", "{allOf: [{properties: {c: {type: string}}}], additionalProperties: false, " + union + "}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := compileAnnotationSpec(t, "union", conjunctionSpec("3.1.0", tc.schema, components...))
			requireErrorsAndWarnings(t, diags, nil)
			for _, at := range conjunctionPositions {
				union, ok := kindNode(t, doc, usedAt(t, doc, at)).(*ir.Union)
				require.True(t, ok, "a union at %s", at)
				require.Len(t, union.Variants, 2, at)
				for _, irVariant := range union.Variants {
					variant, ok := kindNode(t, doc, irVariant.Type.Target).(*ir.Model)
					require.True(t, ok, "a composed variant at %s", at)
					assert.Equal(t, ir.AdditionalClosed, variant.Additional, "closed at %s", at)
					assert.Empty(t, keptOn(variant), "no variant keeps the closure at %s", at)
				}
				kept := map[string]ir.UnmodeledReason{}
				for key, entry := range union.Unmodeled {
					kept[relocatedKey(key)] = entry.Reason
				}
				assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:additionalProperties": ir.ReasonDegradedLowering}, kept,
					"the Union keeps the closure once at %s", at)
				assert.Len(t, degradedUnder(diags, at), 1, at)
			}
		})
	}
}

// TestEntryClosure_TheEntryOrderLeavesTheDocumentAlone holds that the closure
// each spelling types or keeps is the same document whichever order its two
// entries are written in, diagnostics included, but for the pointers of the
// entries: whether an entry closes the model, is kept whole, or leaves the
// closure beside the allOf kept is read from what the conjuncts declare, never
// from where they sit.
func TestEntryClosure_TheEntryOrderLeavesTheDocumentAlone(t *testing.T) {
	t.Parallel()
	const union = ", oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]"
	for _, tc := range []struct{ name, first, second, beside string }{
		{"an entry closing", closureRef, "{additionalProperties: false}", ""},
		{"an entry kept", "{properties: {b: {type: string}}}", "{additionalProperties: false}", ""},
		{"two entries", "{additionalProperties: {type: string}}", "{additionalProperties: {minLength: 1}}", ""},
		{"a false entry", "{additionalProperties: {type: string}}", "false", ""},
		{"a closure beside kept", "{properties: {b: {type: string}}}", closureRef, ", additionalProperties: false"},
		{"a closure beside first", closureRef, "{additionalProperties: false}", ", additionalProperties: {type: string}"},
		{"a pattern beside", "{properties: {b: {type: string}}}", closureRef, ", patternProperties: {'^x-': {type: string}}"},
		{"beside a union", closureRef, "{additionalProperties: false}", union},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			components := []string{
				closureUser,
				"A: {type: object, properties: {a: {type: string}}}",
				"B: {type: object, properties: {c: {type: string}}}",
			}
			first, _ := compileAnnotationSpec(t, "order", conjunctionSpec("3.1.0",
				"{allOf: ["+tc.first+", "+tc.second+"]"+tc.beside+"}", components...))
			last, _ := compileAnnotationSpec(t, "order", conjunctionSpec("3.1.0",
				"{allOf: ["+tc.second+", "+tc.first+"]"+tc.beside+"}", components...))
			assert.Equal(t, comparableDocument(t, last), entriesSwapped(t, first), "the entry order decided the document")
		})
	}
}

// requireCatchAllOfIntegers holds a model to hold a catch-all of integers.
func requireCatchAllOfIntegers(t *testing.T, model *ir.Model, at string) {
	t.Helper()
	require.NotNil(t, model.AdditionalProperties, "a catch-all at %s", at)
	require.NotNil(t, model.AdditionalProperties.Value, at)
	assert.Equal(t, primitive(ir.PrimitiveInteger), model.AdditionalProperties.Value.Target, at)
}

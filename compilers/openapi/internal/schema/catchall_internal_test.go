// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestCatchAllSourceOf_NamesTheObjectWhoseClosureTypesTheModel pins which schema object
// of a composition catchAllSourceOf names: the position where it writes a
// catch-all keyword, else the one inline entry writing one, whatever members
// the other conjuncts declare, which it also applies to, else none (GitHub
// #2047). "own" names the position, "" none, and any other want the entry's
// path from it.
func TestCatchAllSourceOf_NamesTheObjectWhoseClosureTypesTheModel(t *testing.T) {
	t.Parallel()
	const ref = "{$ref: '#/components/schemas/U'}"
	for _, testCase := range []struct{ name, m, want string }{
		{"the position, no member declared", "{allOf: [" + ref + "], additionalProperties: false}", "own"},
		{"the position, declaring its own", "{properties: {a: {}}, additionalProperties: false, allOf: [" + ref + "]}", "own"},
		{"the position, patterns alone", "{allOf: [" + ref + "], patternProperties: {'^x': {}}}", "own"},
		{"the position, before an entry", "{allOf: [{additionalProperties: true}], additionalProperties: false}", "own"},
		{"the position, an entry declaring", "{allOf: [{properties: {b: {}}}], additionalProperties: false}", "own"},
		{"patterns, an entry declaring", "{allOf: [{properties: {b: {}}}], patternProperties: {'^x': {}}}", "own"},
		{"an entry, no member declared", "{allOf: [" + ref + ", {additionalProperties: false}]}", "allOf/1"},
		{"an entry, declaring its own", "{allOf: [{properties: {b: {}}, additionalProperties: false}, " + ref + "]}", "allOf/0"},
		{"an entry, an empty properties beside", "{allOf: [{properties: {}}, {additionalProperties: false}]}", "allOf/1"},
		{"an entry, a boolean beside", "{allOf: [true, {additionalProperties: false}]}", "allOf/1"},
		{"a wrapper", "{allOf: [{additionalProperties: false, allOf: [" + ref + "]}]}", "allOf/0"},
		{"an entry, another declaring", "{allOf: [{properties: {b: {}}}, {additionalProperties: false}]}", "allOf/1"},
		{"an entry, the position declaring", "{properties: {a: {}}, allOf: [{additionalProperties: false}]}", "allOf/0"},
		{"an entry, a $ref entry's own members", "{allOf: [{$ref: '#/components/schemas/U', properties: {b: {}}}, {additionalProperties: false}]}", "allOf/1"},
		{"an entry, a $ref entry's own closure, a second", "{allOf: [{$ref: '#/components/schemas/U', additionalProperties: false}, {additionalProperties: false}]}", ""},
		{"an entry, a closure beside its $ref", "{allOf: [{$ref: '#/components/schemas/U', additionalProperties: false}]}", "allOf/0"},
		{"an entry, its union's branch declaring", "{allOf: [{additionalProperties: false, oneOf: [{properties: {t: {}}}, {properties: {u: {}}}]}, " + ref + "]}", "allOf/0"},
		{"an entry, the position's union declaring", "{anyOf: [{properties: {t: {}}}], allOf: [{additionalProperties: false}]}", "allOf/0"},
		{"an entry, a union of references beside", "{allOf: [{additionalProperties: false, oneOf: [" + ref + ", " + ref + "]}]}", "allOf/0"},
		{"two entries", "{allOf: [{additionalProperties: true}, {additionalProperties: false}]}", ""},
		{"none written", "{allOf: [" + ref + ", {properties: {b: {}}}]}", ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", "    U: {type: object}\n    M: "+testCase.m+"\n"))
			decl, ok := lowerer.Doc.Components.Schemas.Get("M")
			require.True(t, ok)
			schema := lowerer.Ctx.Statements().Of(decl).Schema
			const at = jsontext.Pointer("/components/schemas/M")
			comp := allOfEntries(lowerer.Ctx, schema, at)
			got := catchAllSourceOf(schema, comp.pointer, comp.entries)
			switch testCase.want {
			case "own":
				assert.True(t, got.own)
				assert.Same(t, schema, got.schema)
				assert.Equal(t, at, got.at)
				assert.False(t, got.entryAt(at), "the position is no entry")
			case "":
				assert.False(t, got.own)
				assert.Nil(t, got.schema)
				assert.Empty(t, got.at)
			default:
				assert.False(t, got.own)
				assert.NotNil(t, got.schema)
				assert.Equal(t, at+"/"+jsontext.Pointer(testCase.want), got.at)
				assert.True(t, got.entryAt(at+"/"+jsontext.Pointer(testCase.want)))
				assert.False(t, got.entryAt(at), "the position is no entry")
			}
		})
	}
}

// TestKeepUnclosing_AClosureBesideAnEntrysMembersIsKeptOnce pins that an
// additionalProperties beside an allOf an entry of which declares members
// types the model's catch-all and is also kept once under its own key, at the
// keyword, with one info there (GitHub #2047).
func TestKeepUnclosing_AClosureBesideAnEntrysMembersIsKeptOnce(t *testing.T) {
	t.Parallel()
	doc, diags := LowerSpec(t, openapitest.ComponentSpec("    M: {allOf: [{properties: {a: {type: string}}}], additionalProperties: {type: string}}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := doc.Types["type/openapi/components/schemas/M"].(*ir.Model)
	require.True(t, ok, "M is a model")
	require.NotNil(t, model.AdditionalProperties, "the model takes the catch-all")
	kept, ok := model.Unmodeled["openapi:additionalProperties"]
	require.True(t, ok, "the keyword is kept; got %+v", model.Unmodeled)
	assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason)
	assert.Equal(t, jsontext.Pointer("/components/schemas/M/additionalProperties"), kept.Provenance.Pointer)
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/M/additionalProperties"}, openapitest.PointersOf(diags, diag.DegradedConstruct),
		"one info, at the keyword")
}

// TestKeepUnclosing_AFalseEntryKeepsTheClosureOnce pins that a false entry
// closing the model keeps an additionalProperties beside an allOf an entry of
// which declares members no second time: it is kept once under its own key,
// at the keyword, with one info at the position.
func TestKeepUnclosing_AFalseEntryKeepsTheClosureOnce(t *testing.T) {
	t.Parallel()
	for name, allOf := range map[string]string{
		"and a false entry closing": "[false, {properties: {a: {type: string}}}]",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := LowerSpec(t, openapitest.ComponentSpec("    M: {allOf: "+allOf+", additionalProperties: {type: string}}\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := doc.Types["type/openapi/components/schemas/M"].(*ir.Model)
			require.True(t, ok, "M is a model")
			assert.Nil(t, model.AdditionalProperties, "the model takes no catch-all")
			kept, ok := model.Unmodeled["openapi:additionalProperties"]
			require.True(t, ok, "the keyword is kept; got %+v", model.Unmodeled)
			assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason)
			assert.Equal(t, jsontext.Pointer("/components/schemas/M/additionalProperties"), kept.Provenance.Pointer)
			assert.Len(t, openapitest.PointersOf(diags, diag.DegradedConstruct), 1, "one info, at the position")
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/M"),
				"also applies to the members an allOf entry here declares")
		})
	}
}

// TestKeepUnclosing_AClosureNoJSONHoldsReportsItselfAlone pins a closure the
// model does not take whose value no JSON holds: it is kept nowhere, and its
// own failure to keep is the one report, no info saying it was kept.
func TestKeepUnclosing_AClosureNoJSONHoldsReportsItselfAlone(t *testing.T) {
	t.Parallel()
	doc, diags := LowerSpec(t, openapitest.ComponentSpec(
		"    M: {allOf: [false, {properties: {a: {type: string}}}], additionalProperties: {type: string, foo: .inf}}\n"))
	model, ok := doc.Types["type/openapi/components/schemas/M"].(*ir.Model)
	require.True(t, ok, "M is a model")
	assert.NotContains(t, model.Unmodeled, "openapi:additionalProperties")
	for _, diagnostic := range diags {
		assert.NotContains(t, diagnostic.Message, "also applies to the members an allOf entry here declares", "no keep is said")
	}
}

// TestCatchAllRejects_APatternCatchAllRejectsNoBranchsMember pins a closure
// written as patternProperties alone beside a union of branches each
// requiring a member no pattern matches: no additionalProperties refuses the
// member, so every branch lives and nothing warns.
func TestCatchAllRejects_APatternCatchAllRejectsNoBranchsMember(t *testing.T) {
	t.Parallel()
	doc, diags := LowerSpec(t, openapitest.ComponentSpec("    C: {type: object, patternProperties: {'^x': {type: string}}, "+
		"oneOf: [{required: [a], properties: {a: {type: string}}}, {required: [b], properties: {b: {type: integer}}}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := doc.Types["type/openapi/components/schemas/C"].(*ir.Union)
	require.True(t, ok, "both branches live; got %T", doc.Types["type/openapi/components/schemas/C"])
	assert.Len(t, union.Variants, 2)
	for _, diagnostic := range diags {
		assert.NotEqual(t, diag.UnsatisfiableSchema, diagnostic.Code, diagnostic.Message)
	}
}

// TestDiagClosureScope_AsksForTheMembersOnlyWhereTheClosureReadsThem pins the
// members a closure reads, which collecting reads the whole composition below
// the model: asked once of a closure refusing a member or writing patterns,
// and never of none, nor of one admitting every member (GitHub #1993).
func TestDiagClosureScope_AsksForTheMembersOnlyWhereTheClosureReadsThem(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, m string
		asks    int
	}{
		{"no closure", "", 0},
		{"a closure admitting every member", "{type: object, additionalProperties: true}", 0},
		{"an empty closure", "{type: object, additionalProperties: {}}", 0},
		{"a closure refusing every member", "{type: object, additionalProperties: false}", 1},
		{"a closure typing its members", "{type: object, additionalProperties: {type: string}}", 1},
		{"patterns", "{type: object, patternProperties: {'^x': {}}}", 1},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", "    M: {type: object}\n    C: "+cmp.Or(testCase.m, "{}")+"\n"))
			var reached catchAllSource
			if testCase.m != "" {
				decl, ok := lowerer.Doc.Components.Schemas.Get("C")
				require.True(t, ok)
				reached = catchAllSource{schema: lowerer.Ctx.Statements().Of(decl).Schema, at: "/components/schemas/C", own: true}
			}
			asks := 0
			readMembers := composedMembersReader(func() composedMembers {
				asks++
				return newComposedMembers()
			})
			diagCatchAllScope(lowerer.Ctx, &ir.Unmodeled{}, reached, nil, readMembers)
			assert.Equal(t, testCase.asks, asks)
		})
	}
}

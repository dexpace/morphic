// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestEntryKept_ContentTwoEntriesWriteApartIsKeptWholeAsItsReason pins an entry
// kept whole for a keyword another entry writes otherwise: each is kept under
// its index with the reason its keywords share, content vocabulary's here, and
// reported at itself as disagreeing, since the vocabulary folds by its
// conjuncts, in either order of the entries.
func TestEntryKept_ContentTwoEntriesWriteApartIsKeptWholeAsItsReason(t *testing.T) {
	t.Parallel()
	for _, entries := range []string{
		"{contentMediaType: text/plain}, {contentMediaType: text/html}",
		"{contentMediaType: text/html}, {contentMediaType: text/plain}",
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Str: {type: string}\n"+
			"    S: {allOf: [{$ref: '#/components/schemas/Str'}, "+entries+"]}\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		kept := typeByName(doc, "S").Common().Unmodeled
		assert.Equal(t, []string{"openapi:allOf/1", "openapi:allOf/2"}, unmodeledKeys(kept), entries)
		for _, key := range []string{"openapi:allOf/1", "openapi:allOf/2"} {
			assert.Equal(t, ir.ReasonUnimplemented, kept[key].Reason, entries)
		}
		for _, at := range []string{"/components/schemas/S/allOf/1", "/components/schemas/S/allOf/2"} {
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at),
				"the conjuncts of this allOf disagree on a keyword this inline entry writes", entries)
		}
	}
}

// TestEntryKept_WhatARefEntryWritesBesideItsRefIsReportedAsBesideIt pins how a
// report names what an allOf entry writes beside a $ref that resolves: as
// written beside that $ref, never as an inline entry, whether each keyword is
// kept under its own key or what it writes is kept whole (#2068). An inline
// entry writing the same keyword is still named an inline entry.
func TestEntryKept_WhatARefEntryWritesBesideItsRefIsReportedAsBesideIt(t *testing.T) {
	t.Parallel()
	const head = "    T: {type: object, properties: {a: {type: string}}}\n" +
		"    U: {type: object, properties: {u: {type: string}}}\n    Str: {type: string}\n"
	for _, c := range []struct{ entries, code, want string }{
		{"{$ref: '#/components/schemas/T', minLength: 2}, {type: object}", diag.DegradedConstruct,
			"has no home for minLength written beside this $ref; kept"},
		{"{$ref: '#/components/schemas/T', unevaluatedProperties: false}, {type: object}", diag.ValidationOnlyKeyword,
			"conjunct beside this allOf entry's $ref is merged in place, and nothing reads the rest of it; " +
				"the conjunct (unevaluatedProperties) is kept"},
		{"{$ref: '#/components/schemas/T', allOf: [{$ref: '#/components/schemas/U'}], unevaluatedProperties: false}",
			diag.ValidationOnlyKeyword, "conjunct beside this allOf entry's $ref is merged in place, its nested allOf composes"},
		{"{$ref: '#/components/schemas/T', minLength: 2}, {minLength: 3}", diag.DegradedConstruct,
			"writes a keyword the conjunct beside this $ref keeps otherwise, and one Unmodeled entry under that keyword holds one " +
				"value; the conjunct (minLength) is kept"},
		{"{$ref: '#/components/schemas/T', title: a}, {title: b}", diag.DegradedConstruct,
			"disagree on a keyword the conjunct beside this $ref writes, so nothing it writes folds; the conjunct (title) is kept"},
		{"{$ref: '#/components/schemas/Str', unevaluatedItems: false}", diag.ValidationOnlyKeyword,
			"which has no home for what the conjunct beside this $ref adds; the conjunct (unevaluatedItems) is kept"},
	} {
		_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", head+"    S: {allOf: ["+c.entries+"]}\n"))
		message := openapitest.DiagMessageAt(t, diags, c.code, ir.SeverityInfo, "/components/schemas/S/allOf/0")
		assert.Contains(t, message, c.want, c.entries)
		assert.NotContains(t, message, "inline", c.entries)
	}

	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", head+
		"    S: {allOf: [{$ref: '#/components/schemas/T'}, {minLength: 2}]}\n"))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/S/allOf/1"),
		"has no home for minLength written on this inline entry; kept")
}

// TestEntryKept_AnEntryKeptWholeHoldsWhatItFoldsOnce pins an entry kept whole
// for a closure it does not type while what else it writes folds: its vendor
// extension and its validation-only keyword are kept inside it alone, and its
// description is typed, where the allOf refines. Where it composes, the
// closure types the model, kept under its keyword over the member another
// entry brings, the rest of the entry under theirs.
func TestEntryKept_AnEntryKeptWholeHoldsWhatItFoldsOnce(t *testing.T) {
	t.Parallel()
	const entry = "{additionalProperties: false, x-a: 1, propertyNames: {pattern: '^a'}, description: d}"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Str: {type: string}\n"+
		"    S: {allOf: [{$ref: '#/components/schemas/Str'}, "+entry+"]}\n"+
		"    M: {allOf: [{type: object, properties: {a: {type: string}}}, "+entry+"]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, keys := range map[string][]string{
		"S": {"openapi:allOf/1"},
		"M": {"openapi:additionalProperties", "openapi:propertyNames", "openapi:x-a"},
	} {
		typeDef := typeByName(doc, name)
		assert.Equal(t, keys, unmodeledKeys(typeDef.Common().Unmodeled), name)
		assert.Equal(t, "d", typeDef.Common().Docs.Description, name)
	}
}

// TestEntryKept_AnEntryOfAnUndecidedAllOfIsReportedAgainstTheKeywordsBesideIt
// pins the report of what an entry keeps where no entry is chosen: the
// position lowered by the kinds its entries admit together, a string here,
// and says so, not that it is a use of a conjunct. The entry's type naming
// that string the node restates, so that entry keeps and reports nothing.
func TestEntryKept_AnEntryOfAnUndecidedAllOfIsReportedAgainstTheKeywordsBesideIt(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {allOf: [{type: string}, {enum: [a, 1]}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/S/allOf/1")
	assert.Contains(t, message, "as no entry of it is the one it lowers from")
	assert.NotContains(t, message, "a use of one of its allOf conjuncts")
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/S/allOf/1"}, openapitest.PointersOf(diags, diag.DegradedConstruct))
}

// ghostLowering is what a component lowers to, with each $ref it keeps taken
// out: its node's kind, members' wire names and bounds, each Unmodeled entry
// by key as JSON, a $ref kept inside an entry's object removed from it, and
// each finding but an unresolved reference's by severity, code and pointer.
type ghostLowering struct {
	kind        ir.TypeKind
	members     []string
	constraints *ir.Constraints
	kept        map[string]string
	findings    []string
}

// loweringWithoutRefs reads ghostLowering off doc's component name, and
// counts the $refs it took out.
func loweringWithoutRefs(t *testing.T, doc *ir.Document, diags []ir.Diagnostic, name string) (ghostLowering, int) {
	t.Helper()
	typeDef := typeByName(doc, name)
	require.NotNil(t, typeDef, name)
	out, refs := ghostLowering{kind: typeDef.Kind(), kept: map[string]string{}}, 0
	if model, isModel := typeDef.(*ir.Model); isModel {
		for _, property := range model.Properties {
			out.members = append(out.members, property.WireName)
		}
	}
	if scalar, isScalar := typeDef.(*ir.Scalar); isScalar {
		out.constraints = scalar.Constraints
	}
	for key, entry := range typeDef.Common().Unmodeled {
		if strings.HasPrefix(key, "openapi:$ref") {
			refs++
			continue
		}
		var members map[string]any
		if json.Unmarshal(entry.Value, &members) == nil && members["$ref"] != nil {
			delete(members, "$ref")
			refs++
			raw, err := json.Marshal(members, json.Deterministic(true))
			require.NoError(t, err)
			out.kept[key] = string(raw)
			continue
		}
		out.kept[key] = string(entry.Value)
	}
	for _, diagnostic := range diags {
		if diagnostic.Code != diag.UnresolvedRef {
			out.findings = append(out.findings, string(diagnostic.Severity)+" "+diagnostic.Code+" "+string(diagnostic.Provenance.Pointer))
		}
	}
	slices.Sort(out.findings)
	return out, refs
}

// TestEntryKept_AFailedRefLowersAsItsEntryWithoutIt pins a $ref entry naming
// nothing, which admits every kind and cuts nothing: the position lowers as
// the same schema with the $ref removed does, keeping each reference once and
// drawing one unresolved-reference error for each, and no other report. Its
// required list still reads on a composed model, and several references are
// kept by their text, in either order of the entries.
func TestEntryKept_AFailedRefLowersAsItsEntryWithoutIt(t *testing.T) {
	t.Parallel()
	const ghost = "$ref: '#/components/schemas/Ghost', "
	for name, testCase := range map[string]struct {
		schema string
		refs   int
	}{
		"each keyword beside it": {"{allOf: [{" + ghost + "minLength: 2, required: [b], x-a: 1}, {$ref: '#/components/schemas/Obj'}]}", 1},
		"a closure":              {"{allOf: [{" + ghost + "additionalProperties: false}, {type: object}]}", 1},
		"another entry":          {"{allOf: [{" + ghost + "minLength: 2}, {minLength: 3}]}", 1},
		"the position":           {"{minLength: 3, allOf: [{" + ghost + "minLength: 2}, {type: object}]}", 1},
		"a merged member":        {"{allOf: [{" + ghost + "properties: {a: {type: string}}}, {properties: {b: {type: string}}}]}", 1},
		"several, A first": {"{allOf: [{$ref: '#/components/schemas/A', minLength: 2}, {$ref: '#/components/schemas/A', minLength: 2}, " +
			"{$ref: '#/components/schemas/B'}]}", 2},
		"several, B first": {"{allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/A', minLength: 2}, " +
			"{$ref: '#/components/schemas/A', minLength: 2}]}", 2},
	} {
		const obj = "    Obj: {type: object, properties: {b: {type: string}}}\n"
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", obj+"    S: "+testCase.schema+"\n"))
		twinSchema := testCase.schema
		for _, ref := range []string{ghost, "$ref: '#/components/schemas/A', ", "$ref: '#/components/schemas/A'", "$ref: '#/components/schemas/B'"} {
			twinSchema = strings.ReplaceAll(twinSchema, ref, "")
		}
		equivalent, equivalentDiags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", obj+"    S: "+twinSchema+"\n"))
		got, refs := loweringWithoutRefs(t, doc, diags, "S")
		want, _ := loweringWithoutRefs(t, equivalent, equivalentDiags, "S")
		assert.Equal(t, want, got, "%s lowers as %s", name, twinSchema)
		assert.Equal(t, testCase.refs, refs, "%s keeps each reference once", name)
		if model, isModel := typeByName(doc, "S").(*ir.Model); isModel && name == "each keyword beside it" {
			assert.Equal(t, []string{"b"}, model.RequiredProperties, "its required list reads on the model")
		}
	}
}

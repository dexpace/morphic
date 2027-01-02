// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// composingS writes a 3.1 M composing S, named by ref, and an object declaring
// a as aSchema, S's entry first where sFirst is set and the object's
// otherwise.
func composingS(ref, aSchema string, sFirst bool) string {
	entries := []string{"        - $ref: '" + ref + "'\n", "        - type: object\n          properties:\n            a: " + aSchema + "\n"}
	if !sFirst {
		slices.Reverse(entries)
	}
	return "openapi: 3.1.0\ninfo: {title: m, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    M:\n      allOf:\n" +
		strings.Join(entries, "")
}

// foldAcrossDocuments compiles main beside other.yaml, which declares S, and
// returns M's member a and every finding.
func foldAcrossDocuments(t *testing.T, main, other string) (ir.Property, []ir.Diagnostic) {
	t.Helper()
	dir := t.TempDir()
	layout(t, dir, map[string]string{"main.yaml": main, "other.yaml": other})
	doc, diags := compileOnDisk(t, filepath.Join(dir, "main.yaml"), main, false)
	return requireProperty(t, requireModelOf(t, doc, "M"), "a"), diags
}

// foldInOneDocument compiles main with S declared beside M, and returns M's
// member a and every finding.
func foldInOneDocument(t *testing.T, main, sDeclaration string) (ir.Property, []ir.Diagnostic) {
	t.Helper()
	dir := t.TempDir()
	source := main + "    S:\n" + sDeclaration
	doc, diags := compileOnDisk(t, filepath.Join(dir, "main.yaml"), source, false)
	return requireProperty(t, requireModelOf(t, doc, "M"), "a"), diags
}

// sortedCodesOf is the codes of diags, sorted.
func sortedCodesOf(diags []ir.Diagnostic) []string {
	return slices.Sorted(slices.Values(codesOf(diags)))
}

// sDeclaringAnObjectA is S declaring a as an object with a member x.
const sDeclaringAnObjectA = "      type: object\n      properties:\n        a:\n          properties:\n            x: {}\n"

// TestOwnDocument_AMemberRedeclaredAcrossTwoDocumentsFoldsAsInOne pins a site
// read in its own document: a member M declares a string and S, in another
// document, declares an object folds, in both orders, as the same two
// declarations in one document fold, with nothing reported, where the walk
// read the other document's site as unplaced and so disjoint, and reported a
// conflict.
func TestOwnDocument_AMemberRedeclaredAcrossTwoDocumentsFoldsAsInOne(t *testing.T) {
	t.Parallel()
	other := "openapi: 3.1.0\ninfo: {title: o, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    S:\n" + sDeclaringAnObjectA
	for _, sFirst := range []bool{true, false} {
		want, wantDiags := foldInOneDocument(t, composingS("#/components/schemas/S", "{type: string}", sFirst), sDeclaringAnObjectA)
		got, diags := foldAcrossDocuments(t, composingS("other.yaml#/components/schemas/S", "{type: string}", sFirst), other)

		assert.Equal(t, want.Type.Target, got.Type.Target, "S first %v", sFirst)
		assert.Equal(t, sortedCodesOf(wantDiags), sortedCodesOf(diags), "S first %v", sFirst)
		assert.Zero(t, countCode(diags, "openapi/conflicting-redeclaration", "/components/schemas/M/allOf/0/properties/a"), "S first %v", sFirst)
		assert.Empty(t, got.Unmodeled, "S first %v: nothing kept", sFirst)
	}
}

// TestOwnDocument_TwoReferencesInAnotherDocumentReadAlike pins DeclarationsEquivalent read in
// the sites' own document: two declarations in another document whose not
// writes one $ref read it against one base, so the member keeps one entry and
// the fold reports nothing, as in one document, where the fold reported the
// entries given differently.
func TestOwnDocument_TwoReferencesInAnotherDocumentReadAlike(t *testing.T) {
	t.Parallel()
	declarations := "    X: {type: string, const: bad}\n" +
		"    S:\n      type: object\n      properties:\n        a: {type: string, not: {$ref: '#/components/schemas/X'}}\n" +
		"    T:\n      type: object\n      properties:\n        a: {type: string, not: {$ref: '#/components/schemas/X'}}\n"
	composing := func(prefix string) string {
		return "openapi: 3.1.0\ninfo: {title: m, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    M:\n      allOf:\n" +
			"        - $ref: '" + prefix + "#/components/schemas/S'\n        - $ref: '" + prefix + "#/components/schemas/T'\n"
	}
	dir := t.TempDir()
	other := "openapi: 3.1.0\ninfo: {title: o, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n" + declarations
	layout(t, dir, map[string]string{"other.yaml": other})
	single, singleDiags := compileOnDisk(t, filepath.Join(dir, "single.yaml"), composing("")+declarations, false)
	across, diags := compileOnDisk(t, filepath.Join(dir, "main.yaml"), composing("other.yaml"), false)

	assert.Equal(t, sortedCodesOf(singleDiags), sortedCodesOf(diags))
	assert.Zero(t, countCode(diags, "openapi/degraded-construct", "/components/schemas/M/allOf/0"), "no entries given differently")
	want, got := requireProperty(t, requireModelOf(t, single, "M"), "a"), requireProperty(t, requireModelOf(t, across, "M"), "a")
	require.Contains(t, got.Unmodeled, "openapi:not")
	assert.Equal(t, slices.Sorted(maps.Keys(want.Unmodeled)), slices.Sorted(maps.Keys(got.Unmodeled)))
}

// TestOwnDocument_AFalseNullableInA30DocumentReadsByItsOwnDialect pins a site
// read by its own document's dialect: a member one declaration of which, in a
// 3.0 document, writes nullable: false beside a 3.1 declaration writing
// nothing of null folds, in both orders, as two declarations writing nothing
// of null do. M's declaration narrows S's, so M declares the member and the
// fold reads both.
func TestOwnDocument_AFalseNullableInA30DocumentReadsByItsOwnDialect(t *testing.T) {
	t.Parallel()
	other := "openapi: 3.0.3\ninfo: {title: o, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n" +
		"    S:\n      type: object\n      properties:\n        a: {type: string, nullable: false}\n"
	for _, sFirst := range []bool{true, false} {
		want, wantDiags := foldInOneDocument(t, composingS("#/components/schemas/S", "{type: string, maxLength: 5}", sFirst),
			"      type: object\n      properties:\n        a: {type: string}\n")
		got, diags := foldAcrossDocuments(t, composingS("other.yaml#/components/schemas/S", "{type: string, maxLength: 5}", sFirst), other)

		assert.Equal(t, want.Type, got.Type, "S first %v", sFirst)
		assert.Equal(t, sortedCodesOf(wantDiags), sortedCodesOf(diags), "S first %v", sFirst)
		assert.Empty(t, got.Unmodeled, "S first %v: nothing kept", sFirst)
	}
}

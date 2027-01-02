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

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// composedKeyShared are the components the composed-key cases compose.
var composedKeyShared = []string{
	"A: {type: object, properties: {x: {type: string}}}",
	"B: {type: object, properties: {y: {type: string}}}",
	"T: {type: object, properties: {t: {type: string}}}",
}

// compileComposedKeys compiles schemas beside composedKeyShared at version,
// in reverse where reversed, requiring no error and no warning of the
// registry.
func compileComposedKeys(t *testing.T, version string, reversed bool, schemas ...string) *ir.Document {
	t.Helper()
	all := append(slices.Clone(composedKeyShared), schemas...)
	if reversed {
		slices.Reverse(all)
	}
	doc, diags := compileAnnotationSpec(t, "keys", admissionSpec(version, "", all...))
	for _, diagnostic := range diags {
		require.NotEqual(t, ir.SeverityError, diagnostic.Severity, "%s %s: %s",
			diagnostic.Code, diagnostic.Provenance.Pointer, diagnostic.Message)
	}
	return doc
}

// unionVariantTargets is the target of each variant of the Union stored at id.
func unionVariantTargets(t *testing.T, doc *ir.Document, id ir.TypeID) []ir.TypeID {
	t.Helper()
	union := openapitest.RequireKind[*ir.Union](t, kindNode(t, doc, id), id)
	targets := make([]ir.TypeID, 0, len(union.Variants))
	for _, variant := range union.Variants {
		targets = append(targets, variant.Type.Target)
	}
	return targets
}

// composedKeys is the composed key of each branch beneath distributing,
// written after it as at, with the branch indices given.
func composedKeys(distributing, at string, indices ...int) []ir.TypeID {
	keys := make([]ir.TypeID, 0, len(indices))
	for _, index := range indices {
		keys = append(keys, ir.TypeID(fmt.Sprintf("type/composed%s%s/%d", distributing, at, index)))
	}
	return keys
}

// TestComposedVariantKey_AnEntryDistributedVariantIsKeyedApart holds that a
// union written on an inline allOf entry and distributed at the position
// holding the allOf keys each composed variant at the position, the entry
// after the "-" marker, while a $ref to the entry, a position of its own
// distributing the same union over the entry alone, keys its variants at the
// branch: the document compiles, at 3.0 and 3.1, in either order of the
// components (GitHub #2101).
func TestComposedVariantKey_AnEntryDistributedVariantIsKeyedApart(t *testing.T) {
	t.Parallel()
	refs := "oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]"
	for _, version := range []string{"3.0.3", "3.1.0"} {
		for _, reversed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", version, reversed), func(t *testing.T) {
				t.Parallel()
				doc := compileComposedKeys(t, version, reversed,
					"X: {allOf: [{$ref: '#/components/schemas/T'}, {properties: {p: {type: string}}, "+refs+"}]}",
					"R: {$ref: '#/components/schemas/X/allOf/1'}",
					"N: {allOf: [{type: object, properties: {p: {type: string}}, allOf: [{"+refs+"}]}, "+
						"{properties: {q: {type: string}}}]}",
					"RN: {$ref: '#/components/schemas/N/allOf/0'}")
				assert.Equal(t, composedKeys("/components/schemas/X", "/allOf/-/1/oneOf", 0, 1),
					unionVariantTargets(t, doc, componentID("X")))
				assert.Equal(t, composedKeys("/components/schemas/X/allOf/1", "/oneOf", 0, 1),
					unionVariantTargets(t, doc, "type/anonymous/components/schemas/X/allOf/1"))
				assert.Equal(t, composedKeys("/components/schemas/N", "/allOf/-/0/allOf/0/oneOf", 0, 1),
					unionVariantTargets(t, doc, componentID("N")))
				assert.Equal(t, composedKeys("/components/schemas/N/allOf/0", "/allOf/-/0/oneOf", 0, 1),
					unionVariantTargets(t, doc, "type/anonymous/components/schemas/N/allOf/0"))
			})
		}
	}
}

// TestComposedVariantKey_TheVariantIsPlacedAtItsBranch holds that a variant
// keyed at a minted pointer names that pointer as its provenance, as an ID and
// its provenance agree, and takes its name and source position from the
// branch it composes, as the variant a $ref to the entry keys at the branch
// does (GitHub #2101).
func TestComposedVariantKey_TheVariantIsPlacedAtItsBranch(t *testing.T) {
	t.Parallel()
	doc := compileComposedKeys(t, "3.1.0", false,
		"X: {allOf: [{$ref: '#/components/schemas/T'}, {properties: {p: {type: string}}, "+
			"oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}]}",
		"R: {$ref: '#/components/schemas/X/allOf/1'}")
	for i := range 2 {
		minted := kindNode(t, doc, ir.TypeID(fmt.Sprintf("type/composed/components/schemas/X/allOf/-/1/oneOf/%d", i))).Common()
		atBranch := kindNode(t, doc, ir.TypeID(fmt.Sprintf("type/composed/components/schemas/X/allOf/1/oneOf/%d", i))).Common()
		assert.Equal(t, jsontext.Pointer(fmt.Sprintf("/components/schemas/X/allOf/-/1/oneOf/%d", i)), minted.Provenance.Pointer,
			"variant %d names its key's path", i)
		assert.Equal(t, atBranch.Provenance.Position, minted.Provenance.Position, "variant %d sits where its branch is written", i)
		assert.Equal(t, atBranch.Name, minted.Name, "variant %d is named by its branch", i)
	}
}

// TestComposedVariantKey_EveryEntryAndPositionKeysApart holds the key to each
// entry a union may sit on, first, middle and last, each beside a $ref to it,
// to a union written at the position itself, whose key is the branch's, and to
// a property's position, every key distinct and the document compiling in
// either order (GitHub #2101).
func TestComposedVariantKey_EveryEntryAndPositionKeysApart(t *testing.T) {
	t.Parallel()
	union := "{properties: {p: {type: string}}, oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}"
	note := "{properties: {n: {type: string}}}"
	schemas := make([]string, 0, 8)
	for entry := range 3 {
		entries := []string{note, note, note}
		entries[entry] = union
		name := fmt.Sprintf("E%d", entry)
		schemas = append(schemas, name+": {allOf: ["+strings.Join(entries, ", ")+"]}",
			fmt.Sprintf("R%d: {$ref: '#/components/schemas/%s/allOf/%d'}", entry, name, entry))
	}
	schemas = append(schemas,
		"At: {allOf: [{$ref: '#/components/schemas/T'}], properties: {p: {type: string}}, "+
			"oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}",
		"H: {type: object, properties: {h: {allOf: [{$ref: '#/components/schemas/T'}, "+union+"]}}}")
	for _, reversed := range []bool{false, true} {
		t.Run(fmt.Sprint(reversed), func(t *testing.T) {
			t.Parallel()
			doc := compileComposedKeys(t, "3.1.0", reversed, schemas...)
			for entry := range 3 {
				name := fmt.Sprintf("/components/schemas/E%d", entry)
				assert.Equal(t, composedKeys(name, fmt.Sprintf("/allOf/-/%d/oneOf", entry), 0, 1),
					unionVariantTargets(t, doc, componentID(fmt.Sprintf("E%d", entry))), "entry %d", entry)
				assert.Equal(t, composedKeys(fmt.Sprintf("%s/allOf/%d", name, entry), "/oneOf", 0, 1),
					unionVariantTargets(t, doc, ir.TypeID(fmt.Sprintf("type/anonymous%s/allOf/%d", name, entry))),
					"the $ref to entry %d", entry)
			}
			assert.Equal(t, composedKeys("/components/schemas/At", "/oneOf", 0, 1), unionVariantTargets(t, doc, componentID("At")),
				"a union written at the position keys at its branch")
			assert.Equal(t, composedKeys("/components/schemas/H/properties/h", "/allOf/-/1/oneOf", 0, 1),
				unionVariantTargets(t, doc, "type/anonymous/components/schemas/H/properties/h"))
		})
	}
}

// TestComposedVariantKey_TheIssuesDocumentCompiles holds the document the
// defect was found on, an array entry writing an allOf of a union and a $ref
// to that entry, to a compile with no error (GitHub #2101).
func TestComposedVariantKey_TheIssuesDocumentCompiles(t *testing.T) {
	t.Parallel()
	for _, reversed := range []bool{false, true} {
		compileComposedKeys(t, "3.1.0", reversed,
			"S: {type: string}",
			"X: {allOf: [{type: array, allOf: [{oneOf: [{$ref: '#/components/schemas/S'}, {type: integer}]}]}]}",
			"R: {$ref: '#/components/schemas/X/allOf/0'}")
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// restatedObj is the referent each row's entry restates, or not.
const restatedObj = `    Obj: {type: object, properties: {a: {type: string}, b: {type: integer}}}
`

// restatedAt compiles entry as the inline entry beside a $ref to Obj, at a
// component and at a property.
func restatedAt(t *testing.T, entry string) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	return restatedAs(t, "{allOf: [{$ref: '#/components/schemas/Obj'}, "+entry+"]}")
}

// restatedAs compiles schema at a component and at a property.
func restatedAs(t *testing.T, schema string) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	return parseFull(t, openapitest.ComponentSpecVer("3.1.0", restatedObj+"    S: "+schema+
		"\n    H: {type: object, properties: {p: "+schema+"}}\n"))
}

// TestRestatedProperties_AnEntryRestatingTheReferentsSaysNothing holds an
// entry whose properties restate those of the $ref beside it, written alike in
// either order, or some of them, alone and beside a readOnly the property
// carries: it says
// nothing on the composition, so the position lowers as its twin without the
// properties does, the Model holding its Base alone at the component and the
// reference at the property, and reports what the twin does
// (docs/compilers/openapi.md#allof-refinement).
func TestRestatedProperties_AnEntryRestatingTheReferentsSaysNothing(t *testing.T) {
	t.Parallel()
	for twinEntry, entries := range map[string][]string{
		"{type: object}": {
			"{type: object, properties: {a: {type: string}, b: {type: integer}}}",
			"{type: object, properties: {b: {type: integer}, a: {type: string}}}",
			"{type: object, properties: {a: {type: string}}}",
		},
		"{type: object, readOnly: true}": {
			"{type: object, readOnly: true, properties: {a: {type: string}, b: {type: integer}}}",
		},
	} {
		equivalent, equivalentDiags := restatedAt(t, twinEntry)
		property := propertyOf(t, equivalent, "H", "p")
		assert.Equal(t, componentID("Obj"), property.Type.Target, "%s: the twin's property is the reference", twinEntry)
		for _, entry := range entries {
			doc, diags := restatedAt(t, entry)
			assert.Empty(t, cmp.Diff(equivalent.Types, doc.Types), "%s (-want +got)", entry)
			assert.Equal(t, equivalentDiags, diags, entry)
		}
	}
}

// TestRestatedProperties_PropertiesBesideTheAllOfSayNothingToo holds the same
// restatement written beside the allOf, in either key order, and on both the
// position and an entry: the keywords beside the allOf are a conjunct as an
// entry is, so each spelling lowers and reports as its twin without the
// properties does.
func TestRestatedProperties_PropertiesBesideTheAllOfSayNothingToo(t *testing.T) {
	t.Parallel()
	const props = "properties: {a: {type: string}, b: {type: integer}}"
	equivalent, equivalentDiags := restatedAs(t, "{allOf: [{$ref: '#/components/schemas/Obj'}], type: object}")
	for _, schema := range []string{
		"{allOf: [{$ref: '#/components/schemas/Obj'}], type: object, " + props + "}",
		"{type: object, " + props + ", allOf: [{$ref: '#/components/schemas/Obj'}]}",
		"{type: object, " + props + ", allOf: [{$ref: '#/components/schemas/Obj'}, {" + props + "}]}",
	} {
		doc, diags := restatedAs(t, schema)
		assert.Empty(t, cmp.Diff(equivalent.Types, doc.Types), "%s (-want +got)", schema)
		assert.Equal(t, equivalentDiags, diags, schema)
	}
}

// TestRestatedProperties_ASchemaNamingItselfKeepsItsProperties holds a schema
// whose allOf names itself, directly or through a wrapper, beside the
// properties it writes: they are what the $ref names, so they restate nothing
// beside it, and the Model composing itself holds them.
func TestRestatedProperties_ASchemaNamingItselfKeepsItsProperties(t *testing.T) {
	t.Parallel()
	for _, allOf := range []string{"[{$ref: '#/components/schemas/A'}]", "[{allOf: [{$ref: '#/components/schemas/A'}]}]"} {
		doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
			"    A: {type: object, properties: {a: {type: string}}, allOf: "+allOf+"}\n"))
		model, ok := typeByName(doc, "A").(*ir.Model)
		require.True(t, ok, "%s: got %T", allOf, typeByName(doc, "A"))
		assert.Len(t, model.Properties, 1, allOf)
	}
}

// TestRestatedProperties_AnEntrySayingMoreComposes holds entries beside the
// $ref whose properties do not restate the referent's: one property of
// another type, one differing by a note, and one the referent lacks, alone or
// beside one it restates. Each says something, so the position composes a
// Model holding the entry's properties beside its Base.
func TestRestatedProperties_AnEntrySayingMoreComposes(t *testing.T) {
	t.Parallel()
	for _, entry := range []string{
		"{type: object, properties: {a: {type: string}, b: {type: string}}}",
		"{type: object, properties: {a: {type: string, description: d}, b: {type: integer}}}",
		"{type: object, properties: {c: {type: string}}}",
		"{type: object, properties: {a: {type: string}, c: {type: string}}}",
	} {
		doc, _ := restatedAt(t, entry)
		for _, name := range []string{"S", "H"} {
			typeDef := typeByName(doc, name)
			if name == "H" {
				typeDef = doc.Types[propertyOf(t, doc, "H", "p").Type.Target]
			}
			model, ok := typeDef.(*ir.Model)
			require.True(t, ok, "%s %s: got %T", entry, name, typeDef)
			require.NotNil(t, model.Base, "%s %s", entry, name)
			assert.Equal(t, componentID("Obj"), model.Base.Target, "%s %s", entry, name)
			assert.NotEmpty(t, model.Properties, "%s %s: the entry's properties are its own", entry, name)
		}
	}
}

// TestRestatedProperties_ACopyInAnotherDocumentRestatesWhereItReadsAlike
// holds an entry restating, as written, the property the schema its $ref names
// declares in another document, in either order of the entries: each read in
// its own document, the copy restates it where the two read alike, its
// references landing on one target, and the position then declares no member
// of its own; it says something where a relative $ref lands on each
// document's own schema, or where the documents read schemas by another
// dialect, and the member is folded there.
func TestRestatedProperties_ACopyInAnotherDocumentRestatesWhereItReadsAlike(t *testing.T) {
	t.Parallel()
	common := "openapi: 3.1.0\ninfo: {title: c, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    X: {type: string, maxLength: 3}\n"
	for name, testCase := range map[string]struct {
		version, declaration string
		restates             bool
	}{
		"no reference":                       {"3.1.0", "{type: string}", true},
		"a reference landing alike":          {"3.1.0", "{$ref: 'common.yaml#/components/schemas/X'}", true},
		"a relative reference landing apart": {"3.1.0", "{$ref: '#/components/schemas/X'}", false},
		"another dialect":                    {"3.0.3", "{type: string}", false},
		"a reference alone, another dialect": {"3.0.3", "{$ref: 'common.yaml#/components/schemas/X'}", true},
	} {
		other := "openapi: " + testCase.version + "\ninfo: {title: o, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n" +
			"    X: {type: integer}\n    S: {type: object, properties: {a: " + testCase.declaration + "}}\n"
		for _, refFirst := range []bool{true, false} {
			entries := []string{"{$ref: 'other.yaml#/components/schemas/S'}", "{type: object, properties: {a: " + testCase.declaration + "}}"}
			if !refFirst {
				entries[0], entries[1] = entries[1], entries[0]
			}
			root := openapitest.ComponentSpecVer("3.1.0", "    X: {type: boolean}\n    M: {allOf: ["+entries[0]+", "+entries[1]+"]}\n")
			doc, diags, _ := compileFiles(t, map[string]string{"other.yaml": other, "common.yaml": common}, root,
				openapi.Options{AllowExternalRefs: true})

			openapitest.RequireNoErrorDiags(t, diags)
			model, isModel := typeByName(doc, "M").(*ir.Model)
			require.True(t, isModel, "%s, $ref first %t", name, refFirst)
			declares := slices.ContainsFunc(model.Properties, func(property ir.Property) bool { return property.WireName == "a" })
			assert.Equal(t, !testCase.restates, declares, "%s, $ref first %t: M declares a member of its own", name, refFirst)
		}
	}
}

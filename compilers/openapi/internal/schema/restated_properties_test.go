// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
	schema := "{allOf: [{$ref: '#/components/schemas/Obj'}, " + entry + "]}"
	return parseFull(t, openapitest.ComponentSpecVer("3.1.0", restatedObj+"    S: "+schema+
		"\n    H: {type: object, properties: {p: "+schema+"}}\n"))
}

// TestRestatedProperties_AnEntryRestatingTheReferentsSaysNothing holds an
// entry whose properties restate those of the $ref beside it, written alike in
// either order, alone and beside a readOnly the property carries: it says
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
		},
		"{type: object, readOnly: true}": {
			"{type: object, readOnly: true, properties: {a: {type: string}, b: {type: integer}}}",
		},
	} {
		twin, twinDiags := restatedAt(t, twinEntry)
		property := propertyOf(t, twin, "H", "p")
		assert.Equal(t, componentID("Obj"), property.Type.Target, "%s: the twin's property is the reference", twinEntry)
		for _, entry := range entries {
			doc, diags := restatedAt(t, entry)
			assert.Empty(t, cmp.Diff(twin.Types, doc.Types), entry)
			assert.Equal(t, twinDiags, diags, entry)
		}
	}
}

// TestRestatedProperties_AnEntrySayingMoreComposes holds entries beside the
// $ref whose properties do not restate the referent's: one property of
// another type, and one differing by a note. Each says something, so the
// position composes a Model holding the entry's properties beside its Base.
func TestRestatedProperties_AnEntrySayingMoreComposes(t *testing.T) {
	t.Parallel()
	for _, entry := range []string{
		"{type: object, properties: {a: {type: string}, b: {type: string}}}",
		"{type: object, properties: {a: {type: string, description: d}, b: {type: integer}}}",
	} {
		doc, _ := restatedAt(t, entry)
		for _, name := range []string{"S", "H"} {
			td := typeByName(doc, name)
			if name == "H" {
				td = doc.Types[propertyOf(t, doc, "H", "p").Type.Target]
			}
			model, ok := td.(*ir.Model)
			require.True(t, ok, "%s %s: got %T", entry, name, td)
			require.NotNil(t, model.Base, "%s %s", entry, name)
			assert.Equal(t, componentID("Obj"), model.Base.Target, "%s %s", entry, name)
			assert.NotEmpty(t, model.Properties, "%s %s: the entry's properties are its own", entry, name)
		}
	}
}

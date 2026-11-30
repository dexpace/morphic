// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// dynamicNullSpec names Name, an anchored schema admitting null, by an
// expanding $dynamicRef and by a $ref, at a property, a parameter and a union
// member.
const dynamicNullSpec = `openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /p:
    get:
      parameters:
        - {name: viaDynamic, in: query, schema: {$dynamicRef: '#nm'}}
        - {name: viaRef, in: query, schema: {$ref: '#nm'}}
      responses: {'200': {description: ok}}
components:
  schemas:
    Name: {$dynamicAnchor: nm, type: [string, 'null'], maxLength: 5}
    O: {type: object, properties: {o: {type: string}}}
    UnionDynamic: {oneOf: [{$ref: '#/components/schemas/O'}, {$dynamicRef: '#nm'}]}
    UnionRef: {oneOf: [{$ref: '#/components/schemas/O'}, {$ref: '#nm'}]}
    Holder:
      type: object
      properties:
        viaDynamic: {$dynamicRef: '#nm'}
        viaRef: {$ref: '#nm'}
`

// TestNullVerdict_AnExpandedDynamicRefReadsItsTargetsNull pins GitHub #1967:
// a $dynamicRef expanding to the one anchor of its document reads the null
// its target admits as a $ref to it does, at a property, a parameter and a
// union member, and so does a $recursiveRef expanding to its resource's root.
func TestNullVerdict_AnExpandedDynamicRefReadsItsTargetsNull(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, dynamicNullSpec)
	openapitest.RequireNoErrorDiags(t, diags)
	name := componentID("Name")
	nullable := ir.TypeRef{Target: name, Nullable: true}

	properties := holderProperties(t, doc)
	assert.Equal(t, nullable, properties["viaRef"].Type)
	assert.Equal(t, properties["viaRef"].Type, properties["viaDynamic"].Type, "at a property")

	operation := openapitest.FirstOperation(t, doc.Services[0])
	viaRef, ok := openapitest.ParamBySource(operation, "viaRef")
	require.True(t, ok)
	viaDynamic, ok := openapitest.ParamBySource(operation, "viaDynamic")
	require.True(t, ok)
	assert.Equal(t, nullable, viaRef.Type)
	assert.Equal(t, viaRef.Type, viaDynamic.Type, "at a parameter")

	unionRef, ok := doc.Types[componentID("UnionRef")].(*ir.Union)
	require.True(t, ok)
	unionDynamic, ok := doc.Types[componentID("UnionDynamic")].(*ir.Union)
	require.True(t, ok)
	require.Len(t, unionRef.Variants, 2)
	require.Len(t, unionDynamic.Variants, 2)
	assert.Equal(t, nullable, unionRef.Variants[1].Type)
	assert.Equal(t, unionRef.Variants[1].Type, unionDynamic.Variants[1].Type, "at a union member")

	recursive, recursiveDiags := parseVerified(t, "openapi: 3.1.0\ninfo: {title: t, version: '1'}\n"+
		"jsonSchemaDialect: 'https://json-schema.org/draft/2019-09/schema'\npaths: {}\ncomponents:\n  schemas:\n"+
		"    Holder: {$id: 'https://example.com/n', $recursiveAnchor: true, type: [object, 'null'], "+
		"properties: {viaRecursive: {$recursiveRef: '#'}, viaRef: {$ref: '#'}}}\n")
	openapitest.RequireNoErrorDiags(t, recursiveDiags)
	recursiveProperties := holderProperties(t, recursive)
	assert.Equal(t, ir.TypeRef{Target: componentID("Holder"), Nullable: true}, recursiveProperties["viaRef"].Type)
	assert.Equal(t, recursiveProperties["viaRef"].Type, recursiveProperties["viaRecursive"].Type, "a $recursiveRef alike")
}

// dialectUnionExt is ext.yaml at version: a union of X and a branch whose
// null rests on `nullable`, which 3.0 adds to the branch's type and 3.1 does
// not define, and V, naming the union from within the document.
func dialectUnionExt(version string) string {
	return "openapi: " + version + "\ninfo: {title: e, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n" +
		"    X: {type: object, properties: {a: {type: string}}}\n" +
		"    U: {oneOf: [{$ref: '#/components/schemas/X'}, {type: object, enum: [null], nullable: true}]}\n" +
		"    V: {type: object, properties: {u: {$ref: '#/components/schemas/U'}}}\n"
}

// dialectUnionRoot is a root at version whose Holder names ext.yaml's U and
// V, in that order or the other.
func dialectUnionRoot(version string, reversed bool) string {
	sites := []string{"        p: {$ref: 'ext.yaml#/components/schemas/U'}\n", "        v: {$ref: 'ext.yaml#/components/schemas/V'}\n"}
	if reversed {
		sites[0], sites[1] = sites[1], sites[0]
	}
	return "openapi: " + version + "\ninfo: {title: r, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n" +
		"    Holder:\n      type: object\n      properties:\n" + strings.Join(sites, "")
}

// dialectUnionNulls compiles root beside ext and returns what the root's
// reference to U, and V's within ext.yaml, say of null.
func dialectUnionNulls(t *testing.T, root, ext string, off bool) [2]refNull {
	t.Helper()
	doc, diags := compileMinors(t, root, ext, openapi.NullableInference{Disabled: off})
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := doc.Types["type/openapi@ext.yaml/components/schemas/V"].(*ir.Model)
	require.True(t, ok, "V lowers to a model")
	return [2]refNull{nullOf(holderProperties(t, doc)["p"].Type), nullOf(openapitest.PropertiesByWire(model.Properties)["u"].Type)}
}

// TestNullVerdict_EachSchemasNullableIsReadInItsOwnDocumentsDialect pins that
// a schema's verdict reads its `nullable` by the dialect of the document
// holding it, never the asking one's, in either order of the sites naming it:
// a 3.0 root naming a 3.1 union reads it as 3.1 does, its null resting on the
// policy, and a 3.1 root naming a 3.0 union reads it as 3.0 does, its null
// declared.
func TestNullVerdict_EachSchemasNullableIsReadInItsOwnDocumentsDialect(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, root, ext string
		on, off         refNull
	}{
		{"a 3.0 root naming a 3.1 schema", "3.0.3", "3.1.0", inferredNull, refNull{}},
		{"a 3.1 root naming a 3.0 schema", "3.1.0", "3.0.3", refNull{Nullable: true}, refNull{Nullable: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, reversed := range []bool{false, true} {
				root := dialectUnionRoot(tc.root, reversed)
				assert.Equal(t, [2]refNull{tc.on, tc.on}, dialectUnionNulls(t, root, dialectUnionExt(tc.ext), false),
					"reversed %t, policy on", reversed)
				assert.Equal(t, [2]refNull{tc.off, tc.off}, dialectUnionNulls(t, root, dialectUnionExt(tc.ext), true),
					"reversed %t, policy off", reversed)
			}
		})
	}
}

// TestNullVerdict_AUsesBitDecides pins GitHub #2090's decision, which changes
// no output: a use of an alias whose Base admits null states its position's
// null alone, so a use excluding the null is the alias at false, in each
// spelling, and the alias's Base keeps what its own schema admits.
func TestNullVerdict_AUsesBitDecides(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.1.0", "3.0.3"} {
		an := "{type: [string, 'null']}"
		if version == "3.0.3" {
			an = "{type: string, nullable: true}"
		}
		doc, diags := parseVerified(t, openapitest.ComponentSpecVer(version, "    AN: "+an+"\n    ZS: {type: string}\n"+
			"    Holder:\n      type: object\n      properties:\n"+
			"        an: {$ref: '#/components/schemas/AN'}\n"+
			"        refinl: {allOf: [{$ref: '#/components/schemas/AN'}, {type: string}]}\n"+
			"        both: {allOf: [{$ref: '#/components/schemas/AN'}, {$ref: '#/components/schemas/ZS'}]}\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		alias, ok := doc.Types[componentID("AN")].(*ir.Scalar)
		require.True(t, ok, version)
		require.NotNil(t, alias.Base, version)
		assert.True(t, alias.Base.Nullable, "%s: the alias's Base is what its own schema admits", version)
		properties := holderProperties(t, doc)
		assert.Equal(t, ir.TypeRef{Target: componentID("AN"), Nullable: true}, properties["an"].Type, version)
		assert.Equal(t, ir.TypeRef{Target: componentID("AN")}, properties["refinl"].Type, version)
		assert.Equal(t, ir.TypeRef{Target: componentID("AN")}, properties["both"].Type, version)
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestAliasDryRun_APrincipalsDiscriminatorKeysRemain holds the alias set up
// for an inline principal's position to what the position keeps on it of the
// principal's discriminator: an extension it keeps makes the alias remain
// though the discriminator whole cannot be kept, and one no JSON value holds is
// reported once where no alias remains, at items and at a component.
func TestAliasDryRun_APrincipalsDiscriminatorKeysRemain(t *testing.T) {
	t.Parallel()
	const principal = "{allOf: [{type: string, discriminator: {propertyName: k, %s}}]}"
	kept := openapitest.ComponentSpecVer("3.1.0", "    S: {type: array, items: {allOf: [{type: string, "+
		"discriminator: {propertyName: k, x-k: 1, mapping: {a: .nan}}}]}}\n")
	doc, _ := parseFull(t, kept)
	alias, hoisted := doc.Types["type/anonymous/components/schemas/S/items"]
	if assert.True(t, hoisted, "the extension kept makes the alias remain") {
		assert.Contains(t, alias.Common().Unmodeled, "openapi:discriminator/x-k")
	}

	for name, at := range map[string]string{
		"items":     "    S: {type: array, items: " + principal + "}\n",
		"component": "    S: " + principal + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := openapitest.ComponentSpecVer("3.1.0", fmt.Sprintf(at, "x-k: .nan"))
			_, diags := parseFull(t, src)
			var warnings int
			for _, diagnostic := range diags {
				if diagnostic.Code == diag.DegradedConstruct && strings.HasPrefix(diagnostic.Message, `extension "x-k" could not be serialized: `) {
					warnings++
				}
			}
			assert.Equal(t, 1, warnings, "the extension no JSON value holds is reported once")
		})
	}
}

// TestAliasDryRun_AUseHomeOverAnObjectIsAModel holds the home a use of an
// object hoists, where nothing beside its reference is read but a keyword a
// node keeps, to the Model composing the object, built once and holding it.
func TestAliasDryRun_AUseHomeOverAnObjectIsAModel(t *testing.T) {
	t.Parallel()
	src := openapitest.ComponentSpecVer("3.1.0", "    T: {type: object, properties: {t: {type: string}}}\n"+
		"    S: {type: array, items: {allOf: [{$ref: '#/components/schemas/T'}], unknownWord: null}}\n")
	doc, _ := parseFull(t, src)
	home, hoisted := doc.Types["type/anonymous/components/schemas/S/items"]
	require.True(t, hoisted, "the kept keyword needs a home")
	model, isModel := home.(*ir.Model)
	require.True(t, isModel, "no Scalar sits over a model")
	require.NotNil(t, model.Base)
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/T"), model.Base.Target)
	assert.Contains(t, model.Unmodeled, "openapi:unknownWord")
}

// TestAliasDryRun_ARevisitReportsNothingTwice holds a response's schema, which
// each operation using the response lowers, to one alias and one report of
// the keyword it keeps unread, under an inline principal or not.
func TestAliasDryRun_ARevisitReportsNothingTwice(t *testing.T) {
	t.Parallel()
	const operation = "    get:\n      responses: {'200': {$ref: '#/components/responses/R'}}\n"
	for name, schema := range map[string]string{
		"its own position":    "{type: string, required: [a]}",
		"an inline principal": "{allOf: [{type: string, required: [a]}]}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "openapi: 3.1.0\ninfo: {title: T, version: '1'}\npaths:\n  /a:\n" + operation + "  /b:\n" + operation +
				"components:\n  responses:\n    R:\n      description: r\n      content: {text/plain: {schema: " + schema + "}}\n"
			doc, diags := parseFull(t, src)
			alias, hoisted := doc.Types["type/anonymous/components/responses/R/content/text~1plain/schema"]
			require.True(t, hoisted)
			assert.Contains(t, alias.Common().Unmodeled, "openapi:required")
			var reports int
			for _, diagnostic := range diags {
				if diagnostic.Code == diag.DegradedConstruct && strings.Contains(diagnostic.Message, "no home for required") {
					reports++
				}
			}
			assert.Equal(t, 1, reports)
		})
	}
}

// TestAliasDryRun_ADynamicReferenceOverAnObjectComposesIt holds the home an
// expanded dynamic reference to an object hoists, at a position no carrier
// holds and at a component, to the Model composing that object, as a $ref
// there makes, never a Scalar over it; one holding nothing hoists none.
func TestAliasDryRun_ADynamicReferenceOverAnObjectComposesIt(t *testing.T) {
	t.Parallel()
	src := openapitest.ComponentSpecVer("3.1.0", "    T: {$dynamicAnchor: t, type: object, properties: {a: {type: string}}}\n"+
		"    S: {type: array, items: {$dynamicRef: '#t', description: d}}\n"+
		"    E: {type: array, items: {$dynamicRef: '#t', example: .nan}}\n"+
		"    C: {$dynamicRef: '#t', description: c}\n")
	doc, _ := parseFull(t, src)
	for _, id := range []ir.TypeID{"type/anonymous/components/schemas/S/items", "type/openapi/components/schemas/C"} {
		model, isModel := doc.Types[id].(*ir.Model)
		if assert.True(t, isModel, "%s: no Scalar sits over a model", id) {
			require.NotNil(t, model.Base, id)
			assert.Equal(t, ir.TypeID("type/openapi/components/schemas/T"), model.Base.Target, id)
			assert.NotEmpty(t, model.Docs.Description, id)
		}
	}
	assert.NotContains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/E/items"), "a home holding nothing is hoisted nowhere")
}

// TestAliasDryRun_ADynamicReferenceComposesAsItsRefTwin holds an expanded
// dynamic reference to an object, beside each keyword a Model homes (a
// discriminator, unevaluatedProperties, notes and bounds) or one it keeps, to
// its $ref twin, at items and at a component: the two compile to the same
// types and the same findings but the expansion's own report.
func TestAliasDryRun_ADynamicReferenceComposesAsItsRefTwin(t *testing.T) {
	t.Parallel()
	const head = "    T: {$dynamicAnchor: t, type: object, properties: {a: {type: string}}}\n"
	for _, beside := range []string{
		"discriminator: {propertyName: a}", "unevaluatedProperties: false", "unevaluatedProperties: {type: string}",
		"description: d", "title: X", "deprecated: true", "examples: [{a: b}]", "xml: {name: n}",
		"externalDocs: {url: 'https://example.com'}", "minProperties: 1", "maxProperties: 3", "format: uuid",
	} {
		t.Run(beside, func(t *testing.T) {
			t.Parallel()
			document := func(reference string) string {
				use := "{" + reference + ", " + beside + "}"
				return openapitest.ComponentSpecVer("3.1.0", head+"    S: {type: array, items: "+use+"}\n    C: "+use+"\n")
			}
			dynamicDoc, dynamicDiags := parseFull(t, document("$dynamicRef: '#t'"))
			refDoc, refDiags := parseFull(t, document("$ref: '#/components/schemas/T'"))
			assert.Empty(t, cmp.Diff(refDoc.Types, dynamicDoc.Types), "the expansion composes as the $ref does (-want +got)")
			withoutExpansion := slices.DeleteFunc(slices.Clone(dynamicDiags), func(diagnostic ir.Diagnostic) bool {
				return diagnostic.Code == diag.DynamicRefExpanded
			})
			assert.Empty(t, cmp.Diff(reported(refDiags), reported(withoutExpansion)), "and reports alike (-want +got)")
		})
	}
}

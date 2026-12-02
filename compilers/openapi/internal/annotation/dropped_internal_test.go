// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ynode"
	"github.com/dexpace/morphic/ir"
)

// TestRenderDroppingExtensions_LeavesOutOnlyAnExtensionNoJSONHolds holds a
// construct kept whole to its rendering with each vendor extension whose value
// no JSON holds left out, at any depth, and that extension's pointer from the
// construct noted, an extension JSON holds and every other key kept.
func TestRenderDroppingExtensions_LeavesOutOnlyAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	node := ynode.Map(
		ynode.Scalar("b"), ynode.Scalar("1"),
		ynode.Scalar("x-bad"), nanNode(),
		ynode.Scalar("n"), ynode.Map(ynode.Scalar("x-deep"), nanNode(), ynode.Scalar("k"), ynode.Scalar("v")),
		ynode.Scalar("x-ok"), ynode.Scalar("2"),
	)
	raw, dropped, err := RenderDroppingExtensions(node)
	require.NoError(t, err)
	assert.JSONEq(t, `{"b":1,"n":{"k":"v"},"x-ok":2}`, string(raw))
	assert.Equal(t, []jsontext.Pointer{"/n/x-deep", "/x-bad"}, dropped)

	only, dropped, err := RenderDroppingExtensions(ynode.Map(ynode.Scalar("x-bad"), nanNode()))
	require.NoError(t, err)
	assert.Equal(t, "{}", string(only), "an object of nothing else is empty")
	assert.Equal(t, []jsontext.Pointer{"/x-bad"}, dropped)
}

// nanNode is a YAML float no JSON holds.
func nanNode() *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: ".nan"} }

// TestRenderDroppingExtensions_RefusesAnExtensionNameNoJSONHolds holds an
// extension whose value converts but whose name is no UTF-8 to a refusal of
// the whole construct, naming the key.
func TestRenderDroppingExtensions_RefusesAnExtensionNameNoJSONHolds(t *testing.T) {
	t.Parallel()
	raw, dropped, err := RenderDroppingExtensions(ynode.Map(ynode.Scalar("x-\xff"), ynode.Scalar("1")))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "mapping key")
	assert.Nil(t, raw)
	assert.Nil(t, dropped)
}

// TestExtensionDroppedDiag_IsTheExtensionReadersWarningAtItsObject holds the
// report of an extension left out to the extension reader's own: a warning at
// the object holding it, naming the extension.
func TestExtensionDroppedDiag_IsTheExtensionReadersWarningAtItsObject(t *testing.T) {
	t.Parallel()
	got := ExtensionDroppedDiag(ir.Provenance{Source: 2, Pointer: "/components/schemas/S/x-t"})
	assert.Equal(t, ir.SeverityWarning, got.Severity)
	assert.Equal(t, diag.DegradedConstruct, got.Code)
	assert.Equal(t, ir.Provenance{Source: 2, Pointer: "/components/schemas/S"}, got.Provenance)
	assert.Equal(t, `extension "x-t" could not be serialized`, got.Message)
}

// TestPreserveNodeInto_KeepsAConstructLessAnExtensionNoJSONHolds holds a
// construct written with an extension no JSON holds to being kept without it,
// the extension reported where it is written.
func TestPreserveNodeInto_KeepsAConstructLessAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	unmodeled := ir.Unmodeled{}
	prov := ir.Provenance{Pointer: "/components/schemas/S/not"}
	kept, diags := PreserveNodeInto(&unmodeled, "openapi:not", ynode.Map(ynode.Scalar("type"), ynode.Scalar("string"),
		ynode.Scalar("x-bad"), nanNode()), ir.ReasonValidationOnly, prov)
	assert.True(t, kept)
	assert.JSONEq(t, `{"type":"string"}`, string(unmodeled["openapi:not"].Value))
	require.Len(t, diags, 1)
	assert.Equal(t, ExtensionDroppedDiag(ir.Provenance{Pointer: "/components/schemas/S/not/x-bad"}), diags[0])
}

// TestPreserveSchemaKeyword_LeavesOutAnExtensionNoJSONHolds holds an extension
// keyword whose value no JSON holds to being kept nowhere, with the extension
// reader's warning, while one JSON holds is kept; ExtensionNoJSONHolds tells
// the two apart, and holds no other keyword to be such an extension.
func TestPreserveSchemaKeyword_LeavesOutAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	schema := standaloneSchema(schemaFromYAML(t, "type: string\nx-bad: .nan\nx-ok: 1\nminLength: 1\n"))
	unmodeled := ir.Unmodeled{}
	kept, diags := PreserveSchemaKeyword(&unmodeled, schema, "x-bad", ir.ReasonVendorExtension, "/S", sourced(0))
	assert.False(t, kept)
	assert.Empty(t, unmodeled)
	assert.Equal(t, []ir.Diagnostic{ExtensionDroppedDiag(ir.Provenance{Pointer: "/S/x-bad"})}, diags)

	assert.True(t, ExtensionNoJSONHolds(schema, "x-bad"))
	for _, keyword := range []string{"x-ok", "minLength", "x-absent"} {
		assert.False(t, ExtensionNoJSONHolds(schema, keyword), keyword)
	}
}

// TestValidationOnlyOf_KeepsWhatTheResidueNames holds what an entry's
// validation-only keywords keep to those its residue names: an entry several
// keywords combine into where it holds one of them, each with its report, and
// none of another, whose report goes with it. An extension no JSON holds
// inside a kept keyword is left out with its own warning.
func TestValidationOnlyOf_KeepsWhatTheResidueNames(t *testing.T) {
	t.Parallel()
	schema := standaloneSchema(schemaFromYAML(t, "type: array\nnot: {type: string}\nif: {minItems: 1}\nthen: {maxItems: 3}\n"+
		"contains: {type: string, x-t: .nan}\nminContains: 1\nunevaluatedItems: false\n"))
	kept, unpreserved, diagsReports := ValidationOnlyOf(schema, []string{"not", "minContains", "unevaluatedItems"}, "/S", sourced(0), Dialect{})
	diags := diagsReports.Diagnostics()

	assert.Equal(t, map[string]string{
		"openapi:not":         `{"type":"string"}`,
		"openapi:contains":    `{"contains":{"type":"string"},"minContains":1}`,
		"openapi:unevaluated": `{"unevaluatedItems":false}`,
	}, stringsOfKept(kept))
	assert.Empty(t, unpreserved)
	var notes []string
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.ValidationOnlyKeyword {
			notes = append(notes, diagnostic.Message)
		}
	}
	assert.ElementsMatch(t, []string{validationOnlyMessage("not"), validationOnlyMessage("contains"), validationOnlyMessage("unevaluated")}, notes,
		"the note of if/then/else goes with its entry")
	assert.Contains(t, diags, ExtensionDroppedDiag(ir.Provenance{Pointer: "/S/contains/x-t"}))
}

// stringsOfKept is kept with each entry's value as a string.
func stringsOfKept(kept ir.Unmodeled) map[string]string {
	out := make(map[string]string, len(kept))
	for key, entry := range kept {
		out[key] = string(entry.Value)
	}
	return out
}

// TestValidationOnlyKeywordsOf_NamesTheKeywordsAnEntryCombines holds each
// validation-only entry key to the keywords it holds, and an allOf entry kept
// whole to none.
func TestValidationOnlyKeywordsOf_NamesTheKeywordsAnEntryCombines(t *testing.T) {
	t.Parallel()
	for key, want := range map[string][]string{
		"openapi:if-then-else": {"if", "then", "else"},
		"openapi:contains":     {"contains", "minContains", "maxContains"},
		"openapi:unevaluated":  {"unevaluatedProperties", "unevaluatedItems"},
		"openapi:not":          {"not"},
		"openapi:allOf/1":      nil,
	} {
		assert.Equal(t, want, ValidationOnlyKeywordsOf(key), key)
	}
}

// TestEntryKeyword_NamesTheKeywordAKeyIsKeptFor holds the one reader of an
// Unmodeled key to the schema keyword its entry is kept for: its own key's,
// past an allOf entry's path, and the keyword a sub-object's key is written
// under, unescaped; and to none for an entry kept whole or another reader's key.
func TestEntryKeyword_NamesTheKeywordAKeyIsKeptFor(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]string{
		"openapi:not":                     "not",
		"openapi:if-then-else":            "if-then-else",
		"openapi:allOf/0/maxLength":       "maxLength",
		"openapi:allOf/1/allOf/0/minimum": "minimum",
		"openapi:discriminator/x-k":       "discriminator",
		"openapi:$ref/1":                  "$ref",
		"openapi:a~1b":                    "a/b",
		"openapi:allOf/x":                 "allOf",
		"openapi:allOf":                   "allOf",
		"openapi:allOf/1":                 "",
		"openapi:allOf/0/allOf/2":         "",
		"openapi:":                        "",
		"vendor:not":                      "",
	} {
		got, named := EntryKeyword(key)
		assert.Equal(t, want, got, key)
		assert.Equal(t, want != "", named, key)
	}
}

// TestRead_AFlattenedEntryReadsAsAConjunctOfItsOwn holds what Read takes of an
// inline entry folded into the position: its validation-only keywords kept
// apart as its own voice at its pointer, its xml and examples where the
// position writes none, and what it could not keep among the position's.
func TestRead_AFlattenedEntryReadsAsAConjunctOfItsOwn(t *testing.T) {
	t.Parallel()
	node := standaloneSchema(schemaFromYAML(t, "description: D\n"))
	entry := standaloneSchema(schemaFromYAML(t, "xml: {name: Q}\nexample: 3\nnot: {type: string}\nif: {const: .nan}\nthen: {minLength: 1}\n"))
	got, diagsReports := Read(SchemaPositionAnnotationSources{
		Kind: Declaration, Node: node,
		FlattenedAllOfEntries: []FlattenedAllOfEntry{{Node: entry, At: "/components/schemas/S/allOf/0"}},
	}, "/components/schemas/S", sourced(0))
	diags := diagsReports.Diagnostics()

	assert.Equal(t, "D", got.Docs.Description)
	require.NotNil(t, got.XML, "the entry's xml where the position writes none")
	assert.Equal(t, "Q", got.XML.Name)
	assert.Len(t, got.Examples, 1, "the entry's example where the position writes none")
	require.Len(t, got.FlattenedEntries, 1)
	assert.Equal(t, jsontext.Pointer("/components/schemas/S/allOf/0"), got.FlattenedEntries[0].At)
	assert.Contains(t, got.FlattenedEntries[0].Unmodeled, "openapi:not", "the entry keeps its own")
	assert.NotContains(t, got.Unmodeled, "openapi:not", "apart from what the position keeps")
	assert.NotEmpty(t, got.Unpreserved, "what the entry could not keep stands with the position's")
	assert.Empty(t, diags)
}

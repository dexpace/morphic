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

// nanNode is a YAML float no JSON holds.
func nanNode() *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: ".nan"} }

// nanCause is the exact raw conversion cause for nanNode.
func nanCause(t *testing.T) string {
	t.Helper()
	_, err := rawFromNode(nanNode())
	require.Error(t, err)
	return err.Error()
}

// TestRenderDroppingExtensions_LeavesOutOnlyAnExtensionNoJSONHolds holds a
// construct kept whole to its rendering with each vendor extension on an
// extensible object whose value no JSON holds left out, with its pointer and
// conversion cause noted, while valid extensions and non-extension keys stay.
func TestRenderDroppingExtensions_LeavesOutOnlyAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	cause := nanCause(t)
	node := ynode.Map(
		ynode.Scalar("type"), ynode.Scalar("object"),
		ynode.Scalar("x-bad"), nanNode(),
		ynode.Scalar("not"), ynode.Map(ynode.Scalar("x-deep"), nanNode(), ynode.Scalar("type"), ynode.Scalar("string")),
		ynode.Scalar("x-ok"), ynode.Scalar("2"),
	)
	raw, dropped, err := RenderDroppingExtensions(node)
	require.NoError(t, err)
	assert.JSONEq(t, `{"not":{"type":"string"},"type":"object","x-ok":2}`, string(raw))
	assert.Equal(t, []DroppedExtension{
		{Pointer: "/not/x-deep", Cause: cause},
		{Pointer: "/x-bad", Cause: cause},
	}, dropped)

	only, dropped, err := RenderDroppingExtensions(ynode.Map(ynode.Scalar("x-bad"), nanNode()))
	require.NoError(t, err)
	assert.Equal(t, "{}", string(only), "an object of nothing else is empty")
	assert.Equal(t, []DroppedExtension{{Pointer: "/x-bad", Cause: cause}}, dropped)

	rawNil, droppedNil, err := RenderDroppingExtensions(nil)
	require.NoError(t, err)
	assert.Nil(t, rawNil)
	assert.Nil(t, droppedNil)
}

// TestRenderDroppingExtensions_NeverDropsInsideExtensionsOrNonExtensibleMaps
// verifies that x-* keys inside an extension value or inside non-extensible
// schema/OpenAPI objects (mapping, properties, patternProperties, default,
// const, enum, examples, dependentRequired, required, unknown keys) are never
// dropped as vendor extensions, and that when an outer x-* fails, no inner drop
// record leaks.
func TestRenderDroppingExtensions_NeverDropsInsideExtensionsOrNonExtensibleMaps(t *testing.T) {
	t.Parallel()
	cause := nanCause(t)

	t.Run("outer x-* containing inner x-* and bad drops only outer", func(t *testing.T) {
		t.Parallel()
		node := ynode.Map(
			ynode.Scalar("type"), ynode.Scalar("string"),
			ynode.Scalar("x-outer"), ynode.Map(
				ynode.Scalar("x-aaa"), nanNode(),
				ynode.Scalar("bad"), nanNode(),
			),
		)
		raw, dropped, err := RenderDroppingExtensions(node)
		require.NoError(t, err)
		assert.JSONEq(t, `{"type":"string"}`, string(raw))
		assert.Equal(t, []DroppedExtension{{Pointer: "/x-outer", Cause: cause}}, dropped)
	})

	t.Run("outer x-* containing only inner x-* and ok drops outer whole", func(t *testing.T) {
		t.Parallel()
		node := ynode.Map(
			ynode.Scalar("type"), ynode.Scalar("string"),
			ynode.Scalar("x-outer"), ynode.Map(
				ynode.Scalar("x-inner"), nanNode(),
				ynode.Scalar("ok"), ynode.Scalar("1"),
			),
		)
		raw, dropped, err := RenderDroppingExtensions(node)
		require.NoError(t, err)
		assert.JSONEq(t, `{"type":"string"}`, string(raw))
		assert.Equal(t, []DroppedExtension{{Pointer: "/x-outer", Cause: cause}}, dropped)
	})

	t.Run("properties drops only inside child schema not x-* property name", func(t *testing.T) {
		t.Parallel()
		good := ynode.Map(
			ynode.Scalar("properties"), ynode.Map(
				ynode.Scalar("x-id"), ynode.Map(
					ynode.Scalar("type"), ynode.Scalar("string"),
					ynode.Scalar("x-bad"), nanNode(),
				),
			),
		)
		raw, dropped, err := RenderDroppingExtensions(good)
		require.NoError(t, err)
		assert.JSONEq(t, `{"properties":{"x-id":{"type":"string"}}}`, string(raw))
		assert.Equal(t, []DroppedExtension{{Pointer: "/properties/x-id/x-bad", Cause: cause}}, dropped)

		bad := ynode.Map(ynode.Scalar("properties"), ynode.Map(ynode.Scalar("x-id"), nanNode()))
		_, _, err = RenderDroppingExtensions(bad)
		require.Error(t, err, "x-id is a property name, not an extension")
	})

	for name, node := range map[string]*yaml.Node{
		"discriminator mapping": ynode.Map(
			ynode.Scalar("discriminator"), ynode.Map(
				ynode.Scalar("propertyName"), ynode.Scalar("k"),
				ynode.Scalar("mapping"), ynode.Map(ynode.Scalar("x-kind"), nanNode()),
			),
		),
		"default":           ynode.Map(ynode.Scalar("default"), ynode.Map(ynode.Scalar("x-a"), nanNode())),
		"const":             ynode.Map(ynode.Scalar("const"), ynode.Map(ynode.Scalar("x-a"), nanNode())),
		"enum":              ynode.Map(ynode.Scalar("enum"), ynode.Seq(ynode.Map(ynode.Scalar("x-a"), nanNode()))),
		"schema examples":   ynode.Map(ynode.Scalar("examples"), ynode.Seq(ynode.Map(ynode.Scalar("x-a"), nanNode()))),
		"dependentRequired": ynode.Map(ynode.Scalar("dependentRequired"), ynode.Map(ynode.Scalar("x-a"), ynode.Seq(nanNode()))),
		"patternProperties": ynode.Map(ynode.Scalar("patternProperties"), ynode.Map(ynode.Scalar("x-p"), nanNode())),
		"required":          ynode.Map(ynode.Scalar("required"), ynode.Seq(nanNode())),
		"link parameters":   ynode.Map(ynode.Scalar("parameters"), ynode.Map(ynode.Scalar("x-p"), nanNode())),
		"unknown keyword":   ynode.Map(ynode.Scalar("customKey"), ynode.Map(ynode.Scalar("x-a"), nanNode())),
		"seq in map slot":   ynode.Map(ynode.Scalar("properties"), ynode.Seq(ynode.Map(ynode.Scalar("x-a"), nanNode()))),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			raw, dropped, err := RenderDroppingExtensions(node)
			require.Error(t, err, name)
			assert.Nil(t, raw)
			assert.Nil(t, dropped)
		})
	}
}

// TestRenderDroppingExtensions_OpenAPIExtensibleContainers covers OpenAPI
// maps and sequences whose entries are extensible: responses, callbacks,
// operation parameters (sequence), and parameter examples (mapping).
func TestRenderDroppingExtensions_OpenAPIExtensibleContainers(t *testing.T) {
	t.Parallel()
	cause := nanCause(t)
	node := ynode.Map(
		ynode.Scalar("responses"), ynode.Map(
			ynode.Scalar("x-resp-ext"), nanNode(),
			ynode.Scalar("200"), ynode.Map(ynode.Scalar("description"), ynode.Scalar("ok"), ynode.Scalar("x-r"), nanNode()),
		),
		ynode.Scalar("callbacks"), ynode.Map(
			ynode.Scalar("onEvent"), ynode.Map(
				ynode.Scalar("x-cb-ext"), nanNode(),
				ynode.Scalar("{$url}"), ynode.Map(ynode.Scalar("x-pi"), nanNode()),
			),
		),
		ynode.Scalar("parameters"), ynode.Seq(
			ynode.Map(
				ynode.Scalar("name"), ynode.Scalar("q"),
				ynode.Scalar("x-p"), nanNode(),
				ynode.Scalar("examples"), ynode.Map(
					ynode.Scalar("x-ex"), ynode.Map(ynode.Scalar("summary"), ynode.Scalar("s"), ynode.Scalar("x-e"), nanNode()),
				),
			),
		),
	)
	raw, dropped, err := RenderDroppingExtensions(node)
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"callbacks":{"onEvent":{"{$url}":{}}},
		"parameters":[{"examples":{"x-ex":{"summary":"s"}},"name":"q"}],
		"responses":{"200":{"description":"ok"}}
	}`, string(raw))
	assert.Equal(t, []DroppedExtension{
		{Pointer: "/callbacks/onEvent/x-cb-ext", Cause: cause},
		{Pointer: "/callbacks/onEvent/{$url}/x-pi", Cause: cause},
		{Pointer: "/parameters/0/examples/x-ex/x-e", Cause: cause},
		{Pointer: "/parameters/0/x-p", Cause: cause},
		{Pointer: "/responses/200/x-r", Cause: cause},
		{Pointer: "/responses/x-resp-ext", Cause: cause},
	}, dropped)
}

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
// the object holding it, naming the extension and its conversion cause.
func TestExtensionDroppedDiag_IsTheExtensionReadersWarningAtItsObject(t *testing.T) {
	t.Parallel()
	cause := nanCause(t)
	got := ExtensionDroppedDiag(ir.Provenance{Source: 2, Pointer: "/components/schemas/S/x-t"}, cause)
	assert.Equal(t, ir.SeverityWarning, got.Severity)
	assert.Equal(t, diag.DegradedConstruct, got.Code)
	assert.Equal(t, ir.Provenance{Source: 2, Pointer: "/components/schemas/S"}, got.Provenance)
	assert.Equal(t, `extension "x-t" could not be serialized: `+cause, got.Message)

	bare := ExtensionDroppedDiag(ir.Provenance{Source: 2, Pointer: "/components/schemas/S/x-t"}, "")
	assert.Equal(t, `extension "x-t" could not be serialized`, bare.Message)
}

// TestKeepNodeInto_KeepsAConstructLessAnExtensionNoJSONHolds holds a
// construct written with an extension no JSON holds to being kept without it,
// the extension reported where it is written with its conversion cause.
func TestKeepNodeInto_KeepsAConstructLessAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	cause := nanCause(t)
	unmodeled := ir.Unmodeled{}
	prov := ir.Provenance{Pointer: "/components/schemas/S/not"}
	kept, diags := KeepNodeInto(&unmodeled, "openapi:not", ynode.Map(ynode.Scalar("type"), ynode.Scalar("string"),
		ynode.Scalar("x-bad"), nanNode()), ir.ReasonValidationOnly, prov)
	assert.True(t, kept)
	assert.JSONEq(t, `{"type":"string"}`, string(unmodeled["openapi:not"].Value))
	require.Len(t, diags, 1)
	assert.Equal(t, ExtensionDroppedDiag(ir.Provenance{Pointer: "/components/schemas/S/not/x-bad"}, cause), diags[0])
}

// TestKeepSchemaKeyword_LeavesOutAnExtensionNoJSONHolds holds an extension
// keyword whose value no JSON holds to being kept nowhere, with the extension
// reader's warning and cause, while one JSON holds is kept; ExtensionDropCause
// tells the two apart, and holds no other keyword to be such an extension.
func TestKeepSchemaKeyword_LeavesOutAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	cause := nanCause(t)
	schema := standaloneSchema(schemaFromYAML(t, "type: string\nx-bad: .nan\nx-ok: 1\nminLength: 1\n"))
	unmodeled := ir.Unmodeled{}
	kept, diags := KeepSchemaKeyword(&unmodeled, schema, "x-bad", ir.ReasonVendorExtension, "/S", sourced(0))
	assert.False(t, kept)
	assert.Empty(t, unmodeled)
	assert.Equal(t, []ir.Diagnostic{ExtensionDroppedDiag(ir.Provenance{Pointer: "/S/x-bad"}, cause)}, diags)

	gotCause, dropped := ExtensionDropCause(schema, "x-bad")
	assert.True(t, dropped)
	assert.Equal(t, cause, gotCause)
	for _, keyword := range []string{"x-ok", "minLength", "x-absent"} {
		noCause, notDropped := ExtensionDropCause(schema, keyword)
		assert.False(t, notDropped, keyword)
		assert.Empty(t, noCause, keyword)
	}
}

// TestUnknownAndUndefinedKeywordsIn_ScopeExtensionDrops holds dialect-defined
// unmodeled schema keywords (such as draft additionalItems) to dropping only
// nested extensions on extensible schema objects, while unrecognized schema
// keywords (such as foo) refuse nested unconvertible values whole.
func TestUnknownAndUndefinedKeywordsIn_ScopeExtensionDrops(t *testing.T) {
	t.Parallel()
	cause := nanCause(t)
	undefSchema := standaloneSchema(schemaFromYAML(t, "additionalItems: {type: string, x-bad: .nan}\n"))
	undefUnmodeled := ir.Unmodeled{}
	undefReports := UndefinedKeywordsIn(&undefUnmodeled, undefSchema, []string{"additionalItems"}, "/S", sourced(0))
	assert.JSONEq(t, `{"type":"string"}`, string(undefUnmodeled["openapi:additionalItems"].Value))
	assert.Contains(t, undefReports.Diagnostics(), ExtensionDroppedDiag(ir.Provenance{Pointer: "/S/additionalItems/x-bad"}, cause))

	fooSchema := standaloneSchema(schemaFromYAML(t, "foo: {a: 1, x-bad: .nan}\n"))
	fooUnmodeled := ir.Unmodeled{}
	fooUnpreserved, fooReports := UnknownKeywordsIn(&fooUnmodeled, fooSchema, "/S", sourced(0))
	assert.Equal(t, []ir.Provenance{{Pointer: "/S/foo"}}, fooUnpreserved)
	assert.Empty(t, fooUnmodeled)
	fooDiags := fooReports.Diagnostics()
	require.Len(t, fooDiags, 1)
	assert.Equal(t, diag.UnpreservableConstruct, fooDiags[0].Code)
}

// TestValidationOnlyOf_KeepsOnlyTheKeywordsNamed holds what an entry's
// validation-only keywords keep to those the kept keywords name: an entry
// several keywords combine into where it holds one of them, each with its
// report, and none of another, whose report goes with it. An extension no JSON
// holds inside a kept keyword is left out with its own warning and cause.
func TestValidationOnlyOf_KeepsOnlyTheKeywordsNamed(t *testing.T) {
	t.Parallel()
	cause := nanCause(t)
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
	assert.Contains(t, diags, ExtensionDroppedDiag(ir.Provenance{Pointer: "/S/contains/x-t"}, cause))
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
		"openapi:allOf/01/maxLength":      "allOf",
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
// inline entry flattened into the position: its validation-only keywords kept
// apart as its own conjunct at its pointer, its xml and examples where the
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
	assert.NotEmpty(t, got.Unkept, "what the entry could not keep is held with the position's")
	assert.Empty(t, diags)
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// d4 is a dialect a $schema names in these tests.
const d4 = "'http://json-schema.org/draft-04/schema#'"

// rootsOf returns where each dialect root of table is, and the URI it names.
func rootsOf(table *reftable.ReferenceTargetTable) map[reftable.DocumentPointer]string {
	out := map[reftable.DocumentPointer]string{}
	for _, dialectRoot := range dialectRoots(table) {
		out[dialectRoot.At] = dialectRoot.URI
	}
	return out
}

// dialectRoots returns the dialect roots of every document table read.
func dialectRoots(table *reftable.ReferenceTargetTable) []reftable.DialectRoot {
	out := make([]reftable.DialectRoot, 0, table.DocumentCount())
	for id := range reftable.DocID(table.DocumentCount()) {
		out = append(out, table.Document(id).Dialects...)
	}
	return out
}

// TestDialectRoots_ASchemaNoOtherHoldsNamesItsDialect pins which `$schema` is a
// root's: one a Schema Object no other holds writes, at a component, a
// parameter or a media type alike, and not one a subschema writes, nor a
// value an example holds, nor a property that happens to be named `$schema`.
// Each root's node is the schema's own.
func TestDialectRoots_ASchemaNoOtherHoldsNamesItsDialect(t *testing.T) {
	t.Parallel()
	table := bound(t, "openapi: 3.1.0\ninfo: {title: t, version: '1'}\n"+
		"paths:\n  /p:\n    get:\n      parameters:\n        - {name: q, in: query, schema: {$schema: "+d4+"}}\n"+
		"      responses:\n        '200':\n          description: ok\n          content:\n"+
		"            application/json: {schema: {$schema: "+d4+"}}\n"+
		"components:\n  schemas:\n"+
		"    A: {$schema: "+d4+", properties: {a: {$schema: 'https://example.com/inner'}}}\n"+
		"    B: {example: {$schema: 'https://example.com/example'}}\n"+
		"    C: {properties: {$schema: {type: string}}}\n"+
		"    D: {$schema: null}\n", self)
	d := "http://json-schema.org/draft-04/schema#"
	assert.Equal(t, map[reftable.DocumentPointer]string{
		documentPointerAt("/components/schemas/A"):                                         d,
		documentPointerAt("/paths/~1p/get/parameters/0/schema"):                            d,
		documentPointerAt("/paths/~1p/get/responses/200/content/application~1json/schema"): d,
	}, rootsOf(table))
	for _, dialectRoot := range dialectRoots(table) {
		require.NotNil(t, dialectRoot.Node, dialectRoot.At.Pointer)
		assert.Equal(t, "$schema", dialectRoot.Node.Content[0].Value, "%s is the schema's node", dialectRoot.At.Pointer)
	}
}

// TestDialectRoots_ADocumentOfSchemasNamesItAtItsRoot pins that a document no
// OpenAPI Object roots names its dialect at its root, which holds every schema
// in it, so a `$schema` below that names nothing, whatever key holds it.
func TestDialectRoots_ADocumentOfSchemasNamesItAtItsRoot(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		other string
		want  []jsontext.Pointer
	}{
		"at its root": {"{$schema: " + d4 + ", definitions: {E: {type: integer}}}\n", []jsontext.Pointer{""}},
		"below it":    {"E: {$schema: " + d4 + ", type: integer}\n", []jsontext.Pointer{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ref := "o.yaml#/definitions/E"
			if len(tc.want) == 0 {
				ref = "o.yaml#/E"
			}
			table := bound(t, head+"components:\n  schemas:\n    S: {$ref: '"+ref+"'}\n",
				withDocuments(map[string]string{"o.yaml": tc.other}))
			doc := docNamed(t, table, "o.yaml")
			got := make([]jsontext.Pointer, 0, len(table.Document(doc).Dialects))
			for _, dialectRoot := range table.Document(doc).Dialects {
				got = append(got, dialectRoot.At.Pointer)
			}
			assert.Len(t, dialectRoots(table), len(got), "the source names none")
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestDialectRoots_AnEmbeddedResourceNamesItsOwn pins that a schema whose $id
// roots a resource of its own is a dialect root wherever it is, as JSON Schema
// lets an embedded resource name its dialect, and that one whose $id names its
// own document, or that writes none, roots no resource and names nothing.
func TestDialectRoots_AnEmbeddedResourceNamesItsOwn(t *testing.T) {
	t.Parallel()
	table := bound(t, head+"components:\n  schemas:\n"+
		"    T: {$schema: "+d4+", properties: {a: {$id: 'https://example.com/a', $schema: 'https://example.com/inner'},\n"+
		"      b: {$id: 'spec.yaml', $schema: 'https://example.com/self'}, c: {$schema: 'https://example.com/none'}}}\n", self)
	assert.Equal(t, map[reftable.DocumentPointer]string{
		documentPointerAt("/components/schemas/T"):              "http://json-schema.org/draft-04/schema#",
		documentPointerAt("/components/schemas/T/properties/a"): "https://example.com/inner",
	}, rootsOf(table))
}

// TestDialectAt_ReadsTheInnermostRootAtOrAboveAPosition pins the lookup every
// reading of a schema's dialect shares: the root at the position or the
// nearest above it in its document, and none where no root holds it.
func TestDialectAt_ReadsTheInnermostRootAtOrAboveAPosition(t *testing.T) {
	t.Parallel()
	roots := map[reftable.DocumentPointer]string{{Pointer: "/a"}: "outer", {Pointer: "/a/b"}: "inner", {Doc: 1, Pointer: ""}: "other"}
	for _, tc := range []struct {
		at   reftable.DocumentPointer
		want string
	}{
		{reftable.DocumentPointer{Pointer: "/a"}, "outer"},
		{reftable.DocumentPointer{Pointer: "/a/c/d"}, "outer"},
		{reftable.DocumentPointer{Pointer: "/a/b/c"}, "inner"},
		{reftable.DocumentPointer{Pointer: "/ab"}, ""},
		{reftable.DocumentPointer{Pointer: ""}, ""},
		{reftable.DocumentPointer{Doc: 1, Pointer: "/a/b"}, "other"},
	} {
		got, ok := reftable.DialectAt(roots, tc.at)
		assert.Equal(t, tc.want, got, "%v", tc.at)
		assert.Equal(t, tc.want != "", ok, "%v", tc.at)
	}
	_, ok := reftable.DialectAt(map[reftable.DocumentPointer]string{}, reftable.DocumentPointer{Pointer: "/a"})
	assert.False(t, ok, "no roots hold anything")
}

// TestDialectRoots_ADocumentListsItsRootsInPointerOrder pins the order
// reftable.ReferencedDocument.Dialects lists a document's roots in, whatever
// order the source declares them: by pointer, so a root holding another comes
// before it, which the load phase relies on to govern the inner first. Six
// roots make a list left in the order a map yields them fail but once in
// hundreds of runs.
func TestDialectRoots_ADocumentListsItsRootsInPointerOrder(t *testing.T) {
	t.Parallel()
	table := bound(t, head+"components:\n  schemas:\n"+
		"    E: {$schema: "+d4+"}\n    D: {$schema: "+d4+"}\n"+
		"    C: {$schema: "+d4+", properties: {x: {$id: 'https://example.com/x', $schema: "+d4+"}}}\n"+
		"    B: {$schema: "+d4+"}\n    A: {$schema: "+d4+"}\n", self)
	got := make([]jsontext.Pointer, 0, len(table.Document(reftable.Source).Dialects))
	for _, dialectRoot := range table.Document(reftable.Source).Dialects {
		got = append(got, dialectRoot.At.Pointer)
	}
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/A", "/components/schemas/B", "/components/schemas/C",
		"/components/schemas/C/properties/x", "/components/schemas/D", "/components/schemas/E"}, got)
}

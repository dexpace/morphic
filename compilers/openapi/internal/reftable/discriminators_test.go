// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable_test

import (
	"encoding/json/jsontext"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// discriminatorPointers returns where each discriminator found is written.
func discriminatorPointers(found reftable.Discriminators) []jsontext.Pointer {
	out := make([]jsontext.Pointer, 0, len(found))
	for _, written := range found {
		out = append(out, written.At.Pointer)
	}
	return out
}

// TestDiscriminators_WithinFindsEachWrittenAtOrBeneath pins the
// discriminators the walks meet where the grammar reads a schema, a nested
// Encoding Object's header schema among them, and the search beneath a
// position: at it, beneath it, and not at a sibling whose key only begins
// alike, nor where no schema is written, under an extension or a keyword
// 2020-12 does not define.
func TestDiscriminators_WithinFindsEachWrittenAtOrBeneath(t *testing.T) {
	t.Parallel()
	const disc = "{propertyName: k}"
	table := bound(t, "openapi: 3.2.0\ninfo: {title: t, version: '1'}\npaths:\n  /a:\n    post:\n"+
		"      requestBody: {content: {multipart/form-data: {encoding: {d: {encoding: {e: {headers: {X: {schema: {discriminator: "+disc+"}}}}}}}}}}\n"+
		"      responses: {'200': {description: ok}}\n"+
		"components:\n  schemas:\n"+
		"    N: {discriminator: "+disc+", not: {discriminator: "+disc+"}, x-e: {discriminator: "+disc+"}, "+
		"dependencies: {p: {discriminator: "+disc+"}}}\n"+
		"    N2: {discriminator: "+disc+"}\n    M: {discriminator: 5}\n", self)
	found := table.Document(reftable.Source).Discriminators
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/N/discriminator", "/components/schemas/N/not/discriminator"},
		discriminatorPointers(found.Within("/components/schemas/N")), "a sibling N2 begins alike")
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/N/not/discriminator"},
		discriminatorPointers(found.Within("/components/schemas/N/not/discriminator")))
	assert.Empty(t, found.Within("/components/schemas/M"), "no object is no discriminator")
	assert.Empty(t, found.Within("/z"), "past every one written")
	assert.Equal(t, []jsontext.Pointer{
		"/paths/~1a/post/requestBody/content/multipart~1form-data/encoding/d/encoding/e/headers/X/schema/discriminator",
	}, discriminatorPointers(found.Within("/paths")))
	assert.Len(t, found.Within(""), 4, "every one the source writes: %v", discriminatorPointers(found))
	assert.Equal(t, reftable.Source, found[0].At.Doc)
	assert.Equal(t, "propertyName", found[0].Node.Content[0].Value, "the node is the discriminator object")
}

// TestDiscriminators_KeepsEachDocumentApart pins the list to the document
// writing each: a document a $ref reads holds its own, which the source's
// list leaves out.
func TestDiscriminators_KeepsEachDocumentApart(t *testing.T) {
	t.Parallel()
	other := "X: {discriminator: {propertyName: k}}\n"
	table := bound(t, head+"components:\n  schemas:\n    S: {$ref: 'other.yaml#/X'}\n    T: {discriminator: {propertyName: k}}\n",
		reftable.Config{Self: "spec.yaml", Open: func(name, _ string) (*yaml.Node, error) {
			if name != "other.yaml" {
				return nil, errors.New("no such document")
			}
			return openapitest.YAMLDocument(t, other), nil
		}})
	landed := entryAt(t, table, "/components/schemas/S")
	require.Equal(t, reftable.Resolved, landed.Chain.Status)
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/T/discriminator"},
		discriminatorPointers(table.Document(reftable.Source).Discriminators.Within("")), "the source's alone")
	assert.Equal(t, []jsontext.Pointer{"/X/discriminator"},
		discriminatorPointers(table.Document(landed.Chain.End.Doc).Discriminators.Within("")), "the other's alone")
}

// TestDiscriminators_AreInPointerOrderAtEveryBinding pins the order the
// search reads: each binding lists a document's discriminators by their
// pointers' bytes, whatever order the walks noted them in, so several
// bindings, which would each draw an order of their own, list them alike.
func TestDiscriminators_AreInPointerOrderAtEveryBinding(t *testing.T) {
	t.Parallel()
	const disc = "{discriminator: {propertyName: k}}"
	src := head + "components:\n  schemas:\n    A: " + disc + "\n    B: " + disc + "\n    C: " + disc + "\n    D: " + disc +
		"\n    E: " + disc + "\n"
	want := []jsontext.Pointer{"/components/schemas/A/discriminator", "/components/schemas/B/discriminator",
		"/components/schemas/C/discriminator", "/components/schemas/D/discriminator", "/components/schemas/E/discriminator"}
	for range 8 {
		assert.Equal(t, want, discriminatorPointers(bound(t, src, self).Document(reftable.Source).Discriminators))
	}
}

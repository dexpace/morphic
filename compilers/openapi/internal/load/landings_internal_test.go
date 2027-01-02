// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package load

import (
	"context"
	"encoding/json/jsontext"
	"testing"

	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// TestBuildObjects_ModelsFieldsBesideAForeignPathItemRef pins the fields beside
// a path item $ref another document writes, which no walk of the source meets:
// the item the source's $ref lands on, and one a callback inside it names, are
// each modelled where that document writes them, though the source itself
// writes nothing beside a $ref.
func TestBuildObjects_ModelsFieldsBesideAForeignPathItemRef(t *testing.T) {
	t.Parallel()
	dir := externalDir(t, map[string]string{"other.yaml": `items:
  I:
    $ref: '#/items/J'
    put:
      responses: {"200": {description: ok}}
      callbacks:
        cb:
          '{$request.query.u}':
            $ref: '#/items/J'
            post: {responses: {"200": {description: ok}}}
  J:
    get: {responses: {"200": {description: ok}}}
`})
	doc, diags := loadExternal(t, dir, openapitest.PathsSpec(`  /a: {$ref: 'other.yaml#/items/I'}
`), Options{})
	assert.Empty(t, diags)

	a, ok := doc.Doc.GetPaths().Get("/a")
	require.True(t, ok)
	reference, ok := doc.Bindings.Reference(a)
	require.True(t, ok)
	landing, ok := doc.Bindings.ObjectAt(reference.Hop.Target, reftable.RefPathItem).(*soa.ReferencedPathItem)
	require.True(t, ok)
	sib, ok := doc.PathItemSiblings.Of(landing)
	require.True(t, ok, "the landing's fields are modelled")
	assert.Equal(t, jsontext.Pointer("/items/I"), sib.Pointer)
	require.NotNil(t, sib.Item.Put())

	cb, ok := sib.Item.Put().GetCallbacks().Get("cb")
	require.True(t, ok)
	inner, ok := cb.GetObject().Get("{$request.query.u}")
	require.True(t, ok)
	nested, ok := doc.PathItemSiblings.Of(inner)
	require.True(t, ok, "and those beside a $ref inside them")
	assert.Equal(t, jsontext.Pointer("/items/I/put/callbacks/cb/{$request.query.u}"), nested.Pointer)
	assert.NotNil(t, nested.Item.Post())
}

// TestBuildObjects_ANullRefBesideALandingsRefIsReportedOnce pins a landing
// whose fields beside its $ref write a null $ref, a shape the parser faults on,
// which the load judges before it builds: the table's error at the null $ref
// is reported once, though two references reach the landing, and nothing
// faults, so the landing's fields are modelled.
func TestBuildObjects_ANullRefBesideALandingsRefIsReportedOnce(t *testing.T) {
	t.Parallel()
	doc, diags := loadTargets(t, "landing.yaml", `openapi: 3.1.0
info: {title: T, version: "1"}
x-shared:
  item:
    $ref: '#/paths/~1b'
    parameters: [{$ref}]
paths:
  /a: {$ref: '#/x-shared/item'}
  /c: {$ref: '#/x-shared/item'}
  /b:
    get: {responses: {"200": {description: ok}}}
`, false)
	require.Len(t, diags, 1, "%+v", diags)
	assert.Equal(t, diag.Validation+"/type-mismatch", diags[0].Code)
	assert.Equal(t, jsontext.Pointer("/x-shared/item/parameters/0/$ref"), diags[0].Provenance.Pointer)

	a, ok := doc.Doc.GetPaths().Get("/a")
	require.True(t, ok)
	reference, ok := doc.Bindings.Reference(a)
	require.True(t, ok)
	landing, ok := doc.Bindings.ObjectAt(reference.Hop.Target, reftable.RefPathItem).(*soa.ReferencedPathItem)
	require.True(t, ok)
	_, ok = doc.PathItemSiblings.Of(landing)
	assert.True(t, ok, "the landing's fields are modelled")
}

// TestBuildObjects_AFaultBesideALandingsRefIsAFailedBuild holds the guard
// around the fields beside a path item landing's $ref: built without the load
// judging what they write first, a null $ref among them faults the parser, and
// the landing is a failed build naming those fields, never a panic.
func TestBuildObjects_AFaultBesideALandingsRefIsAFailedBuild(t *testing.T) {
	t.Parallel()
	root := readAside(t, "openapi: 3.1.0\npaths:\n  /a: {$ref: '#/x-item'}\n"+
		"  /b: {get: {responses: {'200': {description: ok}}}}\n"+
		"x-item:\n  $ref: '#/paths/~1b'\n  parameters: [{$ref: ~}]\n")
	table := reftable.Build(t.Context(), &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}},
		reftable.Config{Self: "spec.yaml"})

	failed := buildObjects(t.Context(), refmodel.NewBuilder(table), table, MediaTypes{}, mediaFaults{}, &PathItemSiblings{})

	require.Len(t, failed, 1)
	assert.Equal(t, jsontext.Pointer("/x-item"), failed[0].landing.At.Pointer)
	assert.ErrorContains(t, failed[0].err, "the fields written beside its $ref could not be read: ")
}

// TestObjectBuild_EndsOnceTheContextIsDoneWhereItWouldOnlySkip pins the ask a
// build makes first: once the context is done it reports the building ends,
// even at a landing tried before, which a live context skips, so a cancel one
// build saw ends the loop at the next landing rather than walking on past
// every landing it would skip.
func TestObjectBuild_EndsOnceTheContextIsDoneWhereItWouldOnlySkip(t *testing.T) {
	t.Parallel()
	root := readAside(t, "openapi: 3.1.0\npaths:\n  /a: {$ref: '#/x-item'}\nx-item: {get: {responses: {'200': {description: ok}}}}\n")
	table := reftable.Build(t.Context(), &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}},
		reftable.Config{Self: "spec.yaml"})
	require.NotEmpty(t, table.RawObjectTargets())
	landing := table.RawObjectTargets()[0]
	objectBuildValue := objectBuild{bd: refmodel.NewBuilder(table), table: table,
		tried: map[objectSite]bool{{at: landing.At, kind: landing.Kind}: true}}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	assert.False(t, objectBuildValue.build(cancelled, landing), "the building ends")
	assert.True(t, objectBuildValue.build(t.Context(), landing), "a landing tried before is skipped")
}

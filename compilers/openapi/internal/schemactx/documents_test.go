// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemactx_test

import (
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/engine/docloader"
	"github.com/dexpace/morphic/ir"
)

// splitRoot is a source whose component A names ext.yaml's X, and whose /a
// takes ext.yaml's parameter P.
const splitRoot = `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /a:
    get:
      operationId: getA
      parameters: [{$ref: './ext.yaml#/P'}]
      responses: {"200": {description: ok}}
components:
  schemas:
    A: {$ref: './ext.yaml#/X'}
`

// loadSplit loads splitRoot beside ext, written as ext.yaml, reading ext.yaml
// from disk, and returns the context over it.
func loadSplit(t *testing.T, ext string) (schemactx.Context, *load.Document) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ext.yaml"), []byte(ext), 0o600))
	doc, _, err := load.Load(t.Context(), 0, compilers.Source{Path: filepath.Join(dir, "root.yaml"),
		Data: []byte(splitRoot)}, load.Options{Reader: docloader.Default{}})
	require.NoError(t, err)
	require.NotNil(t, doc)
	return servicectx.New(0, doc, servicectx.Policy{}).Context, doc
}

// extDoc returns the bindings' number for ext.yaml.
func extDoc(t *testing.T, loweringContext schemactx.Context) reftable.DocID {
	t.Helper()
	table := loweringContext.Bindings().Table()
	for id := range reftable.DocID(table.DocumentCount()) {
		if filepath.Base(table.Document(id).Name) == "ext.yaml" {
			return id
		}
	}
	require.FailNow(t, "the bindings read no ext.yaml")
	return reftable.Source
}

// TestInDocument_PlacesWhatAnotherDocumentDeclares pins the context a lowering
// of another document's content runs in: its references read in that document's
// scope, each Provenance naming its BoundDocument.Sources entry, and its IDs
// qualified by its label. The source's own number returns to the source's
// coordinates, and a context given no document holding that one cannot place
// it.
func TestInDocument_PlacesWhatAnotherDocumentDeclares(t *testing.T) {
	t.Parallel()
	loweringContext, doc := loadSplit(t, "X: {type: string}\nP: {name: p, in: query}\n")
	others := doc.ExternalDocuments.List()
	require.Len(t, others, 1)
	assert.Equal(t, 1, others[0].Index)
	assert.Equal(t, "ext.yaml", others[0].Label)
	assert.Equal(t, []ir.SourceInfo{doc.Source, others[0].Info}, loweringContext.Sources(), "the source, then ext.yaml")
	id := extDoc(t, loweringContext)

	there, ok := schemactx.InDocument(loweringContext, id)
	require.True(t, ok)
	assert.Equal(t, ids.ForDocument("ext.yaml"), there.IDs())
	assert.Equal(t, ir.Provenance{Source: 1, Pointer: "/X"}, there.Place().At("/X"))
	assert.True(t, there.RefScope().IsExternalDocument)
	assert.Equal(t, loweringContext.Bindings().Table().Document(id).Name, there.RefScope().ExternalDocumentName)

	back, ok := schemactx.InDocument(there, reftable.Source)
	require.True(t, ok)
	assert.Equal(t, ids.DocNamespace{}, back.IDs())
	assert.Equal(t, ir.Provenance{Pointer: "/X"}, back.Place().At("/X"))
	assert.False(t, back.RefScope().IsExternalDocument)
	assert.Empty(t, back.RefScope().ExternalDocumentName)
	assert.Equal(t, there.DocPointer("/X").Pointer, back.DocPointer("/X").Pointer)
	assert.Equal(t, reftable.Source, back.DocPointer("/X").Doc)
	assert.Equal(t, id, there.DocPointer("/X").Doc)

	none := *doc
	none.ExternalDocuments = load.ExternalDocuments{}
	unread := servicectx.New(0, &none, servicectx.Policy{})
	same, ok := schemactx.InDocument(unread.Context, id)
	assert.False(t, ok, "a document the compile did not list")
	assert.Equal(t, ids.DocNamespace{}, same.IDs(), "and the context is left as it was")
}

// TestMinting_MintsOnePositionUntilAnotherDocumentIsEntered pins a context
// lowering one position to a node minted in place of its own: that position's
// ID and coordinate are the composed ID of its key, placed and named by the
// pointer it is given, every other position is as before, and entering a
// document, the source's own among them, mints nothing.
func TestMinting_MintsOnePositionUntilAnotherDocumentIsEntered(t *testing.T) {
	t.Parallel()
	loweringContext, _ := loadSplit(t, "X: {type: string}\nP: {name: p, in: query}\n")
	const at, key, from = "/components/schemas/A", "/components/schemas/A/oneOf/-/0", "/components/schemas/A/oneOf/0"
	minting := schemactx.WithComposedKey(loweringContext, at, key, from)
	assert.Equal(t, ids.DocNamespace{}.ComposedType(key), minting.IDs().ForPointer(at))
	mintedKey, mintedFrom, minted := minting.ComposedKeyAt(at)
	require.True(t, minted)
	assert.Equal(t, [2]jsontext.Pointer{key, from}, [2]jsontext.Pointer{mintedKey, mintedFrom})
	_, _, minted = minting.ComposedKeyAt(from)
	assert.False(t, minted, "the pointer placing the node is no position minted in place")
	_, _, minted = loweringContext.ComposedKeyAt(at)
	assert.False(t, minted, "the context minting was made from mints nothing")
	back, ok := schemactx.InDocument(minting, reftable.Source)
	require.True(t, ok)
	_, _, minted = back.ComposedKeyAt(at)
	assert.False(t, minted, "entering a document mints nothing")
	assert.Empty(t, cmp.Diff(ids.DocNamespace{}, back.IDs(), cmp.AllowUnexported(ids.DocNamespace{})), "IDs (-want +got)")
}

// TestSchemaRules_FollowTheDocumentTheScopeReads pins which document's rows a
// context reads a schema with: that of the document its scope reads, through
// InDocument, and back to the source's. Rules().In answers for a document of
// the bindings' table, and with the source's for one the compile did not read.
func TestSchemaRules_FollowTheDocumentTheScopeReads(t *testing.T) {
	t.Parallel()
	loweringContext, _ := loadSplit(t, "openapi: 3.0.3\nX: {type: string}\nP: {name: p, in: query}\n")
	id := extDoc(t, loweringContext)
	assert.False(t, loweringContext.SchemaRules().Defines("nullable"), "the 3.1 source")

	there, ok := schemactx.InDocument(loweringContext, id)
	require.True(t, ok)
	assert.True(t, there.SchemaRules().Defines("nullable"), "ext.yaml declares 3.0.3")
	back, ok := schemactx.InDocument(there, reftable.Source)
	require.True(t, ok)
	assert.False(t, back.SchemaRules().Defines("nullable"))

	assert.True(t, loweringContext.Rules().DocumentDefaultRules(id).Defines("nullable"))
	assert.False(t, loweringContext.Rules().DocumentDefaultRules(reftable.Source).Defines("nullable"))

	unread := reftable.DocID(loweringContext.Bindings().Table().DocumentCount())
	assert.False(t, loweringContext.Rules().DocumentDefaultRules(unread).Defines("nullable"), "a document the compile did not read")
}

// TestRules_OfReadsTheDialectTheSchemaHoldingItNames pins whose rows a
// schema is read with by its node: those of the dialect the root holding it
// names, here a document of schemas naming draft 4 at its root, and else the
// source's.
func TestRules_OfReadsTheDialectTheSchemaHoldingItNames(t *testing.T) {
	t.Parallel()
	loweringContext, doc := loadSplit(t, "$schema: 'http://json-schema.org/draft-04/schema#'\nX: {type: integer}\nP: {name: p, in: query}\n")
	a, ok := doc.Doc.Components.Schemas.Get("A")
	require.True(t, ok)
	x := loweringContext.Bindings().ResolvedTarget(a)
	require.NotNil(t, x)
	assert.True(t, loweringContext.Rules().RulesForNode(x.GetSchema().GetRootNode()).Takes("exclusiveMinimum", specrules.Boolean))
	assert.True(t, loweringContext.Rules().RulesForNode(a.GetSchema().GetRootNode()).Takes("exclusiveMinimum", specrules.Number),
		"the source's own schema reads its document's")
}

// TestRules_OfReadsANodeInItsOwnDocumentsDialect pins that a reading by
// node answers in the dialect of the document holding the schema, not of the
// one whose content the context reads: ext.yaml's X, a 3.0 document's, reads
// 3.0's rows from the source's context, and the source's A reads the source's
// from ext.yaml's, as a $ref followed either way finds them.
func TestRules_OfReadsANodeInItsOwnDocumentsDialect(t *testing.T) {
	t.Parallel()
	loweringContext, doc := loadSplit(t, "openapi: 3.0.3\nX: {type: integer}\nP: {name: p, in: query}\n")
	there, ok := schemactx.InDocument(loweringContext, extDoc(t, loweringContext))
	require.True(t, ok)
	a, ok := doc.Doc.Components.Schemas.Get("A")
	require.True(t, ok)
	x := loweringContext.Bindings().ResolvedTarget(a)
	require.NotNil(t, x)
	boolean := func(schemaContext schemactx.Context, js *oas3.JSONSchema[oas3.Referenceable]) bool {
		return schemaContext.Rules().RulesForNode(js.GetSchema().GetRootNode()).Takes("exclusiveMinimum", specrules.Boolean)
	}
	assert.True(t, boolean(loweringContext, x), "ext.yaml's X, from the source")
	assert.True(t, boolean(there, x), "ext.yaml's X, from ext.yaml")
	assert.False(t, boolean(there, a), "the source's A, from ext.yaml")
	assert.False(t, boolean(loweringContext, a), "the source's A, from the source")
}

// TestRules_AtReadsTheDialectOfWhereASchemaIs pins whose rows a schema
// is read with by where it is: those of the dialect the root at or above it
// names, here a document of schemas naming draft 4 at its root, read in that
// document's context; and the context's own where none is, as for the
// source's A.
func TestRules_AtReadsTheDialectOfWhereASchemaIs(t *testing.T) {
	t.Parallel()
	loweringContext, _ := loadSplit(t, "$schema: 'http://json-schema.org/draft-04/schema#'\nX: {type: integer}\nP: {name: p, in: query}\n")
	there, ok := schemactx.InDocument(loweringContext, extDoc(t, loweringContext))
	require.True(t, ok)
	boolean := func(schemaContext schemactx.Context, at jsontext.Pointer) bool {
		return schemaContext.Rules().RulesAt(schemaContext.DocPointer(at)).Takes("exclusiveMinimum", specrules.Boolean)
	}
	assert.True(t, boolean(there, "/X"), "ext.yaml's root names draft 4")
	assert.False(t, boolean(loweringContext, "/components/schemas/A"), "the source's own schema reads its document's")
}

// TestNew_ReadsTheSourcesRowsFromTheLoad pins where a context over a loaded
// document gets the source's rows: the load phase's own
// (load.Document.RuleSet), held by identity, not rows the context
// derives again from the rule table.
func TestNew_ReadsTheSourcesRowsFromTheLoad(t *testing.T) {
	t.Parallel()
	loweringContext, doc := loadSplit(t, "X: {type: string}\nP: {name: p, in: query}\n")
	if loweringContext.SchemaRules() != doc.RuleSet.Schema {
		t.Error("the context read rows of its own, not the load phase's")
	}
}

// TestNameAt_NamesAPositionInTheContextsDocument pins that one pointer in two
// documents is two positions: ext.yaml's /P/schema is a parameter's schema,
// named by the parameter's name, while the source's /P/schema is no schema the
// grammar reads, named from its pointer.
func TestNameAt_NamesAPositionInTheContextsDocument(t *testing.T) {
	t.Parallel()
	loweringContext, _ := loadSplit(t, "X: {type: string}\nP: {name: p, in: query, schema: {type: string}}\n")
	there, ok := schemactx.InDocument(loweringContext, extDoc(t, loweringContext))
	require.True(t, ok)

	assert.Equal(t, "p", schemactx.NameAt(there, "/P/schema"))
	assert.Equal(t, "schema", schemactx.NameAt(loweringContext, "/P/schema"))
}

// TestNameThrough_NamesWhereAReferenceLands pins that the name a $ref suggests
// is that of the position it lands on, in whichever document, and that a
// position writing no $ref suggests none.
func TestNameThrough_NamesWhereAReferenceLands(t *testing.T) {
	t.Parallel()
	loweringContext, _ := loadSplit(t, "X: {type: string}\nP: {name: p, in: query}\n")
	assert.Equal(t, "X", schemactx.NameThrough(loweringContext, "/components/schemas/A"))
	assert.Empty(t, schemactx.NameThrough(loweringContext, "/paths/~1a/get"), "nothing is referenced there")
}

// TestNameTitle_IsTheNameATitleGivesInTheContextsDocument pins that the title
// a context reads is the one written at the pointer in its own document:
// ext.yaml's parameter schema is titled, and the source's /P/schema is no
// schema at all.
func TestNameTitle_IsTheNameATitleGivesInTheContextsDocument(t *testing.T) {
	t.Parallel()
	loweringContext, _ := loadSplit(t, "X: {type: string}\nP: {name: p, in: query, schema: {title: Page Size, type: object}}\n")
	there, ok := schemactx.InDocument(loweringContext, extDoc(t, loweringContext))
	require.True(t, ok)

	title, titled := schemactx.NameTitle(there, "/P/schema")
	assert.True(t, titled)
	assert.Equal(t, "page_size", title)
	title, titled = schemactx.NameTitle(loweringContext, "/P/schema")
	assert.False(t, titled)
	assert.Empty(t, title)
}

// TestNameOfDocument_NamesWhatADocumentsRootDeclares pins the name of what is
// declared at another document's root, which no key names: the document's,
// what follows the last '/' of its name.
func TestNameOfDocument_NamesWhatADocumentsRootDeclares(t *testing.T) {
	t.Parallel()
	loweringContext, _ := loadSplit(t, "X: {type: string}\n")
	assert.Equal(t, "ext.yaml", schemactx.NameOfDocument(loweringContext, extDoc(t, loweringContext)))
}

// TestInDocumentOf_ReadsAPlaceInItsOwnDocument pins the document a place is
// read in: the one whose BoundDocument.Sources entry its Source names, from a
// context reading any document, and none for a Source no document records.
func TestInDocumentOf_ReadsAPlaceInItsOwnDocument(t *testing.T) {
	t.Parallel()
	loweringContext, _ := loadSplit(t, "X: {type: string}\nP: {name: p, in: query}\n")
	ext := extDoc(t, loweringContext)
	fromExt, read := schemactx.InDocument(loweringContext, ext)
	require.True(t, read)

	for name, from := range map[string]schemactx.Context{"the source": loweringContext, "ext.yaml": fromExt} {
		inExt, placed := schemactx.InDocumentOf(from, ir.Provenance{Source: 1, Pointer: "/X"})
		require.True(t, placed, name)
		assert.Equal(t, reftable.DocumentPointer{Doc: ext, Pointer: "/X"}, inExt.DocPointer("/X"), "from %s", name)
		inSource, placed := schemactx.InDocumentOf(from, ir.Provenance{Source: 0, Pointer: "/X"})
		require.True(t, placed, name)
		assert.Equal(t, reftable.Source, inSource.DocPointer("/X").Doc, "from %s", name)
	}
	unplaced, placed := schemactx.InDocumentOf(fromExt, ir.Provenance{Source: 7})
	assert.False(t, placed)
	assert.Equal(t, ext, unplaced.DocPointer("").Doc, "the context comes back unchanged")
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable_test

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// recordingDocuments is withDocuments that notes each document read, in order.
func recordingDocuments(t *testing.T, docs map[string]string) (reftable.Config, *[]string) {
	t.Helper()
	cfg := withDocuments(docs)
	var reads []string
	cfg.Open = func(name, _ string) (*yaml.Node, error) {
		reads = append(reads, name)
		src, ok := docs[name]
		if !ok {
			return nil, errors.New("no such document")
		}
		return openapitest.YAMLDocument(t, src), nil
	}
	return cfg, &reads
}

// docNamed returns the ID the table gives the document named name.
func docNamed(t *testing.T, table *reftable.ReferenceTargetTable, name string) reftable.DocID {
	t.Helper()
	for id := range reftable.DocID(table.DocumentCount()) {
		if table.Document(id).Name == name {
			return id
		}
	}
	require.Failf(t, "no such document", "%s", name)
	return reftable.Source
}

// TestBind_ReadsWhatAnotherDocumentDeclares pins each identifier of another
// document, read by what places its schemas: a document naming an OpenAPI version
// by its grammar, and any other as a document of schemas. A plain name answers
// in the resource it is declared in, so one under an $id is that $id's; a pointer
// and a name below an $id read against it.
func TestBind_ReadsWhatAnotherDocumentDeclares(t *testing.T) {
	t.Parallel()
	const pet = "Pet:\n  $id: 'https://x.test/pet'\n  $defs:\n    Tag: {$anchor: tag, type: string}\n" +
		"  properties:\n    a: {$ref: '#/$defs/Tag'}\n    b: {$ref: '#tag'}\n"
	tests := []struct {
		name, ref, other string
		want             jsontext.Pointer
		why              reftable.Reason
	}{
		{"a plain name of a document of schemas", "o.yaml#t", "S: {$anchor: t, type: string}\n", "/S", 0},
		{"a plain name at a document's root", "o.yaml#t", "{$anchor: t, type: string}\n", "", 0},
		{"a name in $defs", "o.yaml#t", "$defs: {S: {$anchor: t}}\n", "/$defs/S", 0},
		{"a $dynamicAnchor", "o.yaml#t", "S: {$dynamicAnchor: t}\n", "/S", 0},
		{"a plain name of an OpenAPI document", "o.yaml#t",
			head + "components:\n  schemas:\n    S: {$anchor: t}\n", "/components/schemas/S", 0},
		{"none in an OpenAPI document's example", "o.yaml#t",
			head + "components:\n  schemas:\n    S: {example: {$anchor: t}}\n", "", reftable.NoAnchor},
		{"none in an OpenAPI document's extension", "o.yaml#t", head + "x-e: {$anchor: t}\n", "", reftable.NoAnchor},
		{"none in an OpenAPI document's object", "o.yaml#t", head + "tags: [{name: n, $anchor: t}]\n", "", reftable.NoAnchor},
		{"none in a literal of a document of schemas", "o.yaml#t", "S: {const: {$anchor: t}}\n", "", reftable.NoAnchor},
		{"none in an extension of a document of schemas", "o.yaml#t", "x-e: {$anchor: t}\n", "", reftable.NoAnchor},
		{"none in a description", "o.yaml#t", "S: {description: {$anchor: t}}\n", "", reftable.NoAnchor},
		{"none a property merely names", "o.yaml#t", "S: {properties: {$anchor: {type: string}}}\n", "", reftable.NoAnchor},
		{"not two", "o.yaml#t", "A: {$anchor: t}\nB: {$anchor: t}\n", "", reftable.DuplicateAnchor},
		{"none in another resource", "o.yaml#tag", pet, "", reftable.NoAnchor},
		{"a URI another document declares", "https://x.test/pet", pet, "/Pet", 0},
		{"a name below that URI", "https://x.test/pet#tag", pet, "/Pet/$defs/Tag", 0},
		{"a pointer below that URI", "https://x.test/pet#/$defs/Tag", pet, "/Pet/$defs/Tag", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// The first $ref opens o.yaml, so a URI only it declares has a document
			// to be read from whichever way round the two are declared.
			for _, schemas := range []string{
				"    A: {$ref: '" + tc.ref + "'}\n    B: {$ref: 'o.yaml'}\n",
				"    A0: {$ref: 'o.yaml'}\n    A: {$ref: '" + tc.ref + "'}\n",
			} {
				cfg, _ := recordingDocuments(t, map[string]string{"o.yaml": tc.other})
				table := bound(t, head+"components:\n  schemas:\n"+schemas, cfg)
				referenceSite := entryAt(t, table, "/components/schemas/A")
				if tc.why != 0 {
					assert.Equal(t, tc.why, referenceSite.Hop.Reason, referenceSite.Hop.FailureReason())
					continue
				}
				require.Equal(t, reftable.Resolved, referenceSite.Hop.Status, referenceSite.Hop.FailureReason())
				assert.Equal(t, reftable.DocumentPointer{Doc: docNamed(t, table, "o.yaml"), Pointer: tc.want}, referenceSite.Hop.Target)
			}
		})
	}
}

// TestBind_ReadsBelowAnIDOfAnotherDocument pins that an $id in another document
// gives its base to what is written below it, not only beside it: a $ref inside
// it reads its own resource.
func TestBind_ReadsBelowAnIDOfAnotherDocument(t *testing.T) {
	t.Parallel()
	const other = "Pet:\n  $id: 'https://x.test/pet'\n  $defs:\n    Tag: {$anchor: tag, type: string}\n" +
		"  properties:\n    a: {$ref: '#/$defs/Tag'}\n    b: {$ref: '#tag'}\n"
	table := bound(t, head+"components:\n  schemas:\n    Pet: {$ref: 'o.yaml#/Pet'}\n",
		withDocuments(map[string]string{"o.yaml": other}))
	doc := docNamed(t, table, "o.yaml")
	for _, site := range []jsontext.Pointer{"/Pet/properties/a", "/Pet/properties/b"} {
		referenceSite, ok := table.SchemaRefAt(reftable.DocumentPointer{Doc: doc, Pointer: site})
		require.True(t, ok, site)
		require.Equal(t, reftable.Resolved, referenceSite.Hop.Status, referenceSite.Hop.FailureReason())
		assert.Equal(t, reftable.DocumentPointer{Doc: doc, Pointer: "/Pet/$defs/Tag"}, referenceSite.Hop.Target)
	}
}

// TestBind_AnIDNamingItsDocumentReturnsToIt pins that an $id naming the URI of
// the document it is written in, below another $id, returns what is below it to
// that document's resource rather than the source's or the outer $id's: a plain
// name there is the document's.
func TestBind_AnIDNamingItsDocumentReturnsToIt(t *testing.T) {
	t.Parallel()
	const other = "Outer:\n  $id: 'https://x.test/outer'\n  properties:\n    back:\n      $id: 'o.yaml'\n" +
		"      properties:\n        leaf: {$anchor: a, type: integer}\n"
	table := bound(t, head+"components:\n  schemas:\n    A: {$ref: 'https://x.test/o.yaml#a'}\n"+
		"    B: {$ref: 'https://x.test/outer#a'}\n", withDocuments(map[string]string{"https://x.test/o.yaml": other}))

	entry := entryAt(t, table, "/components/schemas/A")
	require.Equal(t, reftable.Resolved, entry.Hop.Status, entry.Hop.FailureReason())
	doc := docNamed(t, table, "https://x.test/o.yaml")
	assert.Equal(t, reftable.DocumentPointer{Doc: doc, Pointer: "/Outer/properties/back/properties/leaf"}, entry.Hop.Target)
	assert.Equal(t, reftable.NoAnchor, entryAt(t, table, "/components/schemas/B").Hop.Reason)
}

// TestBind_AnIdentifierIsNoLocationToFetch pins that a URI a document declares
// answers as that identifier whichever reference comes first, and reaches no
// network: the read of a document on the network waits until the pass's walks
// are done, during which a document read declares it. One no document declares is then
// read, once.
func TestBind_AnIdentifierIsNoLocationToFetch(t *testing.T) {
	t.Parallel()
	const declaring = "S: {$id: 'https://x.test/s', type: string}\n"
	for _, schemas := range []string{
		"    A: {$ref: 'https://x.test/s'}\n    Z: {$ref: 'o.yaml'}\n",
		"    A: {$ref: 'o.yaml'}\n    Z: {$ref: 'https://x.test/s'}\n",
	} {
		cfg, reads := recordingDocuments(t, map[string]string{"o.yaml": declaring})
		table := bound(t, head+"components:\n  schemas:\n"+schemas, cfg)
		assert.Equal(t, []string{"o.yaml"}, *reads, "an identifier is never read as a location")
		for _, referenceSite := range table.SchemaRefs() {
			assert.Equal(t, reftable.Resolved, referenceSite.Hop.Status, referenceSite.Hop.FailureReason())
		}
	}

	cfg, reads := recordingDocuments(t, map[string]string{"https://x.test/r": "S: {type: string}\n"})
	table := bound(t, head+"components:\n  schemas:\n    A: {$ref: 'https://x.test/r#/S'}\n", cfg)
	assert.Equal(t, []string{"https://x.test/r"}, *reads)
	assert.Equal(t, reftable.Resolved, entryAt(t, table, "/components/schemas/A").Hop.Status)
}

// TestBind_AHeldDocumentMayDeclareAnothersURI pins documents held together:
// both are read, as neither is read before the other, the URI one of them
// declares names its schema, and the other, read for nothing, is reached by no
// pass that remains, in either declaration order.
func TestBind_AHeldDocumentMayDeclareAnothersURI(t *testing.T) {
	t.Parallel()
	docs := map[string]string{
		"https://x.test/u1": "S: {$id: 'https://x.test/u2', type: string}\n",
		"https://x.test/u2": "type: integer\n",
	}
	for _, schemas := range []string{
		"    A: {$ref: 'https://x.test/u1#/S'}\n    B: {$ref: 'https://x.test/u2'}\n",
		"    B: {$ref: 'https://x.test/u2'}\n    A: {$ref: 'https://x.test/u1#/S'}\n",
	} {
		cfg, reads := recordingDocuments(t, docs)
		table := bound(t, head+"components:\n  schemas:\n"+schemas, cfg)
		assert.Equal(t, []string{"https://x.test/u1", "https://x.test/u2"}, *reads)
		u1 := docNamed(t, table, "https://x.test/u1")
		assert.Equal(t, reftable.DocumentPointer{Doc: u1, Pointer: "/S"}, entryAt(t, table, "/components/schemas/B").Hop.Target)
		assert.True(t, table.Document(docNamed(t, table, "https://x.test/u2")).Unreached)
	}
}

// TestBind_ARefusedURIADocumentDeclaresIsAnIdentifier pins the same for a URI
// the refusal would answer first: it is judged only once no document declares it.
func TestBind_ARefusedURIADocumentDeclaresIsAnIdentifier(t *testing.T) {
	t.Parallel()
	cfg, _ := recordingDocuments(t, map[string]string{"o.yaml": "S: {$id: 'https://x.test/s', type: string}\n"})
	cfg.Refuse = func(uri string) error {
		if uri == "https://x.test/s" {
			return errors.New("refused")
		}
		return nil
	}
	table := bound(t, head+"components:\n  schemas:\n    A: {$ref: 'https://x.test/s'}\n    Z: {$ref: 'o.yaml'}\n", cfg)
	assert.Equal(t, reftable.Resolved, entryAt(t, table, "/components/schemas/A").Hop.Status)
}

// TestBind_ALocationADocumentDeclaresIsThatIdentifier pins the pass that does
// not remain: a reference answered as a location, read before a document
// declaring that URI, is answered again as the identifier, and the document the
// first answer read holds nothing the table does, so it is marked unreached.
func TestBind_ALocationADocumentDeclaresIsThatIdentifier(t *testing.T) {
	t.Parallel()
	docs := map[string]string{
		"/a.yaml": "S: {type: integer}\n",
		"/z.yaml": "S: {$id: 'a.yaml', $defs: {T: {type: string}}}\n",
	}
	src := head + "components:\n  schemas:\n    A: {$ref: 'a.yaml#/$defs/T'}\n    Z: {$ref: 'z.yaml#/S'}\n"
	cfg := resolving
	cfg.Open = func(name, _ string) (*yaml.Node, error) { return openapitest.YAMLDocument(t, docs[name]), nil }
	table := bound(t, src, cfg)

	referenceSite := entryAt(t, table, "/components/schemas/A")
	require.Equal(t, reftable.Resolved, referenceSite.Hop.Status, referenceSite.Hop.FailureReason())
	assert.Equal(t, reftable.DocumentPointer{Doc: docNamed(t, table, "/z.yaml"), Pointer: "/S/$defs/T"}, referenceSite.Hop.Target)
	assert.True(t, table.Document(docNamed(t, table, "/a.yaml")).Unreached)
	assert.False(t, table.Document(docNamed(t, table, "/z.yaml")).Unreached)
}

// TestBind_TheSourceDeclaresOnceWhateverThePasses pins that the source's own
// identifiers are read once, though each pass walks it again: a URI only another
// document declares runs a second pass, and the source's $id and plain name
// still answer there rather than reading as declared twice.
func TestBind_TheSourceDeclaresOnceWhateverThePasses(t *testing.T) {
	t.Parallel()
	cfg, _ := recordingDocuments(t, map[string]string{"o.yaml": "T: {$id: 'https://x.test/t', type: string}\n"})
	table := bound(t, head+"components:\n  schemas:\n    S: {$id: 'https://x.test/s', type: string}\n"+
		"    H: {$anchor: here, type: string}\n    A: {$ref: 'https://x.test/s'}\n    B: {$ref: '#here'}\n"+
		"    O: {$ref: 'o.yaml#/T'}\n    C: {$ref: 'https://x.test/t'}\n", cfg)

	for site, want := range map[jsontext.Pointer]reftable.DocumentPointer{
		"/components/schemas/A": {Doc: reftable.Source, Pointer: "/components/schemas/S"},
		"/components/schemas/B": {Doc: reftable.Source, Pointer: "/components/schemas/H"},
		"/components/schemas/C": {Doc: docNamed(t, table, "o.yaml"), Pointer: "/T"},
	} {
		referenceSite := entryAt(t, table, site)
		require.Equal(t, reftable.Resolved, referenceSite.Hop.Status, "%s: %s", site, referenceSite.Hop.FailureReason())
		assert.Equal(t, want, referenceSite.Hop.Target, "%s", site)
	}
}

// TestBind_ADocumentNoPassReachesDeclaresNothing pins the document a pass read
// as a location before another declared that URI. Once no pass reaches it, what
// it declares answers for nothing, so a URI it and a reached document declare
// names the reached one's, and its merge past the bound is no answer of the
// table, in either order.
func TestBind_ADocumentNoPassReachesDeclaresNothing(t *testing.T) {
	t.Parallel()
	var deep strings.Builder
	deep.WriteString("x-c0: &c0 {description: d}\n")
	for i := 1; i <= 70; i++ {
		fmt.Fprintf(&deep, "x-c%d: &c%d {<<: *c%d}\n", i, i, i-1)
	}
	docs := map[string]string{
		"/a.yaml": deep.String() + "T: {$id: 'https://x.test/u', type: integer}\nW: {<<: *c70}\n",
		"/z.yaml": "S: {$id: 'a.yaml', T: {type: boolean}, $defs: {V: {$id: 'https://x.test/u', type: string}}}\n",
	}
	refs := []string{"    A: {$ref: 'a.yaml#/T'}\n", "    Z: {$ref: 'z.yaml#/S'}\n", "    U: {$ref: 'https://x.test/u'}\n"}
	for _, order := range [][]int{{0, 1, 2}, {2, 1, 0}} {
		src := head + "components:\n  schemas:\n"
		for _, i := range order {
			src += refs[i]
		}
		cfg := resolving
		cfg.Open = func(name, _ string) (*yaml.Node, error) { return openapitest.YAMLDocument(t, docs[name]), nil }
		table := bound(t, src, cfg)

		referenceSite := entryAt(t, table, "/components/schemas/U")
		require.Equal(t, reftable.Resolved, referenceSite.Hop.Status, referenceSite.Hop.FailureReason())
		assert.Equal(t, reftable.DocumentPointer{Doc: docNamed(t, table, "/z.yaml"), Pointer: "/S/$defs/V"}, referenceSite.Hop.Target)
		assert.True(t, table.Document(docNamed(t, table, "/a.yaml")).Unreached)
		assert.False(t, table.Truncated(), "a merge past the bound where nothing is reached decides nothing")
	}
}

// TestBind_AReadingNoPassSettlesCountsEveryDocument pins the input no pass
// settles: a document reached only through a URI it declares a second time.
// Counted, it is not reached, and uncounted, it is, so once a pass would return
// to what one read before, every document read counts and the passes end, the
// URI naming neither schema, in either order.
func TestBind_AReadingNoPassSettlesCountsEveryDocument(t *testing.T) {
	t.Parallel()
	docs := map[string]string{
		"/e.yaml":        "A: {type: string}\nU: {$id: 'https://x.test/u', properties: {p: {$ref: 'file:///d.yaml#/D'}}}\n",
		"file:///d.yaml": "D: {$id: 'https://x.test/u', type: integer}\n",
	}
	refs := []string{"    X: {$ref: 'https://x.test/u'}\n", "    Y: {$ref: 'e.yaml#/A'}\n"}
	for _, order := range [][]int{{0, 1}, {1, 0}} {
		src := head + "components:\n  schemas:\n"
		for _, i := range order {
			src += refs[i]
		}
		cfg := resolving
		cfg.Open = func(name, _ string) (*yaml.Node, error) { return openapitest.YAMLDocument(t, docs[name]), nil }
		cfg.Limit = budget.AtMost(1 << 16)
		table := bound(t, src, cfg)

		require.False(t, table.Exhausted(), "the passes end within the budget")
		assert.Equal(t, reftable.DuplicateID, entryAt(t, table, "/components/schemas/X").Hop.Reason)
	}
}

// TestBind_AURIASecondDocumentDeclaresNamesNeither pins that a URI answers from
// every document read, not from the nearest: however deep the second declaration
// lies, in a later pass than the first, the URI names neither, as two in one
// document do, rather than whichever was read first.
func TestBind_AURIASecondDocumentDeclaresNamesNeither(t *testing.T) {
	t.Parallel()
	const uri = "https://x.test/same"
	tests := []struct {
		name, schemas string
		docs          map[string]string
	}{
		{"the source and a document", "    Own: {$id: '" + uri + "'}\n    R: {$ref: '" + uri + "'}\n    O: {$ref: 'o.yaml#/S'}\n",
			map[string]string{"o.yaml": "S: {$id: '" + uri + "'}\n"}},
		{"two documents a pass apart", "    R: {$ref: '" + uri + "'}\n    O: {$ref: 'o.yaml#/S'}\n",
			map[string]string{"o.yaml": "S: {$id: '" + uri + "'}\nN: {$ref: 'p.yaml#/S'}\n", "p.yaml": "S: {$id: '" + uri + "'}\n"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, _ := recordingDocuments(t, tc.docs)
			table := bound(t, head+"components:\n  schemas:\n"+tc.schemas+"    Z: {$ref: 'o.yaml#/N'}\n", cfg)
			assert.Equal(t, reftable.DuplicateID, entryAt(t, table, "/components/schemas/R").Hop.Reason)
		})
	}
}

// TestBind_ADocumentOnlyAnIdentifierReachesIsReached pins the other side: a
// document no reference names by location any more, that a URI it declares still
// names, holds what the table does, so it stays reached.
func TestBind_ADocumentOnlyAnIdentifierReachesIsReached(t *testing.T) {
	t.Parallel()
	docs := map[string]string{
		"/a.yaml": "S: {$id: 'https://x.test/u', type: integer}\n",
		"/z.yaml": "S: {$id: 'a.yaml', $defs: {T: {type: string}}}\n",
	}
	src := head + "components:\n  schemas:\n    A: {$ref: 'a.yaml#/$defs/T'}\n    U: {$ref: 'https://x.test/u'}\n" +
		"    Z: {$ref: 'z.yaml#/S'}\n"
	cfg := resolving
	cfg.Open = func(name, _ string) (*yaml.Node, error) { return openapitest.YAMLDocument(t, docs[name]), nil }
	table := bound(t, src, cfg)

	doc := docNamed(t, table, "/a.yaml")
	referenceSite := entryAt(t, table, "/components/schemas/U")
	require.Equal(t, reftable.Resolved, referenceSite.Hop.Status, referenceSite.Hop.FailureReason())
	assert.Equal(t, reftable.DocumentPointer{Doc: doc, Pointer: "/S"}, referenceSite.Hop.Target)
	assert.False(t, table.Document(doc).Unreached)
}

// TestBind_DeclarationOrderReachesNoAnswer holds the rounds to their claim on one
// tangle: each document names the next by a URI the one after it declares.
func TestBind_DeclarationOrderReachesNoAnswer(t *testing.T) {
	t.Parallel()
	docs := map[string]string{
		"/a.yaml": "S: {$id: 'https://x.test/b', $defs: {D: {type: string}}}\n",
		"/b.yaml": "S: {$ref: 'https://x.test/b#/$defs/D'}\n",
		"/c.yaml": "S: {$id: 'https://x.test/a', $defs: {D: {type: string}}}\n",
	}
	refs := []string{"    A: {$ref: 'b.yaml#/S'}\n", "    B: {$ref: 'a.yaml#/S'}\n", "    C: {$ref: 'c.yaml#/S'}\n",
		"    D: {$ref: 'https://x.test/a'}\n"}
	answers := make([][]reftable.Status, 0, 3)
	for _, order := range [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}, {1, 3, 0, 2}} {
		src := head + "components:\n  schemas:\n"
		for _, i := range order {
			src += refs[i]
		}
		cfg := resolving
		cfg.Open = func(name, _ string) (*yaml.Node, error) { return openapitest.YAMLDocument(t, docs[name]), nil }
		table := bound(t, src, cfg)
		entries := table.SchemaRefs()
		got := make([]reftable.Status, 0, len(entries))
		for _, referenceSite := range entries {
			got = append(got, referenceSite.Hop.Status)
		}
		answers = append(answers, got)
	}
	assert.True(t, slices.Equal(answers[0], answers[1]) && slices.Equal(answers[1], answers[2]), "%v", answers)
}

// TestBind_LandsOnTheAnchorAnotherDocumentsDynamicRefNames pins that an expansion
// reads as a reference does: a schema another document holds is built only where
// something lands on it, so one nothing but a $dynamicRef reaches is landed on,
// and what it holds is read. Two declarations name no target, so neither is, a
// name declared nowhere, or a $dynamicRef that is no string, lands nowhere, and
// a pointer is the $ref it spells, landing as one.
func TestBind_LandsOnTheAnchorAnotherDocumentsDynamicRefNames(t *testing.T) {
	t.Parallel()
	const entry = "    E: {$ref: 'o.yaml#/E'}\n"
	landed := func(t *testing.T, other string) (*reftable.ReferenceTargetTable, reftable.DocID, []jsontext.Pointer) {
		t.Helper()
		table := bound(t, head+"components:\n  schemas:\n"+entry, withDocuments(map[string]string{"o.yaml": other}))
		doc := docNamed(t, table, "o.yaml")
		var at []jsontext.Pointer
		for _, landing := range table.ExternalSchemaTargets() {
			if landing.At.Doc == doc && landing.At.Pointer != "/E" {
				at = append(at, landing.At.Pointer)
			}
		}
		return table, doc, at
	}

	table, doc, at := landed(t, "E: {$dynamicRef: '#n'}\nT: {$dynamicAnchor: n, properties: {p: {$ref: '#/U'}}}\nU: {type: string}\n")
	assert.Contains(t, at, jsontext.Pointer("/T"))
	for _, landing := range table.ExternalSchemaTargets() {
		if landing.At.Pointer == "/T" {
			assert.True(t, landing.Reached, "the expansion reaches it, so what reads a reached schema reads it")
			assert.Equal(t, reftable.DocumentPointer{Doc: doc, Pointer: "/E"}, landing.Site)
		}
	}
	referenceSite, ok := table.SchemaRefAt(reftable.DocumentPointer{Doc: doc, Pointer: "/T/properties/p"})
	require.True(t, ok, "what the anchor's schema holds is read")
	assert.Equal(t, reftable.Resolved, referenceSite.Hop.Status, referenceSite.Hop.FailureReason())

	source := bound(t, head+"components:\n  schemas:\n    D: {$dynamicRef: '#n'}\n    T: {$dynamicAnchor: n}\n", self)
	assert.Empty(t, source.ExternalSchemaTargets(), "the source's schemas are the model's own")

	for name, other := range map[string]string{
		"declared twice":   "E: {$dynamicRef: '#n'}\nT: {$dynamicAnchor: n}\nU: {$dynamicAnchor: n}\n",
		"declared nowhere": "E: {$dynamicRef: '#n'}\n",
		"no string":        "E: {$dynamicRef: [n]}\nT: {$dynamicAnchor: n}\n",
	} {
		_, _, at := landed(t, other)
		assert.Empty(t, at, name)
	}

	// A pointer names no anchor, so it is the $ref it spells, and lands as one.
	_, _, at = landed(t, "E: {$dynamicRef: '#/T'}\nT: {$dynamicAnchor: n}\n")
	assert.Equal(t, []jsontext.Pointer{"/T"}, at, "a pointer")
}

// TestDynamicAnchor_CountsWhatADocumentDeclares pins the count an expansion
// rests on. An alias and a `<<` merge key each hand a position the anchor another
// wrote, and the parser reads both as declaring it, so a count of what is spelled
// would report one where the document has two; a key written twice declares its
// last. A $dynamicAnchor in an example or an extension declares nothing, and one
// under an $id counts, since dynamic scope can reach it.
func TestDynamicAnchor_CountsWhatADocumentDeclares(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, schemas string
		want          []jsontext.Pointer
	}{
		{"an alias re-declares at its own position", "    A: &a {$dynamicAnchor: t}\n    B: *a\n",
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"}},
		{"a merge key does too", "    A: &a {$dynamicAnchor: t}\n    B: {<<: *a, description: d}\n",
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"}},
		{"an explicit key takes precedence over the merged one", "    A: &a {$dynamicAnchor: t}\n    B: {<<: *a, $dynamicAnchor: o}\n",
			[]jsontext.Pointer{"/components/schemas/A"}},
		{"a key written twice declares its last", "    A: {$dynamicAnchor: o, $dynamicAnchor: t}\n",
			[]jsontext.Pointer{"/components/schemas/A"}},
		{"an example declares nothing", "    A: {example: {$dynamicAnchor: t}}\n", nil},
		{"one under an $id counts", "    A: {$id: 'https://x.test/a', $dynamicAnchor: t}\n    B: {$dynamicAnchor: t}\n",
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"}},
		{"a value that is no name declares nothing", "    A: {$dynamicAnchor: [t]}\n", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			anchor := bound(t, head+"components:\n  schemas:\n"+tc.schemas, self).DynamicAnchor(reftable.Source, "t")
			assert.True(t, anchor.Complete)
			assert.Equal(t, len(tc.want), anchor.Count)
			if len(tc.want) > 0 {
				assert.Equal(t, slices.Min(tc.want), anchor.Site.Pointer, "the first in pointer order")
			}
		})
	}
}

// TestDynamicAnchor_ANullAnchorNamesNothing pins that a null $dynamicAnchor, in
// each of its spellings, is the keyword left out, where its text would be a name
// a $dynamicRef could spell. A quoted one is that name.
func TestDynamicAnchor_ANullAnchorNamesNothing(t *testing.T) {
	t.Parallel()
	table := bound(t, head+"components:\n  schemas:\n    A: {$dynamicAnchor: null}\n    B: {$dynamicAnchor: ~}\n"+
		"    C: {$dynamicAnchor: Null}\n    D: {$dynamicAnchor: }\n    E: {$dynamicAnchor: \"null\"}\n", self)
	want := map[string]reftable.DynamicAnchor{
		"null": {Site: reftable.DocumentPointer{Doc: reftable.Source, Pointer: "/components/schemas/E"}, Count: 1, Complete: true},
		"Null": {Complete: true},
	}
	for name, anchor := range want {
		assert.Equal(t, anchor, table.DynamicAnchor(reftable.Source, name), "$dynamicAnchor %q", name)
	}
}

// anchoredPastTheBound writes a document with one $dynamicAnchor and a schema
// merging through a chain deeper than the view expands.
func anchoredPastTheBound() string {
	var b strings.Builder
	b.WriteString(head + "x-c0: &c0 {description: d}\n")
	for i := 1; i <= 70; i++ {
		fmt.Fprintf(&b, "x-c%d: &c%d {<<: *c%d}\n", i, i, i-1)
	}
	b.WriteString("components:\n  schemas:\n    A: {$dynamicAnchor: t}\n    B: {<<: *c70}\n")
	return b.String()
}

// TestDynamicAnchor_SaysWhenTheCountProvesNothing pins that a read a merge past
// the bound stopped, or the budget, does not pass for whole, since an undercount
// reads as the one declaration an expansion needs. A merge past the bound outside
// a schema hides none, and a nil table knows of none.
func TestDynamicAnchor_SaysWhenTheCountProvesNothing(t *testing.T) {
	t.Parallel()
	const anchored = "components:\n  schemas:\n    A: {$dynamicAnchor: t}\n"
	shallow := head + "x-m: &m {description: d}\n" + anchored + "    B: {<<: *m}\n"
	assert.True(t, bound(t, shallow, self).DynamicAnchor(reftable.Source, "t").Complete, "a merge within the bound hides nothing")

	past := bound(t, anchoredPastTheBound(), self).DynamicAnchor(reftable.Source, "t")
	assert.Equal(t, 1, past.Count)
	assert.False(t, past.Complete, "a schema past the bound may declare a second")

	outside := bound(t, strings.Replace(anchoredPastTheBound(), "    B: {<<: *c70}\n", "  responses:\n    R: {<<: *c70}\n", 1),
		self)
	require.True(t, outside.Truncated(), "the response merges past the bound")
	assert.True(t, outside.DynamicAnchor(reftable.Source, "t").Complete, "a response past the bound declares no anchor")

	assert.False(t, bound(t, head+anchored, budgetConfig(budget.AtMost(4))).DynamicAnchor(reftable.Source, "t").Complete,
		"nor does a read the budget stopped")

	referenceSite := entryAt(t, bound(t, anchoredPastTheBound()+"    C: {$ref: '#ghost'}\n", self), "/components/schemas/C")
	assert.Equal(t, reftable.MergeBound, referenceSite.Hop.Reason, "a name none declares may be past the bound")

	var none *reftable.ReferenceTargetTable
	assert.Equal(t, reftable.DynamicAnchor{Complete: true}, none.DynamicAnchor(reftable.Source, "t"))
}

// TestResource_NamesTheRootOfAPositionsResource pins what takes the place of a
// walk of every key on the way down: only a schema's $id starts a resource, so
// a property named $id does not, raw YAML above a position does not, and an $id
// restating its document's does not, in the source and in a document of schemas
// alike. The position's own $id counts wherever it is, as one a $ref lands on
// is read as a schema.
func TestResource_NamesTheRootOfAPositionsResource(t *testing.T) {
	t.Parallel()
	table := resourcesTable(t)
	doc := docNamed(t, table, "o.yaml")
	for documentPointer, want := range map[reftable.DocumentPointer]reftable.DocumentPointer{
		{Pointer: "/components/schemas/P/properties/q"}:    {},
		{Pointer: "/components/schemas/I"}:                 {Pointer: "/components/schemas/I"},
		{Pointer: "/components/schemas/I/properties/q"}:    {Pointer: "/components/schemas/I"},
		{Pointer: "/components/schemas/Same/properties/q"}: {},
		{Pointer: "/x-e/k"}:                                {},
		{Pointer: "/x-e"}:                                  {Pointer: "/x-e"},
		{Doc: doc, Pointer: "/S/a/b"}:                      {Doc: doc, Pointer: "/S"},
		{Doc: doc, Pointer: "/T"}:                          {Doc: doc},
	} {
		root, known := table.Resource(documentPointer)
		assert.True(t, known, documentPointer.Pointer)
		assert.Equal(t, want, root, documentPointer.Pointer)
	}
	root, known := (*reftable.ReferenceTargetTable)(nil).Resource(reftable.DocumentPointer{Doc: doc, Pointer: "/a"})
	assert.Equal(t, reftable.DocumentPointer{Doc: doc}, root)
	assert.True(t, known)
}

// resourcesTable binds the resource tests' fixture: schemas whose $id starts a
// resource, names its document or is no schema's, and raw YAML holding one, in
// the source and in a document of schemas.
func resourcesTable(t *testing.T) *reftable.ReferenceTargetTable {
	t.Helper()
	return bound(t, head+"x-e: {$id: 'https://x.test/e', k: {type: string}}\ncomponents:\n  schemas:\n"+
		"    P: {properties: {$id: {type: string}, q: {type: string}}}\n"+
		"    I: {$id: 'https://x.test/i', properties: {q: {type: string}}}\n"+
		"    Same: {$id: 'spec.yaml', properties: {q: {type: string}}}\n"+
		"    O: {$ref: 'o.yaml#/S'}\n",
		withDocuments(map[string]string{"o.yaml": "S: {$id: 'https://x.test/o', a: {b: {type: string}}}\nT: {type: string}\n"}))
}

// TestBase_ReadsTheURIAReferenceResolvesAgainst pins, on the resource
// fixture, the base each position's references read against: its document's
// where no $id at or above it names another URI, and that $id's otherwise. A
// schema past the merge bound may hide an identifier, so its base is not known.
func TestBase_ReadsTheURIAReferenceResolvesAgainst(t *testing.T) {
	t.Parallel()
	table := resourcesTable(t)
	doc := docNamed(t, table, "o.yaml")
	source, other := table.Document(reftable.Source).Name, table.Document(doc).Name
	for documentPointer, want := range map[reftable.DocumentPointer]string{
		{Pointer: "/components/schemas/P/properties/q"}:    source,
		{Pointer: "/components/schemas/I"}:                 "https://x.test/i",
		{Pointer: "/components/schemas/I/properties/q"}:    "https://x.test/i",
		{Pointer: "/components/schemas/Same/properties/q"}: source,
		{Pointer: "/x-e/k"}:                                source,
		{Pointer: "/x-e"}:                                  "https://x.test/e",
		{Doc: doc, Pointer: "/S/a/b"}:                      "https://x.test/o",
		{Doc: doc, Pointer: "/T"}:                          other,
	} {
		base, known := table.Base(documentPointer)
		assert.True(t, known, documentPointer.Pointer)
		assert.Equal(t, want, base, documentPointer.Pointer)
	}
	base, known := (*reftable.ReferenceTargetTable)(nil).Base(reftable.DocumentPointer{})
	assert.Empty(t, base)
	assert.False(t, known)

	deep := bound(t, deepMerge(), self)
	_, known = deep.Base(documentPointerAt("/components/schemas/A"))
	assert.False(t, known, "past the merge bound")
	_, known = deep.Base(documentPointerAt("/components/schemas/B"))
	assert.True(t, known, "within it")
}

// TestDynamicFragment_ReadsAPlainFragment pins what a $dynamicRef can spell:
// a plain-name fragment, after any URI part, which a dynamic one names its
// anchor by.
func TestDynamicFragment_ReadsAPlainFragment(t *testing.T) {
	t.Parallel()
	for ref, want := range map[string]string{"#a": "a", "#my%2Danchor": "my-anchor", "#a+b": "a+b", "o.yaml#a": "a"} {
		name, _, ok := reftable.DynamicFragment(ref)
		assert.True(t, ok, ref)
		assert.Equal(t, want, name, ref)
	}
	for _, ref := range []string{"a", "#", "#/a", "o.yaml#/a", "#%zz"} {
		_, why, ok := reftable.DynamicFragment(ref)
		assert.False(t, ok, ref)
		assert.NotEmpty(t, why, ref)
	}
}

// TestRecursiveAnchor_CountsWhatADocumentDeclares pins what a $recursiveRef's
// expansion reads: each schema declaring `$recursiveAnchor` as the boolean
// true where its dialect defines the keyword (DialectRule.Recursive), an alias
// re-declaring at its own position, and neither false, a string, nor one in a
// dialect defining no such keyword; and whether a resource holding one reaches
// another, as the document's reaches I's, nested in it. A read past the merge
// bound proves nothing.
func TestRecursiveAnchor_CountsWhatADocumentDeclares(t *testing.T) {
	t.Parallel()
	const d2019 = "'https://json-schema.org/draft/2019-09/schema'"
	recursive := self
	recursive.Dialect = func(_, dialect string) reftable.DialectRule {
		return reftable.DialectRule{Recursive: dialect == strings.Trim(d2019, "'")}
	}
	table := bound(t, head+"components:\n  schemas:\n"+
		"    T: &t {$schema: "+d2019+", $recursiveAnchor: true}\n    A: *t\n"+
		"    F: {$schema: "+d2019+", $recursiveAnchor: false}\n"+
		"    S: {$schema: "+d2019+", $recursiveAnchor: 'true'}\n"+
		"    N: {$schema: "+d2019+", properties: {p: {$recursiveAnchor: true}}}\n"+
		"    I: {$schema: "+d2019+", $id: 'https://example.com/i', properties: {p: {$recursiveAnchor: true}}}\n"+
		"    D7: {$schema: 'http://json-schema.org/draft-07/schema#', $id: 'https://example.com/d', $recursiveAnchor: true}\n"+
		"    Z: {$id: 'https://example.com/z', $recursiveAnchor: true}\n", recursive)
	for at, want := range map[jsontext.Pointer]bool{
		"/components/schemas/T": true, "/components/schemas/A": true, "/components/schemas/N/properties/p": true,
		"/components/schemas/I/properties/p": true, "/components/schemas/F": false, "/components/schemas/S": false,
		"/components/schemas/N": false, "/components/schemas/D7": false, "/components/schemas/Z": false,
	} {
		declared, _, known := table.RecursiveAnchor(reftable.DocumentPointer{Pointer: at})
		assert.Equal(t, want, declared, at)
		assert.True(t, known)
	}
	_, reached, _ := table.RecursiveAnchor(reftable.DocumentPointer{Pointer: "/components/schemas/I"})
	assert.True(t, reached, "I's resource is nested in the document's, which holds a declaration")
	_, reached, _ = table.RecursiveAnchor(reftable.DocumentPointer{})
	assert.False(t, reached, "no other resource holding one reaches the document's")

	past := strings.Replace(anchoredPastTheBound(), "    A: {$dynamicAnchor: t}\n",
		"    A: {$schema: "+d2019+", $recursiveAnchor: true}\n", 1)
	declared, _, known := bound(t, past, recursive).RecursiveAnchor(reftable.DocumentPointer{Pointer: "/components/schemas/A"})
	assert.True(t, declared)
	assert.False(t, known, "a schema past the bound may declare a second")

	var none *reftable.ReferenceTargetTable
	declared, reached, known = none.RecursiveAnchor(reftable.DocumentPointer{Pointer: "/components/schemas/A"})
	assert.False(t, declared)
	assert.False(t, reached)
	assert.True(t, known)
}

// TestLandDynamic_LandsWhereTheRefItSpellsWould pins what a dynamic reference
// lands on, as the $ref it spells would: a draft's `definitions` entry
// declaring a $dynamicRef's one anchor, which the model holds no schema for,
// so the table builds one there; nothing for a name declared twice; and no
// second schema where the model holds one already, as at the component a
// $recursiveRef's "#" names under its `$id`.
func TestLandDynamic_LandsWhereTheRefItSpellsWould(t *testing.T) {
	t.Parallel()
	const d7, d2019 = "http://json-schema.org/draft-07/schema#", "https://json-schema.org/draft/2019-09/schema"
	cfg := self
	cfg.Dialect = func(_, dialect string) reftable.DialectRule {
		return reftable.DialectRule{Definitions: dialect == d7, Recursive: dialect == d2019}
	}
	landed := func(schemas string) []jsontext.Pointer {
		landings := bound(t, head+"components:\n  schemas:\n"+schemas, cfg).ExternalSchemaTargets()
		out := make([]jsontext.Pointer, 0, len(landings))
		for _, landing := range landings {
			out = append(out, landing.At.Pointer)
		}
		return out
	}
	const outer = "    Outer: {$schema: '" + d7 + "', definitions: {Inner: {$dynamicAnchor: n}}}\n    D: {$dynamicRef: '#n'}\n"
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/Outer/definitions/Inner"}, landed(outer))
	assert.Empty(t, landed(outer+"    Twin: {$dynamicAnchor: n}\n"), "a name declared twice names no one schema")
	assert.Empty(t, landed("    T: {$schema: '"+d2019+"', $id: 'https://example.com/t', properties: {c: {$recursiveRef: '#'}}}\n"),
		"the model holds the component already")
}

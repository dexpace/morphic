// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/engine/docloader"
	"github.com/dexpace/morphic/ir"
)

// deepMergeSpec holds a schema in its document's resource, one under an $id, and
// one merging through a chain past the view's bound, built rather than spelled
// since it is 70 hops long.
var deepMergeSpec = func() string {
	var builder strings.Builder
	builder.WriteString("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\nx-c0: &c0 {$id: 'https://x.test/deep'}\n")
	for i := 1; i <= 70; i++ {
		fmt.Fprintf(&builder, "x-c%d: &c%d {<<: *c%d}\n", i, i, i-1)
	}
	builder.WriteString("components:\n  schemas:\n    Plain: {type: string}\n")
	builder.WriteString("    Held: {$id: 'https://x.test/held', $defs: {d: {type: string}}}\n    Deep: {<<: *c70}\n")
	return builder.String()
}()

// TestSameResource_SaysWhyTwoPositionsMayLieInTwo pins the answer's three
// answers: two schemas in one resource, their document's or one an $id starts,
// two an $id between puts in two, and one a merge past the bound may hide an
// identifier above, which must not read as none.
func TestSameResource_SaysWhyTwoPositionsMayLieInTwo(t *testing.T) {
	t.Parallel()
	lowerer, diags := LoweredFor(t, deepMergeSpec)
	openapitest.RequireNoErrorDiags(t, diags)
	for _, testCase := range []struct {
		from, at jsontext.Pointer
		want     string
	}{
		{"/components/schemas/Plain", "/components/schemas/Plain", ""},
		{"/components/schemas/Held/$defs/d", "/components/schemas/Held", ""},
		{"/components/schemas/Plain", "/components/schemas/Held/$defs/d", "puts the two in different schema resources"},
		{"/components/schemas/Held", "/components/schemas/Plain", "puts the two in different schema resources"},
		{"/components/schemas/Deep", "/components/schemas/Plain", "may hide an identifier"},
		{"/components/schemas/Plain", "/components/schemas/Deep", "may hide an identifier"},
	} {
		why, ok := sameResource(lowerer.Ctx, reftable.DocumentPointer{Pointer: testCase.from}, reftable.DocumentPointer{Pointer: testCase.at})
		assert.Equal(t, testCase.want == "", ok, "%s %s", testCase.from, testCase.at)
		assert.Contains(t, why, testCase.want, "%s %s", testCase.from, testCase.at)
	}
	two, diags := LoweredFor(t, openapitest.ComponentSpec("    A: {$id: 'https://x.test/a', $defs: {d: {}}}\n"+
		"    B: {$id: 'https://x.test/b', $defs: {d: {}}}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	_, ok := sameResource(two.Ctx, reftable.DocumentPointer{Pointer: "/components/schemas/A/$defs/d"},
		reftable.DocumentPointer{Pointer: "/components/schemas/B/$defs/d"})
	assert.False(t, ok, "two resources an $id each starts are two")
}

// TestDynamicHop_HopsOnlyWhenExactlyOneAnchorSiteIsNamed pins every way the
// chain walk can stop, since a wrong answer either expands what it should
// refuse or refuses what it should expand (#202).
//
// A hop needs a schema at the position, a $dynamicRef written on it, and
// exactly one site declaring the anchor it names, or a $ref site, whose chain
// it takes. Anything else ends the chain, and a chain that ends has no cycle
// and expands, the direction sites already err in. Hopping on any other count
// would pick an arbitrary branch, reporting a cycle the document does not
// have, or index an empty slice.
func TestDynamicHop_HopsOnlyWhenExactlyOneAnchorSiteIsNamed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, schemas, anchor string
		at                    jsontext.Pointer
		wantSites             int
		wantNext              jsontext.Pointer
	}{
		{
			name: "the anchor is declared twice, so it names no single target",
			schemas: "    A: {$dynamicAnchor: m, type: string}\n" +
				"    B: {$dynamicAnchor: m, type: integer}\n" +
				"    C: {$dynamicRef: '#m'}\n",
			at: "/components/schemas/C", anchor: "m", wantSites: 2,
		},
		{
			name: "it names no anchor, so it is the $ref it spells and hops where its chain ends",
			schemas: "    A: {type: string}\n    B: {$ref: '#/components/schemas/A'}\n" +
				"    C: {$dynamicRef: '#/components/schemas/B'}\n",
			at: "/components/schemas/C", wantNext: "/components/schemas/A",
		},
		{
			name:    "the component writes no $dynamicRef at all",
			schemas: "    C: {type: string}\n",
			at:      "/components/schemas/C",
		},
		{
			name:    "the position holds no schema",
			schemas: "    C: {type: string}\n",
			at:      "/components/schemas/C/properties/inner",
		},
		{
			name: "declared once, which is the only shape that hops",
			schemas: "    A: {$dynamicAnchor: m, type: string}\n" +
				"    C: {$dynamicRef: '#m'}\n",
			at: "/components/schemas/C", anchor: "m", wantSites: 1,
			wantNext: "/components/schemas/A",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			lowerer, diags := LoweredFor(t, openapitest.ComponentSpec(testCase.schemas))
			openapitest.RequireNoErrorDiags(t, diags)
			if testCase.anchor != "" {
				require.Equal(t, testCase.wantSites, lowerer.Ctx.DynamicAnchor(testCase.anchor).Count,
					"the fixture must set up the case it is named for")
			}

			next, hops := dynamicHop(lowerer.Ctx, reftable.DocumentPointer{Pointer: testCase.at})

			assert.Equal(t, testCase.wantNext != "", hops)
			assert.Equal(t, testCase.wantNext, next.Pointer)
		})
	}
}

// TestResolvesAt_AnswersAsResolvePointerDoes pins that the answer an
// expansion asks is resolvePointer's own, at every landing the bindings of the
// dynamic-ref and schema-identifiers cases make, and at each site and target
// of their $refs.
func TestResolvesAt_AnswersAsResolvePointerDoes(t *testing.T) {
	t.Parallel()
	asked := 0
	for _, name := range []string{"dynamic-ref", "schema-identifiers"} {
		data, err := os.ReadFile(filepath.Join("../../../../testdata/conformance/openapi", name+".yaml"))
		require.NoError(t, err)
		lowerer, _ := LoweredFor(t, string(data))
		table := lowerer.Ctx.Bindings().Table()
		positions := []reftable.DocumentPointer{}
		for _, landing := range table.RawSchemaTargets() {
			positions = append(positions, landing.At)
		}
		for _, referenceSite := range table.SchemaRefs() {
			positions = append(positions, referenceSite.Site, referenceSite.Hop.Target)
		}
		for _, at := range positions {
			there, read := schemactx.InDocument(lowerer.Ctx, at.Doc)
			want := false
			if read {
				_, want = resolvePointer(there, lowerer.Types, at.Pointer, lowerer.Ctx.Statements().At(at))
			}
			assert.Equal(t, want, resolvesAt(lowerer.Ctx, at), "%s: %v", name, at)
			asked++
		}
	}
	assert.Positive(t, asked)
}

// TestBases_AnUnknownBaseIsNoMatch pins the three readers comparing bases where
// a $ref is written alike: past the merge bound a schema on the way may hide an
// $id, so a base the bindings cannot tell matches none, though both would read
// as the document's. Twin, written as Plain is in the document's resource,
// matches it at each. Deep's own $refs are reported unresolved, for the same
// reason, and nothing else is.
func TestBases_AnUnknownBaseIsNoMatch(t *testing.T) {
	t.Parallel()
	const body = "\n      type: object\n      properties: {p: {type: array, items: {$ref: '#/components/schemas/Item'}}}\n" +
		"      allOf: [{not: {$ref: '#/components/schemas/Item'}}]\n"
	src := strings.Replace(deepMergeSpec, "    Deep: {<<: *c70}\n",
		"    Item: {type: string}\n    Plain:"+body+"    Twin:"+body+"    Deep:\n      <<: *c70"+body, 1)
	lowerer, diags := LoweredFor(t, src)
	var unresolved []jsontext.Pointer
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityError {
			unresolved = append(unresolved, diagnostic.Provenance.Pointer)
		}
	}
	assert.ElementsMatch(t, []jsontext.Pointer{"/components/schemas/Deep/properties/p/items",
		"/components/schemas/Deep/allOf/0/not"}, unresolved, "%+v", diags)
	at := func(name string) *oas3.JSONSchema[oas3.Referenceable] {
		schemaRef := lowerer.Ctx.Bindings().SchemaAt(reftable.DocumentPointer{Pointer: jsontext.Pointer("/components/schemas/" + name + "/properties/p")})
		require.NotNil(t, schemaRef, name)
		return schemaRef
	}
	entry := func(name string) allOfEntry {
		schema := lowerer.Ctx.Statements().At(reftable.DocumentPointer{Pointer: jsontext.Pointer("/components/schemas/" + name)}).Schema
		return allOfEntries(lowerer.Ctx, schema, "").entries[0]
	}
	prov := func(name string) ir.Provenance {
		return lowerer.Ctx.Place().At(jsontext.Pointer("/components/schemas/" + name + "/properties/p"))
	}
	fields := modelFields{loweringContext: lowerer.Ctx, types: lowerer.Types}

	assert.True(t, sameText(lowerer.Ctx, lowerer.Ctx.Statements().Of(at("Plain")), lowerer.Ctx.Statements().Of(at("Twin"))))
	assert.False(t, sameText(lowerer.Ctx, lowerer.Ctx.Statements().Of(at("Plain")), lowerer.Ctx.Statements().Of(at("Deep"))))
	plain, deep := entry("Plain"), entry("Deep")
	assert.True(t, readsAtPosition(lowerer.Ctx, plain.schema.Schema, plain.pointer))
	assert.False(t, readsAtPosition(lowerer.Ctx, deep.schema.Schema, deep.pointer))
	assert.True(t, fields.DeclarationsEquivalent(prov("Plain"), prov("Twin")))
	assert.False(t, fields.DeclarationsEquivalent(prov("Plain"), prov("Deep")))
}

// TestUnresolvedRoot_SaysWhatHoldsNoSchema pins why a $recursiveRef whose
// resource's root holds no schema is kept: at a document's root, what an
// identifier would change, and elsewhere, where it is.
func TestUnresolvedRoot_SaysWhatHoldsNoSchema(t *testing.T) {
	t.Parallel()
	assert.Contains(t, unresolvedRoot(reftable.DocumentPointer{}), "under an identifier of its own")
	assert.Equal(t, `"#" names "/x", where no schema could be built`, unresolvedRoot(reftable.DocumentPointer{Doc: 1, Pointer: "/x"}))
}

// TestResolvesAt_ResolvesNothingInADocumentTheCompileDidNotRead pins the answer
// at a position of a document the bindings read and the compile does not list
// beside the source: no reference resolves there, as resolveAt reads it.
func TestResolvesAt_ResolvesNothingInADocumentTheCompileDidNotRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ext.yaml"), []byte("X: {type: string}\n"), 0o600))
	doc, _, err := load.Load(t.Context(), 0, compilers.Source{Path: filepath.Join(dir, "root.yaml"),
		Data: []byte(openapitest.ComponentSpec("    A: {$ref: './ext.yaml#/X'}\n"))}, load.Options{Reader: docloader.Default{}})
	require.NoError(t, err)
	require.NotNil(t, doc)
	read := LowererOver(servicectx.New(0, doc, servicectx.Policy{}))
	referenceSite, ok := read.Ctx.Bindings().Table().SchemaRefAt(reftable.DocumentPointer{Pointer: "/components/schemas/A"})
	require.True(t, ok)
	require.True(t, resolvesAt(read.Ctx, referenceSite.Hop.Target), "sanity: the document the compile read resolves")
	none := *doc
	none.ExternalDocuments = load.ExternalDocuments{}
	assert.False(t, resolvesAt(LowererOver(servicectx.New(0, &none, servicectx.Policy{})).Ctx, referenceSite.Hop.Target))
}

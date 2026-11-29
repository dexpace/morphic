// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/speakeasy-api/openapi/marshaller"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// TestAnnotations_SiteOverridesReferent pins the precedence rule of
// docs/compilers/openapi.md#ref-use-site at the one place it is now decided. An
// annotation written beside a $ref describes the position; the target's is the
// fallback, not the winner.
func TestAnnotations_SiteOverridesReferent(t *testing.T) {
	t.Parallel()
	ref := &oas3.Schema{Description: new("SiteDesc")}
	tgt := &oas3.Schema{Description: new("TargetDesc"), Deprecated: new(true)}

	got, diags := Read(SchemaPositionAnnotationSources{Kind: Reference, Node: standaloneSchema(ref), Referents: []*statement.Schema{standaloneSchema(tgt)}}, "/p", sourced(0))

	assert.Empty(t, diags)
	assert.Equal(t, "SiteDesc", got.Docs.Description, "the site's own description wins")
	assert.True(t, got.Deprecated, "and an annotation only the target declares still inherits")
}

// TestAnnotations_DeclarationIgnoresAnyReferent is the other half of the fork: a
// declaration has no target, so a referent handed to it is not consulted.
// Without this the kind field could be dropped and the site test above would
// still pass.
func TestAnnotations_DeclarationIgnoresAnyReferent(t *testing.T) {
	t.Parallel()
	node := &oas3.Schema{Description: new("OwnDesc")}
	stray := &oas3.Schema{Title: new("StraySummary"), Deprecated: new(true)}

	got, _ := Read(SchemaPositionAnnotationSources{Kind: Declaration, Node: standaloneSchema(node), Referents: []*statement.Schema{standaloneSchema(stray)}}, "/p", sourced(0))

	assert.Equal(t, "OwnDesc", got.Docs.Description)
	assert.Empty(t, got.Docs.Summary, "a declaration inherits nothing, whatever it is handed")
	assert.False(t, got.Deprecated)
}

// TestAnnotations_AFoldedEntryReadsAsTheSiteDoes pins what a foldedEntry
// lends a site: each annotation it writes, read at its own pointer, under what
// the site writes itself, and over its referents.
func TestAnnotations_AFoldedEntryReadsAsTheSiteDoes(t *testing.T) {
	t.Parallel()
	node := schemaFromYAML(t, "description: site\nx-site: 1\n")
	foldedEntry := FoldedAllOfEntry{At: "/p/allOf/1", Node: standaloneSchema(schemaFromYAML(t, `description: voice
title: voice
deprecated: true
format: password
xml: {name: voiced}
example: 1
x-kept: 1
x-site: 1
not: {type: string}
`))}
	second := FoldedAllOfEntry{At: "/p/allOf/2", Node: standaloneSchema(schemaFromYAML(t, `example: 2
xml: {name: other}
x-kept: 2
$id: 'https://example.com/s'
discriminator: {propertyName: kind, x-d: 1}
`))}
	referent := schemaFromYAML(t, "title: referent\nexternalDocs: {url: 'https://x'}\n")

	got, _ := Read(SchemaPositionAnnotationSources{Kind: Reference, Node: standaloneSchema(node), FoldedAllOfEntries: []FoldedAllOfEntry{foldedEntry, second},
		Referents: []*statement.Schema{standaloneSchema(referent)}}, "/p", sourced(0))

	assert.Equal(t, "site", got.Docs.Description, "the site writes one")
	assert.Equal(t, "voice", got.Docs.Summary, "a voice is nearer than a referent")
	assert.Len(t, got.Docs.ExternalDocs, 1, "and a referent speaks where neither does")
	assert.True(t, got.Deprecated)
	assert.True(t, got.Sensitive)
	require.NotNil(t, got.XML)
	assert.Equal(t, "voiced", got.XML.Name, "the first to write it")
	require.Len(t, got.Examples, 1, "the first to write them")
	assert.Equal(t, jsontext.Pointer("/p"), got.Unmodeled["openapi:x-kept"].Provenance.Pointer,
		"two voices write it, so it is the site's, at the site's pointer")
	assert.Equal(t, jsontext.Pointer("/p/allOf/1/not"), got.Unmodeled["openapi:not"].Provenance.Pointer,
		"one voice writes it, at the pointer it is written at")
	assert.Equal(t, jsontext.Pointer("/p/x-site"), got.Unmodeled["openapi:x-site"].Provenance.Pointer,
		"the site writes it too, so it stays the site's own")
	assert.Contains(t, got.Unmodeled, "openapi:not")
	assert.NotContains(t, got.Unmodeled, "openapi:$id", "a voice's residue keeps what no fold reads")
	assert.NotContains(t, got.Unmodeled, "openapi:discriminator/x-d")
}

// TestSchemaPositionAnnotationSources_ChainIsNearestFirst pins the order
// everything a site falls back to is read in, and that a declaration has no
// referent in it.
func TestSchemaPositionAnnotationSources_ChainIsNearestFirst(t *testing.T) {
	t.Parallel()
	node, foldedEntry, referent := standaloneSchema(&oas3.Schema{}), standaloneSchema(&oas3.Schema{}), standaloneSchema(&oas3.Schema{})
	st := SchemaPositionAnnotationSources{Kind: Reference, Node: node, FoldedAllOfEntries: []FoldedAllOfEntry{{Node: foldedEntry}}, Referents: []*statement.Schema{referent}}
	assertSameSchemas(t, []*statement.Schema{node, foldedEntry, referent}, st.Chain())
	st.Kind = Declaration
	assertSameSchemas(t, []*statement.Schema{node, foldedEntry}, st.Chain())
}

// assertSameSchemas asserts got holds the schemas of want, in order.
func assertSameSchemas(t *testing.T, want, got []*statement.Schema) {
	t.Helper()
	require.Len(t, got, len(want))
	for i := range want {
		assert.Same(t, want[i], got[i], "schema %d", i)
	}
}

// TestAnnotations_RedactionFromTheSiteOrItsReferent pins how Read decides
// Sensitive. A reference site inherits its referent's redaction, as it inherits
// deprecation, and a format of its own cannot lift it: the two conjoin, and
// only a redaction is ever stated. A declaration consults no referent at all.
func TestAnnotations_RedactionFromTheSiteOrItsReferent(t *testing.T) {
	t.Parallel()
	password, byteFormat := &oas3.Schema{Format: new("password")}, &oas3.Schema{Format: new("byte")}
	for _, tc := range []struct {
		name string
		site SchemaPositionAnnotationSources
		want bool
	}{
		{"the site writes it", SchemaPositionAnnotationSources{Kind: Reference, Node: standaloneSchema(password)}, true},
		{"the referent writes it", SchemaPositionAnnotationSources{Kind: Reference, Node: standaloneSchema(&oas3.Schema{}), Referents: []*statement.Schema{standaloneSchema(password)}}, true},
		{"another format at the site", SchemaPositionAnnotationSources{Kind: Reference, Node: standaloneSchema(byteFormat), Referents: []*statement.Schema{standaloneSchema(password)}}, true},
		{"a declaration's stray referent", SchemaPositionAnnotationSources{Kind: Declaration, Node: standaloneSchema(&oas3.Schema{}), Referents: []*statement.Schema{standaloneSchema(password)}}, false},
		{"another format alone", SchemaPositionAnnotationSources{Kind: Reference, Node: standaloneSchema(byteFormat)}, false},
		{"neither", SchemaPositionAnnotationSources{Kind: Reference, Node: standaloneSchema(&oas3.Schema{}), Referents: []*statement.Schema{standaloneSchema(&oas3.Schema{})}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, diags := Read(tc.site, "/p", sourced(0))
			assert.Empty(t, diags)
			assert.Equal(t, tc.want, got.Sensitive)
		})
	}
	assert.False(t, DeclaresRedaction(nil), "a missing schema asks for nothing")
}

func TestAnnotations_ReadsEverySiteLocalAspect(t *testing.T) {
	t.Parallel()
	node := &oas3.Schema{
		Description: new("D"),
		XML:         &oas3.XML{Name: new("Q")},
		Example:     openapitest.YAMLNode(t, "hello"),
	}
	got, diags := Read(SchemaPositionAnnotationSources{Kind: Declaration, Node: standaloneSchema(node)}, "/components/schemas/S", sourced(0))

	assert.Equal(t, "D", got.Docs.Description)
	require.NotNil(t, got.XML)
	assert.Equal(t, "Q", got.XML.Name)
	require.Len(t, got.Examples, 1)
	assert.Empty(t, diags)
}

// TestSchemaExamplesAt_UnconvertibleValueIsReportedNotDropped pins that a facet
// returns its findings rather than swallowing them — the property that lets a
// pure reader replace one that reached into a lowerer to report.
func TestSchemaExamplesAt_UnconvertibleValueIsReportedNotDropped(t *testing.T) {
	t.Parallel()
	node := &oas3.Schema{Example: &yaml.Node{Kind: yaml.Kind(99)}}

	got, diags := schemaExamplesAt(standaloneSchema(node), "/p", sourced(3))

	assert.Empty(t, got, "an unconvertible example yields no value")
	require.Len(t, diags, 1, "and is reported rather than dropped")
	assert.Equal(t, diag.DegradedConstruct, diags[0].Code)
	assert.Equal(t, 3, diags[0].Provenance.Source, "stamped with the source it was handed")
	assert.Equal(t, jsontext.Pointer("/p/example"), diags[0].Provenance.Pointer)
}

// TestDialectAt_KeepsEachKeywordOutOfScope pins that the resource and dialect
// keywords carry the reason meaning "no IR node is coming", not the one meaning
// "the field is missing for now".
func TestDialectAt_KeepsEachKeywordOutOfScope(t *testing.T) {
	t.Parallel()
	s := schemaFromYAML(t, "$id: 'urn:example:a'\n$schema: 'https://example.com/dialect'\ntype: string\n")

	got, diags := dialectAt(standaloneSchema(s), "/components/schemas/S", sourced(0), Dialect{})

	require.Len(t, got, 2, "one entry per keyword written")
	for _, keyword := range []string{"$id", "$schema"} {
		entry, ok := got["openapi:"+keyword]
		require.True(t, ok, "%s must be kept", keyword)
		assert.Equal(t, ir.ReasonOutOfScope, entry.Reason)
	}
	assert.Len(t, diags, 2, "each exclusion is announced where it was written")
	assert.ElementsMatch(t, []string{"$id", "$schema", "$vocabulary"}, dialectKeywords[:],
		"a keyword joining or leaving the exclusion must be decided here too")
}

// TestDialectAt_SaysWhatEachKeywordIsReadFor pins what the info at each kept
// dialect keyword says it is read for: `$id` for reference resolution alone,
// `$schema` for the dialect of the schema it roots alone, and `$vocabulary`
// for nothing (docs/compilers/openapi.md#dialect-keywords).
func TestDialectAt_SaysWhatEachKeywordIsReadFor(t *testing.T) {
	t.Parallel()
	s := schemaFromYAML(t, "$id: 'urn:example:a'\n$schema: 'https://example.com/dialect'\n"+
		"$vocabulary: {'https://example.com/v': true}\ntype: string\n")
	_, diags := dialectAt(standaloneSchema(s), "/components/schemas/S", sourced(0), Dialect{})
	require.Len(t, diags, 3)
	said := map[jsontext.Pointer]string{}
	for _, diagnostic := range diags {
		said[diagnostic.Provenance.Pointer] = diagnostic.Message
	}
	assert.Contains(t, said["/components/schemas/S/$id"], "is read only for reference resolution")
	assert.Contains(t, said["/components/schemas/S/$schema"],
		"is read only where it roots a schema resource of a 3.1 or 3.2 document")
	assert.Contains(t, said["/components/schemas/S/$vocabulary"], "is not honoured for reference resolution")
}

// TestDialectAt_ReadsTheIdentifierTheDialectSpells pins a schema read in a
// dialect spelling its identifier `id`, as draft 4 does: `id` is kept and read
// for reference resolution, unless the dialect ignores it there, and an `$id`
// beside it is kept and read for nothing, which no message may say otherwise
// of.
func TestDialectAt_ReadsTheIdentifierTheDialectSpells(t *testing.T) {
	t.Parallel()
	s := schemaFromYAML(t, "id: 'urn:example:a'\n$id: 'urn:example:b'\ntype: string\n")
	saidOf := func(dialect Dialect) (ir.Unmodeled, map[jsontext.Pointer]string) {
		got, diags := dialectAt(standaloneSchema(s), "/components/schemas/S", sourced(0), dialect)
		said := map[jsontext.Pointer]string{}
		for _, diagnostic := range diags {
			said[diagnostic.Provenance.Pointer] = diagnostic.Message
		}
		return got, said
	}
	got, said := saidOf(Dialect{Identifier: "id"})
	for _, keyword := range []string{"id", "$id"} {
		assert.Equal(t, ir.ReasonOutOfScope, got["openapi:"+keyword].Reason, keyword)
	}
	assert.Contains(t, said["/components/schemas/S/id"], "is read only for reference resolution")
	assert.Contains(t, said["/components/schemas/S/$id"], "is read for nothing")
	_, said = saidOf(Dialect{Identifier: "id", IdentifierIgnored: true})
	assert.Contains(t, said["/components/schemas/S/id"], "is read for nothing, as this schema's dialect ignores")
	assert.Contains(t, said["/components/schemas/S/$id"], "spells an identifier id")
	plain, _ := dialectAt(standaloneSchema(s), "/components/schemas/S", sourced(0), Dialect{})
	assert.NotContains(t, plain, "openapi:id", "where `$id` is the identifier, `id` is an unknown keyword's to keep")
}

// TestDialectAt_AttributesTheKeywordRatherThanTheSchema pins GitHub #522: an
// overlay that rewrites `$id` names the overlay as the writer of both the kept
// entry and the diagnostic announcing it, since dialectAt locates each keyword
// at its own pointer rather than at the schema's.
func TestDialectAt_AttributesTheKeywordRatherThanTheSchema(t *testing.T) {
	t.Parallel()
	s := schemaFromYAML(t, "$id: 'urn:example:a'\ntype: string\n")

	got, diags := dialectAt(standaloneSchema(s), "/components/schemas/S", overlaid("/components/schemas/S/$id"), Dialect{})

	entry, ok := got["openapi:$id"]
	require.True(t, ok)
	assert.Equal(t, ir.Provenance{Pointer: "/components/schemas/S/$id", WrittenBy: 1}, entry.Provenance)

	require.Len(t, diags, 1)
	assert.Equal(t, ir.SeverityInfo, diags[0].Severity)
	assert.Equal(t, ir.Provenance{Pointer: "/components/schemas/S/$id", WrittenBy: 1}, diags[0].Provenance)
}

// schemaFromYAML unmarshals body as a bare schema through the same marshaller
// the compiler's loader parses documents with, so the raw nodes the verbatim
// readers read off are present. A schema built in Go carries none, which
// TestValidationOnlyAt_NeedsTheRawNode covers separately.
// pastMergeBound writes body as a flow mapping merged in through a chain of
// `<<` one level deeper than nodeview.MergeDepthLimit, which the parser reads
// and the compiler's view does not reach.
func pastMergeBound(body string) string {
	return openapitest.NestedMerges(nodeview.MergeDepthLimit+1, body)
}

func schemaFromYAML(t *testing.T, body string) *oas3.Schema {
	t.Helper()
	var js oas3.JSONSchema[oas3.Referenceable]
	valErrs, err := marshaller.Unmarshal(t.Context(), strings.NewReader(body), &js)
	require.NoError(t, err)
	require.Empty(t, valErrs, "the fixture parses cleanly")
	s := js.GetSchema()
	require.NotNil(t, s, "the fixture is a schema, not a bare boolean")
	return s
}

// TestKind_String covers both named values and the default case, so an
// assertion failure or test diff over a Kind prints a name instead of a bare
// int.
func TestKind_String(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Declaration", Declaration.String())
	assert.Equal(t, "Reference", Reference.String())
	assert.Equal(t, "Kind(99)", Kind(99).String())
}

// TestRead_NodeTypeIsReadFromTheRawXMLObject pins the one key this reader
// takes off the raw node: the library's XML model has no field for the
// `nodeType` OpenAPI 3.2 added, so a reader that consulted the model alone
// would drop a declaration the document makes (GitHub #615). The census is
// told the key was read, so it is not announced as undefined.
func TestRead_NodeTypeIsReadFromTheRawXMLObject(t *testing.T) {
	t.Parallel()
	s := schemaFromYAML(t, "type: string\nxml:\n  name: q\n  nodeType: attribute\n")

	got, diags := Read(SchemaPositionAnnotationSources{Kind: Declaration, Node: standaloneSchema(s)}, "/components/schemas/S", sourced(0))

	require.NotNil(t, got.XML)
	assert.Equal(t, "q", got.XML.Name, "the modelled fields still come from the model")
	assert.Equal(t, "attribute", got.XML.NodeType)
	assert.Empty(t, diags, "a key the dialect defines is not announced as undefined")
}

// TestRead_NodeTypeWithNoXMLObjectHasNothingToFill covers a schema subObjectKeys
// asks nothing of. `nodeType` is written inside the xml object, so a schema
// declaring no xml object has no position the key could sit at — and no hints
// to carry it.
func TestRead_NodeTypeWithNoXMLObjectHasNothingToFill(t *testing.T) {
	t.Parallel()
	s := schemaFromYAML(t, "type: string\n")

	got, diags := Read(SchemaPositionAnnotationSources{Kind: Declaration, Node: standaloneSchema(s)}, "/components/schemas/S", sourced(0))

	assert.Nil(t, got.XML)
	assert.Empty(t, diags)
}

// TestRead_NodeTypeOnlyADefinedValueIsPlaced pins what reaches XMLHints.NodeType
// on 3.2: one of the five node types the specification defines. Anything else is
// kept verbatim under the xml object's scope with a warning, an attribute flag
// the nodeType contradicts is kept the same way rather than placed beside it, a
// nodeType merged in through `<<` is read as one written there is, and one
// merged in from past nodeview.MergeDepthLimit keeps the census's report.
func TestRead_NodeTypeOnlyADefinedValueIsPlaced(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		xml      string
		nodeType string
		attr     *bool  // the Attribute placed, nil for none
		kept     string // the Unmodeled key expected, "" for none
		code     string // the diagnostic expected at the key, "" for none
	}{
		{"defined", "{nodeType: cdata}", "cdata", nil, "", ""},
		{"null", "{nodeType: ~}", "", nil, "", ""},
		{"null beside attribute", "{attribute: true, nodeType: ~}", "", new(true), "", ""},
		{"undefined value", "{nodeType: comment}", "", nil, "openapi:xml/nodeType", diag.DegradedConstruct},
		{"not a string", "{nodeType: {a: 1}}", "", nil, "openapi:xml/nodeType", diag.DegradedConstruct},
		{"agrees with attribute", "{attribute: true, nodeType: attribute}", "attribute", new(true), "", ""},
		{"agrees with no attribute", "{attribute: false, nodeType: element}", "element", new(false), "", ""},
		{"contradicts attribute", "{attribute: true, nodeType: element}", "element", nil,
			"openapi:xml/attribute", diag.DegradedConstruct},
		{"contradicts no attribute", "{attribute: false, nodeType: attribute}", "attribute", nil,
			"openapi:xml/attribute", diag.DegradedConstruct},
		{"merged in", "{<<: {nodeType: cdata}, name: q}", "cdata", nil, "", ""},
		{"merged in past the bound", pastMergeBound("{nodeType: cdata, name: q}"), "", nil, "", diag.UnknownKeyUnreachable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := schemaFromYAML(t, "type: string\nxml: "+tc.xml+"\n")
			got, diags := Read(SchemaPositionAnnotationSources{Kind: Declaration, Node: standaloneSchema(s)}, "/components/schemas/S", sourced(0))
			require.NotNil(t, got.XML)
			assert.Equal(t, tc.nodeType, got.XML.NodeType)
			assert.Equal(t, tc.attr, got.XML.Attribute, "the attribute flag, placed only where no nodeType contradicts it")
			if tc.kept == "" {
				assert.Empty(t, got.Unmodeled)
			} else {
				assert.Equal(t, ir.ReasonDegradedLowering, got.Unmodeled[tc.kept].Reason)
			}
			if tc.code == "" {
				assert.Empty(t, diags)
				return
			}
			require.Len(t, diags, 1, "got %v", diags)
			assert.Equal(t, tc.code, diags[0].Code)
		})
	}
}

// TestRead_SubObjectsKeepTheKeysTheirModelsLeaveOut pins the census of a
// schema's xml, discriminator and externalDocs objects: each key one writes
// that its model holds no field for is kept under the keyword it was written
// under, and left for the rule table to report, as an OpenAPI object's is.
func TestRead_SubObjectsKeepTheKeysTheirModelsLeaveOut(t *testing.T) {
	t.Parallel()
	s := schemaFromYAML(t, "type: object\nxml: {name: s, a: 1}\n"+
		"discriminator: {propertyName: k, b: 2}\nexternalDocs: {url: 'https://x', c: 3}\n")
	got, diags := Read(SchemaPositionAnnotationSources{Kind: Declaration, Node: standaloneSchema(s)}, "/S", sourced(0))
	for key, want := range map[string]string{
		"openapi:xml/a": "1", "openapi:discriminator/b": "2", "openapi:externalDocs/c": "3",
	} {
		assert.Equal(t, want, string(got.Unmodeled[key].Value), "the entry %s", key)
	}
	assert.Empty(t, diags, "the rule table reports each key")
}

// TestAt_ClassifiesEveryPositionShape pins the classification every annotation
// read starts from. A declaration misread as a reference would fall back to a
// referent that does not describe it, and a reference misread as a declaration
// would lose the fallback entirely. At classifies the position alone and asks
// nothing of where a $ref lands, so no site it builds holds Referents: that is
// the readers that inherit, which build their own from the end of the chain.
func TestAt_ClassifiesEveryPositionShape(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		body     string
		wantKind Kind
		wantNode bool
	}{
		{name: "a written body is a declaration", body: "type: string\n", wantKind: Declaration, wantNode: true},
		{name: "a boolean schema has no body", body: "true\n", wantKind: Declaration},
		{
			name: "a $ref is a reference, whether or not it lands",
			body: "{$ref: '#/$defs/Missing'}\n", wantKind: Reference, wantNode: true,
		},
		{
			name: "a $ref with a body beside it is a declaration, the $ref one conjunct of it",
			body: "{$ref: '#/$defs/T', description: d}\n", wantKind: Declaration, wantNode: true,
		},
		{
			name: "an empty $ref resolves nowhere, so it is a declaration",
			body: "{$ref: ''}\n", wantKind: Declaration, wantNode: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := At(standalone(openapitest.SchemaFromYAML(t.Context(), t, tc.body)))
			assert.Equal(t, tc.wantKind, got.Kind)
			assert.Equal(t, tc.wantNode, statement.Parsed(got.Node) != nil, "Node presence")
			assert.Nil(t, got.Referents, "At fills no referent")
		})
	}

	t.Run("a nil position is an empty declaration", func(t *testing.T) {
		t.Parallel()
		got := At(nil)
		assert.Equal(t, Declaration, got.Kind)
		assert.Nil(t, statement.Parsed(got.Node))
		assert.Nil(t, got.Referents)
		set, diags := Read(got, "/p", sourced(0))
		assert.Empty(t, set.Unmodeled, "and reads as declaring nothing")
		assert.Empty(t, diags)
	})
}

// TestAt_ReferenceSiteKeepsTheBodyWrittenBesideTheRef pins that the site of a
// schema writing keywords beside its $ref is the declaration of those
// keywords, its Node the body written at the position, and not what the $ref
// names, a conjunct of it. The referent is no part of the site At builds (see
// TestAt_ClassifiesEveryPositionShape).
func TestAt_ReferenceSiteKeepsTheBodyWrittenBesideTheRef(t *testing.T) {
	t.Parallel()
	got := At(standalone(openapitest.SchemaFromYAML(t.Context(), t, "{$ref: '#/$defs/Target', description: fromSite}\n")))

	require.Equal(t, Declaration, got.Kind)
	require.NotNil(t, statement.Parsed(got.Node), "the body written beside the $ref is the site's own")
	assert.Equal(t, "fromSite", statement.Parsed(got.Node).GetDescription())
	assert.Nil(t, got.Referents, "and the schema the $ref names is not read here")
}

// TestEffectiveVisibility_MapsTheFlagsToLifecycles pins the readOnly/writeOnly
// mapping of docs/ir/properties.md#visibility, the precedence a site holds over
// its referent, and the answer for the pairing that admits nothing.
//
// Each flag is in force where any schema of the chain sets it, as JSON Schema
// reads both (docs/compilers/openapi.md#ref-use-site), so a false withdraws
// nothing, and a site's readOnly does not cancel a referent's writeOnly. Both
// are then in force, admit disjoint lifecycle sets, and leave the position
// visible in none.
func TestEffectiveVisibility_MapsTheFlagsToLifecycles(t *testing.T) {
	t.Parallel()
	read := ir.Visibility{Only: []ir.Lifecycle{ir.LifecycleRead, ir.LifecycleDelete, ir.LifecycleQuery}}
	write := ir.Visibility{Only: []ir.Lifecycle{ir.LifecycleCreate, ir.LifecycleUpdate}}
	none := ir.Visibility{InvisibleInEveryLifecycle: true}

	tests := []struct {
		name         string
		ref, tgt     string
		want         ir.Visibility
		wantDisjoint bool
	}{
		{name: "readOnly at the site", ref: "readOnly: true\n", want: read},
		{name: "writeOnly at the site", ref: "writeOnly: true\n", want: write},
		{name: "readOnly inherited from the referent", ref: "type: string\n", tgt: "readOnly: true\n", want: read},
		{name: "writeOnly inherited from the referent", ref: "type: string\n", tgt: "writeOnly: true\n", want: write},
		{name: "a referent's false withdraws nothing", ref: "readOnly: true\n", tgt: "readOnly: false\n", want: read},
		{name: "nor does the site's", ref: "readOnly: false\n", tgt: "readOnly: true\n", want: read},
		{name: "and a writeOnly false is as absent", ref: "writeOnly: false\n", tgt: "writeOnly: true\n", want: write},
		{name: "false on both is unset", ref: "readOnly: false\n", tgt: "writeOnly: false\n"},
		{name: "both flags on one schema", ref: "readOnly: true\nwriteOnly: true\n", want: none, wantDisjoint: true},
		{name: "both flags on the referent", ref: "type: string\n", tgt: "readOnly: true\nwriteOnly: true\n", want: none, wantDisjoint: true},
		{name: "the site's readOnly leaves the referent's writeOnly in force", ref: "readOnly: true\n", tgt: "writeOnly: true\n", want: none, wantDisjoint: true},
		{name: "and the same the other way round", ref: "writeOnly: true\n", tgt: "readOnly: true\n", want: none, wantDisjoint: true},
		{name: "neither declares one", ref: "type: string\n", tgt: "type: string\n"},
		{name: "nothing at all", want: ir.Visibility{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var ref, tgt *oas3.Schema
			if tc.ref != "" {
				ref = schemaFromYAML(t, tc.ref)
			}
			if tc.tgt != "" {
				tgt = schemaFromYAML(t, tc.tgt)
			}
			got, disjoint := EffectiveVisibility([]*statement.Schema{standaloneSchema(ref), standaloneSchema(tgt)})
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.wantDisjoint, disjoint, "whether the flags left no lifecycle at all")
		})
	}
}

// TestEffectiveDeprecated_AnySchemaDeprecates pins the reading JSON Schema
// gives the deprecated flag: a location is deprecated where any occurrence
// applying to it is true, and a false is as absent, so neither the site nor a
// referent withdraws the other's.
func TestEffectiveDeprecated_AnySchemaDeprecates(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		ref, tgt string
		want     bool
	}{
		{name: "the site says so", ref: "deprecated: true\n", want: true},
		{name: "the site's false withdraws no referent's true", ref: "deprecated: false\n", tgt: "deprecated: true\n", want: true},
		{name: "nor a referent's false the site's", ref: "deprecated: true\n", tgt: "deprecated: false\n", want: true},
		{name: "false on both is unset", ref: "deprecated: false\n", tgt: "deprecated: false\n"},
		{name: "an absent flag falls through", ref: "type: string\n", tgt: "deprecated: true\n", want: true},
		{name: "neither says anything", ref: "type: string\n", tgt: "type: string\n"},
		{name: "no schemas at all"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var ref, tgt *oas3.Schema
			if tc.ref != "" {
				ref = schemaFromYAML(t, tc.ref)
			}
			if tc.tgt != "" {
				tgt = schemaFromYAML(t, tc.tgt)
			}
			assert.Equal(t, tc.want, EffectiveDeprecated([]*statement.Schema{standaloneSchema(ref), standaloneSchema(tgt)}))
		})
	}
}

// TestFillTypeDocs_AssignsRatherThanAccumulates pins the "every field is
// assigned" rule. A pointer read twice — lowered in place and again through a
// $ref that hoists it — must not end up with two copies of its externalDocs.
func TestFillTypeDocs_AssignsRatherThanAccumulates(t *testing.T) {
	t.Parallel()
	s := schemaFromYAML(t, "title: T\ndescription: D\nexternalDocs: {url: 'https://x', description: E}\n")

	var docs ir.Docs
	FillTypeDocs(&docs, standaloneSchema(s))
	FillTypeDocs(&docs, standaloneSchema(s))

	assert.Equal(t, "T", docs.Summary)
	assert.Equal(t, "D", docs.Description)
	assert.Equal(t, []ir.Link{{URL: "https://x", Description: "E"}}, docs.ExternalDocs)
}

// TestFillTypeDocs_AnAbsentFieldOverwritesNothing pins the other half: a schema
// that writes no title must leave one already read from a referent standing,
// which is what makes the field-by-field merge in FillCarrierDocs work.
func TestFillTypeDocs_AnAbsentFieldOverwritesNothing(t *testing.T) {
	t.Parallel()
	docs := ir.Docs{Summary: "kept", Description: "kept", ExternalDocs: []ir.Link{{URL: "kept"}}}

	FillTypeDocs(&docs, standaloneSchema(schemaFromYAML(t, "type: string\n")))

	assert.Equal(t, ir.Docs{Summary: "kept", Description: "kept", ExternalDocs: []ir.Link{{URL: "kept"}}}, docs)
}

// TestFillCarrierDocs_MergesFieldByField pins the rule
// docs/compilers/openapi.md#ref-use-site at the carrier: the referent's
// documentation arrives first and the site's overrides it one field at a time,
// so a site that writes only a description still inherits the referent's title
// rather than replacing the whole set.
func TestFillCarrierDocs_MergesFieldByField(t *testing.T) {
	t.Parallel()
	var docs ir.Docs

	FillCarrierDocs(&docs, []*statement.Schema{
		standaloneSchema(schemaFromYAML(t, "description: fromSite\n")),
		standaloneSchema(schemaFromYAML(t, "title: fromTarget\ndescription: fromTarget\n")),
	})

	assert.Equal(t, "fromTarget", docs.Summary, "the title has no site-local answer")
	assert.Equal(t, "fromSite", docs.Description, "the site wrote one, so it wins")
}

// TestXMLHints_ReadsEveryFieldDirectly pins the fields read off the XML object
// and the nil guard: a schema writing only some of them must not crash or
// invent the rest.
func TestXMLHints_ReadsEveryFieldDirectly(t *testing.T) {
	t.Parallel()
	assert.Nil(t, XMLHints(nil))

	s := schemaFromYAML(t, "type: string\nxml: {name: n, namespace: ns, prefix: p, wrapped: true, attribute: true}\n")
	assert.Equal(t, &ir.XMLHints{Name: "n", Namespace: "ns", Prefix: "p", Wrapped: new(true), Attribute: new(true)},
		XMLHints(standaloneSchema(s).XML()))

	bare := schemaFromYAML(t, "type: string\nxml: {}\n")
	assert.Equal(t, &ir.XMLHints{}, XMLHints(standaloneSchema(bare).XML()), "an empty xml object invents nothing")

	unwrapped := schemaFromYAML(t, "type: array\nxml: {wrapped: false}\n")
	assert.Equal(t, &ir.XMLHints{Wrapped: new(false)}, XMLHints(standaloneSchema(unwrapped).XML()),
		"a declared false is kept, so it can override a type's true field by field")

	notAttr := schemaFromYAML(t, "type: string\nxml: {attribute: false}\n")
	assert.Equal(t, &ir.XMLHints{Attribute: new(false)}, XMLHints(standaloneSchema(notAttr).XML()),
		"a declared false is kept, so it can override a type's true field by field")
}

// TestSchemaExamplesAt_ReadsBothKeywordsInOrder pins that `example` and each
// entry of `examples` are read, since a position may write either and the two
// are separate keywords rather than aliases.
func TestSchemaExamplesAt_ReadsBothKeywordsInOrder(t *testing.T) {
	t.Parallel()
	s := schemaFromYAML(t, "type: string\nexample: one\nexamples: [two, three]\n")

	got, diags := schemaExamplesAt(standaloneSchema(s), "/components/schemas/S", sourced(0))

	assert.Empty(t, diags)
	require.Len(t, got, 3)
	for i, want := range []string{"one", "two", "three"} {
		require.NotNil(t, got[i].Value)
		assert.Equal(t, want, got[i].Value.String, "example %d", i)
	}
}

// TestSchemaExamplesAt_AttributesAnUnconvertibleExampleAtItsPointer pins
// GitHub #522 on the warning route: an overlay that rewrites `example` into
// something unconvertible is named by the diagnostic reporting the failure,
// because the diagnostic is located at the example's own pointer.
func TestSchemaExamplesAt_AttributesAnUnconvertibleExampleAtItsPointer(t *testing.T) {
	t.Parallel()
	s := schemaFromYAML(t, "type: number\nexample: .nan\n")

	got, diags := schemaExamplesAt(standaloneSchema(s), "/S", overlaid("/S/example"))

	assert.Empty(t, got, "an unconvertible example yields no value")
	require.Len(t, diags, 1)
	assert.Equal(t, ir.Provenance{Pointer: "/S/example", WrittenBy: 1}, diags[0].Provenance)
}

// TestAppendExample_ConvertsAndAppends pins the converter every example site
// shares. The example's value is the converted node and nothing else about the
// prototype changes, so a site that fills in a name or a description keeps it.
func TestAppendExample_ConvertsAndAppends(t *testing.T) {
	t.Parallel()
	proto := ir.Example{Name: "n", Summary: "s", Description: "d"}

	out, diags := AppendExample(nil, proto, openapitest.StringNode("hello"), sourced(0), "/p", "examples", "n")

	assert.Empty(t, diags, "a convertible node is announced by nothing")
	require.Len(t, out, 1)
	require.NotNil(t, out[0].Value)
	assert.Equal(t, "hello", out[0].Value.String)
	got := out[0]
	got.Value = nil
	assert.Equal(t, proto, got, "the prototype's own fields survive unchanged")
}

// TestAppendExample_UnconvertibleValueIsReported pins the other half: a node
// that cannot become a value adds nothing to the list, and the pointer it is
// reported at is built from the base and the segments — which is the only path
// that joins them, so a wrong join shows up nowhere else.
func TestAppendExample_UnconvertibleValueIsReported(t *testing.T) {
	t.Parallel()
	nan := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: ".nan"}

	out, diags := AppendExample(nil, ir.Example{}, nan, sourced(0), "/p", "examples", "n")

	assert.Empty(t, out, "nothing is appended when the value does not convert")
	require.Len(t, diags, 1)
	assert.Equal(t, diag.DegradedConstruct, diags[0].Code)
	assert.Equal(t, jsontext.Pointer("/p/examples/n"), diags[0].Provenance.Pointer)
}

// sourced places every position in the one source at index: a compile with no
// overlay.
func sourced(index int) provenance.Doc { return provenance.Doc{Source: index} }

// overlaid places a compile where an overlay at source 1 touched exactly
// pointers, as an applied overlay's attribution does, and every other position
// in source 0, the base document.
func overlaid(pointers ...jsontext.Pointer) provenance.Doc {
	touched := provenance.NewPositions()
	for _, pointer := range pointers {
		at := touched.Root()
		for token := range pointer.Tokens() {
			at = touched.Child(at, token)
		}
		at.Write()
	}
	return provenance.Doc{Overlay: provenance.Attributed(1, touched)}
}

// standalone returns the statement of js read alone, by a table of its own
// that knows no bindings and reads no rows: for a test handing a schema it
// decoded to a reader that takes a statement.
func standalone(js *oas3.JSONSchema[oas3.Referenceable]) *statement.Statement {
	return statement.NewTable(statement.Source{}).Of(js)
}

// standaloneSchema is standalone for a schema object decoded alone, nil for a
// nil s.
func standaloneSchema(s *oas3.Schema) *statement.Schema {
	if s == nil {
		return nil
	}
	return standalone(oas3.NewJSONSchemaFromSchema[oas3.Referenceable](s)).Schema
}

// TestRead_AKeywordWrittenAlikeIsKeptAndReportedOnce pins one writing two
// schemas of a site write: an entry the site keeps is the site's alone, so a
// voice writing it draws no second report, a keyword of several folded in one
// entry among them; and a keyword the site leaves to an allOf entry its position
// keeps whole (SchemaPositionAnnotationSources.Leaves) is kept and reported by
// neither reading here.
func TestRead_AKeywordWrittenAlikeIsKeptAndReportedOnce(t *testing.T) {
	t.Parallel()
	const written = "not: {type: string}\nif: {type: string}\nthen: {minLength: 1}\nx-a: 1\n"
	site := standaloneSchema(schemaFromYAML(t, written))
	foldedEntry := FoldedAllOfEntry{At: "/p/allOf/0", Node: standaloneSchema(schemaFromYAML(t, written+"propertyNames: {maxLength: 3}\n"))}

	got, diags := Read(SchemaPositionAnnotationSources{Kind: Declaration, Node: site, FoldedAllOfEntries: []FoldedAllOfEntry{foldedEntry}}, "/p", sourced(0))
	assert.Contains(t, got.Unmodeled, "openapi:not")
	assert.Contains(t, got.Unmodeled, "openapi:if-then-else")
	assert.Equal(t, jsontext.Pointer("/p/allOf/0/propertyNames"), got.Unmodeled["openapi:propertyNames"].Provenance.Pointer)
	at := map[jsontext.Pointer]int{}
	for _, diagnostic := range diags {
		at[diagnostic.Provenance.Pointer]++
	}
	assert.Equal(t, map[jsontext.Pointer]int{"/p": 2, "/p/allOf/0": 1}, at, "the site reports its two, the voice the one it alone writes")

	got, diags = Read(SchemaPositionAnnotationSources{Kind: Declaration, Node: site, Leaves: []string{"not", "x-a", "title", "if"}}, "/p", sourced(0))
	assert.NotContains(t, got.Unmodeled, "openapi:not")
	assert.NotContains(t, got.Unmodeled, "openapi:x-a")
	assert.Contains(t, got.Unmodeled, "openapi:if-then-else", "an entry of several keywords is kept while it leaves but one")
	assert.Len(t, diags, 1)

	both := standaloneSchema(schemaFromYAML(t, written+"contains: {type: string}\nminContains: 2\n"))
	got, diags = Read(SchemaPositionAnnotationSources{Kind: Declaration, Node: both, Leaves: []string{"if", "then", "contains", "minContains"}}, "/p", sourced(0))
	assert.NotContains(t, got.Unmodeled, "openapi:if-then-else", "and left where it leaves every one it writes")
	assert.NotContains(t, got.Unmodeled, "openapi:contains")
	assert.Contains(t, got.Unmodeled, "openapi:not")
	assert.Len(t, diags, 1)
}

// TestReadKeeps_AsksWhatReadKeepsOfTheSchemaAlone pins ReadKeeps to each kind
// of thing Read keeps of a schema written at a declaration, and to false for
// one writing only what Read reads none of.
func TestReadKeeps_AsksWhatReadKeepsOfTheSchemaAlone(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"a bound, which Read reads none of", "type: string\nminLength: 1\n", false},
		{"a title", "title: Named\n", true},
		{"external docs", "externalDocs: {url: 'https://example.com'}\n", true},
		{"a deprecation", "deprecated: true\n", true},
		{"a redaction", "type: string\nformat: password\n", true},
		{"XML hints", "xml: {name: n}\n", true},
		{"an example", "example: 1\n", true},
		{"an extension", "x-acme: 1\n", true},
		{"a validation-only keyword", "not: {type: string}\n", true},
		{"a dialect keyword", "$id: 'urn:example:a'\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, ReadKeeps(standaloneSchema(schemaFromYAML(t, tc.body)), Dialect{}))
		})
	}
}

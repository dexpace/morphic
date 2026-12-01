// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
)

// keptDisc is a schema writing a discriminator whose one mapping value names
// nothing.
const keptDisc = "{type: object, discriminator: {propertyName: k, mapping: {a: '#/components/schemas/Nope'}}}"

// keptSite is a position that keeps a schema, or an object holding one,
// verbatim: the document writing keptDisc there, and the pointer of its
// mapping entry.
type keptSite struct {
	name, spec, entry string
}

// keptSchemaSite writes keptDisc at the keyword of the component Kept, a
// schema of the given type, as the keyword's value spelled by wrap.
func keptSchemaSite(name, version, kind, keyword, wrap, at string) keptSite {
	spec := "openapi: " + version + "\ninfo: {title: T, version: \"1\"}\npaths: {}\ncomponents:\n  schemas:\n" +
		"    Kept: {type: " + kind + ", " + keyword + ": " + strings.ReplaceAll(wrap, "D", keptDisc) + "}\n"
	return keptSite{name, spec, "/components/schemas/Kept/" + at + "/discriminator/mapping/a"}
}

// keptDraft07Site is keptSchemaSite at 3.1.0 with Kept's $schema naming JSON
// Schema draft-07, a dialect defining keywords 2020-12 does not.
func keptDraft07Site(name, keyword, wrap, at string) keptSite {
	site := keptSchemaSite(name, "3.1.0", "object", keyword, wrap, at)
	site.spec = strings.Replace(site.spec, "Kept: {", "Kept: {$schema: 'http://json-schema.org/draft-07/schema#', ", 1)
	return site
}

// keptComponentSite declares an unreferenced component of section holding
// keptDisc as its schema, written by body.
func keptComponentSite(section, body, at string) keptSite {
	spec := "openapi: 3.1.0\ninfo: {title: T, version: \"1\"}\npaths: {}\ncomponents:\n  " + section + ":\n" +
		"    Unused: " + strings.ReplaceAll(body, "D", keptDisc) + "\n"
	return keptSite{"an unreferenced " + section + " component", spec,
		"/components/" + section + "/Unused/" + at + "/discriminator/mapping/a"}
}

// keptEncodingSite writes keptDisc as a header schema under the 3.2 Media Type
// Object's content, at the encoding path given.
func keptEncodingSite(name, mediaType, content, at string) keptSite {
	spec := "openapi: 3.2.0\ninfo: {title: T, version: \"1\"}\npaths:\n  /a:\n    post:\n      requestBody:\n" +
		"        content:\n          " + mediaType + ": " + strings.ReplaceAll(content, "D", keptDisc) + "\n" +
		"      responses: {'200': {description: ok}}\n"
	return keptSite{name, spec, "/paths/~1a/post/requestBody/content/" + strings.ReplaceAll(mediaType, "/", "~1") +
		"/" + at + "/discriminator/mapping/a"}
}

var keptSites = []keptSite{
	keptSchemaSite("not", "3.1.0", "object", "not", "D", "not"),
	keptSchemaSite("not at 3.0", "3.0.3", "object", "not", "D", "not"),
	keptSchemaSite("not at 3.2", "3.2.0", "object", "not", "D", "not"),
	keptSchemaSite("if", "3.1.0", "object", "if", "D", "if"),
	keptSchemaSite("then", "3.1.0", "object", "then", "D", "then"),
	keptSchemaSite("else", "3.1.0", "object", "else", "D", "else"),
	keptSchemaSite("dependentSchemas", "3.1.0", "object", "dependentSchemas", "{p: D}", "dependentSchemas/p"),
	keptSchemaSite("contains", "3.1.0", "array", "contains", "D", "contains"),
	keptSchemaSite("propertyNames", "3.1.0", "object", "propertyNames", "D", "propertyNames"),
	keptSchemaSite("unevaluatedProperties", "3.1.0", "object", "unevaluatedProperties", "D", "unevaluatedProperties"),
	keptSchemaSite("unevaluatedItems", "3.1.0", "array", "unevaluatedItems", "D", "unevaluatedItems"),
	keptDraft07Site("dependencies at draft-07", "dependencies", "{p: D}", "dependencies/p"),
	keptComponentSite("headers", "{schema: D}", "schema"),
	keptComponentSite("parameters", "{name: q, in: query, schema: D}", "schema"),
	keptComponentSite("requestBodies", "{content: {application/json: {schema: D}}}", "content/application~1json/schema"),
	keptComponentSite("responses", "{description: d, content: {application/json: {schema: D}}}", "content/application~1json/schema"),
	keptComponentSite("pathItems", "{get: {responses: {'200': {description: ok, content: {application/json: {schema: D}}}}}}",
		"get/responses/200/content/application~1json/schema"),
	keptEncodingSite("a nested Encoding Object's encoding", "multipart/form-data",
		"{schema: {type: object, properties: {doc: {type: object, properties: {inner: {type: string}}}}}, "+
			"encoding: {doc: {encoding: {inner: {headers: {X-Inner: {schema: D}}}}}}}",
		"encoding/doc/encoding/inner/headers/X-Inner/schema"),
	keptEncodingSite("an Encoding Object's itemEncoding", "multipart/form-data",
		"{schema: {type: object, properties: {doc: {type: array, items: {type: string}}}}, "+
			"encoding: {doc: {itemEncoding: {headers: {X-Inner: {schema: D}}}}}}",
		"encoding/doc/itemEncoding/headers/X-Inner/schema"),
	keptEncodingSite("an Encoding Object's prefixEncoding", "multipart/form-data",
		"{schema: {type: object, properties: {doc: {type: array, prefixItems: [{type: string}]}}}, "+
			"encoding: {doc: {prefixEncoding: [{headers: {X-Inner: {schema: D}}}]}}}",
		"encoding/doc/prefixEncoding/0/headers/X-Inner/schema"),
	keptEncodingSite("a Media Type Object's itemEncoding", "multipart/mixed",
		"{schema: {type: array, items: {type: string}}, itemEncoding: {headers: {X-Inner: {schema: D}}}}",
		"itemEncoding/headers/X-Inner/schema"),
	keptEncodingSite("a Media Type Object's prefixEncoding", "multipart/mixed",
		"{schema: {type: array, prefixItems: [{type: string}]}, prefixEncoding: [{headers: {X-Inner: {schema: D}}}]}",
		"prefixEncoding/0/headers/X-Inner/schema"),
}

// TestKeptDiscriminator_ResolvesItsValuesWhereverItIsKept pins GitHub #2006:
// a discriminator kept verbatim inside a schema or an object kept whole has
// each mapping value read as the reference it is, a value naming nothing
// reported once as an unresolved reference at its entry, at every site that
// keeps one, as where its schema is lowered (a Media Type Object's
// itemEncoding here).
func TestKeptDiscriminator_ResolvesItsValuesWhereverItIsKept(t *testing.T) {
	t.Parallel()
	for _, site := range keptSites {
		t.Run(site.name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseFull(t, site.spec)
			assert.Len(t, diagsAtPointer(diags, diag.UnresolvedRef, site.entry), 1, "reported once at its entry: %v", reported(diags))
		})
	}
}

// TestKeptDiscriminator_ReadsNoValueUnderAKeywordTheDialectLacks pins the
// other side of the draft-07 row above: 2020-12 defines no dependencies, so
// nothing under it is a schema, and a discriminator written there, within a
// not kept whole, has no value read as a reference. Under draft-07 the same
// value is read.
func TestKeptDiscriminator_ReadsNoValueUnderAKeywordTheDialectLacks(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		site keptSite
		want int
	}{
		{keptSchemaSite("2020-12", "3.1.0", "object", "not", "{dependencies: {p: D}}", "not/dependencies/p"), 0},
		{keptDraft07Site("draft-07", "not", "{dependencies: {p: D}}", "not/dependencies/p"), 1},
	} {
		t.Run(c.site.name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseFull(t, c.site.spec)
			assert.Len(t, diagsAtPointer(diags, diag.UnresolvedRef, c.site.entry), c.want, "%v", reported(diags))
		})
	}
}

// TestKeptDiscriminator_ACollapsedUnionKeepsItsExtensionOnce is GitHub
// #2102's own document: a union collapsing to a nullable reference keeps its
// discriminator whole, the extension within it and under no key of its own.
func TestKeptDiscriminator_ACollapsedUnionKeepsItsExtensionOnce(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, "openapi: 3.1.0\ninfo: {title: t, version: \"1\"}\npaths: {}\ncomponents:\n  schemas:\n"+
		"    X: {type: object, properties: {k: {type: string}}}\n"+
		"    Flat: {oneOf: [{$ref: '#/components/schemas/X'}, {type: \"null\"}], discriminator: {propertyName: k, x-b: 5}}\n")
	kept := typeByName(doc, "Flat").Common().Unmodeled
	assert.Contains(t, string(kept["openapi:discriminator"].Value), `"x-b":5`)
	assert.NotContains(t, kept, "openapi:discriminator/x-b")
}

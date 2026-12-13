// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// keeperSpec writes a 3.2 document whose body, the text after its info, holds
// keptDisc wherever it writes D.
func keeperSpec(body string) string {
	return "openapi: 3.2.0\ninfo: {title: T, version: \"1\"}\n" + strings.ReplaceAll(body, "D", keptDisc)
}

// keeperOperation is keeperSpec for one operation's text, at /a.
func keeperOperation(operation string) string {
	return keeperSpec("paths:\n  /a:\n    post:\n      responses: {'200': {description: ok}}\n" + operation)
}

// keeperBody is keeperOperation for a request body of one media type.
func keeperBody(mediaType, content string) string {
	return keeperOperation("      requestBody:\n        content:\n          " + mediaType + ": " + content + "\n")
}

// keeperCallbacks nests callbacks around a request body schema written as D,
// one level past those the compiler lowers, whose map it keeps verbatim.
func keeperCallbacks() (string, string) {
	inner := "{cb: {'{$request.body#/u}': {post: {requestBody: {content: {application/json: {schema: D}}}, " +
		"responses: {'200': {description: ok}}}}}}"
	entry := "/callbacks/cb/{$request.body#~1u}/post/requestBody/content/application~1json/schema"
	for range 4 {
		inner = "{cb: {'{$request.body#/u}': {post: {responses: {'200': {description: ok}}, callbacks: " + inner + "}}}}"
		entry = "/callbacks/cb/{$request.body#~1u}/post" + entry
	}
	return keeperOperation("      callbacks: " + inner + "\n"), "/paths/~1a/post" + entry
}

// TestKeptDiscriminator_ResolvesItsValuesAtEveryOtherKeeper pins GitHub #2006
// at the keeping sites TestKeptDiscriminator_ResolvesItsValuesWhereverItIsKept
// does not reach: a keyword kept beside a node with no home for it, union
// branches kept beside a rest, an allOf entry kept whole or keeping a
// validation-only keyword, one beside a $ref, a draft's dependencies, and the
// OpenAPI objects an operation keeps verbatim. Each keeps a discriminator whose
// one value names nothing, reported once at its entry.
func TestKeptDiscriminator_ResolvesItsValuesAtEveryOtherKeeper(t *testing.T) {
	t.Parallel()
	callbacks, callbackEntry := keeperCallbacks()
	components := func(schemas string) string { return keeperSpec("paths: {}\ncomponents:\n  schemas:\n" + schemas) }
	sites := []keptSite{
		{"a keyword beside a node with no home for it", components("    S: {type: string, properties: {p: D}}\n"),
			"/components/schemas/S/properties/p"},
		{"union branches kept beside a body", components("    S: {type: string, oneOf: [D, {type: integer}]}\n"),
			"/components/schemas/S/oneOf/0"},
		{"union branches kept as validation-only",
			components("    S: {type: object, properties: {a: {type: string}}, anyOf: [{required: [a]}, {not: D}]}\n"),
			"/components/schemas/S/anyOf/1/not"},
		{"an allOf entry kept whole", components("    S: {allOf: [{type: string}, {type: integer, properties: {x: D}}]}\n"),
			"/components/schemas/S/allOf/1/properties/x"},
		{"an allOf entry kept whole for a closure it does not type",
			components("    S: {allOf: [{type: object, properties: {a: {type: string}}}, {additionalProperties: false, propertyNames: D}]}\n"),
			"/components/schemas/S/allOf/1/propertyNames"},
		{"an allOf entry's validation-only keyword kept apart",
			components("    S: {allOf: [{type: string, not: D}], not: {type: integer}}\n"), "/components/schemas/S/allOf/0/not"},
		{"a validation-only keyword beside a $ref",
			components("    X: {type: object}\n    S: {$ref: '#/components/schemas/X', not: D}\n"), "/components/schemas/S/not"},
		{"a validation-only keyword an allOf entry writes",
			components("    S: {allOf: [{type: object, properties: {p: {type: string}}, not: D}, {type: object}]}\n"),
			"/components/schemas/S/allOf/0/not"},
		{"a draft's dependencies",
			components("    S: {$schema: 'http://json-schema.org/draft-07/schema#', type: object, dependencies: {p: D}}\n"),
			"/components/schemas/S/dependencies/p"},
		{"an Encoding Object's headers where they take no effect",
			keeperBody("application/x-www-form-urlencoded",
				"{schema: {type: object, properties: {doc: {type: string}}}, encoding: {doc: {headers: {X: {schema: D}}}}}"),
			"/paths/~1a/post/requestBody/content/application~1x-www-form-urlencoded/encoding/doc/headers/X/schema"},
		{"an encoding entry naming no part",
			keeperBody("multipart/form-data", "{schema: {type: object, properties: {doc: {type: string}}}, encoding: {nope: {headers: {X: {schema: D}}}}}"),
			"/paths/~1a/post/requestBody/content/multipart~1form-data/encoding/nope/headers/X/schema"},
		{"an itemEncoding where it takes no effect",
			keeperBody("application/jsonl", "{itemSchema: {type: object}, itemEncoding: {headers: {X: {schema: D}}}}"),
			"/paths/~1a/post/requestBody/content/application~1jsonl/itemEncoding/headers/X/schema"},
		{"an itemEncoding beside a prefixEncoding",
			keeperBody("multipart/mixed", "{schema: {type: array, prefixItems: [{type: string}]}, prefixEncoding: [{contentType: text/plain}], "+
				"itemEncoding: {headers: {X: {schema: D}}}}"),
			"/paths/~1a/post/requestBody/content/multipart~1mixed/itemEncoding/headers/X/schema"},
		{"the parameters of a path item mounting no operation", keeperSpec("paths:\n  /a:\n    parameters: [{name: q, in: query, schema: D}]\n"),
			"/paths/~1a/parameters/0/schema"},
		{"a parameter's schema beside its content",
			keeperOperation("      parameters: [{name: q, in: query, schema: D, content: {application/json: {schema: {type: string}}}}]\n"),
			"/paths/~1a/post/parameters/0/schema"},
		{"a parameter's media type not chosen",
			keeperOperation("      parameters: [{name: q, in: query, content: {application/json: {schema: {type: string}}, text/plain: {schema: D}}}]\n"),
			"/paths/~1a/post/parameters/0/content/text~1plain/schema"},
		{"a parameter's content entry's itemSchema",
			keeperOperation("      parameters: [{name: q, in: query, content: {application/json: {schema: {type: string}, itemSchema: D}}}]\n"),
			"/paths/~1a/post/parameters/0/content/application~1json/itemSchema"},
		{"callbacks nested past those lowered", callbacks, callbackEntry},
	}
	for _, site := range sites {
		t.Run(site.name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseFull(t, site.spec)
			entry := site.entry + "/discriminator/mapping/a"
			assert.Len(t, diagsAtPointer(diags, diag.UnresolvedRef, entry), 1, "reported once at its entry: %v", reported(diags))
		})
	}
}

// TestKeptDiscriminator_AValueALoweringReadsTooIsReportedOnce pins a
// discriminator two readers read: an allOf entry kept whole for the
// unevaluatedProperties it writes holds a property the model folds from it,
// whose discriminator its node holds. The entry records the route it holds,
// and a value naming nothing is reported once.
func TestKeptDiscriminator_AValueALoweringReadsTooIsReportedOnce(t *testing.T) {
	t.Parallel()
	routed := "{type: object, discriminator: {propertyName: k, mapping: {a: '#/components/schemas/Nope', x: '#/components/schemas/X'}}}"
	doc, diags := parseFull(t, keeperSpec("paths: {}\ncomponents:\n  schemas:\n    X: {type: object}\n"+
		"    S: {allOf: [{type: object, properties: {a: {type: string}}}, {unevaluatedProperties: false, properties: {p: "+routed+"}}]}\n"))
	kept := typeByName(doc, "S").Common().Unmodeled["openapi:allOf/1"]
	require.Contains(t, string(kept.Value), "Nope", "the entry is kept whole")
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"/properties/p/discriminator/mapping/x": componentID("X")}, kept.Targets)
	assert.Len(t, diagsAtPointer(diags, diag.UnresolvedRef, "/components/schemas/S/allOf/1/properties/p/discriminator/mapping/a"), 1,
		"%v", reported(diags))
}

// TestKeptDiscriminator_RoutesAValueWhereNoModelHoldsTheSchema pins a
// discriminator kept beneath an Encoding Object a 3.2 one nests, which no
// model holds, read as the binding reads it: a value naming a component routes
// to it, one naming a $defs member only it reaches has that member lowered,
// and both are recorded on the kept entry.
func TestKeptDiscriminator_RoutesAValueWhereNoModelHoldsTheSchema(t *testing.T) {
	t.Parallel()
	routed := "{type: object, discriminator: {propertyName: k, mapping: {x: X, s: '#/components/schemas/H/$defs/S'}}}"
	doc, diags := parseFull(t, keeperBody("multipart/form-data",
		"{schema: {type: object, properties: {doc: {type: object, properties: {inner: {type: string}}}}}, "+
			"encoding: {doc: {encoding: {inner: {headers: {X-Inner: {schema: "+routed+"}}}}}}}")+
		"components:\n  schemas:\n    X: {type: object}\n    H: {type: string, $defs: {S: {type: object, properties: {s: {type: string}}}}}\n")
	assert.Empty(t, withCode(diags, diag.UnresolvedRef))
	kept := doc.Services[0].Groups[0].Operations[0].Request.Contents[0].Unmodeled["openapi:encoding/doc/encoding"]
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{
		"/inner/headers/X-Inner/schema/discriminator/mapping/x": componentID("X"),
		"/inner/headers/X-Inner/schema/discriminator/mapping/s": "type/anonymous/components/schemas/H/$defs/S",
	}, kept.Targets)
}

// TestKeptDiscriminator_RoutesAValueOfANodeBuiltOnceLoweringReturned pins the
// promise a kept value makes while the registry builds what a $ref promised: a
// $defs member only a $ref reaches is built once every lowering has returned,
// and a discriminator its `not` keeps routes to another member only it
// reaches, which is promised and built then.
func TestKeptDiscriminator_RoutesAValueOfANodeBuiltOnceLoweringReturned(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, keeperSpec("paths: {}\ncomponents:\n  schemas:\n"+
		"    S:\n      type: object\n      properties: {p: {$ref: '#/components/schemas/S/$defs/A'}}\n"+
		"      $defs:\n        A: {type: object, not: {discriminator: {propertyName: k, mapping: {b: '#/components/schemas/S/$defs/B'}}}}\n"+
		"        B: {type: object, properties: {b: {type: string}}}\n"))
	assert.Empty(t, withCode(diags, diag.UnresolvedRef))
	a := doc.Types["type/anonymous/components/schemas/S/$defs/A"]
	require.NotNil(t, a, "the $ref builds its target")
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"/discriminator/mapping/b": "type/anonymous/components/schemas/S/$defs/B"},
		a.Common().Unmodeled["openapi:not"].Targets)
	assert.Contains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/S/$defs/B"), "the value's target is built")
}

// TestKeptDiscriminator_AValueWhoseChainBreaksRoutesNowhere pins a kept
// value naming a component whose $ref lands on nothing: the value routes
// nowhere and is recorded on no entry, and only the failing $ref is reported,
// where it is written.
func TestKeptDiscriminator_AValueWhoseChainBreaksRoutesNowhere(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, keeperSpec("paths: {}\ncomponents:\n  schemas:\n"+
		"    Broken: {$ref: '#/components/schemas/Nope'}\n"+
		"    S: {type: object, not: {discriminator: {propertyName: k, mapping: {b: '#/components/schemas/Broken'}}}}\n"))
	kept := typeByName(doc, "S").Common().Unmodeled["openapi:not"]
	require.Contains(t, string(kept.Value), "Broken")
	assert.Empty(t, kept.Targets, "a broken chain names no type")
	unresolved := withCode(diags, diag.UnresolvedRef)
	at := make([]string, 0, len(unresolved))
	for _, diagnostic := range unresolved {
		at = append(at, string(diagnostic.Provenance.Pointer))
	}
	assert.Equal(t, []string{"/components/schemas/Broken"}, at)
}

// TestKeepDiscriminatorWhole_KeepsNothingOfASchemaWritingNone pins the
// function's guard: a schema writing no discriminator keeps nothing, drops
// nothing and reports nothing.
func TestKeepDiscriminatorWhole_KeepsNothingOfASchemaWritingNone(t *testing.T) {
	t.Parallel()
	lowerer, _ := schema.LoweredFor(t, keeperSpec("paths: {}\ncomponents:\n  schemas:\n    S: {type: object, x-a: 1}\n"))
	at := reftable.DocumentPointer{Doc: reftable.Source, Pointer: "/components/schemas/S"}
	unmodeled := ir.Unmodeled{"openapi:discriminator/x-a": {Value: ir.RawValue("1"),
		Provenance: ir.Provenance{Pointer: "/components/schemas/S/discriminator/x-a"}}}
	assert.Empty(t, schema.KeepDiscriminator(lowerer.Ctx, &unmodeled, lowerer.Ctx.Statements().At(at).Discriminator(), at.Pointer))
	assert.Contains(t, unmodeled, "openapi:discriminator/x-a")
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/ir"
)

// TestCheck_TagParentsExist pins the rule on 3.2's nested tags.
func TestCheck_TagParentsExist(t *testing.T) {
	const head = "openapi: 3.2.0\ninfo: {title: t, version: v}\ncomponents: {}\n"
	verify(t, []scenario{
		{"parent exists", "3.2.0", specrules.Document, head + "tags: [{name: a}, {name: b, parent: a}]\n", nil},
		{"siblings under one parent", "3.2.0", specrules.Document, head + "tags: [{name: a}, {name: b, parent: a}, {name: c, parent: a}]\n", nil},
		{"parent missing", "3.2.0", specrules.Document, head + "tags: [{name: a, parent: z}]\n", []finding{findingAtPointer(dangling, "/tags/0/parent")}},
		{"tag under itself", "3.2.0", specrules.Document, head + "tags: [{name: a, parent: a}]\n", []finding{findingAtPointer(circular, "/tags/0/parent")}},
		{"cycle", "3.2.0", specrules.Document, head + "tags: [{name: a, parent: b}, {name: b, parent: a}]\n",
			[]finding{findingAtPointer(circular, "/tags/0/parent"), findingAtPointer(circular, "/tags/1/parent")}},
		{"a chain below a cycle", "3.2.0", specrules.Document,
			head + "tags: [{name: a, parent: b}, {name: b, parent: a}, {name: c, parent: a}]\n",
			[]finding{findingAtPointer(circular, "/tags/0/parent"), findingAtPointer(circular, "/tags/1/parent")}},
		{"a name declared twice nests as its first declaration says", "3.2.0", specrules.Document,
			head + "tags: [{name: a, parent: b}, {name: b, parent: a}, {name: a, parent: c}, {name: c, parent: z}]\n",
			[]finding{findingAtPointer(circular, "/tags/0/parent"), findingAtPointer(circular, "/tags/1/parent"), findingAtPointer(duplicate, "/tags/2/name"),
				findingAtPointer(dangling, "/tags/3/parent")}},
		{"tag with an unreadable name", "3.2.0", specrules.Document, head + "tags: [{parent: a}, {name: [x], parent: y}]\n",
			[]finding{findingAtPointer(required, "/tags/0"), findingAtPointer(mismatch, "/tags/1/name")}},
		{"no tags", "3.2.0", specrules.Document, head, nil},
		{"tags that are no list", "3.2.0", specrules.Document, head + "tags: x\n", []finding{findingAtPointer(mismatch, "/tags")}},
		{"parents are 3.2's", "3.1.0", specrules.Document, "openapi: 3.1.0\ninfo: {title: t, version: v}\ncomponents: {}\ntags: [{name: a, parent: z}]\n",
			[]finding{findingAtPointer(later, "/tags/0/parent")}},
	})
}

// TestCheck_SecurityRequirementNamesAreLeftToTheLowering pins that the table
// states the rule that every name a requirement uses is declared, and the
// lowering alone reports a name that is not (openapi/unresolved-ref), so a
// document draws the one report.
func TestCheck_SecurityRequirementNamesAreLeftToTheLowering(t *testing.T) {
	doc := func(version, extra string) string {
		return "openapi: " + version + "\ninfo: {title: t, version: v}\npaths: {}\ncomponents: {securitySchemes: {k: {type: mutualTLS}}}\n" + extra
	}
	verify(t, []scenario{
		{"declared", "3.2.0", specrules.Document, doc("3.2.0", "security: [{k: []}]\n"), nil},
		{"undeclared at the root", "3.1.0", specrules.Document, doc("3.1.0", "security: [{k: [], z: []}, {}]\n"), nil},
		{"undeclared in an operation", "3.0.3", specrules.Document,
			"openapi: 3.0.3\ninfo: {title: t, version: v}\npaths:\n  /a:\n    get:\n      responses: {}\n      security: [{z: []}]\n",
			[]finding{findingAtPointer(entries, "/paths/~1a/get/responses")}},
		{"security that is no list", "3.1.0", specrules.Document, doc("3.1.0", "security: x\n"), []finding{findingAtPointer(mismatch, "/security")}},
		{"an operation with a security list that is no list", "3.1.0", specrules.Document,
			"openapi: 3.1.0\ninfo: {title: t, version: v}\npaths:\n  /a:\n    get: {responses: {'200': {description: d}}, security: x}\n",
			[]finding{findingAtPointer(mismatch, "/paths/~1a/get/security")}},
	})
}

// TestCheck_PathTemplatesAnswerToPathParameters pins the rules on the Paths
// Object that match template expressions to parameters.
func TestCheck_PathTemplatesAnswerToPathParameters(t *testing.T) {
	param := "{name: id, in: path, required: true, schema: {}}"
	ok := "{responses: {'200': {description: d}}}"
	verify(t, []scenario{
		{"parameter on the operation", "3.1.0", specrules.Paths, "{\"/a/{id}\": {get: {responses: {'200': {description: d}}, parameters: [" + param + "]}}}", nil},
		{"parameter on the item", "3.1.0", specrules.Paths, "{\"/a/{id}\": {parameters: [" + param + "], get: " + ok + "}}", nil},
		{"parameter on the item, none on the operation", "3.1.0", specrules.Paths, "{\"/a/{id}\": {parameters: [" + param + "], get: " + ok + ", put: " + ok + "}}", nil},
		{"parameter on every operation", "3.1.0", specrules.Paths,
			"{\"/a/{id}\": {get: {responses: {'200': {description: d}}, parameters: [" + param + "]}, put: {responses: {'200': {description: d}}, parameters: [" + param + "]}}}", nil},
		{"parameter on one operation of two", "3.1.0", specrules.Paths,
			"{\"/a/{id}\": {get: {responses: {'200': {description: d}}, parameters: [" + param + "]}, put: " + ok + "}}",
			[]finding{findingAtPointer(dangling, "/~1a~1{id}")}},
		{"no parameter at all", "3.1.0", specrules.Paths, "{\"/a/{id}\": {get: " + ok + "}}", []finding{findingAtPointer(dangling, "/~1a~1{id}")}},
		{"an empty path item needs none", "3.1.0", specrules.Paths, "{\"/a/{id}\": {}}", nil},
		{"a path item with only a reference", "3.1.0", specrules.Paths, "{\"/a/{id}\": {$ref: '#/components/pathItems/p'}}", nil},
		{"an operation beside a reference shares what it names", "3.1.0", specrules.Paths,
			"{\"/a/{id}\": {$ref: '#/components/pathItems/p', get: " + ok + "}}", nil},
		{"a parameter beside a reference still names an expression", "3.1.0", specrules.Paths,
			"{/a: {$ref: '#/components/pathItems/p', get: {responses: {'200': {description: d}}, parameters: [" + param + "]}}}",
			[]finding{findingAtPointer(dangling, "/~1a/get/parameters/0")}},
		{"a path with no expression", "3.1.0", specrules.Paths, "{/a: {get: " + ok + "}}", nil},
		{"extensions are not paths", "3.1.0", specrules.Paths, "{x-a: {get: 1}}", nil},
		{"parameter naming no expression", "3.1.0", specrules.Paths,
			"{/a: {get: {responses: {'200': {description: d}}, parameters: [" + param + "]}}}", []finding{findingAtPointer(dangling, "/~1a/get/parameters/0")}},
		{"item parameter naming no expression", "3.1.0", specrules.Paths, "{/a: {parameters: [" + param + "], get: " + ok + "}}",
			[]finding{findingAtPointer(dangling, "/~1a/parameters/0")}},
		{"an additional operation's parameter naming no expression", "3.2.0", specrules.Paths,
			"{/a: {additionalOperations: {COPY: {responses: {'200': {description: d}}, parameters: [" + param + "]}}}}",
			[]finding{findingAtPointer(dangling, "/~1a/additionalOperations/COPY/parameters/0")}},
		{"query parameters name nothing in the path", "3.1.0", specrules.Paths,
			"{/a: {get: {responses: {'200': {description: d}}, parameters: [{name: q, in: query, schema: {}}]}}}", nil},
		{"two expressions, one answered", "3.1.0", specrules.Paths,
			"{\"/a/{id}/{other}\": {get: {responses: {'200': {description: d}}, parameters: [" + param + "]}}}", []finding{findingAtPointer(dangling, "/~1a~1{id}~1{other}")}},
		{"an unclosed brace", "3.1.0", specrules.Paths, "{\"/a/{id\": {get: " + ok + "}}", nil},
		{"a fragment is no part of the path", "3.1.0", specrules.Paths, "{\"/a#{id}\": {get: " + ok + "}}", nil},
		{"a fragment's parameter names no expression", "3.1.0", specrules.Paths,
			"{\"/a#{id}\": {get: {responses: {'200': {description: d}}, parameters: [" + param + "]}}}",
			[]finding{findingAtPointer(dangling, "/~1a#{id}/get/parameters/0")}},
		{"a fragment after a query", "3.1.0", specrules.Paths, "{\"/a?q#{id}\": {get: " + ok + "}}", nil},
		{"a # in a query begins a fragment, braces or not", "3.1.0", specrules.Paths, "{\"/a?{q#x}\": {get: " + ok + "}}", nil},
		{"a # in an expression is its name's", "3.1.0", specrules.Paths,
			"{\"/a/{id#x}\": {get: {responses: {'200': {description: d}}, parameters: [{name: 'id#x', in: path, required: true, schema: {}}]}}}", nil},
		{"a # after a stray brace begins a fragment", "3.1.0", specrules.Paths, "{\"/a/{x#{id}\": {get: " + ok + "}}", nil},
		{"parameters that are no list", "3.1.0", specrules.Paths, "{\"/a/{id}\": {get: {responses: {'200': {description: d}}, parameters: x}}}",
			[]finding{findingAtPointer(mismatch, "/~1a~1{id}/get/parameters"), findingAtPointer(dangling, "/~1a~1{id}")}},
		{"additional operations", "3.2.0", specrules.Paths,
			"{\"/a/{id}\": {additionalOperations: {COPY: {responses: {'200': {description: d}}, parameters: [" + param + "]}}}}", nil},
	})
}

// TestCheck_PathParametersMayBeReferences pins that a $ref into the components
// is followed one hop in the document being checked, and that a parameter the
// check cannot read answers for any template expression of its path.
func TestCheck_PathParametersMayBeReferences(t *testing.T) {
	doc := func(ref string) string {
		return "openapi: 3.1.0\ninfo: {title: t, version: v}\npaths:\n  /a/{id}:\n    get:\n      responses: {'200': {description: d}}\n      parameters: [{$ref: '" + ref + "'}]\ncomponents:\n  parameters:\n    id: {name: id, in: path, required: true, schema: {}}\n    'a/b': {name: other, in: path, required: true, schema: {}}\n    'c~d': {name: id, in: path, required: true, schema: {}}\n"
	}
	badKeys := []finding{findingAtPointer(badSyntax, "/components/parameters/a~1b"), findingAtPointer(badSyntax, "/components/parameters/c~0d")}
	verify(t, []scenario{
		{"followed", "3.1.0", specrules.Document, doc("#/components/parameters/id"), badKeys},
		{"followed with an escaped name", "3.1.0", specrules.Document, doc("#/components/parameters/c~0d"), badKeys},
		{"escaped slash is a nested path", "3.1.0", specrules.Document, doc("#/components/parameters/a~1b"),
			slices.Concat(badKeys, []finding{findingAtPointer(dangling, "/paths/~1a~1{id}/get/parameters/0"), findingAtPointer(dangling, "/paths/~1a~1{id}")})},
		{"a pointer deeper than a name is unread", "3.1.0", specrules.Document, doc("#/components/parameters/id/name"), badKeys},
		{"another document is unread", "3.1.0", specrules.Document, doc("other.yaml#/components/parameters/id"), badKeys},
		{"no such parameter is unread", "3.1.0", specrules.Document, doc("#/components/parameters/none"), badKeys},
		{"a parameter that is itself a reference is unread", "3.1.0", specrules.Document,
			doc("#/components/parameters/again") + "    again: {$ref: 'other.yaml#/id'}\n", badKeys},
		{"an unread parameter on one operation answers for it only", "3.1.0", specrules.Paths,
			"{\"/a/{id}\": {get: {responses: {'200': {description: d}}, parameters: [{$ref: 'other.yaml#/id'}]}, put: {responses: {'200': {description: d}}}}}",
			[]finding{findingAtPointer(dangling, "/~1a~1{id}")}},
		{"an unread parameter on the item answers for every operation", "3.1.0", specrules.Paths,
			"{\"/a/{id}\": {parameters: [{$ref: 'other.yaml#/id'}], get: {responses: {'200': {description: d}}}}}", nil},
	})
}

// TestCheck_IdenticalTemplatesAreFound pins the rule on templated paths.
func TestCheck_IdenticalTemplatesAreFound(t *testing.T) {
	verify(t, []scenario{
		{"same shape, other names", "3.1.0", specrules.Paths, "{\"/a/{x}\": {}, \"/a/{y}\": {}}", []finding{findingAtPointer(duplicate, "/~1a~1{y}")}},
		{"different shapes", "3.1.0", specrules.Paths, "{\"/a/{x}\": {}, \"/a/{y}/b\": {}, /a/c: {}}", nil},
		{"extensions are not paths", "3.1.0", specrules.Paths, "{x-a: {}, x-b: {}}", nil},
		{"two expressions", "3.1.0", specrules.Paths, "{\"/{a}/{b}\": {}, \"/{b}/{a}\": {}}", []finding{findingAtPointer(duplicate, "/~1{b}~1{a}")}},
	})
}

// TestCheck_ServerUrlTemplatesAreWellFormed pins the 3.2 template grammar.
func TestCheck_ServerUrlTemplatesAreWellFormed(t *testing.T) {
	url := func(uri string) string {
		return `{url: "` + uri + `", variables: {host: {default: h}, port: {default: "1"}, a: {default: x}, b: {default: x}}}`
	}
	verify(t, []scenario{
		{"no variables", "3.2.0", specrules.Server, url("https://a.example/v1"), nil},
		{"variables", "3.2.0", specrules.Server, url("https://{host}:{port}/v1"), nil},
		{"a variable twice", "3.2.0", specrules.Server, url("https://{a}/{a}"), []finding{findingAtPointer(badSyntax, "/url")}},
		{"a brace never closed", "3.2.0", specrules.Server, url("https://{a"), []finding{findingAtPointer(badSyntax, "/url")}},
		{"a brace closed first", "3.2.0", specrules.Server, url("https://a}/{b}"), []finding{findingAtPointer(badSyntax, "/url")}},
		{"a closing brace alone", "3.2.0", specrules.Server, url("https://a}"), []finding{findingAtPointer(badSyntax, "/url")}},
		{"a variable with no name", "3.2.0", specrules.Server, url("https://{}/"), []finding{findingAtPointer(badSyntax, "/url")}},
		{"nested braces", "3.2.0", specrules.Server, url("https://{a{b}}/"), []finding{findingAtPointer(badSyntax, "/url")}},
		{"the template grammar is 3.2's", "3.1.0", specrules.Server, url("https://{a}/{a}"), nil},
		{"a url that is no scalar", "3.2.0", specrules.Server, `{url: [a]}`, []finding{findingAtPointer(mismatch, "/url")}},
	})
}

// TestCheck_AdditionalOperationsExcludeStandardMethods pins the 3.2 rule.
func TestCheck_AdditionalOperationsExcludeStandardMethods(t *testing.T) {
	verify(t, []scenario{
		{"a custom method", "3.2.0", specrules.PathItem, `{additionalOperations: {COPY: {}}}`, nil},
		{"a standard method", "3.2.0", specrules.PathItem, `{additionalOperations: {POST: {}}}`, []finding{findingAtPointer(allowed, "/additionalOperations/POST")}},
		{"a lower-case standard method", "3.2.0", specrules.PathItem, `{additionalOperations: {query: {}}}`, []finding{findingAtPointer(allowed, "/additionalOperations/query")}},
		{"in 3.1 the field is unknown", "3.1.0", specrules.PathItem, `{additionalOperations: {POST: {}}}`, []finding{findingAtPointer(later, "/additionalOperations")}},
	})
}

// TestCheck_EncodingsApplyWhereTheSpecificationSays pins where an encoding has
// an effect: a form media type, read case-insensitively and without its
// parameters; a multipart one for the positional encodings; and, before 3.2, a
// request body's.
func TestCheck_EncodingsApplyWhereTheSpecificationSays(t *testing.T) {
	body := func(key, fields string) string { return "{content: {'" + key + "': {" + fields + "}}}" }
	verify(t, []scenario{
		{"a JSON body", "3.1.0", specrules.RequestBody, body("application/json", "encoding: {}"),
			[]finding{findingAtPointer(validationNoEffect, "/content/application~1json/encoding")}},
		{"a multipart body", "3.1.0", specrules.RequestBody, body("multipart/form-data", "encoding: {}"), nil},
		{"a form body", "3.1.0", specrules.RequestBody, body("application/x-www-form-urlencoded", "encoding: {}"), nil},
		{"a form body spelled otherwise, with parameters", "3.1.0", specrules.RequestBody,
			body(" Application/X-WWW-Form-Urlencoded; charset=utf-8", "encoding: {}"), nil},
		{"a multipart response before 3.2", "3.1.0", specrules.Response, "{description: d, content: {multipart/mixed: {encoding: {}}}}",
			[]finding{findingAtPointer(validationNoEffect, "/content/multipart~1mixed/encoding")}},
		{"a multipart response in 3.2", "3.2.0", specrules.Response, "{description: d, content: {multipart/mixed: {encoding: {}}}}", nil},
		{"positional encodings under a form", "3.2.0", specrules.RequestBody,
			body("application/x-www-form-urlencoded", "prefixEncoding: [], itemEncoding: {}"),
			[]finding{findingAtPointer(validationNoEffect, "/content/application~1x-www-form-urlencoded/prefixEncoding"),
				findingAtPointer(validationNoEffect, "/content/application~1x-www-form-urlencoded/itemEncoding")}},
		{"positional encodings under multipart", "3.2.0", specrules.RequestBody, body("multipart/mixed", "prefixEncoding: [], itemEncoding: {}"), nil},
		{"a component's name is no media type", "3.2.0", specrules.Components, "{mediaTypes: {JSON: {encoding: {}}}}", nil},
	})
	for _, diagnostic := range run(t, "3.1.0", specrules.RequestBody, body("application/json", "encoding: {}")) {
		assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
	}
}

// TestCheck_NullableAppliesBesideAType pins where a 3.0 `nullable: true` has
// no effect: with no `type` beside it, a `type` written null being none,
// whatever composition or enum is, as a warning at the keyword. Beside a
// `$ref` it draws only the later-version warning every key there draws, and a
// `nullable: false`, the default, or a 3.1 schema, which defines no such
// keyword, draws nothing.
func TestCheck_NullableAppliesBesideAType(t *testing.T) {
	const nullable = "/nullable"
	verify(t, []scenario{
		{"alone", "3.0.3", specrules.Schema, "{nullable: true}", []finding{findingAtPointer(validationNoEffect, nullable)}},
		{"spelled True", "3.0.3", specrules.Schema, "{nullable: True}", []finding{findingAtPointer(validationNoEffect, nullable)}},
		{"beside allOf", "3.0.3", specrules.Schema, "{nullable: true, allOf: [{type: string}]}", []finding{findingAtPointer(validationNoEffect, nullable)}},
		{"beside oneOf", "3.0.3", specrules.Schema, "{nullable: true, oneOf: [{type: string}]}", []finding{findingAtPointer(validationNoEffect, nullable)}},
		{"beside enum", "3.0.3", specrules.Schema, "{nullable: true, enum: [a]}", []finding{findingAtPointer(validationNoEffect, nullable)}},
		{"beside a null type", "3.0.3", specrules.Schema, "{nullable: true, type: null}",
			[]finding{findingAtPointer(validationNoEffect, nullable), findingAtPointer(mismatch, "/type")}},
		{"beside a type", "3.0.3", specrules.Schema, "{nullable: true, type: string}", nil},
		{"false", "3.0.3", specrules.Schema, "{nullable: false}", nil},
		{"beside a $ref", "3.0.3", specrules.Schema, "{$ref: '#/components/schemas/A', nullable: true}",
			[]finding{findingAtPointer(later, nullable)}},
		{"beside a null $ref", "3.0.3", specrules.Schema, "{$ref: null, nullable: true}",
			[]finding{findingAtPointer(validationNoEffect, nullable), findingAtPointer(mismatch, "/$ref")}},
		{"in 3.1", "3.1.0", specrules.Schema, "{nullable: true}", nil},
	})
	for _, diagnostic := range run(t, "3.0.3", specrules.Schema, "{nullable: true}") {
		assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
	}
}

// TestCheck_AServerURLNamesOnlyItsVariables pins what a server URL may write
// beside its literal text: variables its variables map defines, and, from 3.1,
// no query or fragment, which a variable's braces may still hold.
func TestCheck_AServerURLNamesOnlyItsVariables(t *testing.T) {
	server := func(url, variables string) string { return `{url: "` + url + `", variables: {` + variables + `}}` }
	verify(t, []scenario{
		{"every variable defined", "3.1.0", specrules.Server, server("https://{dc}.x/{v}", "dc: {default: a}, v: {default: b}"), nil},
		{"one undefined", "3.0.3", specrules.Server, server("https://{dc}.x/{v}", "dc: {default: a}"), []finding{findingAtPointer(dangling, "/url")}},
		{"no variables at all", "3.1.0", specrules.Server, `{url: "https://{dc}.x"}`, []finding{findingAtPointer(dangling, "/url")}},
		{"a variable defined and unused", "3.1.0", specrules.Server, server("https://x", "dc: {default: a}"), nil},
		{"a query", "3.1.0", specrules.Server, server("https://x/?a=1", ""), []finding{findingAtPointer(badSyntax, "/url")}},
		{"a fragment", "3.1.0", specrules.Server, server("https://x/#f", ""), []finding{findingAtPointer(badSyntax, "/url")}},
		{"a query in 3.0", "3.0.3", specrules.Server, server("https://x/?a=1", ""), nil},
		{"a variable's name holding both", "3.2.0", specrules.Server, server("https://x/{a?#b}", "'a?#b': {default: c}"), nil},
		{"a group naming no variable is the template's", "3.2.0", specrules.Server, server("https://x/{}/{a{b}}", ""),
			[]finding{findingAtPointer(badSyntax, "/url")}},
	})
}

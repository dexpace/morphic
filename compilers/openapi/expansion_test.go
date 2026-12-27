// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapi_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/engine/docloader"
	"github.com/dexpace/morphic/ir"
)

// compileExpanding compiles src with the reference-expansion budget set to
// limit, every other budget at its default.
func compileExpanding(t *testing.T, src string, limit int) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)},
		compilers.Options{FormatOptions: openapi.Options{Limits: openapi.Limits{MaxReferenceExpansion: limit}}})
	require.NoError(t, err, "a document past the budget is a spec problem, not a Go error")
	return doc, diags
}

// refusal is the error refusing a document whose $refs copied past limit: at
// the source, and no position in it.
func refusal(limit int) ir.Diagnostic {
	return ir.Diagnostic{Severity: ir.SeverityError, Code: diag.BudgetExceeded, Provenance: ir.Provenance{Source: 0},
		Message: fmt.Sprintf("the copies its $refs and path items make weigh more than the %d budgeted for them: "+
			"each $ref to a declaration other than a schema lowers its own copy of it, and each "+
			"additionalOperations entry its own copy of what its path item declares", limit)}
}

// assertRefused asserts a compile refused for its $refs' copies: no Document,
// and the refusal alone.
func assertRefused(t *testing.T, doc *ir.Document, diags []ir.Diagnostic, limit int) {
	t.Helper()
	assert.Nil(t, doc)
	assert.Equal(t, []ir.Diagnostic{refusal(limit)}, diags)
}

// weightAt weighs the declaration at pointer in src as MaxReferenceExpansion's
// documentation says, apart from the compiler's own weigher: one for each YAML
// node, an alias counting as a copy of what it names, one for each byte of a
// scalar's text, and one for a schema whatever it holds. A schema is the value
// of a schema or itemSchema key, which no document here writes elsewhere.
func weightAt(t *testing.T, src, pointer string) int {
	t.Helper()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &root))
	node := root.Content[0]
	for _, token := range strings.Split(pointer, "/")[1:] {
		key := strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		i := slices.IndexFunc(node.Content, func(child *yaml.Node) bool { return child.Value == key })
		require.True(t, i >= 0 && i%2 == 0, "%s has no %q", pointer, key)
		node = node.Content[i+1]
	}
	var weigh func(*yaml.Node) int
	weigh = func(weighed *yaml.Node) int {
		if weighed.Kind == yaml.AliasNode {
			return weigh(weighed.Alias)
		}
		w := 1 + len(weighed.Value)
		for i, otherNode := range weighed.Content {
			schema := weighed.Kind == yaml.MappingNode && i%2 == 1 &&
				(weighed.Content[i-1].Value == "schema" || weighed.Content[i-1].Value == "itemSchema")
			if schema {
				w++
				continue
			}
			w += weigh(otherNode)
		}
		return w
	}
	return weigh(node)
}

// pathsWith returns a 3.1 document of the paths given, or of none, then the
// components.
func pathsWith(paths, components string) string {
	head := "openapi: 3.1.0\ninfo: {title: T, version: \"1\"}\npaths:"
	if paths == "" {
		return head + " {}\ncomponents:\n" + components
	}
	return head + "\n" + paths + "components:\n" + components
}

// getWith returns a path item at path holding one get operation of the body
// given, indented beneath it.
func getWith(path, body string) string {
	return "  " + path + ":\n    get:\n" + body
}

const okResponses = "      responses: {'200': {description: ok}}\n"

// paramP is a component parameter weighing 25: a mapping (1), the keys name (5),
// in (3) and schema (7), and their values q (2), query (6) and a schema (1).
const paramP = "  parameters:\n    P: {name: q, in: query, schema: {type: string}}\n"

// bareUse is what a $ref writing nothing beside it is charged for its own
// mapping: one node, as an alias writing nothing is.
const bareUse = 1

// TestCompile_ReferenceExpansionBindsOnlyPastTheLimit pins the charge at its
// boundary: two $refs to one parameter cost twice what it weighs and their own
// mappings, the first copy among them.
func TestCompile_ReferenceExpansionBindsOnlyPastTheLimit(t *testing.T) {
	t.Parallel()
	use := "      parameters: [{$ref: '#/components/parameters/P'}]\n" + okResponses
	src := pathsWith(getWith("/a", "      operationId: a\n"+use)+getWith("/b", "      operationId: b\n"+use), paramP)

	doc, diags := compileExpanding(t, src, 2*(25+bareUse))
	require.NotNil(t, doc, "copies weighing the budget are within it")
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Len(t, openapitest.FindOperation(t, doc, "b").Params, 1, "the second copy is lowered")

	doc, diags = compileExpanding(t, src, 2*(25+bareUse)-1)
	assertRefused(t, doc, diags, 2*(25+bareUse)-1)
}

// TestCompile_EveryCopiedDeclarationIsCharged runs a $ref at each position
// the lowering copies what one names: each is admitted at the weight of the
// declaration at its target, as weightAt weighs it apart from the compiler,
// and the $ref's own mapping, and refused one below, so a position charged twice or not at all fails. A
// schema's $ref names one registry entry, so it is not charged, and is
// admitted under a budget of one.
func TestCompile_EveryCopiedDeclarationIsCharged(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		src    string
		target string
	}{
		{"a parameter", pathsWith(getWith("/p", "      parameters: [{$ref: '#/components/parameters/P'}]\n"+okResponses),
			paramP), "/components/parameters/P"},
		{"a header", pathsWith(getWith("/p", "      responses:\n        '200':\n          description: ok\n"+
			"          headers: {H: {$ref: '#/components/headers/H'}}\n"),
			"  headers:\n    H: {schema: {type: string}}\n"), "/components/headers/H"},
		{"a response", pathsWith(getWith("/p", "      responses: {'200': {$ref: '#/components/responses/R'}}\n"),
			"  responses:\n    R: {description: ok}\n"), "/components/responses/R"},
		{"a default response", pathsWith(getWith("/p", "      responses: {default: {$ref: '#/components/responses/R'}}\n"),
			"  responses:\n    R: {description: ok}\n"), "/components/responses/R"},
		{"a request body", pathsWith(getWith("/p", "      requestBody: {$ref: '#/components/requestBodies/B'}\n"+okResponses),
			"  requestBodies:\n    B: {content: {application/json: {schema: {type: string}}}}\n"), "/components/requestBodies/B"},
		{"an example", pathsWith(getWith("/p", "      parameters: [{name: q, in: query, schema: {type: string}, "+
			"examples: {e: {$ref: '#/components/examples/E'}}}]\n"+okResponses),
			"  examples:\n    E: {value: 1}\n"), "/components/examples/E"},
		{"a media type", strings.Replace(pathsWith(getWith("/p",
			"      requestBody: {content: {application/json: {$ref: '#/components/mediaTypes/M'}}}\n"+okResponses),
			"  mediaTypes:\n    M: {schema: {type: string}}\n"), "3.1.0", "3.2.0", 1), "/components/mediaTypes/M"},
		{"a callback", pathsWith(getWith("/p", "      callbacks: {c: {$ref: '#/components/callbacks/C'}}\n"+okResponses),
			"  callbacks:\n    C: {'{$request.body#/u}': {post: {responses: {'200': {description: ok}}}}}\n"), "/components/callbacks/C"},
		{"a path item", pathsWith("  /p: {$ref: '#/components/pathItems/P'}\n",
			"  pathItems:\n    P: {get: {responses: {'200': {description: ok}}}}\n"), "/components/pathItems/P"},
		{"a webhook", strings.Replace(pathsWith("", "  pathItems:\n    P: {post: {responses: {'200': {description: ok}}}}\n"),
			"components:\n", "webhooks:\n  w: {$ref: '#/components/pathItems/P'}\ncomponents:\n", 1), "/components/pathItems/P"},
		{"a security scheme", pathsWith("", "  securitySchemes:\n    A: {$ref: '#/components/securitySchemes/B'}\n"+
			"    B: {type: http, scheme: basic}\n"), "/components/securitySchemes/B"},
		{"a schema", pathsWith(getWith("/p", "      parameters: [{name: q, in: query, schema: {$ref: '#/components/schemas/S'}}]\n"+
			okResponses), "  schemas:\n    S: {type: string}\n"), ""},
		{"a link", pathsWith(getWith("/p", "      responses:\n        '200':\n          description: ok\n"+
			"          links: {l: {$ref: '#/components/links/L'}}\n"), "  links:\n    L: {operationId: x}\n"), "/components/links/L"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := compileExpanding(t, tc.src, -1)
			require.NotNil(t, doc, "with the budget off: %+v", diags)
			assert.False(t, openapitest.HasDiag(diags, diag.BudgetExceeded))

			if tc.target == "" {
				doc, diags = compileExpanding(t, tc.src, 1)
				require.NotNil(t, doc, "%+v", diags)
				assert.False(t, openapitest.HasDiag(diags, diag.BudgetExceeded))
				return
			}
			weight := weightAt(t, tc.src, tc.target) + bareUse
			doc, diags = compileExpanding(t, tc.src, weight)
			require.NotNil(t, doc, "at the declaration's weight, %d: %+v", weight, diags)
			assert.False(t, openapitest.HasDiag(diags, diag.BudgetExceeded))
			doc, diags = compileExpanding(t, tc.src, weight-1)
			assertRefused(t, doc, diags, weight-1)
		})
	}
}

// TestCompile_ACallbackNamingItselfIsChargedAtEachLevel pins what bounds a
// callback whose operation declares it again by $ref: each level of it that
// lowers charges the $ref its copy, down to the callback nesting bound, past
// which the map is kept and no $ref lowers, so the budget sees exactly one
// charge for each callback operation.
func TestCompile_ACallbackNamingItselfIsChargedAtEachLevel(t *testing.T) {
	t.Parallel()
	src := pathsWith(getWith("/p", "      callbacks: {c: {$ref: '#/components/callbacks/C'}}\n"+okResponses),
		"  callbacks:\n    C: {'{$request.body#/u}': {post: {responses: {'200': {description: ok}}, "+
			"callbacks: {again: {$ref: '#/components/callbacks/C'}}}}}\n")
	doc, diags := compileExpanding(t, src, -1)
	require.NotNil(t, doc, "with the budget off: %+v", diags)
	require.Len(t, doc.Services[0].Groups, 1)
	levels := len(doc.Services[0].Groups[0].Operations) - 1
	require.Greater(t, levels, 1, "the callback lowers below itself")
	charged := levels * (weightAt(t, src, "/components/callbacks/C") + bareUse)
	doc, diags = compileExpanding(t, src, charged)
	require.NotNil(t, doc, "at %d, a copy for each level: %+v", charged, diags)
	assert.False(t, openapitest.HasDiag(diags, diag.BudgetExceeded))
	doc, diags = compileExpanding(t, src, charged-1)
	assertRefused(t, doc, diags, charged-1)
}

// TestCompile_AReferenceIntoAnotherDeclarationIsChargedInFull pins the charge
// of a $ref naming a declaration nested in another one a $ref names: the IR
// holds the inner one twice, once inside each copy, so each $ref is charged
// its own declaration's weight and its own mapping, though the outer copy
// already weighed the inner.
func TestCompile_AReferenceIntoAnotherDeclarationIsChargedInFull(t *testing.T) {
	t.Parallel()
	src := pathsWith(getWith("/a", "      responses: {'200': {$ref: '#/components/responses/R'}}\n")+
		getWith("/b", "      responses:\n        '200':\n          description: ok\n"+
			"          headers: {H: {$ref: '#/components/responses/R/headers/H'}}\n"),
		"  responses:\n    R:\n      description: ok\n      headers: {H: {schema: {type: string}}}\n")
	both := weightAt(t, src, "/components/responses/R") + weightAt(t, src, "/components/responses/R/headers/H") +
		2*bareUse

	doc, diags := compileExpanding(t, src, both)
	require.NotNil(t, doc, "%+v", diags)
	assert.False(t, openapitest.HasDiag(diags, diag.BudgetExceeded))

	doc, diags = compileExpanding(t, src, both-1)
	assertRefused(t, doc, diags, both-1)
}

// TestCompile_ASchemaIsChargedAsOneNode pins the charge of a declaration
// holding a schema: one node whatever the schema holds, since it lowers once, to
// a type every copy refers to. Charged in full, the schema's twenty properties
// would cross this budget at the first $ref.
func TestCompile_ASchemaIsChargedAsOneNode(t *testing.T) {
	t.Parallel()
	properties := make([]string, 20)
	for j := range properties {
		properties[j] = fmt.Sprintf("p%d: {type: string}", j)
	}
	use := "      responses: {'200': {$ref: '#/components/responses/R'}}\n"
	src := pathsWith(getWith("/a", "      operationId: a\n"+use)+getWith("/b", "      operationId: b\n"+use),
		"  responses:\n    R: {description: ok, content: {application/json: {schema: {type: object, properties: {"+
			strings.Join(properties, ", ")+"}}}}}\n")
	weight := weightAt(t, src, "/components/responses/R") + bareUse

	doc, diags := compileExpanding(t, src, 2*weight)
	require.NotNil(t, doc, "%+v", diags)
	assert.False(t, openapitest.HasDiag(diags, diag.BudgetExceeded))
	bodyType := func(operation string) ir.TypeRef {
		resps := openapitest.FindOperation(t, doc, operation).Responses
		require.Len(t, resps, 1)
		require.NotNil(t, resps[0].Payload)
		require.Len(t, resps[0].Payload.Contents, 1)
		return resps[0].Payload.Contents[0].Type
	}
	assert.Equal(t, bodyType("a"), bodyType("b"), "both copies refer to one type")

	doc, diags = compileExpanding(t, src, 2*weight-1)
	assertRefused(t, doc, diags, 2*weight-1)
}

// TestCompile_AnAliasIsChargedBesideItsEnd pins the charge of a $ref whose
// chain passes through an alias: what the alias writes beside its own $ref
// lowers at every use, a parameter's description and a path item's every
// field, so the alias is charged what it writes beside its $ref, its own $ref
// aside, its end whole, and the use one node for its own mapping.
func TestCompile_AnAliasIsChargedBesideItsEnd(t *testing.T) {
	t.Parallel()
	param := pathsWith(getWith("/p", "      parameters: [{$ref: '#/components/parameters/A'}]\n"+okResponses),
		"  parameters:\n"+
			"    A: {$ref: '#/components/parameters/B', description: "+strings.Repeat("d", 40)+"}\n"+
			"    B: {name: q, in: query, schema: {type: string}}\n")
	item := pathsWith("  /p: {$ref: '#/components/pathItems/A'}\n", "  pathItems:\n"+
		"    A: {$ref: '#/components/pathItems/B', post: {responses: {'200': {description: ok}}}}\n"+
		"    B: {get: {responses: {'200': {description: ok}}}}\n")
	tests := []struct {
		name, src, alias, end string
	}{
		{"a parameter's description", param, "/components/parameters/A", "/components/parameters/B"},
		{"a path item's operation", item, "/components/pathItems/A", "/components/pathItems/B"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := compileExpanding(t, tc.src, -1)
			require.NotNil(t, doc, "with the budget off: %+v", diags)
			openapitest.RequireNoErrorDiags(t, diags)

			// The alias's $ref pair: the key (5) and its value, '#' and the end's pointer.
			refPair := 1 + len("$ref") + 1 + len("#"+tc.end)
			weight := weightAt(t, tc.src, tc.alias) - refPair + weightAt(t, tc.src, tc.end) + bareUse
			doc, diags = compileExpanding(t, tc.src, weight)
			require.NotNil(t, doc, "at the chain's weight, %d, one for the use among it: %+v", weight, diags)
			assert.False(t, openapitest.HasDiag(diags, diag.BudgetExceeded))
			doc, diags = compileExpanding(t, tc.src, weight-1)
			assertRefused(t, doc, diags, weight-1)
		})
	}
}

// TestCompile_AReferenceExpansionRefusalIsTheSameInEitherOrder pins what a
// refusal reports: nothing the lowering found. Either parameter fits the budget
// alone, so the one lowered first is copied and the other crosses; reporting
// what the copy found would report the keyword the schema keeps unread, a
// finding of the lowering alone, in one order alone.
func TestCompile_AReferenceExpansionRefusalIsTheSameInEitherOrder(t *testing.T) {
	t.Parallel()
	reserved := getWith("/a", "      parameters: [{$ref: '#/components/parameters/Accept'}]\n"+okResponses)
	long := getWith("/b", "      parameters: [{$ref: '#/components/parameters/P'}]\n"+okResponses)
	// Accept fits the budget alone, as P does, weighing 78: paramP's 25, a
	// description key (12) and a 40-byte value (41).
	components := "  parameters:\n    Accept: {name: Accept, in: query, schema: {type: string, bogus: 1}}\n" +
		"    P: {name: q, in: query, schema: {type: string}, description: " + strings.Repeat("x", 40) + "}\n"

	doc, diags := compileExpanding(t, pathsWith(reserved+long, components), -1)
	require.NotNil(t, doc)
	openapitest.AssertHasCode(t, diags, diag.UnknownSchemaKeyword, ir.SeverityInfo)

	for name, paths := range map[string]string{"reserved first": reserved + long, "reserved last": long + reserved} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := compileExpanding(t, pathsWith(paths, components), 78)
			assertRefused(t, doc, diags, 78)
		})
	}
}

// TestCompile_AReferenceExpansionRefusalKeepsWhatItsTableCanPlace pins what a
// refused document reports besides its refusal: what the load phase found,
// which no $ref's place in the walk changes, in the documents SourceTable
// lists. A refusal's findings are read against that table, which names no
// document a $ref read, so what the load phase found there is left out.
func TestCompile_AReferenceExpansionRefusalKeepsWhatItsTableCanPlace(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// ext.yaml's P declares neither schema nor content, which the load phase
	// reports there.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ext.yaml"), []byte("P: {name: q, in: query}\n"), 0o600))
	src := pathsWith(getWith("/p", "      parameters:\n        - $ref: './ext.yaml#/P'\n"+
		"        - $ref: '#/components/parameters/Missing'\n"+okResponses), paramP)
	sources := []compilers.Source{{Path: filepath.Join(dir, "root.yaml"), Data: []byte(src)}}
	compile := func(limit int) (*ir.Document, []ir.Diagnostic, int) {
		opts := compilers.Options{Reader: docloader.Default{},
			FormatOptions: openapi.Options{Limits: openapi.Limits{MaxReferenceExpansion: limit}}}
		doc, diags, err := openapi.New().Compile(t.Context(), sources, opts)
		require.NoError(t, err)
		return doc, diags, len(openapi.New().SourceTable(sources, opts))
	}

	doc, diags, _ := compile(-1)
	require.NotNil(t, doc)
	require.True(t, slices.ContainsFunc(diags, func(diagnostic ir.Diagnostic) bool { return diagnostic.Provenance.Source == 1 }),
		"the load phase reports in ext.yaml: %+v", diags)

	doc, diags, table := compile(1)
	assert.Nil(t, doc)
	_, outside := ir.FirstOutsideTable(diags, table)
	assert.False(t, outside, "every finding of a refusal indexes its table: %+v", diags)
	require.Len(t, diags, 2, "%+v", diags)
	assert.Equal(t, diag.UnresolvedRef, diags[0].Code, "the load phase's finding in the source comes first")
	assert.Zero(t, diags[0].Provenance.Source)
	assert.Equal(t, refusal(1), diags[1])
}

// itemWith returns a 3.2 document whose path item /p writes item, its own
// fields, and mounts a get and the additional operations LINK and UNLINK, each
// writing what operations gives it, beside the components.
func itemWith(item string, operations [3]string, components string) string {
	src := "openapi: 3.2.0\ninfo: {title: T, version: \"1\"}\npaths:\n  /p:\n" + item +
		"    get: {operationId: g, responses: {'200': {description: ok}}" + operations[0] + "}\n" +
		"    additionalOperations:\n"
	for i, method := range []string{"LINK", "UNLINK"} {
		src += fmt.Sprintf("      %s: {operationId: %s, responses: {'200': {description: ok}}%s}\n",
			method, strings.ToLower(method), operations[i+1])
	}
	return src + "components:\n" + components
}

// TestCompile_APathItemsAdditionalOperationsAreChargedWhatTheyCopy pins what a
// path item's additionalOperations entries, here LINK and UNLINK beside a get,
// are charged for what the item declares itself, each copying it (GitHub
// #1428): its inline parameter, which weighs 25 as paramP does, unless the
// entry writes its own; its summary, which every copy's PathDocs holds, the
// keyword and its text with a byte between, 7+1+1; its kept extension, the
// keyword and its raw value with a byte between, 3+1+3; and its server's ID,
// unless the entry names its own. A $ref'd parameter is charged at every
// operation, the first among them, with the $ref's own mapping.
func TestCompile_APathItemsAdditionalOperationsAreChargedWhatTheyCopy(t *testing.T) {
	t.Parallel()
	const kept = 7 + 1 + 1 + 3 + 1 + 3
	own := ", parameters: [{name: q, in: query, schema: {type: integer}}], servers: [{url: 'https://b.test'}]"
	fields := "    summary: s\n    x-k: v\n    servers: [{url: 'https://a.test'}]\n"
	for name, tc := range map[string]struct {
		src  string
		want func(server int) int
	}{
		"inline": {itemWith(fields+"    parameters: [{name: q, in: query, schema: {type: string}}]\n",
			[3]string{}, "  schemas: {}\n"), func(server int) int { return 2 * (25 + kept + server) }},
		"overridden": {itemWith(fields+"    parameters: [{name: q, in: query, schema: {type: string}}]\n",
			[3]string{"", "", own}, "  schemas: {}\n"), func(server int) int { return 25 + kept + server + kept }},
		"referenced": {itemWith(fields+"    parameters: [{$ref: '#/components/parameters/P'}]\n",
			[3]string{}, paramP), func(server int) int { return 3*(25+bareUse) + 2*(kept+server) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := compileExpanding(t, tc.src, -1)
			require.NotNil(t, doc)
			openapitest.RequireNoErrorDiags(t, diags)
			require.NotEmpty(t, openapitest.FindOperation(t, doc, "link").Servers)
			want := tc.want(len(openapitest.FindOperation(t, doc, "link").Servers[0]))

			doc, diags = compileExpanding(t, tc.src, want)
			require.NotNil(t, doc, "copies weighing the budget are within it: %v", diags)
			openapitest.RequireNoErrorDiags(t, diags)
			doc, diags = compileExpanding(t, tc.src, want-1)
			assertRefused(t, doc, diags, want-1)
		})
	}
}

// TestCompile_APathItemsFixedMethodsAreNotCharged pins that the fixed methods of
// a path item copy what it declares unchanged: their number bounds the copies,
// so neither a 3.1 item nor a 3.2 one mounting five of them, beside an inline
// parameter, a kept extension and a server, spends the budget at all.
func TestCompile_APathItemsFixedMethodsAreNotCharged(t *testing.T) {
	t.Parallel()
	var operations strings.Builder
	for _, method := range []string{"get", "put", "post", "delete", "patch"} {
		fmt.Fprintf(&operations, "    %s: {operationId: %s, responses: {'200': {description: ok}}}\n", method, method)
	}
	for _, version := range []string{"3.1.0", "3.2.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			src := "openapi: " + version + "\ninfo: {title: T, version: \"1\"}\npaths:\n  /p:\n" +
				"    x-k: v\n    servers: [{url: 'https://a.test'}]\n" +
				"    parameters: [{name: q, in: query, schema: {type: string}}]\n" + operations.String()
			doc, diags := compileExpanding(t, src, 1)
			require.NotNil(t, doc, "%v", diags)
			openapitest.RequireNoErrorDiags(t, diags)
			assert.NotEmpty(t, openapitest.FindOperation(t, doc, "patch").Servers)
		})
	}
}

// TestCompile_AnItemsAdditionalOperationsAreChargedInAnyOrder pins that every
// additionalOperations entry is charged, the first among them, so an item is
// charged the same in either order of its entries: LINK, writing its own
// parameter and server, takes the extension, 3+1+3, and UNLINK takes it, the
// parameter, weighing 25 as paramP does, and the server's ID. Leaving the
// first entry free refused the item with LINK first and admitted it with
// UNLINK first.
func TestCompile_AnItemsAdditionalOperationsAreChargedInAnyOrder(t *testing.T) {
	t.Parallel()
	const item = "openapi: 3.2.0\ninfo: {title: T, version: \"1\"}\npaths:\n  /p:\n" +
		"    x-k: v\n    servers: [{url: 'https://a.test'}]\n" +
		"    parameters: [{name: q, in: query, schema: {type: string}}]\n    additionalOperations:\n"
	const link = "      LINK: {operationId: link, parameters: [{name: q, in: query, schema: {type: integer}}], " +
		"servers: [{url: 'https://b.test'}], responses: {'200': {description: ok}}}\n"
	const unlink = "      UNLINK: {operationId: unlink, responses: {'200': {description: ok}}}\n"
	for name, src := range map[string]string{"LINK first": item + link + unlink, "UNLINK first": item + unlink + link} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := compileExpanding(t, src, -1)
			require.NotNil(t, doc)
			openapitest.RequireNoErrorDiags(t, diags)
			require.NotEmpty(t, openapitest.FindOperation(t, doc, "unlink").Servers)
			want := 3 + 1 + 3 + 25 + 3 + 1 + 3 + len(openapitest.FindOperation(t, doc, "unlink").Servers[0])

			doc, diags = compileExpanding(t, src, want)
			require.NotNil(t, doc, "copies weighing the budget are within it: %v", diags)
			openapitest.RequireNoErrorDiags(t, diags)
			doc, diags = compileExpanding(t, src, want-1)
			assertRefused(t, doc, diags, want-1)
		})
	}
}

// TestCompile_AnItemsParameterIsWeighedInItsOwnDocument pins that a parameter
// written beside a path item $ref is weighed where it is written when an
// operation of the item it names, in another document, takes it: as the
// source's grammar reads it, its schema one node, 25 as paramP weighs. The $ref
// is charged what the item weighs and what its mapping writes beside it, and
// LINK the parameter.
func TestCompile_AnItemsParameterIsWeighedInItsOwnDocument(t *testing.T) {
	t.Parallel()
	const item = "I:\n  get: {operationId: g, responses: {'200': {description: ok}}}\n" +
		"  additionalOperations:\n    LINK: {operationId: link, responses: {'200': {description: ok}}}\n"
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "other.yaml"), []byte(item), 0o600))
	src := "openapi: 3.2.0\ninfo: {title: T, version: \"1\"}\npaths:\n  /p:\n    $ref: './other.yaml#/I'\n" +
		"    parameters: [{name: q, in: query, schema: {type: object, properties: {a: {type: string}}}}]\n"
	sources := []compilers.Source{{Path: filepath.Join(dir, "root.yaml"), Data: []byte(src)}}
	compile := func(limit int) (*ir.Document, []ir.Diagnostic) {
		opts := compilers.Options{Reader: docloader.Default{},
			FormatOptions: openapi.Options{Limits: openapi.Limits{MaxReferenceExpansion: limit}}}
		doc, diags, err := openapi.New().Compile(t.Context(), sources, opts)
		require.NoError(t, err)
		return doc, diags
	}
	// The use's mapping less its $ref pair: the key (5) and './other.yaml#/I' (15).
	beside := weightAt(t, src, "/paths/~1p") - (1 + len("$ref")) - (1 + len("./other.yaml#/I"))
	want := weightAt(t, item, "/I") + beside + 25

	doc, diags := compile(want)
	require.NotNil(t, doc, "copies weighing the budget are within it: %v", diags)
	openapitest.RequireNoErrorDiags(t, diags)
	require.Len(t, openapitest.FindOperation(t, doc, "link").Params, 1, "LINK takes the parameter")
	doc, diags = compile(want - 1)
	assertRefused(t, doc, diags, want-1)
}

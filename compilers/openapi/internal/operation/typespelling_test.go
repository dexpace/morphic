// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation_test

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestPassedOverEntries_ReportsExtraMediaTypes covers the invalid document
// OpenAPI forbids: a content-style header or parameter declaring more than one
// media type. Only one can lower — ir.Property and ir.Parameter each hold one
// type — so the rest were dropped without a word until the position that takes
// one started naming what it left (GitHub #139).
func TestPassedOverEntries_ReportsExtraMediaTypes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		spec string
		at   string
	}{
		{
			name: "response header",
			spec: openapitest.PathsSpec("  /x:\n    get:\n      responses:\n" +
				"        \"200\":\n          description: ok\n          headers:\n" +
				"            H:\n              content:\n" +
				"                application/xml: {schema: {type: string}}\n" +
				"                application/json: {schema: {type: integer}}\n"),
			at: "/paths/~1x/get/responses/200/headers/H/content",
		},
		{
			name: "operation parameter",
			spec: openapitest.PathsSpec("  /x:\n    get:\n      parameters:\n" +
				"        - name: p\n          in: query\n          content:\n" +
				"              application/xml: {schema: {type: string}}\n" +
				"              application/json: {schema: {type: integer}}\n" +
				"      responses: {\"200\": {description: ok}}\n"),
			at: "/paths/~1x/get/parameters/0/content",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseFull(t, tc.spec)
			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, tc.at),
				"the ignored media types are named at the content map: %+v", diags)
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, tc.at),
				"application/xml", "the message names what was passed over, not only that something was")
		})
	}
}

// TestChooseSingleContentEntry_DoesNotFollowDeclarationOrder compiles a
// parameter and a header in every order of their entries. Each order lowers one
// entry, keeps the others whole on the Document, and reports them alike, so a
// reordered map changes nothing, and nothing an entry wrote is lost (GitHub
// #606). It is the diff the harness cannot run: such a document draws a
// validation error, where the order oracle stops.
func TestChooseSingleContentEntry_DoesNotFollowDeclarationOrder(t *testing.T) {
	t.Parallel()
	const (
		numberEntry = `application/json: {schema: {$ref: "#/components/schemas/Num"}}`
		plainEntry  = `text/plain: {schema: {$ref: "#/components/schemas/Str"}, example: hi, x-kept: 1}`
		xmlEntry    = `application/xml: {schema: {type: boolean}}`
	)
	spec := func(entries ...string) string {
		content := "\n                " + strings.Join(entries, "\n                ")
		return openapitest.PathsSpec(`  /x:
    get:
      operationId: getX
      parameters:
        - name: p
          in: query
          content:` + strings.ReplaceAll(content, "                ", "            ") + `
      responses:
        "200":
          description: ok
          headers:
            X-H:
              content:` + content + `
components:
  schemas:
    Num: {type: integer}
    Str: {type: string}
`)
	}
	const (
		paramMap    = "/paths/~1x/get/parameters/0/content"
		headerMap   = "/paths/~1x/get/responses/200/headers/X-H/content"
		xmlValue    = `{"schema":{"type":"boolean"}}`
		plainValue  = `{"example":"hi","schema":{"$ref":"#/components/schemas/Str"},"x-kept":1}`
		wantWarning = `"application/json" is lowered and "application/xml", "text/plain" kept verbatim under the document's Unmodeled`
	)
	wantValues := map[string]string{
		"openapi:" + paramMap + "/application~1xml":  xmlValue,
		"openapi:" + paramMap + "/text~1plain":       plainValue,
		"openapi:" + headerMap + "/application~1xml": xmlValue,
		"openapi:" + headerMap + "/text~1plain":      plainValue,
	}

	for _, entries := range [][]string{
		{numberEntry, plainEntry, xmlEntry}, {numberEntry, xmlEntry, plainEntry},
		{plainEntry, numberEntry, xmlEntry}, {plainEntry, xmlEntry, numberEntry},
		{xmlEntry, numberEntry, plainEntry}, {xmlEntry, plainEntry, numberEntry},
	} {
		doc, diags := parseFull(t, spec(entries...))
		for name, elected := range map[string]func(*testing.T, *ir.Document) (ir.TypeID, string, ir.Unmodeled){
			"parameter": electedParam, "header": electedHeader,
		} {
			target, mediaType, unmodeled := elected(t, doc)
			assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Num"), target, "%s, %q", name, entries)
			assert.Equal(t, "application/json", mediaType, "%s, %q", name, entries)
			assert.Empty(t, unmodeled, "%s, %q: a passed-over entry is the document's", name, entries)
		}
		got := make(map[string]string, len(doc.Unmodeled))
		for key, entry := range doc.Unmodeled {
			assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, key)
			got[key] = string(entry.Value)
		}
		assert.Equal(t, wantValues, got, "%q", entries)
		for _, at := range []string{paramMap, headerMap} {
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, at),
				wantWarning, "%q", entries)
		}
	}
}

// TestPassedOverEntries_KeepsEntriesAMergeKeyWrote holds the keeper to the map
// the election read: a `content` written through `<<` is the parser's, and a
// read of the raw mapping that missed it would keep nothing.
func TestPassedOverEntries_KeepsEntriesAMergeKeyWrote(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, `openapi: 3.1.0
info: {title: t, version: "1"}
x-shared: &shared
  content:
    text/plain: {schema: {type: string}}
    application/json: {schema: {type: integer}}
paths:
  /x:
    get:
      operationId: getX
      parameters:
        - {name: p, in: query, <<: *shared}
      responses: {"200": {description: ok}}
`)
	target, mediaType, _ := electedParam(t, doc)
	assert.Equal(t, ir.TypeID("type/primitive/integer"), target)
	assert.Equal(t, "application/json", mediaType)
	assert.Contains(t, doc.Unmodeled, "openapi:/paths/~1x/get/parameters/0/content/text~1plain")
}

// passedOverSpec is a parameter whose content writes three entries, the second
// being xml.
func passedOverSpec(xml string) string {
	return openapitest.PathsSpec(`  /x:
    get:
      operationId: getX
      parameters:
        - name: p
          in: query
          content:
            application/json: {schema: {type: integer}}
            application/xml: ` + xml + `
            text/plain: {schema: {type: string}}
      responses: {"200": {description: ok}}
`)
}

// TestPassedOverEntries_NamesOnlyWhatItKept holds the warning to what reached
// the IR: an entry whose node cannot be kept is reported as unpreservable, and
// naming it as kept as well would announce a preservation that did not happen.
// An extension no JSON holds is left out wherever it is kept, so an entry
// writing one is kept and named as its twin without it is, the extension
// alone dropped with its own warning.
func TestPassedOverEntries_NamesOnlyWhatItKept(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, passedOverSpec("{example: .nan}"))
	_, mediaType, _ := electedParam(t, doc)
	assert.Equal(t, "application/json", mediaType)
	assert.Equal(t, []string{"openapi:/paths/~1x/get/parameters/0/content/text~1plain"},
		slices.Sorted(maps.Keys(doc.Unmodeled)))
	openapitest.AssertHasCode(t, diags, diag.UnpreservableConstruct, ir.SeverityError)
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning,
		"/paths/~1x/get/parameters/0/content"),
		`"application/json" is lowered and "text/plain" kept verbatim under the document's Unmodeled`)

	extension, extensionDiags := parseFull(t, passedOverSpec("{x-nan: .nan}"))
	twin, twinDiags := parseFull(t, passedOverSpec("{}"))
	assert.Equal(t, twin.Unmodeled, extension.Unmodeled, "the entry is kept as its twin")
	assert.Contains(t, openapitest.DiagMessageAt(t, extensionDiags, diag.DegradedConstruct, ir.SeverityWarning,
		"/paths/~1x/get/parameters/0/content/application~1xml"), `extension "x-nan" could not be serialized`)
	assert.Len(t, extensionDiags, len(twinDiags)+1, "and reported as its twin, but for the extension's warning")
	_, refused := openapitest.FirstDiag(extensionDiags, diag.UnpreservableConstruct)
	assert.False(t, refused, "nothing is refused")
}

// TestPassedOverEntries_QuotesWhatItNames holds the warning to one line that names
// each entry: a key is the document's own text, so a line break in one would start
// a line of the report, and a comma would read as two entries.
func TestPassedOverEntries_QuotesWhatItNames(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.PathsSpec(`  /x:
    get:
      operationId: getX
      parameters:
        - name: p
          in: query
          content:
            application/json: {schema: {type: integer}}
            "text/a,text/b": {}
            "text/c\nerror: forged": {}
      responses: {"200": {description: ok}}
`))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning,
		"/paths/~1x/get/parameters/0/content"),
		`"application/json" is lowered and "text/a,text/b", "text/c\nerror: forged" kept verbatim under the document's Unmodeled`)
}

// TestPassedOverEntries_KeepsEveryEntryAndNamesTheLowest holds a map at the bound
// on the names one warning lists and one past it, declared in both orders: the
// bound shortens the line and drops no entry, what it leaves out must not follow
// the document, and the count must exclude the elected entry, which is no name.
func TestPassedOverEntries_KeepsEveryEntryAndNamesTheLowest(t *testing.T) {
	t.Parallel()
	const at = "/paths/~1x/get/parameters/0/content"
	for _, passedOver := range []int{annotation.MaxUnknownKeys, annotation.MaxUnknownKeys + 1} {
		keys := make([]string, 0, passedOver+1)
		for i := range passedOver + 1 {
			keys = append(keys, fmt.Sprintf("text/%03d", i))
		}
		wantKept := make([]string, 0, passedOver)
		for _, key := range keys[1:] {
			wantKept = append(wantKept, "openapi:"+at+"/"+strings.ReplaceAll(key, "/", "~1"))
		}
		wantMore := ""
		if rest := passedOver - annotation.MaxUnknownKeys; rest > 0 {
			wantMore = fmt.Sprintf(" and %d more", rest)
		}
		reversed := slices.Clone(keys)
		slices.Reverse(reversed)
		for _, declared := range [][]string{keys, reversed} {
			var spec strings.Builder
			spec.WriteString("  /x:\n    get:\n      operationId: getX\n      parameters:\n" +
				"        - name: p\n          in: query\n          content:\n")
			for _, key := range declared {
				fmt.Fprintf(&spec, "            %s: {}\n", key)
			}
			spec.WriteString("      responses: {\"200\": {description: ok}}\n")
			doc, diags := parseFull(t, openapitest.PathsSpec(spec.String()))

			_, mediaType, _ := electedParam(t, doc)
			assert.Equal(t, keys[0], mediaType)
			assert.Equal(t, wantKept, slices.Sorted(maps.Keys(doc.Unmodeled)))
			assert.Equal(t, 0, openapitest.CountDiagsAt(diags, diag.UnknownKeyBudget, ir.SeverityWarning))
			warning := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, at)
			assert.Equal(t, annotation.MaxUnknownKeys, strings.Count(warning, `"text/`)-1, "a warning stays one short line")
			lastNamed := strconv.Quote(keys[annotation.MaxUnknownKeys])
			assert.Contains(t, warning, lastNamed+wantMore+" kept verbatim")
		}
	}
}

// TestPassedOverEntries_KeepsOneCopyPerDeclaration lowers a parameter and a header
// through several references. What they pass over belongs to the declaration, so
// the Document holds it once and no reference copies it, and the walk reads it
// once, its warning standing once in the walk's own report rather than left to
// compile.Diags to drop: the work grows with the source, not with its product with
// the references (GitHub #1240).
func TestPassedOverEntries_KeepsOneCopyPerDeclaration(t *testing.T) {
	t.Parallel()
	const (
		paramMap  = "/components/parameters/P/content"
		headerMap = "/components/headers/H/content"
	)
	var spec strings.Builder
	for _, name := range []string{"a", "b", "c"} {
		fmt.Fprintf(&spec, `  /%[1]s:
    get:
      operationId: %[1]s
      parameters:
        - $ref: "#/components/parameters/P"
      responses:
        "200":
          description: ok
          headers:
            X-H: {$ref: "#/components/headers/H"}
`, name)
	}
	spec.WriteString(`components:
  parameters:
    P:
      name: q
      in: query
      content:
        application/json: {schema: {type: integer}}
        text/plain: {schema: {type: string}}
  headers:
    H:
      content:
        application/json: {schema: {type: integer}}
        text/plain: {schema: {type: string}}
`)
	src := openapitest.PathsSpec(spec.String())
	doc, diags := parseFull(t, src)

	assert.Equal(t, []string{"openapi:" + headerMap + "/text~1plain", "openapi:" + paramMap + "/text~1plain"},
		slices.Sorted(maps.Keys(doc.Unmodeled)))
	for _, name := range []string{"a", "b", "c"} {
		operation := openapitest.FindOperation(t, doc, name)
		require.Len(t, operation.Params, 1)
		assert.Empty(t, operation.Params[0].Unmodeled, name)
		require.Len(t, operation.Responses, 1)
		require.Len(t, operation.Responses[0].Headers, 1)
		assert.Empty(t, operation.Responses[0].Headers[0].Unmodeled, name)
	}
	assert.Equal(t, 2, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityWarning), "%+v", diags)
	_, reported := serviceAsReported(t, src)
	assert.Equal(t, []jsontext.Pointer{headerMap, paramMap}, openapitest.PointersOf(reported, diag.DegradedConstruct),
		"%+v", reported)
}

// TestPassedOverEntries_KeepsOneAtEveryPosition puts a content map of two
// entries at each position the service walk reaches the election from: a path
// item's, an operation's, a callback's and a webhook's parameter, and a success,
// error-range and default response's, a form part's and a 3.2 sequential item's
// header. Each route hands the walk down itself, so one handing its lowerings a
// walk of their own would keep its entry from the Document. Each map keeps one
// entry, and the walk warns once at each.
func TestPassedOverEntries_KeepsOneAtEveryPosition(t *testing.T) {
	t.Parallel()
	src := openapitest.PathsSpecVer("3.2.0", fmt.Sprintf(`  /x:
    parameters:
      - {name: i, in: query, content: %[1]s}
    get:
      parameters:
        - {name: q, in: query, content: %[1]s}
      responses:
        "200":
          description: ok
          headers:
            X-Ok: {content: %[1]s}
          content:
            multipart/mixed:
              itemSchema: {type: string}
              itemEncoding:
                headers:
                  X-Item: {content: %[1]s}
        "4XX":
          description: error
          headers:
            X-Error: {content: %[1]s}
        default:
          description: other
          headers:
            X-Default: {content: %[1]s}
      callbacks:
        cb:
          "{$request.query.q}":
            post:
              parameters:
                - {name: c, in: query, content: %[1]s}
              responses: {"200": {description: ok}}
    post:
      requestBody:
        content:
          multipart/form-data:
            schema: {type: object, properties: {f: {type: string}}}
            encoding:
              f:
                headers:
                  X-Part: {content: %[1]s}
      responses: {"200": {description: ok}}
webhooks:
  hook:
    post:
      parameters:
        - {name: w, in: query, content: %[1]s}
      responses: {"200": {description: ok}}
`, "{application/json: {schema: {type: integer}}, text/plain: {schema: {type: string}}}"))
	contentMaps := []jsontext.Pointer{
		"/paths/~1x/parameters/0/content",
		"/paths/~1x/get/parameters/0/content",
		"/paths/~1x/get/responses/200/headers/X-Ok/content",
		"/paths/~1x/get/responses/200/content/multipart~1mixed/itemEncoding/headers/X-Item/content",
		"/paths/~1x/get/responses/4XX/headers/X-Error/content",
		"/paths/~1x/get/responses/default/headers/X-Default/content",
		"/paths/~1x/get/callbacks/cb/{$request.query.q}/post/parameters/0/content",
		"/paths/~1x/post/requestBody/content/multipart~1form-data/encoding/f/headers/X-Part/content",
		"/webhooks/hook/post/parameters/0/content",
	}
	wantKept := make([]string, 0, len(contentMaps))
	for _, at := range contentMaps {
		wantKept = append(wantKept, "openapi:"+string(at)+"/text~1plain")
	}
	slices.Sort(wantKept)
	slices.Sort(contentMaps)

	doc, _ := parseFull(t, src)
	assert.Equal(t, wantKept, slices.Sorted(maps.Keys(doc.Unmodeled)))
	_, reported := serviceAsReported(t, src)
	assert.Equal(t, contentMaps, openapitest.PointersOf(reported, diag.DegradedConstruct), "%+v", reported)
}

// TestChooseSingleContentEntry_OneEntryIsSilent is the control: the legal
// one-entry spelling must not warn, or every content-style header and parameter
// would.
func TestChooseSingleContentEntry_OneEntryIsSilent(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.PathsSpec("  /x:\n    get:\n      responses:\n"+
		"        \"200\":\n          description: ok\n          headers:\n"+
		"            H:\n              content:\n"+
		"                application/xml: {schema: {type: string}}\n"))
	assert.Equal(t, 0, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityWarning),
		"one media type is the legal spelling: %+v", diags)
}

// TestElectTypeSpelling_NeitherSpelling covers a header that declares no type at
// all. It is legal — a header may carry only a description — and must lower to
// the top type without reporting a loss, since nothing was written to lose.
func TestElectTypeSpelling_NeitherSpelling(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.PathsSpec("  /x:\n    get:\n      operationId: untypedHeader\n      responses:\n"+
		"        \"200\":\n          description: ok\n          headers:\n"+
		"            H: {description: untyped}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	headers := openapitest.FindOperation(t, doc, "untypedHeader").Responses[0].Headers
	require.Len(t, headers, 1)
	assert.Equal(t, ir.TypeID("type/primitive/any"), headers[0].Type.Target,
		"a header declaring no type lowers to the top type")
	assert.Nil(t, headers[0].Encoding, "no content map means no media type")
	assert.Equal(t, "untyped", headers[0].Docs.Description)
}

// TestElectTypeSpelling_CoDeclaredSpellingsElectContent covers the invalid
// document OpenAPI forbids at the two positions one rule governs: a parameter,
// and a header which follows the parameter rules, declaring `schema` and
// `content` together. The table reports the rule broken, and each position
// holds one type, so one spelling is elected and the other kept verbatim beside
// it — where both positions used to take one in silence, and in opposite
// directions (GitHub #320).
func TestElectTypeSpelling_CoDeclaredSpellingsElectContent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		spec    string
		at      string
		elected func(*testing.T, *ir.Document) (ir.TypeID, string, ir.Unmodeled)
	}{
		{
			name: "operation parameter",
			spec: openapitest.PathsSpec(`  /x:
    get:
      operationId: getX
      parameters:
        - name: p
          in: query
          schema: {type: integer}
          content:
            application/json: {schema: {type: string}}
      responses: {"200": {description: ok}}
`),
			at:      "/paths/~1x/get/parameters/0",
			elected: electedParam,
		},
		{
			name: "response header",
			spec: openapitest.PathsSpec(`  /x:
    get:
      operationId: getX
      responses:
        "200":
          description: ok
          headers:
            X-H:
              schema: {type: integer}
              content:
                application/json: {schema: {type: string}}
`),
			at:      "/paths/~1x/get/responses/200/headers/X-H",
			elected: electedHeader,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, tc.spec)
			assert.Equal(t, []string{"openapi/validation/validation-mutually-exclusive-fields at " + tc.at},
				errorFindings(diags))
			target, mediaType, unmodeled := tc.elected(t, doc)

			assert.Equal(t, ir.TypeID("type/primitive/string"), target,
				"the content entry's schema is the type, not the schema written beside it")
			assert.Equal(t, "application/json", mediaType,
				"and the media type it names reaches the field that models it")

			entry, ok := unmodeled["openapi:schema"]
			require.True(t, ok, "the passed-over schema is kept verbatim; got %v", unmodeled)
			assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
			assert.JSONEq(t, `{"type":"integer"}`, string(entry.Value))
			assert.Equal(t, jsontext.Pointer(tc.at+"/schema"), entry.Provenance.Pointer,
				"located at the keyword itself, not at the object that carried it")

			message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, tc.at+"/schema")
			assert.Contains(t, message, "lowered as its content", "the message names the elected spelling")
			assert.Contains(t, message, "with schema kept verbatim", "and the one it passed over")
		})
	}
}

// TestElectTypeSpelling_SoleSpellingReportsNothing is the control. A position
// that writes one spelling has no election to make, so it must keep nothing and
// say nothing — otherwise every well-formed parameter and header in every
// document would carry a residue entry and a warning.
func TestElectTypeSpelling_SoleSpellingReportsNothing(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.PathsSpec(`  /x:
    get:
      operationId: getX
      parameters:
        - name: bySchema
          in: query
          schema: {type: string}
        - name: byContent
          in: query
          content:
            application/json: {schema: {type: string}}
      responses:
        "200":
          description: ok
          headers:
            X-Schema: {schema: {type: string}}
            X-Content:
              content:
                application/json: {schema: {type: string}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Equal(t, 0, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityWarning),
		"one spelling is the legal form, so there is no election to announce: %+v", diags)

	operation := openapitest.FindOperation(t, doc, "getX")
	require.Len(t, operation.Params, 2)
	for _, parameter := range operation.Params {
		assertNoPassedOverSpelling(t, parameter.Unmodeled, parameter.Name.Source)
	}
	require.Len(t, operation.Responses, 1)
	require.Len(t, operation.Responses[0].Headers, 2)
	for _, header := range operation.Responses[0].Headers {
		assertNoPassedOverSpelling(t, header.Unmodeled, header.WireName)
	}
}

// TestElectTypeSpelling_ElectedContentWithoutASchemaStillWins pins the edge the
// election's rationale is stated against: `content` is elected because it is the
// more expressive spelling, and the rule holds even at the one shape where it is
// not — an entry naming a media type but no schema.
//
// The type is `any` and the declared integer sits beside it, rather than the
// other way round. Electing per entry would recover this case and lose what the
// election is for: two documents alike but for whether an entry names a schema
// would then elect different spellings, which is the disagreement being fixed.
func TestElectTypeSpelling_ElectedContentWithoutASchemaStillWins(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.PathsSpec(`  /x:
    get:
      operationId: getX
      parameters:
        - name: p
          in: query
          schema: {type: integer}
          content:
            application/json: {}
      responses: {"200": {description: ok}}
`))
	operation := openapitest.FindOperation(t, doc, "getX")
	require.Len(t, operation.Params, 1)
	assert.Equal(t, ir.TypeID("type/primitive/any"), operation.Params[0].Type.Target,
		"the elected content states no schema, so the position states no type")
	require.Len(t, operation.Bindings.HTTP, 1)
	require.Len(t, operation.Bindings.HTTP[0].ParamBindings, 1)
	assert.Equal(t, "application/json", operation.Bindings.HTTP[0].ParamBindings[0].ContentType,
		"the media type it does state is still modelled")

	at := "/paths/~1x/get/parameters/0/schema"
	entry, ok := operation.Params[0].Unmodeled["openapi:schema"]
	require.True(t, ok, "and the passed-over schema is kept; got %v", operation.Params[0].Unmodeled)
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.JSONEq(t, `{"type":"integer"}`, string(entry.Value))
	assert.Equal(t, jsontext.Pointer(at), entry.Provenance.Pointer)

	message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, at)
	assert.Contains(t, message, "lowered as its content", "the message names the elected spelling")
}

// TestElectTypeSpelling_UnusableContentElectsSchemaAndKeepsIt covers the other
// direction. A `content` map yielding no entry states no type, so the schema is
// elected instead — but the document declared both spellings either way, and the
// one passed over is kept and named exactly as it is when content wins.
//
// The library's validator reports the empty map beside this, which is the same
// invalidity seen from its angle rather than a second finding: Compile lowers the
// whole document rather than stopping at it, so the assertions below are reached.
func TestElectTypeSpelling_UnusableContentElectsSchemaAndKeepsIt(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.PathsSpec(`  /x:
    get:
      operationId: getX
      parameters:
        - name: p
          in: query
          schema: {type: integer}
          content: {}
      responses: {"200": {description: ok}}
`))
	operation := openapitest.FindOperation(t, doc, "getX")
	require.Len(t, operation.Params, 1)
	assert.Equal(t, ir.TypeID("type/primitive/integer"), operation.Params[0].Type.Target,
		"the schema is the type, since the content map names none")
	require.Len(t, operation.Bindings.HTTP, 1)
	require.Len(t, operation.Bindings.HTTP[0].ParamBindings, 1)
	assert.Empty(t, operation.Bindings.HTTP[0].ParamBindings[0].ContentType,
		"and there is no media type to record")

	at := "/paths/~1x/get/parameters/0/content"
	entry, ok := operation.Params[0].Unmodeled["openapi:content"]
	require.True(t, ok, "the passed-over content map is kept verbatim; got %v", operation.Params[0].Unmodeled)
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.JSONEq(t, `{}`, string(entry.Value))
	assert.Equal(t, jsontext.Pointer(at), entry.Provenance.Pointer)

	message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, at)
	assert.Contains(t, message, "lowered as its schema", "the message names the elected spelling")
	assert.Contains(t, message, "with content kept verbatim", "and the one it passed over")
}

// TestParamContent_MergedFieldIsKept pins that a content-only field merged into
// the media type through `<<` is kept like one written directly: the parser
// models the field, so nothing else would report it.
func TestParamContent_MergedFieldIsKept(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpecVer("3.2.0", `  /a:
    get:
      operationId: a
      parameters:
        - name: f
          in: query
          content:
            application/json:
              <<: {itemSchema: {type: string}}
              schema: {type: integer}
      responses: {"200": {description: ok}}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	operation := openapitest.FirstOperation(t, svc)
	require.Len(t, operation.Params, 1)
	kept, ok := operation.Params[0].Unmodeled["openapi:content/application~1json/itemSchema"]
	require.True(t, ok, "got %v", slices.Sorted(maps.Keys(operation.Params[0].Unmodeled)))
	assert.JSONEq(t, `{"type":"string"}`, string(kept.Value))
}

// TestParamContent_MediaTypeFieldsReachTheParameter pins GitHub #611 at the
// parameter position: electing a `content` entry used to read only the media
// type's schema, so the object's example/examples, its x-*, its undeclared keys
// and the parser-modelled fields no ir.Parameter holds vanished with no field,
// no Unmodeled entry and no diagnostic.
func TestParamContent_MediaTypeFieldsReachTheParameter(t *testing.T) {
	t.Parallel()
	spec := `openapi: 3.2.0
info: {title: T, version: "1"}
paths:
  /search:
    get:
      operationId: search
      parameters:
        - name: filter
          in: query
          content:
            application/json:
              schema: {type: object, properties: {kind: {type: string}}}
              examples:
                one: {summary: One, value: {kind: a}}
              itemSchema: {type: string}
              x-note: note
              bogus: B
      responses: {"200": {description: ok}}
`
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	operation := openapitest.FirstOperation(t, svc)
	require.Len(t, operation.Params, 1)
	param := operation.Params[0]

	require.Len(t, param.Examples, 1, "the media type's own examples reach the parameter")
	assert.Equal(t, "one", param.Examples[0].Name)
	assert.Equal(t, "One", param.Examples[0].Summary)
	require.NotNil(t, param.Examples[0].Value)

	key := func(name string) string { return "openapi:content/application~1json/" + name }
	assert.Equal(t, ir.ReasonVendorExtension, param.Unmodeled[key("x-note")].Reason,
		"the media type's x-* survives under the content entry's own scope; got %v",
		slices.Sorted(maps.Keys(param.Unmodeled)))
	assert.Equal(t, ir.ReasonNoIRHome, param.Unmodeled[key("itemSchema")].Reason,
		"a parser-modelled field with no ir.Parameter home is kept verbatim rather than dropped")
	assert.Equal(t, ir.ReasonOutOfScope, param.Unmodeled[key("bogus")].Reason,
		"an undefined key keeps today's grading")
	openapitest.AssertInfoDiagAt(t, diags, "/paths/~1search/get/parameters/0/content/application~1json/itemSchema")
}

// TestHeaderContent_MediaTypeFieldsReachTheProperty is the header half of GitHub
// #611: the same one-field read is what dropped a content-style header's media
// type fields, so the same fix reaches them on the Property.
func TestHeaderContent_MediaTypeFieldsReachTheProperty(t *testing.T) {
	t.Parallel()
	spec := `openapi: 3.2.0
info: {title: T, version: "1"}
paths:
  /reports:
    get:
      operationId: getReport
      responses:
        "200":
          description: ok
          headers:
            X-Report:
              content:
                application/json:
                  schema: {type: object, properties: {hits: {type: integer}}}
                  examples:
                    hit: {summary: One hit, value: {hits: 1}}
                  itemSchema: {type: string}
                  x-hdr: hdr
`
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	header := openapitest.FirstOperation(t, svc).Responses[0].Headers[0]

	require.Len(t, header.Examples, 1, "the media type's own examples reach the header")
	assert.Equal(t, "hit", header.Examples[0].Name)
	assert.Equal(t, "One hit", header.Examples[0].Summary)
	key := func(name string) string { return "openapi:content/application~1json/" + name }
	assert.Equal(t, ir.ReasonVendorExtension, header.Unmodeled[key("x-hdr")].Reason)
	assert.Equal(t, ir.ReasonNoIRHome, header.Unmodeled[key("itemSchema")].Reason)
	openapitest.AssertInfoDiagAt(t, diags, "/paths/~1reports/get/responses/200/headers/X-Report/content/application~1json/itemSchema")
}

// TestParamAndHeaderSchema_NeverRecordContentFields is the passed-over case: the
// schema spelling elects no media type, so nothing content-scoped can appear on
// the carrier and no info is reported.
func TestParamAndHeaderSchema_NeverRecordContentFields(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /plain:
    get:
      operationId: plain
      parameters:
        - {name: filter, in: query, schema: {type: string}}
      responses:
        "200":
          description: ok
          headers:
            X-Plain: {schema: {type: string}}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	operation := openapitest.FirstOperation(t, svc)
	require.Len(t, operation.Params, 1)
	for key := range operation.Params[0].Unmodeled {
		assert.NotContains(t, key, "openapi:content/", "the schema spelling elects no media type")
	}
	assert.Empty(t, operation.Params[0].Examples)
	require.Len(t, operation.Responses[0].Headers, 1)
	for key := range operation.Responses[0].Headers[0].Unmodeled {
		assert.NotContains(t, key, "openapi:content/")
	}
	assert.Empty(t, operation.Responses[0].Headers[0].Examples)
	assert.Zero(t, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityInfo),
		"nothing was passed over, so nothing is announced")
}

// electedParam reads what the election left on the operation's single
// parameter: its type, the media type on its binding, and its Unmodeled.
func electedParam(t *testing.T, doc *ir.Document) (ir.TypeID, string, ir.Unmodeled) {
	t.Helper()
	operation := openapitest.FindOperation(t, doc, "getX")
	require.Len(t, operation.Params, 1)
	require.Len(t, operation.Bindings.HTTP, 1)
	require.Len(t, operation.Bindings.HTTP[0].ParamBindings, 1)
	return operation.Params[0].Type.Target, operation.Bindings.HTTP[0].ParamBindings[0].ContentType, operation.Params[0].Unmodeled
}

// electedHeader reads the same three things off the operation's single response
// header, where the media type has a different home.
func electedHeader(t *testing.T, doc *ir.Document) (ir.TypeID, string, ir.Unmodeled) {
	t.Helper()
	responses := openapitest.FindOperation(t, doc, "getX").Responses
	require.Len(t, responses, 1)
	headers := responses[0].Headers
	require.Len(t, headers, 1)
	require.NotNil(t, headers[0].Encoding, "a content-style header records its media type")
	return headers[0].Type.Target, headers[0].Encoding.MediaType, headers[0].Unmodeled
}

// assertNoPassedOverSpelling requires that neither spelling was kept verbatim at
// a position that declared only one of them.
func assertNoPassedOverSpelling(t *testing.T, unmodeled ir.Unmodeled, at string) {
	t.Helper()
	assert.NotContains(t, unmodeled, "openapi:schema", "%s kept a schema it never passed over", at)
	assert.NotContains(t, unmodeled, "openapi:content", "%s kept a content map it never passed over", at)
}

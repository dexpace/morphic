// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemaname_test

import (
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaname"
	"github.com/dexpace/morphic/engine/docloader"
)

// head is the part of every fixture before its paths.
const head = "openapi: 3.1.0\ninfo: {title: T, version: \"1\"}\n"

// table loads spec as root.yaml beside others, each written to disk under its
// name, and returns the statement table over what the load bound.
func table(t *testing.T, spec string, others map[string]string) *schemaast.SchemaCache {
	t.Helper()
	dir := t.TempDir()
	for name, body := range others {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	}
	doc, _, err := load.Load(t.Context(), 0, compilers.Source{Path: filepath.Join(dir, "root.yaml"),
		Data: []byte(spec)}, load.Options{Reader: docloader.Default{}})
	require.NoError(t, err)
	require.NotNil(t, doc)
	return schemaast.NewSchemaCache(schemaast.Source{Bindings: doc.Bindings, Rules: doc.Dialects})
}

// documentPointerAt is the source's position at pointer.
func documentPointerAt(pointer string) reftable.DocumentPointer {
	return reftable.DocumentPointer{Doc: reftable.Source, Pointer: jsontext.Pointer(pointer)}
}

// docNamed returns the number of the document the table read as name.
func docNamed(t *testing.T, statements *schemaast.SchemaCache, name string) reftable.DocID {
	t.Helper()
	tb := statements.ReferenceTargets()
	for id := range tb.DocumentCount() {
		if strings.HasSuffix(tb.Document(reftable.DocID(id)).Name, "/"+name) {
			return reftable.DocID(id)
		}
	}
	require.FailNow(t, "the load read no document named "+name)
	return 0
}

// TestAt_NamesASchemaByItsStructure pins the walk down a schema from its
// owner: each step composes the enclosing name by role (items,
// additionalProperties, contentSchema, a patternProperties entry, a
// prefixItems slot) or, for a keyed map, takes the key itself. A key is never
// read as a keyword (GitHub #518), and a branch holding no $ref is named
// variant_N. A namer with no table names these as one with the document does,
// since the owner is the component.
func TestAt_NamesASchemaByItsStructure(t *testing.T) {
	t.Parallel()
	const spec = head + "paths: {}\ncomponents: {schemas: {Foo: {type: object}}}\n"
	tests := []struct {
		name, pointer, want string
	}{
		{"a bare component", "/components/schemas/Foo", "Foo"},
		{"items under a component", "/components/schemas/Foo/items", compilerkit.SubHint("Foo", "item")},
		{"nested roles", "/components/schemas/Foo/items/additionalProperties",
			compilerkit.SubHint(compilerkit.SubHint("Foo", "item"), "value")},
		{"a property literally named items is not the items keyword", "/components/schemas/Foo/properties/items", "items"},
		{"a property named items holding an array names its own items by role",
			"/components/schemas/Foo/properties/items/items", compilerkit.SubHint("items", "item")},
		{"a property literally named properties holding items names its own items by role",
			"/components/schemas/Foo/properties/properties/items", compilerkit.SubHint("properties", "item")},
		{"a property named additionalProperties whose own additionalProperties is a role",
			"/components/schemas/Foo/properties/additionalProperties/additionalProperties",
			compilerkit.SubHint("additionalProperties", "value")},
		{"a patternProperties entry whose pattern holds ~1", "/components/schemas/Foo/patternProperties/a~1b",
			compilerkit.SubHint("Foo", "pattern")},
		{"a patternProperties entry keyed items is not the items keyword",
			"/components/schemas/Foo/patternProperties/items", compilerkit.SubHint("Foo", "pattern")},
		{"an items entry inside a patternProperties entry keyed items",
			"/components/schemas/Foo/patternProperties/items/items",
			compilerkit.SubHint(compilerkit.SubHint("Foo", "pattern"), "item")},
		{"a $defs entry keyed items", "/components/schemas/Foo/$defs/items", "items"},
		{"a dependentSchemas entry keyed items", "/components/schemas/Foo/dependentSchemas/items", "items"},
		{"a definitions entry keyed items", "/components/schemas/Foo/definitions/items", "items"},
		{"a dependencies entry keyed items", "/components/schemas/Foo/dependencies/items", "items"},
		{"a contentSchema", "/components/schemas/Foo/contentSchema", compilerkit.SubHint("Foo", "content")},
		{"a prefixItems slot", "/components/schemas/Foo/prefixItems/2", compilerkit.SubHint("Foo", "2")},
		{"a slot of a tuple written as a list of items", "/components/schemas/Foo/items/1", compilerkit.SubHint("Foo", "1")},
		{"an items member that is no slot is named after its own token", "/components/schemas/Foo/items/x", "x"},
		{"a tuple's rest beside a list of items", "/components/schemas/Foo/additionalItems", compilerkit.SubHint("Foo", "item")},
		{"a prefixItems member that is no slot is named after its own token",
			"/components/schemas/Foo/prefixItems/x", "x"},
		{"an enum member a literal is lowered to", "/components/schemas/Foo/enum/1", compilerkit.SubHint("Foo", "1")},
		{"a variant of a multi-typed schema is named as the schema is", "/components/schemas/Foo/type/1", "Foo"},
		{"the literal a const is lowered to is named as the schema is", "/components/schemas/Foo/const", "Foo"},
		{"the literal a branch's const is lowered to is named as the branch is",
			"/components/schemas/Foo/oneOf/0/const", "variant_0"},
		{"a component literally named items", "/components/schemas/items", "items"},
		{"a oneOf branch holding no $ref is named variant_N", "/components/schemas/Foo/oneOf/0", "variant_0"},
		{"an anyOf branch", "/components/schemas/Foo/anyOf/12", "variant_12"},
		{"an allOf entry is named as the schema holding it", "/components/schemas/Foo/allOf/1", "Foo"},
		{"items beneath an allOf entry", "/components/schemas/Foo/allOf/1/items", compilerkit.SubHint("Foo", "item")},
		{"a nested allOf entry", "/components/schemas/Foo/allOf/1/allOf/0", "Foo"},
		{"items beneath a branch is named off the branch",
			"/components/schemas/Foo/oneOf/0/items", compilerkit.SubHint("variant_0", "item")},
		{"a branch reached through a property named oneOf",
			"/components/schemas/Foo/properties/oneOf/anyOf/0", "variant_0"},
		{"a property named oneOf is not a branch", "/components/schemas/Foo/properties/oneOf", "oneOf"},
		{"a non-numeric child of a composition keyword is not a branch", "/components/schemas/Foo/oneOf/x", "x"},
		{"a negative index is not a branch", "/components/schemas/Foo/oneOf/-1", "-1"},
		{"an empty index is not a branch", "/components/schemas/Foo/oneOf/", ""},
		{"an unrecognised keyword is named after its own token", "/components/schemas/Foo/not/items",
			compilerkit.SubHint("not", "item")},
		{"an extension keyword likewise", "/components/schemas/Foo/x-ext/items", compilerkit.SubHint("x-ext", "item")},
		{"a keyed keyword with no key names itself", "/components/schemas/Foo/properties", "properties"},
		{`the component keyed ""`, "/components/schemas//items", compilerkit.SubHint("", "item")},
		{`a key "" under a keyword the walk does not read`, "/components/schemas/Foo/x-ext//items",
			compilerkit.SubHint("", "item")},
		{"the schemas map holds no schema to own it", "/components/schemas", "schemas"},
		{"the empty pointer", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, schemaname.New(table(t, spec, nil), true).At(documentPointerAt(tc.pointer)), "read")
			assert.Equal(t, tc.want, schemaname.New(nil, true).At(documentPointerAt(tc.pointer)), "by pointer alone")
		})
	}
}

// ownersSpec writes a schema under every owner the grammar names one for.
const ownersSpec = head + `paths:
  /a:
    parameters:
      - {name: shared, in: query, schema: {type: object}}
    post:
      operationId: postA
      parameters:
        - {name: limit, in: query, schema: {type: object}}
        - {name: filter, in: query, content: {application/json: {schema: {type: object}}}}
        - $ref: '#/components/parameters/P'
      requestBody:
        content:
          application/json: {schema: {type: object}}
          application/jsonl: {itemSchema: {type: object}}
      responses:
        "200":
          description: ok
          headers:
            X-Rate: {schema: {type: object}}
            X-Body: {content: {application/json: {schema: {type: object}}}}
          content:
            application/json: {schema: {type: object}}
      callbacks:
        onEvent:
          '{$request.body#/url}':
            post:
              operationId: notify
              requestBody: {content: {application/json: {schema: {type: object}}}}
              responses: {"200": {description: ok}}
    put:
      requestBody: {content: {application/json: {schema: {type: object}}}}
      responses: {"200": {description: ok}}
webhooks:
  hook:
    post:
      operationId: onHook
      requestBody: {content: {application/json: {schema: {type: object}}}}
      responses: {"200": {description: ok}}
components:
  parameters:
    P: {name: page, in: query, schema: {type: object}}
  requestBodies:
    Body: {content: {application/json: {schema: {type: object}}}}
  responses:
    Err: {description: e, content: {application/json: {schema: {type: object}}}}
  headers:
    Trace: {schema: {type: object}}
  mediaTypes:
    Events: {schema: {type: object}, itemSchema: {type: object}}
    "": {schema: {type: object}, itemSchema: {type: object}}
  pathItems:
    Item:
      get:
        operationId: getItem
        requestBody: {content: {application/json: {schema: {type: object}}}}
        responses: {"200": {description: ok}}
`

// TestAt_NamesASchemaAfterItsOwner pins the owner a schema position is named
// for, as the grammar reads where it is written: a request body by its
// component's key or the operationId of the operation declaring it, else
// "request"; a response by its component's key, else "response"; a parameter
// by its name, its content included; a header by its key; a
// components/mediaTypes entry by its key, "" included; an itemSchema as its
// media type's item. Each holds wherever the operation is written: a path item, a
// callback, a webhook or a component path item.
func TestAt_NamesASchemaAfterItsOwner(t *testing.T) {
	t.Parallel()
	const operation = "/paths/~1a/post"
	const json = "/content/application~1json/schema"
	tests := []struct {
		name, pointer, want string
	}{
		{"a request body, by its operation", operation + "/requestBody" + json, "postA_request"},
		{"beneath it, off that name", operation + "/requestBody" + json + "/properties/x/items", compilerkit.SubHint("x", "item")},
		{"a pattern's schema beneath it, off that name", operation + "/requestBody" + json + "/patternProperties/a",
			compilerkit.SubHint("postA_request", "pattern")},
		{"an enum literal of it, off that name", operation + "/requestBody" + json + "/enum/1",
			compilerkit.SubHint("postA_request", "1")},
		{"a variant of it multi-typed, by that name", operation + "/requestBody" + json + "/type/1", "postA_request"},
		{"an itemSchema, as its media type's item", operation + "/requestBody/content/application~1jsonl/itemSchema",
			compilerkit.SubHint("postA_request", "item")},
		{"a request body no operationId names", "/paths/~1a/put/requestBody" + json, "request"},
		{"a component request body, by its key", "/components/requestBodies/Body" + json, "Body"},
		{"a response", operation + "/responses/200" + json, "response"},
		{"a tuple slot beneath it, off that name", operation + "/responses/200" + json + "/prefixItems/1",
			compilerkit.SubHint("response", "1")},
		{"a component response, by its key", "/components/responses/Err" + json, "Err"},
		{"a parameter, by its name", operation + "/parameters/0/schema", "limit"},
		{"a parameter's content", operation + "/parameters/1" + json, "filter"},
		{"a path item's parameter", "/paths/~1a/parameters/0/schema", "shared"},
		{"a component parameter, by its name", "/components/parameters/P/schema", "page"},
		{"a header, by its key", operation + "/responses/200/headers/X-Rate/schema", "X-Rate"},
		{"a header's content", operation + "/responses/200/headers/X-Body" + json, "X-Body"},
		{"a component header, by its key", "/components/headers/Trace/schema", "Trace"},
		{"a component media type, by its key", "/components/mediaTypes/Events/schema", "Events"},
		{"a component media type's itemSchema, as its item", "/components/mediaTypes/Events/itemSchema",
			compilerkit.SubHint("Events", "item")},
		{`a component media type keyed ""`, "/components/mediaTypes//schema", ""},
		{`its items, off that name`, "/components/mediaTypes//schema/items", compilerkit.SubHint("", "item")},
		{`its itemSchema, as its item`, "/components/mediaTypes//itemSchema", compilerkit.SubHint("", "item")},
		{"a callback's request body", operation + "/callbacks/onEvent/{$request.body#~1url}/post/requestBody" + json,
			"notify_request"},
		{"a webhook's request body", "/webhooks/hook/post/requestBody" + json, "onHook_request"},
		{"a component path item's request body", "/components/pathItems/Item/get/requestBody" + json,
			"getItem_request"},
		{"a position the grammar reads as no schema, from its pointer", operation + "/responses/200/description", "description"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, schemaname.New(table(t, ownersSpec, nil), true).At(documentPointerAt(tc.pointer)))
		})
	}
}

// TestAt_AnswersAsAFreshNamerWould pins that a name At remembers is the one a
// Namer that never asked gives.
func TestAt_AnswersAsAFreshNamerWould(t *testing.T) {
	t.Parallel()
	tb := table(t, ownersSpec, nil)
	documentPointer := documentPointerAt("/paths/~1a/post/requestBody/content/application~1json/schema")
	read := schemaname.New(tb, true)
	first := read.At(documentPointer)
	assert.Equal(t, "postA_request", first)
	assert.Equal(t, first, read.At(documentPointer), "asked again")
	assert.Equal(t, first, schemaname.New(tb, true).At(documentPointer), "asked of a fresh namer")
}

// TestAt_ReadsAnOwnerAsTheParserDoes pins that an owner's name is read from
// the document as the parser reads it: through an alias and a `<<` merge, a
// number as the text it spells, and not at all where the field is null, no
// scalar, a scalar under a tag the parser reads no string from, or written in
// a mapping merged from past the depth the parser reads.
func TestAt_ReadsAnOwnerAsTheParserDoes(t *testing.T) {
	t.Parallel()
	spec := head + `x-names: {id: &id aliased}
paths:
  /a:
    post:
      operationId: *id
      requestBody: {content: {application/json: {schema: {type: object}}}}
      responses: {"200": {description: ok}}
      parameters:
        - {<<: {name: merged}, in: query, schema: {type: object}}
        - {name: ~, in: query, schema: {type: object}}
        - {name: [a], in: query, schema: {type: object}}
    put:
      operationId: 7
      requestBody: {content: {application/json: {schema: {type: object}}}}
      responses: {"200": {description: ok}}
      parameters:
        - {name: 42, in: query, schema: {type: object}}
    patch:
      operationId: !!binary aGVsbG8=
      requestBody: {content: {application/json: {schema: {type: object}}}}
      responses: {"200": {description: ok}}
      parameters:
        - {name: !local tagged, in: query, schema: {type: object}}
`
	read := schemaname.New(table(t, spec, nil), true)
	assert.Equal(t, "aliased_request", read.At(documentPointerAt("/paths/~1a/post/requestBody/content/application~1json/schema")))
	assert.Equal(t, "merged", read.At(documentPointerAt("/paths/~1a/post/parameters/0/schema")))
	assert.Empty(t, read.At(documentPointerAt("/paths/~1a/post/parameters/1/schema")), "a null name names nothing")
	assert.Empty(t, read.At(documentPointerAt("/paths/~1a/post/parameters/2/schema")), "nor does one that is no scalar")
	assert.Equal(t, "7_request", read.At(documentPointerAt("/paths/~1a/put/requestBody/content/application~1json/schema")))
	assert.Equal(t, "42", read.At(documentPointerAt("/paths/~1a/put/parameters/0/schema")))
	assert.Equal(t, "request", read.At(documentPointerAt("/paths/~1a/patch/requestBody/content/application~1json/schema")),
		"a scalar the parser reads no string from, as !!binary, names nothing")
	assert.Empty(t, read.At(documentPointerAt("/paths/~1a/patch/parameters/0/schema")), "nor does one under a local tag")
}

// TestAt_NamesABranchAfterItsTarget pins that a composition branch holding a
// $ref takes the name of the position the $ref lands on (GitHub #521, #729),
// beneath a component or not, in this document or another, whose root is
// named for the document; keeps its own where that names nothing; and, where
// the $ref lands on no position, takes the name its text suggests: the
// position a fragment spells, decoded at both layers (GitHub #505), else what
// follows its last '/', decoded when that is UTF-8 (GitHub #520).
func TestAt_NamesABranchAfterItsTarget(t *testing.T) {
	t.Parallel()
	const under = "/paths/~1x/get/responses/200/content/application~1json/schema"
	tests := []struct {
		name, at, to, want string
	}{
		{"a branch beneath a component", "/components/schemas/X/oneOf/0", "#/components/schemas/Y", "Y"},
		{"a branch elsewhere", under + "/oneOf/0", "#/components/schemas/Y", "Y"},
		{"a branch landing beneath a response", "/components/schemas/X/oneOf/0", "#" + under + "/items",
			compilerkit.SubHint("response", "item")},
		{"a branch landing on another branch", "/components/schemas/X/oneOf/0", "#/components/schemas/Z/anyOf/0", "Y"},
		{"a branch whose target names nothing", "/components/schemas/X/oneOf/0", "#/components/schemas/", "variant_0"},
		{"a branch landing in another document", "/components/schemas/X/oneOf/0", "./other.yaml#/Pet", "Pet"},
		{"a branch landing on another document's root", "/components/schemas/X/oneOf/0", "./other.yaml", "other.yaml"},
		{"a branch landing on another document's root by an empty fragment", "/components/schemas/X/oneOf/0",
			"./other.yaml#", "other.yaml"},
		{"an unread document, by its fragment", "/components/schemas/X/oneOf/0",
			"./absent.yaml#/components/schemas/Cat~1Dog", "Cat/Dog"},
		{"an unread document, a percent escape decoded", "/components/schemas/X/oneOf/0",
			"./absent.yaml#/components/schemas/Fish%2DTank", "Fish-Tank"},
		{"an unread document, a structural position by its role", "/components/schemas/X/oneOf/0",
			"./absent.yaml#/components/schemas/A/items", compilerkit.SubHint("A", "item")},
		{"an unread document, a branch by its position", "/components/schemas/X/oneOf/0",
			"./absent.yaml#/components/schemas/A/oneOf/3", "variant_3"},
		{"an unread document, no fragment", "/components/schemas/X/oneOf/0", "./schemas/Fish%2DTank.yaml", "Fish-Tank.yaml"},
		{"an unread document whose escape is invalid", "/components/schemas/X/oneOf/0", "./bad%ZZ.yaml", "bad%ZZ.yaml"},
		{"an unread document whose escape is not UTF-8", "/components/schemas/X/oneOf/0", "./x%FF.yaml", "x%FF.yaml"},
		{"an unread document, a fragment that is not UTF-8", "/components/schemas/X/oneOf/0",
			"./absent.yaml#/components/schemas/%FF", "%FF"},
		{"an unread document, a lone slash", "/components/schemas/X/oneOf/0", "./absent.yaml#/", "variant_0"},
		{"an unread document, a $anchor", "/components/schemas/X/oneOf/0", "./absent.yaml#anchor", "absent.yaml#anchor"},
		{"a position that is no branch keeps its own", "/components/schemas/X/items", "#/components/schemas/Y",
			compilerkit.SubHint("X", "item")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			read := schemaname.New(table(t, branchSpec(tc.at, tc.to), map[string]string{
				"other.yaml": "Pet: {type: object}\n",
			}), true)
			assert.Equal(t, tc.want, read.At(documentPointerAt(tc.at)))
		})
	}
}

// branchSpec writes a $ref to to at, a composition branch or an items
// position, beneath the component X or a response, beside the schema Y, a
// branch of Z holding a $ref to Y, and the component keyed "".
func branchSpec(at, to string) string {
	holder := "{oneOf: [{$ref: '" + to + "'}]}"
	if strings.HasSuffix(at, "/items") {
		holder = "{type: array, items: {$ref: '" + to + "'}}"
	}
	paths := "  /x: {get: {responses: {'200': {description: ok, content: {application/json: {schema: " +
		"{type: array, items: {type: string}}}}}}}}\n"
	x := ""
	if strings.HasPrefix(at, "/components/schemas/X") {
		x = "    X: " + holder + "\n"
	} else {
		paths = "  /x: {get: {responses: {'200': {description: ok, content: {application/json: {schema: " +
			holder + "}}}}}}\n"
	}
	return head + "paths:\n" + paths + "components:\n  schemas:\n" + x +
		"    Y: {type: object}\n    Z: {anyOf: [{$ref: '#/components/schemas/Y'}]}\n    \"\": {type: object}\n"
}

// TestAt_StopsAtTheHopCap pins MaxHops at its boundary. Each branch holds a
// $ref to the next and the last to T: the first is named after T while T is
// within MaxHops hops, and keeps its own name once it is not. The second
// branch starts a hop further on, so it still reaches T, whichever of the two
// is asked first: a name a capped chain reaches on the way is not remembered.
func TestAt_StopsAtTheHopCap(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		branches int
		first    string
	}{
		{"T within reach", schemaname.MaxHops, "T"},
		{"T one hop past the cap", schemaname.MaxHops + 1, "variant_0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var spec strings.Builder
			spec.WriteString(head + "paths: {}\ncomponents:\n  schemas:\n")
			for i := range tc.branches {
				next := "#/components/schemas/T"
				if i+1 < tc.branches {
					next = "#/components/schemas/S" + strconv.Itoa(i+1) + "/oneOf/0"
				}
				spec.WriteString("    S" + strconv.Itoa(i) + ": {oneOf: [{$ref: '" + next + "'}]}\n")
			}
			spec.WriteString("    T: {type: object}\n")
			tb := table(t, spec.String(), nil)
			first, second := documentPointerAt("/components/schemas/S0/oneOf/0"), documentPointerAt("/components/schemas/S1/oneOf/0")

			read := schemaname.New(tb, true)
			assert.Equal(t, tc.first, read.At(first))
			assert.Equal(t, "T", read.At(second), "asked after the first")
			reversed := schemaname.New(tb, true)
			assert.Equal(t, "T", reversed.At(second))
			assert.Equal(t, tc.first, reversed.At(first), "asked after the second")
		})
	}
}

// TestThrough_IsTheNameARefSuggests pins Through apart from the branch rule it
// serves: the name a $ref suggests wherever it is written, and "" where none
// is written or the one written suggests none.
func TestThrough_IsTheNameARefSuggests(t *testing.T) {
	t.Parallel()
	read := schemaname.New(table(t, head+`paths: {}
components:
  schemas:
    A: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/'}, {type: object}]}
    B: {type: object}
    "": {type: object}
    C: {$ref: '#/components/schemas/B'}
`, nil), true)
	assert.Equal(t, "B", read.Through(documentPointerAt("/components/schemas/A/allOf/0")))
	assert.Empty(t, read.Through(documentPointerAt("/components/schemas/A/allOf/1")), `a component keyed "" names nothing`)
	assert.Empty(t, read.Through(documentPointerAt("/components/schemas/A/allOf/2")), "no $ref is written there")
	assert.Equal(t, "B", read.Through(documentPointerAt("/components/schemas/C")), "a $ref that is no branch suggests a name too")
	assert.Empty(t, schemaname.New(nil, true).Through(documentPointerAt("/components/schemas/A/allOf/0")), "a namer with no table reads none")
}

// TestAt_NamesWhatAReferenceReadsAsASchema pins positions the grammar reads as
// raw YAML, or in another document, named as the reference reaching them reads
// them (reftable.ReferenceTargetTable.Kinds): a schema an extension holds is
// named from its pointer, as no owner names it, a parameter another document
// holds by its name, and a document a reference reads as a schema after the
// document.
func TestAt_NamesWhatAReferenceReadsAsASchema(t *testing.T) {
	t.Parallel()
	tb := table(t, head+`x-lib: {Thing: {type: object, properties: {p: {type: object}}}}
paths:
  /a:
    get:
      parameters: [{$ref: './params.yaml#/Size'}]
      responses: {"200": {description: ok}}
components:
  schemas:
    A: {$ref: '#/x-lib/Thing'}
    B: {$ref: './pet.yaml'}
    C: {$ref: './list.yaml'}
`, map[string]string{
		"list.yaml":   "type: array\nitems: {type: object}\n",
		"params.yaml": "Size: {name: size, in: query, schema: {type: object, properties: {q: {type: object}}}}\n",
		"pet.yaml":    "type: object\nproperties: {tag: {type: object, items: {type: string}}}\n",
	})
	read := schemaname.New(tb, true)
	params, pet, list := docNamed(t, tb, "params.yaml"), docNamed(t, tb, "pet.yaml"), docNamed(t, tb, "list.yaml")

	assert.Equal(t, "Thing", read.At(documentPointerAt("/x-lib/Thing")), "an extension's schema is named from its pointer")
	assert.Equal(t, "p", read.At(documentPointerAt("/x-lib/Thing/properties/p")))
	assert.Equal(t, "size", read.At(reftable.DocumentPointer{Doc: params, Pointer: "/Size/schema"}))
	assert.Equal(t, compilerkit.SubHint("q", "item"),
		read.At(reftable.DocumentPointer{Doc: params, Pointer: "/Size/schema/properties/q/items"}))
	assert.Equal(t, "pet.yaml", read.At(reftable.DocumentPointer{Doc: pet}), "a document's root schema is named for the document")
	assert.Equal(t, compilerkit.SubHint("tag", "item"), read.At(reftable.DocumentPointer{Doc: pet, Pointer: "/properties/tag/items"}))
	assert.Equal(t, compilerkit.SubHint("list.yaml", "item"), read.At(reftable.DocumentPointer{Doc: list, Pointer: "/items"}),
		"the root's items are named by role, not as a key")
}

// TestAt_NamesAStructureAReferenceReadsInsideRawYAML pins that a reference
// reading raw YAML as an owner starts a structure of its own: a parameter, a
// request body or a response kept under a schema's x- key is named as one
// written in its own place is, not after the schema holding the raw YAML, and
// so is a parameter in a document another reference reads whole as a schema.
func TestAt_NamesAStructureAReferenceReadsInsideRawYAML(t *testing.T) {
	t.Parallel()
	tb := table(t, head+`paths:
  /a:
    post:
      parameters:
        - $ref: '#/components/schemas/S/x-param'
        - $ref: './lib.yaml#/x-params/P'
      requestBody: {$ref: '#/components/schemas/S/x-body'}
      responses:
        "200": {$ref: '#/components/schemas/S/x-resp'}
components:
  schemas:
    S:
      type: object
      x-param: {name: foo, in: query, schema: {type: object}}
      x-body: {content: {application/json: {schema: {type: object}}}}
      x-resp: {description: r, content: {application/json: {schema: {type: array, items: {type: object}}}}}
    L: {$ref: './lib.yaml'}
`, map[string]string{
		"lib.yaml": "type: object\nx-params:\n  P: {name: page, in: query, schema: {type: object}}\n",
	})
	read := schemaname.New(tb, true)
	lib := docNamed(t, tb, "lib.yaml")
	const json = "/content/application~1json/schema"

	assert.Equal(t, "foo", read.At(documentPointerAt("/components/schemas/S/x-param/schema")))
	assert.Equal(t, "request", read.At(documentPointerAt("/components/schemas/S/x-body"+json)))
	assert.Equal(t, compilerkit.SubHint("response", "item"), read.At(documentPointerAt("/components/schemas/S/x-resp"+json+"/items")))
	assert.Equal(t, "page", read.At(reftable.DocumentPointer{Doc: lib, Pointer: "/x-params/P/schema"}),
		"a parameter in a document read whole as a schema")
	assert.Equal(t, "lib.yaml", read.At(reftable.DocumentPointer{Doc: lib}), "the document read whole")
}

// titlesSpec writes a title at each kind of position a title names, beside one
// of each kind that keeps the name it has without one.
const titlesSpec = head + `paths:
  /a:
    post:
      operationId: postA
      parameters:
        - {name: limit, in: query, schema: {title: Page Size, type: object}}
      requestBody:
        content:
          application/json: {schema: {title: New Thing, type: object, properties: {x: {type: object}}}}
      responses:
        "200":
          description: ok
          headers:
            X-Rate: {schema: {title: Rate Window, type: object}}
          content:
            application/json: {schema: {title: Thing Page, type: array, items: {type: object}}}
components:
  schemas:
    Pet: {type: object}
    Keyed:
      title: Not The Name
      type: object
      properties:
        address: {title: Postal Address, type: object, properties: {lines: {type: array, items: {type: object}}}}
        plain: {type: object}
        pet: {title: Pet, type: object}
        blank: {title: '***', type: object}
        merged: {<<: {title: Merged Title}, type: object}
        numbered: {title: 42, type: object}
        floated: {title: 1.5, type: object}
        flagged: {title: true, type: object}
        stamped: {title: !!timestamp 2021-01-01, type: object}
        binary: {title: !!binary aGVsbG8=, type: object}
        tagged: {title: !acme Tagged, type: object}
        sentence: {title: 'A list of the things.', type: object}
        negated: {not: {title: Negation, type: object}}
        valued: {enum: [{title: Not A Schema}, 1]}
        conjunct: {allOf: [{$ref: '#/components/schemas/Pet'}, {title: Premium, type: object}]}
        conjuncts: {allOf: [{title: One, type: object}, {title: Other, type: object}]}
        agreeing: {allOf: [{title: One, type: object}, {title: One, type: object}]}
        overruled: {title: Own, allOf: [{title: One, type: object}]}
        referenced: {allOf: [{$ref: '#/components/schemas/Pet', title: Beside A Ref}]}
        dynamic: {allOf: [{$dynamicRef: '#/components/schemas/Pet', title: Beside A Dynamic Ref}]}
        nested: {allOf: [{allOf: [{title: Deep, type: object}]}]}
        failed:
          allOf:
            - {$ref: '#/components/schemas/Missing', allOf: [{title: Deep Title}]}
            - {type: object, properties: {a: {type: string}}}
        mapped: {allOf: {a: {title: Mapped Title, type: object}}}
      $defs:
        Local: {title: Not This, type: object}
      definitions:
        Old: {title: Nor This, type: object}
      allOf:
        - {title: Conjunct, type: object}
    Lookup:
      oneOf:
        - {title: By Name, type: object, properties: {tags: {type: array, items: {type: object}}}}
        - {title: Points, type: array, items: {type: object}}
        - {title: Pet, type: object}
        - {title: Same, type: object}
        - {title: Same, type: object}
        - {title: Variant 7, type: object}
        - {title: variant 6, type: object}
        - {title: Variant 99, type: object}
        - {$ref: '#/components/schemas/Pet', title: Indoor}
        - {$ref: '#/components/schemas/Lookup/oneOf/0'}
        - {$ref: '#/components/schemas/Pet'}
        - {title: Variant 01, type: object}
    ToOld: {$ref: '#/components/schemas/Keyed/definitions/Old'}
    Conjoined:
      anyOf:
        - {allOf: [{$ref: '#/components/schemas/Pet'}, {title: Twice, type: object}]}
        - {title: Twice, type: object}
`

// TestAt_NamesASchemaByItsTitle pins that a schema writing a title with a word
// in it, itself or in the inline entries of its allOf, is named by the
// title's words wherever the grammar reads a schema, an owner's or a branch's
// included, the positions beneath composing from it, and that one a key names,
// an allOf entry and a title with no word keep the name they have without it.
// A title is read as the parser reads a string.
func TestAt_NamesASchemaByItsTitle(t *testing.T) {
	t.Parallel()
	for _, tc := range titleRows {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, schemaname.New(table(t, titlesSpec, nil), true).At(documentPointerAt(tc.pointer)))
		})
	}
}

// titleRows are positions of titlesSpec, each with the name it takes where a
// title names a schema.
var titleRows = func() []struct{ name, pointer, want string } {
	const operation, json = "/paths/~1a/post", "/content/application~1json/schema"
	const keyed = "/components/schemas/Keyed"
	return []struct{ name, pointer, want string }{
		{"a parameter's schema", operation + "/parameters/0/schema", "page_size"},
		{"a request body's schema", operation + "/requestBody" + json, "new_thing"},
		{"beneath it, a key still names a property", operation + "/requestBody" + json + "/properties/x", "x"},
		{"a header's schema", operation + "/responses/200/headers/X-Rate/schema", "rate_window"},
		{"a response's schema", operation + "/responses/200" + json, "thing_page"},
		{"beneath it, off the title", operation + "/responses/200" + json + "/items", "thing_page_item"},
		{"a component schema keeps its key", keyed, "Keyed"},
		{"a property's schema", keyed + "/properties/address", "postal_address"},
		{"beneath it, a key still names a property", keyed + "/properties/address/properties/lines", "lines"},
		{"a property's schema with no title", keyed + "/properties/plain", "plain"},
		{"a title that is a component's name", keyed + "/properties/pet", "pet"},
		{"a title with no word", keyed + "/properties/blank", "blank"},
		{"a title a merge key writes", keyed + "/properties/merged", "merged_title"},
		{"a number, as the text it spells", keyed + "/properties/numbered", "42"},
		{"a decimal, as the text it spells", keyed + "/properties/floated", "1_5"},
		{"a boolean, as the text it spells", keyed + "/properties/flagged", "true"},
		{"a timestamp tagged so, which the parser reads no string from", keyed + "/properties/stamped", "stamped"},
		{"a scalar the parser reads no string from", keyed + "/properties/binary", "binary"},
		{"a scalar under a local tag", keyed + "/properties/tagged", "tagged"},
		{"a sentence, by its every word", keyed + "/properties/sentence", "a_list_of_the_things"},
		{"a keyword the lowering does not walk", keyed + "/properties/negated/not", "negation"},
		{"an enum literal is a value, whose title names nothing", keyed + "/properties/valued/enum/0", "valued_0"},
		{"the title an allOf entry writes", keyed + "/properties/conjunct", "premium"},
		{"two titles allOf entries write", keyed + "/properties/conjuncts", "conjuncts"},
		{"one title allOf entries agree on", keyed + "/properties/agreeing", "one"},
		{"a schema's own title before its branches'", keyed + "/properties/overruled", "own"},
		{"a title beside a $ref in an allOf", keyed + "/properties/referenced", "beside_a_ref"},
		{"a title beside a $dynamicRef in an allOf", keyed + "/properties/dynamic", "beside_a_dynamic_ref"},
		{"a title an allOf entry nests", keyed + "/properties/nested", "deep"},
		// The reference names nothing, so the entry is read as it is without it,
		// an entry naming no kind whose allOf the flattening reaches.
		{"a title nested in an entry whose $ref names nothing, read as without it", keyed + "/properties/failed", "deep_title"},
		{"a title under an allOf written as a mapping", keyed + "/properties/mapped", "mapped"},
		{"a title a branch's allOf writes is its siblings' too", "/components/schemas/Conjoined/anyOf/0", "variant_0"},
		{"a $defs entry keeps its key", keyed + "/$defs/Local", "Local"},
		{"a definitions entry a $ref reads keeps its key", keyed + "/definitions/Old", "Old"},
		{"an allOf entry is named as the schema holding it", keyed + "/allOf/0", "Keyed"},
		{"a branch", "/components/schemas/Lookup/oneOf/0", "by_name"},
		{"beneath a branch, a key names a property", "/components/schemas/Lookup/oneOf/0/properties/tags", "tags"},
		{"beneath a branch, off the title", "/components/schemas/Lookup/oneOf/1/items", "points_item"},
		{"a branch titled as a component is named by position", "/components/schemas/Lookup/oneOf/2", "variant_2"},
		{"two branches titled alike are both named by position", "/components/schemas/Lookup/oneOf/3", "variant_3"},
		{"the second of them", "/components/schemas/Lookup/oneOf/4", "variant_4"},
		{"a title spelling another branch's position", "/components/schemas/Lookup/oneOf/5", "variant_5"},
		{"the branch whose position it spells", "/components/schemas/Lookup/oneOf/6", "variant_6"},
		{"a title spelling a position the list has not", "/components/schemas/Lookup/oneOf/7", "variant_99"},
		{"a title beside a $ref names the branch", "/components/schemas/Lookup/oneOf/8", "indoor"},
		{"a $ref landing on a titled branch", "/components/schemas/Lookup/oneOf/9", "by_name"},
		{"a $ref beside no title", "/components/schemas/Lookup/oneOf/10", "Pet"},
		{"a title spelling no position as the list spells one", "/components/schemas/Lookup/oneOf/11", "variant_01"},
	}
}()

// TestAt_NamesNoSchemaByItsTitleWhereTitlesNameNothing pins the switch New
// takes: a Namer naming nothing by title names each position of titlesSpec
// as one names that document written with no title, and Title gives none,
// where some of those names differ from a Namer naming by title.
func TestAt_NamesNoSchemaByItsTitleWhereTitlesNameNothing(t *testing.T) {
	t.Parallel()
	untitled := regexp.MustCompile(`title: [^,{}\n]*(, )?`).ReplaceAllString(titlesSpec[len(head):], "")
	require.NotContains(t, untitled, "title")
	off := schemaname.New(table(t, titlesSpec, nil), false)
	written := schemaname.New(table(t, head+untitled, nil), true)
	on := schemaname.New(table(t, titlesSpec, nil), true)
	differs := 0
	for _, tc := range titleRows {
		documentPointer := documentPointerAt(tc.pointer)
		if tc.pointer == "/components/schemas/Lookup/oneOf/8" {
			// A title beside a $ref makes the branch a node of its own, named by
			// its position, where the $ref alone is named after its target.
			assert.Equal(t, "variant_8", off.At(documentPointer), tc.name)
			assert.Equal(t, "Pet", written.At(documentPointer), tc.name)
		} else {
			assert.Equal(t, written.At(documentPointer), off.At(documentPointer), tc.name)
		}
		title, titled := off.Title(documentPointer)
		assert.False(t, titled, tc.name)
		assert.Empty(t, title, tc.name)
		if on.At(documentPointer) != off.At(documentPointer) {
			differs++
		}
	}
	assert.Positive(t, differs, "the rows name some position by its title")
}

// TestTitle_IsTheNameATitleGives pins Title apart from At: the name the title
// at a position gives the node built there, and false where the title gives
// none or the position holds no node, which At names otherwise.
func TestTitle_IsTheNameATitleGives(t *testing.T) {
	t.Parallel()
	read := schemaname.New(table(t, titlesSpec, nil), true)
	title, ok := read.Title(documentPointerAt("/components/schemas/Lookup/oneOf/0"))
	assert.True(t, ok)
	assert.Equal(t, "by_name", title)
	for _, pointer := range []string{
		"/components/schemas/Lookup/oneOf/2", "/components/schemas/Lookup/oneOf/10",
		"/components/schemas/Keyed", "/components/schemas/Keyed/allOf/0",
		"/components/schemas/Lookup/oneOf/99", "/components/schemas/Lookup/oneOf/0/properties/tags/items/x",
	} {
		title, ok := read.Title(documentPointerAt(pointer))
		assert.False(t, ok, pointer)
		assert.Empty(t, title, pointer)
	}
	title, ok = schemaname.New(nil, true).Title(documentPointerAt("/components/schemas/Lookup/oneOf/0"))
	assert.False(t, ok, "a namer with no table reads no title")
	assert.Empty(t, title)
}

// TestTitle_ReadsAnInvalidPointerByItsTokens pins that a pointer spelt as no
// valid one is, here without its leading '/', reads the titles on the way to
// it as the valid pointer spelling the same tokens does.
func TestTitle_ReadsAnInvalidPointerByItsTokens(t *testing.T) {
	t.Parallel()
	valid := schemaname.New(table(t, titlesSpec, nil), true)
	invalid := schemaname.New(table(t, titlesSpec, nil), true)
	titled := 0
	for _, tc := range titleRows {
		spelt := documentPointerAt(strings.TrimPrefix(tc.pointer, "/"))
		require.False(t, spelt.Pointer.IsValid(), tc.name)
		wantTitle, wantTitled := valid.Title(documentPointerAt(tc.pointer))
		title, ok := invalid.Title(spelt)
		assert.Equal(t, wantTitle, title, tc.name)
		assert.Equal(t, wantTitled, ok, tc.name)
		if ok {
			titled++
		}
	}
	assert.Positive(t, titled, "the rows name some position by its title")
}

// TestAt_ATitleNamesAlikeInEitherOrder pins that the names two branches titled
// alike fall back to, and a lone title, are the same whichever branch is asked
// first and whichever the list writes first.
func TestAt_ATitleNamesAlikeInEitherOrder(t *testing.T) {
	t.Parallel()
	spec := func(branches string) string {
		return head + "paths: {}\ncomponents:\n  schemas:\n    U:\n      anyOf:\n" + branches
	}
	for _, branches := range []string{
		"        - {title: Same, type: object}\n        - {title: Same, type: object}\n        - {title: Own, type: object}\n",
		"        - {title: Own, type: object}\n        - {title: Same, type: object}\n        - {title: Same, type: object}\n",
	} {
		tb := table(t, spec(branches), nil)
		forward, backward := make([]string, 3), make([]string, 3)
		read := schemaname.New(tb, true)
		for i := range 3 {
			forward[i] = read.At(documentPointerAt("/components/schemas/U/anyOf/" + strconv.Itoa(i)))
		}
		read = schemaname.New(tb, true)
		for i := 2; i >= 0; i-- {
			backward[i] = read.At(documentPointerAt("/components/schemas/U/anyOf/" + strconv.Itoa(i)))
		}
		assert.Equal(t, forward, backward, branches)
		assert.Contains(t, forward, "own", branches)
		assert.NotContains(t, forward, "same", branches)
	}
}

// TestAt_ATitleNamesAcrossDocuments pins that a title names a schema in
// another document, its root included, and that a component of another
// document holds its name from a title, as the source's components do.
func TestAt_ATitleNamesAcrossDocuments(t *testing.T) {
	t.Parallel()
	tb := table(t, head+`paths: {}
components:
  schemas:
    A: {$ref: './pet.yaml'}
    B: {$ref: './lib.yaml#/components/schemas/Lib'}
    C: {title: Shared, type: object, properties: {s: {title: Lib Thing, type: object}}}
`, map[string]string{
		"pet.yaml": "title: Domestic Pet\ntype: object\nproperties: {tag: {title: Tag Line, type: object}}\n",
		"lib.yaml": "components: {schemas: {Lib: {type: object}, LibThing: {type: object}}}\n",
	})
	read := schemaname.New(tb, true)
	pet := docNamed(t, tb, "pet.yaml")
	assert.Equal(t, "domestic_pet", read.At(reftable.DocumentPointer{Doc: pet}), "a document's root, by its title")
	assert.Equal(t, "tag_line", read.At(reftable.DocumentPointer{Doc: pet, Pointer: "/properties/tag"}))
	assert.Equal(t, "s", read.At(documentPointerAt("/components/schemas/C/properties/s")),
		"a title another document's component is named by")
}

// TestAt_ATitleNamesEachDocumentsSchemaByItsOwn pins that where two documents
// write a schema at one pointer, titled apart, each is named by its own
// document's title, and each branch of a oneOf both write at one pointer by
// the titles its own list writes, whichever document is asked first.
func TestAt_ATitleNamesEachDocumentsSchemaByItsOwn(t *testing.T) {
	t.Parallel()
	tb := table(t, head+`paths: {}
components:
  schemas:
    A: {type: object, properties: {p: {title: Root Title, type: object}}}
    U: {oneOf: [{title: Same, type: object}, {title: Same, type: object}]}
    B: {$ref: 'other.yaml#/components/schemas/A'}
    V: {$ref: 'other.yaml#/components/schemas/U'}
`, map[string]string{
		"other.yaml": `components:
  schemas:
    A: {type: object, properties: {p: {title: Other Title, type: object}}}
    U: {oneOf: [{title: Same, type: object}, {title: Lone, type: object}]}
`,
	})
	other := docNamed(t, tb, "other.yaml")
	type named struct {
		at   reftable.DocumentPointer
		want string
	}
	forward := []named{
		{documentPointerAt("/components/schemas/A/properties/p"), "root_title"},
		{documentPointerAt("/components/schemas/U/oneOf/0"), "variant_0"},
		{documentPointerAt("/components/schemas/U/oneOf/1"), "variant_1"},
		{reftable.DocumentPointer{Doc: other, Pointer: "/components/schemas/A/properties/p"}, "other_title"},
		{reftable.DocumentPointer{Doc: other, Pointer: "/components/schemas/U/oneOf/0"}, "same"},
		{reftable.DocumentPointer{Doc: other, Pointer: "/components/schemas/U/oneOf/1"}, "lone"},
	}
	backward := slices.Clone(forward)
	slices.Reverse(backward)
	for order, asked := range map[string][]named{"the source first": forward, "the other document first": backward} {
		read := schemaname.New(tb, true)
		for _, row := range asked {
			assert.Equal(t, row.want, read.At(row.at), "%s: %v", order, row.at)
		}
	}
}

// TestAt_NamesAHeaderAnEncodingNests pins that a schema under a header of an
// Encoding Object another nests, through 3.2's encoding, prefixEncoding or
// itemEncoding, is named by the header's key, its content's and its
// itemSchema included, as one beneath a media type's Encoding Object is, and
// that raw YAML beneath one, or a header no Encoding Object holds, is named
// from its pointer.
func TestAt_NamesAHeaderAnEncodingNests(t *testing.T) {
	t.Parallel()
	const body = "/components/requestBodies/E/content/multipart~1form-data"
	refs := []string{
		body + "/encoding/plain/headers/X-A/schema/items",
		body + "/encoding/f/encoding/g/headers/X-B/schema/items",
		body + "/encoding/h/prefixEncoding/0/headers/X-C/schema/items",
		body + "/encoding/j/itemEncoding/itemEncoding/headers/X-D/schema",
		body + "/encoding/k/encoding/g/headers/X-E/content/application~1json/schema/items",
		body + "/encoding/k/encoding/g/headers/X-F/content/application~1jsonl/itemSchema",
		body + "/encoding/m/encoding/g/x-kept/H/schema/items",
		body + "/encoding/m/encoding/g/headers/X-G/examples/a/value",
		"/components/schemas/S/headers/X-H/schema/items",
	}
	var spec strings.Builder
	spec.WriteString("openapi: 3.2.0\ninfo: {title: T, version: \"1\"}\npaths: {}\ncomponents:\n  schemas:\n")
	for i, ref := range refs {
		spec.WriteString("    R" + strconv.Itoa(i) + ": {$ref: '#" + ref + "'}\n")
	}
	spec.WriteString(`    S: {type: object, headers: {X-H: {schema: {type: array, items: {type: object}}}}}
  requestBodies:
    E:
      content:
        multipart/form-data:
          schema: {type: object}
          encoding:
            plain: {headers: {X-A: {schema: {type: array, items: {type: object}}}}}
            f: {encoding: {g: {headers: {X-B: {schema: {type: array, items: {type: object}}}}}}}
            h: {prefixEncoding: [{headers: {X-C: {schema: {type: array, items: {type: object}}}}}]}
            j: {itemEncoding: {itemEncoding: {headers: {X-D: {schema: {type: object}}}}}}
            k:
              encoding:
                g:
                  headers:
                    X-E: {content: {application/json: {schema: {type: array, items: {type: object}}}}}
                    X-F: {content: {application/jsonl: {itemSchema: {type: object}}}}
            m:
              encoding:
                g:
                  x-kept: {H: {schema: {type: array, items: {type: object}}}}
                  headers: {X-G: {schema: {type: object}, examples: {a: {value: {type: object}}}}}
`)
	read := schemaname.New(table(t, spec.String(), nil), true)
	for i, want := range []string{
		compilerkit.SubHint("X-A", "item"), compilerkit.SubHint("X-B", "item"), compilerkit.SubHint("X-C", "item"), "X-D",
		compilerkit.SubHint("X-E", "item"), compilerkit.SubHint("X-F", "item"),
		compilerkit.SubHint("schema", "item"), "value", compilerkit.SubHint("schema", "item"),
	} {
		assert.Equal(t, want, read.At(documentPointerAt(refs[i])), refs[i])
	}
}

// TestAt_SyntheticTypeAndAllOfStepsPreserveEnclosingHint pins that synthetic
// type/-/<index> and allOf/-/<index> pointer steps keep their enclosing hint
// rather than producing bare-digit hints, and preserve branch titles beneath
// flattened allOf entries.
func TestAt_SyntheticTypeAndAllOfStepsPreserveEnclosingHint(t *testing.T) {
	t.Parallel()
	const spec = head + `components:
  schemas:
    SplitAll:
      properties: {a: {type: string}}
      oneOf:
        - title: BranchTitle
          type: [object, array, string]
          properties: {b: {type: integer}}
          items: {type: string}
        - type: [object, string]
          properties: {c: {type: boolean}}
    SplitAllEntry:
      properties: {a: {type: string}}
      allOf:
        - oneOf:
            - title: BranchTitle
              type: [object, array, string]
              properties: {b: {type: integer}}
              items: {type: string}
            - type: [object, string]
              properties: {c: {type: boolean}}
    NestedAllOfEntry:
      properties: {a: {type: string}}
      allOf:
        - allOf:
            - oneOf:
                - title: DeepTitle
                  type: [object, string]
                  properties: {d: {type: integer}}
`
	statements := table(t, spec, nil)
	withTitles := schemaname.New(statements, true)
	withoutTitles := schemaname.New(statements, false)

	for _, pointer := range []string{
		"/components/schemas/SplitAll/oneOf/0/type/-/0",
		"/components/schemas/SplitAll/oneOf/0/type/-/1",
		"/components/schemas/SplitAll/oneOf/0/type/-/2",
		"/components/schemas/SplitAllEntry/allOf/-/0/oneOf/0/type/-/0",
		"/components/schemas/SplitAllEntry/allOf/-/0/oneOf/0/type/-/1",
		"/components/schemas/SplitAllEntry/allOf/-/0/oneOf/0/type/-/2",
	} {
		assert.Equal(t, "branch_title", withTitles.At(documentPointerAt(pointer)), pointer)
		assert.Equal(t, "variant_0", withoutTitles.At(documentPointerAt(pointer)), pointer)
	}

	assert.Equal(t, "variant_1", withTitles.At(documentPointerAt("/components/schemas/SplitAll/oneOf/1/type/-/0")))
	assert.Equal(t, "variant_1", withTitles.At(documentPointerAt("/components/schemas/SplitAllEntry/allOf/-/0/oneOf/1/type/-/0")))
	assert.Equal(t, "deep_title", withTitles.At(documentPointerAt("/components/schemas/NestedAllOfEntry/allOf/-/0/allOf/-/0/oneOf/0/type/-/0")))
	assert.Equal(t, "SplitAllEntry", schemaname.New(nil, false).At(documentPointerAt("/components/schemas/SplitAllEntry/allOf/-/0")))
}

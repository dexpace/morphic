// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// keptCase is a component whose inline allOf principal and position both keep
// keywords: what its node holds verbatim, each entry as "value [reason]", and
// how many reports sit at its entry and at the schema itself.
type keptCase struct {
	name, schema    string
	kept            map[string]string
	atEntry, atSelf int
}

// keptOn returns what the component name holds verbatim, each entry as
// "value [reason]".
func keptOn(t *testing.T, doc *ir.Document, name string) map[string]string {
	t.Helper()
	typeDef := typeByName(doc, name)
	require.NotNil(t, typeDef, name)
	out := map[string]string{}
	for key, unmodeledEntry := range typeDef.Common().Unmodeled {
		out[key] = string(unmodeledEntry.Value) + " [" + string(unmodeledEntry.Reason) + "]"
	}
	return out
}

// reportsAt returns the messages of the findings drawn at pointer.
func reportsAt(diags []ir.Diagnostic, pointer string) []string {
	var out []string
	for _, diagnostic := range diags {
		if diagnostic.Provenance.Pointer == jsontext.Pointer(pointer) {
			out = append(out, diagnostic.Message)
		}
	}
	return out
}

// assertKept compiles cases as one document and holds each to what it keeps
// and to the number of reports at its first entry and at itself.
func assertKept(t *testing.T, cases []keptCase) []ir.Diagnostic {
	t.Helper()
	var lines strings.Builder
	for _, testCase := range cases {
		lines.WriteString("    " + testCase.name + ": " + testCase.schema + "\n")
	}
	doc, diags := parseFull(t, openapitest.ComponentSpec(lines.String()))
	for _, testCase := range cases {
		at := "/components/schemas/" + testCase.name
		assert.Equal(t, testCase.kept, keptOn(t, doc, testCase.name), testCase.name)
		assert.Len(t, reportsAt(diags, at+"/allOf/0"), testCase.atEntry, "%s: reports at its entry: %v", testCase.name, reportsAt(diags, at+"/allOf/0"))
		assert.Len(t, reportsAt(diags, at), testCase.atSelf, "%s: reports at the schema: %v", testCase.name, reportsAt(diags, at))
	}
	return diags
}

// TestPlacementKept_EveryReaderKeepsUnderOneEntryKey pins what several readers
// of one inline principal keep that the position writes otherwise: one object
// under the entry's key holds each reader's, none overwriting another's, each
// reader naming its own in one report at the entry, and the reason is the one
// they share (docs/compilers/openapi.md#allof-inline-residue). A bound on a
// number as text the two write intersects as any bound's conjuncts do, the node
// keeping the value they intersect in, so it is no reader's of the entry.
func TestPlacementKept_EveryReaderKeepsUnderOneEntryKey(t *testing.T) {
	t.Parallel()
	diags := assertKept(t, []keptCase{
		{name: "TextAndUnread", schema: "{allOf: [{type: string, format: int64, minimum: 1, required: [a]}], minimum: 2, required: [b]}",
			kept: map[string]string{
				"openapi:allOf/0":  `{"required":["a"]} [degraded_lowering]`,
				"openapi:minimum":  "2 [unimplemented]",
				"openapi:required": `["b"] [degraded_lowering]`,
			}, atEntry: 1, atSelf: 1},
		{name: "TextAlone", schema: "{allOf: [{type: string, format: int64, minimum: 1}], minimum: 2}",
			kept: map[string]string{"openapi:minimum": "2 [unimplemented]"}},
		{name: "ContentAndUnread", schema: "{allOf: [{type: integer, contentEncoding: a, required: [a]}], contentEncoding: b, required: [b]}",
			kept: map[string]string{
				"openapi:allOf/0":         `{"contentEncoding":"a","required":["a"]} [degraded_lowering]`,
				"openapi:contentEncoding": `"b" [unimplemented]`,
				"openapi:required":        `["b"] [degraded_lowering]`,
			}, atEntry: 2, atSelf: 1},
		{name: "OneOfTwo", schema: "{allOf: [{type: string, minimum: 1, maxItems: 4}], minimum: 2}",
			kept: map[string]string{
				"openapi:allOf/0":  `{"minimum":1} [degraded_lowering]`,
				"openapi:maxItems": "4 [degraded_lowering]",
				"openapi:minimum":  "2 [degraded_lowering]",
			}, atEntry: 2, atSelf: 1},
	})
	entry := reportsAt(diags, "/components/schemas/ContentAndUnread/allOf/0")
	require.Len(t, entry, 2)
	assert.Contains(t, entry[0]+entry[1], "write contentEncoding otherwise")
	assert.Contains(t, entry[0]+entry[1], "write required otherwise")
}

// TestPlacementKept_AKeywordAlikeIsKeptOnce pins a keyword an inline principal
// and its position keep with one value: one entry and one report, the
// principal's for a keyword of readDomain, one writing of it, and the
// position's for another reader's; a number spelt another way is another
// value, kept apart.
func TestPlacementKept_AKeywordAlikeIsKeptOnce(t *testing.T) {
	t.Parallel()
	assertKept(t, []keptCase{
		{name: "Unread", schema: "{allOf: [{type: string, minimum: 2}], minimum: 2}",
			kept: map[string]string{"openapi:minimum": "2 [degraded_lowering]"}, atEntry: 1},
		{name: "Content", schema: "{allOf: [{oneOf: [{type: string}, {type: integer}], contentEncoding: a}], contentEncoding: a}",
			kept: map[string]string{"openapi:contentEncoding": `"a" [unimplemented]`}},
		{name: "Spelling", schema: "{allOf: [{type: string, minimum: 1}], minimum: 1.0}",
			kept:    map[string]string{"openapi:allOf/0": `{"minimum":1} [degraded_lowering]`, "openapi:minimum": "1.0 [degraded_lowering]"},
			atEntry: 1, atSelf: 1},
		{name: "Members", schema: "{allOf: [{type: string, properties: {a: {}, b: {}}}], properties: {b: {}, a: {}}}",
			kept: map[string]string{"openapi:properties": `{"a":{},"b":{}} [degraded_lowering]`}, atEntry: 1},
	})
}

// TestPlacementKept_AKeyOutsideTheReadDomainIsKeptUnderTheEntryKey pins a
// keyword outside readDomain an inline principal and its position keep
// otherwise, a key no dialect defines: the principal is lowered, so it is not
// kept whole for it, as another entry is. Beside a sibling entry no conjunct
// sits around the other, so each value is kept under its conjunct's entry key
// and none under the plain key.
func TestPlacementKept_AKeyOutsideTheReadDomainIsKeptUnderTheEntryKey(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Principal: {allOf: [{type: string, foo: 1}], foo: 2}\n"+
			"    Entry: {allOf: [{type: string}, {foo: 1}], foo: 2}\n"+
			"    Among: {allOf: [{type: string, foo: 1}, {foo: 3}]}\n"))
	assert.Equal(t, map[string]string{"openapi:allOf/0": `{"foo":1} [out_of_scope]`, "openapi:foo": "2 [out_of_scope]"},
		keptOn(t, doc, "Principal"))
	assert.Len(t, reportsAt(diags, "/components/schemas/Principal/allOf/0"), 1)
	assert.Equal(t, map[string]string{"openapi:allOf/1": `{"foo":1} [out_of_scope]`, "openapi:foo": "2 [out_of_scope]"},
		keptOn(t, doc, "Entry"), "an entry that is no principal stays whole")
	assert.Equal(t, map[string]string{"openapi:allOf/0": `{"foo":1} [out_of_scope]`, "openapi:allOf/1": `{"foo":3} [out_of_scope]`},
		keptOn(t, doc, "Among"), "sibling entries each keep their own value under their entry key")
}

// TestPlacementKept_ADiscriminatorKeptPlainHoldsItsKeysOnce pins a
// discriminator the principal keeps unread after the position read the keys
// inside it: the entry kept whole holds them, and the node none beside it.
func TestPlacementKept_ADiscriminatorKeptPlainHoldsItsKeysOnce(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, openapitest.ComponentSpec(
		"    D: {allOf: [{type: string, discriminator: {propertyName: a, x-foo: 1}}]}\n"+
			"    F: {type: string, discriminator: {propertyName: a, x-foo: 1}}\n"))
	flat := keptOn(t, doc, "F")
	assert.Equal(t, map[string]string{"openapi:discriminator": `{"propertyName":"a","x-foo":1} [degraded_lowering]`}, flat)
	assert.Equal(t, flat, keptOn(t, doc, "D"))
}

// TestPlacementKept_AValueThatCannotRenderIsRefusedAsWrittenFlat pins a
// keyword of the principal no JSON holds, beside the position's own: its
// keeping refuses it at the keyword, as it refuses one written flat, and
// nothing is kept under the entry's key or announced.
func TestPlacementKept_AValueThatCannotRenderIsRefusedAsWrittenFlat(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Unread: {allOf: [{type: string, minimum: "+unpreservableValue+"}], minimum: 2}\n"+
			"    Content: {allOf: [{type: integer, contentSchema: {const: "+unpreservableValue+"}}], contentSchema: {const: 1}}\n"))
	assert.Equal(t, map[string]string{"openapi:minimum": "2 [degraded_lowering]"}, keptOn(t, doc, "Unread"))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnpreservableConstruct, "/components/schemas/Unread/allOf/0/minimum"))
	assert.Empty(t, reportsAt(diags, "/components/schemas/Unread/allOf/0"))
	assert.Equal(t, map[string]string{"openapi:contentSchema": `{"const":1} [unimplemented]`}, keptOn(t, doc, "Content"))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnpreservableConstruct, "/components/schemas/Content/allOf/0/contentSchema"))
}

// draft07 opens an allOf entry read in JSON Schema draft 7, which defines
// `dependencies`.
const draft07 = "$id: 'https://example.com/e', $schema: 'http://json-schema.org/draft-07/schema#'"

// TestPlacementKept_ADraftsDependenciesBesideAKeyNoDialectDefines pins the one
// key two readers spell alike: an entry naming a draft keeps its
// `dependencies` as validation logic, the position its own as a key its
// dialect does not define, both under openapi:dependencies. Written otherwise,
// the plain key holds the position's, the principal's is kept under its
// entry's key, and another entry whole; written alike, it is kept once.
func TestPlacementKept_ADraftsDependenciesBesideAKeyNoDialectDefines(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Principal: {allOf: [{"+draft07+", type: string, dependencies: {a: [z]}}], dependencies: {b: [z]}}\n"+
			"    Entry: {allOf: [{type: string}, {"+draft07+", dependencies: {a: [z]}}], dependencies: {b: [z]}}\n"+
			"    Alike: {allOf: [{"+draft07+", type: string, dependencies: {a: [z]}}], dependencies: {a: [z]}}\n"+
			"    Alone: {allOf: [{"+draft07+", type: string, dependencies: {a: [z]}}]}\n"+
			"    Model: {type: object, allOf: [{"+draft07+", dependencies: {a: [z]}}], dependencies: {b: [z]}}\n"))
	assert.False(t, openapitest.HasDiag(diags, diag.UnknownKeyEntryAlreadyClaimed), "no value is refused its key")

	principal := keptOn(t, doc, "Principal")
	assert.Equal(t, `{"b":["z"]} [out_of_scope]`, principal["openapi:dependencies"])
	assert.Equal(t, `{"dependencies":{"a":["z"]}} [validation_only]`, principal["openapi:allOf/0"])
	assert.Len(t, reportsAt(diags, "/components/schemas/Principal/allOf/0"), 1)

	entry := keptOn(t, doc, "Entry")
	assert.Equal(t, `{"b":["z"]} [out_of_scope]`, entry["openapi:dependencies"])
	assert.Contains(t, entry["openapi:allOf/1"], `"dependencies":{"a":["z"]}`, "an entry that is no principal is kept whole")

	alike := keptOn(t, doc, "Alike")
	assert.Equal(t, `{"a":["z"]} [out_of_scope]`, alike["openapi:dependencies"])
	assert.NotContains(t, alike, "openapi:allOf/0")
	assert.Equal(t, `{"a":["z"]} [validation_only]`, keptOn(t, doc, "Alone")["openapi:dependencies"], "alone, it folds as written flat")

	model := keptOn(t, doc, "Model")
	assert.Equal(t, `{"b":["z"]} [out_of_scope]`, model["openapi:dependencies"])
	assert.Contains(t, model["openapi:allOf/0"], `"dependencies":{"a":["z"]}`, "a composition keeps its entry whole")
}

// TestPlacementKept_APatternBesideThePrincipalsKeepsBoth pins two patterns, one
// on an inline principal whose node holds a string's bounds and one beside the
// allOf: a field holds one pattern, the position's, as the keywords beside an
// allOf remain, and the principal, disagreeing, is kept whole with its own,
// whatever node it builds. A node holding no such bound keeps both verbatim,
// and one whose value is text of another kind, bytes or an instant, keeps both
// with no IR home, the position's under the plain key and the principal's in
// its entry (docs/ir/constraints.md#constraints).
func TestPlacementKept_APatternBesideThePrincipalsKeepsBoth(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Union: {allOf: [{oneOf: [{type: string}, {type: integer}], pattern: '^p$'}], pattern: '^b$'}\n"+
			"    TypeList: {allOf: [{type: [string, boolean], pattern: '^p$'}], pattern: '^b$'}\n"+
			"    Scalar: {allOf: [{type: string, format: byte, pattern: '^p$'}], pattern: '^b$'}\n"+
			"    Instant: {allOf: [{type: string, format: date-time, pattern: '^p$'}], pattern: '^b$'}\n"+
			"    InstantAlike: {allOf: [{type: string, format: date-time, pattern: '^p$'}], pattern: '^p$'}\n"+
			"    Shared: {allOf: [{type: string, pattern: '^p$'}], pattern: '^b$'}\n"+
			"    Alike: {allOf: [{oneOf: [{type: string}, {type: integer}], pattern: '^p$'}], pattern: '^p$'}\n"+
			"    List: {allOf: [{type: array, items: {type: string}, pattern: '^p$'}], pattern: '^b$'}\n"))
	held := map[string]*ir.Constraints{
		"Union":    doc.Types[componentID("Union")].(*ir.Union).Constraints,
		"TypeList": doc.Types["type/anonymous/components/schemas/TypeList/type/0"].(*ir.Scalar).Constraints,
		"Shared":   doc.Types[componentID("Shared")].(*ir.Scalar).Constraints,
	}
	for name, cons := range held {
		require.NotNil(t, cons, name)
		assert.Equal(t, "^b$", cons.Pattern, "%s: the field holds the position's", name)
		kept := keptOn(t, doc, name)
		require.Len(t, kept, 1, name)
		assert.Contains(t, kept["openapi:allOf/0"], `"pattern":"^p$"`, "%s: the whole principal holds its own", name)
		assert.Len(t, reportsAt(diags, "/components/schemas/"+name+"/allOf/0"), 1, name)
		assert.Empty(t, reportsAt(diags, "/components/schemas/"+name), name)
	}
	assert.Equal(t, "^p$", doc.Types[componentID("Alike")].(*ir.Union).Constraints.Pattern)
	assert.Empty(t, keptOn(t, doc, "Alike"))
	assert.Equal(t, map[string]string{"openapi:allOf/0": `{"pattern":"^p$"} [degraded_lowering]`, "openapi:pattern": `"^b$" [degraded_lowering]`},
		keptOn(t, doc, "List"))
	for name, want := range map[string]map[string]string{
		"Scalar":  {"openapi:allOf/0": `{"pattern":"^p$"} [unimplemented]`, "openapi:pattern": `"^b$" [unimplemented]`},
		"Instant": {"openapi:allOf/0": `{"format":"date-time","pattern":"^p$","type":"string"} [unimplemented]`, "openapi:pattern": `"^b$" [unimplemented]`},
		// One writing, kept once.
		"InstantAlike": {"openapi:pattern": `"^p$" [unimplemented]`},
	} {
		assert.Nil(t, doc.Types[componentID(name)].(*ir.Scalar).Constraints, name)
		assert.Equal(t, want, keptOn(t, doc, name), name)
		assert.Len(t, reportsAt(diags, "/components/schemas/"+name+"/pattern"), 1, name)
	}
}

// TestPlacementKept_AKeywordTheNodeReadsIsNotAlsoKept pins a keyword an inline
// principal's node reads into a field, written beside the allOf too: alike, it
// is one writing, in the field alone, as written flat; a content keyword
// written otherwise is kept with a report saying whose the Encoding is, never
// that the node has no such field.
func TestPlacementKept_AKeywordTheNodeReadsIsNotAlsoKept(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Content: {allOf: [{type: string, contentEncoding: base64}], contentEncoding: base64}\n"+
			"    ContentFlat: {type: string, contentEncoding: base64}\n"+
			"    Tag: {allOf: [{oneOf: [{type: string}, {type: integer}], discriminator: {propertyName: k}}], discriminator: {propertyName: k}}\n"+
			"    TagFlat: {oneOf: [{type: string}, {type: integer}], discriminator: {propertyName: k}}\n"+
			"    Media: {allOf: [{type: string, contentMediaType: text/plain}], contentMediaType: text/html}\n"+
			"    TypeList: {allOf: [{type: [string, boolean], contentEncoding: a}], contentEncoding: a}\n"))
	for _, name := range []string{"Content", "ContentFlat", "Tag", "TagFlat", "TypeList"} {
		assert.Empty(t, keptOn(t, doc, name), name)
		assert.Empty(t, reportsAt(diags, "/components/schemas/"+name), name)
	}
	assert.Equal(t, doc.Types[componentID("ContentFlat")].(*ir.Scalar).Encoding, doc.Types[componentID("Content")].(*ir.Scalar).Encoding)
	assert.Equal(t, doc.Types[componentID("TagFlat")].(*ir.Union).Discriminator.PropertyName,
		doc.Types[componentID("Tag")].(*ir.Union).Discriminator.PropertyName)

	assert.Equal(t, map[string]string{"openapi:contentMediaType": `"text/html" [unimplemented]`}, keptOn(t, doc, "Media"))
	media := reportsAt(diags, "/components/schemas/Media/contentMediaType")
	require.Len(t, media, 1)
	assert.Contains(t, media[0], "holds what its inline allOf entry writes")
	assert.NotContains(t, media[0], "no Encoding field")
}

// TestPlacementKept_AWholeEntryIsKeptWithoutAnExtensionNoJSONHolds pins an
// inline principal its position keeps whole, writing an extension that
// converts to no JSON: the extension alone is dropped, with its own warning at
// the entry, and the entry is kept and reported as without it, whatever the
// keywords beside the allOf write, with no error.
func TestPlacementKept_AWholeEntryIsKeptWithoutAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	const extension = ", x-q: " + unpreservableValue
	for name, schema := range map[string]string{
		"Free":   "{allOf: [{type: string, minimum: 1, x-k: 1" + extension + "}], x-k: 2}",
		"Taken":  "{allOf: [{type: string, minimum: 1, x-k: 1" + extension + "}], x-k: 2, minimum: 2}",
		"Shared": "{allOf: [{type: string, x-k: 1" + extension + "}], x-k: 2}",
		"Whole":  "{allOf: [{type: string, minimum: 1, x-k: 1" + extension + "}], minimum: 2, x-k: 2}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := requireKeptWithoutExtension(t, parseFull, openapitest.ComponentSpec("    "+name+": "+schema+"\n"),
				extension, "/components/schemas/"+name+"/allOf/0")
			assert.Contains(t, typeByName(doc, name).Common().Unmodeled, "openapi:allOf/0", "the entry is kept")
		})
	}
}

// TestPlacementKept_ThePositionNamesTheNodeAsItsPrincipalDoes pins the kind a
// report names where an inline principal's node sits at the position: the
// report of what the position keeps and the principal's own name it alike, as
// the same keywords written flat do, a shared primitive's alias the Scalar it
// is.
func TestPlacementKept_ThePositionNamesTheNodeAsItsPrincipalDoes(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpec(
		"    Alias: {allOf: [{type: string, minimum: 1}], maxItems: 3}\n"+
			"    AliasFlat: {type: string, minimum: 1, maxItems: 3}\n"+
			"    Scalar: {allOf: [{type: string, format: byte, minimum: 1}], maxItems: 3}\n"+
			"    ScalarFlat: {type: string, format: byte, minimum: 1, maxItems: 3}\n"+
			"    List: {allOf: [{type: array, items: {type: string}, minimum: 1}], minLength: 3}\n"+
			"    ListFlat: {type: array, items: {type: string}, minimum: 1, minLength: 3}\n"))
	for name, kind := range map[string]string{"Alias": "scalar", "Scalar": "scalar", "List": "list"} {
		want := `this position lowered to a node of kind "` + kind + `"`
		flat := reportsAt(diags, "/components/schemas/"+name+"Flat")
		require.Len(t, flat, 1, name)
		assert.Contains(t, flat[0], want, name)
		for _, at := range []string{"", "/allOf/0"} {
			got := reportsAt(diags, "/components/schemas/"+name+at)
			require.Len(t, got, 1, name+at)
			assert.Contains(t, got[0], want, name+at)
		}
	}
}

// TestPlacementKept_EachKeywordHasOneKeeper pins three readers of one inline
// principal at once, its keeping of unread keywords, its content reader and
// what the entry keeps as unread keywords, each holding a keyword the position
// writes otherwise: one object under the entry's key holds all three, each
// keyword is named by one report, its reader's, and no reader keeps another's.
func TestPlacementKept_EachKeywordHasOneKeeper(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Three: {allOf: [{type: integer, minLength: 1, contentEncoding: a, foo: 1}], minLength: 2, contentEncoding: b, foo: 2}\n"+
			"    Draft: {allOf: [{"+draft07+", type: integer, minLength: 1, dependencies: {a: [z]}, discriminator: {propertyName: a}}], "+
			"minLength: 2, dependencies: {b: [z]}, discriminator: {propertyName: b}}\n"))
	assert.Equal(t, map[string]string{
		"openapi:allOf/0":         `{"contentEncoding":"a","foo":1,"minLength":1} [degraded_lowering]`,
		"openapi:contentEncoding": `"b" [unimplemented]`,
		"openapi:foo":             "2 [out_of_scope]",
		"openapi:minLength":       "2 [degraded_lowering]",
	}, keptOn(t, doc, "Three"))
	said := strings.Join(reportsAt(diags, "/components/schemas/Three/allOf/0"), "\n")
	assert.Len(t, reportsAt(diags, "/components/schemas/Three/allOf/0"), 3, "one report a reader")
	for _, keyword := range []string{"minLength", "contentEncoding", "foo"} {
		assert.Equal(t, 1, strings.Count(said, keyword), "%s is named once", keyword)
	}

	draft := keptOn(t, doc, "Draft")
	assert.Equal(t, `{"dependencies":{"a":["z"]},"discriminator":{"propertyName":"a"},"minLength":1} [degraded_lowering]`,
		draft["openapi:allOf/0"])
	said = strings.Join(reportsAt(diags, "/components/schemas/Draft/allOf/0"), "\n")
	for _, keyword := range []string{"minLength", "dependencies", "discriminator"} {
		assert.Equal(t, 1, strings.Count(said, keyword), "%s is named once", keyword)
	}
}

// keptAndSaid lists what the component name holds verbatim, bar vendor
// extensions, which no report names, an entry's key by its members, and what
// its reports say is kept: the keywords a report names as written otherwise or
// with no home, read off the two wordings the readers of a principal draw.
func keptAndSaid(t *testing.T, doc *ir.Document, diags []ir.Diagnostic, name string) (kept, said []string) {
	t.Helper()
	typeDef := typeByName(doc, name)
	require.NotNil(t, typeDef, name)
	for key, unmodeledEntry := range typeDef.Common().Unmodeled {
		switch {
		case unmodeledEntry.Reason == ir.ReasonVendorExtension:
		case strings.HasPrefix(key, "openapi:allOf/"):
			var members map[string]jsontext.Value
			require.NoError(t, json.Unmarshal(unmodeledEntry.Value, &members), key)
			for member := range members {
				kept = append(kept, "allOf:"+member)
			}
		default:
			kept = append(kept, strings.TrimPrefix(key, "openapi:"))
		}
	}
	at := "/components/schemas/" + name
	for _, diagnostic := range diags {
		pointer := string(diagnostic.Provenance.Pointer)
		if diagnostic.Severity == ir.SeverityError || !strings.HasPrefix(pointer, at) || !strings.Contains(diagnostic.Message, "kept verbatim") {
			continue
		}
		switch before, _, apart := strings.Cut(diagnostic.Message, " otherwise than this inline entry"); {
		case apart:
			_, list, _ := strings.Cut(before, " write ")
			for keyword := range strings.SplitSeq(list, ", ") {
				said = append(said, "allOf:"+keyword)
			}
		case strings.Contains(diagnostic.Message, "which has no home for "):
			_, list, _ := strings.Cut(diagnostic.Message, "which has no home for ")
			list, _, _ = strings.Cut(list, " declared beside it")
			said = append(said, strings.Split(list, ", ")...)
		default:
			said = append(said, pointer[strings.LastIndex(pointer, "/")+1:])
		}
	}
	slices.Sort(kept)
	slices.Sort(said)
	return kept, said
}

// TestPlacementKept_AFailedKeepingLeavesWhatItsReportsName fails each keeping
// of an inline principal's keyword in turn, a value no JSON holds in each
// reader's hands, a discriminator naming no schema, a kept object referring to
// none: what the node holds verbatim is what its reports name, no more and no
// less, and each failure draws its error. An extension no JSON holds fails no
// keeping (TestPlacementKept_AWholeEntryIsKeptWithoutAnExtensionNoJSONHolds).
func TestPlacementKept_AFailedKeepingLeavesWhatItsReportsName(t *testing.T) {
	t.Parallel()
	bad := unpreservableValue
	cases := []struct {
		name, schema, failure string
		kept                  []string
	}{
		{"UnreadApart", "{allOf: [{type: string, minimum: " + bad + ", maxItems: 1}], minimum: 2, maxItems: 2}", diag.UnpreservableConstruct,
			[]string{"allOf:maxItems", "maxItems", "minimum"}},
		{"UnreadPlain", "{allOf: [{type: string, minimum: " + bad + ", maxItems: 1}], maxItems: 2}", diag.UnpreservableConstruct,
			[]string{"allOf:maxItems", "maxItems"}},
		{"TextApart", "{allOf: [{type: string, format: int64, minimum: " + bad + ", required: [a]}], minimum: 2, required: [b]}",
			diag.UnpreservableConstruct, []string{"allOf:required", "minimum", "required"}},
		{"ContentApart", "{allOf: [{type: integer, minLength: 1, contentSchema: {const: " + bad + "}}], minLength: 2, contentSchema: {const: 1}}",
			diag.UnpreservableConstruct, []string{"allOf:minLength", "contentSchema", "minLength"}},
		{"ResidueApart", "{allOf: [{type: string, minimum: 1, foo: " + bad + "}], minimum: 2, foo: 2}", diag.UnpreservableConstruct,
			[]string{"allOf:minimum", "foo", "minimum"}},
		{"RoutesApart", "{allOf: [{type: string, minimum: 1, discriminator: {propertyName: a, mapping: {x: Nope}}}], " +
			"minimum: 2, discriminator: {propertyName: b}}", diag.UnresolvedRef, []string{"allOf:discriminator", "allOf:minimum", "discriminator", "minimum"}},
		{"RoutesPlain", "{allOf: [{type: string, minimum: 1, discriminator: {propertyName: a, mapping: {x: Nope}}}], minimum: 2}",
			diag.UnresolvedRef, []string{"allOf:minimum", "discriminator", "minimum"}},
		{"RefInObject", "{allOf: [{type: string, minimum: 1, properties: {a: {$ref: '#/components/schemas/Nope'}}}], " +
			"minimum: 2, properties: {b: {type: string}}}", "", []string{"allOf:minimum", "allOf:properties", "minimum", "properties"}},
	}
	var lines strings.Builder
	for _, testCase := range cases {
		lines.WriteString("    " + testCase.name + ": " + testCase.schema + "\n")
	}
	doc, diags := parseFull(t, openapitest.ComponentSpec(lines.String()))
	for _, testCase := range cases {
		kept, said := keptAndSaid(t, doc, diags, testCase.name)
		assert.Equal(t, testCase.kept, kept, "%s: what the node holds", testCase.name)
		assert.Equal(t, kept, said, "%s: what its reports name", testCase.name)
		if testCase.failure == "" {
			continue
		}
		failed := slices.ContainsFunc(diags, func(diagnostic ir.Diagnostic) bool {
			return diagnostic.Code == testCase.failure && strings.HasPrefix(string(diagnostic.Provenance.Pointer), "/components/schemas/"+testCase.name+"/allOf/0")
		})
		assert.True(t, failed, "%s: the failure is reported at the entry", testCase.name)
	}
}

// TestPlacementKept_ADiscriminatorBesideAUnionsOwnSaysWhoseItHolds pins a
// discriminator written beside an allOf whose inline principal's Union holds
// its own: it is kept verbatim, its routes resolved, and reported as kept
// beside the discriminator the Union holds, never for want of a home, which a
// Union has; a keyword with none is reported apart, and beside a Union holding
// none the discriminator sits with it.
func TestPlacementKept_ADiscriminatorBesideAUnionsOwnSaysWhoseItHolds(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Tag: {allOf: [{oneOf: [{type: string}, {type: integer}], discriminator: {propertyName: a}}], discriminator: {propertyName: b}}\n"+
			"    Two: {allOf: [{oneOf: [{type: string}, {type: integer}], discriminator: {propertyName: a}}], "+
			"discriminator: {propertyName: b, mapping: {x: Nope}}, maxItems: 3}\n"+
			"    None: {allOf: [{oneOf: [{type: string}, {type: integer}]}], discriminator: {propertyName: b}}\n"))
	assert.Equal(t, map[string]string{"openapi:discriminator": `{"propertyName":"b"} [degraded_lowering]`}, keptOn(t, doc, "Tag"))
	assert.Equal(t, "a", doc.Types[componentID("Tag")].(*ir.Union).Discriminator.PropertyName)
	said := reportsAt(diags, "/components/schemas/Tag")
	require.Len(t, said, 1)
	assert.Contains(t, said[0], "holds the discriminator its inline allOf entry writes")
	assert.NotContains(t, said[0], "no home")

	said = reportsAt(diags, "/components/schemas/Two")
	require.Len(t, said, 2)
	assert.Contains(t, said[0], "which has no home for maxItems declared beside it")
	assert.Contains(t, said[1], "holds the discriminator its inline allOf entry writes")
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnresolvedRef, "/components/schemas/Two/discriminator/mapping/x"),
		"the kept discriminator's mapping is resolved")
	// Beside a union holding none, the discriminator beside the allOf sits
	// with it, and nothing is kept or said.
	none, ok := doc.Types[componentID("None")].(*ir.Union)
	require.True(t, ok)
	require.NotNil(t, none.Discriminator)
	assert.Equal(t, "b", none.Discriminator.PropertyName)
	assert.Empty(t, reportsAt(diags, "/components/schemas/None"))
}

// TestPlacementKept_WhatABuildKeepsIsHeldAgainstThePositions pins the keywords
// an inline principal's build keeps on the node itself, beside the field it
// could not fill, before any reader runs: a format beside a contentEncoding,
// the union keyword a Union passes over, a prefixItems beside a listed tuple.
// The position's own keyword takes the plain key, the principal's is kept
// under its entry's key, and each is reported once, the build's as written
// flat. Written alike it is one writing, and a whole principal holds it, its
// reason reading it.
func TestPlacementKept_WhatABuildKeepsIsHeldAgainstThePositions(t *testing.T) {
	t.Parallel()
	union := "oneOf: [{type: string}, {type: integer}], anyOf: [{type: string}, {type: boolean}]"
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Format: {allOf: [{type: string, format: byte, contentEncoding: base64url}], format: uuid}\n"+
			"    Union: {allOf: [{"+union+"}], anyOf: [{type: number}, {type: string}]}\n"+
			"    Prefix: {allOf: [{"+draft07+", type: array, items: [{type: string}], prefixItems: [{type: integer}]}], "+
			"prefixItems: [{type: boolean}]}\n"+
			"    Alike: {allOf: [{type: string, format: byte, contentEncoding: base64url}], format: byte}\n"+
			"    UnionAlike: {allOf: [{"+union+"}], anyOf: [{type: string}, {type: boolean}]}\n"+
			"    Whole: {allOf: [{"+union+", x-k: 1}], anyOf: [{type: number}, {type: string}], x-k: 2}\n"+
			"    Free: {allOf: [{type: string, format: byte, contentEncoding: base64url}]}\n"+
			"    WholeFree: {allOf: [{type: string, format: byte, contentEncoding: base64url, x-k: 1}], x-k: 2}\n"))
	for _, testCase := range []struct{ name, keyword, entry, plain, flat string }{
		{"Format", "format", `{"format":"byte"} [unimplemented]`, `"uuid" [degraded_lowering]`, "format is kept verbatim under Unmodeled"},
		{"Union", "anyOf", `{"anyOf":[{"type":"string"},{"type":"boolean"}]} [degraded_lowering]`,
			`[{"type":"number"},{"type":"string"}] [degraded_lowering]`, "with anyOf kept verbatim under Unmodeled"},
		{"Prefix", "prefixItems", `{"prefixItems":[{"type":"integer"}]} [degraded_lowering]`, `[{"type":"boolean"}] [degraded_lowering]`,
			"prefixItems is kept verbatim: this schema's dialect"},
	} {
		kept := keptOn(t, doc, testCase.name)
		assert.Equal(t, testCase.entry, kept["openapi:allOf/0"], "%s: the principal's under its entry's key", testCase.name)
		assert.Equal(t, testCase.plain, kept["openapi:"+testCase.keyword], "%s: the position's under the keyword", testCase.name)
		at := "/components/schemas/" + testCase.name
		said := strings.Join(slices.Concat(reportsAt(diags, at+"/allOf/0"), reportsAt(diags, at+"/allOf/0/"+testCase.keyword)), "\n")
		assert.Equal(t, 1, strings.Count(said, testCase.flat), "%s: the build's report, as written flat, once: %s", testCase.name, said)
		assert.NotContains(t, said, "otherwise than this inline entry", "%s: and no second report of it", testCase.name)
		assert.Len(t, reportsAt(diags, at), 1, "%s: the position's once", testCase.name)
	}
	assert.Equal(t, map[string]string{"openapi:format": `"byte" [unimplemented]`}, keptOn(t, doc, "Alike"))
	assert.Empty(t, reportsAt(diags, "/components/schemas/Alike"), "one writing, reported at the entry alone")
	assert.Equal(t, map[string]string{
		"openapi:anyOf": `[{"type":"string"},{"type":"boolean"}] [degraded_lowering]`,
		// Its integer branch shares no kind with the anyOf, so it is dead.
		"openapi:oneOf": `[{"type":"string"},{"type":"integer"}] [degraded_lowering]`,
	}, keptOn(t, doc, "UnionAlike"))
	assert.Empty(t, reportsAt(diags, "/components/schemas/UnionAlike"))
	whole := keptOn(t, doc, "Whole")
	assert.Contains(t, whole["openapi:allOf/0"], `"anyOf":[{"type":"string"},{"type":"boolean"}]`)
	assert.True(t, strings.HasSuffix(whole["openapi:allOf/0"], " [degraded_lowering]"),
		"the whole entry's reason reads the anyOf the build kept beside the x-k: %s", whole["openapi:allOf/0"])
	assert.Contains(t, whole["openapi:allOf/0"], `"x-k":1`, "the position's anyOf leaves the whole entry whole")
	assert.Equal(t, `[{"type":"number"},{"type":"string"}] [degraded_lowering]`, whole["openapi:anyOf"])
	free := keptOn(t, doc, "WholeFree")
	assert.Len(t, free, 2, "the whole entry holds the format the build kept, and the position's x-k: %v", free)
	assert.Contains(t, free["openapi:allOf/0"], `"format":"byte"`)
	assert.Equal(t, keptOn(t, doc, "Alike"), keptOn(t, doc, "Free"), "alone, it is kept as written flat")
}

// TestPlacementKept_AFlattenedEntriesBuildKeepStaysThePositions pins what the
// build of a principal's node keeps of the position's own keywords, read beside
// the principal: a 3.0 exclusive modifier with no bound beside it. It is the
// position's, held back with nothing of the principal's, and one the principal
// writes alike is kept once.
func TestPlacementKept_AFlattenedEntriesBuildKeepStaysThePositions(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.0.3",
		"    Beside: {allOf: [{type: number, format: fixed}], exclusiveMinimum: true}\n"+
			"    Alike: {allOf: [{type: number, format: fixed, exclusiveMinimum: true}], exclusiveMinimum: true}\n"))
	assert.Equal(t, map[string]string{"openapi:exclusiveMinimum": "true [degraded_lowering]"}, keptOn(t, doc, "Beside"))
	assert.Equal(t, map[string]string{"openapi:exclusiveMinimum": "true [degraded_lowering]"}, keptOn(t, doc, "Alike"))
}

// TestPlacementKept_ANestedPrincipalKeepsEachLevelOnce pins an entry naming no
// type whose own allOf holds the inline principal: a wrapper the position
// lowers from, its keywords read as written beside the principal's allOf. Each
// level's keyword is kept once: the outermost conjunct's under the keyword,
// each conjunct inside it under its own entry's key, two allOfs deep and three,
// and beside a sibling entry, which no conjunct sits around, none under the
// plain key; a wrapper kept whole for another cause holds the principal, whose
// readers then keep nothing; and no report names a conjunct writing nothing.
func TestPlacementKept_ANestedPrincipalKeepsEachLevelOnce(t *testing.T) {
	t.Parallel()
	inner := "allOf: [{type: string, minimum: 3}]"
	cases := []keptCase{
		{name: "Three", schema: "{allOf: [{" + inner + ", minimum: 2}], minimum: 1}", kept: map[string]string{
			"openapi:minimum":         "1 [degraded_lowering]",
			"openapi:allOf/0":         `{"minimum":2} [degraded_lowering]`,
			"openapi:allOf/0/allOf/0": `{"minimum":3} [degraded_lowering]`,
		}, atEntry: 1, atSelf: 1},
		{name: "Two", schema: "{allOf: [{" + inner + ", minimum: 2}]}", kept: map[string]string{
			"openapi:minimum":         "2 [degraded_lowering]",
			"openapi:allOf/0/allOf/0": `{"minimum":3} [degraded_lowering]`,
		}, atEntry: 1},
		{name: "Alike", schema: "{allOf: [{" + inner + ", minimum: 3}]}", kept: map[string]string{
			"openapi:minimum": "3 [degraded_lowering]",
		}, atEntry: 1},
		{name: "Beside", schema: "{allOf: [{" + inner + ", maxItems: 2}], maxItems: 1}", kept: map[string]string{
			"openapi:maxItems": "1 [degraded_lowering]",
			"openapi:allOf/0":  `{"maxItems":2} [degraded_lowering]`,
			"openapi:minimum":  "3 [degraded_lowering]",
		}, atEntry: 1, atSelf: 1},
		{name: "Whole", schema: "{allOf: [{" + inner + ", minimum: 2, x-k: 1}], x-k: 2}", kept: map[string]string{
			"openapi:allOf/0": `{"allOf":[{"minimum":3,"type":"string"}],"minimum":2,"x-k":1} [degraded_lowering]`,
			"openapi:x-k":     "2 [vendor_extension]",
		}, atEntry: 1},
		{name: "Deep", schema: "{allOf: [{allOf: [{allOf: [{type: string, minimum: 4}], minimum: 3}], minimum: 2}], minimum: 1}",
			kept: map[string]string{
				"openapi:minimum":                 "1 [degraded_lowering]",
				"openapi:allOf/0":                 `{"minimum":2} [degraded_lowering]`,
				"openapi:allOf/0/allOf/0":         `{"minimum":3} [degraded_lowering]`,
				"openapi:allOf/0/allOf/0/allOf/0": `{"minimum":4} [degraded_lowering]`,
			}, atEntry: 1, atSelf: 1},
		{name: "Entry", schema: "{allOf: [{" + inner + ", minimum: 2}, {minimum: 5}]}", kept: map[string]string{
			"openapi:allOf/0":         `{"minimum":2} [degraded_lowering]`,
			"openapi:allOf/0/allOf/0": `{"minimum":3} [degraded_lowering]`,
			"openapi:allOf/1":         `{"minimum":5} [degraded_lowering]`,
		}, atEntry: 1},
		{name: "DeepAlone", schema: "{allOf: [{allOf: [{allOf: [{type: string, minimum: 4}], minimum: 3}], minimum: 2}]}",
			kept: map[string]string{
				"openapi:minimum":                 "2 [degraded_lowering]",
				"openapi:allOf/0/allOf/0":         `{"minimum":3} [degraded_lowering]`,
				"openapi:allOf/0/allOf/0/allOf/0": `{"minimum":4} [degraded_lowering]`,
			}, atEntry: 1},
		{name: "WholeAround", schema: "{allOf: [{allOf: [{type: string, foo: 3, minimum: 3}], foo: 2, x-k: 1}], x-k: 2}",
			kept: map[string]string{
				"openapi:allOf/0": `{"allOf":[{"foo":3,"minimum":3,"type":"string"}],"foo":2,"x-k":1} [degraded_lowering]`,
				"openapi:x-k":     "2 [vendor_extension]",
			}, atEntry: 1},
		// A number as text's bound, its conjuncts intersecting at every level, keeps
		// the value they intersect in once, the innermost principal's.
		{name: "Text", schema: "{allOf: [{allOf: [{type: string, format: int64, minimum: 3}], minimum: 2, foo: 2}], minimum: 1, foo: 1}",
			kept: map[string]string{
				"openapi:minimum": "3 [unimplemented]",
				"openapi:foo":     "1 [out_of_scope]",
				"openapi:allOf/0": `{"foo":2} [out_of_scope]`,
			}, atEntry: 1},
		{name: "TextBound", schema: "{allOf: [{allOf: [{type: string, format: int64, minimum: 3}], minimum: 2}], minimum: 1}",
			kept: map[string]string{"openapi:minimum": "3 [unimplemented]"}},
		{name: "Key", schema: "{allOf: [{allOf: [{type: string, foo: 3}], foo: 2}], foo: 1}", kept: map[string]string{
			"openapi:foo":             "1 [out_of_scope]",
			"openapi:allOf/0":         `{"foo":2} [out_of_scope]`,
			"openapi:allOf/0/allOf/0": `{"foo":3} [out_of_scope]`,
		}, atEntry: 1},
	}
	diags := assertKept(t, cases)
	for _, testCase := range cases {
		at := "/components/schemas/" + testCase.name
		for _, message := range slices.Concat(reportsAt(diags, at+"/allOf/0"), reportsAt(diags, at+"/allOf/0/allOf/0")) {
			assert.NotContains(t, message, "another conjunct", "%s: no entry is kept whole for a keyword the position lowers from", testCase.name)
		}
		if testCase.name != "Alike" && testCase.name != "Whole" && testCase.name != "WholeAround" && testCase.name != "Text" && testCase.name != "TextBound" {
			assert.Len(t, reportsAt(diags, at+"/allOf/0/allOf/0"), 1, "%s: the principal's keyword is named once, at its entry", testCase.name)
		}
	}
	whole := reportsAt(diags, "/components/schemas/Whole/allOf/0")
	require.Len(t, whole, 1)
	assert.Contains(t, whole[0], "the entry (minimum, x-k)", "the whole wrapper names what the principal's readers said, once")
	assert.Empty(t, reportsAt(diags, "/components/schemas/Whole/allOf/0/allOf/0"))
	for _, diagnostic := range diags {
		assert.False(t, strings.HasPrefix(string(diagnostic.Provenance.Pointer), "/components/schemas/WholeAround/allOf/0/allOf/0"),
			"what a whole wrapper holds is reported by it alone: %s", diagnostic.Message)
	}
}

// TestPlacementKept_ALevelAlikeWithOneAroundItIsKeptOnce pins a level of a
// nested principal writing a keyword as an entry around it does, or as the
// position does, where another level writes it otherwise: one writing, kept
// once under the outermost key holding that value, the plain key the
// position's, and reported once when kept. Levels written otherwise each
// keep their own under their entry's key; a value no JSON holds is alike to
// nothing.
func TestPlacementKept_ALevelAlikeWithOneAroundItIsKeptOnce(t *testing.T) {
	t.Parallel()
	wrap := func(inner, minimum string) string { return "{allOf: [" + inner + "], minimum: " + minimum + "}" }
	stringSchema := func(minimum string) string { return "{type: string, minimum: " + minimum + "}" }
	at := func(level int) string { return "/allOf/0" + strings.Repeat("/allOf/0", level-1) }
	n := func(m string) string { return m + " [degraded_lowering]" }
	obj := func(m string) string { return `{"minimum":` + m + `} [degraded_lowering]` }
	cases := []struct {
		keptCase
		sayingNothing []int // levels that report nothing: their value is kept by another's writing
	}{
		{keptCase{name: "Two", schema: wrap(wrap(stringSchema("802"), "802"), "801"),
			kept: map[string]string{"openapi:minimum": n("801"), "openapi:allOf/0": obj("802")}, atEntry: 1, atSelf: 1}, []int{2}},
		{keptCase{name: "Skip", schema: wrap(wrap(wrap(stringSchema("5"), "6"), "5"), "1"),
			kept:    map[string]string{"openapi:minimum": n("1"), "openapi:allOf/0": obj("5"), "openapi:allOf/0/allOf/0": obj("6")},
			atEntry: 1, atSelf: 1}, []int{3}},
		{keptCase{name: "All", schema: wrap(wrap(wrap(stringSchema("5"), "5"), "5"), "1"),
			kept: map[string]string{"openapi:minimum": n("1"), "openapi:allOf/0": obj("5")}, atEntry: 1, atSelf: 1}, []int{2, 3}},
		{keptCase{name: "TwoInner", schema: wrap(wrap(stringSchema("802"), "801"), "802"),
			kept: map[string]string{"openapi:minimum": n("802"), "openapi:allOf/0": obj("801")}, atEntry: 1}, nil},
		{keptCase{name: "SkipInner", schema: wrap(wrap(wrap(stringSchema("5"), "6"), "7"), "5"),
			kept:    map[string]string{"openapi:minimum": n("5"), "openapi:allOf/0": obj("7"), "openapi:allOf/0/allOf/0": obj("6")},
			atEntry: 1}, nil},
		{keptCase{name: "AllInner", schema: wrap(wrap(wrap(stringSchema("5"), "6"), "6"), "5"),
			kept: map[string]string{"openapi:minimum": n("5"), "openapi:allOf/0": obj("6")}, atEntry: 1}, []int{2}},
		{keptCase{name: "Foo", schema: "{allOf: [{allOf: [{type: string, foo: 2}], foo: 2}], foo: 1}",
			kept: map[string]string{"openapi:foo": "1 [out_of_scope]", "openapi:allOf/0": `{"foo":2} [out_of_scope]`}, atEntry: 1}, []int{2}},
		{keptCase{name: "Build", schema: "{allOf: [{allOf: [{oneOf: [{type: string}, {type: integer}], anyOf: [{type: string}, {type: boolean}]}], " +
			"anyOf: [{type: string}, {type: boolean}]}], anyOf: [{type: string}, {type: number}]}",
			kept: map[string]string{
				"openapi:anyOf":   `[{"type":"string"},{"type":"number"}] [degraded_lowering]`,
				"openapi:allOf/0": `{"anyOf":[{"type":"string"},{"type":"boolean"}]} [degraded_lowering]`,
				// Its integer branch shares no kind with the anyOfs, so it is dead.
				"openapi:oneOf": `[{"type":"string"},{"type":"integer"}] [degraded_lowering]`,
			}, atEntry: 1, atSelf: 1}, nil},
		{keptCase{name: "Refused", schema: "{allOf: [{allOf: [{type: string, foo: 2}], foo: 3}], foo: " + unpreservableValue + "}",
			kept: map[string]string{"openapi:foo": "3 [out_of_scope]", "openapi:allOf/0/allOf/0": `{"foo":2} [out_of_scope]`}}, nil},
	}
	keptCases := make([]keptCase, 0, len(cases))
	for _, testCase := range cases {
		keptCases = append(keptCases, testCase.keptCase)
	}
	diags := assertKept(t, keptCases)
	for _, testCase := range cases {
		for _, level := range testCase.sayingNothing {
			where := "/components/schemas/" + testCase.name + at(level)
			assert.Empty(t, reportsAt(diags, where), "%s: level %d keeps nothing of its own", testCase.name, level)
		}
	}
}

// TestPlacementKept_AKeywordAlikeIsOneWritingForEveryReader pins a keyword an
// inline principal and its position write alike outside readDomain: a key no
// dialect defines, a default, readOnly, a validation-only keyword, an
// extension. It is one writing: kept once and reported once, by the position
// where the principal is lowered, and inside the principal's entry, named by
// its report, where the position keeps that entry whole, but an extension the
// promotion policy reads, which stays beside it and is promoted. An entry
// writing an extension no JSON holds is kept as its twin without it.
func TestPlacementKept_AKeywordAlikeIsOneWritingForEveryReader(t *testing.T) {
	t.Parallel()
	keywords := map[string]string{
		"foo": "1", "default": "a", "readOnly": "true", "dependentRequired": "{a: [z]}", "not": "{type: integer}", "x-v": "1",
		"if": "{minLength: 1}",
	}
	var lines strings.Builder
	for keyword, value := range keywords {
		name := strings.ToUpper(keyword[:1]) + strings.ReplaceAll(keyword[1:], "-", "")
		lines.WriteString("    " + name + ": {allOf: [{type: string, " + keyword + ": " + value + "}], " + keyword + ": " + value + "}\n")
		lines.WriteString("    Whole" + name + ": {allOf: [{type: string, " + keyword + ": " + value + ", x-k: 1}, {x-k: 2}], " +
			keyword + ": " + value + "}\n")
	}
	lines.WriteString("    Unrendered: {allOf: [{type: string, foo: 1, x-k: 1, x-q: " + unpreservableValue + "}, {x-k: 2}], foo: 1}\n")
	lines.WriteString("    UnrenderedTwin: {allOf: [{type: string, foo: 1, x-k: 1}, {x-k: 2}], foo: 1}\n")
	lines.WriteString("    Promoted: {allOf: [{type: string, x-sensitive: true, x-k: 1}, {x-k: 2}], x-sensitive: true}\n")
	doc, diags := parseFull(t, openapitest.ComponentSpec(lines.String()))
	for keyword := range keywords {
		name := strings.ToUpper(keyword[:1]) + strings.ReplaceAll(keyword[1:], "-", "")
		at := "/components/schemas/" + name
		kept := keptOn(t, doc, name)
		key := "openapi:" + keyword
		if keyword == "if" {
			key = "openapi:if-then-else" // the entry if, then and else fold into
		}
		require.Len(t, kept, 1, "%s: kept once: %v", name, kept)
		assert.Contains(t, kept, key, name)
		said := 0
		for _, diagnostic := range diags {
			if strings.HasPrefix(string(diagnostic.Provenance.Pointer), at) && (diagnostic.Provenance.Pointer == jsontext.Pointer(at) ||
				strings.HasPrefix(string(diagnostic.Provenance.Pointer), at+"/")) {
				said++
			}
		}
		want := 1
		if keyword == "x-v" {
			want = 0 // an extension is kept with no report
		}
		assert.Equal(t, want, said, "%s: reported once", name)

		whole := keptOn(t, doc, "Whole"+name)
		assert.NotContains(t, whole, key, "Whole%s: the whole entry holds the one writing", name)
		assert.Contains(t, whole["openapi:allOf/0"], `"`+keyword+`":`, "Whole%s", name)
		assert.Empty(t, reportsAt(diags, "/components/schemas/Whole"+name), "Whole%s: nothing is reported of the position's", name)
		assert.Empty(t, reportsAt(diags, "/components/schemas/Whole"+name+"/"+keyword), "Whole%s", name)
	}
	assert.Equal(t, "true [vendor_extension]", keptOn(t, doc, "Promoted")["openapi:x-sensitive"],
		"an extension the promotion policy reads stays where a promotion finds it, beside the whole entry")
	assert.True(t, doc.Types[componentID("Promoted")].Common().Sensitive, "and is promoted")
	unrendered := keptOn(t, doc, "Unrendered")
	assert.Equal(t, keptOn(t, doc, "UnrenderedTwin"), unrendered, "an extension no JSON holds is left out, and the entry kept whole as its twin")
	assert.NotContains(t, unrendered, "openapi:foo", "the whole entry holds the one writing")
}

// TestPlacementKept_AnAlikeKeywordSitsWithItsFirstKeeper pins where a keyword
// written alike beside an inline principal is kept, once and reported once: a
// content keyword the node holds no field for is the position's, whose reading
// keeps it first; a union the principal's build keeps beside its Union is the
// principal's, at the entry, with the build's reason and report
// (docs/compilers/openapi.md#allof-refinement).
func TestPlacementKept_AnAlikeKeywordSitsWithItsFirstKeeper(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Content: {allOf: [{type: integer, contentMediaType: text/x}], contentMediaType: text/x}\n"+
			"    Shapeless: {allOf: [{type: string, oneOf: [{minLength: 1}, {maxLength: 9}], anyOf: [{maxLength: 3}]}], "+
			"anyOf: [{maxLength: 3}]}\n"+
			"    NullOnly: {allOf: [{oneOf: [{type: 'null'}], anyOf: [{type: 'null', description: q}]}], "+
			"anyOf: [{type: 'null', description: q}]}\n"))
	for _, testCase := range []struct{ name, key, kept, at string }{
		{"Content", "openapi:contentMediaType", `"text/x" [unimplemented]`, "/contentMediaType"},
		{"Shapeless", "openapi:anyOf", `[{"maxLength":3}] [validation_only]`, "/allOf/0/anyOf"},
		{"NullOnly", "openapi:anyOf", `[{"description":"q","type":"null"}] [degraded_lowering]`, "/allOf/0/anyOf"},
	} {
		at := "/components/schemas/" + testCase.name
		assert.Equal(t, testCase.kept, keptOn(t, doc, testCase.name)[testCase.key], testCase.name)
		assert.Equal(t, jsontext.Pointer(at+testCase.at), typeByName(doc, testCase.name).Common().Unmodeled[testCase.key].Provenance.Pointer, testCase.name)
		var said []string
		for _, diagnostic := range diags {
			if strings.HasPrefix(string(diagnostic.Provenance.Pointer), at) && strings.Contains(diagnostic.Message, strings.TrimPrefix(testCase.key, "openapi:")) {
				said = append(said, string(diagnostic.Provenance.Pointer)+": "+diagnostic.Message)
			}
		}
		assert.Len(t, said, 1, "%s: reported once: %v", testCase.name, said)
	}
}

// TestPlacementKept_AKeywordFlattenedEntriesKeepAlikeIsReportedByContent pins
// the one report of a keyword two flattened entries keep alike, no conjunct
// around the other: kept once at the position, it is reported at the
// entry whose entry as written sorts first, the same entry in either order of
// the two (docs/compilers/openapi.md#allof-inline-residue).
func TestPlacementKept_AKeywordFlattenedEntriesKeepAlikeIsReportedByContent(t *testing.T) {
	t.Parallel()
	const described, bare = "{not: {required: [a]}, description: d}", "{not: {required: [a]}}"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    Written: {type: object, allOf: ["+described+", "+bare+"]}\n"+
			"    Reversed: {type: object, allOf: ["+bare+", "+described+"]}\n"))
	for name, describedAt := range map[string]string{"Written": "/allOf/0", "Reversed": "/allOf/1"} {
		at := "/components/schemas/" + name
		kept := typeByName(doc, name).Common().Unmodeled["openapi:not"]
		assert.Equal(t, jsontext.Pointer(at), kept.Provenance.Pointer, "%s: kept once, at the position", name)
		var reported []string
		for _, diagnostic := range withCode(diags, diag.ValidationOnlyKeyword) {
			if strings.HasPrefix(string(diagnostic.Provenance.Pointer), at+"/") || diagnostic.Provenance.Pointer == jsontext.Pointer(at) {
				reported = append(reported, strings.TrimPrefix(string(diagnostic.Provenance.Pointer), at))
			}
		}
		assert.Equal(t, []string{describedAt}, reported, "%s: one report, at the entry writing the description", name)
	}
}

// TestPlacementKept_AValueOnlyOrderTellsApartIsReportedAtThePosition pins the
// one report of a value folded or kept entries keep alike where order alone
// tells the kept entry from another conjunct, a keyword binding a use or two
// entries written alike: in either order of the entries it is drawn at the
// position, worded as the same keyword written beside the allOf reports it
// (docs/compilers/openapi.md#allof-inline-residue).
func TestPlacementKept_AValueOnlyOrderTellsApartIsReportedAtThePosition(t *testing.T) {
	t.Parallel()
	const array = "{type: array, items: {type: string}}"
	for name, row := range map[string]struct {
		entries    [2]string
		code, says string
	}{
		"readOnly":   {[2]string{"{readOnly: true, title: t}", "{readOnly: true}"}, diag.DegradedConstruct, "readOnly on a type declaration binds a use"},
		"default":    {[2]string{"{default: [a], title: t}", "{default: [a]}"}, diag.DegradedConstruct, "default on a type declaration binds a use"},
		"minimum":    {[2]string{"{minimum: 1}", "{minimum: 1}"}, diag.DegradedConstruct, "no home for minimum declared beside it"},
		"not":        {[2]string{"{not: {minItems: 3}}", "{not: {minItems: 3}}"}, diag.ValidationOnlyKeyword, `validation-only keyword "not"`},
		"unknownKey": {[2]string{"{unknownKey: 1}", "{unknownKey: 1}"}, diag.UnknownSchemaKeyword, `keyword "unknownKey"`},
	} {
		written := "{allOf: [" + array + ", " + row.entries[0] + ", " + row.entries[1] + "]}"
		reversed := "{allOf: [" + row.entries[1] + ", " + row.entries[0] + ", " + array + "]}"
		_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Written: "+written+"\n    Reversed: "+reversed+"\n"))
		for _, schemaName := range []string{"Written", "Reversed"} {
			at := "/components/schemas/" + schemaName
			var reported []string
			for _, diagnostic := range withCode(diags, row.code) {
				where := string(diagnostic.Provenance.Pointer)
				if (where == at || strings.HasPrefix(where, at+"/")) && strings.Contains(diagnostic.Message, row.says) {
					reported = append(reported, where)
				}
			}
			assert.Equal(t, []string{at}, reported, "%s, %s: one report, at the position: %+v", name, schemaName, diags)
		}
	}
}

// TestPlacementKept_ReportsComeInTheOrderTheirReadersKeep pins the order of a
// node's keeping reports, one reader after another whatever the order of the
// entries: a refinement's principal's build, the position's annotations, a
// flattened entry's fold, then what the refinement keeps, the position's unread
// keywords before an entry's, but after it at a value set; a composition's
// build, the position's unread keywords and then its entries, first
// (docs/compilers/openapi.md#allof-inline-residue).
func TestPlacementKept_ReportsComeInTheOrderTheirReadersKeep(t *testing.T) {
	t.Parallel()
	const array, folded = "{type: array, items: {type: string}, minimum: 1, otherWord: 5}", "{not: {type: integer}}"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    Refined: {allOf: ["+array+", "+folded+"], maxLength: 5, unknownWord: 4}\n"+
			"    RefinedReversed: {allOf: ["+folded+", "+array+"], maxLength: 5, unknownWord: 4}\n"+
			"    Valued: {allOf: [{const: a, minimum: 1, otherWord: 5}, "+folded+"], maxLength: 5, unknownWord: 4}\n"+
			"    Composed: {allOf: [{type: object, maxLength: 3, otherWord: 5}, "+folded+"], minimum: 2, unknownWord: 4}\n"))
	require.NotNil(t, doc)
	for name, want := range map[string][]string{
		"Refined":         {"/allOf/0", "/unknownWord", "/allOf/1", "", "/allOf/0/otherWord"},
		"RefinedReversed": {"/allOf/1", "/unknownWord", "/allOf/0", "", "/allOf/1/otherWord"},
		"Valued":          {"/allOf/0", "/unknownWord", "/allOf/1", "/allOf/0/otherWord", ""},
		"Composed":        {"", "/allOf/0/otherWord", "/allOf/0", "/unknownWord", "/allOf/1"},
	} {
		at := "/components/schemas/" + name
		var reported []string
		for _, diagnostic := range diags {
			where := string(diagnostic.Provenance.Pointer)
			if where == at || strings.HasPrefix(where, at+"/") {
				reported = append(reported, strings.TrimPrefix(where, at))
			}
		}
		assert.Equal(t, want, reported, name)
	}
}

// TestPlacementKept_ABoundATypeListVariantReadsIsKeptNowhere pins a bound
// written beside a type-list principal, or on another entry: where one of its
// variants reads it, a string variant a length or a pattern, a number variant
// a value bound, an array variant a collection bound, that variant's
// Constraints hold it, and nothing keeps or reports it, as written flat, a
// format another listed type pairs with leaving the string variant its text.
// A bound a string variant carrying a number as text reads none of is kept
// once on that variant, with its report, as written flat beside the list.
func TestPlacementKept_ABoundATypeListVariantReadsIsKeptNowhere(t *testing.T) {
	t.Parallel()
	bounds := []struct{ keyword, value, field string }{
		{"minLength", "7", `"minLength":7`}, {"pattern", "'^p7$'", `"pattern":"^p7$"`},
		{"minimum", "17", `"min":"17"`}, {"multipleOf", "27", `"multipleOf":"27"`}, {"minItems", "37", `"minItems":37`},
	}
	var lines strings.Builder
	for _, b := range bounds {
		for _, format := range []string{"", ", format: int64"} {
			list := "{type: [string, integer, array], items: {type: string}" + format + "}"
			name := b.keyword + map[string]string{"": "", ", format: int64": "Text"}[format]
			lines.WriteString("    Beside" + name + ": {allOf: [" + list + "], " + b.keyword + ": " + b.value + "}\n")
			lines.WriteString("    Entry" + name + ": {allOf: [" + list + ", {" + b.keyword + ": " + b.value + "}]}\n")
		}
	}
	unread := "{type: [string, boolean], format: int64}"
	lines.WriteString("    Unread: {allOf: [" + unread + "], minLength: 7}\n    UnreadEntry: {allOf: [" + unread + ", {minLength: 7}]}\n")
	lines.WriteString("    Pair: {allOf: [{type: [string, integer], format: int64}], minLength: 2}\n" +
		"    PairBoth: {allOf: [{type: [string, integer], format: int64}], minLength: 2, minimum: 1}\n")
	doc, diags := parseFull(t, openapitest.ComponentSpec(lines.String()))
	nodes := func(name string) (held, kept []string) {
		at := "/components/schemas/" + name
		for _, typeDef := range doc.Types {
			if p := string(typeDef.Common().Provenance.Pointer); p == at || strings.HasPrefix(p, at+"/") {
				raw, err := json.Marshal(typeDef, json.Deterministic(true))
				require.NoError(t, err)
				held = append(held, string(raw))
				kept = append(kept, slices.Collect(maps.Keys(typeDef.Common().Unmodeled))...)
			}
		}
		return held, kept
	}
	said := func(name, keyword string) (n int) {
		at := "/components/schemas/" + name
		for _, diagnostic := range diags {
			if p := string(diagnostic.Provenance.Pointer); (p == at || strings.HasPrefix(p, at+"/")) && strings.Contains(diagnostic.Message, keyword) {
				n++
			}
		}
		return n
	}
	for _, b := range bounds {
		for _, suffix := range []string{"", "Text"} {
			for _, spelling := range []string{"Beside", "Entry"} {
				name := spelling + b.keyword + suffix
				held, kept := nodes(name)
				assert.Contains(t, strings.Join(held, "\n"), b.field, "%s: a variant reads it", name)
				assert.Empty(t, kept, "%s: nothing keeps it", name)
				assert.Zero(t, said(name, b.keyword), "%s: nothing reports it", name)
			}
		}
	}
	for _, name := range []string{"Pair", "PairBoth"} {
		held, kept := nodes(name)
		assert.Contains(t, strings.Join(held, "\n"), `"minLength":2`, "%s: the string variant reads it", name)
		assert.Empty(t, kept, name)
		assert.Zero(t, said(name, "minLength")+said(name, "minimum"), name)
	}
	assert.Contains(t, strings.Join(func() []string { h, _ := nodes("PairBoth"); return h }(), "\n"), `"min":"1"`)
	for _, name := range []string{"Unread", "UnreadEntry"} {
		assert.Empty(t, keptOn(t, doc, name), "%s: the Union keeps none", name)
		variant := doc.Types[ir.TypeID("type/anonymous/components/schemas/"+name+"/type/0")]
		require.NotNil(t, variant, name)
		require.Contains(t, variant.Common().Unmodeled, "openapi:minLength", "%s: kept once, on the text variant", name)
		assert.Equal(t, ir.ReasonUnimplemented, variant.Common().Unmodeled["openapi:minLength"].Reason, name)
		assert.Equal(t, 1, said(name, "minLength"), "%s: and reported once", name)
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestAllOf_InlineEntryUnreadKeywordsKeptVerbatim covers GitHub #123: what an
// inline allOf entry writes that neither the merge nor the position reads used
// to be dropped without a diagnostic. The entry now survives whole beside the
// composed model, and what the position does read lands where it would beside
// the allOf, what it would keep verbatim kept once, inside the entry, and the
// entry's one report names every keyword it holds that nothing reads.
func TestAllOf_InlineEntryUnreadKeywordsKeptVerbatim(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      allOf:
        - type: object
          properties: {a: {type: string}}
          required: [a]
          unevaluatedProperties: false
          not: {type: string}
          minProperties: 2
          description: BranchDoc
          x-vendor: keepme
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := typeByName(doc, "S").(*ir.Model)
	require.True(t, ok, "S should be a model")

	a, ok := openapitest.PropertiesByWire(model.Properties)["a"]
	require.True(t, ok, "the merge still contributes the entry's properties")
	assert.True(t, a.Required, "and still ORs the entry's required list onto them")

	entry, ok := model.Unmodeled["openapi:allOf/0"]
	require.True(t, ok, "the entry is kept verbatim; got %+v", model.Unmodeled)
	assert.Equal(t, ir.ReasonValidationOnly, entry.Reason, "the reason its unevaluatedProperties has beside the allOf")
	assert.Equal(t, jsontext.Pointer("/components/schemas/S/allOf/0"), entry.Provenance.Pointer,
		"the Unmodeled entry locates the allOf entry, not the composed schema")
	for _, kept := range []string{
		`"unevaluatedProperties":false`, `"not":{"type":"string"}`, `"minProperties":2`,
		`"description":"BranchDoc"`, `"x-vendor":"keepme"`,
	} {
		assert.Contains(t, string(entry.Value), kept, "the whole allOf entry is preserved")
	}
	assert.True(t, slices.ContainsFunc(diagsAtPointer(diags, diag.ValidationOnlyKeyword, "/components/schemas/S/allOf/0"),
		func(diagnostic ir.Diagnostic) bool {
			return strings.Contains(diagnostic.Message, "the entry (unevaluatedProperties, not, x-vendor)")
		}),
		"the diagnostic names what nothing read: %+v", diags)
	assert.Equal(t, "BranchDoc", model.Docs.Description)
	require.NotNil(t, model.Constraints)
	assert.Equal(t, new(int64(2)), model.Constraints.MinProperties)
	// What the entry kept whole folds is kept once, inside it.
	assert.NotContains(t, model.Unmodeled, "openapi:x-vendor")
	assert.NotContains(t, model.Unmodeled, "openapi:not")
}

// TestAllOf_InlineEntryNonObjectTypeSharingOnlyNullIsTheNull holds a scalar
// entry beside an object entry, the two sharing only null: no Model asserts an
// object the scalar entry rules out, the position is the null type, as
// `{type: 'null'}` is, and what each entry writes the Enum has no field for is
// kept at the entry with an info, its nullable said by the null the Enum's use
// admits (docs/compilers/openapi.md#allof-refinement).
func TestAllOf_InlineEntryNonObjectTypeSharingOnlyNullIsTheNull(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.0.3", `    T:
      allOf:
        - {type: object, nullable: true, properties: {a: {type: string}}}
        - {type: string, nullable: true, maxLength: 3}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	enum, ok := typeByName(doc, "T").(*ir.Enum)
	require.True(t, ok, "the null type: got %T", typeByName(doc, "T"))
	assert.Empty(t, enum.Members)
	assert.True(t, enum.Closed)
	assert.ElementsMatch(t, []string{"openapi:properties", "openapi:maxLength"}, unmodeledKeys(enum.Unmodeled))
	for _, entry := range []string{"/components/schemas/T/allOf/0", "/components/schemas/T/allOf/1"} {
		assert.Len(t, diagsAtPointer(diags, diag.DegradedConstruct, entry), 1, entry)
	}
	assert.Zero(t, openapitest.CountDiagsAt(diags, diag.UnsatisfiableSchema, ir.SeverityWarning))
}

// TestAllOf_EntryWrittenByReferenceStillDerivesUnreadKeywords pins the unread
// keywords against the two ways YAML lets an entry be written by reference
// rather than in place. An entry spelled `*anchor` writes no keys of its own
// and one spelled `<<: *anchor` writes only `<<`, so reading the literal text
// reports either no unread keywords at all — merging an entry that declares
// plenty to an empty model, in silence, which is exactly the loss #123 closed
// for entries written in place — or an unread keyword named `<<`, which names
// nothing a reader can act on.
func TestAllOf_EntryWrittenByReferenceStillDerivesUnreadKeywords(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    O: {type: object, properties: {o: {type: string}}}
    Shared: &br {unevaluatedProperties: false, type: string, maxLength: 3}
    Aliased: {allOf: [{$ref: '#/components/schemas/O'}, *br]}
    Merged: {allOf: [{$ref: '#/components/schemas/O'}, {<<: *br}]}
    Overridden: {allOf: [{$ref: '#/components/schemas/O'}, {<<: *br, type: object, properties: {a: {type: string}}}]}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	// A string entry beside the object O shares no kind with it, so Aliased
	// and Merged are the closed bottom, which keeps the entry whole under its
	// entry key, resolved, beside the schema's one warning.
	for _, name := range []string{"Aliased", "Merged"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s is the bottom", name)
		assert.Empty(t, model.Properties, name)
		entry, ok := model.Unmodeled["openapi:allOf/1"]
		require.True(t, ok, "%s keeps the entry whole; got %+v", name, model.Unmodeled)
		assert.Contains(t, string(entry.Value), `"maxLength":3`, "%s: the payload resolves the reference", name)
		assert.NotContains(t, string(entry.Value), "<<", name)
		assert.Len(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name), 1, name)
	}
	cases := []struct {
		name, wantKeys string
		sev            ir.Severity
	}{
		{"Overridden", "unevaluatedProperties, maxLength", ir.SeverityInfo},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			model, ok := typeByName(doc, testCase.name).(*ir.Model)
			require.True(t, ok, "%s should be a model", testCase.name)

			entry, ok := model.Unmodeled["openapi:allOf/1"]
			require.True(t, ok, "%s keeps the entry verbatim; got %+v", testCase.name, model.Unmodeled)
			assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
			assert.Contains(t, string(entry.Value), `"maxLength":3`,
				"the payload resolves the reference too, so the entry is recoverable")
			assert.Contains(t,
				openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, testCase.sev,
					"/components/schemas/"+testCase.name+"/allOf/1"),
				"the entry ("+testCase.wantKeys+")",
				"the keywords the entry effectively declares are named, not `<<`")
		})
	}
}

// TestAllOf_MergedEntryKeywordsAreNotUnread guards the opposite direction: the
// keywords the merge does consume must not be preserved, or every allOf in the
// corpus would grow an Unmodeled entry restating what the composed model
// already holds. `type: object` counts as consumed because the composed node is
// a Model already. TypedBranch is the shape allof-inline-merge.yaml writes and
// RequiredOnlyBranch is allof-required-only.yaml's last entry; UntypedBranch —
// properties with no `type` at all — is written out here rather than borrowed
// from the corpus, which writes no such entry.
func TestAllOf_MergedEntryKeywordsAreNotUnread(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Base: {type: object, properties: {id: {type: string}}}
    TypedBranch:
      allOf:
        - {$ref: '#/components/schemas/Base'}
        - type: object
          properties: {name: {type: string}}
    UntypedBranch:
      allOf:
        - {$ref: '#/components/schemas/Base'}
        - properties: {name: {type: string}}
    RequiredOnlyBranch:
      allOf:
        - {$ref: '#/components/schemas/Base'}
        - type: object
          properties: {name: {type: string}}
        - required: [name]
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"TypedBranch", "UntypedBranch", "RequiredOnlyBranch"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s should be a model", name)
		assert.Empty(t, model.Unmodeled,
			"%s: properties, required and a bare `type: object` are merged, not unread", name)
	}
	assert.Zero(t, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityInfo),
		"an entry the merge fully consumes announces nothing; got %+v", diags)
}

// TestAllOf_EntryUnreadKeywordsDerivedFromDeclaredKeys pins that the unread
// keywords are derived from the entry's own declared keys rather than from a
// list of keywords worth keeping — a keyword this compiler models nothing for
// still counts, so a keyword a later dialect adds needs no change here to
// survive. A `type` list naming `object`, null aside, is consumed as one beside
// the allOf is, the Model restating it and the null reading reading its null,
// so a use of it admits null and nothing keeps the keyword.
func TestAllOf_EntryUnreadKeywordsDerivedFromDeclaredKeys(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Unknown:
      allOf:
        - type: object
          properties: {a: {type: string}}
          futureKeyword: {some: thing}
    NullableBranch:
      allOf:
        - type: [object, 'null']
          properties: {a: {type: string}}
    Holder:
      type: object
      properties:
        n: {$ref: '#/components/schemas/NullableBranch'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	nullable, ok := typeByName(doc, "NullableBranch").(*ir.Model)
	require.True(t, ok, "NullableBranch should be a model")
	require.Len(t, nullable.Properties, 1, "NullableBranch still merges the entry's properties")
	assert.Empty(t, nullable.Unmodeled, "NullableBranch keeps nothing")
	holder, ok := typeByName(doc, "Holder").(*ir.Model)
	require.True(t, ok, "Holder should be a model")
	require.Len(t, holder.Properties, 1)
	assert.True(t, holder.Properties[0].Type.Nullable, "a use of NullableBranch admits its null")
	for name, testCase := range map[string]struct{ key, value, code, at string }{
		"Unknown": {"openapi:futureKeyword", `{"some":"thing"}`, diag.UnknownSchemaKeyword, "/allOf/0/futureKeyword"},
	} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s should be a model", name)
		require.Len(t, model.Properties, 1, "%s still merges the entry's properties", name)
		entry, ok := model.Unmodeled[testCase.key]
		require.True(t, ok, "%s keeps the keyword under its own key; got %+v", name, model.Unmodeled)
		assert.JSONEq(t, testCase.value, string(entry.Value), "%s", name)
		assert.Contains(t,
			openapitest.DiagMessageAt(t, diags, testCase.code, ir.SeverityInfo, "/components/schemas/"+name+testCase.at),
			"kept verbatim under Unmodeled", name)
	}
}

// TestAllOf_EachInlineEntryKeyedSeparately: two entries that both leave unread
// keywords must not overwrite each other's Unmodeled entry, and each is
// reported at its own entry.
func TestAllOf_EachInlineEntryKeyedSeparately(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Multi:
      allOf:
        - type: object
          properties: {a: {type: string}}
          additionalProperties: false
        - type: object
          properties: {b: {type: string}}
          patternProperties: {'^x': {type: string}}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := typeByName(doc, "Multi").(*ir.Model)
	require.True(t, ok, "Multi should be a model")
	require.Len(t, model.Properties, 2, "both entries still merge their properties")
	require.Len(t, model.Unmodeled, 2, "one Unmodeled entry per allOf entry; got %+v", model.Unmodeled)
	assert.Contains(t, string(model.Unmodeled["openapi:allOf/0"].Value), `"additionalProperties":false`)
	assert.Contains(t, string(model.Unmodeled["openapi:allOf/1"].Value), `"patternProperties":`)

	for i, want := range []string{"additionalProperties", "patternProperties"} {
		at := fmt.Sprintf("/components/schemas/Multi/allOf/%d", i)
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at), want,
			"entry %d is reported at its own pointer, naming its own unread keywords", i)
	}
}

// TestAllOf_EntryUnreadKeywordsAreKeptOnceOnTheDistributedUnion holds that the
// unread keyword of an entry beside a union written beside the allOf, the
// keyword the IR has no home for, is kept once, on the Union at the position,
// and on no variant the composition rides on, as a keyword written beside the
// allOf is: one fact is said on one node, where a reader of the position looks,
// whichever spelling writes it. What the entry folds reaches the Union, and the
// diagnostic is announced once (GitHub #2054).
func TestAllOf_EntryUnreadKeywordsAreKeptOnceOnTheDistributedUnion(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Base: {type: object, properties: {id: {type: string}}}
    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    Distributed:
      allOf:
        - {$ref: '#/components/schemas/Base'}
        - type: object
          properties: {c: {type: string}}
          description: BranchDoc
          unevaluatedProperties: false
      oneOf:
        - {$ref: '#/components/schemas/A'}
        - {$ref: '#/components/schemas/B'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "Distributed").(*ir.Union)
	require.True(t, ok, "Distributed distributes into a union")
	require.Len(t, union.Variants, 2)

	for i, irVariant := range union.Variants {
		variant, ok := doc.Types[irVariant.Type.Target].(*ir.Model)
		require.True(t, ok, "variant %d is a composed model", i)
		assert.Empty(t, keptUnreadKeywords(variant.Unmodeled), "variant %d keeps no unread keywords", i)
	}
	assert.Len(t, keptUnreadKeywords(union.Unmodeled), 1, "the Union keeps the unread keywords once; got %+v", union.Unmodeled)
	assert.Equal(t, "BranchDoc", union.Docs.Description)
	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.ValidationOnlyKeyword, ir.SeverityInfo),
		"one entry, one diagnostic; got %+v", diags)
}

// keptUnreadKeywords lists the keys of unmodeled keeping the entry's
// unevaluatedProperties, under its own key or inside the entry kept whole.
func keptUnreadKeywords(unmodeled ir.Unmodeled) []string {
	var keys []string
	for key, entry := range unmodeled {
		if strings.HasSuffix(key, "unevaluatedProperties") || strings.Contains(string(entry.Value), `"unevaluatedProperties"`) {
			keys = append(keys, key)
		}
	}
	return keys
}

// unconvertibleExtension is an extension whose value converts to no JSON, as a
// spec writes it after another member of a flow mapping.
const unconvertibleExtension = ", x-t: " + unpreservableValue

// requireKeptWithoutExtension holds spec, as compile compiles it, writing
// extension once on each object at at, to the document the same spec compiles
// to without it, but for the extension's own warning at each: the extension
// alone is dropped, what holds it kept and reported as without it, with no
// error and no report saying the extension was kept.
func requireKeptWithoutExtension(
	t *testing.T, compile func(*testing.T, string) (*ir.Document, []ir.Diagnostic), spec, extension string, at ...string,
) *ir.Document {
	t.Helper()
	require.Equal(t, len(at), strings.Count(spec, extension), "the spec writes the extension once at each site")
	name, _, _ := strings.Cut(strings.TrimPrefix(extension, ", "), ":")
	doc, diags := compile(t, spec)
	withoutExtension, withoutExtensionDiags := compile(t, strings.ReplaceAll(spec, extension, ""))

	openapitest.RequireNoErrorDiags(t, diags)
	for _, pointer := range at {
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, pointer),
			`extension "`+name+`" could not be serialized`, "the extension reports itself at %s", pointer)
	}
	others := slices.DeleteFunc(slices.Clone(diags), func(diagnostic ir.Diagnostic) bool {
		return diagnostic.Severity == ir.SeverityWarning && strings.Contains(diagnostic.Message, "could not be serialized")
	})
	assert.Empty(t, cmp.Diff(withoutExtensionDiags, others, cmpopts.EquateEmpty()), "what holds it is reported as without the extension (-want +got)")
	assert.Empty(t, cmp.Diff(withoutExtension.Types, doc.Types, cmpopts.EquateEmpty()), "what holds it is kept as without the extension (-want +got)")
	for _, keptMessage := range openapitest.MessagesSayingKept(diags) {
		assert.NotContains(t, keptMessage, name, "nothing reports the extension was kept")
	}
	return doc
}

// TestAllOf_AnEntryIsKeptWithoutAnExtensionNoJSONHolds holds an entry the
// merge does not consume whole, which is kept beside the node and reported,
// writing an extension whose value converts to no JSON: under a node no
// conjunct lowers from, and beside a composed Model, where the conjuncts
// disagree on a keyword it writes. Each keeps the entry without the extension,
// which draws its own warning, and a valid document draws no error.
func TestAllOf_AnEntryIsKeptWithoutAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	for name, schemas := range map[string]string{
		"no conjunct lowers the node": `    M: {allOf: [{additionalProperties: false` + unconvertibleExtension + `}]}
`,
		"an ordinary composition": `    A: {type: object, properties: {a: {type: string}}}
    M: {allOf: [{$ref: '#/components/schemas/A'}, {type: object, not: {required: [x]}` + unconvertibleExtension + `}, {not: {required: [y]}}]}
`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			at := "/components/schemas/M/allOf/0"
			if strings.Contains(schemas, "$ref") {
				at = "/components/schemas/M/allOf/1"
			}
			doc := requireKeptWithoutExtension(t, schema.LowerSpec, openapitest.ComponentSpec(schemas), unconvertibleExtension, at)
			key := "openapi:allOf/" + at[strings.LastIndex(at, "/")+1:]
			require.Contains(t, typeByName(doc, "M").Common().Unmodeled, key, "the entry is kept")
		})
	}
}

// TestAllOf_AKeywordKeptApartIsKeptWithoutAnExtensionNoJSONHolds holds a
// keyword the inline principal keeps apart, under its entry's key, as the
// keywords beside the allOf write it otherwise, whose value writes an
// extension no JSON holds: the keyword is kept without the extension, which
// draws its own warning where written, as the same keyword written flat does.
func TestAllOf_AKeywordKeptApartIsKeptWithoutAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	doc := requireKeptWithoutExtension(t, schema.LowerSpec, openapitest.ComponentSpecVer("3.1.0",
		"    S: {items: {type: integer}, allOf: [{type: string, items: {type: string"+unconvertibleExtension+"}}]}\n"),
		unconvertibleExtension, "/components/schemas/S/allOf/0/items")
	unmodeled := typeByName(doc, "S").Common().Unmodeled
	require.Contains(t, unmodeled, "openapi:allOf/0", "the principal's keyword is kept apart")
	assert.JSONEq(t, `{"items":{"type":"string"}}`, string(unmodeled["openapi:allOf/0"].Value))
}

// TestAllOf_AnUnpreservableUncomposedRefIsNotAnnounced pins an entry writing
// beside a $ref to a string an extension no JSON holds, beside an object: the
// two share no kind, so the position is the bottom. The extension alone is
// left out, with its usual warning, so the entry is the $ref its twin writes
// alone, kept and reported as that twin's, and the document refused nowhere;
// so is one whose value set shares no member with the set beside it, and an
// inline entry the bottom keeps whole.
func TestAllOf_AnUnpreservableUncomposedRefIsNotAnnounced(t *testing.T) {
	t.Parallel()
	doc := requireKeptWithoutExtension(t, schema.LowerSpec, openapitest.ComponentSpecVer("3.1.0", `    Str: {type: string}
    M:
      allOf:
        - {$ref: '#/components/schemas/Str'`+unconvertibleExtension+`}
        - {type: object, properties: {a: {type: string}}}
`), unconvertibleExtension, "/components/schemas/M/allOf/0")

	model, ok := typeByName(doc, "M").(*ir.Model)
	require.True(t, ok, "the bottom")
	assert.Nil(t, model.Base, "the bottom composes nothing")
	require.Contains(t, model.Unmodeled, "openapi:$ref", "the reference is kept as its twin keeps it")
	assert.JSONEq(t, `"#/components/schemas/Str"`, string(model.Unmodeled["openapi:$ref"].Value))

	requireKeptWithoutExtension(t, schema.LowerSpec, openapitest.ComponentSpecVer("3.1.0", `    Set: {enum: [a, b]}
    V: {allOf: [{$ref: '#/components/schemas/Set'`+unconvertibleExtension+`}, {enum: [c]}]}
`), unconvertibleExtension, "/components/schemas/V/allOf/0")
	requireKeptWithoutExtension(t, schema.LowerSpec, openapitest.ComponentSpecVer("3.1.0",
		"    B: {allOf: [{type: string}, {type: integer"+unconvertibleExtension+"}]}\n"), unconvertibleExtension, "/components/schemas/B/allOf/1")
}

// TestAllOf_ANullTypeExcludesNoObject pins that an entry's `type: null` is the
// keyword left out, so what it keeps as unread keywords is reported as an info,
// not as the warning a type excluding object draws. An entry writing properties
// keeps the allOf a composition, where an entry's type is weighed against an
// object.
func TestAllOf_ANullTypeExcludesNoObject(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpec(`    S: {allOf: [{type: null, minItems: 1}, {properties: {p: {}}}]}
`))
	var severities []ir.Severity
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.DegradedConstruct && strings.Contains(diagnostic.Message, "inline") {
			severities = append(severities, diagnostic.Severity)
		}
	}
	assert.Equal(t, []ir.Severity{ir.SeverityInfo}, severities)
}

// rebasedEntryTargets declares the two schemas `n.json` names under the two
// bases the rebased-entry cases write.
const rebasedEntryTargets = `    A: {$id: 'https://ex.test/a/n.json', type: string}
    B: {$id: 'https://ex.test/b/n.json', type: integer}
`

// TestAllOf_AnEntryReadAgainstAnotherBaseFoldsNothing holds an inline entry
// under an $id naming another URI to keeping what it writes, wherever the $id
// is written: `n.json` names A there and B at the position, so folding its
// `not` would read it as B's. Spelled shows the outer entry folding as it does
// when its $ref names B outright, and Annotated that the rule holds for a
// keyword with no $ref in it.
func TestAllOf_AnEntryReadAgainstAnotherBaseFoldsNothing(t *testing.T) {
	t.Parallel()
	// code is the report's: an entry holding validation logic alone is kept as
	// that, and reported so.
	for name, testCase := range map[string]struct{ schema, kept, folded, code string }{
		"Wrapped": {`      $id: 'https://ex.test/b/s.json'
      allOf:
        - $id: 'https://ex.test/a/w.json'
          allOf: [{type: object, not: {$ref: 'n.json'}}]
        - {type: object, not: {$ref: 'n.json'}}
`, "openapi:allOf/0/allOf/0", `{"$ref":"n.json"}`, diag.ValidationOnlyKeyword},
		"Spelled": {`      $id: 'https://ex.test/b/s.json'
      allOf:
        - $id: 'https://ex.test/a/w.json'
          allOf: [{type: object, not: {$ref: 'n.json'}}]
        - {type: object, not: {$ref: 'https://ex.test/b/n.json'}}
`, "openapi:allOf/0/allOf/0", `{"$ref":"https://ex.test/b/n.json"}`, diag.ValidationOnlyKeyword},
		"Annotated": {`      allOf:
        - {type: object, properties: {a: {type: string}}}
        - {$id: 'https://ex.test/a/x.json', not: {$ref: 'n.json'}, description: d}
`, "openapi:allOf/1", "", diag.DegradedConstruct},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", rebasedEntryTargets+"    S:\n"+testCase.schema))
			openapitest.RequireNoErrorDiags(t, diags)
			um := typeByName(doc, "S").Common().Unmodeled

			kept, ok := um[testCase.kept]
			require.True(t, ok, "the entry is kept whole; got %+v", um)
			assert.Contains(t, string(kept.Value), `"not":{"$ref":"n.json"}`)
			assert.Contains(t,
				openapitest.DiagMessageAt(t, diags, testCase.code, ir.SeverityInfo, "/components/schemas/S/"+testCase.kept[len("openapi:"):]),
				"reads its $refs against another base")
			assert.Equal(t, testCase.folded, string(um["openapi:not"].Value), "the outer entry folds its not, if it writes one")
			assert.Empty(t, typeByName(doc, "S").Common().Docs.Description, "nothing the kept entry writes folds")
		})
	}
}

// TestAllOf_AnEntryWritingNoRelativeReferenceFoldsUnderAnyBase pins that an $id
// naming another URI keeps an entry whole only where what it folds writes a
// relative $ref: text naming none reads the same at the position, so the bounds
// and the `not` of entries under two other bases fold as they would with no
// $id, and so do M's description beside a $ref its property resolves where it
// is written, and N's beside an absolute $ref.
func TestAllOf_AnEntryWritingNoRelativeReferenceFoldsUnderAnyBase(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", rebasedEntryTargets+`    S:
      type: string
      allOf:
        - {$id: 'https://ex.test/a/x.json', minLength: 1, not: {const: q}}
        - $id: 'https://ex.test/a/w.json'
          allOf: [{maxLength: 5}]
    M:
      type: object
      allOf:
        - {$id: 'https://ex.test/a/x.json', type: object, properties: {a: {$ref: 'n.json'}}, description: d}
        - {type: object, properties: {b: {type: string}}}
    N:
      type: object
      allOf:
        - {$id: 'https://ex.test/a/x.json', description: d, not: {$ref: 'https://ex.test/b/n.json'}}
        - {type: object, properties: {b: {type: string}}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := typeByName(doc, "M").(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, "d", model.Docs.Description)
	typeCommon := typeByName(doc, "N").Common()
	assert.Equal(t, "d", typeCommon.Docs.Description)
	assert.JSONEq(t, `{"$ref":"https://ex.test/b/n.json"}`, string(typeCommon.Unmodeled["openapi:not"].Value))
	assert.Equal(t, typeByName(doc, "A").Common().ID, openapitest.PropertiesByWire(model.Properties)["a"].Type.Target)
	scalar, ok := typeByName(doc, "S").(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, scalar.Constraints)
	require.NotNil(t, scalar.Constraints.MinLength)
	require.NotNil(t, scalar.Constraints.MaxLength)
	assert.Equal(t, int64(1), *scalar.Constraints.MinLength)
	assert.Equal(t, int64(5), *scalar.Constraints.MaxLength)
	assert.NotContains(t, scalar.Unmodeled, "openapi:not", "its entries write $id apart, so each is kept whole, holding its not")
	assert.Contains(t, string(scalar.Unmodeled["openapi:allOf/0"].Value), `"not":{"const":"q"}`)
	for _, diagnostic := range diags {
		assert.NotContains(t, diagnostic.Message, "against another base")
	}
}

// TestAllOf_AFlattenedEntrysReportsTravelWithWhatEachKeeps holds each report a
// flattened entry's reading draws to the entry it reports: the entry's own
// validation-only `not`, written alike beside the allOf, is one value, kept
// once and reported once, by the keywords beside the allOf, however its
// report reads beside the if/then the entry keeps alone at the same pointer.
func TestAllOf_AFlattenedEntrysReportsTravelWithWhatEachKeeps(t *testing.T) {
	t.Parallel()
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    S:
      type: string
      not: {const: a}
      allOf:
        - {if: {minLength: 1}, then: {maxLength: 3}, not: {const: a}}
`))
	var notes []string
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.ValidationOnlyKeyword {
			notes = append(notes, string(diagnostic.Provenance.Pointer)+": "+diagnostic.Message)
		}
	}
	assert.Equal(t, []string{
		`/components/schemas/S: validation-only keyword "not" kept verbatim under Unmodeled`,
		`/components/schemas/S/allOf/0: validation-only keyword "if/then/else" kept verbatim under Unmodeled`,
	}, notes)
}

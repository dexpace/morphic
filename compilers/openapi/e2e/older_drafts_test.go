// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// The `$schema` of each JSON Schema draft before 2020-12 the table has rows
// for, and of 2020-12 itself.
const (
	draft06   = "'http://json-schema.org/draft-06/schema#'"
	draft07   = "'http://json-schema.org/draft-07/schema#'"
	draft2019 = "'https://json-schema.org/draft/2019-09/schema'"
	draft2020 = "'https://json-schema.org/draft/2020-12/schema'"
)

// TestOlderDrafts_AListOfItemsIsATuple pins a list of items in each draft that
// spells a tuple so, at 3.1 and 3.2: a Tuple of its entries, an entry's $ref
// bound, whose rest is additionalItems, none for `false` and the top type for
// an absent one. In 2020-12, and in a 3.0 document, a list is no schema: an
// openapi/invalid-items-list error at it saying what the version writes, a
// List of the top type, and the additionalItems beside it kept as degraded.
func TestOlderDrafts_AListOfItemsIsATuple(t *testing.T) {
	t.Parallel()
	const list = "type: array, items: [{type: string}, {$ref: '#/components/schemas/B'}]"
	for _, version := range []string{"3.1.0", "3.2.0"} {
		for _, draft := range []string{draft04, draft06, draft07, draft2019} {
			t.Run(version+" "+draft, func(t *testing.T) {
				t.Parallel()
				doc, diags := parseFull(t, openapitest.ComponentSpecVer(version, "    B: {type: integer}\n"+
					"    C: {$schema: "+draft+", "+list+", additionalItems: false}\n"+
					"    O: {$schema: "+draft+", "+list+"}\n"))
				openapitest.RequireNoErrorDiags(t, diags)
				closed, ok := doc.Types[componentID("C")].(*ir.Tuple)
				require.True(t, ok, "a list of items is a tuple")
				require.Len(t, closed.ElementTypes, 2)
				assert.Equal(t, componentID("B"), closed.ElementTypes[1].Target)
				assert.Nil(t, closed.Rest, "additionalItems: false admits nothing past them")
				open, ok := doc.Types[componentID("O")].(*ir.Tuple)
				require.True(t, ok)
				require.NotNil(t, open.Rest, "an absent additionalItems admits anything past them")
				assert.Equal(t, ir.TypeID("type/primitive/any"), open.Rest.Target)
			})
		}
	}
	const (
		draftOrPrefix = "write a tuple as prefixItems, or name a JSON Schema draft that reads a list as one by $schema"
		rest          = "additionalItems: {type: boolean}"
	)
	for _, tc := range []struct{ name, src, remedy string }{
		{"2020-12", openapitest.ComponentSpec("    L: {$schema: " + draft2020 + ", " + list + ", " + rest + "}\n    B: {}\n"), draftOrPrefix},
		{"3.1's own", openapitest.ComponentSpec("    L: {" + list + ", " + rest + "}\n    B: {}\n"), draftOrPrefix},
		{"3.0", openapitest.ComponentSpecVer("3.0.3", "    L: {"+list+", "+rest+"}\n    B: {}\n"),
			"OpenAPI 3.0 writes no tuple, which 3.1 writes as prefixItems"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, tc.src)
			assert.Equal(t, []jsontext.Pointer{"/components/schemas/L/items"}, openapitest.PointersOf(diags, diag.InvalidItemsList))
			for _, diagnostic := range diags {
				if diagnostic.Code == diag.InvalidItemsList {
					assert.True(t, strings.HasSuffix(diagnostic.Message, "not a list; "+tc.remedy), diagnostic.Message)
				}
			}
			assert.False(t, openapitest.HasDiag(diags, diag.FalseSchema), "the list reads as no items, not a false schema")
			list, ok := doc.Types[componentID("L")].(*ir.List)
			require.True(t, ok)
			assert.Equal(t, ir.TypeID("type/primitive/any"), list.ElementType.Target)
			assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, list.Unmodeled, "openapi:additionalItems").Reason,
				"the rest beside the list is kept as at a position lowering to no tuple")
		})
	}
}

// TestOlderDrafts_ATupleBelowAnotherSchemaIsATuple pins a draft's tuple
// written below a schema the parser reads as false for it
// (docs/parser-library.md#failure-beneath-itself): as an array's items, three
// arrays deep, and in a property of an array's items, each schema above it
// lowers as written and the tuple as a Tuple, with no false schema reported.
func TestOlderDrafts_ATupleBelowAnotherSchemaIsATuple(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, "openapi: 3.1.0\ninfo: {title: T, version: '1'}\njsonSchemaDialect: "+draft07+
		"\npaths: {}\ncomponents:\n  schemas:\n"+
		"    Pairs: {type: array, items: {type: array, items: [{type: string}, {type: integer}]}}\n"+
		"    Cube: {type: array, items: {type: array, items: {type: array, items: [{type: number}]}}}\n"+
		"    Rows: {type: array, items: {type: object, properties: {name: {type: string},\n"+
		"      at: {type: array, items: [{type: number}, {type: number}]}}}}\n")
	openapitest.RequireNoErrorDiags(t, diags)
	assert.False(t, openapitest.HasDiag(diags, diag.FalseSchema), "the document writes no false")
	element := func(id ir.TypeID) ir.TypeDef {
		list, ok := doc.Types[id].(*ir.List)
		require.True(t, ok, "%s is a list", id)
		return doc.Types[list.ElementType.Target]
	}
	pair, ok := element(componentID("Pairs")).(*ir.Tuple)
	require.True(t, ok, "an array's items is the tuple written")
	assert.Len(t, pair.ElementTypes, 2)
	cube, ok := element(element(componentID("Cube")).Common().ID).(*ir.Tuple)
	require.True(t, ok, "three arrays deep")
	assert.Len(t, cube.ElementTypes, 1)
	row, ok := element(componentID("Rows")).(*ir.Model)
	require.True(t, ok, "an array's items above a tuple is the model written")
	at, ok := propertyByWire(row, "at")
	require.True(t, ok)
	assert.Equal(t, ir.KindTuple, doc.Types[at.Type.Target].Kind())
}

// TestOlderDrafts_ATypeListsArrayVariantIsTheTupleWritten pins a draft's tuple
// in a schema whose type list makes it a union: the array variant holds the
// entries and rest the schema writes, as its 2020-12 twin's does, though the
// variant lowers at a pointer of its own, whether a `$schema` or the
// document's jsonSchemaDialect names the draft, and so does a tuple among its
// entries. Nothing is left on the union.
func TestOlderDrafts_ATypeListsArrayVariantIsTheTupleWritten(t *testing.T) {
	t.Parallel()
	const tuple = "type: [array, object], items: [{type: array, items: [{type: string}], additionalItems: false}, " +
		"{type: integer}], additionalItems: {type: boolean}"
	for name, src := range map[string]string{
		"by $schema": openapitest.ComponentSpec("    U: {$schema: " + draft04 + ", " + tuple + "}\n"),
		"by jsonSchemaDialect": "openapi: 3.1.0\ninfo: {title: T, version: '1'}\njsonSchemaDialect: " + draft07 +
			"\npaths: {}\ncomponents:\n  schemas:\n    U: {" + tuple + "}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, src)
			openapitest.RequireNoErrorDiags(t, diags)
			union, ok := doc.Types[componentID("U")].(*ir.Union)
			require.True(t, ok)
			assert.NotContains(t, union.Unmodeled, "openapi:additionalItems")
			tuple, ok := doc.Types[union.Variants[0].Type.Target].(*ir.Tuple)
			require.True(t, ok, "the array variant is the tuple")
			require.Len(t, tuple.ElementTypes, 2)
			assert.Equal(t, ir.TypeID("type/primitive/integer"), tuple.ElementTypes[1].Target)
			require.NotNil(t, tuple.Rest)
			assert.Equal(t, ir.TypeID("type/primitive/bool"), tuple.Rest.Target)
			inner, ok := doc.Types[tuple.ElementTypes[0].Target].(*ir.Tuple)
			require.True(t, ok, "a tuple among its entries")
			require.Len(t, inner.ElementTypes, 1)
			assert.Equal(t, ir.TypeID("type/primitive/string"), inner.ElementTypes[0].Target)
			assert.Nil(t, inner.Rest)
		})
	}
}

// TestOlderDrafts_ATupleIsReadInTheDialectWhereItIsWritten pins a draft's tuple
// beneath a type list's array variant to the dialect of the resource it is
// written in: the variant's items, a draft 7 resource of its own, is the Tuple
// it is under a type array, at the pointer where it is written rather than
// beneath the variant's (GitHub #1888), and so is the variant of a type list a
// draft 7 allOf entry writes, which sits under the position's pointer, though
// the document reads 2020-12.
func TestOlderDrafts_ATupleIsReadInTheDialectWhereItIsWritten(t *testing.T) {
	t.Parallel()
	const items = "items: {$id: 'https://example.com/%s', $schema: " + draft07 + ", type: array, items: [{type: string}]}"
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Variant: {type: [string, array], "+strings.Replace(items, "%s", "v", 1)+"}\n"+
			"    Array: {type: array, "+strings.Replace(items, "%s", "a", 1)+"}\n"+
			"    Entry: {allOf: [{$id: 'https://example.com/e', $schema: "+draft07+
			", type: [string, array], items: [{type: string}]}, {description: d}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, id := range []ir.TypeID{
		"type/anonymous/components/schemas/Variant/items", "type/anonymous/components/schemas/Array/items", "type/anonymous/components/schemas/Entry/type/1",
	} {
		tuple, ok := doc.Types[id].(*ir.Tuple)
		require.True(t, ok, "%s is the tuple its resource writes", id)
		require.Len(t, tuple.ElementTypes, 1)
		assert.Equal(t, ir.TypeID("type/primitive/string"), tuple.ElementTypes[0].Target)
	}
}

// TestOlderDrafts_AMalformedTupleIsReportedAsItsTwinIs pins a draft 7 tuple
// whose entries or rest no schema spells, which no $ref reaches, against its
// twin written with 2020-12's prefixItems: an entry of 5 or null is an error at
// it, a rest of 5 an error and of null a warning that it is read as left out,
// each of its twin's code and severity, and the tuple lowers as its twin does.
func TestOlderDrafts_AMalformedTupleIsReportedAsItsTwinIs(t *testing.T) {
	t.Parallel()
	for _, rest := range []string{"5", "null"} {
		t.Run(rest, func(t *testing.T) {
			t.Parallel()
			const at = "/components/schemas/T/"
			read := func(src, list, restKey string) (map[string]ir.Severity, []bool) {
				doc, diags := parseFull(t, openapitest.ComponentSpec("    T: {"+src+"}\n"))
				said := map[string]ir.Severity{}
				for _, diagnostic := range diags {
					if diagnostic.Code == diag.Validation+"/validation-type-mismatch" {
						p := strings.NewReplacer(at+list+"/", "entry ", at+restKey, "rest").Replace(string(diagnostic.Provenance.Pointer))
						said[p] = diagnostic.Severity
					}
				}
				tp, ok := doc.Types[componentID("T")].(*ir.Tuple)
				require.True(t, ok, src)
				var open []bool
				for _, typeRef := range tp.ElementTypes {
					open = append(open, typeRef.Target == "type/primitive/any")
				}
				return said, append(open, tp.Rest != nil && tp.Rest.Target == "type/primitive/any")
			}
			draftSaid, draftOpen := read("$schema: "+draft07+", type: array, items: [5, null, {}], additionalItems: "+rest,
				"items", "additionalItems")
			twinSaid, twinOpen := read("$schema: "+draft2020+", type: array, prefixItems: [5, null, {}], items: "+rest,
				"prefixItems", "items")
			assert.Equal(t, twinSaid, draftSaid)
			assert.Equal(t, twinOpen, draftOpen)
			assert.Equal(t, ir.SeverityError, draftSaid["entry 0"], "a number is no schema")
			assert.Contains(t, draftSaid, "rest")
		})
	}
}

// TestOlderDrafts_DependenciesAreValidationOnly pins `dependencies` in each
// draft that defines it, 4, 6 and 7, kept as a validation-only keyword, and
// folded from an inline allOf entry as its 2020-12 twins are, and in 2019-09
// and 2020-12, which split it, as an unknown keyword, on an entry as beside it.
func TestOlderDrafts_DependenciesAreValidationOnly(t *testing.T) {
	t.Parallel()
	for draft, want := range map[string]ir.UnmodeledReason{
		draft04: ir.ReasonValidationOnly, draft06: ir.ReasonValidationOnly, draft07: ir.ReasonValidationOnly,
		draft2019: ir.ReasonOutOfScope, draft2020: ir.ReasonOutOfScope,
	} {
		t.Run(draft, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(
				"    D: {$schema: "+draft+", type: object, dependencies: {a: [b]}}\n"+
					"    F: {$schema: "+draft+", type: object, allOf: [{dependencies: {a: [b]}}]}\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := doc.Types[componentID("D")].(*ir.Model)
			require.True(t, ok)
			assert.Equal(t, want, unmodeledEntry(t, model.Unmodeled, "openapi:dependencies").Reason)
			assert.Equal(t, want == ir.ReasonValidationOnly, openapitest.HasDiag(diags, diag.ValidationOnlyKeyword))
			irModel, ok := doc.Types[componentID("F")].(*ir.Model)
			require.True(t, ok)
			assert.Equal(t, want, unmodeledEntry(t, irModel.Unmodeled, "openapi:dependencies").Reason,
				"an allOf entry's is kept as the one beside it is")
		})
	}
}

// TestOlderDrafts_RefSiblingsAreWarnedOf pins the keywords beside a $ref in
// each draft that ignores them, 4, 6 and 7: each is applied as 2020-12 applies
// it and warned of at its key as a later version's construct, bar the
// `$schema` naming the draft and an extension, in a schema the lowering keeps
// verbatim, under `not`, as well. 2019-09 and 2020-12 apply them and warn of
// none.
func TestOlderDrafts_RefSiblingsAreWarnedOf(t *testing.T) {
	t.Parallel()
	for draft, warned := range map[string]bool{
		draft04: true, draft06: true, draft07: true, draft2019: false, draft2020: false,
	} {
		t.Run(draft, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec("    B: {type: string}\n"+
				"    V: {$schema: "+draft+", $ref: '#/components/schemas/B', description: d, x-note: n}\n"+
				"    N: {$schema: "+draft+", not: {$ref: '#/components/schemas/B', description: d}}\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			var want []jsontext.Pointer
			if warned {
				want = []jsontext.Pointer{"/components/schemas/N/not/description", "/components/schemas/V/description"}
			}
			assert.Equal(t, want, openapitest.PointersOf(diags, diag.LaterVersionConstruct))
			typeDef := doc.Types[componentID("V")]
			require.NotNil(t, typeDef)
			assert.Equal(t, "d", typeDef.Common().Docs.Description, "applied in every dialect")
		})
	}
}

// TestOlderDrafts_AnIdentifierBesideARefSetsNoBase pins an identifier beside a
// $ref in each draft ignoring the keywords there, 4, 6 and 7, on the JSON Schema
// test suite's "$ref prevents a sibling $id from changing the base uri": the
// $ref resolves against the base above it, here to `base_foo`, and the
// identifier draws no later version's warning, its info saying it is read for
// nothing. 2019-09 and 2020-12 read it as the $ref's base, here naming `foo`.
func TestOlderDrafts_AnIdentifierBesideARefSetsNoBase(t *testing.T) {
	t.Parallel()
	for draft, c := range map[string]struct{ id, defs, want string }{
		draft04: {"id", "definitions", "base_foo"}, draft06: {"$id", "definitions", "base_foo"},
		draft07: {"$id", "definitions", "base_foo"}, draft2019: {"$id", "$defs", "foo"}, draft2020: {"$id", "$defs", "foo"},
	} {
		t.Run(draft, func(t *testing.T) {
			t.Parallel()
			const base = "'http://localhost:1234/sibling_id/"
			doc, diags := parseFull(t, openapitest.ComponentSpec("    T: {$schema: "+draft+", "+c.id+": "+base+"base/', type: object,\n"+
				"      "+c.defs+": {foo: {"+c.id+": "+base+"foo.json', type: string}, base_foo: {"+c.id+": 'foo.json', type: number}},\n"+
				"      properties: {p: {"+c.id+": "+base+"', $ref: 'foo.json'}}}\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			tm, ok := doc.Types[componentID("T")].(*ir.Model)
			require.True(t, ok)
			property, ok := propertyByWire(tm, "p")
			require.True(t, ok)
			assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/T/"+c.defs+"/"+c.want), property.Type.Target)
			assert.Empty(t, openapitest.PointersOf(diags, diag.LaterVersionConstruct), "the identifier is read as the draft reads it")
			said := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/T/properties/p/"+c.id)
			ignored := c.want == "base_foo"
			assert.Equal(t, ignored, strings.Contains(said, "is read for nothing"), said)
		})
	}
}

// TestOlderDrafts_AnIDNamesAResource pins draft 4's `id`: a resource's base a
// relative $ref resolves against, kept verbatim as `$id` is, and a fragment
// alone declaring a plain name a $ref reads, as draft 7's `$id` does. In
// 2020-12 `id` names nothing, and an `$id` naming a fragment is refused.
func TestOlderDrafts_AnIDNamesAResource(t *testing.T) {
	t.Parallel()
	src := func(draft string) string {
		return openapitest.ComponentSpec("    T: {$schema: " + draft + ", id: 'https://example.com/t', type: object,\n" +
			"      properties: {u: {$ref: 'u'}, leaf: {$ref: '#leaf'}}, definitions: {Leaf: {id: '#leaf', type: string}}}\n" +
			"    U: {$schema: " + draft + ", id: 'https://example.com/u', type: integer}\n")
	}
	doc, diags := parseFull(t, src(draft04))
	openapitest.RequireNoErrorDiags(t, diags)
	tm, ok := doc.Types[componentID("T")].(*ir.Model)
	require.True(t, ok)
	property, ok := propertyByWire(tm, "u")
	require.True(t, ok)
	assert.Equal(t, componentID("U"), property.Type.Target, "u resolves against the id above it")
	leaf, ok := propertyByWire(tm, "leaf")
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/T/definitions/Leaf"), leaf.Type.Target)
	assert.Equal(t, ir.ReasonOutOfScope, unmodeledEntry(t, tm.Unmodeled, "openapi:id").Reason)
	_, diags = parseFull(t, openapitest.ComponentSpec("    W: {$schema: "+draft04+", $id: 'https://example.com/w', type: string}\n"+
		"    V: {$ref: 'https://example.com/w'}\n"))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/W/$id"),
		"is read for nothing", "draft 4 reads no $id")
	assert.True(t, hasErrorRef(diags), "so nothing names W by its $id")

	_, diags = parseFull(t, src(draft2020))
	assert.True(t, hasErrorRef(diags), "2020-12 reads no identifier in id")

	fragment := func(draft, defs string) []ir.Diagnostic {
		_, diags := parseFull(t, openapitest.ComponentSpec("    T: {$schema: "+draft+", type: object,\n"+
			"      properties: {leaf: {$ref: '#leaf'}}, "+defs+": {Leaf: {$id: '#leaf', type: string}}}\n"))
		return diags
	}
	openapitest.RequireNoErrorDiags(t, fragment(draft07, "definitions"))
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/T/$defs/Leaf/$id"},
		openapitest.PointersOf(fragment(draft2020, "$defs"), diag.Validation+"/validation-invalid-format"),
		"draft 7's $id names a fragment alone, which 2020-12's may not")
}

// TestOlderDrafts_AValueNamingNoDialectLeavesItsDocumentsDraft pins a
// `$schema` no absolute URI names, in a document defaulting to draft 4: its
// schema reads draft 4 as though it wrote none, for the identifier the binder
// declares and the tuple it binds as for the lowering, so a $ref naming its
// `id` resolves and an entry of its list of items is bound.
func TestOlderDrafts_AValueNamingNoDialectLeavesItsDocumentsDraft(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, "openapi: 3.1.0\ninfo: {title: T, version: '1'}\njsonSchemaDialect: "+draft04+
		"\npaths: {}\ncomponents:\n  schemas:\n"+
		"    I: {$schema: 'rel/x', id: 'https://example.com/i', type: object}\n"+
		"    R: {$ref: 'https://example.com/i'}\n"+
		"    E: {$schema: 4, type: array, items: [{$ref: '#/components/schemas/S'}], additionalItems: false}\n"+
		"    S: {type: string}\n")
	assert.False(t, hasErrorRef(diags), "R resolves against I's id")
	assert.Equal(t, componentID("I"), useTarget(t, doc, "R"))
	tuple, ok := doc.Types[componentID("E")].(*ir.Tuple)
	require.True(t, ok, "a list of items is a draft 4 tuple")
	require.Len(t, tuple.ElementTypes, 1)
	assert.Equal(t, componentID("S"), tuple.ElementTypes[0].Target)
}

// TestOlderDrafts_AnAliasedNodeIsReadInTheDialectOfEachPosition pins a node an
// alias places under a draft 4 root and under a 2020-12 schema: each position
// reads its own dialect, so the keyword beside its $ref is warned of under the
// draft alone, and its dependencies are validation-only there and unknown at
// the other.
func TestOlderDrafts_AnAliasedNodeIsReadInTheDialectOfEachPosition(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec("    B: {type: string}\n"+
		"    D4:\n      $schema: "+draft04+"\n      type: object\n      properties:\n"+
		"        a: &sib {$ref: '#/components/schemas/B', description: d}\n"+
		"        dep: &dep {type: object, dependencies: {a: [b]}}\n"+
		"    Now:\n      type: object\n      properties: {a: *sib, dep: *dep}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/D4/properties/a/description"},
		openapitest.PointersOf(diags, diag.LaterVersionConstruct))
	reason := func(at string) ir.UnmodeledReason {
		td := doc.Types[ir.TypeID("type/anonymous/components/schemas/"+at)]
		require.NotNil(t, td, at)
		return unmodeledEntry(t, td.Common().Unmodeled, "openapi:dependencies").Reason
	}
	assert.Equal(t, ir.ReasonValidationOnly, reason("D4/properties/dep"))
	assert.Equal(t, ir.ReasonOutOfScope, reason("Now/properties/dep"))
}

// TestOlderDrafts_AnAliasedNodeIsReadInTheDialectOfEachPlaceByEveryReader pins
// a node an alias places under a draft 4 root and a 2020-12 schema, read in
// each place's dialect by the readers that hold the schema and not where it
// is: an allOf entry's `dependencies` folds as validation-only under the
// draft and stays in its entry at the other, a body schema writing `id` is a
// file under the draft alone, and a boolean exclusive bound bounds under the
// draft and is dropped, reported by the rule table's check, at the other. The roots' names, which order
// them, decide only where a shared node's finding is placed.
func TestOlderDrafts_AnAliasedNodeIsReadInTheDialectOfEachPlaceByEveryReader(t *testing.T) {
	t.Parallel()
	body := func(path, at string) string {
		return "  /" + path + ":\n    post:\n      requestBody:\n        content:\n          application/octet-stream:\n" +
			"            schema: {$ref: '#/components/schemas/" + at + "/properties/f'}\n" +
			"      responses: {'204': {description: ok}}\n"
	}
	for _, root := range []string{"D4", "Z4"} {
		t.Run(root, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths:\n"+body("a", root)+body("b", "Now")+
				"components:\n  schemas:\n    B: {type: object, properties: {a: {type: string}}}\n"+
				"    "+root+":\n      $schema: "+draft04+"\n      type: object\n      properties:\n"+
				"        dep: {allOf: [{$ref: '#/components/schemas/B'}, &br {dependencies: {a: [b]}}]}\n"+
				"        f: &f {type: string, id: x}\n"+
				"        lo: &lo {type: number, minimum: 1, exclusiveMinimum: true}\n"+
				"    Now:\n      type: object\n      properties:\n"+
				"        dep: {allOf: [{$ref: '#/components/schemas/B'}, *br]}\n        f: *f\n        lo: *lo\n")
			assertOnlyErrorDiags(t, diags, []string{diag.ExclusiveBoundForm})
			var bounds []string
			for _, diagnostic := range diags {
				if diagnostic.Code == diag.ExclusiveBoundForm {
					bounds = append(bounds, string(diagnostic.Provenance.Pointer)+": "+diagnostic.Message)
				}
			}
			// The shared node is placed at the least place mounting it, and names the
			// place that read it when that is another.
			want := "/components/schemas/" + root + "/properties/lo/exclusiveMinimum: exclusiveMinimum must " +
				"be a number in this schema's dialect; read at /components/schemas/Now/properties/lo/exclusiveMinimum"
			if root > "Now" {
				want = "/components/schemas/Now/properties/lo/exclusiveMinimum: exclusiveMinimum must be a number in this schema's dialect"
			}
			assert.Equal(t, []string{want}, bounds,
				"the rule table's check judges the node once in each place, sound under the draft")
			unmodeled := func(at string) ir.Unmodeled {
				td := doc.Types[ir.TypeID("type/anonymous/components/schemas/"+at+"/properties/dep")]
				require.NotNil(t, td, at)
				return td.Common().Unmodeled
			}
			assert.Equal(t, ir.ReasonValidationOnly, unmodeledEntry(t, unmodeled(root), "openapi:dependencies").Reason)
			assert.Equal(t, ir.ReasonOutOfScope, unmodeledEntry(t, unmodeled("Now"), "openapi:dependencies").Reason,
				"2020-12 defines no dependencies, so it is a keyword no dialect reads")
			assert.NotNil(t, requestContent(t, operationAt(t, doc, "POST", "/a")).File, "draft 4's id is $id")
			assert.Nil(t, requestContent(t, operationAt(t, doc, "POST", "/b")).File, "2020-12 defines no id")
			bound := func(at string) *ir.Constraints {
				model, ok := doc.Types[componentID(at)].(*ir.Model)
				require.True(t, ok, at)
				property, ok := propertyByWire(model, "lo")
				require.True(t, ok, at)
				require.NotNil(t, property.Constraints, at)
				return property.Constraints
			}
			assert.Equal(t, ir.DecimalLiteral("1"), *bound(root).ExclusiveMin)
			assert.Nil(t, bound("Now").ExclusiveMin, "2020-12's exclusive bound is a number")
			assert.Equal(t, ir.DecimalLiteral("1"), *bound("Now").Min)
		})
	}
}

// TestOlderDrafts_AnAnchorTakesItsDraftsGrammar pins an anchor's name, read in
// its schema's dialect: the drafts before 2020-12 admit a colon and no leading
// '_', 2020-12 the reverse, so 2019-09's `$anchor: a:b` and draft 7's
// `$id: '#a:b'` each declare a name a $ref resolves to, where 2020-12's
// `$anchor: a:b` and 2019-09's `$anchor: _x` are refused. A keyword 2020-12
// added that the draft defines none of, draft 7's `$anchor` and 2019-09's
// `$dynamicAnchor`, takes 2020-12's grammar, as it is read as 2020-12 reads it.
func TestOlderDrafts_AnAnchorTakesItsDraftsGrammar(t *testing.T) {
	t.Parallel()
	schema := func(name, draft, defs, decl, anchor string) string {
		head := "    " + name + ":\n"
		if draft != "" {
			head += "      $schema: " + draft + "\n"
		}
		declared := anchor
		if decl == "$id" {
			declared = "#" + anchor
		}
		return head + "      type: object\n      properties: {a: {$ref: '#" + anchor + "'}}\n" +
			"      " + defs + ": {L: {" + decl + ": '" + declared + "', type: string}}\n"
	}
	_, diags := parseFull(t, openapitest.ComponentSpec(schema("A", draft2019, "$defs", "$anchor", "a:b")+
		schema("S", draft07, "definitions", "$id", "e:f")+
		schema("N", "", "$defs", "$anchor", "c:d")+
		schema("U", draft2019, "$defs", "$anchor", "_x")+
		schema("V", draft07, "$defs", "$anchor", "_y")+
		schema("W", draft2019, "$defs", "$dynamicAnchor", "_z")+
		schema("X", draft07, "$defs", "$anchor", "g:h")))
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/N/$defs/L/$anchor", "/components/schemas/U/$defs/L/$anchor",
		"/components/schemas/X/$defs/L/$anchor"}, openapitest.PointersOf(diags, diag.Validation+"/validation-invalid-format"))
	refs := unresolvedRefs(diags)
	unresolved := make([]jsontext.Pointer, 0, len(refs))
	for _, diagnostic := range refs {
		unresolved = append(unresolved, diagnostic.Provenance.Pointer)
	}
	assert.ElementsMatch(t, []jsontext.Pointer{"/components/schemas/N/properties/a", "/components/schemas/U/properties/a",
		"/components/schemas/X/properties/a"}, unresolved)
}

// validationFindings returns the openapi/validation findings of diags, each as
// its severity and its class, keyed by its pointer.
func validationFindings(diags []ir.Diagnostic) map[jsontext.Pointer]string {
	out := map[jsontext.Pointer]string{}
	for _, diagnostic := range diags {
		if class, ok := strings.CutPrefix(diagnostic.Code, diag.Validation+"/"); ok {
			out[diagnostic.Provenance.Pointer] = string(diagnostic.Severity) + " " + class
		}
	}
	return out
}

// TestOlderDrafts_ASchemaIsHeldToItsDialectsRows pins a schema read in JSON
// Schema draft 4 held to that draft's rows by the rule table's check, whether
// its `$schema` names the draft, its document's jsonSchemaDialect does, or a
// resource embedded below another schema names it: a keyword the draft
// constrains otherwise, a schema only the draft places, which no $ref
// reaches, and a keyword only the draft defines are each judged as the draft
// says, and a schema in 2020-12 beside them is not.
func TestOlderDrafts_ASchemaIsHeldToItsDialectsRows(t *testing.T) {
	t.Parallel()
	const issue = "      type: object\n      required: []\n      definitions:\n        Unused: {type: string, minLength: abc}\n"
	want := map[jsontext.Pointer]string{
		"/components/schemas/T/required":                     "error validation-entry-count",
		"/components/schemas/T/definitions/Unused/minLength": "error validation-type-mismatch",
		"/components/schemas/Only/id":                        "warning validation-type-mismatch",
		"/components/schemas/Only/definitions":               "error validation-type-mismatch",
		"/components/schemas/Only/dependencies":              "error validation-type-mismatch",
		"/components/schemas/Bools/properties/a":             "error validation-type-mismatch",
	}
	only := "    Only: {$schema: " + draft04 + ", id: 5, definitions: 5, dependencies: 5}\n"
	bools := "    Bools: {$schema: " + draft04 + ", properties: {a: true}}\n"
	sevens := "    Sevens: {$schema: " + draft07 + ", dependencies: {a: {minLength: abc}}}\n"
	for name, tc := range map[string]struct{ head, t string }{
		"by $schema":           {"", "    T:\n      $schema: " + draft04 + "\n" + issue},
		"by jsonSchemaDialect": {"jsonSchemaDialect: " + draft04 + "\n", "    T:\n" + issue},
		"by an embedded resource": {"", "    Outer:\n      type: object\n      properties:\n        t:\n" +
			"          $id: 'https://example.com/t'\n          $schema: " + draft04 + "\n" +
			strings.ReplaceAll(issue, "      ", "          ")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseFull(t, strings.Replace(openapitest.ComponentSpec(tc.t+only+bools+sevens+
				"    Now: {$schema: "+draft2020+", type: object, required: []}\n"), "paths: {}\n", "paths: {}\n"+tc.head, 1))
			got := validationFindings(diags)
			for at, finding := range want {
				at = jsontext.Pointer(strings.Replace(string(at), "/components/schemas/T/", map[bool]string{
					true: "/components/schemas/Outer/properties/t/", false: "/components/schemas/T/"}[name == "by an embedded resource"], 1))
				assert.Equal(t, finding, got[at], at)
				delete(got, at)
			}
			assert.Equal(t, "error validation-type-mismatch", got["/components/schemas/Sevens/dependencies/a/minLength"])
			delete(got, "/components/schemas/Sevens/dependencies/a/minLength")
			assert.Empty(t, got, "and nothing else: 2020-12 admits an empty required")
		})
	}
}

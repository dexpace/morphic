// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestDistributedUnion_EachVariantCarriesTheRequiresOfItsBody pins that every
// variant model a union is distributed into takes the whole body's required
// list: a declared name is Required on the variant's copy of the property, and
// one nothing declares is in the variant's RequiredProperties. Each variant is a model of
// its own, so a variant that lowered the body's properties but not its
// required list would leave a name required on one reading and not the other.
func TestDistributedUnion_EachVariantCarriesTheRequiresOfItsBody(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    X: {type: object, properties: {x: {type: string}}}
    Y: {type: object, properties: {y: {type: string}}}
    Shape:
      properties: {a: {type: string}}
      required: [a, z]
      oneOf:
        - {$ref: '#/components/schemas/X'}
        - {$ref: '#/components/schemas/Y'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	union, ok := typeByName(doc, "Shape").(*ir.Union)
	require.True(t, ok, "Shape distributes into a union")
	require.Len(t, union.Variants, 2)
	for i, variant := range union.Variants {
		model, ok := doc.Types[variant.Type.Target].(*ir.Model)
		require.True(t, ok, "variant %d is a composed model", i)
		require.Len(t, model.Properties, 1, "variant %d keeps the body's property", i)
		assert.Equal(t, "a", model.Properties[0].WireName)
		assert.True(t, model.Properties[0].Required, "variant %d: a is declared, so it is required on its property", i)
		assert.Equal(t, []string{"z"}, model.RequiredProperties, "variant %d: z is declared nowhere, so it is listed", i)
	}
}

// TestDistributedUnion_VariantCarriesTheBranchNullability pins that a union
// distributed across its branches answers what the plain union over the same
// branches does: the TypeRef naming each synthesized variant model carries the
// branch's Nullable bit, unless the body's own type forbids null.
//
// The two distributed rows differ only in the enclosing `type: object`, because
// the variant is the body conjoined with the branch, so the body's own type
// keyword decides as much as the branch does. Copying the branch's bit
// unconditionally passes the untyped row and fails the typed one.
func TestDistributedUnion_VariantCarriesTheBranchNullability(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    NullableModel:
      type: [object, "null"]
      properties: {a: {type: string}}
    PlainModel:
      type: object
      properties: {b: {type: string}}
    PlainUnion:
      oneOf:
        - {$ref: '#/components/schemas/NullableModel'}
        - {$ref: '#/components/schemas/PlainModel'}
    DistributedUntyped:
      properties: {z: {type: string}}
      oneOf:
        - {$ref: '#/components/schemas/NullableModel'}
        - {$ref: '#/components/schemas/PlainModel'}
    DistributedTyped:
      type: object
      properties: {z: {type: string}}
      oneOf:
        - {$ref: '#/components/schemas/NullableModel'}
        - {$ref: '#/components/schemas/PlainModel'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	nullableOf := func(name string) []bool {
		t.Helper()
		union, isUnion := typeByName(doc, name).(*ir.Union)
		require.True(t, isUnion, "%s is a union", name)
		require.Len(t, union.Variants, 2, "%s keeps one variant per branch", name)
		return []bool{union.Variants[0].Type.Nullable, union.Variants[1].Type.Nullable}
	}

	assert.Equal(t, []bool{true, false}, nullableOf("PlainUnion"),
		"a plain union's variant carries its branch's nullability")
	assert.Equal(t, nullableOf("PlainUnion"), nullableOf("DistributedUntyped"),
		"distributing a body that declares no type does not change what a branch admits")
	assert.Equal(t, []bool{false, false}, nullableOf("DistributedTyped"),
		"a body declaring type: object conjoins with every branch and forbids null")

	// The synthesized variant model still names its branch as a plain conjunct.
	base, isModel := doc.Types[ir.TypeID("type/composed/components/schemas/DistributedUntyped/oneOf/0")].(*ir.Model)
	require.True(t, isModel, "the untyped distribution synthesizes a variant model")
	require.NotNil(t, base.Base)
	assert.False(t, base.Base.Nullable, "the variant model's Base names a conjunct and carries no bit")
}

// TestUnionVariant_IsNamedAsTheNodeItHolds pins GitHub #521: a union variant
// naming a $ref is named as the type it holds, not the pointer's own ordinal
// or keyword. Choice/oneOf/0 targets X's inline first branch and Choice/oneOf/1
// a plain structural position (A's items). The other variants target a branch
// that is itself a $ref, so naming them chases it on to its own target
// (naming.Namer.Through): Choice/oneOf/2 and Z/oneOf/0 take two hops to reach Y's items,
// and Choice/oneOf/3 three, so a hop cap below three fails that row.
func TestUnionVariant_IsNamedAsTheNodeItHolds(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Choice: {oneOf: [{$ref: '#/components/schemas/X/oneOf/0'}, {$ref: '#/components/schemas/A/items'},
                     {$ref: '#/components/schemas/X/oneOf/1'}, {$ref: '#/components/schemas/Z/oneOf/0'}]}
    X: {oneOf: [{type: object, properties: {a: {type: string}}}, {$ref: '#/components/schemas/Y/items'}]}
    Z: {oneOf: [{$ref: '#/components/schemas/X/oneOf/1'}]}
    A: {type: array, items: {type: object, properties: {b: {type: string}}}}
    Y: {type: array, items: {type: object, properties: {y: {type: string}}}}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	choice, ok := typeByName(doc, "Choice").(*ir.Union)
	require.True(t, ok, "Choice should be a union")
	require.Len(t, choice.Variants, 4)
	union, ok := typeByName(doc, "Z").(*ir.Union)
	require.True(t, ok, "Z should be a union")
	require.Len(t, union.Variants, 1)

	got := variantsNamingTheirNodes(t, doc, map[string]ir.Variant{
		"Choice/oneOf/0 (X's own inline branch)": choice.Variants[0],
		"Choice/oneOf/1 (A's items)":             choice.Variants[1],
		"Choice/oneOf/2 (X/oneOf/1, two hops)":   choice.Variants[2],
		"Choice/oneOf/3 (Z/oneOf/0, three hops)": choice.Variants[3],
		"Z/oneOf/0 (X/oneOf/1, two hops)":        union.Variants[0],
	})
	want := map[string]string{
		"Choice/oneOf/0 (X's own inline branch)": "variant_0",
		"Choice/oneOf/1 (A's items)":             "a_item",
		"Choice/oneOf/2 (X/oneOf/1, two hops)":   "y_item",
		"Choice/oneOf/3 (Z/oneOf/0, three hops)": "y_item",
		"Z/oneOf/0 (X/oneOf/1, two hops)":        "y_item",
	}
	assert.Empty(t, cmp.Diff(want, got))
}

// TestUnionVariant_UnderPathsIsNamedAsTheNodeItHolds is the same property for
// variants naming positions under /paths, where the pointer does not spell the
// enclosing hint. A branch is named by its ordinal, a branch holding a $ref
// after its target — through a second branch here, for two hops — and a
// property by its key. A position its response or a parameter names, the body
// itself or a parameter's schema, is named for them (GitHub #729). Each variant
// agrees with the node it holds.
func TestUnionVariant_UnderPathsIsNamedAsTheNodeItHolds(t *testing.T) {
	t.Parallel()
	const body = "#/paths/~1x/get/responses/200/content/application~1json/schema/properties/"
	doc, diags := parseFull(t, `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /x:
    get:
      operationId: getX
      parameters:
        - {name: filterBy, in: query, schema: {type: object, properties: {f: {type: string}}}}
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  held: {$ref: '#/components/schemas/T'}
                  choice:
                    oneOf:
                      - {type: object, properties: {a: {type: string}}}
                      - {$ref: '#/components/schemas/T'}
                      - {$ref: '`+body+`choice/oneOf/1'}
components:
  schemas:
    T: {type: object, properties: {t: {type: string}}}
    Choice:
      oneOf:
        - $ref: '`+body+`choice/oneOf/0'
        - $ref: '`+body+`choice/oneOf/1'
        - $ref: '`+body+`choice/oneOf/2'
        - $ref: '`+body+`held'
        - $ref: '#/paths/~1x/get/responses/200/content/application~1json/schema'
        - $ref: '#/paths/~1x/get/parameters/0/schema'
`)
	openapitest.RequireNoErrorDiags(t, diags)

	choice, ok := typeByName(doc, "Choice").(*ir.Union)
	require.True(t, ok, "Choice should be a union")
	require.Len(t, choice.Variants, 6)

	got := variantsNamingTheirNodes(t, doc, map[string]ir.Variant{
		"an inline branch":               choice.Variants[0],
		"a branch holding a $ref":        choice.Variants[1],
		"a branch holding a $ref to one": choice.Variants[2],
		"a property holding a $ref":      choice.Variants[3],
		"the response's body":            choice.Variants[4],
		"a parameter's schema":           choice.Variants[5],
	})
	want := map[string]string{
		"an inline branch":               "variant_0",
		"a branch holding a $ref":        "t",
		"a branch holding a $ref to one": "t",
		"a property holding a $ref":      "held",
		"the response's body":            "response",
		"a parameter's schema":           "filter_by",
	}
	assert.Empty(t, cmp.Diff(want, got))
}

// TestUnionVariant_AWholeDocumentIsNamedForIt is the same property for a
// branch whose $ref names another document whole: the document's root, which
// no owner holds, is named for the document, so the variant and the node it
// holds are both named after the file, as is a wrapped branch's variant
// (GitHub #1018). A position inside the document keeps its own name.
func TestUnionVariant_AWholeDocumentIsNamedForIt(t *testing.T) {
	t.Parallel()
	doc, diags, _ := compileBeside(t, map[string]string{
		"Cat.yaml": "type: object\nproperties:\n  toy: {type: object, properties: {name: {type: string}}}\n",
	}, `openapi: 3.0.3
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    Pet:
      oneOf:
        - $ref: './Cat.yaml'
        - {allOf: [{$ref: './Cat.yaml'}], description: a cat}
        - $ref: './Cat.yaml#/properties/toy'
`)
	openapitest.RequireNoErrorDiags(t, diags)

	pet, ok := typeByName(doc, "Pet").(*ir.Union)
	require.True(t, ok, "Pet should be a union")
	require.Len(t, pet.Variants, 3)
	got := variantsNamingTheirNodes(t, doc, map[string]ir.Variant{
		"the document":     pet.Variants[0],
		"a position in it": pet.Variants[2],
	})
	assert.Empty(t, cmp.Diff(map[string]string{"the document": "cat_yaml", "a position in it": "toy"}, got))
	assert.Equal(t, "cat_yaml", pet.Variants[1].Name.Hint, "the wrapped branch is named for its $ref")
}

// TestOneOfAnyOf_NullOnlyLowersAsNullAlone covers a oneOf/anyOf whose every
// branch admits null alone, in any spelling. No branch is a variant, so a Union
// would have none, the empty value space irverify's ir/union-no-variants
// rejects (GitHub #416). The set admits what a schema of null alone admits, so
// it lowers to the node `{type: "null"}` does, an Enum with no member, behind a
// nullable reference, the combinator kept verbatim on it
// (docs/compilers/openapi.md#union-null-only).
func TestOneOfAnyOf_NullOnlyLowersAsNullAlone(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    AnyOfNull:
      anyOf: [{type: "null"}]
    OneOfNull:
      oneOf: [{type: "null"}]
    AnyOfTwoNull:
      anyOf: [{type: "null"}, {type: "null"}]
    OtherSpellings:
      oneOf: [{enum: [null]}, {const: null}]
    Nil: {type: "null"}
    Holder:
      type: object
      properties:
        anyOfNull: {$ref: '#/components/schemas/AnyOfNull'}
        nil: {$ref: '#/components/schemas/Nil'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	for _, testCase := range []struct{ name, key string }{
		{"AnyOfNull", "openapi:anyOf"},
		{"OneOfNull", "openapi:oneOf"},
		{"AnyOfTwoNull", "openapi:anyOf"},
		{"OtherSpellings", "openapi:oneOf"},
		{"Nil", ""},
	} {
		enum, ok := doc.Types[componentID(testCase.name)].(*ir.Enum)
		require.True(t, ok, "%s lowers to an Enum, the node a schema of null alone lowers to, got %T",
			testCase.name, doc.Types[componentID(testCase.name)])
		assert.Empty(t, enum.Members, "%s holds no value but the null its references admit", testCase.name)
		assert.True(t, enum.Closed)
		assert.Equal(t, ir.PrimitiveAny, enum.ValueType)
		if testCase.key == "" {
			assert.Empty(t, enum.Unmodeled, "%s keeps nothing", testCase.name)
			continue
		}
		entry, ok := enum.Unmodeled[testCase.key]
		require.True(t, ok, "%s: the union is kept verbatim on the node", testCase.name)
		assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	}
	for _, wire := range []string{"anyOfNull", "nil"} {
		assert.True(t, propertyOf(t, doc, "Holder", wire).Type.Nullable, "%s admits the null", wire)
	}
	for id, def := range doc.Types {
		_, isUnion := def.(*ir.Union)
		assert.False(t, isUnion, "a null-only branch set must not produce a union node: %s", id)
	}
}

func TestUnion_VariantHints(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    U:
      oneOf:
        - {$ref: '#/components/schemas/Named', description: sibling}
        - {type: string}
    Named: {type: object, properties: {a: {type: string}}}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	union := typeByName(doc, "U").(*ir.Union)
	require.Len(t, union.Variants, 2)
	hints := []string{union.Variants[0].Name.Hint, union.Variants[1].Name.Hint}
	assert.Contains(t, hints, "named", "ref-with-siblings hint from target name")
	assert.Contains(t, hints, "variant_1", "inline branch positional hint")
}

// TestUnion_ADecoratedBranchIsHintedAsItsRef pins GitHub #1018. OpenAPI 3.0
// cannot write keywords beside a $ref, so a document annotates a union branch by
// wrapping it, and the wrapped branch names its variant for the $ref as 3.1's
// `{$ref: X, description: …}` does, as does one narrowing the $ref by a value
// set or a bound (GitHub #2000). A branch declaring a member, or using two
// targets, is a type of its own and keeps the positional hint. Each row also
// holds the branch's own node to the hint an outside $ref to the branch
// derives, its position's.
func TestUnion_ADecoratedBranchIsHintedAsItsRef(t *testing.T) {
	t.Parallel()
	const pet = "'#/components/schemas/Pet'"
	for _, testCase := range []struct {
		name         string
		version      string // 3.0.3 unless the row is a 3.1 spelling
		keyword      string // oneOf unless the row is an anyOf
		branch       string // the second branch, beside a plain $ref to User
		extra        string // components the branch needs beyond User and Pet
		bare         string // a third branch, the same $ref written bare, which want is then not read for
		want         string // the second variant's hint
		wantNode     string // the second branch's own node's hint; variant_1 unless set
		wantNullable bool
		wantDangling bool // the branch holds a $ref that names nothing
	}{
		{
			name:   "a description beside the wrapped ref",
			branch: "{allOf: [{$ref: " + pet + "}], description: a pet}",
			want:   "pet",
		},
		{
			name:   "the ref wrapped twice, which flattens as it lowers",
			branch: "{allOf: [{allOf: [{$ref: " + pet + "}]}], description: a pet}",
			want:   "pet",
		},
		{
			name:    "3.1 writes the description beside the ref itself",
			version: "3.1.0",
			branch:  "{$ref: " + pet + ", description: a pet}",
			want:    "pet",
		},
		{
			name:   "a type beside the wrapped ref",
			branch: "{allOf: [{$ref: " + pet + "}], type: object, description: a pet}",
			want:   "pet",
		},
		{
			name:         "nullable beside the wrapped ref",
			branch:       "{allOf: [{$ref: " + pet + "}], nullable: true}",
			want:         "pet",
			wantNullable: true,
		},
		{
			name:    "a sibling on the wrapped ref itself",
			version: "3.1.0",
			branch:  "{allOf: [{$ref: " + pet + ", description: x}], description: y}",
			want:    "pet",
		},
		{
			name:   "an enum beside the wrapped ref, narrowing it",
			branch: "{enum: [a], allOf: [{$ref: '#/components/schemas/Mode'}]}",
			extra:  "    Mode: {type: string, enum: [a, b]}\n",
			want:   "mode",
		},
		{
			name:   "the same enum in a branch beside the ref",
			branch: "{allOf: [{$ref: '#/components/schemas/Mode'}, {enum: [a]}]}",
			extra:  "    Mode: {type: string, enum: [a, b]}\n",
			want:   "mode",
		},
		{
			name:   "an empty schema before the wrapped ref",
			branch: "{allOf: [{}, {$ref: " + pet + "}], description: d}",
			want:   "pet",
		},
		{
			name:    "under anyOf",
			keyword: "anyOf",
			branch:  "{allOf: [{$ref: " + pet + "}], description: a pet}",
			want:    "pet",
		},
		{
			name:   "a ref to a position inside another schema",
			branch: "{allOf: [{$ref: '#/components/schemas/Holder/properties/inner'}], description: d}",
			extra:  "    Holder: {type: object, properties: {inner: {type: object, properties: {x: {type: string}}}}}\n",
			bare:   "{$ref: '#/components/schemas/Holder/properties/inner'}",
		},
		{
			name:   "a ref to a schema whose name is empty",
			branch: "{allOf: [{$ref: '#/components/schemas/'}], description: d}",
			extra:  "    '': {type: object, properties: {x: {type: string}}}\n",
			want:   "variant_1",
		},
		{
			name:    "a ref with an allOf of another written beside it, a use of two",
			version: "3.1.0",
			branch:  "{$ref: '#/components/schemas/User', allOf: [{$ref: " + pet + "}]}",
			want:    "variant_1",
		},
		{
			name:   "a property beside the wrapped ref",
			branch: "{allOf: [{$ref: " + pet + "}], properties: {extra: {type: string}}}",
			want:   "variant_1",
		},
		{
			name:   "a constraint beside the wrapped ref, which declares no member",
			branch: "{allOf: [{$ref: " + pet + "}], minProperties: 1}",
			want:   "pet",
		},
		{
			name:   "a required name beside the wrapped ref",
			branch: "{allOf: [{$ref: " + pet + "}], required: [name]}",
			want:   "variant_1",
		},
		{
			name:   "two refs in the allOf",
			branch: "{allOf: [{$ref: '#/components/schemas/User'}, {$ref: " + pet + "}], description: both}",
			want:   "variant_1",
		},
		{
			name:         "a wrapped ref that names nothing, named as the bare $ref is",
			branch:       "{allOf: [{$ref: '#/components/schemas/Ghost'}], description: a ghost}",
			want:         "ghost",
			wantDangling: true,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			version, keyword := "3.0.3", "oneOf"
			if testCase.version != "" {
				version = testCase.version
			}
			if testCase.keyword != "" {
				keyword = testCase.keyword
			}
			spec := `    User: {type: object, properties: {id: {type: string}}}
    Pet: {type: object, properties: {name: {type: string}}}
` + testCase.extra + "    U:\n      " + keyword + ":\n        - {$ref: '#/components/schemas/User'}\n        - " + testCase.branch + "\n"
			wantVariants := 2
			if testCase.bare != "" {
				spec += "        - " + testCase.bare + "\n"
				wantVariants = 3
			}
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer(version, spec))
			if testCase.wantDangling {
				assert.True(t, openapitest.HasDiagAt(diags, diag.UnresolvedRef, ir.SeverityError),
					"the dangling ref is reported: %+v", diags)
			} else {
				openapitest.RequireNoErrorDiags(t, diags)
			}

			union, ok := typeByName(doc, "U").(*ir.Union)
			require.True(t, ok, "U should be a union")
			require.Len(t, union.Variants, wantVariants)
			assert.Equal(t, "user", union.Variants[0].Name.Hint, "a bare $ref names its variant for its target")
			if testCase.bare != "" {
				assert.Equal(t, union.Variants[2].Name.Hint, union.Variants[1].Name.Hint,
					"the wrapped ref is named as the same ref written bare")
				assert.NotEqual(t, "variant_1", union.Variants[1].Name.Hint, "and as what it names, not where it sits")
			} else {
				assert.Equal(t, testCase.want, union.Variants[1].Name.Hint)
			}
			assert.Equal(t, testCase.wantNullable, union.Variants[1].Type.Nullable)

			nodeID := ir.TypeID("type/anonymous/components/schemas/U/" + keyword + "/1")
			assert.Equal(t, nodeID, union.Variants[1].Type.Target, "the variant holds the branch's own node")
			node, ok := doc.Types[nodeID]
			require.True(t, ok, "the branch lowers to a node of its own")
			wantNode := testCase.wantNode
			if wantNode == "" {
				wantNode = "variant_1"
			}
			assert.Equal(t, wantNode, node.Common().Name.Hint)
		})
	}
}

// TestUnion_ADecoratedBranchIsHintedTheSameInEitherOrder pins that naming a
// variant for its wrapped $ref (GitHub #1018) leaves the branch's own node
// alone. A $ref elsewhere to the branch hoists that node from its pointer, so a
// node hinted for the variant would read one way when the union lowers first and
// another when the $ref does. Declared before the union and after it, the
// variant, the union and the node must agree.
func TestUnion_ADecoratedBranchIsHintedTheSameInEitherOrder(t *testing.T) {
	t.Parallel()
	const members = `    User: {type: object, properties: {id: {type: string}}}
    Pet: {type: object, properties: {name: {type: string}}}
`
	const host = `    U:
      oneOf:
        - {$ref: '#/components/schemas/User'}
        - {allOf: [{$ref: '#/components/schemas/Pet'}], description: a pet}
`
	const outsider = "    Outside: {$ref: '#/components/schemas/U/oneOf/1'}\n"
	first, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", members+outsider+host))
	openapitest.RequireNoErrorDiags(t, diags)
	last, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", members+host+outsider))
	openapitest.RequireNoErrorDiags(t, diags)

	branch := ir.TypeID("type/anonymous/components/schemas/U/oneOf/1")
	for _, doc := range []*ir.Document{first, last} {
		union, ok := typeByName(doc, "U").(*ir.Union)
		require.True(t, ok, "U should be a union")
		require.Len(t, union.Variants, 2)
		assert.Equal(t, "pet", union.Variants[1].Name.Hint)
		require.Equal(t, branch, union.Variants[1].Type.Target)
		node, ok := doc.Types[branch]
		require.True(t, ok, "the branch lowers to a node of its own")
		assert.Equal(t, "variant_1", node.Common().Name.Hint)
	}
	assert.Empty(t, cmp.Diff(first.Types[componentID("U")], last.Types[componentID("U")]), "the union")
	assert.Empty(t, cmp.Diff(first.Types[branch], last.Types[branch]), "the branch's node")
}

// TestNullCollapse_BranchHintIsOrderIndependent is
// TestComposition_BranchAliasIsOrderIndependent's rule at the site the collapse
// takes instead. The
// collapse lowers the surviving branch at the branch pointer but used to hand it
// the *enclosing* schema's hint, while an outside $ref naming that same pointer
// derived variant_<index> from the pointer — so whichever lowering arrived
// first decided the name and the two declaration orders produced two different
// documents, with no diagnostic on either side (GitHub #281).
//
// The single-order assertion is written against the order that was wrong: with S
// declared first the collapse reaches the pointer first, which is where the
// enclosing schema's hint used to land.
func TestNullCollapse_BranchHintIsOrderIndependent(t *testing.T) {
	t.Parallel()
	first, diags := parseFull(t, nullCollapseSpec(true))
	openapitest.RequireNoErrorDiags(t, diags)
	last, diags := parseFull(t, nullCollapseSpec(false))
	openapitest.RequireNoErrorDiags(t, diags)

	branch := ir.TypeID("type/anonymous/components/schemas/S/oneOf/0")
	require.Contains(t, first.Types, branch, "the surviving branch owns a node of its own")
	assert.Equal(t, "variant_0", first.Types[branch].Common().Name.Hint,
		"the branch takes the hint its composition gives it, not the enclosing schema's")
	assert.Empty(t, cmp.Diff(first.Types, last.Types),
		"declaring the collapse before or after the outside $ref must not change the registry")
	assert.Empty(t, cmp.Diff(first, last, orderInvariantIR()...), "nor the rest of the document")
}

func TestLower_ConstraintOnlyUnionIsValidationOnly(t *testing.T) {
	t.Parallel()
	// The "exactly one of" idiom co-declares object structure with a oneOf whose
	// branches only narrow which properties are required. That is validation
	// logic, not shape — dependentRequired's sibling — so the structural body
	// survives and the union is preserved under ReasonValidationOnly, the reason
	// a validation emitter selects on
	// (docs/ir/boundaries.md#validation-only-constructs). The members it
	// requires are declared, so the closure refuses neither.
	spec := openapitest.ComponentSpec(`    Thing:
      type: object
      additionalProperties: false
      required: [common]
      properties:
        common: {type: string}
        a: {type: string}
        b: {type: string}
      oneOf:
        - {required: [a]}
        - {required: [b]}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	model, ok := doc.Types[componentID("Thing")].(*ir.Model)
	require.True(t, ok, "structural body lowers to a Model, not a bare Union")
	require.Len(t, model.Properties, 3)
	assert.Equal(t, "common", model.Properties[0].Name.Source)
	assert.True(t, model.Properties[0].Required)
	assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode)
	raw, ok := model.Unmodeled["openapi:oneOf"]
	require.True(t, ok, "the union is kept verbatim under Unmodeled")
	assert.Contains(t, string(raw.Value), "required")
	assert.Equal(t, ir.ReasonValidationOnly, raw.Reason,
		"constraint-only branches narrow the body without reshaping it (docs/compilers/openapi.md#union-beside-structure)")
	assert.Equal(t, jsontext.Pointer("/components/schemas/Thing/oneOf"), raw.Provenance.Pointer)
	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.ValidationOnlyKeyword, ir.SeverityInfo),
		"the union is reported with the validation-only keyword family; got %+v", diags)
}

func TestLower_BooleanUnionBranchDeclaresNoShape(t *testing.T) {
	t.Parallel()
	// A JSON Schema boolean branch is a whole schema: `true` accepts anything,
	// `false` accepts nothing. Neither states a data shape, so a union built
	// only from them narrows the co-declared body without reshaping it, exactly
	// as a constraint-only branch does, and takes the same validation-only
	// lowering. The branch carries no schema object at all, which is what
	// separates it from a branch that declares nothing structural.
	spec := openapitest.ComponentSpec(`    Flag:
      type: object
      required: [common]
      properties:
        common: {type: string}
      oneOf:
        - true
        - false
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	model, ok := doc.Types[componentID("Flag")].(*ir.Model)
	require.True(t, ok, "the structural body survives as a Model")
	require.Len(t, model.Properties, 1)
	assert.Equal(t, "common", model.Properties[0].Name.Source)

	raw, ok := model.Unmodeled["openapi:oneOf"]
	require.True(t, ok, "the union is kept verbatim under Unmodeled")
	assert.Equal(t, ir.ReasonValidationOnly, raw.Reason,
		"boolean branches declare no shape, so the union is validation-only (docs/compilers/openapi.md#union-beside-structure)")
	assert.Equal(t, jsontext.Pointer("/components/schemas/Flag/oneOf"), raw.Provenance.Pointer)
}

// TestLower_AllOfWithOneOfKeepsBoth pins an allOf composing an object beside a
// oneOf none of whose branches can be an object: no instance satisfies the two
// together, so no union is distributed into models no value fills. The
// composition remains, the oneOf is kept beside it, and the schema draws the
// one warning of conjuncts sharing no value, which says so, and no info.
func TestLower_AllOfWithOneOfKeepsBoth(t *testing.T) {
	t.Parallel()
	for _, branches := range []string{"[{type: string}, {type: integer}]", "[{type: array, items: {type: string}}]"} {
		spec := openapitest.ComponentSpec(`    Base:
      type: object
      properties:
        id: {type: string}
    Combo:
      allOf:
        - {$ref: "#/components/schemas/Base"}
      oneOf: ` + branches + "\n")
		doc, diags := schema.LowerSpec(t, spec)
		openapitest.RequireNoErrorDiags(t, diags)
		model, ok := doc.Types[componentID("Combo")].(*ir.Model)
		require.True(t, ok, "%s: got %T", branches, doc.Types[componentID("Combo")])
		require.NotNil(t, model.Base, branches)
		assert.Equal(t, componentID("Base"), model.Base.Target, branches)
		assert.Equal(t, []string{"openapi:oneOf"}, unmodeledKeys(model.Unmodeled), branches)
		assert.Equal(t, ir.ReasonDegradedLowering, model.Unmodeled["openapi:oneOf"].Reason, branches)
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning,
			"/components/schemas/Combo"), `; lowered as a node of kind "model", its oneOf kept verbatim under Unmodeled — `, branches)
		assert.Empty(t, diagsAtPointer(diags, diag.DegradedConstruct, "/components/schemas/Combo"), branches)
	}
}

func TestLower_MultiTypeUnion(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    MT:
      type: [object, array, string]
      properties: {x: {type: string}}
      items: {type: integer}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "MT").(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 3)
	assert.True(t, union.Exclusive)
}

// TestLower_ATypeArrayIsExclusiveOnlyOverDisjointTypes holds a type array's union
// to what the array admits (GitHub #868). Every integer is a number, so a list
// naming both is inclusive, in either order and whatever else it names; with a
// width both variants are one primitive, which an exclusive reading would refuse
// outright.
func TestLower_ATypeArrayIsExclusiveOnlyOverDisjointTypes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		schema string
		want   bool
	}{
		{"integer and number", `{type: [integer, number]}`, false},
		{"number and integer", `{type: [number, integer]}`, false},
		{"with a width", `{type: [integer, number], format: int32}`, false},
		{"with null", `{type: [integer, number, "null"]}`, false},
		{"with a third type", `{type: [integer, string, number]}`, false},
		{"integer alone among the numbers", `{type: [integer, string]}`, true},
		{"number alone among the numbers", `{type: [number, string]}`, true},
		{"no number at all", `{type: [object, array, string, boolean]}`, true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    U: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			union, ok := typeByName(doc, "U").(*ir.Union)
			require.True(t, ok)
			assert.Equal(t, testCase.want, union.Exclusive)
		})
	}
}

// TestLower_ATypeListedTwiceIsNotExclusive covers the other way two listed types
// overlap: such a list is invalid, yet its two variants admit one value alike, so
// an exclusive reading would refuse every string.
func TestLower_ATypeListedTwiceIsNotExclusive(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    U: {type: [string, integer, string]}\n"))
	openapitest.AssertHasCode(t, diags, "openapi/validation/validation-duplicate-key", ir.SeverityError)
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 3)
	assert.False(t, union.Exclusive)
}

// TestLower_ATypeArrayKeepsItsDiscriminatorOnTheUnion pins that a type array's
// object variant holds no discriminator (GitHub #853): no type can be its
// subtype, so the discriminator is kept unread on the union, whatever it
// routes to; beside a union of an object and a string, the type list
// distributes by kind and the discriminator routes that Union. A subtype keeps
// the tag the discriminator gives it, and composes the union's object variant
// as its Base: the union admits a string, which no model composes.
func TestLower_ATypeArrayKeepsItsDiscriminatorOnTheUnion(t *testing.T) {
	t.Parallel()
	const pet, holder = "/components/schemas/Pet", "/components/schemas/Holder/properties/pet"
	multi := func(discriminator, rest string) string {
		return "    Pet:\n      type: [object, string]\n      properties: {kind: {type: string}}\n" +
			"      discriminator: " + discriminator + "\n" + rest
	}
	const mapped = "{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}"
	cases := []struct {
		name, version, schema, rest, want string
		at                                jsontext.Pointer
		union                             ir.TypeID
		variant                           ir.TypeKind
		tags                              map[string]string
	}{
		{"mapped", "3.1.0", multi(mapped, ""), subtypes, `"mapping"`, pet, componentID("Pet"), ir.KindModel,
			map[string]string{"Cat": "cat", "Dog": "Dog"}},
		{"named by its subtypes", "3.1.0", multi("{propertyName: kind}", ""), subtypes, `"kind"`, pet, componentID("Pet"),
			ir.KindModel, map[string]string{"Cat": "Cat", "Dog": "Dog"}},
		{"default", "3.2.0", multi("{propertyName: kind, defaultMapping: '#/components/schemas/Cat'}", ""), subtypes,
			`"defaultMapping"`, pet, componentID("Pet"), ir.KindModel, map[string]string{"Cat": "Cat"}},
		{"no route", "3.1.0", multi("{propertyName: kind}", ""), "", `"kind"`, pet, componentID("Pet"), ir.KindModel, nil},
		{"a map", "3.1.0", "    Pet:\n      type: [object, string]\n      additionalProperties: {type: string}\n" +
			"      discriminator: " + mapped + "\n", subtypes, `"mapping"`, pet, componentID("Pet"), ir.KindMap,
			map[string]string{"Cat": "cat"}},
		{"beside a union, mapped", "3.1.0", multi(mapped, petBranches), cat + dog, `"mapping"`, pet, componentID("Pet"),
			ir.KindModel, nil},
		{"beside a union, no route", "3.1.0", multi("{propertyName: kind}",
			"      oneOf: [{type: object, properties: {kind: {type: string}}}, {type: string}]\n"), "", `"kind"`, pet,
			componentID("Pet"), ir.KindModel, nil},
		{"a property", "3.1.0", "    Holder:\n      type: object\n      properties:\n        pet:\n" +
			"          type: [object, string]\n          properties: {kind: {type: string}}\n" +
			"          discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}\n",
			"    Cat: {allOf: [{$ref: '#/components/schemas/Holder/properties/pet'}], type: object}\n", `"mapping"`,
			holder, "type/anonymous" + holder, ir.KindModel, map[string]string{"Cat": "cat"}},
	}
	// The union routing nothing holds a nil Mapping beside two inline variants
	// with no name to be routed by, which validation notes, one each.
	told := map[string][]string{"beside a union, no route": {"pass/discriminator-unmapped-variant", "pass/discriminator-unmapped-variant"}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, doc := range discriminatedOrdersTold(t, c.version, c.schema, c.rest, told[c.name]) {
				if strings.HasPrefix(c.name, "beside a union") {
					// The type list beside a union of an object and a string
					// distributes by kind, and the discriminator routes that Union.
					union, ok := doc.Types[c.union].(*ir.Union)
					require.True(t, ok, "the body distributes by kind; got %T", doc.Types[c.union])
					require.NotNil(t, union.Discriminator)
					assert.Equal(t, "kind", union.Discriminator.PropertyName)
					assert.NotContains(t, union.Unmodeled, "openapi:discriminator")
					continue
				}
				assertKeptOnTheUnion(t, doc, c.union, c.at, c.want, c.variant)
				for name, tag := range c.tags {
					sub, ok := typeByName(doc, name).(*ir.Model)
					require.True(t, ok, "%s is a model", name)
					require.NotNil(t, sub.Base, name)
					assert.Equal(t, ir.TypeID("type/anonymous"+string(c.at)+"/type/0"), sub.Base.Target,
						"%s composes the union's object variant", name)
					assert.Equal(t, c.variant, doc.Types[sub.Base.Target].Kind(), name)
					assert.Equal(t, tag, sub.DiscriminatorValue, name)
				}
			}
		})
	}
}

// TestLower_ATypeArrayResolvesItsDiscriminatorRoutes pins that a type array
// resolves its discriminator's routes though its union keeps the
// discriminator verbatim, as every node keeping one does: a position only a
// mapping names is lowered, in either order, and a target naming nothing is
// reported once, at its entry, whether the array admits an object or not.
func TestLower_ATypeArrayResolvesItsDiscriminatorRoutes(t *testing.T) {
	t.Parallel()
	const reached = "    Pet:\n      type: [object, string]\n      properties: {kind: {type: string}}\n" +
		"      $defs: {Sub: {type: object, properties: {s: {type: string}}}}\n" +
		"      discriminator: {propertyName: kind, mapping: {sub: '#/components/schemas/Pet/$defs/Sub'}}\n"
	for _, doc := range discriminatedOrders(t, "3.1.0", reached, cat) {
		_, ok := doc.Types["type/anonymous/components/schemas/Pet/$defs/Sub"].(*ir.Model)
		assert.True(t, ok, "the position only the mapping names is lowered")
	}

	const dangling = "{propertyName: kind, mapping: {a: '#/components/schemas/Nope'}}"
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.2.0",
		"    Obj: {type: [object, string], properties: {kind: {type: string}}, discriminator: "+dangling+"}\n"+
			"    Def: {type: [object, string], properties: {kind: {type: string}}, "+
			"discriminator: {propertyName: kind, defaultMapping: '#/components/schemas/Nope'}}\n"+
			"    NoObj: {type: [string, integer], discriminator: "+dangling+"}\n"))
	var at []jsontext.Pointer
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.UnresolvedRef {
			at = append(at, diagnostic.Provenance.Pointer)
		}
	}
	assert.ElementsMatch(t, []jsontext.Pointer{
		"/components/schemas/Obj/discriminator/mapping/a", "/components/schemas/Def/discriminator/defaultMapping",
		"/components/schemas/NoObj/discriminator/mapping/a",
	}, at)
}

// assertKeptOnTheUnion requires the union at id, lowered from the type array
// at pointer, to keep its discriminator whole, holding want, and reported once
// as unread, and its object variant, of kind variant, to hold none.
func assertKeptOnTheUnion(t *testing.T, doc *ir.Document, id ir.TypeID, pointer jsontext.Pointer, want string, variant ir.TypeKind) {
	t.Helper()
	union, ok := doc.Types[id].(*ir.Union)
	require.True(t, ok, "a type array lowers to a union; got %T", doc.Types[id])
	entry, ok := union.Unmodeled["openapi:discriminator"]
	require.True(t, ok, "the union keeps the discriminator")
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.Equal(t, pointer+"/discriminator", entry.Provenance.Pointer)
	assert.Contains(t, string(entry.Value), `"propertyName":"kind"`, "the whole object is kept")
	assert.Contains(t, string(entry.Value), want)

	node := doc.Types[ir.TypeID("type/anonymous"+string(pointer)+"/type/0")]
	require.False(t, ir.IsNilTypeDef(node), "the object variant is interned")
	assert.Equal(t, variant, node.Kind())
	if model, isModel := node.(*ir.Model); isModel {
		assert.Nil(t, model.Discriminator, "the object variant holds none")
	}
	assert.NotContains(t, node.Common().Unmodeled, "openapi:discriminator", "nor keeps it")
	reports := unreadReports(doc.Diagnostics, pointer)
	require.Len(t, reports, 1, "the keeping of unread keywords reports it once")
	assert.Contains(t, reports[0], "discriminator")
}

func TestLower_UnionWithStructuralSiblingVariants(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    A:
      type: object
      properties: {x: {type: string}}
      required: [x]
      additionalProperties: {type: integer}
      oneOf: [{type: object, properties: {s: {type: string}}}, {type: integer}]
    B:
      patternProperties: {'^x-': {type: string}}
      anyOf: [{type: string}, {type: integer}]
    C:
      const: fixed
      oneOf: [{type: string}, {type: integer}]
    D:
      type: string
      oneOf: [{$ref: '#/components/schemas/A'}, {type: integer}]
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	// A's body is a model, so its union is distributed across it, a branch
	// admitting an object among them; B's and D's is none, so each keeps its
	// union verbatim. C's const satisfies its union, which then says nothing.
	assert.Equal(t, readDistributed, unionReading(doc, "A"))
	literal, isLiteral := typeByName(doc, "C").(*ir.Literal)
	require.True(t, isLiteral, "C is its const")
	assert.NotContains(t, literal.Unmodeled, "openapi:oneOf", "C keeps no union")
	for _, name := range []string{"B", "D"} {
		typeDef := typeByName(doc, name)
		require.NotNil(t, typeDef, "type %s present", name)
		typeCommon := typeDef.Common()
		_, hasOneOf := typeCommon.Unmodeled["openapi:oneOf"]
		_, hasAnyOf := typeCommon.Unmodeled["openapi:anyOf"]
		assert.True(t, hasOneOf || hasAnyOf, "union preserved for %s", name)
	}
}

func TestSchema_UnionSiblingsAdditionalAndRequired(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    A:
      additionalProperties: {type: string}
      oneOf: [{type: string}, {type: integer}]
    B:
      required: [x]
      oneOf: [{type: string}, {type: integer}]
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"A", "B"} {
		_, ok := typeByName(doc, name).Common().Unmodeled["openapi:oneOf"]
		assert.True(t, ok, "%s preserves its union", name)
	}
}

func TestSchema_OneOfWithBoolBranch(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    U:
      anyOf:
        - {type: string}
        - true
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok)
	assert.Len(t, union.Variants, 2, "the boolean branch is a variant, not a null strip")
}

// TestUnionSiblings_KeptSiblingsDropAnExtensionNoJSONHolds pins the
// union-sibling site: a structural body beside a oneOf, each writing an
// extension that converts to no JSON. What is kept is kept and reported as
// without the extensions, each alone dropped with its own warning where it is
// written, and a valid document draws no error.
func TestUnionSiblings_KeptSiblingsDropAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	requireKeptWithoutExtension(t, schema.LowerSpec, openapitest.ComponentSpec(`    S:
      items: {type: string`+unconvertibleExtension+`}
      oneOf: [{type: string`+unconvertibleExtension+`}, {type: integer}]
`), unconvertibleExtension, "/components/schemas/S/items", "/components/schemas/S/oneOf/0")
}

// TestNullOnlyUnion_ReportsWhatItKeepsUnreadAsABareNullSchemaDoes pins that a
// null-only branch set, which lowers as a bare `{type: null}` schema does,
// names what a keyword it cannot hold sits beside in the same words: the node
// the position lowered to, not the alias holding the keyword.
func TestNullOnlyUnion_ReportsWhatItKeepsUnreadAsABareNullSchemaDoes(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpec(
		"    NullOnly: {oneOf: [{type: 'null'}], format: uuid}\n    NullTyped: {type: 'null', format: uuid}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	unreadOf := func(name string) string {
		i := slices.IndexFunc(diags, func(diagnostic ir.Diagnostic) bool {
			return string(diagnostic.Provenance.Pointer) == "/components/schemas/"+name && strings.Contains(diagnostic.Message, "which has no home for")
		})
		require.GreaterOrEqual(t, i, 0, "%s reports what it kept", name)
		return diags[i].Message
	}
	assert.Equal(t, unreadOf("NullTyped"), unreadOf("NullOnly"))
}

// variantsNamingTheirNodes asserts that each labeled variant is named as the
// node its Type.Target holds, and returns the variants' hints by label.
func variantsNamingTheirNodes(t *testing.T, doc *ir.Document, labeled map[string]ir.Variant) map[string]string {
	t.Helper()
	got := make(map[string]string, len(labeled))
	for label, variant := range labeled {
		target, ok := doc.Types[variant.Type.Target]
		require.True(t, ok, "%s: variant target %s is interned", label, variant.Type.Target)
		assert.Equal(t, variant.Name.Hint, target.Common().Name.Hint,
			"%s: the variant must be named as the node its Type.Target holds", label)
		got[label] = variant.Name.Hint
	}
	return got
}

// nullCollapseSpec writes the ordinary single-combinator `{X, null}` collapse
// with an outside component naming its surviving branch's pointer. The branch
// declares a description on purpose: a bare `{type: string}` branch resolves to
// the shared primitive and owns no node, so nothing would compete for the
// pointer and no hint would ever have to agree with another. hostFirst permutes
// which of the two components is declared first, and components lower in source
// order, so the two spellings are the two orders the pointer can be reached in.
func nullCollapseSpec(hostFirst bool) string {
	host := "    S:\n      oneOf:\n        - {type: string, description: the branch}\n" +
		"        - {type: \"null\"}\n"
	outside := "    Outsider: {$ref: '#/components/schemas/S/oneOf/0'}\n"
	if hostFirst {
		return openapitest.ComponentSpec(host + outside)
	}
	return openapitest.ComponentSpec(outside + host)
}

// TestDistributedUnion_AVariantOverAnInferredBranchOfAnInferredBodyIsMarked
// pins the marker on the variants a union distributes an untyped property set
// into: one over a branch declaring an object is a model by that branch, and
// one over a branch that is an object only as the kind-inference policy reads
// its `properties` is a model by that reading, so it names the policy.
func TestDistributedUnion_AVariantOverAnInferredBranchOfAnInferredBodyIsMarked(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Body:
      properties: {x: {type: string}}
      oneOf: [{type: object, properties: {o: {type: string}}}, {properties: {u: {type: string}}}]
`))
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "Body").(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 2)
	for i, marked := range []bool{false, true} {
		typeDef := doc.Types[union.Variants[i].Type.Target]
		require.NotNil(t, typeDef, "variant %d", i)
		assert.Equal(t, marked, typeDef.Common().Provenance.Inferred == "kind-inference", "variant %d", i)
	}
}

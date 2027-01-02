// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// typeArrayVariant is what one variant of a type array lowers to: the shared
// primitive node primitive names, or, where primitive is empty, a node of its
// own holding held.
type typeArrayVariant struct {
	primitive ir.TypeID
	held      *ir.Constraints
}

// typeArrayCase is a type array and what it lowers to: each variant in its
// listed order, and the keywords its Union keeps.
type typeArrayCase struct {
	name, schema string
	variants     []typeArrayVariant
	kept         []string
}

// typeArrayCases are the type arrays whose bounds apply to some listed types and
// not to others, with the bounds each variant holds.
func typeArrayCases() []typeArrayCase {
	node := func(constraints *ir.Constraints) typeArrayVariant { return typeArrayVariant{held: constraints} }
	primitive := func(primitiveKind ir.PrimitiveKind) typeArrayVariant {
		return typeArrayVariant{primitive: ir.PrimitiveTypeID(primitiveKind)}
	}
	one := new(int64(1))
	return []typeArrayCase{
		{"a numeric bound beside an object", "{type: [integer, object], properties: {a: {type: string}}, minimum: 1}",
			[]typeArrayVariant{node(&ir.Constraints{Min: new(ir.DecimalLiteral("1"))}), node(nil)}, nil},
		{"a string bound beside an object", "{type: [string, object], properties: {a: {type: string}}, minLength: 2}",
			[]typeArrayVariant{node(&ir.Constraints{MinLength: new(int64(2))}), node(nil)}, nil},
		// The string variant is a date's text, whose length its variant keeps
		// verbatim rather than holds (docs/ir/constraints.md#constraints).
		{"a bound of each group beside a paired format", "{type: [string, integer], format: date, minimum: 1, minLength: 2}",
			[]typeArrayVariant{node(nil), node(&ir.Constraints{Min: new(ir.DecimalLiteral("1"))})}, nil},
		{"a string bound alone", "{type: [string, integer], maxLength: 3}",
			[]typeArrayVariant{node(&ir.Constraints{MaxLength: new(int64(3))}), primitive(ir.PrimitiveInteger)}, nil},
		{"a numeric bound both numbers take", "{type: [integer, number], minimum: 1}",
			[]typeArrayVariant{node(&ir.Constraints{Min: new(ir.DecimalLiteral("1"))}), node(&ir.Constraints{Min: new(ir.DecimalLiteral("1"))})}, nil},
		{"a bound no listed type takes", "{type: [string, boolean], minimum: 1}",
			[]typeArrayVariant{primitive(ir.PrimitiveString), primitive(ir.PrimitiveBool)}, []string{"openapi:minimum"}},
		{"a collection bound and a string bound", "{type: [array, string], items: {type: string}, minItems: 1, maxLength: 4}",
			[]typeArrayVariant{node(&ir.Constraints{MinItems: one}), node(&ir.Constraints{MaxLength: new(int64(4))})}, nil},
		{"an empty pattern, which says nothing", "{type: [string, integer], pattern: ''}",
			[]typeArrayVariant{primitive(ir.PrimitiveString), primitive(ir.PrimitiveInteger)}, nil},
	}
}

// TestLower_ATypeArraysBoundLandsOnTheVariantItConstrains pins a value bound
// beside a type array at a component, a property, items and a parameter: each
// variant whose type takes it holds it, a Scalar of its own at
// <pointer>/type/<index> where it would otherwise be the shared primitive, a
// variant whose type takes none holds none, the Union keeps the bound no listed
// type takes, and a property or parameter holds none
// (docs/compilers/openapi.md#type-arrays).
func TestLower_ATypeArraysBoundLandsOnTheVariantItConstrains(t *testing.T) {
	t.Parallel()
	for _, testCase := range typeArrayCases() {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, atEverySite("3.1.0", testCase.schema))
			openapitest.RequireNoErrorDiags(t, diags)
			for _, site := range sitesOf(t, doc) {
				assert.Nil(t, site.held, "%s: a carrier holds no bound of a type array", site.pointer)
				assert.Empty(t, site.kept, site.pointer)
				union, ok := site.node.(*ir.Union)
				require.True(t, ok, "%s: got %T", site.pointer, site.node)
				assert.Equal(t, testCase.kept, unmodeledKeys(union.Unmodeled), site.pointer)
				require.Len(t, union.Variants, len(testCase.variants), site.pointer)
				for i, want := range testCase.variants {
					got := union.Variants[i].Type.Target
					if want.primitive != "" {
						assert.Equal(t, want.primitive, got, "%s variant %d", site.pointer, i)
						continue
					}
					assert.Equal(t, ir.TypeID(fmt.Sprintf("type/anonymous%s/type/%d", site.pointer, i)), got, "%s variant %d", site.pointer, i)
					assert.Equal(t, want.held, irtest.ConstraintsOf(doc.Types[got]), "%s variant %d", site.pointer, i)
					if sc, isScalar := doc.Types[got].(*ir.Scalar); isScalar {
						assert.Nil(t, sc.Encoding, "%s variant %d: hoisted for its bounds, it names no encoding", site.pointer, i)
					}
				}
			}
		})
	}
}

// TestLower_ATypeArraysVariantsSwapWithItsTypes pins the order of a type list:
// each case of TestLower_ATypeArraysBoundLandsOnTheVariantItConstrains with its
// two types listed the other way lowers to the same variants at swapped indices,
// and to nothing else that differs.
func TestLower_ATypeArraysVariantsSwapWithItsTypes(t *testing.T) {
	t.Parallel()
	for _, testCase := range typeArrayCases() {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			start := strings.Index(testCase.schema, "[") + 1
			end := strings.Index(testCase.schema, "]")
			types := strings.Split(testCase.schema[start:end], ", ")
			require.Len(t, types, 2)
			reversed := testCase.schema[:start] + types[1] + ", " + types[0] + testCase.schema[end:]
			want, wantDiags := parseFull(t, atEverySite("3.1.0", testCase.schema))
			got, gotDiags := parseFull(t, atEverySite("3.1.0", reversed))
			got, gotDiags = swappedTypeIndices(t, got, gotDiags)
			opts := []cmp.Option{cmpopts.IgnoreFields(ir.Document{}, "Sources"), cmpopts.EquateEmpty()}
			assert.Empty(t, cmp.Diff(want, got, opts...))
			assert.ElementsMatch(t, wantDiags, gotDiags)
		})
	}
}

// swappedTypeIndices returns doc and diags with what each holds at
// <pointer>/type/0 and <pointer>/type/1 swapped, and every Union's variants
// listed the other way, as the same schema listing its two types in the other
// order lowers where every Union is a type array's.
func swappedTypeIndices(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	swap := strings.NewReplacer("/type/0", "/type/1", "/type/1", "/type/0")
	encoded, err := json.Marshal(struct {
		Doc   *ir.Document
		Diags []ir.Diagnostic
	}{doc, diags})
	require.NoError(t, err)
	var out struct {
		Doc   *ir.Document
		Diags []ir.Diagnostic
	}
	require.NoError(t, json.Unmarshal([]byte(swap.Replace(string(encoded))), &out))
	for _, typeDef := range out.Doc.Types {
		if union, ok := typeDef.(*ir.Union); ok {
			slices.Reverse(union.Variants)
		}
	}
	return out.Doc, out.Diags
}

// TestLower_ATypeArraysFormatIsTheVariantsItPairsWith pins a format beside a
// type array: the variant of the type the table pairs it with takes it, the
// others none, and one paired with no listed type is every scalar variant's
// encoding name, at every site.
func TestLower_ATypeArraysFormatIsTheVariantsItPairsWith(t *testing.T) {
	t.Parallel()
	byteScalar := &ir.Scalar{Base: new(ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveBytes)}),
		Encoding: &ir.Encoding{Name: "base64", WireType: new(ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)})}}
	mine := func(primitiveKind ir.PrimitiveKind) *ir.Scalar {
		return &ir.Scalar{Base: new(ir.TypeRef{Target: ir.PrimitiveTypeID(primitiveKind)}), Encoding: &ir.Encoding{Name: "x-mine"}}
	}
	instant := ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveDatetimeOffset)}
	httpDate := &ir.Scalar{Base: new(instant), Encoding: &ir.Encoding{Name: "http-date"}}
	unix := func(primitiveKind ir.PrimitiveKind) *ir.Scalar {
		return &ir.Scalar{Base: new(instant),
			Encoding: &ir.Encoding{Name: "unixTimestamp", WireType: new(ir.TypeRef{Target: ir.PrimitiveTypeID(primitiveKind)})}}
	}
	for _, testCase := range []struct {
		name, schema string
		variants     []any // an ir.PrimitiveKind for a shared primitive, an *ir.Scalar for a node
	}{
		{"date pairs with a string", "{type: [string, integer], format: date}", []any{ir.PrimitiveDate, ir.PrimitiveInteger}},
		{"int32 pairs with an integer", "{type: [string, integer], format: int32}", []any{ir.PrimitiveString, ir.PrimitiveInt32}},
		{"byte pairs with a string", "{type: [string, integer], format: byte}", []any{byteScalar, ir.PrimitiveInteger}},
		{"a format pairing with neither", "{type: [string, integer], format: x-mine}",
			[]any{mine(ir.PrimitiveString), mine(ir.PrimitiveInteger)}},
		{"int32 pairs with both numbers", "{type: [integer, number], format: int32}", []any{ir.PrimitiveInt32, ir.PrimitiveInt32}},
		{"http-date pairs with a string", "{type: [string, integer], format: http-date}", []any{httpDate, ir.PrimitiveInteger}},
		{"unixtime pairs with both", "{type: [string, integer], format: unixtime}",
			[]any{unix(ir.PrimitiveString), unix(ir.PrimitiveInteger)}},
		{"a redaction names no shape", "{type: [string, integer], format: password}", []any{ir.PrimitiveString, ir.PrimitiveInteger}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, atEverySite("3.1.0", testCase.schema))
			openapitest.RequireNoErrorDiags(t, diags)
			assert.Empty(t, diags)
			for _, site := range sitesOf(t, doc) {
				union, ok := site.node.(*ir.Union)
				require.True(t, ok, "%s: got %T", site.pointer, site.node)
				assert.Empty(t, union.Unmodeled, site.pointer)
				for i, want := range testCase.variants {
					got := union.Variants[i].Type.Target
					if primitive, shared := want.(ir.PrimitiveKind); shared {
						assert.Equal(t, ir.PrimitiveTypeID(primitive), got, "%s variant %d", site.pointer, i)
						continue
					}
					sc, isScalar := doc.Types[got].(*ir.Scalar)
					require.True(t, isScalar, "%s variant %d: got %T", site.pointer, i, doc.Types[got])
					wantScalar, _ := want.(*ir.Scalar)
					assert.Equal(t, wantScalar.Base, sc.Base, "%s variant %d", site.pointer, i)
					assert.Equal(t, wantScalar.Encoding, sc.Encoding, "%s variant %d", site.pointer, i)
				}
			}
		})
	}
}

// TestLower_ATypeArraysContentIsTheStringVariants pins the content vocabulary
// beside a type array: the string variant holds it, as a Scalar whose Encoding
// names it, and the union keeps nothing; where no listed type is a string, the
// union keeps it, reported, as any position with no Encoding does.
func TestLower_ATypeArraysContentIsTheStringVariants(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, atEverySite("3.1.0", "{type: [string, integer], contentEncoding: base64}"))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, diags)
	for _, site := range sitesOf(t, doc) {
		union, ok := site.node.(*ir.Union)
		require.True(t, ok, "%s: got %T", site.pointer, site.node)
		assert.Empty(t, union.Unmodeled, site.pointer)
		sc, isScalar := doc.Types[union.Variants[0].Type.Target].(*ir.Scalar)
		require.True(t, isScalar, site.pointer)
		assert.Equal(t, &ir.Encoding{Name: "base64"}, sc.Encoding, site.pointer)
		assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInteger), union.Variants[1].Type.Target, site.pointer)
	}

	doc, diags = parseFull(t, atEverySite("3.1.0", "{type: [integer, boolean], contentEncoding: base64}"))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, site := range sitesOf(t, doc) {
		union, ok := site.node.(*ir.Union)
		require.True(t, ok, "%s: got %T", site.pointer, site.node)
		assert.Equal(t, []string{"openapi:contentEncoding"}, unmodeledKeys(union.Unmodeled), site.pointer)
		assert.Equal(t, []ir.TypeID{ir.PrimitiveTypeID(ir.PrimitiveInteger), ir.PrimitiveTypeID(ir.PrimitiveBool)},
			[]ir.TypeID{union.Variants[0].Type.Target, union.Variants[1].Type.Target}, site.pointer)
		openapitest.AssertInfoDiagAt(t, diags, site.pointer+"/contentEncoding")
	}
	assert.Len(t, diags, 4)
}

// TestTypeArray_AnObjectVariantComposesTheMembersBesideTheList holds a type
// list of a string and an object, its properties and required list written
// flat, on an allOf entry beside the list, beside an allOf holding the list,
// and on a second entry in either order, to one lowering: the Union of the
// string and a Model holding the required integer a, nothing kept and nothing
// reported (docs/compilers/openapi.md#type-arrays).
func TestTypeArray_AnObjectVariantComposesTheMembersBesideTheList(t *testing.T) {
	t.Parallel()
	const list, members = "type: [string, object]", "properties: {a: {type: integer}}, required: [a]"
	spellings := map[string]string{
		"Flat":       "{" + list + ", " + members + "}",
		"Entry":      "{" + list + ", allOf: [{" + members + "}]}",
		"Beside":     "{allOf: [{" + list + "}], " + members + "}",
		"Entries":    "{allOf: [{" + list + "}, {" + members + "}]}",
		"EntriesRev": "{allOf: [{" + members + "}, {" + list + "}]}",
	}
	var written strings.Builder
	for name, spelled := range spellings {
		written.WriteString("    " + name + ": " + spelled + "\n")
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
	openapitest.RequireNoErrorDiags(t, diags)
	for name := range spellings {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s: got %T", name, typeByName(doc, name))
		assert.Empty(t, union.Unmodeled, name)
		require.Len(t, union.Variants, 2, name)
		assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), union.Variants[0].Type.Target, name)
		model, ok := doc.Types[union.Variants[1].Type.Target].(*ir.Model)
		require.True(t, ok, "%s: the object variant is a Model", name)
		require.Len(t, model.Properties, 1, name)
		assert.Equal(t, "a", model.Properties[0].WireName, name)
		assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInteger), model.Properties[0].Type.Target, name)
		assert.True(t, model.Properties[0].Required, name)
		for _, diagnostic := range diags {
			assert.False(t, strings.HasPrefix(string(diagnostic.Provenance.Pointer), "/components/schemas/"+name+"/") ||
				string(diagnostic.Provenance.Pointer) == "/components/schemas/"+name, "%s: %s", name, diagnostic.Message)
		}
	}
}

// TestSplitKindsUnion_PreservesBranchTitleHint pins that split type-array
// variants under a oneOf (both directly on the schema and inside an inline
// allOf entry) inherit the branch's title hint ("branch_title") rather than
// bare-digit hints ("0", "1", "2").
func TestSplitKindsUnion_PreservesBranchTitleHint(t *testing.T) {
	t.Parallel()
	const spec = `    SplitAll:
      properties: {a: {type: string}}
      oneOf:
        - title: BranchTitle
          type: [object, array, string]
          properties: {b: {type: integer}}
          items: {type: string}
    SplitAllEntry:
      properties: {a: {type: string}}
      allOf:
        - oneOf:
            - title: BranchTitle
              type: [object, array, string]
              properties: {b: {type: integer}}
              items: {type: string}
`
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", spec))
	openapitest.RequireNoErrorDiags(t, diags)

	for _, id := range []ir.TypeID{
		"type/anonymous/components/schemas/SplitAll/oneOf/0/type/-/0",
		"type/anonymous/components/schemas/SplitAll/oneOf/0/type/-/1",
		"type/anonymous/components/schemas/SplitAllEntry/allOf/-/0/oneOf/0/type/-/0",
		"type/anonymous/components/schemas/SplitAllEntry/allOf/-/0/oneOf/0/type/-/1",
	} {
		typeDef, ok := doc.Types[id]
		require.True(t, ok, "expected split type-array node %s", id)
		assert.Equal(t, "branch_title", typeDef.Common().Name.Hint, "hint for %s", id)
	}
}

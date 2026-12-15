// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestRefinement_AnOwnedNodeHoldsTheBoundsItsLoweringFolds pins which bounds an
// allOf entry writes land on the node the position owns where no entry decides
// what it lowers to, and which are kept verbatim: each is read off what builds
// the node, the position's types, and never off the node it built. A union of
// types holds a value bound in the node built for the type that takes it, an
// object's in the model, which reads the type list's flattened entries, as
// written flat.
func TestRefinement_AnOwnedNodeHoldsTheBoundsItsLoweringFolds(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schema string
		kept   []string // the keywords kept verbatim on the position's own node
		holder string   // the node its folded bounds land on, if not the position's
		min    string   // the bound that folds there, by Constraints field
	}{
		"object variant takes a conjunct's bound": {
			schema: "{type: [object, array], minProperties: 1, allOf: [{maxProperties: 2}]}",
			holder: "/type/0", min: "maxProperties",
		},
		"string variant takes its own bound, the object variant an object's": {
			schema: "{type: [object, string], allOf: [{minProperties: 2, minLength: 2}]}",
			holder: "/type/0", min: "minProperties",
		},
		"array variant takes a collection bound, the object variant an object's": {
			schema: "{type: [object, array], allOf: [{maxItems: 3, minProperties: 2}]}",
			holder: "/type/1", min: "maxItems",
		},
		"no type to build for lowers to the top type's alias, which holds every bound": {
			schema: "{minItems: 1, allOf: [{minLength: 2}]}",
			kept:   []string{"openapi:minItems"},
			min:    "minLength",
		},
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    X: "+testCase.schema+"\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Empty(t, validated(t, doc), name)

		kept := make([]string, 0, len(testCase.kept))
		for key := range typeByName(doc, "X").Common().Unmodeled {
			kept = append(kept, key)
		}
		assert.ElementsMatch(t, testCase.kept, kept, "%s: what the position keeps", name)

		if testCase.min == "" {
			continue
		}
		holder := componentID("X")
		if testCase.holder != "" {
			holder = ir.TypeID("type/anonymous/components/schemas/X" + testCase.holder)
		}
		cons := constraintsOf(t, doc.Types[holder])
		require.NotNil(t, cons, name)
		switch testCase.min {
		case "minLength":
			require.NotNil(t, cons.MinLength, name)
			assert.EqualValues(t, 2, *cons.MinLength, name)
		case "minProperties":
			require.NotNil(t, cons.MinProperties, name)
			assert.EqualValues(t, 2, *cons.MinProperties, name)
		case "maxProperties":
			require.NotNil(t, cons.MaxProperties, name)
			assert.EqualValues(t, 2, *cons.MaxProperties, name)
		default:
			require.NotNil(t, cons.MaxItems, name)
			assert.EqualValues(t, 3, *cons.MaxItems, name)
		}
	}
}

// constraintsOf returns the Constraints of typeDef, a Scalar, a List or a
// Model.
func constraintsOf(t *testing.T, typeDef ir.TypeDef) *ir.Constraints {
	t.Helper()
	switch n := typeDef.(type) {
	case *ir.Scalar:
		return n.Constraints
	case *ir.List:
		return n.Constraints
	case *ir.Model:
		return n.Constraints
	case *ir.Primitive, *ir.Union, *ir.Enum, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	require.Failf(t, "no constraints", "got %T", typeDef)
	return nil
}

// TestRefinement_AnOwnedNodeOfAnUntypedShapeKeepsNothingItHolds covers the nodes a
// refinement beside shape keywords with no type, deciding no kind, builds: a
// list for an array's keywords, and a union of an object's and an array's.
func TestRefinement_AnOwnedNodeOfAnUntypedShapeKeepsNothingItHolds(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schema string
		kind   ir.TypeKind
	}{
		"array":         {"{items: {type: string}, allOf: [{description: d}]}", ir.KindList},
		"object, array": {"{properties: {a: {type: string}}, items: {type: string}, allOf: [{description: d}]}", ir.KindUnion},
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    X: "+testCase.schema+"\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Equal(t, testCase.kind, typeByName(doc, "X").Kind(), name)
		assert.Empty(t, typeByName(doc, "X").Common().Unmodeled, name)
	}
}

// TestRefinement_AnOwnedNodeHoldsTheSameWhicheverIsDeclaredFirst compiles the
// positions of the cases above twice, the schema that uses each declared before
// and after it, which is what visits it first, and holds the two registries
// equal: what a position's node holds of its entries' bounds is a fact of what
// it writes, not of which lowering reached it.
func TestRefinement_AnOwnedNodeHoldsTheSameWhicheverIsDeclaredFirst(t *testing.T) {
	t.Parallel()
	for name, schema := range map[string]string{
		"object variant":   "{type: [object, array], minProperties: 1, allOf: [{maxProperties: 2}]}",
		"string variant":   "{type: [object, string], allOf: [{minProperties: 2, minLength: 2}]}",
		"top type's alias": "{minItems: 1, allOf: [{minLength: 2}]}",
	} {
		use := "    Use: {type: object, properties: {x: {$ref: '#/components/schemas/X'}}}\n"
		decl := "    X: " + schema + "\n"
		first, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", use+decl))
		openapitest.RequireNoErrorDiags(t, diags)
		second, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", decl+use))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Empty(t, cmp.Diff(first.Types, second.Types), name)
	}
}

// TestRefinement_ABodyBesideAKeptUnionHoldsTheBoundsItsEntriesFold pins that an
// array written beside a oneOf kept verbatim holds the bound its allOf entry
// writes as it holds one written beside its type, at 3.0 as at 3.1: in its
// constraints alone, with nothing kept but the union and no finding but the
// union's. The union holds no bound, so the body's own types decide where its
// entries' bounds land.
func TestRefinement_ABodyBesideAKeptUnionHoldsTheBoundsItsEntriesFold(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{items: {maxLength: 2}}, {minItems: 4}]"
	for name, schema := range map[string]string{
		"on an allOf entry":   "{type: array, uniqueItems: true, items: {type: string}, " + union + ", allOf: [{maxItems: 9}]}",
		"beside its own type": "{type: array, uniqueItems: true, maxItems: 9, items: {type: string}, " + union + "}",
	} {
		for _, version := range []string{"3.0.3", "3.1.0"} {
			at := name + " at " + version
			doc, diags := parseFull(t, openapitest.ComponentSpecVer(version, "    F: "+schema+"\n"))
			assert.Equal(t, []string{`info openapi/validation-only-keyword /components/schemas/F: validation-only keyword "oneOf" kept verbatim under Unmodeled`},
				reported(diags), at)
			assert.Empty(t, validated(t, doc), at)
			require.Equal(t, string(ir.ReasonValidationOnly), unionReading(doc, "F"), "%s: the union is kept verbatim", at)
			assert.Equal(t, []string{"openapi:oneOf"}, slices.Sorted(maps.Keys(typeByName(doc, "F").Common().Unmodeled)), at)
			cons := constraintsOf(t, typeByName(doc, "F"))
			require.NotNil(t, cons, at)
			assert.Equal(t, ir.Constraints{MaxItems: new(int64(9)), UniqueItems: true}, *cons, at)
		}
	}
}

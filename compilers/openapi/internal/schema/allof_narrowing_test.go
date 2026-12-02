// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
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

// TestAllOf_AnInadmissibleBroadValueIsKeptInEitherOrder pins that the broader
// entry of a narrowing, whichever comes first, never lands a default the
// narrower kind refuses on the merged field: it is kept verbatim at its own
// entry with one info, so the two orders give the same field and the same
// diagnostics.
func TestAllOf_AnInadmissibleBroadValueIsKeptInEitherOrder(t *testing.T) {
	t.Parallel()
	const broad = "            p: {type: number, default: 1.5}\n"
	const narrow = "            p: {type: integer}\n"
	entry := "        - type: object\n          properties:\n"
	for _, testCase := range []struct{ name, first, second, broadPtr string }{
		{"broad first", broad, narrow, "/components/schemas/Ranged/allOf/0/properties/p"},
		{"narrow first", narrow, broad, "/components/schemas/Ranged/allOf/1/properties/p"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    Ranged:\n      allOf:\n"+
				entry+testCase.first+entry+testCase.second))
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := doc.Types[componentID("Ranged")].(*ir.Model)
			require.True(t, ok, "Ranged should be a model")
			require.Len(t, model.Properties, 1)

			property := model.Properties[0]
			assert.Equal(t, ir.TypeID("type/primitive/integer"), property.Type.Target)
			assert.Nil(t, property.Default, "the refused default does not land")
			require.Len(t, diags, 1, "one info and nothing else")
			assert.Equal(t, ir.SeverityInfo, diags[0].Severity)
			assert.Equal(t, diag.DegradedConstruct, diags[0].Code)
			assert.Equal(t, jsontext.Pointer(testCase.broadPtr), diags[0].Provenance.Pointer)
			entry, ok := property.Unmodeled["openapi:conflicting-redeclaration"+testCase.broadPtr]
			require.True(t, ok, "the broad entry is kept at its own pointer; got %v", property.Unmodeled)
			assert.JSONEq(t, `{"type":"number","default":1.5}`, string(entry.Value))
			assert.Len(t, property.Unmodeled, 1)
		})
	}
}

// TestAllOf_ANullOnARefOverTheTopTypeIsKept folds two $refs to a scalar over
// the top type, one writing default: null. The top type admits null, a fact
// only the Base walk reaches, so the default lands and nothing is reported or
// kept aside, in either order.
func TestAllOf_ANullOnARefOverTheTopTypeIsKept(t *testing.T) {
	t.Parallel()
	const withNull = "            p: {$ref: '#/components/schemas/Y', default: null}\n"
	const plain = "            p: {$ref: '#/components/schemas/Y'}\n"
	entry := "        - type: object\n          properties:\n"
	for _, testCase := range []struct{ name, first, second string }{
		{"null first", withNull, plain},
		{"null second", plain, withNull},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    Y: {description: free}\n    Held:\n      allOf:\n"+
				entry+testCase.first+entry+testCase.second))
			assert.Empty(t, diags, "nothing is refused")
			model, ok := doc.Types[componentID("Held")].(*ir.Model)
			require.True(t, ok, "Held should be a model")
			require.Len(t, model.Properties, 1)
			property := model.Properties[0]
			require.NotNil(t, property.Default, "the null default lands")
			assert.Equal(t, ir.ValueNull, property.Default.Kind)
			assert.Empty(t, property.Unmodeled)
		})
	}
}

// TestAllOf_NonBareNarrowingIsOrderInvariant pins that a redeclaration with a
// side that is not a bare primitive settles on its narrower side whichever
// entry is written first, with no conflict or degradation reported and
// nothing kept.
func TestAllOf_NonBareNarrowingIsOrderInvariant(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, extra, narrow, broad string
		kind                       ir.TypeKind
	}{
		{"an enum over its kind", "", "{type: integer, enum: [1, 2]}", "{type: integer}", ir.KindEnum},
		{"a const over its kind", "", "{const: 1}", "{type: integer}", ir.KindLiteral},
		{"an untyped, described schema", "", "{type: integer}", "{description: the id}", ir.KindPrimitive},
		{"a list of a narrower kind", "", "{type: array, items: {type: integer, format: int32}}",
			"{type: array, items: {type: integer}}", ir.KindList},
		{"a map of a narrower kind", "", "{type: object, additionalProperties: {type: integer, format: int32}}",
			"{type: object, additionalProperties: {type: integer}}", ir.KindMap},
		{"an unknown format over its kind", "", "{type: string, format: hex-token}", "{type: string}", ir.KindScalar},
		{"a ref declared before the schema", "    Id: {type: integer, format: int32}\n",
			"{$ref: '#/components/schemas/Id'}", "{type: integer}", ir.KindScalar},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			types := make([]ir.TypeDef, 0, 2)
			for _, order := range [][2]string{{testCase.narrow, testCase.broad}, {testCase.broad, testCase.narrow}} {
				doc, diags := schema.LowerSpec(t, nonBareSpec(testCase.extra, order[0], order[1]))
				openapitest.RequireNoErrorDiags(t, diags)
				model, ok := doc.Types[componentID("T")].(*ir.Model)
				require.True(t, ok)
				require.Len(t, model.Properties, 1)
				property := model.Properties[0]
				types = append(types, doc.Types[property.Type.Target])
				assert.Equal(t, testCase.kind, doc.Types[property.Type.Target].Kind(), "the narrower declaration's type wins")
				assert.Empty(t, property.Unmodeled, "nothing is kept")
				for _, diagnostic := range diags {
					assert.NotContains(t, []string{diag.ConflictingRedecl, diag.DegradedConstruct}, diagnostic.Code, diagnostic.Message)
				}
			}
			assert.Empty(t, cmp.Diff(types[0], types[1],
				cmpopts.IgnoreFields(ir.TypeCommon{}, "ID", "Name", "Provenance"),
				cmpopts.IgnoreFields(ir.EnumMember{}, "ID")),
				"the chosen declaration does not depend on entry order")
		})
	}
}

// TestAllOf_AnUnknownFormatWinsInEitherOrder pins GitHub #782: a format that
// hoists a Scalar over the bare kind narrows it whichever entry is first, and
// the format's own details land on the field or its scalar rather than being
// parked, the bound on the scalar alone (GitHub #1988).
func TestAllOf_AnUnknownFormatWinsInEitherOrder(t *testing.T) {
	t.Parallel()
	plain := "{type: string}"
	formatted := "{type: string, format: hex-token, minLength: 8, default: deadbeef, description: the token}"
	for i, order := range [][2]string{{plain, formatted}, {formatted, plain}} {
		doc, diags := schema.LowerSpec(t, nonBareSpec("", order[0], order[1]))
		openapitest.RequireNoErrorDiags(t, diags)
		model, ok := doc.Types[componentID("T")].(*ir.Model)
		require.True(t, ok)
		require.Len(t, model.Properties, 1)
		property := model.Properties[0]

		assert.Equal(t, ir.KindScalar, doc.Types[property.Type.Target].Kind(), "the format's scalar types the field (order %d)", i)
		require.NotNil(t, property.Default, "order %d", i)
		assert.Equal(t, "deadbeef", property.Default.String, "order %d", i)
		assert.Nil(t, property.Constraints, "order %d", i)
		sc, ok := doc.Types[property.Type.Target].(*ir.Scalar)
		require.True(t, ok, "order %d", i)
		require.NotNil(t, sc.Constraints, "order %d", i)
		require.NotNil(t, sc.Constraints.MinLength, "order %d", i)
		assert.Equal(t, int64(8), *sc.Constraints.MinLength, "order %d", i)
		assert.Equal(t, "the token", sc.Docs.Description, "the description stays on the scalar that wrote it (order %d)", i)
		assert.Empty(t, property.Unmodeled, "nothing is parked (order %d)", i)
		assert.Empty(t, diags, "order %d", i)
	}
}

// TestAllOf_TheTopTypeAndANullableKindIntersectAsNullableInEitherOrder pins
// that `{}` against `type: [integer, "null"]` is a nullable integer whichever
// is first.
func TestAllOf_TheTopTypeAndANullableKindIntersectAsNullableInEitherOrder(t *testing.T) {
	t.Parallel()
	top, nullable := "{}", `{type: [integer, "null"]}`
	for i, order := range [][2]string{{top, nullable}, {nullable, top}} {
		doc, diags := schema.LowerSpec(t, nonBareSpec("", order[0], order[1]))
		openapitest.RequireNoErrorDiags(t, diags)
		model, ok := doc.Types[componentID("T")].(*ir.Model)
		require.True(t, ok)
		require.Len(t, model.Properties, 1)
		property := model.Properties[0]

		assert.Equal(t, ir.TypeRef{Target: "type/primitive/integer", Nullable: true}, property.Type, "order %d", i)
		assert.Empty(t, property.Unmodeled, "order %d", i)
		assert.Empty(t, diags, "order %d", i)
	}
}

// TestAllOf_ADefaultTheNarrowerNodeRefusesIsKeptInEitherOrder pins that the
// broader declaration's default is judged against the chosen declaration that
// is not a bare primitive: one the enum does not admit is not adopted, and the
// declaration that wrote it is kept at its own pointer, whichever entry it is.
func TestAllOf_ADefaultTheNarrowerNodeRefusesIsKeptInEitherOrder(t *testing.T) {
	t.Parallel()
	enum, broad := "{type: integer, enum: [1, 2]}", "{type: integer, default: 5}"
	for i, testCase := range []struct {
		order [2]string
		kept  string
	}{
		{[2]string{enum, broad}, "/components/schemas/T/allOf/1/properties/v"},
		{[2]string{broad, enum}, "/components/schemas/T/allOf/0/properties/v"},
	} {
		doc, diags := schema.LowerSpec(t, nonBareSpec("", testCase.order[0], testCase.order[1]))
		openapitest.RequireNoErrorDiags(t, diags)
		model, ok := doc.Types[componentID("T")].(*ir.Model)
		require.True(t, ok)
		require.Len(t, model.Properties, 1)
		property := model.Properties[0]

		assert.Equal(t, ir.KindEnum, doc.Types[property.Type.Target].Kind(), "the enum wins (order %d)", i)
		assert.Nil(t, property.Default, "the refused default is not adopted (order %d)", i)
		require.Len(t, property.Unmodeled, 1, "order %d", i)
		assert.Contains(t, property.Unmodeled, "openapi:conflicting-redeclaration"+testCase.kept, "order %d", i)
		require.Len(t, diags, 1, "order %d", i)
		assert.Equal(t, diag.DegradedConstruct, diags[0].Code, "order %d", i)
		assert.Equal(t, ir.SeverityInfo, diags[0].Severity, "order %d", i)
	}
}

// TestAllOf_AChosenDeclarationsConstraintsRefuseADefaultInEitherOrder pins that
// the winning node holds the broader declaration's default to its constraints
// as well as its kind: a string past a component's maxLength, or a list past
// its maxItems, is not adopted, and the declaration that wrote it is kept at
// its own pointer, whichever entry it is and wherever the component is
// declared.
func TestAllOf_AChosenDeclarationsConstraintsRefuseADefaultInEitherOrder(t *testing.T) {
	t.Parallel()
	named := "{$ref: '#/components/schemas/C'}"
	lowerings := map[string]func(extra, a, b string) (*ir.Document, []ir.Diagnostic){
		"declared before": func(extra, a, b string) (*ir.Document, []ir.Diagnostic) {
			return schema.LowerSpec(t, nonBareSpec(extra, a, b))
		},
		"declared after": func(extra, a, b string) (*ir.Document, []ir.Diagnostic) { return settledSpec(t, extra, a, b) },
	}
	for _, testCase := range []struct{ name, component, broad string }{
		{"a string past maxLength", "    C: {type: string, maxLength: 3}\n", "{type: string, default: hello}"},
		{"a list past maxItems", "    C: {type: array, items: {type: integer, format: int32}, maxItems: 2}\n",
			"{type: array, items: {type: integer}, default: [1, 2, 3, 4]}"},
	} {
		for where, lower := range lowerings {
			for _, order := range []struct{ a, b, kept string }{
				{named, testCase.broad, "/components/schemas/T/allOf/1/properties/v"},
				{testCase.broad, named, "/components/schemas/T/allOf/0/properties/v"},
			} {
				doc, diags := lower(testCase.component, order.a, order.b)
				at := testCase.name + ", " + where + ", kept " + order.kept
				openapitest.RequireNoErrorDiags(t, diags)
				model, ok := doc.Types[componentID("T")].(*ir.Model)
				require.True(t, ok, at)
				require.Len(t, model.Properties, 1, at)
				property := model.Properties[0]

				assert.Equal(t, componentID("C"), property.Type.Target, "the component wins: %s", at)
				assert.Nil(t, property.Default, "the refused default is not adopted: %s", at)
				require.Len(t, property.Unmodeled, 1, at)
				assert.Contains(t, property.Unmodeled, "openapi:conflicting-redeclaration"+order.kept, at)
				require.Len(t, diags, 1, at)
				assert.Equal(t, diag.DegradedConstruct, diags[0].Code, at)
				assert.Equal(t, jsontext.Pointer(order.kept), diags[0].Provenance.Pointer, at)
			}
		}
	}
}

// TestAllOf_TwoEqualListsRefuseANullTheMergeDoesNotAdmit pins that two lists of
// one element, which are two targets, settle on a non-nullable list, so a null
// default the nullable declaration wrote is not adopted and the declaration is
// kept at its own pointer, whichever entry it is.
func TestAllOf_TwoEqualListsRefuseANullTheMergeDoesNotAdmit(t *testing.T) {
	t.Parallel()
	nullable := `{type: [array, "null"], items: {type: integer}, default: null}`
	plain := "{type: array, items: {type: integer}}"
	for i, testCase := range []struct {
		order [2]string
		kept  string
	}{
		{[2]string{nullable, plain}, "/components/schemas/T/allOf/0/properties/v"},
		{[2]string{plain, nullable}, "/components/schemas/T/allOf/1/properties/v"},
	} {
		doc, diags := schema.LowerSpec(t, nonBareSpec("", testCase.order[0], testCase.order[1]))
		openapitest.RequireNoErrorDiags(t, diags)
		model, ok := doc.Types[componentID("T")].(*ir.Model)
		require.True(t, ok)
		require.Len(t, model.Properties, 1)
		property := model.Properties[0]

		require.Equal(t, ir.KindList, doc.Types[property.Type.Target].Kind(), "order %d", i)
		assert.False(t, property.Type.Nullable, "order %d", i)
		assert.Nil(t, property.Default, "the refused null is not adopted (order %d)", i)
		require.Len(t, property.Unmodeled, 1, "order %d", i)
		assert.Contains(t, property.Unmodeled, "openapi:conflicting-redeclaration"+testCase.kept, "order %d", i)
		require.Len(t, diags, 1, "order %d", i)
		assert.Equal(t, diag.DegradedConstruct, diags[0].Code, "order %d", i)
		assert.Equal(t, ir.SeverityInfo, diags[0].Severity, "order %d", i)
		assert.Equal(t, jsontext.Pointer(testCase.kept), diags[0].Provenance.Pointer, "order %d", i)
	}
}

// TestAllOf_IdenticalNodesAreOneType compiles a field written twice with the
// same enum, const or format, in either order. Two inline copies are one type,
// and a component wins over an inline copy of itself: no diagnostic and nothing
// kept. Two components declared alike are one type too, the least, in either
// order: an info, with the other's $ref kept verbatim.
func TestAllOf_IdenticalNodesAreOneType(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		"{type: string, enum: [a, b]}",
		"{const: a}",
		"{type: string, format: hex}",
		"{type: string, enum: [a, b], x-foo: 1}",
		"{type: array, items: {type: integer, format: int32}}",
		"{type: object, additionalProperties: {type: integer}}",
	} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			extra := "    P: " + body + "\n    Q: " + body + "\n"
			p, q := "{$ref: '#/components/schemas/P'}", "{$ref: '#/components/schemas/Q'}"
			for i, testCase := range []struct {
				order [2]string
				win   ir.TypeID // the type taken
				same  bool
			}{
				{[2]string{body, body}, "type/anonymous/components/schemas/T/allOf/0/properties/v", true},
				{[2]string{p, body}, componentID("P"), true},
				{[2]string{body, p}, componentID("P"), true},
				{[2]string{p, q}, componentID("P"), false},
				{[2]string{q, p}, componentID("P"), false},
			} {
				doc, diags := schema.LowerSpec(t, nonBareSpec(extra, testCase.order[0], testCase.order[1]))
				model, ok := doc.Types[componentID("T")].(*ir.Model)
				require.True(t, ok, "order %d", i)
				require.Len(t, model.Properties, 1, "order %d", i)
				property := model.Properties[0]
				assert.Equal(t, testCase.win, property.Type.Target, "order %d", i)
				if testCase.same {
					assert.Empty(t, diags, "order %d", i)
					assert.Empty(t, property.Unmodeled, "order %d", i)
				} else {
					require.Len(t, diags, 1, "order %d", i)
					assert.Equal(t, diag.DegradedConstruct, diags[0].Code, "order %d", i)
					assert.Len(t, property.Unmodeled, 1, "the other $ref is kept (order %d)", i)
				}
				for _, name := range []string{"P", "Q"} {
					typeDef, ok := doc.Types[componentID(name)]
					require.True(t, ok, "%s (order %d)", name, i)
					for key, unmodeledEntry := range typeDef.Common().Unmodeled {
						assert.True(t, strings.HasPrefix(string(unmodeledEntry.Provenance.Pointer), "/components/schemas/"+name+"/"),
							"%s keeps where its %s came from, got %q (order %d)", name, key, unmodeledEntry.Provenance.Pointer, i)
					}
				}
			}
		})
	}
}

// TestAllOf_ARefToAnInlineNodeIsDeclaredApart compiles a field redeclared as
// a $ref to a node written inline elsewhere (X/properties/c), in either order.
// That node was declared apart from the field, as a component is: it wins over
// an inline copy of itself, and with a $ref to its twin (X/properties/d) it is
// one type, the least, in either order: an info, with the other's $ref kept
// verbatim.
func TestAllOf_ARefToAnInlineNodeIsDeclaredApart(t *testing.T) {
	t.Parallel()
	const enum = "{type: string, enum: [a, b]}"
	extra := "    X: {type: object, properties: {c: " + enum + ", d: " + enum + "}}\n"
	c, d := "{$ref: '#/components/schemas/X/properties/c'}", "{$ref: '#/components/schemas/X/properties/d'}"
	at := func(p string) ir.TypeID { return ir.TypeID("type/anonymous/components/schemas/X/properties/" + p) }
	for i, testCase := range []struct {
		order [2]string
		win   ir.TypeID
		same  bool
	}{
		{[2]string{c, enum}, at("c"), true},
		{[2]string{enum, c}, at("c"), true},
		{[2]string{c, d}, at("c"), false},
		{[2]string{d, c}, at("c"), false},
	} {
		doc, diags := schema.LowerSpec(t, nonBareSpec(extra, testCase.order[0], testCase.order[1]))
		model, ok := doc.Types[componentID("T")].(*ir.Model)
		require.True(t, ok, "order %d", i)
		require.Len(t, model.Properties, 1, "order %d", i)
		property := model.Properties[0]
		assert.Equal(t, testCase.win, property.Type.Target, "order %d", i)
		if testCase.same {
			assert.Empty(t, diags, "order %d", i)
			assert.Empty(t, property.Unmodeled, "order %d", i)
			continue
		}
		require.Len(t, diags, 1, "order %d", i)
		assert.Equal(t, diag.DegradedConstruct, diags[0].Code, "order %d", i)
		assert.Len(t, property.Unmodeled, 1, "the other $ref is kept (order %d)", i)
	}
}

// TestAllOf_ACopyANarrowingKeptIsStillACopy compiles a field declared as {},
// an inline enum and a $ref to a component of the same enum, in every order,
// with the component declared before the composing schema and after it.
// Where {} comes first, the inline enum narrows it and the property holds a node
// written at the second declaration, not the first; it is still an inline copy,
// so the component wins in all six orders with nothing reported or kept.
func TestAllOf_ACopyANarrowingKeptIsStillACopy(t *testing.T) {
	t.Parallel()
	const enum = "{type: string, enum: [a, b]}"
	decls := []string{"{}", enum, "{$ref: '#/components/schemas/Color'}"}
	for _, colorLast := range []bool{false, true} {
		for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
			var entries strings.Builder
			for _, i := range order {
				entries.WriteString("        - type: object\n          properties: {v: " + decls[i] + "}\n")
			}
			color, composed := "    Color: "+enum+"\n", "    T:\n      allOf:\n"+entries.String()
			schemas := color + composed
			if colorLast {
				schemas = composed + color
			}
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(schemas))
			model, ok := doc.Types[componentID("T")].(*ir.Model)
			require.True(t, ok, "order %v, Color last %t", order, colorLast)
			require.Len(t, model.Properties, 1, "order %v, Color last %t", order, colorLast)
			assert.Equal(t, componentID("Color"), model.Properties[0].Type.Target, "order %v, Color last %t", order, colorLast)
			assert.Empty(t, diags, "order %v, Color last %t", order, colorLast)
			assert.Empty(t, model.Properties[0].Unmodeled, "order %v, Color last %t", order, colorLast)
		}
	}
}

// TestAllOf_AListOfAComponentWinsOverAListOfItsCopy compiles a field redeclared
// as a list of a component and as a list of an inline copy of it, in either
// order. The copy is written under the field's own declaration, so the list
// holding the component wins in both orders with nothing reported or kept.
func TestAllOf_AListOfAComponentWinsOverAListOfItsCopy(t *testing.T) {
	t.Parallel()
	const enum = "{type: string, enum: [a, b]}"
	ofRef, ofCopy := "{type: array, items: {$ref: '#/components/schemas/Color'}}", "{type: array, items: "+enum+"}"
	for i, order := range [][2]string{{ofRef, ofCopy}, {ofCopy, ofRef}} {
		doc, diags := schema.LowerSpec(t, nonBareSpec("    Color: "+enum+"\n", order[0], order[1]))
		model, ok := doc.Types[componentID("T")].(*ir.Model)
		require.True(t, ok, "order %d", i)
		require.Len(t, model.Properties, 1, "order %d", i)
		list, ok := doc.Types[model.Properties[0].Type.Target].(*ir.List)
		require.True(t, ok, "the field is a list (order %d)", i)
		assert.Equal(t, componentID("Color"), list.ElementType.Target, "order %d", i)
		assert.Empty(t, diags, "order %d", i)
		assert.Empty(t, model.Properties[0].Unmodeled, "order %d", i)
	}
}

// TestAllOf_ARefToASiblingFieldIsDeclaredApart compiles a field v redeclared as
// a $ref to its entry's sibling field vx and as an inline copy of vx, in either
// order. vx's pointer begins with v's but is not under it, so vx was declared
// apart and wins in both orders with nothing reported or kept.
func TestAllOf_ARefToASiblingFieldIsDeclaredApart(t *testing.T) {
	t.Parallel()
	const enum = "{type: string, enum: [a, b]}"
	for i := range 2 {
		vx := fmt.Sprintf("/components/schemas/T/allOf/%d/properties/vx", i)
		entries := [2]string{
			"        - type: object\n          properties: {vx: " + enum + ", v: {$ref: '#" + vx + "'}}\n",
			"        - type: object\n          properties: {v: " + enum + "}\n",
		}
		if i == 1 {
			entries[0], entries[1] = entries[1], entries[0]
		}
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    T:\n      allOf:\n"+entries[0]+entries[1]))
		model, ok := doc.Types[componentID("T")].(*ir.Model)
		require.True(t, ok, "order %d", i)
		var property *ir.Property
		for k := range model.Properties {
			if model.Properties[k].WireName == "v" {
				property = &model.Properties[k]
			}
		}
		require.NotNil(t, property, "order %d", i)
		assert.Equal(t, ir.TypeID("type/anonymous"+vx), property.Type.Target, "order %d", i)
		assert.Empty(t, diags, "order %d", i)
		assert.Empty(t, property.Unmodeled, "order %d", i)
	}
}

// TestAllOf_ATimeIsJudgedByItsGrammar pins the fold on a field one declaration
// writes as format: time, which lowers to a Scalar the table pairs with no
// kind: a full-time default is adopted and a const that is one narrows the
// field, while a value with no offset, another string format and an enum of no
// time are refused with a warning, and a node holding detail of its own
// intersects the const in a literal holding it too. Each case is compiled in
// both entry orders.
func TestAllOf_ATimeIsJudgedByItsGrammar(t *testing.T) {
	t.Parallel()
	const timed = "{type: string, format: time}"
	for _, testCase := range []struct {
		name, a, b string
		kind       ir.TypeKind // the field's type, or "" where the overlap keeps entry order
		def        string      // the field's default, or "" for none
		code       string      // the one diagnostic, or "" for none
	}{
		{"a full-time default", `{type: string, default: "12:00:00Z"}`, timed, ir.KindScalar, "12:00:00Z", ""},
		{"a default with no offset", `{type: string, default: "12:00:00"}`, timed, ir.KindScalar, "", diag.DegradedConstruct},
		{"a full-time const", timed, `{const: "12:00:00Z"}`, ir.KindLiteral, "", ""},
		{"a const with no offset", timed, `{const: "12:00:00"}`, "", "", diag.ConflictingRedecl},
		{"a date-time", timed, "{type: string, format: date-time}", "", "", diag.ConflictingRedecl},
		{"a local time", timed, "{type: string, format: time-local}", "", "", diag.ConflictingRedecl},
		{"an enum of no time", timed, "{type: string, enum: [a]}", "", "", diag.ConflictingRedecl},
		{"a full-time const beside detail", "{type: string, format: time, description: d}", `{const: "12:00:00Z"}`,
			ir.KindLiteral, "", ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			for _, order := range [][2]string{{testCase.a, testCase.b}, {testCase.b, testCase.a}} {
				doc, diags := schema.LowerSpec(t, nonBareSpec("", order[0], order[1]))
				model, ok := doc.Types[componentID("T")].(*ir.Model)
				require.True(t, ok, "%v", order)
				require.Len(t, model.Properties, 1, "%v", order)
				property := model.Properties[0]

				if testCase.kind != "" {
					assert.Equal(t, testCase.kind, doc.Types[property.Type.Target].Kind(), "%v", order)
				}
				if testCase.def == "" {
					assert.Nil(t, property.Default, "%v", order)
				} else if assert.NotNil(t, property.Default, "%v", order) {
					assert.Equal(t, testCase.def, property.Default.String, "%v", order)
				}
				if testCase.code == "" {
					assert.Empty(t, diags, "%v", order)
					assert.Empty(t, property.Unmodeled, "%v", order)
					continue
				}
				require.Len(t, diags, 1, "%v: %v", order, reported(diags))
				assert.Equal(t, testCase.code, diags[0].Code, "%v", order)
				assert.Len(t, property.Unmodeled, 1, "the declaration not taken is kept (%v)", order)
			}
		})
	}
}

// TestAllOf_ARedeclarationIsJudgedOnceTheComponentsHaveLowered pins that a
// field redeclared as two $refs to components declared after the composing
// schema is judged as it is when they are declared before it: two components
// declared alike, or a pair the merge does not narrow, are reported and kept. It
// compiles three arms: the components declared before the schema, and after it
// in either order of the two (#898).
func TestAllOf_ARedeclarationIsJudgedOnceTheComponentsHaveLowered(t *testing.T) {
	t.Parallel()
	p, q := "{$ref: '#/components/schemas/P'}", "{$ref: '#/components/schemas/Q'}"
	for _, testCase := range []struct {
		name, pdecl, qdecl string
		items              bool
		kind               ir.TypeKind
		code               string // the one diagnostic, or "" for none
	}{
		{"enums declared alike", "{type: string, enum: [a, b]}", "{type: string, enum: [a, b]}", false, ir.KindEnum, diag.DegradedConstruct},
		{"an integer beside a number", "{type: number}", "{type: integer}", false, ir.KindScalar, diag.DegradedConstruct},
		{"a string against an integer", "{type: string}", "{type: integer}", false, ir.KindScalar, diag.ConflictingRedecl},
		{"enums declared alike as list items", "{type: string, enum: [a, b]}", "{type: string, enum: [a, b]}", true, ir.KindList, diag.DegradedConstruct},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			a, b := p, q
			if testCase.items {
				a, b = "{type: array, items: "+p+"}", "{type: array, items: "+q+"}"
			}
			pq := "    P: " + testCase.pdecl + "\n    Q: " + testCase.qdecl + "\n"
			qp := "    Q: " + testCase.qdecl + "\n    P: " + testCase.pdecl + "\n"
			for i, lower := range []func() (*ir.Document, []ir.Diagnostic){
				func() (*ir.Document, []ir.Diagnostic) { return schema.LowerSpec(t, nonBareSpec(pq, a, b)) },
				func() (*ir.Document, []ir.Diagnostic) { return settledSpec(t, pq, a, b) },
				func() (*ir.Document, []ir.Diagnostic) { return settledSpec(t, qp, a, b) },
			} {
				doc, diags := lower()
				model, ok := doc.Types[componentID("T")].(*ir.Model)
				require.True(t, ok, "order %d", i)
				require.Len(t, model.Properties, 1, "order %d", i)
				property := model.Properties[0]

				assert.Equal(t, testCase.kind, doc.Types[property.Type.Target].Kind(), "order %d", i)
				if testCase.code == "" {
					assert.Empty(t, diags, "order %d", i)
					assert.Empty(t, property.Unmodeled, "order %d", i)
					continue
				}
				require.Len(t, diags, 1, "order %d", i)
				assert.Equal(t, testCase.code, diags[0].Code, "order %d", i)
				assert.Len(t, property.Unmodeled, 1, "the losing declaration is kept (order %d)", i)
			}
		})
	}
}

// TestAllOf_WhatAFieldKeepsOfItsDetailIsOrderFree compiles a field whose two
// declarations give an extension differently, alike in another, one promoting
// a deprecation from an extension, and one default spelled two ways. In either
// entry order the field keeps the later value of the extension and reports
// the other, names the heuristic behind its deprecation, and takes the default
// as the one value it is.
func TestAllOf_WhatAFieldKeepsOfItsDetailIsOrderFree(t *testing.T) {
	t.Parallel()
	a := "{type: number, default: 1, x-foo: 1, x-same: s}"
	b := "{type: number, default: 1.0, x-foo: 2, x-same: s, deprecated: true, x-deprecated-reason: use q}"
	for _, order := range [][2]string{{a, b}, {b, a}} {
		doc, diags := schema.LowerSpec(t, nonBareSpec("", order[0], order[1]))
		model, ok := doc.Types[componentID("T")].(*ir.Model)
		require.True(t, ok)
		require.Len(t, model.Properties, 1)
		property := model.Properties[0]
		later := "2"
		if order[1] == a {
			later = "1"
		}

		require.Contains(t, property.Unmodeled, "openapi:x-foo", "order %v", order)
		assert.Equal(t, ir.RawValue(later), property.Unmodeled["openapi:x-foo"].Value, "the later value remains")
		assert.Contains(t, property.Unmodeled, "openapi:x-same")
		assert.Contains(t, property.Unmodeled, "openapi:conflicting-redeclaration/components/schemas/T/allOf/0/properties/v",
			"the other declaration is kept verbatim")
		require.NotNil(t, property.Deprecation)
		assert.Equal(t, "use q", property.Deprecation.Message)
		assert.Equal(t, ir.Inferred("extension-promotion"), property.Provenance.Inferred, "the promoted deprecation stays marked")
		require.NotNil(t, property.Default)
		require.Len(t, diags, 1, "only the extension given differently is reported: %+v", diags)
		assert.Contains(t, diags[0].Message, "openapi:x-foo differently")
	}
}

// TestAllOf_ContainerMembersAreJudgedAsFieldsAre pins that two lists' members
// get the answer two fields of those types get. Enums sharing no value, one
// list never empty, are a conflict; the same lists both admitting the empty one
// overlap in it. Members judged only as a fallback for top-level fields were
// once left unrelated, which the merge reported as a pair it does not compare.
func TestAllOf_ContainerMembersAreJudgedAsFieldsAre(t *testing.T) {
	t.Parallel()
	stringSchema, number := "{type: array, items: {type: string, enum: [a]}%s}", "{type: array, items: {type: integer, enum: [1]}}"
	for _, testCase := range []struct {
		name, min string
		code      string
		sev       ir.Severity
	}{
		{"one list never empty", ", minItems: 1", diag.ConflictingRedecl, ir.SeverityWarning},
		{"both lists admitting the empty one", "", diag.DegradedConstruct, ir.SeverityInfo},
	} {
		for _, order := range [][2]string{{fmt.Sprintf(stringSchema, testCase.min), number}, {number, fmt.Sprintf(stringSchema, testCase.min)}} {
			_, diags := schema.LowerSpec(t, nonBareSpec("", order[0], order[1]))
			require.Len(t, diags, 1, "%s, order %v: %+v", testCase.name, order, diags)
			assert.Equal(t, testCase.code, diags[0].Code, "%s, order %v", testCase.name, order)
			assert.Equal(t, testCase.sev, diags[0].Severity, "%s, order %v", testCase.name, order)
			if testCase.code == diag.DegradedConstruct {
				assert.Contains(t, diags[0].Message, "whose values overlap", "%s, order %v", testCase.name, order)
			}
		}
	}
}

// TestAllOf_PrimitiveNarrowingIsLosslessInEitherOrder pins that a redeclaration
// narrowing a bare primitive (GitHub #598, #446) loses nothing: the narrower
// target wins in both entry orders, with no diagnostic and no Unmodeled entry, and
// the two orders merge to the same type.
func TestAllOf_PrimitiveNarrowingIsLosslessInEitherOrder(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, broad, narrow string
		want                ir.TypeID
	}{
		{"number and integer", "{type: number}", "{type: integer}", "type/primitive/integer"},
		{"integer and int32", "{type: integer}", "{type: integer, format: int32}", "type/primitive/int32"},
		{"string and date-time", "{type: string}", "{type: string, format: date-time}", "type/primitive/datetime_offset"},
		{"int32 and int64", "{type: integer, format: int64}", "{type: integer, format: int32}", "type/primitive/int32"},
		{"uri and string", "{type: string}", "{type: string, format: uri}", "type/primitive/url"},
		{"double and number", "{type: number}", "{type: number, format: double}", "type/primitive/float64"},
		{"uuid and string", "{type: string}", "{type: string, format: uuid}", "type/primitive/uuid"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			var merged [2]ir.TypeRef
			for i, spec := range []string{allOfConflictSpec(testCase.broad, testCase.narrow), allOfConflictSpec(testCase.narrow, testCase.broad)} {
				doc, diags := schema.LowerSpec(t, spec)
				openapitest.RequireNoErrorDiags(t, diags)
				assert.Empty(t, diags, "a narrowing draws no diagnostic (order %d)", i)
				model, ok := doc.Types[componentID("T")].(*ir.Model)
				require.True(t, ok)
				require.Len(t, model.Properties, 1)
				property := model.Properties[0]
				assert.Equal(t, testCase.want, property.Type.Target, "the narrower target wins (order %d)", i)
				for key := range property.Unmodeled {
					assert.NotContains(t, key, "openapi:conflicting-redeclaration", "nothing is kept (order %d)", i)
				}
				merged[i] = property.Type
			}
			assert.Empty(t, cmp.Diff(merged[0], merged[1]), "the merged type does not depend on entry order")
		})
	}
}

// nonBareSpec declares T with one property v written as schemaA in the first
// entry and schemaB in the second, after the components in extra.
func nonBareSpec(extra, schemaA, schemaB string) string {
	return openapitest.ComponentSpec(extra +
		"    T:\n" +
		"      allOf:\n" +
		"        - type: object\n" +
		"          properties: {v: " + schemaA + "}\n" +
		"        - type: object\n" +
		"          properties: {v: " + schemaB + "}\n")
}

// TestAllOf_EnumsAndListsNarrowToWhatTheyShare pins GitHub #1042 in both entry
// orders: an enum within another is the field's type, and a list whose element
// is narrower than a described list's is a list of the narrower element holding
// the description, minted for the field. A minItems or an x- extension on the
// broader list is adopted the same way. Nothing is kept or reported.
func TestAllOf_EnumsAndListsNarrowToWhatTheyShare(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, broad, narrow string
		check               func(t *testing.T, doc *ir.Document, target ir.TypeID)
	}{
		{"an enum within another", "{type: string, enum: [a, b]}", "{type: string, enum: [a]}",
			func(t *testing.T, doc *ir.Document, target ir.TypeID) {
				t.Helper()
				enum, ok := doc.Types[target].(*ir.Enum)
				require.True(t, ok)
				require.Len(t, enum.Members, 1)
				assert.Equal(t, "a", enum.Members[0].Value.String)
			}},
		{"a described list", "{type: array, description: d, items: {type: integer}}",
			"{type: array, items: {type: integer, format: int32}}",
			func(t *testing.T, doc *ir.Document, target ir.TypeID) {
				t.Helper()
				list, ok := doc.Types[target].(*ir.List)
				require.True(t, ok)
				assert.Equal(t, ir.TypeID("type/primitive/int32"), list.ElementType.Target)
				assert.Equal(t, "d", list.Docs.Description)
			}},
		{"a bounded list", "{type: array, minItems: 1, items: {type: integer}}",
			"{type: array, items: {type: integer, format: int32}}",
			func(t *testing.T, doc *ir.Document, target ir.TypeID) {
				t.Helper()
				list, ok := doc.Types[target].(*ir.List)
				require.True(t, ok)
				assert.Equal(t, ir.TypeID("type/primitive/int32"), list.ElementType.Target)
				assert.Equal(t, &ir.Constraints{MinItems: new(int64(1))}, list.Constraints)
			}},
		{"an extended list", "{type: array, x-kept: 1, items: {type: integer}}",
			"{type: array, items: {type: integer, format: int32}}",
			func(t *testing.T, doc *ir.Document, target ir.TypeID) {
				t.Helper()
				list, ok := doc.Types[target].(*ir.List)
				require.True(t, ok)
				assert.Equal(t, ir.TypeID("type/primitive/int32"), list.ElementType.Target)
				assert.Contains(t, list.Unmodeled, "openapi:x-kept")
			}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			for _, order := range [][2]string{{testCase.broad, testCase.narrow}, {testCase.narrow, testCase.broad}} {
				property, doc, diags := redeclared(t, order[0], order[1])
				assert.Empty(t, diags, "%v", order)
				assert.Empty(t, property.Unmodeled, "%v", order)
				testCase.check(t, doc, property.Type.Target)
			}
		})
	}
}

// TestAllOf_EnumsSharingSomeValuesIntersectInAnEnumOfThem pins the enum minted
// for two sharing only some values: it holds those, each member identified
// beneath it in the composed namespace, where irverify holds a member's ID.
func TestAllOf_EnumsSharingSomeValuesIntersectInAnEnumOfThem(t *testing.T) {
	t.Parallel()
	property, doc, diags := redeclared(t, "{type: string, enum: [a, b]}", "{type: string, enum: [b, c]}")

	assert.Empty(t, diags)
	require.Equal(t, ir.TypeID("type/composed/components/schemas/T/allOf/properties/v"), property.Type.Target)
	enum, ok := doc.Types[property.Type.Target].(*ir.Enum)
	require.True(t, ok)
	require.Len(t, enum.Members, 1)
	assert.Equal(t, "b", enum.Members[0].Value.String)
	assert.Equal(t, ir.EnumMemberID("enum-member/composed/components/schemas/T/allOf/properties/v/string:b"), enum.Members[0].ID)
	assert.Empty(t, validated(t, doc), "the minted enum's members live where irverify holds them")
	declared, ok := doc.Types["type/anonymous/components/schemas/T/allOf/0/properties/v"].(*ir.Enum)
	require.True(t, ok)
	assert.Equal(t, ir.EnumMemberID("enum-member/anonymous/components/schemas/T/allOf/0/properties/v/string:b"), declared.Members[1].ID,
		"the declared enum's members are as they were")
}

// TestAllOf_ADefaultIsJudgedByTheNodeTheFieldHolds pins a default written beside
// a list or an enum the field's node is built from: the list of int32 refuses a
// default past it, and the enum of the shared values one it cut, so each is
// reported and kept in either order rather than adopted when written first.
func TestAllOf_ADefaultIsJudgedByTheNodeTheFieldHolds(t *testing.T) {
	t.Parallel()
	for _, pair := range [][2]string{
		{"{type: array, description: d, items: {type: integer}, default: [5000000000]}", "{type: array, items: {type: integer, format: int32}}"},
		{"{type: string, enum: [a, b], default: a}", "{type: string, enum: [b, c]}"},
	} {
		for i, order := range [][2]string{{pair[0], pair[1]}, {pair[1], pair[0]}} {
			property, _, diags := redeclared(t, order[0], order[1])
			assert.Nil(t, property.Default, "%v", order)
			require.Len(t, diags, 1, "%v", order)
			assert.Equal(t, diag.DegradedConstruct, diags[0].Code, "%v", order)
			assert.Equal(t, fmt.Sprintf("/components/schemas/T/allOf/%d/properties/v", i), string(diags[0].Provenance.Pointer), "%v", order)
		}
	}
}

// TestAllOf_ADefaultItsOwnTypeRefusesIsNotAdoptedWhicheverDeclarationTheNodeCopies
// pins a default written against its own declaration's type, where the field's
// node is one the fold built: two lists of one enum, each holding a bound,
// intersect in a list whose element is the copy one declaration hoisted. The
// default lists a value the enum lacks, which that type refuses, so the field
// does not adopt it, and one info at the declaration that wrote it says so,
// whichever declaration that is and whichever the built list's element copies.
func TestAllOf_ADefaultItsOwnTypeRefusesIsNotAdoptedWhicheverDeclarationTheNodeCopies(t *testing.T) {
	t.Parallel()
	const items = "items: {type: string, enum: [x, y]}"
	valued, bare := "{type: array, maxItems: 5, default: [q, q, q], "+items+"}", "{type: array, minItems: 3, "+items+"}"
	for i, order := range [][2]string{{valued, bare}, {bare, valued}} {
		property, _, diags := redeclared(t, order[0], order[1])
		assert.Nil(t, property.Default, "%v", order)
		require.Len(t, diags, 1, "%v", order)
		assert.Equal(t, diag.DegradedConstruct, diags[0].Code, "%v", order)
		assert.Equal(t, fmt.Sprintf("/components/schemas/T/allOf/%d/properties/v", i), string(diags[0].Provenance.Pointer), "%v", order)
		assert.Contains(t, diags[0].Message, "admits the default", "%v", order)
	}
}

// TestAllOf_EnumsOfDifferentValueTypesAreJudgedByTheirValues pins GitHub #1654
// in both entry orders: an enum of integer within an enum of number is the
// field's type, and two each holding a value the other lacks intersect in an
// enum of what they share, of the narrower value type, with nothing reported or
// kept.
func TestAllOf_EnumsOfDifferentValueTypesAreJudgedByTheirValues(t *testing.T) {
	t.Parallel()
	const within = "{type: integer, enum: [1]}"
	for i, order := range [][2]string{{"{type: number, enum: [1, 2]}", within}, {within, "{type: number, enum: [1, 2]}"}} {
		property, _, diags := redeclared(t, order[0], order[1])
		assert.Empty(t, diags, "%v", order)
		assert.Empty(t, property.Unmodeled, "%v", order)
		want := fmt.Sprintf("type/anonymous/components/schemas/T/allOf/%d/properties/v", 1-i)
		assert.Equal(t, ir.TypeID(want), property.Type.Target, "%v: the enum of integer", order)
	}

	for _, order := range [][2]string{
		{"{type: number, enum: [1, 2.5]}", "{type: integer, enum: [1, 3]}"},
		{"{type: integer, enum: [1, 3]}", "{type: number, enum: [1, 2.5]}"},
	} {
		property, doc, diags := redeclared(t, order[0], order[1])
		assert.Empty(t, diags, "%v", order)
		require.Equal(t, ir.TypeID("type/composed/components/schemas/T/allOf/properties/v"), property.Type.Target, "%v", order)
		enum, ok := doc.Types[property.Type.Target].(*ir.Enum)
		require.True(t, ok, "%v", order)
		assert.Equal(t, ir.PrimitiveInteger, enum.ValueType, "%v", order)
		require.Len(t, enum.Members, 1, "%v", order)
		assert.Equal(t, ir.BigVal("1"), enum.Members[0].Value.Number, "%v", order)
		assert.Empty(t, validated(t, doc), "%v", order)
	}
}

// TestAllOf_AnAliasIntersectsAsTheNodeItNames pins GitHub #1672 in both entry
// orders: a component wrapping an enum or a list in an allOf, one only a $ref,
// and one beside a description, each intersect the enum or the list beside them
// as the node they name, in a node holding what the alias adds, with nothing
// reported or kept.
func TestAllOf_AnAliasIntersectsAsTheNodeItNames(t *testing.T) {
	t.Parallel()
	const components = `    L1: {type: array, items: {type: string, enum: [a, b, c]}}
    L2: {type: array, items: {type: string, enum: [b, c, d]}}
    E1: {type: string, enum: [a, b, c]}
    E2: {type: string, enum: [b, c, d]}
    Wrapped: {allOf: [{$ref: '#/components/schemas/L1'}]}
    WrappedE1: {allOf: [{$ref: '#/components/schemas/E1'}]}
    BareRef: {$ref: '#/components/schemas/E1'}
    Described: {$ref: '#/components/schemas/E1', description: d}
`
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	for _, testCase := range []struct {
		alias, other, docs string
		list               bool
	}{
		{alias: "Wrapped", other: "L2", list: true},
		{alias: "WrappedE1", other: "E2"},
		{alias: "BareRef", other: "E2"},
		{alias: "Described", other: "E2", docs: "d"},
	} {
		for _, order := range [][2]string{{ref(testCase.alias), ref(testCase.other)}, {ref(testCase.other), ref(testCase.alias)}} {
			doc, diags := settledSpec(t, components, order[0], order[1])
			openapitest.RequireNoErrorDiags(t, diags)
			assert.Empty(t, diags, "%v", order)
			property := propertyOf(t, doc, "T", "v")
			assert.Empty(t, property.Unmodeled, "%v", order)
			require.Equal(t, ir.TypeID("type/composed/components/schemas/T/allOf/properties/v"), property.Type.Target, "%v", order)
			target := property.Type.Target
			if testCase.list {
				list, ok := doc.Types[target].(*ir.List)
				require.True(t, ok, "%v", order)
				target = list.ElementType.Target
			}
			enum, ok := doc.Types[target].(*ir.Enum)
			require.True(t, ok, "%v", order)
			assert.Equal(t, []string{"b", "c"}, []string{enum.Members[0].Value.String, enum.Members[1].Value.String}, "%v", order)
			assert.Equal(t, testCase.docs, doc.Types[property.Type.Target].Common().Docs.Description, "%v", order)
			assert.Empty(t, validated(t, doc), "%v", order)
		}
	}
}

// TestAllOf_AnAliasIsJudgedByWhatItAdds pins, in both entry orders, what an
// alias adds to the node it names: docs read down its chain; a bound on an
// open enum, which no node of its kind holds, as written; one alias of the top
// type within the other; and null alone, so the node it names is within
// it, one adding docs too overlapping it, and one beside a wider node within
// it, the field admitting null where both uses do. A field keeping a type the
// other refuses reports it and keeps that one verbatim.
func TestAllOf_AnAliasIsJudgedByWhatItAdds(t *testing.T) {
	t.Parallel()
	const components = `    E1: {type: string, enum: [a, b, c], description: e1}
    E2: {type: string, enum: [b, c, d]}
    E3: {type: string, enum: [a, b, c, d]}
    Doc: {$ref: '#/components/schemas/E1', description: inner}
    Deep: {$ref: '#/components/schemas/Doc', title: outer}
    OE: {type: string, enum: [a, b, c], x-extensible-enum: true}
    OE2: {type: string, enum: [b, c, d], x-extensible-enum: true}
    KeepO: {$ref: '#/components/schemas/OE', maxLength: 5}
    Top: {}
    TopA: {$ref: '#/components/schemas/Top', description: d}
    NAny: {anyOf: [{$ref: '#/components/schemas/E1'}, {type: 'null'}]}
    DN: {$ref: '#/components/schemas/NAny', description: dn}
    M: {type: object, properties: {a: {type: string}}}
    MN: {anyOf: [{$ref: '#/components/schemas/M'}, {type: 'null'}]}
    L: {type: array, items: {type: string}}
    LN: {anyOf: [{$ref: '#/components/schemas/L'}, {type: 'null'}]}
`
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	for _, testCase := range []struct {
		alias, other string
		// want is the field's type, "" for a node the merge mints.
		want ir.TypeID
		docs ir.Docs
		// kept is whether the earlier declaration is reported and kept.
		kept bool
		// reports counts the findings past the one a kept declaration draws.
		reports int
	}{
		{alias: "Deep", other: "E2", docs: ir.Docs{Summary: "outer", Description: "inner"}},
		{alias: "KeepO", other: "OE2", kept: true},
		{alias: "TopA", other: "Top", want: componentID("TopA"), docs: ir.Docs{Description: "d"}},
		{alias: "NAny", other: "E1", want: componentID("E1"), docs: ir.Docs{Description: "e1"}},
		{alias: "MN", other: "M", want: componentID("M")},
		{alias: "LN", other: "L", want: componentID("L")},
		{alias: "NAny", other: "E3", want: componentID("NAny")},
	} {
		for _, order := range [][2]string{{ref(testCase.alias), ref(testCase.other)}, {ref(testCase.other), ref(testCase.alias)}} {
			doc, diags := settledSpec(t, components, order[0], order[1])
			openapitest.RequireNoErrorDiags(t, diags)
			property := propertyOf(t, doc, "T", "v")
			later := componentID(strings.TrimSuffix(strings.TrimPrefix(order[1], "{$ref: '#/components/schemas/"), "'}"))
			if testCase.kept {
				assert.Len(t, diags, 1+testCase.reports, "%v: the declaration the field refuses is reported", order)
				assert.Len(t, property.Unmodeled, 1, "%v: and kept", order)
				assert.Equal(t, later, property.Type.Target, "%v: the field keeps the later", order)
				continue
			}
			assert.Empty(t, diags, "%v", order)
			assert.Empty(t, property.Unmodeled, "%v", order)
			assert.False(t, property.Type.Nullable, "%v: one declaration refuses null", order)
			if testCase.want != "" {
				assert.Equal(t, testCase.want, property.Type.Target, "%v", order)
			} else {
				assert.Equal(t, ir.TypeID("type/composed/components/schemas/T/allOf/properties/v"), property.Type.Target, "%v", order)
			}
			if testCase.docs.Summary != "" || testCase.docs.Description != "" {
				assert.Equal(t, testCase.docs, doc.Types[property.Type.Target].Common().Docs, "%v", order)
			}
			assert.Empty(t, validated(t, doc), "%v", order)
		}
	}

	// DN and E1 each lend their own description, which the field reports, and
	// the declaration naming DN, which the field does not name, is kept.
	for _, order := range [][2]string{{ref("DN"), ref("E1")}, {ref("E1"), ref("DN")}} {
		doc, diags := settledSpec(t, components, order[0], order[1])
		openapitest.RequireNoErrorDiags(t, diags)
		property := propertyOf(t, doc, "T", "v")
		assert.Equal(t, componentID("E1"), property.Type.Target, "%v: E1 is narrower", order)
		assert.True(t, slices.ContainsFunc(diags, func(diagnostic ir.Diagnostic) bool {
			return strings.Contains(diagnostic.Message, "give its description differently")
		}), "%v: the descriptions are reported", order)
		assert.True(t, slices.ContainsFunc(slices.Collect(maps.Values(property.Unmodeled)), func(entry ir.UnmodeledEntry) bool {
			return strings.Contains(string(entry.Value), "schemas/DN")
		}), "%v: the declaration naming DN is kept", order)
	}
}

// TestAllOf_AFormatAloneIntersectsTheKindItNarrows pins a field declared as a
// string and as a schema writing a format alone: the two intersect at the
// format's primitive in either order, with no report of the fold, while a
// format of another kind's text leaves the two overlapping.
func TestAllOf_AFormatAloneIntersectsTheKindItNarrows(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		kind, format string
		want         ir.TypeID
	}{
		{"string", "uuid", ir.PrimitiveTypeID(ir.PrimitiveUUID)},
		{"integer", "int64", ir.PrimitiveTypeID(ir.PrimitiveInt64)},
	} {
		kind, format := "{type: "+testCase.kind+"}", "{format: "+testCase.format+"}"
		for _, order := range [][2]string{{kind, format}, {format, kind}} {
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(
				"    T: {allOf: [{properties: {f: "+order[0]+"}}, {properties: {f: "+order[1]+"}}]}\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			assert.Equal(t, testCase.want, propertyOf(t, doc, "T", "f").Type.Target, "%v", order)
			assert.Empty(t, propertyOf(t, doc, "T", "f").Unmodeled, "%v", order)
			for _, diagnostic := range diags {
				assert.Empty(t, diagnostic.Related, "%v: no fold report: %s", order, diagnostic.Message)
			}
		}
	}
}

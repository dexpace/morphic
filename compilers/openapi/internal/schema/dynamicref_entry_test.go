// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// dynamicSpelling is what a position writing an unexpanded $dynamicRef beside
// a conjunct lowered to: the kind of its node, what that node is a use of or
// composes, and the reason and value it keeps the $dynamicRef under.
type dynamicSpelling struct {
	Kind   ir.TypeKind
	Base   ir.TypeID
	Reason ir.UnmodeledReason
	Value  string
}

// dynamicSpellingOf reads typeDef as dynamicSpelling does.
func dynamicSpellingOf(t *testing.T, typeDef ir.TypeDef) dynamicSpelling {
	t.Helper()
	require.NotNil(t, typeDef)
	kept, ok := typeDef.Common().Unmodeled["openapi:$dynamicRef"]
	require.True(t, ok, "no $dynamicRef kept on %s", typeDef.Common().ID)
	out := dynamicSpelling{Kind: typeDef.Kind(), Reason: kept.Reason, Value: string(kept.Value)}
	switch n := typeDef.(type) {
	case *ir.Model:
		if n.Base != nil {
			out.Base = n.Base.Target
		}
	case *ir.Scalar:
		out.Base = n.Base.Target
	case *ir.Primitive, *ir.Union, *ir.Enum, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return out
}

// TestDynamicRefEntry_OnAnEntryLowersAsBesideTheAllOf pins a $dynamicRef no
// position expands, written on an allOf entry and beside the allOf: it masks
// no kind in either spelling (docs/compilers/openapi.md#allof-refinement), so
// over an object the two are one Model over it, over a string or the top type
// one use of it, each keeping the $dynamicRef, whatever its anchor names, at a
// component and at an array's items.
func TestDynamicRefEntry_OnAnEntryLowersAsBesideTheAllOf(t *testing.T) {
	t.Parallel()
	targets := map[string]ir.TypeKind{"Obj": ir.KindModel, "Str": ir.KindScalar, "Any": ir.KindScalar}
	for _, anchor := range []string{"str", "obj"} {
		var schemas strings.Builder
		schemas.WriteString("    Obj: {type: object, properties: {a: {type: string}}}\n    Str: {type: string}\n    Any: {}\n" +
			"    AnchorStr: {$dynamicAnchor: str, type: string}\n    AnchorObj: {$dynamicAnchor: obj, type: object}\n")
		for target := range targets {
			ref := "{$ref: '#/components/schemas/" + target + "'}"
			schemas.WriteString("    Entry" + target + ": {allOf: [" + ref + ", {$dynamicRef: '#" + anchor + "'}]}\n" +
				"    Beside" + target + ": {allOf: [" + ref + "], $dynamicRef: '#" + anchor + "'}\n" +
				"    EntryItems" + target + ": {type: array, items: {allOf: [" + ref + ", {$dynamicRef: '#" + anchor + "'}]}}\n" +
				"    BesideItems" + target + ": {type: array, items: {allOf: [" + ref + "], $dynamicRef: '#" + anchor + "'}}\n")
		}
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", schemas.String()))
		openapitest.RequireNoErrorDiags(t, diags)
		for target, kind := range targets {
			entry := dynamicSpellingOf(t, typeByName(doc, "Entry"+target))
			assert.Equal(t, dynamicSpellingOf(t, typeByName(doc, "Beside"+target)), entry, "%s over %s", anchor, target)
			assert.Equal(t, kind, entry.Kind, "%s over %s", anchor, target)
			assert.Equal(t, componentID(target), entry.Base, "%s over %s", anchor, target)
			assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, "%s over %s", anchor, target)
			items := dynamicSpellingOf(t, doc.Types[ir.TypeID("type/anonymous/components/schemas/EntryItems"+target+"/items")])
			assert.Equal(t, dynamicSpellingOf(t, doc.Types[ir.TypeID("type/anonymous/components/schemas/BesideItems"+target+"/items")]), items,
				"%s over %s at items", anchor, target)
		}
	}
}

// TestDynamicRefEntry_EachReportNamesTheReadingThatDrewIt pins the two reports
// an allOf entry's $dynamicRef draws where its composition keeps it and a
// reference reads the entry alone, expanding it: each names its reading, the
// entry of the allOf and the target of the least $ref landing on the entry, or
// of a reference where a discriminator's mapping alone names it, so the two do
// not contradict (docs/compilers/openapi.md#allof-refinement).
func TestDynamicRefEntry_EachReportNamesTheReadingThatDrewIt(t *testing.T) {
	t.Parallel()
	const anchored = "    M: {$dynamicAnchor: m, type: object, properties: {k: {type: string}}}\n" +
		"    Q: {allOf: [{type: object, properties: {a: {type: string}}}, {$dynamicRef: '#m'}]}\n"
	for _, testCase := range []struct {
		name, reader, reading string
	}{
		{"by two $refs", "    Z: {$ref: '#/components/schemas/Q/allOf/1'}\n    Y: {$ref: '#/components/schemas/Q/allOf/1'}\n",
			`read alone as the target of the $ref at "/components/schemas/Y", expanded to`},
		{"by a mapping", "    U: {type: object, properties: {k: {type: string}}, discriminator: {propertyName: k, " +
			"mapping: {x: '#/components/schemas/Q/allOf/1'}}}\n", "read alone as the target of a reference, expanded to"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", anchored+testCase.reader))
			at := "/components/schemas/Q/allOf/1/$dynamicRef"
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DynamicRefExpanded, ir.SeverityInfo, at), testCase.reading)
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at),
				"read as an entry of this allOf, was not expanded")
		})
	}
}

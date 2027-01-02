// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// besideRefSpellings are the ways a schema writes keywords k beside a $ref to
// T, in every placement openapitest.Spellings gives.
func besideRefSpellings(k string) map[string]string { return openapitest.Spellings(refTo("T"), k) }

// requireOneDocument holds the four spellings of k beside a $ref to the target,
// at each of the sites given, to one document up to the entries' pointers and,
// where chosen names a keyword, up to the key the value set it writes is kept
// under: its own beside the $ref or the allOf, its entry's on an entry.
func requireOneDocument(t *testing.T, sites []conjSite, target, k, chosen string) {
	t.Helper()
	spellings := besideRefSpellings(k)
	written := func(site conjSite, schema string) documentView {
		doc, diags := compileAnnotationSpec(t, "conjunction", site.write("3.1.0", schema, target))
		require.NotNil(t, doc)
		if chosen != "" {
			keptSetAsBeside(t, doc, chosen)
		}
		return writtenOf(t, site, doc, diags)
	}
	for _, site := range sites {
		want := written(site, spellings["Flat"])
		for name, schema := range spellings {
			got := written(site, schema)
			assert.Empty(t, cmp.Diff(want, got, cmp.AllowUnexported(documentView{})), "%s, %s (-want +got)", site.name, name)
		}
	}
}

// disjointSets are value keywords that leave their conjunction with a $ref to T
// no value, each beside the target it is written over. Where the keywords'
// value sets share no member, chosen names the one the closed empty Enum
// chooses, which it keeps beside every other set; bottom says they are a const
// and an enum of two value types, which no Enum types.
var disjointSets = map[string]struct {
	target, keywords, chosen string
	bottom                   bool
}{
	"a const and an enum sharing no value": {"T: {type: string}", "const: z, enum: [a]", "const", false},
	"a const outside its type":             {"T: {type: string}", "type: integer, const: z", "", false},
	"an enum outside its type":             {"T: {type: string}", "type: integer, enum: [a]", "", false},
	"two enums sharing no member":          {"T: {type: string, enum: [a]}", "enum: [b]", "enum", false},
	"a const and an enum over an object":   {"T: {type: object}", "const: z, enum: [a]", "", false},
	"a const and an enum over a union":     {"T: {oneOf: [{type: string}, {type: integer}]}", "const: 1, enum: [a]", "", true},
	"a const beside a union of another kind": {"T: {oneOf: [{type: string}, {type: integer}]}",
		"const: 1, oneOf: [{type: string}, {type: boolean}]", "", false},
	"an enum beside a union of another kind": {"T: {oneOf: [{type: string}, {type: integer}]}",
		"enum: [1], oneOf: [{type: string}, {type: boolean}]", "", false},
}

// requireTheBottomInEverySpelling holds each of the four spellings of keywords
// beside a $ref to target to the bottom: a closed Model with no member keeping
// the const and the enum once each, with the one warning at the position.
func requireTheBottomInEverySpelling(t *testing.T, name, target, keywords string) {
	t.Helper()
	for spelling, schema := range besideRefSpellings(keywords) {
		doc, diags := compileUnrefused(t, conjSites[0].write("3.1.0", schema, target))
		model, ok := kindNode(t, doc, componentID("Use")).(*ir.Model)
		if !assert.True(t, ok, "%s, %s: the bottom", name, spelling) {
			continue
		}
		assert.Empty(t, model.Properties, "%s, %s", name, spelling)
		assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode, "%s, %s", name, spelling)
		for _, keyword := range []string{"const", "enum"} {
			assert.Equal(t, 1, keptNaming(doc, keyword), "%s, %s: %s is kept once", name, spelling, keyword)
		}
		assert.Equal(t, []ir.Severity{ir.SeverityWarning}, diagsAt(diags, diag.UnsatisfiableSchema, "/components/schemas/Use"),
			"%s, %s", name, spelling)
	}
}

// TestRefConjunction_AnEntrysValueSetLowersAsBesideItsRef holds the four
// spellings of value keywords leaving the conjunction no value beside a $ref to
// one document at every site: the value set the dispatch among competing
// keywords picks, never a Model, the rest kept and reported alike. Value sets
// sharing no member are the closed empty Enum keeping each set once, the chosen
// one under the key it is written at, so the spellings differ by that key
// alone. A const and an enum of two value types are the bottom, which keeps
// each keyword where it is written.
func TestRefConjunction_AnEntrysValueSetLowersAsBesideItsRef(t *testing.T) {
	t.Parallel()
	for name, tc := range disjointSets {
		if tc.bottom {
			requireTheBottomInEverySpelling(t, name, tc.target, tc.keywords)
			continue
		}
		requireOneDocument(t, conjSites, tc.target, tc.keywords, tc.chosen)
		for spelling, schema := range besideRefSpellings(tc.keywords) {
			doc, _ := compileUnrefused(t, conjSites[0].write("3.1.0", schema, tc.target))
			switch node := kindNode(t, doc, componentID("Use")).(type) {
			case *ir.Enum:
				if tc.chosen != "" {
					assert.Empty(t, node.Members, "%s, %s: the sets share no member", name, spelling)
					assert.True(t, node.Closed, "%s, %s", name, spelling)
					for _, keyword := range []string{"const", "enum"} {
						if strings.Contains(tc.keywords, keyword+":") {
							assert.Equal(t, 1, keptNaming(doc, keyword), "%s, %s: %s is kept once", name, spelling, keyword)
						}
					}
				}
			case *ir.Literal:
				assert.Empty(t, tc.chosen, "%s, %s: sets sharing no member are no Literal", name, spelling)
			case nil, *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Union, *ir.List, *ir.Map, *ir.Tuple, *ir.External, *ir.Any:
				t.Errorf("%s, %s: the entry lowers to %T, not the value set chosen", name, spelling, node)
			default:
			}
		}
	}
}

// TestRefConjunction_AnEntrysValueSetLowersAlikeInEitherOrder holds an allOf
// writing such value keywords on the entry before its $ref and after it to
// one document at every site.
func TestRefConjunction_AnEntrysValueSetLowersAlikeInEitherOrder(t *testing.T) {
	t.Parallel()
	const ref = "{$ref: '#/components/schemas/T'}"
	for name, tc := range disjointSets {
		for _, site := range conjSites {
			first := writtenAnyway(t, site, tc.target, "{allOf: [{"+tc.keywords+"}, "+ref+"]}")
			last := writtenAnyway(t, site, tc.target, "{allOf: ["+ref+", {"+tc.keywords+"}]}")
			assert.Empty(t, cmp.Diff(first, last, cmp.AllowUnexported(documentView{})), "%s, %s", site.name, name)
		}
	}
}

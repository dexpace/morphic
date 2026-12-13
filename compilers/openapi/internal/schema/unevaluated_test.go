// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// manyEntries is an allOf list of n inline entries, each naming one property.
func manyEntries(n int) string {
	entries := make([]string, n)
	for i := range entries {
		entries[i] = "{properties: {p" + strings.Repeat("x", i%3) + ": {type: string}}}"
	}
	return "[" + strings.Join(entries, ", ") + "]"
}

// manyBranches is a oneOf list of n branches, each requiring its own tag.
func manyBranches(n int) string {
	branches := make([]string, n)
	for i := range branches {
		branches[i] = "{type: object, properties: {t: {const: v" + strings.Repeat("v", i) + "}}, required: [t]}"
	}
	return "[" + strings.Join(branches, ", ") + "]"
}

// TestUnevaluated_TheScopeIsReadToItsBound pins the reading of the scope
// of an unevaluated keyword: a schema two entries bring is read once, and a
// scope past maxUnevaluatedScope schemas, a oneOf's branches among them, meets
// an evaluator the IR does not type, keeping the keyword, as do a oneOf whose
// branches share a tag value, require tags of other names or land on nothing,
// a dynamic reference no position expands, an allOf entry beside another
// conjunct among them, or an allOf kept whole past the flattening depth. One
// expanding is read through, and disjoint tags close their variants.
func TestUnevaluated_TheScopeIsReadToItsBound(t *testing.T) {
	t.Parallel()
	const body = "type: object, properties: {k: {type: string}}, "
	for _, testCase := range []struct {
		name, schema string
		kept         bool
	}{
		{"one schema two entries bring", "{allOf: [{$ref: '#/components/schemas/O'}, {$ref: '#/components/schemas/O'}], unevaluatedProperties: false}", false},
		{"a scope at the bound", "{allOf: " + manyEntries(255) + ", unevaluatedProperties: false}", false},
		{"a scope past the bound", "{allOf: " + manyEntries(256) + ", unevaluatedProperties: false}", true},
		{"branches at the bound", "{" + body + "oneOf: " + manyBranches(255) + ", unevaluatedProperties: false}", false},
		{"branches past the bound", "{" + body + "oneOf: " + manyBranches(256) + ", unevaluatedProperties: false}", true},
		{"branches past the tag bound", "{" + body + "oneOf: " + manyBranches(257) + ", unevaluatedProperties: false}", true},
		{"branches sharing a tag value", "{" + body + "oneOf: [{type: object, properties: {t: {enum: [a, c]}}, required: [t]}, " +
			"{type: object, properties: {t: {enum: [a]}}, required: [t]}], unevaluatedProperties: false}", true},
		{"branches requiring tags of other names", "{" + body + "oneOf: [{type: object, properties: {t: {const: a}}, required: [t]}, " +
			"{type: object, properties: {u: {const: b}, t: false}, required: [u, t]}], unevaluatedProperties: false}", true},
		{"an unexpanded dynamic reference", "{allOf: [{$dynamicRef: '#node'}, {type: object, properties: {k: {type: string}}}], unevaluatedProperties: false}", true},
		{"a reference to an expanding dynamic reference", "{allOf: [{$ref: '#/components/schemas/Dyn'}, {type: object, properties: {k: {type: string}}}], unevaluatedProperties: false}", false},
		{"a dynamic reference expanding in place", "{allOf: [{$ref: '#/components/schemas/InPlace'}, {type: object, properties: {k: {type: string}}}], unevaluatedProperties: false}", false},
		{"an allOf past the flattening depth", "{allOf: [{$ref: '#/components/schemas/Deep'}, {type: object, properties: {k: {type: string}}}], unevaluatedProperties: false}", true},
		{"a branch landing on nothing", "{" + body + "oneOf: [{$ref: '#/components/schemas/Missing'}, " +
			"{type: object, properties: {t: {const: b}}, required: [t]}], unevaluatedProperties: false}", true},
		{"a branch whose references loop", "{" + body + "oneOf: [{$ref: '#/components/schemas/Loop'}, " +
			"{type: object, properties: {t: {const: b}}, required: [t]}], unevaluatedProperties: false}", true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    O: {type: object, properties: {o: {type: string}}}\n"+
				"    Loop: {$ref: '#/components/schemas/Pool'}\n    Pool: {$ref: '#/components/schemas/Loop'}\n"+
				"    N: {$dynamicAnchor: node, type: object, properties: {n: {type: string}}}\n"+
				"    Dyn: {$dynamicRef: '#node'}\n    InPlace: {allOf: [{$dynamicRef: '#node'}]}\n"+
				"    Deep: "+strings.Repeat("{allOf: [", 40)+"{type: object}"+strings.Repeat("]}", 40)+"\n    S: "+testCase.schema+"\n"))
			node := typeByName(doc, "S")
			require.NotNil(t, node)
			_, kept := node.Common().Unmodeled["openapi:unevaluated"]
			assert.Equal(t, testCase.kept, kept, "%s keeps the keyword", testCase.name)
		})
	}
}

// TestUnevaluated_ACatchAllReadsTheMembersTheCompositionLeaves pins an
// unevaluatedProperties schema as the catch-all: a composition bringing one
// schema twice is read once, and one whose entry writes an additionalProperties
// or an unevaluatedProperties, inline or through a $ref, each evaluating every
// member its own schema leaves, leaves it saying nothing, kept.
func TestUnevaluated_ACatchAllReadsTheMembersTheCompositionLeaves(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    O: {type: object, properties: {o: {type: string}}}
    Open: {type: object, unevaluatedProperties: true}
    Twice: {allOf: [{$ref: '#/components/schemas/O'}, {$ref: '#/components/schemas/O'}], unevaluatedProperties: {type: integer}}
    Entry: {allOf: [{$ref: '#/components/schemas/O'}, {additionalProperties: {type: string}}], unevaluatedProperties: {type: integer}}
    Nested:
      type: object
      properties: {foo: {type: string}}
      allOf: [{unevaluatedProperties: true}]
      unevaluatedProperties: {type: string, maxLength: 2}
    NestedSchema: {type: object, allOf: [{unevaluatedProperties: {type: string}}], unevaluatedProperties: {type: integer}}
    Composed: {allOf: [{$ref: '#/components/schemas/Open'}], unevaluatedProperties: {type: integer}}
    Wide: {allOf: `+manyEntries(256)+`, unevaluatedProperties: {type: integer}}
`))
	twice, ok := typeByName(doc, "Twice").(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, twice.AdditionalProperties)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInteger), twice.AdditionalProperties.Value.Target)
	assert.NotContains(t, twice.Unmodeled, "openapi:unevaluated")
	for _, name := range []string{"Entry", "Nested", "NestedSchema", "Composed", "Wide"} {
		assert.Contains(t, typeByName(doc, name).Common().Unmodeled, "openapi:unevaluated", name)
	}
}

// TestUnevaluated_TheScopeReadsThroughEachReferenceAndBranch pins the scope
// of an unevaluated keyword through a schema writing its reference alone, a
// $ref or an expanded $dynamicRef, in the allOf and the beside spellings and
// as a catch-all, and through the branches of a oneOf, a branch's chain of
// references included: an if the scope lands on there keeps the keyword, as
// written directly; branches requiring disjoint tags through a chain close the
// model as written directly.
func TestUnevaluated_TheScopeReadsThroughEachReferenceAndBranch(t *testing.T) {
	t.Parallel()
	const ref = "$ref: '#/components/schemas/"
	conditional := "{type: object, required: [k], properties: {k: {const: a}, x: {type: string}}, if: {required: [x]}, then: {properties: {w: {type: integer}}}}"
	plain := "{type: object, required: [k], properties: {k: {const: a}, x: {type: string}}}"
	for name, testCase := range map[string]struct {
		branch string
		kept   map[string]bool
	}{
		"an if the scope lands on": {conditional, map[string]bool{
			"AllOfRef": true, "BesideRef": true, "CatchAll": true, "DynamicRef": true, "Direct": true, "Branches": true, "BranchChain": true,
		}},
		"disjoint tags": {plain, map[string]bool{"Branches": false, "BranchChain": false}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
				"    T: "+testCase.branch+"\n"+
				"    TB: {type: object, required: [k], properties: {k: {const: b}, y: {type: string}}}\n"+
				"    R: {"+ref+"T'}\n    RB: {"+ref+"TB'}\n    DR: {$dynamicRef: '#/components/schemas/T'}\n"+
				"    Base: {type: object, properties: {z: {type: string}}, oneOf: [{"+ref+"T'}, {"+ref+"TB'}]}\n"+
				"    BaseChain: {type: object, properties: {z: {type: string}}, oneOf: [{"+ref+"R'}, {"+ref+"RB'}]}\n"+
				"    AllOfRef: {allOf: [{"+ref+"R'}], unevaluatedProperties: false}\n"+
				"    BesideRef: {"+ref+"R', unevaluatedProperties: false}\n"+
				"    CatchAll: {"+ref+"R', unevaluatedProperties: {type: string}}\n"+
				"    DynamicRef: {allOf: [{"+ref+"DR'}], unevaluatedProperties: false}\n"+
				"    Direct: {allOf: [{"+ref+"T'}], unevaluatedProperties: false}\n"+
				"    Branches: {allOf: [{"+ref+"Base'}], unevaluatedProperties: false}\n"+
				"    BranchChain: {allOf: [{"+ref+"BaseChain'}], unevaluatedProperties: false}\n"))
			for schema, kept := range testCase.kept {
				model, ok := typeByName(doc, schema).(*ir.Model)
				require.True(t, ok, schema)
				_, keeps := model.Unmodeled["openapi:unevaluated"]
				assert.Equal(t, kept, keeps, "%s keeps the keyword", schema)
				if kept {
					assert.Equal(t, ir.AdditionalUnspecified, model.Additional, "%s closes nothing", schema)
					assert.Nil(t, model.AdditionalProperties, "%s types no catch-all", schema)
				} else {
					assert.Equal(t, ir.AdditionalClosedAfterComposition, model.Additional, "%s closes after composition", schema)
				}
			}
		})
	}
}

// TestUnevaluated_OneOfExclusiveMemoizesAndBoundsSteps pins that
// oneOfExclusive and requiredTags reuse memoized results across multiple
// wrappers referencing the same oneOf, handle branches with unequal tag map
// sizes or no required list, and fall back to keeping unevaluatedProperties
// verbatim when total tag-value comparison steps exceed the step budget.
func TestUnevaluated_OneOfExclusiveMemoizesAndBoundsSteps(t *testing.T) {
	t.Parallel()
	t.Run("memoized across wrappers and unequal tag maps", func(t *testing.T) {
		t.Parallel()
		var spec strings.Builder
		spec.WriteString("    Base: {type: object, properties: {z: {type: string}}, oneOf: [" +
			"{type: object, required: [k, m], properties: {k: {const: a}, m: {const: x}, opt: {type: string}}}, " +
			"{type: object, required: [k], properties: {k: {const: b}}}]}\n")
		spec.WriteString("    NoRequired: {type: object, properties: {z: {type: string}}, oneOf: [" +
			"{type: object, properties: {k: {const: a}}}, " +
			"{type: object, required: [k], properties: {k: {const: b}}}], unevaluatedProperties: false}\n")
		for i := range 20 {
			name := "W" + strings.Repeat("a", i+1)
			spec.WriteString("    " + name + ": {allOf: [{$ref: '#/components/schemas/Base'}], unevaluatedProperties: false}\n")
		}
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", spec.String()))
		openapitest.RequireNoErrorDiags(t, diags)
		for i := range 20 {
			name := "W" + strings.Repeat("a", i+1)
			model, ok := typeByName(doc, name).(*ir.Model)
			require.True(t, ok, name)
			assert.NotContains(t, model.Unmodeled, "openapi:unevaluated", name)
			assert.Equal(t, ir.AdditionalClosedAfterComposition, model.Additional, name)
		}
		noRequired := typeByName(doc, "NoRequired")
		require.NotNil(t, noRequired)
		assert.Contains(t, noRequired.Common().Unmodeled, "openapi:unevaluated",
			"a branch without required properties cannot prove exclusivity")
	})

	t.Run("step budget exhaustion keeps unevaluatedProperties verbatim", func(t *testing.T) {
		t.Parallel()
		// 40 disjoint branches each listing 100 enum values requires
		// 40*39/2 * 100 = 78,000 comparison steps, exceeding maxOneOfExclusiveSteps (65,536).
		branches := make([]string, 40)
		for i := range branches {
			members := make([]string, 100)
			for j := range members {
				members[j] = "b" + strings.Repeat("x", i%5+1) + string(rune('a'+i/5)) + "_" + strings.Repeat("y", j%10+1) + string(rune('a'+j/10))
			}
			branches[i] = "{type: object, required: [t], properties: {t: {enum: [" + strings.Join(members, ", ") + "]}}}"
		}
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
			"    Heavy: {type: object, properties: {k: {type: string}}, oneOf: ["+strings.Join(branches, ", ")+"], unevaluatedProperties: false}\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		heavy := typeByName(doc, "Heavy")
		require.NotNil(t, heavy)
		assert.Contains(t, heavy.Common().Unmodeled, "openapi:unevaluated",
			"exhausting maxOneOfExclusiveSteps must conservatively keep unevaluatedProperties verbatim")
	})
}

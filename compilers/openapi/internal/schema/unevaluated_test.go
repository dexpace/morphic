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
					assert.Equal(t, ir.AdditionalUnspecified, model.AdditionalPropertiesMode, "%s closes nothing", schema)
					assert.Nil(t, model.AdditionalProperties, "%s types no catch-all", schema)
				} else {
					assert.Equal(t, ir.AdditionalClosedAfterComposition, model.AdditionalPropertiesMode, "%s closes after composition", schema)
				}
			}
		})
	}
}

// exactStepBudgetOneOf builds a 33-branch oneOf spending exactly 65536 steps
// when extraStep is false (32*31/2 * 128 + 32 * 64 = 65536) and 65537 steps
// when extraStep is true (adding one shared const tag on the last two branches).
func exactStepBudgetOneOf(extraStep bool) string {
	branches := make([]string, 33)
	for i := range 32 {
		members := make([]string, 128)
		for j := range members {
			members[j] = fmt.Sprintf("b%02d_%03d", i, j)
		}
		if extraStep && i == 31 {
			branches[i] = "{type: object, required: [a, t], properties: {a: {const: shared}, t: {enum: [" + strings.Join(members, ", ") + "]}}}"
			continue
		}
		branches[i] = "{type: object, required: [t], properties: {t: {enum: [" + strings.Join(members, ", ") + "]}}}"
	}
	tailMembers := make([]string, 64)
	for j := range tailMembers {
		tailMembers[j] = fmt.Sprintf("tail_%03d", j)
	}
	if extraStep {
		branches[32] = "{type: object, required: [a, t], properties: {a: {const: shared}, t: {enum: [" + strings.Join(tailMembers, ", ") + "]}}}"
	} else {
		branches[32] = "{type: object, required: [t], properties: {t: {enum: [" + strings.Join(tailMembers, ", ") + "]}}}"
	}
	return "[" + strings.Join(branches, ", ") + "]"
}

// TestUnevaluated_OneOfExclusiveMemoizesAndBoundsSteps pins that
// oneOfExclusive and requiredTags reuse memoized results across multiple
// wrappers referencing the same oneOf, check narrow tags deterministically
// regardless of property order, and hit the exact 65536 vs 65537 step budget
// boundary.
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
			assert.Equal(t, ir.AdditionalClosedAfterComposition, model.AdditionalPropertiesMode, name)
		}
		noRequired := typeByName(doc, "NoRequired")
		require.NotNil(t, noRequired)
		assert.Contains(t, noRequired.Common().Unmodeled, "openapi:unevaluated",
			"a branch without required properties cannot prove exclusivity")
	})

	t.Run("exact step budget boundary 65536 closes and 65537 degrades", func(t *testing.T) {
		t.Parallel()
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
			"    AtBudgetBase: {type: object, properties: {k: {type: string}}, oneOf: "+exactStepBudgetOneOf(false)+"}\n"+
				"    PastBudgetBase: {type: object, properties: {k: {type: string}}, oneOf: "+exactStepBudgetOneOf(true)+"}\n"+
				"    AtBudget: {allOf: [{$ref: '#/components/schemas/AtBudgetBase'}], unevaluatedProperties: false}\n"+
				"    PastBudget: {allOf: [{$ref: '#/components/schemas/PastBudgetBase'}], unevaluatedProperties: false}\n"))
		openapitest.RequireNoErrorDiags(t, diags)

		atBudget, ok := typeByName(doc, "AtBudget").(*ir.Model)
		require.True(t, ok)
		assert.NotContains(t, atBudget.Unmodeled, "openapi:unevaluated",
			"65536 steps stays within maxOneOfExclusiveSteps and closes after composition")
		assert.Equal(t, ir.AdditionalClosedAfterComposition, atBudget.AdditionalPropertiesMode)

		pastBudget, ok := typeByName(doc, "PastBudget").(*ir.Model)
		require.True(t, ok)
		assert.Contains(t, pastBudget.Unmodeled, "openapi:unevaluated",
			"65537 steps exceeds maxOneOfExclusiveSteps and keeps unevaluatedProperties verbatim")
		assert.Equal(t, ir.AdditionalUnspecified, pastBudget.AdditionalPropertiesMode)
	})

	t.Run("near-budget multi-property oneOf is deterministic across runs and property orders", func(t *testing.T) {
		t.Parallel()
		sharedMembers := make([]string, 100)
		for i := range sharedMembers {
			sharedMembers[i] = fmt.Sprintf("shared_%03d", i)
		}
		sharedEnum := strings.Join(sharedMembers, ", ")
		buildSpec := func(sharedFirst, reverseBranches bool) string {
			branches := make([]string, 40)
			for i := range branches {
				props := fmt.Sprintf("z_tag: {const: b%02d}, a_shared: {enum: [%s]}", i, sharedEnum)
				req := "[z_tag, a_shared]"
				if sharedFirst {
					props = fmt.Sprintf("a_shared: {enum: [%s]}, z_tag: {const: b%02d}", sharedEnum, i)
					req = "[a_shared, z_tag]"
				}
				branches[i] = "{type: object, required: " + req + ", properties: {" + props + "}}"
			}
			if reverseBranches {
				slices.Reverse(branches)
			}
			return openapitest.ComponentSpecVer("3.1.0",
				"    MultiBase: {type: object, properties: {k: {type: string}}, oneOf: ["+strings.Join(branches, ", ")+"]}\n"+
					"    Multi: {allOf: [{$ref: '#/components/schemas/MultiBase'}], unevaluatedProperties: false}\n")
		}

		baselineDoc, baselineDiags := parseFull(t, buildSpec(true, false))
		openapitest.RequireNoErrorDiags(t, baselineDiags)
		baselineModel, ok := typeByName(baselineDoc, "Multi").(*ir.Model)
		require.True(t, ok)
		assert.NotContains(t, baselineModel.Unmodeled, "openapi:unevaluated")
		assert.Equal(t, ir.AdditionalClosedAfterComposition, baselineModel.AdditionalPropertiesMode)
		baselineJSON, err := json.Marshal(baselineModel, json.Deterministic(true))
		require.NoError(t, err)

		for run := range 8 {
			for _, sharedFirst := range []bool{true, false} {
				doc, diags := parseFull(t, buildSpec(sharedFirst, false))
				openapitest.RequireNoErrorDiags(t, diags)
				model, isModel := typeByName(doc, "Multi").(*ir.Model)
				require.True(t, isModel)
				assert.NotContains(t, model.Unmodeled, "openapi:unevaluated")
				assert.Equal(t, ir.AdditionalClosedAfterComposition, model.AdditionalPropertiesMode)
				gotJSON, marshalErr := json.Marshal(model, json.Deterministic(true))
				require.NoError(t, marshalErr)
				assert.Empty(t, cmp.Diff(string(baselineJSON), string(gotJSON)),
					"run %d sharedFirst=%v (-want +got)", run, sharedFirst)
			}
		}

		reversedDoc, reversedDiags := parseFull(t, buildSpec(true, true))
		openapitest.RequireNoErrorDiags(t, reversedDiags)
		reversedModel, ok := typeByName(reversedDoc, "Multi").(*ir.Model)
		require.True(t, ok)
		assert.NotContains(t, reversedModel.Unmodeled, "openapi:unevaluated")
		assert.Equal(t, ir.AdditionalClosedAfterComposition, reversedModel.AdditionalPropertiesMode)
	})
}

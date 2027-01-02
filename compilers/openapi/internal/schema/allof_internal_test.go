// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/ir"
)

// TestAllOfEntries_DepthCapKeepsWrapperVerbatim pins the bound on flattening: a
// chain of wrappers as deep as the cap is flattened whole, and one level more
// cuts the read of the kinds, so the position is the top type keeping its
// allOf whole, beside the report at the wrapper at the cap, which blames the
// depth, not allOf.
func TestAllOfEntries_DepthCapKeepsWrapperVerbatim(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name     string
		wrappers int
		flat     bool
	}{
		{"at the cap", schemaast.MaxFlattenDepth, true},
		{"one past the cap", schemaast.MaxFlattenDepth + 1, false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			var builder strings.Builder
			builder.WriteString("    A: {type: object, properties: {a: {type: string}}}\n    M:\n      allOf:\n")
			for i := range testCase.wrappers {
				builder.WriteString(strings.Repeat("  ", i) + "        - allOf:\n")
			}
			builder.WriteString(strings.Repeat("  ", testCase.wrappers) + "        - {$ref: '#/components/schemas/A'}\n")

			doc, diags := LowerSpec(t, openapitest.ComponentSpec(builder.String()))
			openapitest.RequireNoErrorDiags(t, diags)
			node := doc.Types[ir.TypeID("type/openapi/components/schemas/M")]
			if testCase.flat {
				model, ok := node.(*ir.Model)
				require.True(t, ok, "M should be a model")
				require.NotNil(t, model.Base, "the ref at the bottom is classified")
				assert.Equal(t, ir.TypeID("type/openapi/components/schemas/A"), model.Base.Target)
				assert.Empty(t, model.Unmodeled)
				return
			}
			top, ok := node.(*ir.Scalar)
			require.True(t, ok, "M is the top type; got %T", node)
			require.NotNil(t, top.Base)
			assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveAny), top.Base.Target)
			entry, ok := top.Unmodeled["openapi:allOf"]
			require.True(t, ok, "the allOf is kept whole; got %v", top.Unmodeled)
			assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
			assert.Equal(t, jsontext.Pointer("/components/schemas/M/allOf"), entry.Provenance.Pointer)
			assert.Len(t, top.Unmodeled, 1)
			path := strings.TrimSuffix(strings.Repeat("allOf/0/", schemaast.MaxFlattenDepth+1), "/")
			message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct,
				ir.SeverityInfo, "/components/schemas/M/"+path)
			assert.Equal(t, "inline allOf entry is nested past the flattening depth of "+strconv.Itoa(schemaast.MaxFlattenDepth)+
				", so its own allOf was not flattened, and the entry is kept verbatim under Unmodeled", message)
		})
	}
}

// TestAllOfEntries_KeysSpellEachEntrysPath pins, for the entries of a nested
// composition, the key each is kept under, which spells its path from the
// composed schema, and that a wrapper follows its own entries.
func TestAllOfEntries_KeysSpellEachEntrysPath(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec(`    M:
      allOf:
        - {type: object}
        - allOf:
            - {type: object}
            - allOf:
                - {type: object}
                - {type: object}
`))
	decl, ok := lowerer.Doc.Components.Schemas.Get("M")
	require.True(t, ok)
	comp := allOfEntries(lowerer.Ctx, lowerer.Ctx.Statements().Of(decl).Schema, "/components/schemas/M")
	entries := comp.entries
	require.Len(t, entries, 6, "four inline entries and two wrappers")
	wantKeys := []string{
		"openapi:allOf/0",
		"openapi:allOf/1/allOf/0",
		"openapi:allOf/1/allOf/1/allOf/0",
		"openapi:allOf/1/allOf/1/allOf/1",
		"openapi:allOf/1/allOf/1",
		"openapi:allOf/1",
	}
	var inline int
	for i, entry := range entries {
		assert.Equal(t, wantKeys[i], allOfEntryKey(comp.pointer, entry.pointer))
		if !entry.wrapper {
			inline++
		}
	}
	assert.Equal(t, 4, inline)
	assert.True(t, entries[len(entries)-1].wrapper, "a wrapper follows its own entries")
}

// TestAllOfRefEntries_StopsWhenTheConsumerDoes pins that the view of a
// flattened allOf's $ref entries yields them in order, a nested wrapper's
// included, and ends when the loop reading it breaks.
func TestAllOfRefEntries_StopsWhenTheConsumerDoes(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec(`    A: {type: object}
    B: {type: object}
    M:
      allOf:
        - allOf:
            - {$ref: '#/components/schemas/A'}
        - {type: object}
        - {$ref: '#/components/schemas/B'}
`))
	schema := StatedIn(lowerer, componentSchema(t, lowerer, "M"))
	var all []*schemaast.NormalizedSchema
	for branch := range allOfRefEntries(lowerer.Ctx, schema) {
		all = append(all, branch)
	}
	require.Len(t, all, 2, "the nested $ref and the one beside it")
	assert.Equal(t, StatedIn(lowerer, componentSchema(t, lowerer, "A")), refBranchTarget(lowerer.Ctx, all[0]))
	assert.Equal(t, StatedIn(lowerer, componentSchema(t, lowerer, "B")), refBranchTarget(lowerer.Ctx, all[1]))

	var seen int
	for range allOfRefEntries(lowerer.Ctx, schema) {
		seen++
		break
	}
	assert.Equal(t, 1, seen, "the view yields nothing after the loop breaks")
}

// TestAllOfEntries_DepthCapNamesWhatElseTheWrapperWrites pins that a wrapper
// at the cap lists the keywords it writes besides allOf, so the message says
// both why it was kept and what rides along, whatever kind it writes: no
// composed model asserts an object past the cap, so a wrapper writing a string
// draws the same info.
func TestAllOfEntries_DepthCapNamesWhatElseTheWrapperWrites(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name     string
		sibling  string
		code     string
		severity ir.Severity
		want     string
	}{
		{"a keyword nothing reads", "minItems: 1", diag.DegradedConstruct, ir.SeverityInfo, "the entry (minItems) is kept verbatim"},
		{"non-object type", "type: string", diag.DegradedConstruct, ir.SeverityInfo, "the entry (type) is kept verbatim"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			var builder strings.Builder
			builder.WriteString("    A: {type: object, properties: {a: {type: string}}}\n    M:\n      allOf:\n")
			for i := range schemaast.MaxFlattenDepth {
				builder.WriteString(strings.Repeat("  ", i) + "        - allOf:\n")
			}
			pad := strings.Repeat("  ", schemaast.MaxFlattenDepth)
			builder.WriteString(pad + "        - " + testCase.sibling + "\n" + pad + "          allOf:\n" +
				pad + "            - {$ref: '#/components/schemas/A'}\n")

			_, diags := LowerSpec(t, openapitest.ComponentSpec(builder.String()))
			openapitest.RequireNoErrorDiags(t, diags)
			path := strings.TrimSuffix(strings.Repeat("allOf/0/", schemaast.MaxFlattenDepth+1), "/")
			message := openapitest.DiagMessageAt(t, diags, testCase.code,
				testCase.severity, "/components/schemas/M/"+path)
			assert.Contains(t, message, "nested past the flattening depth of "+strconv.Itoa(schemaast.MaxFlattenDepth))
			assert.Contains(t, message, "was not flattened")
			assert.Contains(t, message, testCase.want)
			assert.NotContains(t, message, "allOf)", "allOf is not listed as a kept keyword")
			assert.NotContains(t, message, ", allOf")
		})
	}
}

// TestKeptKeywords_OnlyACappedEntryLeavesItsAllOfOut holds the keywords a
// report names an entry it keeps by: what the entry leaves as written, but
// for one nested past the flattening depth, kept for its depth, whose allOf
// the merge does not decline and is not named.
func TestKeptKeywords_OnlyACappedEntryLeavesItsAllOfOut(t *testing.T) {
	t.Parallel()
	unreadKeywords := []string{"type", "allOf"}
	assert.Equal(t, unreadKeywords, keptKeywords(unreadKeywords, allOfEntry{}))
	assert.Equal(t, []string{"type"}, keptKeywords(unreadKeywords, allOfEntry{capped: true}))
	assert.Equal(t, []string{"type", "allOf"}, unreadKeywords, "the unread keywords are left as written")
}

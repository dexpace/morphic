// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"context"
	"encoding/json/jsontext"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// TestLowerComponentSchemas_EnumBudgetBindsOnlyPastTheLimit drives the budget
// where it is enforced. Both branches lower the same fixture under the same
// walk: what differs is one number, which is what makes the refusal a budget
// rather than a judgement about the enum.
func TestLowerComponentSchemas_EnumBudgetBindsOnlyPastTheLimit(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    E: {type: string, enum: [a, b, c]}
`
	tests := []struct {
		name    string
		limit   int
		refused bool
	}{
		{"at the budget", 3, false},
		{"one member past the budget", 2, true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			lowerer, _ := schema.LoweredFor(t, spec)
			lowerer.Ctx.Limits = schemactx.Limits{MaxEnumMembers: budget.AtMost(testCase.limit)}

			diags := schema.LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas())

			node := typeByName(lowerer.Document(t), "E")
			require.NotNil(t, node)
			if !testCase.refused {
				openapitest.RequireNoErrorDiags(t, diags)
				enum, ok := node.(*ir.Enum)
				require.True(t, ok)
				assert.Len(t, enum.Members, 3)
				return
			}
			_, ok := node.(*ir.Any)
			assert.True(t, ok, "an enum past the budget lowers as the top type")
			require.Len(t, diags, 1)
			assert.Equal(t, diag.BudgetExceeded, diags[0].Code)
			assert.Equal(t, ir.SeverityError, diags[0].Severity)
			assert.Equal(t, jsontext.Pointer("/components/schemas/E"), diags[0].Provenance.Pointer,
				"the refusal points at the enum, not at the document")
			// The budget bounds what the IR holds, so the members must not come
			// back as bytes. The finishing of a node keeps verbatim whatever its
			// build did not read, and ir.Any has a field for nothing — so without
			// the build of Any saying it read `enum` (valueSetReadsBeside),
			// refusing the members here put every one of them straight back under
			// Unmodeled, leaving only the per-member amplification bounded.
			assert.Empty(t, node.Common().Unmodeled,
				"a refused enum is not preserved verbatim: that is the cost the budget exists to refuse")
		})
	}
}

// TestLowerComponentSchemas_CanceledContextStopsBeforeTheFirstComponent holds
// the component loop to honouring ctx itself, rather than leaving it to the
// phase boundary above. The boundary would report the same cancellation with no
// check here at all, so the assertion is about what was interned: a document
// declaring components that reaches an already-cancelled walk must leave the
// registry untouched, holding nothing built or promised once it is finished.
func TestLowerComponentSchemas_CanceledContextStopsBeforeTheFirstComponent(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    A: {type: object, properties: {n: {type: string}}}
    B: {type: object, properties: {n: {type: string}}}
`
	lowerer, _ := schema.LoweredFor(t, spec)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	diags := schema.LowerComponentSchemas(ctx, lowerer.Ctx, lowerer.Types, lowerer.Schemas())

	assert.Empty(t, diags)
	reg, finished := lowerer.Types.Finish(t.Context())
	assert.Empty(t, finished)
	assert.Empty(t, reg, "a cancelled walk lowers no component")
}

// TestLowerComponentSchemas_AUnionOfValueSetsTakesTheEnumBudget holds a union
// of value sets beside a body to the budget an enum takes, over the members
// its branches write, in either spelling: at the budget it is the Enum of
// them; one past it, the top type, refused at the position as an enum is,
// the union read and kept nowhere.
func TestLowerComponentSchemas_AUnionOfValueSetsTakesTheEnumBudget(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    Flat: {type: string, oneOf: [{enum: [a, b]}, {const: c}]}
    Entry: {type: string, allOf: [{anyOf: [{enum: [a, b]}, {enum: [c]}]}]}
`
	for _, limit := range []int{3, 2} {
		t.Run(strconv.Itoa(limit), func(t *testing.T) {
			t.Parallel()
			lowerer, _ := schema.LoweredFor(t, spec)
			lowerer.Ctx.Limits = schemactx.Limits{MaxEnumMembers: budget.AtMost(limit)}
			diags := schema.LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas())
			doc := lowerer.Document(t)
			for _, name := range []string{"Flat", "Entry"} {
				node := typeByName(doc, name)
				at := "/components/schemas/" + name
				if limit == 3 {
					enum, ok := node.(*ir.Enum)
					require.True(t, ok, "%s at the budget is the Enum of its members; got %T", name, node)
					assert.Len(t, enum.Members, 3, name)
					assert.False(t, openapitest.HasDiagCodeAt(diags, diag.BudgetExceeded, at), name)
					continue
				}
				_, ok := node.(*ir.Any)
				assert.True(t, ok, "%s past the budget is the top type; got %T", name, node)
				assert.Equal(t, 1, countAt(diags, diag.BudgetExceeded, ir.SeverityError, at), name)
				assert.Empty(t, node.Common().Unmodeled, "%s keeps its union nowhere", name)
			}
		})
	}
}

// countAt is how many of diags carry code and severity at pointer.
func countAt(diags []ir.Diagnostic, code string, severity ir.Severity, pointer string) int {
	count := 0
	for _, diagnostic := range diags {
		if diagnostic.Code == code && diagnostic.Severity == severity && string(diagnostic.Provenance.Pointer) == pointer {
			count++
		}
	}
	return count
}

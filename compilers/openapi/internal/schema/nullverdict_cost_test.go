// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// nullVerdictShapes are the documents the null verdict's cost is measured
// over, each of n links: a chain of allOf references ending on null, the same
// chain closed into a cycle by a union holder naming its first link beside a
// null branch, and the chain with a use of every link, each entering it at
// another schema.
var nullVerdictShapes = []struct {
	name string
	spec func(n int) string
}{
	{"an allOf chain", func(n int) string { return nullVerdictChain(n, "{type: 'null'}", false) }},
	{"a cycle through a union holder", func(n int) string {
		return nullVerdictChain(n, "{anyOf: [{$ref: '#/components/schemas/C0'}, {type: 'null'}]}", false)
	}},
	{"many uses of one chain", func(n int) string { return nullVerdictChain(n, "{type: 'null'}", true) }},
}

// nullVerdictChain is n component schemas, each but the last an allOf naming
// the next and the last written last, with, where uses, a model whose n
// properties each name one link.
func nullVerdictChain(n int, last string, uses bool) string {
	var builder strings.Builder
	for i := range n - 1 {
		fmt.Fprintf(&builder, "    C%d: {allOf: [{$ref: '#/components/schemas/C%d'}]}\n", i, i+1)
	}
	fmt.Fprintf(&builder, "    C%d: %s\n", n-1, last)
	if uses {
		builder.WriteString("    Uses:\n      type: object\n      properties:\n")
		for i := range n {
			fmt.Fprintf(&builder, "        p%d: {$ref: '#/components/schemas/C%d'}\n", i, i)
		}
	}
	return openapitest.ComponentSpec(builder.String())
}

// TestNullVerdict_ReadsGrowLinearlyWithTheSchemasRead pins the cost of the
// null verdict, which reads each schema once per run in dependency order and
// settles a cycle in time linear in its edges: over each shape at 1,000, 2,000
// and 4,000 links, the readings the run makes, counted through the read-once
// store, grow by at most 2.5 times as much over the second doubling as over
// the first, and are at least one per link. Each size compiles with no
// finding, and its first link admits the null the chain ends on.
func TestNullVerdict_ReadsGrowLinearlyWithTheSchemasRead(t *testing.T) {
	t.Parallel()
	for _, shape := range nullVerdictShapes {
		t.Run(shape.name, func(t *testing.T) {
			t.Parallel()
			reads := map[int]int{}
			for _, n := range []int{1000, 2000, 4000} {
				doc, diags, count := schema.LowerSpecCountingNullReads(t, shape.spec(n))
				require.Empty(t, diags, "n=%d", n)
				require.GreaterOrEqual(t, count, n, "n=%d: every link is read", n)
				first, ok := doc.Types[ir.TypeID("type/openapi/components/schemas/C0")].(*ir.Scalar)
				require.True(t, ok, "n=%d", n)
				require.NotNil(t, first.Base, "n=%d", n)
				assert.True(t, first.Base.Nullable, "n=%d: the first link admits the null the chain ends on", n)
				reads[n] = count
			}
			require.Positive(t, reads[2000]-reads[1000], "the count grows with the links: %v", reads)
			assert.LessOrEqual(t, float64(reads[4000]-reads[2000]), 2.5*float64(reads[2000]-reads[1000]),
				"the second doubling costs about what the first did, not four times: %v", reads)
		})
	}
}

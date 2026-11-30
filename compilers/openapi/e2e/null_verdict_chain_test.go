// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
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

// verdictChainSpec writes links component schemas C0 to C(links-1), each but the
// last written by link over the name of the next and the last as last, beside
// Holder, whose property p names C0, declared in that order or reversed.
func verdictChainSpec(links int, link func(next string) string, last string, reversed bool) string {
	declarations := make([]string, 0, links+1)
	for i := range links - 1 {
		declarations = append(declarations, fmt.Sprintf("    C%d: %s\n", i, link(fmt.Sprintf("C%d", i+1))))
	}
	declarations = append(declarations, fmt.Sprintf("    C%d: %s\n", links-1, last),
		"    Holder: {type: object, properties: {p: "+capRef("C0")+"}}\n")
	if reversed {
		slices.Reverse(declarations)
	}
	return openapitest.ComponentSpec(strings.Join(declarations, ""))
}

// verdictAllOfLink is a link naming the next through an allOf entry, and verdictNestedLink
// one naming it through an allOf entry nested in another (#2121's two forms).
func verdictAllOfLink(next string) string { return "{allOf: [" + capRef(next) + "]}" }

func verdictNestedLink(next string) string { return "{allOf: [{allOf: [" + capRef(next) + "]}]}" }

// chainNullability returns, for each link of a chain but the last, whether the
// reference its Scalar takes to the next is nullable, and whether Holder's
// property naming C0 is.
func verdictChainNulls(t *testing.T, doc *ir.Document, links int) ([]bool, bool) {
	t.Helper()
	out := make([]bool, 0, links-1)
	for i := range links - 1 {
		scalar, ok := doc.Types[componentID(fmt.Sprintf("C%d", i))].(*ir.Scalar)
		require.True(t, ok, "C%d lowers to an alias of the next link", i)
		require.NotNil(t, scalar.Base, "C%d", i)
		require.Equal(t, componentID(fmt.Sprintf("C%d", i+1)), scalar.Base.Target, "C%d", i)
		out = append(out, scalar.Base.Nullable)
	}
	return out, holderProperties(t, doc)["p"].Type.Nullable
}

// everyLink is links-1 answers of true.
func everyVerdictLink(links int) []bool {
	out := make([]bool, links-1)
	for i := range out {
		out[i] = true
	}
	return out
}

// TestNullVerdict_AChainOfAllOfReferencesToNullAdmitsItAtEveryLink pins
// GitHub #2121: a chain of schemas each naming the next through an allOf, the
// last admitting null alone, admits null at every link, at a length past any
// walk's budget and in either declaration order, with no finding. The verdict
// of each schema is read once per run in dependency order, so the order the
// components lower in decides nothing.
func TestNullVerdict_AChainOfAllOfReferencesToNullAdmitsItAtEveryLink(t *testing.T) {
	t.Parallel()
	for _, form := range []struct {
		name string
		link func(next string) string
	}{{"allOf", verdictAllOfLink}, {"nested allOf", verdictNestedLink}} {
		for _, links := range []int{130, 300} {
			t.Run(fmt.Sprintf("%s of %d", form.name, links), func(t *testing.T) {
				t.Parallel()
				forward, forwardDiags := parseVerified(t, verdictChainSpec(links, form.link, "{type: 'null'}", false))
				reversed, reversedDiags := parseVerified(t, verdictChainSpec(links, form.link, "{type: 'null'}", true))
				assert.Empty(t, forwardDiags, "a chain to null is no defect")
				assert.Empty(t, reversedDiags, "a chain to null is no defect")
				for name, doc := range map[string]*ir.Document{"declared first to last": forward, "declared last to first": reversed} {
					bases, holder := verdictChainNulls(t, doc, links)
					assert.Equal(t, everyVerdictLink(links), bases, "%s: every link admits the null its next does", name)
					assert.True(t, holder, "%s: the reference naming the chain admits null", name)
				}
				assert.Empty(t, cmp.Diff(forward.Types, reversed.Types), "the declaration order decides nothing")
			})
		}
	}
}

// TestNullVerdict_ACycleKeepsTheNullItAdmits pins a cycle's verdict, settled
// as one component whichever of its schemas the walk enters: an allOf naming a
// union one of whose branches names the allOf back and another is null admits
// null at both, as JSON Schema reads it, written as two schemas or as a cycle
// of 300 (GitHub #2121), in either declaration order; a cycle saying nothing
// of null admits none.
func TestNullVerdict_ACycleKeepsTheNullItAdmits(t *testing.T) {
	t.Parallel()
	const closing = "{anyOf: [" + "{$ref: '#/components/schemas/C0'}" + ", {type: 'null'}]}"
	for _, links := range []int{2, 300} {
		t.Run(fmt.Sprintf("through a union holder, %d schemas", links), func(t *testing.T) {
			t.Parallel()
			forward, forwardDiags := parseVerified(t, verdictChainSpec(links, verdictAllOfLink, closing, false))
			reversed, reversedDiags := parseVerified(t, verdictChainSpec(links, verdictAllOfLink, closing, true))
			assert.Equal(t, lines(forwardDiags), lines(reversedDiags))
			for name, doc := range map[string]*ir.Document{"declared first to last": forward, "declared last to first": reversed} {
				bases, holder := verdictChainNulls(t, doc, links)
				assert.Equal(t, everyVerdictLink(links), bases, "%s: every allOf of the cycle admits the union's null", name)
				assert.True(t, holder, "%s", name)
			}
			assert.Empty(t, cmp.Diff(forward.Types, reversed.Types), "the declaration order decides nothing")
		})
	}
	t.Run("saying nothing of null", func(t *testing.T) {
		t.Parallel()
		for _, reversed := range []bool{false, true} {
			doc, _ := parseVerified(t, verdictChainSpec(3, verdictAllOfLink, verdictAllOfLink("C0"), reversed))
			assert.False(t, holderProperties(t, doc)["p"].Type.Nullable, "reversed %t: no schema of the cycle admits null", reversed)
		}
	})
}

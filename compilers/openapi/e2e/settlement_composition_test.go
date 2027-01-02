// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// deepComposition is a hierarchy C0 to Cn, each level composing the one below
// and adding a member, and W folding f declared as Cn beside f declared as C0.
func deepComposition(n int) string {
	var b strings.Builder
	b.WriteString("    C0: {type: object, properties: {a: {type: string}}}\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "    C%d: {allOf: [{$ref: '#/components/schemas/C%d'}], properties: {a%d: {type: string}}}\n", i, i-1, i)
	}
	fmt.Fprintf(&b, "    W: {allOf: [{type: object, properties: {f: {$ref: '#/components/schemas/C%d'}}}, "+
		"{type: object, properties: {f: {$ref: '#/components/schemas/C0'}}}]}\n", n)
	return componentsSpec(b.String())
}

// TestComposition_AFieldFoldsToTheDeeperModelAtAnyDepth pins the fold's
// question whether one model composes another, answered from the reach
// index the settlement builds: a field redeclared as C70 and C0 over a 70-level hierarchy
// folds to C70, as at 60 levels, where past the walk's cap of 64 it minted a
// node composing both.
func TestComposition_AFieldFoldsToTheDeeperModelAtAnyDepth(t *testing.T) {
	t.Parallel()
	for _, n := range []int{60, 70, 200} {
		doc, diags := parseVerified(t, deepComposition(n))

		assertNoErrorDiags(t, diags)
		field := requireProperty(t, requireModelOf(t, doc, "W"), "f")
		assert.Equal(t, componentID(fmt.Sprintf("C%d", n)), field.Type.Target, "%d levels", n)
	}
}

// twoModelCycle is A and B composing each other, A declaring id as first and
// B as second.
func twoModelCycle(first, second string) string {
	return componentsSpec(fmt.Sprintf(`    A:
      allOf: [{$ref: '#/components/schemas/B'}]
      properties: {id: {type: %s}}
    B:
      allOf: [{$ref: '#/components/schemas/A'}]
      properties: {id: {type: %s}}
`, first, second))
}

// TestComposition_ACycleGivesEveryModelTheLastDeclarationsType pins a
// two-model cycle redeclaring id apart: both models take the type of the
// declaration written last, B's, and the conflict is reported once, where each
// kept its own and each reported the other.
func TestComposition_ACycleGivesEveryModelTheLastDeclarationsType(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ first, second string }{{"integer", "string"}, {"string", "integer"}} {
		doc, diags := parseVerified(t, twoModelCycle(tc.first, tc.second))

		want := ir.PrimitiveTypeID(ir.PrimitiveKind(tc.second))
		for _, name := range []string{"A", "B"} {
			assert.Equal(t, want, requireProperty(t, requireModelOf(t, doc, name), "id").Type.Target, "%v: %s", tc, name)
		}
		var conflicts int
		for _, diagnostic := range diags {
			if diagnostic.Code == "openapi/conflicting-redeclaration" {
				conflicts++
			}
		}
		assert.Equal(t, 1, conflicts, "%v: said once", tc)
	}
}

// threeModelCycle is three models composing one another in a ring, in the order
// names gives, declaring id with a minimum of 1, a maximum of 9 and a minimum
// of 3.
func threeModelCycle(names [3]string) string {
	var b strings.Builder
	for i, bound := range []string{"minimum: 1", "maximum: 9", "minimum: 3"} {
		fmt.Fprintf(&b, "    %s:\n      allOf: [{$ref: '#/components/schemas/%s'}]\n      properties: {id: {type: integer, %s}}\n",
			names[i], names[(i+1)%3], bound)
	}
	return componentsSpec(b.String())
}

// holdsBounds reports whether property holds the bounds minimum and maximum
// and no other.
func holdsBounds(property ir.Property, minimum, maximum string) bool {
	constraints := property.Constraints
	return constraints != nil && constraints.Min != nil && constraints.Max != nil &&
		string(*constraints.Min) == minimum && string(*constraints.Max) == maximum &&
		*constraints == ir.Constraints{Min: constraints.Min, Max: constraints.Max}
}

// TestComposition_AThreeModelCycleSettlesToItsFixpoint pins a cycle read to
// its fixpoint: each of three models composing one another in a ring holds
// {min 3, max 9} under both namings, where the model settled first was left
// one short.
func TestComposition_AThreeModelCycleSettlesToItsFixpoint(t *testing.T) {
	t.Parallel()
	for _, names := range [][3]string{{"A", "B", "C"}, {"B", "C", "A"}} {
		doc, diags := parseVerified(t, threeModelCycle(names))

		assertNoErrorDiags(t, diags)
		for _, name := range names {
			id := requireProperty(t, requireModelOf(t, doc, name), "id")
			assert.True(t, holdsBounds(id, "3", "9"), "named %v: %s holds %+v", names, name, id.Constraints)
		}
	}
}

// longCycle is n models prefix0 to prefix(n-1), each composing the next and
// the last the first, each declaring id with a rising minimum or a falling
// maximum; first names the first model where it is not empty.
func longCycle(n int, prefix, first string) (string, []string) {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("%s%d", prefix, i)
	}
	if first != "" {
		names[0] = first
	}
	var b strings.Builder
	for i, name := range names {
		bound := fmt.Sprintf("maximum: %d", 1000-i)
		if i%2 == 0 {
			bound = fmt.Sprintf("minimum: %d", i)
		}
		fmt.Fprintf(&b, "    %s: {allOf: [{$ref: '#/components/schemas/%s'}], properties: {id: {type: integer, %s}}}\n",
			name, names[(i+1)%n], bound)
	}
	return componentsSpec(b.String()), names
}

// TestComposition_ALongCycleFoldsAsAModelsFoldPastTheBound pins a 250-model
// cycle under two namings, the second sorting its first model last: the cycle
// folds as a model's fold does, judging the 64 declarations written first and
// reporting once that the rest are unjudged, so every model holds the bounds
// those 64 intersect to, the largest minimum and the smallest maximum among
// them.
func TestComposition_ALongCycleFoldsAsAModelsFoldPastTheBound(t *testing.T) {
	t.Parallel()
	const judged = 64
	for _, naming := range [][2]string{{"C", ""}, {"Z", "ZZ0"}} {
		spec, names := longCycle(250, naming[0], naming[1])
		doc, diags := parseVerified(t, spec)

		var budget []ir.Diagnostic
		for _, diagnostic := range diags {
			if diagnostic.Code == "openapi/budget-exceeded" {
				budget = append(budget, diagnostic)
			}
		}
		require.Len(t, budget, 1, "named %v: %+v", naming, budget)
		written := slices.Sorted(slices.Values(names))
		minimum, maximum := 0, 1000
		for _, name := range written[:judged] {
			i := slices.Index(names, name)
			if i%2 == 0 {
				minimum = max(minimum, i)
			} else {
				maximum = min(maximum, 1000-i)
			}
		}
		assert.Equal(t, "/components/schemas/"+written[judged]+"/properties/id", string(budget[0].Provenance.Pointer), "named %v", naming)
		var short []string
		for _, name := range names {
			if id := requireProperty(t, requireModelOf(t, doc, name), "id"); !holdsBounds(id, fmt.Sprint(minimum), fmt.Sprint(maximum)) {
				short = append(short, name)
			}
		}
		assert.Empty(t, short, "named %v: the models holding another member", naming)
	}
}

// TestComposition_TwoCyclesFoldingOneNameMintTwoNodes pins where a cycle's fold
// mints: at its least member's brought form, so A and B take the node at
// A/allOf/properties/id and C and D the node at C/allOf/properties/id, each
// the values its own cycle's enums share.
func TestComposition_TwoCyclesFoldingOneNameMintTwoNodes(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, componentsSpec(`    A:
      allOf: [{$ref: '#/components/schemas/B'}]
      properties: {id: {type: string, enum: [a, b, c]}}
    B:
      allOf: [{$ref: '#/components/schemas/A'}]
      properties: {id: {type: string, enum: [b, c, d]}}
    C:
      allOf: [{$ref: '#/components/schemas/D'}]
      properties: {id: {type: string, enum: [x, y, z]}}
    D:
      allOf: [{$ref: '#/components/schemas/C'}]
      properties: {id: {type: string, enum: [y, z, w]}}
`))

	assertNoErrorDiags(t, diags)
	for _, tc := range []struct {
		models []string
		minted ir.TypeID
		values []string
	}{
		{[]string{"A", "B"}, "type/composed/components/schemas/A/allOf/properties/id", []string{"b", "c"}},
		{[]string{"C", "D"}, "type/composed/components/schemas/C/allOf/properties/id", []string{"y", "z"}},
	} {
		for _, name := range tc.models {
			assert.Equal(t, tc.minted, requireProperty(t, requireModelOf(t, doc, name), "id").Type.Target, name)
		}
		enum := openapitest.RequireKind[*ir.Enum](t, doc.Types[tc.minted], "%s is minted, an enum", tc.minted)
		var values []string
		for _, member := range enum.Members {
			values = append(values, member.Value.String)
		}
		assert.Equal(t, tc.values, values, "%s", tc.minted)
	}
}

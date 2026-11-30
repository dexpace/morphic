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

// valueSetUnionSpellings writes union, a union of value sets, beside set
// flat, beside an allOf of the set, and on an entry before and after it.
func valueSetUnionSpellings(union, set string) map[string]string {
	return map[string]string{
		"Flat":     "{" + union + ", " + set + "}",
		"Beside":   "{allOf: [{" + set + "}], " + union + "}",
		"Entry":    "{allOf: [{" + union + "}, {" + set + "}]}",
		"EntryRev": "{allOf: [{" + set + "}, {" + union + "}]}",
	}
}

// enumStrings returns the string members of the Enum td is, failing where td
// is no Enum.
func enumStrings(t *testing.T, td ir.TypeDef, label string) []string {
	t.Helper()
	enum, ok := td.(*ir.Enum)
	require.True(t, ok, "%s: got %T", label, td)
	out := make([]string, 0, len(enum.Members))
	for _, member := range enum.Members {
		out = append(out, member.Value.String)
	}
	return out
}

// TestValueSetUnion_IsOneSetConjunctInEverySpelling holds a union whose
// branches are value sets beside a value set, flat, beside an allOf and on an
// entry in either order, to one set conjunct, its branches' members, a oneOf's
// those one branch alone holds: every member of the set within the union,
// the union says nothing and is neither kept nor reported; some, the Enum of
// those, the union kept with its branches sharing none named dead at it; none,
// the closed empty Enum (docs/compilers/openapi.md#allof-refinement).
func TestValueSetUnion_IsOneSetConjunctInEverySpelling(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		union, set string
		want       []string
		kept, dead bool
	}{
		"Some":       {"anyOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [b, x]", []string{"b"}, true, false},
		"Every":      {"anyOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [b, a]", []string{"b", "a"}, false, false},
		"None":       {"anyOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [x, y]", []string{}, true, true},
		"OneDead":    {"oneOf: [{enum: [a]}, {const: b}, {enum: [c]}]", "enum: [a, z]", []string{"a"}, true, true},
		"OneTwice":   {"oneOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [b, c]", []string{"c"}, true, false},
		"NestedSays": {"anyOf: [{enum: [s1, s2]}, {anyOf: [{enum: [p]}, {const: s1}]}]", "enum: [s1, p]", []string{"s1", "p"}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spellings := valueSetUnionSpellings(tc.union, tc.set)
			var written strings.Builder
			for spelling, schema := range spellings {
				written.WriteString("    " + spelling + ": " + schema + "\n")
			}
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
			openapitest.RequireNoErrorDiags(t, diags)
			keyword, _, _ := strings.Cut(tc.union, ":")
			for spelling := range spellings {
				td := typeByName(doc, spelling)
				assert.Equal(t, tc.want, enumStrings(t, td, spelling), spelling)
				_, kept := td.Common().Unmodeled["openapi:"+keyword]
				if strings.HasPrefix(spelling, "Entry") {
					_, kept = keptUnder(td.Common().Unmodeled, keyword)
				}
				assert.Equal(t, tc.kept, kept, "%s: the union is kept where it says something", spelling)
				warned := warningsUnder(diags, spelling)
				if !tc.dead {
					assert.Empty(t, warned, spelling)
					continue
				}
				require.Len(t, warned, 1, spelling)
				assert.Equal(t, diag.UnsatisfiableSchema, warned[0].Code, spelling)
				assert.True(t, strings.HasSuffix(string(warned[0].Provenance.Pointer), "/"+keyword), "%s: at the union, %s", spelling, warned[0].Provenance.Pointer)
			}
		})
	}
}

// keptUnder reports whether unmodeled keeps keyword under its own key or
// within an entry kept whole.
func keptUnder(unmodeled ir.Unmodeled, keyword string) (string, bool) {
	for key, entry := range unmodeled {
		if key == "openapi:"+keyword || strings.Contains(string(entry.Value), `"`+keyword+`"`) {
			return key, true
		}
	}
	return "", false
}

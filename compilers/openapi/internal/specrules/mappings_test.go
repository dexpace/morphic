// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/ir"
)

// formatFindings runs CheckMappingSyntax over doc, declaring version, within limit,
// each finding placed at the pointer it was read at.
func formatFindings(t *testing.T, version, doc string, limit budget.Limit) []finding {
	t.Helper()
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(doc), &node))
	diags := specrules.CheckMappingSyntax(t.Context(), &node, version, specrules.Options{
		Budget: limit,
		Locate: func(pointer jsontext.Pointer) ir.Provenance { return ir.Provenance{Pointer: pointer} },
	})
	out := make([]finding, 0, len(diags))
	for _, diagnostic := range diags {
		out = append(out, finding{Code: diagnostic.Code, At: string(diagnostic.Provenance.Pointer)})
	}
	sortFindings(out)
	return out
}

// TestCheckFormat_AKeyIsAString pins the Format section's rule on keys over
// the tree as written, objects, values and extensions alike: a key that is no
// scalar, aliased or not, is placed at the pointer of the mapping holding it,
// its entry being left out; a `<<` naming no mapping, by itself or in a list, is
// placed at the mapping it merges into; a pair a merge writes in place is the
// merging mapping's. A node an alias mounts twice is reported once.
func TestCheckFormat_AKeyIsAString(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, doc string
		want      []finding
	}{
		{"a well-formed document draws nothing",
			"a: {b: 1}\nm: &m {k: v}\nn: {<<: *m}\nl: {<<: [*m, *m]}\n", []finding{}},
		{"a mapping key", "x-e:\n  ? {k: v}\n  : 1\n", []finding{findingAtPointer(mismatch, "/x-e")}},
		{"a list key", "x-e:\n  ? [k]\n  : 1\n", []finding{findingAtPointer(mismatch, "/x-e")}},
		{"two keys of one mapping are two findings", "x-e:\n  ? [a]\n  : 1\n  ? [b]\n  : 2\n",
			[]finding{findingAtPointer(mismatch, "/x-e"), findingAtPointer(mismatch, "/x-e")}},
		{"an alias to a mapping as a key", "m: &m {k: v}\nx-e: {*m : 1}\n", []finding{findingAtPointer(mismatch, "/x-e")}},
		{"a merge of a scalar", "x-e: {<<: 5}\n", []finding{findingAtPointer(mismatch, "/x-e")}},
		{"a merge of an alias to a scalar", "s: &s five\nx-e: {<<: *s}\n", []finding{findingAtPointer(mismatch, "/x-e")}},
		{"a scalar in a merge list", "m: &m {k: v}\nx-e: {<<: [*m, 5]}\n", []finding{findingAtPointer(mismatch, "/x-e")}},
		{"a scalar in an aliased merge list", "m: &m {k: v}\nl: &l [*m, 5]\nx-e: {<<: *l}\n",
			[]finding{findingAtPointer(mismatch, "/x-e")}},
		{"a key no scalar in a merged mapping is the merging mapping's",
			"x-e: {<<: {? [k] : 1}}\n", []finding{findingAtPointer(mismatch, "/x-e")}},
		{"in a merged list too", "x-e: {<<: [{? [k] : 1}]}\n", []finding{findingAtPointer(mismatch, "/x-e")}},
		{"a node an alias mounts twice is reported once", "m: &m {? [k] : 1}\na: *m\nb: *m\n",
			[]finding{findingAtPointer(mismatch, "/m")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := formatFindings(t, "3.1.0", tc.doc, budget.Unbounded())
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("findings (-want +got):\n%s", diff)
			}
		})
	}
}

// TestCheckFormat_SaysWhatItRead pins the messages: the minor and the section
// the rule comes from, what the key or the merge names, and what the parser
// makes of it.
func TestCheckFormat_SaysWhatItRead(t *testing.T) {
	t.Parallel()
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("a: {? [k] : 1, <<: 5}\n"), &node))
	diags := specrules.CheckMappingSyntax(t.Context(), &node, "3.0.3", specrules.Options{})
	require.Len(t, diags, 2)
	assert.Equal(t, ir.SeverityError, diags[0].Severity)
	assert.Equal(t, "a mapping key must be a string in OpenAPI 3.0 (Format), and this one is a list; "+
		"the entry is read as left out", diags[0].Message)
	assert.Equal(t, "a `<<` merge key must name a mapping or a list of mappings, and this one names a scalar; "+
		"it merges nothing", diags[1].Message)
}

// TestCheckFormat_IsBoundedAndKeyedToTheMinor pins the two edges: a version
// the table does not cover is held to nothing, and a tree past the budget is
// read as far as it and reported, one within it read whole, an unset budget
// being none.
func TestCheckFormat_IsBoundedAndKeyedToTheMinor(t *testing.T) {
	t.Parallel()
	const doc = "x-e:\n  ? [k]\n  : 1\n" // six nodes
	assert.Empty(t, formatFindings(t, "2.0", doc, budget.Unbounded()))
	assert.Equal(t, []finding{findingAtPointer(diag.BudgetExceeded, "")}, formatFindings(t, "3.1.0", doc, budget.AtMost(2)),
		"cut before the mapping holding the key, the third node")
	assert.Equal(t, []finding{findingAtPointer(mismatch, "/x-e"), findingAtPointer(diag.BudgetExceeded, "")},
		formatFindings(t, "3.1.0", doc, budget.AtMost(5)), "cut past it, one node short of the tree")
	assert.Equal(t, []finding{findingAtPointer(mismatch, "/x-e")}, formatFindings(t, "3.1.0", doc, budget.AtMost(6)))
	assert.Equal(t, []finding{findingAtPointer(mismatch, "/x-e")}, formatFindings(t, "3.1.0", doc, budget.Unbounded()))
}

// TestCheckFormat_NamesEachKind pins kindName over what a merge can name: a
// mapping is no finding, and nothing at all, which no parse produces, is
// named as such.
func TestCheckFormat_NamesEachKind(t *testing.T) {
	t.Parallel()
	merge := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!merge", Value: "<<"}
	root := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{merge, {Kind: yaml.AliasNode}}}
	diags := specrules.CheckMappingSyntax(t.Context(), root, "3.1.0", specrules.Options{})
	require.Len(t, diags, 1)
	assert.Contains(t, diags[0].Message, "names nothing")
}

// TestCheckFormat_PlacesEachKeyAtItsOwnLine pins that a finding about a key that
// is no scalar carries the key's own line and column, so two such keys of one
// mapping, which share its pointer, are told apart.
func TestCheckFormat_PlacesEachKeyAtItsOwnLine(t *testing.T) {
	t.Parallel()
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("x-e:\n  ? [a]\n  : 1\n  ? {b: 1}\n  : 2\n"), &node))

	diags := specrules.CheckMappingSyntax(t.Context(), &node, "3.1.0", specrules.Options{
		Locate: func(pointer jsontext.Pointer) ir.Provenance { return ir.Provenance{Pointer: pointer} },
	})

	require.Len(t, diags, 2)
	assert.Equal(t, ir.Position{Line: 2, Column: 5}, diags[0].Provenance.Position)
	assert.Equal(t, ir.Position{Line: 4, Column: 5}, diags[1].Provenance.Position)
}

// TestCheckFormat_SpellsNoIndexPointerForMergedSequence pins formatCheck.visit's
// skip for merged sequences: a sequence merged through `<<` passes the merging
// mapping's pointer directly to each item instead of spelling an unread index
// pointer per item, unlike a plain sequence of the same size. Not parallel, as
// AllocsPerRun counts the process's allocations.
func TestCheckFormat_SpellsNoIndexPointerForMergedSequence(t *testing.T) {
	const items = 200
	list := "[" + strings.Repeat("*m, ", items) + "]"
	parse := func(source string) *yaml.Node {
		var root yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(source), &root))
		return &root
	}
	mergedDoc := parse("m: &m {k: v}\nx-e:\n  ? [bad]\n  : 1\n  <<: " + list + "\n")
	plainDoc := parse("m: &m {k: v}\nx-e:\n  ? [bad]\n  : 1\n  list: " + list + "\n")

	mergedAllocs := testing.AllocsPerRun(10, func() {
		diags := specrules.CheckMappingSyntax(t.Context(), mergedDoc, "3.1.0", specrules.Options{})
		require.Len(t, diags, 1)
	})
	plainAllocs := testing.AllocsPerRun(10, func() {
		diags := specrules.CheckMappingSyntax(t.Context(), plainDoc, "3.1.0", specrules.Options{})
		require.Len(t, diags, 1)
	})
	assert.GreaterOrEqual(t, plainAllocs-mergedAllocs, float64(items),
		"merged sequence (%.0f allocs) should save at least one pointer allocation per item against plain sequence (%.0f allocs)",
		mergedAllocs, plainAllocs)
}

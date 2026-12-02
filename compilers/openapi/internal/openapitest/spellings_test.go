// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapitest_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
)

// TestSpellings_WriteEveryPlacementOnce holds the placements one body and one
// part, one body and two parts, and no body write, each named once and each
// parsing as one YAML mapping.
func TestSpellings_WriteEveryPlacementOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		body  string
		parts []string
		want  map[string]string
	}{
		{"a body and a part", "type: object", []string{"oneOf: [a]"}, map[string]string{
			"Flat":               "{type: object, oneOf: [a]}",
			"Entry":              "{allOf: [{type: object}, {oneOf: [a]}]}",
			"UnionEntry":         "{type: object, allOf: [{oneOf: [a]}]}",
			"OneEntry":           "{allOf: [{type: object, oneOf: [a]}]}",
			"Beside":             "{allOf: [{type: object}], oneOf: [a]}",
			"EntryRev":           "{allOf: [{oneOf: [a]}, {type: object}]}",
			"OneEntryUnionEntry": "{allOf: [{type: object, allOf: [{oneOf: [a]}]}]}",
			"Deep":               "{allOf: [{type: object}, {allOf: [{oneOf: [a]}]}]}",
			"DeepTwice":          "{allOf: [{type: object}, {allOf: [{allOf: [{oneOf: [a]}]}]}]}",
		}},
		{"no body", "", []string{"oneOf: [a]"}, map[string]string{
			"Flat":      "{oneOf: [a]}",
			"Entry":     "{allOf: [{oneOf: [a]}]}",
			"Deep":      "{allOf: [{allOf: [{oneOf: [a]}]}]}",
			"DeepTwice": "{allOf: [{allOf: [{allOf: [{oneOf: [a]}]}]}]}",
		}},
		{"a body that says nothing", "{}", []string{"x: 1"}, map[string]string{
			"Flat":               "{x: 1}",
			"Entry":              "{allOf: [{}, {x: 1}]}",
			"UnionEntry":         "{allOf: [{x: 1}]}",
			"Beside":             "{allOf: [{}], x: 1}",
			"EntryRev":           "{allOf: [{x: 1}, {}]}",
			"OneEntryUnionEntry": "{allOf: [{allOf: [{x: 1}]}]}",
			"Deep":               "{allOf: [{}, {allOf: [{x: 1}]}]}",
			"DeepTwice":          "{allOf: [{}, {allOf: [{allOf: [{x: 1}]}]}]}",
		}},
		{"a body and two parts", "type: object", []string{"a: 1", "b: 2"}, map[string]string{
			"Flat":               "{type: object, a: 1, b: 2}",
			"Entry":              "{allOf: [{type: object}, {a: 1, b: 2}]}",
			"UnionEntry":         "{type: object, allOf: [{a: 1, b: 2}]}",
			"OneEntry":           "{allOf: [{type: object, a: 1, b: 2}]}",
			"Beside":             "{allOf: [{type: object}], a: 1, b: 2}",
			"EntryRev":           "{allOf: [{a: 1, b: 2}, {type: object}]}",
			"OneEntryUnionEntry": "{allOf: [{type: object, allOf: [{a: 1, b: 2}]}]}",
			"Deep":               "{allOf: [{type: object}, {allOf: [{a: 1, b: 2}]}]}",
			"DeepTwice":          "{allOf: [{type: object}, {allOf: [{allOf: [{a: 1, b: 2}]}]}]}",
			"Split":              "{allOf: [{type: object}, {a: 1}, {b: 2}]}",
			"SplitRev":           "{allOf: [{type: object}, {b: 2}, {a: 1}]}",
			"SplitRevBefore":     "{allOf: [{b: 2}, {a: 1}, {type: object}]}",
			"SplitDeep":          "{allOf: [{type: object}, {allOf: [{a: 1}, {b: 2}]}]}",
			"EntryPartsRev":      "{allOf: [{type: object}, {b: 2, a: 1}]}",
			"FlatPartsRev":       "{type: object, b: 2, a: 1}",
			"Mixed":              "{allOf: [{type: object}, {b: 2}], a: 1}",
			"MixedRev":           "{allOf: [{type: object}, {a: 1}], b: 2}",
		}},
		{"two parts and no body", "", []string{"a: 1", "b: 2"}, map[string]string{
			"Flat":          "{a: 1, b: 2}",
			"FlatPartsRev":  "{b: 2, a: 1}",
			"Entry":         "{allOf: [{a: 1, b: 2}]}",
			"EntryPartsRev": "{allOf: [{b: 2, a: 1}]}",
			"Deep":          "{allOf: [{allOf: [{a: 1, b: 2}]}]}",
			"DeepTwice":     "{allOf: [{allOf: [{allOf: [{a: 1, b: 2}]}]}]}",
			"Split":         "{allOf: [{a: 1}, {b: 2}]}",
			"SplitRev":      "{allOf: [{b: 2}, {a: 1}]}",
			"SplitDeep":     "{allOf: [{allOf: [{a: 1}, {b: 2}]}]}",
			"Mixed":         "{allOf: [{b: 2}], a: 1}",
			"MixedRev":      "{allOf: [{a: 1}], b: 2}",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := openapitest.Spellings(tc.body, tc.parts...)
			assert.Equal(t, tc.want, got)
			for name, text := range got {
				var node yaml.Node
				require.NoError(t, yaml.Unmarshal([]byte(text), &node), name)
				require.Len(t, node.Content, 1, name)
				assert.Equal(t, yaml.MappingNode, node.Content[0].Kind, "%s is one mapping", name)
			}
		})
	}
}

// TestSpellings_ABracedBodyIsTakenAsWritten holds a body in braces to read as
// the same schema as the one without.
func TestSpellings_ABracedBodyIsTakenAsWritten(t *testing.T) {
	t.Parallel()
	assert.Equal(t, openapitest.Spellings("type: object", "a: 1"), openapitest.Spellings("{type: object}", "a: 1"))
}

// TestExcept_LeavesOutTheNamedPlacements holds a family's excuse to drop what
// it names and no more, and to need a reason.
func TestExcept_LeavesOutTheNamedPlacements(t *testing.T) {
	t.Parallel()
	all := openapitest.Spellings("type: object", "a: 1")
	got := openapitest.Except(all, "a reason", "Deep", "Beside", "NoSuchPlacement")
	assert.NotContains(t, got, "Deep")
	assert.NotContains(t, got, "Beside")
	assert.Len(t, got, len(all)-2)
	assert.Contains(t, all, "Deep", "the spellings given are left as they were")
	assert.PanicsWithValue(t, "openapitest: a placement excused for no reason", func() { openapitest.Except(all, "", "Deep") })
}

// TestRows_WriteEachCaseInEverySpelling holds rows to come in the order of
// their names, a union of two keywords put apart, and a row excused of a
// placement to lose it alone.
func TestRows_WriteEachCaseInEverySpelling(t *testing.T) {
	t.Parallel()
	rows := openapitest.Rows(map[string][2]string{
		"B": {"type: object", "oneOf: [a]"},
		"A": {"type: object", "oneOf: [a], anyOf: [b]"},
	})
	require.Len(t, rows, 2)
	assert.Equal(t, "A", rows[0].Name)
	assert.Equal(t, "B", rows[1].Name)
	assert.Contains(t, rows[0].Spellings, "Split", "two union keywords are put apart")
	assert.NotContains(t, rows[1].Spellings, "Split")

	excused := openapitest.ExceptRows(rows, "a reason", "Split")
	assert.NotContains(t, excused[0].Spellings, "Split")
	assert.Contains(t, rows[0].Spellings, "Split", "the rows given are left as they were")
	assert.Equal(t, rows[1].Spellings, excused[1].Spellings)
}

// TestSplitKeywords_SplitsAOneOfThenAnAnyOf holds the split to the two keywords
// in that order and to leave any other text whole.
func TestSplitKeywords_SplitsAOneOfThenAnAnyOf(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		union string
		want  []string
	}{
		{"oneOf: [a], anyOf: [b]", []string{"oneOf: [a]", "anyOf: [b]"}},
		{"oneOf: [a]", []string{"oneOf: [a]"}},
		{"anyOf: [a], oneOf: [b]", []string{"anyOf: [a], oneOf: [b]"}},
		{"oneOf: [a]], anyOf", []string{"oneOf: [a]], anyOf"}},
	} {
		assert.Equal(t, tc.want, openapitest.SplitKeywords(tc.union), tc.union)
	}
}

// TestWritesBesideRef_ReadsAMappingHoldingARefAndAnotherKey holds the reading
// to the mapping a $ref stands in, at any depth, and to nothing else.
func TestWritesBesideRef_ReadsAMappingHoldingARefAndAnotherKey(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"{$ref: '#/a', maxLength: 5}":                true,
		"{allOf: [{$ref: '#/a', description: d}]}":   true,
		"{allOf: [{$ref: '#/a'}], description: d}":   false,
		"{allOf: [{$ref: '#/a'}, {description: d}]}": false,
		"{type: string}":                             false,
		"{oneOf: [{$ref: '#/a'}, {$ref: '#/b'}]}":    false,
		"[unterminated":                              false,
	} {
		assert.Equal(t, want, openapitest.WritesBesideRef(text), text)
	}
}

// TestSpellings_NamesAreOneWord holds every placement name to a plain word, so
// a row's subtest name needs no escaping and -run can name it.
func TestSpellings_NamesAreOneWord(t *testing.T) {
	t.Parallel()
	for name := range openapitest.Spellings("type: object", "a: 1", "b: 2") {
		assert.Equal(t, strings.TrimSpace(name), name)
		assert.NotContains(t, name, " ", "placement %q", name)
	}
}

// TestPartsOnEntry_NamesWhereAPlacementWritesTheParts holds the placements that
// write the parts in an allOf's entry to say so, and the rest, and a name no
// placement has, to say they do not.
func TestPartsOnEntry_NamesWhereAPlacementWritesTheParts(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"Flat": false, "Beside": false, "Mixed": false, "MixedRev": false, "NoSuchPlacement": false,
		"Entry": true, "UnionEntry": true, "OneEntry": true, "EntryRev": true, "Deep": true,
		"OneEntryUnionEntry": true, "DeepTwice": true, "Split": true, "SplitRev": true, "SplitRevBefore": true, "SplitDeep": true,
		"EntryPartsRev": true, "FlatPartsRev": false,
	} {
		assert.Equal(t, want, openapitest.PartsOnEntry(name), name)
	}
}

// TestPartsAt_PointsAtWhereAPlacementWritesTheParts holds the pointer of the
// parts written together in each placement, with a body and without one, and
// none for a placement that puts them apart or that no placement has.
func TestPartsAt_PointsAtWhereAPlacementWritesTheParts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		withBody, bare string
	}{
		{"Flat", "", ""},
		{"Beside", "", ""},
		{"Entry", "/allOf/1", "/allOf/0"},
		{"UnionEntry", "/allOf/0", "/allOf/0"},
		{"OneEntry", "/allOf/0", "/allOf/0"},
		{"EntryRev", "/allOf/0", "/allOf/0"},
		{"Deep", "/allOf/1/allOf/0", "/allOf/0/allOf/0"},
		{"DeepTwice", "/allOf/1/allOf/0/allOf/0", "/allOf/0/allOf/0/allOf/0"},
		{"OneEntryUnionEntry", "/allOf/0/allOf/0", "/allOf/0/allOf/0"},
		{"Split", "", ""},
		{"NoSuchPlacement", "", ""},
	} {
		assert.Equal(t, tc.withBody, openapitest.PartsAt(tc.name, true), tc.name)
		assert.Equal(t, tc.bare, openapitest.PartsAt(tc.name, false), tc.name)
	}
}

// TestPlacements_WriteATextEachPlacementSharesUnderEveryName holds Placements to
// name what Spellings writes once under each name that writes it, so that the
// same body with no parts has every name its parts have.
func TestPlacements_WriteATextEachPlacementSharesUnderEveryName(t *testing.T) {
	t.Parallel()
	all := openapitest.Placements("type: object", "a: 1")
	assert.Equal(t, all["OneEntry"], "{allOf: [{type: object, a: 1}]}")
	assert.Greater(t, len(openapitest.Placements("", "a: 1")), len(openapitest.Spellings("", "a: 1")), "Placements keeps the repeats")
	bare := openapitest.Placements("type: object")
	assert.Equal(t, "{allOf: [{type: object}]}", bare["OneEntry"])
	assert.Equal(t, "{allOf: [{type: object}]}", bare["Beside"])
	assert.Equal(t, "{allOf: [{type: object}, {}]}", bare["Entry"])
	for name := range all {
		assert.Contains(t, bare, name, "a body with no parts is written in every placement it has parts in")
	}
}

// TestReversed_WritesEveryListInTheOtherOrder holds the reversed spellings to
// put the parts and the entries the other way about, the body's entry last, and
// to write the placements the forward ones do.
func TestReversed_WritesEveryListInTheOtherOrder(t *testing.T) {
	t.Parallel()
	got := openapitest.Reversed("type: object", "a: 1", "b: 2")
	assert.Equal(t, "{type: object, b: 2, a: 1}", got["Flat"])
	assert.Equal(t, "{allOf: [{b: 2, a: 1}, {type: object}]}", got["Entry"])
	assert.Equal(t, "{allOf: [{b: 2}, {a: 1}, {type: object}]}", got["Split"])
	assert.Equal(t, "{allOf: [{allOf: [{b: 2}, {a: 1}]}, {type: object}]}", got["SplitDeep"])
	assert.Equal(t, "{allOf: [{b: 2}, {type: object}], a: 1}", got["Mixed"])
	assert.ElementsMatch(t, slices.Collect(maps.Keys(openapitest.Spellings("type: object", "a: 1", "b: 2"))),
		slices.Collect(maps.Keys(got)))
}

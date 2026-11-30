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

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// pairAloneObjects is a union's branches, each an object declaring a member of
// its own.
const pairAloneObjects = "[{type: object, properties: {p: {type: string}}, required: [p]}, " +
	"{type: object, properties: {q: {type: string}}, required: [q]}]"

// unionPairsAlone are a oneOf and an anyOf with nothing beside them, by the
// kinds of their branches, with what the position lowers to: the union
// elected, its variant count and the reason the other is kept under. The
// elected union's branches are read against the other: one sharing no value
// with it is dead. Where only null survives the position is an Enum keeping
// both ("null"); where no branch does, the top type keeping both ("none"),
// with one warning (unsatisfied). A dead branch is kept under its index beside
// objects (deadAt), else the union whole, reported at it (deadWhole).
var unionPairsAlone = []struct {
	name, oneOf, anyOf, elected, deadAt string
	variants                            int
	kept                                ir.UnmodeledReason
	unsatisfied, null, deadWhole        bool
	// deadBeside names the oneOf branch the anyOf leaves dead where null
	// alone survives, reported at the oneOf.
	deadBeside string
}{
	{name: "an anyOf each oneOf branch satisfies", oneOf: pairAloneObjects, anyOf: "[{type: object}]",
		elected: "oneOf", variants: 2, kept: ir.ReasonDegradedLowering},
	{name: "a oneOf of null alone", oneOf: "[{type: 'null'}]", anyOf: "[{required: [a]}]",
		elected: "null", kept: ir.ReasonDegradedLowering, null: true},
	{name: "both of objects", oneOf: pairAloneObjects, elected: "oneOf", variants: 2, kept: ir.ReasonDegradedLowering,
		anyOf: "[{type: object, properties: {x: {type: string}}, required: [x]}, {type: object, properties: {y: {type: string}}}]"},
	{name: "an anyOf declaring no shape", oneOf: pairAloneObjects, anyOf: "[{required: [x]}, {required: [y]}]",
		elected: "oneOf", variants: 2, kept: ir.ReasonValidationOnly},
	{name: "a oneOf declaring no shape", oneOf: "[{required: [x]}, {}]", anyOf: pairAloneObjects,
		elected: "anyOf", variants: 2, kept: ir.ReasonValidationOnly},
	{name: "a oneOf with a null branch", oneOf: "[" + entryRef + ", {type: 'null'}]", anyOf: pairAloneObjects,
		elected: "oneOf", variants: 1, kept: ir.ReasonDegradedLowering, null: true, deadAt: "1"},
	{name: "a oneOf with a null branch saying more", oneOf: "[" + entryRef + ", {type: 'null', description: none}]",
		anyOf: pairAloneObjects, elected: "oneOf", variants: 1, kept: ir.ReasonDegradedLowering, null: true, deadAt: "1"},
	{name: "scalars sharing a kind", oneOf: "[{type: string}, {type: integer}]",
		anyOf: "[{type: string, maxLength: 3}, {type: boolean}]", elected: "oneOf", variants: 1, kept: ir.ReasonDegradedLowering, deadWhole: true},
	{name: "scalars sharing a null alone", oneOf: "[{type: string}, {type: 'null'}]",
		anyOf: "[{type: integer}, {type: 'null'}]", elected: "null", kept: ir.ReasonDegradedLowering, null: true, deadBeside: "string"},
	{name: "objects beside scalars", oneOf: pairAloneObjects, anyOf: "[{type: string}, {type: integer}]",
		elected: "none", kept: ir.ReasonDegradedLowering, unsatisfied: true},
	{name: "scalars beside objects", oneOf: "[{type: string}, {type: integer}]", anyOf: pairAloneObjects,
		elected: "none", kept: ir.ReasonDegradedLowering, unsatisfied: true},
	{name: "scalars sharing no kind", oneOf: "[{type: string}, {type: integer}]", anyOf: "[{type: boolean}]",
		elected: "none", kept: ir.ReasonDegradedLowering, unsatisfied: true},
	{name: "objects beside a null alone", oneOf: pairAloneObjects, anyOf: "[{type: 'null'}]",
		elected: "none", kept: ir.ReasonDegradedLowering, unsatisfied: true, null: true},
}

// unionPairAloneSpellings are the ways to write the oneOf one and the anyOf
// with nothing beside them: on one schema, on one inline allOf entry and on
// two, each in either order, and one allOf deeper. The one-entry spelling is
// the one each other is compared to.
func unionPairAloneSpellings(one, anyOf string) map[string]string {
	return map[string]string{
		"one entry":                    "{allOf: [{oneOf: " + one + ", anyOf: " + anyOf + "}]}",
		"one entry, the anyOf first":   "{allOf: [{anyOf: " + anyOf + ", oneOf: " + one + "}]}",
		"one schema":                   "{oneOf: " + one + ", anyOf: " + anyOf + "}",
		"one schema, the anyOf first":  "{anyOf: " + anyOf + ", oneOf: " + one + "}",
		"two entries":                  "{allOf: [{oneOf: " + one + "}, {anyOf: " + anyOf + "}]}",
		"two entries, the anyOf first": "{allOf: [{anyOf: " + anyOf + "}, {oneOf: " + one + "}]}",
		"two entries one allOf deeper": "{allOf: [{allOf: [{oneOf: " + one + "}, {anyOf: " + anyOf + "}]}]}",
		"one entry one allOf deeper":   "{allOf: [{allOf: [{oneOf: " + one + ", anyOf: " + anyOf + "}]}]}",
	}
}

// reversedBranches is the branch list written as a YAML flow sequence of
// mappings, in reverse.
func reversedBranches(t *testing.T, list string) string {
	t.Helper()
	inner, ok := strings.CutPrefix(list, "[")
	require.True(t, ok)
	inner, ok = strings.CutSuffix(inner, "]")
	require.True(t, ok)
	var branches []string
	depth, start := 0, 0
	for i, r := range inner {
		switch {
		case r == '{' || r == '[':
			depth++
		case r == '}' || r == ']':
			depth--
		case r == ',' && depth == 0:
			branches = append(branches, strings.TrimSpace(inner[start:i]))
			start = i + 1
		}
	}
	branches = append(branches, strings.TrimSpace(inner[start:]))
	slices.Reverse(branches)
	return "[" + strings.Join(branches, ", ") + "]"
}

// TestElection_TwoUnionsAloneLowerAsOneSchemaWritingBoth holds that a oneOf and
// an anyOf with nothing beside them lower alike on one schema, on one allOf
// entry and on two, in either order of the entries, the keywords, the branches
// and the components, and one allOf deeper, at every version and position, by
// every kind of pair: the position is a Union of the union competing keywords
// elects, its branches read against the other union, keeping the other under
// its keyword, as validation logic where its branches declare no shape, and
// draws one warning where the two share no value (GitHub #2011, #2115).
func TestElection_TwoUnionsAloneLowerAsOneSchemaWritingBoth(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0", "3.2.0"} {
		for _, site := range bothKeywordsSites {
			for _, pair := range unionPairsAlone {
				if pair.null && version == "3.0.3" {
					continue
				}
				for _, reversed := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%s/%s/%t", version, site.name, pair.name, reversed), func(t *testing.T) {
						t.Parallel()
						one, anyOf := pair.oneOf, pair.anyOf
						if reversed {
							one, anyOf = reversedBranches(t, one), reversedBranches(t, anyOf)
						}
						doc, diags := compileSpellingsAlike(t, site, version, unionPairAloneSpellings(one, anyOf))
						var want []wantFinding
						kept := map[string]ir.UnmodeledReason{}
						switch {
						case pair.unsatisfied:
							want = append(want, wantFinding{code: diag.UnsatisfiableSchema, pointer: string(site.at),
								contains: []string{"share no value", "so no instance satisfies this schema"}})
						case pair.deadAt != "":
							index := map[bool]int{false: 1, true: 0}[reversed]
							kept[fmt.Sprintf("openapi:oneOf/%d", index)] = ir.ReasonDegradedLowering
							want = append(want, wantFinding{code: diag.UnsatisfiableSchema, pointer: string(site.at),
								contains: []string{fmt.Sprintf("oneOf/%d", index)}})
						case pair.deadWhole:
							kept["openapi:oneOf"] = ir.ReasonDegradedLowering
							want = append(want, wantFinding{code: diag.UnsatisfiableSchema, pointer: string(site.at) + "/allOf/0/oneOf",
								contains: []string{"no value with the rest of the schema"}})
						case pair.deadBeside != "":
							index := map[bool]int{false: 0, true: 1}[reversed]
							want = append(want, wantFinding{code: diag.UnsatisfiableSchema, pointer: string(site.at) + "/allOf/0/oneOf",
								contains: []string{fmt.Sprintf("oneOf/%d: %s", index, pair.deadBeside)}})
						}
						requireErrorsAndWarnings(t, diags, want)
						requirePairAlone(t, kindNode(t, doc, entryPositionID(site.at)), pair.elected, pair.variants, pair.kept, kept)
					})
				}
			}
		}
	}
}

// requirePairAlone holds node, what a oneOf and an anyOf alone lowered to, to a
// Union of variants variants of the union elected, keeping the other for
// reason beside what more holds, or, where elected is "null", to the Enum of
// null alone keeping both, or, where it is "none", to the top type keeping
// both.
func requirePairAlone(t *testing.T, node ir.TypeDef, elected string, variants int, reason ir.UnmodeledReason,
	more map[string]ir.UnmodeledReason,
) {
	t.Helper()
	switch elected {
	case "null":
		enum, ok := node.(*ir.Enum)
		require.True(t, ok, "the position is null alone")
		assert.Empty(t, enum.Members)
		assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:oneOf": reason, "openapi:anyOf": reason},
			keptOn(enum), "the Enum keeps both unions")
		return
	case "none":
		scalar, ok := node.(*ir.Scalar)
		require.True(t, ok, "no branch lives, so the position is the top type")
		assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:oneOf": reason, "openapi:anyOf": reason},
			keptOn(scalar), "the top type keeps both unions")
		return
	}
	union, ok := node.(*ir.Union)
	require.True(t, ok, "the position is a Union of the union elected")
	assert.Len(t, union.Variants, variants)
	assert.Equal(t, elected == "oneOf", union.Exclusive, "the union elected")
	other := "oneOf"
	if elected == "oneOf" {
		other = "anyOf"
	}
	more["openapi:"+other] = reason
	assert.Equal(t, more, keptOn(union), "the Union keeps the other union")
}

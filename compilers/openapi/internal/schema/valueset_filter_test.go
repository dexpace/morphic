// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"slices"
	"strings"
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

// TestValueSetUnion_BesideABodyIsTheEnumTheBodyAdmits holds a union of value
// sets beside a body stating none to the Enum of its members the body admits:
// an anyOf's every branch's, consts and nested unions among them, a oneOf's
// those one branch alone holds, 2 and 2.0 one; a member a bound or a pattern
// refuses left out and reported, one only an unread pattern bounds kept; an
// entry's bounds held too. Two kinds make the Union of literals, minted apart,
// and null is the reference's. A member converting to no value leaves the
// union; a body refusing all, the empty Enum. A dead branch keeps the union.
func TestValueSetUnion_BesideABodyIsTheEnumTheBodyAdmits(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Any: {type: string, anyOf: [{enum: [a, b]}, {const: c}, {oneOf: [{const: d}], anyOf: [{const: e}]}]}
    EntryBound: {allOf: [{maxLength: 1}], anyOf: [{enum: [a]}, {enum: [bb]}]}
    None: {type: string, maxLength: 0, anyOf: [{enum: [a]}]}
    Tagged: {type: string, anyOf: [{enum: [a, !acme x]}, {enum: [b]}]}
    One: {type: number, oneOf: [{enum: [1, 2]}, {enum: [2.0, 3]}]}
    Refused: {type: string, maxLength: 1, oneOf: [{enum: [a]}, {enum: [bb]}]}
    Entry: {allOf: [{type: integer, maximum: 2}], anyOf: [{enum: [1, 3]}, {enum: [2]}]}
    Pattern: {type: string, pattern: '^a', anyOf: [{enum: [ab]}, {enum: [b]}]}
    PatternUnread: {type: string, pattern: '^(?=a)', anyOf: [{enum: [ab]}, {enum: [b]}]}
    Mixed: {maxLength: 3, anyOf: [{enum: [a]}, {enum: [1]}]}
    Null: {type: [string, 'null'], anyOf: [{enum: [a]}, {enum: [null]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, want := range map[string][]string{
		"Any": {"a", "b", "c", "d", "e"}, "One": {"1", "3"}, "Refused": {"a"}, "Entry": {"1", "2"}, "Pattern": {"ab"}, "PatternUnread": {"ab", "b"},
		"EntryBound": {"a"}, "None": nil, "Null": {"a"},
	} {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		require.True(t, ok, "%s is the Enum of its members; got %T", name, typeByName(doc, name))
		var got []string
		for _, member := range enum.Members {
			got = append(got, member.Value.String+string(member.Value.Number))
		}
		assert.Equal(t, want, got, name)
		kept := map[string]bool{"Refused": true, "Pattern": true, "EntryBound": true, "None": true}[name]
		assert.Equal(t, kept, len(enum.Unmodeled) == 1, "%s keeps the union once where a branch holds no member", name)
		assert.LessOrEqual(t, len(enum.Unmodeled), 1, name)
	}
	entry := typeByName(doc, "Entry").(*ir.Enum)
	require.NotNil(t, entry.Constraints)
	assert.Equal(t, ir.DecimalLiteral("2"), *entry.Constraints.Max, "the entry's bound is the Enum's")
	assert.Equal(t, ir.ReasonDegradedLowering, typeByName(doc, "Refused").Common().Unmodeled["openapi:oneOf"].Reason)
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/Refused/oneOf/1/enum/0"))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/Pattern/anyOf/1/enum/0"))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/Entry/anyOf/0/enum/1"))
	mixed, ok := typeByName(doc, "Mixed").(*ir.Union)
	require.True(t, ok, "members of two kinds are a Union of literals; got %T", typeByName(doc, "Mixed"))
	require.Len(t, mixed.Variants, 2)
	for i, at := range []string{"/components/schemas/Mixed/anyOf/0/enum/0", "/components/schemas/Mixed/anyOf/1/enum/0"} {
		assert.Equal(t, ir.TypeID("type/composed"+at), mixed.Variants[i].Type.Target, "the Literal is minted apart from its branch")
	}
	assert.Empty(t, mixed.Unmodeled, "the node holds the union whole")
	_, isEnum := typeByName(doc, "Tagged").(*ir.Enum)
	assert.False(t, isEnum, "a member converting to no value leaves the union as it was")
}

// TestValueSetUnion_ANullMemberIsTheFlatEnumsNull holds a null member of a
// union of value sets beside a body to the null a flat enum listing it gives:
// the reference admits it, the policy lifting no branch for it, so no
// inferred-nullable finding is drawn. Members left null alone admit null
// alone, as a union of null branches does.
func TestValueSetUnion_ANullMemberIsTheFlatEnumsNull(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Listed: {maxLength: 3, anyOf: [{enum: [a]}, {enum: [1, null]}]}
    Alone: {type: ['null'], oneOf: [{enum: [null]}]}
    Holder: {type: object, properties: {listed: {$ref: '#/components/schemas/Listed'}}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	holder, ok := typeByName(doc, "Holder").(*ir.Model)
	require.True(t, ok)
	require.Len(t, holder.Properties, 1)
	assert.True(t, holder.Properties[0].Type.Nullable, "the null member is the reference's")
	assert.False(t, openapitest.HasDiag(diags, diag.InferredNullable), "no branch is lifted for the null")
	alone, ok := typeByName(doc, "Alone").(*ir.Enum)
	require.True(t, ok, "null alone is the closed empty Enum; got %T", typeByName(doc, "Alone"))
	assert.Empty(t, alone.Members)
	assert.Equal(t, ir.ReasonDegradedLowering, alone.Unmodeled["openapi:oneOf"].Reason, "kept as a union of null branches keeps it")
}

// TestValueSetUnion_AnIdentifierOnABranchSaysNothing holds a union of value
// sets, beside an enum or beside a body stating none, under a oneOf and an
// anyOf, to lowering alike whether or not a branch writes an anchor, an
// identifier or a comment beside its value set: none of them says anything
// of a value, so the branch is a value set still.
func TestValueSetUnion_AnIdentifierOnABranchSaysNothing(t *testing.T) {
	t.Parallel()
	for _, keyword := range []string{"oneOf", "anyOf"} {
		for _, body := range []string{"type: string, enum: [a, b, c]", "type: string, maxLength: 1"} {
			for _, beside := range []string{"$anchor: first", "$id: 'https://example.com/first'", "$comment: first"} {
				src := "    Plain: {" + body + ", " + keyword + ": [{const: a}, {enum: [b, cc]}]}\n" +
					"    Marked: {" + body + ", " + keyword + ": [{const: a, " + beside + "}, {enum: [b, cc]}]}\n"
				doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", src))
				label := keyword + " beside " + body + " with " + beside
				assert.Equal(t, valueSetView(typeByName(doc, "Plain")), valueSetView(typeByName(doc, "Marked")), label)
				assert.Equal(t, findingsBeneath(diags, "/components/schemas/Plain"), findingsBeneath(diags, "/components/schemas/Marked"), label)
			}
		}
	}
}

// valueSetView is what a reader of node, a value set's, is given: its kind,
// its members' values, its bounds and the reason of each key it keeps.
func valueSetView(node ir.TypeDef) map[string]any {
	view := map[string]any{"kind": node.Kind()}
	kept := map[string]ir.UnmodeledReason{}
	for key, entry := range node.Common().Unmodeled {
		kept[key] = entry.Reason
	}
	view["kept"] = kept
	if enum, isEnum := node.(*ir.Enum); isEnum {
		members := make([]ir.Value, 0, len(enum.Members))
		for _, member := range enum.Members {
			members = append(members, member.Value)
		}
		view["members"], view["bounds"] = members, enum.Constraints
	}
	return view
}

// findingsBeneath lists the severity and code of each of diags at pointer or beneath
// it, beneath it written relative to pointer, in order.
func findingsBeneath(diags []ir.Diagnostic, pointer string) []string {
	var out []string
	for _, diagnostic := range diags {
		at := string(diagnostic.Provenance.Pointer)
		if rest, beneath := strings.CutPrefix(at, pointer); beneath && (rest == "" || strings.HasPrefix(rest, "/")) {
			out = append(out, string(diagnostic.Severity)+" "+diagnostic.Code+" "+rest)
		}
	}
	slices.Sort(out)
	return out
}

// TestValueSetUnion_AMemberHoldsWhatItsBranchSaysOfIt holds a union of value
// sets beside a body stating none, in every spelling and in either order, to
// the Enum whose members hold what the branch writing each alone says of it,
// its docs, deprecation, examples and extensions, as the union written alone
// gives them: the union is kept nowhere where the node holds all it writes,
// as validation logic where a branch of several members says something no
// member holds, and degraded where a member two branches write takes the
// notes of neither, so no order of them chooses.
func TestValueSetUnion_AMemberHoldsWhatItsBranchSaysOfIt(t *testing.T) {
	t.Parallel()
	for name, row := range map[string]struct {
		union string
		docs  map[string]ir.Docs
		kept  ir.UnmodeledReason
	}{
		"Consts": {"oneOf: [{const: a, title: A, description: dA, deprecated: true, examples: [a], x-k: 1}, {const: b, title: B, description: dB}]",
			map[string]ir.Docs{"a": {Summary: "A", Description: "dA"}, "b": {Summary: "B", Description: "dB"}}, ""},
		"EnumOfOne": {"anyOf: [{enum: [a], description: dA}, {const: b}]", map[string]ir.Docs{"a": {Description: "dA"}}, ""},
		"SetNoted":  {"oneOf: [{enum: [a, b], description: set}, {const: c, description: dC}]", map[string]ir.Docs{"c": {Description: "dC"}}, ir.ReasonValidationOnly},
		"Shared":    {"anyOf: [{const: a, description: one}, {const: a, description: two}]", nil, ir.ReasonDegradedLowering},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spellings := openapitest.Spellings("type: string", row.union)
			for spelling, text := range openapitest.Reversed("type: string", row.union) {
				spellings[spelling+"Reversed"] = text
			}
			var written strings.Builder
			for spelling, text := range spellings {
				written.WriteString("    " + spelling + ": " + text + "\n")
			}
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
			openapitest.RequireNoErrorDiags(t, diags)
			keyword, _, _ := strings.Cut(row.union, ":")
			for spelling := range spellings {
				enum, ok := typeByName(doc, spelling).(*ir.Enum)
				require.True(t, ok, "%s: got %T", spelling, typeByName(doc, spelling))
				for _, member := range enum.Members {
					assert.Equal(t, row.docs[member.Value.String], member.Docs, "%s: %s", spelling, member.Value.String)
					assert.Equal(t, name == "Consts" && member.Value.String == "a", member.Deprecation != nil, "%s: %s", spelling, member.Value.String)
					assert.Equal(t, name == "Consts" && member.Value.String == "a", len(member.Examples) == 1 && member.Unmodeled["openapi:x-k"].Reason == ir.ReasonVendorExtension,
						"%s: %s", spelling, member.Value.String)
				}
				kept := keptUnder(enum.Unmodeled, keyword)
				assert.Equal(t, row.kept != "", kept, "%s: the union is kept where it says more than the node", spelling)
				if row.kept != "" {
					assert.Equal(t, row.kept, enum.Unmodeled["openapi:"+keyword].Reason, spelling)
				}
				assert.Empty(t, warningsUnder(diags, spelling), spelling)
			}
		})
	}
}

// TestValueSetUnion_ALiteralHoldsWhatItsBranchSaysOfIt holds a union of value
// sets of two kinds beside a body stating none, in every spelling, to the
// Union of literals each of which holds what the branch writing it alone says
// of it, its docs and deprecation among it, as the union written alone gives
// its literals, the union kept nowhere.
func TestValueSetUnion_ALiteralHoldsWhatItsBranchSaysOfIt(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{const: a, description: dA, deprecated: true}, {const: 1, description: d1}]"
	spellings := openapitest.Spellings("type: [string, integer]", union)
	var written strings.Builder
	for spelling, text := range spellings {
		written.WriteString("    " + spelling + ": " + text + "\n")
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
	openapitest.RequireNoErrorDiags(t, diags)
	for spelling := range spellings {
		node, ok := typeByName(doc, spelling).(*ir.Union)
		require.True(t, ok, "%s: got %T", spelling, typeByName(doc, spelling))
		var described []string
		var deprecated []bool
		for _, variant := range node.Variants {
			common := doc.Types[variant.Type.Target].Common()
			described, deprecated = append(described, common.Docs.Description), append(deprecated, common.Deprecation != nil)
		}
		assert.Equal(t, []string{"dA", "d1"}, described, spelling)
		assert.Equal(t, []bool{true, false}, deprecated, spelling)
		assert.False(t, keptUnder(node.Unmodeled, "oneOf"), spelling)
	}
}

// TestValueSetUnion_BesideMultipleAllOfRefsKeepsEachOnceAndReportsNarrowing
// pins that a union of value sets beside multiple allOf $refs keeps each $ref
// once under openapi:$ref/0 and openapi:$ref/1 with no bare openapi:$ref
// duplicate, reports each resolved $ref as narrowed by the value set with no
// false refNarrowed finding, and omits disagreeing patterns in either order.
// It also covers the past-budget path and an unresolved $ref beside a resolved
// one.
func TestValueSetUnion_BesideMultipleAllOfRefsKeepsEachOnceAndReportsNarrowing(t *testing.T) {
	t.Parallel()
	const targets = "    RefA: {type: string, minLength: 2, pattern: '^a'}\n" +
		"    RefB: {type: string, maxLength: 5, pattern: '[a-z]+$'}\n" +
		"    RefC: {type: string, minLength: 1}\n" +
		"    RefD: {type: string, maxLength: 5}\n"
	for name, orders := range map[string][2]string{
		"forward": {
			"[{$ref: '#/components/schemas/RefA'}, {$ref: '#/components/schemas/RefB'}]",
			"[{$ref: '#/components/schemas/RefC'}, {$ref: '#/components/schemas/RefD'}]",
		},
		"reversed": {
			"[{$ref: '#/components/schemas/RefB'}, {$ref: '#/components/schemas/RefA'}]",
			"[{$ref: '#/components/schemas/RefD'}, {$ref: '#/components/schemas/RefC'}]",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.ComponentSpecVer("3.1.0", targets+
				"    Filtered: {allOf: "+orders[0]+", oneOf: [{const: ab}, {const: a1}, {const: bc}]}\n"+
				"    AllAdmitted: {allOf: "+orders[1]+", oneOf: [{const: ab}, {const: a1}, {const: bc}]}\n")
			doc, diags := parseFull(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)

			filtered, ok := typeByName(doc, "Filtered").(*ir.Enum)
			require.True(t, ok)
			assert.Equal(t, []string{"openapi:$ref/0", "openapi:$ref/1", "openapi:oneOf"}, unmodeledKeys(filtered.Unmodeled))
			assert.Equal(t, &ir.Constraints{MinLength: new(int64(2)), MaxLength: new(int64(5))}, filtered.Constraints)

			allAdmitted, ok := typeByName(doc, "AllAdmitted").(*ir.Enum)
			require.True(t, ok)
			assert.Equal(t, []string{"openapi:$ref/0", "openapi:$ref/1"}, unmodeledKeys(allAdmitted.Unmodeled))
			assert.Equal(t, &ir.Constraints{MinLength: new(int64(1)), MaxLength: new(int64(5))}, allAdmitted.Constraints)

			for _, schemaName := range []string{"Filtered", "AllAdmitted"} {
				for _, entry := range []string{"/allOf/0", "/allOf/1"} {
					at := "/components/schemas/" + schemaName + entry
					assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at),
						"the value set of this allOf narrows this $ref", at)
				}
			}
			for _, diagnostic := range diags {
				assert.NotContains(t, diagnostic.Message, "another $ref of this allOf lies within", "%+v", diagnostic)
			}
		})
	}

	t.Run("past budget", func(t *testing.T) {
		t.Parallel()
		spec := openapitest.ComponentSpecVer("3.1.0", targets+
			"    OverBudget: {allOf: [{$ref: '#/components/schemas/RefC'}, {$ref: '#/components/schemas/RefD'}], oneOf: [{const: ab}, {const: a1}, {const: bc}]}\n")
		lowerer, _ := schema.LoweredFor(t, spec)
		lowerer.Ctx.Limits = schemactx.Limits{MaxEnumMembers: budget.AtMost(2)}
		diags := schema.LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas())
		doc := lowerer.Document(t)

		node, ok := typeByName(doc, "OverBudget").(*ir.Any)
		require.True(t, ok, "got %T", typeByName(doc, "OverBudget"))
		assert.Equal(t, []string{"openapi:$ref/0", "openapi:$ref/1"}, unmodeledKeys(node.Unmodeled))
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.BudgetExceeded, "/components/schemas/OverBudget"))
		for _, entry := range []string{"/allOf/0", "/allOf/1"} {
			at := "/components/schemas/OverBudget" + entry
			message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at)
			assert.Contains(t, message, "exceeded the enum member budget and lowered as any, so this $ref is kept verbatim under Unmodeled", at)
			assert.NotContains(t, message, "still reaches it", at)
		}
		for _, diagnostic := range diags {
			assert.NotContains(t, diagnostic.Message, "another $ref of this allOf lies within", "%+v", diagnostic)
		}
	})

	t.Run("unresolved ref beside resolved ref", func(t *testing.T) {
		t.Parallel()
		spec := openapitest.ComponentSpecVer("3.1.0", targets+
			"    Partial: {allOf: [{$ref: '#/components/schemas/Missing'}, {$ref: '#/components/schemas/RefC'}], oneOf: [{const: ab}, {const: a1}]}\n")
		doc, diags := parseFull(t, spec)
		partial, ok := typeByName(doc, "Partial").(*ir.Enum)
		require.True(t, ok, "got %T", typeByName(doc, "Partial"))
		assert.Equal(t, []string{"openapi:$ref/0", "openapi:$ref/1"}, unmodeledKeys(partial.Unmodeled))
		assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/Partial/allOf/0"),
			"unresolved $ref draws no narrowing diagnostic")
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/Partial/allOf/1"),
			"the value set of this allOf narrows this $ref")
	})
}

// TestValueSetFilter_BudgetExhaustionIsAllOfOrderInvariant pins that reversing
// allOf entries produces identical lowered kinds, members, and unmodeled
// reasons when maxValueSetAdmissionJudgments exhausts in either
// readMembersFilteredByRest or judgeMembers, and covers non-scalar and
// typeless conjuncts in judge-branch canonicalization.
func TestValueSetFilter_BudgetExhaustionIsAllOfOrderInvariant(t *testing.T) {
	t.Parallel()
	const heavyPatternA = "^a{990}[a-z0-9]+$"
	const heavyPatternB = "^a{989}[a-z0-9]+$"
	prefix := strings.Repeat("a", 990)
	firstHalf := make([]string, 10)
	secondHalf := make([]string, 10)
	for i := range 10 {
		firstHalf[i] = `"` + prefix + string(rune('a'+i)) + `"`
		secondHalf[i] = `"` + prefix + string(rune('k'+i)) + `"`
	}
	allMembers := strings.Join(append(slices.Clone(firstHalf), secondHalf...), ", ")

	t.Run("valuesetfilter reversed allOf under budget exhaustion", func(t *testing.T) {
		t.Parallel()
		build := func(reverse bool) string {
			maybeReverse := func(items []string) string {
				if reverse {
					slices.Reverse(items)
				}
				return strings.Join(items, ", ")
			}
			return openapitest.ComponentSpecVer("3.1.0",
				"    HeavyAndMin: {allOf: ["+maybeReverse([]string{
					`{type: string, pattern: "` + heavyPatternA + `"}`,
					`{type: string, minLength: 1}`,
				})+"], anyOf: [{enum: ["+allMembers+"]}, {const: \""+prefix+"zz\"}]}\n"+
					"    TwoHeavy: {allOf: ["+maybeReverse([]string{
					`{type: string, pattern: "` + heavyPatternA + `"}`,
					`{type: string, pattern: "` + heavyPatternB + `"}`,
				})+"], anyOf: [{enum: ["+allMembers+"]}, {const: \""+prefix+"zz\"}]}\n"+
					"    CheapAndHeavy: {allOf: ["+maybeReverse([]string{
					`{type: string, pattern: "` + heavyPatternA + `"}`,
					`{maxLength: 5}`,
				})+"], anyOf: [{enum: ["+allMembers+"]}, {const: \""+prefix+"zz\"}]}\n"+
					"    ObjAndStr: {allOf: [{type: object}, {type: string}], anyOf: [{const: a}]}\n")
		}
		forwardDoc, forwardDiags := parseFull(t, build(false))
		reversedDoc, reversedDiags := parseFull(t, build(true))
		openapitest.RequireNoErrorDiags(t, forwardDiags)
		openapitest.RequireNoErrorDiags(t, reversedDiags)

		for _, name := range []string{"HeavyAndMin", "CheapAndHeavy"} {
			assert.Equal(t, valueSetView(typeByName(forwardDoc, name)), valueSetView(typeByName(reversedDoc, name)), name)
		}
		// Budget exhaustion bails out of readMembersFilteredByRest to the union
		// rather than emitting a partially filtered Enum in either order.
		for _, name := range []string{"HeavyAndMin", "TwoHeavy"} {
			forwardUnion, ok := typeByName(forwardDoc, name).(*ir.Union)
			require.True(t, ok, "%s forward must bail out to *ir.Union", name)
			reversedUnion, ok := typeByName(reversedDoc, name).(*ir.Union)
			require.True(t, ok, "%s reversed must bail out to *ir.Union", name)
			assert.Len(t, reversedUnion.Variants, len(forwardUnion.Variants), name)
		}
		// Cheap maxLength: 5 sorts ahead of heavyPatternA in both orders,
		// rejecting every member cleanly before the heavy regex runs.
		cheapEnum, ok := typeByName(forwardDoc, "CheapAndHeavy").(*ir.Enum)
		require.True(t, ok, "cheap conjunct sorts before heavy pattern in both orders")
		assert.Empty(t, cheapEnum.Members)
		assert.NotNil(t, typeByName(forwardDoc, "ObjAndStr"))
	})

	t.Run("valuesetbranches reversed allOf under budget exhaustion", func(t *testing.T) {
		t.Parallel()
		build := func(reverse bool) string {
			entries := []string{
				"{enum: [" + allMembers + ", \"" + prefix + "z1\"]}",
				"{enum: [" + allMembers + ", \"" + prefix + "z2\"]}",
			}
			if reverse {
				slices.Reverse(entries)
			}
			return openapitest.ComponentSpecVer("3.1.0",
				"    BesideUnion:\n"+
					"      allOf: ["+strings.Join(entries, ", ")+"]\n"+
					"      anyOf:\n"+
					"        - {type: string, pattern: \""+heavyPatternA+"\"}\n"+
					"        - {type: integer}\n")
		}
		forwardDoc, forwardDiags := parseFull(t, build(false))
		reversedDoc, reversedDiags := parseFull(t, build(true))
		openapitest.RequireNoErrorDiags(t, forwardDiags)
		openapitest.RequireNoErrorDiags(t, reversedDiags)

		forwardEnum, ok := typeByName(forwardDoc, "BesideUnion").(*ir.Enum)
		require.True(t, ok)
		reversedEnum, ok := typeByName(reversedDoc, "BesideUnion").(*ir.Enum)
		require.True(t, ok)
		assert.Equal(t, valueSetView(forwardEnum), valueSetView(reversedEnum))
		assert.Len(t, forwardEnum.Members, 20, "budget bailout leaves all shared members intact")
	})
}

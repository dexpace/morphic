// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapicases_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/harness"
	"github.com/dexpace/morphic/internal/harness/openapicases"
	"github.com/dexpace/morphic/ir/irtest"
)

// presenceFile is the file listing what the presence oracle finds, and
// presenceHeader the comment it opens with.
const (
	presenceFile   = "testdata/presence.txt"
	presenceHeader = "What the presence oracle finds at the core cases, and the reason each finding\n" +
		"stands: case name, what was found, reason (Reasons).\n"
)

// notCarried are the keywords nothing carries, which the cases write as the
// control: each changes nothing.
var notCarried = []string{"$anchor", "$comment", "$defs", "$dynamicAnchor"}

// presence returns result's OracleResult of the presence oracle.
func presence(t *testing.T, result harness.Result) harness.OracleResult {
	t.Helper()
	i := slices.IndexFunc(result.OracleResults, func(oracleResult harness.OracleResult) bool { return oracleResult.Oracle == harness.OraclePresence })
	require.GreaterOrEqual(t, i, 0, result.Spec)
	return result.OracleResults[i]
}

// TestCore_EveryKeywordIsCarriedEverywhere holds each keyword of the rule
// table, at every core position, to the document: written it changes what
// compiles, and again when its value changes, and a keyword nothing carries
// changes nothing. What the oracle finds is the baseline's, each line with the
// reason it is baselined; the four keywords nothing carries are evaluated at
// every position and found equal to the case leaving them out. No case faults:
// a fault gives no result, so -update would delete the line of a case it ended.
func TestCore_EveryKeywordIsCarriedEverywhere(t *testing.T) {
	results := coreResults(t)
	for _, result := range results {
		require.False(t, result.Faulted(), "%s: %s: %s", result.Spec, result.Outcome, result.Detail)
	}
	found := harness.Findings(results, harness.OraclePresence)
	baseline, err := openapicases.Baseline(harness.OraclePresence)
	require.NoError(t, err)

	if irtest.Update() {
		require.NoError(t, os.WriteFile(presenceFile, baseline.Write(presenceHeader, found), 0o644))
		return
	}
	unlisted, changed, stale, unreasoned := baseline.Compare(found, openapicases.Reasons())
	assert.Empty(t, unlisted, "a finding the baseline does not list: fix the compiler, or list it with its reason (-update)")
	assert.Empty(t, changed, changedAdvice)
	assert.Empty(t, stale, "a line whose finding is gone: delete it (-update)")
	assert.Empty(t, unreasoned, unreasonedAdvice)

	evaluatedAt := map[string]map[string]int{}
	for _, result := range results {
		parts := strings.Split(result.Spec, "/")
		oracleResult := presence(t, result)
		if !oracleResult.Evaluated() {
			assert.Contains(t, []harness.SkipReason{harness.SkipNoConstruct, harness.SkipErrorDiagnostic}, oracleResult.SkipReason, result.Spec)
			continue
		}
		if evaluatedAt[parts[2]] == nil {
			evaluatedAt[parts[2]] = map[string]int{}
		}
		evaluatedAt[parts[2]][parts[4]]++
	}
	positions := openapicases.New().Axes()[4].Values
	for _, keyword := range keywords(t) {
		want := len(positions)
		if keyword == only30Keyword {
			want -= len(from31Positions)
		}
		assert.Len(t, evaluatedAt[keyword], want, "%s is evaluated at every position it is written at", keyword)
	}
}

// TestCore_TheControlsAreAskedAndChangeNothing holds each keyword nothing
// carries to the result that it was evaluated on the document and passed: it
// compiles to what the case leaving it out does, at every position.
func TestCore_TheControlsAreAskedAndChangeNothing(t *testing.T) {
	evaluated := map[string]int{}
	for _, result := range coreResults(t) {
		keyword := strings.Split(result.Spec, "/")[2]
		if !slices.Contains(notCarried, keyword) {
			continue
		}
		oracleResult := presence(t, result)
		assert.True(t, oracleResult.Evaluated(), "%s: %s", result.Spec, oracleResult.SkipReason)
		assert.False(t, oracleResult.Failed(), "%s: %s", result.Spec, oracleResult.Detail)
		evaluated[keyword]++
	}
	for _, keyword := range notCarried {
		assert.Positive(t, evaluated[keyword], keyword)
	}
}

// only30Keyword is the one keyword a 3.0 schema alone writes, which no position
// written from 3.1 holds, and from31Positions are those positions.
const only30Keyword = "nullable"

var from31Positions = []string{"prefixItem", "patternProperty", "contentSchema"}

// keywords returns the keyword each construct of the cases writes.
func keywords(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, value := range openapicases.New().Axes()[2].Values {
		if value.Name != "none" && !strings.HasSuffix(value.Name, "~") {
			out = append(out, value.Name)
		}
	}
	require.NotEmpty(t, out)
	return out
}

// TestWrite_NamesTheNeighboursOfEachKeyword holds each case the presence oracle
// evaluates to its neighbours: the case leaving the construct out (remapping
// split-constructs spellings to the remaining construct's spelling, empty entry
// spellings to wrap, inline allOf-split spellings without a row second to
// inline, and row seconds to that row's case), compared relocated where so
// remapped, and for a carried keyword or one replacing a member of the target's
// baseSchema the case writing its other value. The none construct and a
// keyword's other value name none. A second is held at one position (alone).
func TestWrite_NamesTheNeighboursOfEachKeyword(t *testing.T) {
	cases := openapicases.New()
	axes := cases.Axes()
	var kept, replaced []string
	each, err := harness.Each(cases)
	require.NoError(t, err)
	for _, at := range each {
		if !alone(at) {
			continue
		}
		doc, ok := cases.Write(at)
		if !ok {
			continue
		}
		name := axes[2].Values[at[2]].Name
		if name == "none" || strings.HasSuffix(name, "~") {
			assert.Nil(t, doc.Absent, "%v", at)
			assert.Nil(t, doc.Other, "%v", at)
			continue
		}
		with := func(neighbour []int) []int { return slices.Concat(at[:2], neighbour, at[3:]) }
		absent := with([]int{0})
		second := axes[3].Values[at[3]].Name
		row := slices.IndexFunc(axes[2].Values, func(value harness.Value) bool { return value.Name == second })
		spellingIndex := func(spelling string) int {
			return slices.IndexFunc(axes[5].Values, func(value harness.Value) bool { return value.Name == spelling })
		}
		switch s := axes[5].Values[at[5]].Name; {
		case second != "none" && row >= 0:
			absent[2], absent[3] = row, 0 // a second named as a construct, alone, is that construct's case
			switch s {
			case "secondOnEntry":
				absent[5] = spellingIndex("entry")
			case "constructOnEntry":
				absent[5] = spellingIndex("wrap")
			case "inlineSecondOnEntry":
				absent[5] = spellingIndex("keywordOnEntry")
			case "inlineConstructOnEntry":
				absent[5] = spellingIndex("inline")
			}
		case s == "secondOnEntry":
			absent[5] = spellingIndex("entry")
		case s == "constructOnEntry":
			absent[5] = spellingIndex("wrap")
		case s == "keywordOnEntry" || s == "bothOnEntries" || s == "kindOnEntry":
			absent[5] = spellingIndex("inline")
		case (second == "none" || second == "secondRef") && (s == "entry" || s == "entryFirst" || s == "besideEntry"):
			absent[5] = spellingIndex("wrap")
		}
		assert.Equal(t, absent, doc.Absent, "%v", at)
		assert.Equal(t, absent[5] != at[5] && doc.Equivalence != nil && !doc.Replaces, doc.RelocateAbsent,
			"%v: a neighbour in another spelling is compared relocated", at)
		assert.Equal(t, doc.Carried, doc.Reason == "", "%v: a keyword nothing carries says why", at)
		if doc.Replaces {
			replaced = append(replaced, axes[1].Values[at[1]].Name+"/"+name)
		}
		if !doc.Carried {
			kept = append(kept, name)
		}
		if !doc.Carried && !doc.Replaces {
			assert.Nil(t, doc.Other, "%v", at)
			continue
		}
		assert.Equal(t, with([]int{at[2] + 1}), doc.Other, "%v", at)
		assert.Equal(t, name+"~", axes[2].Values[doc.Other[2]].Name, "%v", at)
	}
	slices.Sort(kept)
	assert.Equal(t, slices.Concat(notCarried, []string{"anyOf", "nullable", "oneOf"}), slices.Compact(kept),
		"the controls, nullable where the policy widens nothing (TestWrite_ANullableCarriesNothingWhereItWidensNothing), "+
			"and a union beside a value set it admits (TestWrite_AUnionCarriesNothingBesideAValueSetItAdmits)")
	slices.Sort(replaced)
	assert.Equal(t, []string{"array/items", "enum/enum", "map/additionalProperties", "object/properties", "union/oneOf"},
		slices.Compact(replaced), "the keyword a target writes already is replaced, not added")
}

// TestWrite_AUnionCarriesNothingBesideAValueSetItAdmits pins the contexts a
// oneOf or an anyOf carries nothing in, each saying why: beside a value set
// written at the use, every member of which it admits, and no other union
// there, it says nothing. Beside a value set written behind the target's
// reference or of members no scalar, with a second union beside it, or with
// no value set, it is carried. A oneOf the union target writes already is
// replaced, and names its other value.
func TestWrite_AUnionCarriesNothingBesideAValueSetItAdmits(t *testing.T) {
	cases := openapicases.New()
	for _, tc := range []struct {
		name    string
		carried bool
	}{
		{"3.1.0/string/anyOf/enum/component/beside", false},
		{"3.0.3/integer/oneOf/enum/property/inlineSecondOnEntry", false},
		{"3.1.0/enum/anyOf/none/component/inline", false},
		{"3.2.0/enum/oneOf/none/items/kindOnEntry", false},
		{"3.1.0/union/anyOf/enum/component/wrap", false},
		{"3.1.0/union/oneOf/enum/component/inline", false},
		{"3.1.0/union/anyOf/enum/component/inline", true},
		{"3.1.0/enum/anyOf/none/component/beside", true},
		{"3.1.0/array/oneOf/enum/component/inline", true},
		{"3.1.0/object/anyOf/enum/component/beside", true},
		{"3.1.0/formatted/anyOf/none/component/inline", true},
		{"3.1.0/string/oneOf/none/component/inline", true},
	} {
		i, ok := indexIn(cases.Axes(), strings.Split(tc.name, "/"))
		require.True(t, ok, tc.name)
		at, err := harness.Coordinates(cases, i)
		require.NoError(t, err)
		doc, ok := cases.Write(at)
		require.True(t, ok, tc.name)
		assert.Equal(t, tc.carried, doc.Carried, tc.name)
		assert.Equal(t, tc.carried, doc.Reason == "", tc.name)
		assert.Equal(t, tc.carried || doc.Replaces, doc.Other != nil, tc.name)
	}
}

// TestWrite_ANullableCarriesNothingWhereItWidensNothing pins the contexts a 3.0
// nullable: true carries nothing in, each saying why: a conjunction holding a
// reference, the target's or a second's, beside which a conjunct writes a
// union, a value set or structure, or which holds two. Where the policy
// widens the one reference, or the conjunction holds none, it is carried.
func TestWrite_ANullableCarriesNothingWhereItWidensNothing(t *testing.T) {
	cases := openapicases.New()
	for _, tc := range []struct {
		name    string
		carried bool
	}{
		{"3.0.3/string/nullable/oneOf/component/beside", false},
		{"3.0.3/string/nullable/enum/property/wrap", false},
		{"3.0.3/string/nullable/secondRef/items/entry", false},
		{"3.0.3/object/nullable/properties/component/secondOnEntry", false},
		{"3.0.3/object/nullable/additionalProperties/component/besideEntry", false},
		{"3.0.3/object/nullable/secondRef/component/kindOnEntry", false},
		{"3.0.3/string/nullable/secondRef/component/inline", true},
		{"3.0.3/string/nullable/oneOf/component/inline", true},
		{"3.0.3/string/nullable/none/component/beside", true},
		{"3.0.3/string/nullable/description/component/beside", true},
		{"3.0.3/string/nullable/targetType/component/entry", true},
	} {
		i, ok := indexIn(cases.Axes(), strings.Split(tc.name, "/"))
		require.True(t, ok, tc.name)
		at, err := harness.Coordinates(cases, i)
		require.NoError(t, err)
		doc, ok := cases.Write(at)
		require.True(t, ok, tc.name)
		assert.Equal(t, tc.carried, doc.Carried, tc.name)
		assert.Equal(t, tc.carried, doc.Reason == "", tc.name)
	}
}

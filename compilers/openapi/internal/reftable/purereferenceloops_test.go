// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable_test

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// TestBind_ALoopOfAllOfPureReferencesIsALoop pins the loops a chain of pure
// references closes (docs/compilers/openapi.md#reference-cycles): an allOf of
// $refs writing nothing else saying anything of the instance, notes,
// identifiers, meta keywords and extensions aside, is a pure reference, so a
// set of pure references and bare $refs none of which leads out of it is one
// loop, reported at its least member, each member's $ref on it and a $ref
// leading in not, in either declaration order. A pure reference leading out, an
// entry naming nothing, an entry that is no $ref and a key saying something
// each leave no loop.
func TestBind_ALoopOfAllOfPureReferencesIsALoop(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	for _, tc := range []struct {
		name    string
		schemas []string
		members []jsontext.Pointer
		onLoop  []jsontext.Pointer
		leadsIn []jsontext.Pointer
	}{
		{"a self-reference beside a use of an object", []string{"C: {allOf: [" + ref("C") + "], description: d}", "U: " + ref("O"), "O: {type: object}"},
			[]jsontext.Pointer{"/components/schemas/C"}, []jsontext.Pointer{"/components/schemas/C/allOf/0"}, nil},
		{"two pure references and a use", []string{"B: {allOf: [" + ref("A") + "]}", "A: {allOf: [" + ref("B") + "]}", "R: " + ref("A")},
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"},
			[]jsontext.Pointer{"/components/schemas/A/allOf/0", "/components/schemas/B/allOf/0"},
			[]jsontext.Pointer{"/components/schemas/R"}},
		{"a pure reference and a bare $ref", []string{"A: " + ref("B"), "B: {allOf: [" + ref("A") + "]}"},
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"},
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B/allOf/0"}, nil},
		{"every entry on the loop", []string{"A: {allOf: [" + ref("A") + ", " + ref("B") + "]}", "B: {allOf: [" + ref("A") + "]}"},
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"},
			[]jsontext.Pointer{"/components/schemas/A/allOf/0", "/components/schemas/A/allOf/1", "/components/schemas/B/allOf/0"}, nil},
		{"a self-reference writing what says nothing", []string{"C: {allOf: [" + ref("C") + "], $anchor: c, $defs: {D: {}}, x-a: 1, $comment: k}"},
			[]jsontext.Pointer{"/components/schemas/C"}, []jsontext.Pointer{"/components/schemas/C/allOf/0"}, nil},
		{"a pure reference nested in a single entry", []string{"A: {allOf: [{allOf: [" + ref("B") + "]}]}", "B: {allOf: [" + ref("A") + "]}"},
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"},
			[]jsontext.Pointer{"/components/schemas/A/allOf/0/allOf/0", "/components/schemas/B/allOf/0"}, nil},
		{"a pure reference beside a true entry", []string{"A: {allOf: [" + ref("B") + ", true]}", "B: {allOf: [" + ref("A") + "]}"},
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"},
			[]jsontext.Pointer{"/components/schemas/A/allOf/0", "/components/schemas/B/allOf/0"}, nil},
		{"a pure reference beside a True entry", []string{"A: {allOf: [" + ref("B") + ", True]}", "B: {allOf: [" + ref("A") + "]}"},
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"},
			[]jsontext.Pointer{"/components/schemas/A/allOf/0", "/components/schemas/B/allOf/0"}, nil},
		{"a pure reference beside a TRUE entry", []string{"A: {allOf: [" + ref("B") + ", TRUE]}", "B: {allOf: [" + ref("A") + "]}"},
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"},
			[]jsontext.Pointer{"/components/schemas/A/allOf/0", "/components/schemas/B/allOf/0"}, nil},
		{"a pure reference beside entries saying nothing all through", []string{"A: {allOf: [{description: d}, " + ref("B") + ", {allOf: [{$comment: c}, true]}]}", "B: {allOf: [" + ref("A") + "]}"},
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"},
			[]jsontext.Pointer{"/components/schemas/A/allOf/1", "/components/schemas/B/allOf/0"}, nil},
		{"an entry writing what says nothing beside its $ref", []string{"A: {allOf: [{$ref: '#/components/schemas/B', description: d, $comment: c}]}", "B: {allOf: [" + ref("A") + "]}"},
			[]jsontext.Pointer{"/components/schemas/A", "/components/schemas/B"},
			[]jsontext.Pointer{"/components/schemas/A/allOf/0", "/components/schemas/B/allOf/0"}, nil},
	} {
		for _, reversed := range []bool{false, true} {
			table := bound(t, pureReferenceSpec(tc.schemas, reversed), self)
			require.Len(t, table.Loops(), 1, "%s reversed=%t", tc.name, reversed)
			loop := table.Loops()[0]
			if use, ok := table.ReferenceSiteAt(documentPointerAt("/components/schemas/U")); ok {
				assert.Equal(t, reftable.Resolved, use.Chain.Status, "%s: a $ref no loop holds keeps its chain", tc.name)
			}
			members := make([]jsontext.Pointer, 0, len(loop.Members))
			for _, member := range loop.Members {
				members = append(members, member.Pointer)
			}
			assert.Equal(t, tc.members, members, tc.name)
			assert.Equal(t, documentPointerAt(tc.members[0]), loop.Site, tc.name)
			for _, site := range tc.onLoop {
				chain := entryAt(t, table, site).Chain
				assert.Equal(t, reftable.Cyclic, chain.Status, "%s: %s", tc.name, site)
				assert.True(t, chain.PositionLiesOnReferenceCycle, "%s: %s lies on the loop", tc.name, site)
			}
			for _, site := range tc.leadsIn {
				chain := entryAt(t, table, site).Chain
				assert.Equal(t, reftable.Cyclic, chain.Status, "%s: %s", tc.name, site)
				assert.False(t, chain.PositionLiesOnReferenceCycle, "%s: %s leads in", tc.name, site)
			}
		}
	}
}

// TestBind_ASchemaSayingMoreThanAPureReferenceClosesNoLoop pins the cycles that
// stay compositions: a pure reference composing a $ref off the cycle, an entry
// naming nothing, an inline entry, a key saying something of the instance, and
// an allOf no entry of which is a $ref each leave the table with no loop. An
// extension says nothing, so it no longer sits among them.
func TestBind_ASchemaSayingMoreThanAPureReferenceClosesNoLoop(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	for name, schemas := range map[string][]string{
		"a reference off the cycle":     {"A: {allOf: [" + ref("B") + ", " + ref("O") + "]}", "B: {allOf: [" + ref("A") + "]}", "O: {type: object}"},
		"an entry naming nothing":       {"A: {allOf: [" + ref("A") + ", {$ref: '#/nowhere'}]}"},
		"an inline entry":               {"A: {allOf: [" + ref("A") + ", {type: string}]}"},
		"a member":                      {"A: {allOf: [" + ref("A") + "], properties: {a: {type: string}}}"},
		"an unevaluated keyword":        {"A: {allOf: [" + ref("A") + "], unevaluatedProperties: false}"},
		"no $ref entry":                 {"A: {allOf: [{type: string}]}"},
		"a kind beside an entry's $ref": {"A: {allOf: [{$ref: '#/components/schemas/B', type: string}]}", "B: {allOf: [" + ref("A") + "]}"},
		"a member beside an entry's $ref": {"A: {allOf: [{$ref: '#/components/schemas/B', properties: {p: {}}}]}",
			"B: {allOf: [" + ref("A") + "]}"},
		"a false entry":                            {"A: {allOf: [" + ref("A") + ", false]}"},
		"a False entry":                            {"A: {allOf: [" + ref("A") + ", False]}"},
		"a FALSE entry":                            {"A: {allOf: [" + ref("A") + ", FALSE]}"},
		"a quoted true string entry":               {"A: {allOf: [" + ref("A") + ", 'true']}"},
		"a nested pure reference saying something": {"A: {allOf: [{allOf: [" + ref("A") + "], type: string}]}"},
		"a nested entry saying something":          {"A: {allOf: [" + ref("A") + ", {allOf: [{$comment: c}, {minLength: 2}]}]}"},
		"a nested allOf no list":                   {"A: {allOf: [" + ref("A") + ", {allOf: {}}]}"},
	} {
		table := bound(t, pureReferenceSpec(schemas, false), self)
		assert.Empty(t, table.Loops(), name)
	}
}

// TestBind_APureReferenceLoopPointingIntoAnotherLoopCloses pins loop-to-loop
// closure: a pure-reference loop whose allOf also points into another closed
// loop (pure or bare self-loop) still closes and reports both loops in either
// declaration order, with the cross-loop edge marked leading into a cycle.
func TestBind_APureReferenceLoopPointingIntoAnotherLoopCloses(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	for _, tc := range []struct {
		name    string
		schemas []string
		loops   [][]jsontext.Pointer
		onLoop  []jsontext.Pointer
		leadsIn []jsontext.Pointer
	}{
		{
			name:    "pure self-loop pointing into pure self-loop",
			schemas: []string{"A: {allOf: [" + ref("A") + ", " + ref("B") + "]}", "B: {allOf: [" + ref("B") + "]}"},
			loops:   [][]jsontext.Pointer{{"/components/schemas/A"}, {"/components/schemas/B"}},
			onLoop:  []jsontext.Pointer{"/components/schemas/A/allOf/0", "/components/schemas/B/allOf/0"},
			leadsIn: []jsontext.Pointer{"/components/schemas/A/allOf/1"},
		},
		{
			name:    "pure self-loop pointing into two-member pure loop",
			schemas: []string{"A: {allOf: [" + ref("A") + ", " + ref("B1") + "]}", "B1: {allOf: [" + ref("B2") + "]}", "B2: {allOf: [" + ref("B1") + "]}"},
			loops:   [][]jsontext.Pointer{{"/components/schemas/A"}, {"/components/schemas/B1", "/components/schemas/B2"}},
			onLoop:  []jsontext.Pointer{"/components/schemas/A/allOf/0", "/components/schemas/B1/allOf/0", "/components/schemas/B2/allOf/0"},
			leadsIn: []jsontext.Pointer{"/components/schemas/A/allOf/1"},
		},
		{
			name:    "pure self-loop pointing into bare self-loop",
			schemas: []string{"A: {allOf: [" + ref("A") + ", " + ref("B") + "]}", "B: " + ref("B")},
			loops:   [][]jsontext.Pointer{{"/components/schemas/A"}, {"/components/schemas/B"}},
			onLoop:  []jsontext.Pointer{"/components/schemas/A/allOf/0", "/components/schemas/B"},
			leadsIn: []jsontext.Pointer{"/components/schemas/A/allOf/1"},
		},
	} {
		for _, reversed := range []bool{false, true} {
			table := bound(t, pureReferenceSpec(tc.schemas, reversed), self)
			require.Len(t, table.Loops(), len(tc.loops), "%s reversed=%t", tc.name, reversed)
			for i, wantMembers := range tc.loops {
				loop := table.Loops()[i]
				got := make([]jsontext.Pointer, 0, len(loop.Members))
				for _, member := range loop.Members {
					got = append(got, member.Pointer)
				}
				assert.Equal(t, wantMembers, got, "%s loop %d reversed=%t", tc.name, i, reversed)
				assert.Equal(t, documentPointerAt(wantMembers[0]), loop.Site, "%s loop %d", tc.name, i)
			}
			for _, site := range tc.onLoop {
				chain := entryAt(t, table, site).Chain
				assert.Equal(t, reftable.Cyclic, chain.Status, "%s: %s", tc.name, site)
				assert.True(t, chain.PositionLiesOnReferenceCycle, "%s: %s lies on cycle", tc.name, site)
			}
			for _, site := range tc.leadsIn {
				chain := entryAt(t, table, site).Chain
				assert.Equal(t, reftable.Cyclic, chain.Status, "%s: %s", tc.name, site)
				assert.False(t, chain.PositionLiesOnReferenceCycle, "%s: %s leads in", tc.name, site)
			}
		}
	}
}

// TestBind_ADeadPureReferenceWrapperLeadingIntoALoopEmitsNoLoopOfItsOwn pins
// non-cyclic pure-reference wrappers feeding into a closed loop: X -> C -> B <-> B
// marks X and C's entry Cyclic with PositionLiesOnReferenceCycle=false while
// reporting only B's loop, and a wrapper with an escaping branch stays resolved.
func TestBind_ADeadPureReferenceWrapperLeadingIntoALoopEmitsNoLoopOfItsOwn(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	for _, reversed := range []bool{false, true} {
		table := bound(t, pureReferenceSpec([]string{
			"X: " + ref("C"),
			"C: {allOf: [" + ref("B") + "]}",
			"B: {allOf: [" + ref("B") + "]}",
		}, reversed), self)
		require.Len(t, table.Loops(), 1, "reversed=%t: no fake loop for C", reversed)
		assert.Equal(t, documentPointerAt("/components/schemas/B"), table.Loops()[0].Site)
		assert.Equal(t, reftable.Chain{Status: reftable.Cyclic, PositionLiesOnReferenceCycle: true},
			entryAt(t, table, "/components/schemas/B/allOf/0").Chain)
		assert.Equal(t, reftable.Chain{Status: reftable.Cyclic, PositionLiesOnReferenceCycle: false},
			entryAt(t, table, "/components/schemas/C/allOf/0").Chain)
		assert.Equal(t, reftable.Chain{Status: reftable.Cyclic, PositionLiesOnReferenceCycle: false},
			entryAt(t, table, "/components/schemas/X").Chain)

		chained := bound(t, pureReferenceSpec([]string{
			"X: " + ref("C"),
			"C: {allOf: [" + ref("D") + ", " + ref("E") + "]}",
			"D: {allOf: [" + ref("B") + "]}",
			"E: " + ref("E"),
			"B: {allOf: [" + ref("B") + "]}",
		}, reversed), self)
		require.Len(t, chained.Loops(), 2, "reversed=%t: only B and E", reversed)
		assert.Equal(t, documentPointerAt("/components/schemas/B"), chained.Loops()[0].Site)
		assert.Equal(t, documentPointerAt("/components/schemas/E"), chained.Loops()[1].Site)
		for _, leadsIn := range []jsontext.Pointer{
			"/components/schemas/X", "/components/schemas/C/allOf/0", "/components/schemas/C/allOf/1", "/components/schemas/D/allOf/0",
		} {
			assert.Equal(t, reftable.Chain{Status: reftable.Cyclic, PositionLiesOnReferenceCycle: false},
				entryAt(t, chained, leadsIn).Chain, "reversed=%t: %s", reversed, leadsIn)
		}
	}

	escaping := bound(t, pureReferenceSpec([]string{
		"X: " + ref("C"),
		"C: {allOf: [" + ref("B") + ", " + ref("O") + "]}",
		"B: {allOf: [" + ref("B") + "]}",
		"O: {type: object}",
	}, false), self)
	require.Len(t, escaping.Loops(), 1)
	assert.Equal(t, reftable.Resolved, entryAt(t, escaping, "/components/schemas/X").Chain.Status, "an escaping branch leaves X resolved")
	assert.Equal(t, documentPointerAt("/components/schemas/C"), entryAt(t, escaping, "/components/schemas/X").Chain.End)
}

// TestBind_APureReferenceRingClosesInLinearWork pins that closing a large ring
// of pure-reference allOf schemas scales near-linearly in steps and finds the
// single ring whole at its least member.
func TestBind_APureReferenceRingClosesInLinearWork(t *testing.T) {
	t.Parallel()
	ringSteps := func(count int) int {
		schemas := make([]string, count)
		for i := range count {
			next := (i + 1) % count
			schemas[i] = fmt.Sprintf("S%04d: {allOf: [{$ref: '#/components/schemas/S%04d'}]}", i, next)
		}
		table := bound(t, pureReferenceSpec(schemas, false), self)
		require.False(t, table.Exhausted())
		require.Len(t, table.Loops(), 1)
		assert.Equal(t, documentPointerAt("/components/schemas/S0000"), table.Loops()[0].Site)
		assert.Len(t, table.Loops()[0].Members, count)
		return table.Steps()
	}
	s1, s2, s4 := ringSteps(200), ringSteps(400), ringSteps(800)
	assert.LessOrEqual(t, s4-s2, 5*(s2-s1)/2, "pure-reference ring work scales linearly: %d, %d, %d", s1, s2, s4)
}

// TestBind_ALoopOfBareRefsBesideAPureReferenceIsReportedOnce pins that a loop
// of bare $refs is the chains' own, reported once beside a loop of pure
// references, each at its least member.
func TestBind_ALoopOfBareRefsBesideAPureReferenceIsReportedOnce(t *testing.T) {
	t.Parallel()
	table := bound(t, pureReferenceSpec([]string{"A: {$ref: '#/components/schemas/B'}", "B: {$ref: '#/components/schemas/A'}",
		"C: {allOf: [{$ref: '#/components/schemas/C'}]}"}, false), self)
	sites := make([]reftable.DocumentPointer, 0, len(table.Loops()))
	for _, loop := range table.Loops() {
		sites = append(sites, loop.Site)
	}
	assert.Equal(t, []reftable.DocumentPointer{documentPointerAt("/components/schemas/A"), documentPointerAt("/components/schemas/C")}, sites)
}

// TestBind_ABudgetRunningOutLeavesThePureReferencesUnread pins that the pure
// references are read within the table's budget: one too small to read them
// past the chains finds no loop of pure references, and the exact cost finds it.
func TestBind_ABudgetRunningOutLeavesThePureReferencesUnread(t *testing.T) {
	t.Parallel()
	src := pureReferenceSpec([]string{"C: {allOf: [{$ref: '#/components/schemas/C'}]}"}, false)
	full := bound(t, src, self)
	require.Len(t, full.Loops(), 1)

	exactCfg := self
	exactCfg.Limit = budget.AtMost(full.Steps())
	exact := bound(t, src, exactCfg)
	assert.False(t, exact.Exhausted())
	assert.Len(t, exact.Loops(), 1, "the exact step cost suffices")

	cfg := self
	cfg.Limit = budget.AtMost(full.Steps() - 1)
	cut := bound(t, src, cfg)
	assert.True(t, cut.Exhausted())
	assert.Empty(t, cut.Loops(), "a budget that runs out reads no pure reference")
}

// TestBind_ABudgetRunningOutAmongEntriesSayingNothingLeavesThePureReferencesUnread
// pins that the entries a pure reference sets aside are read within the table's
// budget: at every limit below what the whole read costs, no loop of pure
// references is found.
func TestBind_ABudgetRunningOutAmongEntriesSayingNothingLeavesThePureReferencesUnread(t *testing.T) {
	t.Parallel()
	src := pureReferenceSpec([]string{"C: {allOf: [{$ref: '#/components/schemas/C'}, {allOf: [true, {allOf: [{$comment: c}, true]}]}]}"}, false)
	full := bound(t, src, self)
	require.Len(t, full.Loops(), 1)
	for limit := 1; limit < full.Steps(); limit++ {
		cfg := self
		cfg.Limit = budget.AtMost(limit)
		assert.Empty(t, bound(t, src, cfg).Loops(), "limit %d", limit)
	}
}

// pureReferenceSpec writes schemas as the source's components, in reverse where
// reversed says so.
func pureReferenceSpec(schemas []string, reversed bool) string {
	src := head + "components:\n  schemas:\n"
	for i := range schemas {
		at := i
		if reversed {
			at = len(schemas) - 1 - i
		}
		src += "    " + schemas[at] + "\n"
	}
	return src
}

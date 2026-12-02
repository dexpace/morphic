// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable_test

import (
	"encoding/json/jsontext"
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
		"a false entry": {"A: {allOf: [" + ref("A") + ", false]}"},
		"a nested pure reference saying something": {"A: {allOf: [{allOf: [" + ref("A") + "], type: string}]}"},
		"a nested entry saying something":          {"A: {allOf: [" + ref("A") + ", {allOf: [{$comment: c}, {minLength: 2}]}]}"},
		"a nested allOf no list":                   {"A: {allOf: [" + ref("A") + ", {allOf: {}}]}"},
	} {
		table := bound(t, pureReferenceSpec(schemas, false), self)
		assert.Empty(t, table.Loops(), name)
	}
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
// past the chains finds no loop of pure references, and one that reads the
// chains and the pure references finds it.
func TestBind_ABudgetRunningOutLeavesThePureReferencesUnread(t *testing.T) {
	t.Parallel()
	src := pureReferenceSpec([]string{"C: {allOf: [{$ref: '#/components/schemas/C'}]}"}, false)
	full := bound(t, src, self)
	require.Len(t, full.Loops(), 1)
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

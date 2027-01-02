// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// groupChain returns a service whose single operation sits level groups down,
// the top-level group counting as level 0.
func groupChain(level int) *ir.Document {
	groups := []ir.OperationGroup{{Operations: []ir.Operation{{ID: ir.OperationID(fmt.Sprintf("op%d", level))}}}}
	for range level {
		groups = []ir.OperationGroup{{Groups: groups}}
	}
	return &ir.Document{Services: []ir.Service{{Groups: groups}}}
}

func TestForEachOperation_NilDocument(t *testing.T) {
	t.Parallel()
	called := false
	truncated := ir.ForEachOperation(nil, func(ir.Operation) { called = true })
	assert.False(t, truncated)
	assert.False(t, called)
}

func TestForEachOperation_VisitsDeclarationOrder(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Services: []ir.Service{
		{Groups: []ir.OperationGroup{
			{Operations: []ir.Operation{{ID: "a"}}, Groups: []ir.OperationGroup{{Operations: []ir.Operation{{ID: "b"}}}}},
			{Operations: []ir.Operation{{ID: "c"}}},
		}},
		{Groups: []ir.OperationGroup{{Operations: []ir.Operation{{ID: "d"}}}}},
	}}
	var got []ir.OperationID
	truncated := ir.ForEachOperation(doc, func(operation ir.Operation) { got = append(got, operation.ID) })
	assert.False(t, truncated)
	assert.Equal(t, []ir.OperationID{"a", "b", "c", "d"}, got)
}

func TestForEachOperation_AtTheCap(t *testing.T) {
	t.Parallel()
	var got []ir.OperationID
	truncated := ir.ForEachOperation(groupChain(ir.MaxGroupDepth), func(operation ir.Operation) { got = append(got, operation.ID) })
	assert.False(t, truncated, "an operation at the cap is still reached")
	assert.Equal(t, []ir.OperationID{ir.OperationID(fmt.Sprintf("op%d", ir.MaxGroupDepth))}, got)
}

func TestForEachOperation_OneBeyondTheCap(t *testing.T) {
	t.Parallel()
	var got []ir.OperationID
	truncated := ir.ForEachOperation(groupChain(ir.MaxGroupDepth+1), func(operation ir.Operation) { got = append(got, operation.ID) })
	require.True(t, truncated, "an operation past the cap goes unvisited, and the walk says so")
	assert.Empty(t, got)
}

// TestForEachOperation_TruncationSkipsOnlyTheDeepGroups declares the truncated
// group first, among its siblings and among services, so a clean one after it
// would lose the report if its result overwrote it, or go unvisited if the cut
// ended the walk.
func TestForEachOperation_TruncationSkipsOnlyTheDeepGroups(t *testing.T) {
	t.Parallel()
	deep := groupChain(ir.MaxGroupDepth + 1).Services[0].Groups
	doc := &ir.Document{Services: []ir.Service{
		{Groups: append(deep, ir.OperationGroup{Operations: []ir.Operation{{ID: "sibling"}}})},
		{Groups: []ir.OperationGroup{{Operations: []ir.Operation{{ID: "later"}}}}},
	}}
	var got []ir.OperationID
	truncated := ir.ForEachOperation(doc, func(operation ir.Operation) { got = append(got, operation.ID) })
	assert.True(t, truncated, "a clean group or service after the cut keeps the report")
	assert.Equal(t, []ir.OperationID{"sibling", "later"}, got, "the cut skips only the groups past the cap")
}

// operationIDs collects the operations ForEachOperation visits, in order, and
// whether it reported a cut.
func operationIDs(doc *ir.Document) ([]ir.OperationID, bool) {
	var got []ir.OperationID
	truncated := ir.ForEachOperation(doc, func(operation ir.Operation) { got = append(got, operation.ID) })
	return got, truncated
}

// TestForEachOperation_ASelfContainingGroupSliceIsWalkedOnce holds the walk to
// ending on groups that contain themselves. An unguarded walk follows them to
// the cap, which takes for ever in practice once there are two. Each operation
// is visited once and nothing is reported cut, since nothing was skipped that
// had not been seen.
func TestForEachOperation_ASelfContainingGroupSliceIsWalkedOnce(t *testing.T) {
	t.Parallel()
	one := []ir.OperationGroup{{Operations: []ir.Operation{{ID: "a"}}}}
	one[0].Groups = one

	outer := []ir.OperationGroup{{Operations: []ir.Operation{{ID: "x"}}}}
	inner := []ir.OperationGroup{{Operations: []ir.Operation{{ID: "y"}}, Groups: outer}}
	outer[0].Groups = inner

	for _, tt := range []struct {
		name   string
		groups []ir.OperationGroup
		want   []ir.OperationID
	}{
		{"a group that is its own subgroup", one, []ir.OperationID{"a"}},
		{"two slices that hold each other", outer, []ir.OperationID{"x", "y"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, truncated := operationIDs(&ir.Document{Services: []ir.Service{{Groups: tt.groups}}})
			assert.False(t, truncated)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestForEachOperation_SharingWithoutACycleStillCostsTheUnfoldedSize pins what
// stays as it was. A group slice two places hold is walked from each, and so is
// a prefix of a slice from inside it, which is another reference: only the
// way back into a slice already being walked is cut.
func TestForEachOperation_SharingWithoutACycleStillCostsTheUnfoldedSize(t *testing.T) {
	t.Parallel()
	shared := []ir.OperationGroup{{Operations: []ir.Operation{{ID: "s"}}}}
	prefix := []ir.OperationGroup{
		{Operations: []ir.Operation{{ID: "p"}}},
		{Operations: []ir.Operation{{ID: "q"}}},
	}
	prefix[1].Groups = prefix[:1]

	got, truncated := operationIDs(&ir.Document{Services: []ir.Service{
		{Groups: shared}, {Groups: shared}, {Groups: prefix},
	}})
	assert.False(t, truncated)
	assert.Equal(t, []ir.OperationID{"s", "s", "p", "q", "p"}, got)
}

// TestForEachOperation_AWalkCutAtTheCapLeavesWhatItEntered holds the walk to
// leaving every group slice it entered, on the way back from a cut as from
// anywhere else. Two services share one chain that runs past the cap, so the
// second walks the slices the first did: one the first left marked as entered
// would read to the second as a cycle, and the operation at its top would go
// unvisited.
func TestForEachOperation_AWalkCutAtTheCapLeavesWhatItEntered(t *testing.T) {
	t.Parallel()
	chain := groupChain(ir.MaxGroupDepth + 1).Services[0].Groups
	chain[0].Operations = []ir.Operation{{ID: "top"}}

	got, truncated := operationIDs(&ir.Document{Services: []ir.Service{{Groups: chain}, {Groups: chain}}})
	assert.True(t, truncated)
	assert.Equal(t, []ir.OperationID{"top", "top"}, got, "the second service walks the chain as the first did")
}

func TestForEachGroup_NilDocument(t *testing.T) {
	t.Parallel()
	called := false
	truncated := ir.ForEachGroup(nil, func(ir.OperationGroup) { called = true })
	assert.False(t, truncated)
	assert.False(t, called)
}

// TestForEachGroup_VisitsEachGroupBeforeThoseItNests holds the walk to
// declaration order, a group before its own groups and those before its next
// sibling, across services, so a walk visiting a group after its nested ones,
// or a level at a time, reorders what it reports.
func TestForEachGroup_VisitsEachGroupBeforeThoseItNests(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Services: []ir.Service{
		{Groups: []ir.OperationGroup{
			{ID: "a", Groups: []ir.OperationGroup{{ID: "a/1", Groups: []ir.OperationGroup{{ID: "a/1/1"}}}, {ID: "a/2"}}},
			{ID: "b"},
		}},
		{Groups: []ir.OperationGroup{{ID: "c"}}},
	}}
	var got []ir.GroupID
	truncated := ir.ForEachGroup(doc, func(operationGroup ir.OperationGroup) { got = append(got, operationGroup.ID) })
	assert.False(t, truncated)
	assert.Equal(t, []ir.GroupID{"a", "a/1", "a/1/1", "a/2", "b", "c"}, got)
}

// TestForEachGroup_ReportsTheGroupsPastTheCap holds the walk to visiting a
// group at the cap and not the one below it, and to saying so.
func TestForEachGroup_ReportsTheGroupsPastTheCap(t *testing.T) {
	t.Parallel()
	visited := 0
	truncated := ir.ForEachGroup(groupChain(ir.MaxGroupDepth+1), func(ir.OperationGroup) { visited++ })
	assert.True(t, truncated)
	assert.Equal(t, ir.MaxGroupDepth+1, visited, "levels 0 to the cap, and not the one past it")
}

// operationAt is what ForEachOperationAt hands for one operation: its ID, the
// service's and those of the groups enclosing it, outermost first.
type operationAt struct {
	operation ir.OperationID
	service   ir.ServiceID
	groups    []ir.GroupID
}

// operationsAt returns what ForEachOperationAt within limit hands for each
// operation of doc, and whether it reported the walk cut.
func operationsAt(limit int, doc *ir.Document) ([]operationAt, bool) {
	var got []operationAt
	truncated := ir.ForEachOperationAtWithin(limit, doc, func(operation ir.Operation, place ir.OperationContext) {
		at := operationAt{operation: operation.ID, service: place.Service.ID}
		for _, operationGroup := range place.Groups {
			at.groups = append(at.groups, operationGroup.ID)
		}
		got = append(got, at)
	})
	return got, truncated
}

// TestForEachOperationAt_HandsEachOperationItsPlace holds the walk to handing
// each operation the service holding it and its enclosing groups, outermost
// first. A sibling declared after a nested group follows it, so a path the walk
// does not shorten on the way out names the nested group there, and a second
// service follows the first, so a service not taken afresh names the first.
func TestForEachOperationAt_HandsEachOperationItsPlace(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Services: []ir.Service{
		{ID: "service/one", Groups: []ir.OperationGroup{
			{
				ID: "group/a", Operations: []ir.Operation{{ID: "a"}},
				Groups: []ir.OperationGroup{{ID: "group/a/1", Operations: []ir.Operation{{ID: "a1"}}}},
			},
			{ID: "group/b", Operations: []ir.Operation{{ID: "b"}}},
		}},
		{ID: "service/two", Groups: []ir.OperationGroup{{ID: "group/c", Operations: []ir.Operation{{ID: "c"}}}}},
	}}

	got, truncated := operationsAt(ir.MaxWalkSteps, doc)

	assert.False(t, truncated)
	want := []operationAt{
		{operation: "a", service: "service/one", groups: []ir.GroupID{"group/a"}},
		{operation: "a1", service: "service/one", groups: []ir.GroupID{"group/a", "group/a/1"}},
		{operation: "b", service: "service/one", groups: []ir.GroupID{"group/b"}},
		{operation: "c", service: "service/two", groups: []ir.GroupID{"group/c"}},
	}
	assert.Empty(t, cmp.Diff(want, got, cmp.AllowUnexported(operationAt{})), "places (-want +got)")
}

// TestForEachOperationAt_WalksAsForEachOperationDoes holds the walk to the
// operations ForEachOperation visits, in its order and with its report, at
// every limit a mixed document can be cut at, at the depth cap and past it,
// and on group slices that contain themselves.
func TestForEachOperationAt_WalksAsForEachOperationDoes(t *testing.T) {
	t.Parallel()
	mixed := &ir.Document{Services: []ir.Service{
		{Groups: []ir.OperationGroup{
			{Operations: []ir.Operation{{ID: "a"}, {ID: "b"}}, Groups: []ir.OperationGroup{{Operations: []ir.Operation{{ID: "c"}}}}},
			{Operations: []ir.Operation{{ID: "d"}}},
		}},
		{Groups: []ir.OperationGroup{{Operations: []ir.Operation{{ID: "e"}}}}},
	}}
	// One step for each of the four groups and each of the five operations.
	const mixedSteps = 9
	selfContaining := []ir.OperationGroup{{Operations: []ir.Operation{{ID: "self"}}}}
	selfContaining[0].Groups = selfContaining

	type walkCase struct {
		doc   *ir.Document
		limit int
	}
	cases := make([]walkCase, 0, mixedSteps+5)
	for limit := range mixedSteps + 2 {
		cases = append(cases, walkCase{mixed, limit})
	}
	cases = append(cases,
		walkCase{groupChain(ir.MaxGroupDepth), ir.MaxWalkSteps},
		walkCase{groupChain(ir.MaxGroupDepth + 1), ir.MaxWalkSteps},
		walkCase{&ir.Document{Services: []ir.Service{{Groups: selfContaining}}}, ir.MaxWalkSteps},
	)
	for i, tc := range cases {
		var want []ir.OperationID
		wantCut := ir.ForEachOperationWithin(tc.limit, tc.doc, func(operation ir.Operation) { want = append(want, operation.ID) })
		got, cut := operationsAt(tc.limit, tc.doc)

		var gotIDs []ir.OperationID
		for _, at := range got {
			gotIDs = append(gotIDs, at.operation)
		}
		assert.Equal(t, want, gotIDs, "case %d, limit %d", i, tc.limit)
		assert.Equal(t, wantCut, cut, "case %d, limit %d", i, tc.limit)
	}

	// The limits above reach both sides of the mixed document's end.
	assert.False(t, ir.ForEachOperationWithin(mixedSteps, mixed, func(ir.Operation) {}))
	assert.True(t, ir.ForEachOperationWithin(mixedSteps-1, mixed, func(ir.Operation) {}))
}

func TestForEachOperationAt_NilDocument(t *testing.T) {
	t.Parallel()
	called := false
	truncated := ir.ForEachOperationAt(nil, func(ir.Operation, ir.OperationContext) { called = true })
	assert.False(t, truncated)
	assert.False(t, called)
}

// TestForEachOperation_CopiesNoPlace holds the walks that hand no place to
// copying none: over a chain of groups at the depth cap, ForEachGroup and
// ForEachOperation each allocate less than ForEachOperationAt, which copies
// every enclosing group into the place it hands. It is not run in parallel:
// AllocsPerRun measures the process.
func TestForEachOperation_CopiesNoPlace(t *testing.T) {
	doc := groupChain(ir.MaxGroupDepth)
	allocsWithPlace := testing.AllocsPerRun(10, func() { ir.ForEachOperationAt(doc, func(ir.Operation, ir.OperationContext) {}) })

	assert.Less(t, testing.AllocsPerRun(10, func() { ir.ForEachGroup(doc, func(ir.OperationGroup) {}) }), allocsWithPlace)
	assert.Less(t, testing.AllocsPerRun(10, func() { ir.ForEachOperation(doc, func(ir.Operation) {}) }), allocsWithPlace)
}

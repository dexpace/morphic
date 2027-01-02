// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"hash/crc32"
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// recorder is an ir.CycleVisitor that records each path it is shown and each
// cycle it is told of, pruning wherever prune says, and logs each visit to log
// when one is shared with other recorders.
type recorder struct {
	name   string
	prune  func(path string) bool
	log    *[]string
	paths  []string
	cycles []valueCycle
}

func (r *recorder) Visit(_ reflect.Value, at ir.WalkPath) bool {
	path := at.String()
	r.paths = append(r.paths, path)
	if r.log != nil {
		*r.log = append(*r.log, r.name+" "+path)
	}
	return r.prune == nil || !r.prune(path)
}

func (r *recorder) Cycle(at, entered ir.WalkPath, ref reflect.Type) {
	r.cycles = append(r.cycles, valueCycle{Path: at.String(), Entered: entered.String(), Type: ref.String()})
}

// pruneOneIn returns a pruning rule that prunes about one path in n, the ones
// salt picks, so that recorders built with different salts prune different
// parts of one document.
func pruneOneIn(n uint32, salt string) func(string) bool {
	return func(path string) bool {
		return crc32.ChecksumIEEE([]byte(salt+path))%n == 0
	}
}

// sharedAndAlone walks root once with a recorder per rule, and again with each
// rule's recorder alone, and returns both sets with the shared walk's truncation
// and whether any lone walk truncated.
func sharedAndAlone(root any, rules []func(string) bool) (shared, alone []*recorder, sharedCut, aloneCut bool) {
	visitors := make([]ir.Visitor, len(rules))
	for i, rule := range rules {
		recorder := &recorder{prune: rule}
		shared = append(shared, recorder)
		visitors[i] = recorder
	}
	sharedCut = ir.WalkDocument(root, "document", visitors...)
	for _, rule := range rules {
		recorder := &recorder{prune: rule}
		alone = append(alone, recorder)
		aloneCut = ir.WalkDocument(root, "document", recorder) || aloneCut
	}
	return shared, alone, sharedCut, aloneCut
}

// assertSameWalks holds each shared recorder to having been shown and told
// exactly what the lone one beside it was.
func assertSameWalks(t *testing.T, shared, alone []*recorder, context any) {
	t.Helper()
	for i := range shared {
		require.Empty(t, cmp.Diff(alone[i].paths, shared[i].paths), "visitor %d's paths, in %+v", i, context)
		require.Empty(t, cmp.Diff(alone[i].cycles, shared[i].cycles), "visitor %d's cycles, in %+v", i, context)
	}
}

// TestWalkDocument_VisitorsShareOneTraversal holds the visitors to one traversal,
// called in the order given: each value is shown to every visitor before the
// walk moves on, which separate walks, one per visitor, would not do.
func TestWalkDocument_VisitorsShareOneTraversal(t *testing.T) {
	t.Parallel()
	var log []string
	first, second := &recorder{name: "first", log: &log}, &recorder{name: "second", log: &log}
	doc := &ir.Document{Name: "api", Types: ir.TypeRegistry{"type/x/M": &ir.Model{ID: "type/x/M"}}}

	ir.WalkDocument(doc, "document", first, second)
	require.Greater(t, len(log), 4, "the walk must reach more than the root")
	for i := 0; i < len(log); i += 2 {
		assert.Equal(t, "first "+first.paths[i/2], log[i])
		assert.Equal(t, "second "+first.paths[i/2], log[i+1])
	}
}

// TestWalkDocument_APrunedVisitorStillMeetsASharedPointerElsewhere holds the walk
// to reading a pointer from each holder for each visitor. Here one pointer is
// held at document.A and at document.B; the first visitor prunes document.A, so
// it meets the pointer at document.B alone, and the second, which prunes
// nothing, meets it at both.
func TestWalkDocument_APrunedVisitorStillMeetsASharedPointerElsewhere(t *testing.T) {
	t.Parallel()
	shared := &ptrNode{}
	root := struct{ A, B *ptrNode }{A: shared, B: shared}
	rules := []func(string) bool{func(path string) bool { return path == "document.A" }, nil}

	got, want, _, _ := sharedAndAlone(root, rules)
	assert.Contains(t, got[0].paths, "document.B.Next", "the first visitor meets the pointer where it alone enters it")
	assert.NotContains(t, got[0].paths, "document.A.Next", "and does not enter the holder it pruned")
	assert.Contains(t, got[1].paths, "document.A.Next", "the second meets the pointer at the first holder")
	assert.Contains(t, got[1].paths, "document.B.Next", "and again at the second, which the encoding writes too")
	assertSameWalks(t, got, want, root)
}

// TestWalkDocument_EachVisitorSeesTheWalkItWouldSeeAlone draws documents of
// shared and cyclic values at random, and visitors each pruning a different
// share of them, and holds every visitor of the one walk to the paths, cycles
// and truncation it meets walking alone. The seed is fixed, so a failure can be
// drawn again.
func TestWalkDocument_EachVisitorSeesTheWalkItWouldSeeAlone(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(813, 962))
	rules := []func(string) bool{nil, pruneOneIn(3, "a"), pruneOneIn(4, "b"), pruneOneIn(5, "c")}
	var differ int
	for range 400 {
		nodes := randomGraph(r)
		values := buildGraph(nodes)
		model := &ir.Model{ID: "type/x/M"}
		for i := range values {
			model.Examples = append(model.Examples, ir.Example{Value: &values[i]})
		}
		doc := &ir.Document{Types: ir.TypeRegistry{model.ID: model}}

		shared, alone, sharedCut, aloneCut := sharedAndAlone(doc, rules)
		assertSameWalks(t, shared, alone, nodes)
		require.Equal(t, aloneCut, sharedCut, "%+v", nodes)
		if !cmp.Equal(alone[0].paths, alone[1].paths) {
			differ++
		}
	}
	assert.Greater(t, differ, 100, "the rules must prune often enough to give visitors different walks")
}

// TestWalkDocument_TruncationIsAnyVisitorsWalk holds the flag to what the
// visitors' own walks report: cut short when any of them reaches past the cap,
// and not when the only one that would have pruned above it.
func TestWalkDocument_TruncationIsAnyVisitorsWalk(t *testing.T) {
	t.Parallel()
	deep := irtest.NestedListValue(ir.MaxWalkDepth)
	stops := ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool { return false })
	walks := ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool { return true })

	assert.False(t, ir.WalkDocument(deep, "document", stops), "a visitor that prunes at the root reaches no cap")
	assert.True(t, ir.WalkDocument(deep, "document", stops, walks), "one visitor reaching the cap truncates the walk")
}

// TestWalkDocument_MoreVisitorsThanOneTraversalCarries holds the walk to its claim
// however many visitors share it: past the number one traversal carries, each
// is still shown the walk it would see alone, cycles included.
func TestWalkDocument_MoreVisitorsThanOneTraversalCarries(t *testing.T) {
	t.Parallel()
	loop := &ptrNode{}
	loop.Next = loop
	root := struct {
		Loop *ptrNode
		Kids []kidTree
		Doc  *ir.Document
	}{Loop: loop, Kids: []kidTree{{}, {Kids: []kidTree{{}}}}, Doc: listOf(3)}
	rules := make([]func(string) bool, 130)
	for i := range rules {
		rules[i] = pruneOneIn(uint32(2+i%7), strconv.Itoa(i))
	}

	shared, alone, _, _ := sharedAndAlone(root, rules)
	assertSameWalks(t, shared, alone, "130 visitors")
}

// TestWalkDocument_TruncationReachesPastOneTraversal holds the flag to the same
// rule when the visitors outnumber one traversal: a walk of 130 is cut short
// when any one of them reaches the cap, the first or the last, each in a
// traversal the others do not share, and not when every one prunes at the root.
func TestWalkDocument_TruncationReachesPastOneTraversal(t *testing.T) {
	t.Parallel()
	deep := irtest.NestedListValue(ir.MaxWalkDepth)
	stops := ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool { return false })
	walks := ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool { return true })
	visitorsWith := func(walking int) []ir.Visitor {
		visitors := make([]ir.Visitor, 130)
		for i := range visitors {
			visitors[i] = stops
		}
		if walking >= 0 {
			visitors[walking] = walks
		}
		return visitors
	}
	assert.False(t, ir.WalkDocument(deep, "document", visitorsWith(-1)...))
	assert.True(t, ir.WalkDocument(deep, "document", visitorsWith(0)...), "the first visitor's traversal reaches the cap")
	assert.True(t, ir.WalkDocument(deep, "document", visitorsWith(129)...), "the last visitor's traversal reaches the cap")
}

// TestWalkDocument_NilVisitorsAreSkipped pins the two ways to pass a visitor that
// is not there: a nil Visitor is skipped, and a nil VisitFunc prunes at the root.
// Neither panics, and a walk with no visitor reaches nothing and cuts nothing.
func TestWalkDocument_NilVisitorsAreSkipped(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Name: "api"}
	recorder := &recorder{}
	assert.False(t, ir.WalkDocument(doc, "document", nil, recorder, ir.VisitFunc(nil)))
	assert.Contains(t, recorder.paths, "document.Name", "a nil visitor beside it does not stop the others")

	deep := irtest.NestedListValue(ir.MaxWalkDepth)
	assert.False(t, ir.WalkDocument(deep, "document"), "no visitor, no walk")
	assert.False(t, ir.WalkDocument(deep, "document", nil), "a nil visitor is none")
	assert.False(t, ir.WalkDocument(deep, "document", ir.VisitFunc(nil)), "a nil VisitFunc prunes at the root")
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// walkLimit is how many values a test lets a walk reach before its visitor prunes
// everything below. A guard that goes missing then fails a count rather than
// hanging the run: the shapes below descend without end, and exponentially, when
// nothing stops them.
const walkLimit = 200

// walkBounded returns the paths root's walk reaches, pruning once there are
// walkLimit of them.
func walkBounded(root any) []string {
	var paths []string
	ir.WalkValues(root, "document", ir.VisitFunc(func(_ reflect.Value, at ir.WalkPath) bool {
		paths = append(paths, at.String())
		return len(paths) < walkLimit
	}))
	return paths
}

// valueCycle is one cycle a walk told its visitor of: where the walk met the
// reference again, where it had entered it, and the reference's Go type.
type valueCycle struct {
	Path, Entered, Type string
}

// valueCycles walks root from "document" with a recorder that prunes nothing
// and returns the cycles it was told of, in walk order, with whether the depth
// cap truncated the walk.
func valueCycles(root any) ([]valueCycle, bool) {
	var recorderValue recorder
	truncated := ir.WalkValues(root, "document", &recorderValue)
	return recorderValue.cycles, truncated
}

// kidTree is a struct whose slice of itself can hold the slice that holds it.
type kidTree struct{ Kids []kidTree }

// kidMap is a map that can hold itself as a value.
type kidMap map[string]kidMap

// ptrNode is a struct that can point at itself.
type ptrNode struct{ Next *ptrNode }

// TestWalkValues_SelfContainingSliceIsNotEnteredAgain holds the walk to ending on
// a list that contains itself (GitHub #736). Two elements make the descent
// exponential, which is what hung Verify. The visitor still sees the slice at
// the second meeting, as it sees a pointer, and nothing below it.
func TestWalkValues_SelfContainingSliceIsNotEnteredAgain(t *testing.T) {
	t.Parallel()
	kids := make([]kidTree, 2)
	kids[0].Kids, kids[1].Kids = kids, kids

	assert.Equal(t, []string{
		"document", "document.Kids",
		"document.Kids[0]", "document.Kids[0].Kids",
		"document.Kids[1]", "document.Kids[1].Kids",
	}, walkBounded(kidTree{Kids: kids}))
}

// TestWalkValues_SelfContainingMapIsNotEnteredAgain is the same claim for a map,
// the third kind of reference the encoder follows.
func TestWalkValues_SelfContainingMapIsNotEnteredAgain(t *testing.T) {
	t.Parallel()
	kidMapValue := kidMap{}
	kidMapValue["a"], kidMapValue["b"] = kidMapValue, kidMapValue

	assert.Equal(t, []string{
		"document", "document[a].key", "document[a]", "document[b].key", "document[b]",
	}, walkBounded(kidMapValue))
}

// TestWalkValues_ASliceReachedTwiceIsWalkedFromEach pins what stays as it was: a
// slice is not entered once, as a pointer is, since each way in is a place the
// encoder writes it out. Only a way in from inside itself is cut.
func TestWalkValues_ASliceReachedTwiceIsWalkedFromEach(t *testing.T) {
	t.Parallel()
	shared := []kidTree{{}}
	paths := walkBounded(struct{ A, B []kidTree }{A: shared, B: shared})

	assert.Contains(t, paths, "document.A[0].Kids")
	assert.Contains(t, paths, "document.B[0].Kids")
}

// TestWalkValues_APrefixOfASliceIsAnotherReference holds the length in a slice's
// identity. A prefix shares its backing array, and holding it is not holding the
// whole: the encoder writes the prefix and what is in it, and ends.
func TestWalkValues_APrefixOfASliceIsAnotherReference(t *testing.T) {
	t.Parallel()
	kids := make([]kidTree, 2)
	kids[1].Kids = kids[:1]

	assert.Equal(t, []string{
		"document", "document.Kids",
		"document.Kids[0]", "document.Kids[0].Kids",
		"document.Kids[1]", "document.Kids[1].Kids",
		"document.Kids[1].Kids[0]", "document.Kids[1].Kids[0].Kids",
	}, walkBounded(kidTree{Kids: kids}))
}

// firstField is a struct whose first field is another struct, so a pointer to
// the one and a pointer to the other hold one address.
type firstField struct {
	Head headStruct
	Tail string
}

type headStruct struct{ Name string }

// TestWalkValues_AReferenceIsIdentifiedByTypeAsWellAsAddress holds the walk to
// entering a struct reached after a pointer to its own first field. The two
// share an address and nothing else. A walk that keys a pointer by address alone
// takes the second for the first and skips everything beneath it.
func TestWalkValues_AReferenceIsIdentifiedByTypeAsWellAsAddress(t *testing.T) {
	t.Parallel()
	whole := &firstField{}
	root := struct {
		Head  *headStruct
		Whole *firstField
	}{Head: &whole.Head, Whole: whole}

	assert.Contains(t, walkBounded(root), "document.Whole.Tail")
}

// TestWalkValues_AnArrayOfReferencesIsWalkedElementByElement holds an array to
// being a value rather than a reference: it has no address of its own to track,
// and what it holds is walked as anything is.
func TestWalkValues_AnArrayOfReferencesIsWalkedElementByElement(t *testing.T) {
	t.Parallel()
	root := struct {
		Pointers [2]*ptrNode
		Trees    [1]kidTree
	}{Pointers: [2]*ptrNode{{}, {}}, Trees: [1]kidTree{{Kids: []kidTree{{}}}}}

	paths := walkBounded(root)
	assert.Contains(t, paths, "document.Pointers[1].Next")
	assert.Contains(t, paths, "document.Trees[0].Kids[0]")
}

// TestCycleVisitor_IsToldWhereAReferenceWasMetAgainAndEntered holds what a
// visitor is told to the three facts a caller acts on, for each kind of
// reference: where the walk was when it met the reference again, where it had
// gone inside it, and what it is.
func TestCycleVisitor_IsToldWhereAReferenceWasMetAgainAndEntered(t *testing.T) {
	t.Parallel()
	loop := &ptrNode{}
	loop.Next = loop
	kids := make([]kidTree, 1)
	kids[0].Kids = kids
	kidMapValue := kidMap{}
	kidMapValue["a"] = kidMapValue

	for _, tt := range []struct {
		name string
		root any
		want []valueCycle
	}{
		{"a pointer", loop, []valueCycle{{Path: "document.Next", Entered: "document", Type: "*ir_test.ptrNode"}}},
		{"a slice", kidTree{Kids: kids}, []valueCycle{{Path: "document.Kids[0].Kids", Entered: "document.Kids", Type: "[]ir_test.kidTree"}}},
		{"a map", kidMapValue, []valueCycle{{Path: "document[a]", Entered: "document", Type: "ir_test.kidMap"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, truncated := valueCycles(tt.root)
			assert.False(t, truncated)
			assert.Empty(t, cmp.Diff(tt.want, got))
		})
	}
}

// TestCycleVisitor_IsToldNothingOfAnAcyclicGraph is the other side: references
// shared between places, none holding another, are not cycles however often the
// walk meets them, and nor is one reference of a type inside another of the same
// type.
func TestCycleVisitor_IsToldNothingOfAnAcyclicGraph(t *testing.T) {
	t.Parallel()
	leaf := &ptrNode{}
	shared := []kidTree{{}}
	sharedMap := kidMap{"x": nil}
	root := struct {
		A, B   *ptrNode
		C, D   []kidTree
		M1, M2 kidMap
		Nested kidMap
	}{
		A: &ptrNode{Next: leaf}, B: &ptrNode{Next: leaf},
		C: shared, D: shared,
		M1: sharedMap, M2: sharedMap,
		Nested: kidMap{"a": kidMap{"x": nil}},
	}

	got, truncated := valueCycles(root)
	assert.False(t, truncated)
	assert.Empty(t, got)
}

// TestCycleVisitor_IsToldInADeterministicOrder holds the order cycles are told
// in: two cycles under different map entries, found again and again, come in
// one order, so a violation list built from them does not depend on Go's map
// iteration.
func TestCycleVisitor_IsToldInADeterministicOrder(t *testing.T) {
	t.Parallel()
	mkLoop := func() *ptrNode {
		ptrNodeValue := &ptrNode{}
		ptrNodeValue.Next = ptrNodeValue
		return ptrNodeValue
	}
	root := map[string]*ptrNode{"a": mkLoop(), "b": mkLoop(), "c": mkLoop()}

	first, _ := valueCycles(root)
	require.Len(t, first, 3)
	for range 20 {
		again, _ := valueCycles(root)
		require.Empty(t, cmp.Diff(first, again))
	}
	assert.Equal(t, "document[a].Next", first[0].Path)
}

// deepListCycles is a [listVisits] that is an ir.CycleVisitor too, reading no
// cycle it is told of, which keeps the walk one that tells cycles, as a plain
// visitor would not. A walk asks a visitor for Cycle at run time, so a caller
// converts it, for the build to refuse one that has stopped being a
// CycleVisitor.
type deepListCycles struct{ *listVisits }

func (deepListCycles) Cycle(_, _ ir.WalkPath, _ reflect.Type) {}

// TestCycleVisitor_WalkReportsTruncation holds the flag a walk owes its caller
// when it tells cycles too: a cycle past the depth cap is not found by a walk
// that stopped.
func TestCycleVisitor_WalkReportsTruncation(t *testing.T) {
	t.Parallel()
	root := irtest.NestedListValue(ir.MaxWalkDepth)

	deep := walkDeepList(func(listVisitsValue *listVisits) bool {
		return ir.WalkValues(root, "document", ir.CycleVisitor(deepListCycles{listVisitsValue}))
	})

	assert.True(t, deep.truncated, "WalkValues with a CycleVisitor must report truncation at ir.MaxWalkDepth")
	deep.requireDeepestRendered(t)
}

// nodeKind is what a node of a random graph is built as: one of the three
// references through which a value holds others.
type nodeKind int

const (
	constructorNode nodeKind = iota // a *ir.ConstructorValue, holding its arguments
	listNode                        // a []ir.Value, holding its elements
	objectNode                      // a []ir.Field, holding its members' values
)

// graphNode is one node of the random graphs the encoder comparison builds: a
// constructor (a pointer), a list or an object (each a slice), holding the
// nodes it points at.
type graphNode struct {
	kind nodeKind
	out  []int
}

// buildGraph materializes nodes as ir values, returning one value per node. A
// node's value holds the values of the nodes it points at, so an edge back to
// an ancestor makes the Go value contain itself.
func buildGraph(nodes []graphNode) []ir.Value {
	constructors := make([]*ir.ConstructorValue, len(nodes))
	lists := make([][]ir.Value, len(nodes))
	objects := make([][]ir.Field, len(nodes))
	for i, graphNode := range nodes {
		switch {
		case graphNode.kind == constructorNode:
			constructors[i] = &ir.ConstructorValue{Scalar: "type/x/S", Name: "n"}
		case len(graphNode.out) == 0: // an empty list or object stays nil
		case graphNode.kind == listNode:
			lists[i] = make([]ir.Value, len(graphNode.out))
		case graphNode.kind == objectNode:
			objects[i] = make([]ir.Field, len(graphNode.out))
		}
	}
	ref := func(i int) ir.Value {
		switch nodes[i].kind {
		case constructorNode:
			return ir.Value{Kind: ir.ValueConstructor, Constructor: constructors[i]}
		case listNode:
			return ir.Value{Kind: ir.ValueList, List: lists[i]}
		default:
			return ir.Value{Kind: ir.ValueObject, Object: objects[i]}
		}
	}
	for i, graphNode := range nodes {
		for k, j := range graphNode.out {
			switch graphNode.kind {
			case constructorNode:
				constructors[i].Args = append(constructors[i].Args, ref(j))
			case listNode:
				lists[i][k] = ref(j)
			case objectNode:
				objects[i][k] = ir.Field{Name: "f", Value: ref(j)}
			}
		}
	}
	values := make([]ir.Value, len(nodes))
	for i := range nodes {
		values[i] = ref(i)
	}
	return values
}

// hasCycle reports whether any node of nodes can reach itself, by the textbook
// three-colour search over the graph as drawn, which shares nothing with the
// walk or the encoder.
func hasCycle(nodes []graphNode) bool {
	const (
		unseen = iota
		onPath
		done
	)
	state := make([]int, len(nodes))
	var visit func(i int) bool
	visit = func(i int) bool {
		state[i] = onPath
		for _, j := range nodes[i].out {
			if state[j] == onPath || (state[j] == unseen && visit(j)) {
				return true
			}
		}
		state[i] = done
		return false
	}
	for i := range nodes {
		if state[i] == unseen && visit(i) {
			return true
		}
	}
	return false
}

// unfoldedConstructors counts the constructors met in reading nodes as the tree
// the document's JSON encodes, one for each way in, except that a node met
// again from inside itself is not entered: the count a traversal that ends at
// cycles must reach, worked out on the graph as drawn.
func unfoldedConstructors(nodes []graphNode) int {
	onPath := make([]bool, len(nodes))
	var count func(i int) int
	count = func(i int) int {
		if onPath[i] {
			return 0
		}
		onPath[i] = true
		n := 0
		if nodes[i].kind == constructorNode {
			n++
		}
		for _, j := range nodes[i].out {
			n += count(j)
		}
		onPath[i] = false
		return n
	}
	total := 0
	for i := range nodes {
		total += count(i)
	}
	return total
}

// randomGraph draws up to five nodes, each a constructor, a list or an object
// pointing at up to two nodes. It is small so that a graph without a cycle
// unfolds into few enough values for the encoder to write it out.
func randomGraph(random *rand.Rand) []graphNode {
	nodes := make([]graphNode, 1+random.IntN(5))
	for i := range nodes {
		nodes[i].kind = nodeKind(random.IntN(3))
		for range random.IntN(3) {
			nodes[i].out = append(nodes[i].out, random.IntN(len(nodes)))
		}
	}
	return nodes
}

// countEdges counts what TypeEdges yields from td, stopping one past limit, so
// that a missing guard fails a count rather than hanging the run.
func countEdges(typeDef ir.TypeDef, limit int) int {
	n := 0
	for range ir.TypeEdges(typeDef) {
		if n++; n > limit {
			break
		}
	}
	return n
}

// TestCycleVisitor_AgreesWithTheEncoder holds the claim the verifier rests on:
// a document is called cyclic exactly when the encoder refuses it. Graphs are
// drawn at random and three judges asked about each: a search that never sees a
// Go value, the walk, and the encoder. A walk that called a shared value a
// cycle, or missed a cycle through a constructor, a list, an object or a mix,
// would split from the other two on one of them. TypeEdges is held to the same
// graphs by the constructors it meets. The seed is fixed, so a failure can be drawn again.
func TestCycleVisitor_AgreesWithTheEncoder(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(573, 736))
	var cyclic, acyclic int
	for range 400 {
		nodes := randomGraph(r)
		values := buildGraph(nodes)
		model := &ir.Model{ID: "type/x/M", Name: ir.Naming{Source: "m", Canonical: "m"}}
		for i := range values {
			model.Examples = append(model.Examples, ir.Example{Value: &values[i]})
		}
		doc := &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{model.ID: model}}

		want := hasCycle(nodes)
		cycles, truncated := valueCycles(doc)
		require.False(t, truncated, "%+v", nodes)
		require.Equal(t, want, len(cycles) > 0, "the walk disagrees with the graph drawn: %+v", nodes)
		require.Equal(t, want, irtest.RefusedAsCyclic(doc), "the encoder disagrees with the graph drawn: %+v", nodes)
		constructors := unfoldedConstructors(nodes)
		require.Equal(t, constructors, countEdges(model, constructors),
			"TypeEdges does not end where the graph drawn does: %+v", nodes)
		if want {
			cyclic++
		} else {
			acyclic++
		}
	}
	assert.Greater(t, cyclic, 40, "the draw must reach cycles often enough to test them")
	assert.Greater(t, acyclic, 40, "and acyclic graphs, shared or not, often enough to test those")
}

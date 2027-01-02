// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"reflect"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// filterRecorder is an ir.FilteredVisitor recording the path of each value it
// is shown, and pruning beneath each value prune names.
type filterRecorder struct {
	filter ir.WalkFilter
	prune  func(reflect.Value) bool
	paths  []string
}

func (r *filterRecorder) Visit(value reflect.Value, at ir.WalkPath) bool {
	r.paths = append(r.paths, at.String())
	return r.prune == nil || !r.prune(value)
}

func (r *filterRecorder) WalkFilter() ir.WalkFilter { return r.filter }

// filterCycleRecorder is a filtered CycleVisitor recording both visits and
// cycles.
type filterCycleRecorder struct {
	recorder
	filter ir.WalkFilter
}

func (r *filterCycleRecorder) WalkFilter() ir.WalkFilter { return r.filter }

// filterDocument holds a value of each kind a WalkFilter tells apart: structs,
// built-in and named strings, an interface, pointers, slices, maps and
// integers.
func filterDocument() *ir.Document {
	return &ir.Document{
		Name: "api",
		Types: ir.TypeRegistry{
			"type/x/A": &ir.Model{
				ID:   "type/x/A",
				Name: ir.Naming{Source: "A", Canonical: "a"},
				Properties: []ir.Property{{
					ID:   "property/x/A/p",
					Name: ir.Naming{Source: "p", Canonical: "p"},
					Type: ir.TypeRef{Target: "type/x/B"},
				}},
			},
			"type/x/B": &ir.Scalar{
				ID:          "type/x/B",
				Name:        ir.Naming{Source: "B", Canonical: "b"},
				Constraints: &ir.Constraints{Min: new(ir.DecimalLiteral("1"))},
			},
		},
		Sources: []ir.SourceInfo{{Format: "openapi@3.1", Path: "a.yaml"}},
	}
}

// pathsWhere returns the path of each value of root that match accepts, in walk
// order, from a visitor shown every value and pruning where prune says.
func pathsWhere(root any, match, prune func(reflect.Value) bool) []string {
	var paths []string
	ir.WalkDocument(root, "document", ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
		if !match(value) {
			return true
		}
		paths = append(paths, at.String())
		return prune == nil || !prune(value)
	}))
	return paths
}

// TestWalkDocument_ShowsAFilteredVisitorWhatItsFilterMatches holds each kind of
// filter, and each kind of exact type, to the values a visitor shown every
// value would read, both alone and paired in one walk.
func TestWalkDocument_ShowsAFilteredVisitorWhatItsFilterMatches(t *testing.T) {
	t.Parallel()
	plain := reflect.TypeFor[string]()
	ofType := func(target reflect.Type) func(reflect.Value) bool {
		return func(value reflect.Value) bool { return value.Type() == target }
	}
	tests := []struct {
		name   string
		filter ir.WalkFilter
		match  func(reflect.Value) bool
	}{
		{"no kind or type matches nothing", ir.WalkFilter{}, func(reflect.Value) bool { return false }},
		{"unknown kind bits and nil types are ignored", ir.WalkFilter{Kinds: ir.WalkKindSet(1 << 7), Types: []reflect.Type{nil}},
			func(reflect.Value) bool { return false }},
		{"structs", ir.WalkFilter{Kinds: ir.WalkStructs},
			func(value reflect.Value) bool { return value.Kind() == reflect.Struct }},
		{"strings", ir.WalkFilter{Kinds: ir.WalkStrings},
			func(value reflect.Value) bool { return value.Kind() == reflect.String }},
		{"named strings", ir.WalkFilter{Kinds: ir.WalkNamedStrings},
			func(value reflect.Value) bool { return value.Kind() == reflect.String && value.Type() != plain }},
		{"the built-in string type", ir.WalkFilter{Types: []reflect.Type{plain}}, ofType(plain)},
		{"a named string type", ir.WalkFilter{Types: []reflect.Type{reflect.TypeFor[ir.TypeID]()}},
			ofType(reflect.TypeFor[ir.TypeID]())},
		{"a struct type", ir.WalkFilter{Types: []reflect.Type{namingType}}, ofType(namingType)},
		{"an interface type", ir.WalkFilter{Types: []reflect.Type{reflect.TypeFor[ir.TypeDef]()}},
			ofType(reflect.TypeFor[ir.TypeDef]())},
		{"a pointer type", ir.WalkFilter{Types: []reflect.Type{reflect.TypeFor[*ir.Model]()}},
			ofType(reflect.TypeFor[*ir.Model]())},
		{"a slice type", ir.WalkFilter{Types: []reflect.Type{reflect.TypeFor[[]ir.Property]()}},
			ofType(reflect.TypeFor[[]ir.Property]())},
		{"a map type", ir.WalkFilter{Types: []reflect.Type{reflect.TypeFor[ir.TypeRegistry]()}},
			ofType(reflect.TypeFor[ir.TypeRegistry]())},
		{"kinds and types unite", ir.WalkFilter{Kinds: ir.WalkNamedStrings, Types: []reflect.Type{namingType}},
			func(value reflect.Value) bool {
				return value.Type() == namingType || value.Kind() == reflect.String && value.Type() != plain
			}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := filterDocument()
			first := &filterRecorder{filter: tc.filter}
			second := &filterRecorder{filter: tc.filter}
			ir.WalkDocument(doc, "document", first, second)
			want := pathsWhere(doc, tc.match, nil)
			assert.Empty(t, cmp.Diff(want, first.paths), "first (-shown every value +filtered)")
			assert.Empty(t, cmp.Diff(want, second.paths), "second (-shown every value +filtered)")
		})
	}
}

// TestWalkDocument_AFilteredVisitorPrunesAndStopsAsUnfiltered holds a filtered
// visitor's pruning and value limit to the same visitor shown every value: a
// skipped value counts towards the limit and is descended into.
func TestWalkDocument_AFilteredVisitorPrunesAndStopsAsUnfiltered(t *testing.T) {
	t.Parallel()
	doc := filterDocument()
	property := reflect.TypeFor[ir.Property]()
	match := func(value reflect.Value) bool { return value.Type() == property || value.Type() == namingType }
	prune := func(value reflect.Value) bool { return value.Type() == property }
	total := len(pathsWhere(doc, func(reflect.Value) bool { return true }, nil))
	require.Greater(t, total, 10)
	for limit := 1; limit <= total+1; limit++ {
		recorder := &filterRecorder{filter: ir.WalkFilter{Types: []reflect.Type{property, namingType}}, prune: prune}
		var unfiltered []string
		unfilteredTruncated := ir.WalkDocumentWithin(limit, doc, "document", ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
			if !match(value) {
				return true
			}
			unfiltered = append(unfiltered, at.String())
			return !prune(value)
		}))
		filteredTruncated := ir.WalkDocumentWithin(limit, doc, "document", recorder)
		assert.Equal(t, unfilteredTruncated, filteredTruncated, "limit %d: truncated", limit)
		assert.Empty(t, cmp.Diff(unfiltered, recorder.paths), "limit %d (-unfiltered +filtered)", limit)
	}

	examples := sharedExamples(true)
	valueType := reflect.TypeFor[ir.Value]()
	for _, limit := range []int{sharedExamplesLeastLimit - 1, sharedExamplesLeastLimit} {
		var unfilteredPaths []string
		unfilteredPruner := ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
			if value.Type() != valueType {
				return true
			}
			unfilteredPaths = append(unfilteredPaths, at.String())
			return false
		})
		filteredPruner := &filterRecorder{
			filter: ir.WalkFilter{Types: []reflect.Type{valueType}},
			prune:  func(reflect.Value) bool { return true },
		}
		unfilteredTruncated := ir.WalkDocumentWithin(limit, examples, "document", &shownCounter{}, unfilteredPruner)
		filteredTruncated := ir.WalkDocumentWithin(limit, examples, "document", &shownCounter{}, filteredPruner)
		assert.Equal(t, unfilteredTruncated, filteredTruncated, "shared examples limit %d: truncated", limit)
		assert.Empty(t, cmp.Diff(unfilteredPaths, filteredPruner.paths), "shared examples limit %d (-unfiltered +filtered)", limit)
	}
}

// TestWalkDocument_AFilteredCycleVisitorReceivesCycles pins that a zero-filter
// CycleVisitor skips Visit while still receiving every cycle report.
func TestWalkDocument_AFilteredCycleVisitorReceivesCycles(t *testing.T) {
	t.Parallel()
	loop := &ptrNode{}
	loop.Next = loop

	direct := &filterCycleRecorder{}
	unfiltered := &recorder{}
	ir.WalkDocument(loop, "document", direct, unfiltered)

	assert.Empty(t, direct.paths, "zero filter skips Visit")
	require.Len(t, direct.cycles, 1)
	assert.Equal(t, unfiltered.cycles, direct.cycles)
}

// TestWalkDocument_BuiltInFilteredVisitorsMatchUnfiltered holds the filtered
// visitors package ir exports (IDDeclarations, IDReferences and
// EmptyReferences) to matching their own unfiltered visits while being shown
// fewer values than the walk reaches.
func TestWalkDocument_BuiltInFilteredVisitorsMatchUnfiltered(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{
		Name: "api",
		Services: []ir.Service{{
			ID:      "service/x/S",
			Name:    ir.Naming{Source: "S", Canonical: "s"},
			Servers: []ir.ServerID{""},
		}},
		Types: ir.TypeRegistry{
			"type/x/A": &ir.Model{
				ID:   "type/x/A",
				Name: ir.Naming{Source: "A", Canonical: "a"},
				Properties: []ir.Property{{
					ID:   "property/x/A/p",
					Name: ir.Naming{Source: "p", Canonical: "p"},
					Type: ir.TypeRef{Target: "type/x/Missing"},
				}},
			},
		},
	}

	var reached int
	ir.WalkDocument(doc, ir.DocumentPath, ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool {
		reached++
		return true
	}))

	idsFiltered, idsRaw := &ir.IDDeclarations{}, &ir.IDDeclarations{}
	refsFiltered, refsRaw := ir.NewIDReferences(doc), ir.NewIDReferences(doc)
	emptyFiltered, emptyRaw := &ir.EmptyReferences{}, &ir.EmptyReferences{}

	ir.WalkDocument(doc, ir.DocumentPath, idsFiltered, refsFiltered, emptyFiltered)
	ir.WalkDocument(doc, ir.DocumentPath,
		ir.VisitFunc(idsRaw.Visit),
		ir.VisitFunc(refsRaw.Visit),
		ir.VisitFunc(emptyRaw.Visit),
	)

	assert.Equal(t, idsRaw.List(), idsFiltered.List(), "IDDeclarations filtered vs unfiltered")
	assert.Equal(t, refsRaw.Unresolved(false), refsFiltered.Unresolved(false), "IDReferences filtered vs unfiltered")
	assert.Equal(t, emptyRaw.List(), emptyFiltered.List(), "EmptyReferences filtered vs unfiltered")

	for name, visitor := range map[string]ir.FilteredVisitor{
		"IDDeclarations":  idsFiltered,
		"IDReferences":    refsFiltered,
		"EmptyReferences": emptyFiltered,
	} {
		probe := &filterRecorder{filter: visitor.WalkFilter()}
		ir.WalkDocument(doc, ir.DocumentPath, probe)
		assert.Less(t, len(probe.paths), reached, "%s must skip non-matching values", name)
	}
}

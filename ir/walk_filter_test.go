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

// TestFilterVisitor_MatchesKindsAndTypes verifies that FilterVisitor dispatches
// only matching kinds and exact types while still descending through every
// non-matching value, both directly in WalkValues and when wrapped by another
// visitor.
func TestFilterVisitor_MatchesKindsAndTypes(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{
		Name: "api",
		Types: ir.TypeRegistry{
			"type/x/S": &ir.Scalar{
				ID:          "type/x/S",
				Name:        ir.Naming{Source: "S", Canonical: "s"},
				Constraints: &ir.Constraints{Min: new(ir.BigVal("1"))},
				Examples:    []ir.Example{{Name: "ex"}},
			},
		},
		Sources: []ir.SourceInfo{{Format: "openapi@3.1", Path: "a.yaml"}},
	}

	type testCase struct {
		name   string
		filter ir.WalkFilter
		want   func(reflect.Value) bool
	}
	bigValPointerType := reflect.TypeFor[*ir.BigVal]()
	namingReflectType := reflect.TypeFor[ir.Naming]()
	typeIDType := reflect.TypeFor[ir.TypeID]()
	examplesType := reflect.TypeFor[[]ir.Example]()
	registryType := reflect.TypeFor[ir.TypeRegistry]()
	intType := reflect.TypeFor[int]()
	plainStringType := reflect.TypeFor[string]()

	cases := []testCase{
		{"structs", ir.WalkFilter{Kinds: ir.WalkStructs}, func(value reflect.Value) bool { return value.Kind() == reflect.Struct }},
		{"strings", ir.WalkFilter{Kinds: ir.WalkStrings}, func(value reflect.Value) bool { return value.Kind() == reflect.String }},
		{"named strings", ir.WalkFilter{Kinds: ir.WalkNamedStrings}, func(value reflect.Value) bool {
			return value.Kind() == reflect.String && value.Type() != plainStringType
		}},
		{"struct type", ir.WalkFilter{Types: []reflect.Type{namingReflectType}}, func(value reflect.Value) bool { return value.Type() == namingReflectType }},
		{"plain string type", ir.WalkFilter{Types: []reflect.Type{nil, plainStringType}}, func(value reflect.Value) bool { return value.Type() == plainStringType }},
		{"string type", ir.WalkFilter{Types: []reflect.Type{typeIDType}}, func(value reflect.Value) bool { return value.Type() == typeIDType }},
		{"slice type", ir.WalkFilter{Types: []reflect.Type{examplesType}}, func(value reflect.Value) bool { return value.Type() == examplesType }},
		{"map type", ir.WalkFilter{Types: []reflect.Type{registryType}}, func(value reflect.Value) bool { return value.Type() == registryType }},
		{"pointer type", ir.WalkFilter{Types: []reflect.Type{bigValPointerType}}, func(value reflect.Value) bool { return value.Type() == bigValPointerType }},
		{"other type", ir.WalkFilter{Types: []reflect.Type{intType}}, func(value reflect.Value) bool { return value.Type() == intType }},
	}

	// Build two filtered visitors per case so duplicate-type merging in
	// addTypeInterest is exercised for slice/map/pointer/other buckets too.
	filtered := make([]ir.Visitor, 0, 2*len(cases))
	wrapped := make([]ir.Visitor, 0, len(cases))
	gotA := make([][]string, len(cases))
	gotB := make([][]string, len(cases))
	gotWrapped := make([][]string, len(cases))
	for i, tc := range cases {
		recorderA := ir.VisitFunc(func(_ reflect.Value, at ir.WalkPath) bool {
			gotA[i] = append(gotA[i], at.String())
			return true
		})
		recorderB := ir.VisitFunc(func(_ reflect.Value, at ir.WalkPath) bool {
			gotB[i] = append(gotB[i], at.String())
			return true
		})
		recorderWrapped := ir.VisitFunc(func(_ reflect.Value, at ir.WalkPath) bool {
			gotWrapped[i] = append(gotWrapped[i], at.String())
			return true
		})
		filtered = append(filtered, ir.FilterVisitor(recorderA, tc.filter), ir.FilterVisitor(recorderB, tc.filter))
		wrappedFiltered := ir.FilterVisitor(recorderWrapped, tc.filter)
		wrapped = append(wrapped, ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
			return wrappedFiltered.Visit(value, at)
		}))
	}

	wantPaths := make([][]string, len(cases))
	ir.WalkValues(doc, "document", ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
		for i, tc := range cases {
			if tc.want(value) {
				wantPaths[i] = append(wantPaths[i], at.String())
			}
		}
		return true
	}))

	ir.WalkValues(doc, "document", filtered...)
	ir.WalkValues(doc, "document", wrapped...)

	for i, tc := range cases {
		require.NotEmpty(t, wantPaths[i], "%s must match at least one value", tc.name)
		assert.Empty(t, cmp.Diff(wantPaths[i], gotA[i]), "%s direct visitor A (-want +got)", tc.name)
		assert.Empty(t, cmp.Diff(wantPaths[i], gotB[i]), "%s direct visitor B (-want +got)", tc.name)
		assert.Empty(t, cmp.Diff(wantPaths[i], gotWrapped[i]), "%s wrapped visitor (-want +got)", tc.name)
	}
}

// TestFilterVisitor_PreservesCyclesPruningAndLimits verifies that a filtered
// visitor receives identical cycles, honours per-visitor pruning on matched
// values, and truncates at the exact same WalkValuesWithin limit as an
// unfiltered visitor.
func TestFilterVisitor_PreservesCyclesPruningAndLimits(t *testing.T) {
	t.Parallel()
	t.Run("zero filter still receives cycles", func(t *testing.T) {
		t.Parallel()
		loop := &ptrNode{}
		loop.Next = loop

		direct := &recorder{}
		wrappedRecorder := &recorder{}
		wrappedFiltered := ir.FilterVisitor(wrappedRecorder, ir.WalkFilter{})
		// Also test Cycle forwarding on a non-CycleVisitor inner and nil receiver.
		nonCycleFiltered := ir.FilterVisitor(ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool { return true }), ir.WalkFilter{})
		var nilFiltered *ir.FilteredVisitor
		nilFiltered.Cycle(ir.WalkPath{}, ir.WalkPath{}, nil)

		ir.WalkValues(loop, "document",
			ir.FilterVisitor(direct, ir.WalkFilter{}),
			&forwardingCycleVisitor{inner: wrappedFiltered},
			&forwardingCycleVisitor{inner: nonCycleFiltered},
		)

		assert.Empty(t, direct.paths, "zero filter skips Visit")
		require.Len(t, direct.cycles, 1)
		assert.Equal(t, direct.cycles, wrappedRecorder.cycles)
	})

	t.Run("pruning and value limit match unfiltered walk", func(t *testing.T) {
		t.Parallel()
		examples := sharedExamples(true)
		valueType := reflect.TypeFor[ir.Value]()

		for _, limit := range []int{10, 100, 1000, 42_441, 42_442} {
			var unfilteredPaths, filteredPaths []string
			unfilteredPruner := ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
				if value.Type() != valueType {
					return true
				}
				unfilteredPaths = append(unfilteredPaths, at.String())
				return false
			})
			filteredPruner := ir.FilterVisitor(ir.VisitFunc(func(_ reflect.Value, at ir.WalkPath) bool {
				filteredPaths = append(filteredPaths, at.String())
				return false
			}), ir.WalkFilter{Types: []reflect.Type{valueType}})

			cutUnfiltered := ir.WalkValuesWithin(limit, examples, "document", &shownCounter{}, unfilteredPruner)
			cutFiltered := ir.WalkValuesWithin(limit, examples, "document", &shownCounter{}, filteredPruner)

			assert.Equal(t, cutUnfiltered, cutFiltered, "limit %d truncation", limit)
			assert.Empty(t, cmp.Diff(unfilteredPaths, filteredPaths), "limit %d matched paths (-unfiltered +filtered)", limit)
		}
	})

	t.Run("nil inner, nil filtered visitor, unknown kind bits, and invalid reflect.Value are safe", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, ir.FilterVisitor(nil, ir.WalkFilter{Kinds: ir.WalkStructs}))
		assert.Nil(t, ir.FilterVisitor(ir.FilterVisitor(nil, ir.WalkFilter{}), ir.WalkFilter{Kinds: ir.WalkStructs}))
		assert.Nil(t, ir.FilterVisitor(&ir.FilteredVisitor{}, ir.WalkFilter{Kinds: ir.WalkStructs}))
		var nilFiltered *ir.FilteredVisitor
		emptyFiltered := &ir.FilteredVisitor{}
		assert.False(t, nilFiltered.Visit(reflect.ValueOf(1), ir.WalkPath{}))
		assert.False(t, emptyFiltered.Visit(reflect.ValueOf(1), ir.WalkPath{}))
		assert.False(t, ir.WalkValues(&ir.Document{Name: "api"}, "document", nilFiltered, emptyFiltered))

		var called bool
		filtered := ir.FilterVisitor(ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool {
			called = true
			return true
		}), ir.WalkFilter{Kinds: ir.WalkStructs})
		assert.True(t, filtered.Visit(reflect.Value{}, ir.WalkPath{}))
		assert.False(t, called, "invalid reflect.Value does not match any filter")

		unknownBit := ir.FilterVisitor(ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool {
			called = true
			return true
		}), ir.WalkFilter{Kinds: ir.WalkKind(1 << 7)})
		ir.WalkValues(&ir.Document{Name: "api"}, "document", unknownBit)
		assert.False(t, called, "unknown WalkKind bits are ignored")
	})

	t.Run("mutating filter.Types after FilterVisitor does not affect dispatch", func(t *testing.T) {
		t.Parallel()
		types := []reflect.Type{reflect.TypeFor[ir.Naming]()}
		var seen int
		filtered := ir.FilterVisitor(ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool {
			seen++
			return true
		}), ir.WalkFilter{Types: types})
		types[0] = reflect.TypeFor[int]()
		ir.WalkValues(&ir.Scalar{Name: ir.Naming{Source: "S", Canonical: "s"}}, "scalar", filtered)
		assert.Equal(t, 1, seen)
	})
}

var _ ir.CycleVisitor = (*forwardingCycleVisitor)(nil)

// forwardingCycleVisitor delegates Visit and Cycle to inner so tests exercise
// FilteredVisitor's own CycleVisitor methods outside newValueWalk's unwrapping.
type forwardingCycleVisitor struct {
	inner ir.CycleVisitor
}

func (f *forwardingCycleVisitor) Visit(value reflect.Value, at ir.WalkPath) bool {
	return f.inner.Visit(value, at)
}

func (f *forwardingCycleVisitor) Cycle(at, entered ir.WalkPath, ref reflect.Type) {
	f.inner.Cycle(at, entered, ref)
}

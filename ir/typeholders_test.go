// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestTypesHolding_OfAStreamingMode pins the types between a Document and the
// one field of a StreamingMode, pointers, slices and structs alike, and that a
// target is not among them.
func TestTypesHolding_OfAStreamingMode(t *testing.T) {
	t.Parallel()
	assert.Equal(t, map[reflect.Type]bool{
		reflect.TypeFor[*ir.Document]():        true,
		reflect.TypeFor[ir.Document]():         true,
		reflect.TypeFor[[]ir.Service]():        true,
		reflect.TypeFor[ir.Service]():          true,
		reflect.TypeFor[[]ir.OperationGroup](): true,
		reflect.TypeFor[ir.OperationGroup]():   true,
		reflect.TypeFor[[]ir.Operation]():      true,
		reflect.TypeFor[ir.Operation]():        true,
	}, ir.TypesHolding(reflect.TypeFor[ir.StreamingMode]()))
}

// TestTypesHolding_AgreesWithASearchDownFromEachType holds TypesHolding to a
// search for each target down from every type a Document reaches, a type
// registry's entries read through every kind among them: for a class of ID a map
// keys, for what only a type definition holds, for what only an operation does,
// and for several targets at once.
func TestTypesHolding_AgreesWithASearchDownFromEachType(t *testing.T) {
	t.Parallel()
	down := typesDownFrom(t, reflect.TypeFor[*ir.Document]())
	require.Contains(t, down, reflect.TypeFor[*ir.Map](), "the search must reach past the TypeDef interface")
	for _, targets := range [][]reflect.Type{
		{reflect.TypeFor[ir.TypeID]()},
		{reflect.TypeFor[ir.EnumMember]()},
		{reflect.TypeFor[ir.Header]()},
		{reflect.TypeFor[ir.OperationGroup]()},
		{reflect.TypeFor[ir.Diagnostic](), reflect.TypeFor[ir.PropertyID]()},
	} {
		want := map[reflect.Type]bool{}
		for holder := range down {
			for held := range typesHeldBy(t, holder) {
				for _, target := range targets {
					if typesDownFrom(t, held)[target] {
						want[holder] = true
					}
				}
			}
		}
		require.NotEmpty(t, want, "%v", targets)
		assert.Equal(t, want, ir.TypesHolding(targets...), "%v", targets)
	}
}

// typesDownFrom returns root and every type a value of it holds at any depth.
func typesDownFrom(t *testing.T, root reflect.Type) map[reflect.Type]bool {
	t.Helper()
	down := map[reflect.Type]bool{}
	pending := []reflect.Type{root}
	for len(pending) > 0 {
		next := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if down[next] {
			continue
		}
		down[next] = true
		for held := range typesHeldBy(t, next) {
			pending = append(pending, held)
		}
	}
	return down
}

// typesHeldBy returns the types a value of typ holds directly, each kind of
// type definition for a TypeDef.
func typesHeldBy(t *testing.T, typ reflect.Type) map[reflect.Type]bool {
	t.Helper()
	held := map[reflect.Type]bool{}
	switch typ.Kind() {
	case reflect.Struct:
		for field := range typ.Fields() {
			held[field.Type] = true
		}
	case reflect.Map:
		held[typ.Key()], held[typ.Elem()] = true, true
	case reflect.Pointer, reflect.Slice, reflect.Array:
		held[typ.Elem()] = true
	case reflect.Interface:
		require.Equal(t, reflect.TypeFor[ir.TypeDef](), typ, "a Document holds one interface")
		for _, typeKind := range allKinds {
			typeDef, ok := ir.NewTypeDef(typeKind)
			require.True(t, ok, "%s", typeKind)
			held[reflect.TypeOf(typeDef)] = true
		}
	default: // a scalar holds nothing
	}
	return held
}

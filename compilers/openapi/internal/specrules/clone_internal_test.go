// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestObject_SharesNoStorageWithTheTable holds each object Spec.Object returns
// to a copy equal to the table's that shares none of its lists at any depth, so
// a caller writing to it, as a test planting a row does, changes nothing
// another caller reads. A kind of field a copy of a value would still share,
// such as a map or a pointer, fails it until clone learns that field.
func TestObject_SharesNoStorageWithTheTable(t *testing.T) {
	t.Parallel()
	spec := Table()
	for _, held := range spec.objects {
		copied, ok := spec.Object(held.Kind)
		require.True(t, ok, held.Name)
		require.Empty(t, cmp.Diff(held, copied), held.Name)
		assertSharesNoList(t, held.Name, reflect.ValueOf(held), reflect.ValueOf(copied), 0)
	}
}

// maxCopyDepth bounds assertSharesNoList's descent, past the depth the table's
// types nest to.
const maxCopyDepth = 8

// assertSharesNoList fails where copied, at path at, shares a list's storage
// with held, or holds a kind of value a copy would share.
func assertSharesNoList(t *testing.T, at string, held, copied reflect.Value, depth int) {
	t.Helper()
	require.LessOrEqual(t, depth, maxCopyDepth, at)
	switch held.Kind() {
	case reflect.Slice:
		if held.Len() > 0 {
			assert.NotEqual(t, held.Pointer(), copied.Pointer(), "%s shares its list with the table", at)
		}
		for i := range held.Len() {
			assertSharesNoList(t, fmt.Sprintf("%s[%d]", at, i), held.Index(i), copied.Index(i), depth+1)
		}
	case reflect.Struct:
		for i := range held.NumField() {
			assertSharesNoList(t, at+"."+held.Type().Field(i).Name, held.Field(i), copied.Field(i), depth+1)
		}
	case reflect.Map, reflect.Pointer, reflect.Func, reflect.Interface, reflect.Chan, reflect.UnsafePointer, reflect.Array:
		t.Errorf("%s is a %s, which clone does not copy", at, held.Kind())
	default:
	}
}

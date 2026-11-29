// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"go/types"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
)

// nodeHoldsIgnores names each field the alias dry run's judge (nodeHolds)
// deliberately does not read, with why: every node a dry run builds has it,
// or it is the use the node stands for.
var nodeHoldsIgnores = map[string]string{
	"TypeCommon.ID":         "every node has its identity",
	"TypeCommon.Name":       "every node has the hint its position names it by",
	"TypeCommon.Anonymous":  "every node a position hoists is inline",
	"TypeCommon.Provenance": "every node records where it stands; a heuristic it names read a field held",
	"Scalar.TypeCommon":     "judged field by field",
	"Scalar.Base":           "the use the alias stands for",
	"Model.TypeCommon":      "judged field by field",
	"Model.Base":            "the use the Model stands for",
}

// TestNodeHolds_ReadsEveryFieldItDoesNotName holds nodeHolds to every field
// ir.TypeCommon, ir.Scalar and ir.Model declare, read off the ir package by
// internal/decls: a node with that one field set holds something, but for the
// fields nodeHoldsIgnores names. A field added later reddens this until it is
// read or named there.
func TestNodeHolds_ReadsEveryFieldItDoesNotName(t *testing.T) {
	t.Parallel()
	loadedPackage, err := decls.Load("github.com/dexpace/morphic/ir")
	require.NoError(t, err)
	nodes := map[string]func() ir.TypeDef{
		"Scalar": func() ir.TypeDef { return &ir.Scalar{} },
		"Model":  func() ir.TypeDef { return &ir.Model{} },
	}
	seen := map[string]bool{}
	for _, owner := range []string{"TypeCommon", "Scalar", "Model"} {
		named, err := loadedPackage.Named(owner)
		require.NoError(t, err)
		structure, isStruct := named.Underlying().(*types.Struct)
		require.True(t, isStruct, owner)
		for field := range structure.Fields() {
			name := owner + "." + field.Name()
			seen[name] = true
			_, ignored := nodeHoldsIgnores[name]
			for kind, build := range nodes {
				if owner != "TypeCommon" && owner != kind {
					continue
				}
				node := build()
				target := reflect.ValueOf(node).Elem()
				if owner == "TypeCommon" {
					target = target.FieldByName("TypeCommon")
				}
				fill(t, target.FieldByName(field.Name()))
				assert.Equal(t, !ignored, schema.NodeHolds(node), "%s on a %s", name, kind)
			}
		}
	}
	for name := range nodeHoldsIgnores {
		assert.True(t, seen[name], "%s names no field the ir package declares", name)
	}
}

// fill sets value, a field of a node, to a value of its type that is not its
// zero: a struct through its first field.
func fill(t *testing.T, value reflect.Value) {
	t.Helper()
	switch value.Kind() {
	case reflect.String:
		value.SetString("x")
	case reflect.Bool:
		value.SetBool(true)
	case reflect.Int, reflect.Int64:
		value.SetInt(1)
	case reflect.Pointer:
		value.Set(reflect.New(value.Type().Elem()))
	case reflect.Slice:
		value.Set(reflect.MakeSlice(value.Type(), 1, 1))
	case reflect.Map:
		filled := reflect.MakeMap(value.Type())
		filled.SetMapIndex(reflect.New(value.Type().Key()).Elem(), reflect.New(value.Type().Elem()).Elem())
		value.Set(filled)
	case reflect.Struct:
		fill(t, value.Field(0))
	default:
		t.Fatalf("no value fills a field of kind %s", value.Kind())
	}
}

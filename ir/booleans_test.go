// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"go/types"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/jsonshape"
)

// omittedWhenFalse names each boolean member the IR leaves out when false, by
// its type and JSON name, with why a reader loses nothing by its absence. Every
// other boolean is written either way (docs/ir/README.md, design rule 5).
var omittedWhenFalse = map[string]string{
	"Value.bool": "a Value's kind names its type, and every payload member of a Value is left out when zero",
}

// TestIR_EveryBooleanIsWrittenWhenFalse holds each boolean member a
// Document reaches to one encoding: written when false unless omittedWhenFalse
// names it, and left out then (#2446). It reads the members off the
// declarations, so a boolean declared later meets it without an edit here.
func TestIR_EveryBooleanIsWrittenWhenFalse(t *testing.T) {
	t.Parallel()
	shape, err := jsonshape.Extract(irDecls(t), "Document")
	require.NoError(t, err)

	reached := map[string]bool{}
	for _, typ := range shape.Types {
		for _, member := range typ.Members {
			if !isBoolean(member.Field.Type()) {
				continue
			}
			key := typ.Named.Obj().Name() + "." + member.Name
			reached[key] = true
			_, listed := omittedWhenFalse[key]
			assert.Equal(t, listed, slices.Contains(member.Options, "omitzero"),
				"%s: a boolean is written when false unless omittedWhenFalse names it", key)
		}
	}
	for key := range omittedWhenFalse {
		assert.True(t, reached[key], "omittedWhenFalse names %s, which is no boolean member a Document reaches", key)
	}
}

// isBoolean reports whether a field of type typ holds a bool, through any
// named type or alias that spells it, and not through a pointer, whose nil is
// a third state of its own.
func isBoolean(typ types.Type) bool {
	basic, isBasic := typ.Underlying().(*types.Basic)
	return isBasic && basic.Kind() == types.Bool
}

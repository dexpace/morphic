// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestThroughAliases_ReadsAChainToItsEnd pins the alias scalars a tag's type
// is read through: a chain of any length reaches what it sits over, past the
// 64 aliases a walk once stopped at, while a loop stops on an alias, which
// bounds no tag.
func TestThroughAliases_ReadsAChainToItsEnd(t *testing.T) {
	t.Parallel()
	chain := func(hops int) ir.TypeRegistry {
		reg := ir.TypeRegistry{"type/lit": lit("type/lit", "a")}
		next := ir.TypeID("type/lit")
		for i := range hops {
			id := ir.TypeID(fmt.Sprintf("type/alias%d", i))
			reg[id] = &ir.Scalar{ID: id, Base: &ir.TypeRef{Target: next}}
			next = id
		}
		reg["type/x"] = reg[next]
		return reg
	}
	for name, testCase := range map[string]struct {
		reg   ir.TypeRegistry
		bound bool
	}{
		"64 aliases":  {chain(64), true},
		"65 aliases":  {chain(65), true},
		"200 aliases": {chain(200), true},
		"a loop": {ir.TypeRegistry{
			"type/x": &ir.Scalar{ID: "type/x", Base: &ir.TypeRef{Target: "type/y"}},
			"type/y": &ir.Scalar{ID: "type/y", Base: &ir.TypeRef{Target: "type/x"}},
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, testCase.bound, valueOf(newTagSetMemo(t), aliasedTypesOf(testCase.reg), to("type/x")).fixesTags())
		})
	}
}

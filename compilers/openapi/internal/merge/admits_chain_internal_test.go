// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// boundedChain is a registry holding a chain of links aliases over integer,
// the far one bounding it by a maximum of 9, and returns the near end.
func boundedChain(links int) (ir.TypeRegistry, ir.TypeID) {
	reg := ir.TypeRegistry{"type/primitive/integer": &ir.Primitive{ID: "type/primitive/integer", PrimitiveKind: ir.PrimitiveInteger}}
	base := ir.TypeID("type/primitive/integer")
	for i := range links {
		id := ir.TypeID(fmt.Sprintf("type/I%d", i))
		alias := &ir.Scalar{ID: id, Base: &ir.TypeRef{Target: base}}
		if i == 0 {
			alias.Constraints = &ir.Constraints{Max: new(ir.BigVal("9"))}
		}
		reg[id], base = alias, id
	}
	return reg, base
}

// TestAdmits_ReadsAnAliasChainOfAnyLength pins the value judgment through
// alias scalars, as the fold's value admission reader reads them: each link's
// bounds hold the value, however many links lie before the far one bounding
// it, so 5, 12 and 1,000 links admit 5 and refuse 50 alike, and a chain
// repeating an alias admits nothing.
func TestAdmits_ReadsAnAliasChainOfAnyLength(t *testing.T) {
	t.Parallel()
	reader := func(reg ir.TypeRegistry) *ir.ValueAdmissionReader {
		return NewFoldValueAdmissionReader(stubResolve(reg), ir.NewAliasChainIndex(stubResolve(reg)))
	}
	for _, links := range []int{5, 12, 1000} {
		reg, near := boundedChain(links)
		admission := reader(reg)
		assert.Equal(t, ir.AdmitsYes, admission.Admits(ir.TypeRef{Target: near}, number("5")), "%d links admit 5", links)
		assert.Equal(t, ir.AdmitsNo, admission.Admits(ir.TypeRef{Target: near}, number("50")), "%d links refuse 50", links)
	}
	reg := ir.TypeRegistry{
		"type/A": &ir.Scalar{ID: "type/A", Base: &ir.TypeRef{Target: "type/B"}},
		"type/B": &ir.Scalar{ID: "type/B", Base: &ir.TypeRef{Target: "type/A"}},
	}
	assert.NotEqual(t, ir.AdmitsYes, reader(reg).Admits(ir.TypeRef{Target: "type/A"}, number("5")), "a cycle admits nothing")
}

// TestFold_ADefaultOverALongAliasChainIsAdopted pins a default the field's
// type admits through a chain of aliases: a field declared as integer
// defaulting to 5 and as the near end of a chain whose far link bounds it by
// 9 takes the chain and adopts the default at 5, 12 and 100 links alike, and
// refuses a default of 50 at each.
func TestFold_ADefaultOverALongAliasChainIsAdopted(t *testing.T) {
	t.Parallel()
	for _, links := range []int{5, 12, 100} {
		for value, adopted := range map[string]bool{"5": true, "50": false} {
			reg, near := boundedChain(links)
			stubbed, _ := stubMerger(reg)
			defaulted := number(value)
			declared := []declaration{
				{property: ir.Property{WireName: "p", Type: primitiveRef(ir.PrimitiveInteger), Default: &defaulted,
					Provenance: ptrAt(jsontext.Pointer("/allOf/0/properties/p"))}, source: written(`{"type":"integer","default":` + value + `}`)},
				{property: ir.Property{WireName: "p", Type: ir.TypeRef{Target: near}, Provenance: ptrAt("/allOf/1/properties/p")}, source: unread(t)},
			}

			merged := stubbed.fold(declared)

			require.Equal(t, near, merged.Type.Target, "%d links", links)
			if adopted {
				assert.Equal(t, &defaulted, merged.Default, "%d links adopt %s", links, value)
				continue
			}
			assert.Nil(t, merged.Default, "%d links refuse %s", links, value)
		}
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// settledModel builds the model id in reg, written at at, as compose does, by
// the entries its steps compose, settles it, and returns what it reports.
func settledModel(t *testing.T, reg ir.TypeRegistry, id ir.TypeID, at string, steps ...func(idx *ModelPropertyDeclarations, at string)) []ir.Diagnostic {
	t.Helper()
	model := &ir.Model{ID: id, Provenance: ptrAt(jsontext.Pointer(at))}
	reg[id] = model
	idx := NewModelPropertyDeclarations(model)
	for _, step := range steps {
		step(idx, at)
	}
	stubbed, _ := stubMerger(reg)
	return settleFlat(stubbed, idx, reg)
}

// partAt composes target as the model's allOf entry n.
func partAt(target ir.TypeID, n string) func(idx *ModelPropertyDeclarations, at string) {
	return func(idx *ModelPropertyDeclarations, at string) {
		idx.model.Mixins = append(idx.model.Mixins, ir.TypeRef{Target: target})
		idx.Compose(target, jsontext.Pointer(at+"/allOf/"+n))
	}
}

// ownAt declares wire as target in the model's own entry n.
func ownAt(wire string, target ir.TypeID, n string) func(idx *ModelPropertyDeclarations, at string) {
	return func(idx *ModelPropertyDeclarations, at string) {
		idx.MergeProperty(declared(wire, target, at+"/allOf/"+n+"/properties/"+wire), written(`{"own":true}`), "")
	}
}

// TestReportOnce_AConflictListsWhatItChoseAndThenWhatItDecided holds the order
// this compiler gives a conflict report's related entries, which the IR leaves
// to the producer (docs/ir/provenance.md#related-places): exactly one chosen
// place, first, then every member the report decided, ascending by ID, each at
// the place of the model declaring it, however the declarations intersect: two or
// three, a $ref chain, a model's own declaration against an entry's, one model
// or five settled out of order, two members of one pair, and a model composing
// one that settled the pair.
func TestReportOnce_AConflictListsWhatItChoseAndThenWhatItDecided(t *testing.T) {
	t.Parallel()
	registry := func() ir.TypeRegistry {
		reg := membersRegistry()
		reg["type/E"] = &ir.Model{ID: "type/E", Properties: []ir.Property{declared("p", "type/primitive/bool", "/E/p")}}
		reg["type/primitive/bool"] = &ir.Primitive{ID: "type/primitive/bool", PrimitiveKind: ir.PrimitiveBool}
		return reg
	}
	for name, tc := range map[string]struct {
		settle  func(reg ir.TypeRegistry) []ir.Diagnostic
		reports int
		decided []int
	}{
		"two declarations": {
			settle: func(reg ir.TypeRegistry) []ir.Diagnostic {
				return settledModel(t, reg, "type/M", "/M", partAt("type/A", "0"), partAt("type/B", "1"))
			},
			reports: 1, decided: []int{1},
		},
		"three declarations": {
			settle: func(reg ir.TypeRegistry) []ir.Diagnostic {
				return settledModel(t, reg, "type/M", "/M", partAt("type/A", "0"), partAt("type/B", "1"), partAt("type/E", "2"))
			},
			reports: 2, decided: []int{1, 1},
		},
		"a $ref chain": {
			settle: func(reg ir.TypeRegistry) []ir.Diagnostic {
				return settledModel(t, reg, "type/M", "/M", partAt(chainTo(reg, "type/B", 3), "0"), partAt("type/A", "1"))
			},
			reports: 1, decided: []int{1},
		},
		"a model's own declaration against an entry's": {
			settle: func(reg ir.TypeRegistry) []ir.Diagnostic {
				return settledModel(t, reg, "type/M", "/M", ownAt("p", "type/primitive/string", "0"), partAt("type/B", "1"))
			},
			reports: 1, decided: []int{1},
		},
		"five models settled out of order": {
			settle: func(reg ir.TypeRegistry) []ir.Diagnostic {
				var diags []ir.Diagnostic
				for _, m := range []string{"M3", "M1", "M5", "M2", "M4"} {
					diags = append(diags, settledModel(t, reg, ir.TypeID("type/"+m), "/"+m, partAt("type/A", "0"), partAt("type/B", "1"))...)
				}
				return diags
			},
			reports: 1, decided: []int{5},
		},
		"two members of one pair": {
			settle: func(reg ir.TypeRegistry) []ir.Diagnostic {
				return settledModel(t, reg, "type/M", "/M", partAt("type/C", "0"), partAt("type/D", "1"))
			},
			reports: 2, decided: []int{1, 1},
		},
		"a model composing one that settled the pair": {
			settle: func(reg ir.TypeRegistry) []ir.Diagnostic {
				diags := settledModel(t, reg, "type/N", "/N", partAt("type/A", "0"), partAt("type/B", "1"))
				return append(diags, settledModel(t, reg, "type/M", "/M", partAt("type/N", "0"), partAt("type/E", "1"))...)
			},
			reports: 2, decided: []int{1, 1},
		},
	} {
		reg := registry()
		got := ReportOnce(tc.settle(reg), reg, nil)

		var counts []int
		for _, diagnostic := range got {
			require.Equal(t, diag.ConflictingRedeclaration, diagnostic.Code, name)
			require.NotEmpty(t, diagnostic.Related, name)
			assert.Equal(t, ir.RelatedPrevailing, diagnostic.Related[0].Role, "%s: the chosen place comes first", name)
			assert.NotEmpty(t, diagnostic.Related[0].Provenance.Pointer, "%s: the chosen place is a declaration's", name)
			decided := diagnostic.Related[1:]
			nodes := make([]string, len(decided))
			for i, related := range decided {
				assert.Equal(t, ir.RelatedAffectedNode, related.Role, "%s: one chosen place, then the members decided", name)
				model := declaringModel(reg, related.Provenance.Node)
				require.NotNil(t, model, "%s: %s is a member a model declares", name, related.Provenance.Node)
				assert.Equal(t, ir.Provenance{Source: model.Provenance.Source, Pointer: model.Provenance.Pointer, Node: related.Provenance.Node},
					related.Provenance, name)
				nodes[i] = related.Provenance.Node
			}
			assert.True(t, slices.IsSorted(nodes), "%s: the members ascend by ID: %v", name, nodes)
			assert.Len(t, slices.Compact(slices.Clone(nodes)), len(nodes), "%s: each member once", name)
			counts = append(counts, len(decided))
		}
		assert.Len(t, got, tc.reports, name)
		assert.Equal(t, tc.decided, counts, name)
	}
}

// declaringModel is the model of reg declaring the member node names, or nil.
func declaringModel(reg ir.TypeRegistry, node string) *ir.Model {
	for _, typeDef := range reg {
		model, isModel := typeDef.(*ir.Model)
		if isModel && slices.ContainsFunc(model.Properties, func(property ir.Property) bool { return string(property.ID) == node }) {
			return model
		}
	}
	return nil
}

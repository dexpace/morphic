// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compile_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/ir"
)

// aliasOverModel stores the model type/end, the alias type/alias naming it,
// and the model type/other no alias names, as lowerings leave them before
// Finish takes the settlements.
func aliasOverModel() *compile.Types {
	types := compile.NewTypes()
	types.Intern("/end", "type/end", func() ir.TypeDef { return &ir.Model{ID: "type/end"} })
	types.Intern("/alias", "type/alias", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/alias", Base: &ir.TypeRef{Target: "type/end"}}
	})
	types.Intern("/other", "type/other", func() ir.TypeDef { return &ir.Model{ID: "type/other"} })
	return types
}

// rewrittenAliases returns the alias-base-rewritten errors among diags.
func rewrittenAliases(t *testing.T, diags []ir.Diagnostic) []ir.Diagnostic {
	t.Helper()
	var out []ir.Diagnostic
	for _, diagnostic := range diags {
		if diagnostic.Code != compile.AliasBaseRewritten {
			continue
		}
		assert.Equal(t, ir.SeverityError, diagnostic.Severity, "an internal invariant")
		assert.Equal(t, ir.Provenance{Source: ir.NoSource}, diagnostic.Provenance, "a compiler bug locates nothing in a source")
		out = append(out, diagnostic)
	}
	return out
}

// TestTypes_FinishReportsAnAliasASettlementRewrote pins the check that makes
// the alias index sound: each alias and the node it names are copied when the
// settlements begin, and Finish reports one a settlement left otherwise, a
// completion's rewrite among them, once, naming the alias.
func TestTypes_FinishReportsAnAliasASettlementRewrote(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		rewrite  func(reg ir.TypeRegistry)
		complete bool
	}{
		"its Base retargeted": {rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].(*ir.Scalar).Base.Target = "type/other"
		}},
		"its Base made nullable": {rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].(*ir.Scalar).Base.Nullable = true
		}},
		"its bounds": {rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].(*ir.Scalar).Constraints = &ir.Constraints{Pattern: "^a"}
		}},
		"its encoding": {rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].(*ir.Scalar).Encoding = &ir.Encoding{Name: "rfc3339"}
		}},
		"its docs": {rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].Common().Docs.Description = "settled"
		}},
		"the node it names": {rewrite: func(reg ir.TypeRegistry) {
			reg["type/end"].Common().Docs.Description = "settled"
		}},
		"the node it names, swapped for another": {rewrite: func(reg ir.TypeRegistry) {
			reg["type/end"] = &ir.Model{ID: "type/end", Requires: []string{"x"}}
		}},
		"its Base, in a completion": {complete: true, rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].(*ir.Scalar).Base.Target = "type/other"
		}},
	} {
		types := aliasOverModel()
		settlement := settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic { tc.rewrite(reg); return nil })
		if tc.complete {
			types.QueueSettlementBeforeDeferredOnes(settlement)
		} else {
			types.Defer(settlement)
		}

		_, diags := types.Finish(t.Context())

		rewritten := rewrittenAliases(t, diags)
		require.Len(t, rewritten, 1, "%s: %+v", name, diags)
		assert.Contains(t, rewritten[0].Message, "type/alias", name)
	}
}

// TestTypes_FinishLeavesAnAliasNoSettlementChanged pins what the check
// forgives: a settlement rewriting a node no alias names, one rewriting
// nothing, and one storing an alias's equal copy, since the copies are
// compared by their encoding, draw no report.
func TestTypes_FinishLeavesAnAliasNoSettlementChanged(t *testing.T) {
	t.Parallel()
	for name, rewrite := range map[string]func(reg ir.TypeRegistry){
		"nothing rewritten": func(ir.TypeRegistry) {},
		"a node no alias names": func(reg ir.TypeRegistry) {
			reg["type/other"].Common().Docs.Description = "settled"
		},
		"an equal copy stored": func(reg ir.TypeRegistry) {
			reg["type/alias"] = &ir.Scalar{ID: "type/alias", Base: &ir.TypeRef{Target: "type/end"}}
		},
	} {
		types := aliasOverModel()
		types.Defer(settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic { rewrite(reg); return nil }))

		_, diags := types.Finish(t.Context())

		assert.Empty(t, rewrittenAliases(t, diags), "%s: %+v", name, diags)
		assert.Empty(t, types.Violations(), name)
	}
}

// TestTypes_FinishReportsAnAliasASettlementRegisteredAndALaterOneRewrote pins
// the copy taken of an alias Register stores during a settlement, and of the
// node it names: a later settlement rewriting either is reported, and one
// leaving both alone is not.
func TestTypes_FinishReportsAnAliasASettlementRegisteredAndALaterOneRewrote(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		rewrite func(reg ir.TypeRegistry)
		reports int
	}{
		"left alone": {func(ir.TypeRegistry) {}, 0},
		"its Base retargeted": {func(reg ir.TypeRegistry) {
			reg["type/minted"].(*ir.Scalar).Base.Target = "type/end"
		}, 1},
		"the node it names": {func(reg ir.TypeRegistry) {
			reg["type/other"].Common().Docs.Description = "settled"
		}, 1},
	} {
		types := aliasOverModel()
		types.Defer(settleFunc(func(ir.TypeRegistry) []ir.Diagnostic {
			types.Register("type/minted", &ir.Scalar{ID: "type/minted", Base: &ir.TypeRef{Target: "type/other"}})
			return nil
		}))
		types.Defer(settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic { tc.rewrite(reg); return nil }))

		_, diags := types.Finish(t.Context())

		rewritten := rewrittenAliases(t, diags)
		require.Len(t, rewritten, tc.reports, "%s: %+v", name, diags)
		if tc.reports > 0 {
			assert.Contains(t, rewritten[0].Message, "type/minted", name)
		}
	}
}

// TestTypes_FinishCopiesTheAliasesOnceEveryNodeIsBuilt pins when the copies
// are taken: after the promised nodes are built, so an alias a promise builds
// is checked like one a lowering interned, and a promise's own writes, made
// before the settlements, are no rewrite.
func TestTypes_FinishCopiesTheAliasesOnceEveryNodeIsBuilt(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		rewrite func(reg ir.TypeRegistry)
		reports int
	}{
		"left alone": {func(ir.TypeRegistry) {}, 0},
		"rewritten by a settlement": {func(reg ir.TypeRegistry) {
			reg["type/promised"].(*ir.Scalar).Base.Target = "type/other"
		}, 1},
	} {
		types := aliasOverModel()
		types.ReserveNodeAtCoordinate("/promised", func() []ir.Diagnostic {
			types.Intern("/promised", "type/promised", func() ir.TypeDef {
				return &ir.Scalar{ID: "type/promised", Base: &ir.TypeRef{Target: "type/end"}}
			})
			return nil
		})
		types.Defer(settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic { tc.rewrite(reg); return nil }))

		_, diags := types.Finish(t.Context())

		require.Len(t, rewrittenAliases(t, diags), tc.reports, "%s: %+v", name, diags)
	}
}

// TestTypes_FinishComparesWhatNoEncodingSpells pins the copies of nodes with no
// encoding of their own: a Base naming no node and an alias that does not
// encode, left alone, are no rewrite; a node a settlement stores where a Base
// named none is one, and so is a node rewritten to one that does not encode,
// for each alias naming it.
func TestTypes_FinishComparesWhatNoEncodingSpells(t *testing.T) {
	t.Parallel()
	unencodable := ir.Unmodeled{"openapi:x": {Reason: ir.ReasonNoIRHome, Value: ir.RawValue(`{`)}}
	for name, tc := range map[string]struct {
		rewrite func(reg ir.TypeRegistry)
		reports int
	}{
		"no encoding to read, left alone": {func(ir.TypeRegistry) {}, 0},
		"a node stored where it names none": {func(reg ir.TypeRegistry) {
			reg["type/ghost"] = &ir.Model{ID: "type/ghost"}
		}, 1},
		"a node rewritten to one that does not encode": {func(reg ir.TypeRegistry) {
			reg["type/end"].Common().Unmodeled = unencodable
		}, 2},
	} {
		types := compile.NewTypes()
		types.Intern("/end", "type/end", func() ir.TypeDef { return &ir.Model{ID: "type/end"} })
		types.Intern("/alias", "type/alias", func() ir.TypeDef {
			return &ir.Scalar{ID: "type/alias", Base: &ir.TypeRef{Target: "type/end"}}
		})
		types.Intern("/dangling", "type/dangling", func() ir.TypeDef {
			return &ir.Scalar{ID: "type/dangling", Base: &ir.TypeRef{Target: "type/ghost"}}
		})
		types.Intern("/odd", "type/odd", func() ir.TypeDef {
			return &ir.Scalar{ID: "type/odd", Unmodeled: unencodable, Base: &ir.TypeRef{Target: "type/end"}}
		})
		types.Defer(settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic { tc.rewrite(reg); return nil }))

		_, diags := types.Finish(t.Context())

		assert.Len(t, rewrittenAliases(t, diags), tc.reports, "%s: %+v", name, diags)
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compilerkit_test

import (
	"context"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/ir"
)

// settleFunc adapts a function to compilerkit.Fixup.
type settleFunc func(reg ir.TypeRegistry) []ir.Diagnostic

func (f settleFunc) Apply(_ context.Context, reg ir.TypeRegistry, _ *ir.AliasChainIndex) []ir.Diagnostic {
	return f(reg)
}

// aliasesRead adapts to compilerkit.Fixup a function reading the alias index
// a settlement is handed.
type aliasesRead func(reg ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic

func (f aliasesRead) Apply(_ context.Context, reg ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
	return f(reg, aliases)
}

// TestTypes_SettleHandsEverySettlementOneAliasIndex pins the index the
// settlements share: completions and deferred ones are each handed the same
// one, which reads the registry they are handed as it is when asked, an
// alias an earlier settlement registered included.
func TestTypes_SettleHandsEverySettlementOneAliasIndex(t *testing.T) {
	t.Parallel()
	types := compilerkit.NewTypeInterner()
	types.Intern("/a", "type/source/a", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/source/a", Base: &ir.TypeRef{Target: "type/source/b"}}
	})
	types.Intern("/b", "type/source/b", func() ir.TypeDef { return &ir.Model{ID: "type/source/b"} })
	var handed []*ir.AliasChainIndex
	var ends []ir.TypeID
	types.QueueFixupFirst(aliasesRead(func(_ ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
		handed = append(handed, aliases)
		types.Register("type/minted/c", &ir.Scalar{ID: "type/minted/c", Base: &ir.TypeRef{Target: "type/source/a"}})
		return nil
	}))
	types.Defer(aliasesRead(func(_ ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
		handed = append(handed, aliases)
		for _, id := range []ir.TypeID{"type/source/a", "type/minted/c"} {
			end, cyclic := aliases.End(id)
			require.False(t, cyclic, "%s", id)
			ends = append(ends, end)
		}
		return nil
	}))

	assert.Empty(t, types.RunFixups(t.Context()))

	require.Len(t, handed, 2)
	require.NotNil(t, handed[0])
	assert.Same(t, handed[0], handed[1], "one index for the run's settlements")
	assert.Equal(t, []ir.TypeID{"type/source/b", "type/source/b"}, ends, "the index reads the registry the settlements write")
	assert.Empty(t, types.Violations())
}

// TestTypes_SettleTakesEachDeferredSettlementOnceInOrder pins what a compiler
// relies on: every settlement it deferred runs, once, against the live
// registry, and the diagnostics come back in the order deferred.
func TestTypes_SettleTakesEachDeferredSettlementOnceInOrder(t *testing.T) {
	t.Parallel()
	types := compilerkit.NewTypeInterner()
	types.Intern("/p", "type/x", func() ir.TypeDef { return &ir.Model{ID: "type/x"} })
	var runs []string
	for _, name := range []string{"first", "second"} {
		types.Defer(settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic {
			runs = append(runs, name)
			reg["type/x"].Common().Docs.Description += name
			return []ir.Diagnostic{{Code: name}}
		}))
	}

	diags := types.RunFixups(t.Context())

	assert.Equal(t, []string{"first", "second"}, runs, "each runs once, in the order deferred")
	require.Len(t, diags, 2)
	assert.Equal(t, "first", diags[0].Code)
	assert.Equal(t, "second", diags[1].Code)
	typeDef, ok := types.Node("type/x")
	require.True(t, ok)
	assert.Equal(t, "firstsecond", typeDef.Common().Docs.Description, "a settlement rewrites the registry the document holds")
	assert.Empty(t, types.RunFixups(t.Context()), "a settlement taken is not taken again")
	assert.Empty(t, types.Violations())
}

// TestTypes_SettleTakesEveryCompletionFirst pins the order a settlement relies
// on to read a node finished: one QueueFixupFirst queued runs
// before every one Defer queued, even one deferred before it, so a settlement
// that reads the node, or rewrites it, meets what the completion made of it.
// Each kind keeps the order queued.
func TestTypes_SettleTakesEveryCompletionFirst(t *testing.T) {
	t.Parallel()
	types := compilerkit.NewTypeInterner()
	types.Intern("/p", "type/x", func() ir.TypeDef { return &ir.Model{ID: "type/x"} })
	var runs []string
	read := func(name string) compilerkit.Fixup {
		return settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic {
			runs = append(runs, name+" read "+reg["type/x"].Common().Docs.Description)
			return []ir.Diagnostic{{Code: name}}
		})
	}
	complete := func(name string) compilerkit.Fixup {
		return settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic {
			runs = append(runs, name)
			reg["type/x"].Common().Docs.Description += name
			return []ir.Diagnostic{{Code: name}}
		})
	}
	types.Defer(read("r1"))
	types.QueueFixupFirst(complete("c1"))
	types.Defer(read("r2"))
	types.QueueFixupFirst(complete("c2"))

	diags := types.RunFixups(t.Context())

	assert.Equal(t, []string{"c1", "c2", "r1 read c1c2", "r2 read c1c2"}, runs)
	codes := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		codes = append(codes, diagnostic.Code)
	}
	assert.Equal(t, []string{"c1", "c2", "r1", "r2"}, codes, "diagnostics follow the order settled")
	assert.Empty(t, types.RunFixups(t.Context()), "a settlement taken is not taken again")
	assert.Empty(t, types.Violations())
}

// TestTypes_FinishReportsEveryRefusalWithTheRegistry pins the one hand-over a
// compiler gets: the live registry the Document holds, settled, and one list to
// report, what settling said and then an error for each entry refused, so the
// refusals cannot be taken apart from what the compiler reports anyway.
func TestTypes_FinishReportsEveryRefusalWithTheRegistry(t *testing.T) {
	t.Parallel()
	types := compilerkit.NewTypeInterner()
	types.Intern("/p", "type/x", func() ir.TypeDef { return &ir.Model{ID: "type/x"} })
	types.Register("", &ir.Any{})
	types.Defer(settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic {
		reg["type/x"].Common().Docs.Description = "settled"
		return []ir.Diagnostic{{Code: "settled"}}
	}))

	reg, diags := types.Finish(t.Context())

	require.Contains(t, reg, ir.TypeID("type/x"))
	assert.Equal(t, "settled", reg["type/x"].Common().Docs.Description, "the registry comes back settled")
	require.Len(t, diags, 2)
	assert.Equal(t, ir.Diagnostic{Code: "settled"}, diags[0], "what settling reported comes first")
	refusal := diags[1]
	assert.Equal(t, compilerkit.RegistryRefused, refusal.Code)
	assert.Equal(t, ir.SeverityError, refusal.Severity)
	assert.Equal(t, ir.Provenance{Source: ir.NoSource}, refusal.Provenance, "a compiler bug locates nothing in a source")
	assert.Contains(t, refusal.Message, "empty type id")

	types.Defer(settleFunc(func(ir.TypeRegistry) []ir.Diagnostic { return nil }))
	_, again := types.Finish(t.Context())
	require.Len(t, again, 1, "a refusal already reported is not reported again")
	assert.Contains(t, again[0].Message, "defer rejected", "a deferral after finishing is refused, and a later Finish says so")
}

// TestTypes_SettleStopsBetweenSettlementsOnCancellation pins that RunFixups
// honours ctx as the walks do: once it is done, no further settlement is
// taken, and what the ones before it reported is returned.
func TestTypes_SettleStopsBetweenSettlementsOnCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	types := compilerkit.NewTypeInterner()
	var runs []string
	types.Defer(settleFunc(func(ir.TypeRegistry) []ir.Diagnostic {
		runs = append(runs, "first")
		cancel()
		return []ir.Diagnostic{{Code: "first"}}
	}))
	types.Defer(settleFunc(func(ir.TypeRegistry) []ir.Diagnostic {
		runs = append(runs, "second")
		return nil
	}))

	diags := types.RunFixups(ctx)

	assert.Equal(t, []string{"first"}, runs, "the settlement after the cancellation is not taken")
	require.Len(t, diags, 1)
	assert.Equal(t, "first", diags[0].Code)
	assert.Empty(t, types.Violations(), "a stop is the caller's to act on, not a breach")
}

// TestTypes_SettleStopsBeforeRewriteCheckOnCancellation pins that RunFixups asks
// ctx again after the last settlement returns, skipping the rewrite digest
// check and returning what the settlements already reported.
func TestTypes_SettleStopsBeforeRewriteCheckOnCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	types := aliasOverModel()
	types.Defer(settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic {
		reg["type/alias"].(*ir.Scalar).Base.Target = "type/other"
		cancel()
		return []ir.Diagnostic{{Code: "rewrote"}}
	}))

	diags := types.RunFixups(ctx)

	assert.Equal(t, []ir.Diagnostic{{Code: "rewrote"}}, diags, "cancelled before rewrite check, so no AliasBaseRewritten")
	assert.Empty(t, types.Violations())
}

// TestTypes_SettleStopsBeforeInitialDigestOnCancellation pins that an already
// cancelled ctx returns before building alias digests or running settlements,
// allocating nothing. It does not run in parallel, since testing.AllocsPerRun
// counts the whole process.
func TestTypes_SettleStopsBeforeInitialDigestOnCancellation(t *testing.T) {
	const runs = 10
	settlementRuns := 0
	registries := make([]*compilerkit.TypeInterner, runs+1)
	for i := range registries {
		types := aliasesOverEachEnd()
		types.Defer(settleFunc(func(ir.TypeRegistry) []ir.Diagnostic {
			settlementRuns++
			return nil
		}))
		registries[i] = types
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	next := 0
	var diags []ir.Diagnostic
	allocs := testing.AllocsPerRun(runs, func() {
		diags = registries[next].RunFixups(cancelled)
		next++
	})

	assert.Empty(t, diags)
	assert.Zero(t, settlementRuns, "no settlement runs when ctx is already done")
	assert.Zero(t, allocs, "cancelled before initial digest allocates nothing")
	assert.Empty(t, registries[0].Violations())
}

// TestTypes_SettleAllocatesNothingAfterCancellation cancels RunFixups at every
// ctx ask — before initial alias digesting, before each settlement, and before
// the final rewrite check — and pins that none allocates after refusal. It
// does not run in parallel, since MostAllocatedAfterRefusal pauses GC.
func TestTypes_SettleAllocatesNothingAfterCancellation(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	var wholeCalls int
	most, err := ctxtest.MostAllocatedAfterRefusal(t.Context(), func(ctx *ctxtest.Countdown) {
		types := aliasesOverEachEnd()
		types.Defer(settleFunc(func(ir.TypeRegistry) []ir.Diagnostic { return nil }))
		types.Defer(settleFunc(func(ir.TypeRegistry) []ir.Diagnostic { return nil }))
		types.RunFixups(ctx)
		if !ctx.Refused() {
			wholeCalls = ctx.Calls
		}
	})

	require.NoError(t, err)
	assert.Equal(t, 4, wholeCalls, "initial digest, two settlements, and final rewrite check")
	assert.Zero(t, most)
}

// TestTypes_SettleWithNothingDeferredReturnsNothing pins the common case: a
// compile that deferred nothing settles to no diagnostics and no violation.
func TestTypes_SettleWithNothingDeferredReturnsNothing(t *testing.T) {
	t.Parallel()
	types := compilerkit.NewTypeInterner()

	assert.Empty(t, types.RunFixups(t.Context()))
	assert.Empty(t, types.Violations())
}

// TestTypes_DeferRefusesWhatSettleWouldNeverTake pins the two settlements Defer
// and QueueFixupFirst refuse rather than drop: one queued
// after RunFixups ran, which no later RunFixups is promised to take, and a nil one,
// which cannot be taken.
func TestTypes_DeferRefusesWhatSettleWouldNeverTake(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		queue func(types *compilerkit.TypeInterner, settlement compilerkit.Fixup)
	}{
		{"after settling", func(types *compilerkit.TypeInterner, settlement compilerkit.Fixup) {
			types.RunFixups(t.Context())
			types.Defer(settlement)
		}},
		{"nil", func(types *compilerkit.TypeInterner, _ compilerkit.Fixup) { types.Defer(nil) }},
		{"completion after settling", func(types *compilerkit.TypeInterner, settlement compilerkit.Fixup) {
			types.RunFixups(t.Context())
			types.QueueFixupFirst(settlement)
		}},
		{"nil completion", func(types *compilerkit.TypeInterner, _ compilerkit.Fixup) { types.QueueFixupFirst(nil) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			types := compilerkit.NewTypeInterner()
			runs := 0
			c.queue(types, settleFunc(func(ir.TypeRegistry) []ir.Diagnostic { runs++; return nil }))

			assert.Empty(t, types.RunFixups(t.Context()))
			assert.Zero(t, runs)
			assert.Len(t, types.Violations(), 1, "the refusal is recorded, not dropped")
		})
	}
}

// TestTypes_FinishBuildsPromisesBeforeSettling pins the order Finish keeps: a
// settlement reads the registry whole, so it runs only once every promised
// node is built, and what the builds reported comes before what settling did.
func TestTypes_FinishBuildsPromisesBeforeSettling(t *testing.T) {
	t.Parallel()
	types := compilerkit.NewTypeInterner()
	types.ReserveNodeAtCoordinate("/a", func() []ir.Diagnostic {
		types.Intern("/a", "type/anonymous/a", func() ir.TypeDef { return &ir.Model{ID: "type/anonymous/a"} })
		return []ir.Diagnostic{{Code: "built"}}
	})
	types.Defer(settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic {
		if _, built := reg["type/anonymous/a"]; !built {
			return []ir.Diagnostic{{Code: "unbuilt"}}
		}
		return []ir.Diagnostic{{Code: "settled"}}
	}))

	_, diags := types.Finish(t.Context())

	assert.Equal(t, []ir.Diagnostic{{Code: "built"}, {Code: "settled"}}, diags)
}

// TestTypes_SettlementMayRegisterWhatItMints pins the ways a settlement adds a
// node: through Register, which holds it to a minted namespace, and through
// PrimitiveRef, which interns a primitive once. A node registered twice counts
// once, and one more written past Register is still refused beside it.
func TestTypes_SettlementMayRegisterWhatItMints(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		settle  func(*compilerkit.TypeInterner, ir.TypeRegistry)
		refused int
	}{
		{"registered", func(types *compilerkit.TypeInterner, _ ir.TypeRegistry) {
			types.Register("type/minted/a", &ir.Model{ID: "type/minted/a"})
		}, 0},
		{"registered twice", func(types *compilerkit.TypeInterner, _ ir.TypeRegistry) {
			types.Register("type/minted/a", &ir.Model{ID: "type/minted/a"})
			types.Register("type/minted/a", &ir.Model{ID: "type/minted/a"})
		}, 0},
		{"registered, and another written past it", func(types *compilerkit.TypeInterner, reg ir.TypeRegistry) {
			types.Register("type/minted/a", &ir.Model{ID: "type/minted/a"})
			reg["type/minted/b"] = &ir.Model{ID: "type/minted/b"}
		}, 1},
		{"registered, and a primitive interned", func(types *compilerkit.TypeInterner, _ ir.TypeRegistry) {
			types.Register("type/minted/a", &ir.Model{ID: "type/minted/a"})
			types.PrimitiveRef(ir.PrimitiveUUID)
			types.PrimitiveRef(ir.PrimitiveUUID)
		}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			types := compilerkit.NewTypeInterner()
			types.Intern("/p", "type/source/x", func() ir.TypeDef { return &ir.Model{ID: "type/source/x"} })
			types.QueueFixupFirst(settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic {
				c.settle(types, reg)
				return nil
			}))

			types.RunFixups(t.Context())

			assert.Len(t, types.Violations(), c.refused)
			_, ok := types.Node("type/minted/a")
			assert.True(t, ok, "the registered node remains")
		})
	}
}

// TestTypes_SettlementThatAddsOrRemovesANodeIsRefused pins the writes a
// settlement may not make. Nothing lowers after RunFixups, so a node written past
// Register is one no lowering produced, and a removed one leaves its references
// dangling. Either is reported as a breach, and left in place.
func TestTypes_SettlementThatAddsOrRemovesANodeIsRefused(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		seeded  bool // t/other is registered before the settlement runs
		write   func(reg ir.TypeRegistry)
		want    string
		present bool // t/other is registered after it ran
	}{
		{"adds", false, func(reg ir.TypeRegistry) { reg["type/other"] = &ir.Model{ID: "type/other"} }, "from 1 to 2 nodes", true},
		{"removes", true, func(reg ir.TypeRegistry) { delete(reg, "type/other") }, "from 2 to 1 nodes", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			types := compilerkit.NewTypeInterner()
			types.Intern("/p", "type/x", func() ir.TypeDef { return &ir.Model{ID: "type/x"} })
			if c.seeded {
				types.Register("type/other", &ir.Model{ID: "type/other"})
			}
			types.Defer(settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic {
				c.write(reg)
				return nil
			}))

			types.RunFixups(t.Context())

			require.Len(t, types.Violations(), 1)
			assert.Contains(t, types.Violations()[0], c.want)
			_, present := types.Node("type/other")
			assert.Equal(t, c.present, present, "what the settlement did is left in place")
		})
	}
}

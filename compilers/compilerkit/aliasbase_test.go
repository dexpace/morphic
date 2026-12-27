// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compilerkit_test

import (
	"context"
	"encoding/json/v2"
	"math"
	"runtime"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/ir"
)

// aliasOverModel stores the model type/end, the alias type/alias naming it,
// and the model type/other no alias names, as lowerings leave them before
// Finish takes the settlements.
func aliasOverModel() *compilerkit.TypeInterner {
	types := compilerkit.NewTypeInterner()
	types.Intern("/end", "type/end", func() ir.TypeDef { return &ir.Model{ID: "type/end"} })
	types.Intern("/alias", "type/alias", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/alias", Base: &ir.TypeRef{Target: "type/end"}}
	})
	types.Intern("/other", "type/other", func() ir.TypeDef { return &ir.Model{ID: "type/other"} })
	return types
}

// aliasesOverEachEnd is aliasOverModel with the opaque scalar type/opaque,
// bounded and encoded, beside the alias type/overOpaque naming it, the
// primitive type/string beside type/overPrimitive, the enum type/enum beside
// type/overEnum, and the literal type/literal beside type/overLiteral.
func aliasesOverEachEnd() *compilerkit.TypeInterner {
	types := aliasOverModel()
	types.Intern("/opaque", "type/opaque", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/opaque", Constraints: &ir.Constraints{Pattern: "^a"}, Encoding: &ir.Encoding{Name: "rfc3339"}}
	})
	types.Intern("/overOpaque", "type/overOpaque", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/overOpaque", Base: &ir.TypeRef{Target: "type/opaque"}}
	})
	types.Intern("/string", "type/string", func() ir.TypeDef {
		return &ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString}
	})
	types.Intern("/overPrimitive", "type/overPrimitive", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/overPrimitive", Base: &ir.TypeRef{Target: "type/string"}}
	})
	types.Intern("/enum", "type/enum", func() ir.TypeDef {
		return &ir.Enum{ID: "type/enum", ValueType: ir.PrimitiveString, Closed: true, Members: []ir.EnumMember{{ID: "enum-member/enum/a", Value: ir.Value{Kind: ir.ValueString, String: "a"}}}}
	})
	types.Intern("/overEnum", "type/overEnum", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/overEnum", Base: &ir.TypeRef{Target: "type/enum"}}
	})
	types.Intern("/literal", "type/literal", func() ir.TypeDef {
		return &ir.Literal{ID: "type/literal", ValueType: ir.PrimitiveString, Value: ir.Value{Kind: ir.ValueString, String: "one"}}
	})
	types.Intern("/overLiteral", "type/overLiteral", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/overLiteral", Base: &ir.TypeRef{Target: "type/literal"}}
	})
	types.Intern("/list", "type/list", func() ir.TypeDef {
		return &ir.List{ID: "type/list", ElementType: ir.TypeRef{Target: "type/string"}}
	})
	types.Intern("/overList", "type/overList", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/overList", Base: &ir.TypeRef{Target: "type/list"}}
	})
	types.Intern("/tuple", "type/tuple", func() ir.TypeDef {
		return &ir.Tuple{ID: "type/tuple", ElementTypes: []ir.TypeRef{{Target: "type/string"}}}
	})
	types.Intern("/overTuple", "type/overTuple", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/overTuple", Base: &ir.TypeRef{Target: "type/tuple"}}
	})
	types.Intern("/map", "type/map", func() ir.TypeDef {
		return &ir.Map{ID: "type/map", Value: ir.TypeRef{Target: "type/string"}}
	})
	types.Intern("/overMap", "type/overMap", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/overMap", Base: &ir.TypeRef{Target: "type/map"}}
	})
	types.Intern("/any", "type/any", func() ir.TypeDef {
		return &ir.Any{ID: "type/any"}
	})
	types.Intern("/overAny", "type/overAny", func() ir.TypeDef {
		return &ir.Scalar{ID: "type/overAny", Base: &ir.TypeRef{Target: "type/any"}}
	})
	return types
}

// rewrittenAliases returns the alias-base-rewritten errors among diags.
func rewrittenAliases(t *testing.T, diags []ir.Diagnostic) []ir.Diagnostic {
	t.Helper()
	var out []ir.Diagnostic
	for _, diagnostic := range diags {
		if diagnostic.Code != compilerkit.AliasBaseRewritten {
			continue
		}
		assert.Equal(t, ir.SeverityError, diagnostic.Severity, "an internal invariant")
		assert.Equal(t, ir.Provenance{Source: ir.NoSource}, diagnostic.Provenance, "a compiler bug locates nothing in a source")
		out = append(out, diagnostic)
	}
	return out
}

// TestTypes_FinishReportsAnAliasASettlementRewrote pins the check that makes
// the alias index sound: each alias and the node it names are digested as a
// reading of the chain takes them when the settlements begin, and Finish
// reports one a settlement left otherwise, a completion's rewrite among them,
// once, naming the alias: any field of the alias, and the kind, ID, and
// chain-read fields of the node it names.
func TestTypes_FinishReportsAnAliasASettlementRewrote(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		rewrite  func(reg ir.TypeRegistry)
		alias    string
		complete bool
	}{
		"its Base retargeted": {alias: "type/alias", rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].(*ir.Scalar).Base.Target = "type/other"
		}},
		"its Base made nullable": {alias: "type/alias", rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].(*ir.Scalar).Base.Nullable = true
		}},
		"its bounds": {alias: "type/alias", rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].(*ir.Scalar).Constraints = &ir.Constraints{Pattern: "^a"}
		}},
		"its encoding": {alias: "type/alias", rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].(*ir.Scalar).Encoding = &ir.Encoding{Name: "rfc3339"}
		}},
		"its docs": {alias: "type/alias", rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].Common().Docs.Description = "settled"
		}},
		"its Base, in a completion": {alias: "type/alias", complete: true, rewrite: func(reg ir.TypeRegistry) {
			reg["type/alias"].(*ir.Scalar).Base.Target = "type/other"
		}},
		"the model it names, swapped for a node of another kind": {alias: "type/alias", rewrite: func(reg ir.TypeRegistry) {
			reg["type/end"] = &ir.Enum{ID: "type/end"}
		}},
		"the model it names, given another ID": {alias: "type/alias", rewrite: func(reg ir.TypeRegistry) {
			reg["type/end"].Common().ID = "type/elsewhere"
		}},
		"the model it names, its bounds": {alias: "type/alias", rewrite: func(reg ir.TypeRegistry) {
			reg["type/end"].(*ir.Model).Constraints = &ir.Constraints{MinProperties: new(int64(2))}
		}},
		"the scalar it names, given a Base": {alias: "type/overOpaque", rewrite: func(reg ir.TypeRegistry) {
			reg["type/opaque"].(*ir.Scalar).Base = &ir.TypeRef{Target: "type/string"}
		}},
		"the scalar it names, its bounds": {alias: "type/overOpaque", rewrite: func(reg ir.TypeRegistry) {
			reg["type/opaque"].(*ir.Scalar).Constraints = &ir.Constraints{Pattern: "^b"}
		}},
		"the scalar it names, its encoding": {alias: "type/overOpaque", rewrite: func(reg ir.TypeRegistry) {
			reg["type/opaque"].(*ir.Scalar).Encoding = &ir.Encoding{Name: "date"}
		}},
		"the scalar it names, given another ID": {alias: "type/overOpaque", rewrite: func(reg ir.TypeRegistry) {
			reg["type/opaque"].Common().ID = "type/elsewhere"
		}},
		"the primitive it names, its kind": {alias: "type/overPrimitive", rewrite: func(reg ir.TypeRegistry) {
			reg["type/string"].(*ir.Primitive).PrimitiveKind = ir.PrimitiveInteger
		}},
		"the primitive it names, given another ID": {alias: "type/overPrimitive", rewrite: func(reg ir.TypeRegistry) {
			reg["type/string"].Common().ID = "type/elsewhere"
		}},
		"the enum it names, opened": {alias: "type/overEnum", rewrite: func(reg ir.TypeRegistry) {
			reg["type/enum"].(*ir.Enum).Closed = false
		}},
		"the enum it names, its bounds": {alias: "type/overEnum", rewrite: func(reg ir.TypeRegistry) {
			reg["type/enum"].(*ir.Enum).Constraints = &ir.Constraints{MaxLength: new(int64(1))}
		}},
		"the enum it names, emptied": {alias: "type/overEnum", rewrite: func(reg ir.TypeRegistry) {
			reg["type/enum"].(*ir.Enum).Members = nil
		}},
		"the literal it names, its value": {alias: "type/overLiteral", rewrite: func(reg ir.TypeRegistry) {
			reg["type/literal"].(*ir.Literal).Value = ir.Value{Kind: ir.ValueString, String: "two"}
		}},
		"the list it names, its bounds": {alias: "type/overList", rewrite: func(reg ir.TypeRegistry) {
			reg["type/list"].(*ir.List).Constraints = &ir.Constraints{MinItems: new(int64(1))}
		}},
		"the list it names, its encoding": {alias: "type/overList", rewrite: func(reg ir.TypeRegistry) {
			reg["type/list"].(*ir.List).Encoding = &ir.Encoding{Name: "csv"}
		}},
		"the tuple it names, its bounds": {alias: "type/overTuple", rewrite: func(reg ir.TypeRegistry) {
			reg["type/tuple"].(*ir.Tuple).Constraints = &ir.Constraints{MaxItems: new(int64(2))}
		}},
		"the map it names, its bounds": {alias: "type/overMap", rewrite: func(reg ir.TypeRegistry) {
			reg["type/map"].(*ir.Map).Constraints = &ir.Constraints{MinProperties: new(int64(1))}
		}},
		"the any it names, given another ID": {alias: "type/overAny", rewrite: func(reg ir.TypeRegistry) {
			reg["type/any"].Common().ID = "type/elsewhere"
		}},
	} {
		types := aliasesOverEachEnd()
		settlement := settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic { tc.rewrite(reg); return nil })
		if tc.complete {
			types.QueueFixupFirst(settlement)
		} else {
			types.Defer(settlement)
		}

		_, diags := types.Finish(t.Context())

		rewritten := rewrittenAliases(t, diags)
		require.Len(t, rewritten, 1, "%s: %+v", name, diags)
		assert.Contains(t, rewritten[0].Message, tc.alias+",", name)
	}
}

// TestTypes_FinishLeavesAnAliasNoSettlementChanged pins what the check
// forgives: a settlement rewriting a node no alias names, one rewriting
// nothing, one storing an alias's equal copy, since the copies are compared by
// their encoding, and one rewriting what no reading of a chain takes from the
// node at its end: a model's members, which settlements fold, and any end's
// docs.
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
		"the members of the model it names": func(reg ir.TypeRegistry) {
			model := reg["type/end"].(*ir.Model)
			model.Properties = append(model.Properties, ir.Property{WireName: "children", Type: ir.TypeRef{Target: "type/string"}})
			model.RequiredProperties = []string{"x"}
		},
		"the model it names, swapped for one of other members": func(reg ir.TypeRegistry) {
			reg["type/end"] = &ir.Model{ID: "type/end", RequiredProperties: []string{"x"}}
		},
		"the docs of the model it names": func(reg ir.TypeRegistry) {
			reg["type/end"].Common().Docs.Description = "settled"
		},
		"the docs of the scalar it names": func(reg ir.TypeRegistry) {
			reg["type/opaque"].Common().Docs.Description = "settled"
		},
		"the docs of the primitive it names": func(reg ir.TypeRegistry) {
			reg["type/string"].Common().Docs.Description = "settled"
		},
		"the docs of the list it names": func(reg ir.TypeRegistry) {
			reg["type/list"].Common().Docs.Description = "settled"
		},
		"the docs of the tuple it names": func(reg ir.TypeRegistry) {
			reg["type/tuple"].Common().Docs.Description = "settled"
		},
		"the docs of the map it names": func(reg ir.TypeRegistry) {
			reg["type/map"].Common().Docs.Description = "settled"
		},
		"the docs of the any it names": func(reg ir.TypeRegistry) {
			reg["type/any"].Common().Docs.Description = "settled"
		},
	} {
		types := aliasesOverEachEnd()
		types.Defer(settleFunc(func(reg ir.TypeRegistry) []ir.Diagnostic { rewrite(reg); return nil }))

		_, diags := types.Finish(t.Context())

		assert.Empty(t, rewrittenAliases(t, diags), "%s: %+v", name, diags)
		assert.Empty(t, types.Violations(), name)
	}
}

// TestTypes_FinishReportsAnAliasASettlementRegisteredAndALaterOneRewrote pins
// the copy taken of an alias Register stores during a settlement, and of the
// node it names: a later settlement rewriting either as a reading of the chain
// takes it is reported, and one leaving both so is not.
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
		"the node it names, swapped for a node of another kind": {func(reg ir.TypeRegistry) {
			reg["type/other"] = &ir.Enum{ID: "type/other"}
		}, 1},
		"the docs of the node it names": {func(reg ir.TypeRegistry) {
			reg["type/other"].Common().Docs.Description = "settled"
		}, 0},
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
// named none is one, and so is an alias rewritten to one that does not encode,
// and a node two aliases name swapped for another kind, for each of them.
func TestTypes_FinishComparesWhatNoEncodingSpells(t *testing.T) {
	t.Parallel()
	unencodable := ir.Unmodeled{"openapi:x": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`{`)}}
	for name, tc := range map[string]struct {
		rewrite func(reg ir.TypeRegistry)
		reports int
	}{
		"no encoding to read, left alone": {func(ir.TypeRegistry) {}, 0},
		"a node stored where it names none": {func(reg ir.TypeRegistry) {
			reg["type/ghost"] = &ir.Model{ID: "type/ghost"}
		}, 1},
		"an alias rewritten to one that does not encode": {func(reg ir.TypeRegistry) {
			reg["type/alias"].Common().Unmodeled = unencodable
		}, 1},
		"the node two aliases name, swapped for a node of another kind": {func(reg ir.TypeRegistry) {
			reg["type/end"] = &ir.Enum{ID: "type/end"}
		}, 2},
	} {
		types := compilerkit.NewTypeInterner()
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

// finishBytes returns the fewest bytes Finish allocates in three runs over an
// alias whose one example lists entries numbers, with a no-op settlement
// deferred so Finish digests the alias, and the length of that alias's
// encoding.
func finishBytes(t *testing.T, entries int) (allocated, encoded int) {
	t.Helper()
	list := ir.Value{Kind: ir.ValueList, List: slices.Repeat([]ir.Value{{Kind: ir.ValueNumber, Number: "12345"}}, entries)}
	alias := func() ir.TypeDef {
		scalar := &ir.Scalar{ID: "type/alias", Base: &ir.TypeRef{Target: "type/end"}}
		scalar.Examples = []ir.Example{{Value: &list}}
		return scalar
	}
	raw, err := json.Marshal(alias(), json.Deterministic(true))
	require.NoError(t, err)
	allocated = math.MaxInt
	for range 3 {
		types := compilerkit.NewTypeInterner()
		types.Intern("/end", "type/end", func() ir.TypeDef { return &ir.Model{ID: "type/end"} })
		types.Intern("/alias", "type/alias", alias)
		types.Defer(settleFunc(func(ir.TypeRegistry) []ir.Diagnostic { return nil }))
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, diags := types.Finish(t.Context())
		runtime.ReadMemStats(&after)
		require.Empty(t, diags)
		allocated = min(allocated, int(after.TotalAlloc-before.TotalAlloc))
	}
	return allocated, len(raw)
}

// TestTypes_FinishHoldsNoCopyOfAnAliasEncoding pins what the copies of an
// alias cost: what Finish allocates more for an alias whose example lists a
// hundred times more entries is under a tenth of what its encoding grows by,
// as each copy is a digest the encoding streams into, where a copy of the
// encoding grows with it. It does not run in parallel, since the count is
// process-wide.
func TestTypes_FinishHoldsNoCopyOfAnAliasEncoding(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	small, smallEncoded := finishBytes(t, 100)
	large, largeEncoded := finishBytes(t, 10_000)

	assert.Less(t, large-small, (largeEncoded-smallEncoded)/10,
		"Finish allocated %d bytes for an encoding of %d, and %d for one of %d", small, smallEncoded, large, largeEncoded)
}

// TestTypes_FinishSkipsAliasDigestingWithoutSettlements pins the fast path for
// a compile that queued no settlements: Finish allocates nothing over a
// registry holding aliases, and still marks the registry settled so a later
// deferral is refused. It does not run in parallel, since testing.AllocsPerRun
// counts the whole process.
func TestTypes_FinishSkipsAliasDigestingWithoutSettlements(t *testing.T) {
	const runs = 10
	registries := make([]*compilerkit.TypeInterner, runs+1)
	for i := range registries {
		registries[i] = aliasesOverEachEnd()
	}
	ctx := t.Context()
	next := 0
	var diags []ir.Diagnostic
	allocs := testing.AllocsPerRun(runs, func() {
		_, diags = registries[next].Finish(ctx)
		next++
	})

	assert.Empty(t, diags)
	assert.Zero(t, allocs, "no settlements queued means no alias digests or index allocated")
	registries[0].Defer(settleFunc(func(ir.TypeRegistry) []ir.Diagnostic { return nil }))
	require.Len(t, registries[0].Violations(), 1, "the fast path still marks the registry settled")
	assert.Contains(t, registries[0].Violations()[0], "defer rejected")
}

// alphaSettlement and betaSettlement are distinct compilerkit.Fixup types used
// to pin how AliasBaseRewritten names single and multiple settlement types.
type (
	alphaSettlement func(reg ir.TypeRegistry) []ir.Diagnostic
	betaSettlement  func(reg ir.TypeRegistry) []ir.Diagnostic
)

func (f alphaSettlement) Apply(_ context.Context, reg ir.TypeRegistry, _ *ir.AliasChainIndex) []ir.Diagnostic {
	return f(reg)
}

func (f betaSettlement) Apply(_ context.Context, reg ir.TypeRegistry, _ *ir.AliasChainIndex) []ir.Diagnostic {
	return f(reg)
}

// TestTypes_FinishNamesRewritingSettlementTypes pins how AliasBaseRewritten
// identifies the settlement type or types that ran: one type directly when one
// settlement or several of one type ran, and the sorted unique types when
// multiple distinct settlement types ran.
func TestTypes_FinishNamesRewritingSettlementTypes(t *testing.T) {
	t.Parallel()
	rewrite := func(reg ir.TypeRegistry) []ir.Diagnostic {
		reg["type/alias"].(*ir.Scalar).Base.Target = "type/other"
		return nil
	}
	noop := func(ir.TypeRegistry) []ir.Diagnostic { return nil }
	for name, tc := range map[string]struct {
		queue func(types *compilerkit.TypeInterner)
		want  string
	}{
		"single settlement": {
			queue: func(types *compilerkit.TypeInterner) {
				types.Defer(alphaSettlement(rewrite))
			},
			want: "settlement compilerkit_test.alphaSettlement rewrote the alias type/alias,",
		},
		"multiple settlements of one type": {
			queue: func(types *compilerkit.TypeInterner) {
				types.Defer(alphaSettlement(noop))
				types.Defer(alphaSettlement(rewrite))
			},
			want: "settlement compilerkit_test.alphaSettlement rewrote the alias type/alias,",
		},
		"multiple settlements of distinct types": {
			queue: func(types *compilerkit.TypeInterner) {
				types.Defer(betaSettlement(noop))
				types.Defer(alphaSettlement(rewrite))
				types.Defer(betaSettlement(noop))
			},
			want: "one of the settlements (compilerkit_test.alphaSettlement, compilerkit_test.betaSettlement) rewrote the alias type/alias,",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			types := aliasOverModel()
			tc.queue(types)

			_, diags := types.Finish(t.Context())

			rewritten := rewrittenAliases(t, diags)
			require.Len(t, rewritten, 1, "%+v", diags)
			assert.Contains(t, rewritten[0].Message, tc.want)
		})
	}
}

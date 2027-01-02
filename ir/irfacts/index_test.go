// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts_test

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// factsRandomHierarchy builds a registry of up to thirty types: models whose
// Base, Mixins and, unless forest is set, Implements name any type, an
// undeclared ID or an alias; alias scalars in chains and cycles; types that are
// no model; and one typed nil. With forest set no model has two supertypes, so
// the condensed hierarchy is a forest. It returns the document and every ID
// worth asking about.
func factsRandomHierarchy(rng *rand.Rand, forest bool) (*ir.Document, []ir.TypeID) {
	n := 1 + rng.IntN(30)
	universe := make([]ir.TypeID, 0, n+5)
	for i := range n {
		universe = append(universe, ir.TypeID(fmt.Sprintf("t%02d", i)))
	}
	declared := slices.Clone(universe)
	universe = append(universe, "ghost0", "ghost1", "nilm", "")
	pick := func() ir.TypeID { return universe[rng.IntN(len(universe))] }

	defs := make([]ir.TypeDef, 0, n)
	for _, id := range declared {
		switch r := rng.IntN(10); {
		case r < 6:
			defs = append(defs, irtest.ModelOf(id, func(model *ir.Model) {
				if rng.IntN(2) == 0 {
					model.Base = &ir.TypeRef{Target: pick()}
				}
				for range rng.IntN(3) {
					if !forest {
						model.Implements = append(model.Implements, ir.TypeRef{Target: pick()})
					}
				}
				if rng.IntN(2) == 0 {
					model.Mixins = irtest.RefsTo(pick())
				}
			}))
		case r < 8:
			defs = append(defs, irtest.ScalarOf(id, pick()))
		case r == 8:
			defs = append(defs, irtest.ScalarOf(id, ""))
		default:
			defs = append(defs, &ir.Enum{ID: id})
		}
	}
	doc := irtest.DocOf(defs...)
	doc.Types["nilm"] = (*ir.Model)(nil)
	return doc, universe
}

// factsTally counts how the hierarchy index answered the questions of
// TestIndex_AnswersAsTheReferenceWalkDoes.
type factsTally struct {
	positive, cyclic int // the walk said yes; and of those, target == base
	settled, walked  int // the index answered alone; or left the pair to the walk
	walkedNo         int // the walk said no to a pair the index could not rule out
}

// factsCompare asks facts every pair of universe, and which subtypes each base
// has, and holds each answer to the walk ir.IsSubtype runs.
func factsCompare(t *testing.T, seed uint64, doc *ir.Document, universe []ir.TypeID, tally *factsTally) {
	t.Helper()
	facts := irfacts.New(doc)
	for _, base := range universe {
		var want []ir.TypeID
		for _, target := range universe {
			walk := ir.IsSubtype(doc, target, base)
			require.Equal(t, walk, facts.IsSubtype(target, base), "seed %d: IsSubtype(%q, %q)", seed, target, base)
			sub, settled := facts.SubtypeIndexAnswer(target, base)
			if settled {
				require.Equal(t, walk, sub, "seed %d: the index settled IsSubtype(%q, %q) wrongly", seed, target, base)
				tally.settled++
			} else {
				tally.walked++
				if !walk {
					tally.walkedNo++
				}
			}
			if _, declared := doc.Types[target]; walk && declared {
				want = append(want, target)
			}
			if walk {
				tally.positive++
				if target == base {
					tally.cyclic++
				}
			}
		}
		slices.Sort(want)
		require.Equal(t, want, facts.Subtypes(base), "seed %d: Subtypes(%q)", seed, base)
		var direct []ir.TypeID
		for _, target := range slices.Sorted(maps.Keys(doc.Types)) {
			for _, super := range ir.Supertypes(doc, target) {
				if super == base {
					direct = append(direct, target)
				}
			}
		}
		got := facts.DirectSubtypes(base)
		require.True(t, slices.Equal(direct, got), "seed %d: DirectSubtypes(%q) = %v, want %v", seed, base, got, direct)
	}
}

func TestIndex_AnswersAsTheReferenceWalkDoes(t *testing.T) {
	t.Parallel()
	for name, forest := range map[string]bool{"a forest": true, "with Implements": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var tally factsTally
			for seed := range uint64(300) {
				doc, universe := factsRandomHierarchy(rand.New(rand.NewPCG(seed, seed+1)), forest)
				factsCompare(t, seed, doc, universe, &tally)
			}
			require.Positive(t, tally.positive, "no random document held a subtype, so this compared nothing")
			require.Positive(t, tally.cyclic, "no random document held a cycle, so cycles were not compared")
			require.Positive(t, tally.settled, "the index answered nothing alone")
			if forest {
				assert.Zero(t, tally.walked, "in a forest the index settles every pair")
				return
			}
			assert.Positive(t, tally.walkedNo, "no pair the index could not rule out was unrelated, so the walk it falls back to was not shown needed")
		})
	}
}

// factsRandomAliases builds a registry of up to twenty types, each an alias
// scalar naming another, an undeclared ID or the empty ID, a scalar with no
// Base, a typed nil or a model, so chains, cycles and tails into cycles all
// occur. The empty ID is sometimes declared as an alias itself.
func factsRandomAliases(rng *rand.Rand) (*ir.Document, []ir.TypeID) {
	n := 1 + rng.IntN(20)
	universe := make([]ir.TypeID, 0, n+2)
	universe = append(universe, "ghost", "")
	for i := range n {
		universe = append(universe, ir.TypeID(fmt.Sprintf("a%02d", i)))
	}
	pick := func() ir.TypeID { return universe[rng.IntN(len(universe))] }
	doc := irtest.DocOf()
	for _, id := range universe[2:] {
		switch r := rng.IntN(10); {
		case r < 7:
			doc.Types[id] = &ir.Scalar{ID: id, Base: &ir.TypeRef{Target: pick()}} // the empty target among them
		case r == 7:
			doc.Types[id] = &ir.Scalar{ID: id}
		case r == 8:
			doc.Types[id] = (*ir.Scalar)(nil)
		default:
			doc.Types[id] = irtest.ModelOf(id, nil)
		}
	}
	if rng.IntN(3) == 0 {
		doc.Types[""] = &ir.Scalar{Base: &ir.TypeRef{Target: pick()}}
	}
	return doc, universe
}

// aliasRead returns what ir.Supertypes reads the reference id as, by asking it
// of a model whose Base is id: the type id's alias scalars name, or "" when
// that names no type.
func aliasRead(doc *ir.Document, id ir.TypeID) ir.TypeID {
	const probe = "probe/model"
	doc.Types[probe] = irtest.ModelOf(probe, func(model *ir.Model) { model.Base = &ir.TypeRef{Target: id} })
	defer delete(doc.Types, probe)
	if supers := ir.Supertypes(doc, probe); len(supers) == 1 {
		return supers[0]
	}
	return ""
}

func TestIndex_AliasIndexAnswersAsTheOneQuestionReadingDoes(t *testing.T) {
	t.Parallel()
	var cycles int
	for seed := range uint64(500) {
		doc, universe := factsRandomAliases(rand.New(rand.NewPCG(seed, seed+3)))
		index := irfacts.AliasTargetsOf(doc.Types)
		for _, id := range universe {
			want := aliasRead(doc, id)
			got, indexed := index[id]
			if !indexed {
				got = id
			}
			require.Equal(t, want, got, "seed %d: the alias %q", seed, id)
			if scalar, ok := doc.Types[want].(*ir.Scalar); ok && scalar != nil && scalar.Base != nil {
				cycles++ // a reading that ends on an alias ended on a cycle.
			}
		}
	}
	require.Positive(t, cycles, "no random registry held an alias cycle, so cycles were not compared")
}

func TestIndex_SubtypesIsSortedFreshAndNilWhenEmpty(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		irtest.ModelOf("root", nil),
		irtest.ModelOf("b", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "root"} }),
		irtest.ModelOf("a", func(model *ir.Model) { model.Implements = irtest.RefsTo("root") }),
		irtest.ModelOf("c", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "a"} }),
	)
	facts := irfacts.New(doc)

	got := facts.Subtypes("root")
	assert.Equal(t, []ir.TypeID{"a", "b", "c"}, got)
	got[0] = "clobbered"
	assert.Equal(t, []ir.TypeID{"a", "b", "c"}, facts.Subtypes("root"), "the caller owns the slice it was handed")

	assert.Nil(t, facts.Subtypes("c"), "a leaf has no subtype")
	assert.Nil(t, facts.Subtypes("ghost"), "an undeclared base has none")
}

func TestIndex_NoDocumentMeansNoFacts(t *testing.T) {
	t.Parallel()
	for name, facts := range map[string]*irfacts.DocumentFacts{
		"a nil document": irfacts.New(nil),
		"the zero value": {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.False(t, facts.IsSubtype("a", "b"))
			assert.Nil(t, facts.Subtypes("a"))
			assert.Nil(t, facts.DirectSubtypes("a"))
			assert.False(t, facts.CompositionReaches("a", "b"))
			assert.False(t, facts.Exposes("a", "p"))
			assert.Zero(t, facts.Usage("a"))
			assert.False(t, facts.Recursive("a"))
			assert.Nil(t, facts.Component("a"))
			assert.False(t, facts.Partial())
			_, ok := facts.OwnerPath("a")
			assert.False(t, ok)
		})
	}
}

func factsChainID(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("c%06d", i)) }
func factsBaseID(k int) ir.TypeID  { return ir.TypeID(fmt.Sprintf("m%06d", k)) }

// factsChain returns n+1 models chained by Base, factsChainID(0) at the top,
// each shaped by mutate.
func factsChain(count int, mutate func(i int, model *ir.Model)) []ir.TypeDef {
	defs := make([]ir.TypeDef, 0, count+1)
	for i := 0; i <= count; i++ {
		defs = append(defs, irtest.ModelOf(factsChainID(i), func(model *ir.Model) {
			if i > 0 {
				model.Base = &ir.TypeRef{Target: factsChainID(i - 1)}
			}
			if mutate != nil {
				mutate(i, model)
			}
		}))
	}
	return defs
}

// factsWorkShape is a document of size n and the questions asked of it, which
// return how many came out true.
type factsWorkShape struct {
	doc func(n int) *ir.Document
	ask func(documentFacts *irfacts.DocumentFacts, ids factsIDs, n int) int
}

// factsIDs are the IDs a work shape's questions name at one size, made before
// the questions are counted so that formatting them is not: under the race
// detector sync.Pool drops a share of what it is handed, so fmt allocates a
// random amount.
type factsIDs struct {
	chain      []ir.TypeID     // factsChainID of 0 to n
	bases      []ir.TypeID     // factsBaseID of 0 to n-1
	properties []ir.PropertyID // factsPropertyID of 0 to n
}

// newFactsIDs makes the IDs of size n.
func newFactsIDs(count int) factsIDs {
	ids := factsIDs{chain: make([]ir.TypeID, count+1), bases: make([]ir.TypeID, count), properties: make([]ir.PropertyID, count+1)}
	for i := range count + 1 {
		ids.chain[i], ids.properties[i] = factsChainID(i), factsPropertyID(i)
		if i < count {
			ids.bases[i] = factsBaseID(i)
		}
	}
	return ids
}

// factsWorkShapes are the documents whose subtype, exposure, usage or owner
// path questions have cost more than linear time or memory: GitHub #850's, a
// chain each of whose models routes to the next (a closure per target is
// quadratic there), a base routing to every model below it, alone and beside an
// unrelated model naming two supertypes, a chain's properties asked of the
// models below them, usage on a chain of discriminated bases, GitHub #1993's
// chain mixing in a fresh model at every level, asked whether the level below
// composes it, and anonymous models holding or composing one another.
func factsWorkShapes() map[string]factsWorkShape {
	return map[string]factsWorkShape{
		"each level of a chain asked of the fresh mixin above it": {
			doc: func(count int) *ir.Document {
				defs := factsChain(count, func(i int, model *ir.Model) {
					if i > 0 {
						model.Mixins = []ir.TypeRef{{Target: factsBaseID(i - 1)}}
					}
				})
				for k := range count {
					defs = append(defs, irtest.ModelOf(factsBaseID(k), nil))
				}
				return irtest.DocOf(defs...)
			},
			ask: func(documentFacts *irfacts.DocumentFacts, ids factsIDs, count int) (yes int) {
				for i := 1; i <= count; i++ {
					yes += factsCount(documentFacts.CompositionReaches(ids.chain[i-1], ids.bases[i-1]))
				}
				return yes
			},
		},
		"many bases routing to the bottom of one chain": {
			doc: func(count int) *ir.Document {
				defs := factsChain(count, nil)
				for k := range count {
					defs = append(defs, irtest.ModelOf(factsBaseID(k), nil))
				}
				return irtest.DocOf(defs...)
			},
			ask: func(documentFacts *irfacts.DocumentFacts, ids factsIDs, count int) (yes int) {
				for k := range count {
					yes += factsCount(documentFacts.IsSubtype(ids.chain[count], ids.bases[k]))
				}
				return yes
			},
		},
		"each model of a chain routing to the next": {
			doc: func(count int) *ir.Document { return irtest.DocOf(factsChain(count, nil)...) },
			ask: func(documentFacts *irfacts.DocumentFacts, ids factsIDs, count int) (yes int) {
				for i := range count {
					yes += factsCount(documentFacts.IsSubtype(ids.chain[i+1], ids.chain[i]))
				}
				return yes
			},
		},
		"the top of a chain routing to every model below it": {
			doc: func(count int) *ir.Document { return irtest.DocOf(factsChain(count, nil)...) },
			ask: factsAskTopOfChain,
		},
		"the same beside an unrelated model naming two supertypes": {
			doc: func(count int) *ir.Document {
				return irtest.DocOf(append(factsChain(count, nil), factsDiamond("x")...)...)
			},
			ask: factsAskTopOfChain,
		},
		"the top's tag asked of every model of a chain": {
			doc: func(count int) *ir.Document {
				return irtest.DocOf(factsChain(count, func(i int, model *ir.Model) {
					if i == 0 {
						model.Properties = []ir.Property{{ID: factsPropertyID(0)}}
					}
				})...)
			},
			ask: func(documentFacts *irfacts.DocumentFacts, ids factsIDs, count int) (yes int) {
				for i := 1; i <= count; i++ {
					yes += factsCount(documentFacts.Exposes(ids.chain[i], ids.properties[0]))
				}
				return yes
			},
		},
		"every model's property asked of the bottom of a chain": {
			doc: func(count int) *ir.Document {
				return irtest.DocOf(factsChain(count, func(i int, model *ir.Model) { model.Properties = []ir.Property{{ID: factsPropertyID(i)}} })...)
			},
			ask: func(documentFacts *irfacts.DocumentFacts, ids factsIDs, count int) (yes int) {
				for i := range count {
					yes += factsCount(documentFacts.Exposes(ids.chain[count], ids.properties[i]))
				}
				return yes
			},
		},
		"the path to the bottom of a chain of anonymous models, each holding the next": {
			doc: func(count int) *ir.Document {
				return irtest.DocOf(factsChain(count, func(i int, model *ir.Model) {
					model.Base, model.Anonymous, model.Name = nil, i > 0, ir.Naming{Hint: "level"}
					if i < count {
						model.Properties = []ir.Property{memberOf("next", factsChainID(i+1)), memberOf("again", factsChainID(i+1))}
					}
				})...)
			},
			ask: func(documentFacts *irfacts.DocumentFacts, ids factsIDs, count int) (yes int) {
				if path, _ := documentFacts.OwnerPath(ids.chain[count]); len(path) == count+1 {
					return count
				}
				return 0
			},
		},
		"the path to the bottom of a chain of anonymous models, each composing the next": {
			doc: func(count int) *ir.Document {
				return irtest.DocOf(factsChain(count, func(i int, model *ir.Model) {
					model.Base, model.Anonymous, model.Name = nil, i > 0, ir.Naming{Hint: "level"}
					if i < count {
						model.Mixins = irtest.RefsTo(factsChainID(i + 1))
					}
				})...)
			},
			ask: func(documentFacts *irfacts.DocumentFacts, ids factsIDs, count int) (yes int) {
				if path, _ := documentFacts.OwnerPath(ids.chain[count]); len(path) == 2 {
					return count
				}
				return 0
			},
		},
		"the path to a member of one conjunct as many models compose as it has members": {
			doc: func(count int) *ir.Document {
				conjunct := inlineModel("conjunct", "part")
				defs := factsChain(count, func(_ int, model *ir.Model) { model.Base, model.Mixins = nil, irtest.RefsTo("conjunct") })
				for i := range count {
					conjunct.Properties = append(conjunct.Properties, memberOf("member", factsBaseID(i)))
					defs = append(defs, anonymousAny(factsBaseID(i)))
				}
				return irtest.DocOf(append(defs, conjunct)...)
			},
			ask: func(documentFacts *irfacts.DocumentFacts, ids factsIDs, count int) (yes int) {
				for i := range count {
					_, ok := documentFacts.OwnerPath(ids.bases[i])
					yes += factsCount(ok)
				}
				return yes
			},
		},
		"usage of a chain of discriminated bases": {
			doc: func(count int) *ir.Document {
				defs := factsChain(count, func(_ int, model *ir.Model) { model.Discriminator = &ir.Discriminator{PropertyName: "k"} })
				return useDoc(ir.Operation{Responses: []ir.Response{{Payload: useBody("application/json", factsChainID(0))}}}, defs...)
			},
			ask: func(documentFacts *irfacts.DocumentFacts, ids factsIDs, count int) (yes int) {
				for i := 0; i <= count; i++ {
					yes += factsCount(documentFacts.Usage(ids.chain[i]) == irfacts.UsageOutput)
				}
				return yes - 1
			},
		},
	}
}

// factsAskTopOfChain asks whether each model of a chain of n below its top is
// a subtype of the top.
func factsAskTopOfChain(documentFacts *irfacts.DocumentFacts, ids factsIDs, count int) (yes int) {
	for i := 1; i <= count; i++ {
		yes += factsCount(documentFacts.IsSubtype(ids.chain[i], ids.chain[0]))
	}
	return yes
}

// factsDiamond returns four models whose IDs start with prefix: a top, two
// models below it, and a bottom naming both of those as supertypes.
func factsDiamond(prefix ir.TypeID) []ir.TypeDef {
	top, left, right, bottom := prefix+"/top", prefix+"/left", prefix+"/right", prefix+"/bottom"
	return []ir.TypeDef{
		irtest.ModelOf(top, nil),
		irtest.ModelOf(left, func(model *ir.Model) { model.Base = &ir.TypeRef{Target: top} }),
		irtest.ModelOf(right, func(model *ir.Model) { model.Base = &ir.TypeRef{Target: top} }),
		irtest.ModelOf(bottom, func(model *ir.Model) { model.Base = &ir.TypeRef{Target: left}; model.Implements = irtest.RefsTo(right) }),
	}
}

func factsCount(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TestIndex_WorkGrowsLinearly counts the allocations and the bytes of building
// an Index and asking a shape's questions at three sizes, and holds the growth
// of each from 2n to 4n to at most 2.5 times its growth from n to 2n: fixed
// costs cancel, linear work gives 2 and quadratic 4. Bytes catch a walk whose
// maps grow by doubling, which allocates few times for much work. It does not
// run in parallel, since both counts are process-wide.
func TestIndex_WorkGrowsLinearly(t *testing.T) {
	for name, shape := range factsWorkShapes() {
		t.Run(name, func(t *testing.T) {
			sizes := [3]int{400, 800, 1600}
			var allocs, bytes [3]float64
			for k, n := range sizes {
				doc, ids := shape.doc(n), newFactsIDs(n)
				var yes int
				allocs[k], bytes[k] = factsWork(func() { yes = shape.ask(irfacts.New(doc), ids, n) })
				require.Contains(t, []int{0, n}, yes, "the questions must all have one answer, or the sizes compare different work")
			}
			assertAtMostLinear(t, sizes, allocs, "allocations")
			assertAtMostLinear(t, sizes, bytes, "bytes")
		})
	}
}

// assertAtMostLinear holds counts across doubling sizes to O(1) when the first
// doubling does not grow, and otherwise to linear marginal growth via
// costtest.AssertMarginalGrowth.
func assertAtMostLinear(t *testing.T, sizes [3]int, counts [3]float64, what string) {
	t.Helper()
	if counts[0] < counts[1] {
		costtest.AssertMarginalGrowth(t, sizes, counts, what)
		return
	}
	assert.LessOrEqual(t, counts[2], counts[1], "%s at %v: %v", what, sizes, counts)
}

// factsWork returns the fewest allocations and bytes a call of f made in three
// calls after one that warms it up, on one processor as testing.AllocsPerRun
// counts, so that no other goroutine allocates inside the count.
func factsWork(f func()) (allocs, bytes float64) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	f()
	allocs, bytes = math.Inf(1), math.Inf(1)
	for range 3 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		f()
		runtime.ReadMemStats(&after)
		allocs = min(allocs, float64(after.Mallocs-before.Mallocs))
		bytes = min(bytes, float64(after.TotalAlloc-before.TotalAlloc))
	}
	return allocs, bytes
}

func TestIndex_AForestNeedsNoWalk(t *testing.T) {
	t.Parallel()
	doc := factsWorkShapes()["many bases routing to the bottom of one chain"].doc(300)
	facts := irfacts.New(doc)
	for k := range 300 {
		_, settled := facts.SubtypeIndexAnswer(factsChainID(300), factsBaseID(k))
		assert.True(t, settled, "an unrelated base")
	}
	for i := 1; i <= 300; i++ {
		sub, settled := facts.SubtypeIndexAnswer(factsChainID(i), factsChainID(0))
		assert.True(t, sub && settled, "a model below the top of the chain")
	}
}

// TestIndex_SettlesATargetReachedOnlyThroughItsBase asks pairs whose every path
// up from the target passes the base, beside and across models naming two
// supertypes, and requires the index to settle each alone.
func TestIndex_SettlesATargetReachedOnlyThroughItsBase(t *testing.T) {
	t.Parallel()
	chain := append(factsChain(5, nil), factsDiamond("x")...)
	for name, tc := range map[string]struct {
		doc   *ir.Document
		pairs [][2]ir.TypeID // target, then a base every path up from it passes
	}{
		"a supertype named by Base and Implements": {
			doc: irtest.DocOf(irtest.ModelOf("top", nil), irtest.ModelOf("both", func(model *ir.Model) {
				model.Base = &ir.TypeRef{Target: "top"}
				model.Implements = irtest.RefsTo("top")
			})),
			pairs: [][2]ir.TypeID{{"both", "top"}},
		},
		"a supertype named directly and through an alias": {
			doc: irtest.DocOf(irtest.ModelOf("top", nil), irtest.ScalarOf("topAlias", "top"), irtest.ModelOf("both", func(model *ir.Model) {
				model.Base = &ir.TypeRef{Target: "topAlias"}
				model.Implements = irtest.RefsTo("top")
			})),
			pairs: [][2]ir.TypeID{{"both", "top"}},
		},
		"a supertype named by two members of one cycle": {
			doc: irtest.DocOf(irtest.ModelOf("top", nil),
				irtest.ModelOf("a", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "b"}; model.Implements = irtest.RefsTo("top") }),
				irtest.ModelOf("b", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "a"}; model.Implements = irtest.RefsTo("top") })),
			pairs: [][2]ir.TypeID{{"a", "top"}, {"b", "top"}},
		},
		"a diamond, asked from its top": {
			doc:   irtest.DocOf(factsDiamond("x")...),
			pairs: [][2]ir.TypeID{{"x/left", "x/top"}, {"x/right", "x/top"}, {"x/bottom", "x/top"}},
		},
		"a chain beside an unrelated diamond": {
			doc:   irtest.DocOf(chain...),
			pairs: [][2]ir.TypeID{{factsChainID(1), factsChainID(0)}, {factsChainID(5), factsChainID(0)}, {factsChainID(5), factsChainID(3)}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			facts := irfacts.New(tc.doc)
			for _, pair := range tc.pairs {
				got, settled := facts.SubtypeIndexAnswer(pair[0], pair[1])
				assert.True(t, got && settled, "every path up from %s passes %s, so the index settles the pair alone", pair[0], pair[1])
			}
		})
	}
}

// factsAnswers is what an index says about one type.
type factsAnswers struct {
	component      []ir.TypeID
	subtypes       []ir.TypeID
	directSubtypes []ir.TypeID
	supers         map[ir.TypeID]bool
	composes       map[ir.TypeID]bool
	exposes        map[ir.PropertyID]bool
	key            string // the type's correlation key
	keyed          string // the entity that key names
	ownerPath      []ir.Naming
	usage          irfacts.UsageFlags
	recursive      bool
	partial        bool
}

// factsConcurrentProperties are the properties the concurrency test asks each
// type about.
var factsConcurrentProperties = []ir.PropertyID{"property/kind", "property/side", "property/ghost"}

// factsAsk collects everything facts says about id, asking IsSubtype and
// CompositionReaches of each type in universe and Exposes of each of
// factsConcurrentProperties.
func factsAsk(facts *irfacts.DocumentFacts, id ir.TypeID, universe []ir.TypeID) factsAnswers {
	got := factsAnswers{
		usage:          facts.Usage(id),
		recursive:      facts.Recursive(id),
		partial:        facts.Partial(),
		component:      facts.Component(id),
		subtypes:       facts.Subtypes(id),
		directSubtypes: facts.DirectSubtypes(id),
		supers:         map[ir.TypeID]bool{},
		composes:       map[ir.TypeID]bool{},
		exposes:        map[ir.PropertyID]bool{},
	}
	for _, base := range universe {
		got.supers[base] = facts.IsSubtype(id, base)
		got.composes[base] = facts.CompositionReaches(id, base)
	}
	for _, property := range factsConcurrentProperties {
		got.exposes[property] = facts.Exposes(id, property)
	}
	got.key, _ = facts.Correlation(string(id))
	got.keyed, _ = facts.Correlated(got.key)
	got.ownerPath, _ = facts.OwnerPath(id)
	return got
}

func TestIndex_EveryMethodIsSafeForConcurrentUse(t *testing.T) {
	t.Parallel()
	doc, universe := factsConcurrentDocument()
	sequential := irfacts.New(doc)
	want := map[ir.TypeID]factsAnswers{}
	for _, id := range universe {
		want[id] = factsAsk(sequential, id, universe)
	}

	// Race each lazy index from a cold DocumentFacts without Usage() serializing
	// dependent indexes first.
	for _, trigger := range []func(*irfacts.DocumentFacts){
		func(facts *irfacts.DocumentFacts) { _ = facts.DirectSubtypes("sub") },
		func(facts *irfacts.DocumentFacts) { _ = facts.Subtypes("sub") },
		func(facts *irfacts.DocumentFacts) { _ = facts.Exposes("deep", "property/kind") },
		func(facts *irfacts.DocumentFacts) { _ = facts.Recursive("loopA") },
		func(facts *irfacts.DocumentFacts) { _ = facts.Component("loopA") },
		func(facts *irfacts.DocumentFacts) { _ = facts.CompositionReaches("deep", "mid") },
		func(facts *irfacts.DocumentFacts) { _, _ = facts.Correlation("base") },
		func(facts *irfacts.DocumentFacts) { _ = facts.Partial() },
		func(facts *irfacts.DocumentFacts) { _, _ = facts.OwnerPath("plan") },
		func(facts *irfacts.DocumentFacts) { _ = facts.Usage("base") },
	} {
		cold := irfacts.New(doc)
		start := make(chan struct{})
		var raceWG sync.WaitGroup
		for range 8 {
			raceWG.Go(func() {
				<-start
				trigger(cold)
			})
		}
		close(start)
		raceWG.Wait()
	}

	shared := irfacts.New(doc)
	var wg sync.WaitGroup
	for worker := range 16 {
		wg.Go(func() {
			ids := slices.Clone(universe)
			rand.New(rand.NewPCG(uint64(worker), 7)).Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
			for _, id := range ids {
				assert.Equal(t, want[id], factsAsk(shared, id, universe), "answers about %q", id)
			}
		})
	}
	wg.Wait()
	assert.False(t, want["base"].partial, "the document is walked in full")
	assert.NotZero(t, want["base"].usage, "the document gives the index usage to derive")
	assert.True(t, want["loopA"].recursive, "the document gives the index a cycle to find")
	assert.True(t, want["deep"].supers["mid"] && want["deep"].supers["side"] && !want["deep"].supers["orphan"],
		"the document gives the index a hierarchy")
	assert.Equal(t, []ir.TypeID{"mid", "side"}, want["sub"].directSubtypes,
		"the document gives the index direct subtypes to derive")
	assert.True(t, want["deep"].composes["mid"] && want["deep"].composes["sub"] && !want["deep"].composes["side"],
		"the document gives the index composition reach to derive")
	assert.True(t, want["deep"].exposes["property/kind"] && want["deep"].exposes["property/side"] && !want["base"].exposes["property/side"],
		"the document gives the index properties to expose")
	assert.Equal(t, "base", want["base"].keyed, "the document gives the index a correlation key to derive")
	walked, walkedExposure := 0, 0
	for _, target := range universe {
		for _, base := range universe {
			if _, settled := sequential.SubtypeIndexAnswer(target, base); !settled {
				walked++
			}
		}
		for _, property := range factsConcurrentProperties {
			if _, settled := sequential.ExposesIndexAnswer(target, property); !settled {
				walkedExposure++
			}
		}
	}
	assert.Positive(t, walked, "the document leaves the index some subtype question to walk")
	assert.Positive(t, walkedExposure, "the document leaves the index some exposure question to walk")
}

// factsConcurrentDocument builds a document in which every fact has something
// to derive: a discriminated hierarchy used by an operation, with a diamond,
// which leaves some subtype and exposure question to the walk whichever side is
// searched first; a cycle; an alias; a type nothing reaches; a name to key; and
// an anonymous type a member holds.
func factsConcurrentDocument() (*ir.Document, []ir.TypeID) {
	doc := irtest.DocOf(
		irtest.ModelOf("base", func(model *ir.Model) {
			model.Name = ir.Naming{Source: "Base"}
			model.Discriminator = &ir.Discriminator{}
			model.Properties = []ir.Property{{ID: "property/kind"}, memberOf("plan", "plan")}
		}),
		anonymousAny("plan"),
		irtest.ModelOf("sub", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "alias"} }),
		irtest.ScalarOf("alias", "base"),
		irtest.ModelOf("mid", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "sub"} }),
		irtest.ModelOf("side", func(model *ir.Model) {
			model.Base = &ir.TypeRef{Target: "sub"}
			model.Properties = []ir.Property{{ID: "property/side"}}
		}),
		irtest.ModelOf("deep", func(model *ir.Model) {
			model.Base = &ir.TypeRef{Target: "mid"}
			model.Implements = irtest.RefsTo("side")
		}),
		irtest.ModelOf("loopA", func(model *ir.Model) { model.Properties = []ir.Property{{Type: ir.TypeRef{Target: "loopB"}}} }),
		irtest.ModelOf("loopB", func(model *ir.Model) { model.Properties = []ir.Property{{Type: ir.TypeRef{Target: "loopA"}}} }),
		irtest.ModelOf("orphan", nil),
	)
	doc.Services = []ir.Service{{Groups: []ir.OperationGroup{{Operations: []ir.Operation{{
		Params:    []ir.Parameter{{Type: ir.TypeRef{Target: "loopA"}}},
		Responses: []ir.Response{{Payload: &ir.Payload{Contents: []ir.Content{{Type: ir.TypeRef{Target: "base"}}}}}},
	}}}}}}
	return doc, []ir.TypeID{"base", "sub", "alias", "mid", "side", "deep", "loopA", "loopB", "orphan", "ghost", "plan"}
}

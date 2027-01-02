// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable_test

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/internal/ctxtest"
)

// budgetSpec reaches every kind of work a table does: chains, a loop, a
// "#/$defs/..." pointer read up an ancestor and in a resource of its own, raw
// YAML a hop lands on and the sites inside it, a mapping value, a pointer
// through a reference object, and another document.
const budgetSpec = `openapi: 3.1.0
info: {title: t, version: '1'}
paths:
  /a: {$ref: '#/components/pathItems/P'}
components:
  pathItems:
    P: {get: {responses: {'200': {description: ok, content: {a/b: {schema: {type: string}}}}}}}
  schemas:
    A: {$ref: '#/components/schemas/B'}
    B: {$ref: '#/x-lib/C'}
    L1: {$ref: '#/components/schemas/L2'}
    L2: {$ref: '#/components/schemas/L1'}
    H: {$defs: {X: {}}, properties: {p: {$ref: '#/$defs/X'}, q: {$id: 'https://x.test/q', $ref: '#/$defs/Y', $defs: {Y: {}}}}}
    T: {$ref: '#/paths/~1a/get/responses/200/content/a~1b/schema'}
    O: {$ref: 'other.yaml#/S'}
    P: {discriminator: {propertyName: k, mapping: {c: '#/x-lib/C', h: '#/components/schemas/H/properties/p'}}}
x-lib:
  C: {properties: {d: {$ref: '#/components/schemas/H'}}}
`

// budgetConfig is the configuration budgetSpec is bound under, at limit.
func budgetConfig(limit budget.Limit) reftable.Config {
	cfg := withDocuments(map[string]string{"other.yaml": "S: {$ref: '#/T'}\nT: {type: string}\n"})
	cfg.Limit = limit
	return cfg
}

// TestBind_StopsAtItsBudget pins the budget: every limit short of what the
// table costs cuts it, and the cost itself does not. An answer read within the
// cut, a site's or a mapping value's, is the full one, or one the budget
// stopped, never another, as budgetSpec is read in one pass, so no later pass
// would answer otherwise. A site the budget never reached is missing. The cut
// lands at the same place each time, since the sites are read in order.
func TestBind_StopsAtItsBudget(t *testing.T) {
	t.Parallel()
	full := bound(t, budgetSpec, budgetConfig(budget.Unbounded()))
	require.False(t, full.Exhausted())
	require.Len(t, full.Loops(), 1)
	assert.Equal(t, budget.Unbounded(), full.Limit(), "an unset limit is unbounded")
	assert.False(t, bound(t, budgetSpec, budgetConfig(budget.AtMost(full.Steps()))).Exhausted(), "the cost itself suffices")
	want := map[reftable.DocumentPointer]reftable.SchemaRef{}
	for _, referenceSite := range full.SchemaRefs() {
		want[referenceSite.Site] = referenceSite
	}
	disc := documentPointerAt("/components/schemas/P/discriminator")
	values := []string{"#/x-lib/C", "#/components/schemas/H/properties/p"}

	stopped, missing, stoppedMappings := 0, 0, 0
	for limit := 1; limit < full.Steps(); limit++ {
		cut := bound(t, budgetSpec, budgetConfig(budget.AtMost(limit)))
		require.True(t, cut.Exhausted(), "limit %d", limit)
		assert.Equal(t, budget.AtMost(limit), cut.Limit())
		assert.Equal(t, cut.SchemaRefs(), bound(t, budgetSpec, budgetConfig(budget.AtMost(limit))).SchemaRefs(), "limit %d", limit)
		missing += len(want) - len(cut.SchemaRefs())
		for _, referenceSite := range cut.SchemaRefs() {
			if referenceSite.Hop.Status == reftable.OverBudget || referenceSite.Chain.Status == reftable.OverBudget {
				stopped++
				continue
			}
			assert.Equal(t, want[referenceSite.Site], referenceSite, "limit %d: an answer read within the budget is the full one", limit)
		}
		for _, v := range values {
			mapping, ok := cut.Mapping(disc, v)
			if !ok {
				continue
			}
			if mapping.Hop.Status == reftable.OverBudget || mapping.Chain.Status == reftable.OverBudget {
				stoppedMappings++
				continue
			}
			whole, _ := full.Mapping(disc, v)
			assert.Equal(t, whole, mapping, "limit %d: a mapping value read within the budget is the full one", limit)
		}
	}
	assert.Positive(t, stopped, "some limit stops a chain partway")
	assert.Positive(t, stoppedMappings, "some limit stops a mapping value")
	assert.Positive(t, missing, "some limit stops before a site is read")
}

// TestBind_ThePassTheBudgetRunsOutInStands pins that the pass the budget runs
// out in is the last, wherever in it the budget does. A document the first
// pass reads as a location, whose own content leads to a declaration naming it
// elsewhere, is reached by no later pass, and one step less than the least
// budget that begins a second pass ends in the first, which remains, rather
// than begin one with nothing to spend.
func TestBind_ThePassTheBudgetRunsOutInStands(t *testing.T) {
	t.Parallel()
	const src = head + "components:\n  schemas:\n    Y: {$ref: 'a.yaml'}\n"
	docs := map[string]string{
		"/a.yaml": "type: integer\n$defs: {Z: {$ref: 'z.yaml#/S'}}\n",
		"/z.yaml": "S: {$id: 'a.yaml', type: string}\n",
	}
	bindAt := func(limit budget.Limit) *reftable.ReferenceTargetTable {
		cfg := withDocuments(docs)
		cfg.Self, cfg.Locate, cfg.Limit = resolving.Self, resolving.Locate, limit
		return bound(t, src, cfg)
	}
	full := bindAt(budget.Unbounded())
	require.False(t, full.Exhausted())
	docID := docNamed(t, full, "/z.yaml")
	require.Equal(t, reftable.DocumentPointer{Doc: docID, Pointer: "/S"}, entryAt(t, full, "/components/schemas/Y").Hop.Target,
		"a second pass answers Y by the identifier")

	least := 0
	for limit := 1; limit < full.Steps() && least == 0; limit++ {
		if bindAt(budget.AtMost(limit)).Passes() > 1 {
			least = limit
		}
	}
	require.Positive(t, least, "some limit begins a second pass")
	first := bindAt(budget.AtMost(least - 1))
	require.True(t, first.Exhausted())
	require.Equal(t, 1, first.Passes())
	a := docNamed(t, first, "/a.yaml")
	assert.False(t, first.Document(a).Unreached, "the first pass remains, a.yaml reached in it")
	referenceSite, ok := first.SchemaRefAt(reftable.DocumentPointer{Pointer: "/components/schemas/Y"})
	require.True(t, ok)
	assert.NotEqual(t, reftable.DocumentPointer{Doc: docNamed(t, first, "/z.yaml"), Pointer: "/S"}, referenceSite.Hop.Target,
		"no answer of a second pass")
}

// TestBind_CountsWorkLinearAcrossHeldDocuments pins what reading the documents
// absolute URIs name costs. A pass reads the ones it held once its walks are
// done and goes on, reading again only the hops that waited for them (GitHub
// #1349), and answers an identifier a document it read since declares, so twice
// the documents cost about twice the work, where a pass for each link grew with
// the square. Each document is asked for once by each document asking for it,
// a fetched asker of one read before asking only to be judged, and no
// identifier is.
func TestBind_CountsWorkLinearAcrossHeldDocuments(t *testing.T) {
	t.Parallel()
	name := func(i int) string { return fmt.Sprintf("https://x.test/d%d.yaml", i) }
	tail := func(i, count int, link string) string {
		if i == count {
			return ""
		}
		return link
	}
	shapes := []struct {
		name  string
		doc   func(i, n int) string
		check func(t *testing.T, table *reftable.ReferenceTargetTable, n int)
	}{
		{"a chain", func(i, count int) string {
			return "S: " + cmp.Or(tail(i, count, fmt.Sprintf("{$ref: '%s#/S'}", name(i+1))), "{type: string}") + "\n"
		}, resolvesA},
		{"a chain spelled relatively", func(i, count int) string {
			return "S: " + cmp.Or(tail(i, count, fmt.Sprintf("{$ref: 'd%d.yaml#/S'}", i+1)), "{type: string}") + "\n"
		}, resolvesA},
		{"a loop", func(i, count int) string {
			return fmt.Sprintf("S: {$ref: '%s#/S'}\n", name(i%count+1))
		}, func(t *testing.T, table *reftable.ReferenceTargetTable, count int) {
			t.Helper()
			require.Len(t, table.Loops(), 1, "the loop is found whole")
			assert.Len(t, table.Loops()[0].Members, count)
		}},
		{"mapping values", func(i, count int) string {
			return fmt.Sprintf("S: {discriminator: {propertyName: k, mapping: {%s}}}\n",
				tail(i, count, fmt.Sprintf("m: '%s#/S'", name(i+1))))
		}, func(t *testing.T, table *reftable.ReferenceTargetTable, count int) {
			t.Helper()
			at := reftable.DocumentPointer{Doc: docNamed(t, table, name(count-1)), Pointer: "/S/discriminator"}
			mapping, ok := table.Mapping(at, name(count)+"#/S")
			require.True(t, ok)
			assert.Equal(t, reftable.Resolved, mapping.Chain.Status)
		}},
		{"links naming the one before by its $id", func(i, count int) string {
			return fmt.Sprintf("S: {$id: 'https://x.test/id%d', properties: {p: {$ref: 'https://x.test/id%d'}%s}}\n",
				i, i-1, tail(i, count, fmt.Sprintf(", n: {$ref: '%s#/S'}", name(i+1))))
		}, func(t *testing.T, table *reftable.ReferenceTargetTable, count int) {
			t.Helper()
			referenceSite, ok := table.SchemaRefAt(reftable.DocumentPointer{Doc: docNamed(t, table, name(count)), Pointer: "/S/properties/p"})
			require.True(t, ok)
			assert.Equal(t, reftable.DocumentPointer{Doc: docNamed(t, table, name(count-1)), Pointer: "/S"}, referenceSite.Hop.Target)
		}},
	}
	for _, shape := range shapes {
		steps := func(count int) int {
			docs := map[string]string{}
			for i := 1; i <= count; i++ {
				docs[name(i)] = shape.doc(i, count)
			}
			cfg, _ := recordingDocuments(t, docs)
			open := cfg.Open
			var asks, names []string
			cfg.Open = func(name, from string) (*yaml.Node, error) {
				asks, names = append(asks, name+" from "+from), append(names, name)
				return open(name, from)
			}
			// The source is read from the host the documents are, whose
			// declarations then answer them: a file's would not.
			cfg.Self, cfg.Locate = "https://x.test/spec.yaml", resolving.Locate
			table := bound(t, head+"components:\n  schemas:\n    I: {$id: 'https://x.test/id0'}\n"+
				"    A: {$ref: '"+name(1)+"#/S'}\n", cfg)
			require.False(t, table.Exhausted(), shape.name)
			slices.Sort(asks)
			slices.Sort(names)
			assert.Len(t, slices.Compact(asks), len(asks), "%s: each document asked once by each asker", shape.name)
			assert.Len(t, slices.Compact(names), count, "%s: each document asked for, and no identifier", shape.name)
			shape.check(t, table, count)
			return table.Steps()
		}
		n, twice, four := steps(500), steps(1_000), steps(2_000)
		assert.LessOrEqual(t, four-twice, 5*(twice-n)/2, "%s: twice the documents, about twice the work", shape.name)
	}
}

// resolvesA checks that the chain from component A resolves.
func resolvesA(t *testing.T, table *reftable.ReferenceTargetTable, _ int) {
	t.Helper()
	assert.Equal(t, reftable.Resolved, entryAt(t, table, "/components/schemas/A").Chain.Status)
}

// deepMerge writes a document whose component A takes its $ref through a
// chain of `<<` merge keys deeper than the reading expands, and B through a
// shallow one.
func deepMerge() string {
	var b strings.Builder
	b.WriteString(head + "x-c0: &c0 {$ref: '#/components/schemas/T'}\n")
	for i := 1; i <= 70; i++ {
		fmt.Fprintf(&b, "x-c%d: &c%d {<<: *c%d}\n", i, i, i-1)
	}
	b.WriteString("components:\n  schemas:\n    T: {type: string}\n    A: {<<: *c70}\n    B: {<<: *c10}\n")
	return b.String()
}

// TestBind_CountsWorkLinearInTheDocument pins what binding costs, counted in
// steps rather than time: twice a shape's $refs cost about twice the work. A
// reading that followed each chain from every start that enters it (GitHub
// #903, #923), matched each schema's own definitions against the others'
// (GitHub #753), or answered a site again in each later round of the walk,
// grew with the square. A loop is found whole, at its least member, however
// many hops it has (GitHub #922).
func TestBind_CountsWorkLinearInTheDocument(t *testing.T) {
	t.Parallel()
	ref := func(name string, i int) string {
		return fmt.Sprintf("{$ref: '#/components/schemas/%s%d'}", name, i)
	}
	shapes := map[string]func(b *strings.Builder, n int){
		"a chain": func(b *strings.Builder, count int) {
			for i := range count {
				fmt.Fprintf(b, "    C%d: %s\n", i, ref("C", i+1))
			}
			fmt.Fprintf(b, "    C%d: {type: string}\n", count)
		},
		"one chain every other $ref enters": func(b *strings.Builder, count int) {
			for i := range count / 2 {
				fmt.Fprintf(b, "    C%d: %s\n    F%d: %s\n", i, ref("C", i+1), i, ref("C", 0))
			}
			fmt.Fprintf(b, "    C%d: {type: string}\n", count/2)
		},
		"a loop": func(b *strings.Builder, count int) {
			for i := range count {
				fmt.Fprintf(b, "    C%d: %s\n", i, ref("C", (i+1)%count))
			}
		},
		"sites only what earlier $refs land on hold": func(b *strings.Builder, count int) {
			b.WriteString("    A: {$ref: '#/components/schemas/X/x-l/L0'}\n    X:\n      x-l:\n")
			for i := range count {
				next := fmt.Sprintf("'#/components/schemas/X/x-l/L%d'", i+1)
				fmt.Fprintf(b, "        L%d: {properties: {p: {$ref: %s}}, discriminator: {propertyName: k, mapping: {m: %s}}}\n",
					i, next, next)
			}
			fmt.Fprintf(b, "        L%d: {type: string}\n", count)
		},
		"definitions of their own": func(b *strings.Builder, count int) {
			for i := range count {
				fmt.Fprintf(b, "    S%d: {$defs: {k%d: {}}, properties: {p: {$ref: '#/$defs/k%d'}}}\n", i, i, i)
			}
		},
	}
	for name, shape := range shapes {
		steps := func(count int) int {
			var b strings.Builder
			b.WriteString(head + "components:\n  schemas:\n")
			shape(&b, count)
			table := bound(t, b.String(), self)
			require.False(t, table.Exhausted(), name)
			if name == "a loop" {
				require.Len(t, table.Loops(), 1, "the loop is found whole")
				assert.Equal(t, documentPointerAt("/components/schemas/C0"), table.Loops()[0].Site)
			}
			return table.Steps()
		}
		short, long := steps(6_000), steps(12_000)
		assert.Less(t, long, 5*short/2, "%s: twice the $refs, about twice the work", name)
	}
}

// TestTable_SaysWhyARefWentUnread pins IncompleteReason: none for a table that read
// everything, the budget for one it stopped, and the merge bound for one a
// merge past it hid a $ref from, whose site is missing while the shallow
// merge's is read, whatever documents it read after the source.
func TestTable_SaysWhyARefWentUnread(t *testing.T) {
	t.Parallel()
	full := bound(t, budgetSpec, budgetConfig(budget.Unbounded()))
	assert.False(t, full.Truncated())
	assert.Empty(t, full.IncompleteReason())
	assert.Empty(t, (*reftable.ReferenceTargetTable)(nil).IncompleteReason(), "a nil table read nothing, so it says nothing")
	assert.Equal(t, "it was not read within the budget", bound(t, budgetSpec, budgetConfig(budget.AtMost(1))).IncompleteReason())

	deep := bound(t, deepMerge(), self)
	require.False(t, deep.Exhausted())
	assert.True(t, deep.Truncated())
	other := bound(t, deepMerge()+"    O: {$ref: 'other.yaml#/S'}\n",
		withDocuments(map[string]string{"other.yaml": "S: {type: string}\n"}))
	require.Equal(t, 2, other.DocumentCount())
	assert.True(t, other.Truncated(), "a document read cleanly after the source keeps its answer")
	assert.Equal(t, "it is past a `<<` merge chain deeper than the 64 levels the compiler expands", deep.IncompleteReason())
	_, ok := deep.SchemaRefAt(documentPointerAt("/components/schemas/A"))
	assert.False(t, ok, "A's $ref is past the bound")
	assert.Equal(t, documentPointerAt("/components/schemas/T"), entryAt(t, deep, "/components/schemas/B").Hop.Target)
}

// TestBind_MergeBoundAppliesAtExactMergeDepthLimit pins the exact
// yamltree.MergeDepthLimit boundary: a `<<` merge chain of MergeDepthLimit
// levels expands cleanly without truncating the table, while a chain one level
// deeper truncates it and hides keys past the bound.
func TestBind_MergeBoundAppliesAtExactMergeDepthLimit(t *testing.T) {
	t.Parallel()
	mergeChain := func(levels int) string {
		var b strings.Builder
		b.WriteString(head + "x-c0: &c0 {$ref: '#/components/schemas/T', k: {type: integer}}\n")
		for i := 1; i <= levels; i++ {
			fmt.Fprintf(&b, "x-c%d: &c%d {<<: *c%d}\n", i, i, i-1)
		}
		fmt.Fprintf(&b, "components:\n  schemas:\n    T: {type: string}\n    A: {<<: *c%d}\n    Key: {$ref: '#/x-c%d/k'}\n", levels-1, levels)
		return b.String()
	}

	atLimit := bound(t, mergeChain(yamltree.MergeDepthLimit), self)
	assert.False(t, atLimit.Truncated(), "MergeDepthLimit levels expand cleanly")
	assert.Equal(t, documentPointerAt("/components/schemas/T"), entryAt(t, atLimit, "/components/schemas/A").Hop.Target)
	assert.Equal(t, documentPointerAt(jsontext.Pointer(fmt.Sprintf("/x-c%d/k", yamltree.MergeDepthLimit))),
		entryAt(t, atLimit, "/components/schemas/Key").Hop.Target)

	pastLimit := bound(t, mergeChain(yamltree.MergeDepthLimit+1), self)
	assert.True(t, pastLimit.Truncated(), "MergeDepthLimit+1 levels truncate the table")
	_, found := pastLimit.SchemaRefAt(documentPointerAt("/components/schemas/A"))
	assert.False(t, found, "A's $ref at MergeDepthLimit+1 hops is hidden")
	assert.Equal(t, reftable.MergeBound, entryAt(t, pastLimit, "/components/schemas/Key").Hop.Reason)
}

// mergedKeys writes a document whose x-d70 merges the definitions and keys of
// x-d0 through a chain of `<<` deeper than the reading expands, and x-d10
// through a shallow one, and whose root merges x-d70 too when root is set,
// beside the schemas that read them.
func mergedKeys(root bool) string {
	var b strings.Builder
	b.WriteString(head + "x-d0: &d0 {$defs: {X: {type: string}}, k: {type: integer}}\n")
	for i := 1; i <= 70; i++ {
		fmt.Fprintf(&b, "x-d%d: &d%d {<<: *d%d}\n", i, i, i-1)
	}
	if root {
		b.WriteString("<<: *d70\n")
	}
	b.WriteString(`components:
  schemas:
    Key: {$ref: '#/x-d70/k'}
    Near: {$ref: '#/x-d10/k'}
    Missing: {$ref: '#/x-d10/nope'}
    Own: {<<: *d70, $id: 'https://x.test/own', $ref: '#/$defs/X'}
    Inside: {<<: *d70, properties: {q: {$ref: '#/$defs/X'}}}
    Mapped: {properties: {<<: *d70, q: {$ref: '#/$defs/X'}}}
    Shallow: {<<: *d10, properties: {r: {$ref: '#/$defs/Y'}}}
    Plain: {$ref: '#/$defs/X'}
    Unnamed: {$ref: '#1x'}
`)
	return b.String()
}

// TestBind_SaysAKeyMayLiePastTheMergeBound pins MergeBound at each read a
// merge past the bound can stop: a pointer, a schema resource's own
// definitions, an $id a schema above a $ref may hide, which would give it
// another base, a map of schemas' definitions, the root's, and a plain name no
// grammar admits, which a draft 4 `id` past the bound may declare. A key a
// shallow merge lacks is missing outright, and one it supplies resolves.
func TestBind_SaysAKeyMayLiePastTheMergeBound(t *testing.T) {
	t.Parallel()
	table := bound(t, mergedKeys(false), self)
	for site, want := range map[jsontext.Pointer]reftable.Reason{
		"/components/schemas/Key":                  reftable.MergeBound,
		"/components/schemas/Own":                  reftable.MergeBound,
		"/components/schemas/Inside/properties/q":  reftable.MergeBound,
		"/components/schemas/Mapped/properties/q":  reftable.MergeBound,
		"/components/schemas/Missing":              reftable.NoTarget,
		"/components/schemas/Shallow/properties/r": reftable.NoDefinition,
		"/components/schemas/Plain":                reftable.NoDefinition,
		"/components/schemas/Unnamed":              reftable.MergeBound,
	} {
		assert.Equal(t, want, entryAt(t, table, site).Hop.Reason, site)
	}
	assert.Equal(t, documentPointerAt("/x-d10/k"), entryAt(t, table, "/components/schemas/Near").Hop.Target)

	merged := bound(t, mergedKeys(true), self)
	assert.Equal(t, reftable.MergeBound, entryAt(t, merged, "/components/schemas/Plain").Hop.Reason,
		"the root's definitions lie past the bound")
}

// TestBind_TakesNoDefinitionPastAReadTheMergeBoundStopped pins that the $defs
// rule reads on to a later answer only where an earlier read holds nothing,
// which one the merge bound stopped cannot say. Hidden's own definitions answer
// if an $id past the bound makes it a resource of its own, and Lacking's may
// hold one past it too; s's nearer ancestor, mid, and in the second document
// the root, may hold the definition past it. Each would otherwise read on to
// an answer a shallow merge shows to be wrong.
func TestBind_TakesNoDefinitionPastAReadTheMergeBoundStopped(t *testing.T) {
	t.Parallel()
	var chain strings.Builder
	chain.WriteString(head + "x-i0: &i0 {$id: 'https://x.test/i', $defs: {Y: {type: number}}}\n")
	for i := 1; i <= 70; i++ {
		fmt.Fprintf(&chain, "x-i%d: &i%d {<<: *i%d}\n", i, i, i-1)
	}
	table := bound(t, chain.String()+`$defs: {X: {type: string}}
components:
  schemas:
    Hidden: {<<: *i70, $ref: '#/$defs/X', $defs: {X: {type: integer}}}
    Lacking: {<<: *i70, $ref: '#/$defs/Y'}
    Near: {<<: *i3, $ref: '#/$defs/X', $defs: {X: {type: integer}}}
    Plain: {$ref: '#/$defs/X'}
    Outer: {$defs: {Y: {type: integer}}, properties: {mid: {<<: *i70, properties: {s: {$ref: '#/$defs/Y'}}}}}
    Shallow: {$defs: {Y: {type: integer}}, properties: {mid: {<<: *i3, properties: {s: {$ref: '#/$defs/Y'}}}}}
`, self)
	assert.Equal(t, reftable.MergeBound, entryAt(t, table, "/components/schemas/Hidden").Hop.Reason)
	assert.Equal(t, reftable.MergeBound, entryAt(t, table, "/components/schemas/Lacking").Hop.Reason)
	assert.Equal(t, reftable.MergeBound, entryAt(t, table, "/components/schemas/Outer/properties/mid/properties/s").Hop.Reason)
	for site, want := range map[jsontext.Pointer]jsontext.Pointer{
		"/components/schemas/Near":                                "/components/schemas/Near/$defs/X",
		"/components/schemas/Shallow/properties/mid/properties/s": "/components/schemas/Shallow/properties/mid/$defs/Y",
		"/components/schemas/Plain":                               "/$defs/X",
	} {
		assert.Equal(t, documentPointerAt(want), entryAt(t, table, site).Hop.Target, site)
	}

	rooted := bound(t, chain.String()+`<<: *i70
components:
  schemas:
    Holder: {$defs: {Y: {type: integer}}, properties: {s: {$ref: '#/$defs/Y'}}}
`, self)
	assert.Equal(t, reftable.MergeBound, entryAt(t, rooted, "/components/schemas/Holder/properties/s").Hop.Reason)
}

// TestBind_AnswersAlikeInEitherOrder pins that a table depends on what the
// document says, not the order it says it in: the same components, paths and
// mapping entries declared in reverse give the same entries, loops, landings
// and mapping answers.
func TestBind_AnswersAlikeInEitherOrder(t *testing.T) {
	t.Parallel()
	lines := []string{
		"    A: {$ref: '#/components/schemas/B'}\n",
		"    B: {$ref: '#/x-lib/C'}\n",
		"    L1: {$ref: '#/components/schemas/L2'}\n",
		"    L2: {$ref: '#/components/schemas/L3'}\n",
		"    L3: {$ref: '#/components/schemas/L1'}\n",
		"    R: {$ref: '#/components/schemas/L2'}\n",
		"    H: {$defs: {X: {}}, properties: {p: {$ref: '#/$defs/X'}}}\n",
		"    M: {$ref: '#/components/schemas/H/properties/p'}\n",
		"    P: {discriminator: {propertyName: k, mapping: {a: '#/x-lib/C', b: '#/components/schemas/M'}}}\n",
	}
	build := func(order []string) *reftable.ReferenceTargetTable {
		return bound(t, head+"components:\n  schemas:\n"+strings.Join(order, "")+
			"x-lib:\n  C: {properties: {d: {$ref: '#/components/schemas/A'}}}\n", self)
	}
	reversed := slices.Clone(lines)
	slices.Reverse(reversed)
	forward, backward := build(lines), build(reversed)
	assert.Equal(t, forward.SchemaRefs(), backward.SchemaRefs())
	assert.Equal(t, forward.Loops(), backward.Loops())
	assert.Equal(t, forward.RawSchemaTargets(), backward.RawSchemaTargets())
	disc := documentPointerAt("/components/schemas/P/discriminator")
	for _, v := range []string{"#/x-lib/C", "#/components/schemas/M"} {
		mapping, _ := forward.Mapping(disc, v)
		b, _ := backward.Mapping(disc, v)
		assert.Equal(t, mapping, b, v)
	}
}

// TestSpellings pins how each value of the table's types reads: a status, a
// role, and why each kind of hop lands on no schema.
func TestSpellings(t *testing.T) {
	t.Parallel()
	for status, want := range map[reftable.Status]string{0: "invalid", reftable.Resolved: "resolved", reftable.Unresolved: "unresolved",
		reftable.Cyclic: "cyclic", reftable.OverBudget: "over-budget", 5: "invalid"} {
		assert.Equal(t, want, status.String())
	}
	for role, want := range map[reftable.Role]string{reftable.NoRole: "none", reftable.Schema: "schema", reftable.Raw: "raw",
		reftable.Object: "object", 9: "none"} {
		assert.Equal(t, want, role.String())
	}
	assert.Equal(t, "it was not read within the budget", reftable.Hop{Reason: reftable.PendingExternalDocumentRead}.FailureReason(),
		"a read the pass was to make once its walks were done, which the budget cut")
	for text, hop := range map[string]reftable.Hop{
		"it names nothing in the document it points into": {Reason: reftable.NoTarget},
		"it names a position that holds no schema":        {Reason: reftable.NotSchema},
		"it names a position that holds no parameter":     {Reason: reftable.NotObject, Detail: "parameter"},
		"it names nothing in the schema resource u, whose root its pointer is read from": {
			Reason: reftable.NoResourceTarget, Detail: "u"},
		"two or more schemas of the resource it names declare that name as their $anchor, their $dynamicAnchor " +
			"or, in a draft before 2019-09, an identifier naming that fragment alone, so it names none of them": {
			Reason: reftable.DuplicateAnchor},
		"two or more schemas declare u as their identifier, so it names none of them":                                                                                      {Reason: reftable.DuplicateID, Detail: "u"},
		"no schema of the resource it names declares that name as its $anchor, its $dynamicAnchor or, in a draft before 2019-09, an identifier naming that fragment alone": {Reason: reftable.NoAnchor},
		"its fragment is no JSON pointer": {Reason: reftable.BadPointer},
		"no definition answers it: neither the document's root nor a schema of the model above it holds one " +
			"by that name": {Reason: reftable.NoDefinition},
		"the schema writing it defines that name, but a schema's own definitions answer a \"#/$defs/...\" " +
			"pointer only where an identifier makes it a resource of its own, and neither the document's root nor a " +
			"schema of the model above it holds one": {Reason: reftable.OwnDefinition},
		"raw YAML above it, such as an extension's value, defines that name, but raw YAML holds no schema of " +
			"the model whose definitions answer it, and neither the document's root nor a schema of the model " +
			"above it holds one": {Reason: reftable.RawDefinition},
		"it names another document, and external references are not read": {Reason: reftable.ExternalOff},
		"the document it names could not be read: gone":                   {Reason: reftable.Unreadable, Detail: "gone"},
		"its pointer passes through a reference that does not resolve":    {Reason: reftable.Unpassable},
		"it reads a key that may lie past a `<<` merge chain deeper than the 64 levels the compiler expands": {
			Reason: reftable.MergeBound},
		"it was not read within the budget": {Status: reftable.OverBudget},
		"it does not resolve":               {Reason: 200},
	} {
		assert.Equal(t, text, hop.FailureReason(), fmt.Sprint(hop.Reason))
	}
}

// TestBind_TablesNothingOnceTheContextIsDone pins the binding's context, asked
// with every step the budget charges: cancelled at any of them, the binding
// returns an empty table, in which no site, landing or document it reached is
// built and no budget is reported exhausted, since what stopped it is no budget
// crossed.
func TestBind_TablesNothingOnceTheContextIsDone(t *testing.T) {
	t.Parallel()
	whole := &ctxtest.Countdown{Context: t.Context(), Left: math.MaxInt}
	full := reftable.Build(whole, openapitest.YAMLDocument(t, budgetSpec), budgetConfig(budget.Unbounded()))
	require.NotEmpty(t, full.SchemaRefs())
	require.NotEmpty(t, full.RawSchemaTargets())

	for left := range whole.Calls {
		ctx := &ctxtest.Countdown{Context: t.Context(), Left: left}

		table := reftable.Build(ctx, openapitest.YAMLDocument(t, budgetSpec), budgetConfig(budget.Unbounded()))

		require.True(t, ctx.Refused(), "ask %d of %d refused", left+1, whole.Calls)
		assert.Empty(t, table.SchemaRefs(), "ask %d", left+1)
		assert.Empty(t, table.RawSchemaTargets(), "ask %d", left+1)
		assert.Zero(t, table.DocumentCount(), "ask %d", left+1)
		assert.False(t, table.Exhausted(), "ask %d: a stop is no budget crossed", left+1)
	}
}

// manyMappings writes a discriminator mapping n values, each to a schema whose
// $ref the binding follows, so a binding has many sites and mapping values to
// read.
func manyMappings(count int) string {
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n" +
		"    P: {discriminator: {propertyName: k, mapping: {")
	for i := range count {
		fmt.Fprintf(&b, "m%d: '#/components/schemas/S%d', ", i, i)
	}
	b.WriteString("}}}\n")
	for i := range count {
		fmt.Fprintf(&b, "    S%d: {$ref: '#/components/schemas/T%d'}\n    T%d: {type: object}\n", i, i, i)
	}
	return b.String()
}

// TestBind_DoesNextToNothingOnceItRefusesACancel cancels a binding at every
// ask of its context, over documents of n and 4n mapping values, and requires
// the most allocations it makes after the refusal not to grow with the
// document, as they do where a loop goes on through the sites or values it has
// left, or the table is built from what was reached.
//
// It runs alone, since the allocation counts are the process's.
func TestBind_DoesNextToNothingOnceItRefusesACancel(t *testing.T) {
	const size = 20
	small := mostAfterRefusal(t, manyMappings(size))
	large := mostAfterRefusal(t, manyMappings(4*size))

	assert.LessOrEqual(t, large, small+allocationNoise,
		"%d allocations after a refusal at %d mapping values, %d at %d", large, 4*size, small, size)
}

// allocationNoise is how many more allocations a binding of the larger
// document may make after a refusal for no growth of its own: twice the most
// measured over ten runs in each build the gate and the race job run.
const allocationNoise = 4

// mostAfterRefusal binds spec once for each ask of its context a whole binding
// makes, refused at that ask, and returns the most allocations a binding made
// after its refusal.
func mostAfterRefusal(t *testing.T, spec string) uint64 {
	t.Helper()
	costtest.UseOneProcessor(t)
	src := openapitest.YAMLDocument(t, spec)

	most, err := ctxtest.MostAllocatedAfterRefusal(t.Context(), func(ctx *ctxtest.Countdown) {
		reftable.Build(ctx, src, budgetConfig(budget.Unbounded()))
	})

	require.NoError(t, err)
	return most
}

// TestBind_AsksNoMoreOnceRefused cancels a binding at every ask of its context
// a whole binding makes, and requires it to ask nothing after the refusal: a
// refused context is not asked again, so no loop over the sites, the pending
// walks or the mapping values asks on for each it has left.
func TestBind_AsksNoMoreOnceRefused(t *testing.T) {
	t.Parallel()
	for name, spec := range map[string]string{"every kind of work": budgetSpec, "many mapping values": manyMappings(20)} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			whole := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
			reftable.Build(whole, openapitest.YAMLDocument(t, spec), budgetConfig(budget.Unbounded()))

			for left := range whole.Calls {
				ctx := &ctxtest.Countdown{Context: t.Context(), Left: left}

				reftable.Build(ctx, openapitest.YAMLDocument(t, spec), budgetConfig(budget.Unbounded()))

				require.Equal(t, left+1, ctx.Calls, "ask %d: asked on after the refusal", left+1)
			}
		})
	}
}

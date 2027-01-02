// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/ir"
)

// settledUnder lowers schemas, components of a 3.1 document, with the run's
// settlement reading at most limit declarations, and returns the document, what
// it reports and the declarations the settlement read.
func settledUnder(t *testing.T, schemas string, limit budget.Limit) (*ir.Document, []ir.Diagnostic, int) {
	t.Helper()
	lowerer, diags := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", schemas))
	membersOf(lowerer.Ctx).reads = budget.New(limit)
	lowerer.Diags.AppendAll(LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas()))
	doc := lowerer.Document(t)
	return doc, append(diags, lowerer.Diags.List()...), membersOf(lowerer.Ctx).reads.Spent()
}

// hierarchy is n models, each composing the one before it and, where wide, the
// first too, each redeclaring x, which the first declares an integer, as a
// number, and declaring a member of its own: a name no other model declares,
// or, where shared, one an unrelated model declares too.
func hierarchy(n int, wide, shared bool) string {
	var builder strings.Builder
	builder.WriteString("    A0: {type: object, properties: {x: {type: integer}}}\n")
	if shared {
		builder.WriteString("    U: {type: object, properties: {")
		for i := 1; i < n; i++ {
			fmt.Fprintf(&builder, "m%d: {type: string}, ", i)
		}
		builder.WriteString("}}\n")
	}
	for i := 1; i < n; i++ {
		entries := fmt.Sprintf("{$ref: '#/components/schemas/A%d'}", i-1)
		if wide {
			entries += ", {$ref: '#/components/schemas/A0'}"
		}
		fmt.Fprintf(&builder, "    A%d: {allOf: [%s, {type: object, properties: {x: {type: number}, m%d: {type: string}}}]}\n",
			i, entries, i)
	}
	return builder.String()
}

// TestMembers_ADeclarationASettledModelHoldsKeepsWhereItsTypeIsWritten pins
// what a table read through a model not settled yet says of a member a settled
// model declares: where that model's settlement left its type written, not
// the member's own place, and the member's own place for any other.
func TestMembers_ADeclarationASettledModelHoldsKeepsWhereItsTypeIsWritten(t *testing.T) {
	t.Parallel()
	settled := ir.Property{ID: "property/K/b", WireName: "b", Provenance: ir.Provenance{Pointer: "/K/allOf/0/properties/b"}}
	other := ir.Property{ID: "property/L/b", WireName: "b", Provenance: ir.Provenance{Pointer: "/L/properties/b"}}
	typeAt := []ir.Provenance{{Pointer: "/K/allOf/1/properties/b"}}
	held := ir.PropertyDecl{Owner: "type/K", Property: &settled}
	rec := &members{tables: map[ir.TypeID]merge.RedeclaredWireNameTable{"type/K": {"b": {PropertyDecl: held, TypeAt: typeAt}}}}

	assert.Equal(t, typeAt, rec.declared(held).TypeAt, "as its settlement left it")
	for name, propertyDecl := range map[string]ir.PropertyDecl{
		"a model with no table":              {Owner: "type/L", Property: &other},
		"another declaration under its name": {Owner: "type/K", Property: &other},
	} {
		assert.Equal(t, []ir.Provenance{other.Provenance}, rec.declared(propertyDecl).TypeAt, name)
	}
}

// TestMembers_ReadsGrowWithAHierarchysSizeNotItsDepthSquared pins what the
// settlement reads of a hierarchy, a chain and one whose every level composes
// the first model too: its tables hold only names more than one model
// declares, so the reads grow linearly with the levels, each folding the x it
// inherits, however deep the hierarchy nests.
func TestMembers_ReadsGrowWithAHierarchysSizeNotItsDepthSquared(t *testing.T) {
	t.Parallel()
	for _, wide := range []bool{false, true} {
		read := func(n int) int {
			doc, diags, reads := settledUnder(t, hierarchy(n, wide, false), budget.Unbounded())
			openapitest.RequireNoErrorDiags(t, diags)
			last, ok := doc.Types[ir.TypeID(fmt.Sprintf("type/openapi/components/schemas/A%d", n-1))].(*ir.Model)
			require.True(t, ok)
			assert.Equal(t, ir.TypeID("type/primitive/integer"), last.Properties[0].Type.Target, "wide %v: the base's integer", wide)
			return reads
		}
		a, b, c := read(100), read(200), read(400)
		costtest.AssertLinearScaling(t, [3]int{100, 200, 400}, [3]int{a, b, c}, fmt.Sprintf("wide %v reads", wide))
	}
}

// TestMembers_ReadsPastTheBudgetFoldTheirOwnDeclarationsAlone pins the bound
// on what the settlement reads: a hierarchy each level of which adds a name an
// unrelated model declares holds more at each level, so past the bound the
// models left fold their own declarations alone, reported once, at the first.
func TestMembers_ReadsPastTheBudgetFoldTheirOwnDeclarationsAlone(t *testing.T) {
	t.Parallel()
	doc, diags, _ := settledUnder(t, hierarchy(40, false, true), budget.AtMost(100))

	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.BudgetExceeded, ir.SeverityError), "%+v", diags)
	first, ok := doc.Types["type/openapi/components/schemas/A1"].(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/primitive/integer"), first.Properties[0].Type.Target, "settled before the bound")
	last, ok := doc.Types["type/openapi/components/schemas/A39"].(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/primitive/number"), last.Properties[0].Type.Target, "past it, its own")

	cut := 1
	for ; cut < 40; cut++ {
		model, isModel := doc.Types[ir.TypeID(fmt.Sprintf("type/openapi/components/schemas/A%d", cut))].(*ir.Model)
		require.True(t, isModel)
		if model.Properties[0].Type.Target == "type/primitive/number" {
			break
		}
	}
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.BudgetExceeded {
			assert.Equal(t, jsontext.Pointer(fmt.Sprintf("/components/schemas/A%d", cut)), diagnostic.Provenance.Pointer,
				"at the first model left with its own")
		}
	}
}

// TestMembers_ReadsAPartThroughItsAliasesAndNothingElse pins what a settlement
// reads of a part: a model's names more than one model declares, through any
// alias scalars, kept where the walks noted no model, and none for a type
// naming no model, an alias with no base among them, or a chain no model ends.
func TestMembers_ReadsAPartThroughItsAliasesAndNothingElse(t *testing.T) {
	t.Parallel()
	property := func(wire string) ir.Property {
		return ir.Property{ID: ir.PropertyID("property/" + wire), WireName: wire, Type: ir.TypeRef{Target: "type/primitive/string"}}
	}
	reg := ir.TypeRegistry{
		"type/M":     &ir.Model{ID: "type/M", Properties: []ir.Property{property("p"), property("q")}},
		"type/N":     &ir.Model{ID: "type/N", Properties: []ir.Property{property("p")}},
		"type/alias": &ir.Scalar{ID: "type/alias", Base: &ir.TypeRef{Target: "type/M"}},
		"type/loop":  &ir.Scalar{ID: "type/loop", Base: &ir.TypeRef{Target: "type/loop"}},
		"type/bare":  &ir.Scalar{ID: "type/bare"},
		"type/u":     &ir.Union{ID: "type/u"},
	}
	rec := &members{registry: reg, byID: map[ir.TypeID]modelFields{"type/N": {}}, settled: map[ir.TypeID]bool{},
		tables: map[ir.TypeID]merge.RedeclaredWireNameTable{}, shared: map[string]bool{"p": true}, reads: budget.New(budget.Unbounded()),
		aliases: ir.NewAliasChainIndex(reg.Lookup)}

	got := rec.tableOf("type/alias", "type/X")
	require.Len(t, got, 1, "q is declared once")
	assert.Equal(t, ir.TypeID("type/M"), got["p"].Owner)
	assert.Contains(t, rec.tables, ir.TypeID("type/M"), "a model the walks did not note is read once")
	assert.Len(t, rec.tableOf("type/N", "type/X"), 1)
	assert.NotContains(t, rec.tables, ir.TypeID("type/N"), "a noted model is read as it is until settled")
	for _, target := range []ir.TypeID{"type/loop", "type/bare", "type/u", "type/missing"} {
		assert.Nil(t, rec.tableOf(target, "type/X"), target)
	}
	assert.Empty(t, rec.cut, "no read was refused")
}

// TestMembers_ReadingAModelNotSettledChargesItsComposition pins what reading a
// model as it is costs: its flattening walks each type its composition
// reaches and each entry naming one, besides the declarations it reads, so
// the reads charge both. N composes M through an alias and M2 beside it: four
// types, three entries, one name read with its two overridden declarations,
// and the table's one entry.
func TestMembers_ReadingAModelNotSettledChargesItsComposition(t *testing.T) {
	t.Parallel()
	property := func(id string) ir.Property {
		return ir.Property{ID: ir.PropertyID(id), WireName: "p", Type: ir.TypeRef{Target: "type/primitive/string"}}
	}
	reg := ir.TypeRegistry{
		"type/N": &ir.Model{ID: "type/N", Base: &ir.TypeRef{Target: "type/alias"}, Mixins: []ir.TypeRef{{Target: "type/M2"}},
			Properties: []ir.Property{property("property/N")}},
		"type/alias": &ir.Scalar{ID: "type/alias", Base: &ir.TypeRef{Target: "type/M"}},
		"type/M":     &ir.Model{ID: "type/M", Properties: []ir.Property{property("property/M")}},
		"type/M2":    &ir.Model{ID: "type/M2", Properties: []ir.Property{property("property/M2")}},
	}
	rec := &members{registry: reg, byID: map[ir.TypeID]modelFields{"type/N": {}}, settled: map[ir.TypeID]bool{},
		tables: map[ir.TypeID]merge.RedeclaredWireNameTable{}, shared: map[string]bool{"p": true}, reads: budget.New(budget.Unbounded()),
		aliases: ir.NewAliasChainIndex(reg.Lookup)}

	require.Len(t, rec.tableOf("type/N", "type/X"), 1)
	assert.Equal(t, 4+3+3+1, rec.reads.Spent(), "types, entries, declarations and the table's entry")
}

// deepLeaf is Leaf, redeclaring the id Base declares through a chain of depth
// models above Base, and M, composing Leaf and Base again.
func deepLeaf(depth int) string {
	var builder strings.Builder
	builder.WriteString("    Base: {type: object, properties: {id: {type: integer, description: base}}}\n")
	below := "Base"
	for i := 1; i <= depth; i++ {
		fmt.Fprintf(&builder, "    L%d: {allOf: [{$ref: '#/components/schemas/%s'}]}\n", i, below)
		below = fmt.Sprintf("L%d", i)
	}
	fmt.Fprintf(&builder, "    Leaf: {allOf: [{$ref: '#/components/schemas/%s'}, "+
		"{type: object, properties: {id: {type: integer, description: leaf, minimum: 5}}}]}\n", below)
	builder.WriteString("    M: {allOf: [{$ref: '#/components/schemas/Leaf'}, {$ref: '#/components/schemas/Base'}]}\n")
	return builder.String()
}

// TestMembers_ABaseComposedBesideItsHierarchyBringsNothingAtAnyDepth pins a
// model composing a hierarchy and its base again: the base's declaration
// sits within the hierarchy however deep it nests, so the model declares
// nothing, reports nothing, and its flattening takes Leaf's declaration.
func TestMembers_ABaseComposedBesideItsHierarchyBringsNothingAtAnyDepth(t *testing.T) {
	t.Parallel()
	for _, depth := range []int{4, 200} {
		doc, diags, _ := settledUnder(t, deepLeaf(depth), budget.Unbounded())

		openapitest.RequireNoErrorDiags(t, diags)
		model, ok := doc.Types["type/openapi/components/schemas/M"].(*ir.Model)
		require.True(t, ok)
		assert.Empty(t, model.Properties, "at depth %d", depth)
		flat := ir.FlattenedProperties(doc.Types, "type/openapi/components/schemas/M")
		require.Len(t, flat.Properties, 1, "at depth %d", depth)
		assert.Equal(t, "leaf", flat.Properties[0].Property.Docs.Description, "at depth %d", depth)
		for _, diagnostic := range diags {
			assert.NotContains(t, string(diagnostic.Provenance.Pointer), "/components/schemas/M", "at depth %d", depth)
		}
	}
}

// TestMembers_ACutIsReportedAtTheModelReadingPastIt pins where the run's reads
// run out: reading the tables of the models a model composes spends them, so a
// run one read short is cut at the last model to settle, M, reading Base's
// table after Leaf's, and reports the cut there.
func TestMembers_ACutIsReportedAtTheModelReadingPastIt(t *testing.T) {
	t.Parallel()
	_, _, all := settledUnder(t, deepLeaf(200), budget.Unbounded())

	_, diags, _ := settledUnder(t, deepLeaf(200), budget.AtMost(all-1))

	assert.Equal(t, []jsontext.Pointer{"/components/schemas/M"}, openapitest.PointersOf(diags, diag.BudgetExceeded), "%+v", diags)
}

// twoDeepLeaves is deepLeaf twice over, for x over BaseX and y over BaseY, and M
// composing both hierarchies and both bases again.
func twoDeepLeaves(depth int) string {
	var builder strings.Builder
	for _, name := range []string{"X", "Y"} {
		fmt.Fprintf(&builder, "    Base%s: {type: object, properties: {%s: {type: integer}}}\n", name, strings.ToLower(name))
		below := "Base" + name
		for i := 1; i <= depth; i++ {
			fmt.Fprintf(&builder, "    L%s%d: {allOf: [{$ref: '#/components/schemas/%s'}]}\n", name, i, below)
			below = fmt.Sprintf("L%s%d", name, i)
		}
		fmt.Fprintf(&builder, "    Leaf%s: {allOf: [{$ref: '#/components/schemas/%s'}, "+
			"{type: object, properties: {%s: {type: integer, minimum: 5}}}]}\n", name, below, strings.ToLower(name))
	}
	builder.WriteString("    M: {allOf: [{$ref: '#/components/schemas/LeafX'}, {$ref: '#/components/schemas/BaseX'}, " +
		"{$ref: '#/components/schemas/LeafY'}, {$ref: '#/components/schemas/BaseY'}]}\n")
	return builder.String()
}

// TestMembers_ACutFallsAlikeInEveryRun pins the order a settlement reads its
// models' tables in: where the reads run out short of the end, the same model
// is cut, and the same names declared, in every run, so the document does not
// follow the order a map yields them in.
func TestMembers_ACutFallsAlikeInEveryRun(t *testing.T) {
	t.Parallel()
	_, _, all := settledUnder(t, twoDeepLeaves(100), budget.Unbounded())
	cut := func() ([]jsontext.Pointer, []string) {
		doc, diags, _ := settledUnder(t, twoDeepLeaves(100), budget.AtMost(all-60))
		model, ok := doc.Types["type/openapi/components/schemas/M"].(*ir.Model)
		require.True(t, ok)
		wires := make([]string, 0, len(model.Properties))
		for _, property := range model.Properties {
			wires = append(wires, property.WireName)
		}
		return openapitest.PointersOf(diags, diag.BudgetExceeded), wires
	}
	firstCut, firstWires := cut()
	require.Len(t, firstCut, 1, "the reads run out once")
	for range 30 {
		at, wires := cut()
		assert.Equal(t, firstCut, at)
		assert.Equal(t, firstWires, wires)
	}
}

// clique is n models each composing every other, each declaring x.
func clique(n int) string {
	var builder strings.Builder
	for i := range n {
		var entries []string
		for j := range n {
			if j != i {
				entries = append(entries, fmt.Sprintf("{$ref: '#/components/schemas/K%d'}", j))
			}
		}
		fmt.Fprintf(&builder, "    K%d: {allOf: [%s, {type: object, properties: {x: {type: integer}}}]}\n", i, strings.Join(entries, ", "))
	}
	return builder.String()
}

// TestMembers_ACycleReadsNoMemberAsItIs pins a cycle of compositions
// settled as one unit: no model of it reads another as it is, so a clique of
// 6 or 12 models, each composing every other, spends none of the run's reads,
// settles under a budget of none without a cut, and gives every model one x.
func TestMembers_ACycleReadsNoMemberAsItIs(t *testing.T) {
	t.Parallel()
	for _, n := range []int{6, 12} {
		doc, diags, reads := settledUnder(t, clique(n), budget.AtMost(0))

		openapitest.RequireNoErrorDiags(t, diags)
		assert.Zero(t, reads, "%d models", n)
		for i := range n {
			model, ok := doc.Types[ir.TypeID(fmt.Sprintf("type/openapi/components/schemas/K%d", i))].(*ir.Model)
			require.True(t, ok)
			require.Len(t, model.Properties, 1, "%d models: K%d", n, i)
			assert.Equal(t, "x", model.Properties[0].WireName)
		}
	}
}

// TestMembers_TheSettlementAsksItsContextBeforeEachModel pins where a cancel
// stops the settlement: it asks the run's context once before each model it
// settles, so a hierarchy twice as long asks that many more times, and once
// the context refuses no further model settles.
func TestMembers_TheSettlementAsksItsContextBeforeEachModel(t *testing.T) {
	t.Parallel()
	finish := func(models, left int) (asked, settledAtRefusal, settled int) {
		lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", hierarchy(models+1, false, false)))
		lowerer.Diags.AppendAll(LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas()))
		rec := membersOf(lowerer.Ctx)
		ctx := &ctxtest.Countdown{Context: t.Context(), Left: left}
		ctx.OnCancel = func() { settledAtRefusal = len(rec.settled) }
		lowerer.Types.Finish(ctx)
		return ctx.Calls, settledAtRefusal, len(rec.settled)
	}

	short, _, all := finish(20, math.MaxInt)
	long, _, _ := finish(40, math.MaxInt)
	require.Equal(t, 20, all, "every composing model settles")
	assert.Equal(t, 20, long-short, "one ask for each model more")

	_, atRefusal, settled := finish(20, short-10)
	assert.Equal(t, atRefusal, settled, "nothing settles once the context refuses")
	assert.Positive(t, settled)
	assert.Less(t, settled, all)
}

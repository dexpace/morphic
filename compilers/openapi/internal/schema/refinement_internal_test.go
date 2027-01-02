// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/ir"
)

// TestRecordFlattenedEntryKeeps_KeepsWhatItsFlattenedEntriesWrite pins the
// unread keywords a position's flattenedEntries write, added as pending keeps
// for the node in hand and reported once it settles, and nothing where no
// flattened entry speaks.
func TestRecordFlattenedEntryKeeps_KeepsWhatItsFlattenedEntriesWrite(t *testing.T) {
	t.Parallel()
	lowerer, schema, at := lowererDeclaringS(t)
	flattenedEntries := []annotation.FlattenedAllOfEntry{{Node: schema, At: at}}
	beside := StandaloneSchema(&oas3.Schema{})
	var none unmodeled.Collector
	assert.Empty(t, recordFlattenedEntryKeeps(lowerer.Ctx, &none, beside, at, nil), "no flattened entry keeps nothing")
	assert.True(t, none.Empty())
	var pendingKeeps unmodeled.Collector
	assert.Empty(t, recordFlattenedEntryKeeps(lowerer.Ctx, &pendingKeeps, beside, at, flattenedEntries), "its reports are its pending keeps'")
	var node ir.Unmodeled
	assert.NotEmpty(t, ResolveUnmodeled(lowerer.Ctx, &node, &pendingKeeps, at))
	assert.Contains(t, node, "openapi:readOnly", "the node in hand keeps what its flattened entry writes")
}

// componentSchema returns the schema the component name declares.
func componentSchema(t *testing.T, lowerer *Lowerer, name string) *oas3.Schema {
	t.Helper()
	jsonSchema, ok := lowerer.Doc.Components.Schemas.Get(name)
	require.True(t, ok, name)
	return jsonSchema.GetSchema()
}

// TestRefinementOf_ReadsASchemaOnce pins that a schema's decision is read once
// a run, however many of its readers ask and from wherever: its own type
// changes after the first read, which no lowering does, so only a remembered
// answer stays. Where it is read from only places its entries, so another
// pointer, and a reader asking with none, read the same answer, the entries
// at the pointer asked. The note beside the allOf makes it more than a use of
// its one $ref, which is the reference whatever its kinds.
func TestRefinementOf_ReadsASchemaOnce(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec(`    Port: {type: integer}
    T: {allOf: [{$ref: '#/components/schemas/Port'}], description: d}
`))
	const at = "/components/schemas/T"
	schemaObject := componentSchema(t, lowerer, "T")
	refinement, refined := refinementOf(lowerer.Ctx, StatedIn(lowerer, schemaObject), at)
	require.True(t, refined)
	require.NotNil(t, refinement.principal)
	require.Equal(t, jsontext.Pointer(at+"/allOf/0"), refinement.principal.pointer)

	StatedIn(lowerer, schemaObject).Kinds = &schemaast.Kinds{Types: []schemaast.JSONSchemaTypeName{schemaast.KindObject}}
	_, refined = refinementOf(lowerer.Ctx, StatedIn(lowerer, schemaObject), at)
	assert.True(t, refined, "the second ask reads what the first read")

	refinement, refined = refinementOf(lowerer.Ctx, StatedIn(lowerer, schemaObject), "/elsewhere")
	require.True(t, refined, "another pointer reads the same answer")
	require.NotNil(t, refinement.principal)
	assert.Equal(t, jsontext.Pointer("/elsewhere/allOf/0"), refinement.principal.pointer, "its entries sit at the pointer asked")
	assert.Same(t, refinement.principal, refinement.ref, "the principal is the $ref read through")
	_, refines := decisionRefines(decisionOf(lowerer.Ctx, StatedIn(lowerer, schemaObject)))
	assert.True(t, refines, "a reader with no pointer reads it too")
}

// TestAdmissionReader_ReadsAValueSetOnce pins that an enum is read once a run however
// many positions read it, which is what keeps positions times members from being
// the cost of a shared enum: a member changes after the first read, which no
// lowering does, so only a remembered set stays.
func TestAdmissionReader_ReadsAValueSetOnce(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec("    E: {type: string, enum: [a, b]}\n"))
	schemaObject := componentSchema(t, lowerer, "E")
	first := newAdmissionReader(lowerer.Ctx)
	require.Contains(t, first.written(StatedIn(lowerer, schemaObject), first.nullable).values, "string:a")

	schemaObject.GetEnum()[0].Value = "z"
	second := newAdmissionReader(lowerer.Ctx)
	read := second.written(StatedIn(lowerer, schemaObject), second.nullable)
	assert.Contains(t, read.values, "string:a", "the second read takes what the first remembered")
	assert.NotContains(t, read.values, "string:z")
}

// TestAllOfEntryFoldingOf_ReadsASchemaOnce pins that what folds is read once a
// run however many uses of a schema ask, which keeps a schema's uses times its
// entries from being the cost of a wide composition: its allOf goes after the
// first read, which no lowering does, so only a remembered answer stays.
func TestAllOfEntryFoldingOf_ReadsASchemaOnce(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec(`    Str: {type: string}
    T: {allOf: [{$ref: '#/components/schemas/Str'}, {description: d}]}
`))
	schemaObject := componentSchema(t, lowerer, "T")
	folds := func() []bool {
		foldings := allOfEntryFoldingOf(lowerer.Ctx, StatedIn(lowerer, schemaObject))
		out := make([]bool, len(foldings))
		for i, folding := range foldings {
			out[i] = folding.foldsIntoPosition
		}
		return out
	}
	require.Equal(t, []bool{false, true}, folds())

	schemaStatement := lowerer.Ctx.Statements().Read(StatedIn(lowerer, schemaObject))
	schemaStatement.AllOf, schemaStatement.Entries = nil, nil
	assert.Equal(t, []bool{false, true}, folds(), "the second ask reads what the first read")
}

// TestLendingEntries_LendsEachEntryOnce pins what a use of a wide composition
// reads: an entry repeating what s or an entry before it writes lends nothing
// more, so a use pays for each entry once, while one writing a new entry lends it,
// less what its conjuncts write otherwise.
func TestLendingEntries_LendsEachEntryOnce(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec(`    Obj: {type: object}
    T:
      description: d
      allOf:
        - {$ref: '#/components/schemas/Obj'}
        - {description: d}
        - {description: d, readOnly: true}
        - {readOnly: true}
        - {description: d}
`))
	got := lendingEntries(lowerer.Ctx, StatedIn(lowerer, componentSchema(t, lowerer, "T")))
	require.Len(t, got, 1, "only the entry first writing readOnly lends what T does not")
	assert.Equal(t, jsontext.Pointer("/allOf/2"), got[0].pointer)
	schemaObject := schemaast.ParsedAt(got[0].schema).GetSchema()
	require.NotNil(t, schemaObject.ReadOnly)
	assert.True(t, *schemaObject.ReadOnly)
	assert.Equal(t, "d", schemaObject.GetDescription())

	split, _ := LoweredFor(t, openapitest.ComponentSpec(`    Obj: {type: object}
    T: {allOf: [{$ref: '#/components/schemas/Obj'}, {title: a, description: d}, {title: b}, {description: d}]}
`))
	got = lendingEntries(split.Ctx, StatedIn(split, componentSchema(t, split, "T")))
	require.Len(t, got, 1, "an entry kept for disagreeing lends only what its conjuncts agree on, marked as lent")
	assert.Equal(t, jsontext.Pointer("/allOf/1"), got[0].pointer)
	assert.Empty(t, schemaast.Parsed(got[0].schema.Schema).GetTitle(), "the title its conjuncts disagree on is not lent")
	assert.Equal(t, "d", schemaast.Parsed(got[0].schema.Schema).GetDescription())
}

// TestAnnotationsAUseFallsBackTo_ReadsATargetOnce pins that what a schema lends
// is read once a run however many $refs name it, for the reason
// allOfEntryFoldingOf's answer is: its allOf goes after the first read, so
// only a remembered chain stays.
func TestAnnotationsAUseFallsBackTo_ReadsATargetOnce(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec(`    Str: {type: string}
    T: {allOf: [{$ref: '#/components/schemas/Str'}, {description: d}]}
`))
	jsonSchema, ok := lowerer.Doc.Components.Schemas.Get("T")
	require.True(t, ok)
	first := fallbackAnnotationsOf(lowerer.Ctx, lowerer.Ctx.Statements().Of(jsonSchema)).Referents
	require.Len(t, first, 4, "T, the entry that folds, the $ref and what it names")

	schemaStatement := lowerer.Ctx.Statements().Of(jsonSchema)
	schemaStatement.AllOf, schemaStatement.Entries = nil, nil
	assert.Equal(t, first, fallbackAnnotationsOf(lowerer.Ctx, lowerer.Ctx.Statements().Of(jsonSchema)).Referents, "the second ask reads what the first read")
}

// TestWrittenText_RendersASchemaOnce pins that a schema's text is rendered once a run
// however many positions restate it: the node changes after the first render, which
// no lowering does, so only remembered text stays.
func TestWrittenText_RendersASchemaOnce(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec("    T: {type: string}\n"))
	jsonSchema, ok := lowerer.Doc.Components.Schemas.Get("T")
	require.True(t, ok)
	text := writtenText(lowerer.Ctx, lowerer.Ctx.Statements().Of(jsonSchema))
	require.NotNil(t, text)

	*jsonSchema.GetCore().GetRootNode() = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "other"}
	assert.Equal(t, text, writtenText(lowerer.Ctx, lowerer.Ctx.Statements().Of(jsonSchema)), "the second ask reads what the first rendered")
}

// TestReadAllOfEntryFolding_RendersEachValueOnce pins what a first conjunct
// costs: every later conjunct compares with it, so rendering it for each
// comparison made a document's entries times its longest value the cost of one
// composition. It is not parallel, as the count is the process's, and takes the
// least of three counts, since anything else allocating only adds to one.
func TestReadAllOfEntryFolding_RendersEachValueOnce(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	cost := func(later int) uint64 {
		var src strings.Builder
		src.WriteString("    T:\n      allOf:\n        - {description: " + big + "}\n")
		for i := range later {
			fmt.Fprintf(&src, "        - {description: d%d}\n", i)
		}
		lowerer, _ := LoweredFor(t, openapitest.ComponentSpec(src.String()))
		schemaObject := componentSchema(t, lowerer, "T")
		var stats runtime.MemStats
		least := uint64(math.MaxUint64)
		for range 3 {
			runtime.ReadMemStats(&stats)
			before := stats.TotalAlloc
			read := readAllOfEntryFolding(lowerer.Ctx, StatedIn(lowerer, schemaObject))
			runtime.ReadMemStats(&stats)
			least = min(least, stats.TotalAlloc-before)
			require.Len(t, read, later+1)
		}
		return least
	}
	assert.Less(t, cost(256), 2*cost(64), "four times the entries, not four times the value")
}

// TestRead_AFlattenedEntryCostsItsOwnEntries pins what a site's
// flattenedEntryCount cost: each adds its own entries, where overlaying what
// came before on each made the cost of a composition its entries squared. It is
// not parallel, as the count is the process's, and takes the least of three
// counts for the same reason as TestReadAllOfEntryFolding_RendersEachValueOnce.
func TestRead_AFlattenedEntryCostsItsOwnEntries(t *testing.T) {
	const at = "/components/schemas/T"
	cost := func(flattenedEntryCount int) uint64 {
		var src strings.Builder
		src.WriteString("    O: {type: object}\n    T:\n      allOf:\n        - {$ref: '#/components/schemas/O'}\n")
		for i := range flattenedEntryCount {
			fmt.Fprintf(&src, "        - {x-k%d: 1}\n", i)
		}
		lowerer, _ := LoweredFor(t, openapitest.ComponentSpec(src.String()))
		schemaObject := componentSchema(t, lowerer, "T")
		site := PositionAnnotationSources{FlattenedAllOfEntries: positionFlattenedEntries(lowerer.Ctx, StatedIn(lowerer, schemaObject), at, ir.TypeRef{})}.Site(StatedIn(lowerer, schemaObject))
		require.Len(t, site.FlattenedAllOfEntries, flattenedEntryCount)
		var stats runtime.MemStats
		least := uint64(math.MaxUint64)
		for range 3 {
			runtime.ReadMemStats(&stats)
			before := stats.TotalAlloc
			_, _ = annotation.Read(site, at, lowerer.Ctx.Place())
			runtime.ReadMemStats(&stats)
			least = min(least, stats.TotalAlloc-before)
		}
		return least
	}
	one, two, four := cost(500), cost(1000), cost(2000)
	costtest.AssertLinearScaling(t, [3]int{500, 1000, 2000}, [3]uint64{one, two, four}, "flattened entry allocations")
}

// TestKindOfValue_NamesEachValuesKind pins each kind of value to the JSON kind an
// instance of it is, and what is no instance to none.
func TestKindOfValue_NamesEachValuesKind(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		v    ir.Value
		want kindSet
	}{
		{ir.Value{Kind: ir.ValueString}, kindString},
		{ir.Value{Kind: ir.ValueSymbol}, kindString},
		{ir.Value{Kind: ir.ValueBytes}, kindString},
		{ir.Value{Kind: ir.ValueBool}, kindBoolean},
		{ir.Value{Kind: ir.ValueNull}, kindNull},
		{ir.Value{Kind: ir.ValueList}, kindArray},
		{ir.Value{Kind: ir.ValueObject}, kindObject},
		{ir.Value{Kind: ir.ValueNumber, Number: "1.0"}, kindInteger},
		{ir.Value{Kind: ir.ValueNumber, Number: "1.5"}, kindFraction},
		// 1e2 is an integer and 1e-2 is not, to a JSON Schema validator's
		// `type: integer` (Python jsonschema, Draft 2020-12).
		{ir.Value{Kind: ir.ValueNumber, Number: "1e2"}, kindInteger},
		{ir.Value{Kind: ir.ValueNumber, Number: "1e-2"}, kindFraction},
		{ir.Value{Kind: ir.ValueReference}, 0},
		{ir.Value{Kind: ir.ValueConstructor}, 0},
		{ir.Value{Kind: ir.ValueInfinity}, 0},
		{ir.Value{Kind: ir.ValueNegativeInfinity}, 0},
		{ir.Value{Kind: ir.ValueNaN}, 0},
		{ir.Value{Kind: "no kind"}, 0},
	} {
		assert.Equal(t, testCase.want, kindOfValue(testCase.v), testCase.v.Kind)
	}
}

// TestAdmissionReader_AnEnumAndAConstAreTwoSets pins that one schema's two value sets are
// remembered apart: each is read and conjoined, so an instance is held to both.
func TestAdmissionReader_AnEnumAndAConstAreTwoSets(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", "    E: {type: string, enum: [a, b], const: a}\n"))
	admissionReader := newAdmissionReader(lowerer.Ctx)
	assert.Equal(t, map[string]kindSet{"string:a": kindString}, admissionReader.written(StatedIn(lowerer, componentSchema(t, lowerer, "E")), admissionReader.nullable).values)
}

// TestAdmissionReader_ANullableBesideARefIsReadInItsDialect pins a $ref's siblings:
// applied as 3.1 applies them and read as their document's dialect defines
// them, so a 3.0 `nullable` there adds null to the type beside it, and a 3.1
// one, which that dialect does not define, adds nothing.
func TestAdmissionReader_ANullableBesideARefIsReadInItsDialect(t *testing.T) {
	t.Parallel()
	for version, want := range map[string]kindSet{"3.0.3": kindString | kindNull, "3.1.0": kindString} {
		lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer(version, `    S: {type: string}
    T: {$ref: '#/components/schemas/S', type: string, nullable: true}
`))
		admissionReader := newAdmissionReader(lowerer.Ctx)
		assert.Equal(t, want, admissionReader.written(StatedIn(lowerer, componentSchema(t, lowerer, "T")), admissionReader.nullable).kinds, version)
	}
}

// TestAdmissionReader_ASchemaIsWithinItself pins the comparison every choice
// makes of a conjunct with itself, which needs no rendering: rendering costs
// the whole `items` subtree at each level, and a value that will not render
// shows it ran.
func TestAdmissionReader_ASchemaIsWithinItself(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec("    E: {type: array, items: {type: string, x-t: .nan}}\n"))
	admissionReader := newAdmissionReader(lowerer.Ctx)
	read := admissionReader.written(StatedIn(lowerer, componentSchema(t, lowerer, "E")), admissionReader.nullable)
	assert.True(t, admissionReader.within(read, read))
}

// TestAdmissionReader_ARememberedSetStillSpends pins why a remembered set costs its
// budget: a read's answer turns on what it spent, so a set a first reader
// read must cut a later one exactly as reading it would, or which position
// lowered first would decide what another lowers to.
func TestAdmissionReader_ARememberedSetStillSpends(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec("    E: {type: string, enum: [a, b]}\n"))
	schemaObject := componentSchema(t, lowerer, "E")
	first := newAdmissionReader(lowerer.Ctx)
	first.written(StatedIn(lowerer, schemaObject), first.nullable)
	require.False(t, first.incomplete())

	short := newAdmissionReader(lowerer.Ctx)
	short.members = budget.New(budget.AtMost(1))
	assert.Empty(t, short.written(StatedIn(lowerer, schemaObject), short.nullable).values, "a set past the budget is not read at all")
	assert.True(t, short.incomplete())
}

// TestAdmissionReader_AnUnreadableSetIsRememberedAsUnread pins that a set no
// reader could read is no conjunct of the reading: it cuts no read of it, the
// first or those after, which read the schema by what else it writes.
func TestAdmissionReader_AnUnreadableSetIsRememberedAsUnread(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec("    E: {type: string, enum: [a, b]}\n"))
	schemaObject := componentSchema(t, lowerer, "E")
	schemaObject.GetEnum()[0].Kind = 0
	for range 2 {
		admissionReader := newAdmissionReader(lowerer.Ctx)
		admissionReader.written(StatedIn(lowerer, schemaObject), admissionReader.nullable)
		assert.False(t, admissionReader.incomplete(), "the unreadable set cuts nothing")
	}
}

// TestChooseConjunctToLowerFrom_WalksOnlyTheSetItNarrows pins what choosing a
// narrowing costs: it looks each of the narrowing's members up in what it
// narrows, and no more. A set compared with itself, or a larger set searched
// for one a smaller lacks, walked the larger set, so each position narrowing a
// long enum paid for every member.
func TestChooseConjunctToLowerFrom_WalksOnlyTheSetItNarrows(t *testing.T) {
	t.Parallel()
	walked := func(members, narrowing int) int {
		var target, narrowed strings.Builder
		for i := range members {
			fmt.Fprintf(&target, "v%d, ", i)
		}
		for i := range narrowing {
			fmt.Fprintf(&narrowed, "v%d, ", i)
		}
		lowerer, _ := LoweredFor(t, openapitest.ComponentSpec("    En: {type: string, enum: ["+target.String()+"]}\n"+
			"    T: {allOf: [{$ref: '#/components/schemas/En'}, {enum: ["+narrowed.String()+"]}]}\n"))
		schemaObject := componentSchema(t, lowerer, "T")
		admissionReader := newAdmissionReader(lowerer.Ctx)
		total := 0
		admissionReader.walked = func(n int) { total += n }
		chooser := conjunctChooser{reader: &admissionReader}
		conjuncts, _ := chooser.conjuncts(StatedIn(lowerer, schemaObject), allOfEntries(lowerer.Ctx, StatedIn(lowerer, schemaObject), "").entries, false)
		principal := chooser.chooseConjunctToLowerFrom(conjuncts, []*conjunct{&conjuncts[1]})
		require.NotNil(t, principal.entry)
		require.Nil(t, schemaast.ParsedAt(principal.entry.schema).GetSchema().Ref, "the narrowing is chosen")
		return total
	}
	assert.Equal(t, 1, walked(1000, 1))
	assert.Equal(t, 1, walked(4000, 1), "a longer target walks no more")
	assert.Equal(t, 999, walked(1000, 999), "a narrowing walks its own members")
}

// TestChooseConjunctToLowerFrom_ComparesEachPairOnce pins what a choice of
// many conjuncts tying with each other costs: one comparison of each conjunct
// naming a kind with every conjunct (mostWithin), and breaking the tie at most
// one more per conjunct. Unions of one keyword and words admitting alike are
// the two ties that read every tied conjunct.
func TestChooseConjunctToLowerFrom_ComparesEachPairOnce(t *testing.T) {
	t.Parallel()
	for _, entry := range []string{
		"{type: string, oneOf: [{maxLength: %d}, {minLength: 1}]}",
		"{type: string, maxLength: %d}",
	} {
		for _, n := range []int{16, 32, 64} {
			entries := make([]string, n)
			for i := range n {
				entries[i] = fmt.Sprintf(entry, i+1)
			}
			lowerer, _ := LoweredFor(t, openapitest.ComponentSpec("    T: {allOf: ["+strings.Join(entries, ", ")+"]}\n"))
			schema := StatedIn(lowerer, componentSchema(t, lowerer, "T"))
			admissionReader := newAdmissionReader(lowerer.Ctx)
			chooser := conjunctChooser{reader: &admissionReader}
			conjuncts, _ := chooser.conjuncts(schema, allOfEntries(lowerer.Ctx, schema, "").entries, false)
			compared := 0
			admissionReader.compared = func() { compared++ }
			chooser.chooseConjunctToLowerFrom(conjuncts, nil)
			assert.LessOrEqual(t, compared, n*len(conjuncts)+2*n, "%s at %d", entry, n)
			assert.GreaterOrEqual(t, compared, n*len(conjuncts), "%s at %d: every pair is compared", entry, n)
		}
	}
}

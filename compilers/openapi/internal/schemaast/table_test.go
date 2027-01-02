// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemaast_test

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/dialect"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// atoms returns what st's schema and entries say, one line each: the target
// of each reference, and each key but allOf and $ref with the text of its
// value. Two spellings of one meaning say the same lines.
func atoms(st *schemaast.NormalizedSchema) []string {
	var out []string
	for _, schema := range append([]*schemaast.Schema{st.Schema}, entrySchemas(st)...) {
		if schema.Ref != nil {
			out = append(out, "ref "+string(schema.Ref.Entry.Hop.Target.Pointer))
		}
		for _, key := range schema.Keys {
			if key.Name != "allOf" && key.Name != "$ref" {
				out = append(out, key.Name+" "+key.Node.Value)
			}
		}
	}
	slices.Sort(out)
	return out
}

// TestFlatten_FiveSpellingsShareTheirAtoms reads the five spellings of two
// keywords said of a $ref use, beside it, beside an allOf of it, on an inline
// entry after it, on one before it, and one allOf deeper, and holds each to
// the same atoms: a statement differs between them only in where it places
// each, never in what they say.
func TestFlatten_FiveSpellingsShareTheirAtoms(t *testing.T) {
	t.Parallel()
	const said = "minLength: 3, description: x"
	table, loweringContext := tableOver(t, document("3.1.0",
		"T: {type: string}",
		"Beside: {$ref: '#/components/schemas/T', "+said+"}",
		"BesideAllOf: {allOf: [{$ref: '#/components/schemas/T'}], "+said+"}",
		"After: {allOf: [{$ref: '#/components/schemas/T'}, {"+said+"}]}",
		"Before: {allOf: [{"+said+"}, {$ref: '#/components/schemas/T'}]}",
		"Deeper: {allOf: [{allOf: [{$ref: '#/components/schemas/T'}], "+said+"}]}",
	), rulesAt(t, "3.1.0", ""))
	want := []string{"description x", "minLength 3", "ref /components/schemas/T"}
	for _, name := range []string{"Beside", "BesideAllOf", "After", "Before", "Deeper"} {
		assert.Equal(t, want, atoms(table.At(component(loweringContext, name))), name)
	}
}

// nest returns a schema writing n allOf lists one inside another, the
// innermost holding leaf.
func nest(count int, leaf string) string {
	return strings.Repeat("{allOf: [", count) + leaf + strings.Repeat("]}", count)
}

// listing renders each entry of st as its pointer and whether it is a wrapper
// or capped, and marks the reference of a split entry.
func listing(st *schemaast.NormalizedSchema) []string {
	out := make([]string, len(st.Entries))
	for i, allOfConjunct := range st.Entries {
		out[i] = fmt.Sprintf("%s wrapper=%v capped=%v", allOfConjunct.Rel, allOfConjunct.Wrapper, allOfConjunct.Capped)
		if allOfConjunct.Split {
			out[i] += " split"
		}
	}
	return out
}

// TestFlatten_ListsWhatWalkAllOfLists pins the flattened list to the
// lowering's (docs/compilers/openapi.md#allof-classification): each wrapper
// after its own entries, MaxFlattenDepth lists flattened and the entry one
// list deeper capped, a $ref entry writing an allOf beside it listed as its
// reference, the allOf's entries and then the rest as their wrapper, a
// boolean entry and one writing an empty allOf listed as they are.
func TestFlatten_ListsWhatWalkAllOfLists(t *testing.T) {
	t.Parallel()
	table, loweringContext := tableOver(t, document("3.1.0",
		"T: {type: string}",
		"Flat: "+nest(schemaast.MaxFlattenDepth+1, "{type: string}"),
		"Capped: "+nest(schemaast.MaxFlattenDepth+2, "{type: string}"),
		"Mixed: {allOf: [{$ref: '#/components/schemas/T', allOf: [{type: string}]}, true, {allOf: []}, "+
			"{allOf: [{minLength: 1}, {maxLength: 2}], description: w}]}",
	), rulesAt(t, "3.1.0", ""))
	deepest := func(count int) string { return strings.Repeat("/allOf/0", count) }

	var flat []string
	flat = append(flat, deepest(schemaast.MaxFlattenDepth+1)+" wrapper=false capped=false")
	for n := schemaast.MaxFlattenDepth; n >= 1; n-- {
		flat = append(flat, deepest(n)+" wrapper=true capped=false")
	}
	assert.Equal(t, flat, listing(table.At(component(loweringContext, "Flat"))), "every list up to the depth flattens")

	var capped []string
	capped = append(capped, deepest(schemaast.MaxFlattenDepth+1)+" wrapper=false capped=true")
	for n := schemaast.MaxFlattenDepth; n >= 1; n-- {
		capped = append(capped, deepest(n)+" wrapper=true capped=false")
	}
	assert.Equal(t, capped, listing(table.At(component(loweringContext, "Capped"))), "the entry one list deeper is capped")

	mixed := table.At(component(loweringContext, "Mixed"))
	assert.Equal(t, []string{
		"/allOf/0 wrapper=false capped=false split",
		"/allOf/0/allOf/0 wrapper=false capped=false",
		"/allOf/0 wrapper=true capped=false",
		"/allOf/1 wrapper=false capped=false",
		"/allOf/2 wrapper=false capped=false",
		"/allOf/3/allOf/0 wrapper=false capped=false",
		"/allOf/3/allOf/1 wrapper=false capped=false",
		"/allOf/3 wrapper=true capped=false",
	}, listing(mixed))
	require.Len(t, mixed.Entries, 8)
	assert.NotNil(t, mixed.Entries[0].Ref, "a $ref entry")
	assert.Equal(t, []string{"$ref"}, keyNames(mixed.Entries[0].Schema), "its reference alone")
	assert.Nil(t, mixed.Entries[2].Ref, "the rest of it, which writes no reference")
	assert.Equal(t, []string{"allOf"}, keyNames(mixed.Entries[2].Schema))
	assert.Equal(t, schemaast.FormTrue, mixed.Entries[3].Form, "a boolean entry")
	assert.Empty(t, table.At(component(loweringContext, "T")).Entries, "a schema writing no allOf lists none")
}

// hierarchy is n models, each composing the one before it and, where wide, the
// first too, each redeclaring x and declaring a member of its own.
func hierarchy(count int, wide bool) string {
	var b strings.Builder
	b.WriteString("    A0: {type: object, properties: {x: {type: integer}}}\n")
	for i := 1; i < count; i++ {
		entries := fmt.Sprintf("{$ref: '#/components/schemas/A%d'}", i-1)
		if wide {
			entries += ", {$ref: '#/components/schemas/A0'}"
		}
		fmt.Fprintf(&b, "    A%d: {allOf: [%s, {type: object, properties: {x: {type: number}, m%d: {type: string}}}]}\n",
			i, entries, i)
	}
	return b.String()
}

// clique is n models each composing every other, each declaring x.
func clique(count int) string {
	var b strings.Builder
	for i := range count {
		var entries []string
		for j := range count {
			if j != i {
				entries = append(entries, fmt.Sprintf("{$ref: '#/components/schemas/A%d'}", j))
			}
		}
		fmt.Fprintf(&b, "    A%d: {allOf: [%s, {type: object, properties: {x: {type: integer}}}]}\n", i, strings.Join(entries, ", "))
	}
	return b.String()
}

// readAll reads, of the n components A0 to An-1 of spec, each component, each
// entry as a position of its own, and each property of either, and returns
// the objects that read and a second asking of the same read.
func readAll(t *testing.T, spec string, count int) (first, again int) {
	t.Helper()
	table, loweringContext := tableOver(t, spec, rulesAt(t, "3.1.0", ""))
	ask := func() {
		for i := range count {
			st := table.At(component(loweringContext, fmt.Sprintf("A%d", i)))
			require.Equal(t, schemaast.FormObject, st.Form)
			for _, schema := range append([]*schemaast.Schema{st.Schema}, entrySchemas(st)...) {
				table.Read(schema)
				if schema.Object != nil {
					for _, subschema := range schema.Object.Properties {
						table.Subschema(subschema)
					}
				}
			}
		}
	}
	ask()
	first = schemaast.Reads(table)
	ask()
	return first, schemaast.Reads(table) - first
}

// entrySchemas returns the schema of each of st's entries.
func entrySchemas(st *schemaast.NormalizedSchema) []*schemaast.Schema {
	out := make([]*schemaast.Schema, len(st.Entries))
	for i, allOfConjunct := range st.Entries {
		out[i] = allOfConjunct.Schema
	}
	return out
}

// TestTable_ReadsEachObjectOnce pins the memo: a hierarchy, a wide one and a
// clique, at n, 2n and 4n models, read each schema object they write once,
// so the objects read are the document's own count, linear in its models for
// a hierarchy however deep it nests, and asking every position again reads
// none.
func TestTable_ReadsEachObjectOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		spec    func(int) string
		n       int
		objects func(int) int
	}{
		// A0 and its property, then each model, its entries and its two
		// properties.
		{"a hierarchy", func(count int) string { return hierarchy(count, false) }, 50, func(n int) int { return 2 + 5*(n-1) }},
		{"a wide hierarchy", func(count int) string { return hierarchy(count, true) }, 50, func(n int) int { return 2 + 6*(n-1) }},
		// Each model, its n-1 references, its inline entry and its property.
		{"a clique", clique, 6, func(count int) int { return count * (count + 2) }},
	} {
		for _, n := range []int{tc.n, 2 * tc.n, 4 * tc.n} {
			first, again := readAll(t, openapitest.ComponentSpecVer("3.1.0", tc.spec(n)), n)
			assert.Equal(t, tc.objects(n), first, "%s of %d: each object read once", tc.name, n)
			assert.Zero(t, again, "%s of %d: asking again reads nothing", tc.name, n)
		}
	}
}

// TestTable_AtFindsWhatOfReads pins that a statement is the parser's value's,
// not its node's: an alias placing one node at two positions is decoded once
// for each (docs/parser-library.md#alias-expansion), so each position has a
// statement at it, its keys in the rows of where it is and its entries
// relative to it.
func TestTable_AtFindsWhatOfReads(t *testing.T) {
	t.Parallel()
	loweringContext := servicectxtest.Context(t, document("3.1.0",
		"A: &shared {allOf: [{type: object}], additionalItems: false}",
		"B: *shared",
	), servicectx.Policy{}).Context
	draft07, own := rulesAt(t, "3.1.0", "http://json-schema.org/draft-07/schema#"), rulesAt(t, "3.1.0", "")
	rows := dialect.NewBuilder(own)
	rows.Root(component(loweringContext, "A"), nil, draft07)
	table := schemaast.NewSchemaCache(schemaast.Source{Bindings: loweringContext.Bindings(), Rules: rows.Build()})
	a, b := table.At(component(loweringContext, "A")), table.At(component(loweringContext, "B"))
	assert.NotSame(t, a, b)
	assert.Same(t, a.Node, b.Node, "one node")
	for _, tc := range []struct {
		name string
		st   *schemaast.NormalizedSchema
		slot specrules.Slot
	}{{"A", a, specrules.SlotArray}, {"B", b, specrules.SlotUnknown}} {
		assert.Equal(t, component(loweringContext, tc.name), tc.st.At, tc.name)
		key, _ := tc.st.Key("additionalItems")
		assert.Equal(t, tc.slot, key.Slot, "%s: read in the rows of where it is", tc.name)
		require.Len(t, tc.st.Entries, 1, tc.name)
		assert.Equal(t, jsontext.Pointer("/allOf/0"), tc.st.Entries[0].Rel, tc.name)
		at := component(loweringContext, tc.name)
		at.Pointer += "/allOf/0"
		assert.Equal(t, at, tc.st.Entries[0].At, tc.name)
		assert.Same(t, tc.st, table.Read(tc.st.Schema), "%s: read again, the same statement", tc.name)
	}
}

// TestReferenceTargets_IsTheBindingsTable pins that a table answers for the
// documents its bindings read with their own table, and a nil table, as a
// reader that read none, with none.
func TestReferenceTargets_IsTheBindingsTable(t *testing.T) {
	t.Parallel()
	loweringContext := servicectxtest.Context(t, document("3.1.0", "A: {type: object}"), servicectx.Policy{}).Context
	table := schemaast.NewSchemaCache(schemaast.Source{Bindings: loweringContext.Bindings(), Rules: everywhere(rulesAt(t, "3.1.0", ""))})
	require.NotNil(t, loweringContext.Bindings().Table())
	assert.Same(t, loweringContext.Bindings().Table(), table.ReferenceTargets())
	assert.Nil(t, (*schemaast.SchemaCache)(nil).ReferenceTargets())
}

// TestTable_ReadsABuiltStatementWithoutALookup pins that a schema keeps the
// statement Of built over it: once each of a schema and its three inline
// entries has been read, reading them again, a hundred times each, returns
// that statement and looks none up.
func TestTable_ReadsABuiltStatementWithoutALookup(t *testing.T) {
	t.Parallel()
	table, loweringContext := tableOver(t, document("3.1.0",
		`S: {allOf: [{type: object}, {required: [a]}, {properties: {a: {type: string}}}]}`,
	), rulesAt(t, "3.1.0", ""))
	schemaStatement := table.At(component(loweringContext, "S"))
	require.Len(t, schemaStatement.Entries, 3)
	built := make([]*schemaast.NormalizedSchema, 0, 1+len(schemaStatement.Entries))
	built = append(built, schemaStatement)
	for _, allOfConjunct := range schemaStatement.Entries {
		built = append(built, table.Read(allOfConjunct.Schema))
	}
	before := schemaast.Lookups(table)
	for range 100 {
		for _, st := range built {
			assert.Same(t, st, table.Read(st.Schema))
		}
	}
	assert.Equal(t, before, schemaast.Lookups(table), "no lookup once each is built")
	for i, allOfConjunct := range schemaStatement.Entries {
		assert.Same(t, built[i+1].Schema, allOfConjunct.Schema, "entry %d: the statement Read built is the entry's", i)
	}
}

// TestTable_ReadAnswersForASchemaItDidNotRead pins what Read answers for a
// schema the table asked did not read: one another table built a statement
// over keeps that statement, so the table asked reads nothing, and one no
// table read holds no value, so it reads as FormAbsent.
func TestTable_ReadAnswersForASchemaItDidNotRead(t *testing.T) {
	t.Parallel()
	first, loweringContext := tableOver(t, document("3.1.0", `S: {type: string}`), rulesAt(t, "3.1.0", ""))
	schemaStatement := first.At(component(loweringContext, "S"))
	require.Equal(t, schemaast.FormObject, schemaStatement.Form)

	second := schemaast.NewSchemaCache(schemaast.Source{Bindings: loweringContext.Bindings(), Rules: everywhere(rulesAt(t, "3.1.0", ""))})
	assert.Same(t, schemaStatement, second.Read(schemaStatement.Schema), "the statement the first table built")
	assert.Zero(t, schemaast.Reads(second), "the table asked reads nothing")

	unread := second.Read(&schemaast.Schema{Form: schemaast.FormObject})
	assert.Equal(t, schemaast.FormAbsent, unread.Form, "a schema no table read holds no value")
	assert.Same(t, second.Read(nil), unread)
}

// TestOf_AReferenceBesideOtherKeysIsItsFirstEntry pins how a statement holds a
// schema writing a reference and keys beside it: its schema is the rest, which
// writes no reference, and its first entry, at the schema's own pointer, the
// reference alone, whose statement lists nothing. A null beside the reference
// is no key it reads, and a reference alone is the schema, as written.
func TestOf_AReferenceBesideOtherKeysIsItsFirstEntry(t *testing.T) {
	t.Parallel()
	table, loweringContext := tableOver(t, document("3.1.0",
		"T: {type: string}",
		"Beside: {$ref: '#/components/schemas/T', minLength: 3, allOf: [{maxLength: 5}]}",
		"Null: {$ref: '#/components/schemas/T', description: null}",
		"Alone: {$ref: '#/components/schemas/T'}",
	), rulesAt(t, "3.1.0", ""))
	beside := table.At(component(loweringContext, "Beside"))
	assert.Nil(t, beside.Ref, "the rest writes no reference")
	assert.Equal(t, []string{"minLength", "allOf"}, keyNames(beside.Schema))
	assert.Equal(t, []string{" wrapper=false capped=false", "/allOf/0 wrapper=false capped=false"}, listing(beside))
	ref := beside.Entries[0].Schema
	assert.Same(t, ref, beside.PositionRef)
	require.NotNil(t, ref.Ref)
	assert.Equal(t, []string{"$ref"}, keyNames(ref))
	assert.Nil(t, ref.String, "the reference alone fills no slot")
	assert.Empty(t, table.Read(ref).Entries)
	assert.Same(t, beside, table.Read(beside.Schema), "the rest reads as the statement")
	for _, name := range []string{"Null", "Alone"} {
		st := table.At(component(loweringContext, name))
		assert.NotNil(t, st.Ref, name)
		assert.Empty(t, st.Entries, name)
	}
}

// TestOf_AReferenceMergedPastTheBoundConjoins pins a schema whose $ref is
// merged in past yamltree.MergeDepthLimit, a description written beside the
// merge: its keys list no $ref, and the statement reads the two as any
// reference and keys beside it, the reference its first entry.
func TestOf_AReferenceMergedPastTheBoundConjoins(t *testing.T) {
	t.Parallel()
	var chain strings.Builder
	chain.WriteString("x-c0: &c0 {$ref: '#/components/schemas/T'}\n")
	for i := 1; i <= 64; i++ {
		fmt.Fprintf(&chain, "x-c%d: &c%d {<<: *c%d}\n", i, i, i-1)
	}
	spec := strings.Replace(document("3.1.0", "T: {type: string}", "S: {<<: *c64, description: d}"),
		"paths: {}\n", "paths: {}\n"+chain.String(), 1)
	table, loweringContext := tableOver(t, spec, rulesAt(t, "3.1.0", ""))
	st := table.At(component(loweringContext, "S"))
	require.True(t, st.Truncated)
	assert.Nil(t, st.Ref, "the statement's schema is the rest")
	require.NotNil(t, st.PositionRef)
	assert.Equal(t, "#/components/schemas/T", st.PositionRef.Ref.Text)
	require.Len(t, st.Entries, 1)
	assert.Same(t, st.PositionRef, st.Entries[0].Schema)
}

// TestOf_AnEntryWhoseReferenceEndsNowhereConjoins pins that an allOf entry
// writing a $ref the bindings read as naming nothing beside other keys is the
// conjunction of the two, as the same spelling written as a component is: the
// reference admits every kind and cuts nothing, so it is no entry read whole
// but two conjuncts at the entry, the reference and the keys beside it.
func TestOf_AnEntryWhoseReferenceEndsNowhereConjoins(t *testing.T) {
	t.Parallel()
	spec := document("3.1.0", "S: {allOf: [{$ref: '#/components/schemas/Ghost', description: d}]}",
		"G: {$ref: '#/components/schemas/Ghost', description: d}")
	table, loweringContext := tableOver(t, spec, rulesAt(t, "3.1.0", ""))
	st := table.At(component(loweringContext, "S"))
	require.Len(t, st.Entries, 2, "the reference and the keys beside it")
	written := make([][]string, 0, len(st.Entries))
	for _, entry := range st.Entries {
		require.NotNil(t, entry.Schema)
		written = append(written, keyNames(entry.Schema))
	}
	assert.ElementsMatch(t, [][]string{{"$ref"}, {"description"}}, written)
	schemaStatement := table.At(component(loweringContext, "G"))
	assert.Nil(t, schemaStatement.Ref)
	assert.NotNil(t, schemaStatement.PositionRef, "a component conjoins")
}

// TestOf_ASchemaUnderAPropertyNamedAllOfIsNoEntry pins that a failed $ref
// written beside other keys at the items of a property named allOf conjoins
// as at any position: only an allOf's indexed entry is read whole.
func TestOf_ASchemaUnderAPropertyNamedAllOfIsNoEntry(t *testing.T) {
	t.Parallel()
	table, loweringContext := tableOver(t, document("3.1.0",
		"H: {type: object, properties: {allOf: {type: array, items: {$ref: '#/components/schemas/Ghost', description: d}}}}"),
		rulesAt(t, "3.1.0", ""))
	st := table.At(loweringContext.DocPointer("/components/schemas/H/properties/allOf/items"))
	assert.Nil(t, st.Ref)
	assert.NotNil(t, st.PositionRef, "the items conjoins, as under any other property")
}

// TestWithout_ReadsTheSchemaLessTheKeysNamed pins a schema read less some of
// its keys: a copy holding the rest, in the order written, its slots read as
// the parser reads it less those keywords, its extensions less those named,
// its node a mapping of the rest, and a statement of its own listing no
// entry, built once; a schema naming none of its keys is itself.
func TestWithout_ReadsTheSchemaLessTheKeysNamed(t *testing.T) {
	t.Parallel()
	table, loweringContext := tableOver(t, document("3.1.0", "A: {type: string, minLength: 2, description: d, title: t, x-a: 1}"),
		rulesAt(t, "3.1.0", ""))
	schema := table.At(component(loweringContext, "A")).Schema
	require.NotNil(t, schema)
	assert.Same(t, schema, table.Without(schema, []string{"format"}), "a schema writing none of the keys is itself")

	named := []string{"x-a", "description"}
	less := table.Without(schema, named)
	assert.Same(t, less, table.Without(schema, []string{"description", "x-a"}), "built once")
	assert.Equal(t, []string{"type", "minLength", "title"}, keyNames(less))
	assert.Empty(t, schemaast.Parsed(less).GetDescription(), "the parser's value less the keyword")
	assert.Equal(t, "t", schemaast.Parsed(less).GetTitle())
	assert.Equal(t, "d", schemaast.Parsed(schema).GetDescription(), "the schema itself is unchanged")
	assert.Empty(t, less.Extensions)
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindString}, less.Types())
	assert.Len(t, less.Node.Content, 6, "a mapping of the three keys left")
	st := table.Read(less)
	assert.Same(t, less, st.Schema, "its statement is its own")
	assert.Empty(t, st.Entries)
}

// TestConjoined_IsTheAllOfOfTheBodyAndOneBranch holds the conjunction of a
// position with one branch of its union to the allOf of the two: the
// position's keys but those dropped, its $ref beside them, its entries but the
// keywords writing the union, a $ref or an allOf written with them staying,
// and the branch's, flattened as an entry, at the Rels where each is written.
// It is built once.
func TestConjoined_IsTheAllOfOfTheBodyAndOneBranch(t *testing.T) {
	t.Parallel()
	table, loweringContext := tableOver(t, document("3.1.0",
		"B: {type: string}",
		"U: {type: string, format: uuid}",
		"Flat: {$ref: '#/components/schemas/B', maxLength: 5, description: d, oneOf: [{format: uuid}, {$ref: '#/components/schemas/U', minLength: 1}]}",
		"Entry: {allOf: [{$ref: '#/components/schemas/B'}, {oneOf: [{format: uuid}], allOf: [{minLength: 1}]}, {maxLength: 5}]}",
		"Noted: {allOf: [{$ref: '#/components/schemas/B', maxLength: 5, description: e}, {minLength: 1, title: t}], oneOf: [{format: uuid}]}",
		"OneEntry: {allOf: [{$ref: '#/components/schemas/B', oneOf: [{format: uuid}]}]}",
	), rulesAt(t, "3.1.0", ""))
	flat := table.At(component(loweringContext, "Flat"))
	branches := flat.ChoiceKeywords().OneOf
	require.Len(t, branches, 2)
	conjoined := table.Conjoined(flat.Schema, []string{"description", "oneOf"}, "", table.Subschema(branches[1]), "/oneOf/1")
	assert.Same(t, conjoined, table.Conjoined(flat.Schema, []string{"description", "oneOf"}, "", table.Subschema(branches[1]), "/oneOf/1"), "built once")
	assert.Equal(t, []string{"maxLength"}, keyNames(conjoined.Schema))
	assert.Same(t, flat.PositionRef, conjoined.PositionRef)
	assert.Len(t, conjoined.AllOf, 1)
	assert.Equal(t, []jsontext.Pointer{"", "/oneOf/1", "/oneOf/1"}, entryRels(conjoined), "the $ref, then the branch's $ref and what it writes beside it")
	assert.Same(t, conjoined, table.Read(conjoined.Schema), "its statement is its own")

	entry := table.At(component(loweringContext, "Entry"))
	holder := slices.IndexFunc(entry.Entries, func(conjunct schemaast.AllOfConjunct) bool { return conjunct.Rel == "/allOf/1" })
	require.GreaterOrEqual(t, holder, 0)
	union := table.Read(entry.Entries[holder].Schema)
	conjoined = table.Conjoined(entry.Schema, nil, "/allOf/1", table.Subschema(union.ChoiceKeywords().OneOf[0]), "/allOf/1/oneOf/0")
	assert.Equal(t, []jsontext.Pointer{"/allOf/0", "/allOf/1/allOf/0", "/allOf/2", "/allOf/1/oneOf/0"}, entryRels(conjoined),
		"the keywords writing the union are left out, its own entries kept")
	assert.Len(t, conjoined.AllOf, 4, "the entry writing an allOf beside the union stays")

	oneEntry := table.At(component(loweringContext, "OneEntry"))
	beside := oneEntry.Entries[len(oneEntry.Entries)-1]
	require.Nil(t, beside.Ref)
	conjoined = table.Conjoined(oneEntry.Schema, []string{"oneOf"}, "/allOf/0", table.Subschema(table.Read(beside.Schema).ChoiceKeywords().OneOf[0]), "/allOf/0/oneOf/0")
	assert.Equal(t, []jsontext.Pointer{"/allOf/0", "/allOf/0/oneOf/0"}, entryRels(conjoined), "the $ref written beside the union stays")
	assert.NotNil(t, conjoined.Entries[0].Ref)
	assert.Len(t, conjoined.AllOf, 2, "the entry writing the $ref beside the union stays")

	noted := table.At(component(loweringContext, "Noted"))
	conjoined = table.Conjoined(noted.Schema, []string{"oneOf", "description", "title"}, "", table.Subschema(noted.ChoiceKeywords().OneOf[0]), "/oneOf/0")
	require.Len(t, conjoined.Entries, 4)
	assert.NotNil(t, conjoined.Entries[0].Ref, "a reference is read whole")
	assert.Equal(t, []string{"maxLength"}, keyNames(conjoined.Entries[1].Schema), "the keys beside it less those dropped")
	assert.Same(t, noted.Entries[1].EntrySiblingRef, conjoined.Entries[1].EntrySiblingRef, "still beside the reference")
	assert.Same(t, conjoined.Entries[1].Schema, table.Read(conjoined.Entries[1].Schema).Schema, "with a statement of its own")
	assert.Equal(t, []string{"minLength"}, keyNames(conjoined.Entries[2].Schema))
}

// entryRels lists the Rel of each entry st lists.
func entryRels(st *schemaast.NormalizedSchema) []jsontext.Pointer {
	out := make([]jsontext.Pointer, 0, len(st.Entries))
	for _, entry := range st.Entries {
		out = append(out, entry.Rel)
	}
	return out
}

// TestExpansion_IsAReferenceLandingWhereTheExpansionDoes pins the reference an
// expanded dynamic reference makes: a schema object writing its keyword alone,
// bound to the target as a $ref landing there is, listing no entry, and built
// once for the schema writing it.
func TestExpansion_IsAReferenceLandingWhereTheExpansionDoes(t *testing.T) {
	t.Parallel()
	table, loweringContext := tableOver(t, document("3.1.0",
		"T: {$dynamicAnchor: t, type: object}",
		"D: {$dynamicRef: '#t', description: d}",
	), rulesAt(t, "3.1.0", ""))
	dynamic := table.At(component(loweringContext, "D"))
	target := component(loweringContext, "T")
	value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "#t"}
	expansion := table.Expansion(dynamic.Schema, "$dynamicRef", value, target)
	require.NotNil(t, expansion.Ref)
	assert.True(t, expansion.Ref.Bound)
	assert.Equal(t, target, expansion.Ref.Entry.Hop.Target)
	assert.True(t, expansion.Ref.Entry.HasReadableTarget(), "it lands as a resolved $ref does")
	assert.Equal(t, []string{"$dynamicRef"}, keyNames(expansion.Schema))
	assert.Empty(t, expansion.Entries)
	assert.Same(t, expansion, table.Expansion(dynamic.Schema, "$dynamicRef", value, target), "built once")
}

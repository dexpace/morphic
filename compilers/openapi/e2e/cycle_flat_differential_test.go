// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// foldOutcome is what one fold of id's declarations settles, spelled so a
// cycle's and a model's fold compare: the member's type, the keys it keeps
// verbatim, and each report at a declaration, by where it sits.
type foldOutcome struct {
	Type    ir.TypeRef
	Kept    []string
	Reports map[string]string
}

// mintedID matches a node a fold mints, which a cycle and a model key apart.
var mintedID = regexp.MustCompile(`type/composed/[^\s;,()"]*`)

// holdingModels matches the models a report said once names after the field
// it opens with, which a cycle's members and one model name apart.
var holdingModels = regexp.MustCompile(`^(field "[^"]*") of .*?(: )`)

// cycleDeclarationNames is the name of each of n ring members, written in that
// order.
func cycleDeclarationNames(n int) []string {
	names := make([]string, n)
	for i := range n {
		names[i] = string(rune('A' + i))
	}
	return names
}

// asFlatDeclaration rewrites text, which names the declaration a ring member
// writes at /components/schemas/<name>/properties/id, as naming the one M's
// allOf entry at the member's place writes, and names every node a fold mints
// alike.
func asFlatDeclaration(text string, names []string) string {
	for i, name := range names {
		text = strings.ReplaceAll(text, "/components/schemas/"+name+"/properties/id",
			fmt.Sprintf("/components/schemas/M/allOf/%d/properties/id", i))
	}
	return mintedID.ReplaceAllString(text, "type/composed/*")
}

// outcomeOf reads the outcome of model's fold of id from doc and diags, each
// place and name spelled by spell, the models a report names left out.
func outcomeOf(t *testing.T, doc *ir.Document, diags []ir.Diagnostic, model string, spell func(string) string) foldOutcome {
	t.Helper()
	declares, isModel := typeByName(doc, model).(*ir.Model)
	require.True(t, isModel, "%s is a model", model)
	property, ok := propertyByWire(declares, "id")
	require.True(t, ok, "%s declares id", model)
	outcome := foldOutcome{Type: property.Type, Reports: map[string]string{}}
	outcome.Type.Target = ir.TypeID(spell(string(outcome.Type.Target)))
	for _, key := range slices.Sorted(maps.Keys(property.Unmodeled)) {
		outcome.Kept = append(outcome.Kept, spell(key))
	}
	for _, diagnostic := range diags {
		at := spell(string(diagnostic.Provenance.Pointer))
		if !strings.HasPrefix(at, "/components/schemas/M/allOf/") {
			continue
		}
		message := holdingModels.ReplaceAllString(diagnostic.Message, "$1$2")
		assert.NotContains(t, outcome.Reports, at, "one report at %s", at)
		outcome.Reports[at] = diagnostic.Code + ": " + spell(message)
	}
	return outcome
}

// assertCycleFoldsFlat holds a ring of declarations, each a schema id is
// redeclared as and written in the order given, to M composing an allOf entry
// for each in that order: in every order the ring is written in, each member
// settles as M's one flat fold does.
func assertCycleFoldsFlat(t *testing.T, declarations []string) {
	t.Helper()
	names := cycleDeclarationNames(len(declarations))
	var flat strings.Builder
	flat.WriteString("    M:\n      allOf:\n")
	byName := make(map[string]string, len(names))
	for i, name := range names {
		flat.WriteString("        - {properties: {id: " + declarations[i] + "}}\n")
		byName[name] = declarations[i]
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", flat.String()))
	want := outcomeOf(t, doc, diags, "M", func(text string) string { return mintedID.ReplaceAllString(text, "type/composed/*") })
	schemas := ringOf(byName)
	for _, order := range everyOrder(len(schemas)) {
		var written strings.Builder
		for _, at := range order {
			written.WriteString(schemas[at])
		}
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
		for _, name := range names {
			got := outcomeOf(t, doc, diags, name, func(text string) string { return asFlatDeclaration(text, names) })
			assert.Equal(t, want, got, "%q written %v: %s", declarations, order, name)
		}
	}
}

// TestCompile_ACycleFoldsAsAFlatFoldOfItsDeclarations holds a cycle whose
// declarations of a member fit one fold to the flat fold of the same
// declarations a model's allOf writes: the member's type, what it keeps
// verbatim and each report, in every order the cycle is written in. The rings
// are written by hand, where a later declaration beats what an earlier one
// beat, where the field meets a declaration a later one beat, and where a
// member restates the declaration of the member it composes, and every set of
// three, and of four, the pools below hold, and every three of one pool
// repeating one.
func TestCompile_ACycleFoldsAsAFlatFoldOfItsDeclarations(t *testing.T) {
	t.Parallel()
	rings := [][]string{
		{"{type: string}", "{type: integer}", "{type: boolean}", "{type: number}"},
		{"{type: integer}", "{type: number}", "{type: string}"},
		{"{type: object, properties: {a: {type: string}}}", "{type: string}", "{type: object, properties: {c: {type: string}}}"},
		{"{type: string, pattern: '^a'}", "{type: string, pattern: '^b'}", "{type: string, pattern: '^c'}"},
		{"{type: string, description: a}", "{type: string, description: b}", "{type: string, description: c}"},
		{"{type: integer}", "{type: string, enum: [b, c]}", "{type: string, enum: [c, d]}"},
		{"{type: integer}", "{type: integer}", "{type: string}"},
		{"{type: integer}", "{type: string}", "{type: integer}", "{type: string}"},
		{"{type: string}", "{type: integer}", "{type: integer}", "{type: integer}"},
	}
	threes := []string{
		"{type: string}", "{type: integer}", "{type: number}", "{type: boolean}", "{type: string, maxLength: 3}",
		"{type: string, pattern: '^a'}", "{type: string, enum: [a, b]}", "{type: object, properties: {a: {type: string}}}",
	}
	fours := []string{"{type: string}", "{type: integer}", "{type: number}", "{type: boolean}", "{type: string, minLength: 2}", "{type: integer, maximum: 5}"}
	sets := slices.Concat(rings, subsetsOf(threes, 3), subsetsOf(fours, 4), repeatingOne(threes[:5], 3))
	for _, declarations := range sets {
		t.Run(strings.Join(declarations, " "), func(t *testing.T) {
			t.Parallel()
			assertCycleFoldsFlat(t, declarations)
		})
	}
}

// subsetsOf returns every subset of pool of size items, each in pool's order.
func subsetsOf(pool []string, size int) [][]string {
	if size == 0 {
		return [][]string{{}}
	}
	var out [][]string
	for i := range len(pool) - size + 1 {
		for _, rest := range subsetsOf(pool[i+1:], size-1) {
			out = append(out, slices.Concat([]string{pool[i]}, rest))
		}
	}
	return out
}

// repeatingOne returns every multiset of size items of pool holding one item
// more than once, each in pool's order.
func repeatingOne(pool []string, size int) [][]string {
	var out [][]string
	for _, multiset := range multisetsOf(pool, size) {
		if len(slices.Compact(slices.Clone(multiset))) < size {
			out = append(out, multiset)
		}
	}
	return out
}

// multisetsOf returns every multiset of size items of pool, each in pool's
// order.
func multisetsOf(pool []string, size int) [][]string {
	if size == 0 {
		return [][]string{{}}
	}
	var out [][]string
	for i := range pool {
		for _, rest := range multisetsOf(pool[i:], size-1) {
			out = append(out, slices.Concat([]string{pool[i]}, rest))
		}
	}
	return out
}

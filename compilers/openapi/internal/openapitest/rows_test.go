// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapitest_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
)

// subRecorder is a recorder that runs its subtests at once and keeps each by
// name, so a test reads what each row said.
type subRecorder struct {
	recorder
	children map[string]*subRecorder
	order    []string
}

func (r *subRecorder) Run(name string, body func(*subRecorder)) bool {
	if r.children == nil {
		r.children = map[string]*subRecorder{}
	}
	child := &subRecorder{}
	r.children[name] = child
	r.order = append(r.order, name)
	body(child)
	return !child.failed()
}

// reading is a placeholder for what a position reads as.
type reading struct {
	Kind  string
	Notes map[string]int
}

// readingsOf holds one reading for each of spellings in both orders of the
// components, at the component and the property, all alike unless a test
// changes one.
func readingsOf(row string, spellings ...string) openapitest.Readings[reading] {
	out := openapitest.Readings[reading]{}
	for _, reversed := range []bool{false, true} {
		out[reversed] = map[string]map[string]map[string]reading{row: {}}
		for _, spelling := range spellings {
			out[reversed][row][spelling] = map[string]reading{
				"component": {Kind: "union"},
				"property":  {Kind: "union"},
			}
		}
	}
	return out
}

// TestRequireRowsAlike_PassesRowsThatReadAlike holds rows whose spellings read
// alike to draw nothing, each row in a subtest of its own named for it.
func TestRequireRowsAlike_PassesRowsThatReadAlike(t *testing.T) {
	t.Parallel()
	rec := &subRecorder{}
	rows := []openapitest.Row{{Name: "One", Spellings: map[string]string{"Flat": "{}", "Entry": "{}"}}}
	openapitest.RequireRowsAlike(rec, readingsOf("One", "Flat", "Entry"), rows, "Flat")
	assert.False(t, rec.failed())
	assert.Equal(t, []string{"One"}, rec.order)
	assert.False(t, rec.children["One"].failed())
}

// TestRequireRowsAlike_ReportsAMisreadSpellingBounded holds a spelling that reads
// unlike the first, in every position and order, to a report naming where, with
// the first difference only and a count of the rest, and the row beside it to
// pass.
func TestRequireRowsAlike_ReportsAMisreadSpellingBounded(t *testing.T) {
	t.Parallel()
	readings := readingsOf("Bad", "Flat", "Entry")
	long := map[string]int{}
	for i := range 200 {
		long[fmt.Sprintf("note %d", i)] = i
	}
	for _, reversed := range []bool{false, true} {
		for _, position := range []string{"component", "property"} {
			readings[reversed]["Bad"]["Entry"][position] = reading{Kind: "scalar", Notes: long}
		}
	}
	for row, spellings := range map[string][]string{"Good": {"Flat", "Entry"}} {
		for reversed, byRow := range readingsOf(row, spellings...) {
			readings[reversed][row] = byRow[row]
		}
	}
	rows := []openapitest.Row{
		{Name: "Bad", Spellings: map[string]string{"Flat": "{}", "Entry": "{}"}},
		{Name: "Good", Spellings: map[string]string{"Flat": "{}", "Entry": "{}"}},
	}
	rec := &subRecorder{}
	openapitest.RequireRowsAlike(rec, readings, rows, "Flat")
	assert.True(t, rec.children["Bad"].failed())
	assert.False(t, rec.children["Good"].failed(), "a row that reads alike passes beside one that does not")
	require.Len(t, rec.children["Bad"].errorf, 1)
	report := rec.children["Bad"].errorf[0]
	assert.Contains(t, report, "Bad: Entry differs from Flat in 4 cells")
	assert.Contains(t, report, "the component, components reversed false")
	assert.Contains(t, report, "first difference (-Flat +Entry)")
	assert.NotContains(t, report, "spellings read unlike")
	assert.Less(t, len(strings.Split(report, "\n")), 40, "a report is a screen, however much differs")
}

// TestRequireRowsAlike_NamesFewCellsAndCountsTheRest holds a report of many
// differing cells to name the first few and count the rest.
func TestRequireRowsAlike_NamesFewCellsAndCountsTheRest(t *testing.T) {
	t.Parallel()
	positions := []string{"a", "b", "c", "d", "e", "f"}
	readings := openapitest.Readings[reading]{}
	for _, reversed := range []bool{false, true} {
		readings[reversed] = map[string]map[string]map[string]reading{"Row": {"Flat": {}, "Entry": {}}}
		for _, position := range positions {
			readings[reversed]["Row"]["Flat"][position] = reading{Kind: "union"}
			readings[reversed]["Row"]["Entry"][position] = reading{Kind: "scalar"}
		}
	}
	rows := []openapitest.Row{{Name: "Row", Spellings: map[string]string{"Flat": "{}", "Entry": "{}"}}}
	rec := &subRecorder{}
	openapitest.RequireRowsAlike(rec, readings, rows, "Flat")
	report := rec.children["Row"].errorf[0]
	assert.Contains(t, report, "12 cells")
	assert.Contains(t, report, "and 8 more")
}

// TestRequireRowsAlike_PrintsADifferenceForFewRowsAndSpellings holds the detail
// of a failure to the first few rows and the first few spellings of a row, every
// other one named in a line of its row.
func TestRequireRowsAlike_PrintsADifferenceForFewRowsAndSpellings(t *testing.T) {
	t.Parallel()
	const rowCount, spellingCount = 6, 5
	readings := openapitest.Readings[reading]{false: {}, true: {}}
	rows := make([]openapitest.Row, 0, rowCount)
	for i := range rowCount {
		name := fmt.Sprintf("Row%d", i)
		row := openapitest.Row{Name: name, Spellings: map[string]string{"Flat": "{}"}}
		for _, reversed := range []bool{false, true} {
			readings[reversed][name] = map[string]map[string]reading{"Flat": {"component": {Kind: "union"}}}
		}
		for j := range spellingCount {
			spelling := fmt.Sprintf("S%d", j)
			row.Spellings[spelling] = "{}"
			for _, reversed := range []bool{false, true} {
				readings[reversed][name][spelling] = map[string]reading{"component": {Kind: "scalar"}}
			}
		}
		rows = append(rows, row)
	}
	rec := &subRecorder{}
	openapitest.RequireRowsAlike(rec, readings, rows, "Flat")
	detailed := 0
	for _, name := range rec.order {
		report := rec.children[name].errorf[0]
		if strings.Contains(report, "first difference") {
			detailed++
			assert.Equal(t, 2, strings.Count(report, "first difference"), "%s: two spellings are detailed", name)
			assert.Contains(t, report, "3 more spellings read unlike Flat: S2, S3, S4", name)
			continue
		}
		assert.Equal(t, name+": 5 spellings read unlike Flat: S0, S1, S2, S3, S4", report)
	}
	assert.Equal(t, 3, detailed, "three rows print a difference")
}

// TestRequireRowsAlike_HoldsEachSpellingToItselfWhereNoneIsFirst holds an empty
// first to compare each spelling's first-order reading with its reading in the
// other order.
func TestRequireRowsAlike_HoldsEachSpellingToItselfWhereNoneIsFirst(t *testing.T) {
	t.Parallel()
	readings := readingsOf("Row", "Flat", "Entry")
	readings[true]["Row"]["Entry"]["component"] = reading{Kind: "scalar"}
	rows := []openapitest.Row{{Name: "Row", Spellings: map[string]string{"Flat": "{}", "Entry": "{}"}}}
	rec := &subRecorder{}
	openapitest.RequireRowsAlike(rec, readings, rows, "")
	require.True(t, rec.children["Row"].failed())
	report := rec.children["Row"].errorf[0]
	assert.Contains(t, report, "Row: Entry differs from Entry in 1 cells: the component, components reversed true")
	assert.NotContains(t, report, "Flat differs")
}

// TestRequireRowsAlike_FailsARowWithNoReadingOfItsFirst holds a row the readings
// hold none of its first spelling for to fail, not to pass with nothing to
// compare.
func TestRequireRowsAlike_FailsARowWithNoReadingOfItsFirst(t *testing.T) {
	t.Parallel()
	rows := []openapitest.Row{{Name: "Row", Spellings: map[string]string{"Flat": "{}"}}}
	rec := &subRecorder{}
	openapitest.RequireRowsAlike(rec, readingsOf("Other", "Flat"), rows, "Flat")
	require.True(t, rec.children["Row"].failed())
	assert.Contains(t, rec.children["Row"].errorf[0], "no reading of its spelling Flat")
}

// TestRowNamed_FindsARowOrFails holds a row to be found by its name and a name
// no row has to fail the test asking.
func TestRowNamed_FindsARowOrFails(t *testing.T) {
	t.Parallel()
	rows := []openapitest.Row{{Name: "A"}, {Name: "B", Spellings: map[string]string{"Flat": "{}"}}}
	rec := &recorder{}
	assert.Equal(t, "B", openapitest.RowNamed(rec, rows, "B").Name)
	assert.False(t, rec.failed())
	assert.Empty(t, openapitest.RowNamed(rec, rows, "C").Name)
	require.Len(t, rec.fatalf, 1)
	assert.Contains(t, rec.fatalf[0], `no row "C" among 2`)
}

// TestExcerpt_CutsATextAfterItsFirstLines holds a short text to come back whole
// and a long one to come back cut, with a count of the lines left out.
func TestExcerpt_CutsATextAfterItsFirstLines(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "a\nb", openapitest.Excerpt("a\nb\n", 2))
	assert.Equal(t, "a\nb\n... and 2 more lines", openapitest.Excerpt("a\nb\nc\nd", 2))
}

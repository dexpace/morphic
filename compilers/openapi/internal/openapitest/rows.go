// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapitest

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	gocmp "github.com/google/go-cmp/cmp"
)

// Readings is what each spelling of each row read as, by whether the
// components were declared in reverse, row, spelling and position.
type Readings[R any] map[bool]map[string]map[string]map[string]R

// Subtests is the subset of *testing.T RequireRowsAlike needs: TB and
// subtests, whose own type is B.
type Subtests[B TB] interface {
	TB
	Run(name string, body func(B)) bool
}

const (
	// maxDetailedRows is how many failing rows of one call print a difference.
	maxDetailedRows = 3
	// maxDetailedSpellings is how many failing spellings of a row print one.
	maxDetailedSpellings = 2
	// maxCellsNamed is how many differing cells of a spelling are named.
	maxCellsNamed = 4
)

// RequireRowsAlike holds, in a subtest of its own for each of rows, every
// spelling of the row to the one named first, at each position and in each
// order of the components, the first order's reading of first being the one:
// the same reading, and what cmp elides of a long difference stays elided. An empty first holds each spelling to its own reading in
// the first order, so only the order of the components may change it. A failure prints a bounded report: which spellings differ
// and where, the first few differences, and a count of the rest, so one
// misread spelling is a screen and not the rows times its cells. A row alone
// runs by name.
func RequireRowsAlike[B TB, R any](t Subtests[B], readings Readings[R], rows []Row, first string) {
	t.Helper()
	detailed := 0
	for _, row := range rows {
		t.Run(row.Name, func(sub B) {
			sub.Helper()
			if first != "" && len(readings[false][row.Name][first]) == 0 {
				sub.Errorf("%s has no reading of its spelling %s to hold the others to", row.Name, first)
				return
			}
			report := rowDifferences(readings, row, first, detailed < maxDetailedRows)
			if report == "" {
				return
			}
			detailed++
			sub.Errorf("%s", report)
		})
	}
}

// rowDifferences reports how the spellings of row read unlike its first. Where
// detail, it names the first few and where each differs, with the first
// difference of each, and lists the rest; otherwise it names them in one line.
// It is empty where they read alike.
func rowDifferences[R any](readings Readings[R], row Row, first string, detail bool) string {
	var report strings.Builder
	var unlike []string
	for _, spelling := range slices.Sorted(maps.Keys(row.Spellings)) {
		held := cmp.Or(first, spelling)
		cells := differingCells(readings, row, held, spelling)
		if len(cells) == 0 {
			continue
		}
		unlike = append(unlike, spelling)
		if detail && len(unlike) <= maxDetailedSpellings {
			fmt.Fprintf(&report, "%s: %s differs from %s in %s\nfirst difference (-%s +%s):\n%s\n",
				row.Name, spelling, held, describeCells(cells), held, spelling, strings.TrimRight(cells[0].diff, "\n"))
		}
	}
	if len(unlike) == 0 {
		return ""
	}
	shown := shownSpellings(detail)
	if rest := unlike[min(len(unlike), shown):]; len(rest) > 0 {
		more := ""
		if shown > 0 {
			more = " more"
		}
		fmt.Fprintf(&report, "%s: %d%s spellings read unlike %s: %s\n",
			row.Name, len(rest), more, cmp.Or(first, "themselves"), strings.Join(rest, ", "))
	}
	return strings.TrimRight(report.String(), "\n")
}

// shownSpellings is how many differing spellings of a row print a difference.
func shownSpellings(detail bool) int {
	if detail {
		return maxDetailedSpellings
	}
	return 0
}

// cell is one reading that differs: where it was read and how it differs.
type cell struct {
	position string
	reversed bool
	diff     string
}

// differingCells are the cells of spelling that read unlike first's, in each
// position first has and each order of the components the readings hold.
func differingCells[R any](readings Readings[R], row Row, first, spelling string) []cell {
	var out []cell
	for _, reversed := range []bool{false, true} {
		for _, position := range slices.Sorted(maps.Keys(readings[false][row.Name][first])) {
			want := readings[false][row.Name][first][position]
			if diff := gocmp.Diff(want, readings[reversed][row.Name][spelling][position]); diff != "" {
				out = append(out, cell{position: position, reversed: reversed, diff: diff})
			}
		}
	}
	return out
}

// describeCells names the first few of cells and counts the rest.
func describeCells(cells []cell) string {
	named := make([]string, 0, maxCellsNamed)
	for _, c := range cells[:min(len(cells), maxCellsNamed)] {
		named = append(named, fmt.Sprintf("the %s, components reversed %t", c.position, c.reversed))
	}
	text := fmt.Sprintf("%d cells: %s", len(cells), strings.Join(named, "; "))
	if more := len(cells) - len(named); more > 0 {
		text += fmt.Sprintf("; and %d more", more)
	}
	return text
}

// RowNamed returns the row of rows called name, and fails tb where there is
// none.
func RowNamed(tb TB, rows []Row, name string) Row {
	tb.Helper()
	at := slices.IndexFunc(rows, func(row Row) bool { return row.Name == name })
	if at < 0 {
		tb.Fatalf("no row %q among %d", name, len(rows))
		return Row{}
	}
	return rows[at]
}

// Excerpt is the first lines lines of text, with a count of the rest, so a
// difference of two documents prints as much of itself as a reader takes in.
func Excerpt(text string, lines int) string {
	all := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(all) <= lines {
		return strings.Join(all, "\n")
	}
	return fmt.Sprintf("%s\n... and %d more lines", strings.Join(all[:lines], "\n"), len(all)-lines)
}

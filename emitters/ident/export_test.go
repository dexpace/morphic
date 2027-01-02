// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"fmt"
	"strings"
)

// CaseTablesRanges returns the ranges tables hold for each property: Lu, L, Nd
// and M, as General Category writes them, and upper, the upper-case mapping.
func CaseTablesRanges(tables CaseTables) map[string][]RuneRange {
	upper := make([]RuneRange, 0, len(tables.upperCase))
	for _, run := range tables.upperCase {
		upper = append(upper, run.span)
	}
	return map[string][]RuneRange{"Lu": tables.upperCaseLetters, "L": tables.letters, "Nd": tables.digits, "M": tables.marks, "upper": upper}
}

// CaseTablesText writes what tables hold, a line for each range of each
// property: the property, the range, and an upper-case run's offset.
func CaseTablesText(tables CaseTables) string {
	var text strings.Builder
	ranges := CaseTablesRanges(tables)
	for _, property := range []string{"Lu", "L", "Nd", "M"} {
		for _, span := range ranges[property] {
			fmt.Fprintf(&text, "%s %04X..%04X\n", property, span.First, span.Last)
		}
	}
	for _, run := range tables.upperCase {
		fmt.Fprintf(&text, "upper %04X..%04X %d\n", run.span.First, run.span.Last, run.offset)
	}
	return text.String()
}

// MadeUpCaseTables returns case tables in which x is a decimal digit and no
// letter, which no Unicode version holds, so a rule asking the unicode package
// of the building release in place of the tables answers otherwise.
func MadeUpCaseTables() CaseTables {
	return CaseTables{
		version:          "made up",
		upperCaseLetters: []RuneRange{{'A', 'Z'}},
		letters:          []RuneRange{{'A', 'Z'}, {'a', 'w'}, {'y', 'z'}},
		digits:           []RuneRange{{'0', '9'}, {'x', 'x'}},
		marks:            []RuneRange{{0x0300, 0x036F}},
		upperCase:        []upperCaseRun{{RuneRange{'a', 'w'}, -32}, {RuneRange{'y', 'z'}, -32}},
	}
}

// Compose exposes compose's identifier, so the tests hold the convention's
// rules apart from a role's, a convention outside the vocabulary among them.
func Compose(prefix string, words []Word, convention Convention, tables Tables) string {
	return compose(prefix, words, convention, tables).identifier
}

// CountingScope returns scope with each comparison of a name counted in
// count, so a test holds Resolve to the keys it computes.
func CountingScope(scope Scope, count *int) Scope {
	compared := scope.compared
	scope.compared = func(name string) string {
		*count++
		return compared(name)
	}
	return scope
}

// RuneSetParts returns the categories and ranges set holds, as NewRuneSet
// stored them, so a test holds it to each category once and touching ranges
// merged, which no answer of Contains shows.
func RuneSetParts(set RuneSet) ([]Category, []RuneRange) { return set.categories, set.ranges }

// WordEndsWrittenByName returns the word ends compose and then writeByName
// keep for words under role, so a test holds writeByName to one end per word,
// which no rendered answer shows.
func WordEndsWrittenByName(words []Word, role Role, tables Tables) (composedEnds, writtenEnds []int) {
	composed := compose("", words, role.Convention, tables)
	return composed.wordEnds, writeByName(composed, role, tables.caseTables).wordEnds
}

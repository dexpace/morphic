// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

// ParseCaseTables exposes parseCaseTables, so the tests hold the parser to
// damaged text that the held versions never are.
func ParseCaseTables(version, text string) (CaseTables, error) { return parseCaseTables(version, text) }

// Unicode17 is the text of Unicode 17.0.0's case tables, whose digest a test
// pins.
const Unicode17 = unicode17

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

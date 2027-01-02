// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"strings"
	"unicode/utf8"
)

// composition is an identifier composed under a convention, the byte offset
// after each of its words, and whether an acronym's entry wrote one of them.
type composition struct {
	identifier string
	wordEnds   []int
	byAcronym  bool
}

// compose writes words under convention after prefix, which, where it is not
// "", takes the first position, so every word takes Rest
// (docs/emitters/refine/naming.md). Its callers check the convention and the
// words first, so it refuses nothing.
func compose(prefix string, words []Word, convention Convention, tables Tables) composition {
	estimate := len(prefix)
	for _, word := range words {
		estimate += len(word.Canonical) + 1
	}
	var builder strings.Builder
	builder.Grow(estimate)
	builder.WriteString(prefix)
	wordEnds := make([]int, 0, len(words))
	byAcronym := false
	for i, word := range words {
		position := convention.Rest
		if i == 0 && prefix == "" {
			position = convention.First
		}
		cased, acronym := casedWord(word, position, convention.PreserveSourceCase, tables)
		byAcronym = byAcronym || acronym
		if builder.Len() > 0 {
			previous, _ := utf8.DecodeLastRuneInString(builder.String())
			if takesUnderscore(previous, word, cased, convention.Separator, tables.caseTables) {
				builder.WriteByte('_')
			}
		}
		builder.WriteString(cased)
		wordEnds = append(wordEnds, builder.Len())
	}
	return composition{identifier: builder.String(), wordEnds: wordEnds, byAcronym: byAcronym}
}

// casedWord writes word in the case of its position, and reports whether an
// acronym's entry wrote it: Lower as its neutral form holds it, Upper with
// every letter upper-cased, and Capital as an acronym's entry says, else as the
// source spells it where preserveSourceCase, else as its neutral form holds it,
// its first letter upper-cased. A case outside the three writes the neutral
// form, as Lower does.
func casedWord(word Word, position WordCase, preserveSourceCase bool, tables Tables) (cased string, byAcronym bool) {
	switch position {
	case Upper:
		return strings.Map(func(character rune) rune { return caseRune(tables.caseTables, character) }, word.Canonical), false
	case Capital:
		if entry, found := tables.acronyms[word.Canonical]; found {
			return entry, true
		}
		text := word.Canonical
		if preserveSourceCase && word.Source != "" {
			text = word.Source
		}
		first, size := utf8.DecodeRuneInString(text)
		return string(caseRune(tables.caseTables, first)) + text[size:], false
	case Lower:
		return word.Canonical, false
	default:
		return word.Canonical, false
	}
}

// takesUnderscore reports whether "_" stands before word, written cased, after
// the character previous. A convention joining with "_" writes it before every
// word. One joining with "" writes it where letter case leaves the break
// unmarked, the word written beginning with the character its neutral form
// does, unless the break falls between a letter and a digit, where the
// grammar breaks anyway.
func takesUnderscore(previous rune, word Word, cased, separator string, caseTables CaseTables) bool {
	// A "_" follows a "_" as well, as after a prefix ending in one: "Result_"
	// and "1" are Result__1, and an upper-snake "VALUE_" and "x" VALUE__X. The
	// identifier is valid, and Resolve tells apart any name it meets.
	if separator == "_" {
		return true
	}
	first, _ := utf8.DecodeRuneInString(cased)
	neutralFirst, _ := utf8.DecodeRuneInString(word.Canonical)
	if first != neutralFirst {
		return false
	}
	return !letterBesideDigit(previous, first, caseTables)
}

// letterBesideDigit reports whether, of two characters, one is a letter and
// the other a digit.
func letterBesideDigit(left, right rune, caseTables CaseTables) bool {
	return caseTables.Is(Letter, left) && caseTables.Is(Digit, right) ||
		caseTables.Is(Digit, left) && caseTables.Is(Letter, right)
}

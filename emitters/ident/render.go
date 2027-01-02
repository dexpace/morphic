// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/dexpace/morphic/ir"
)

// Render renders name for role (docs/emitters/refine/naming.md): it composes
// the words under the role's convention after prefix, where it is not "", an
// identifier its owner's role rendered, as Go's enum constant begins with its
// enum's name; leads with the role's word an identifier that would begin with
// what its start rule refuses; writes by name each character the role cannot
// hold, where the role does; shortens it past the role's byte limit; and reads
// last whether it holds such a character. It refuses what Role.Validate
// refuses, and, with [ErrUnrenderableName], a name or prefix naming.md says no
// role renders.
func Render(prefix string, name Name, role Role, tables Tables) (Rendered, error) {
	// Linear in the words. TestRender_CostIsLinearInTheWords holds the bytes it
	// allocates to that, so work allocating nothing, such as reading the
	// identifier again at each word, is held by no test.
	if err := role.Validate(tables); err != nil {
		return Rendered{}, err
	}
	if err := checkWords(name.Words); err != nil {
		return Rendered{}, err
	}
	if prefix != "" {
		admits, _ := role.Start.admits(firstRune(prefix), tables.caseTables)
		if strings.ContainsFunc(prefix, notInIdentifier) || !admits {
			return Rendered{}, fmt.Errorf("prefix %q is no identifier its role begins with: %w", prefix, ErrUnrenderableName)
		}
	}
	words, led := leadWords(prefix, name.Words, role, tables)
	composed := compose(prefix, words, role.Convention, tables)
	if led {
		composed.wordEnds = composed.wordEnds[1:]
	}
	written := writeByName(composed, role, tables.caseTables)
	identifier, shortened := shorten(composed, written, role, tables)
	return Rendered{
		Identifier:  identifier,
		Unshortened: written.identifier,
		Inferred: ir.JoinInferred(inferredIf(led, InferredLeadingWord), inferredIf(composed.byAcronym, InferredAcronyms),
			name.Inferred, inferredIf(written.byName, InferredCharacterNames), inferredIf(shortened, InferredShortened)),
		NeedsQuoting: strings.ContainsFunc(identifier, func(character rune) bool {
			return role.Unwritable.Contains(tables.caseTables, character)
		}),
	}, nil
}

// checkWords refuses words no role renders: none at all, a word that is not
// one of the IR's neutral words, as an IR word, a character's name or a hash
// is, and a spelling that is no spelling of its word.
func checkWords(words []Word) error {
	if len(words) == 0 {
		return fmt.Errorf("a name holds no words: %w", ErrUnrenderableName)
	}
	for i, word := range words {
		if word.Canonical == "" || strings.ContainsFunc(word.Canonical, notNeutral) {
			return fmt.Errorf("word %d, %q, is not words of the IR's neutral form: %w", i, word.Canonical, ErrUnrenderableName)
		}
		if word.Source != "" && (strings.ContainsFunc(word.Source, notWordRune) || !ir.HasCanonicalWords(word.Source, word.Canonical)) {
			return fmt.Errorf("word %d, %q, is not spelled %q: %w", i, word.Canonical, word.Source, ErrUnrenderableName)
		}
	}
	return nil
}

// notNeutral reports whether character cannot stand in a neutral word: the
// grammar does not read it as itself, being no word character or one
// lower-casing changes. It asks the IR's grammar, as irverify holds a name to
// it.
func notNeutral(character rune) bool {
	word := string(character)
	return !ir.HasCanonicalWords(word, word)
}

// notWordRune reports whether character is no word character of the grammar,
// which no spelling of a word holds.
func notWordRune(character rune) bool {
	return !ir.IsWordRune(character)
}

// notInIdentifier reports whether character can stand in no identifier the
// package renders, a prefix among them: it is neither a word character nor
// the "_" a break or an escape writes.
func notInIdentifier(character rune) bool {
	return character != '_' && notWordRune(character)
}

// leadWords returns the words with the role's leading word first where, with
// no prefix, the first word as the role cases it begins with what the start
// rule refuses, and whether it did. A prefix never takes the word.
func leadWords(prefix string, words []Word, role Role, tables Tables) ([]Word, bool) {
	if prefix != "" {
		return words, false
	}
	first, _ := casedWord(words[0], role.Convention.First, role.Convention.PreserveSourceCase, tables)
	if admits, _ := role.Start.admits(firstRune(first), tables.caseTables); admits {
		return words, false
	}
	return append([]Word{{Canonical: role.LeadingWord}}, words...), true
}

// writtenIdentifier is a composed identifier with each character its role
// cannot hold written by its name, the byte offset after each of its words, and
// whether a character was so written.
type writtenIdentifier struct {
	identifier string
	wordEnds   []int
	byName     bool
}

// writeByName writes composed with each character the role's Unwritable holds
// written by its name, where the role writes so, keeping each word's end.
func writeByName(composed composition, role Role, caseTables CaseTables) writtenIdentifier {
	if !role.WrittenByName {
		return writtenIdentifier{identifier: composed.identifier, wordEnds: composed.wordEnds}
	}
	var builder strings.Builder
	builder.Grow(len(composed.identifier))
	wordEnds := make([]int, 0, len(composed.wordEnds))
	next, byName := 0, false
	for offset, character := range composed.identifier {
		for ; next < len(composed.wordEnds) && composed.wordEnds[next] == offset; next++ {
			wordEnds = append(wordEnds, builder.Len())
		}
		if role.Unwritable.Contains(caseTables, character) {
			builder.WriteString(characterName(character))
			byName = true
			continue
		}
		builder.WriteRune(character)
	}
	// The last word ends where the identifier does, which no character's
	// offset reaches, so its end is written here. Shorten never keeps that word:
	// it cuts only an identifier longer than its byte limit.
	for ; next < len(composed.wordEnds); next++ {
		wordEnds = append(wordEnds, builder.Len())
	}
	return writtenIdentifier{identifier: builder.String(), wordEnds: wordEnds, byName: byName}
}

// inferredIf returns marker where applies, and the empty list otherwise.
func inferredIf(applies bool, marker ir.Inferred) ir.Inferred {
	if !applies {
		return ""
	}
	return marker
}

// firstRune returns the first character of text.
func firstRune(text string) rune {
	character, _ := utf8.DecodeRuneInString(text)
	return character
}

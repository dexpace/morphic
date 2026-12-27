// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"crypto/sha256"
	"encoding/hex"
	"unicode/utf8"
)

// hashDigits is how many hexadecimal digits of SHA-256 a cut name ends with.
const hashDigits = 8

// shorten returns the written identifier held to the role's byte limit, and
// whether it was cut (docs/emitters/refine/naming.md): past the limit it keeps
// the most whole words that fit beside one more, the first eight hex digits of
// the SHA-256 of the identifier whole, cased and set off as any word is, the
// first word counted with the prefix or leading word before it; where that word
// alone does not fit, it is cut at the end of one of its characters as
// composed.
func shorten(composed composition, written writtenIdentifier, role Role, tables Tables) (string, bool) {
	limit := role.MaxPathBytes.bytes
	if limit == 0 || len(written.identifier) <= limit {
		return written.identifier, false
	}
	hash := Word{Canonical: hashOf(written.identifier)}
	cased, _ := casedWord(hash, role.Convention.Rest, false /* preserveSourceCase */, tables)
	room := func(last rune) int {
		if takesUnderscore(last, hash, cased, role.Convention.Separator, tables.caseTables) {
			return limit - len("_") - len(cased)
		}
		return limit - len(cased)
	}

	kept, last := 0, rune(0)
	for i, end := range written.wordEnds {
		wordLast, _ := utf8.DecodeLastRuneInString(composed.identifier[:composed.wordEnds[i]])
		if end > room(wordLast) {
			break
		}
		kept, last = end, wordLast
	}
	if kept == 0 {
		kept, last = cutFirstWord(composed.identifier[:composed.wordEnds[0]], role, tables.caseTables, room)
	}
	separator := ""
	if takesUnderscore(last, hash, cased, role.Convention.Separator, tables.caseTables) {
		separator = "_"
	}
	return written.identifier[:kept] + separator + cased, true
}

// hashOf returns the first eight lower-case hex digits of the SHA-256 of
// identifier, which a cut name ends with.
func hashOf(identifier string) string {
	digest := sha256.Sum256([]byte(identifier))
	return hex.EncodeToString(digest[:])[:hashDigits]
}

// cutFirstWord returns how many written bytes of the first word to keep, the
// most whole characters whose written length fits the room beside the hash, and
// the last character kept. The first character is always kept: under the
// smallest byte limit it fits beside the hash however it is written.
func cutFirstWord(first string, role Role, caseTables CaseTables, room func(rune) int) (int, rune) {
	kept, last := 0, rune(0)
	for _, character := range first {
		length := kept + utf8.RuneLen(character)
		if role.WrittenByName && role.Unwritable.Contains(caseTables, character) {
			length = kept + len(characterName(character))
		}
		if kept > 0 && length > room(character) {
			break
		}
		kept, last = length, character
	}
	return kept, last
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming

import (
	"strconv"
	"strings"
)

// CharacterNames maps a character sequence to its words, as one lower_snake
// string: what names a name that has no words (docs/emitters/refine/naming.md).
// It is a map the caller owns, safe for concurrent reads alone; NewTables keeps
// no reference to it.
type CharacterNames map[string]string

// CharacterNamesVersion1 returns version 1's character-name table, a new map
// on each call: a sequence named by what it means where it has one meaning,
// and each other character by its own name.
func CharacterNamesVersion1() CharacterNames {
	return CharacterNames{
		"<=": "less_than_or_equal", ">=": "greater_than_or_equal", "!=": "not_equal", "==": "equal",
		"<": "less_than", ">": "greater_than", "=": "equal", "!": "exclamation_mark",
		"*": "asterisk", "+": "plus", "-": "minus", "/": "slash",
		`\`: "backslash", "%": "percent", "&": "ampersand", "|": "pipe",
		"^": "caret", "~": "tilde", "@": "at", "#": "hash",
		"$": "dollar", "?": "question_mark", ".": "period", ",": "comma",
		":": "colon", ";": "semicolon", "_": "underscore", "'": "apostrophe",
		`"`: "quotation_mark", "`": "backtick", "(": "left_parenthesis",
		")": "right_parenthesis", "[": "left_bracket", "]": "right_bracket",
		"{": "left_brace", "}": "right_brace", " ": "space",
	}
}

// characterName returns character's name, which a role writing by name writes
// in its place: "u" and its code point in lower-case hexadecimal, four digits
// at least. It formats no text through fmt, whose verbs can read the building
// release's Unicode tables.
func characterName(character rune) string {
	const fewestDigits = 4
	digits := strconv.FormatInt(int64(character), 16)
	return "u" + strings.Repeat("0", max(0, fewestDigits-len(digits))) + digits
}

// characterWords names source, a name with no words, by its characters: from
// each position the longest entry of the trie root leads gives its words, and
// at a position where no entry matches the character is one word, "u" and its
// code point in lower-case hexadecimal, four digits at least. A byte that is
// not UTF-8 reads as U+FFFD, as ranging over a string reads it.
func characterWords(source string, root *characterNode) []Word {
	characters := []rune(source)
	var words []Word
	for position := 0; position < len(characters); {
		entry, length := longestEntry(root, characters[position:])
		if length == 0 {
			words = append(words, Word{Canonical: characterName(characters[position])})
			position++
			continue
		}
		words = append(words, entry...)
		position += length
	}
	return words
}

// longestEntry returns the words of the longest entry characters begin with,
// and how many characters it spans; 0 where none matches.
func longestEntry(root *characterNode, characters []rune) ([]Word, int) {
	var words []Word
	length := 0
	current := root
	for i, character := range characters {
		next, found := current.next[character]
		if !found {
			break
		}
		current = next
		if current.words != nil {
			words, length = current.words, i+1
		}
	}
	return words, length
}

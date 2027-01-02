// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dexpace/morphic/ir"
)

// Tables are what rendering reads beside the words: the acronyms, the character
// names and the case tables (docs/emitters/refine/naming.md), checked once by
// NewTables. The zero Tables is no tables, and every function taking tables
// refuses it with [ErrInvalidTables]. Nothing changes them once built, so they
// are safe for concurrent use.
type Tables struct {
	acronyms       map[string]string
	characterNames *characterNode
	caseTables     CaseTables
}

// characterNode is one step of the character-name table read as a trie: the
// node each next character leads to, and the words of the entry ending here,
// nil where none does.
type characterNode struct {
	next  map[rune]*characterNode
	words []Word
}

// NewTables checks a target's naming tables, so a configuration's mistake is
// found before anything is rendered, and returns them as Tables, keeping
// neither map. It refuses, with [ErrInvalidTables], the zero caseTables; an
// acronym whose key is not one word in the IR's neutral form or whose entry
// does more than respell that word's letter case; and a character-name key
// that is empty, not UTF-8 or holds a word character, or whose entry is not
// words in the neutral form. Each map is read in sorted key order, so a table
// with two faults draws one error every run.
func NewTables(acronyms map[string]string, characterNames CharacterNames, caseTables CaseTables) (Tables, error) {
	if caseTables.version == "" {
		return Tables{}, fmt.Errorf("tables hold the zero case tables: %w", ErrInvalidTables)
	}
	for _, word := range slices.Sorted(maps.Keys(acronyms)) {
		if err := checkAcronym(word, acronyms[word], caseTables); err != nil {
			return Tables{}, err
		}
	}
	root := &characterNode{}
	for _, sequence := range slices.Sorted(maps.Keys(characterNames)) {
		if err := checkCharacterName(sequence, characterNames[sequence]); err != nil {
			return Tables{}, err
		}
		root.add(sequence, characterNames[sequence])
	}
	return Tables{acronyms: maps.Clone(acronyms), characterNames: root, caseTables: caseTables}, nil
}

// checkAcronym refuses an acronym entry no word could read or that writes more
// than its word's letter case.
func checkAcronym(word, entry string, caseTables CaseTables) error {
	if !isOneNeutralWord(word) {
		return fmt.Errorf("acronym %q is not one word in the IR's neutral form: %w", word, ErrInvalidTables)
	}
	wordRunes, entryRunes := []rune(word), []rune(entry)
	respelled := len(wordRunes) == len(entryRunes)
	for i := 0; respelled && i < len(wordRunes); i++ {
		respelled = entryRunes[i] == wordRunes[i] || entryRunes[i] == caseRune(caseTables, wordRunes[i])
	}
	if !respelled {
		return fmt.Errorf("acronym %q writes %q, which is more than its letter case: %w", word, entry, ErrInvalidTables)
	}
	return nil
}

// checkCharacterName refuses a character-name entry no name could take or
// whose words no hint could hold.
func checkCharacterName(sequence, entry string) error {
	if sequence == "" || !utf8.ValidString(sequence) || strings.ContainsFunc(sequence, ir.IsWordRune) {
		return fmt.Errorf("character name %q is not characters a name with no words can hold: %w", sequence, ErrInvalidTables)
	}
	if entry == "" || ir.CanonicalWords(entry) != entry {
		return fmt.Errorf("character name %q gives %q, which is not words in the IR's neutral form: %w",
			sequence, entry, ErrInvalidTables)
	}
	return nil
}

// add puts the entry for sequence into the trie root leads.
func (root *characterNode) add(sequence, entry string) {
	current := root
	for _, character := range sequence {
		next, found := current.next[character]
		if !found {
			next = &characterNode{}
			if current.next == nil {
				current.next = map[rune]*characterNode{}
			}
			current.next[character] = next
		}
		current = next
	}
	current.words = unspelledWords(entry)
}

// checkTables refuses the zero Tables.
func checkTables(tables Tables) error {
	if tables.caseTables.version == "" {
		return fmt.Errorf("tables were not built by NewTables: %w", ErrInvalidTables)
	}
	return nil
}

// caseRune returns character upper-cased where the tables put it in Letter,
// and as it is otherwise: letter case is the letters', so the one mark Unicode
// upper-cases, U+0345, stays a mark.
func caseRune(caseTables CaseTables, character rune) rune {
	if !caseTables.Is(Letter, character) {
		return character
	}
	return caseTables.ToUpper(character)
}

// isOneNeutralWord reports whether word is one word in the IR's neutral form:
// what ir.CanonicalWords leaves as it is, non-empty and holding no "_".
func isOneNeutralWord(word string) bool {
	return word != "" && !strings.Contains(word, "_") && ir.CanonicalWords(word) == word
}

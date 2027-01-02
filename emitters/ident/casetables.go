// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"fmt"
	"slices"
	"unicode/utf8"
)

// Category is a General Category group the naming rules ask about. Its zero
// names no category and holds no character. No function changes one, so it is
// safe for concurrent use.
type Category uint8

const (
	// UpperCaseLetter is General Category Lu.
	UpperCaseLetter Category = iota + 1
	// Letter is General Category L: Lu, Ll, Lt, Lm and Lo.
	Letter
	// Digit is General Category Nd, a decimal digit.
	Digit
	// Mark is General Category M: Mn, Mc and Me.
	Mark
)

// valid reports whether category is one of the four.
func (category Category) valid() bool {
	switch category {
	case UpperCaseLetter, Letter, Digit, Mark:
		return true
	default:
		return false
	}
}

// CaseTables holds the simple upper-case mapping and the categories of one
// Unicode version, read from data in this package and never from the unicode
// package of the Go release that builds Morphic
// (docs/emitters/refine/naming.md). UnicodeCaseTables builds one. The zero
// CaseTables puts no character in any category and maps each to itself, and
// NewTables refuses it. Nothing changes one once built, so it is safe for
// concurrent use.
type CaseTables struct {
	version          string
	upperCaseLetters []RuneRange
	letters          []RuneRange
	digits           []RuneRange
	marks            []RuneRange
	upperCase        []upperCaseRun
}

// upperCaseRun is a range of characters each of which upper-cases to itself
// plus offset.
type upperCaseRun struct {
	span   RuneRange
	offset rune
}

// UnicodeCaseTables returns the case tables of unicodeVersion, which is
// "17.0.0" alone, the version every options version so far names, and an error
// wrapping [ErrInvalidTables] for any other.
func UnicodeCaseTables(unicodeVersion string) (CaseTables, error) {
	switch unicodeVersion {
	case "17.0.0":
		return unicode17(), nil
	default:
		return CaseTables{}, fmt.Errorf("unicode %q: no case tables are held for it, only for 17.0.0: %w",
			unicodeVersion, ErrInvalidTables)
	}
}

// ToUpper returns character's simple upper case, or character itself where it
// has none, Unicode's mapping as the tables hold it.
func (tables CaseTables) ToUpper(character rune) rune {
	index, found := slices.BinarySearchFunc(tables.upperCase, character, func(run upperCaseRun, target rune) int {
		return compareRange(run.span, target)
	})
	if !found {
		return character
	}
	return character + tables.upperCase[index].offset
}

// Is reports whether the tables put character in category. It is false for a
// category outside the four.
func (tables CaseTables) Is(category Category, character rune) bool {
	return holds(tables.ranges(category), character)
}

// ranges returns the ranges the tables hold for category, none for a category
// outside the four.
func (tables CaseTables) ranges(category Category) []RuneRange {
	switch category {
	case UpperCaseLetter:
		return tables.upperCaseLetters
	case Letter:
		return tables.letters
	case Digit:
		return tables.digits
	case Mark:
		return tables.marks
	default:
		return nil
	}
}

// isDigitOrMark reports whether the tables put character in Digit or Mark:
// what no role begins with, and what the grammar keeps in the word of a digit
// after it.
func (tables CaseTables) isDigitOrMark(character rune) bool {
	return tables.Is(Digit, character) || tables.Is(Mark, character)
}

// holds reports whether one of ranges, sorted and apart, holds character.
func holds(ranges []RuneRange, character rune) bool {
	_, found := slices.BinarySearchFunc(ranges, character, compareRange)
	return found
}

// compareRange orders span against character for a binary search: before it,
// holding it, or after it.
func compareRange(span RuneRange, character rune) int {
	switch {
	case span.Last < character:
		return -1
	case span.First > character:
		return 1
	default:
		return 0
	}
}

// inUnicode reports whether character is a code point Unicode has room for.
func inUnicode(character rune) bool {
	return character >= 0 && character <= utf8.MaxRune
}

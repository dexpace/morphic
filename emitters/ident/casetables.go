// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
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

// The properties a line of case-table text names, as General Category writes
// them, and the one naming the upper-case mapping.
const (
	propertyUpperCaseLetter = "Lu"
	propertyLetter          = "L"
	propertyDigit           = "Nd"
	propertyMark            = "M"
	propertyUpperCase       = "upper"
)

// UnicodeCaseTables returns the case tables of unicodeVersion, which is
// "17.0.0" alone, the version every options version so far names, and an error
// wrapping [ErrInvalidTables] for any other.
func UnicodeCaseTables(unicodeVersion string) (CaseTables, error) {
	switch unicodeVersion {
	case "17.0.0":
		return parseCaseTables(unicodeVersion, unicode17)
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

// parseCaseTables reads text, in the form unicode17's header states, as the
// case tables of version. It refuses, naming the line, any line of another
// form or a range not after its property's previous one, and a text missing a
// property.
func parseCaseTables(version, text string) (CaseTables, error) {
	tables := CaseTables{version: version}
	lineNumber := 0
	for line := range strings.Lines(text) {
		lineNumber++
		line = strings.TrimSuffix(line, "\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if err := tables.addLine(line); err != nil {
			return CaseTables{}, fmt.Errorf("case tables of Unicode %s, line %d: %w: %w", version, lineNumber, err, ErrInvalidTables)
		}
	}
	if err := tables.checkComplete(); err != nil {
		return CaseTables{}, fmt.Errorf("case tables of Unicode %s: %w: %w", version, err, ErrInvalidTables)
	}
	return tables, nil
}

// addLine adds the range one line of case-table text gives to its property.
func (tables *CaseTables) addLine(line string) error {
	fields := strings.Split(line, " ")
	property := fields[0]
	if property == propertyUpperCase {
		return tables.addUpperCaseRun(fields[1:])
	}
	ranges, err := tables.propertyRanges(property)
	if err != nil {
		return err
	}
	if len(fields) != 2 {
		return fmt.Errorf("%q is not a property and one range", line)
	}
	span, err := parseRange(fields[1])
	if err != nil {
		return err
	}
	return appendRange(ranges, span)
}

// propertyRanges returns where the ranges of property are kept.
func (tables *CaseTables) propertyRanges(property string) (*[]RuneRange, error) {
	switch property {
	case propertyUpperCaseLetter:
		return &tables.upperCaseLetters, nil
	case propertyLetter:
		return &tables.letters, nil
	case propertyDigit:
		return &tables.digits, nil
	case propertyMark:
		return &tables.marks, nil
	default:
		return nil, fmt.Errorf("property %q is none of Lu, L, Nd, M and upper", property)
	}
}

// addUpperCaseRun adds the range and offset of an upper line, given its fields
// after the property.
func (tables *CaseTables) addUpperCaseRun(fields []string) error {
	if len(fields) != 2 {
		return fmt.Errorf("upper line holds %d fields after its property, not a range and an offset", len(fields))
	}
	span, err := parseRange(fields[0])
	if err != nil {
		return err
	}
	offset, err := strconv.ParseInt(fields[1], 10, 32)
	if err != nil || offset == 0 {
		return fmt.Errorf("offset %q is not a signed decimal other than zero", fields[1])
	}
	if !inUnicode(span.First+rune(offset)) || !inUnicode(span.Last+rune(offset)) {
		return fmt.Errorf("offset %d maps range %U..%U outside Unicode", offset, span.First, span.Last)
	}
	if count := len(tables.upperCase); count > 0 && tables.upperCase[count-1].span.Last >= span.First {
		return fmt.Errorf("upper range %U..%U is not after the one before it", span.First, span.Last)
	}
	tables.upperCase = append(tables.upperCase, upperCaseRun{span: span, offset: rune(offset)})
	return nil
}

// appendRange appends span to ranges, which it must come after.
func appendRange(ranges *[]RuneRange, span RuneRange) error {
	if count := len(*ranges); count > 0 && (*ranges)[count-1].Last >= span.First {
		return fmt.Errorf("range %U..%U is not after the one before it", span.First, span.Last)
	}
	*ranges = append(*ranges, span)
	return nil
}

// checkComplete refuses tables missing any property, which a text cut short
// would leave without a word.
func (tables CaseTables) checkComplete() error {
	for _, property := range []struct {
		name  string
		empty bool
	}{
		{propertyUpperCaseLetter, len(tables.upperCaseLetters) == 0},
		{propertyLetter, len(tables.letters) == 0},
		{propertyDigit, len(tables.digits) == 0},
		{propertyMark, len(tables.marks) == 0},
		{propertyUpperCase, len(tables.upperCase) == 0},
	} {
		if property.empty {
			return fmt.Errorf("the text holds no %s line", property.name)
		}
	}
	return nil
}

// parseRange reads first..last, each a code point in the form parseCodePoint
// reads, the first no later than the last.
func parseRange(field string) (RuneRange, error) {
	firstText, lastText, found := strings.Cut(field, "..")
	if !found {
		return RuneRange{}, fmt.Errorf("%q is not a range first..last", field)
	}
	first, err := parseCodePoint(firstText)
	if err != nil {
		return RuneRange{}, err
	}
	last, err := parseCodePoint(lastText)
	if err != nil {
		return RuneRange{}, err
	}
	if first > last {
		return RuneRange{}, fmt.Errorf("range %U..%U ends before it starts", first, last)
	}
	return RuneRange{First: first, Last: last}, nil
}

// parseCodePoint reads four to six upper-case hexadecimal digits naming a code
// point of Unicode.
func parseCodePoint(text string) (rune, error) {
	const fewestDigits, mostDigits = 4, 6
	if len(text) < fewestDigits || len(text) > mostDigits || strings.Trim(text, "0123456789ABCDEF") != "" {
		return 0, fmt.Errorf("%q is not four to six upper-case hexadecimal digits", text)
	}
	const codePointBits = 21 // utf8.MaxRune's
	value, err := strconv.ParseUint(text, 16, codePointBits)
	if err != nil || value > utf8.MaxRune {
		return 0, fmt.Errorf("%q names no code point of Unicode", text)
	}
	return rune(value), nil
}

// inUnicode reports whether character is a code point Unicode has room for.
func inUnicode(character rune) bool {
	return character >= 0 && character <= utf8.MaxRune
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// StartRule is what an identifier of a role may begin with. Its zero names no
// rule, and Role.Validate refuses it.
type StartRule uint8

const (
	// NoDigitOrMark refuses a digit or a mark as an identifier's first
	// character.
	NoDigitOrMark StartRule = iota + 1
	// UpperCaseLetterOnly takes an upper-case letter alone, as a Go role it
	// exports does.
	UpperCaseLetterOnly
)

// admits reports whether rule lets an identifier begin with character, and
// whether rule is one of the two; a rule outside them admits nothing.
func (rule StartRule) admits(character rune, caseTables CaseTables) (admits, known bool) {
	switch rule {
	case NoDigitOrMark:
		return !caseTables.isDigitOrMark(character), true
	case UpperCaseLetterOnly:
		return caseTables.Is(UpperCaseLetter, character), true
	default:
		return false, false
	}
}

// Cap is how many bytes of UTF-8 a name written into a path may take
// (docs/emitters/refine/naming.md). CapAt builds one; the zero Cap caps
// nothing.
type Cap struct {
	bytes int
}

// smallestCap is the room a cut name needs: one character written by its name,
// at most seven bytes ("u10ffff"), the "_" before a hash, and the hash's eight
// digits.
const smallestCap = 16

// CapAt returns the cap of bytes, refusing one too small to hold a character
// beside a hash.
func CapAt(bytes int) (Cap, error) {
	if bytes < smallestCap {
		return Cap{}, fmt.Errorf("a cap of %d bytes has no room for a character and a hash, %d at least: %w",
			bytes, smallestCap, ErrRole)
	}
	return Cap{bytes: bytes}, nil
}

// Role is the data a target states for one identifier role: a type, a field,
// a method, a constant, a parameter (docs/emitters/refine/naming.md).
type Role struct {
	// Convention is how the role cases and joins a name's words.
	Convention Convention
	// LeadingWord is the word put before an identifier that would begin with
	// what Start refuses: one word in the IR's neutral form.
	LeadingWord string
	// Unwritable is what an identifier of the role cannot hold as it is.
	Unwritable RuneSet
	// PathCap is the cap on an identifier the target writes into a path; the
	// zero Cap is a role written into no path.
	PathCap Cap
	// Start is what an identifier of the role may begin with.
	Start StartRule
	// WrittenByName is whether each character Unwritable holds is written by
	// its name, or kept for the target to quote.
	WrittenByName bool
}

// Validate refuses a role no name can be rendered by, so a target finds its
// mistake when it is configured: the zero tables, a convention leaving a break
// unmarked or outside the vocabulary, a start rule outside it, a leading word
// that is not one word in the IR's neutral form or that, cased as the first
// word, fails the start rule, a Lower first word beside UpperCaseLetterOnly,
// and, where it writes by name, one that cannot hold an upper-case letter that
// rule needs or a character the package writes.
func (role Role) Validate(tables Tables) error {
	if err := checkTables(tables); err != nil {
		return err
	}
	if err := checkConvention(role.Convention); err != nil {
		return err
	}
	if !isOneNeutralWord(role.LeadingWord) {
		return fmt.Errorf("leading word %q is not one word in the IR's neutral form: %w", role.LeadingWord, ErrRole)
	}
	leading, _ := casedWord(Word{Canonical: role.LeadingWord}, role.Convention.First, false, tables)
	admits, known := role.Start.admits(firstRune(leading), tables.caseTables)
	switch {
	case !known:
		return fmt.Errorf("start rule %d is neither NoDigitOrMark nor UpperCaseLetterOnly: %w", role.Start, ErrRole)
	case role.Start == UpperCaseLetterOnly && role.Convention.First == Lower:
		return fmt.Errorf("a role whose first word is Lower can begin with no upper-case letter: %w", ErrRole)
	case !admits:
		return fmt.Errorf("leading word %q, written %q, begins with what its start rule refuses: %w",
			role.LeadingWord, leading, ErrRole)
	case role.WrittenByName && role.Start == UpperCaseLetterOnly && role.Unwritable.holdsUpperCaseLetter(tables.caseTables):
		return fmt.Errorf("a role writes by name an upper-case letter its start rule needs: %w", ErrRole)
	case role.WrittenByName && strings.ContainsFunc(writtenCharacters, func(character rune) bool {
		return role.Unwritable.Holds(tables.caseTables, character)
	}):
		return fmt.Errorf("a role cannot hold a character it writes a name, a break or a hash with: %w", ErrRole)
	default:
		return nil
	}
}

// writtenCharacters are the characters the package writes into an identifier
// of its own accord: a character's name ("u" and lower-case hex), a break's or
// an escape's "_", and a hash's hex digits, upper-cased where its position is.
const writtenCharacters = "u_0123456789abcdefABCDEF"

// holdsUpperCaseLetter reports whether the set holds any upper-case letter of
// the tables.
func (set RuneSet) holdsUpperCaseLetter(caseTables CaseTables) bool {
	if slices.Contains(set.categories, UpperCaseLetter) || slices.Contains(set.categories, Letter) {
		return true
	}
	for _, span := range set.ranges {
		index, _ := slices.BinarySearchFunc(caseTables.upperCaseLetters, span.First, compareRange)
		if index < len(caseTables.upperCaseLetters) && caseTables.upperCaseLetters[index].First <= span.Last {
			return true
		}
	}
	return false
}

// Rendered is a name rendered for a role, or as a path segment.
type Rendered struct {
	// Identifier is the name, bare: never quoted.
	Identifier string
	// Unshortened is the identifier as written before the cap, which Resolve
	// leaves as it is.
	Unshortened string
	// Inferred lists InferredLeadingWord, InferredAcronyms,
	// InferredCharacterNames and InferredShortened where each shaped the
	// identifier, in that order.
	Inferred ir.Inferred
	// HoldsUnwritable is whether the identifier keeps a character the role
	// cannot hold as it is, so a target quoting such a name quotes this one.
	HoldsUnwritable bool
	// Suffixed is whether Resolve gave the identifier a collision's suffix.
	Suffixed bool
}

// The heuristics that shape an identifier beside InferredCharacterNames, each
// marked in Rendered.Inferred (docs/emitters/refine/naming.md).
const (
	// InferredLeadingWord marks an identifier led by its role's leading word.
	InferredLeadingWord ir.Inferred = "leading-word"
	// InferredAcronyms marks an identifier an acronym's entry wrote a word of.
	InferredAcronyms ir.Inferred = "acronyms"
	// InferredShortened marks an identifier cut to its cap.
	InferredShortened ir.Inferred = "shortened"
)

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"fmt"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// StartRule is what an identifier of a role may begin with. Its zero names no
// rule, and Role.Validate refuses it. No function changes one, so it is safe
// for concurrent use.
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

// ByteLimit is how many bytes of UTF-8 a name written into a path may take
// (docs/emitters/refine/naming.md). NewByteLimit builds one; the zero
// ByteLimit caps nothing. No function changes one, so it is safe for
// concurrent use.
type ByteLimit struct {
	bytes int
}

// smallestLimit is the room a cut name needs: one character written by its
// name, at most seven bytes ("u10ffff"), the "_" before a hash, and the hash's
// eight digits.
const smallestLimit = 16

// NewByteLimit returns the byte limit of bytes, refusing, with
// [ErrInvalidRole], one too small to hold a character beside a hash.
func NewByteLimit(bytes int) (ByteLimit, error) {
	if bytes < smallestLimit {
		return ByteLimit{}, fmt.Errorf("a byte limit of %d bytes has no room for a character and a hash, %d at least: %w",
			bytes, smallestLimit, ErrInvalidRole)
	}
	return ByteLimit{bytes: bytes}, nil
}

// Role is the data a target states for one identifier role: a type, a field, a
// method, a constant, a parameter (docs/emitters/refine/naming.md). No function
// changes one, so it is safe for concurrent use.
type Role struct {
	// Convention is how the role cases and joins a name's words.
	Convention Convention
	// LeadingWord is the word put before an identifier that would begin with
	// what Start refuses: one word in the IR's neutral form.
	LeadingWord string
	// Unwritable is what an identifier of the role cannot hold as it is.
	Unwritable RuneSet
	// MaxPathBytes is the byte limit on an identifier the target writes into a
	// path; the zero ByteLimit is a role written into no path.
	MaxPathBytes ByteLimit
	// Start is what an identifier of the role may begin with.
	Start StartRule
	// WrittenByName is whether each character Unwritable holds is written by
	// its name, or kept for the target to quote.
	WrittenByName bool
}

// Validate refuses a role no name can be rendered by, with [ErrInvalidRole],
// so a target finds its mistake when it is configured: the zero tables (with
// [ErrInvalidTables]), a convention leaving a break unmarked or outside the
// vocabulary, a start rule outside it, a leading word that is not one word in
// the IR's neutral form or that, cased as the first word, fails the start rule,
// a Lower first word beside UpperCaseLetterOnly, one writing by name an
// upper-case letter that rule needs, and one that cannot hold a character the
// package writes.
func (role Role) Validate(tables Tables) error {
	if err := checkTables(tables); err != nil {
		return err
	}
	if err := checkConvention(role.Convention); err != nil {
		return err
	}
	if !isOneNeutralWord(role.LeadingWord) {
		return fmt.Errorf("leading word %q is not one word in the IR's neutral form: %w", role.LeadingWord, ErrInvalidRole)
	}
	leading, _ := casedWord(Word{Canonical: role.LeadingWord}, role.Convention.First, false /* preserveSourceCase */, tables)
	admits, known := role.Start.admits(firstRune(leading), tables.caseTables)
	switch {
	case !known:
		return fmt.Errorf("start rule %d is neither NoDigitOrMark nor UpperCaseLetterOnly: %w", role.Start, ErrInvalidRole)
	case role.Start == UpperCaseLetterOnly && role.Convention.First == Lower:
		return fmt.Errorf("a role whose first word is Lower can begin with no upper-case letter: %w", ErrInvalidRole)
	case !admits:
		return fmt.Errorf("leading word %q, written %q, begins with what its start rule refuses: %w",
			role.LeadingWord, leading, ErrInvalidRole)
	default:
		return role.checkWrittenCharacters(tables.caseTables)
	}
}

// checkWrittenCharacters refuses a role whose Unwritable holds a character the
// package writes into an identifier of its own accord: "_" and a digit, which
// an escape and a suffix write after the identifier is rendered, so a target
// quoting by NeedsQuoting would leave them unquoted; and, where the role
// writes by name, "u" and a hex letter, which a character's name and a hash
// write, and an upper-case letter UpperCaseLetterOnly needs.
func (role Role) checkWrittenCharacters(caseTables CaseTables) error {
	if role.WrittenByName && role.Start == UpperCaseLetterOnly {
		if letter, held := role.Unwritable.upperCaseLetter(caseTables); held {
			return fmt.Errorf("a role writes by name %U, an upper-case letter its start rule needs: %w", letter, ErrInvalidRole)
		}
	}
	written := suffixCharacters
	if role.WrittenByName {
		written += byNameCharacters
	}
	for _, character := range written {
		if role.Unwritable.Contains(caseTables, character) {
			return fmt.Errorf("a role cannot hold %U, which the package writes into its identifiers: %w", character, ErrInvalidRole)
		}
	}
	return nil
}

// The characters the package writes into an identifier of its own accord:
// suffixCharacters in every role, by a break, an escape or a suffix, and
// byNameCharacters, beside them, by a character's name and a hash.
const (
	suffixCharacters = "_0123456789"
	byNameCharacters = "uabcdefABCDEF"
)

// upperCaseLetter returns an upper-case letter of the tables the set holds,
// the lowest of its categories' or else of its first range meeting one, and
// whether it holds any. The tables hold an upper-case letter, as
// parseCaseTables refuses them otherwise.
func (set RuneSet) upperCaseLetter(caseTables CaseTables) (rune, bool) {
	letters := caseTables.upperCaseLetters
	if slices.Contains(set.categories, UpperCaseLetter) || slices.Contains(set.categories, Letter) {
		return letters[0].First, true
	}
	for _, span := range set.ranges {
		index, _ := slices.BinarySearchFunc(letters, span.First, compareRange)
		if index < len(letters) && letters[index].First <= span.Last {
			return max(span.First, letters[index].First), true
		}
	}
	return 0, false
}

// Rendered is a name rendered for a role, or as a path segment. No function
// changes one, so it is safe for concurrent use.
type Rendered struct {
	// Identifier is the name, bare: never quoted.
	Identifier string
	// Unshortened is the identifier as written before the byte limit, which
	// Resolve leaves as it is.
	Unshortened string
	// Inferred lists InferredLeadingWord, InferredAcronyms,
	// InferredCharacterNames and InferredShortened where each shaped the
	// identifier, in that order.
	Inferred ir.Inferred
	// NeedsQuoting is whether the identifier keeps a character the role
	// cannot hold as it is, so a target quoting such a name quotes this one.
	NeedsQuoting bool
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
	// InferredShortened marks an identifier cut to its byte limit.
	InferredShortened ir.Inferred = "shortened"
)

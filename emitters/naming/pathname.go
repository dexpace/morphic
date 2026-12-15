// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathfold"
)

// PathRole is the data a target states for a name it writes as a path segment
// apart from any identifier, as Go names a package's directory and a file
// (docs/emitters/refine/naming.md).
type PathRole struct {
	// LeadingWord is the word put before a name that would begin with a digit
	// or a mark, one word in the IR's neutral form, or "" to lead nothing, as
	// Go's file names take none.
	LeadingWord string
	// Cap is the cap on the segment; the zero Cap caps nothing.
	Cap Cap
}

// Validate refuses a path role no name can be rendered by: the zero tables,
// and a leading word that is not one word in the IR's neutral form or that,
// folded, begins with a digit or a mark.
func (role PathRole) Validate(tables Tables) error {
	if err := checkTables(tables); err != nil {
		return err
	}
	if role.LeadingWord == "" {
		return nil
	}
	if !isOneNeutralWord(role.LeadingWord) || beginsWithDigitOrMark(pathfold.Fold(role.LeadingWord), tables.caseTables) {
		return fmt.Errorf("path leading word %q is not one word of the IR's neutral form beginning with a letter: %w",
			role.LeadingWord, ErrRole)
	}
	return nil
}

// PathName renders name as a path segment names it, one rendering for every
// target (docs/emitters/refine/naming.md): the words joined with no separator
// and folded by the path fold; led by the role's folded word where it would
// begin with a digit or a mark; each character outside a-z and 0-9 written by
// its name; and past the cap its first bytes, the cap less eight, and the
// first eight hex digits of the SHA-256 of the whole. HoldsUnwritable is
// always false. It refuses what PathRole.Validate refuses and words
// checkWords refuses.
func PathName(name Name, role PathRole, tables Tables) (Rendered, error) {
	if err := role.Validate(tables); err != nil {
		return Rendered{}, err
	}
	if err := checkWords(name.Words); err != nil {
		return Rendered{}, err
	}
	var joined strings.Builder
	for _, word := range name.Words {
		joined.WriteString(word.Canonical)
	}
	folded := pathfold.Fold(joined.String())
	led := role.LeadingWord != "" && beginsWithDigitOrMark(folded, tables.caseTables)
	if led {
		folded = pathfold.Fold(role.LeadingWord) + folded
	}
	written, byName := writePathSegment(folded)
	identifier, shortened := written, role.Cap.bytes != 0 && len(written) > role.Cap.bytes
	if shortened {
		digest := sha256.Sum256([]byte(written))
		identifier = written[:role.Cap.bytes-hashDigits] + hex.EncodeToString(digest[:])[:hashDigits]
	}
	return Rendered{
		Identifier:  identifier,
		Unshortened: written,
		Inferred: ir.JoinInferred(inferredIf(led, InferredLeadingWord), name.Inferred,
			inferredIf(byName, InferredCharacterNames), inferredIf(shortened, InferredShortened)),
	}, nil
}

// beginsWithDigitOrMark reports whether text begins with what the tables put
// in Digit or Mark.
func beginsWithDigitOrMark(text string, caseTables CaseTables) bool {
	first := firstRune(text)
	return caseTables.Is(Digit, first) || caseTables.Is(Mark, first)
}

// writePathSegment writes each character of folded outside a-z and 0-9 by its
// name, so the segment is ASCII, and reports whether one was.
func writePathSegment(folded string) (string, bool) {
	var builder strings.Builder
	builder.Grow(len(folded))
	byName := false
	for _, character := range folded {
		if 'a' <= character && character <= 'z' || '0' <= character && character <= '9' {
			builder.WriteRune(character)
			continue
		}
		builder.WriteString(writtenByName(character))
		byName = true
	}
	return builder.String(), byName
}

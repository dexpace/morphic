// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"fmt"
	"strings"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathfold"
)

// PathRole is the data a target states for a name it writes as a path segment
// apart from any identifier, as Go names a package's directory and a file
// (docs/emitters/refine/naming.md). No function changes one, so it is safe for
// concurrent use.
type PathRole struct {
	// LeadingWord is the word put before a name that would begin with a digit
	// or a mark, one word in the IR's neutral form, or "" to lead nothing, as
	// Go's file names take none.
	LeadingWord string
	// MaxBytes is the byte limit on the segment; the zero ByteLimit caps
	// nothing.
	MaxBytes ByteLimit
}

// Validate refuses a path role no name can be rendered by: the zero tables,
// with [ErrInvalidTables], and, with [ErrInvalidRole], a leading word that is
// not one word in the IR's neutral form or that, folded, begins with a digit
// or a mark.
func (role PathRole) Validate(tables Tables) error {
	if err := checkTables(tables); err != nil {
		return err
	}
	if role.LeadingWord == "" {
		return nil
	}
	if !isOneNeutralWord(role.LeadingWord) || tables.caseTables.isDigitOrMark(firstRune(pathfold.Fold(role.LeadingWord))) {
		return fmt.Errorf("path leading word %q is not one word of the IR's neutral form beginning with a letter: %w",
			role.LeadingWord, ErrInvalidRole)
	}
	return nil
}

// RenderPathSegment renders name as a path segment names it, one rendering for
// every target (docs/emitters/refine/naming.md): the words joined with no
// separator and folded by the path fold; led by the role's folded word where
// it would begin with a digit or a mark; each character outside a-z and 0-9
// written by its name; and past the byte limit its first bytes, the limit less
// eight, and the first eight hex digits of the SHA-256 of the whole.
// NeedsQuoting is always false. It refuses what PathRole.Validate refuses and,
// with [ErrUnrenderableName], a name Render would refuse for its words.
func RenderPathSegment(name Name, role PathRole, tables Tables) (Rendered, error) {
	// Linear in the words. TestRenderPathSegment_CostIsLinearInTheWords holds
	// the bytes it allocates to that, so work allocating nothing is held by no
	// test.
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
	led := role.LeadingWord != "" && tables.caseTables.isDigitOrMark(firstRune(folded))
	if led {
		folded = pathfold.Fold(role.LeadingWord) + folded
	}
	written, byName := writePathSegment(folded)
	identifier, shortened := written, role.MaxBytes.bytes != 0 && len(written) > role.MaxBytes.bytes
	if shortened {
		identifier = written[:role.MaxBytes.bytes-hashDigits] + hashOf(written)
	}
	return Rendered{
		Identifier:  identifier,
		Unshortened: written,
		Inferred: ir.JoinInferred(inferredIf(led, InferredLeadingWord), name.Inferred,
			inferredIf(byName, InferredCharacterNames), inferredIf(shortened, InferredShortened)),
	}, nil
}

// writePathSegment writes each character of folded outside a-z and 0-9 by its
// name, so the segment is ASCII, and reports whether one was. No "_" reaches
// it: a neutral word holds none, and the path fold writes none.
func writePathSegment(folded string) (string, bool) {
	var builder strings.Builder
	builder.Grow(len(folded))
	byName := false
	for _, character := range folded {
		if 'a' <= character && character <= 'z' || '0' <= character && character <= '9' {
			builder.WriteRune(character)
			continue
		}
		builder.WriteString(characterName(character))
		byName = true
	}
	return builder.String(), byName
}

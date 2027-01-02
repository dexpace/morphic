// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// Word is one word of a name: its neutral form and the source's spelling of it.
// No function changes one, so it is safe for concurrent use.
type Word struct {
	// Canonical is the word as Naming.Canonical holds it: the boundaries,
	// never derived again.
	Canonical string
	// Source is that word as Naming.Source spells it, letter case kept, or ""
	// where the name has no spelling.
	Source string
}

// Name is what a target renders an entity's identifiers from. No function
// changes one, so it is safe for concurrent use.
type Name struct {
	// Neutral is Canonical, else Hint, else Source, an owner path's joined with
	// "_": what tells two names apart where they render alike.
	Neutral string
	// Inferred is InferredCharacterNames where the words are the characters'
	// names of a name with none, and empty otherwise.
	Inferred ir.Inferred
	// Words are the name's words, each beside its spelling where it has one.
	Words []Word
	// FromHint is whether the words are the IR's hint or an owner path's, a
	// name no source declared.
	FromHint bool
}

// InferredCharacterNames marks a name whose words its characters' names give,
// or one holding a character written by its name.
const InferredCharacterNames ir.Inferred = "character-names"

// FromIR is the one reading of a Naming every target renders from
// (docs/emitters/refine/naming.md): its Canonical words, each beside its
// spelling where Source derives them, else its Hint's, else the names of its
// Source's characters. It refuses, with [ErrUnrenderableName], a Naming with
// no name, and a Source holding a word character with no words beside it,
// which the grammar would have derived.
func FromIR(name ir.Naming, tables Tables) (Name, error) {
	if err := checkTables(tables); err != nil {
		return Name{}, err
	}
	switch {
	case name.Canonical != "":
		return Name{Words: spelledWords(name.Canonical, name.Source), Neutral: name.Canonical}, nil
	case name.Hint != "":
		return Name{Words: unspelledWords(name.Hint), Neutral: name.Hint, FromHint: true}, nil
	case name.Source != "" && ir.CanonicalWords(name.Source) == "":
		words := characterWords(name.Source, tables.characterNames)
		return Name{Words: words, Neutral: name.Source, Inferred: InferredCharacterNames}, nil
	case name.Source != "":
		return Name{}, fmt.Errorf("source %q holds words its naming does not: %w", name.Source, ErrUnrenderableName)
	default:
		return Name{}, fmt.Errorf("naming holds no name: %w", ErrUnrenderableName)
	}
}

// FromOwnerPath is the name of an anonymous type, given by its owner path
// (docs/emitters/refine/naming.md#anonymous-type-names): the words of each
// Naming along it as FromIR reads them, in turn. It is no name the source
// declares, so it is marked as a hint's. It refuses, with
// [ErrUnrenderableName], an empty path and one holding a Naming FromIR refuses.
func FromOwnerPath(path []ir.Naming, tables Tables) (Name, error) {
	if len(path) == 0 {
		return Name{}, fmt.Errorf("an owner path holds no naming: %w", ErrUnrenderableName)
	}
	joined := Name{FromHint: true}
	neutral := make([]string, len(path))
	for i, naming := range path {
		name, err := FromIR(naming, tables)
		if err != nil {
			return Name{}, fmt.Errorf("name %d of an owner path: %w", i, err)
		}
		joined.Words = append(joined.Words, name.Words...)
		joined.Inferred = ir.JoinInferred(joined.Inferred, name.Inferred)
		neutral[i] = name.Neutral
	}
	joined.Neutral = strings.Join(neutral, "_")
	return joined, nil
}

// Extended returns name with words added, the words a declaration adds to its
// type's name (docs/emitters/plan/types.md, ProjectedShape.NameSuffix), each
// one word in the IR's neutral form and unspelled. Its Words are a slice of its
// own, so two names extended from one share nothing. It refuses, with
// [ErrUnrenderableName], a name with no words or no neutral name, no words
// added, and a word that is not one.
func (name Name) Extended(words []string) (Name, error) {
	if len(name.Words) == 0 || name.Neutral == "" {
		return Name{}, fmt.Errorf("a name with no words or no neutral name is extended: %w", ErrUnrenderableName)
	}
	if len(words) == 0 {
		return Name{}, fmt.Errorf("a name is extended by no words: %w", ErrUnrenderableName)
	}
	extended := slices.Clone(name.Words)
	for _, word := range words {
		if !isOneNeutralWord(word) {
			return Name{}, fmt.Errorf("%q is not one word in the IR's neutral form: %w", word, ErrUnrenderableName)
		}
		extended = append(extended, Word{Canonical: word})
	}
	neutral := name.Neutral + "_" + strings.Join(words, "_")
	return Name{Words: extended, Neutral: neutral, Inferred: name.Inferred, FromHint: name.FromHint}, nil
}

// spelledWords splits canonical into its words, each beside its spelling in
// source where the grammar derives canonical from source, and unspelled
// otherwise: a name the grammar does not derive is not guessed at.
func spelledWords(canonical, source string) []Word {
	words := unspelledWords(canonical)
	if !ir.HasCanonicalWords(source, canonical) {
		return words
	}
	spellings := slices.Collect(ir.SourceWords(source))
	for i := range min(len(words), len(spellings)) {
		words[i].Source = spellings[i]
	}
	return words
}

// unspelledWords splits a lower_snake word sequence into its words, with no
// spelling.
func unspelledWords(sequence string) []Word {
	parts := strings.Split(sequence, "_")
	words := make([]Word, len(parts))
	for i, part := range parts {
		words[i].Canonical = part
	}
	return words
}

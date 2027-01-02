// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import "fmt"

// WordCase is how a position writes a word. Its zero names no case, and
// Role.Validate refuses it. No function changes one, so it is safe for
// concurrent use.
type WordCase uint8

const (
	// Lower writes the word as its neutral form holds it.
	Lower WordCase = iota + 1
	// Upper upper-cases every letter of the word.
	Upper
	// Capital writes the word as an acronym's entry says, else as the source
	// spells it where the convention reads spellings, else as its neutral form
	// holds it, its first letter upper-cased.
	Capital
)

// valid reports whether wordCase is one of the three.
func (wordCase WordCase) valid() bool {
	switch wordCase {
	case Lower, Upper, Capital:
		return true
	default:
		return false
	}
}

// Convention is how a role cases a name's words and marks each break between
// two of them (docs/emitters/refine/naming.md). No function changes one, so it
// is safe for concurrent use.
type Convention struct {
	// Separator is what stands between two words: "" or "_".
	Separator string
	// First is the first word's case, Rest every other's.
	First, Rest WordCase
	// PreserveSourceCase is whether a Capital position reads a word's source
	// spelling for its letter case.
	PreserveSourceCase bool
}

// checkConvention refuses a convention outside the vocabulary, and one that
// leaves a break between two words unmarked: joining them with "" where Rest
// is not Capital, or where First is Upper, since ABC and Def make ABCDef.
func checkConvention(convention Convention) error {
	if !convention.First.valid() || !convention.Rest.valid() {
		return fmt.Errorf("convention's cases %d and %d are not both Lower, Upper or Capital: %w",
			convention.First, convention.Rest, ErrInvalidRole)
	}
	switch convention.Separator {
	case "_":
		return nil
	case "":
		if convention.Rest != Capital || convention.First == Upper {
			return fmt.Errorf("convention with no separator, first case %d and other case %d, leaves a break unmarked: %w",
				convention.First, convention.Rest, ErrInvalidRole)
		}
		return nil
	default:
		return fmt.Errorf("convention's separator %q is neither \"\" nor \"_\": %w", convention.Separator, ErrInvalidRole)
	}
}

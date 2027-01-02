// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"cmp"
	"fmt"
	"slices"
)

// RuneRange is the characters from First to Last, both included. No function
// changes one, so it is safe for concurrent use.
type RuneRange struct {
	First, Last rune
}

// RuneSet is a set of characters as data: those the case tables put in some
// categories, and those some ranges hold, such as what a role cannot write
// (docs/emitters/refine/naming.md). NewRuneSet builds one; the zero RuneSet
// holds no character. Nothing changes one once built, so it is safe for
// concurrent use.
type RuneSet struct {
	categories []Category  // sorted, each once
	ranges     []RuneRange // sorted, none touching another
}

// NewRuneSet returns the set of the characters in categories or in ranges. It
// refuses, with [ErrInvalidRole], a category outside the four and a range
// outside Unicode or ending before it starts, and keeps neither argument, so
// the caller's slices stay its own.
func NewRuneSet(categories []Category, ranges []RuneRange) (RuneSet, error) {
	for _, category := range categories {
		if !category.valid() {
			return RuneSet{}, fmt.Errorf("rune set names category %d, none of the four: %w", category, ErrInvalidRole)
		}
	}
	for _, span := range ranges {
		if !inUnicode(span.First) || !inUnicode(span.Last) {
			return RuneSet{}, fmt.Errorf("rune set range %U..%U is outside Unicode: %w", span.First, span.Last, ErrInvalidRole)
		}
		if span.First > span.Last {
			return RuneSet{}, fmt.Errorf("rune set range %U..%U ends before it starts: %w", span.First, span.Last, ErrInvalidRole)
		}
	}
	// Sorted, each category once and touching ranges merged, the set is as
	// small as it can be; Contains answers as it would without that.
	return RuneSet{categories: slices.Compact(slices.Sorted(slices.Values(categories))), ranges: mergeRanges(ranges)}, nil
}

// Contains reports whether the set contains character: tables put it in one of
// the set's categories, or one of its ranges holds it.
func (set RuneSet) Contains(tables CaseTables, character rune) bool {
	for _, category := range set.categories {
		if tables.Is(category, character) {
			return true
		}
	}
	return holds(set.ranges, character)
}

// mergeRanges returns ranges sorted, with each that overlaps or touches another
// made one with it, in a slice of its own.
func mergeRanges(ranges []RuneRange) []RuneRange {
	sorted := slices.SortedFunc(slices.Values(ranges), func(left, right RuneRange) int {
		return cmp.Compare(left.First, right.First)
	})
	merged := sorted[:0]
	for _, span := range sorted {
		if count := len(merged); count > 0 && merged[count-1].Last >= span.First-1 {
			merged[count-1].Last = max(merged[count-1].Last, span.Last)
			continue
		}
		merged = append(merged, span)
	}
	return merged
}

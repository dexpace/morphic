// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pathfold

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// combiningGraphemeJoiner is U+034F, which norm.NFD writes after 30 characters
// in a row that it counts as non-starters.
const combiningGraphemeJoiner = "\u034f"

// Fold returns name folded as a case-insensitive, normalization-insensitive
// file system compares paths: canonical decomposition (NFD) of the whole name,
// simple upper-casing of each rune, then Unicode full case folding
// (docs/emitters/emit/rules.md).
//
// The decomposition is whole: marks are ordered across a cut norm.NFD makes in
// a long run.
//
// Any byte that is not valid UTF-8 is read as U+FFFD, joining rather than
// splitting invalid spellings; [ValidateSegment] refuses such segments.
func Fold(name string) string {
	// Build the caser per call: a cases.Caser holds transform state and is not
	// safe to share across goroutines.
	return cases.Fold().String(strings.Map(unicode.ToUpper, Decompose(name)))
}

// decomposeStreamSafe returns name as norm.NFD decomposes it and whether that
// cut a run: norm.NFD writes a U+034F after 30 characters in a row it counts as
// non-starters, the combining marks and some characters of class zero, and
// orders no mark across one. It removes none, so a decomposition holding none
// cut nothing and name is not counted.
func decomposeStreamSafe(name string) (decomposed string, cut bool) {
	decomposed = norm.NFD.String(name)
	written := strings.Count(decomposed, combiningGraphemeJoiner)
	if written == 0 {
		return decomposed, false
	}
	return decomposed, written != strings.Count(name, combiningGraphemeJoiner)
}

// Decompose returns name's canonical decomposition (NFD), whole: a name
// norm.NFD cuts is decomposed again with no cut, since APFS orders a run of 31
// marks. Two names with one decomposition differ in normalization alone, which
// a volume may or may not join, so the write plan asks the volume as well
// (docs/emitters/write-integrate.md).
func Decompose(name string) string {
	if !utf8.ValidString(name) {
		// norm.NFD can leave the character after an invalid byte undecomposed,
		// as after a four-byte lead (F0 to F7) with fewer than three bytes left,
		// so each byte that is not UTF-8 is first read as U+FFFD, one per byte,
		// as ranging over name reads it.
		name = string([]rune(name))
	}
	decomposed, cut := decomposeStreamSafe(name)
	if !cut {
		return decomposed
	}
	return decomposeUncut(name)
}

// decomposeUncut decomposes each character of name alone, which is too short
// for norm.NFD to cut, then puts each run of marks in canonical order: sorted
// by combining class, marks of one class keeping their order.
func decomposeUncut(name string) string {
	characters := make([]rune, 0, len(name))
	for _, character := range name {
		characters = append(characters, []rune(norm.NFD.String(string(character)))...)
	}
	for start := 0; start < len(characters); {
		end := start
		for end < len(characters) && combiningClass(characters[end]) != 0 {
			end++
		}
		slices.SortStableFunc(characters[start:end], func(left, right rune) int {
			return cmp.Compare(combiningClass(left), combiningClass(right))
		})
		start = end + 1
	}
	return string(characters)
}

// combiningClass returns character's canonical combining class, which is zero
// for a starter.
func combiningClass(character rune) uint8 {
	return norm.NFD.PropertiesString(string(character)).CCC()
}

// longestMarkRun returns the most combining marks name holds in a row: the
// characters of a non-zero canonical combining class, counted in its canonical
// decomposition, where a letter composed with a mark adds one.
func longestMarkRun(name string) int {
	longest, run := 0, 0
	for _, character := range Decompose(name) {
		if combiningClass(character) == 0 {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return longest
}

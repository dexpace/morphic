// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"iter"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Naming carries the identity of a named entity as words, never as a cased
// identifier: emitters apply casing, acronym policy, and reserved-word escaping
// (docs/ir/naming.md). Anonymous (hoisted) types have an empty Source and a
// Hint.
//
// At least one of Source, Canonical and Hint is set. A Naming with all three
// empty names the entity to nobody, and every neutrality rule is vacuously true
// of it, so irverify reports it as ir/naming-absent.
type Naming struct {
	// Source is the name exactly as written in the spec ("user_id", a $ref
	// name, a GraphQL field).
	Source string `json:"source,omitempty"`
	// Canonical is the IR-normalized identifier in neutral form: lower_snake
	// words with no casing opinions. A word is letters and digits (plus the
	// combining marks belonging to them), none of them default-ignorable; every
	// other character in the source name separates two words rather than
	// surviving into the sequence.
	Canonical string `json:"canonical,omitempty"`
	// Hint is a context-derived suggestion for an entity with no source name to
	// render: a hoisted anonymous type (e.g. "connection_domain"), or one the
	// source named with the empty string. It is in the same neutral form as
	// Canonical and for the same reason — it is the only name such an entity
	// has of its own, so an emitter renders identifiers from it, an anonymous
	// type's among the names of its owner path (docs/ir/derived-facts.md) —
	// however the position it was derived from was spelled.
	Hint string `json:"hint,omitempty"`
	// Aliases are alternate names for schema-resolution matching (Avro
	// aliases). Versionless: rename history tied to version labels lives in
	// Availability.RenamedFrom.
	//
	// An alias is verbatim like Source, not neutral like Canonical: it is
	// matched against a name another schema wrote, so casing and punctuation
	// are the value ("com.example.User"). irverify holds an entry only to what
	// needs no grammar: something visible, valid UTF-8, no repeat of another
	// entry or of Source (docs/ir/naming.md).
	//
	// A source declaring a blank or repeated entry is recorded once in a
	// Diagnostic, not carried through. Dropping it loses no name, so it is not
	// the lossy flattening invariant #2 forbids.
	Aliases []string `json:"aliases,omitempty"`
}

// EmptyNameHint is the hint minted for an entity the source left unnamed: an
// enum member whose value is "", a property or component keyed by it, a tag
// declared as "". Each is a legal document an emitter still has to render an
// identifier for, and a Naming with every channel empty gives it nothing
// (GitHub #251).
//
// It is one neutral word rather than a positional index, which would say where
// but not what; emitters resolve colliding names
// (docs/emitters/refine/naming.md). Minting it is not an inference under
// invariant 6: Hint already carries names no source wrote, like "variant_0" for
// a bare oneOf branch.
const EmptyNameHint = "empty"

// NamingFor builds the neutral Naming of a name the source declares: the
// spelling it used, plus the canonical word sequence derived from it.
//
// Use it wherever a source name becomes an IR name. The pairing is the
// invariant: a Source with no Canonical leaves an emitter to segment the
// spelling itself, the casing decision invariant 4 moves out of the compilers.
//
// An empty name declares no spelling to pair, so it yields [EmptyNameHint]
// instead. A spelling of only non-word characters ("***") keeps its Source and
// canonicalizes to no words, a name an emitter can still escape from.
func NamingFor(source string) Naming {
	if source == "" {
		return Naming{Hint: EmptyNameHint}
	}
	return Naming{Source: source, Canonical: CanonicalWords(source)}
}

// CanonicalWords renders name as the neutral lower_snake word sequence
// ir.Naming.Canonical promises: it splits on every non-word rune and on
// camel-case and letter/digit boundaries, lowercases, and joins with "_"
// (docs/ir/naming.md). Acronym and casing policy are the emitter's. A name with
// no word rune ("***") canonicalizes to "", and a canonical name is returned as
// it is, allocating nothing.
//
// The grammar lives here, not in the compiler framework, because Canonical is
// ABI. A Document from outside this repository's compilers is held by irverify
// alone, and as a Layer 0 package it can recompute a canonical from the source
// beside it because the grammar is here (GitHub #163).
func CanonicalWords(name string) string {
	if len(name) > stackRendering/2 {
		return canonicalWordsExactly(name)
	}
	// Rendered on the stack, so the string is the one allocation.
	var buf [stackRendering]byte
	words := buf[:0]
	for character := range canonicalRunes(name) {
		words = utf8.AppendRune(words, character)
	}
	if string(words) == name {
		return name
	}
	return string(words)
}

// stackRendering is how many bytes CanonicalWords renders a name into on the
// stack. A name renders in at most twice its length, as
// TestCanonicalWords_RendersInAtMostTwiceItsLength holds of every rune, so one
// of up to half of it fits there; a longer name takes canonicalWordsExactly.
const stackRendering = 256

// canonicalWordsExactly is CanonicalWords for a name whose canonical form could
// outgrow the stack. It reads name three times, to see whether it is canonical
// already, to size the result and to write it, so the result is still the one
// allocation.
func canonicalWordsExactly(name string) string {
	if HasCanonicalWords(name, name) {
		return name
	}
	size := 0
	for character := range canonicalRunes(name) {
		size += utf8.RuneLen(character)
	}
	var builder strings.Builder
	builder.Grow(size)
	for character := range canonicalRunes(name) {
		builder.WriteRune(character)
	}
	return builder.String()
}

// HasCanonicalWords reports whether words is CanonicalWords(name). It compares
// as it reads name, building no canonical form, so it allocates nothing:
// irverify asks it of every Naming that carries a source.
func HasCanonicalWords(name, words string) bool {
	rest := words
	for character := range canonicalRunes(name) {
		// An empty or undecodable rest reads as RuneError, which no canonical
		// rune is: it is no letter, digit or mark, nor any one's lowercase.
		got, size := utf8.DecodeRuneInString(rest)
		if got != character {
			return false
		}
		rest = rest[size:]
	}
	return rest == ""
}

// canonicalRunes yields the runes of CanonicalWords(name) in order: each word
// rune lowercased, and "_" between two words. Lowercasing rune by rune is what
// strings.ToLower does to a valid string, and a word holds only runes that
// decoded. It is the one rendering of the grammar's words, which
// CanonicalWords and HasCanonicalWords both read.
func canonicalRunes(name string) iter.Seq[rune] {
	return func(yield func(rune) bool) {
		first := true
		for word := range SourceWords(name) {
			if !first && !yield('_') {
				return
			}
			first = false
			for _, character := range word {
				if !yield(unicode.ToLower(character)) {
					return
				}
			}
		}
	}
}

// SourceWords yields the words the grammar reads in name, each as name spells
// it: a run of word runes ended by a non-word rune, by a camel-case or
// letter/digit boundary, or by the end of name. Each word is a substring of
// name, so reading one allocates nothing.
//
// It is the grammar's one reading of a name, which [CanonicalWords] and
// [HasCanonicalWords] render, so an emitter reading source spellings cannot
// segment a name differently.
func SourceWords(name string) iter.Seq[string] {
	return func(yield func(string) bool) {
		start, inWord := 0, false
		var prev rune
		for i := 0; i < len(name); {
			// A byte that does not decode reads as RuneError, which is no word
			// rune, so it separates.
			character, size := utf8.DecodeRuneInString(name[i:])
			switch {
			case !IsWordRune(character):
				if inWord && !yield(name[start:i]) {
					return
				}
				inWord = false
			case !inWord:
				start, inWord = i, true
			case wordBoundary(prev, character, name[i+size:]):
				if !yield(name[start:i]) {
					return
				}
				start = i
			}
			prev = character
			i += size
		}
		if inWord {
			yield(name[start:])
		}
	}
}

// IsWordRune reports whether character belongs to a word rather than separating
// two. Letters and digits are word characters, and a combining mark belongs to
// the letter it follows: a decomposed "é" is one letter written as two runes.
// One that is default-ignorable (IsDefaultIgnorable), such as a variation
// selector or the Hangul filler U+3164, renders as nothing, so it separates
// too.
//
// So the result is a word sequence whatever the source spelled the boundary
// as: a dot, a slash, brackets, _, - or a space. No ASCII rune is
// default-ignorable, which spares the common case the tables.
func IsWordRune(character rune) bool {
	return (unicode.IsLetter(character) || unicode.IsDigit(character) || unicode.IsMark(character)) &&
		(character < utf8.RuneSelf || !IsDefaultIgnorable(character))
}

// IsDefaultIgnorable reports whether character is a
// Default_Ignorable_Code_Point: a character that renders as nothing where a
// renderer does not support it. The word grammar separates on one (IsWordRune),
// and irverify's blank rules take one as invisible.
//
// Package unicode has no table for the property, so it is built from its
// terms as DerivedCoreProperties.txt defines it: Other_Default_Ignorable_Code_Point,
// Cf and Variation_Selector, less Prepended_Concatenation_Mark and the two
// ranges unicode lacks a table for, the interlinear annotation characters and
// the Egyptian hieroglyph format controls, which are Cf and render. White_Space
// is subtracted too, and no rune of it is in any term (GitHub #832).
func IsDefaultIgnorable(character rune) bool {
	// The Cf ranges Unicode 17.0.0 takes out of Default_Ignorable_Code_Point that
	// package unicode has no table for: U+FFF9..U+FFFB and U+13430..U+1343F.
	// DerivedCoreProperties.txt's header writes the second as 13430..13440, but
	// U+13440 is Mn and in no added term, so subtracting it changes nothing.
	// TestIsDefaultIgnorable_WasSweptAgainstThisUnicode fails when a Go release
	// moves unicode.Version. Rechecking these ranges is then not enough, as
	// Unicode has changed the derivation itself between releases: rebuild this
	// from that derivation and sweep every code point against it.
	const (
		interlinearFirst, interlinearLast       = '\uFFF9', '\uFFFB'
		egyptianFormatFirst, egyptianFormatLast = '\U00013430', '\U0001343F'
	)

	interlinear := character >= interlinearFirst && character <= interlinearLast
	egyptianFormat := character >= egyptianFormatFirst && character <= egyptianFormatLast
	if interlinear || egyptianFormat || unicode.Is(unicode.Prepended_Concatenation_Mark, character) {
		return false
	}
	return unicode.Is(unicode.Cf, character) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, character) ||
		unicode.Is(unicode.Variation_Selector, character)
}

// wordBoundary reports whether a new word starts at word rune character, which
// follows word rune prev and comes before rest, the remainder of the name.
func wordBoundary(prev, character rune, rest string) bool {
	switch {
	case carriesCase(character) && (unicode.IsLower(prev) || unicode.IsDigit(prev)):
		return true // lower/digit -> Upper: "userID" -> user|ID
	case acronymTail(prev, character, rest):
		return true // acronym tail: "HTTPServer" -> HTTP|Server
	case unicode.IsLetter(prev) && unicode.IsDigit(character), unicode.IsDigit(prev) && unicode.IsLetter(character):
		return true // letter<->digit: "APIKey2" -> ...Key|2
	default:
		return false
	}
}

// acronymTail reports whether character ends a run of capitals and opens the
// next word, the S of "HTTPServer": two capitals followed by a lowercase
// letter.
//
// At least one capital must be one lowercasing changes, or the rule splits its
// own output: a boundary between runes lowercasing leaves alone survives into
// the result, and a second pass splits there again (GitHub #336). The lowercase
// letter after the pair need not be lowercase in the source — "ℤℤA" has none
// until lowercasing supplies one — so the source runes cannot settle it.
// Requiring case of both would lose ℤ_server and http_ℤerver; canonicalCases
// pins both.
func acronymTail(prev, character rune, rest string) bool {
	if !isCapital(prev) || !isCapital(character) {
		return false
	}
	if !carriesCase(prev) && !carriesCase(character) {
		return false // neither is lowercased, so the split would reappear
	}
	next, _ := utf8.DecodeRuneInString(rest) // RuneError, no lowercase letter, at the end
	return unicode.IsLower(next)
}

// carriesCase reports whether lowercasing changes character, as
// irverify.isCased asks of a whole canonical; the two must agree (GitHub #187).
// A rune the grammar splits on but lowercasing leaves alone survives into the
// output still looking like a boundary, and re-canonicalizing would split it
// again. Double-struck ℤ and ϒ are IsUpper with no lowercase form; titlecase
// letters are not IsUpper but do change.
//
// That makes the grammar a fixed point: one pass lowercases every rune that
// carries case, leaving the two case rules nothing to fire on, and the
// letter/digit rule is case-independent.
func carriesCase(character rune) bool { return unicode.ToLower(character) != character }

// isCapital reports whether character is a capital letter form — uppercase or
// titlecase. It asks about the letter's form, not a transition: ℤ belongs to a
// run of capitals whether or not lowercasing changes it, and so does a
// titlecase letter, though IsUpper reports false. acronymTail pairs it with
// carriesCase.
func isCapital(character rune) bool { return unicode.IsUpper(character) || unicode.IsTitle(character) }

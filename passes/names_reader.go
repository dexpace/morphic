// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

import (
	"cmp"
	"fmt"
	"hash/maphash"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchmap"
)

// nameReader reads one scope after another through the same buffers, which
// grow to the largest scope it reads, and keeps what each reports. A scope
// with nothing to report makes nothing of its own.
type nameReader struct {
	// entries are the names of the scope being read, in its order.
	entries []namedEntry
	// seen maps the hash of a name the scope compares to the first entry of
	// the last set read whose name has that hash. A hash is its key rather
	// than the name, since a name compared joined is not a string the scope
	// holds.
	seen scratchmap.Map[uint64, int]
	// hash makes the keys of seen, under one seed for the whole run, and
	// hashedWords holds the words it hashes with their separators left out.
	hash        maphash.Hash
	hashedWords []byte
	// later holds, for each entry, the next entry named alike, or -1 where
	// none is.
	later []int
	// last holds, for the first entry of each set, the set's last entry so
	// far, and other the first entry of the set read before it whose name has
	// the same hash, or -1.
	last, other []int
	// shared holds the first entry of each set of two or more named alike, in
	// the order their second entries were read.
	shared []int
	// wordless holds the entries whose name has no word character.
	wordless []int
	diags    []ir.Diagnostic
}

// comparison is how a scope's check tells two names with words apart, as the
// targets render the scope (docs/ir/naming.md#names-one-scope-shares).
type comparison uint8

const (
	// byWords compares the neutral words as they are.
	byWords comparison = iota
	// byJoinedWords compares the neutral words joined with no separator, so
	// set_up meets setup, for a scope a first target renders as a package's
	// name or a class file's.
	byJoinedWords
)

// namedEntry is what a scope's check reads of one entity's name: the neutral
// words a target renders it from, Canonical or else Hint, and the spelling
// Source keeps.
type namedEntry struct {
	words, source string
}

// entryFromNaming reads naming as a namedEntry.
func entryFromNaming(naming ir.Naming) namedEntry {
	words := naming.Canonical
	if words == "" {
		words = naming.Hint
	}
	return namedEntry{words: words, source: naming.Source}
}

// scope says how to report on the entries a nameReader read: what holds them,
// what they are, and how to name each.
type scope struct {
	// in is what holds the scope, such as "operation group", and id its ID;
	// in is empty for a scope the document holds. of, where set, says which
	// part of it the scope is, such as `response "200"`, for a holder with
	// several scopes of one kind.
	in, id, of string
	// one names an entry, and many several, such as "operation" and
	// "operations".
	one, many string
	// ids name the entries, in scope order: each by its ID, and a union's
	// variant, which has none, by the ID of the type it holds. It is nil for a
	// model's properties and an enum's members, named by index, as their IDs
	// hold a source key or value verbatim, control characters included. Any
	// other ID can carry one from a name too, which a message holds as written
	// and a renderer escapes (GitHub #816).
	ids []string
	// disambiguator is what a target tells entries named alike apart by, "ID"
	// where it is empty: "position" for entries holding no ID.
	disambiguator string
}

// at is where every finding of sc is reported: what holds the scope, whose ID
// no declaration order moves, unlike an entry's place in it. The message names
// the entries.
func (sc scope) at() string {
	if sc.in == "" {
		return ir.DocumentPath
	}
	return sc.id
}

// idsOf lists count IDs, the ith read through id, for a scope's report, and
// only for one.
func idsOf(count int, id func(i int) string) []string {
	ids := make([]string, count)
	for i := range ids {
		ids[i] = id(i)
	}
	return ids
}

// label names entry i within sc.
func (sc scope) label(i int) string {
	if sc.ids == nil {
		return strconv.Itoa(i)
	}
	return sc.ids[i]
}

// writeMessagePrefix writes what holds sc, as a message about it begins, or
// nothing for a scope the document holds.
func (sc scope) writeMessagePrefix(builder *strings.Builder) {
	if sc.in == "" {
		return
	}
	fmt.Fprintf(builder, "in %s %s, ", sc.in, sc.id)
	if sc.of != "" {
		fmt.Fprintf(builder, "%s, ", sc.of)
	}
}

// readScope reads count names, the ith through name, as one scope whose names
// compare under by, and reports whether it found anything to report. A name is
// read by index, never through an element's address or a generic over the
// service tree, which servicetreewrites refuses outside ir and the compilers.
func (r *nameReader) readScope(by comparison, count int, name func(i int) ir.Naming) bool {
	r.entries = r.entries[:0]
	for i := range count {
		r.entries = append(r.entries, entryFromNaming(name(i)))
	}
	return r.read(by)
}

// read finds, among r.entries, each set of two or more whose names compare
// alike under by and the entries whose name has no word character, and reports
// whether it found either. An entry with neither words nor a source names
// nothing, which irverify reports as ir/naming-absent, so it is passed over
// here.
func (r *nameReader) read(by comparison) bool {
	seen, entryCount := r.seen.Acquire(), len(r.entries)
	r.later, r.last, r.other = sized(r.later, entryCount), sized(r.last, entryCount), sized(r.other, entryCount)
	r.shared, r.wordless = r.shared[:0], r.wordless[:0]
	for i, entry := range r.entries {
		r.later[i] = -1
		if entry.words == "" {
			if entry.source == "" {
				continue
			}
			r.wordless = append(r.wordless, i)
		}
		r.place(by, seen, r.sum(by, entry), i)
	}
	return len(r.shared) > 0 || len(r.wordless) > 0
}

// sized returns slice holding length elements, reusing its array where it can.
func sized(slice []int, length int) []int {
	return slices.Grow(slice[:0], length)[:length]
}

// sum hashes the name by compares entry by: its words, joined where by joins
// them, or else its spelling.
func (r *nameReader) sum(by comparison, entry namedEntry) uint64 {
	r.hash.Reset()
	switch {
	case entry.words == "":
		r.hash.WriteString(entry.source)
	case by == byJoinedWords:
		r.hashedWords = r.hashedWords[:0]
		for i := range len(entry.words) {
			if entry.words[i] != '_' {
				r.hashedWords = append(r.hashedWords, entry.words[i])
			}
		}
		r.hash.Write(r.hashedWords)
	default:
		r.hash.WriteString(entry.words)
	}
	return r.hash.Sum64()
}

// place puts entry i, whose name hashes to sum, in the set of the entries
// before it named alike under by, or starts a set of its own where none is.
func (r *nameReader) place(by comparison, seen map[uint64]int, sum uint64, i int) {
	head, ok := seen[sum]
	if !ok {
		head = -1
	}
	if first := r.setOf(by, head, i); first >= 0 {
		if r.last[first] == first {
			r.shared = append(r.shared, first)
		}
		r.later[r.last[first]] = i
		r.last[first] = i
		return
	}
	r.last[i], r.other[i] = i, head
	seen[sum] = i
}

// setOf returns the first entry of the set whose name entry i's compares alike
// to under by, among the sets from head on that share its name's hash, or -1
// where none does. A set past the first is that of a name that differs though
// its hash agrees.
func (r *nameReader) setOf(by comparison, head, i int) int {
	for first := head; first >= 0; first = r.other[first] {
		if namesCompareEqual(by, r.entries[first], r.entries[i]) {
			return first
		}
	}
	return -1
}

// namesCompareEqual reports whether by compares the names of a and b alike. A
// name with no word character is compared by its spelling alone, which every
// target names alike and no neutral name equals, as each holds a letter or
// digit.
func namesCompareEqual(by comparison, a, b namedEntry) bool {
	switch {
	case a.words == "" || b.words == "":
		return a.words == b.words && a.source == b.source
	case by == byJoinedWords:
		return joinedEqual(a.words, b.words)
	default:
		return a.words == b.words
	}
}

// joinedEqual reports whether a and b are equal with every underscore
// removed, without making either. Each step drops one byte of each, and an
// underscore is one byte that no other rune's encoding holds.
func joinedEqual(a, b string) bool {
	a, b = strings.TrimLeft(a, "_"), strings.TrimLeft(b, "_")
	for a != "" && b != "" && a[0] == b[0] {
		a, b = strings.TrimLeft(a[1:], "_"), strings.TrimLeft(b[1:], "_")
	}
	return a == "" && b == ""
}

// report appends what read found in sc, at what holds it: for each set of
// entries named alike a pass/name-collision warning naming every entry in it,
// and for each entry with no word character a pass/name-without-words info
// naming that entry.
func (r *nameReader) report(sc scope) {
	for _, first := range r.shared {
		r.diags = append(r.diags, diag(ir.SeverityWarning, CodeNameCollision, r.collision(sc, first), sc.at()))
	}
	for _, i := range r.wordless {
		var builder strings.Builder
		sc.writeMessagePrefix(&builder)
		fmt.Fprintf(&builder, "%s %s (%q) has no word character, so it has no neutral name, and a target names it "+
			"from its characters", sc.one, sc.label(i), r.entries[i].source)
		r.diags = append(r.diags, diag(ir.SeverityInfo, CodeNameWithoutWords, builder.String(), sc.at()))
	}
}

// collision is the message for the entries named alike from first, in scope
// order, each named with the spelling its source gave it, and then the neutral
// name they share or, in a scope that compares names joined, the neutral names
// that differ only where their words break.
func (r *nameReader) collision(sc scope, first int) string {
	var builder strings.Builder
	sc.writeMessagePrefix(&builder)
	builder.WriteString(sc.many)
	builder.WriteByte(' ')
	for i := first; i >= 0; i = r.later[i] {
		builder.WriteString(separator(i == first, r.later[i] < 0))
		builder.WriteString(sc.label(i))
		if src := r.entries[i].source; src != "" {
			fmt.Fprintf(&builder, " (%q)", src)
		}
	}
	who := "a target"
	switch words := r.wordsOf(first); len(words) {
	case 0:
		fmt.Fprintf(&builder, " share the spelling %q, which has no word character", r.entries[first].source)
	case 1:
		fmt.Fprintf(&builder, " share the neutral name %q", words[0])
	default:
		builder.WriteString(" have the neutral names ")
		for k, word := range words {
			builder.WriteString(separator(k == 0, k == len(words)-1))
			fmt.Fprintf(&builder, "%q", word)
		}
		builder.WriteString(", which differ only where their words break")
		who = "a target that joins words or ignores letter case"
	}
	fmt.Fprintf(&builder, ", so %s can tell them apart only by %s", who, cmp.Or(sc.disambiguator, "ID"))
	return builder.String()
}

// wordsOf lists the neutral words of the entries named alike from first, each
// once, in scope order: none where their names have no word character. A set
// compared joined can hold as many distinct words as entries, so it marks each
// listed word in a map rather than searching the list.
func (r *nameReader) wordsOf(first int) []string {
	var words []string
	listed := map[string]bool{}
	for i := first; i >= 0; i = r.later[i] {
		if entryWords := r.entries[i].words; entryWords != "" && !listed[entryWords] {
			listed[entryWords] = true
			words = append(words, entryWords)
		}
	}
	return words
}

// separator is what precedes an item of an English list: nothing before the
// first, "and" before the last, and a comma before any other.
func separator(first, last bool) string {
	switch {
	case first:
		return ""
	case last:
		return " and "
	default:
		return ", "
	}
}

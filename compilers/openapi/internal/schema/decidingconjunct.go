// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"bytes"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// chooseConjunctToLowerFrom picks the conjunct the position lowers from, refs
// being the $refs that may be: an inline value set within every other, since
// it fixes the values; else a $ref, since replacing it drops what its target
// says; else the conjunct naming a kind within the most others. No tie goes
// by the order written.
func (reader *admissionReader) chooseConjunctToLowerFrom(conjuncts []conjunct, refs []*conjunct) *conjunct {
	for i := range conjuncts {
		if reader.narrowsAll(conjuncts, i, refs) {
			return untie(reader, conjuncts, narrowingSets(conjuncts, i, refs))
		}
	}
	if len(refs) > 0 {
		return narrowestRef(reader, conjuncts, refs)
	}
	tied := mostWithin(reader, conjuncts)
	if len(tied) > 1 && !admitAlike(reader, tied) {
		return &conjuncts[0]
	}
	return untie(reader, conjuncts, tied)
}

// narrowingSets returns the value sets within every other conjunct, the first
// of them at i: those after it whose kinds and values are its own, as each
// set within every other is within the first, and the first within it.
func narrowingSets(conjuncts []conjunct, i int, refs []*conjunct) []*conjunct {
	first := &conjuncts[i]
	sets := []*conjunct{first}
	for j := i + 1; j < len(conjuncts); j++ {
		conjunct := &conjuncts[j]
		if conjunct.read.fixed && !slices.Contains(refs, conjunct) && sameValues(conjunct.read, first.read) {
			sets = append(sets, conjunct)
		}
	}
	return sets
}

// sameValues reports whether a and b, two value sets, admit the same kinds and
// hold the same members.
func sameValues(a, b admitted) bool {
	return a.kindsWithin(b) && b.kindsWithin(a) && a.valuesWithin(b) && b.valuesWithin(a)
}

// mostWithin returns the conjuncts naming a kind that lie within the most
// conjuncts, in the order written.
func mostWithin(admissionReaderValue *admissionReader, conjuncts []conjunct) []*conjunct {
	var tied []*conjunct
	most := 0
	for i := range conjuncts {
		conjunct := &conjuncts[i]
		if !conjunct.declaresKind {
			continue
		}
		switch n := admissionReaderValue.countConjunctsContaining(conjuncts, conjunct.read); {
		case n > most:
			tied, most = append(tied[:0], conjunct), n
		case n == most:
			tied = append(tied, conjunct)
		}
	}
	return tied
}

// admitAlike reports whether each of tied lies within every other: what they admit
// is one, so far as a reading holds it.
func admitAlike(admissionReaderValue *admissionReader, tied []*conjunct) bool {
	first := tied[0].read
	return !slices.ContainsFunc(tied[1:], func(conjunct *conjunct) bool {
		return !admissionReaderValue.within(first, conjunct.read) || !admissionReaderValue.within(conjunct.read, first)
	})
}

// untie returns which of tied the position lowers from. With none tied, the
// keywords beside the allOf, conjuncts[0], decide
// (docs/compilers/openapi.md#allof-refinement).
func untie(admissionReaderValue *admissionReader, conjuncts []conjunct, tied []*conjunct) *conjunct {
	switch len(tied) {
	case 0:
		return &conjuncts[0]
	case 1:
		return tied[0]
	default:
		return untieWords(admissionReaderValue, &conjuncts[0], tied)
	}
}

// principalKeywords are the keywords a node's build reads from the principal
// alone and no other conjunct folds into, so two conjuncts admitting alike
// still part on them: what each lowers its elements or its content by.
var principalKeywords = slices.Concat([]string{"items", "prefixItems", "additionalItems"}, contentKeywords)

// untieWords returns which of tied, conjuncts admitting alike, the position
// lowers from. The pick shows only in principalKeywords, so it is one writing
// every such keyword any other does, alike, else beside, the keywords beside
// the allOf.
func untieWords(admissionReaderValue *admissionReader, beside *conjunct, tied []*conjunct) *conjunct {
	most := slices.MaxFunc(tied, func(a, b *conjunct) int {
		return countKeys(a.schema, principalKeywords) - countKeys(b.schema, principalKeywords)
	})
	if slices.ContainsFunc(tied, func(conjunct *conjunct) bool { return !writesWithin(conjunct.schema, most.schema) }) {
		return beside
	}
	tied = slices.DeleteFunc(slices.Clone(tied), func(conjunct *conjunct) bool { return !writesWithin(most.schema, conjunct.schema) })
	if slices.Contains(tied, beside) {
		return beside
	}
	return leastText(admissionReaderValue, tied)
}

// countKeys counts the keys of keys schema writes (hasKey).
func countKeys(schema *statement.Schema, keys []string) int {
	n := 0
	for _, key := range keys {
		if hasKey(schema, key) {
			n++
		}
	}
	return n
}

// writesWithin reports whether each of principalKeywords a writes, b writes
// alike.
func writesWithin(a, b *statement.Schema) bool {
	return !slices.ContainsFunc(principalKeywords, func(key string) bool {
		return hasKey(a, key) && (!hasKey(b, key) || !keyRendering(a, key).agrees(keyRendering(b, key)))
	})
}

// leastText returns the one of tied whose text, keys sorted, is least
// bytewise, which no order written decides. Of a schema written twice, the
// first copy names both: the one place order shows, in that node's pointer.
func leastText(admissionReaderValue *admissionReader, tied []*conjunct) *conjunct {
	best := tied[0]
	for _, conjunct := range tied[1:] {
		if bytes.Compare(writtenText(admissionReaderValue.loweringContext, conjunct.entry.schema), writtenText(admissionReaderValue.loweringContext, best.entry.schema)) < 0 {
			best = conjunct
		}
	}
	return best
}

// narrowestRef returns the one of refs lying within the most conjuncts, a tie
// going by refBefore, so no order written decides. Of a $ref written twice
// alike, the first copy is taken for both.
func narrowestRef(admissionReaderValue *admissionReader, conjuncts []conjunct, refs []*conjunct) *conjunct {
	best, most := refs[0], admissionReaderValue.countConjunctsContaining(conjuncts, refs[0].read)
	for _, ref := range refs[1:] {
		n := admissionReaderValue.countConjunctsContaining(conjuncts, ref.read)
		if n > most || n == most && refBefore(admissionReaderValue, ref, best) {
			best, most = ref, n
		}
	}
	return best
}

// refBefore reports whether the $ref conjunct a goes before b: by reference
// text, which edits to its target leave alone, then by the entry's text.
func refBefore(admissionReaderValue *admissionReader, a, b *conjunct) bool {
	if order := strings.Compare(refText(a), refText(b)); order != 0 {
		return order < 0
	}
	return bytes.Compare(entryText(admissionReaderValue.loweringContext, a.entry.schema), entryText(admissionReaderValue.loweringContext, b.entry.schema)) < 0
}

// entryText is the text of the allOf entry the $ref conjunct schemaStatement
// names, with the keywords beside its reference, which schemaStatement leaves
// out: without them two entries alike but for those would tie on order.
func entryText(loweringContext lowering.Ctx, schemaStatement *statement.Statement) ir.RawValue {
	if at, placed := siteOf(schemaStatement.Schema); placed {
		if held := loweringContext.Statements().At(at); held.Schema != nil && held.Schema != schemaStatement.Schema {
			return writtenText(loweringContext, held)
		}
	}
	return writtenText(loweringContext, schemaStatement)
}

// refText is the reference the $ref conjunct conjunct writes, as written.
func refText(conjunct *conjunct) string {
	_, text := refSpelling(conjunct.entry.schema)
	return text
}

// narrowsAll reports whether conjunct i is a value set within every other and
// more than a restatement of what a $ref of refs fixes. No set is compared
// with itself, which answers nothing and walks the whole set.
func (reader *admissionReader) narrowsAll(conjuncts []conjunct, i int, refs []*conjunct) bool {
	candidate := &conjuncts[i]
	if !candidate.read.fixed || slices.Contains(refs, candidate) ||
		slices.ContainsFunc(refs, func(ref *conjunct) bool { return reader.setWithin(ref.read, candidate.read) }) {
		return false
	}
	for j := range conjuncts {
		if conjunct := &conjuncts[j]; j != i && (!candidate.read.kindsWithin(conjunct.read) || !reader.setWithin(candidate.read, conjunct.read)) {
			return false
		}
	}
	return true
}

// setWithin is a.valuesWithin(b), telling walked how many members it looked up.
func (reader *admissionReader) setWithin(a, b admitted) bool {
	within, walked := a.walkWithin(b)
	if reader.walked != nil {
		reader.walked(walked)
	}
	return within
}

// countConjunctsContaining counts the conjuncts what read admits lies within.
func (reader *admissionReader) countConjunctsContaining(conjuncts []conjunct, read admitted) int {
	n := 0
	for j := range conjuncts {
		if reader.within(read, conjuncts[j].read) {
			n++
		}
	}
	return n
}

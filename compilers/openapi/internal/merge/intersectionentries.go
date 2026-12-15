// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// intersectionEntries returns what the node built from nodes keeps under
// Unmodeled, own in place of nodes[0]'s, as one position keeps what its
// allOf's entries keep (docs/compilers/openapi.md#allof-redeclared-property):
// a key every holder keeps alike once, and otherwise each declaration's value
// under a key of its own (keepApart), but the narrowest length under its key
// where lengthsBound says the values are text. keepsWhole keeps only what is
// kept alike.
func (b *builder) intersectionEntries(own ir.Unmodeled, all []member, nodes []ir.TypeDef, keepsWhole, lengthsBound bool) ir.Unmodeled {
	entriesOf := func(entryIndex int) ir.Unmodeled {
		if entryIndex == 0 {
			return own
		}
		return nodes[entryIndex].Common().Unmodeled
	}
	holders := map[string][]int{}
	for k := range nodes {
		for key := range entriesOf(k) {
			holders[key] = append(holders[key], k)
		}
	}
	var out ir.Unmodeled
	apart := map[declarationIndex]map[string]jsontext.Value{}
	for _, key := range slices.Sorted(maps.Keys(holders)) {
		held := holders[key]
		if entry, alike := keptAlike(b.reports.merger.Walk, key, held, entriesOf); alike {
			annotation.KeepInto(&out, key, entry.Value, entry.Reason, entry.Provenance)
			continue
		}
		if keepsWhole {
			continue
		}
		if entry, narrowest, ok := narrowestLength(key, held, entriesOf); ok && lengthsBound {
			annotation.KeepInto(&out, key, entry.Value, entry.Reason, entry.Provenance)
			held = slices.DeleteFunc(slices.Clone(held), narrowest)
		}
		b.collectApart(apart, key, held, all, entriesOf)
	}
	for _, decl := range slices.Sorted(maps.Keys(apart)) {
		b.keepApart(&out, decl, apart[decl])
	}
	return out
}

// keptAlike returns the entry under key that the nodes holders indexes keep
// alike (sameEntry), the first written of them, and false where two keep it
// apart.
func keptAlike(walk FieldDeclarationContext, key string, holders []int, entriesOf func(int) ir.Unmodeled) (ir.UnmodeledEntry, bool) {
	first := entriesOf(holders[0])[key]
	for _, index := range holders[1:] {
		entry := entriesOf(index)[key]
		if !sameEntry(walk, first, entry) {
			return ir.UnmodeledEntry{}, false
		}
		if writtenBefore(entry.Provenance, first.Provenance) {
			first = entry
		}
	}
	return first, true
}

// collectApart adds, for each node holders indexes, the value it keeps under
// key to what its declaration keeps apart. A declaration another model brings
// keeps its own on its node there.
func (b *builder) collectApart(apart map[declarationIndex]map[string]jsontext.Value, key string, holders []int, all []member,
	entriesOf func(int) ir.Unmodeled,
) {
	keyword := strings.TrimPrefix(key, annotation.EntryKey("", ""))
	for _, index := range holders {
		decl := all[index].decl
		if b.reports.declarations[decl].via != nil {
			continue
		}
		if apart[decl] == nil {
			apart[decl] = map[string]jsontext.Value{}
		}
		apart[decl][keyword] = entriesOf(index)[key].Value
	}
}

// keepApart keeps on out, under the key naming the declaration decl, the
// object of the keywords it keeps apart from the other declarations at the
// node, with one info where the build is no dry run. An object that will not
// encode fails the build.
func (b *builder) keepApart(out *ir.Unmodeled, decl declarationIndex, keywords map[string]jsontext.Value) {
	at := b.reports.declarations[decl].property.Provenance
	raw, err := json.Marshal(keywords, json.Deterministic(true))
	if err != nil {
		b.failed = true
		return
	}
	key := chosenDeclarationKey(b.fieldPointer, at.Pointer)
	annotation.KeepInto(out, key, raw, ir.ReasonDegradedLowering, at)
	if b.dry {
		return
	}
	b.reports.note(decl, ir.SeverityInfo, diag.DegradedConstruct,
		"field %q: the other declarations write %s differently from this one, and one Unmodeled entry under a "+
			"keyword holds one value; this declaration's are kept verbatim under Unmodeled under the key naming "+
			"it, %s, on the node built as the intersection of the field's declarations, the rest of it folded",
		b.reports.wireName, diag.Series(slices.Sorted(maps.Keys(keywords))),
		strings.TrimPrefix(key, annotation.EntryKey("", "")))
}

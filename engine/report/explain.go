// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package report

import (
	"cmp"
	"encoding/json/jsontext"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// Explanation is what a compile produced at one source coordinate: the type
// node its document holds there, the coordinates beneath it that hold one, the
// constructs kept verbatim at or beneath it, and the diagnostics stamped at it.
// A pass may replace or remove a node, so it describes the document.
//
// It answers "why did my example disappear" from the document alone: every
// hoisted node records its coordinate in Provenance.Pointer, so the
// coordinate-to-node relation is recoverable without widening the compiler
// contract. It does not say which reader filled which field; the annotation
// readers are not separable units.
type Explanation struct {
	// Pointer is the coordinate explained; "" is the whole document.
	Pointer jsontext.Pointer `json:"pointer"`
	// Node is the type node the document holds at Pointer, or nil when it
	// holds none: none was interned there, or a pass removed it.
	Node *TypeNode `json:"node,omitzero"`
	// Descendants holds the coordinates strictly beneath Pointer that hold a
	// node, in pointer order and, at one pointer, in ID order.
	Descendants []TypeNode `json:"descendants,omitempty"`
	// Diagnostics holds the diagnostics stamped at Pointer, in reported order.
	Diagnostics []ir.Diagnostic `json:"diagnostics,omitempty"`
	// Unmodeled holds the Unmodeled entries written at or beneath Pointer, in
	// pointer and then key order, and an Unmodeled entry kept on several nodes
	// in the order the document holds them.
	Unmodeled []UnmodeledEntry `json:"unmodeled,omitempty"`
	// Truncated reports that the document nests past ir.MaxWalkDepth, so
	// Unmodeled can lack an entry held deeper.
	Truncated bool `json:"truncated,omitzero"`
}

// UnmodeledEntry is one Unmodeled entry: a construct the document keeps
// verbatim rather than models, and the node owning it.
type UnmodeledEntry struct {
	// Pointer is the coordinate the construct is written at.
	Pointer jsontext.Pointer `json:"pointer"`
	// Key is the entry's key in its Unmodeled map.
	Key    string             `json:"key"`
	Reason ir.UnmodeledReason `json:"reason"`
	// OwnerPath is the path to the node whose Unmodeled map holds the entry,
	// as ir.WalkDocument spells it, such as document.Types[<id>]. A construct a
	// compiler keeps on several nodes, as a path item's on each operation, is
	// one UnmodeledEntry per node.
	OwnerPath string `json:"ownerPath"`
}

// TypeNode is one source coordinate and the type node it interned.
type TypeNode struct {
	Pointer jsontext.Pointer `json:"pointer"`
	ID      ir.TypeID        `json:"id"`
	Kind    ir.TypeKind      `json:"kind"`
}

// Explain reports what the compile that produced doc and diags produced at
// pointer in the source it compiled: a position in the source is read, whoever
// wrote it, an overlay included, and one in another document, a split source's
// or the overlay's own, is not, since its pointer spells a position of that
// document. A nil document has no types; a nil registry entry, untyped or a
// typed nil pointer, is skipped rather than dereferenced, since a malformed
// registry is what passes.Validate and irverify exist to report.
func Explain(doc *ir.Document, diags []ir.Diagnostic, pointer jsontext.Pointer) Explanation {
	explanation := Explanation{Pointer: pointer}
	for _, id := range sortedTypeIDs(doc) {
		td := doc.Types[id]
		if ir.IsNilTypeDef(td) {
			continue
		}
		prov := td.Common().Provenance
		if !inSource(prov.Source) {
			continue
		}
		// The first node at the pointer, in ID order, names it: several can
		// share one, and the answer must not follow map order (invariant 7).
		if explanation.Node == nil && stampedAt(prov, pointer) {
			explanation.Node = &TypeNode{Pointer: pointer, ID: id, Kind: td.Kind()}
		}
		if prov.Pointer != pointer && pointer.Contains(prov.Pointer) {
			explanation.Descendants = append(explanation.Descendants, TypeNode{Pointer: prov.Pointer, ID: id, Kind: td.Kind()})
		}
	}
	slices.SortStableFunc(explanation.Descendants, func(a, b TypeNode) int { return cmp.Compare(a.Pointer, b.Pointer) })
	for _, diagnostic := range diags {
		if inSource(diagnostic.Provenance.Source) && stampedAt(diagnostic.Provenance, pointer) {
			explanation.Diagnostics = append(explanation.Diagnostics, diagnostic)
		}
	}
	explanation.Unmodeled, explanation.Truncated = unmodeledAtOrBelow(doc, pointer)
	return explanation
}

// unmodeledType is the type of the maps unmodeledAtOrBelow reads.
var unmodeledType = reflect.TypeFor[ir.Unmodeled]()

// unmodeledAtOrBelow returns doc's Unmodeled entries written in its source at
// or beneath pointer, sorted, and whether the walk finding them was truncated.
// It walks the whole document, since every kind of node can carry the map. The
// walk is the IR's own, so a map a new field holds is read at once; it reads
// the entries' fields, as one reached through an unexported field cannot be
// read whole.
func unmodeledAtOrBelow(doc *ir.Document, pointer jsontext.Pointer) ([]UnmodeledEntry, bool) {
	var entries []UnmodeledEntry
	truncated := ir.WalkDocument(doc, ir.DocumentPath, ir.VisitFunc(func(v reflect.Value, at ir.WalkPath) bool {
		if v.Type() != unmodeledType {
			return true // any other value may still hold a map below it
		}
		ownerPath := strings.TrimSuffix(at.String(), ".Unmodeled")
		for iter := v.MapRange(); iter.Next(); {
			entry := iter.Value()
			prov := entry.FieldByName("Provenance")
			written := jsontext.Pointer(prov.FieldByName("Pointer").String())
			if inSource(int(prov.FieldByName("Source").Int())) && pointer.Contains(written) {
				entries = append(entries, UnmodeledEntry{Pointer: written, Key: iter.Key().String(),
					Reason: ir.UnmodeledReason(entry.FieldByName("Reason").String()), OwnerPath: ownerPath})
			}
		}
		return false // an entry holds no node, so no map is beneath one
	}))
	slices.SortStableFunc(entries, func(a, b UnmodeledEntry) int {
		return cmp.Or(cmp.Compare(a.Pointer, b.Pointer), cmp.Compare(a.Key, b.Key))
	})
	return entries, truncated
}

// inSource reports whether a position the Document.Sources entry at source
// names is in the source's coordinates: it is the source's own, the first
// entry. An overlay's writing into the source is located there too, at the
// source's index with the overlay as its writer.
func inSource(source int) bool {
	return source == 0
}

// WriteExplanation writes explanation to w as the lines --explain prints: the
// coordinate, the node at it or a line saying the document holds none, what is
// interned below it and what is kept unmodeled at or below it when anything
// is, and its diagnostics, every string a spec can write escaped (printable).
// It stops at the first write that fails and returns that write's error, and
// refuses a nil w.
func WriteExplanation(w io.Writer, explanation Explanation) error {
	if w == nil {
		return errNoWriter
	}
	lw := &lineWriter{w: w}
	shown := printable(string(explanation.Pointer))
	if explanation.Pointer == "" {
		shown = `"" (the whole document)` // printed bare, the root reads as a missing argument
	}
	lw.printf("coordinate %s\n", shown)

	if explanation.Node != nil {
		lw.printf("  node %s (%s)\n", printable(string(explanation.Node.ID)), printable(string(explanation.Node.Kind)))
	} else {
		lw.printf("  the document holds no type node at this coordinate\n")
	}

	if len(explanation.Descendants) > 0 {
		lw.printf("  interned below it (%d):\n", len(explanation.Descendants))
		for _, descendant := range explanation.Descendants {
			lw.printf("    %s -> %s (%s)\n", printable(string(descendant.Pointer)), printable(string(descendant.ID)), printable(string(descendant.Kind)))
		}
	}

	writeUnmodeled(lw, explanation)

	lw.printf("  diagnostics (%d):\n", len(explanation.Diagnostics))
	for _, diagnostic := range explanation.Diagnostics {
		lw.printf("    %s %s: %s\n", printable(string(diagnostic.Severity)), printable(diagnostic.Code), printable(diagnostic.Message))
	}
	return lw.err
}

// writeUnmodeled writes explanation's Unmodeled entries, a line each, when it
// has any, and a line saying the list can lack some when the walk was
// truncated.
func writeUnmodeled(lw *lineWriter, explanation Explanation) {
	if len(explanation.Unmodeled) > 0 {
		lw.printf("  kept unmodeled at or below it (%d):\n", len(explanation.Unmodeled))
		for _, entry := range explanation.Unmodeled {
			lw.printf("    %s -> %s (%s) on %s\n",
				printable(string(entry.Pointer)), printable(entry.Key), printable(string(entry.Reason)), printable(entry.OwnerPath))
		}
	}
	if explanation.Truncated {
		lw.printf("  the document nests deeper than the walk reads, so more may be kept below\n")
	}
}

// stampedAt reports whether prov locates a node or finding at pointer in a
// source. A shared primitive and an IR pass's finding sit on NoSource, in no
// source at all, so neither is at any coordinate (GitHub #528). An empty
// Pointer beside a position is not the whole document's: no pointer and the
// top-level mapping's are spelled alike, and either way the position locates
// the finding finer, so matching it at the root would put every such one
// there.
func stampedAt(prov ir.Provenance, pointer jsontext.Pointer) bool {
	if prov.Pointer != pointer || prov.Source == ir.NoSource {
		return false
	}
	return pointer != "" || prov.Position == ir.Position{}
}

// sortedTypeIDs returns the registry's keys in sorted order, or none for a nil
// document.
func sortedTypeIDs(doc *ir.Document) []ir.TypeID {
	if doc == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(doc.Types))
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irtest

import (
	"slices"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// UsedIDSpaces returns the namespaces the IDs of doc live in, by kind prefix, in
// the form of [ir.Document.IDSpaces]: sorted, without repeats, a kind with none
// left out, and whether the walk reading them stopped at a bound, which leaves
// them the spaces of part of doc. The map is nil when no ID needs one, a nil doc
// included.
//
// An ID of no known kind or too malformed to have a namespace adds none, and
// neither does a type in the primitive namespace, which ir owns.
func UsedIDSpaces(doc *ir.Document) (map[string][]string, bool) {
	kinds := ir.IDKinds()
	var out map[string][]string
	var decls ir.IDDeclarations
	cut := ir.WalkDocument(doc, ir.DocumentPath, &decls)
	for _, idDeclaration := range decls.List() {
		kind, _, found := strings.Cut(idDeclaration.ID, ir.IDSeparator)
		if !found || !slices.Contains(kinds, kind) {
			continue
		}
		space, wellFormed := ir.IDSpace(kind, idDeclaration.ID)
		if !wellFormed || (kind == ir.IDKindType && space == ir.IDSpacePrimitive) {
			continue
		}
		if out == nil {
			out = map[string][]string{}
		}
		out[kind] = append(out[kind], space)
	}
	for kind, spaces := range out {
		slices.Sort(spaces)
		out[kind] = slices.Compact(spaces)
	}
	return out, cut
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// idSpacesPath is where a document declares the namespaces its IDs live in.
const idSpacesPath = ir.DocumentPath + ".IDSpaces"

// checkIDSpaces asserts that every ID with a kind prefix lives in a namespace the
// document declares for that kind, and that the declaration is usable.
//
// It is the one check that sees a path glued onto its namespace for every class,
// needing neither a recorded pointer nor any knowledge of the format: an ID that
// lost its separator is well-formed in a namespace nobody declared (GitHub
// #141). A type in the primitive namespace, which is ir's own, needs no
// declaration.
//
// A document declaring nothing while carrying IDs is reported once, as a
// producer that forgot, like a missing irVersion.
func checkIDSpaces(doc *ir.Document) walkCheck {
	// The declarations are all it reads, so it visits nothing itself.
	return walkCheck{report: func(decls declarations) []Violation {
		return idSpaceViolations(doc, decls)
	}}
}

// idSpaceViolations is checkIDSpaces' finding over the identities decls.
// Only a declaration outside every declared namespace has its path spelled.
func idSpaceViolations(doc *ir.Document, decls declarations) []Violation {
	vs := declarationViolations(doc.IDSpaces)
	declared := declaredSpaces(doc.IDSpaces)
	list := decls.list()
	var carried int
	var outside []int
	for i, idDeclaration := range list {
		prefix := kindPrefixes[idDeclaration.IDType]
		space, wellFormed := ir.IDSpace(prefix, idDeclaration.ID)
		if prefix == "" || !wellFormed || (prefix == ir.IDKindType && space == ir.IDSpacePrimitive) {
			// A class with no prefix and a malformed ID are reported where the
			// shape is checked; IDSpacePrimitive is ir's.
			continue
		}
		carried++
		if len(doc.IDSpaces) > 0 && !declared[prefix][space] {
			outside = append(outside, i)
		}
	}
	vs = appendUndeclaredSpaces(vs, list, outside, decls)
	if carried > 0 && len(doc.IDSpaces) == 0 {
		vs = append(vs, Violation{
			Code:    "ir/id-spaces-absent",
			Message: "document declares no id namespaces but carries ids that need them",
			Path:    idSpacesPath,
		})
	}
	return vs
}

// appendUndeclaredSpaces reports each declaration of list at a position in
// outside as living in a namespace its kind does not declare.
func appendUndeclaredSpaces(vs []Violation, list []ir.IDDeclaration, outside []int, decls declarations) []Violation {
	if len(outside) == 0 {
		return vs
	}
	at := make(map[int]bool, len(outside))
	for _, i := range outside {
		at[i] = true
	}
	paths := decls.pathsAt(at)
	for _, i := range outside {
		idDeclaration := list[i]
		prefix := kindPrefixes[idDeclaration.IDType]
		space, _ := ir.IDSpace(prefix, idDeclaration.ID)
		vs = append(vs, Violation{
			Code: "ir/id-space-undeclared",
			Message: "id " + strconv.Quote(idDeclaration.ID) + " lives in namespace " + strconv.Quote(space) +
				", which the document does not declare for kind " + strconv.Quote(prefix),
			Path: paths[i],
		})
	}
	return vs
}

// declaredSpaces returns the declaration as sets, for membership.
func declaredSpaces(declaration map[string][]string) map[string]map[string]bool {
	out := make(map[string]map[string]bool, len(declaration))
	for kind, spaces := range declaration {
		set := make(map[string]bool, len(spaces))
		for _, space := range spaces {
			set[space] = true
		}
		out[kind] = set
	}
	return out
}

// declarationViolations reports what makes a declaration unusable on its own: a
// key that is not a kind prefix, a kind with no namespace, a namespace that is
// empty or carries the ID separator, and a list that is not sorted without
// repeats. The canonical form leaves a kind with no namespace out and sorts by
// the byte order of the UTF-8 spelling, which keeps two producers' declarations
// of one vocabulary byte-identical (invariant 7).
func declarationViolations(declaration map[string][]string) []Violation {
	var vs []Violation
	kinds := ir.IDKinds()
	for _, kind := range slices.Sorted(maps.Keys(declaration)) {
		switch spaces := declaration[kind]; {
		case !slices.Contains(kinds, kind):
			vs = append(vs, Violation{
				Code:    "ir/id-spaces-unknown-kind",
				Message: "id namespaces are declared for kind " + strconv.Quote(kind) + ", which no id opens with",
				Path:    idSpacesPath + "[" + strconv.Quote(kind) + "]",
			})
		case len(spaces) == 0:
			vs = append(vs, Violation{
				Code:    "ir/id-spaces-not-canonical",
				Message: "kind " + strconv.Quote(kind) + " is declared with no namespace, and a kind with none is left out",
				Path:    idSpacesPath + "[" + kind + "]",
			})
		default:
			vs = appendSpaceViolations(vs, kind, spaces)
		}
	}
	return vs
}

// appendSpaceViolations reports the unusable entries of one kind's list.
func appendSpaceViolations(vs []Violation, kind string, spaces []string) []Violation {
	for i, space := range spaces {
		if space == "" || strings.Contains(space, ir.IDSeparator) {
			vs = append(vs, Violation{
				Code:    "ir/id-space-invalid",
				Message: "namespace " + strconv.Quote(space) + " is empty or carries the id separator, so no id can be in it",
				Path:    spacePath(kind, i),
			})
		}
		if i > 0 && space <= spaces[i-1] {
			vs = append(vs, Violation{
				Code:    "ir/id-spaces-not-canonical",
				Message: "namespace " + strconv.Quote(space) + " does not follow " + strconv.Quote(spaces[i-1]) + " in sorted order without repeats",
				Path:    spacePath(kind, i),
			})
		}
	}
	return vs
}

// spacePath spells where namespace i of the kind's list sits, for a violation
// to be placed there.
func spacePath(kind string, i int) string {
	return idSpacesPath + "[" + kind + "][" + strconv.Itoa(i) + "]"
}

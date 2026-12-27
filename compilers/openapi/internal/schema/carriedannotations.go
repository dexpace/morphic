// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/v2"
	"reflect"

	"github.com/dexpace/morphic/ir"
)

// givenAnnotation is one thing a node says that documents rather than admits,
// a member of an ir.Docs or an ir.Deprecation whole, at the path the walk of
// the node reaches it by (ir.WalkPath), with its value's encoding.
type givenAnnotation struct {
	at    string
	value string
}

// carries reports whether kept's nodes give every annotation other's do. What
// an alias says is given wherever on its chain of bare aliases it is written,
// and what a node says below it, as a property's description, at that place.
func (m *sameMeaning) carries(kept, other ir.TypeID) bool {
	given := m.chainAnnotations(kept)
	for item := range m.chainAnnotations(other) {
		if !given[item] {
			return false
		}
	}
	return true
}

// chainAnnotations returns the annotations the node id names gives, with
// those of each node its chain of bare aliases reaches (bareAliasChain).
func (m *sameMeaning) chainAnnotations(id ir.TypeID) map[givenAnnotation]bool {
	items := map[givenAnnotation]bool{}
	for at := range m.bareAliasChain(id) {
		for _, item := range annotationsOf(m.nodes.lookup(at)) {
			items[item] = true
		}
	}
	return items
}

// The types annotationsOf reads: each member of a Docs, Deprecation, or Examples.
var (
	docsType        = reflect.TypeFor[ir.Docs]()
	deprecationType = reflect.TypeFor[*ir.Deprecation]()
	examplesType    = reflect.TypeFor[[]ir.Example]()
)

// annotationsOf returns the annotations typeDef gives wherever it holds them,
// its own and a property's, a variant's or an enum member's.
func annotationsOf(typeDef ir.TypeDef, held bool) []givenAnnotation {
	if !held {
		return nil
	}
	var items []givenAnnotation
	// Whether the walk stopped goes unread: one node lies far within its
	// bounds, its values nesting no deeper than the compiler's own limit.
	ir.WalkDocument(typeDef, "", ir.VisitFunc(func(reflected reflect.Value, at ir.WalkPath) bool {
		owner, _, isField := at.Field()
		if (!isField || owner != docsType) && reflected.Type() != deprecationType && reflected.Type() != examplesType {
			return true
		}
		if item, given := annotationAt(reflected, at); given {
			items = append(items, item)
		}
		return false
	}))
	return items
}

// annotationAt returns the annotation reflected, a member of Docs, Deprecation,
// or Examples, gives at at, and false where the encoding omits it, being empty,
// or cannot write it.
func annotationAt(reflected reflect.Value, at ir.WalkPath) (givenAnnotation, bool) {
	if reflected.IsZero() || (reflected.Kind() == reflect.Slice && reflected.Len() == 0) {
		return givenAnnotation{}, false
	}
	value, err := json.Marshal(reflected.Interface(), json.Deterministic(true))
	if err != nil {
		return givenAnnotation{}, false
	}
	return givenAnnotation{at: at.String(), value: string(value)}, true
}

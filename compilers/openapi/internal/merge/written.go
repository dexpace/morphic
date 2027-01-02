// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/ir"
)

// placeContext holds what declaration placement and ordering read of a fold:
// the registry, the run's source table, and the composing model's document.
type placeContext struct {
	registry ir.TypeRegistry
	doc      provenance.DocLocator
	sources  []ir.SourceInfo
}

// writtenBefore reports whether a is written before b (compareSourceOrder).
func writtenBefore(a, b ir.Provenance) bool {
	return compareSourceOrder(a, b) < 0
}

// fieldPlace is where declaration writes field, the field a report about it is
// about, in its own document: for a settled member whose fold took field from
// one declaration, where that one writes it; else, as for fieldGivenTogether,
// where it is written, or, written nowhere, at the model settling it. A place
// in the composing model's document, or in none in range, reads as places.doc
// places it.
func fieldPlace(places placeContext, decl declaration, field string) ir.Provenance {
	written, single := decl.valueWrittenAt[field]
	if !single {
		written = decl.property.Provenance
		if decl.via != nil && len(decl.typeAt) == 1 {
			written = decl.typeAt[0]
		}
		if written.Pointer == decl.property.Provenance.Pointer {
			if owner, unwritten := unwrittenOwner(places, decl); unwritten {
				written = owner.Provenance
			}
		}
	}
	if written.Source == places.doc.Source || written.Source < 0 || written.Source >= len(places.sources) {
		return places.doc.At(written.Pointer)
	}
	return ir.Provenance{Source: written.Source, Pointer: written.Pointer, WrittenBy: written.WrittenBy}
}

// unwrittenOwner returns the model declaring decl, and whether that is a member
// an entry brings that the model's composition settled where no schema is
// written (settledAt).
func unwrittenOwner(places placeContext, decl declaration) (*ir.Model, bool) {
	if decl.via == nil {
		return nil, false
	}
	typeDef := places.registry[decl.owner]
	model, isModel := typeDef.(*ir.Model)
	if !isModel {
		return nil, false
	}
	at, wire := decl.property.Provenance.Pointer, decl.property.WireName
	return model, at == settledAt(model, wire, false) || at == settledAt(model, wire, true)
}

// writtenOrder returns the indices of decls in the order their places are
// written, two at one place as decls holds them: the one order a cycle's fold
// reads declarations in.
func writtenOrder(places placeContext, decls []declaration) []int {
	locations, order := make([]ir.Provenance, len(decls)), make([]int, len(decls))
	for i, decl := range decls {
		locations[i], order[i] = fieldPlace(places, decl, fieldGivenTogether), i
	}
	slices.SortStableFunc(order, func(first, second int) int { return compareSourceOrder(locations[first], locations[second]) })
	return order
}

// inWrittenOrder returns decls in the order they are written (writtenOrder).
func inWrittenOrder(places placeContext, decls []declaration) []declaration {
	out := make([]declaration, len(decls))
	for i, at := range writtenOrder(places, decls) {
		out[i] = decls[at]
	}
	return out
}

// judgedFirst splits decls, in declaration order, into the declarations a fold
// judges, at most maxFoldDeclarations, still in declaration order, and the
// rest, ordered by cutOrder so neither $ref ordering nor reversing inline allOf
// entries changes which declarations are cut or which unjudged declaration
// anchors the budget error.
func judgedFirst(places placeContext, decls []declaration) (judged, past []declaration) {
	if len(decls) <= maxFoldDeclarations {
		return decls, nil
	}
	order := cutOrder(places, decls)
	cut := make([]bool, len(decls))
	for _, i := range order[maxFoldDeclarations:] {
		cut[i] = true
		past = append(past, decls[i])
	}
	for i, decl := range decls {
		if !cut[i] {
			judged = append(judged, decl)
		}
	}
	return judged, past
}

// cutOrder ranks decls for the over-budget cut: first by source document and
// pointer with allOf indices erased (withoutAllOfIndices), then by canonical
// declaration content so sibling inline allOf entries cut identically under
// sequence reversal, and finally by full pointer.
func cutOrder(places placeContext, decls []declaration) []int {
	locations := make([]ir.Provenance, len(decls))
	erased := make([]string, len(decls))
	keys := make([]string, len(decls))
	order := make([]int, len(decls))
	for i, decl := range decls {
		locations[i] = fieldPlace(places, decl, fieldGivenTogether)
		erased[i] = withoutAllOfIndices(locations[i].Pointer)
		keys[i] = declarationCutKey(places, decl)
		order[i] = i
	}
	slices.SortStableFunc(order, func(first, second int) int {
		return cmp.Or(
			cmp.Compare(locations[first].Source, locations[second].Source),
			jsonpointer.ComparePointers(jsontext.Pointer(erased[first]), jsontext.Pointer(erased[second])),
			strings.Compare(keys[first], keys[second]),
			jsonpointer.ComparePointers(locations[first].Pointer, locations[second].Pointer),
		)
	})
	return order
}

// declarationCutKey returns a canonical JSON key of decl's lowered property
// (and its hoisted type node, if any) independent of allOf entry indices.
func declarationCutKey(places placeContext, decl declaration) string {
	property := decl.property
	property.ID, property.Provenance = "", ir.Provenance{}
	property.Unmodeled = sitelessUnmodeled(property.Unmodeled)
	if typeDef, ok := places.registry[property.Type.Target]; ok && hoistedAt(typeDef, decl.sites()) {
		property.Type.Target = ""
		rawProp, _ := json.Marshal(property, json.Deterministic(true))
		rawNode, _ := json.Marshal(sitelessNodeCopy(typeDef), json.Deterministic(true))
		return string(rawProp) + "\x00" + withoutAllOfIndices(typeDef.Common().Provenance.Pointer) + "\x00" + string(rawNode)
	}
	rawProp, _ := json.Marshal(property, json.Deterministic(true))
	return string(rawProp)
}

// sitelessNodeCopy returns a shallow copy of typeDef with its TypeCommon
// siteless, for deterministic comparison independent of declaration site.
func sitelessNodeCopy(typeDef ir.TypeDef) any {
	value := reflect.ValueOf(typeDef)
	copied := reflect.New(value.Type().Elem())
	copied.Elem().Set(value.Elem())
	copied.Elem().FieldByName("TypeCommon").Set(reflect.ValueOf(siteless(*typeDef.Common())))
	return copied.Interface()
}

// compareSourceOrder orders two places as a document set is written: by the
// document listed first, which the load phase orders by name, not as
// declarations reach it, then by pointer (jsonpointer.ComparePointers). Two
// files each holding one schema write the same pointers.
func compareSourceOrder(a, b ir.Provenance) int {
	return cmp.Or(cmp.Compare(a.Source, b.Source), jsonpointer.ComparePointers(a.Pointer, b.Pointer))
}

// compareWrittenTargets orders two nodes, a written at aAt and b at bAt, as a
// fold names the least of nodes alike: by where each is written
// (compareSourceOrder), then by ID, which orders two written at one place.
func compareWrittenTargets(a ir.TypeID, aAt ir.Provenance, b ir.TypeID, bAt ir.Provenance) int {
	return cmp.Or(compareSourceOrder(aAt, bAt), strings.Compare(string(a), string(b)))
}

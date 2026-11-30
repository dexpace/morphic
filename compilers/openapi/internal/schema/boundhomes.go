// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// boundHomes says which bounds the position an allOf is written at has a field
// for, so that an entry writing one folds there: the value bounds that apply to
// a value of the kinds value (keywordKinds), and the collection bounds;
// whether the node it owns carries a number as text, which holds none of an
// entry's value bounds (keepTextBounds); and what its builder reads off
// whichever conjunct writes it: the `items` group a List or a Tuple reads
// (elementWriter), the format a Scalar takes (voicedFormat), and the content
// vocabulary one over a string takes.
type boundHomes struct {
	value      kindSet
	collection bool
	numberText bool
	// textKeeps is the value bounds a type list's variant carrying a number as
	// text takes of the list's voices, the met value kept verbatim
	// (textVoiceBounds).
	textKeeps keySet
	elements  bool
	format    bool
	content   bool
}

// reads returns the bounds schema writes that a node holding what h says reads,
// schema being the position's own schema or a folded entry of it: the value
// bounds of the kinds h.value names (boundsRead), and where h.collection holds,
// the collection bounds a field states, uniqueItems only where it holds it,
// true (referenceHolds).
func (h boundHomes) reads(schema *statement.Schema) keySet {
	out := boundsRead(schema, h.value, nil)
	if h.collection {
		out |= collectionReads(schema) &^ keyBit("uniqueItems")
		if referenceHolds(schema, "uniqueItems") {
			out |= keyBit("uniqueItems")
		}
	}
	return out
}

// homesAt returns which bounds the position s is written at, lowered to target,
// holds for its voices, as the keeping of unread keywords asks of those written
// beside its allOf. A carrier or an alias holds the value bounds the types the
// position admits take (boundKinds), and collection bounds where it is a use of
// the principal, a reference (referenceReads), where those types admit an
// array. A shared primitive no $ref principal names, of kinds a Scalar takes,
// holds the format that selected it. A node the position owns holds what the
// lowering that builds it folds of them (boundsHeldAt).
func homesAt(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer) boundHomes {
	if !LoweredToOwnNode(loweringContext, pointer, target) {
		refinement, refined := refinementOf(loweringContext, schema, pointer)
		takes := boundKinds(loweringContext, schema)
		inline := !refined || refinement.principal == nil || refinement.principal.schema.Ref == nil
		kinds, _ := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
		return boundHomes{value: takes, collection: refined && refinement.principal != nil && takes&kindArray != 0,
			format: inline && scalarKindsOnly(kinds)}
	}
	return boundsHeldAt(loweringContext, schema, pointer)
}

// scalarKindsOnly reports whether kinds, null aside, are some kinds a Scalar
// holds and no other, so the node holding them is one.
func scalarKindsOnly(kinds kindSet) bool {
	kinds &^= kindNull
	return kinds != 0 && kinds&^primitiveKinds == 0
}

// boundsHeldAt returns which bounds the node the position schema, written at
// pointer, owns holds for the voices of its allOf: where an inline principal
// built it, that principal's (nodeHomes), none for a value set's or a $ref's,
// and otherwise what schema's own dispatch builds.
func boundsHeldAt(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) boundHomes {
	takes := boundKinds(loweringContext, schema)
	refinement, refined := refinementOf(loweringContext, schema, pointer)
	if refined && refinement.principal != nil {
		entry := refinement.principal
		if _, set := valueSetPrincipal(refinement); set || entry.schema.Ref != nil {
			return boundHomes{}
		}
		if twin := refinement.besideRef.twinOf(entry.schema.Schema); twin != "" {
			return typingHomes(entry.schema.Schema, twinTyping(typingOf(loweringContext, entry.schema.Schema), twin), takes)
		}
		homes := nodeHomes(loweringContext, entry.schema.Schema, principalDispatch(*entry), takes)
		if homes.numberText && len(effectiveTypes(entry.schema.Schema)) > 1 {
			voices := stand{of: schema, at: pointer}.foldedEntries(loweringContext, entry.schema.Schema, entry.pointer)
			homes.textKeeps = textVoiceBounds(loweringContext, entry.schema.Schema, voices).met
		}
		return homes
	}
	dispatch, _ := dispatchAt(loweringContext, schema, pointer)
	if refined && refinement.sharesNoMember && dispatch.won == "" {
		return boundHomes{} // the closed empty Enum of $ref sets (lowerRefSets)
	}
	return nodeHomes(loweringContext, schema, dispatch, takes)
}

// textVoices is what a type list's variant carrying a number as text takes of
// the value bounds its list and voices write (textVoiceBounds): those whose
// writers meet in a value one of them writes, and the voice the variant keeps
// each from, where the list does not write that value.
type textVoices struct {
	met  keySet
	kept map[string]int
}

// textVoiceBounds returns what a type list's variant carrying a number as text
// takes of the value bounds list and voices, the conjuncts list is read beside,
// write (#2117). The writers of each bound meet as any bound's do
// (boundReading); where they meet in a value one of them writes, the variant
// keeps that writing, the list's before a voice's and of voices the first.
// Where they meet in a value none writes, two steps' common multiple, or in
// none, two patterns, the variant takes none, and the position keeps them.
func textVoiceBounds(loweringContext lowering.Ctx, list *statement.Schema, voices []annotation.FoldedAllOfEntry) textVoices {
	out := textVoices{kept: map[string]int{}}
	listBounds := writtenBounds(loweringContext, list)
	voiceBounds := make([]*ir.Constraints, len(voices))
	for i, voice := range voices {
		voiceBounds[i] = writtenBounds(loweringContext, voice.Node)
	}
	for _, keyword := range valueConstraintKeywords {
		writer, ok := metWriter(loweringContext, keyword, list, listBounds, voices, voiceBounds)
		switch {
		case !ok:
		case writer < 0:
			out.met |= keyBit(keyword)
		default:
			out.met |= keyBit(keyword)
			out.kept[keyword] = writer
		}
	}
	return out
}

// metWriter returns which writer of keyword, of list, whose bounds are
// listBounds, and voices, whose bounds are voiceBounds, writes the value they
// all meet in: -1 for list, else the first voice's index, one voice writing it
// alone being kept as it writes it, and false where no voice writes it or
// none writes a value all meet in.
func metWriter(loweringContext lowering.Ctx, keyword string, list *statement.Schema, listBounds *ir.Constraints,
	voices []annotation.FoldedAllOfEntry, voiceBounds []*ir.Constraints,
) (int, bool) {
	var reading boundReading
	var writers []int
	if hasKey(list, keyword) {
		reading.add(ownBound(loweringContext, list, keyword, listBounds))
		writers = append(writers, -1)
	}
	for i, voice := range voices {
		if slices.Contains(declaredConstraints(voice.Node), keyword) {
			reading.add(ownBound(loweringContext, voice.Node, keyword, voiceBounds[i]))
			writers = append(writers, i)
		}
	}
	switch {
	case !slices.ContainsFunc(writers, func(writer int) bool { return writer >= 0 }):
		return 0, false
	case len(writers) == 1:
		return writers[0], true // one voice alone, kept as written
	case !reading.meets() || reading.met == nil:
		return 0, false
	}
	for _, writer := range writers {
		schema, bounds := list, listBounds
		if writer >= 0 {
			schema, bounds = voices[writer].Node, voiceBounds[writer]
		}
		if own := ownBound(loweringContext, schema, keyword, bounds); merge.Same(&own, reading.met) {
			return writer, true
		}
	}
	return 0, false
}

// ownBound returns the fields of bounds, what schema writes, the bound keyword
// fills on its own: boundOf's, but where schema's dialect spells an exclusive
// bound as a number, a minimum and an exclusiveMinimum fill a field each, and
// the maximum's likewise.
func ownBound(loweringContext lowering.Ctx, schema *statement.Schema, keyword string, bounds *ir.Constraints) ir.Constraints {
	paired := boundOf(keyword, bounds)
	if exclusiveIsBoolean(loweringContext, schema) {
		return paired
	}
	switch keyword {
	case "minimum", "maximum":
		return ir.Constraints{Min: paired.Min, Max: paired.Max}
	case "exclusiveMinimum", "exclusiveMaximum":
		return ir.Constraints{ExclusiveMin: paired.ExclusiveMin, ExclusiveMax: paired.ExclusiveMax}
	default:
		return paired
	}
}

// nodeHomes returns which bounds the node schema lowers to by the dispatch
// dispatchValue holds, as its builder reads them of the voices, takes the kinds
// its position admits: none of a value set's, the value bounds of the types a
// Scalar built for each type its lowering names (typingOf) takes, the
// collection bounds of an array's List or Tuple, a type list's variant's among
// them, a union's of oneOf or anyOf the value bounds alone, and an object's
// property counts, which lowerModel reads of a type list's voices.
func nodeHomes(loweringContext lowering.Ctx, schema *statement.Schema, dispatchValue dispatch, takes kindSet) boundHomes {
	if dispatchValue.won == "const" || dispatchValue.won == "enum" {
		return boundHomes{}
	}
	if declaresUnion(schema) {
		return boundHomes{value: takes}
	}
	return typingHomes(schema, typingOf(loweringContext, schema), takes)
}

// typingHomes returns the boundHomes held by a node built for typingValue over
// schema, where the enclosing position admits takes.
func typingHomes(schema *statement.Schema, typingValue typing, takes kindSet) boundHomes {
	if typingValue.top() {
		return boundHomes{value: takes}
	}
	var homes boundHomes
	for _, st := range typingValue.types {
		h := typeHome(schema, st, typingValue.types, takes)
		homes.value |= h.value
		homes.collection = homes.collection || h.collection
		homes.numberText = homes.numberText || h.numberText
		homes.elements = homes.elements || h.elements
		homes.format = homes.format || h.format
		homes.content = homes.content || h.content
	}
	return homes
}

// typeHome returns the boundHomes for one declared or inferred type st among
// types of schema, where the enclosing position admits takes.
func typeHome(schema *statement.Schema, st statement.JSONSchemaTypeName, types []statement.JSONSchemaTypeName, takes kindSet) boundHomes {
	switch st {
	case statement.KindObject:
		return boundHomes{value: modelTakes(takes)}
	case statement.KindArray:
		return boundHomes{collection: true, elements: true}
	default:
		// A type list's variant takes the format only where no other listed
		// type pairs with it (variantFormat), as lowerTypeVariant builds it.
		if carriesText(schema, st, variantFormat(writtenFormat(schema), st, types)) {
			return boundHomes{numberText: true, format: true}
		}
		return boundHomes{value: takes & typeKinds(st), format: true, content: takesContent(typeKinds(st))}
	}
}

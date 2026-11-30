// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// boundHomes says which bounds the position an allOf is written at has a field
// for, so that an entry writing one folds there: the value bounds that apply to
// a value of the kinds value (keywordAppliesTo), and the collection bounds;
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
	// text takes of its voices, the met value kept (textVoiceBounds).
	textKeeps keySet
	// textYields is the list's own value bounds such a variant keeps a voice's
	// value of, or the value they meet in, instead.
	textYields keySet
	// textMet is, of a Scalar carrying a number as text, what its writers of
	// each value bound meet in (textVoiceBounds): which writings the met value
	// replaces, and the value no writer writes.
	textMet  textVoices
	elements bool
	format   bool
	content  bool
}

// reads returns the bounds schema writes that a node holding what h says reads,
// schema being the position's own schema or a folded entry of it: the value
// bounds of the kinds h.value names (boundsRead), and where h.collection holds,
// the collection bounds a field states, uniqueItems only where it holds it,
// true (referenceHolds).
func (h boundHomes) reads(schema *statement.Schema) keySet {
	out := boundsRead(schema, h.value, nil)
	if h.collection {
		out |= heldCollectionReads(schema)
	}
	return out
}

// heldCollectionReads returns the collection bounds of schema a field states,
// uniqueItems only where it holds it, true (referenceHolds).
func heldCollectionReads(schema *statement.Schema) keySet {
	out := collectionReads(schema) &^ keyBit("uniqueItems")
	if referenceHolds(schema, "uniqueItems") {
		out |= keyBit("uniqueItems")
	}
	return out
}

// homesAt returns which bounds the position s, lowered to target, holds for
// its voices, as the keeping of unread keywords beside its allOf asks. A
// carrier or an alias holds the value bounds the types it admits take
// (boundKinds), and collection bounds where it uses a $ref principal
// (referenceReads) and they admit an array; a shared primitive no $ref
// principal names, of a Scalar's kinds, the format selecting it. The alias a
// union kept beside a $ref principal needs (lowerBesideUnmodeledUnion) holds
// the value bounds alone; another owned node, what its lowering folds
// (boundsHeldAt).
func homesAt(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer) boundHomes {
	refinement, refined := refinementOf(loweringContext, schema, pointer)
	refPrincipal := refined && refinement.principal != nil && refinement.principal.schema.Ref != nil
	if _, set := valueSetPrincipal(refinement); refined && set {
		refPrincipal = false
	}
	if refPrincipal && LoweredToOwnNode(loweringContext, pointer, target) {
		// That alias takes the value bounds alone; a collection bound is kept.
		return boundHomes{value: boundKinds(loweringContext, schema)}
	}
	if !LoweredToOwnNode(loweringContext, pointer, target) {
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
// built it, that principal's (nodeHomes), none for a $ref's or a value set's
// but an enum's, and otherwise what schema's own dispatch builds.
func boundsHeldAt(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) boundHomes {
	takes := boundKinds(loweringContext, schema)
	refinement, refined := refinementOf(loweringContext, schema, pointer)
	if refined && refinement.principal != nil {
		entry := refinement.principal
		if _, set := valueSetPrincipal(refinement); set && principalDispatch(*entry).won != "enum" || entry.schema.Ref != nil {
			return boundHomes{}
		}
		if twin := refinement.besideRef.twinOf(entry.schema.Schema); twin != "" {
			return typingHomes(entry.schema.Schema, entry.schema.Schema, twinTyping(typingOf(loweringContext, entry.schema.Schema), twin), takes)
		}
		homes := nodeHomes(loweringContext, entry.schema.Schema, principalDispatch(*entry), takes)
		if homes.numberText {
			voices := stand{of: schema, at: pointer}.foldedEntries(loweringContext, entry.schema.Schema, entry.pointer)
			homes = textHomes(loweringContext, homes, entry.schema.Schema, entry.pointer, voices, takes)
		}
		return homes
	}
	dispatch, _ := dispatchAt(loweringContext, schema, pointer)
	if refined && refinement.sharesNoMember && dispatch.won == "" {
		return boundHomes{} // the closed empty Enum of $ref sets (lowerRefSets)
	}
	homes := nodeHomes(loweringContext, schema, dispatch, takes)
	if homes.numberText {
		homes = textHomes(loweringContext, homes, schema, pointer, positionFoldedEntries(loweringContext, schema, pointer, ir.TypeRef{}), takes)
	}
	return homes
}

// textHomes returns homes, those of the node principal, written at pointer,
// builds carrying a number as text by its own keywords, as voices, the
// conjuncts it is read beside, leave them: a contentEncoding one writes makes
// the string that encoding's text (encodedText), so the node holds what a
// string's holds, and otherwise it holds what it takes of their bounds
// (withTextMet).
func textHomes(loweringContext lowering.Ctx, homes boundHomes, principal *statement.Schema, pointer jsontext.Pointer,
	voices []annotation.FoldedAllOfEntry, takes kindSet,
) boundHomes {
	if content := contentWriters(principal, pointer, voices).encoding.Node; content != principal {
		homes = typingHomes(principal, content, typingOf(loweringContext, principal), takes)
	}
	if !homes.numberText {
		return homes
	}
	return withTextMet(loweringContext, homes, principal, voices)
}

// withTextMet returns homes, those of the node principal builds carrying a
// number as text, holding what it takes of voices (textVoiceBounds): a type
// list's variant every bound they meet in, which it keeps itself, and a
// Scalar the meeting of each bound, each writer the met value says more than
// consumed, the one writing it kept where it is read.
func withTextMet(loweringContext lowering.Ctx, homes boundHomes, principal *statement.Schema, voices []annotation.FoldedAllOfEntry) boundHomes {
	text := textVoiceBounds(loweringContext, principal, voices)
	if len(effectiveTypes(principal)) > 1 {
		homes.textKeeps = text.met
		return homes
	}
	if text.met != 0 {
		homes.textMet = text
	}
	return homes
}

// consumedFrom returns the value bounds schema writes whose writing the value
// t's writers meet in replaces.
func (t textVoices) consumedFrom(schema *statement.Schema) keySet {
	var out keySet
	for keyword, writers := range t.consumed {
		if slices.Contains(writers, schema) {
			out |= keyBit(keyword)
		}
	}
	return out
}

// textVoices is what a node carrying a number as text takes of the value
// bounds its own schema, the list, and its voices write (textVoiceBounds):
// those whose writers meet, the list's a value it does not write replaces,
// the voice each is kept from where one writes the value, the value they meet
// in where none does, and each writer stating a value the met one replaces.
type textVoices struct {
	met      keySet
	yields   keySet
	kept     map[string]int
	values   map[string]ir.RawValue
	consumed map[string][]*statement.Schema
}

// keep keeps on unmodeled, of a type list's variant written at pointer, each
// bound whose met value t keeps from one of voices or keeps itself, and
// returns the reports (keepTextBounds, keepMetTextBound).
func (t textVoices) keep(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, voices []annotation.FoldedAllOfEntry, pointer jsontext.Pointer) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for i, voice := range voices {
		bounds := slices.DeleteFunc(declaredConstraints(voice.Node), func(keyword string) bool {
			writer, kept := t.kept[keyword]
			return !kept || writer != i
		})
		diags = append(diags, keepTextBounds(loweringContext, unmodeled, voice.Node, bounds, pointer)...)
	}
	for _, keyword := range valueConstraintKeywords {
		if value, met := t.values[keyword]; met {
			diags = append(diags, keepMetTextBound(loweringContext, unmodeled, keyword, value, pointer)...)
		}
	}
	return diags
}

// The writers metWriting names beside a voice's index: the list, and none,
// where the writers meet in a value none of them writes.
const (
	listWriter = -1
	noWriter   = -2
)

// metWriting is the writing of a bound its writers meet in: the writer, or
// noWriter and the value, and each other writer stating a value, which the met
// one replaces.
type metWriting struct {
	value    ir.RawValue
	consumed []int
	writer   int
}

// textVoiceBounds returns what a node carrying a number as text takes of the
// value bounds list and voices, the conjuncts list is read beside, write
// (#2117). The writers of each bound meet as any bound's do (boundReading),
// and the node keeps the writing of the value they meet in, the list's before
// a voice's and of voices the first, or that value where none writes it, as two
// steps meet in their common multiple. Writers meeting in none, two patterns,
// give none, and the position keeps them.
func textVoiceBounds(loweringContext lowering.Ctx, list *statement.Schema, voices []annotation.FoldedAllOfEntry) textVoices {
	out := textVoices{kept: map[string]int{}, values: map[string]ir.RawValue{}, consumed: map[string][]*statement.Schema{}}
	listBounds := writtenBounds(loweringContext, list)
	voiceBounds := make([]*ir.Constraints, len(voices))
	for i, voice := range voices {
		voiceBounds[i] = writtenBounds(loweringContext, voice.Node)
	}
	for _, keyword := range valueConstraintKeywords {
		met, ok := metWriter(loweringContext, keyword, list, listBounds, voices, voiceBounds)
		if !ok {
			continue
		}
		out.met |= keyBit(keyword)
		for _, writer := range met.consumed {
			if writer == listWriter {
				out.yields |= keyBit(keyword)
				out.consumed[keyword] = append(out.consumed[keyword], list)
				continue
			}
			out.consumed[keyword] = append(out.consumed[keyword], voices[writer].Node)
		}
		switch met.writer {
		case listWriter:
		case noWriter:
			out.values[keyword] = met.value
		default:
			out.kept[keyword] = met.writer
		}
	}
	return out
}

// metWriter returns the writing of keyword that list, whose bounds are
// listBounds, and voices, whose bounds are voiceBounds, meet in: the list's,
// the first voice's writing the value they meet in, one voice writing it alone
// being kept as it writes it, or that value where none writes it; and false
// where no voice writes it or no one value holds what they write. A writer
// stating no value, one the reading refused, meets none and is consumed by
// none.
func metWriter(loweringContext lowering.Ctx, keyword string, list *statement.Schema, listBounds *ir.Constraints,
	voices []annotation.FoldedAllOfEntry, voiceBounds []*ir.Constraints,
) (metWriting, bool) {
	var reading boundReading
	var writers, stating []int
	read := func(writer int, schema *statement.Schema, bounds *ir.Constraints) {
		writers = append(writers, writer)
		if own := ownBound(loweringContext, schema, keyword, bounds); own != (ir.Constraints{}) {
			reading.add(own)
			stating = append(stating, writer)
		}
	}
	if hasKey(list, keyword) {
		read(listWriter, list, listBounds)
	}
	for i, voice := range voices {
		if slices.Contains(declaredConstraints(voice.Node), keyword) {
			read(i, voice.Node, voiceBounds[i])
		}
	}
	switch {
	case !slices.ContainsFunc(writers, func(writer int) bool { return writer >= 0 }):
		return metWriting{}, false
	case len(writers) == 1:
		return metWriting{writer: writers[0]}, true // one voice alone, kept as written
	case !reading.meets() || reading.met == nil:
		return metWriting{}, false
	}
	for _, writer := range stating {
		schema, bounds := list, listBounds
		if writer >= 0 {
			schema, bounds = voices[writer].Node, voiceBounds[writer]
		}
		if own := ownBound(loweringContext, schema, keyword, bounds); merge.Same(&own, reading.met) {
			others := slices.DeleteFunc(slices.Clone(stating), func(other int) bool { return other == writer })
			return metWriting{writer: writer, consumed: others}, true
		}
	}
	value, ok := boundValue(keyword, *reading.met)
	return metWriting{value: value, writer: noWriter, consumed: stating}, ok
}

// boundValue returns the value keyword states where cons, a bound's writers
// met, holds it in its one field, and false where cons holds it beside the
// other of a pair, as a 3.0 bound met with its exclusive modifier is.
func boundValue(keyword string, cons ir.Constraints) (ir.RawValue, bool) {
	number := func(own, other *ir.BigVal) (ir.RawValue, bool) {
		if own == nil || other != nil {
			return nil, false
		}
		return ir.RawValue(*own), true
	}
	count := func(own *int64) (ir.RawValue, bool) {
		if own == nil {
			return nil, false
		}
		return ir.RawValue(strconv.FormatInt(*own, 10)), true
	}
	switch keyword {
	case "minimum":
		return number(cons.Min, cons.ExclusiveMin)
	case "exclusiveMinimum":
		return number(cons.ExclusiveMin, cons.Min)
	case "maximum":
		return number(cons.Max, cons.ExclusiveMax)
	case "exclusiveMaximum":
		return number(cons.ExclusiveMax, cons.Max)
	case "multipleOf":
		return number(cons.MultipleOf, nil)
	case "minLength":
		return count(cons.MinLength)
	case "maxLength":
		return count(cons.MaxLength)
	case "minProperties":
		return count(cons.MinProperties)
	case "maxProperties":
		return count(cons.MaxProperties)
	default:
		return nil, false
	}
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
// its position admits: none of a const's, an enum's value bounds of the kinds
// it lists (listedKinds), those of the types a Scalar built for each type its
// lowering names (typingOf) takes, an array's List's or Tuple's collection
// bounds, a type list's variant's among them, a oneOf's or anyOf's value bounds
// alone where the union is the node, none beside it (hasUnionSiblings), and an
// object's property counts, which lowerModel reads of a type list's voices.
func nodeHomes(loweringContext lowering.Ctx, schema *statement.Schema, dispatchValue dispatch, takes kindSet) boundHomes {
	switch dispatchValue.won {
	case "const":
		return boundHomes{}
	case "enum":
		return boundHomes{value: takes & listedKinds(loweringContext, schema)}
	default:
	}
	if declaresUnion(schema) && !hasUnionSiblings(loweringContext, schema) {
		return boundHomes{value: takes}
	}
	return typingHomes(schema, schema, typingOf(loweringContext, schema), takes)
}

// typingHomes returns the boundHomes held by a node built for typingValue over
// schema, content writing the contentEncoding beside it, where the enclosing
// position admits takes.
func typingHomes(schema, content *statement.Schema, typingValue typing, takes kindSet) boundHomes {
	if typingValue.top() {
		return boundHomes{value: takes}
	}
	var homes boundHomes
	for _, st := range typingValue.types {
		typeHomes := typeHome(schema, content, st, typingValue.types, takes)
		homes.value |= typeHomes.value
		homes.collection = homes.collection || typeHomes.collection
		homes.numberText = homes.numberText || typeHomes.numberText
		homes.elements = homes.elements || typeHomes.elements
		homes.format = homes.format || typeHomes.format
		homes.content = homes.content || typeHomes.content
	}
	return homes
}

// typeHome returns the boundHomes for one declared or inferred type st among
// types of schema, content writing the contentEncoding beside it, where the
// enclosing position admits takes.
func typeHome(schema, content *statement.Schema, st statement.JSONSchemaTypeName, types []statement.JSONSchemaTypeName, takes kindSet) boundHomes {
	switch st {
	case statement.KindObject:
		return boundHomes{value: modelTakes(takes)}
	case statement.KindArray:
		return boundHomes{collection: true, elements: true}
	default:
		// A type list's variant takes the format only where no other listed
		// type pairs with it (variantFormat), as lowerTypeVariant builds it.
		if carriesText(content, st, variantFormat(writtenFormat(schema), st, types)) {
			return boundHomes{numberText: true, format: true}
		}
		return boundHomes{value: takes & typeKinds(st), format: true, content: takesContent(typeKinds(st))}
	}
}

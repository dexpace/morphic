// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// boundHomes says which bounds the position an allOf is written at has a field
// for, so that an entry writing one folds there: the value bounds of the kinds
// value (typeformat.InstanceKindsKeywordAppliesTo) and the collection bounds;
// those a value of text of another kind keeps verbatim (boundRoot); and what
// its builder reads off whichever conjunct writes it: the `items` group, the
// format and the content vocabulary.
type boundHomes struct {
	// textIntersection is, of a Scalar carrying text of another kind, what its
	// conjuncts of each value bound intersect in (intersectTextBounds): which
	// writings the intersected value replaces, and the value no conjunct writes.
	textIntersection textBoundIntersection
	// otherText is the value bounds the Scalar built for the position keeps
	// verbatim, its value text of another kind (boundRoot.ownKept); heldText
	// those the node or carrier holding the position's bounds over such a value
	// keeps itself, which it reads; root what that text is of.
	otherText, heldText keySet
	// textKeeps is the value bounds a type list's variant carrying text of another
	// kind takes of its flattened entries, the intersected value kept
	// (intersectTextBounds).
	textKeeps keySet
	// textYields is the list's own value bounds such a variant keeps a flattened
	// entry's value of, or the value they intersect in, instead.
	textYields keySet
	value      kindSet
	root       boundRoot
	collection bool
	elements   bool
	format     bool
	content    bool
}

// reads returns the bounds schema writes that a node holding what homes says
// reads, schema being the position's own schema or a flattened entry of it.
func (homes boundHomes) reads(schema *schemaast.Schema) keySet {
	out := homes.valueReads(schema)
	if homes.collection {
		out |= heldCollectionReads(schema)
	}
	return out
}

// valueReads returns the value bounds schema writes that a node holding what
// homes says reads: those of the kinds homes.value names (boundsRead), and
// those it keeps itself, its value text of another kind (homes.heldText).
func (homes boundHomes) valueReads(schema *schemaast.Schema) keySet {
	return boundsRead(schema, homes.value, nil) | keySetOf(writtenKept(schema, homes.heldText)...)
}

// heldOver returns homes holding none of the bounds of a kind root marks as
// written as another value, keeping those itself (heldText), where admits is
// what the position admits.
func (homes boundHomes) heldOver(root boundRoot, admits kindSet) boundHomes {
	homes.root, homes.heldText = root, root.heldKept(admits)
	homes.value = root.heldTakes(homes.value)
	return homes
}

// heldCollectionReads returns the collection bounds of schema a field states,
// uniqueItems only where it holds it, true (referenceHolds).
func heldCollectionReads(schema *schemaast.Schema) keySet {
	out := collectionReads(schema) &^ keyBit("uniqueItems")
	if referenceHolds(schema, "uniqueItems") {
		out |= keyBit("uniqueItems")
	}
	return out
}

// homesAt returns which bounds the position schema, written at pointer and
// lowered to target, holds for its flattened entries, as the keeping of unread
// keywords beside its allOf asks. The alias a union kept beside a $ref
// principal needs (lowerBesideUnmodeledUnion) holds the value bounds alone;
// any other node the position owns, what its lowering folds (boundsHeldAt).
func homesAt(loweringContext schemactx.Context, schema *schemaast.Schema, target ir.TypeRef, pointer jsontext.Pointer) boundHomes {
	refinement, refined := refinementOf(loweringContext, schema, pointer)
	refPrincipal := refined && refinement.principal != nil && refinement.principal.schema.Ref != nil
	if _, set := valueSetPrincipal(refinement); refined && set {
		refPrincipal = false
	}
	referenced := loweringContext.Statements().Read(schema)
	if refPrincipal {
		referenced = refinement.principal.schema
	}
	if refPrincipal && LoweredToOwnNode(loweringContext, pointer, target) {
		// That alias takes the value bounds alone; a collection bound is kept.
		takes := boundKinds(loweringContext, schema)
		return boundHomes{value: takes}.heldOver(boundRootOf(loweringContext, schema)|referentRoot(loweringContext, referenced), takes)
	}
	if !LoweredToOwnNode(loweringContext, pointer, target) {
		takes := boundKinds(loweringContext, schema)
		inline := !refined || refinement.principal == nil || refinement.principal.schema.Ref == nil
		kinds, _ := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
		homes := boundHomes{value: takes, collection: refined && refinement.principal != nil && takes&kindArray != 0,
			format: inline && scalarKindsOnly(kinds)}
		return homes.heldOver(targetRootOf(loweringContext, schema, target)|referentRoot(loweringContext, referenced), takes)
	}
	return boundsHeldAt(loweringContext, schema, pointer)
}

// scalarKindsOnly reports whether kinds, null aside, are some kinds a Scalar
// holds and no other, so the node holding them is one.
func scalarKindsOnly(kinds kindSet) bool {
	kinds &^= kindNull
	return kinds != 0 && kinds&^primitiveKinds == 0
}

// boundsHeldAt returns which bounds the node owned by schema, written at
// pointer, holds for the flattened entries of its allOf: where an inline
// principal built it, that principal's (nodeHomes), none for a $ref's or a
// value set's but an enum's, and otherwise what schema's own dispatch builds.
func boundsHeldAt(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) boundHomes {
	takes, root := boundKinds(loweringContext, schema), boundRootOf(loweringContext, schema)|referentRoot(loweringContext, loweringContext.Statements().Read(schema))
	refinement, refined := refinementOf(loweringContext, schema, pointer)
	if refined && refinement.principal != nil {
		entry := refinement.principal
		if _, set := valueSetPrincipal(refinement); set && principalDispatch(entry.schema.Schema, entry.wrapper).lowered != "enum" || entry.schema.Ref != nil {
			return boundHomes{}
		}
		root |= referentRoot(loweringContext, entry.schema)
		flattenedEntries := nodePlacement{position: schema, positionPointer: pointer}.flattenedEntries(loweringContext, entry.schema.Schema, entry.pointer)
		writing := contentConjuncts(entry.schema.Schema, entry.pointer, flattenedEntries)
		if flatSpellingType := refinement.besideRef.flatSpellingTypeOf(entry.schema.Schema); flatSpellingType != "" {
			return typingHomes(writing, typingOfFlatSpelling(typingOf(loweringContext, entry.schema.Schema), flatSpellingType), takes)
		}
		principal := principalDispatch(entry.schema.Schema, entry.wrapper)
		homes := nodeHomes(loweringContext, entry.schema.Schema, writing, principal, takes, heldRoot(loweringContext, refinement, schema, pointer, principal, root))
		return unionHomes(loweringContext, schema, withTextIntersection(loweringContext, homes, entry.schema.Schema, flattenedEntries), takes)
	}
	dispatch, _ := dispatchAt(loweringContext, schema, pointer)
	if refined && refinement.sharesNoMember && dispatch.lowered == "" {
		return boundHomes{} // the closed empty Enum of $ref sets (lowerRefSets)
	}
	flattenedEntries := positionFlattenedEntries(loweringContext, schema, pointer, ir.TypeRef{})
	homes := nodeHomes(loweringContext, schema, contentConjuncts(schema, pointer, flattenedEntries), dispatch, takes,
		heldRoot(loweringContext, refinement, schema, pointer, dispatch, root))
	return unionHomes(loweringContext, schema, withTextIntersection(loweringContext, homes, schema, flattenedEntries), takes)
}

// unionHomes returns homes, those of the node the position schema lowers to,
// where that node is the Union its conjunction chooses (unionNodeRoot),
// whichever schema is its principal: the value bounds of the kinds takes names
// that no variant's root marks (heldOver).
func unionHomes(loweringContext schemactx.Context, schema *schemaast.Schema, homes boundHomes, takes kindSet) boundHomes {
	root, union := unionNodeRoot(loweringContext, schema)
	if !union {
		return homes
	}
	homes.value = takes
	return homes.heldOver(root, takes)
}

// heldRoot returns the boundRoot of the node the position schema builds by
// dispatched: an enum's ValueType's, as its build reads it
// (valueSetSite.homesOf), and any other's root.
func heldRoot(loweringContext schemactx.Context, refined refinement, schema *schemaast.Schema, pointer jsontext.Pointer,
	dispatched dispatch, root boundRoot,
) boundRoot {
	if dispatched.lowered == "enum" {
		return valueSetRootAt(loweringContext, refined, schema, pointer)
	}
	return root
}

// withTextIntersection returns homes, those of the node principal builds,
// holding what it takes of the bounds flattenedEntries write where it carries
// text of another kind (intersectTextBounds): a type list's variant every bound
// they intersect in, which it keeps itself, and a Scalar the intersection.
func withTextIntersection(loweringContext schemactx.Context, homes boundHomes, principal *schemaast.Schema, flattenedEntries []annotation.FlattenedAllOfEntry) boundHomes {
	if homes.otherText == 0 {
		return homes
	}
	text := intersectTextBounds(loweringContext, principal, flattenedEntries, homes.otherText)
	if len(effectiveTypes(principal)) > 1 {
		homes.textKeeps = text.intersected
		return homes
	}
	if text.intersected != 0 {
		homes.textIntersection = text
	}
	return homes
}

// consumedFrom returns the value bounds schema writes whose writing the value
// t's conjuncts intersect in replaces.
func (t textBoundIntersection) consumedFrom(schema *schemaast.Schema) keySet {
	var out keySet
	for keyword, conjunctList := range t.consumed {
		if slices.Contains(conjunctList, schema) {
			out |= keyBit(keyword)
		}
	}
	return out
}

// textBoundIntersection is what a node carrying text of another kind takes of
// the value bounds its own schema, the list, and its flattened entries write
// (intersectTextBounds): those whose conjuncts intersect, the list's a value it
// does not write replaces, the flattened entry each is kept from where one
// writes the value, the value they intersect in where none does, and each
// conjunct stating a value the intersected one replaces.
type textBoundIntersection struct {
	intersected keySet
	yields      keySet
	kept        map[string]int
	values      map[string]ir.RawValue
	consumed    map[string][]*schemaast.Schema
}

// keep keeps on unmodeled, of a type list's variant written at pointer over
// root, each bound whose intersected value t keeps from one of flattenedEntries
// or keeps itself, and returns the reports (keepTextBounds,
// keepIntersectedTextBound).
func (t textBoundIntersection) keep(loweringContext schemactx.Context, unmodeled *ir.Unmodeled, list *schemaast.Schema, flattenedEntries []annotation.FlattenedAllOfEntry, pointer jsontext.Pointer,
	root boundRoot,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for i, flattenedEntry := range flattenedEntries {
		bounds := slices.DeleteFunc(declaredConstraints(flattenedEntry.Node), func(keyword string) bool {
			owner, kept := t.kept[keyword]
			return !kept || owner != i
		})
		diags = append(diags, keepTextBounds(loweringContext, unmodeled, flattenedEntry.Node, bounds, flattenedEntry.At, root)...)
	}
	for _, keyword := range valueConstraintKeywords {
		if value, intersected := t.values[keyword]; intersected {
			diags = append(diags, keepIntersectedTextBound(loweringContext, unmodeled, list, keyword, value, pointer, root)...)
		}
	}
	return diags
}

// boundConjunct is where a conjunct of a bound a node carrying text of another
// kind intersects is (intersectTextBounds): noConjunct (zero value),
// listConjunct, or a flattened entry among the flattened entries the node is
// read beside (entryConjunct).
type boundConjunct int

const (
	// noConjunct is where the conjuncts intersect in a value none of them writes.
	noConjunct boundConjunct = iota
	// listConjunct is the list, the schema whose node carries the text.
	listConjunct
)

// entryConjunct returns the boundConjunct for the flattened entry at index.
func entryConjunct(index int) boundConjunct {
	return boundConjunct(index + 2)
}

// flattenedEntryIndex returns the index of the flattened entry owner is, and
// false where owner is listConjunct or noConjunct.
func (owner boundConjunct) flattenedEntryIndex() (int, bool) {
	if owner < 2 {
		return 0, false
	}
	return int(owner - 2), true
}

// intersectionWriting is the writing of a bound its conjuncts intersect in: the
// conjunct, or noConjunct and the value, and each other conjunct stating a
// value, which the intersected one replaces.
type intersectionWriting struct {
	value    ir.RawValue
	consumed []boundConjunct
	owner    boundConjunct
}

// intersectTextBounds returns what a node carrying text of another kind takes
// of the value bounds of keys that list and flattenedEntries write (#2117).
// The conjuncts of each bound intersect as any bound's do (boundReading), and
// the node keeps the writing of the value they intersect in, or that value
// where none writes it, as two steps intersect in their common multiple.
// Conjuncts intersecting in none, two patterns, give none, and the position
// keeps them.
func intersectTextBounds(loweringContext schemactx.Context, list *schemaast.Schema, flattenedEntries []annotation.FlattenedAllOfEntry, keys keySet) textBoundIntersection {
	out := textBoundIntersection{kept: map[string]int{}, values: map[string]ir.RawValue{}, consumed: map[string][]*schemaast.Schema{}}
	listBounds := writtenBounds(loweringContext, list)
	flattenedEntryBounds := make([]*ir.Constraints, len(flattenedEntries))
	for i, flattenedEntry := range flattenedEntries {
		flattenedEntryBounds[i] = writtenBounds(loweringContext, flattenedEntry.Node)
	}
	for _, keyword := range valueConstraintKeywords {
		if !keys.has(keyword) {
			continue
		}
		intersection, ok := intersectionConjunct(loweringContext, keyword, list, listBounds, flattenedEntries, flattenedEntryBounds)
		if !ok {
			continue
		}
		out.intersected |= keyBit(keyword)
		for _, owner := range intersection.consumed {
			flattenedEntryIndex, isFlattenedEntry := owner.flattenedEntryIndex()
			if !isFlattenedEntry {
				// A consumed conjunct states a value: the list, never noConjunct.
				out.yields |= keyBit(keyword)
				out.consumed[keyword] = append(out.consumed[keyword], list)
				continue
			}
			out.consumed[keyword] = append(out.consumed[keyword], flattenedEntries[flattenedEntryIndex].Node)
		}
		flattenedEntryIndex, isFlattenedEntry := intersection.owner.flattenedEntryIndex()
		switch {
		case isFlattenedEntry:
			out.kept[keyword] = flattenedEntryIndex
		case intersection.owner == noConjunct:
			out.values[keyword] = intersection.value
		default: // the list's own writing, which the node keeps itself
		}
	}
	return out
}

// intersectionConjunct returns the writing of keyword that list and
// flattenedEntries intersect in: the first writing the value they intersect
// in, the list's before a flattened entry's, or that value where none writes
// it; false where no flattened entry writes keyword or no one value holds what
// they write. A conjunct stating no value, one the reading refused, intersects
// none and is consumed by none.
func intersectionConjunct(loweringContext schemactx.Context, keyword string, list *schemaast.Schema, listBounds *ir.Constraints,
	flattenedEntries []annotation.FlattenedAllOfEntry, flattenedEntryBounds []*ir.Constraints,
) (intersectionWriting, bool) {
	var reading boundReading
	var owners, stating []boundConjunct
	read := func(owner boundConjunct, schema *schemaast.Schema, bounds *ir.Constraints) {
		owners = append(owners, owner)
		if own := ownBound(loweringContext, schema, keyword, bounds); own != (ir.Constraints{}) {
			reading.add(own)
			stating = append(stating, owner)
		}
	}
	if hasKey(list, keyword) {
		read(listConjunct, list, listBounds)
	}
	for i, flattenedEntry := range flattenedEntries {
		if slices.Contains(declaredConstraints(flattenedEntry.Node), keyword) {
			read(entryConjunct(i), flattenedEntry.Node, flattenedEntryBounds[i])
		}
	}
	switch {
	case !slices.ContainsFunc(owners, func(owner boundConjunct) bool {
		_, isFlattenedEntry := owner.flattenedEntryIndex()
		return isFlattenedEntry
	}):
		return intersectionWriting{}, false
	case len(owners) == 1:
		return intersectionWriting{owner: owners[0]}, true // one flattened entry alone, kept as written
	case !reading.valuesIntersect() || reading.intersection == nil:
		return intersectionWriting{}, false
	}
	for _, owner := range stating {
		schema, bounds := list, listBounds
		if flattenedEntryIndex, isFlattenedEntry := owner.flattenedEntryIndex(); isFlattenedEntry {
			schema, bounds = flattenedEntries[flattenedEntryIndex].Node, flattenedEntryBounds[flattenedEntryIndex]
		}
		if own := ownBound(loweringContext, schema, keyword, bounds); merge.SameConstraints(&own, reading.intersection) {
			others := slices.DeleteFunc(slices.Clone(stating), func(other boundConjunct) bool { return other == owner })
			return intersectionWriting{owner: owner, consumed: others}, true
		}
	}
	value, ok := boundValue(keyword, *reading.intersection)
	return intersectionWriting{value: value, owner: noConjunct, consumed: stating}, ok
}

// boundValue returns the multipleOf cons, the conjuncts' multipleOf
// intersected, holds, and false for any other keyword: an intersected bound,
// count or pattern is one conjunct's value, which intersectionConjunct takes
// before asking, or holds both fields of a pair, which no one keyword states.
func boundValue(keyword string, cons ir.Constraints) (ir.RawValue, bool) {
	if keyword != "multipleOf" || cons.MultipleOf == nil {
		return nil, false
	}
	return ir.RawValue(*cons.MultipleOf), true
}

// ownBound returns the fields of bounds, what schema writes, the bound keyword
// fills on its own: boundOf's, but where schema's dialect spells an exclusive
// bound as a number, a minimum and an exclusiveMinimum fill a field each, and
// the maximum's likewise.
func ownBound(loweringContext schemactx.Context, schema *schemaast.Schema, keyword string, bounds *ir.Constraints) ir.Constraints {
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

// nodeHomes returns which bounds the node schema lowers to by dispatched
// holds, takes being the kinds its position admits. A union holds the value
// bounds where it is the node, none beside it (hasUnionSiblings), and an enum
// or a union holds none of a kind root marks (heldOver).
func nodeHomes(loweringContext schemactx.Context, schema *schemaast.Schema, contentConjuncts contentWriting, dispatched dispatch, takes kindSet, root boundRoot) boundHomes {
	switch dispatched.lowered {
	case "const":
		return boundHomes{}
	case "enum":
		listed := takes & listedKinds(loweringContext, schema)
		return boundHomes{value: listed}.heldOver(root, listed)
	default:
	}
	if declaresUnion(schema) && !hasUnionSiblings(loweringContext, schema) {
		return boundHomes{value: takes}.heldOver(root, takes)
	}
	return typingHomes(contentConjuncts, typingOf(loweringContext, schema), takes)
}

// typingHomes returns the boundHomes held by a node built for typed,
// conjuncts writing the format and the contentEncoding it takes, where the
// enclosing position admits takes.
func typingHomes(contentConjuncts contentWriting, typed typing, takes kindSet) boundHomes {
	if typed.top() {
		return boundHomes{value: takes}
	}
	var homes boundHomes
	for _, typeName := range typed.types {
		typeHomes := typeHome(contentConjuncts, typeName, typed.types, takes)
		homes.value |= typeHomes.value
		homes.collection = homes.collection || typeHomes.collection
		homes.otherText |= typeHomes.otherText
		homes.root |= typeHomes.root
		homes.elements = homes.elements || typeHomes.elements
		homes.format = homes.format || typeHomes.format
		homes.content = homes.content || typeHomes.content
	}
	return homes
}

// typeHome returns the boundHomes for one declared or inferred type typeName
// among types, conjuncts writing the format and the contentEncoding the node
// takes, whichever conjunct writes each, where the enclosing position admits
// takes.
func typeHome(contentConjuncts contentWriting, typeName schemaast.JSONSchemaTypeName, types []schemaast.JSONSchemaTypeName, takes kindSet) boundHomes {
	switch typeName {
	case schemaast.KindObject:
		return boundHomes{value: modelTakes(takes)}
	case schemaast.KindArray:
		return boundHomes{collection: true, elements: true}
	default:
		// A type list's variant takes the format only where no other listed
		// type pairs with it (variantFormat), as lowerTypeVariant builds it.
		content := contentConjuncts.encoding.Node
		root := shapeBoundRoot(content, typeName, scalarShapeOf(content, typeName, variantFormat(writtenFormat(contentConjuncts.format.Node), typeName, types)))
		if root == rootIsValue {
			return boundHomes{value: takes & kindsOfTypeNameOrAny(typeName), format: true, content: takesContent(kindsOfTypeNameOrAny(typeName))}
		}
		// Its instances are written as a value of another kind, whose bounds
		// it keeps; a number written as text takes no content vocabulary.
		return boundHomes{otherText: root.ownKept(), root: root, value: root.heldTakes(takes & kindsOfTypeNameOrAny(typeName)), format: true,
			content: root&rootTextOfNumber == 0 && takesContent(kindsOfTypeNameOrAny(typeName))}
	}
}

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
// a value of the kinds value (typeformat.InstanceKindsKeywordAppliesTo), and the collection bounds;
// those a value of text of another kind keeps verbatim (boundRoot); and what
// its builder reads off whichever conjunct writes it: the `items` group a List
// or a Tuple reads (elementConjunct), the format a Scalar takes
// (formatConjunct), and the content vocabulary one over a string
// takes.
type boundHomes struct {
	value      kindSet
	collection bool
	// otherText is the value bounds the Scalar built for the position keeps
	// verbatim, its value text of another kind (boundRoot.ownKept), as its build
	// and the keepers of its flattened entries keep them; heldText those the node
	// or carrier holding the position's bounds over such a value keeps itself
	// (heldTextKept), which it reads; root what that text is of.
	otherText, heldText keySet
	root                boundRoot
	// textKeeps is the value bounds a type list's variant carrying text of another
	// kind takes of its flattened entries, the intersected value kept
	// (intersectTextBounds).
	textKeeps keySet
	// textYields is the list's own value bounds such a variant keeps a flattened
	// entry's value of, or the value they intersect in, instead.
	textYields keySet
	// textIntersection is, of a Scalar carrying text of another kind, what its
	// conjuncts of each value bound intersect in (intersectTextBounds): which
	// writings the intersected value replaces, and the value no conjunct writes.
	textIntersection textBoundIntersection
	elements         bool
	format           bool
	content          bool
}

// reads returns the bounds schema writes that a node holding what homes says
// reads, schema being the position's own schema or a flattened entry of it: the
// value bounds (valueReads), and where homes.collection holds, the collection
// bounds a field states, uniqueItems only where it holds it, true
// (referenceHolds).
func (homes boundHomes) reads(schema *statement.Schema) keySet {
	out := homes.valueReads(schema)
	if homes.collection {
		out |= heldCollectionReads(schema)
	}
	return out
}

// valueReads returns the value bounds schema writes that a node holding what
// homes says reads: those of the kinds homes.value names (boundsRead), and
// those it keeps itself, its value text of another kind (homes.heldText).
func (homes boundHomes) valueReads(schema *statement.Schema) keySet {
	return boundsRead(schema, homes.value, nil) | keySetOf(writtenKept(schema, homes.heldText)...)
}

// heldOver returns homes holding, of the bounds of the kinds it holds, none of
// a kind root, what the value is, marks as written as another value, and
// keeping those itself (heldText), admits the kinds the position admits.
func (homes boundHomes) heldOver(root boundRoot, admits kindSet) boundHomes {
	homes.root, homes.heldText = root, root.heldKept(admits)
	homes.value = root.heldTakes(homes.value)
	return homes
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

// homesAt returns which bounds the position s, lowered to target, holds for its
// flattened entries, as the keeping of unread keywords beside its allOf asks. A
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

// boundsHeldAt returns which bounds the node the position schema, written at
// pointer, owns holds for the flattenedEntries of its allOf: where an inline
// principal built it, that principal's (nodeHomes), none for a $ref's or a
// value set's but an enum's, and otherwise what schema's own dispatch builds.
func boundsHeldAt(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) boundHomes {
	takes, root := boundKinds(loweringContext, schema), boundRootOf(loweringContext, schema)|referentRoot(loweringContext, loweringContext.Statements().Read(schema))
	refinement, refined := refinementOf(loweringContext, schema, pointer)
	if refined && refinement.principal != nil {
		entry := refinement.principal
		if _, set := valueSetPrincipal(refinement); set && principalDispatch(*entry).lowered != "enum" || entry.schema.Ref != nil {
			return boundHomes{}
		}
		root |= referentRoot(loweringContext, entry.schema)
		flattenedEntries := nodePlacement{position: schema, positionPointer: pointer}.flattenedEntries(loweringContext, entry.schema.Schema, entry.pointer)
		contentConjuncts := contentConjuncts(entry.schema.Schema, entry.pointer, flattenedEntries)
		if flatSpellingType := refinement.besideRef.flatSpellingTypeOf(entry.schema.Schema); flatSpellingType != "" {
			return typingHomes(contentConjuncts, typingOfFlatSpelling(typingOf(loweringContext, entry.schema.Schema), flatSpellingType), takes)
		}
		principal := principalDispatch(*entry)
		homes := nodeHomes(loweringContext, entry.schema.Schema, contentConjuncts, principal, takes, heldRoot(loweringContext, refinement, schema, pointer, principal, root))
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
// whichever schema of the conjunction is its principal: of the kinds
// takes names, the value bounds of those no variant's root marks, keeping the
// rest (heldOver), the one-position rule read per variant.
func unionHomes(loweringContext lowering.Ctx, schema *statement.Schema, homes boundHomes, takes kindSet) boundHomes {
	root, union := unionNodeRoot(loweringContext, schema)
	if !union {
		return homes
	}
	homes.value = takes
	return homes.heldOver(root, takes)
}

// heldRoot returns the boundRoot of the node the position schema, written at
// pointer and refined as refinementValue says, builds by dispatchValue: an
// enum's, its ValueType's (valueSetRootAt), as its build reads it
// (valueSetSite.homesOf), and any other's root, what its schemas read say.
func heldRoot(loweringContext lowering.Ctx, refinementValue refinement, schema *statement.Schema, pointer jsontext.Pointer,
	dispatchValue dispatch, root boundRoot,
) boundRoot {
	if dispatchValue.lowered == "enum" {
		return valueSetRootAt(loweringContext, refinementValue, schema, pointer)
	}
	return root
}

// withTextIntersection returns homes, those of the node principal builds,
// holding what it takes of flattenedEntries, the conjuncts it is read beside,
// where it carries text of another kind (intersectTextBounds): a type list's
// variant every bound they intersect in, which it keeps itself, and a Scalar
// the intersection of each bound, each conjunct the intersected value says more
// than consumed, the one writing it kept where it is read. A node carrying none
// takes nothing here.
func withTextIntersection(loweringContext lowering.Ctx, homes boundHomes, principal *statement.Schema, flattenedEntries []annotation.FlattenedAllOfEntry) boundHomes {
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
func (t textBoundIntersection) consumedFrom(schema *statement.Schema) keySet {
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
	consumed    map[string][]*statement.Schema
}

// keep keeps on unmodeled, of a type list's variant written at pointer over
// root, each bound whose intersected value t keeps from one of flattenedEntries
// or keeps itself, and returns the reports (keepTextBounds,
// keepIntersectedTextBound).
func (t textBoundIntersection) keep(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, flattenedEntries []annotation.FlattenedAllOfEntry, pointer jsontext.Pointer,
	root boundRoot,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for i, flattenedEntry := range flattenedEntries {
		bounds := slices.DeleteFunc(declaredConstraints(flattenedEntry.Node), func(keyword string) bool {
			owner, kept := t.kept[keyword]
			return !kept || owner != i
		})
		diags = append(diags, keepTextBounds(loweringContext, unmodeled, flattenedEntry.Node, bounds, pointer, root)...)
	}
	for _, keyword := range valueConstraintKeywords {
		if value, intersected := t.values[keyword]; intersected {
			diags = append(diags, keepIntersectedTextBound(loweringContext, unmodeled, keyword, value, pointer, root)...)
		}
	}
	return diags
}

// boundConjunct is where a conjunct of a bound a node carrying text of another
// kind intersects is (intersectTextBounds): listConjunct, noConjunct, or the
// index of a flattened entry among the flattened entries the node is read
// beside.
type boundConjunct int

const (
	// listConjunct is the list, the schema whose node carries the text.
	listConjunct boundConjunct = -1
	// noConjunct is where the conjuncts intersect in a value none of them writes.
	noConjunct boundConjunct = -2
)

// flattenedEntryIndex returns the index among the flattened entries of the
// flattened entry conjunct is, and false
// where conjunct is listConjunct or noConjunct.
func (owner boundConjunct) flattenedEntryIndex() (int, bool) {
	return int(owner), owner >= 0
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
// of the value bounds of keys, those it keeps (boundRoot.ownKept), list and
// flattenedEntries, the conjuncts list is read beside, write (#2117). The
// conjuncts of each bound intersect as any bound's do (boundReading), and the
// node keeps the writing of the value they intersect in, the list's before a
// flattened entry's and of flattenedEntries the first, or that value where none
// writes it, as two steps intersect in their common multiple. Conjuncts
// intersecting in none, two patterns, give none, and the position keeps them.
func intersectTextBounds(loweringContext lowering.Ctx, list *statement.Schema, flattenedEntries []annotation.FlattenedAllOfEntry, keys keySet) textBoundIntersection {
	out := textBoundIntersection{kept: map[string]int{}, values: map[string]ir.RawValue{}, consumed: map[string][]*statement.Schema{}}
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

// intersectionConjunct returns the writing of keyword that list, whose bounds
// are listBounds, and flattenedEntries, whose bounds are flattenedEntryBounds,
// intersect in: the list's, the first flattened entry's writing the value they
// intersect in, one flattened entry writing it alone being kept as it writes
// it, or that value where none writes it; and false where no flattened entry
// writes it or no one value holds what they write. A conjunct stating no value,
// one the reading refused, intersects none and is consumed by none.
func intersectionConjunct(loweringContext lowering.Ctx, keyword string, list *statement.Schema, listBounds *ir.Constraints,
	flattenedEntries []annotation.FlattenedAllOfEntry, flattenedEntryBounds []*ir.Constraints,
) (intersectionWriting, bool) {
	var reading boundReading
	var owners, stating []boundConjunct
	read := func(owner boundConjunct, schema *statement.Schema, bounds *ir.Constraints) {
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
			read(boundConjunct(i), flattenedEntry.Node, flattenedEntryBounds[i])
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

// boundValue returns the value keyword states where cons, a bound's conjuncts
// intersected, holds it in its one field, and false where cons holds it beside
// the other of a pair, as a 3.0 bound intersected with its exclusive modifier
// is.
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

// nodeHomes returns which bounds the node schema lowers to by dispatchValue
// holds, takes the kinds its position admits: none of a const's; an enum's of
// the kinds it lists (listedKinds); those the Scalar built for each type
// typingOf names takes, over the format and contentEncoding conjuncts name; a
// List's or a Tuple's collection bounds, a type list's variant's among them; a
// union's value bounds where it is the node, none beside it
// (hasUnionSiblings); and an object's property counts. An enum or a union
// holds none of a kind root marks (heldOver), an enum's root its ValueType's.
func nodeHomes(loweringContext lowering.Ctx, schema *statement.Schema, contentConjuncts contentWriting, dispatchValue dispatch, takes kindSet, root boundRoot) boundHomes {
	switch dispatchValue.lowered {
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

// typingHomes returns the boundHomes held by a node built for typingValue,
// conjuncts writing the format and the contentEncoding it takes, where the
// enclosing position admits takes.
func typingHomes(contentConjuncts contentWriting, typingValue typing, takes kindSet) boundHomes {
	if typingValue.top() {
		return boundHomes{value: takes}
	}
	var homes boundHomes
	for _, typeName := range typingValue.types {
		typeHomes := typeHome(contentConjuncts, typeName, typingValue.types, takes)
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
func typeHome(contentConjuncts contentWriting, typeName statement.JSONSchemaTypeName, types []statement.JSONSchemaTypeName, takes kindSet) boundHomes {
	switch typeName {
	case statement.KindObject:
		return boundHomes{value: modelTakes(takes)}
	case statement.KindArray:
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

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// valueSetSite is where a value set lowers: schema, the schema writing it at
// pointer, and the node it lowers to, placed where placement says: at the
// position for a refinement's inline principal, whose node is the position's
// while its members and reports stay where they are written
// (docs/compilers/openapi.md#allof-refinement). member marks a member of an
// enum lowered as a union of literals, which no conjunct types. unionMembers
// marks the members of a union of value sets beside a body
// (lowerMembersFilteredByRest), written in its branches (memberLiteral).
type valueSetSite struct {
	schema       *statement.Schema
	placement    nodePlacement
	pointer      jsontext.Pointer
	member       bool
	unionMembers bool
}

// placedValueSet is the site of the value set schema, written at pointer,
// lowers to, its node placed where placement says.
func placedValueSet(schema *statement.Schema, pointer jsontext.Pointer, placement nodePlacement) valueSetSite {
	return valueSetSite{schema: schema, pointer: pointer, placement: placement}
}

// memberSite is the site of a member of vs's set lowered as a Literal of its
// own at at, typed by its value and its set's schema alone.
func (vs valueSetSite) memberSite(at jsontext.Pointer) valueSetSite {
	return valueSetSite{schema: vs.schema, pointer: at, member: true, unionMembers: vs.unionMembers}
}

// nodePointer returns where the node vs lowers to is placed.
func (vs valueSetSite) nodePointer() jsontext.Pointer {
	return vs.placement.pointer(vs.pointer)
}

// valueType types the node vs lowers to: own, what its set's schema selects,
// narrowed by every conjunct where its position refines (conjunctPrimitive),
// fits saying which primitives the values are of, but where the conjuncts
// admit null alone together, and where a union they choose leaves null alone
// (unionLeavesNullAlone), whose node is typed as `{type: 'null'}` types it,
// by no kind (docs/compilers/openapi.md#null-alone). The position is the
// placement's, else the set's own; a member has none.
func (vs valueSetSite) valueType(loweringContext lowering.Ctx, own ir.PrimitiveKind, fits func(ir.PrimitiveKind) bool) ir.PrimitiveKind {
	if vs.member {
		return own
	}
	position := vs.schema
	if vs.placement.position != nil {
		position = vs.placement.position
	}
	if readLoweredUnion(loweringContext, position).besideRest == unionLeavesNullAlone {
		// The conjunction admits null alone, as `{type: 'null'}` does, which
		// types its node by no kind, whatever kind the body names.
		return ir.PrimitiveAny
	}
	refinement, refines := refinementOf(loweringContext, position, vs.nodePointer())
	if !refines || refinement.admittedTogether.reachable() && sharedKinds(refinement.admittedTogether)&refinement.admittedTogether.kinds == kindNull {
		return own
	}
	if own == ir.PrimitiveAny && refinement.emptyEnumType != "" {
		own = refinement.emptyEnumType
	}
	return conjunctPrimitive(loweringContext, refinement, position, own, fits)
}

// sharesNoMember reports whether vs, a position's or its principal's value set
// and no member's (memberSite), lowers the value set of a position whose
// conjuncts state sets sharing no member (refinement.sharesNoMember), or, at a
// position that does not refine, whose own const and enum do, of one value
// type (constEnumEmpty).
func (vs valueSetSite) sharesNoMember(loweringContext lowering.Ctx) bool {
	position := vs.schema
	if vs.placement.position != nil {
		position = vs.placement.position
	}
	refinement, refines := refinementOf(loweringContext, position, vs.nodePointer())
	if refines {
		return refinement.sharesNoMember
	}
	return constEnumOverlapOf(loweringContext, vs.schema) == constEnumEmpty
}

// sharedMembers returns what the value sets vs's position states share where
// none lies within every other: its conjuncts' (refinement.sharedMembers), or
// its rest's and a union of value sets beside it (readValueSetUnion), that
// first; and false where they do not. Only an enum's or a const's own lowering
// asks, so vs is no member's site (memberSite).
func (vs valueSetSite) sharedMembers(loweringContext lowering.Ctx) (admitted, bool) {
	position := vs.schema
	if vs.placement.position != nil {
		position = vs.placement.position
	}
	if shared := readLoweredUnion(loweringContext, position).sharedMembers; shared != nil {
		return shared.members, true
	}
	refinement, refines := refinementOf(loweringContext, position, vs.nodePointer())
	return refinement.admittedTogether, refines && refinement.setsIntersect
}

// enumMembers returns the members of the enum vs's set writes the node holds:
// each, but where the position's value sets intersect (sharedMembers), those
// they share of the kinds every conjunct leaves.
func (vs valueSetSite) enumMembers(loweringContext lowering.Ctx) []*yaml.Node {
	members := vs.schema.Enum()
	shared, setsIntersect := vs.sharedMembers(loweringContext)
	if !setsIntersect {
		return members
	}
	return slices.DeleteFunc(slices.Clone(members), func(member *yaml.Node) bool {
		key, kind, keyed := memberOf(member)
		return !keyed || !shared.hasMember(key) || kind&shared.kinds == 0
	})
}

// constEnumOverlap is how the const and the enum one schema writes overlap,
// where they share no member (constEnumOverlapOf).
type constEnumOverlap uint8

const (
	// constEnumNotDisjoint marks no such pair: a const or an enum alone, a null
	// const, sets sharing a member, or one the read cannot answer.
	constEnumNotDisjoint constEnumOverlap = iota
	// constEnumExcludedByType marks sets of one value type the schema's type
	// excludes, which lower as the const as written (enumEntries, lowerConst).
	constEnumExcludedByType
	// constEnumEmpty marks sets of one value type a primitive names: the closed
	// empty Enum of that type (emptyConstSet).
	constEnumEmpty
	// constBesideEmptyEnum marks `enum: []` beside a const it lies within: the
	// closed empty Enum the const's value types, the empty enum the one fact,
	// keeping the const (lowerConst).
	constBesideEmptyEnum
	// constEnumBottom marks sets of lists, of objects or of differing value types,
	// which type no Enum: the bottom a false schema lowers to
	// (lowerConstEnumBottom).
	constEnumBottom
)

// constEnumOverlapOf returns how the const and the enum schema writes itself
// overlap, their members read as a refinement reads them (memberSetOf), once a
// run, so the two written flat lower as the same sets on two allOf entries do
// (docs/compilers/openapi.md#enum-const). A set past the members one read takes
// is no pair, as the read is cut there.
func constEnumOverlapOf(loweringContext lowering.Ctx, schema *statement.Schema) constEnumOverlap {
	constant := schema.Const()
	if constant == nil || !enumWritten(schema) || len(schema.Enum()) >= maxAdmissionMembers {
		return constEnumNotDisjoint
	}
	constSet := memberSetOf(loweringContext, valueSetOf{schema, "const"}, []*yaml.Node{constant})
	enumSet := memberSetOf(loweringContext, valueSetOf{schema, "enum"}, schema.Enum())
	if constSet.unread || enumSet.unread || constSet.kinds&kindNull != 0 {
		return constEnumNotDisjoint
	}
	if len(schema.Enum()) == 0 {
		return constBesideEmptyEnum
	}
	for key := range constSet.values {
		if _, shared := enumSet.values[key]; shared {
			return constEnumNotDisjoint
		}
	}
	kinds := constSet.kinds & enumSet.kinds
	switch {
	case kinds == 0 || kinds == kindArray || kinds == kindObject:
		return constEnumBottom
	case kinds&writtenKinds(schema, false) == 0:
		return constEnumExcludedByType
	default:
		return constEnumEmpty
	}
}

// valueSetPrincipal returns the inline principal of refinementValue that lowers
// to a value set, an enum, a const or a type of null alone, whose node sits
// at the position, and false where refinementValue's principal is none, a $ref,
// one writing the union the position is, as the same keywords written flat
// lower it (lowerConjunctionUnion), or another schema.
func valueSetPrincipal(refinementValue refinement) (allOfEntry, bool) {
	allOfEntryValue := refinementValue.principal
	if allOfEntryValue == nil || allOfEntryValue.schema.Ref != nil || refinementValue.unionPrincipal {
		return allOfEntry{}, false
	}
	if lowered := principalDispatch(*allOfEntryValue).lowered; lowered == "const" || lowered == "enum" || lowered == "" && typeOfNullAlone(allOfEntryValue.schema.Schema) {
		return *allOfEntryValue, true
	}
	return allOfEntry{}, false
}

// chosenSetKeyword names the keyword of the value set refinementValue, a
// refinement of schema whose conjuncts share no value, is chosen for: its
// inline principal's, else the one written beside the allOf, an enum or a const
// either way (chosenSetConjunct).
func chosenSetKeyword(refinementValue refinement, schema *statement.Schema) string {
	if entry, ok := valueSetPrincipal(refinementValue); ok {
		return principalDispatch(entry).lowered
	}
	return dispatchOf(schema).besideAllOf().lowered
}

// principalDispatch is the dispatch of the inline principal e's own keywords:
// a flattened wrapper's allOf is no rival of its value set, its entries being
// conjuncts of the position (allOfEntries).
func principalDispatch(allOfEntryValue allOfEntry) dispatch {
	dispatchValue := dispatchOf(allOfEntryValue.schema.Schema)
	if allOfEntryValue.wrapper {
		return dispatchValue.besideAllOf()
	}
	return dispatchValue
}

// lowerPrincipalValueSet lowers the value set allOfEntryValue, r's inline
// principal, writes at pointer, the position schema is written at, so one node
// names the position whichever conjunct decides it
// (docs/compilers/openapi.md#allof-refinement). What allOfEntryValue writes
// beside its set that the node has no field for is kept on it, each keyword at
// its own pointer, as on any node a schema lowers to. What the position keeps
// unread of its own keywords is returned apart, ownDiags, reported after what
// the principal keeps (settleNode).
func lowerPrincipalValueSet(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, allOfEntryValue allOfEntry, pointer jsontext.Pointer,
) (built builtPosition, diags, ownDiags []ir.Diagnostic) {
	entrySchema := allOfEntryValue.schema.Schema
	dispatch := principalDispatch(allOfEntryValue)
	placement := nodePlacement{position: schema, positionPointer: pointer}
	site := valueSetSite{schema: entrySchema, pointer: allOfEntryValue.pointer, placement: placement}
	var builtDiags []ir.Diagnostic
	switch dispatch.lowered {
	case "const":
		built, builtDiags = lowerConst(loweringContext, types, site)
	case "enum":
		built, builtDiags = lowerEnum(loweringContext, types, site)
	default:
		built = lowerNullAlone(loweringContext, types, site)
	}
	var keptDiags []ir.Diagnostic
	if built.node != nil {
		// What the build added as pending keeps for the node follows what its readers
		// add, as the settlement orders them.
		buildPendingKeeps := built.pendingKeeps
		built.pendingKeeps = annotation.PendingKeeps{}
		keptDiags = keepUnread(loweringContext, entrySchema, allOfEntryValue.pointer, &built, dispatch, placement)
		built.pendingKeeps.AddAll(buildPendingKeeps)
		// The position's own keywords type the value set as a conjunct does, and
		// it keeps unread what they leave before the principal keeps its own. A
		// value set of the other keyword the position writes is one the
		// principal's choice passes over, kept as written beside it.
		ownBuilt := builtPosition{node: built.node, id: built.id, read: valueSetReadsBeside(loweringContext, schema, entrySchema, built.node) | valueSetBoundsRead(schema, built.node, site.homesOf(loweringContext, built.node))}
		ownDispatch := dispatchOf(schema).besideAllOf()
		apart := site.sharesNoMember(loweringContext)
		refinementValue, _ := refinementOf(loweringContext, schema, pointer)
		for _, rival := range []string{"enum", "const"} {
			switch {
			case !hasKey(schema, rival):
			case apart || refinementValue.emptyEnumType != "":
				// Sets sharing no member are each kept, the position's as its
				// node holds none of their members, and none passed over.
				ownDiags = append(ownDiags, keepChosenSet(loweringContext, builtKeeps{}, &built.node.Common().Unmodeled, placedValueSet(schema, pointer, nodePlacement{}), rival)...)
				ownBuilt.read |= keyBit(rival)
			case rival != dispatch.lowered && dispatch.lowered != "":
				ownDispatch.lowered, ownDispatch.skipped = dispatch.lowered, append(ownDispatch.skipped, rival)
				ownBuilt.read &^= keyBit(rival)
			}
		}
		ownDiags = append(ownDiags, keepUnread(loweringContext, schema, pointer, &ownBuilt, ownDispatch, nodePlacement{})...)
	}
	return built, slices.Concat(builtDiags, keptDiags), ownDiags
}

// setType is the ValueType of the Enum or Literal a refinement's value set
// lowers to, the zero setType where it lowers to no such node
// (refinedValueType), read through valueType.
type setType struct {
	primitive ir.PrimitiveKind
	lowers    bool
}

// typedSet is the setType of a value set lowering to a node of primitive.
func typedSet(primitive ir.PrimitiveKind) setType { return setType{primitive: primitive, lowers: true} }

// valueType returns the ValueType t names, and false where the value set
// lowers to no Enum or Literal.
func (t setType) valueType() (ir.PrimitiveKind, bool) { return t.primitive, t.lowers }

// refinedValueType returns the ValueType of the Enum or Literal the refinement
// refinementValue of schema, written at pointer, lowers to, as its build types
// it, and none where it lowers to no such node: its principal is a $ref or no
// value set, or its set lowers to a union of literals or the top type. It reads
// the source alone, so a reader of the position asks no registry.
func refinedValueType(loweringContext lowering.Ctx, refinementValue refinement, schema *statement.Schema, pointer jsontext.Pointer) setType {
	site := placedValueSet(schema, pointer, nodePlacement{})
	dispatch := dispatchOf(schema).besideAllOf()
	if entry, ok := valueSetPrincipal(refinementValue); ok {
		site = valueSetSite{schema: entry.schema.Schema, pointer: entry.pointer, placement: nodePlacement{position: schema, positionPointer: pointer}}
		dispatch = principalDispatch(entry)
	} else if refinementValue.principal != nil {
		return setType{}
	}
	switch dispatch.lowered {
	case "enum":
		return enumSetType(loweringContext, site)
	case "const":
		return constSetType(loweringContext, site)
	case "":
		if refinementValue.sharesNoMember {
			return typedSet(refSetsType(loweringContext, site, refinementValue.admittedTogether))
		}
	}
	if !typeOfNullAlone(site.schema) {
		return setType{}
	}
	return typedSet(site.enumType(loweringContext, admitsEvery, ir.PrimitiveAny))
}

// lowerRefSets lowers schema, written at pointer, whose conjuncts' value sets
// share no member where none of them is inline, a $ref's target stating each
// (leastSet): the closed Enum with no member of their one value type, typed as
// an inline set sharing none is (emptyConstSet), admittedTogether being what
// they admit together. The refinement keeps each $ref (keepRefConjuncts).
func lowerRefSets(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, pointer jsontext.Pointer, admittedTogether admitted) builtPosition {
	site := placedValueSet(schema, pointer, nodePlacement{})
	return internNode(loweringContext, types, site.nodePointer(), func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		enum := &ir.Enum{TypeCommon: common, ValueType: refSetsType(loweringContext, site, admittedTogether), Closed: true}
		return enum, valueSetReads(loweringContext, schema, enum)
	})
}

// refSetsType is the ValueType of the closed empty Enum value sets sharing no
// member lower to at site, admittedTogether being what they admit together: the
// primitive an Enum of their members takes (enumMemberForm), a number being a
// number whatever its kind, narrowed as the site types it.
func refSetsType(loweringContext lowering.Ctx, site valueSetSite, admittedTogether admitted) ir.PrimitiveKind {
	primitive := ir.PrimitiveNumber
	switch admittedTogether.kinds &^ kindNull {
	case kindString:
		primitive = ir.PrimitiveString
	case kindBoolean:
		primitive = ir.PrimitiveBool
	default:
	}
	return site.enumType(loweringContext, admitsEvery, primitive)
}

// enumSetType is refinedValueType for an enum: the Enum's ValueType, as
// lowerEnum gives it, and none where the enum lowers to anything else.
func enumSetType(loweringContext lowering.Ctx, site valueSetSite) setType {
	written := site.schema.Enum()
	if !loweringContext.Limits.MaxEnumMembers.Admits(len(written)) {
		return setType{}
	}
	kept := slices.DeleteFunc(readEnum(written, site.pointer), enumEntry.isNull)
	primitive, ok := enumMemberPrimitive(kept)
	if !ok {
		return setType{primitive: site.enumType(loweringContext, admitsEvery, primitive)}
	}
	return typedSet(site.enumType(loweringContext, func(primitiveKind ir.PrimitiveKind) bool { return entriesAre(kept, primitiveKind) }, primitive))
}

// constSetType is refinedValueType for a const: the Literal's ValueType, or
// the ValueType of the Enum with no member a null lowers to, and none where
// the value converts to none.
func constSetType(loweringContext lowering.Ctx, site valueSetSite) setType {
	val, err := value.FromNode(site.schema.Const())
	if err == nil && val.Kind == ir.ValueNull {
		return typedSet(site.enumType(loweringContext, admitsEvery, ir.PrimitiveAny))
	}
	return setType{primitive: site.literalType(loweringContext, val), lowers: err == nil}
}

// enumType is the ValueType an Enum of members classified as memberPrimitive
// takes at vs (enumValueType), admits saying whether every member is a value of
// a primitive, narrowed where its position refines.
func (vs valueSetSite) enumType(loweringContext lowering.Ctx, admits func(ir.PrimitiveKind) bool, memberPrimitive ir.PrimitiveKind) ir.PrimitiveKind {
	return vs.valueType(loweringContext, enumValueType(vs.schema, admits, memberPrimitive), admits)
}

// admitsEvery is what enumType asks of an Enum with no member: every value of
// any primitive is one of its members, as there is none.
func admitsEvery(ir.PrimitiveKind) bool { return true }

// literalType is the ValueType a Literal of val takes at vs
// (literalValueType), narrowed where its position refines.
func (vs valueSetSite) literalType(loweringContext lowering.Ctx, val ir.Value) ir.PrimitiveKind {
	return vs.valueType(loweringContext, literalValueType(vs.schema, val), func(primitiveKind ir.PrimitiveKind) bool {
		return ir.PrimitiveAdmits(primitiveKind, val) == ir.AdmitsYes
	})
}

// valueTypeHoldsFormat reports whether a value set typed primitive holds the
// format schema pairs with its type: primitive is that format's primitive or a
// narrower one.
func valueTypeHoldsFormat(primitive ir.PrimitiveKind, schema *statement.Schema) bool {
	paired, ok := formatPrimitive(schema)
	return ok && narrowsOrIs(primitive, paired)
}

// conjunctPrimitive returns, of own and the primitive each conjunct of r
// selects (declaredPrimitive), the one narrowing every other, and own where
// none does: two formats neither of which narrows the other say no one
// primitive. The conjuncts are s, each inline entry, and what decides what a
// $ref entry lands on (conjunctSchemas). own is "" for a value no primitive
// types, which none fits, so it remains.
func conjunctPrimitive(loweringContext lowering.Ctx, refinementValue refinement, schema *statement.Schema, own ir.PrimitiveKind, fits func(ir.PrimitiveKind) bool) ir.PrimitiveKind {
	primitives := []ir.PrimitiveKind{own}
	for _, cs := range conjunctSchemas(loweringContext, refinementValue, schema) {
		if primitive, ok := declaredPrimitive(cs, fits); ok {
			primitives = append(primitives, primitive)
		} else if primitive, ok := typelessFormatPrimitive(cs, fits); ok {
			primitives = append(primitives, primitive)
		}
	}
	for _, primitiveKind := range primitives {
		if !slices.ContainsFunc(primitives, func(irPrimitiveKind ir.PrimitiveKind) bool { return !narrowsOrIs(primitiveKind, irPrimitiveKind) }) {
			return primitiveKind
		}
	}
	return own
}

// conjunctSchemas returns the schemas whose keywords r's conjuncts write: s, the
// keywords beside the allOf, then each entry, a $ref's being what decides what
// it lands on, read past a chain of $refs and refinements (DecidingSchema), and
// an inline one's less what its conjuncts write otherwise (foldingNode), so a
// type two entries state alike types the set where their formats disagree.
func conjunctSchemas(loweringContext lowering.Ctx, refinementValue refinement, schema *statement.Schema) []*statement.Schema {
	out := []*statement.Schema{schema}
	for i, entry := range refinementValue.comp.entries {
		entrySchema := entry.schema.Schema
		if entry.schema.Ref != nil {
			entrySchema = DecidingSchema(loweringContext, refBranchTarget(loweringContext, entry.schema))
		} else if stated(entrySchema) {
			entrySchema = foldingNode(loweringContext, schema, i, entrySchema)
		}
		if stated(entrySchema) {
			out = append(out, entrySchema)
		}
	}
	return out
}

// typelessFormatPrimitive returns the primitive the format schema writes with
// no type selects beside the type it is defined for, where fits says the
// values are of it: a format applies to the instances of its type wherever it
// is written, so on a conjunct it types the set as beside the conjunction's
// type (docs/compilers/openapi.md#allof-refinement).
func typelessFormatPrimitive(schema *statement.Schema, fits func(ir.PrimitiveKind) bool) (ir.PrimitiveKind, bool) {
	format := writtenFormat(schema)
	if format == "" || writesType(schema) {
		return "", false
	}
	for _, kind := range []statement.JSONSchemaTypeName{statement.KindInteger, statement.KindNumber, statement.KindString, statement.KindBoolean} {
		if primitive, known := typeformat.Lookup(string(kind) + "/" + format); known && fits(primitive) {
			return primitive, true
		}
	}
	return "", false
}

// narrowsOrIs reports whether primitiveKind is irPrimitiveKind or narrower.
func narrowsOrIs(primitiveKind, irPrimitiveKind ir.PrimitiveKind) bool {
	rel := typeformat.Relate(primitiveKind, irPrimitiveKind)
	return rel == typeformat.Same || rel == typeformat.ANarrower
}

// declaredPrimitive returns the primitive schema's type and format select, else
// its type alone, where fits says its values are of it, as a value set's own
// schema types it (literalValueType), and false where schema selects none they
// fit.
func declaredPrimitive(schema *statement.Schema, fits func(ir.PrimitiveKind) bool) (ir.PrimitiveKind, bool) {
	if primitive, paired := formatPrimitive(schema); paired && fits(primitive) {
		return primitive, true
	}
	if types := effectiveTypes(schema); len(types) == 1 {
		if primitive, known := typeformat.Lookup(string(types[0])); known && fits(primitive) {
			return primitive, true
		}
	}
	return "", false
}

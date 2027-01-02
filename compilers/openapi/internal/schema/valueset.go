// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// valueSetSite is where a value set lowers: schema, the schema writing it at
// pointer, and the node it lowers to, placed where placement says
// (docs/compilers/openapi.md#allof-refinement), unionMembers marking the
// members of a union of value sets beside a rest.
type valueSetSite struct {
	schema       *schemaast.Schema
	placement    nodePlacement
	pointer      jsontext.Pointer
	unionMembers bool
}

// placedValueSet is the site of the value set schema, written at pointer,
// lowers to, its node placed where placement says.
func placedValueSet(schema *schemaast.Schema, pointer jsontext.Pointer, position *schemaast.Schema, positionPointer jsontext.Pointer) valueSetSite {
	return valueSetSite{schema: schema, pointer: pointer, placement: nodePlacement{position: position, positionPointer: positionPointer}}
}

// nodePointer returns where the node vs lowers to is placed.
func (vs valueSetSite) nodePointer() jsontext.Pointer {
	return vs.placement.pointer(vs.pointer)
}

// valueType types the node vs lowers to: own, what its set's schema selects,
// narrowed by every conjunct where its position refines, fits saying which
// primitives the values are of. Conjuncts admitting null alone leave own, and
// a union they choose leaving null alone types it by no kind, as
// `{type: 'null'}` is (docs/compilers/openapi.md#null-alone).
func (vs valueSetSite) valueType(loweringContext schemactx.Context, own ir.PrimitiveKind, fits func(ir.PrimitiveKind) bool) ir.PrimitiveKind {
	position := vs.schema
	if vs.placement.position != nil {
		position = vs.placement.position
	}
	if _, leavesNull := readLoweredUnion(loweringContext, position).besideRest.(unionLeavesNullAlone); leavesNull {
		// The conjunction admits null alone, as `{type: 'null'}` does, which
		// types its node by no kind, whatever kind the rest names.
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

// sharesNoMember reports whether vs, no member's site, lowers the value set of
// a position whose conjuncts, or whose own const and enum where it does not
// refine, state sets of one value type sharing no member.
func (vs valueSetSite) sharesNoMember(loweringContext schemactx.Context) bool {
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
// none lies within every other, a union of value sets beside its rest first,
// and false where they do not. vs is no member's site.
func (vs valueSetSite) sharedMembers(loweringContext schemactx.Context) (admitted, bool) {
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
func (vs valueSetSite) enumMembers(loweringContext schemactx.Context) []*yaml.Node {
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
	// constEnumNotDisjoint is the zero value: no such pair (a const or an enum
	// alone, a null const, sets sharing a member, or one the read cannot answer).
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
// overlap, read as a refinement reads them, so the two written flat lower as
// on two allOf entries (docs/compilers/openapi.md#enum-const). A set past what
// one read takes is no pair.
func constEnumOverlapOf(loweringContext schemactx.Context, schema *schemaast.Schema) constEnumOverlap {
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

// valueSetPrincipal returns the inline principal of refined that
// lowers to a value set, an enum, a const or a type of null alone, whose node
// sits at the position, and false for any other principal or none.
func valueSetPrincipal(refined refinement) (allOfEntry, bool) {
	entry := refined.principal
	if entry == nil || entry.schema.Ref != nil || refined.unionPrincipal {
		return allOfEntry{}, false
	}
	if lowered := principalDispatch(entry.schema.Schema, entry.wrapper).lowered; lowered == "const" || lowered == "enum" || lowered == "" && typeOfNullAlone(entry.schema.Schema) {
		return *entry, true
	}
	return allOfEntry{}, false
}

// chosenSetKeyword names the keyword of the value set refined, a
// refinement of schema whose conjuncts share no value, is chosen for: its
// inline principal's, else the one written beside the allOf, an enum or a const
// either way (chosenSetConjunct).
func chosenSetKeyword(refined refinement, schema *schemaast.Schema) string {
	if entry, ok := valueSetPrincipal(refined); ok {
		return principalDispatch(entry.schema.Schema, entry.wrapper).lowered
	}
	return dispatchOf(schema).besideAllOf().lowered
}

// principalDispatch is the dispatch of an inline principal entrySchema's own
// keywords: a flattened wrapper's allOf is no rival of its value set, its
// entries being conjuncts of the position (allOfEntries).
func principalDispatch(entrySchema *schemaast.Schema, wrapper bool) dispatch {
	dispatched := dispatchOf(entrySchema)
	if wrapper {
		return dispatched.besideAllOf()
	}
	return dispatched
}

// lowerPrincipalValueSet lowers the value set entry, the inline
// principal of schema's refinement, writes, its node at pointer, where schema
// is written, so one node names the position whichever conjunct decides it
// (docs/compilers/openapi.md#allof-refinement). ownDiags reports what the
// position keeps unread of its own keywords, after what the principal keeps.
func lowerPrincipalValueSet(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, entry allOfEntry, pointer jsontext.Pointer,
) (built builtPosition, diags, ownDiags []ir.Diagnostic) {
	entrySchema := entry.schema.Schema
	dispatch := principalDispatch(entrySchema, entry.wrapper)
	placement := nodePlacement{position: schema, positionPointer: pointer}
	site := valueSetSite{schema: entrySchema, pointer: entry.pointer, placement: placement}
	var builtDiags []ir.Diagnostic
	switch dispatch.lowered {
	case "const":
		built, builtDiags = lowerConst(loweringContext, types, site)
	case "enum":
		built, builtDiags = lowerEnum(loweringContext, types, site)
	default:
		built = lowerNullAlone(loweringContext, types, site.schema, site.nodePointer(), site.enumType(loweringContext, admitsEvery, ir.PrimitiveAny))
	}
	var keptDiags []ir.Diagnostic
	if built.node != nil {
		// What the build added as pending keeps for the node follows what its
		// readers add, as the settlement orders them.
		buildPendingKeeps := built.pendingKeeps
		built.pendingKeeps = unmodeled.Collector{}
		keptDiags = keepUnread(loweringContext, entrySchema, entry.pointer, &built, dispatch, placement.position, placement.positionPointer)
		built.pendingKeeps.AddAll(buildPendingKeeps)
		// The position's own keywords type the value set as a conjunct does, and
		// it keeps unread what they leave before the principal keeps its own. A
		// value set of the other keyword the position writes is one the
		// principal's choice passes over, kept as written beside it.
		ownBuilt := builtPosition{node: built.node, id: built.id, read: valueSetReadsBeside(loweringContext, schema, entrySchema, built.node) | valueSetBoundsRead(schema, built.node, site.homesOf(loweringContext, built.node))}
		ownDispatch := dispatchOf(schema).besideAllOf()
		apart := site.sharesNoMember(loweringContext)
		refined, _ := refinementOf(loweringContext, schema, pointer)
		for _, rival := range []string{"enum", "const"} {
			switch {
			case !hasKey(schema, rival):
			case apart || refined.emptyEnumType != "":
				// Sets sharing no member are each kept, the position's as its
				// node holds none of their members, and none passed over.
				ownDiags = append(ownDiags, keepChosenSet(loweringContext, builtKeeps{}, &built.node.Common().Unmodeled, schema, schema, pointer, rival)...)
				ownBuilt.read |= keyBit(rival)
			case rival != dispatch.lowered && dispatch.lowered != "":
				ownDispatch.lowered, ownDispatch.skipped = dispatch.lowered, append(ownDispatch.skipped, rival)
				ownBuilt.read &^= keyBit(rival)
			}
		}
		ownDiags = append(ownDiags, keepUnread(loweringContext, schema, pointer, &ownBuilt, ownDispatch, nil, "")...)
	}
	return built, slices.Concat(builtDiags, keptDiags), ownDiags
}

// setType is the ValueType of the Enum or Literal a refinement's value set
// lowers to, the zero setType where it lowers to no such node.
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
// refined of schema, written at pointer, lowers to, as its build types
// it, and none where it lowers to no such node: its principal is a $ref or no
// value set, or its set lowers to a union of literals or the top type. It reads
// the source alone, so a reader of the position asks no registry.
func refinedValueType(loweringContext schemactx.Context, refined refinement, schema *schemaast.Schema, pointer jsontext.Pointer) setType {
	site := placedValueSet(schema, pointer, nil, "")
	dispatch := dispatchOf(schema).besideAllOf()
	if entry, ok := valueSetPrincipal(refined); ok {
		site = valueSetSite{schema: entry.schema.Schema, pointer: entry.pointer, placement: nodePlacement{position: schema, positionPointer: pointer}}
		dispatch = principalDispatch(entry.schema.Schema, entry.wrapper)
	} else if refined.principal != nil {
		return setType{}
	}
	switch dispatch.lowered {
	case "enum":
		return enumSetType(loweringContext, site)
	case "const":
		return constSetType(loweringContext, site)
	case "":
		if refined.sharesNoMember {
			return typedSet(site.enumType(loweringContext, admitsEvery, refSetsPrimitive(refined.admittedTogether.kinds)))
		}
	}
	if !typeOfNullAlone(site.schema) {
		return setType{}
	}
	return typedSet(site.enumType(loweringContext, admitsEvery, ir.PrimitiveAny))
}

// lowerRefSets lowers schema, written at pointer, whose conjuncts' value sets,
// each a $ref target's, share no member: the closed Enum with no member of
// their one value type, typed as an inline set sharing none is.
func lowerRefSets(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, pointer jsontext.Pointer, kinds kindSet) builtPosition {
	site := placedValueSet(schema, pointer, nil, "")
	return internNode(loweringContext, types, site.nodePointer(), func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		enum := &ir.Enum{TypeCommon: common, ValueType: site.enumType(loweringContext, admitsEvery, refSetsPrimitive(kinds)), Closed: true}
		return enum, valueSetReadsBeside(loweringContext, schema, schema, enum)
	})
}

// refSetsPrimitive is the base PrimitiveKind of the closed empty Enum value
// sets sharing no member lower to for kinds: any number a number.
func refSetsPrimitive(kinds kindSet) ir.PrimitiveKind {
	switch kinds &^ kindNull {
	case kindString:
		return ir.PrimitiveString
	case kindBoolean:
		return ir.PrimitiveBool
	default:
		return ir.PrimitiveNumber
	}
}

// enumSetType is refinedValueType for an enum: the Enum's ValueType, as
// lowerEnum gives it, and none where the enum lowers to anything else.
func enumSetType(loweringContext schemactx.Context, site valueSetSite) setType {
	written := site.schema.Enum()
	if !loweringContext.Limits.MaxEnumMembers.Allows(len(written)) {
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
func constSetType(loweringContext schemactx.Context, site valueSetSite) setType {
	val, err := value.FromNode(site.schema.Const())
	if err == nil && val.Kind == ir.ValueNull {
		return typedSet(site.enumType(loweringContext, admitsEvery, ir.PrimitiveAny))
	}
	return setType{primitive: site.literalType(loweringContext, val), lowers: err == nil}
}

// enumType is the ValueType an Enum of members classified as memberPrimitive
// takes at vs (enumValueType), admits saying whether every member is a value of
// a primitive, narrowed where its position refines.
func (vs valueSetSite) enumType(loweringContext schemactx.Context, admits func(ir.PrimitiveKind) bool, memberPrimitive ir.PrimitiveKind) ir.PrimitiveKind {
	return vs.valueType(loweringContext, enumValueType(vs.schema, admits, memberPrimitive), admits)
}

// admitsEvery is what enumType asks of an Enum with no member: every value of
// any primitive is one of its members, as there is none.
func admitsEvery(ir.PrimitiveKind) bool { return true }

// literalType is the ValueType a Literal of val takes at vs
// (literalValueType), narrowed where its position refines.
func (vs valueSetSite) literalType(loweringContext schemactx.Context, val ir.Value) ir.PrimitiveKind {
	return vs.valueType(loweringContext, literalValueType(vs.schema, val), func(primitiveKind ir.PrimitiveKind) bool {
		return ir.CheckPrimitiveValue(primitiveKind, val) == ir.MatchValid
	})
}

// valueTypeHoldsFormat reports whether a value set typed primitive holds the
// format schema writes (paired with its own type or, when no type is written
// locally, with the type the format defines): primitive is that format's
// primitive or a narrower one.
func valueTypeHoldsFormat(primitive ir.PrimitiveKind, schema *schemaast.Schema) bool {
	if paired, ok := formatPrimitive(schema); ok {
		return narrowsOrIs(primitive, paired)
	}
	paired, ok := typelessFormatPrimitive(schema, admitsEvery)
	return ok && narrowsOrIs(primitive, paired)
}

// conjunctPrimitive returns, of own and the primitive each conjunct of
// refined selects, the one narrowing every other, and own where none
// does: two formats neither of which narrows the other say no one primitive.
// own is "" for a value no primitive types, which none fits, so it remains.
func conjunctPrimitive(loweringContext schemactx.Context, refined refinement, schema *schemaast.Schema, own ir.PrimitiveKind, fits func(ir.PrimitiveKind) bool) ir.PrimitiveKind {
	primitives := []ir.PrimitiveKind{own}
	for _, cs := range conjunctSchemas(loweringContext, refined, schema) {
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

// conjunctSchemas returns the schemas whose keywords refined's
// conjuncts write: schema, then each entry, a $ref's being what decides what
// it lands on, and an inline one's less what its conjuncts write otherwise, so
// a type two entries state alike types the set where their formats disagree.
func conjunctSchemas(loweringContext schemactx.Context, refined refinement, schema *schemaast.Schema) []*schemaast.Schema {
	out := []*schemaast.Schema{schema}
	for i, entry := range refined.comp.entries {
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
// values are of it: a format applies to its type's instances wherever it is
// written (docs/compilers/openapi.md#allof-refinement).
func typelessFormatPrimitive(schema *schemaast.Schema, fits func(ir.PrimitiveKind) bool) (ir.PrimitiveKind, bool) {
	format := writtenFormat(schema)
	if format == "" || writesType(schema) {
		return "", false
	}
	for _, kind := range []schemaast.JSONSchemaTypeName{schemaast.KindInteger, schemaast.KindNumber, schemaast.KindString, schemaast.KindBoolean} {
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
func declaredPrimitive(schema *schemaast.Schema, fits func(ir.PrimitiveKind) bool) (ir.PrimitiveKind, bool) {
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

// withUnionNotes returns entries, the members of vs's enum, each holding what
// the branch of the union beside it writing that member alone says of it
// (unionNotesBesideSet), as the member of a union of value sets filtered by
// the rest holds it.
func (vs valueSetSite) withUnionNotes(loweringContext schemactx.Context, entries []enumEntry) []enumEntry {
	position := vs.schema
	if vs.placement.position != nil {
		position = vs.placement.position
	}
	notes := unionNotesBesideSet(loweringContext, position, vs.nodePointer())
	if len(notes) == 0 {
		return entries
	}
	for i := range entries {
		if key, _, keyed := memberOf(entries[i].node); keyed {
			entries[i].notes = notes[key]
		}
	}
	return entries
}

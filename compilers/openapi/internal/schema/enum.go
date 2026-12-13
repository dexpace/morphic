// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/base64"
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// lowerEnum hoists the `enum` site's schema writes as a closed Enum at the
// site's position (docs/compilers/openapi.md#enum-const). A heterogeneous or
// non-scalar member set becomes a Union of Literals over the members, with an
// info diagnostic; an empty list takes emptyEnum.
//
// A member count past the budget lowers as the top type with an error
// diagnostic, checked first because both paths cost per member, amplifying a
// small source (GitHub #75).
//
// A `null` entry is neither member nor variant but the reference's Nullable
// bit, which schemaAdmitsNull decides at every site (enumEntries), so a list
// of null alone is an Enum with no member.
func lowerEnum(loweringContext lowering.Ctx, types *compile.Types, site valueSetSite) (builtPosition, []ir.Diagnostic) {
	if typeExcludesEnumMember(site.schema) {
		return lowerNullTypedEnum(loweringContext, types, site.schema, site.pointer, site.nodePointer(), site.enumType(loweringContext, admitsEvery, ir.PrimitiveAny))
	}
	var diags []ir.Diagnostic
	var pendingKeeps annotation.PendingKeeps
	keeps := builtKeeps{pendingKeeps: &pendingKeeps, pointer: site.pointer, position: site.placement.position, positionPointer: site.placement.positionPointer}
	built := internNode(loweringContext, types, site.nodePointer(), func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		typeDef, buildDiags := buildEnumDef(loweringContext, types, site, common, keeps)
		diags = append(diags, buildDiags...)
		return typeDef, valueSetReadsBeside(loweringContext, site.schema, site.schema, typeDef) | valueSetBoundsRead(site.schema, typeDef, site.homesOf(loweringContext, typeDef))
	})
	built.pendingKeeps.AddAll(pendingKeeps)
	return built, diags
}

// buildEnumDef builds the TypeDef an enum at site lowers to: empty/intersected
// enums, budget overflow fallback to Any, or an Enum / Union of literals with
// its intersected sets and bounds settled.
func buildEnumDef(loweringContext lowering.Ctx, types *compile.Types, site valueSetSite, common ir.TypeCommon, keeps builtKeeps) (ir.TypeDef, []ir.Diagnostic) {
	members := site.enumMembers(loweringContext)
	_, setsIntersect := site.sharedMembers(loweringContext)
	position := site.placement.positionOrSchema(site.schema)
	if len(members) == 0 {
		if setsIntersect {
			// The value sets share no member: no value satisfies the position.
			enum := &ir.Enum{TypeCommon: common, ValueType: site.enumType(loweringContext, admitsEvery, ir.PrimitiveAny), Closed: true}
			return enum, keepIntersectedEnum(loweringContext, keeps, &enum.Unmodeled, site.schema, position, site.pointer, site.nodePointer())
		}
		return emptyEnum(loweringContext, site, common, keeps)
	}
	if count := len(members); !loweringContext.Limits.MaxEnumMembers.Admits(count) {
		return &ir.Any{TypeCommon: common}, []ir.Diagnostic{enumPastBudget(loweringContext, site.pointer, count)}
	}
	entries := site.withUnionNotes(loweringContext, readEnum(members, site.pointer))
	diags := enumRepeats(loweringContext, site.schema, entries)
	takes := site.boundTakes(loweringContext)
	node, nodeDiags := enumNode(loweringContext, types, site, common, entries, takes, keeps)
	diags = append(diags, nodeDiags...)
	switch typed := node.(type) {
	case *ir.Union:
		if setsIntersect {
			diags = append(diags, keepIntersectedEnum(loweringContext, keeps, &typed.Unmodeled, site.schema, position, site.pointer, site.nodePointer())...)
		}
	case *ir.Enum:
		diags = finishEnumNode(loweringContext, site, typed, takes, setsIntersect, keeps, diags)
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return node, diags
}

// keepIntersectedEnum keeps schema's enum verbatim and reports members refused
// by intersecting sets when the lowered node holds only what the sets share.
func keepIntersectedEnum(loweringContext lowering.Ctx, keeps builtKeeps, unmodeled *ir.Unmodeled, schema, position *statement.Schema,
	pointer, nodePointer jsontext.Pointer,
) []ir.Diagnostic {
	return append(keepChosenSet(loweringContext, keeps, unmodeled, schema, position, pointer, "enum"), refusedSetMemberReports(loweringContext, position, nodePointer)...)
}

// finishEnumNode settles empty intersections, value-set bounds, and member-vs-
// bound warnings on an ir.Enum lowered at site.
func finishEnumNode(loweringContext lowering.Ctx, site valueSetSite, enum *ir.Enum, takes kindSet, setsIntersect bool,
	keeps builtKeeps, diags []ir.Diagnostic,
) []ir.Diagnostic {
	position := site.placement.positionOrSchema(site.schema)
	if site.sharesNoMember(loweringContext) {
		// The sets the conjuncts state share no member: no value of the
		// type satisfies the position (refinement.sharesNoMember).
		enum.Members = nil
		diags = append(diags, keepChosenSet(loweringContext, keeps, &enum.Unmodeled, site.schema, position, site.pointer, "enum")...)
	}
	if setsIntersect {
		diags = append(diags, keepIntersectedEnum(loweringContext, keeps, &enum.Unmodeled, site.schema, position, site.pointer, site.nodePointer())...)
	}
	enum.Constraints, diags = withValueSetBounds(loweringContext, site.schema, site.pointer, site.placement.position, site.placement.positionPointer, &enum.Unmodeled, boundHomes{value: takes}.heldOver(primitiveRoot(enum.ValueType), takes), diags, keeps)
	return append(diags, boundsRefuseEveryMember(loweringContext, site.nodePointer(), enum)...)
}

// maxValueSetAdmissionJudgments bounds cumulative value-admission judgments per
// value-set check so adversarial patterns cannot stall lowering.
const maxValueSetAdmissionJudgments = 1 << 20

// boundsRefuseEveryMember is the one warning the Enum at nodePointer draws, at
// the position, where its bounds refuse every member it lists
// (docs/compilers/openapi.md#enum-const). The members and bounds stay as
// written. Bounds admitting no value of a member's kind at all are the cause,
// which pass reports, so they draw nothing here.
func boundsRefuseEveryMember(loweringContext lowering.Ctx, nodePointer jsontext.Pointer, enum *ir.Enum) []ir.Diagnostic {
	if len(enum.Members) == 0 || enum.Constraints == nil {
		return nil
	}
	reader := enumBoundsReader(loweringContext)
	left := maxValueSetAdmissionJudgments
	for _, enumMember := range enum.Members {
		if ir.ConstraintsAdmitNoValue(enum.Constraints, enumMember.Value.Kind) {
			return nil
		}
		admission, used, ok := reader.ConstraintsAdmitWithin(enum.Constraints, enumMember.Value, left)
		left -= used
		if !ok || admission != ir.AdmitsNo {
			return nil
		}
	}
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, nodePointer,
		"the enum and the bounds this schema writes share no value, each member lying outside the bounds, so no "+
			"instance satisfies it; it lowered as the enum as written, holding the bounds in its constraints — "+
			"widen the bounds or remove the excluded members")}
}

// enumPastBudget is the error a value set written at pointer, listing count
// members, more than the enum budget admits, draws where it lowers as any.
func enumPastBudget(loweringContext lowering.Ctx, pointer jsontext.Pointer, count int) ir.Diagnostic {
	return loweringContext.DiagAt(ir.SeverityError, diag.BudgetExceeded, pointer,
		"enum declares %d members, past the %d-member budget; lowered as any", count, loweringContext.Limits.MaxEnumMembers.Cap())
}

// enumNode builds the node a value set listing entries lowers to at site: the
// closed Enum of the entries enumEntries keeps, whose bounds its caller reads,
// or, where no one Enum holds them, the Union of literals over them holding its
// bounds itself. An enum and a union of value sets beside a rest
// (lowerMembersFilteredByRest) both lower through it.
func enumNode(loweringContext lowering.Ctx, types *compile.Types, site valueSetSite, common ir.TypeCommon, entries []enumEntry, takes kindSet,
	keeps builtKeeps,
) (ir.TypeDef, []ir.Diagnostic) {
	kept, diags := enumEntries(loweringContext, site.schema, entries)
	members, memberPrimitive, ok := enumMembers(kept, common.ID)
	if !ok {
		union, unionDiags := enumAsUnion(loweringContext, types, site.schema, site.pointer, site.unionMembers, common, kept)
		homes := boundHomes{value: takes}.heldOver(valueSetNodeRoot(site.schema, union, kept), takes)
		union.Constraints, unionDiags = withValueSetBounds(loweringContext, site.schema, site.pointer, site.placement.position, site.placement.positionPointer, &union.Unmodeled, homes, unionDiags, keeps)
		deferUnionBoundsCheck(loweringContext, types, union, site.nodePointer())
		return union, append(diags, unionDiags...)
	}
	return &ir.Enum{
		TypeCommon: common,
		ValueType:  site.enumType(loweringContext, func(primitiveKind ir.PrimitiveKind) bool { return enumMembersAre(members, primitiveKind) }, memberPrimitive),
		Members:    members,
		Closed:     true,
	}, diags
}

// typeExcludesEnumMember reports whether schema writes a type naming null
// alone beside an enum listing a member that is not null, which the type
// decides over (docs/compilers/openapi.md#null-alone).
func typeExcludesEnumMember(schema *statement.Schema) bool {
	return typeOfNullAlone(schema) && slices.ContainsFunc(schema.Enum(), func(node *yaml.Node) bool { return !isNullValue(node) })
}

// lowerNullTypedEnum lowers a value set whose type of null alone excludes a
// member of the enum beside it: the type decides, so it is the node of null
// alone, the enum left unread and kept verbatim, each member it excludes
// reported where it is written.
func lowerNullTypedEnum(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, pointer, nodePointer jsontext.Pointer,
	valueType ir.PrimitiveKind,
) (builtPosition, []ir.Diagnostic) {
	built := internNode(loweringContext, types, nodePointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		enum := &ir.Enum{TypeCommon: common, ValueType: valueType, Closed: true}
		return enum, valueSetReadsBeside(loweringContext, schema, schema, enum)&^keyBit("enum") | keyBit("type")
	})
	entries := readEnum(schema.Enum(), pointer)
	return built, slices.Concat(enumRepeats(loweringContext, schema, entries), excludedEnumMembers(loweringContext, entries))
}

// excludedEnumMembers reports each of entries, an enum written beside a type
// of null alone, that is not null: no value of that type, so no
// instance matches it, the enum being kept verbatim.
func excludedEnumMembers(loweringContext lowering.Ctx, entries []enumEntry) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for _, enumEntry := range entries {
		if enumEntry.isNull() {
			continue
		}
		diags = append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, enumEntry.at,
			"enum member %s is no value of the declared type null, which JSON Schema conjoins with enum and which decides "+
				"over it, so no instance matches it; the enum is kept verbatim under Unmodeled", describeEntry(enumEntry)))
	}
	return diags
}

// describeEntry spells an enum entry for a message: its value, or, for one
// converting to none, its node's text.
func describeEntry(enumEntry enumEntry) string {
	if enumEntry.err != nil {
		return strconv.Quote(enumEntry.node.Value)
	}
	return describeValue(enumEntry.val)
}

// boundTakes returns the kinds whose bounds the node vs's enum lowers to holds:
// those of the values it lists (listedKinds) that its position admits
// (boundKinds).
func (vs valueSetSite) boundTakes(loweringContext lowering.Ctx) kindSet {
	return boundKinds(loweringContext, vs.placement.positionOrSchema(vs.schema)) & listedKinds(loweringContext, vs.schema)
}

// homesOf returns the bounds typeDef, the node vs's enum lowered to, holds:
// none of a kind its root (valueSetNodeRoot) marks, which it keeps, read as the
// frame dispatching to it reads that root (boundsHeldAt), so a flattened
// entry's bound is never both held there and kept on the entry. An empty member
// list builds without calling withValueSetBounds, so it reads no bounds.
func (vs valueSetSite) homesOf(loweringContext lowering.Ctx, typeDef ir.TypeDef) boundHomes {
	entries := readEnum(vs.enumMembers(loweringContext), vs.pointer)
	if len(entries) == 0 {
		return boundHomes{}
	}
	takes := vs.boundTakes(loweringContext)
	return boundHomes{value: takes}.heldOver(valueSetNodeRoot(vs.schema, typeDef, entries), takes)
}

// listedKinds returns the kinds of the values the enum schema writes lists,
// null aside, as the run reads them once (memberSetOf), and none where one
// converts to no value, whose node holds no bound of a kind it may not list.
func listedKinds(loweringContext lowering.Ctx, schema *statement.Schema) kindSet {
	set := memberSetOf(loweringContext, valueSetOf{schema, "enum"}, schema.Enum())
	if set.unread {
		return 0
	}
	return set.kinds &^ kindNull
}

// withValueSetBounds returns the value bounds of the kinds homes.value names
// that schema, the flattened entries beside it and its position's $refs write,
// with diags and its reports appended, keeping where keeps says what no field
// states (docs/compilers/openapi.md#constraints). A bound of another kind stays
// unread, kept as on any node (keepUnread).
func withValueSetBounds(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, position *statement.Schema, positionPointer jsontext.Pointer,
	unmodeled *ir.Unmodeled, homes boundHomes, diags []ir.Diagnostic, keeps builtKeeps,
) (*ir.Constraints, []ir.Diagnostic) {
	flattenedEntries := placedFlattenedEntries(loweringContext, schema, pointer, position, positionPointer)
	posSchema := schema
	if position != nil {
		posSchema = position
	}
	reached := referredOf(loweringContext, posSchema)
	nodePointer := placedPointer(positionPointer, pointer)
	var cons *ir.Constraints
	diags = append(diags, keeps.keep(loweringContext, unmodeled, func(target *ir.Unmodeled) annotation.KeptReports {
		bounds, kept, reports := boundsKept(loweringContext, *target, schema, flattenedEntries, pointer, homes.value)
		text, textReports := heldTextKept(loweringContext, schema, flattenedEntries, pointer, homes.heldText, homes.root)
		referredText, referredReports := reached.textKept(loweringContext, homes, nodePointer)
		*target = annotation.MergeUnmodeled(annotation.MergeUnmodeled(annotation.MergeUnmodeled(*target, kept), text), referredText)
		cons = merge.Constraints(bounds, reached.constraints(loweringContext, homes.value))
		return slices.Concat(reports, textReports, referredReports)
	})...)
	return cons, append(diags, reached.walkCutReport(loweringContext, nodePointer)...)
}

// valueSetBoundsRead returns the value bounds set writes that typeDef, an Enum
// or a Union of literals holding what homes says, read, those it keeps as text
// of another kind among them, and none for any other node.
func valueSetBoundsRead(set *statement.Schema, typeDef ir.TypeDef, homes boundHomes) keySet {
	held := keySetOf(writtenKept(set, homes.heldText)...)
	switch node := typeDef.(type) {
	case *ir.Enum:
		return nodeBoundsRead(set, homes.value, node.Unmodeled) | held
	case *ir.Union:
		return nodeBoundsRead(set, homes.value, node.Unmodeled) | held
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return 0
}

// enumEntry is one entry of a value set as written: its node, where it is
// written, its index in its list, and the value it converts to, or why it
// converts to none.
type enumEntry struct {
	node  *yaml.Node
	err   error
	val   ir.Value
	at    jsontext.Pointer
	index int
	// notes is what the branch of a union of value sets writing the entry
	// alone says of it (filteredMemberNotes), nothing for an enum's entry.
	notes memberNotes
}

// readEnum converts each entry of the enum written at pointer once, for every
// reader of the list.
func readEnum(nodes []*yaml.Node, pointer jsontext.Pointer) []enumEntry {
	out := make([]enumEntry, 0, len(nodes))
	for i, node := range nodes {
		val, err := value.FromNode(node)
		out = append(out, enumEntry{node: node, err: err, val: val, at: jsonpointer.Append(pointer, "enum", strconv.Itoa(i)), index: i})
	}
	return out
}

// isNull reports whether e converts to the null value.
func (e enumEntry) isNull() bool { return e.err == nil && e.val.Kind == ir.ValueNull }

// enumEntries returns the entries of schema's enum that a member or a variant
// holds: each but a null, which is the reference's (lowerEnum). Two kinds of
// entry admit no instance, since JSON Schema conjoins enum with the keywords
// beside it, and each is reported at itself as a warning: a null where those
// keywords exclude null, which nothing then holds, and a value no type schema
// declares admits, kept as written beside the type kept verbatim as unread. An
// enum of null alone a conjunct beside it excludes is the conjuncts' report
// instead (nullExcludedOnlyBeside).
func enumEntries(loweringContext lowering.Ctx, schema *statement.Schema, entries []enumEntry) ([]enumEntry, []ir.Diagnostic) {
	admitsNull := slices.ContainsFunc(entries, enumEntry.isNull) && schemaAdmitsNull(loweringContext, schema)
	reported := !admitsNull && (slices.ContainsFunc(entries, func(member enumEntry) bool { return !member.isNull() }) ||
		!nullExcludedOnlyBeside(loweringContext, schema))
	types := schema.Types()
	kept := make([]enumEntry, 0, len(entries))
	var diags []ir.Diagnostic
	for _, enumEntry := range entries {
		at := enumEntry.at
		switch {
		case enumEntry.isNull():
			if reported {
				diags = append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, at,
					"enum member null admits no instance: a keyword beside the enum excludes null, and JSON "+
						"Schema conjoins the two; the member is dropped, and the reference admits no null"))
			}
			continue
		case enumEntry.err == nil && !typesAdmit(types, enumEntry.val):
			diags = append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, at,
				"enum member %s is no value of the declared type %s, which JSON Schema conjoins with enum, so no "+
					"instance matches it; the members are lowered as written", describeValue(enumEntry.val), typeList(types)))
		}
		kept = append(kept, enumEntry)
	}
	return kept, diags
}

// typesAdmit reports whether irValue is a value of one of types, by the JSON
// kinds the admission reading gives each (kindsOfTypeNameOrString,
// kindOfValue). A type no schema defines, which validation reports, admits the
// string its scalar lowers over; an empty list admits irValue.
func typesAdmit(types []statement.JSONSchemaTypeName, irValue ir.Value) bool {
	var admitted kindSet
	for _, jsonSchemaTypeName := range types {
		admitted |= kindsOfTypeNameOrString(jsonSchemaTypeName)
	}
	return len(types) == 0 || kindOfValue(irValue)&admitted != 0
}

// typeList spells a declared type set for a message: its one type, or the
// list.
func typeList(types []statement.JSONSchemaTypeName) string {
	names := make([]string, 0, len(types))
	for _, jsonSchemaTypeName := range types {
		names = append(names, string(jsonSchemaTypeName))
	}
	if len(names) == 1 {
		return names[0]
	}
	return "[" + strings.Join(names, ", ") + "]"
}

// describeValue spells irValue for a message: a scalar as JSON writes it, and a
// value JSON writes no scalar for by its kind.
func describeValue(irValue ir.Value) string {
	switch irValue.Kind {
	case ir.ValueString, ir.ValueSymbol:
		return strconv.Quote(irValue.String)
	case ir.ValueNumber:
		return string(irValue.Number)
	case ir.ValueBool:
		return strconv.FormatBool(irValue.Bool)
	case ir.ValueNull:
		return "null"
	case ir.ValueBytes, ir.ValueList, ir.ValueObject, ir.ValueRefKind, ir.ValueConstructor,
		ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN:
		return "of kind " + string(irValue.Kind)
	default:
		return "of kind " + string(irValue.Kind)
	}
}

// emptyEnum lowers `enum: []`, a value space that accepts no instance, as a
// closed Enum with no member and one warning. The IR has no bottom type, but a
// closed Enum admits only its members, so this is exact.
//
// It avoids enumAsUnion, which would yield a Union with no variants: a node
// irverify rejects as ir/union-no-variants and no reader can act on (GitHub
// #318).
//
// ValueType is what the declaration selects, else the top type. Whether a
// reference admits null is not settled here: schemaAdmitsNull reads the type
// keyword at each use site (GitHub #288).
func emptyEnum(loweringContext lowering.Ctx, site valueSetSite, common ir.TypeCommon, keeps builtKeeps) (ir.TypeDef, []ir.Diagnostic) {
	diags := []ir.Diagnostic{emptyEnumFinding(loweringContext, site.pointer)}
	enum := &ir.Enum{
		TypeCommon: common,
		ValueType:  site.enumType(loweringContext, admitsEvery, ir.PrimitiveAny),
		Closed:     true,
	}
	if site.sharesNoMember(loweringContext) {
		// Chosen among sets sharing no member, it is kept as every set is
		// (emptySetApart).
		diags = append(diags, keepChosenSet(loweringContext, keeps, &enum.Unmodeled, site.schema, site.placement.positionOrSchema(site.schema), site.pointer, "enum")...)
	}
	return enum, diags
}

// emptyEnumFinding is the one warning `enum: []`, written at the schema at
// pointer, draws.
func emptyEnumFinding(loweringContext lowering.Ctx, pointer jsontext.Pointer) ir.Diagnostic {
	return loweringContext.DiagAt(ir.SeverityWarning, diag.EmptyEnum, pointer,
		"enum declares no member, so this position accepts no value; lowered as a closed enum with no members")
}

// enumMembers converts the entries enumEntries kept into scalar members,
// reporting ok=false for an entry that converts to no value, a non-scalar
// member or members heterogeneous in kind. No entry kept is an Enum with no
// member, whose PrimitiveKind is the top type's; otherwise the PrimitiveKind is
// the one every member maps to, meaningful only when ok.
//
// Each member's ID is keyed by its value beneath enum, the enum's ID, and a
// repeat is kept, numbered; enumRepeats reports it. An ID no member fits under
// keeps none.
func enumMembers(entries []enumEntry, enum ir.TypeID) ([]ir.EnumMember, ir.PrimitiveKind, bool) {
	members := make([]ir.EnumMember, 0, len(entries))
	occurrences := make(map[string]int, len(entries))
	primitive := ir.PrimitiveAny
	for i, enumEntry := range entries {
		memberPrimitive, text, admissible := enumMemberOf(entries, i)
		if !admissible {
			return nil, "", false
		}
		key, keyed := ir.EnumMemberKey(enumEntry.val)
		occurrences[key]++
		id, placed := ir.EnumMemberIDFor(enum, key, occurrences[key])
		if !keyed || !placed {
			return nil, "", false
		}
		primitive = memberPrimitive
		members = append(members, enumEntry.notes.onMember(ir.EnumMember{
			ID:    id,
			Name:  ir.NamingFor(text),
			Value: enumEntry.val,
		}))
	}
	return members, primitive, true
}

// enumMemberOf classifies the entry at index i of entries as an Enum member, as
// enumMemberForm does its value, and refuses one converting to no value or of
// another kind than the first, which no Enum holds beside it.
func enumMemberOf(entries []enumEntry, i int) (ir.PrimitiveKind, string, bool) {
	entry := entries[i]
	if entry.err != nil || i > 0 && entry.val.Kind != entries[0].val.Kind {
		return "", "", false
	}
	return enumMemberForm(entry.val)
}

// enumMemberPrimitive is the PrimitiveKind enumMembers gives entries, and false
// where it refuses one (enumMemberOf), read with no member built: a value
// enumMemberForm admits always has a key, and a type's ID always places one. A
// position asking only its ValueType names no member (enumSetType).
func enumMemberPrimitive(entries []enumEntry) (ir.PrimitiveKind, bool) {
	primitive := ir.PrimitiveAny
	for i := range entries {
		memberPrimitive, _, admissible := enumMemberOf(entries, i)
		if !admissible {
			return "", false
		}
		primitive = memberPrimitive
	}
	return primitive, true
}

// entriesAre reports whether every entry's value is a value of primitive, as
// enumMembersAre asks of the members they lower to.
func entriesAre(entries []enumEntry, primitive ir.PrimitiveKind) bool {
	for _, enumEntry := range entries {
		if ir.PrimitiveAdmits(primitive, enumEntry.val) != ir.AdmitsYes {
			return false
		}
	}
	return true
}

// enumAsUnion lowers the entries of a heterogeneous or non-scalar enum that
// enumEntries kept to a Union of Literals, each hoisted at the pointer its
// entry is written at, emitting one info diagnostic. The Union is exclusive where those
// entries are distinct: otherwise an instance can match two variants.
func enumAsUnion(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, pointer jsontext.Pointer, unionMembers bool,
	common ir.TypeCommon, entries []enumEntry,
) (*ir.Union, []ir.Diagnostic) {
	why := "heterogeneous or non-scalar enum lowered as a union of literals"
	if unionMembers {
		why = "the values the branches of this schema's union of value sets list are heterogeneous or non-scalar, " +
			"so they are lowered as a union of literals"
	}
	diags := []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer, "%s", why)}
	variants := make([]ir.Variant, 0, len(entries))
	for _, enumEntry := range entries {
		litBuilt, litDiags := memberLiteral(loweringContext, types, schema, enumEntry, unionMembers)
		diags = append(diags, litDiags...)
		variants = append(variants, ir.Variant{
			Name: compile.NamingHint(lowering.NameAt(loweringContext, enumEntry.at)),
			Type: ir.TypeRef{Target: litBuilt.id},
		})
	}
	return &ir.Union{
		TypeCommon: common,
		Variants:   variants,
		Exclusive:  distinctEntries(entries),
		Closed:     true,
	}, diags
}

// memberLiteral is the Literal of entry, a member of a value set lowered as a
// Union of literals: hoisted where it is written, but for a member of a union
// of value sets minted in the composed namespace at entry.at and typed by
// schema. Every such member converts to a value (branchMembers).
func memberLiteral(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, entry enumEntry, unionMembers bool) (builtPosition, []ir.Diagnostic) {
	if !unionMembers {
		return hoistLiteral(loweringContext, types, schema, entry.at, entry.at, true, func(val ir.Value) ir.PrimitiveKind {
			return literalValueType(schema, val)
		}, entry.node, entry.notes)
	}
	id := loweringContext.IDs().ComposedType(entry.at)
	common := entry.notes.onCommon(commonFor(loweringContext, id, entry.at))
	types.Register(id, &ir.Literal{TypeCommon: common, Value: entry.val, ValueType: literalValueType(schema, entry.val)})
	return builtPosition{id: id}, nil
}

// lowerConst hoists the const site's schema writes as a Literal of its value
// (hoistLiteral), but a null, which is no Literal's (nullConst), and reports,
// at the const, a value no type that schema declares admits, as enumEntries reports an enum member. The Literal
// holds the value as written, and a type it does not fit is kept
// verbatim as unread.
func lowerConst(loweringContext lowering.Ctx, types *compile.Types, site valueSetSite) (builtPosition, []ir.Diagnostic) {
	constant := site.schema.Const()
	val, err := value.FromNode(constant)
	position, nodePointer := site.placement.positionOrSchema(site.schema), site.nodePointer()
	if err == nil && val.Kind == ir.ValueNull {
		return nullConst(loweringContext, types, site.schema, site.pointer, nodePointer, site.enumType(loweringContext, admitsEvery, ir.PrimitiveAny))
	}
	if err == nil && site.sharesNoMember(loweringContext) {
		return emptyConstSet(loweringContext, types, site.schema, position, site.pointer, nodePointer, site.placement.position, site.placement.positionPointer, site.literalType(loweringContext, val))
	}
	if shared, setsIntersect := site.sharedMembers(loweringContext); err == nil && setsIntersect && shared.size() == 0 {
		// A union beside the const holds no member of it: of value sets, or of
		// typed branches refusing it.
		built, diags := emptyConstSet(loweringContext, types, site.schema, position, site.pointer, nodePointer, site.placement.position, site.placement.positionPointer, site.literalType(loweringContext, val))
		return built, append(diags, refusedSetMemberReports(loweringContext, position, nodePointer)...)
	}
	if err == nil && constEnumOverlapOf(loweringContext, site.schema) == constBesideEmptyEnum {
		// The empty enum is the one fact, its warning the one report, typed as
		// a Literal of the const is, the top type where no primitive types it
		// (docs/compilers/openapi.md#enum-const).
		built, diags := emptyConstSet(loweringContext, types, site.schema, position, site.pointer, nodePointer, site.placement.position, site.placement.positionPointer, cmp.Or(site.literalType(loweringContext, val), ir.PrimitiveAny))
		return built, append(diags, emptyEnumFinding(loweringContext, site.pointer))
	}
	if err == nil && constEnumOverlapOf(loweringContext, site.schema) == constEnumBottom {
		return lowerConstEnumBottom(loweringContext, types, nodePointer), nil
	}
	built, diags := hoistLiteral(loweringContext, types, site.schema, site.pointer, nodePointer, false, func(decoded ir.Value) ir.PrimitiveKind {
		return site.literalType(loweringContext, decoded)
	}, constant, memberNotes{})
	if err != nil {
		return built, diags // hoistLiteral reported it
	}
	if declaredTypes := site.schema.Types(); !typesAdmit(declaredTypes, val) {
		diags = append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, jsonpointer.Append(site.pointer, "const"),
			"const %s is no value of the declared type %s, which JSON Schema conjoins with const, so no instance "+
				"matches it; the literal holds the value as written", describeValue(val), typeList(declaredTypes)))
	}
	return built, diags
}

// lowerConstEnumBottom lowers a const beside an enum sharing no member with it
// to the closed Model with no member a false schema lowers to, which reads none
// of the schema's keywords, so each is kept under its own key, as the bottom of
// an allOf keeps the keywords beside it (composeBottom).
func lowerConstEnumBottom(loweringContext lowering.Ctx, types *compile.Types, nodePointer jsontext.Pointer) builtPosition {
	return internNode(loweringContext, types, nodePointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		return &ir.Model{TypeCommon: common, Additional: ir.AdditionalClosed}, 0
	})
}

// emptyConstSet lowers a const whose position's sets share no member, whose own
// enum shares none with it, or whose enum is `enum: []`, as an enum there
// lowers: the closed Enum of valueType with no member, keeping the const.
func emptyConstSet(loweringContext lowering.Ctx, types *compile.Types, schema, position *statement.Schema, pointer, nodePointer jsontext.Pointer,
	enclosingPosition *statement.Schema, positionPointer jsontext.Pointer, valueType ir.PrimitiveKind,
) (builtPosition, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	var pendingKeeps annotation.PendingKeeps
	keeps := builtKeeps{pendingKeeps: &pendingKeeps, pointer: pointer, position: enclosingPosition, positionPointer: positionPointer}
	built := internNode(loweringContext, types, nodePointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		enum := &ir.Enum{TypeCommon: common, ValueType: valueType, Closed: true}
		diags = keepChosenSet(loweringContext, keeps, &enum.Unmodeled, schema, position, pointer, "const")
		return enum, valueSetReadsBeside(loweringContext, schema, schema, enum)
	})
	built.pendingKeeps.AddAll(pendingKeeps)
	return built, diags
}

// keepChosenSet keeps verbatim the value set schema lowers at pointer where the
// node holds only some of its members, or none: as degraded_lowering, but
// validation_only where a union of typed branches beside position refuses the
// rest, as the Enum then holds every value an instance is. An entry's set is
// kept by the principal's build, which the settlement places as any conjunct's
// (docs/compilers/openapi.md#allof-refinement).
func keepChosenSet(loweringContext lowering.Ctx, keeps builtKeeps, unmodeled *ir.Unmodeled, schema, position *statement.Schema,
	pointer jsontext.Pointer, keyword string,
) []ir.Diagnostic {
	reason := ir.ReasonDegradedLowering
	if refused, _ := refusedByUnion(loweringContext, position); len(refused) > 0 {
		reason = ir.ReasonValidationOnly
	}
	return keeps.keep(loweringContext, unmodeled, func(target *ir.Unmodeled) annotation.KeptReports {
		_, diags := keepSchemaKeyword(loweringContext, target, schema, keyword, reason, pointer)
		return annotation.ReportsOf(annotation.EntryKey("", keyword), diags...)
	})
}

// nullConst lowers `const: null` as `enum: [null]` lowers (lowerEnum), to the
// node of null alone (lowerNullAlone), so no Literal holds a null
// (docs/ir/containers.md#literals). Where a keyword beside the const excludes
// null, the position admits nothing, which is reported at the const as
// enumEntries reports such a member, and where only a conjunct beside it does,
// by the report of conjuncts sharing no value (nullExcludedOnlyBeside).
func nullConst(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, pointer, nodePointer jsontext.Pointer,
	valueType ir.PrimitiveKind,
) (builtPosition, []ir.Diagnostic) {
	built := lowerNullAlone(loweringContext, types, schema, nodePointer, valueType)
	if schemaAdmitsNull(loweringContext, schema) || nullExcludedOnlyBeside(loweringContext, schema) {
		return built, nil
	}
	return built, []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, jsonpointer.Append(pointer, "const"),
		"const null admits no instance: a keyword beside the const excludes null, and JSON Schema "+
			"conjoins the two; lowered as an enum with no member, and the reference admits no null")}
}

// nullExcludedOnlyBeside reports whether only a conjunct beside schema, a value
// set of null alone, excludes null, its own keywords admitting it: the
// position's report of conjuncts sharing no value then says so, and the member
// draws none of its own (docs/compilers/openapi.md#enum-const).
func nullExcludedOnlyBeside(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	nullAnswerReadingsOf(loweringContext, loweringContext.Statements().Read(schema))
	return !ownNull(loweringContext, schema, nullSkip{}, nullAnswerMemoOf(loweringContext).settled).forbids(loweringContext)
}

// lowerNullAlone hoists at nodePointer the node schema, whose own keywords
// leave it no value but null, lowers to: a closed Enum with no member, the
// empty value space, which the nullable reference its position takes widens by
// null alone (docs/compilers/openapi.md#null-alone).
func lowerNullAlone(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, nodePointer jsontext.Pointer,
	valueType ir.PrimitiveKind,
) builtPosition {
	return internNode(loweringContext, types, nodePointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		enum := &ir.Enum{TypeCommon: common, ValueType: valueType, Closed: true}
		return enum, valueSetReadsBeside(loweringContext, schema, schema, enum)
	})
}

// lowerNullIntersection hoists the node an allOf whose conjuncts together admit
// null alone lowers to: the closed Enum with no member `{type: 'null'}` lowers
// to, typed by no conjunct, as no value of their types is left
// (docs/compilers/openapi.md#allof-refinement).
func lowerNullIntersection(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, nodePointer jsontext.Pointer) builtPosition {
	return internNode(loweringContext, types, nodePointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		enum := &ir.Enum{TypeCommon: common, ValueType: ir.PrimitiveAny, Closed: true}
		return enum, valueSetReadsBeside(loweringContext, schema, schema, enum)
	})
}

// hoistLiteral hoists a single node as a Literal type at nodePointer, or falls
// back to the schemaless top type when the node is structurally unconvertible
// — never a Literal whose Value lies about being null. It is the single entry
// point for lowering both a bare `const` schema (the position may be a
// top-level component, so internNode's ids.ForPointer keeps that component's
// stable named ID) and each individual member of a heterogeneous enum
// (enumAsUnion, always an anonymous sub-pointer).
//
// It returns the built node, plus the diagnostic an unconvertible node
// produces — none when the node converts.
func hoistLiteral(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, pointer, nodePointer jsontext.Pointer,
	member bool, valueType func(ir.Value) ir.PrimitiveKind, node *yaml.Node, notes memberNotes,
) (builtPosition, []ir.Diagnostic) {
	// Captured from inside the build rather than reported around it, which keeps
	// the report tied to the node actually being constructed. Reporting eagerly
	// would be indistinguishable today — a second visit produces the identical
	// diagnostic, which Diags.Append drops — so nothing observable rests on this;
	// it is the honest place for it, not a load-bearing one.
	var diags []ir.Diagnostic
	built := internNode(loweringContext, types, nodePointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		val, err := value.FromNode(node)
		if err != nil {
			source := "const"
			if member {
				source = "enum member"
			}
			diags = append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.DegradedConstruct, pointer,
				"%s has an unconvertible value lowered as the top type: %s — replace with a JSON-compatible value", source, err.Error()))
			top := &ir.Any{TypeCommon: common}
			return top, valueSetReadsBeside(loweringContext, schema, schema, top)
		}
		literal := &ir.Literal{TypeCommon: notes.onCommon(common), Value: val, ValueType: valueType(val)}
		return literal, valueSetReadsBeside(loweringContext, schema, schema, literal)
	})
	return built, diags
}

// literalValueType picks a Literal's ValueType as enumValueType picks an
// Enum's, for its one value: the primitive the declared type and format select,
// else the declared type's, where the value is one of it (declaredPrimitive);
// else the primitive the value's own kind declares, and none for a list or an
// object, which no primitive types. A refinement's value set is then typed by
// every conjunct (valueSetSite.valueType).
func literalValueType(schema *statement.Schema, val ir.Value) ir.PrimitiveKind {
	if primitive, ok := declaredPrimitive(schema, func(primitiveKind ir.PrimitiveKind) bool {
		return ir.PrimitiveAdmits(primitiveKind, val) == ir.AdmitsYes
	}); ok {
		return primitive
	}

	irPrimitive, _, scalar := enumMemberForm(val)
	if !scalar {
		return ""
	}

	return irPrimitive
}

// enumValueType picks an Enum's ValueType as literalValueType picks a
// Literal's: the primitive the schema's declared type and format select, as a
// scalar's are read, else the declared type's, where every member is a value of
// it (declaredPrimitive); else the primitive its members classified to. A type
// or a format the members do not fit is one no target could back the enum with,
// so it stays verbatim. It does not re-derive memberPrimitive from a ValueKind:
// enumMemberForm decided it once, for the same members.
func enumValueType(schema *statement.Schema, admits func(ir.PrimitiveKind) bool, memberPrimitive ir.PrimitiveKind) ir.PrimitiveKind {
	if primitive, ok := declaredPrimitive(schema, admits); ok {
		return primitive
	}
	return memberPrimitive
}

// valueSetReadsBeside returns what the build of typeDef, the node the value set
// schema writes lowers to, read of set beside listed, the schema writing the
// enum typeDef's members are: the value set; the type where it says nothing
// typeDef does not (valueSetTypeRead); and the format where typeDef's ValueType
// is the primitive it pairs the type with, or a narrower one
// (valueTypeHoldsFormat).
func valueSetReadsBeside(loweringContext lowering.Ctx, set, listed *statement.Schema, typeDef ir.TypeDef) keySet {
	read := keySetOf("enum", "const")
	if valueSetTypeRead(loweringContext, set, listed, typeDef) {
		read |= keyBit("type")
	}
	switch node := typeDef.(type) {
	case *ir.Enum:
		if valueTypeHoldsFormat(node.ValueType, set) {
			read |= keyBit("format")
		}
	case *ir.Literal:
		if valueTypeHoldsFormat(node.ValueType, set) {
			read |= keyBit("format")
		}
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Union, *ir.List, *ir.MapT, *ir.Tuple, *ir.External, *ir.Any:
		// The top type and the union of literals hold no ValueType.
	default:
	}
	return read
}

// valueSetTypeRead reports whether the type set writes says nothing typeDef,
// the node its value set lowers to, does not: no member is left to type; each
// member is a value of it, none naming an object or array (membersTyped); the
// Literal's value is one of it (literalTyped); each member the enum listed
// writes, which the union of literals holds, is one of it, a null where set
// reads nullable as admitting one (writtenMembersTyped); or typeDef is the top
// type, which no type contradicts.
func valueSetTypeRead(loweringContext lowering.Ctx, set, listed *statement.Schema, typeDef ir.TypeDef) bool {
	switch node := typeDef.(type) {
	case *ir.Enum:
		return len(node.Members) == 0 || membersTyped(node.Members, set) && !slices.ContainsFunc(effectiveTypes(set), structural)
	case *ir.Literal:
		return literalTyped(node, set)
	case *ir.Any:
		return true
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Union, *ir.List, *ir.MapT, *ir.Tuple, *ir.External:
	default:
	}
	_, union := typeDef.(*ir.Union)
	admitsNull := loweringContext.SchemaRules().Defines("nullable") && nullableTrue(set)
	return len(effectiveTypes(set)) == 0 || union && len(listed.Enum()) > 0 && writtenMembersTyped(set.Types(), admitsNull, listed.Enum())
}

// writtenMembersTyped reports whether every member, as an enum writes it, is a
// value of types, or a null where admitsNull says a 3.0 nullable admits one,
// as a type list naming null does: they then say nothing the Literals the
// members lower to do not. A member no value reads is none.
func writtenMembersTyped(types []statement.JSONSchemaTypeName, admitsNull bool, members []*yaml.Node) bool {
	return !slices.ContainsFunc(members, func(member *yaml.Node) bool {
		irValue, err := value.FromNode(member)
		nullAdmitted := admitsNull && irValue.Kind == ir.ValueNull
		return err != nil || !typesAdmit(types, irValue) && !nullAdmitted
	})
}

// structural reports whether typeName names an object or an array, which no
// primitive types.
func structural(typeName statement.JSONSchemaTypeName) bool {
	return typeName == statement.KindObject || typeName == statement.KindArray
}

// literalTyped reports whether lit holds the type schema declares: its
// ValueType is the primitive that one type, or the type and format, select,
// which literalValueType took because the value is one of it, or a format of
// the type, as bytes is of string, or the type is the object or array a
// composite value already is. A type set naming no shape holds where it admits
// the value; one naming several, or a type the value is not, reached no field.
func literalTyped(lit *ir.Literal, schema *statement.Schema) bool {
	types := effectiveTypes(schema)
	if len(types) == 0 {
		return typesAdmit(schema.Types(), lit.Value)
	}
	if len(types) > 1 {
		return false
	}
	if lit.Value.Kind == ir.ValueObject {
		return types[0] == statement.KindObject
	}
	if lit.Value.Kind == ir.ValueList {
		return types[0] == statement.KindArray
	}
	if primitive, paired := formatPrimitive(schema); paired && primitive == lit.ValueType {
		return true
	}
	irPrimitive, known := typeformat.Lookup(string(types[0]))
	return known && narrowsOrIs(lit.ValueType, irPrimitive)
}

// membersTyped reports whether every member of an Enum is a value of the type
// set schema declares, which then says nothing the members do not. One a member
// is no value of is a type the Enum's ValueType does not take (enumValueType).
func membersTyped(members []ir.EnumMember, schema *statement.Schema) bool {
	types := schema.Types()
	return !slices.ContainsFunc(members, func(enumMember ir.EnumMember) bool { return !typesAdmit(types, enumMember.Value) })
}

// enumMembersAre reports whether every member's value is a value of primitive.
func enumMembersAre(members []ir.EnumMember, primitive ir.PrimitiveKind) bool {
	for _, enumMember := range members {
		if ir.PrimitiveAdmits(primitive, enumMember.Value) != ir.AdmitsYes {
			return false
		}
	}
	return true
}

// enumMemberForm classifies one lowered value as an Enum member: the
// PrimitiveKind its kind declares and the literal text that names the member.
// ok=false means the kind has no place in an Enum, and the caller degrades the
// whole enum to a Union of Literals with a diagnostic.
//
// Its switch has one arm per ir.ValueKind, as ir.EnumMemberKey's does; the
// exhaustive linter fails when ir adds a kind either lacks. The default arm
// refuses a kind rather than assert a type the source never wrote.
func enumMemberForm(irValue ir.Value) (ir.PrimitiveKind, string, bool) {
	switch irValue.Kind {
	case ir.ValueString:
		return ir.PrimitiveString, irValue.String, true
	case ir.ValueSymbol:
		// An interned symbol has no primitive of its own; PrimitiveString is
		// the form it takes on a JSON wire. Unreachable from OpenAPI, whose
		// values come from YAML nodes, but ValueKind is IR-wide and this is its
		// enum home.
		return ir.PrimitiveString, irValue.String, true
	case ir.ValueNumber:
		return ir.PrimitiveNumber, string(irValue.Number), true
	case ir.ValueBool:
		return ir.PrimitiveBool, strconv.FormatBool(irValue.Bool), true
	case ir.ValueBytes:
		return ir.PrimitiveBytes, base64.StdEncoding.EncodeToString(irValue.Bytes), true
	case ir.ValueNull, ir.ValueList, ir.ValueObject, ir.ValueRefKind, ir.ValueConstructor,
		ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN:
		// Composite, reference and null values are not enum members: none has a
		// primitive to declare or a literal text form to name a member by. Nor
		// is a non-finite number, which no OpenAPI value is.
		return "", "", false
	default:
		return "", "", false
	}
}

// enumRepeats reports each entry of schema's enum whose value an earlier entry
// already holds, at the repeat's own pointer, reading the list as written
// whether it lowers to an Enum or a Union. A repeated null is reported unless a
// keyword excludes null, whose drop enumEntries reports instead. Values compare
// by valueKey, so a repeat in an Enum is a member whose ID ends in its
// occurrence number.
func enumRepeats(loweringContext lowering.Ctx, schema *statement.Schema, entries []enumEntry) []ir.Diagnostic {
	firstAt := make(map[string]int, len(entries))
	var diags []ir.Diagnostic
	for _, enumEntry := range entries {
		key, keyed := enumEntry.key()
		if !keyed {
			continue
		}
		first, repeated := firstAt[key]
		if !repeated {
			firstAt[key] = enumEntry.index
			continue
		}
		at := enumEntry.at
		switch {
		case !enumEntry.isNull():
			diags = append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.DuplicateEnumValue, at,
				"enum value repeats the entry at index %d; every occurrence is kept", first))
		case schemaAdmitsNull(loweringContext, schema):
			diags = append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.DuplicateEnumValue, at,
				"enum value null repeats the entry at index %d; the reference to this position admits null once", first))
		}
	}
	return diags
}

// distinctEntries reports that no instance equals two of entries: no value
// repeats, and each has a key, since one with none may lower to the top type.
func distinctEntries(entries []enumEntry) bool {
	seen := make(map[string]bool, len(entries))
	for _, enumEntry := range entries {
		key, keyed := enumEntry.key()
		if !keyed || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

// key returns the key e is compared by (valueKey), or false for an entry with
// none: one value.FromNode cannot read, or one it reads to a value no key is
// built for.
func (e enumEntry) key() (string, bool) {
	if e.err != nil {
		return "", false
	}
	return valueKey(e.val, 0)
}

// maxValueKeyDepth bounds valueKey's descent into nested lists and objects. A
// value is read from the source no deeper than value.FromNode's own cap, so a
// value this deep is not one an enum holds.
const maxValueKeyDepth = 128

// valueKey returns the key an enum entry is compared by. A scalar's is its
// ir.EnumMemberKey. A list's and an object's are built from their elements'
// keys, each prefixed with its length (lengthPrefixed), and an object's members
// are sorted first, since JSON Schema compares instances regardless of member
// order. A number at any depth reads as its canonical decimal, so [1] repeats
// [1.0].
//
// ok is false for a reference or a constructor, which no source enum holds, and
// for a value nested past maxValueKeyDepth.
func valueKey(irValue ir.Value, depth int) (key string, ok bool) {
	if depth > maxValueKeyDepth {
		return "", false
	}
	switch irValue.Kind {
	case ir.ValueString, ir.ValueSymbol, ir.ValueNumber, ir.ValueBool, ir.ValueBytes, ir.ValueNull:
		return ir.EnumMemberKey(irValue)
	case ir.ValueList:
		return listKey(irValue.List, depth)
	case ir.ValueObject:
		return objectKey(irValue.Object, depth)
	case ir.ValueRefKind, ir.ValueConstructor, ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN:
		return "", false
	default:
		return "", false
	}
}

// listKey returns the key of a list at depth: "l", then each element's key in
// order.
func listKey(elements []ir.Value, depth int) (string, bool) {
	var builder strings.Builder
	builder.WriteString("l")
	for _, irValue := range elements {
		key, ok := valueKey(irValue, depth+1)
		if !ok {
			return "", false
		}
		builder.WriteString(lengthPrefixed(key))
	}
	return builder.String(), true
}

// objectKey returns the key of an object at depth: "o", then each member's name
// and its value's key, the members sorted so their order does not count.
func objectKey(fields []ir.Field, depth int) (string, bool) {
	members := make([]string, 0, len(fields))
	for _, field := range fields {
		key, ok := valueKey(field.Value, depth+1)
		if !ok {
			return "", false
		}
		members = append(members, lengthPrefixed(field.Name)+lengthPrefixed(key))
	}
	slices.Sort(members)
	return "o" + strings.Join(members, ""), true
}

// lengthPrefixed writes s after its length, so a sequence of them reads back
// one way: no two sequences share a spelling. Unlike quoting, it adds the same
// few bytes at every depth, so a key grows with the value, not with its depth.
func lengthPrefixed(s string) string {
	return strconv.Itoa(len(s)) + ":" + s
}

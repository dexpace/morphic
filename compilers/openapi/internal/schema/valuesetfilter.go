// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// unionMember is one member of a union of value sets: its node, where it is
// written below the position, its key (memberOf), its kind, its value, and the
// index of the branch writing it.
type unionMember struct {
	node   *yaml.Node
	rel    jsontext.Pointer
	key    string
	kind   kindSet
	value  ir.Value
	branch int
}

// readMembersFilteredByRest is the reading of loweredUnion, a union of value
// sets c chooses beside a body stating no value set, rest (readValueSetUnion):
// one value-set conjunct, its members an anyOf's every branch's, a oneOf's
// those one branch alone holds, which the body filters (restMemberFilter). The
// position is what a flat enum of the members admitted lowers to, a branch
// holding none dead, a refused member dropped and reported; members past the
// enum budget none read (lowerFilteredMembersPastBudget). It returns false
// where nothing but notes sits beside the union, a member converts to no
// value, or the members admitted are null alone
// (docs/compilers/openapi.md#union-null-only).
func readMembersFilteredByRest(loweringContext lowering.Ctx, schema *statement.Schema, loweredUnion conjunctionUnion, rest conjunctionRest) (unionReading, bool) {
	if !writesBody(loweringContext, schema, rest) {
		return unionReading{}, false
	}
	sets, written := unionValueSets(loweringContext, loweredUnion)
	if !loweringContext.Limits.MaxEnumMembers.Admits(written) {
		// No member is converted or judged: the budget bounds that cost.
		return unionReading{dead: make([]bool, len(loweredUnion.branches())), besideRest: unionMembersFilteredByRest, admittedMembers: &unionAdmittedMembers{pastBudget: written}}, true
	}
	members, read := unionMembersOf(loweredUnion.keyword, sets)
	if !read {
		return unionReading{}, false
	}
	filter := restMemberFilterOf(loweringContext, schema, rest)
	admittedMembers := &unionAdmittedMembers{}
	out := unionReading{dead: make([]bool, len(loweredUnion.branches())), besideRest: unionMembersFilteredByRest, admittedMembers: admittedMembers}
	live := make([]bool, len(out.dead))
	for _, member := range members {
		if filter.rejects(member) {
			admittedMembers.refused = append(admittedMembers.refused, member)
			continue
		}
		admittedMembers.members = append(admittedMembers.members, member)
		live[member.branch] = true
	}
	for i := range out.dead {
		out.dead[i] = !live[i]
	}
	if len(admittedMembers.members) > 0 && !slices.ContainsFunc(admittedMembers.members, notNull) {
		return unionReading{}, false
	}
	return out, true
}

// notNull reports whether member is a value other than null.
func notNull(member unionMember) bool {
	return member.value.Kind != ir.ValueNull
}

// writesBody reports whether schema's conjunction writes a body beside its
// unions that says anything of a scalar: a keyword of schema or of an inline
// entry that is no note (writesBesideUnion), or a $ref entry whose target
// admits less than every value, null aside, rest being what the body admits.
func writesBody(loweringContext lowering.Ctx, schema *statement.Schema, rest conjunctionRest) bool {
	set := rest.set
	if set.kinds&^kindNull != kindAny&^kindNull || set.fixed || len(set.forms) > 0 || set.items != nil || writesBesideUnion(schema) {
		return true
	}
	return slices.ContainsFunc(loweringContext.Statements().Read(schema).Entries, func(entry statement.AllOfConjunct) bool {
		return entry.Ref == nil && stated(entry.Schema) && writesBesideUnion(entry.Schema)
	})
}

// unionValueSets returns the schemas of each branch of loweredUnion, a union of
// value sets (branchSchemas), and how many members they write, read with no
// member converted.
func unionValueSets(loweringContext lowering.Ctx, loweredUnion conjunctionUnion) ([][]valueSetSchema, int) {
	sets := make([][]valueSetSchema, 0, len(loweredUnion.branches()))
	written := 0
	for i, branch := range loweredUnion.branches() {
		rel := loweredUnion.keyword.branchAt(loweredUnion.rel, i)
		branch := branchSchemas(loweringContext, loweringContext.Statements().Subschema(branch), rel)
		for _, set := range branch {
			written += len(set.schemaStatement.Enum())
			if set.schemaStatement.Const() != nil {
				written++
			}
		}
		sets = append(sets, branch)
	}
	return sets, written
}

// unionMembersOf returns the members the branches of a union of value sets
// written under keyword list in sets, their schemas (unionValueSets), in the
// order they write them, each once, JSON equality judging two alike
// (memberOf): an anyOf's every one, a oneOf's those one branch alone holds.
// It returns false where a member converts to no value.
func unionMembersOf(keyword unionKeyword, sets [][]valueSetSchema) ([]unionMember, bool) {
	var all []unionMember
	holders := map[string]map[int]bool{}
	for i, branch := range sets {
		members, read := branchMembers(branch, i)
		if !read {
			return nil, false
		}
		for _, member := range members {
			if holders[member.key] == nil {
				holders[member.key] = map[int]bool{}
				all = append(all, member)
			}
			holders[member.key][i] = true
		}
	}
	if keyword.Exclusive() {
		all = slices.DeleteFunc(all, func(member unionMember) bool { return len(holders[member.key]) > 1 })
	}
	return all, true
}

// valueSetSchema is one schema of a branch of a union of value sets, the
// branch or a union it nests, and where it is written below the position.
type valueSetSchema struct {
	schemaStatement *statement.Statement
	rel             jsontext.Pointer
}

// branchSchemas returns the value-set branch schemaStatement, written at rel,
// and the schemas of the unions it nests, at any depth, in the order a
// breadth-first read meets them, which pureValueSets read whole within
// maxValueSetSchemas.
func branchSchemas(loweringContext lowering.Ctx, schemaStatement *statement.Statement, rel jsontext.Pointer) []valueSetSchema {
	out := []valueSetSchema{{schemaStatement: schemaStatement, rel: rel}}
	for read := 0; read < len(out) && len(out) < maxValueSetSchemas; read++ {
		next := out[read]
		for _, union := range unionKeywords {
			for i, branch := range union.branchesOf(next.schemaStatement.Schema) {
				out = append(out, valueSetSchema{schemaStatement: loweringContext.Statements().Subschema(branch), rel: union.branchAt(next.rel, i)})
			}
		}
	}
	return out[:min(len(out), maxValueSetSchemas)]
}

// branchMembers returns the members sets, the schemas of the branch of index
// branch (branchSchemas), list in their enums and consts, and false where a
// member converts to no value.
func branchMembers(sets []valueSetSchema, branch int) ([]unionMember, bool) {
	var out []unionMember
	for _, set := range sets {
		for i, node := range set.schemaStatement.Enum() {
			out = append(out, unionMember{node: node, rel: set.rel + ids.Ptr("enum", strconv.Itoa(i)), branch: branch})
		}
		if constant := set.schemaStatement.Const(); constant != nil {
			out = append(out, unionMember{node: constant, rel: set.rel + ids.Ptr("const"), branch: branch})
		}
	}
	for i := range out {
		val, err := value.FromNode(out[i].node)
		key, kind, keyed := memberOf(out[i].node)
		if err != nil || !keyed {
			return nil, false
		}
		out[i].value, out[i].key, out[i].kind = val, key, kind
	}
	return out, true
}

// restMemberFilter filters the members of a union of value sets by the body
// beside it:
// by the kinds the rest of its conjunction admits, and by the bounds schema,
// its inline entries and what its $refs reach (referredOf) write
// (ir.ConstraintsAdmit), which refuse only what a bound ir reads refuses, a
// pattern outside the subset it reads leaving the member in.
type restMemberFilter struct {
	kinds  kindSet
	bounds []*ir.Constraints
}

// restMemberFilterOf returns the filter of the body of schema's conjunction,
// rest being what that body admits.
func restMemberFilterOf(loweringContext lowering.Ctx, schema *statement.Schema, rest conjunctionRest) restMemberFilter {
	filter := restMemberFilter{kinds: rest.kinds}
	at, _ := siteOf(schema)
	conjunctList := []*statement.Schema{schema}
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if entry.Ref == nil && stated(entry.Schema) {
			conjunctList = append(conjunctList, entry.Schema)
		}
	}
	for _, conjunctSchema := range slices.Concat(conjunctList, referredOf(loweringContext, schema).conjunctList) {
		var scratch ir.Unmodeled
		cons, _ := ConstraintsOf(loweringContext, &scratch, conjunctSchema, nil, at.Pointer, kindString|kindNumber)
		if cons != nil {
			filter.bounds = append(filter.bounds, cons)
		}
	}
	return filter
}

// judgeLookup is the lookup of a judge's own nodes, which are in no
// document and so in no type registry.
func judgeLookup(judgeNodes []ir.TypeDef) func(ir.TypeID) (ir.TypeDef, bool) {
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		at := slices.IndexFunc(judgeNodes, func(judgeNode ir.TypeDef) bool { return judgeNode.Common().ID == id })
		if at < 0 {
			return nil, false
		}
		return judgeNodes[at], true
	}
}

// rejects reports whether filter rejects member: its kind is none the body
// admits, or a bound ir reads excludes its value.
func (filter restMemberFilter) rejects(member unionMember) bool {
	return member.kind&filter.kinds == 0 || slices.ContainsFunc(filter.bounds, func(bounds *ir.Constraints) bool {
		return ir.ConstraintsAdmit(bounds, member.value) == ir.AdmitsNo
	})
}

// lowerMembersFilteredByRest lowers schema, written at pointer, whose
// conjunction's union of value sets is one value-set conjunct
// (unionMembersFilteredByRest): what a flat enum of the members the body admits
// lowers to (enumNode), with the union kept once, validation logic but where a
// branch is dead, and each member the body refuses reported.
func lowerMembersFilteredByRest(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, pointer jsontext.Pointer, placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	reading := readLoweredUnion(loweringContext, schema)
	loweredUnion, _ := readConjunction(loweringContext, schema).loweredUnion()
	admittedMembers := reading.admittedMembers
	if admittedMembers.pastBudget > 0 {
		return lowerFilteredMembersPastBudget(loweringContext, types, schema, pointer, placement, loweredUnion.keyword, admittedMembers.pastBudget)
	}
	site := placedValueSet(schema, pointer, placement)
	site.unionMembers = true
	takes := filteredMembersBoundKinds(loweringContext, schema, admittedMembers.members)
	entries := make([]enumEntry, 0, len(admittedMembers.members))
	for i, member := range admittedMembers.members {
		entries = append(entries, enumEntry{node: member.node, val: member.value, at: pointer + member.rel, index: i})
	}
	var diags []ir.Diagnostic
	built := internNode(loweringContext, types, placement.pointer(pointer), func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		typeDef, nodeDiags := enumNode(loweringContext, types, site, common, entries, takes, builtKeeps{})
		diags = append(diags, nodeDiags...)
		homes := boundHomes{value: takes}.heldOver(valueSetNodeRoot(loweringContext, site, typeDef, entries), takes)
		if enum, isEnum := typeDef.(*ir.Enum); isEnum {
			enum.Constraints, diags = withValueSetBounds(loweringContext, site, &enum.Unmodeled, homes, diags, builtKeeps{})
		}
		diags = append(diags, keepFilteredUnion(loweringContext, &typeDef.Common().Unmodeled, pointer, loweredUnion, reading)...)
		return typeDef, filteredMembersRead(loweringContext, schema, typeDef, homes, keyBit("type")|keyBit(string(loweredUnion.keyword)))
	})
	built, unreadDiags := finishUnread(loweringContext, types, schema, pointer, dispatch{}, placement, built, 0)
	diags = append(diags, unreadDiags...)
	if built.node != nil {
		diags = append(diags, keepEntriesUnread(loweringContext, built.node, schema, pointer, built.read)...)
	}
	return built, append(diags, refusedMembers(loweringContext, pointer, admittedMembers.refused)...)
}

// lowerFilteredMembersPastBudget lowers schema, written at pointer, whose
// conjunction's union of value sets, written under keyword, lists written
// members, more than the enum budget admits, as an enum past it lowers
// (lowerEnum): to the top type, reported, the union read and kept nowhere,
// since keeping it verbatim costs what the budget refuses.
func lowerFilteredMembersPastBudget(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, pointer jsontext.Pointer, placement nodePlacement,
	keyword unionKeyword, written int,
) (builtPosition, []ir.Diagnostic) {
	built := internNode(loweringContext, types, placement.pointer(pointer), func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		top := &ir.Any{TypeCommon: common}
		return top, valueSetReads(loweringContext, schema, top) | keyBit(string(keyword))
	})
	built, diags := finishUnread(loweringContext, types, schema, pointer, dispatch{}, placement, built, 0)
	if built.node != nil {
		diags = append(diags, keepEntriesUnread(loweringContext, built.node, schema, pointer, built.read)...)
	}
	return built, append([]ir.Diagnostic{enumPastBudget(loweringContext, pointer, written)}, diags...)
}

// filteredMembersBoundKinds is the kinds whose value bounds the node a union of
// value sets beside schema lowers to holds, members being those the body
// admits: as a flat enum of them takes them (valueSetSite.boundTakes), those of
// the members, null aside, that schema's position admits, or every scalar kind
// where there is no member.
func filteredMembersBoundKinds(loweringContext lowering.Ctx, schema *statement.Schema, members []unionMember) kindSet {
	if len(members) == 0 {
		return kindString | kindNumber
	}
	var listed kindSet
	for _, member := range members {
		listed |= member.kind
	}
	return boundKinds(loweringContext, schema) & listed &^ kindNull
}

// filteredMembersRead is what the build of typeDef, the node schema's union of
// value sets lowered to holding the bounds homes places, read of schema and of
// its inline entries, beside read: what a value set's node reads of the schema
// writing it (valueSetReads), and the bounds it holds, the entries' folded into
// its own.
func filteredMembersRead(loweringContext lowering.Ctx, schema *statement.Schema, typeDef ir.TypeDef, homes boundHomes, read keySet) keySet {
	read |= valueSetReads(loweringContext, schema, typeDef) | valueSetBoundsRead(schema, typeDef, homes)
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if entry.Ref == nil && stated(entry.Schema) {
			read |= valueSetBoundsRead(entry.Schema, typeDef, homes)
		}
	}
	return read
}

// keepFilteredUnion keeps on unmodeled loweredUnion, the union of value sets
// the node written at pointer holds the members of, verbatim once: as
// validation logic, its members on the node, but where a branch of it is dead,
// which the node holds nothing of.
func keepFilteredUnion(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, pointer jsontext.Pointer,
	loweredUnion conjunctionUnion, reading unionReading,
) []ir.Diagnostic {
	at := pointer + loweredUnion.rel
	if !slices.Contains(reading.dead, true) {
		return keepValidationOnlyKeyword(loweringContext, unmodeled, loweredUnion.holder, string(loweredUnion.keyword), at)
	}
	kept, diags := keepSchemaKeyword(loweringContext, unmodeled, loweredUnion.holder, string(loweredUnion.keyword), ir.ReasonDegradedLowering, at)
	if kept {
		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, at,
			"a branch of this %s holds no member of the enum this position lowers to, each refused by the rest of the schema "+
				"or, held by another branch too, by the %s itself; kept verbatim under Unmodeled", loweredUnion.keyword, loweredUnion.keyword))
	}
	return diags
}

// refusedMembers reports each of refused, a member of a union of value sets
// the body beside it refuses, written below pointer, as a value no instance of
// the position is.
func refusedMembers(loweringContext lowering.Ctx, pointer jsontext.Pointer, refused []unionMember) []ir.Diagnostic {
	out := make([]ir.Diagnostic, 0, len(refused))
	for _, member := range refused {
		out = append(out, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, pointer+member.rel,
			"member %s of this union is no value the rest of the schema admits, which JSON Schema conjoins with the union, "+
				"so no instance matches it: it is no member of the enum this position lowers to", describeValue(member.value)))
	}
	return out
}

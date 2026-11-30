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

// readValueSetMeet is the reading of elected, a union of value sets c elects
// beside a body stating no value set, rest (readValueSetUnion): one value-set
// conjunct, its members an anyOf's every branch's, a oneOf's those one branch
// alone holds, which the body judges (bodyJudge). The position is what a flat
// enum of the members admitted lowers to, a branch holding none dead, a
// refused member dropped and reported. It returns false where nothing but
// notes stands beside the union, a member converts to no value, or the members
// admitted are null alone (docs/compilers/openapi.md#union-null-only).
func readValueSetMeet(loweringContext lowering.Ctx, schema *statement.Schema, elected conjunctionUnion, rest conjunctionRest) (unionReading, bool) {
	if !writesBody(loweringContext, schema, rest) {
		return unionReading{}, false
	}
	members, read := unionMembersOf(loweringContext, elected)
	if !read {
		return unionReading{}, false
	}
	judge := bodyJudgeOf(loweringContext, schema, rest)
	out := unionReading{dead: make([]bool, len(elected.branches())), lifted: -1, standing: unionMeetsBody}
	live := make([]bool, len(out.dead))
	for _, member := range members {
		if judge.refuses(member) {
			out.refusedMembers = append(out.refusedMembers, member)
			continue
		}
		out.meetMembers = append(out.meetMembers, member)
		live[member.branch] = true
	}
	for i := range out.dead {
		out.dead[i] = !live[i]
	}
	if len(out.meetMembers) > 0 && !slices.ContainsFunc(out.meetMembers, notNull) {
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

// unionMembersOf returns the members of elected, a union of value sets, in the
// order its branches write them, each once, JSON equality judging two alike
// (memberOf): an anyOf's every one, a oneOf's those one branch alone holds. It
// returns false where a member converts to no value or the read passes
// maxValueSetSchemas.
func unionMembersOf(loweringContext lowering.Ctx, elected conjunctionUnion) ([]unionMember, bool) {
	var all []unionMember
	holders := map[string]map[int]bool{}
	for i, b := range elected.branches() {
		rel := elected.rel + ids.Ptr(elected.keyword, strconv.Itoa(i))
		branch, read := branchMembers(loweringContext, loweringContext.Statements().Subschema(b), rel, i)
		if !read {
			return nil, false
		}
		for _, member := range branch {
			if holders[member.key] == nil {
				holders[member.key] = map[int]bool{}
				all = append(all, member)
			}
			holders[member.key][i] = true
		}
	}
	if elected.keyword == "oneOf" {
		all = slices.DeleteFunc(all, func(member unionMember) bool { return len(holders[member.key]) > 1 })
	}
	return all, true
}

// branchMembers returns the members the value-set branch st, written at rel,
// of index branch, lists in its enum, its const and the unions it nests, at
// any depth, and false where a member converts to no value.
func branchMembers(loweringContext lowering.Ctx, st *statement.Statement, rel jsontext.Pointer, branch int) ([]unionMember, bool) {
	type pending struct {
		st  *statement.Statement
		rel jsontext.Pointer
	}
	queue := []pending{{st: st, rel: rel}}
	var out []unionMember
	// pureValueSets read the union whole within maxValueSetSchemas schemas.
	for read := 0; len(queue) > 0 && read < maxValueSetSchemas; read++ {
		next := queue[0]
		queue = queue[1:]
		for i, node := range next.st.Enum() {
			out = append(out, unionMember{node: node, rel: next.rel + ids.Ptr("enum", strconv.Itoa(i)), branch: branch})
		}
		if constant := next.st.Const(); constant != nil {
			out = append(out, unionMember{node: constant, rel: next.rel + ids.Ptr("const"), branch: branch})
		}
		choice := next.st.ChoiceKeywords()
		for i, b := range choice.OneOf {
			queue = append(queue, pending{st: loweringContext.Statements().Subschema(b), rel: next.rel + ids.Ptr("oneOf", strconv.Itoa(i))})
		}
		for i, b := range choice.AnyOf {
			queue = append(queue, pending{st: loweringContext.Statements().Subschema(b), rel: next.rel + ids.Ptr("anyOf", strconv.Itoa(i))})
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

// bodyJudge judges a member of a union of value sets by the body beside it:
// by the kinds the rest of its conjunction admits, and through the value
// reader by the bounds schema and its inline entries write, which refuses
// only what a bound it reads refuses, a pattern it reads none of leaving the
// member in.
type bodyJudge struct {
	kinds  kindSet
	reader *ir.ValueAdmissionReader
	bounds []ir.TypeRef
}

// bodyJudgeOf returns the judge of the body of schema's conjunction, rest being
// what that body admits.
func bodyJudgeOf(loweringContext lowering.Ctx, schema *statement.Schema, rest conjunctionRest) bodyJudge {
	anyID := ir.PrimitiveTypeID(ir.PrimitiveAny)
	registry := ir.TypeRegistry{anyID: &ir.Primitive{ID: anyID, PrimitiveKind: ir.PrimitiveAny}}
	judge := bodyJudge{kinds: rest.kinds}
	at, _ := siteOf(schema)
	writers := []*statement.Schema{schema}
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if entry.Ref == nil && stated(entry.Schema) {
			writers = append(writers, entry.Schema)
		}
	}
	for i, writer := range writers {
		var scratch ir.Unmodeled
		cons, _ := ConstraintsOf(loweringContext, &scratch, writer, nil, at.Pointer, kindString|kindNumber)
		if cons == nil {
			continue
		}
		id := ir.TypeID("type/judge/" + strconv.Itoa(i))
		registry[id] = &ir.Scalar{ID: id, Base: &ir.TypeRef{Target: anyID}, Constraints: cons}
		judge.bounds = append(judge.bounds, ir.TypeRef{Target: id})
	}
	node := registryLookup(registry)
	judge.reader = ir.NewValueAdmissionReader(node, ir.NewAliasChainIndex(node), nil)
	return judge
}

// refuses reports whether j refuses member: its kind is none the body
// admits, or a bound the reader reads excludes its value.
func (j bodyJudge) refuses(member unionMember) bool {
	return member.kind&j.kinds == 0 || slices.ContainsFunc(j.bounds, func(bound ir.TypeRef) bool {
		return j.reader.Admits(bound, member.value) == ir.AdmitsNo
	})
}

// lowerValueSetMeet lowers schema, written at pointer, whose conjunction's
// union of value sets is one value-set conjunct (unionMeetsBody): what a flat
// enum of the members the body admits lowers to (enumNode), with the union
// kept once, validation logic but where a branch is dead, and each member the
// body refuses reported.
func lowerValueSetMeet(loweringContext lowering.Ctx, ts *compile.Types, schema *statement.Schema, pointer jsontext.Pointer, st stand,
) (builtPosition, []ir.Diagnostic) {
	reading := readElectedUnion(loweringContext, schema)
	elected, _ := readConjunction(loweringContext, schema).electedUnion()
	site := standingValueSet(schema, pointer, st)
	site.unionMembers = true
	takes := meetBoundKinds(loweringContext, schema, reading.meetMembers)
	entries := make([]enumEntry, 0, len(reading.meetMembers))
	for i, member := range reading.meetMembers {
		entries = append(entries, enumEntry{node: member.node, val: member.value, at: pointer + member.rel, index: i})
	}
	var diags []ir.Diagnostic
	built := internNode(loweringContext, ts, st.pointer(pointer), func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		td, nodeDiags := enumNode(loweringContext, ts, site, common, entries, takes)
		diags = append(diags, nodeDiags...)
		if enum, isEnum := td.(*ir.Enum); isEnum {
			enum.Constraints, diags = withValueSetBounds(loweringContext, site, &enum.Unmodeled, takes, diags)
		}
		diags = append(diags, keepMeetUnion(loweringContext, &td.Common().Unmodeled, pointer, elected, reading)...)
		return td, meetRead(loweringContext, schema, td, takes, keyBit("type")|keyBit(elected.keyword))
	})
	built, unreadDiags := finishUnread(loweringContext, ts, schema, pointer, dispatch{}, st, built, 0)
	diags = append(diags, unreadDiags...)
	if built.node != nil {
		diags = append(diags, keepEntriesUnread(loweringContext, ts, built.node, schema, pointer, built.read)...)
	}
	return built, append(diags, refusedMembers(loweringContext, pointer, reading.refusedMembers)...)
}

// meetBoundKinds is the kinds whose value bounds the node a union of value
// sets beside schema lowers to holds, members being those the body admits: as
// a flat enum of them takes them (valueSetSite.boundTakes), those of the
// members, null aside, that schema's position admits, or every scalar kind
// where there is no member.
func meetBoundKinds(loweringContext lowering.Ctx, schema *statement.Schema, members []unionMember) kindSet {
	if len(members) == 0 {
		return kindString | kindNumber
	}
	var listed kindSet
	for _, member := range members {
		listed |= member.kind
	}
	return boundKinds(loweringContext, schema) & listed &^ kindNull
}

// meetRead is what the build of td, the node schema's union of value sets
// lowered to holding the bounds of takes, read of schema and of its inline
// entries, beside read: what a value set's node reads of the schema writing it
// (valueSetReads), and the bounds it holds, the entries' folded into its own.
func meetRead(loweringContext lowering.Ctx, schema *statement.Schema, td ir.TypeDef, takes kindSet, read keySet) keySet {
	read |= valueSetReads(loweringContext, schema, td) | valueSetBoundsRead(schema, td, takes)
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if entry.Ref == nil && stated(entry.Schema) {
			read |= valueSetBoundsRead(entry.Schema, td, takes)
		}
	}
	return read
}

// keepMeetUnion keeps on unmodeled elected, the union of value sets the node
// written at pointer holds the members of, verbatim once: as
// validation logic, its members on the node, but where a branch of it is
// dead, which the node holds nothing of.
func keepMeetUnion(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, pointer jsontext.Pointer,
	elected conjunctionUnion, reading unionReading,
) []ir.Diagnostic {
	at := pointer + elected.rel
	if !slices.Contains(reading.dead, true) {
		return preserveValidationOnlyKeyword(loweringContext, unmodeled, elected.holder, elected.keyword, at)
	}
	kept, diags := preserveSchemaKeyword(loweringContext, unmodeled, elected.holder, elected.keyword, ir.ReasonDegradedLowering, at)
	if kept {
		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, at,
			"a branch of this %s holds no member of the enum this position lowers to, each refused by the rest of the schema "+
				"or, held by another branch too, by the %s itself; kept verbatim under Unmodeled", elected.keyword, elected.keyword))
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

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// unionMember is one member of a union of value sets: its node, where it is
// written below the position, its key (memberOf), its kind, its value, the
// index of the branch writing it first, and whether another branch writes it
// too.
type unionMember struct {
	node   *yaml.Node
	value  ir.Value
	rel    jsontext.Pointer
	key    string
	branch int
	kind   kindSet
	shared bool
}

// readMembersFilteredByRest is the reading of loweredUnion, a union of value
// sets schema's conjunction chooses beside rest, a rest stating no value set
// (readValueSetUnion): one value-set conjunct whose members the rest filters
// (restMemberFilter), a branch holding none dead, and members past the enum
// budget none read (lowerFilteredMembersPastBudget). It returns false where
// nothing but notes sits beside the union, a member converts to no value, or
// the members admitted are null alone
// (docs/compilers/openapi.md#union-null-only).
func readMembersFilteredByRest(loweringContext schemactx.Context, schema *schemaast.Schema, loweredUnion conjunctionUnion, rest conjunctionRest) (unionReading, bool) {
	if !writesRest(loweringContext, schema, rest) {
		return unionReading{}, false
	}
	sets, written := unionValueSets(loweringContext, loweredUnion)
	if !loweringContext.Limits.MaxEnumMembers.Allows(written) {
		// No member is converted or judged: the budget bounds that cost.
		return unionReading{
			dead:       make([]bool, len(loweredUnion.branches())),
			besideRest: unionMembersFilteredByRest{admittedMembers: &unionAdmittedMembers{pastBudget: written}},
		}, true
	}
	members, read := unionMembersOf(loweredUnion.keyword, sets)
	if !read {
		return unionReading{}, false
	}
	filter, within := restMemberFilterOf(loweringContext, schema, rest, len(members))
	if !within {
		return unionReading{}, false
	}
	admittedMembers := &unionAdmittedMembers{}
	out := unionReading{
		dead:       make([]bool, len(loweredUnion.branches())),
		besideRest: unionMembersFilteredByRest{admittedMembers: admittedMembers},
	}
	live := make([]bool, len(out.dead))
	for _, member := range members {
		rejected, ok := filter.rejects(member)
		if !ok {
			return unionReading{}, false
		}
		if rejected {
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
	_, admittedMembers.unheld = filteredMemberNotes(loweringContext, loweredUnion, admittedMembers.members, "")
	return out, true
}

// notNull reports whether member is a value other than null.
func notNull(member unionMember) bool {
	return member.value.Kind != ir.ValueNull
}

// writesRest reports whether schema's conjunction writes a rest beside its
// unions that says anything of a scalar: a keyword of schema or of an inline
// entry that is no note (writesBesideUnion), or a $ref entry whose target
// admits less than every value, null aside, rest being what it admits.
func writesRest(loweringContext schemactx.Context, schema *schemaast.Schema, rest conjunctionRest) bool {
	set := rest.set
	return set.kinds&^kindNull != kindAny&^kindNull || set.fixed || len(set.forms) > 0 || set.items != nil ||
		anyInlineConjunct(loweringContext, schema, writesBesideUnion)
}

// unionValueSets returns the schemas of each branch of loweredUnion, a union of
// value sets (branchSchemas), and how many members they write, read with no
// member converted.
func unionValueSets(loweringContext schemactx.Context, loweredUnion conjunctionUnion) ([][]valueSetSchema, int) {
	sets := make([][]valueSetSchema, 0, len(loweredUnion.branches()))
	written := 0
	for i, branch := range loweredUnion.branches() {
		rel := loweredUnion.keyword.branchAt(loweredUnion.rel, i)
		branchSets := branchSchemas(loweringContext, loweringContext.Statements().Subschema(branch), rel)
		for _, set := range branchSets {
			written += len(set.schemaStatement.Enum())
			if set.schemaStatement.Const() != nil {
				written++
			}
		}
		sets = append(sets, branchSets)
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
	for i := range all {
		all[i].shared = len(holders[all[i].key]) > 1
	}
	if keyword.Exclusive() {
		all = slices.DeleteFunc(all, func(member unionMember) bool { return member.shared })
	}
	return all, true
}

// valueSetSchema is one schema of a branch of a union of value sets, the
// branch or a union it nests, and where it is written below the position.
type valueSetSchema struct {
	schemaStatement *schemaast.NormalizedSchema
	rel             jsontext.Pointer
}

// branchSchemas returns the value-set branch schemaStatement, written at rel,
// and the schemas of the unions it nests, at any depth, in the order a
// breadth-first read meets them, which pureValueSets read whole within
// maxValueSetSchemas.
func branchSchemas(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, rel jsontext.Pointer) []valueSetSchema {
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
			out = append(out, unionMember{node: node, rel: jsonpointer.Append(set.rel, "enum", strconv.Itoa(i)), branch: branch})
		}
		if constant := set.schemaStatement.Const(); constant != nil {
			out = append(out, unionMember{node: constant, rel: jsonpointer.Append(set.rel, "const"), branch: branch})
		}
	}
	for i := range out {
		val, key, kind, ok := decodedMember(out[i].node)
		if !ok {
			return nil, false
		}
		out[i].value, out[i].key, out[i].kind = val, key, kind
	}
	return out, true
}

// restMemberFilter filters the members of a union of value sets by the rest
// beside it: by the kinds the rest of its conjunction admits, and by schema,
// its inline entries and what its $refs reach (referredOf), each a branch of
// judge, read as a union's branch is (memberJudge.branchFacts).
type restMemberFilter struct {
	judge *memberJudge
	left  int
	kinds kindSet
}

// restMemberFilterOf returns the filter of the rest of schema's conjunction,
// rest being what it admits, each conjunct read in the document
// holding it, and false where judging memberCount members against the
// conjuncts would pass maxMemberJudgments.
func restMemberFilterOf(loweringContext schemactx.Context, schema *schemaast.Schema, rest conjunctionRest, memberCount int) (restMemberFilter, bool) {
	conjuncts := slices.Concat(inlineConjuncts(loweringContext, schema), referredOf(loweringContext, schema).conjunctList)
	spent := budget.New(budget.AtMost(maxMemberJudgments))
	if !spent.Spend(memberCount * len(conjuncts)) {
		return restMemberFilter{}, false
	}
	judge := newJudge()
	for i, conjunctSchema := range conjuncts {
		at := loweringContext
		if site, known := siteOf(conjunctSchema); known {
			at, _ = schemactx.InDocument(loweringContext, site.Doc)
		}
		path := "conjunct/" + strconv.Itoa(i)
		if judge.branchFacts(at, path, conjunctSchema) {
			judge.branches = append(judge.branches, ir.TypeRef{Target: compilerkit.TypeID("union-judge", path)})
		}
	}
	canonicalizeJudgeBranches(judge)
	judge.reader = judge.newReader(patternCacheOf(loweringContext))
	return restMemberFilter{kinds: rest.kinds, judge: judge, left: maxValueSetAdmissionJudgments}, true
}

// canonicalizeJudgeBranches orders judge.branches deterministically by their
// structural facts, placing conjuncts without patterns before pattern conjuncts
// so early-exit budget spend does not depend on allOf entry order.
func canonicalizeJudgeBranches(judge *memberJudge) {
	if len(judge.branches) < 2 {
		return
	}
	lookup := judgeLookup(judge.nodes)
	type keyedBranch struct {
		ref ir.TypeRef
		key string
	}
	keyed := make([]keyedBranch, len(judge.branches))
	for i, branch := range judge.branches {
		keyed[i] = keyedBranch{ref: branch, key: judgeBranchSortKey(lookup, branch.Target)}
	}
	slices.SortFunc(keyed, func(a, b keyedBranch) int { return cmp.Compare(a.key, b.key) })
	for i, item := range keyed {
		judge.branches[i] = item.ref
	}
}

// judgeBranchSortKey returns a canonical sort key for the scalar judge node at
// id independent of positional conjunct numbering.
func judgeBranchSortKey(lookup ir.TypeLookup, id ir.TypeID) string {
	node, _ := lookup(id)
	scalar, _ := node.(*ir.Scalar)
	var out strings.Builder
	if scalar.Constraints != nil && scalar.Constraints.Pattern != "" {
		out.WriteString("1|")
	} else {
		out.WriteString("0|")
	}
	out.WriteString(strconv.FormatBool(len(scalar.Unmodeled) > 0))
	out.WriteByte('|')
	baseNode, _ := lookup(scalar.Base.Target)
	writeJudgeCoreKey(&out, baseNode)
	if scalar.Constraints != nil {
		for keyword := range ir.ConstraintKeywords() {
			if scalar.Constraints.SetsKeyword(keyword) {
				written, _ := scalar.Constraints.KeywordText(keyword)
				out.WriteByte('|')
				out.WriteString(keyword.String())
				out.WriteByte('=')
				out.WriteString(strconv.Quote(written))
			}
		}
	}
	return out.String()
}

// writeJudgeCoreKey appends a canonical representation of a judge branch's core
// type node (primitive, primitive union, or enum) to out.
func writeJudgeCoreKey(out *strings.Builder, core ir.TypeDef) {
	switch node := core.(type) {
	case *ir.Primitive:
		out.WriteString("p:")
		out.WriteString(string(node.PrimitiveKind))
	case *ir.Union:
		out.WriteString("u:")
		targets := make([]string, len(node.Variants))
		for i, variant := range node.Variants {
			targets[i] = string(variant.Type.Target)
		}
		slices.Sort(targets)
		out.WriteString(strings.Join(targets, ","))
	case *ir.Enum:
		out.WriteString("e:")
		out.WriteString(strconv.Itoa(len(node.Members)))
	case *ir.Scalar, *ir.Model, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
}

// judgeLookup builds an O(1) lookup of a judge's own nodes, which are in no
// document and so in no type registry.
func judgeLookup(judgeNodes []ir.TypeDef) ir.TypeLookup {
	byID := make(map[ir.TypeID]int, len(judgeNodes))
	for i, judgeNode := range judgeNodes {
		byID[judgeNode.Common().ID] = i
	}
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		index, ok := byID[id]
		if !ok {
			return nil, false
		}
		return judgeNodes[index], true
	}
}

// rejects reports whether filter rejects member: its kind is none the rest
// admits, or, a scalar, a conjunct refuses it within filter.left judgments.
// The second result is false when filter.left exhausts before judging completes.
// The judge reads scalars alone, and no bound it reads says anything of null,
// an array or an object.
func (filter *restMemberFilter) rejects(member unionMember) (bool, bool) {
	if member.kind&filter.kinds == 0 {
		return true, true
	}
	if member.kind&(kindArray|kindObject|kindNull) != 0 {
		return false, true
	}
	for _, conjunct := range filter.judge.branches {
		admission, used, ok := filter.judge.reader.Check(conjunct, nil, member.value, filter.left)
		filter.left -= used
		if !ok {
			return false, false
		}
		if admission == ir.MatchInvalid {
			return true, true
		}
	}
	return false, true
}

// lowerMembersFilteredByRest lowers schema, written at pointer, whose
// conjunction's union of value sets is one value-set conjunct
// (unionMembersFilteredByRest): what a flat enum of the members the rest admits
// lowers to (enumNode), each holding what its branch says of it
// (filteredMemberNotes), with the union kept once where it says more, and each
// member the rest refuses reported.
func lowerMembersFilteredByRest(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, pointer jsontext.Pointer,
) (builtPosition, []ir.Diagnostic) {
	reading := readLoweredUnion(loweringContext, schema)
	loweredUnion, _ := readConjunction(loweringContext, schema).loweredUnion()
	filtered, _ := reading.besideRest.(unionMembersFilteredByRest)
	admittedMembers := filtered.admittedMembers
	if admittedMembers.pastBudget > 0 {
		return lowerFilteredMembersPastBudget(loweringContext, types, schema, pointer, loweredUnion.keyword, admittedMembers.pastBudget)
	}
	site := placedValueSet(schema, pointer, nil, "")
	site.unionMembers = true
	takes := filteredMembersBoundKinds(loweringContext, schema, admittedMembers.members)
	notes, _ := filteredMemberNotes(loweringContext, loweredUnion, admittedMembers.members, pointer)
	entries := make([]enumEntry, 0, len(admittedMembers.members))
	for i, member := range admittedMembers.members {
		entries = append(entries, enumEntry{node: member.node, val: member.value, at: pointer + member.rel, index: i, notes: notes[i]})
	}
	var diags []ir.Diagnostic
	built := internNode(loweringContext, types, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		typeDef, nodeDiags := enumNode(loweringContext, types, site, common, entries, takes, builtKeeps{})
		diags = append(diags, nodeDiags...)
		homes := boundHomes{value: takes}.heldOver(valueSetNodeRoot(site.schema, typeDef, entries), takes)
		if enum, isEnum := typeDef.(*ir.Enum); isEnum {
			if len(enum.Members) == 0 && len(admittedMembers.refused) > 0 {
				enum.ValueType = site.enumType(loweringContext, admitsEvery, refusedFallbackPrimitive(admittedMembers.refused, common.ID))
			}
			enum.Constraints, diags = withValueSetBounds(loweringContext, site.schema, site.pointer, nil, "", &enum.Unmodeled, homes, diags, builtKeeps{})
		}
		diags = append(diags, keepFilteredUnion(loweringContext, &typeDef.Common().Unmodeled, pointer, loweredUnion, reading)...)
		return typeDef, filteredMembersRead(loweringContext, schema, typeDef, homes, keyBit("type")|keyBit(string(loweredUnion.keyword)))
	})
	built, unreadDiags := finishUnread(loweringContext, types, schema, pointer, dispatch{}, nil, "", built, 0)
	diags = append(diags, unreadDiags...)
	if built.node != nil {
		diags = append(diags, keepFilteredEntries(loweringContext, types, built.node, schema, pointer, built.read, false)...)
	}
	return built, append(diags, refusedMembers(loweringContext, pointer, admittedMembers.refused)...)
}

// refusedFallbackPrimitive returns the PrimitiveKind every non-null refused
// union member shares via enumMembers, or PrimitiveAny when refused contains no
// homogeneous scalar kind.
func refusedFallbackPrimitive(refused []unionMember, id ir.TypeID) ir.PrimitiveKind {
	entries := make([]enumEntry, 0, len(refused))
	for i, member := range refused {
		if member.value.Kind != ir.ValueNull {
			entries = append(entries, enumEntry{node: member.node, val: member.value, index: i})
		}
	}
	if _, primitive, ok := enumMembers(entries, id); ok {
		return primitive
	}
	return ir.PrimitiveAny
}

// lowerFilteredMembersPastBudget lowers schema, written at pointer, whose
// conjunction's union of value sets, written under keyword, lists written
// members, more than the enum budget admits, as an enum past it lowers
// (lowerEnum): to the top type, reported, the union read and kept nowhere,
// since keeping it verbatim costs what the budget refuses.
func lowerFilteredMembersPastBudget(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, pointer jsontext.Pointer,
	keyword unionKeyword, written int,
) (builtPosition, []ir.Diagnostic) {
	built := internNode(loweringContext, types, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		top := &ir.Any{TypeCommon: common}
		return top, valueSetReadsBeside(loweringContext, schema, schema, top) | keyBit(string(keyword))
	})
	built, diags := finishUnread(loweringContext, types, schema, pointer, dispatch{}, nil, "", built, 0)
	if built.node != nil {
		diags = append(diags, keepFilteredEntries(loweringContext, types, built.node, schema, pointer, built.read, true)...)
	}
	return built, append([]ir.Diagnostic{enumPastBudget(loweringContext, pointer, written)}, diags...)
}

// keepFilteredEntries keeps on typeDef, the node a union of value sets beside
// schema's rest lowered to at pointer, what each inline allOf entry writes
// unread and each passed-over $ref conjunct, resolved and reported as narrowed
// by the value set (keptWhy), or as kept beside an over-budget value set
// lowered as any when pastBudget holds.
func keepFilteredEntries(loweringContext schemactx.Context, types *compilerkit.TypeInterner, typeDef ir.TypeDef, schema *schemaast.Schema,
	pointer jsontext.Pointer, read keySet, pastBudget bool,
) []ir.Diagnostic {
	composition := allOfEntries(loweringContext, schema, pointer)
	resolvePassedOverRefs(loweringContext, types, composition.entries, nil)
	diags, refs := keepInlineEntriesUnread(loweringContext, typeDef, schema, composition, read)
	if len(refs) == 0 {
		return diags
	}
	refKept, refDiags := keepRefConjuncts(loweringContext, &typeDef.Common().Unmodeled, refs, pointer)
	diags = append(diags, refDiags...)
	for _, refEntry := range refs {
		if !refKept[refEntry.entry.pointer] || !namesReferent(loweringContext, refEntry.entry.schema) {
			continue
		}
		why := keptWhy(loweringContext, schema, composition.pointer, composition.entries, refEntry, false)
		if pastBudget {
			why = "the value set of " + allOfSubject(composition.pointer, composition.entries) +
				" exceeded the enum member budget and lowered as any, so this $ref is kept verbatim under Unmodeled"
		}
		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, refEntry.entry.pointer, "%s", why))
	}
	return diags
}

// filteredMembersBoundKinds is the kinds whose value bounds the node a union of
// value sets beside schema lowers to holds, members being those the rest
// admits: as a flat enum of them takes them (valueSetSite.boundTakes), those of
// the members, null aside, that schema's position admits, or every scalar kind
// where there is no member.
func filteredMembersBoundKinds(loweringContext schemactx.Context, schema *schemaast.Schema, members []unionMember) kindSet {
	if len(members) == 0 {
		return kindString | kindNumber
	}
	var listed kindSet
	for _, member := range members {
		listed |= member.kind
	}
	return boundKinds(loweringContext, schema) & listed &^ kindNull
}

// filteredMembersRead adds to read what building typeDef, the node schema's
// union of value sets lowered to holding the bounds homes places, read of
// schema and its inline entries: what a value set's node reads of the schema
// writing it (valueSetReadsBeside), and the bounds it holds.
func filteredMembersRead(loweringContext schemactx.Context, schema *schemaast.Schema, typeDef ir.TypeDef, homes boundHomes, read keySet) keySet {
	read |= valueSetReadsBeside(loweringContext, schema, schema, typeDef)
	for conjunctSchema := range eachInlineConjunct(loweringContext, schema) {
		read |= valueSetBoundsRead(conjunctSchema, typeDef, homes)
	}
	return read
}

// keepFilteredUnion keeps on unmodeled loweredUnion, the union of value sets
// the node written at pointer holds the members of, verbatim once where it says
// what the node does not: as validation logic where a branch says of its
// members what none holds, and degraded where a branch of it is dead, which the
// node holds nothing of. A union the node holds whole is kept nowhere
// (unionReading.heldWhole).
func keepFilteredUnion(loweringContext schemactx.Context, unmodeled *ir.Unmodeled, pointer jsontext.Pointer,
	loweredUnion conjunctionUnion, reading unionReading,
) []ir.Diagnostic {
	at := pointer + loweredUnion.rel
	switch {
	case reading.heldWhole():
		return nil
	case !slices.Contains(reading.dead, true):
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
// the rest beside it refuses, written below pointer, as a value no instance of
// the position is.
func refusedMembers(loweringContext schemactx.Context, pointer jsontext.Pointer, refused []unionMember) []ir.Diagnostic {
	out := make([]ir.Diagnostic, 0, len(refused))
	for _, member := range refused {
		out = append(out, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, pointer+member.rel,
			"member %s of this union is no value the rest of the schema admits, which JSON Schema conjoins with the union, "+
				"so no instance matches it: it is no member of the enum this position lowers to", describeValue(member.value)))
	}
	return out
}

// memberNotes is what a branch of a union of value sets writing one member
// alone says of it, which the member holds as that branch written alone holds
// it on its Literal (annotation.Read): its docs, deprecation, examples and
// extensions.
type memberNotes struct {
	extensions ir.Unmodeled
	docs       ir.Docs
	examples   []ir.Example
	deprecated bool
}

// onMember returns member holding n.
func (n memberNotes) onMember(member ir.EnumMember) ir.EnumMember {
	member.Docs, member.Examples, member.Unmodeled = n.docs, n.examples, n.extensions
	if n.deprecated {
		member.Deprecation = &ir.Deprecation{}
	}
	return member
}

// onCommon returns common, a member's Literal's, holding n, where n says
// anything: a Literal no branch says anything of keeps what it holds.
func (n memberNotes) onCommon(common ir.TypeCommon) ir.TypeCommon {
	if n.empty() {
		return common
	}
	common.Docs, common.Examples, common.Unmodeled = n.docs, n.examples, n.extensions
	if n.deprecated {
		common.Deprecation = &ir.Deprecation{}
	}
	return common
}

// empty reports whether n says nothing.
func (n memberNotes) empty() bool {
	return n.docs.Summary == "" && n.docs.Description == "" && len(n.docs.ExternalDocs) == 0 && len(n.docs.Refs) == 0 &&
		len(n.examples) == 0 && len(n.extensions) == 0 && !n.deprecated
}

// filteredMemberNotes returns what each branch of loweredUnion writing one of
// members, the members the rest admits, alone says of it (soleMemberNotes), by
// member, and whether a branch says of its members what none of them holds: a
// note or an extension on a branch of several members, of none the rest
// admits, or of a member another branch writes, which the union kept holds
// instead (docs/compilers/openapi.md#allof-refinement). What says nothing of a
// value, an identifier or a comment, keeps no union (branchesSayNothingBeside).
func filteredMemberNotes(loweringContext schemactx.Context, loweredUnion conjunctionUnion, members []unionMember, pointer jsontext.Pointer) ([]memberNotes, bool) {
	branches := loweredUnion.branches()
	notes, held := make([]memberNotes, len(members)), make([]bool, len(branches))
	for i, member := range members {
		notes[i], held[member.branch] = soleMemberNotes(loweringContext, loweredUnion, member, pointer)
	}
	var unheld []schemaast.Subschema
	for i, branch := range branches {
		if !held[i] {
			unheld = append(unheld, branch)
		}
	}
	return notes, !branchesSayNothingBeside(loweringContext, unheld)
}

// soleMemberNotes returns what member's branch of loweredUnion, written below
// pointer, says of it, and true where the branch writes member alone, by its
// own const or an enum of one, no other branch writes it, so no order of the
// branches chooses whose notes it holds, and the branch says nothing of it a
// member cannot hold: no redaction, XML hint or construct kept but an
// extension.
func soleMemberNotes(loweringContext schemactx.Context, loweredUnion conjunctionUnion, member unionMember, pointer jsontext.Pointer) (memberNotes, bool) {
	branch := loweringContext.Statements().Subschema(loweredUnion.branches()[member.branch])
	schema := branch.Schema
	sole := schema.Const() != nil && !enumWritten(schema) || enumWritten(schema) && len(schema.Enum()) == 1 && schema.Const() == nil
	if !sole || member.shared || declaresUnion(schema) || member.value.Kind == ir.ValueNull {
		return memberNotes{}, false
	}
	site := annotation.At(branch)
	site.Dialect = dialectIn(loweringContext.SchemaRules(), schema)
	set, reports := annotation.Read(site, pointer+loweredUnion.keyword.branchAt(loweredUnion.rel, member.branch), loweringContext.Place())
	if len(reports) > 0 || set.Sensitive || set.XML != nil || len(set.Unkept) > 0 || slices.ContainsFunc(slices.Collect(maps.Values(set.Unmodeled)), func(entry ir.UnmodeledEntry) bool {
		return entry.Reason != ir.ReasonVendorExtension
	}) {
		return memberNotes{}, false
	}
	return memberNotes{docs: set.Docs, examples: set.Examples, extensions: set.Unmodeled, deprecated: set.Deprecated}, true
}

// setHoldsUnion reports whether the node of the value set node, what schema's
// conjunction, rest, admits beside loweredUnion, holds all the union says: no
// branch says anything beside the set (branchesSayNothingBeside), or the set
// is written by inline enums alone, whose node's members each hold what their
// branch says of them (filteredMemberNotes), and none is said of a member the
// node does not hold or of one a const states, which a Literal holds as the
// position's own.
func setHoldsUnion(loweringContext schemactx.Context, schema *schemaast.Schema, loweredUnion conjunctionUnion, rest conjunctionRest, hasMember func(string) bool) bool {
	if branchesSayNothingBeside(loweringContext, loweredUnion.branches()) {
		return true
	}
	if anyInlineConjunct(loweringContext, schema, func(conjunctSchema *schemaast.Schema) bool { return conjunctSchema.Const() != nil }) {
		return false
	}
	if _, written := restSetMembers(loweringContext, schema, rest); !written {
		return false
	}
	// Members no reading converts hold nothing, every branch then unheld.
	members, _ := unionMembersOf(loweredUnion.keyword, unionValueSetsOf(loweringContext, loweredUnion))
	held := slices.DeleteFunc(members, func(member unionMember) bool { return !hasMember(member.key) })
	_, unheld := filteredMemberNotes(loweringContext, loweredUnion, held, "")
	return !unheld
}

// unionNotesBesideSet returns, by member key, what each branch of the union
// position's conjunction chooses, written at pointer, says of the one member it
// writes alone (soleMemberNotes), where the union's members were judged
// against the value set the rest states (unionReading.judgedBesideSet), and
// none otherwise.
func unionNotesBesideSet(loweringContext schemactx.Context, position *schemaast.Schema, pointer jsontext.Pointer) map[string]memberNotes {
	loweredUnion, lowersUnion := readConjunction(loweringContext, position).loweredUnion()
	if !lowersUnion || !unionJudgedBesideSet(readLoweredUnion(loweringContext, position).besideRest) {
		return nil
	}
	members, _ := unionMembersOf(loweredUnion.keyword, unionValueSetsOf(loweringContext, loweredUnion))
	out := make(map[string]memberNotes, len(members))
	for _, member := range members {
		if notes, sole := soleMemberNotes(loweringContext, loweredUnion, member, pointer); sole {
			out[member.key] = notes
		}
	}
	return out
}

// unionValueSetsOf returns the schemas of each branch of loweredUnion
// (unionValueSets), read with no member converted.
func unionValueSetsOf(loweringContext schemactx.Context, loweredUnion conjunctionUnion) [][]valueSetSchema {
	sets, _ := unionValueSets(loweringContext, loweredUnion)
	return sets
}

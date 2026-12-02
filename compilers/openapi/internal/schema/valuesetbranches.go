// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// maxMemberJudgments bounds the judgments one union beside a value set takes,
// a member against a branch each: past it the members are left unjudged, and
// the union is its branches' kinds read it.
const maxMemberJudgments = 4096

// maxBranchHops bounds the $refs a branch is read through to the schema
// object whose keywords the members are judged against.
const maxBranchHops = 64

// setMember is one member of the value set the rest of a conjunction states:
// its value and its key (memberOf).
type setMember struct {
	value ir.Value
	key   string
}

// judgeSetMembers is out, the reading of loweredUnion, a union of typed
// branches the conjunction conjunctionRead of schema chooses, decided by the
// members of the value set rest states, each judged against it (judgeMembers):
// where every member satisfies it, it says nothing, unless a branch says what
// the set does not (branchesSayNothingBeside); where it refuses some, or all,
// the position's node holds the others, the union kept and each refusal
// reported (docs/compilers/openapi.md#union-beside-structure). An unknown
// member is no refusal: where none is refused, or the judgments pass their
// bound, out is the branches' kinds read it.
func judgeSetMembers(loweringContext lowering.Ctx, schema *statement.Schema, conjunctionRead conjunction, loweredUnion conjunctionUnion,
	rest conjunctionRest, out unionReading,
) unionReading {
	if !rest.set.fixed || len(conjunctionRead.passed()) > 0 || (out.besideRest != unionKeptByRest && out.besideRest != unionConjoined) ||
		!writesTypedBranch(loweringContext, loweredUnion.branches()) {
		return out
	}
	members, read := restSetMembers(loweringContext, schema, rest)
	if !read {
		return out
	}
	judgments, judged := judgeMembers(loweringContext, loweredUnion, members, false)
	switch {
	case !judged, len(judgments.refused) == 0 && judgments.unknown:
		return out
	case len(judgments.refused) == 0 && !branchesSayNothingBeside(loweringContext, loweredUnion.branches()):
		// Every member satisfies the union, but a branch says what the set
		// does not, a note or an extension: the union is kept.
		out.besideRest, out.kind = unionKeptByRest, ""
		return out
	case len(judgments.refused) == 0:
		return unionReading{dead: make([]bool, len(out.dead)), besideRest: unionSaysNothing}
	}
	out.besideRest, out.kind = unionKeptByRest, ""
	out.sharedMembers = &unionSharedMembers{members: setOfMembers(judgments.kept), refused: judgments.refused}
	return out
}

// branchesSayNothingBeside reports whether a union of branches every member
// of the value set beside it satisfies says nothing that set does not: every
// key each branch, or a union it nests, writes is a kind, a value set, a
// bound, a $ref or a union, which the judgment read, or says nothing
// (keySaysNothing) and is no note and no extension, which the union alone
// holds. A read past maxValueSetSchemas says something.
func branchesSayNothingBeside(loweringContext lowering.Ctx, branches []statement.Subschema) bool {
	pending := slices.Clone(branches)
	for read := 0; len(pending) > 0; read++ {
		if read == maxValueSetSchemas {
			return false
		}
		schemaStatement := loweringContext.Statements().Subschema(pending[len(pending)-1])
		pending = pending[:len(pending)-1]
		if !stated(schemaStatement.Schema) {
			continue
		}
		if slices.ContainsFunc(schemaStatement.Keys, func(key statement.Key) bool {
			return hasKey(schemaStatement.Schema, key.Name) && !saysNothingBesideTheSet(schemaStatement.Schema, key)
		}) {
			return false
		}
		choice := schemaStatement.ChoiceKeywords()
		pending = append(pending, choice.OneOf...)
		pending = append(pending, choice.AnyOf...)
	}
	return true
}

// saysNothingBesideTheSet reports whether key, written on a branch of a union
// every member of the value set beside it satisfies, says nothing that set
// does not (branchesSayNothingBeside).
func saysNothingBesideTheSet(schema *statement.Schema, key statement.Key) bool {
	switch {
	case key.Slot == specrules.SlotNotes || strings.HasPrefix(key.Name, "x-"):
		return false
	case key.Slot == specrules.SlotKinds, key.Slot == specrules.SlotValues, key.Slot == specrules.SlotNumber,
		key.Slot == specrules.SlotText, key.Slot == specrules.SlotReference, key.Slot == specrules.SlotChoice:
		return true
	default:
		return keySaysNothing(schema, key)
	}
}

// writesTypedBranch reports whether some one of branches is no value set
// (writesValueSetOnly): a union of value sets alone is one value-set conjunct
// (readValueSetUnion), weighed by its branches' kinds past what that reads.
func writesTypedBranch(loweringContext lowering.Ctx, branches []statement.Subschema) bool {
	return slices.ContainsFunc(branches, func(branch statement.Subschema) bool {
		schemaStatement := loweringContext.Statements().Subschema(branch)
		return schemaStatement.Ref != nil || !stated(schemaStatement.Schema) || !writesValueSetOnly(schemaStatement.Schema)
	})
}

// restSetMembers returns the members of the value set rest states, the
// conjunction of schema, in the order schema and its inline allOf entries
// write them (valueSetConjuncts), each once, and false
// where one is not written inline, is no scalar, converts to no value, or
// where the rest admits null, which no member is but the reference holds.
func restSetMembers(loweringContext lowering.Ctx, schema *statement.Schema, rest conjunctionRest) ([]setMember, bool) {
	if rest.kinds&kindNull != 0 || rest.widened {
		return nil, false
	}
	var out []setMember
	seen := map[string]bool{}
	for _, written := range valueSetConjuncts(loweringContext, schema) {
		member, kind, ok := setMemberOf(written)
		if !ok || kind&(kindArray|kindObject|kindNull) != 0 {
			return nil, false
		}
		if rest.set.hasMember(member.key) && !seen[member.key] {
			seen[member.key] = true
			out = append(out, member)
		}
	}
	return out, len(out) > 0 && len(out) == rest.set.size()
}

// valueSetConjuncts returns each value the enums and consts of schema and its
// inline allOf entries write, in that order.
func valueSetConjuncts(loweringContext lowering.Ctx, schema *statement.Schema) []*yaml.Node {
	var out []*yaml.Node
	add := func(conjunctSchema *statement.Schema) {
		out = append(out, conjunctSchema.Enum()...)
		if constant := conjunctSchema.Const(); constant != nil {
			out = append(out, constant)
		}
	}
	add(schema)
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if entry.Ref == nil && stated(entry.Schema) {
			add(entry.Schema)
		}
	}
	return out
}

// setMemberOf returns the member node writes with its kind, and false where
// it converts to no value or keys none.
func setMemberOf(node *yaml.Node) (setMember, kindSet, bool) {
	val, err := value.FromNode(node)
	key, kind, keyed := memberOf(node)
	if err != nil || !keyed {
		return setMember{}, 0, false
	}
	return setMember{value: val, key: key}, kind, true
}

// refusedMember is a member of a value set a union it is conjoined with
// refuses, how many of the union's branches admit it, and that union.
type refusedMember struct {
	setMember
	admittedBy int
	by         refusingUnion
}

// refusingUnion is a union refusing a member of a value set: its keyword, and
// whether a $ref the position conjoins names it rather than the position
// writing it.
type refusingUnion struct {
	keyword    unionKeyword
	referenced bool
}

// named is how a report names u.
func (u refusingUnion) named() string {
	if u.referenced {
		return "the " + string(u.keyword) + " a $ref it is conjoined with names"
	}
	return "the " + string(u.keyword) + " beside it"
}

// keptAs is how a report says u stays in the IR: the union is kept where it
// is written, and a $ref naming it where the value set narrows it.
func (u refusingUnion) keptAs() string {
	if u.referenced {
		return "the $ref is kept verbatim under Unmodeled"
	}
	return "the " + string(u.keyword) + " is kept verbatim under Unmodeled"
}

// memberJudgments is how the union beside a value set judges its members:
// those it keeps, which it admits or the reader cannot judge, whether one is
// such, and those it refuses.
type memberJudgments struct {
	kept    []setMember
	refused []refusedMember
	unknown bool
}

// judgeMembers returns how loweredUnion, a union members are conjoined with,
// which a $ref names where referenced, judges each, as the value reader judges
// it against a Union of the union's branches (memberJudge), whatever kinds of
// value they are, and false where the judgments pass maxMemberJudgments.
func judgeMembers(loweringContext lowering.Ctx, loweredUnion conjunctionUnion, members []setMember, referenced bool) (memberJudgments, bool) {
	spent := budget.New(budget.AtMost(maxMemberJudgments))
	if !spent.Spend(len(members) * len(loweredUnion.branches())) {
		return memberJudgments{}, false
	}
	judge := newMemberJudge(loweringContext, loweredUnion)
	var out memberJudgments
	for _, member := range members {
		switch judge.reader.Admits(judge.union, member.value) {
		case ir.AdmitsYes:
			out.kept = append(out.kept, member)
		case ir.AdmitsUnknown:
			// Unknown is no refusal: the member stays.
			out.kept, out.unknown = append(out.kept, member), true
		case ir.AdmitsNo:
			out.refused = append(out.refused, refusedMember{setMember: member, admittedBy: judge.admittedBy(member.value),
				by: refusingUnion{keyword: loweredUnion.keyword, referenced: referenced}})
		}
	}
	return out, true
}

// memberJudge is a union of branches as the value reader judges a scalar
// against it: its own nodes, which are in no document (judgeLookup), their
// IDs in a space of their own, a Union, exclusive for a oneOf and closed, of
// one node per branch (branchRef).
type memberJudge struct {
	nodes    []ir.TypeDef
	reader   *ir.ValueAdmissionReader
	union    ir.TypeRef
	branches []ir.TypeRef
}

// judgePrimitives are the primitives a memberJudge's nodes name.
var judgePrimitives = []ir.PrimitiveKind{ir.PrimitiveAny, ir.PrimitiveString, ir.PrimitiveInteger, ir.PrimitiveNumber, ir.PrimitiveBool}

// newMemberJudge returns the judge of loweredUnion's branches.
func newMemberJudge(loweringContext lowering.Ctx, loweredUnion conjunctionUnion) *memberJudge {
	judge := &memberJudge{}
	for _, primitive := range judgePrimitives {
		judge.nodes = append(judge.nodes, &ir.Primitive{ID: ir.PrimitiveTypeID(primitive), PrimitiveKind: primitive})
	}
	union := &ir.Union{ID: compile.TypeID("union-judge", "union"), Exclusive: loweredUnion.keyword.Exclusive(), Closed: true}
	for i, branch := range loweredUnion.branches() {
		ref := judge.branchRef(loweringContext, "branch/"+strconv.Itoa(i), loweringContext.Statements().Subschema(branch))
		judge.branches = append(judge.branches, ref)
		union.Variants = append(union.Variants, ir.Variant{Type: ref})
	}
	judge.nodes = append(judge.nodes, union)
	judge.union = ir.TypeRef{Target: union.ID}
	judge.reader = judge.newReader()
	return judge
}

// newReader returns a value reader over j's nodes as they are.
func (j *memberJudge) newReader() *ir.ValueAdmissionReader {
	node := judgeLookup(j.nodes)
	return ir.NewValueAdmissionReader(node, ir.NewAliasChainIndex(node), nil)
}

// admittedBy is how many of j's branches admit val.
func (j *memberJudge) admittedBy(val ir.Value) int {
	count := 0
	for _, branch := range j.branches {
		if j.reader.Admits(branch, val) == ir.AdmitsYes {
			count++
		}
	}
	return count
}

// branchRef adds the node branch schemaStatement, written at path below the
// judge, is judged as and returns a reference to it: the top type for `true`,
// no value for `false`, and the keywords of the schema object its $refs lead to
// (branchFacts). A branch the judge does not read, one whose kinds the
// kind-inference policy read among them, names a node the judge does not hold,
// which the reader answers unknown for.
func (j *memberJudge) branchRef(loweringContext lowering.Ctx, path string, schemaStatement *statement.Statement) ir.TypeRef {
	id := compile.TypeID("union-judge", path)
	unread := ir.TypeRef{Target: compile.TypeID("union-judge", path+"/unread")}
	if _, inferred := lowersTo(loweringContext, schemaStatement); inferred {
		return unread
	}
	at, written, ok := branchLanding(loweringContext, schemaStatement)
	if !ok {
		return unread
	}
	switch written.Truth {
	case statement.Anything:
		j.nodes = append(j.nodes, &ir.Any{ID: id})
	case statement.Nothing:
		j.nodes = append(j.nodes, &ir.Enum{ID: id, Closed: true})
	default:
		if !j.branchFacts(at, path, written.Schema) {
			return unread
		}
	}
	return ir.TypeRef{Target: id}
}

// branchLanding returns the schema branch schemaStatement's $refs lead to,
// through at most maxBranchHops, with the context of the document holding it,
// and false where a $ref lands on none or loops, or a schema on the way
// conjoins another, by an allOf or by keywords written beside its $ref.
func branchLanding(loweringContext lowering.Ctx, schemaStatement *statement.Statement) (lowering.Ctx, *statement.Statement, bool) {
	at := loweringContext
	for range maxBranchHops {
		switch {
		case schemaStatement.Truth == statement.Anything || schemaStatement.Truth == statement.Nothing:
			return at, schemaStatement, true
		case schemaStatement.Truth != statement.Stated || schemaStatement.Truncated || len(schemaStatement.Entries) > 0:
			// An allOf, or a $ref written beside other keywords, conjoins
			// what the judge reads no node of.
			return at, nil, false
		case schemaStatement.Ref == nil:
			return at, schemaStatement, true
		}
		next, landing := declaredOf(at, schemaStatement)
		if next == nil {
			return at, nil, false
		}
		at, _ = lowering.InDocument(at, landing.Doc)
		schemaStatement = next
	}
	return at, nil, false
}

// saysNothingOfAValue reports whether key, as its dialect reads it, says
// nothing of a scalar a branch admits: a note, a resource keyword, one no
// dialect defines, `nullable`, as no member is null, and a keyword applying
// to objects or arrays alone.
func saysNothingOfAValue(key statement.Key) bool {
	switch key.Slot {
	case specrules.SlotNotes, specrules.SlotResource, specrules.SlotUnknown, specrules.SlotArray, specrules.SlotObject:
		return !key.DefinedOnlyInLaterMinor
	case specrules.SlotKinds:
		return key.Name == "nullable"
	default:
		return false
	}
}

// branchFacts adds the node the keywords schema writes, a branch at path
// below the judge, are judged as, read in the context at of the document
// holding it: a Scalar holding their bounds over what their type and value set
// admit (branchCore), and false where schema writes a keyword the judge does
// not read. A format or a content keyword caps what the reader answers, a yes
// being unknown.
func (j *memberJudge) branchFacts(at lowering.Ctx, path string, schema *statement.Schema) bool {
	capped := false
	for _, key := range schema.Keys {
		if _, read := schema.Key(key.Name); !read || saysNothingOfAValue(key) {
			continue
		}
		switch {
		case key.DefinedOnlyInLaterMinor:
			return false
		case key.Slot == specrules.SlotFormat, key.Slot == specrules.SlotText && slices.Contains(contentKeywords, key.Name):
			capped = true
		case key.Slot == specrules.SlotKinds, key.Slot == specrules.SlotValues, key.Slot == specrules.SlotNumber,
			key.Slot == specrules.SlotText:
		default:
			return false
		}
	}
	core, read := j.branchCore(path, schema)
	if !read {
		return false
	}
	site, _ := siteOf(schema)
	var scratch ir.Unmodeled
	cons, _ := ConstraintsOf(at, &scratch, schema, nil, site.Pointer, kindString|kindNumber)
	if capped || len(scratch) > 0 {
		scratch = ir.Unmodeled{"openapi:unread": {Reason: ir.ReasonDegradedLowering}}
	}
	j.nodes = append(j.nodes, &ir.Scalar{ID: compile.TypeID("union-judge", path), Unmodeled: scratch, Base: &core, Constraints: cons})
	return true
}

// branchCore adds the node of what schema's type and value set admit, schema
// being a branch at path below the judge, and returns a reference to it: the
// closed Enum of its enum's or its const's values its type admits, else the
// Union of the primitives its type names, else the top type; false where it
// writes both an enum and a const, or a value the judge reads none of.
func (j *memberJudge) branchCore(path string, schema *statement.Schema) (ir.TypeRef, bool) {
	kinds := j.kindsRef(path, schema.Types())
	nodes := schema.Enum()
	if constant := schema.Const(); constant != nil {
		if nodes != nil {
			return ir.TypeRef{}, false
		}
		nodes = []*yaml.Node{constant}
	}
	if nodes == nil {
		return kinds, true
	}
	typeReader := j.newReader()
	set := &ir.Enum{ID: compile.TypeID("union-judge", path+"/set"), Closed: true}
	for _, written := range nodes {
		val, err := value.FromNode(written)
		if err != nil {
			return ir.TypeRef{}, false
		}
		// The kinds node, primitives the reader judges every value against,
		// answers yes or no.
		if typeReader.Admits(kinds, val) == ir.AdmitsYes {
			set.Members = append(set.Members, ir.EnumMember{Value: val})
		}
	}
	j.nodes = append(j.nodes, set)
	return ir.TypeRef{Target: set.ID}, true
}

// kindsRef adds the Union of the primitives types, a branch's at path below
// the judge, names that a scalar may be, and returns a reference to it: the
// top type where types names none, and the closed empty Enum, admitting no
// value, where it names only objects, arrays or null.
func (j *memberJudge) kindsRef(path string, types []statement.JSONSchemaTypeName) ir.TypeRef {
	if types == nil {
		return ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveAny)}
	}
	common := ir.TypeCommon{ID: compile.TypeID("union-judge", path+"/kinds")}
	var variants []ir.Variant
	for _, name := range types {
		if primitive, scalar := scalarPrimitives[name]; scalar {
			variants = append(variants, ir.Variant{Type: ir.TypeRef{Target: ir.PrimitiveTypeID(primitive)}})
		}
	}
	if len(variants) == 0 {
		j.nodes = append(j.nodes, &ir.Enum{TypeCommon: common, Closed: true})
	} else {
		j.nodes = append(j.nodes, &ir.Union{TypeCommon: common, Variants: variants, Closed: true})
	}
	return ir.TypeRef{Target: common.ID}
}

// scalarPrimitives maps each JSON type a scalar is to the primitive admitting
// exactly its values.
var scalarPrimitives = map[statement.JSONSchemaTypeName]ir.PrimitiveKind{
	statement.KindString: ir.PrimitiveString, statement.KindInteger: ir.PrimitiveInteger,
	statement.KindNumber: ir.PrimitiveNumber, statement.KindBoolean: ir.PrimitiveBool,
}

// refusedByUnion returns the members of the value set vs lowers that a union
// it is conjoined with refuses (judgeSetMembers, judgeReferencedUnions), and
// whether the unions admit none of them.
func (vs valueSetSite) refusedByUnion(loweringContext lowering.Ctx) ([]refusedMember, bool) {
	position := vs.schema
	if vs.placement.position != nil {
		position = vs.placement.position
	}
	shared := readLoweredUnion(loweringContext, position).sharedMembers
	if shared == nil {
		return nil, true
	}
	return shared.refused, shared.members.size() == 0
}

// refusedSetMemberReports reports, once at the position site's value set
// lowers at, wherever the set and the unions are written, the members of the
// set a union it is conjoined with refuses (judgeSetMembers,
// judgeReferencedUnions): each named, ordered by its key, with how many of
// the refusing union's branches it satisfies, as values no instance is, or,
// where the unions refuse every member, as a schema no instance satisfies
// (docs/compilers/openapi.md#union-beside-structure).
func refusedSetMemberReports(loweringContext lowering.Ctx, site valueSetSite) []ir.Diagnostic {
	refused, none := site.refusedByUnion(loweringContext)
	if len(refused) == 0 {
		return nil
	}
	refused = slices.SortedFunc(slices.Values(refused), func(a, b refusedMember) int { return strings.Compare(a.key, b.key) })
	by := refused[0].by
	several := slices.ContainsFunc(refused, func(member refusedMember) bool { return member.by != by })
	judged := make([]string, 0, len(refused))
	for _, member := range refused {
		count := "none"
		if member.admittedBy > 0 {
			count = strconv.Itoa(member.admittedBy)
		}
		if several {
			count += " of the branches of " + member.by.named()
		}
		judged = append(judged, describeValue(member.value)+" satisfies "+count)
	}
	refusing, kept := "every union JSON Schema conjoins with it", ""
	if !several {
		admits := "one of its branches"
		if by.keyword.Exclusive() {
			admits = "exactly one of its branches"
		}
		refusing = by.named() + ", which JSON Schema conjoins with it and which admits a value satisfying " + admits
		kept = ", and " + by.keptAs()
	}
	if none {
		return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, site.nodePointer(),
			"no member of this value set satisfies %s (%s), so no instance satisfies this schema: it lowers to the enum "+
				"with no member%s", refusing, strings.Join(judged, ", "), kept)}
	}
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, site.nodePointer(),
		"this value set lists values that do not satisfy %s (%s), so no instance is one of them: what this position "+
			"lowers to leaves them out%s", refusing, strings.Join(judged, ", "), kept)}
}

// landedUnion is a union a $ref lands on, with the context of the document
// holding it and where the schema writing it sits.
type landedUnion struct {
	at    lowering.Ctx
	union conjunctionUnion
	site  reftable.DocumentPointer
}

// referencedUnions returns the union each $ref schema conjoins, beside it or
// as an allOf entry, lands on chooses, read through $refs as a branch is
// (branchLanding), ordered by where each sits, pointer first, so the union
// a report names refusing a member does not turn on the order of the $refs.
func referencedUnions(loweringContext lowering.Ctx, schema *statement.Schema) []landedUnion {
	var out []landedUnion
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if entry.Ref == nil || entry.Capped {
			continue
		}
		at, landed, ok := branchLanding(loweringContext, loweringContext.Statements().Read(entry.Schema))
		if !ok || landed.Truth != statement.Stated {
			continue
		}
		if union, lowersUnion := readConjunction(at, landed.Schema).loweredUnion(); lowersUnion {
			site, _ := siteOf(landed.Schema)
			out = append(out, landedUnion{at: at, union: union, site: site})
		}
	}
	slices.SortStableFunc(out, func(a, b landedUnion) int {
		return cmp.Or(provenance.ComparePointers(a.site.Pointer, b.site.Pointer), cmp.Compare(a.site.Doc, b.site.Doc))
	})
	return out
}

// judgeReferencedUnions is out, the reading of the union the conjunction
// conjunctionRead of schema chooses, with the members of the value set its rest
// states judged against each union a $ref it conjoins lands on
// (referencedUnions), as judgeSetMembers judges them against one written beside
// it: a member one refuses is left out of the node and reported. It judges only
// where the node is the value set's, and the members out already keeps.
func judgeReferencedUnions(loweringContext lowering.Ctx, schema *statement.Schema, conjunctionRead conjunction, out unionReading) unionReading {
	if !positionIsTheSet(out.besideRest) || len(conjunctionRead.passed()) > 0 || len(valueSetConjuncts(loweringContext, schema)) == 0 {
		return out
	}
	unions := referencedUnions(loweringContext, schema)
	if len(unions) == 0 {
		return out
	}
	rest := readConjunctionRest(loweringContext, schema)
	members, read := restSetMembers(loweringContext, schema, rest)
	if !rest.set.fixed || !read || rest.kinds&^kindNull == 0 {
		// Conjuncts sharing no kind are reported as such, once.
		return out
	}
	if out.sharedMembers != nil {
		members = slices.DeleteFunc(members, func(member setMember) bool { return !out.sharedMembers.members.hasMember(member.key) })
	}
	var refused []refusedMember
	for _, landed := range unions {
		judgments, judged := judgeMembers(landed.at, landed.union, members, true)
		if judged {
			members, refused = judgments.kept, append(refused, judgments.refused...)
		}
	}
	if len(refused) == 0 {
		return out
	}
	var refusedBefore []refusedMember
	if out.sharedMembers != nil {
		refusedBefore = out.sharedMembers.refused
	}
	out.sharedMembers = &unionSharedMembers{members: setOfMembers(members), refused: append(slices.Clone(refusedBefore), refused...)}
	return out
}

// setOfMembers is the value set holding members, each by its key and kind.
func setOfMembers(members []setMember) admitted {
	out := admitted{fixed: true, values: map[string]kindSet{}}
	for _, member := range members {
		kind := kindOfValue(member.value)
		out.kinds |= kind
		out.values[member.key] = kind
	}
	return out
}

// positionIsTheSet reports whether a union so beside its rest leaves the
// position the node its value set lowers to: no union, one saying nothing, or
// one the body keeps.
func positionIsTheSet(besideRest unionBesideRest) bool {
	return besideRest == unionNoneLowered || besideRest == unionSaysNothing || besideRest == unionKeptByRest
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// hasUnionSiblings reports whether schema writes a oneOf or an anyOf that its
// position does not lower as its Union alone (unionLoweredAlone): one its
// body carries beside it, distributed across it or kept by it, invariant 2
// and docs/ir/models.md#composition-beside-a-union, or one beside another its
// conjunction chooses.
func hasUnionSiblings(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return declaresUnion(schema) && !unionLoweredAlone(loweringContext, schema, schema)
}

// unionLoweredAlone reports whether the union position's conjunction chooses
// is holder's and the position: alone, leaving null alone, or a
// Union of its live branches conjoined with the body's kind (readLoweredUnion).
func unionLoweredAlone(loweringContext lowering.Ctx, position, holder *statement.Schema) bool {
	return loweredUnionWrittenBy(loweringContext, position, holder) && readLoweredUnion(loweringContext, position).besideRest.loweredAlone()
}

// restatableKeywords are the keywords beside a union that its branches can say
// in full, read as an admissionReader reads what a schema admits.
var restatableKeywords = []string{"type", "format", "enum", "const", "items"}

// keywordsBranchesRestateKey keys what keywordsBranchesRestate read of one
// union and the schema writing keywords beside it.
type keywordsBranchesRestateKey struct {
	union, beside *statement.Schema
}

// keywordsBranchesRestate returns the keywords of restatableKeywords beside
// writes that every branch of union's oneOf and anyOf already says: a `type`
// naming each kind a branch admits, null included, and a `format`, an `enum`, a
// `const` or an `items` each branch is held to (admissionReader.holds). Such a
// keyword adds nothing to the union, as if it were not written
// (docs/compilers/openapi.md#union-beside-structure); beside is union, or a
// conjunct of the allOf holding it. A read cut short says none, as does a union
// of no branch, which every keyword would pass. Every reader asks, so it is
// read once a run.
func keywordsBranchesRestate(loweringContext lowering.Ctx, union, beside *statement.Schema) []string {
	return lowering.ReadOncePerRun(loweringContext, keywordsBranchesRestateKey{union, beside}, func() []string {
		choice := union.ChoiceKeywords()
		branches := slices.Concat(choice.OneOf, choice.AnyOf)
		if len(branches) == 0 {
			return nil
		}
		admissionReader := newAdmissionReader(loweringContext)
		reads := make([]admitted, len(branches))
		for i, branch := range branches {
			reads[i] = lowered(&admissionReader, loweringContext.Statements().Subschema(branch))
		}
		if admissionReader.incomplete() {
			return nil
		}
		var out []string
		for _, key := range restatableKeywords {
			if !hasKey(beside, key) {
				continue
			}
			if !slices.ContainsFunc(reads, func(admittedValue admitted) bool {
				return !branchRestates(&admissionReader, admittedValue, beside, key)
			}) {
				out = append(out, key)
			}
		}
		return out
	})
}

// branchRestates reports whether a branch admitting branch, as
// admissionReaderValue reads it, says all that schema's keyword key does. A
// `type` is compared with null in it, which admissionReader.holds leaves to the
// nulls reader: a union lowered alone lifts a null branch onto the position, so
// a `type` leaving null out says more than a branch admitting it. An `items`
// list says what no single schema does.
func branchRestates(admissionReaderValue *admissionReader, branch admitted, schema *statement.Schema, key string) bool {
	switch key {
	case "type":
		return branch.kinds&^writtenKinds(schema, admissionReaderValue.nullable) == 0
	case "items":
		_, listed := listedItems(schema)
		return !listed && admissionReaderValue.holds(branch, schema, key)
	default:
		return admissionReaderValue.holds(branch, schema, key)
	}
}

// routedSubtype reports whether a discriminator on an ancestor of schema,
// written at pointer, routes to schema as its subtype: by a mapping key or by
// its name as a component, the tag its lowering takes
// (subtypeDiscriminatorValue). That lowering reports the tag's own diagnostics,
// so this reading drops them.
func routedSubtype(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) bool {
	tag, _ := subtypeDiscriminatorValue(loweringContext, schema, loweringContext.IDs().ForPointer(pointer), pointer, nil)
	return tag.routed
}

// branchesNameReferents reports whether every union branch can be conjoined with
// the sibling model. Base and Mixins conjoin *by reference*, so a $ref branch
// qualifies exactly when it names a schema this compilation resolves, and an
// inline one does as the node hoisted at its own pointer. The test is over the
// whole union because a half-distributed one would leave variants disagreeing
// about whether they carry the body, with nothing in the IR saying which. A
// branch writing its $ref beside other keywords is read by that $ref.
func branchesNameReferents(loweringContext lowering.Ctx, position, schema *statement.Schema) bool {
	branches := loweredKeyword(loweringContext, position, schema).branchesOf(schema)
	return !slices.ContainsFunc(branches, func(branch statement.Subschema) bool {
		ref := referenceOf(loweringContext, loweringContext.Statements().Subschema(branch))
		return ref != nil && !namesReferent(loweringContext, ref)
	})
}

// coDeclaredUnionWhyPrefix opens the info of a union kept beside the
// structural keywords schema writes (keptUnionsInfo), and unionBesideRestPrefix
// that of one schema writes beside none, whose rest is what the schema writes
// otherwise.
const (
	coDeclaredUnionWhyPrefix = "oneOf/anyOf co-declared with structural keywords intersects with them, and "
	unionBesideRestPrefix    = "oneOf/anyOf written here intersects with the rest of the schema, and "
)

// lowerCoDeclaredUnion lowers schema, writing the union its conjunction chooses
// beside its body, as its union reading decides (readLoweredUnion), or, where
// placement says schema is a principal, as its position's conjunction does,
// returning the built node placed where placement says. A union distributed
// over its body composes an object, which no refinement's principal is, so only
// the union kept beside the body is placed elsewhere.
func lowerCoDeclaredUnion(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer,
	placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	position, at := placement.positionOrSchema(schema), placement.pointer(pointer)
	beside := func(reason ir.UnmodeledReason, why string) (builtPosition, []ir.Diagnostic) {
		if unionsFolded(loweringContext, position) {
			// The warning that no value satisfies the position says it keeps
			// the union, its one report.
			why = ""
		}
		return lowerBesideUnmodeledUnion(loweringContext, types, depth, schema, pointer, reason, keptUnionsWhy(schema, why), placement)
	}
	unionSite, _ := loweredUnionAt(loweringContext, position, at)
	switch readLoweredUnion(loweringContext, position).besideRest {
	case unionDistributed, unionSplitByKind:
		return lowerDistributedUnion(loweringContext, types, depth, schema, unionSite, pointer)
	case unionValidationOnly, unionKeptAsValidation:
		return beside(ir.ReasonValidationOnly, "")
	case unionKeptByRest:
		return beside(ir.ReasonDegradedLowering, "the body is not a model, so it carries no composition to distribute into")
	case unionKeptWithDeadBranch:
		built, diags := beside(ir.ReasonDegradedLowering, "the body is not a model, so it carries no composition to distribute into")
		return built, append(diags, diagDeadBesideBody(loweringContext, position, at)...)
	case unionUnresolvedBranch:
		built, diags := beside(ir.ReasonDegradedLowering,
			"a branch's $ref names no referent this compilation resolves")
		return built, append(diagUnresolvedBranches(loweringContext, schema, pointer), diags...)
	case unionRoutedSubtype:
		return lowerSubtypeUnion(loweringContext, types, depth, schema, unionSite, pointer)
	case unionLeavesNoBranch:
		return lowerNoLiveUnion(loweringContext, types, depth, schema, pointer, placement)
	case unionSaysNothing, unionLiftsNull:
		built, bodyDiags, afterDiags := lower(loweringContext, types, depth, schema, pointer, placement)
		keptDiags := keepLiftedNulls(loweringContext, schema, pointer, placement, &built)
		return built, slices.Concat(bodyDiags, keptDiags, afterDiags)
	case unionHierarchyBase:
		return beside(ir.ReasonDegradedLowering,
			"the discriminator beside it routes to branches composing this schema, its subtypes, which distributing them into a union would undo")
	default: // alone, leaving null alone or conjoined: the union is the position
		built, ref, diags := lowerOneOfAnyOf(loweringContext, types, depth, schema, pointer, placement)
		if built.node == nil {
			built.id = ref.Target
		}
		return built, diags
	}
}

// lowerNoLiveUnion lowers schema, written at pointer, whose conjunction chooses
// a union no branch of which lives, as its other conjuncts say, keeping its
// unions verbatim. The one warning that no value satisfies the position says
// what it lowered as and keeps (keptDeadUnions), so no info sits beside it
// (unionsFolded); a position drawing no such warning says why in an info
// (keptUnionsInfo).
func lowerNoLiveUnion(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer,
	placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	why := keptUnionsWhy(schema, noLiveBranchWhy)
	if unionsFolded(loweringContext, placement.positionOrSchema(schema)) {
		why = ""
	}
	built, diags := lowerBesideUnmodeledUnion(loweringContext, types, depth, schema, pointer, ir.ReasonDegradedLowering, why, placement)
	switch {
	case placement.position != nil:
	case writesConjuncts(schema):
		diags = append(diags, diagNoLiveBeside(loweringContext, schema, pointer, keptBodyShape(built))...)
	default:
		// The one report of conjuncts sharing no value reads the union as one.
		diags = append(diags, diagNoLiveBranch(loweringContext, schema, pointer, keptBodyShape(built))...)
	}
	return built, diags
}

// unionsFolded reports whether schema keeps the unions its conjunction writes
// verbatim, no branch of the one it chooses living, and draws the one warning
// that no value satisfies it (reportsNoValue), which says it keeps them
// (keptDeadUnions), so no union of it draws an info of its own wherever it is
// written (docs/compilers/openapi.md#union-beside-structure).
func unionsFolded(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return keptDeadUnions(loweringContext, schema) != "" && reportsNoValue(loweringContext, schema)
}

// reportsNoValue reports whether schema, whose conjunction chooses a union no
// branch of which lives, draws the warning that no value satisfies it: as a
// refinement or a composition names its conjuncts (refinedDisjointNames,
// disjointNames), as a schema writing no allOf names its body and unions
// (unionApartFromBodyNames), or as one branch of each a closure refuses, or
// two a null matches, says so (diagNoLiveBranch).
func reportsNoValue(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	reading := readLoweredUnion(loweringContext, schema)
	comp := allOfEntries(loweringContext, schema, "")
	refinementValue, refines := refinementOf(loweringContext, schema, "")
	switch {
	case !writesConjuncts(schema) && (reading.nullTwice || len(unionApartFromBodyNames(loweringContext, schema)) > 0):
		return true
	case refines && len(refinedDisjointNames(loweringContext, schema, refinementValue)) > 0,
		!refines && writesConjuncts(schema) && len(disjointNames(loweringContext, schema, comp)) > 0:
		return true
	default:
		names, _, _ := refusedBranches(loweringContext, schema, "")
		return len(names) > 0
	}
}

// keptDeadUnions is what a report that no value satisfies schema adds where
// schema keeps the unions its conjunction writes verbatim: where no branch of
// the one it chooses lives, each, by its path from schema, kept on schema's
// node where schema writes it (lowerNoLiveUnion, keepOwnUnions) and as an
// entry's own where an inline entry of its allOf does (foldedUnionWhy); at
// the bottom, which keeps each entry whole (composeBottom), each schema
// writes itself; and nothing otherwise.
func keptDeadUnions(loweringContext lowering.Ctx, schema *statement.Schema) string {
	conjunctionRead := readConjunction(loweringContext, schema)
	var paths []string
	switch {
	case conjunctionRead.lowersUnion && readLoweredUnion(loweringContext, schema).besideRest == unionLeavesNoBranch:
		for _, union := range conjunctionRead.unions {
			paths = append(paths, strings.TrimPrefix(string(union.rel)+"/"+string(union.keyword), "/"))
		}
	case bottomAt(loweringContext, schema):
		for _, union := range unionKeywords {
			if hasKey(schema, string(union)) {
				paths = append(paths, string(union))
			}
		}
	}
	if len(paths) == 0 {
		return ""
	}
	return ", its " + strings.Join(paths, " and ") + " kept verbatim under Unmodeled"
}

// keepValidationOnlyUnion keeps the union schema, written at pointer, writes
// under keyword as validation logic: reported as a validation-only keyword,
// but where the warning that no value satisfies schema says it keeps it
// (unionsFolded), which is its one report.
func keepValidationOnlyUnion(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, schema *statement.Schema, keyword string,
	pointer jsontext.Pointer,
) []ir.Diagnostic {
	if !unionsFolded(loweringContext, schema) {
		return keepValidationOnlyKeyword(loweringContext, unmodeled, schema, keyword, pointer)
	}
	_, diags := keepSchemaKeyword(loweringContext, unmodeled, schema, keyword, ir.ReasonValidationOnly, pointer)
	return diags
}

// foldedUnionWhy is the why of the unions holder, an inline entry of schema's
// allOf, keeps where schema's warning says it keeps them (unionsFolded):
// unionKeptInReport, which keepEntryUnion keeps with no info; and "" where it
// does not.
func foldedUnionWhy(loweringContext lowering.Ctx, schema, holder *statement.Schema) string {
	holds := slices.ContainsFunc(readConjunction(loweringContext, schema).unions, func(union conjunctionUnion) bool { return union.holder == holder })
	if !holds || !unionsFolded(loweringContext, schema) {
		return ""
	}
	return unionKeptInReport
}

// unionKeptInReport is the why of a union an inline entry keeps where its
// position's warning says so (foldedUnionWhy).
const unionKeptInReport = "kept as its position's warning says"

// keptUnionsWhy is the sentence the info of a union schema keeps beside its
// body says, why being why: that the union intersects with the structural
// keywords schema writes, or with the rest of the schema where it writes
// none; and none where why is none, as a validation-only union's is.
func keptUnionsWhy(schema *statement.Schema, why string) string {
	if why == "" {
		return ""
	}
	if !writesSiblingKeyword(schema) {
		return unionBesideRestPrefix + why
	}
	return coDeclaredUnionWhyPrefix + why
}

// keepLiftedNulls keeps on built, the node schema, written at pointer, lowered
// to by its body placed where placement says, where its conjunction's union
// lifts its null branches onto the reference (unionLiftsNull), what those
// branches write beside their null, added to built's pending keeps, as a union
// collapsed to a reference keeps them
// (docs/compilers/openapi.md#union-null-variant), and the union schema writes
// beside it, passed over (keepUnusedCombinatorReports); an entry writing both
// keeps the other as an unread keyword.
func keepLiftedNulls(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, placement nodePlacement, built *builtPosition) []ir.Diagnostic {
	unionSite, ok := loweredUnionAt(loweringContext, schema, pointer)
	if !ok || built.node == nil || readLoweredUnion(loweringContext, schema).besideRest != unionLiftsNull {
		return nil
	}
	var diags []ir.Diagnostic
	if unionSite.holder == schema {
		key := unionSite.loweredKeyword(loweringContext)
		keeps := builtKeeps{pendingKeeps: &built.pendingKeeps, pointer: pointer, placement: placement}
		diags = keeps.keep(loweringContext, &built.node.Common().Unmodeled, func(unmodeled *ir.Unmodeled) annotation.KeptReports {
			return keepUnusedCombinatorReports(loweringContext, unmodeled, unionSite, key)
		})
	}
	kept, reports := nullBranchesKept(loweringContext, nullBranchKeeps(loweringContext, schema, unionSite.holder, unionSite.pointer))
	return append(diags, addBuiltPendingKeeps(loweringContext, placement, &built.pendingKeeps, pointer, kept, reports)...)
}

// noLiveBranchWhy says why no branch of a union lives where an info says so:
// at an inline principal, whose position draws the warning that names what
// it shares no kind with, the reasons a closure or a null give being folded
// into that warning wherever the position draws one itself (lowerNoLiveUnion).
const noLiveBranchWhy = "none of its branches shares a kind with the rest of this schema, so no instance satisfies them together"

// keepOwnUnions keeps on unmodeled, that of the node schema, written at
// pointer, lowered to, each union schema writes that its conjunction does not
// lower, the union it chooses being an entry's or none: as the union reading
// keeps it (keptUnionReason), and reports those kept degraded once.
func keepOwnUnions(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	if !declaresUnion(schema) || loweredUnionWrittenBy(loweringContext, schema, schema) {
		return nil
	}
	var diags []ir.Diagnostic
	var kept []string
	for _, union := range unionKeywords {
		key := string(union)
		if !hasKey(schema, key) {
			continue
		}
		if keptUnionReason(loweringContext, schema, conjunctionUnion{holder: schema, keyword: union}) == ir.ReasonValidationOnly {
			diags = append(diags, keepValidationOnlyUnion(loweringContext, unmodeled, schema, key, pointer)...)
			continue
		}
		ok, keptDiags := keepSchemaKeyword(loweringContext, unmodeled, schema, key, ir.ReasonDegradedLowering, pointer)
		diags = append(diags, keptDiags...)
		if ok {
			kept = append(kept, key)
		}
	}
	if len(kept) == 0 || unionsFolded(loweringContext, schema) {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"%s written beside the union an allOf entry writes conjoins with it, and one Union carries one branch set; "+
			"kept verbatim under Unmodeled", strings.Join(kept, " and ")))
}

// diagDeadBesideBody is the one warning the union the conjunction of schema,
// written at pointer, chooses draws where some of its branches are dead beside
// a rest holding no object (readLoweredUnion), at the union's keyword: it names
// each by its path from there with the kinds it admits. The union is kept
// whole, as no variant of it remains
// (docs/compilers/openapi.md#union-beside-structure).
func diagDeadBesideBody(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	return diagDeadAtUnion(loweringContext, schema, pointer, false)
}

// diagWidenedDead is the report of the dead branches of each union of a
// conjunction leaving the position, schema written at pointer, the null alone
// the nullable-inference policy reads in for it (unionReading.widened): one
// warning at each union's keyword naming them, beside a rest holding an
// object too, since the Enum keeps each union whole, and none for the
// position, which admits that null.
func diagWidenedDead(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	reading := readLoweredUnion(loweringContext, schema)
	if !reading.widened {
		return nil
	}
	out := diagDeadAtUnion(loweringContext, schema, pointer, true)
	if names, key, at := refusedBranches(loweringContext, schema, pointer); reading.refused && len(names) > 0 {
		out = []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, at,
			"every branch of this %s requires a member the additionalProperties beside it refuses (%s), so no instance "+
				"satisfies them: the %s is kept verbatim under Unmodeled", key, strings.Join(names, "; "), key)}
	}
	for _, passed := range readConjunction(loweringContext, schema).passed() {
		branches := passed.branches()
		out = append(out, diagDeadBranchesAt(loweringContext, branches, passedDead(loweringContext, branches), passed.keyword,
			passed.keyword.keywordAt(pointer+passed.rel))...)
	}
	return out
}

// passedDead marks, by index, each of branches, those of a union the
// conjunction passes over, that shares no value with the rest of a
// conjunction no branch of whose chosen union lives, which admits null
// alone: one keeping null out, its read within the caps. A branch saying
// nothing of null, such as {} or {required: [a]}, admits it.
func passedDead(loweringContext lowering.Ctx, branches []statement.Subschema) []bool {
	dead := make([]bool, len(branches))
	for i, branch := range branches {
		schemaStatement := loweringContext.Statements().Subschema(branch)
		dead[i] = admissionOf(loweringContext, schemaStatement).within() && nullAnswerReadingsOf(loweringContext, schemaStatement).forbids(loweringContext)
	}
	return dead
}

// diagDeadAtUnion is the one warning the union the conjunction of schema,
// written at pointer, chooses draws where some of its branches are dead
// (readLoweredUnion), at the union's keyword, naming each by its path from
// there with the kinds it admits; none where none is, nor beside a rest
// holding an object unless besideObject says the position keeps the union
// there too, as one the policy leaves null alone does.
func diagDeadAtUnion(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, besideObject bool) []ir.Diagnostic {
	reading := readLoweredUnion(loweringContext, schema)
	unionSite, ok := loweredUnionAt(loweringContext, schema, pointer)
	if !ok || reading.restKinds&kindObject != 0 && !besideObject {
		return nil
	}
	key := unionSite.loweredKeyword(loweringContext)
	branches := key.branchesOf(unionSite.holder)
	return diagDeadBranchesAt(loweringContext, branches, reading.dead, key, key.keywordAt(unionSite.pointer))
}

// diagDeadBranchesAt is the one warning at at, the keyword key of a union
// listing branches, naming each branch dead marks by its path from the union
// with the kinds it admits; none where dead marks none.
func diagDeadBranchesAt(loweringContext lowering.Ctx, branches []statement.Subschema, dead []bool, key unionKeyword, at jsontext.Pointer) []ir.Diagnostic {
	var names []string
	for i, branch := range branches {
		if !dead[i] {
			continue
		}
		names = append(names, key.branchPath(i)+": "+deadBranchWords(loweringContext, loweringContext.Statements().Subschema(branch)))
	}
	if len(names) == 0 {
		return nil
	}
	verb, pronoun := "share", "them"
	if len(names) == 1 {
		verb, pronoun = "shares", "it"
	}
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, at,
		"%d of the %d branches of this %s %s no value with the rest of the schema (%s), so no instance satisfies %s: "+
			"the %s is kept verbatim under Unmodeled", len(names), len(branches), key, verb, strings.Join(names, ", "), pronoun, key)}
}

// diagDeadWhereNoUnionChosen is the warning each union of schema's conjunction,
// written at pointer, draws where the conjunction chooses none of several: the
// branches of it sharing no kind with the rest, the body and the other unions,
// at its keyword, as a passed-over union's are read against the chosen one
// (docs/compilers/openapi.md#union-beside-structure). Where the conjunction
// admits no value the report of conjuncts sharing none says so instead.
func diagDeadWhereNoUnionChosen(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	conjunctionRead := readConjunction(loweringContext, schema)
	if conjunctionRead.lowersUnion || len(conjunctionRead.unions) < 2 {
		return nil
	}
	admissionReaderValue := newAdmissionReader(loweringContext)
	body := bodyWithoutUnions(&admissionReaderValue, schema)
	unions := make([]admitted, len(conjunctionRead.unions))
	whole := body
	for i, union := range conjunctionRead.unions {
		unions[i] = admissionReaderValue.union(union.branches())
		whole = whole.and(unions[i])
	}
	if admissionReaderValue.incomplete() || !whole.reachable() {
		return nil
	}
	var diags []ir.Diagnostic
	for i, union := range conjunctionRead.unions {
		rest := body
		for j := range conjunctionRead.unions {
			if j != i {
				rest = rest.and(unions[j])
			}
		}
		dead := deadAgainst(loweringContext, union.branches(), rest)
		diags = append(diags, diagDeadBranchesAt(loweringContext, union.branches(), dead, union.keyword, union.keyword.keywordAt(pointer+union.rel))...)
	}
	return diags
}

// diagNullRefusedTwice is the one warning schema, written at pointer, draws
// where the oneOf its conjunction chooses refuses the null the rest admits
// (unionReading.refusesNull) and the policy reads no null back in. It names
// at the keyword the branches null matches, as a null shared twice is named
// (docs/compilers/openapi.md#union-null-only).
func diagNullRefusedTwice(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	reading := readLoweredUnion(loweringContext, schema)
	unionSite, ok := loweredUnionAt(loweringContext, schema, pointer)
	if !ok || !reading.refusesNull || schemaAdmitsNull(loweringContext, schema) {
		return nil
	}
	key := unionSite.loweredKeyword(loweringContext)
	branches := key.branchesOf(unionSite.holder)
	var names []string
	for _, i := range oneOfLeavesNullTwice(loweringContext, branches, reading.dead) {
		names = append(names, key.branchPath(i))
	}
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, key.keywordAt(unionSite.pointer),
		"null matches %d of the %d branches of this oneOf (%s), which a oneOf refuses, so no null satisfies this schema "+
			"though the rest of it admits null", len(names), len(branches), strings.Join(names, ", "))}
}

// deadAgainst marks each of branches whose declared kinds rest admits none of.
func deadAgainst(loweringContext lowering.Ctx, branches []statement.Subschema, rest admitted) []bool {
	dead := make([]bool, len(branches))
	for k, branch := range branches {
		kinds, inferred := lowersTo(loweringContext, loweringContext.Statements().Subschema(branch))
		dead[k] = !inferred && kinds&rest.kinds == 0
	}
	return dead
}

// diagNoLiveBranch is the one warning schema, written at pointer and writing
// no conjunct, draws where no branch of the union it chooses lives, the schema
// having lowered as shape: the conjuncts sharing no value, the union one of
// them (diagUnionApartFromBody), or, where their kinds share one, the
// branches a closure beside them refuses (diagRefusedBranches).
func diagNoLiveBranch(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, shape string) []ir.Diagnostic {
	if readLoweredUnion(loweringContext, schema).nullTwice {
		return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, pointer,
			"no value satisfies this schema: no branch of its oneOf shares a value with the rest of it but null, and "+
				"null matches more than one of them, which a oneOf refuses; lowered as %s%s — let one branch alone admit null",
			shape, keptDeadUnions(loweringContext, schema))}
	}
	if diags := diagUnionApartFromBody(loweringContext, schema, pointer, shape); len(diags) > 0 {
		return diags
	}
	// A body admitting null alone, its kinds read alike, keeps the union, its dead
	// branches reported there (noLiveBranchBesideRest), so a closure is all else.
	return diagRefusedBranches(loweringContext, schema, pointer, shape)
}

// diagNoLiveBeside is the one warning schema, written at pointer and writing
// an allOf beside the union its conjunction chooses, draws where no branch
// lives, the schema having lowered as shape: none where the conjuncts' report
// names the union, as their kinds share none (diagDisjointConjuncts), else
// the branches a closure refuses.
func diagNoLiveBeside(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, shape string) []ir.Diagnostic {
	if len(disjointNames(loweringContext, schema, allOfEntries(loweringContext, schema, pointer))) > 0 {
		return nil
	}
	// A body admitting null alone keeps the union instead (noLiveBranchBesideRest).
	return diagRefusedBranches(loweringContext, schema, pointer, shape)
}

// diagRefusedBranches is the one warning schema, written at pointer and
// lowered as shape, draws where every branch of the union its conjunction
// chooses requires a member the closure the position takes refuses
// (catchAllRejects), each named by its path from the position with the
// members refused.
func diagRefusedBranches(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, shape string) []ir.Diagnostic {
	names, key, _ := refusedBranches(loweringContext, schema, pointer)
	if len(names) == 0 {
		return nil
	}
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, pointer,
		"no value satisfies this schema: every branch of its %s requires a member the additionalProperties beside it "+
			"refuses (%s); lowered as %s%s — admit those members or correct the branches", key, strings.Join(names, "; "),
		shape, keptDeadUnions(loweringContext, schema))}
}

// refusedBranches names, by path from pointer, each branch of the union the
// conjunction of schema, written at pointer, chooses with the members it
// requires that a closure beside it refuses, with the union's keyword and
// where it is written; none where no closure sits beside it.
func refusedBranches(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) ([]string, unionKeyword, jsontext.Pointer) {
	unionSite, ok := loweredUnionAt(loweringContext, schema, pointer)
	catchAll := catchAllSourceOf(schema, allOfEntries(loweringContext, schema, pointer))
	if !ok || catchAll.schema == nil {
		return nil, "", ""
	}
	key := unionSite.loweredKeyword(loweringContext)
	branches := key.branchesOf(unionSite.holder)
	names := make([]string, 0, len(branches))
	for i, branch := range branches {
		members := newComposedMembers()
		members.add(loweringContext, loweringContext.Statements().Subschema(branch), map[*statement.Schema]bool{})
		if refused := catchAllScopeOf(loweringContext, catchAll, members).rejected; len(refused) > 0 {
			names = append(names, pathFrom(pointer, key.branchAt(unionSite.pointer, i))+": "+strings.Join(refused, ", "))
		}
	}
	return names, key, key.keywordAt(unionSite.pointer)
}

// diagUnionApartFromBody is the warning schema, written at pointer beside a
// body that is no Model and lowered as shape, draws where the unions it writes
// share no kind with that body (unionApartFromBodyNames) and no allOf it
// writes reports its conjuncts.
func diagUnionApartFromBody(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, shape string) []ir.Diagnostic {
	if writesConjuncts(schema) {
		return nil
	}
	comp := allOfComposition{pointer: pointer}
	comp.disjoint = unionApartFromBodyNames(loweringContext, schema)
	return diagDisjointConjuncts(loweringContext, schema, comp, shape)
}

// keptBodyShape names built, the node a position keeping its union beside its
// body lowered to, for a report of what it lowered as: by its kind, and as
// what its body lowers to where this visit built no node.
func keptBodyShape(built builtPosition) string {
	shape := "what its other keywords lower to"
	if built.node != nil {
		shape = nodeShape(built.node.Kind())
	}
	return shape
}

// unionApartFromBodyNames names the body schema writes and each union beside
// it, as conjunctAtoms names them, where they share no kind, and is nil where
// they share one.
func unionApartFromBodyNames(loweringContext lowering.Ctx, schema *statement.Schema) []string {
	return disjointAtoms(loweringContext, schema, unionAndBodyAtoms(loweringContext, schema))
}

// unionAndBodyAtoms are the atoms of the body schema writes and of each union
// it writes, the union atoms conjunctAtoms adds replaced by both unions'.
func unionAndBodyAtoms(loweringContext lowering.Ctx, schema *statement.Schema) []conjunctAtom {
	atoms := slices.DeleteFunc(conjunctAtoms(loweringContext, schema, allOfComposition{}), func(atom conjunctAtom) bool { return atom.union != nil })
	return slices.Concat(atoms, writtenUnionAtoms(loweringContext, "", schema))
}

// diagUnresolvedBranches returns one diagnostic per union branch whose $ref
// names nothing this compilation resolves, but none for a $ref on a loop of
// $refs, which the load phase reports once (onLoop). The
// branch text survives verbatim under Unmodeled, so nothing is dropped, but a
// reference that resolves nowhere is a defect of the document itself, reported
// at the same severity as everywhere else, with the reason refTypeRef's report
// gives (unresolvedWhy).
func diagUnresolvedBranches(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	key := loweredKeyword(loweringContext, schema, schema)
	branches := key.branchesOf(schema)
	var diags []ir.Diagnostic
	for i, branch := range branches {
		schemaStatement := referenceOf(loweringContext, loweringContext.Statements().Subschema(branch))
		if schemaStatement == nil || namesReferent(loweringContext, schemaStatement) || onLoop(schemaStatement) {
			continue
		}
		diags = append(diags, unresolvedRefReport(loweringContext, key.branchAt(pointer, i), schemaStatement,
			"union branch %s %q is unresolved%s; the branch is kept verbatim"))
	}
	return diags
}

// lowerBesideUnmodeledUnion lowers the structural body of a schema that
// co-declares oneOf/anyOf and keeps the union verbatim beside it, so neither
// the structural shape nor the union is dropped. reason says which kind of
// union it is and why says what stopped a classified lowering, empty where the
// warning that no value satisfies the position says it (unionsFolded);
// lowerCoDeclaredUnion picks both from how the union reading says the union
// sits. A discriminator the body's model holds is settled once every node is
// interned (deferDiscriminatorBesideUnion). The node is placed where placement
// says.
func lowerBesideUnmodeledUnion(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer,
	reason ir.UnmodeledReason, why string, placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	built, bodyDiags, disjointDiags := lower(loweringContext, types, depth, schema, pointer, placement)
	diags := slices.Concat(bodyDiags, disjointDiags)
	if built.node == nil && !LoweredToOwnNode(loweringContext, placement.pointer(pointer), ir.TypeRef{Target: built.id}) {
		// The structural body reduced to a shared/aliased target; hoist an alias
		// so the preserved union attaches to a node this pointer owns, never to a
		// shared primitive.
		var aliasDiags []ir.Diagnostic
		built, aliasDiags = internAlias(loweringContext, types, schema, pointer, scalarBase(loweringContext, schema, placement, built.id), placement)
		diags = append(diags, aliasDiags...)
	}
	if built.node != nil {
		deferDiscriminatorBesideUnion(loweringContext, schema, schema, built.node)
		keeps := builtKeeps{pendingKeeps: &built.pendingKeeps, pointer: pointer, placement: placement}
		diags = append(diags, keeps.keep(loweringContext, &built.node.Common().Unmodeled, func(unmodeled *ir.Unmodeled) annotation.KeptReports {
			return keepUnionSiblingsAt(loweringContext, unmodeled, schema, pointer, reason, why)
		})...)
	}
	return built, diags
}

// keepUnionSiblingsAt stores the raw oneOf/anyOf of schema under unmodeled, the
// Unmodeled of the node at the position. A validation-only union is kept with
// the validation-only keywords and is reported with it; anything else is a
// degraded lowering and says so where why, the caller's complete sentence, says
// why, the report paired with the first set's key.
func keepUnionSiblingsAt(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, schema *statement.Schema, pointer jsontext.Pointer, reason ir.UnmodeledReason,
	why string,
) annotation.KeptReports {
	kept, reports := keepBranchSets(loweringContext, unmodeled, schema, reason, pointer)
	if reason == ir.ReasonValidationOnly || len(kept) == 0 || why == "" {
		return reports
	}
	return append(reports, annotation.ReportsOf(annotation.EntryKey("", kept[0]), loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"%s; union branches kept verbatim under Unmodeled", why))...)
}

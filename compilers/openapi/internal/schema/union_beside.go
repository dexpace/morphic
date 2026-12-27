// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// hasUnionSiblings reports whether schema writes a oneOf or an anyOf that its
// position does not lower as its Union alone, so its rest is lowered too
// (invariant 2, docs/ir/models.md#composition-beside-a-union).
func hasUnionSiblings(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return declaresUnion(schema) && !unionLoweredAlone(loweringContext, schema, schema)
}

// unionLoweredAlone reports whether the union position's conjunction chooses
// is holder's and the position: alone, leaving null alone, or a
// Union of its live branches conjoined with the rest's kind (readLoweredUnion).
func unionLoweredAlone(loweringContext schemactx.Context, position, holder *schemaast.Schema) bool {
	return loweredUnionWrittenBy(loweringContext, position, holder) && unionLoweredAloneOutcome(readLoweredUnion(loweringContext, position).besideRest)
}

// restatableKeywords are the keywords beside a union that its branches can say
// in full, read as an admissionReader reads what a schema admits.
var restatableKeywords = []string{"type", "format", "enum", "const", "items"}

// keywordsBranchesRestateKey keys what keywordsBranchesRestate read of one
// union and the schema writing keywords beside it.
type keywordsBranchesRestateKey struct {
	union, beside *schemaast.Schema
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
func keywordsBranchesRestate(loweringContext schemactx.Context, union, beside *schemaast.Schema) []string {
	return schemactx.Memoize(loweringContext, keywordsBranchesRestateKey{union, beside}, func() []string {
		choice := union.ChoiceKeywords()
		branches := slices.Concat(choice.OneOf, choice.AnyOf)
		if len(branches) == 0 {
			return nil
		}
		admissionReader := newAdmissionReaderFor(loweringContext, beside)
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
			if !slices.ContainsFunc(reads, func(admits admitted) bool {
				return !branchRestates(&admissionReader, admits, beside, key)
			}) {
				out = append(out, key)
			}
		}
		return out
	})
}

// branchRestates reports whether a branch admitting branch, as
// reader reads it, says all that schema's keyword key does. A
// `type` is compared with null in it, which admissionReader.holds leaves to the
// nulls reader: a union lowered alone lifts a null branch onto the position, so
// a `type` leaving null out says more than a branch admitting it. An `items`
// list says what no single schema does.
func branchRestates(reader *admissionReader, branch admitted, schema *schemaast.Schema, key string) bool {
	switch key {
	case "type":
		return branch.kinds&^writtenKinds(schema, reader.nullable) == 0
	case "items":
		_, listed := listedItems(schema)
		return !listed && reader.holds(branch, schema, key)
	default:
		return reader.holds(branch, schema, key)
	}
}

// routedSubtype reports whether a discriminator on an ancestor of schema,
// written at pointer, routes to schema as its subtype: by a mapping key or by
// its name as a component, the tag its lowering takes
// (subtypeDiscriminatorValue). That lowering reports the tag's own diagnostics,
// so this reading drops them.
func routedSubtype(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) bool {
	tag, _ := subtypeDiscriminatorValue(loweringContext, schema, loweringContext.IDs().ForPointer(pointer), pointer, nil)
	return tag.routed
}

// branchesNameReferents reports whether every union branch can be conjoined with
// the sibling model. Base and Mixins conjoin *by reference*, so a $ref branch
// qualifies exactly when it names a schema this compilation resolves, and an
// inline one does as the node hoisted at its own pointer. The test is over the
// whole union because a half-distributed one would leave variants disagreeing
// about whether they carry the rest, with nothing in the IR saying which. A
// branch writing its $ref beside other keywords is read by that $ref.
func branchesNameReferents(loweringContext schemactx.Context, position, schema *schemaast.Schema) bool {
	branches := loweredKeyword(loweringContext, position, schema).branchesOf(schema)
	return !slices.ContainsFunc(branches, func(branch schemaast.Subschema) bool {
		ref := referenceOf(loweringContext, loweringContext.Statements().Subschema(branch))
		return ref != nil && !namesReferent(loweringContext, ref)
	})
}

// coDeclaredUnionWhyPrefix opens the info of a union kept beside the
// structural keywords schema writes (keptUnionsWhy), and unionBesideRestPrefix
// that of one schema writes beside none, whose rest is what the schema writes
// otherwise.
const (
	coDeclaredUnionWhyPrefix = "oneOf/anyOf co-declared with structural keywords intersects with them, and "
	unionBesideRestPrefix    = "oneOf/anyOf written here intersects with the rest of the schema, and "
)

// lowerCoDeclaredUnion lowers schema, writing the union its conjunction chooses
// beside its rest, as the union reading of its position decides
// (readLoweredUnion). A union distributed over its rest composes an object,
// which no refinement's principal is, so only the union kept beside the rest
// is placed elsewhere.
func lowerCoDeclaredUnion(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer,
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
	switch outcome := readLoweredUnion(loweringContext, position).besideRest.(type) {
	case unionComposedWithRest:
		return lowerComposedUnion(loweringContext, types, depth, schema, unionSite, pointer, outcome.shape, beside)
	case unionKeptByRest:
		return lowerKeptUnion(loweringContext, position, at, outcome.shape, beside)
	case unionLeavesNoBranch:
		return lowerNoLiveUnion(loweringContext, types, depth, schema, pointer, placement)
	case unionSaysNothing, unionLiftsNull:
		built, restDiags, afterDiags := lower(loweringContext, types, depth, schema, pointer, placement)
		keptDiags := keepLiftedNulls(loweringContext, schema, pointer, placement.position, placement.positionPointer, &built)
		return built, slices.Concat(restDiags, keptDiags, afterDiags)
	case unionNoneLowered, unionAlone, unionLeavesNullAlone, unionConjoined, unionMembersFilteredByRest:
	default:
	}
	built, ref, diags := lowerOneOfAnyOf(loweringContext, types, depth, schema, pointer, placement)
	if built.node == nil {
		built.id = ref.Target
	}
	return built, diags
}

// lowerComposedUnion lowers a union beside a composable rest according to
// shape.
func lowerComposedUnion(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, unionSite loweredUnionSite,
	pointer jsontext.Pointer, shape unionComposedShape, beside func(ir.UnmodeledReason, string) (builtPosition, []ir.Diagnostic),
) (builtPosition, []ir.Diagnostic) {
	switch shape {
	case composedDistributed, composedSplitByKind:
		return lowerDistributedUnion(loweringContext, types, depth, schema, unionSite, pointer)
	case composedValidationOnly:
		return beside(ir.ReasonValidationOnly, "")
	case composedUnresolvedBranch:
		built, diags := beside(ir.ReasonDegradedLowering,
			"a branch's $ref names no referent this compilation resolves")
		return built, append(diagUnresolvedBranches(loweringContext, schema, pointer), diags...)
	case composedHierarchyBase:
		return beside(ir.ReasonDegradedLowering,
			"the discriminator beside it routes to branches composing this schema, its subtypes, which distributing them into a union would undo")
	case composedRoutedSubtype:
	default:
	}
	return lowerSubtypeUnion(loweringContext, types, depth, schema, unionSite, pointer)
}

// lowerKeptUnion lowers a union kept by a non-object rest according to shape.
func lowerKeptUnion(loweringContext schemactx.Context, position *schemaast.Schema, at jsontext.Pointer, shape unionKeptShape,
	beside func(ir.UnmodeledReason, string) (builtPosition, []ir.Diagnostic),
) (builtPosition, []ir.Diagnostic) {
	switch shape {
	case keptRestAsValidation:
		return beside(ir.ReasonValidationOnly, "")
	case keptRestWithDeadBranch:
		built, diags := beside(ir.ReasonDegradedLowering, "the rest is not a model, so it carries no composition to distribute into")
		return built, append(diags, diagDeadAtUnion(loweringContext, position, at, false)...)
	default:
		return beside(ir.ReasonDegradedLowering, "the rest is not a model, so it carries no composition to distribute into")
	}
}

// lowerNoLiveUnion lowers schema, written at pointer, whose conjunction chooses
// a union no branch of which lives, as its other conjuncts say, keeping its
// unions verbatim. The one warning that no value satisfies the position says
// what it lowered as and keeps (keptDeadUnions), so no info sits beside it
// (unionsFolded); a position drawing no such warning says why in an info
// (keptUnionsWhy).
func lowerNoLiveUnion(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer,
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
		diags = append(diags, diagNoLiveBeside(loweringContext, schema, pointer, keptRestShape(built))...)
	default:
		// The one report of conjuncts sharing no value reads the union as one.
		diags = append(diags, diagNoLiveBranch(loweringContext, schema, pointer, keptRestShape(built))...)
	}
	return built, diags
}

// unionsFolded reports whether schema keeps the unions its conjunction writes
// verbatim, no branch of the one it chooses living, and draws the one warning
// that no value satisfies it (reportsNoValue), which says it keeps them
// (keptDeadUnions), so no union of it draws an info of its own wherever it is
// written (docs/compilers/openapi.md#union-beside-structure).
func unionsFolded(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return keptDeadUnions(loweringContext, schema) != "" && reportsNoValue(loweringContext, schema)
}

// reportsNoValue reports whether schema, whose conjunction chooses a union no
// branch of which lives, draws the warning that no value satisfies it, read as
// each writer of that warning reads it.
func reportsNoValue(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	reading := readLoweredUnion(loweringContext, schema)
	comp := allOfEntries(loweringContext, schema, "")
	refined, refines := refinementOf(loweringContext, schema, "")
	switch {
	case !writesConjuncts(schema) && (unionNullTwice(reading.besideRest) || len(disjointAtoms(loweringContext, schema, unionAndRestAtoms(loweringContext, schema))) > 0):
		return true
	case refines && len(refinedDisjointNames(loweringContext, schema, refined)) > 0,
		!refines && writesConjuncts(schema) && len(disjointNames(loweringContext, schema, comp.pointer, comp.entries)) > 0:
		return true
	default:
		names, _, _ := refusedBranches(loweringContext, schema, "")
		return len(names) > 0
	}
}

// keptDeadUnions is what a report that no value satisfies schema adds where
// schema keeps the unions its conjunction writes verbatim, each by its path
// from schema: every one where no branch of the chosen one lives, and at the
// bottom, which keeps each entry whole (composeBottom), those schema writes.
func keptDeadUnions(loweringContext schemactx.Context, schema *schemaast.Schema) string {
	conjunctionRead := readConjunction(loweringContext, schema)
	_, lowersUnion := conjunctionRead.loweredUnion()
	_, leavesNoBranch := readLoweredUnion(loweringContext, schema).besideRest.(unionLeavesNoBranch)
	var paths []string
	switch {
	case lowersUnion && leavesNoBranch:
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
	return ", its " + diag.Series(paths) + " kept verbatim under Unmodeled"
}

// keepValidationOnlyUnion keeps the union schema, written at pointer, writes
// under keyword as validation logic: reported as a validation-only keyword,
// but where the warning that no value satisfies schema says it keeps it
// (unionsFolded), which is its one report.
func keepValidationOnlyUnion(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, keyword string,
	pointer jsontext.Pointer,
) []ir.Diagnostic {
	if !unionsFolded(loweringContext, schema) {
		return keepValidationOnlyKeyword(loweringContext, keptMap, schema, keyword, pointer)
	}
	_, diags := keepSchemaKeyword(loweringContext, keptMap, schema, keyword, ir.ReasonValidationOnly, pointer)
	return diags
}

// foldedUnionWhy is the why of the unions holder, an inline entry of schema's
// allOf, keeps: unionKeptInReport, which keepEntryUnion keeps with no info,
// where schema's warning says it keeps them (unionsFolded), else "".
func foldedUnionWhy(loweringContext schemactx.Context, schema, holder *schemaast.Schema) string {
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
// rest says, opening why with what the union intersects with; none where why
// is none, as a validation-only union's is.
func keptUnionsWhy(schema *schemaast.Schema, why string) string {
	if why == "" {
		return ""
	}
	if !writesSiblingKeyword(schema) {
		return unionBesideRestPrefix + why
	}
	return coDeclaredUnionWhyPrefix + why
}

// keepLiftedNulls keeps on built, the node schema's rest lowered to, where its
// conjunction's union lifts its null branches onto the reference
// (unionLiftsNull), what those branches write beside their null, as a union
// collapsed to a reference keeps them
// (docs/compilers/openapi.md#union-null-variant), and the union schema writes
// beside it, passed over; an entry writing both keeps the other as unread.
func keepLiftedNulls(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, position *schemaast.Schema, positionPointer jsontext.Pointer, built *builtPosition) []ir.Diagnostic {
	unionSite, ok := loweredUnionAt(loweringContext, schema, pointer)
	_, liftsNull := readLoweredUnion(loweringContext, schema).besideRest.(unionLiftsNull)
	if !ok || built.node == nil || !liftsNull {
		return nil
	}
	var diags []ir.Diagnostic
	if unionSite.holder == schema {
		key := unionSite.loweredKeyword(loweringContext)
		keeps := builtKeeps{pendingKeeps: &built.pendingKeeps, pointer: pointer, position: position, positionPointer: positionPointer}
		diags = keeps.keep(loweringContext, &built.node.Common().Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
			return keepUnusedCombinatorReports(loweringContext, keptMap, unionSite.schema, unionSite.holder, unionSite.pointer, key)
		})
	}
	kept, reports := nullBranchesKept(loweringContext, nullBranchKeeps(loweringContext, schema, unionSite.holder, unionSite.pointer))
	return append(diags, addBuiltPendingKeeps(loweringContext, position, positionPointer, &built.pendingKeeps, pointer, kept, reports)...)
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
func keepOwnUnions(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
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
			diags = append(diags, keepValidationOnlyUnion(loweringContext, keptMap, schema, key, pointer)...)
			continue
		}
		ok, keptDiags := keepSchemaKeyword(loweringContext, keptMap, schema, key, ir.ReasonDegradedLowering, pointer)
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
			"kept verbatim under Unmodeled", diag.Series(kept)))
}

// diagWidenedDead is the report of the dead branches of each union of a
// conjunction leaving the position, schema written at pointer, the null alone
// the nullable-inference policy reads in for it (unionReading.widened): one
// warning at each union's keyword naming them, beside a rest holding an
// object too, since the Enum keeps each union whole, and none for the
// position, which admits that null.
func diagWidenedDead(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	reading := readLoweredUnion(loweringContext, schema)
	if !unionWidened(reading.besideRest) {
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
func passedDead(loweringContext schemactx.Context, branches []schemaast.Subschema) []bool {
	dead := make([]bool, len(branches))
	for i, branch := range branches {
		schemaStatement := loweringContext.Statements().Subschema(branch)
		dead[i] = admissionOf(loweringContext, schemaStatement).within() && nullAnswerReadingsOf(loweringContext, schemaStatement).forbids(loweringContext)
	}
	return dead
}

// diagDeadAtUnion is the one warning the union the conjunction of schema,
// written at pointer, chooses draws at its keyword where some of its branches
// are dead (readLoweredUnion); none beside a rest holding an object unless
// besideObject says the position keeps the union there too, as one the policy
// leaves null alone does (docs/compilers/openapi.md#union-beside-structure).
func diagDeadAtUnion(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, besideObject bool) []ir.Diagnostic {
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
func diagDeadBranchesAt(loweringContext schemactx.Context, branches []schemaast.Subschema, dead []bool, key unionKeyword, at jsontext.Pointer) []ir.Diagnostic {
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
	verb, target, action := "share", "those branches", "the unreachable branches"
	if len(names) == 1 {
		verb, target, action = "shares", "that branch", "the unreachable branch"
	}
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, at,
		"%d of the %d branches of this %s %s no value with the rest of the schema (%s), so no instance satisfies %s; "+
			"the %s is kept verbatim under Unmodeled — remove or align %s",
		len(names), len(branches), key, verb, strings.Join(names, ", "), target, key, action)}
}

// diagDeadWhereNoUnionChosen is the warning each union of schema's conjunction,
// written at pointer, draws where the conjunction chooses none of several: the
// branches of it sharing no kind with the rest and the other unions, at its
// keyword, as a passed-over union's are read against the chosen one
// (docs/compilers/openapi.md#union-beside-structure). Where the conjunction
// admits no value the report of conjuncts sharing none says so instead.
func diagDeadWhereNoUnionChosen(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	conjunctionRead := readConjunction(loweringContext, schema)
	if _, lowersUnion := conjunctionRead.loweredUnion(); lowersUnion || len(conjunctionRead.unions) < 2 {
		return nil
	}
	reader := newAdmissionReader(loweringContext)
	withoutUnions := restWithoutUnions(&reader, schema)
	unions := make([]admitted, len(conjunctionRead.unions))
	whole := withoutUnions
	for i, union := range conjunctionRead.unions {
		unions[i] = reader.union(union.branches())
		whole = whole.and(unions[i])
	}
	if reader.incomplete() || !whole.reachable() {
		return nil
	}
	var diags []ir.Diagnostic
	for i, union := range conjunctionRead.unions {
		rest := withoutUnions
		for j := range conjunctionRead.unions {
			if j != i {
				rest = rest.and(unions[j])
			}
		}
		dead := deadAgainst(loweringContext, union.branches(), rest.kinds)
		diags = append(diags, diagDeadBranchesAt(loweringContext, union.branches(), dead, union.keyword, union.keyword.keywordAt(pointer+union.rel))...)
	}
	return diags
}

// diagNullRefusedTwice is the one warning schema, written at pointer, draws
// where the oneOf its conjunction chooses refuses the null the rest admits
// (unionReading.refusesNull) and the policy reads no null back in. It names
// at the keyword the branches null matches, as a null shared twice is named
// (docs/compilers/openapi.md#union-null-only).
func diagNullRefusedTwice(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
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

// deadAgainst marks each of branches whose declared kinds restKinds admits none of.
func deadAgainst(loweringContext schemactx.Context, branches []schemaast.Subschema, restKinds kindSet) []bool {
	dead := make([]bool, len(branches))
	for k, branch := range branches {
		kinds, inferred := lowersTo(loweringContext, loweringContext.Statements().Subschema(branch))
		dead[k] = !inferred && kinds&restKinds == 0
	}
	return dead
}

// diagNoLiveBranch is the one warning schema, written at pointer and writing
// no conjunct, draws where no branch of the union it chooses lives, the schema
// having lowered as shape.
func diagNoLiveBranch(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, shape string) []ir.Diagnostic {
	if unionNullTwice(readLoweredUnion(loweringContext, schema).besideRest) {
		return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, pointer,
			"no value satisfies this schema: no branch of its oneOf shares a value with the rest of it but null, and "+
				"null matches more than one of them, which a oneOf refuses; lowered as %s%s — let one branch alone admit null",
			shape, keptDeadUnions(loweringContext, schema))}
	}
	if diags := diagUnionApartFromRest(loweringContext, schema, pointer, shape); len(diags) > 0 {
		return diags
	}
	// A rest admitting null alone, its kinds read alike, keeps the union, its dead
	// branches reported there (noLiveBranchBesideRest), so a closure is all else.
	return diagRefusedBranches(loweringContext, schema, pointer, shape)
}

// diagNoLiveBeside is the one warning schema, written at pointer and writing
// an allOf beside the union its conjunction chooses, draws where no branch
// lives, the schema having lowered as shape: none where the conjuncts' report
// names the union, as their kinds share none (diagDisjointConjuncts), else
// the branches a closure refuses.
func diagNoLiveBeside(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, shape string) []ir.Diagnostic {
	comp := allOfEntries(loweringContext, schema, pointer)
	if len(disjointNames(loweringContext, schema, comp.pointer, comp.entries)) > 0 {
		return nil
	}
	// A rest admitting null alone keeps the union instead (noLiveBranchBesideRest).
	return diagRefusedBranches(loweringContext, schema, pointer, shape)
}

// diagRefusedBranches is the one warning schema, written at pointer and
// lowered as shape, draws where every branch of the union its conjunction
// chooses requires a member the closure the position takes refuses
// (catchAllRejects), each named by its path from the position with the
// members refused.
func diagRefusedBranches(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, shape string) []ir.Diagnostic {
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
func refusedBranches(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) ([]string, unionKeyword, jsontext.Pointer) {
	unionSite, ok := loweredUnionAt(loweringContext, schema, pointer)
	comp := allOfEntries(loweringContext, schema, pointer)
	catchAll := catchAllSourceOf(schema, comp.pointer, comp.entries)
	if !ok || catchAll.schema == nil {
		return nil, "", ""
	}
	key := unionSite.loweredKeyword(loweringContext)
	branches := key.branchesOf(unionSite.holder)
	names := make([]string, 0, len(branches))
	for i, branch := range branches {
		members := newComposedMembers()
		members.add(loweringContext, loweringContext.Statements().Subschema(branch), map[*schemaast.Schema]bool{})
		if refused := catchAllScopeOf(loweringContext, catchAll, members).rejected; len(refused) > 0 {
			names = append(names, pathFrom(pointer, key.branchAt(unionSite.pointer, i))+": "+strings.Join(refused, ", "))
		}
	}
	return names, key, key.keywordAt(unionSite.pointer)
}

// diagUnionApartFromRest is the warning schema, written at pointer beside a
// rest that is no Model and lowered as shape, draws where the unions it writes
// share no kind with that rest (unionAndRestAtoms) and no allOf it
// writes reports its conjuncts.
func diagUnionApartFromRest(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, shape string) []ir.Diagnostic {
	if writesConjuncts(schema) {
		return nil
	}
	comp := allOfComposition{pointer: pointer}
	comp.disjoint = disjointAtoms(loweringContext, schema, unionAndRestAtoms(loweringContext, schema))
	return diagDisjointConjuncts(loweringContext, schema, comp.disjoint, comp.pointer, shape)
}

// keptRestShape names built, the node a position keeping its union beside its
// rest lowered to, for a report of what it lowered as: by its kind, and as
// what its rest lowers to where this visit built no node.
func keptRestShape(built builtPosition) string {
	shape := "what its other keywords lower to"
	if built.node != nil {
		shape = nodeShape(built.node.Kind())
	}
	return shape
}

// unionAndRestAtoms are the atoms of the rest schema writes and of each union
// it writes, the union atoms conjunctAtoms adds replaced by both unions'.
func unionAndRestAtoms(loweringContext schemactx.Context, schema *schemaast.Schema) []conjunctAtom {
	atoms := slices.DeleteFunc(conjunctAtoms(loweringContext, schema, "", nil), func(atom conjunctAtom) bool { return atom.union != nil })
	return slices.Concat(atoms, writtenUnionAtoms(loweringContext, "", schema))
}

// diagUnresolvedBranches returns one diagnostic per union branch whose $ref
// names nothing this compilation resolves, but none for a $ref on a loop of
// $refs, which the load phase reports once (onLoop). The
// branch text survives verbatim under Unmodeled, so nothing is dropped, but a
// reference that resolves nowhere is a defect of the document itself, reported
// at the same severity as everywhere else, with the reason refTypeRef's report
// gives (unresolvedWhy).
func diagUnresolvedBranches(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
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

// lowerBesideUnmodeledUnion lowers the structural rest of a schema that
// co-declares oneOf/anyOf and keeps the union verbatim beside it, so neither
// the structural shape nor the union is dropped. reason says which kind of
// union it is and why says what stopped a classified lowering, empty where the
// warning that no value satisfies the position says it (unionsFolded). A
// discriminator the rest's model holds is settled once every node is interned
// (deferDiscriminatorBesideUnion).
func lowerBesideUnmodeledUnion(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer,
	reason ir.UnmodeledReason, why string, placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	built, restDiags, disjointDiags := lower(loweringContext, types, depth, schema, pointer, placement)
	diags := slices.Concat(restDiags, disjointDiags)
	if built.node == nil && !LoweredToOwnNode(loweringContext, placement.pointer(pointer), ir.TypeRef{Target: built.id}) {
		// The structural rest reduced to a shared/aliased target; hoist an alias
		// so the preserved union attaches to a node this pointer owns, never to a
		// shared primitive.
		var aliasDiags []ir.Diagnostic
		built, aliasDiags = internAlias(loweringContext, types, schema, pointer, scalarBase(loweringContext, placement.positionOrSchema(schema), built.id), placement.position, placement.positionPointer)
		diags = append(diags, aliasDiags...)
	}
	if built.node != nil {
		deferDiscriminatorBesideUnion(loweringContext, schema, schema, built.node)
		keeps := builtKeeps{pendingKeeps: &built.pendingKeeps, pointer: pointer, position: placement.position, positionPointer: placement.positionPointer}
		diags = append(diags, keeps.keep(loweringContext, &built.node.Common().Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
			return keepUnionSiblingsAt(loweringContext, keptMap, schema, pointer, reason, why)
		})...)
	}
	return built, diags
}

// keepUnionSiblingsAt stores the raw oneOf/anyOf of schema under unmodeled, the
// Unmodeled of the node at the position. A validation-only union is kept with
// the validation-only keywords and is reported with it; anything else is a
// degraded lowering and says so where why, the caller's complete sentence, says
// why, the report paired with the first set's key.
func keepUnionSiblingsAt(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, pointer jsontext.Pointer, reason ir.UnmodeledReason,
	why string,
) unmodeled.KeptReports {
	kept, reports := keepBranchSets(loweringContext, keptMap, schema, reason, pointer)
	if reason == ir.ReasonValidationOnly || len(kept) == 0 || why == "" {
		return reports
	}
	return append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", kept[0]), loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"%s; union branches kept verbatim under Unmodeled", why))...)
}

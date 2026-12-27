// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// lowerOneOfAnyOf lowers a oneOf/anyOf schema, or the union its position's
// conjunction chooses (readLoweredUnion): one non-null branch X beside null
// branches collapses to nullable X (docs/ir/type-graph.md#type-references),
// else it is a Union of one Variant per live non-null branch. The Union holds
// the value bounds written beside it, as a branch's shared node cannot
// (docs/compilers/openapi.md#constraints).
func lowerOneOfAnyOf(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer,
	placement nodePlacement,
) (builtPosition, ir.TypeRef, []ir.Diagnostic) {
	at := placement.positionOrSchema(schema)
	if leavesNullAlone(loweringContext, at, schema) {
		return lowerNullOnlyUnion(loweringContext, types, schema, pointer, placement.position, placement.positionPointer)
	}
	if unionCollapses(loweringContext, at, schema) {
		inner, innerPointer, _ := nullUnionCollapse(loweringContext, schema, pointer)
		ref, diags := LowerTypeRef(loweringContext, types, depth, inner, innerPointer)
		diags = append(diags, liftedNullFindings(loweringContext, at, schema, pointer)...)
		if placement.position != nil {
			// The position the principal names takes its null, and the
			// findings on it, from its own answer.
			return builtPosition{}, nullAnswerReadingsOf(loweringContext, loweringContext.Statements().Read(schema)).ref(loweringContext, ref.Target), diags
		}
		// The reference holds the position's answer of null, the one
		// branch's among it (branchesNull).
		nullable, nullDiags := schemaNullRef(loweringContext, ref.Target, schema, pointer)
		return builtPosition{}, nullable, append(diags, nullDiags...)
	}
	var buildDiags []ir.Diagnostic
	var pendingKeeps unmodeled.Collector
	conjoined := conjoinedKind(loweringContext, at, schema)
	built := internNode(loweringContext, types, placement.pointer(pointer), func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		typeDef, read, defDiags := buildPlacedUnion(loweringContext, types, depth, schema, pointer, placement, conjoined, common, &pendingKeeps)
		buildDiags = append(buildDiags, defDiags...)
		return typeDef, read
	})
	restated := keywordsBranchesRestate(loweringContext, schema, schema)
	if conjoined != "" {
		restated = append(restated, "type")
	}
	built, unreadDiags := finishUnread(loweringContext, types, schema, pointer, dispatch{restated: restated}, placement.position, placement.positionPointer, built, 0)
	// What the build kept on a principal's node is added as pending keeps after
	// what its readers keep, as the settlement orders them.
	built.pendingKeeps.AddAll(pendingKeeps)
	diags := slices.Concat(buildDiags, unreadDiags)
	ref, nullDiags := schemaNullRef(loweringContext, built.id, schema, pointer)
	if placement.position == nil && !leavesDead(loweringContext, at, schema) {
		// A oneOf and an anyOf sharing no value draw one warning, unless a
		// branch of the one chosen is dead, whose own warning names it.
		diags = append(diags, diagUnionsShareNothing(loweringContext, at, pointer, unionShape(loweringContext, at))...)
	}
	return built, ref, slices.Concat(diags, nullDiags, liftedNullFindings(loweringContext, at, schema, pointer))
}

// buildPlacedUnion builds the node schema's union, written at pointer, lowers
// to where placement places it, conjoined with kind where that names one, and
// returns it with what it read. What it keeps on a principal's node is added to
// pendingKeeps (builtKeeps).
func buildPlacedUnion(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer,
	placement nodePlacement, kind schemaast.JSONSchemaTypeName, common ir.TypeCommon, pendingKeeps *unmodeled.Collector,
) (ir.TypeDef, keySet, []ir.Diagnostic) {
	keeps := builtKeeps{pendingKeeps: pendingKeeps, pointer: pointer, position: placement.position, positionPointer: placement.positionPointer}
	at := placement.positionOrSchema(schema)
	unionSite := unionAtPlacement(loweringContext, schema, pointer, placement.position, placement.positionPointer)
	var diags []ir.Diagnostic
	variantType := func(branch *schemaast.NormalizedSchema, variantPointer jsontext.Pointer) ir.TypeRef {
		ref, refDiags := conjoinedVariant(loweringContext, types, depth, branch, variantPointer, kind, composedRest{schema: at, union: unionSite,
			comp: allOfComposition{pointer: placement.pointer(pointer)}})
		diags = append(diags, refDiags...)
		return ref
	}
	variants, exclusive, variantDiags := buildVariants(loweringContext, unionSite, &common, variantType, keeps)
	if kind != "" && unionSite.discriminator == nil && len(variants) == 1 {
		// One live branch conjoined with the rest's kind is the choice the
		// union leaves, so the position is that branch's node; the Scalar's
		// Base, as the reference to the position, holds what it admits of null.
		scalar := &ir.Scalar{TypeCommon: common, Base: new(scalarBase(loweringContext, at, variants[0].Type.Target))}
		cons, read, keptDiags := keepBesidePlacedUnion(loweringContext, schema, unionSite, &scalar.Unmodeled, keeps, placement.homes)
		scalar.Constraints = cons
		return scalar, read, slices.Concat(diags, variantDiags, keptDiags)
	}
	union, unionDiags := unionOfVariants(loweringContext, types, unionSite, common, variants, exclusive, keeps)
	cons, read, keptDiags := keepBesidePlacedUnion(loweringContext, schema, unionSite, &union.Unmodeled, keeps, placement.homes)
	union.Constraints = cons
	deferUnionBoundsCheck(loweringContext, types, union, placement.pointer(pointer))
	if union.Discriminator != nil {
		read |= keyBit("discriminator")
	}
	return union, read, slices.Concat(diags, variantDiags, unionDiags, keptDiags)
}

// keepBesidePlacedUnion keeps on unmodeled, where keeps says, what the node
// schema's union lowered to holds no field for, and returns the value bounds
// written beside the union that the node holds, with what it read.
func keepBesidePlacedUnion(loweringContext schemactx.Context, schema *schemaast.Schema, unionSite loweredUnionSite, keptMap *ir.Unmodeled, keeps builtKeeps, homes boundHomes,
) (*ir.Constraints, keySet, []ir.Diagnostic) {
	position, positionPointer, pointer := keeps.position, keeps.positionPointer, keeps.pointer
	posSchema := schema
	if position != nil {
		posSchema = position
	}
	diags := keeps.keep(loweringContext, keptMap, func(target *ir.Unmodeled) unmodeled.KeptReports {
		return keepPlacedUnionDeadBranches(loweringContext, target, posSchema, unionSite, placedPointer(positionPointer, unionSite.pointer), position != nil)
	})
	if position == nil {
		diags = append(diags, keeps.keep(loweringContext, keptMap, func(target *ir.Unmodeled) unmodeled.KeptReports {
			return keepEntryUnions(loweringContext, target, schema, pointer)
		})...)
	}
	var cons *ir.Constraints
	var read keySet
	diags = append(diags, keeps.keep(loweringContext, keptMap, func(target *ir.Unmodeled) unmodeled.KeptReports {
		var reports unmodeled.KeptReports
		cons, read, reports = placedUnionBounds(loweringContext, target, schema, pointer, position, positionPointer, homes)
		return reports
	})...)
	return cons, read, diags
}

// placedUnionBounds keeps on unmodeled the bounds written beside schema's
// union, written at pointer, that no field of its node holds, and returns the
// value bounds the node holds, what it read and each kept bound's reports.
func placedUnionBounds(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, pointer jsontext.Pointer,
	position *schemaast.Schema, positionPointer jsontext.Pointer, homes boundHomes,
) (*ir.Constraints, keySet, unmodeled.KeptReports) {
	posSchema := schema
	if position != nil {
		posSchema = position
	}
	if rest, conjoined := conjoinedOneRefRest(loweringContext, posSchema); conjoined {
		return oneRefRestBounds(loweringContext, keptMap, schema, posSchema, placedPointer(positionPointer, pointer), rest)
	}
	flattenedEntries := placedFlattenedEntries(loweringContext, schema, pointer, position, positionPointer)
	cons, kept, reports := boundsKept(loweringContext, *keptMap, schema, flattenedEntries, pointer, homes.value)
	text, textReports := heldTextKept(loweringContext, schema, flattenedEntries, pointer, homes.heldText, homes.root)
	*keptMap = unmodeled.MergeUnmodeled(unmodeled.MergeUnmodeled(*keptMap, kept), text)
	reports = append(reports, textReports...)
	if refinementRead, refined := refinementOf(loweringContext, schema, pointer); refined && position == nil && refinementRead.principal != nil {
		// An inline principal beside the union, a rest, keeps where it is
		// written what the Union holds none of, as no entry keeping adds it.
		principal := refinementRead.principal
		written := writtenKept(principal.schema.Schema, homes.heldText)
		reports = append(reports, textBoundsKept(loweringContext, keptMap, principal.schema.Schema, written, principal.pointer, homes.root)...)
	}
	return cons, nodeBoundsRead(schema, homes.value, *keptMap), reports
}

// keepEntryUnions keeps on unmodeled, that of the node schema, written at
// pointer, lowered its own union to, each union an inline entry of its allOf
// writes, passed over, as the union reading keeps it (keptUnionReason): what
// a refinement keeps of its entries no refinement of schema keeps here.
func keepEntryUnions(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, pointer jsontext.Pointer) unmodeled.KeptReports {
	var reports unmodeled.KeptReports
	for _, passed := range readConjunction(loweringContext, schema).passed() {
		if passed.holder == schema {
			continue
		}
		at, key := pointer+passed.rel, string(passed.keyword)
		if keptUnionReason(loweringContext, schema, passed) == ir.ReasonValidationOnly {
			reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", key), keepValidationOnlyKeyword(loweringContext, keptMap, passed.holder, key, at)...)...)
			continue
		}
		kept, diags := keepSchemaKeyword(loweringContext, keptMap, passed.holder, key, ir.ReasonDegradedLowering, at)
		if kept {
			diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, at,
				"%s written on this inline entry conjoins with the union beside the allOf, and one Union carries one branch set; "+
					"kept verbatim under Unmodeled", passed.keyword))
		}
		reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", key), diags...)...)
	}
	return reports
}

// leavesNullAlone reports whether the union schema writes leaves position null
// alone.
func leavesNullAlone(loweringContext schemactx.Context, position, schema *schemaast.Schema) bool {
	if allNullUnion(loweringContext, position, schema) {
		return true
	}
	_, leavesNull := readLoweredUnion(loweringContext, position).besideRest.(unionLeavesNullAlone)
	return loweredUnionWrittenBy(loweringContext, position, schema) && leavesNull
}

// leavesDead reports whether schema writes the union position's conjunction
// chooses and some branch of it is dead (readLoweredUnion): its null is then no
// branch to lift onto a reference.
func leavesDead(loweringContext schemactx.Context, position, schema *schemaast.Schema) bool {
	return loweredUnionWrittenBy(loweringContext, position, schema) && slices.Contains(readLoweredUnion(loweringContext, position).dead, true)
}

// conjoinedKind returns the rest's one kind the live branches of the union
// schema writes are conjoined with (unionConjoined), and "" for none.
func conjoinedKind(loweringContext schemactx.Context, position, schema *schemaast.Schema) schemaast.JSONSchemaTypeName {
	if !loweredUnionWrittenBy(loweringContext, position, schema) {
		return ""
	}
	return unionConjoinedKind(readLoweredUnion(loweringContext, position).besideRest)
}

// conjoinedVariant is the type the variant over branch, a live branch written
// at variantPointer, takes: where branch admits more than kind, branch
// conjoined with kind, a shared primitive where branch writes nothing else,
// else a Scalar minted at the branch's key (composedVariantKey) keeping what
// branch written with kind would keep.
func conjoinedVariant(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, branch *schemaast.NormalizedSchema, variantPointer jsontext.Pointer,
	kind schemaast.JSONSchemaTypeName, composed composedRest,
) (ir.TypeRef, []ir.Diagnostic) {
	if kind == "" || !stated(branch.Schema) {
		return LowerTypeRef(loweringContext, types, depth, branch, variantPointer)
	}
	if rest, isRef := oneRefRestOf(loweringContext, composed.schema); isRef {
		return refConjoinedVariant(loweringContext, types, depth, branch, variantPointer, composed, rest)
	}
	if branch.Ref != nil {
		return LowerTypeRef(loweringContext, types, depth, branch, variantPointer)
	}
	if kinds, _ := lowersTo(loweringContext, branch); kinds&^kindNull&^kindsOfTypeName(kind) == 0 {
		return LowerTypeRef(loweringContext, types, depth, branch, variantPointer)
	}
	shape := scalarShapeOf(branch.Schema, kind, writtenFormat(branch.Schema))
	root := shapeBoundRoot(branch.Schema, kind, shape)
	takes := root.heldTakes(kindsOfTypeName(kind))
	if shape.shared && len(unreadKeys(branch.Schema, scalarTypeRead(branch.Schema)|shape.read|readElsewhere(branch.Schema))) == 0 &&
		!declaresPositionScoped(loweringContext, branch.Schema, variantPointer) {
		return types.PrimitiveRef(shape.base), nil
	}
	key := composedVariantKey(composed, variantPointer)
	id := loweringContext.IDs().ComposedType(key)
	common := commonFor(loweringContext, id, variantPointer)
	common.Provenance = loweringContext.Place().At(key, variantPointer)
	encoding, diags := scalarEncoding(loweringContext, types, depth, contentConjuncts(branch.Schema, variantPointer, nil), shape.format, false, &common, builtKeeps{})
	if shape.wire != nil {
		wireRef := types.PrimitiveRef(*shape.wire)
		encoding.WireType = &wireRef
	}
	if *encoding == (ir.Encoding{}) {
		encoding = nil
	}
	baseRef := types.PrimitiveRef(shape.base)
	scalar := &ir.Scalar{TypeCommon: common, Base: &baseRef, Encoding: encoding}
	diags = append(diags, keepTextBounds(loweringContext, &scalar.Unmodeled, branch.Schema, writtenKept(branch.Schema, root.ownKept()), variantPointer, root)...)
	cons, consDiags := ConstraintsOf(loweringContext, &scalar.Unmodeled, branch.Schema, nil, variantPointer, takes)
	scalar.Constraints = cons
	diags = append(diags, consDiags...)
	read := scalarTypeRead(branch.Schema) | shape.read | readElsewhere(branch.Schema) | nodeBoundsRead(branch.Schema, takes, scalar.Unmodeled)
	return ir.TypeRef{Target: id}, append(diags, registerConjoined(loweringContext, types, scalar, branch, variantPointer, unreadKeys(branch.Schema, read))...)
}

// registerConjoined keeps on scalar, the node the branch written at
// variantPointer names as a variant, what branch writes unread, and what
// branch declares, as the branch's own node would hold it, and registers it.
func registerConjoined(loweringContext schemactx.Context, types *compilerkit.TypeInterner, scalar *ir.Scalar, branch *schemaast.NormalizedSchema, variantPointer jsontext.Pointer,
	unread []string,
) []ir.Diagnostic {
	diags := recordUnread(loweringContext, &scalar.Unmodeled, branch.Schema, unread, positionShape(scalar, branch.Schema), variantPointer)
	built := builtPosition{node: scalar, id: scalar.ID}
	diags = append(diags, declarationOn(loweringContext, branch.Schema, ir.TypeRef{Target: scalar.ID}, variantPointer, annotation.OwnerTypeNode, &built)...)
	diags = append(diags, settleNode(loweringContext, branch.Schema, ir.TypeRef{Target: scalar.ID}, variantPointer, &built)...)
	types.Register(scalar.ID, scalar)
	return diags
}

// keepPlacedUnionDeadBranches keeps on unmodeled, the Union's, what the dead
// branches of unionSite leave: beside a rest holding an object each under its
// own key, else the whole union.
func keepPlacedUnionDeadBranches(loweringContext schemactx.Context, keptMap *ir.Unmodeled, position *schemaast.Schema, unionSite loweredUnionSite, positionPointer jsontext.Pointer, isAllOfEntry bool) unmodeled.KeptReports {
	if unionSite.dead == nil {
		return nil
	}
	if readLoweredUnion(loweringContext, position).restKinds&kindObject != 0 {
		// The report names an entry's union by the entry it is written on.
		admitsOnlyNull := deadAdmitNullAlone(loweringContext, unionSite.schema, unionSite.holder, unionSite.pointer, unionSite.dead)
		return keepDeadBranches(loweringContext, keptMap, position, unionSite.holder, unionSite.pointer, isAllOfEntry, admitsOnlyNull, unionSite.dead, unionSite.deadRoutes, positionPointer)
	}
	key := string(unionSite.loweredKeyword(loweringContext))
	_, diags := keepSchemaKeyword(loweringContext, keptMap, unionSite.holder, key, ir.ReasonDegradedLowering, unionSite.pointer)
	return append(unmodeled.ReportsOf(unmodeled.EntryKey("", key), diags...),
		unmodeled.ReportsOf("", diagDeadAtUnion(loweringContext, position, positionPointer, false)...)...)
}

// deadAdmitNullAlone reports whether every dead branch of holder at pointer
// admits null and nothing else, which the rest of schema keeps out.
func deadAdmitNullAlone(loweringContext schemactx.Context, schema, holder *schemaast.Schema, pointer jsontext.Pointer, dead []bool) bool {
	return !slices.ContainsFunc(deadOf(loweringContext, schema, holder, pointer, dead), func(deadAt deadBranchAt) bool {
		kinds, _ := lowersTo(loweringContext, deadAt.schemaStatement)
		return kinds&^kindNull != 0
	})
}

// unionAtPlacement is the union schema writes, at pointer, as position at
// positionPointer lowers it, with the discriminator beside it and the branches
// its conjunction leaves dead; else schema's own, as written alone.
func unionAtPlacement(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, position *schemaast.Schema, positionPointer jsontext.Pointer) loweredUnionSite {
	if position == nil {
		position = schema
	}
	at := placedPointer(positionPointer, pointer)
	loweredUnion, ok := readConjunction(loweringContext, position).loweredUnion()
	if !ok || loweredUnion.holder != schema {
		out := besideUnion(schema, pointer)
		out.schema = position
		return out
	}
	out := conjunctionUnionAt(loweringContext, position, at, loweredUnion)
	out.pointer = pointer
	if dead := readLoweredUnion(loweringContext, position).dead; slices.Contains(dead, true) {
		out.dead = dead
	}
	return out
}

// nullUnionCollapse detects a oneOf/anyOf with exactly one non-null branch
// beside null branches (nullBranch), and returns that branch's schema and
// pointer, so it lowers as nullable X, not a union node
// (docs/ir/type-graph.md#type-references).
//
// A schema declaring both combinators collapses neither: the co-declared anyOf
// conjoins, so the position is not nullable X. The Union keeps the unused
// combinator (keepUnusedCombinatorReports), which X's shared node cannot.
func nullUnionCollapse(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) (*schemaast.NormalizedSchema, jsontext.Pointer, bool) {
	if choice := schema.ChoiceKeywords(); len(choice.OneOf) > 0 && len(choice.AnyOf) > 0 {
		return nil, "", false
	}
	key := loweredKeyword(loweringContext, schema, schema)
	variants := key.branchesOf(schema)
	var nonNull *schemaast.NormalizedSchema
	nonNullIdx, nonNullCount, nullCount := -1, 0, 0
	for i, subschema := range variants {
		schemaStatement := loweringContext.Statements().Subschema(subschema)
		if nullBranch(loweringContext, schemaStatement) {
			nullCount++
			continue
		}
		nonNull, nonNullIdx = schemaStatement, i
		nonNullCount++
	}
	if nullCount == 0 || nonNullCount != 1 {
		return nil, "", false
	}
	return nonNull, jsonpointer.Append(pointer, string(key), strconv.Itoa(nonNullIdx)), true
}

// passesOverAnother reports whether the conjunction of position, choosing the
// union holder writes, passes over a union another schema writes, which
// conjoins with the chosen one as a co-declared anyOf does, so it collapses no
// more than one schema writing both
// (docs/compilers/openapi.md#union-beside-structure).
func passesOverAnother(loweringContext schemactx.Context, position, holder *schemaast.Schema) bool {
	return slices.ContainsFunc(readConjunction(loweringContext, position).passed(), func(union conjunctionUnion) bool {
		return union.holder != holder
	})
}

// entryUnionPassesOverAnother reports whether schema refines to the inline
// entry writing the union its conjunction chooses (unionPrincipal), passing
// over another that schema or another entry writes.
func entryUnionPassesOverAnother(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	holder := unionPrincipal(loweringContext, schema)
	return holder != nil && slices.ContainsFunc(readConjunction(loweringContext, schema).passed(), func(union conjunctionUnion) bool {
		return union.holder != holder
	})
}

// allNullUnion reports whether every branch of the oneOf/anyOf combinator
// schema lowers at position (loweredKeyword) is a null branch (nullBranch).
// nullUnionCollapse has no non-null branch to collapse a set like this onto, so
// without this check lowerOneOfAnyOf's buildUnion fallback strips every branch
// as a null marker and interns a Union with none left — the empty value space
// irverify's ir/union-no-variants rejects (GitHub #416). The branch set still
// admits exactly one value, the one a schema of null alone at this position
// admits, so lowerOneOfAnyOf lowers it the same way instead.
func allNullUnion(loweringContext schemactx.Context, position, schema *schemaast.Schema) bool {
	variants := loweredKeyword(loweringContext, position, schema).branchesOf(schema)
	return len(variants) > 0 && !slices.ContainsFunc(variants, func(subschema schemaast.Subschema) bool {
		return !nullBranch(loweringContext, loweringContext.Statements().Subschema(subschema))
	})
}

// lowerNullOnlyUnion lowers a oneOf/anyOf every one of whose branches admits
// null alone (allNullUnion). One such branch or several admit what a schema of
// null alone at this position admits, so the position lowers as one does
// (lowerNullAlone), and a rest's lowering keeps unread what the node cannot
// hold. The combinator that produced it, and the other one too when both are
// declared, carries no shape the node's fields could hold, so it is kept
// verbatim under Unmodeled instead of dropped
// (docs/compilers/openapi.md#union-null-only). The node is placed where
// placement says.
func lowerNullOnlyUnion(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, pointer jsontext.Pointer,
	position *schemaast.Schema, positionPointer jsontext.Pointer,
) (builtPosition, ir.TypeRef, []ir.Diagnostic) {
	posSchema := schema
	if position != nil {
		posSchema = position
	}
	at := placedPointer(positionPointer, pointer)
	site := placedValueSet(schema, pointer, position, positionPointer)
	built := lowerNullAlone(loweringContext, types, schema, at, site.enumType(loweringContext, admitsEvery, ir.PrimitiveAny))
	read := built.read
	built, diags := finishUnread(loweringContext, types, schema, pointer, dispatch{}, position, positionPointer, built, 0)
	var branchDiags []ir.Diagnostic
	if built.node != nil {
		keeps := builtKeeps{pendingKeeps: &built.pendingKeeps, pointer: pointer, position: position, positionPointer: positionPointer}
		branchDiags = keeps.keep(loweringContext, &built.node.Common().Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
			return keepNullOnlyUnion(loweringContext, keptMap, posSchema, schema, pointer)
		})
		branchDiags = append(branchDiags, diagWidenedDead(loweringContext, posSchema, at)...)
		if position == nil {
			branchDiags = append(branchDiags, keepEntriesUnread(loweringContext, built.node, schema, pointer, read)...)
			branchDiags = append(branchDiags, keeps.keep(loweringContext, &built.node.Common().Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
				return keepEntryUnions(loweringContext, keptMap, schema, pointer)
			})...)
		}
	}
	if !unionWidened(readLoweredUnion(loweringContext, posSchema).besideRest) {
		// A union leaving null alone names its dead branches, as every union
		// keeping one does; where the policy widens the conjunction,
		// diagWidenedDead names them.
		branchDiags = append(branchDiags, diagDeadAtUnion(loweringContext, posSchema, at, false)...)
	}
	ref, nullDiags := schemaNullRef(loweringContext, built.id, schema, pointer)
	return built, ref, slices.Concat(diags, branchDiags, nullDiags, liftedNullFindings(loweringContext, posSchema, schema, pointer))
}

// keepEntriesUnread keeps on typeDef, the null-alone node of schema written at
// pointer, what each inline entry of its allOf writes that typeDef reads none
// of and each $ref entry.
func keepEntriesUnread(loweringContext schemactx.Context, typeDef ir.TypeDef, schema *schemaast.Schema, pointer jsontext.Pointer, read keySet,
) []ir.Diagnostic {
	composition := allOfEntries(loweringContext, schema, pointer)
	diags, refs := keepInlineEntriesUnread(loweringContext, typeDef, schema, composition, read)
	if len(refs) == 0 {
		return diags
	}
	_, refDiags := keepRefConjuncts(loweringContext, &typeDef.Common().Unmodeled, refs, pointer)
	return append(diags, refDiags...)
}

// keepInlineEntriesUnread keeps on typeDef what each inline entry of
// composition writes that typeDef reads none of, and returns any $ref entries
// in composition. A keyword written alike across conjuncts is kept once under
// its bare key; when two conjuncts disagree on a keyword's value, each
// colliding entry is kept whole under its entry key so neither overwrites the
// other.
func keepInlineEntriesUnread(loweringContext schemactx.Context, typeDef ir.TypeDef, schema *schemaast.Schema, composition allOfComposition, read keySet,
) ([]ir.Diagnostic, []keptRefEntry) {
	keptMap := &typeDef.Common().Unmodeled
	unreadByEntry, collides, refs := collectEntryUnread(composition.entries, *keptMap, read)
	var diags []ir.Diagnostic
	emitted := map[string]bool{}
	shape := positionShape(typeDef, schema)
	for i, entry := range composition.entries {
		unread := unreadByEntry[i]
		if len(unread) == 0 {
			continue
		}
		if slices.ContainsFunc(unread, func(key string) bool { return collides[key] }) {
			diags = append(diags, keepCollidingEntryWhole(loweringContext, keptMap, composition.pointer, entry, shape)...)
			continue
		}
		var fresh []string
		for _, key := range unread {
			if _, already := (*keptMap)[unmodeled.EntryKey("", key)]; already || emitted[key] {
				continue
			}
			emitted[key] = true
			fresh = append(fresh, key)
		}
		if len(fresh) > 0 {
			diags = append(diags, recordUnread(loweringContext, keptMap, entry.schema.Schema, fresh, shape, entry.pointer)...)
		}
	}
	return diags, refs
}

// collectEntryUnread collects each inline entry's unread keywords, identifies
// keywords whose rendered values disagree across conjuncts (including any
// already kept on unmodeled), and gathers $ref entries to keep.
func collectEntryUnread(entries []allOfEntry, keptMap ir.Unmodeled, read keySet) ([][]string, map[string]bool, []keptRefEntry) {
	unreadByEntry := make([][]string, len(entries))
	seenVal := map[string]ir.RawValue{}
	collides := map[string]bool{}
	for _, key := range readDomain {
		if existing, ok := keptMap[unmodeled.EntryKey("", key)]; ok {
			seenVal[key] = existing.Value
		}
	}
	var refs []keptRefEntry
	for i, entry := range entries {
		if entry.schema.Ref != nil {
			refs = append(refs, keptRefEntry{entry: entry})
			continue
		}
		if !stated(entry.schema.Schema) {
			continue
		}
		unread := unreadKeys(entry.schema.Schema, read|readElsewhere(entry.schema.Schema))
		unreadByEntry[i] = unread
		recordUnreadValues(entry.schema.Schema, unread, seenVal, collides)
	}
	return unreadByEntry, collides, refs
}

// recordUnreadValues renders each keyword in unread on entrySchema and marks
// collides[key] when its canonical JSON differs from an earlier conjunct's.
func recordUnreadValues(entrySchema *schemaast.Schema, unread []string, seenVal map[string]ir.RawValue, collides map[string]bool) {
	for _, key := range unread {
		raw, _, err := unmodeled.RenderKeywordDroppingExtensions(key, keyNode(entrySchema, key))
		if err != nil {
			continue
		}
		if prev, exists := seenVal[key]; exists {
			if string(prev) != string(raw) {
				collides[key] = true
			}
		} else {
			seenVal[key] = raw
		}
	}
}

// keepCollidingEntryWhole keeps entry whole under its entry key on unmodeled,
// emitting one degraded-construct info.
func keepCollidingEntryWhole(loweringContext schemactx.Context, keptMap *ir.Unmodeled, pointer jsontext.Pointer, entry allOfEntry, shape string) []ir.Diagnostic {
	entryKey := allOfEntryKey(pointer, entry.pointer)
	kept, diags := keepNode(loweringContext, keptMap, entryKey, entry.schema.Node, ir.ReasonDegradedLowering, entry.pointer)
	if kept {
		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, entry.pointer,
			"this allOf entry has no home on %s; kept verbatim under Unmodeled", shape))
	}
	return diags
}

// keepNullOnlyUnion keeps schema's oneOf/anyOf verbatim on unmodeled, for the
// node lowerNullOnlyUnion built, which holds no branch set of its own, and
// reports why as position's union reading says.
func keepNullOnlyUnion(loweringContext schemactx.Context, keptMap *ir.Unmodeled, position, schema *schemaast.Schema, pointer jsontext.Pointer,
) unmodeled.KeptReports {
	kept, reports := keepBranchSets(loweringContext, keptMap, schema, ir.ReasonDegradedLowering, pointer)
	if len(kept) == 0 {
		return reports
	}
	// Both keywords land here when both are declared: buildUnion, and its
	// keepUnusedCombinatorReports, are never reached from this arm, so this is the
	// only place either combinator gets a home.
	why := "every branch admits only the null value"
	reading := readLoweredUnion(loweringContext, position)
	_, lifted := reading.liftedBranch()
	switch {
	case lifted:
		why = "no branch shares a value with the rest of this schema, but the nullable-inference policy reads its null " +
			"branch as admitting null over the whole position"
	case unionWidened(reading.besideRest):
		why = "no branch shares a value with the rest of this schema, but the nullable-inference policy reads its " +
			"nullable: true as admitting null over the whole position"
	case slices.Contains(reading.dead, true):
		why = "no branch shares a value with the rest of this schema but null"
	}
	return append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", kept[0]), loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"%s, so this position lowered as an enum with no member behind a nullable reference; %s kept verbatim under Unmodeled",
		why, diag.Series(kept)))...)
}

// keepBranchSets stores schema's declared oneOf/anyOf verbatim under
// unmodeled, in keyword order, reporting one it cannot convert, each report
// paired with its keyword's key.
// ir.ReasonValidationOnly routes each through the validation-only
// keyword-family reporting (unmodeled.KeepValidationOnlyKeyword) and
// returns no keywords. Every other reason keeps each plainly
// (unmodeled.KeepSchemaKeyword) and returns the keywords kept, so a caller
// with a message of its own knows what to name.
//
// keepUnionSiblingsAt and keepNullOnlyUnion share this loop: they keep
// the same keywords because the node they attach to has no branch set of its
// own, and differ only in the sentence that explains why.
func keepBranchSets(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, reason ir.UnmodeledReason, pointer jsontext.Pointer,
) ([]string, unmodeled.KeptReports) {
	var reports unmodeled.KeptReports
	var kept []string
	for _, union := range unionKeywords {
		keyword := string(union)
		if reason == ir.ReasonValidationOnly {
			reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", keyword), keepValidationOnlyUnion(loweringContext, keptMap, schema, keyword, pointer)...)...)
			continue
		}
		ok, keptDiags := keepSchemaKeyword(loweringContext, keptMap, schema, keyword, reason, pointer)
		reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", keyword), keptDiags...)...)
		if ok {
			kept = append(kept, keyword)
		}
	}
	return kept, reports
}

// anyOfChosenKey keys what anyOfChosen read of a holder at a position.
type anyOfChosenKey struct {
	position, holder *schemaast.Schema
}

// anyOfChosen reports whether holder, writing a oneOf and an anyOf, chooses its
// anyOf at position, as position's conjunction chooses. Every reader of the
// union asks, so it is read once a run.
func anyOfChosen(loweringContext schemactx.Context, position, holder *schemaast.Schema) bool {
	return schemactx.Memoize(loweringContext, anyOfChosenKey{position, holder}, func() bool {
		if loweredUnion, ok := readConjunction(loweringContext, position).loweredUnion(); ok && loweredUnion.holder == holder {
			return loweredUnion.keyword == anyOfKeyword
		}
		unions := unionsOf(holder, "")
		at, lowersUnion := chooseLoweredUnion(loweringContext, position, unions)
		return lowersUnion && unions[at].keyword == anyOfKeyword
	})
}

// passedOver returns the keyword of the union holder passes over at position,
// a conjunct of the rest of that position (loweredKeyword), and false where
// holder writes one union.
func passedOver(loweringContext schemactx.Context, position, holder *schemaast.Schema) (unionKeyword, bool) {
	choice := holder.ChoiceKeywords()
	if len(choice.OneOf) == 0 || len(choice.AnyOf) == 0 {
		return "", false
	}
	return loweredKeyword(loweringContext, position, holder).other(), true
}

// loweredKeyword is loweredKeyword for u's holder at its position.
func (u loweredUnionSite) loweredKeyword(loweringContext schemactx.Context) unionKeyword {
	return loweredKeyword(loweringContext, u.schema, u.holder)
}

// branches returns the branches of the union u's holder lowers at its
// position (loweredKeyword).
func (u loweredUnionSite) branches(loweringContext schemactx.Context) []schemaast.Subschema {
	return u.loweredKeyword(loweringContext).branchesOf(u.holder)
}

// restKeepsNull returns whether what schema writes outside holder's union keeps
// null out (restNull), read on first asking: most unions hold no variant
// admitting null.
func restKeepsNull(loweringContext schemactx.Context, schema, holder *schemaast.Schema) func() bool {
	var read, forbids bool
	return func() bool {
		if !read {
			read, forbids = true, restNull(loweringContext, schema, holder).forbids(loweringContext)
		}
		return forbids
	}
}

// keepUnusedCombinatorReports keeps the branch set loweredKeyword passed over in
// holder verbatim on the Union the position lowers to, and reports it. A holder
// declaring only one combinator passes over nothing and is left alone.
//
// A schema writing both conjoins them, but one ir.Union carries one branch set,
// so the other stays recoverable beside the chosen one
// (docs/compilers/openapi.md#competing-keywords), as validation logic where
// its branches declare no shape against the schema at the position, an entry
// holding both as much as one written beside the allOf, and beside a rest the
// union distributes across as anywhere: the Union keeps it once.
func keepUnusedCombinatorReports(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema, holder *schemaast.Schema, pointer jsontext.Pointer, chosen unionKeyword) unmodeled.KeptReports {
	choice := holder.ChoiceKeywords()
	if len(choice.OneOf) == 0 || len(choice.AnyOf) == 0 {
		return nil
	}
	unused := chosen.other()
	return unmodeled.ReportsOf(unmodeled.EntryKey("", string(unused)), keepUnusedCombinator(loweringContext, keptMap, schema, holder, pointer, chosen, unused)...)
}

// keepUnusedCombinator is keepUnusedCombinatorReports's keeping of unused, the
// combinator holder writes at pointer beside chosen, its lowered one.
func keepUnusedCombinator(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema, holder *schemaast.Schema, pointer jsontext.Pointer, chosen, unused unionKeyword) []ir.Diagnostic {
	if !setsDeclareShape(loweringContext, schema, unused.branchesOf(holder)) {
		// Branches narrowing only what the position declares are validation
		// logic, as the same union on an entry of its own is (keptUnionReason).
		return keepValidationOnlyKeyword(loweringContext, keptMap, holder, string(unused), pointer)
	}
	kept, diags := keepSchemaKeyword(loweringContext, keptMap, holder, string(unused), ir.ReasonDegradedLowering, pointer)
	if !kept {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"oneOf and anyOf are both declared here and conjoin, and one Union carries one "+
			"branch set; this position lowered as its %s, with %s kept verbatim under Unmodeled",
		chosen, unused))
}

// variantTypeFunc lowers one union branch to the type its variant refers to. It
// is a parameter so the distributed lowering can conjoin the sibling composition
// into each branch while sharing every other rule about union shape — null-branch
// stripping, variant hints, exclusivity, pointer derivation.
type variantTypeFunc func(branch *schemaast.NormalizedSchema, variantPointer jsontext.Pointer) ir.TypeRef

// buildUnion assembles the Union node for the union unionSite, attaching the
// discriminator beside it, where one does, with the routes it implies
// (spellImplicitRoutes). common is already built by the caller (internNode), so
// buildUnion needs no hint of its own to build one, and it places the union.
//
// The variants are lowered before the discriminator, so its mapping routes to
// them (indexBranches). A union the discriminator routes is WireTagged, an
// anyOf as much as a oneOf: the tag property's value names its variant
// (docs/ir/unions.md).
func buildUnion(loweringContext schemactx.Context, types *compilerkit.TypeInterner, unionSite loweredUnionSite, common ir.TypeCommon, variantType variantTypeFunc,
) (*ir.Union, []ir.Diagnostic) {
	variants, exclusive, diags := buildVariants(loweringContext, unionSite, &common, variantType, builtKeeps{})
	node, nodeDiags := unionOfVariants(loweringContext, types, unionSite, common, variants, exclusive, builtKeeps{})
	return node, append(diags, nodeDiags...)
}

// unionOfVariants is the Union of variants, the union unionSite's, exclusive
// where it says, with the discriminator beside it (buildUnion), keeping
// where keeps says what of the discriminator reaches no field.
func unionOfVariants(loweringContext schemactx.Context, types *compilerkit.TypeInterner, unionSite loweredUnionSite, common ir.TypeCommon, variants []ir.Variant, exclusive bool,
	keeps builtKeeps,
) (*ir.Union, []ir.Diagnostic) {
	node := &ir.Union{
		TypeCommon: common,
		Variants:   variants,
		Exclusive:  exclusive,
		Closed:     true,
	}
	var branchIndex *branchIndex
	if unionSite.discriminator != nil {
		branchIndex = indexBranches(loweringContext, unionSite, variants)
	}
	disc, diags := lowerDiscriminator(loweringContext, types, unionSite.discriminator, unionSite.discriminatorPointer, nil, branchIndex)
	node.Discriminator = disc
	node.WireTagged = disc != nil
	diags = append(diags, keeps.keep(loweringContext, &node.Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
		return keepEntryDiscriminatorKeys(loweringContext, keptMap, node.Provenance.Pointer, unionSite)
	})...)
	diags = append(diags, keeps.keep(loweringContext, &node.Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
		return keepDeadRoutes(loweringContext, keptMap, node, unionSite.deadRoutes, unionSite.discriminatorPointer)
	})...)
	diags = append(diags, spellImplicitRoutes(loweringContext, unionSite, node, common.Provenance.Pointer)...)
	deferUnionTags(loweringContext, types, unionSite, node, common.Provenance.Pointer)
	return node, diags
}

// buildVariants lowers the variants of the union unionSite, each by
// variantType, keeping on common, where keeps says, what the union says beside
// them. It returns the variants and whether they exclude each other.
func buildVariants(loweringContext schemactx.Context, unionSite loweredUnionSite, common *ir.TypeCommon, variantType variantTypeFunc, keeps builtKeeps,
) ([]ir.Variant, bool, []ir.Diagnostic) {
	key := unionSite.loweredKeyword(loweringContext)
	branches := key.branchesOf(unionSite.holder)
	diags := keeps.keep(loweringContext, &common.Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
		return keepUnusedCombinatorReports(loweringContext, keptMap, unionSite.schema, unionSite.holder, unionSite.pointer, key)
	})
	diags = append(diags, keeps.keep(loweringContext, &common.Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
		return recordNullBranches(loweringContext, keptMap, liveNullBranchKeeps(loweringContext, unionSite.schema, unionSite.holder, unionSite.pointer, unionSite.dead))
	})...)
	variants := make([]ir.Variant, 0, len(branches))
	keepsNull := restKeepsNull(loweringContext, unionSite.schema, unionSite.holder)
	for i, branch := range branches {
		schemaStatement := loweringContext.Statements().Subschema(branch)
		if !unionSite.variantBranch(loweringContext, i, schemaStatement) {
			continue // a null branch lifts to the enclosing ref's Nullable bit; a dead one is kept
		}
		variantPointer := jsonpointer.Append(unionSite.pointer, string(key), strconv.Itoa(i))
		typeRef := variantType(schemaStatement, variantPointer)
		if typeRef.Nullable && keepsNull() {
			// A null is shared only where every conjunct may admit it, so a
			// rest keeping it out leaves the variant none, its other values
			// living (docs/compilers/openapi.md#union-null-variant).
			typeRef.Nullable, typeRef.Inferred = false, ""
		}
		variants = append(variants, ir.Variant{
			Name: compilerkit.NamingHint(variantHint(loweringContext, schemaStatement, variantPointer)),
			Type: typeRef,
		})
	}
	return variants, key.Exclusive(), diags
}

// liveNullBranchKeeps is nullBranchKeeps for the union holder writes at pointer
// for schema, but for a null branch dead marks dead, no null of the union,
// which its dead branches' keeping holds (keepPlacedUnionDeadBranches).
func liveNullBranchKeeps(loweringContext schemactx.Context, schema, holder *schemaast.Schema, pointer jsontext.Pointer, dead []bool) []keptNullBranch {
	kept := nullBranchKeeps(loweringContext, schema, holder, pointer)
	if dead == nil {
		return kept
	}
	key := loweredKeyword(loweringContext, schema, holder)
	branches := key.branchesOf(holder)
	return slices.DeleteFunc(kept, func(branch keptNullBranch) bool {
		index := slices.IndexFunc(branches, func(candidate schemaast.Subschema) bool {
			return jsonpointer.Append(pointer, string(key), strconv.Itoa(candidate.Index)) == branch.at
		})
		return index >= 0 && dead[index]
	})
}

// keepEntryDiscriminatorKeys keeps on unmodeled, the Union of unionSite at
// pointer, what the discriminator unionSite's allOf entry writes says that
// reaches no field: its extensions and the keys OpenAPI defines for no
// Discriminator Object, each report paired with its key. A schema's own are
// read onto its position's node (annotation.Read), and an entry has no node, so
// they ride on the node holding the discriminator, scoped by their path from it
// where they lie beneath it (annotation.SchemaExtensions). An entry the
// position lowers from is read onto its node as a schema's own is, so none is
// kept here.
func keepEntryDiscriminatorKeys(loweringContext schemactx.Context, keptMap *ir.Unmodeled, pointer jsontext.Pointer, unionSite loweredUnionSite) unmodeled.KeptReports {
	if !unionSite.holderIsAllOfEntry || unionSite.discriminator == nil || unionSite.discriminatorPointer != unionSite.pointer ||
		unionLoweredAlone(loweringContext, unionSite.schema, unionSite.holder) {
		return nil
	}
	owner, scope := discriminatorScope(unionSite.discriminatorPointer, pointer)
	// unionSite.discriminator is the holder's, as discriminatorPointer is
	// unionSite.pointer.
	kept, diags := annotation.SchemaExtensions(unionSite.discriminator.Extensions, loweringContext.Place(), owner, scope)
	reports := unmodeled.ReportsOf("", diags...)
	reports = append(reports, unmodeled.UnknownKeysNamed(&kept, unionSite.discriminator.Unknown, unionSite.discriminator.Node, loweringContext.Place(), owner, scope)...)
	*keptMap = unmodeled.MergeUnmodeled(*keptMap, kept)
	return reports
}

// discriminatorScope is where the discriminator at discriminatorPointer is
// written, and the scope what a node at pointer keeps of it is keyed by: its
// path beneath pointer, or `discriminator` where it is not beneath it.
func discriminatorScope(discriminatorPointer, pointer jsontext.Pointer) (jsontext.Pointer, string) {
	owner := jsonpointer.Append(discriminatorPointer, "discriminator")
	if rest, beneath := strings.CutPrefix(string(owner), string(pointer)+"/"); beneath {
		return owner, rest
	}
	return owner, "discriminator"
}

// loweredUnionSite is a union a position lowers: the oneOf or anyOf, whichever
// loweredKeyword chooses, that holder writes at pointer, and the discriminator
// beside it, written by the schema at discriminatorPointer. holder is
// the schema written at the position, or an inline entry of its allOf, which
// JSON Schema conjoins with the rest of the composition as it would one written
// beside it (docs/compilers/openapi.md#union-beside-structure).
type loweredUnionSite struct {
	holder  *schemaast.Schema
	pointer jsontext.Pointer
	// schema is the schema written at the position, holder itself or the one
	// writing the allOf holding it: what each branch the union chooses or passes
	// over conjoins with.
	schema *schemaast.Schema
	// discriminator is the discriminator the union is routed by, nil for none: one
	// written beside it, else one beside the allOf holding its entry (entryUnion).
	discriminator        *schemaast.Discriminator
	discriminatorPointer jsontext.Pointer
	// holderIsAllOfEntry marks a holder that is an allOf entry, no schema at a
	// position.
	holderIsAllOfEntry bool
	// deadBranchesAdmitOnlyNull marks a union whose dead branches admit nothing but
	// a null the rest of the position keeps out (deadAdmitNullAlone), beside any
	// rest.
	deadBranchesAdmitOnlyNull bool
	// distributed marks a union a rest is distributed across, each of whose
	// variants keeps the combinator it does not choose (buildComposedVariant).
	distributed bool
	// dead marks, by branch index, each branch of a distributed union no
	// instance of its rest satisfies (deadBranches), which is no variant; nil
	// for a union distributing nothing.
	dead []bool
	// deadRoutes are the routes discriminator takes to a dead branch
	// (deadRoutesOf), which route to no variant.
	deadRoutes []deadRoute
}

// variantBranch reports whether schemaStatement, the branch of u at index i, is
// a variant of the Union u lowers to: every branch but a null one, which lifts
// to the reference's Nullable, and one no instance of the rest u is distributed
// over satisfies. Each reader aligning branches with variants asks it.
func (u loweredUnionSite) variantBranch(loweringContext schemactx.Context, i int, schemaStatement *schemaast.NormalizedSchema) bool {
	return !nullBranch(loweringContext, schemaStatement) && (u.dead == nil || !u.dead[i])
}

// besideUnion is the union schema, written at pointer, writes itself, with the
// discriminator written beside it.
func besideUnion(schema *schemaast.Schema, pointer jsontext.Pointer) loweredUnionSite {
	return loweredUnionSite{holder: schema, pointer: pointer, schema: schema, discriminator: schema.Discriminator(), discriminatorPointer: pointer}
}

// entryUnion returns the union an inline entry of schema's allOf writes that
// schema's conjunction chooses, which schema, written at pointer, lowers with
// the rest of its composition as it would the same union written beside the
// allOf (docs/compilers/openapi.md#union-beside-structure), and how it is
// placed. ok is false where the union stays with its entry, as for the base of
// a hierarchy the discriminator routes.
func entryUnion(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) (loweredUnionSite, unionBesideRest, bool) {
	unionSite, lowersUnion := loweredUnionAt(loweringContext, schema, pointer)
	if !lowersUnion || !unionSite.holderIsAllOfEntry {
		return loweredUnionSite{}, unionNoneLowered{}, false
	}
	how := readLoweredUnion(loweringContext, schema).besideRest
	composed, isComposed := how.(unionComposedWithRest)
	return unionSite, how, isComposed && (composed.shape == composedDistributed || composed.shape == composedRoutedSubtype || composed.shape == composedSplitByKind)
}

// variantHint is the hint the union variant for the branch written at
// variantPointer takes: the branch's own (schemactx.NameAt), unless branch is
// inline, no title names it (schemactx.NameTitle), and it refines the $ref its
// conjuncts name, or composes one $ref declaring no member of its own
// (variantNamesTarget), when it is the name the $ref suggests
// (schemactx.NameThrough). So a use of one target, `{$ref: X, description: …}`,
// `{allOf: [{$ref: X}], minLength: 1}` or an entry of either, names its variant
// as the bare $ref does, a title beside it too (GitHub #1018, #2000). The node
// the branch owns keeps the branch's own.
func variantHint(loweringContext schemactx.Context, branch *schemaast.NormalizedSchema, variantPointer jsontext.Pointer) string {
	own := schemactx.NameAt(loweringContext, variantPointer)
	if !stated(branch.Schema) || branch.Ref != nil {
		return own
	}
	if _, titled := schemactx.NameTitle(loweringContext, variantPointer); titled {
		return own
	}
	if refinement, refines := refinementOf(loweringContext, branch.Schema, variantPointer); refines && refinement.ref != nil {
		return cmp.Or(schemactx.NameThrough(loweringContext, refinement.ref.pointer), own)
	}
	// The flattened list, as branch lowers: a $ref a nested wrapper holds names the
	// variant as it would written at the top.
	entries := allOfEntries(loweringContext, branch.Schema, variantPointer).entries
	base, ok := selectAllOfBase(loweringContext, entries, branch.Schema, "")
	if !ok || !variantNamesTarget(branch.Schema, entries) {
		return own
	}
	return cmp.Or(schemactx.NameThrough(loweringContext, entries[base].pointer), own)
}

// variantNamesTarget reports whether schema, a branch composing the base of
// entries, its flattened conjuncts, is a use of that one target: it and no
// conjunct writes a member, a catch-all, a discriminator or a union, and no
// $ref but the base's is written (docs/compilers/openapi.md#union).
func variantNamesTarget(schema *schemaast.Schema, entries []allOfEntry) bool {
	refs := 0
	declares := func(statementSchema *schemaast.Schema) bool {
		object := statementSchema.ObjectKeywords()
		return len(object.Properties) > 0 || len(object.PatternProperties) > 0 || len(object.Required) > 0 ||
			written(object.AdditionalProperties) || statementSchema.Discriminator() != nil || declaresUnion(statementSchema)
	}
	if declares(schema) {
		return false
	}
	for _, entry := range entries {
		if entry.schema.Ref != nil {
			refs++
			continue
		}
		if stated(entry.schema.Schema) && declares(entry.schema.Schema) {
			return false
		}
	}
	return refs == 1
}

// declaresUnion reports whether schema writes oneOf or anyOf at all.
func declaresUnion(schema *schemaast.Schema) bool {
	choice := schema.ChoiceKeywords()
	return len(choice.OneOf) > 0 || len(choice.AnyOf) > 0
}

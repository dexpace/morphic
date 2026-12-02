// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// buildsVariants reports whether a Union schema lowers to holds variants schema
// builds itself, each conjoining what schema writes: a type array's
// (lowerTypeArrayUnion) or a distributed composition's (lowerDistributedUnion).
// A union of schema's oneOf or anyOf alone (lowerOneOfAnyOf) holds the nodes
// its branches lowered to instead. It reads what lowerSchemaBody dispatches on.
func buildsVariants(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return !declaresUnion(schema) || hasUnionSiblings(loweringContext, schema)
}

// lowerDistributedUnion emits the Union that is the schema's value,
// distributing the sibling composition across the variants of u: `S ∧ (X | Y)`
// becomes `(S ∧ X) | (S ∧ Y)`. Each variant is a Model classifying S's
// Base/Mixins and own properties (docs/ir/models.md#composition-beside-a-union)
// alongside its branch, so the composition is carried on every variant rather
// than merged into one or dropped. A union an allOf entry writes is the entry's
// to give, not an unread keyword each variant keeps
// (allOfComposition.conjoins), and what the entries keep beside the composition
// the Union keeps once, no variant copying it (keepEntryUnreadKeywords).
func lowerDistributedUnion(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, unionSite loweredUnionSite, pointer jsontext.Pointer,
) (builtPosition, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	var variantCloses bool
	var pendingKeeps annotation.PendingKeeps
	unionSite.distributed = true
	unionSite.dead = deadBranches(loweringContext, schema, unionSite.holder)
	unionSite.deadRoutes = deadRoutesOf(loweringContext, unionSite)
	built := internNode(loweringContext, types, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		comp := readAllOf(loweringContext, schema, pointer)
		body := composedBody{schema: schema, comp: comp, homes: comp.homes,
			flattenedEntries: positionFlattenedEntries(loweringContext, schema, pointer, ir.TypeRef{}), inferred: bodyKindInferred(loweringContext, schema), union: unionSite,
			byKind: readLoweredUnion(loweringContext, schema).besideRest == unionSplitByKind}
		diags = append(diags, diagDisjointConjuncts(loweringContext, schema, body.comp, distributedShape)...)
		diags = append(diags, keepDeadBranches(loweringContext, &common.Unmodeled, schema, unionSite, pointer).Diagnostics()...)
		diags = append(diags, keepEntryUnreadKeywords(loweringContext, &pendingKeeps, schema, comp)...)
		diags = append(diags, diagDistributedCatchAll(loweringContext, &common.Unmodeled, schema, comp, unionSite)...)
		body.comp.kept = unkept(comp)
		def, unionDiags := buildUnion(loweringContext, types, unionSite, common,
			func(branch *statement.Statement, variantPointer jsontext.Pointer) ir.TypeRef {
				ref, closes, variantDiags := composedVariant(loweringContext, types, depth, body, branch, variantPointer)
				variantCloses = variantCloses || closes
				diags = append(diags, variantDiags...)
				return ref
			})
		diags = append(diags, unionDiags...)
		// Each variant composes the body, reading its members and its bounds,
		// a variant split by kind those of its kinds, the type split with them.
		read := typeReadAs(schema, statement.KindObject) | boundsRead(schema, body.comp.homes.value|splitKinds(loweringContext, body), nil)
		if !composesNoObject(loweringContext, schema) {
			read |= objectKeys
		}
		if body.byKind {
			read |= keyBit("type")
		}
		return def, read
	})
	built.pendingKeeps.AddAll(pendingKeeps)
	if built.node != nil {
		built.closesAfterComposition = variantCloses
		diags = append(diags, keepPassedTag(loweringContext, schema, unionSite, pointer, built)...)
		// The union read schema's discriminator, so one it cannot hold says why.
		diags = append(diags, keepUnreadAcross(loweringContext, schema, taglessShape(nil, schema, distributedShape), 0, pointer, nodePlacement{}, &built)...)
	}
	where := "co-declared with structural keywords"
	if unionSite.holder != schema {
		where = "written on an allOf entry conjoins with the rest of the composition"
	}
	return built, append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.CompositionLowering, pointer,
		"oneOf/anyOf %s; the composition is distributed across the union variants", where))
}

// keepPassedTag keeps on the Union built holds the discriminator schema,
// written at pointer, writes beside its allOf where the Union holds the one
// the entry writing the union writes (unionSite), as where the union does
// not distribute (keepTagBeside). keepUnreadAcross reads a discriminator the
// Union holds as schema's, which would leave this one unkept.
func keepPassedTag(loweringContext lowering.Ctx, schema *statement.Schema, unionSite loweredUnionSite, pointer jsontext.Pointer, built builtPosition,
) []ir.Diagnostic {
	union, isUnion := built.node.(*ir.Union)
	if !isUnion || union.Discriminator == nil || schema.Discriminator() == nil || unionSite.discriminatorPointer == pointer {
		return nil
	}
	return keepTagBeside(loweringContext, &union.Unmodeled, schema, []string{"discriminator"}, pointer)
}

// keepEntryUnreadKeywords adds to pendingKeeps, the Union's, what each inline
// entry of comp, the allOf schema writes, keeps beside the composition the
// Union distributes, once for every variant
// (docs/compilers/openapi.md#allof-inline-residue).
func keepEntryUnreadKeywords(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, schema *statement.Schema, comp allOfComposition,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for i, entry := range comp.entries {
		if entry.schema.Ref == nil {
			diags = append(diags, keepUnmergedEntry(loweringContext, pendingKeeps, comp, i, nodeShape(ir.KindUnion))...)
		}
	}
	addWritingPendingKeeps(loweringContext, pendingKeeps, schema, comp, comp.kept, nil, textBoundIntersection{})
	return diags
}

// diagDistributedCatchAll keeps and says once, on unmodeled, the Union's, what
// the closure each variant takes reads of the members the composition comp of
// schema and the live branches of unionSite bring (diagCatchAllScope), and
// reports a model a $ref entry brings closed by its own closure
// (diagClosedTargets).
func diagDistributedCatchAll(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, schema *statement.Schema, comp allOfComposition, unionSite loweredUnionSite,
) []ir.Diagnostic {
	distributedMembers := func() composedMembers {
		members := membersOfConjunction(loweringContext, schema)
		branches := unionSite.branches(loweringContext)
		seen := map[*statement.Schema]bool{}
		for i, branch := range branches {
			if unionSite.dead == nil || !unionSite.dead[i] {
				members.add(loweringContext, loweringContext.Statements().Subschema(branch), seen)
			}
		}
		return members
	}
	return append(diagClosedTargets(loweringContext, schema, comp), diagCatchAllScope(loweringContext, unmodeled, comp.catchAll, distributedMembers)...)
}

// unkept is what comp's entries keep where another node keeps their unread
// keywords: nothing, each entry its own.
func unkept(comp allOfComposition) []keptEntry {
	out := make([]keptEntry, len(comp.entries))
	for i, entry := range comp.entries {
		out[i] = keptEntry{entry: entry}
	}
	return out
}

// lowerSubtypeUnion lowers s, a subtype a discriminator on an ancestor routes to,
// with the union u it conjoins, beside its allOf or on an entry: s stays the
// Model its composition lowers to, a subtype of that ancestor, and names as its
// last Mixin a Union minted for u (mintUnion), as an allOf naming a component
// holding u composes it (docs/ir/models.md#a-union-a-composition-names). A
// discriminator written beside u is the Union's, so the Model neither lowers nor
// keeps it, unless the Union cannot hold it (tagLocated). The Model's build
// composes the union (composeMixin), so only a position's first lowering does.
func lowerSubtypeUnion(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, unionSite loweredUnionSite, pointer jsontext.Pointer,
) (builtPosition, []ir.Diagnostic) {
	dispatch := dispatchOf(schema)
	dispatch.mixin = &unionSite
	if unionSite.discriminator != nil && unionSite.discriminatorPointer == pointer && tagLocated(unionSite.discriminator, nil) {
		dispatch.restated = append(dispatch.restated, "discriminator")
	}
	built, diags := lowerDispatched(loweringContext, types, depth, schema, pointer, dispatch, nodePlacement{}, registeredAtBuild)
	if dispatch.lowered != "allOf" {
		// A discriminator routes to schema through the allOf naming its
		// ancestor (subtypeDiscriminatorValue), so no other choice composes
		// it.
		diags = append(diags, loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, pointer,
			"internal: a routed subtype lowers through its allOf, so its union is composed into no model"))
	}
	where := "co-declared with"
	if unionSite.holder != schema {
		where = "written on an allOf entry of"
	}
	return built, append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.CompositionLowering, pointer,
		"oneOf/anyOf %s a schema a discriminator routes to as its subtype; the union is composed as a mixin of the model", where))
}

// mintUnion registers the Union unionSite, a routed subtype's union
// (lowerSubtypeUnion), at the keyword its holder writes it under, in the
// composed namespace: no schema sits there, and a variant's path ends in an
// index, a field's in a name. Each variant is its branch's own lowering, as a
// union written alone lowers it, so the node is what a component holding
// unionSite would be, keeping every union the subtype, written at pointer,
// passes over (keepMixinPassedUnions).
func mintUnion(loweringContext lowering.Ctx, types *compile.Types, depth int, unionSite loweredUnionSite, pointer jsontext.Pointer) (ir.TypeID, []ir.Diagnostic) {
	key := unionSite.loweredKeyword(loweringContext)
	at := key.keywordAt(unionSite.pointer)
	id := loweringContext.IDs().ComposedType(at)
	common := commonFor(loweringContext, id, at)
	common.Name = compile.NamingHint(compile.SubHint(lowering.NameAt(loweringContext, unionSite.pointer), string(key)))
	var diags []ir.Diagnostic
	node, unionDiags := buildUnion(loweringContext, types, unionSite, common, func(branch *statement.Statement, variantPointer jsontext.Pointer) ir.TypeRef {
		ref, refDiags := Ref(loweringContext, types, depth, branch, variantPointer)
		diags = append(diags, refDiags...)
		return ref
	})
	keptDiags := keepMixinPassedUnions(loweringContext, &node.Unmodeled, unionSite, pointer)
	types.Register(id, node)
	return id, slices.Concat(diags, unionDiags, keptDiags)
}

// keepMixinPassedUnions keeps on unmodeled, that of the Union a subtype
// written at pointer composes for unionSite (mintUnion), each union the
// subtype's conjunction passes over that unionSite's holder does not write,
// where it is written: beside the allOf or on an entry of its own, the Union
// keeps it as it keeps the other union its holder writes
// (keepUnusedCombinatorReports), so the Model keeps neither
// (mixinPassedUnions, docs/compilers/openapi.md#union-beside-structure).
func keepMixinPassedUnions(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, unionSite loweredUnionSite, pointer jsontext.Pointer) []ir.Diagnostic {
	var diags []ir.Diagnostic
	chosen := unionSite.loweredKeyword(loweringContext)
	for _, passed := range readConjunction(loweringContext, unionSite.schema).passed() {
		if passed.holder == unionSite.holder {
			continue
		}
		at := pointer + passed.rel
		if keptUnionReason(loweringContext, unionSite.schema, passed) == ir.ReasonValidationOnly {
			diags = append(diags, keepValidationOnlyKeyword(loweringContext, unmodeled, passed.holder, string(passed.keyword), at)...)
			continue
		}
		kept, keptDiags := keepSchemaKeyword(loweringContext, unmodeled, passed.holder, string(passed.keyword), ir.ReasonDegradedLowering, at)
		diags = append(diags, keptDiags...)
		if kept {
			diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, at,
				"%s written here conjoins with the %s this subtype composes as a mixin, and one Union carries one branch set; "+
					"kept verbatim under that Union's Unmodeled", passed.keyword, chosen))
		}
	}
	return diags
}

// composeMixin mints the union unionSite, where not nil, and appends it to the
// Mixins of typeDef, the node a routed subtype's build has just made, last, so
// the $ref entries its source writes classify first. Any node but a Model has
// no Mixins to compose it into, and the lowering that builds it chooses one
// only for a subtype that composes, so that is a compiler bug.
func composeMixin(loweringContext lowering.Ctx, types *compile.Types, depth int, typeDef ir.TypeDef, unionSite *loweredUnionSite, pointer jsontext.Pointer) []ir.Diagnostic {
	if unionSite == nil {
		return nil
	}
	mixin, diags := mintUnion(loweringContext, types, depth, *unionSite, pointer)
	model, isModel := typeDef.(*ir.Model)
	if !isModel {
		return append(diags, loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, pointer,
			"internal: type %q is not the model a routed subtype composes its union into", typeDef.Common().ID))
	}
	model.Mixins = append(model.Mixins, ir.TypeRef{Target: mixin})
	return diags
}

// mixinPassedUnions returns the unions the conjunction of schema passes over
// where it lowers as a routed subtype
// (unionRoutedSubtype), which the Union it composes as a mixin keeps
// (keepMixinPassedUnions), so the Model keeps none of them; nil for any
// other position.
func mixinPassedUnions(loweringContext lowering.Ctx, schema *statement.Schema) []conjunctionUnion {
	passed := readConjunction(loweringContext, schema).passed()
	if len(passed) == 0 || readLoweredUnion(loweringContext, schema).besideRest != unionRoutedSubtype {
		return nil
	}
	return passed
}

// composedBody is the schema every distributed variant carries: the enclosing
// schema and where it is written.
type composedBody struct {
	schema           *statement.Schema
	comp             allOfComposition                 // schema's flattened allOf, built once for every variant
	flattenedEntries []annotation.FlattenedAllOfEntry // what comp's folding entries say of the position, read once too
	homes            boundHomes                       // bounds the distributing position holds
	// inferred marks a schema the kind-inference policy made the model its
	// variants compose (bodyKindInferred), so a variant over a branch that
	// declares no object names the policy.
	inferred bool
	// union is the union distributed across the body.
	union loweredUnionSite
	// byKind marks a body split by kind (unionSplitByKind): a branch of a kind
	// that is no object takes the body's keywords of that kind alone
	// (splitVariant).
	byKind bool
}

// bodyKindInferred reports whether the kind-inference policy made schema, a
// body a union distributes across, the model its variants compose
// (docs/compilers/openapi.md#shape-applicator): schema names no type and
// composes no allOf, and the union's branches admit a kind that is no object,
// or name theirs by the policy's reading, as untypedKinds tells the two apart.
func bodyKindInferred(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	if !loweringContext.KindInference.Honours() || len(effectiveTypes(schema)) > 0 || allOfComposes(loweringContext, schema) {
		return false
	}
	return !admitsObjectsAlone(loweringContext, loweringContext.Statements().Read(schema))
}

// admitsObjectsAlone reports whether the document itself declares that
// schemaStatement admits an object and no other kind, null aside: its read is
// whole and rests on no kind the kind-inference policy read.
func admitsObjectsAlone(loweringContext lowering.Ctx, schemaStatement *statement.Statement) bool {
	admission := admissionOf(loweringContext, schemaStatement)
	return !admission.inferred && admission.kinds&^kindObject == 0
}

// composedVariant synthesizes the Model for one distributed variant: the
// enclosing schema's composition and own properties conjoined with that
// branch's referent, conjoined last so the enclosing composition classifies
// first (docs/compilers/openapi.md#allof-classification).
//
// The Model gets an ID of its own (ids.ComposedType) at composedVariantKey,
// not the branch pointer's, which already denotes the branch schema: sharing
// one pointer made a $ref to the branch find either node, depending on
// lowering order (docs/ir/models.md#composition-beside-a-union). It sits
// where its branch is written.
func composedVariant(loweringContext lowering.Ctx, types *compile.Types, depth int, body composedBody,
	branchStatement *statement.Statement, variantPointer jsontext.Pointer,
) (ir.TypeRef, bool, []ir.Diagnostic) {
	if body.byKind && splitsOff(loweringContext, branchStatement) {
		return splitVariant(loweringContext, types, depth, body, branchStatement, variantPointer)
	}
	common := composedCommon(loweringContext, body, variantPointer)
	id := common.ID
	if body.inferred && !admitsObjectsAlone(loweringContext, branchStatement) {
		common.Provenance.Inferred = ir.JoinInferred(common.Provenance.Inferred, lowering.KindInferenceHeuristic)
	}
	variant, unpacked, composes := branchReferent(loweringContext, branchStatement)
	if !composes {
		// The variant is the branch's one home, so the branch lowers nowhere and
		// what it says of null is read off it, reported where the policy reads one.
		def, diags := buildComposedVariant(loweringContext, types, depth, body, branchStatement, variantPointer, "", common)
		types.Register(id, def)
		answer := nullAnswerReadingsOf(loweringContext, branchStatement)
		ref := composedVariantRef(loweringContext, id, body.schema, answer.declaredOnReference(loweringContext), answer.underInference == nullAdmittedByReference)
		return ref, closedAfterComposition(def), append(diags, nullFindings(loweringContext, branchStatement, variantPointer)...)
	}
	// The branch lowers through the ordinary schema path, at its own pointer, so
	// it keeps whatever it declares beside the $ref and a reference to that
	// pointer still finds the branch rather than the variant.
	branch, diags := Ref(loweringContext, types, depth, branchStatement, variantPointer)
	referent := branch.Target
	if unpacked {
		recordDiscarded(loweringContext, referent)
		referent = variant
	}
	def, variantDiags := buildComposedVariant(loweringContext, types, depth, body, branchStatement, variantPointer, referent, common)
	types.Register(id, def)
	ref := composedVariantRef(loweringContext, id, body.schema, branch.Nullable && branch.Inferred == "", branch.Nullable)
	return ref, closedAfterComposition(def), append(diags, variantDiags...)
}

// composedCommon is the TypeCommon of the variant composed over the branch
// written at variantPointer beside body, at its key (composedVariantKey): it
// sits where its branch is written, and conjoins the union's body with the
// branch, so it is named for both.
func composedCommon(loweringContext lowering.Ctx, body composedBody, variantPointer jsontext.Pointer) ir.TypeCommon {
	key := composedVariantKey(body, variantPointer)
	common := commonFor(loweringContext, loweringContext.IDs().ComposedType(key), variantPointer)
	common.Provenance = loweringContext.Place().At(key, variantPointer)
	common.Name = compile.NamingHint(compile.SubHint(lowering.NameAt(loweringContext, body.comp.pointer), lowering.NameAt(loweringContext, variantPointer)))
	return common
}

// composesNoObject reports whether the union schema's conjunction chooses
// splits its body by kind (unionSplitByKind) and every branch of it splits off
// (splitsOff) admitting no object: no variant is an object's, so the body's
// object keywords, a property or a closure, apply to no kind the union admits
// and are kept.
func composesNoObject(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	loweredUnion, ok := readConjunction(loweringContext, schema).loweredUnion()
	if !ok || readLoweredUnion(loweringContext, schema).besideRest != unionSplitByKind {
		return false
	}
	return !slices.ContainsFunc(loweredUnion.branches(), func(branch statement.Subschema) bool {
		schemaStatement := loweringContext.Statements().Subschema(branch)
		kinds, _ := lowersTo(loweringContext, schemaStatement)
		return !splitsOff(loweringContext, schemaStatement) || kinds&kindObject != 0
	})
}

// splitsOff reports whether the variant over branch, a branch of a union a body
// is split by kind across, takes the body's keywords of its kinds alone: branch
// lists several types (listsTypes), each taking the body's keywords of its
// kind, or branch's kinds, which the document declares, hold no object and are
// not every kind.
func splitsOff(loweringContext lowering.Ctx, branch *statement.Statement) bool {
	if listsTypes(branch) {
		return true
	}
	kinds, inferred := lowersTo(loweringContext, branch)
	kinds &^= kindNull
	return !inferred && kinds != 0 && kinds&kindObject == 0 && kinds != everyKindButNull
}

// listsTypes reports whether branch is an inline branch lowering as a list of
// several types, a node per type (lowerTypeList): it writes them, no allOf
// and no keyword family its dispatch chooses over the list.
func listsTypes(branch *statement.Statement) bool {
	return branch.Ref == nil && stated(branch.Schema) && len(effectiveTypes(branch.Schema)) > 1 && !writesConjuncts(branch.Schema) &&
		dispatchOf(branch.Schema).lowered == ""
}

// splitKinds is the kinds of the branches of the union body is split by kind
// across that split off (splitsOff), whose bounds those variants read; none
// for a body not split.
func splitKinds(loweringContext lowering.Ctx, body composedBody) kindSet {
	if !body.byKind {
		return 0
	}
	var out kindSet
	branches := body.union.branches(loweringContext)
	for _, branch := range branches {
		schemaStatement := loweringContext.Statements().Subschema(branch)
		if splitsOff(loweringContext, schemaStatement) {
			kinds, _ := lowersTo(loweringContext, schemaStatement)
			out |= kinds &^ kindNull
		}
	}
	return out
}

// splitVariant is the variant over branchStatement, a branch written at
// variantPointer of a union body is split by kind across
// (docs/compilers/openapi.md#union-beside-structure), and whether it closes
// after composition: where branchStatement lists several types, the Union of a
// node per type (splitKindsUnion); else a Scalar over the node branchStatement
// lowers to holding the body's bounds of branchStatement's kinds, or that node
// itself where no bound of the body applies to them.
func splitVariant(loweringContext lowering.Ctx, types *compile.Types, depth int, body composedBody, branchStatement *statement.Statement, variantPointer jsontext.Pointer,
) (ir.TypeRef, bool, []ir.Diagnostic) {
	if listsTypes(branchStatement) {
		return splitKindsUnion(loweringContext, types, depth, body, branchStatement, variantPointer)
	}
	branch, diags := Ref(loweringContext, types, depth, branchStatement, variantPointer)
	kinds, _ := lowersTo(loweringContext, branchStatement)
	common := composedCommon(loweringContext, body, variantPointer)
	ref, scalarDiags := kindScalar(loweringContext, types, body, ir.TypeRef{Target: branch.Target}, kinds&^kindNull, common)
	diags = append(diags, scalarDiags...)
	if ref.Target == branch.Target {
		return branch, false, diags
	}
	return composedVariantRef(loweringContext, ref.Target, body.schema, branch.Nullable && branch.Inferred == "", branch.Nullable), false, diags
}

// kindScalar is the node over own, a node of kinds, holding the body's bounds
// of those kinds: a Scalar over own registered with common, or own itself
// where the body writes none of them.
func kindScalar(loweringContext lowering.Ctx, types *compile.Types, body composedBody, own ir.TypeRef, kinds kindSet, common ir.TypeCommon,
) (ir.TypeRef, []ir.Diagnostic) {
	cons, diags := ConstraintsOf(loweringContext, &common.Unmodeled, body.schema, body.flattenedEntries, body.comp.pointer, kinds)
	if cons == nil {
		return own, diags
	}
	types.Register(common.ID, &ir.Scalar{TypeCommon: common, Base: &own, Constraints: cons})
	return ir.TypeRef{Target: common.ID}, diags
}

// splitKindsUnion is splitVariant for branch, written at variantPointer,
// listing types (listsTypes): a Union minted at its key, holding what branch
// writes beside its types as branch's own list would, of a variant per type
// over the node branch's list lowers that type to, which this lowers, conjoined
// with the body's keywords of its kind and minted at the key's /type/<index>
// (kindVariant). branch lowers at no other pointer of its own, the Union
// taking its place. No type is left without a variant admitting what branch
// admits of it.
func splitKindsUnion(loweringContext lowering.Ctx, types *compile.Types, depth int, body composedBody, branch *statement.Statement, variantPointer jsontext.Pointer,
) (ir.TypeRef, bool, []ir.Diagnostic) {
	common := composedCommon(loweringContext, body, variantPointer)
	key := composedVariantKey(body, variantPointer)
	listedKinds := effectiveTypes(branch.Schema)
	list := typeArray{types: listedKinds}
	var diags []ir.Diagnostic
	var read keySet
	variants := make([]ir.Variant, 0, len(listedKinds))
	closes := false
	for i, kind := range listedKinds {
		// The type's own node sits under the key too, at "-", which names
		// no element of the list, so no source pointer and no lowering of branch
		// at variantPointer, which builds its own, spells it.
		own, shared, ownDiags := lowerTypeVariant(loweringContext, types, depth, branch.Schema, variantPointer, key+ids.Ptr("type", "-", strconv.Itoa(i)), kind, list)
		read |= own.read | shared
		at := key + ids.Ptr("type", strconv.Itoa(i))
		kindCommon := commonFor(loweringContext, loweringContext.IDs().ComposedType(at), variantPointer)
		kindCommon.Provenance = loweringContext.Place().At(at, variantPointer)
		ref, kindCloses, kindDiags := kindVariant(loweringContext, types, depth, body, branch, variantPointer, kind, ir.TypeRef{Target: own.id}, kindCommon)
		closes = closes || kindCloses
		diags = append(diags, slices.Concat(ownDiags, kindDiags)...)
		variants = append(variants, ir.Variant{Name: compile.NamingHint(string(kind)), Type: ref})
	}
	built := builtPosition{node: &ir.Union{TypeCommon: common, Variants: variants, Exclusive: typesDisjoint(listedKinds), Closed: true}, id: common.ID, read: read}
	diags = append(diags, keepUnreadAcross(loweringContext, branch.Schema, nodeShape(ir.KindUnion), keyBit("type"), variantPointer, nodePlacement{}, &built)...)
	diags = append(diags, declarationOn(loweringContext, branch.Schema, ir.TypeRef{Target: common.ID}, variantPointer, annotation.HomeOwnNode, &built)...)
	diags = append(diags, settleNode(loweringContext, branch.Schema, ir.TypeRef{Target: common.ID}, variantPointer, &built)...)
	types.Register(common.ID, built.node)
	answer := nullAnswerReadingsOf(loweringContext, branch)
	ref := composedVariantRef(loweringContext, common.ID, body.schema, answer.declaredOnReference(loweringContext), answer.underInference == nullAdmittedByReference)
	return ref, closes, append(diags, nullFindings(loweringContext, branch, variantPointer)...)
}

// kindVariant is the variant of kind of the branch written at variantPointer, a
// list of types, over own, the node branch's list lowers kind to, conjoined
// with the body: for an object, a model over own composing the body; else own
// holding the body's bounds of kind (kindScalar). It reports whether it closes
// after composition.
func kindVariant(loweringContext lowering.Ctx, types *compile.Types, depth int, body composedBody, branch *statement.Statement, variantPointer jsontext.Pointer,
	kind statement.JSONSchemaTypeName, own ir.TypeRef, common ir.TypeCommon,
) (ir.TypeRef, bool, []ir.Diagnostic) {
	if kind != statement.KindObject {
		ref, diags := kindScalar(loweringContext, types, body, ir.TypeRef{Target: own.Target}, kindsOfTypeName(kind), common)
		return ref, false, diags
	}
	def, diags := buildComposedVariant(loweringContext, types, depth, body, branch, variantPointer, own.Target, common)
	types.Register(common.ID, def)
	return ir.TypeRef{Target: common.ID}, closedAfterComposition(def), diags
}

// composedVariantKey is the pointer the variant composing the branch written at
// variantPointer over body is keyed at: variantPointer where the union is
// written at body's position P, which names both; else P/allOf/-/<the branch's
// path below P/allOf>, as the union an entry of P's allOf writes is also
// distributed at that entry when a $ref names it, keyed at variantPointer
// there. "-" names no element of an array (RFC 6901), so no source pointer, and
// no other key minted, spells the second form
// (docs/ir/identity.md#the-id-grammar).
func composedVariantKey(body composedBody, variantPointer jsontext.Pointer) jsontext.Pointer {
	entries := body.comp.pointer + "/allOf"
	rest, onEntry := strings.CutPrefix(string(variantPointer), string(entries)+"/")
	if body.union.holder == body.schema || !onEntry {
		return variantPointer
	}
	return entries + "/-/" + jsontext.Pointer(rest)
}

// composedVariantRef returns the reference a union variant naming the
// synthesized variant id takes, its branch admitting null under the declared
// reading and the lenient one as given. The variant conjoins the enclosing
// body with the branch, so it admits null exactly when the branch does and the
// body does not forbid it: the allOf rule, applied to a conjunction the source
// does not spell as an allOf, under each reading of nullable. The bit lives on
// this TypeRef, not on the variant's Base or Mixins, for the reason
// conjoinBranch records.
func composedVariantRef(loweringContext lowering.Ctx, id ir.TypeID, body *statement.Schema, declared, lenient bool) ir.TypeRef {
	if !declared && !lenient {
		return ir.TypeRef{Target: id}
	}
	answer := nullAnswerReadingsOf(loweringContext, loweringContext.Statements().Read(body))
	return nullRef(loweringContext, id, declared && answer.asDeclared != nullForbidden, lenient && answer.underInference != nullForbidden)
}

// buildComposedVariant assembles the variant Model itself, composing branch,
// the referent of branchStatement, written at variantPointer, or keeping
// branchStatement where branch is none. Every fill reads the enclosing schema
// at its pointer, so the properties, their PropIDs and any shared
// additionalProperties node are the source's.
//
// The enclosing schema's value constraints, its folding entries' among them,
// are read as lowerAllOf reads them (GitHub #407), for the kinds the variant
// admits: those branchStatement lowers to among the model's. So a variant over
// a branch no object satisfies holds none, and a bound no variant holds is kept
// unread on the Union (GitHub #1936).
func buildComposedVariant(loweringContext lowering.Ctx, types *compile.Types, depth int, body composedBody, branchStatement *statement.Statement,
	variantPointer jsontext.Pointer, branch ir.TypeID, common ir.TypeCommon,
) (ir.TypeDef, []ir.Diagnostic) {
	composes := branch != ""
	kinds, _ := lowersTo(loweringContext, branchStatement)
	// The distributing position's homes, carried on body, of the kinds the
	// variant admits.
	cons, diags := ConstraintsOf(loweringContext, &common.Unmodeled, body.schema, body.flattenedEntries, body.comp.pointer, body.homes.value&kinds)
	model := &ir.Model{TypeCommon: common, Constraints: cons}
	fields := newModelFields(loweringContext, types, model)
	if composes {
		// The branch is distributed into the body, whose own declarations are
		// read after it, as a model's own declarations follow what it composes.
		fields.compose(branch, model.Provenance.Pointer)
	}
	base, hasBase := selectAllOfBase(loweringContext, body.comp.entries, nil, model.ID)
	// What the entries keep the Union keeps (keepEntryUnreadKeywords), and the
	// variant what its failed $ref entries and its false entries do, settled
	// there.
	var pendingKeeps annotation.PendingKeeps
	diags = append(diags, fillAllOf(loweringContext, types, depth, model, fields, body.comp, nil, base, hasBase, &pendingKeeps)...)
	addFalseEntryPendingKeeps(loweringContext, &pendingKeeps, body.comp)
	diags = append(diags, settleOn(loweringContext, &model.Unmodeled, &pendingKeeps, body.comp.pointer)...)
	diags = append(diags, fillModelProperties(loweringContext, types, depth, fields, body.schema, body.comp.pointer)...)
	requireMembers(model, compositionRequired(body.schema.ObjectKeywords().Required, body.comp))
	diags = append(diags, fillComposedAdditional(loweringContext, types, depth, model, body.schema, body.comp)...)
	diags = append(diags, applyFalseEntries(loweringContext, model, body.comp)...)
	if !composes {
		// A variant composing nothing over a body that is a map alone is that map.
		diags = append(diags, keepUncomposedBranch(loweringContext, model, branchStatement, variantPointer)...)
		return objectNode(model), diags
	}
	conjoinBranch(model, branch)
	// No variant carries a DiscriminatorValue, which tags a hierarchy's
	// subtype: a schema a discriminated ancestor routes to is never distributed
	// (unionRoutedSubtype), and a discriminator beside the union routes its
	// variants by its mapping (spellImplicitRoutes).
	return model, diags
}

// branchReferent reports whether the variant composed over the union branch
// names a referent as its Base or a Mixin, as an allOf's $ref entry composes
// (composesRef), read before branch lowers, so a branch the variant keeps
// lowers nowhere: the node branch lowers to where it is an object alone, null
// aside (lowersTo, read whole at any size); the object variant of a type list
// branch's $ref names, unpacked (objectVariant), where branch writes nothing
// beside its $ref, which would bind the whole list on no node the variant
// names; else none, since a model composes only models.
func branchReferent(loweringContext lowering.Ctx, branch *statement.Statement) (variant ir.TypeID, unpacked, composes bool) {
	if kinds, _ := lowersTo(loweringContext, branch); kinds == kindObject {
		return "", false, true
	}
	variant, unpacked = objectVariant(loweringContext, branch)
	if !unpacked || writesMoreThanRef(branch.Schema) {
		return "", false, false
	}
	return variant, true, true
}

// keepUncomposedBranch keeps the union branch, which the variant model does not
// compose (branchReferent), verbatim under model's Unmodeled (unionBranchKey),
// and reports it, as keepUncomposedRefs keeps an allOf's $ref entries. branch
// lowers nowhere, so this is its one home; the target of a $ref it writes
// lowers where the $ref lands, as every landing does
// (ReserveNodesAtReferenceTargets).
func keepUncomposedBranch(loweringContext lowering.Ctx, model *ir.Model, branch *statement.Statement, at jsontext.Pointer) []ir.Diagnostic {
	kept, diags := keepNode(loweringContext, &model.Unmodeled, unionBranchKey(at), branch.Node,
		ir.ReasonDegradedLowering, at)
	if !kept {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, at, "%s",
		"this branch is not an object alone, and the model distributing the body over it composes only "+
			"models, so the branch is kept verbatim under Unmodeled"))
}

// conjoinBranch adds one union branch's referent to the variant model,
// classified per docs/ir/models.md#composition-beside-a-union: Base when the
// enclosing schema composed nothing, a Mixin otherwise. Only the target is
// carried, never the branch ref's Nullable bit — fillAllOf drops it for an
// allOf entry on the same reasoning: Base and Mixins name a conjunct, and
// nullability is a property of the usage that names the conjunction, not of one
// side of it. The usage here is the union variant, and composedVariantRef is
// what puts the bit on it.
func conjoinBranch(model *ir.Model, branch ir.TypeID) {
	target := ir.TypeRef{Target: branch}
	if model.Base == nil && len(model.Mixins) == 0 {
		model.Base = &target
		return
	}
	model.Mixins = append(model.Mixins, target)
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"context"
	"encoding/json/jsontext"
	"iter"
	"slices"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// LowerComponentSchemas interns every named component schema schemas yields,
// the statements of the source's components/schemas in source order. It is the
// entry Compile's run() calls before any operation lowering.
//
// ctx bounds the walk in time: a document declares as many components as it
// likes, so this loop is one of the places a compile does work proportional to
// nothing the compiler chose. Cancellation stops it between components and
// returns what was lowered so far; the caller — run — sees ctx.Err() at the
// phase boundary immediately after and refuses the document there, so a partial
// registry never becomes a Document.
func LowerComponentSchemas(ctx context.Context, loweringContext schemactx.Context, types *compilerkit.TypeInterner,
	schemas iter.Seq2[string, *schemaast.NormalizedSchema],
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	// The declared-name index the $ref and discriminator-mapping resolutions read
	// arrives with the context (schemactx.Inputs), so a component declared later
	// in the document is already a valid target here regardless of source order.
	for name, schemaStatement := range schemas {
		if ctx.Err() != nil {
			return diags
		}
		diags = append(diags, lowerComponentSchema(loweringContext, types, schemaStatement, jsonpointer.Append("", "components", "schemas", name))...)
	}
	return diags
}

// lowerComponentSchema lowers one named component schema and guarantees a node
// is registered at the component's own TypeID even when its schema reduces to a
// shared primitive/any or aliases another type. Without this, a component like
// `MyId: {type: string, format: uuid}` would leave nothing at its component
// pointer and every $ref to it would dangle (invariants 1 and 2).
func lowerComponentSchema(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schemaStatement *schemaast.NormalizedSchema, pointer jsontext.Pointer) []ir.Diagnostic {
	schemaPositionAnnotationSources := annotation.At(schemaStatement)
	ref, diags := LowerTypeRef(loweringContext, types, TopLevelDepth, schemaStatement, pointer)
	// A schema that lowered to the component's own node needs no alias, and its
	// annotations were attached where it was lowered.
	if LoweredToOwnNode(loweringContext, pointer, ref) {
		return diags
	}
	// This node is the first the pointer owns, so the annotations schemaNode
	// had nowhere to put now have a home, which its build gives them.
	built, ownDiags := internOwnNode(loweringContext, types, schemaStatement, pointer, ref)
	diags = append(diags, ownDiags...)
	if built.node != nil && stated(schemaPositionAnnotationSources.Node) {
		diags = append(diags, attachDeclaredAnnotations(loweringContext, schemaPositionAnnotationSources.Node, pointer, ref, &built)...)
		diags = append(diags, settleNode(loweringContext, schemaPositionAnnotationSources.Node, ref, pointer, &built)...)
	}
	return diags
}

// TopLevelDepth is the nesting a schema position outside the walk starts at.
// The walk counts its own frames, so every entry point into it begins at zero;
// naming it keeps a bare 0 out of the call sites that only pass it through.
const TopLevelDepth = 0

// maxSchemaDepth caps schema-lowering recursion (styleguide bounded-recursion
// rule). Interning by pointer is what terminates recursive and diamond schemas;
// this bound only guards pathologically deep inline nesting. It counts from where
// the lowering owning a position enters, and from TopLevelDepth for a node only
// a $ref's promise builds (hoistSubSchema): a $ref never lowers what it names
// (resolvePointer), so a position meets the bound at one depth, whichever
// reaches it first (GitHub #748).
const maxSchemaDepth = 256

// LowerTypeRef is the schema entry point for a position no carrier holds — items, a
// catch-all, a media type, a union branch — and LowerUseSiteRef the one for a
// property, header or parameter. Either yields a TypeRef into the type
// registry, normalizes the two nullability dialects onto the single IR bit, and
// never lowers a $ref target from the reference site.
//
// It defaults to annotation.OwnerTypeNode deliberately: a position added later
// inherits the lossless behaviour, and only a caller that can prove it already
// carries the annotations opts out through LowerUseSiteRef.
func LowerTypeRef(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schemaStatement *schemaast.NormalizedSchema, pointer jsontext.Pointer) (ir.TypeRef, []ir.Diagnostic) {
	return schemaRefHomed(loweringContext, types, depth, schemaStatement, pointer, annotation.OwnerTypeNode)
}

// LowerUseSiteRef lowers a schema whose annotations the calling position
// already carries — a model property, a header, a parameter. Those callers
// copy the declaration onto their own ir.Property/ir.Parameter, so the pointer
// must not also hoist a node to hold it: one home per declaration.
func LowerUseSiteRef(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schemaStatement *schemaast.NormalizedSchema, pointer jsontext.Pointer) (ir.TypeRef, []ir.Diagnostic) {
	return schemaRefHomed(loweringContext, types, depth, schemaStatement, pointer, annotation.OwnerUseSite)
}

// schemaRefHomed is the shared implementation of the two entry points above;
// home only reaches the two places that can hoist an annotation-holding alias.
func schemaRefHomed(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schemaStatement *schemaast.NormalizedSchema, pointer jsontext.Pointer, home annotation.Owner,
) (ir.TypeRef, []ir.Diagnostic) {
	// depth counts the active frames of this function, which is where every
	// recursive descent re-enters. Incrementing on entry and passing the result
	// down is the parameter form of a counter that used to live on a shared
	// struct, back when one held the whole compile.
	if schemaStatement == nil || schemaStatement.Form == schemaast.FormAbsent {
		// None, or a null, which states nothing: an entry written so — a
		// property, a branch, a component, items — lowers as the empty schema.
		// A keyword whose absence differs from the empty schema reads a null as
		// left out before it gets here (docs/compilers/openapi.md#null-schema).
		// It nests nothing, so the depth bound reports none at its pointer, as
		// a tuple's absent rest would otherwise draw.
		return types.PrimitiveRef(ir.PrimitiveAny), nil
	}
	if depth == TopLevelDepth {
		recordReachedSchema(loweringContext, loweringContext.DocPointer(pointer))
	}
	depth++
	if depth > maxSchemaDepth {
		return types.PrimitiveRef(ir.PrimitiveAny), []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.DegradedConstruct, pointer,
			"schema nesting exceeds %d; lowered as any", maxSchemaDepth)}
	}
	switch schemaStatement.Form {
	case schemaast.FormMalformed:
		// A mapping the parser read as false: the load phase decodes it again
		// unless it lies past refmodel.MaxRepairDepth
		// (docs/parser-library.md#failure-beneath-itself), so it says nothing of
		// the values there.
		return types.PrimitiveRef(ir.PrimitiveAny), []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.DegradedConstruct, pointer,
			"schema read as false, as the parser fails to decode a keyword beneath it under its own name "+
				"and the load phase decodes no more than %d such schemas one below another; lowered as any; "+
				"moving the schemas below it into a component reads them",
			refmodel.MaxRepairDepth)}
	case schemaast.FormFalse:
		id, diags := falseSchema(loweringContext, types, pointer)
		return ir.TypeRef{Target: id}, diags
	case schemaast.FormTrue:
		return types.PrimitiveRef(ir.PrimitiveAny), nil
	default:
		// FormObject: a schema object, which a reference site writes too.
	}
	diags := mergedPastBound(loweringContext, schemaStatement)
	if schemaStatement.Ref != nil {
		ref, refDiags := refSiteRef(loweringContext, types, schemaStatement, schemaStatement.Schema, pointer, home)
		return ref, append(diags, refDiags...)
	}
	ref, nodeDiags := schemaNode(loweringContext, types, depth, schemaStatement.Schema, pointer, home)
	return ref, append(diags, nodeDiags...)
}

// mergedPastOf keys whether mergedPastBound has reported one schema.
type mergedPastOf struct {
	schema *schemaast.Schema
}

// mergedPastBound reports each schema object of schemaStatement, its own and
// its inline allOf entries', whose `<<` merges run past
// yamltree.MergeDepthLimit (pastBoundOnce).
func mergedPastBound(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) []ir.Diagnostic {
	var diags []ir.Diagnostic
	if diagnostic, first := pastBoundOnce(loweringContext, schemaStatement.Schema); first {
		diags = append(diags, diagnostic)
	}
	for _, allOfConjunct := range schemaStatement.Entries {
		if diagnostic, first := pastBoundOnce(loweringContext, allOfConjunct.Schema); first {
			diags = append(diags, diagnostic)
		}
	}
	return diags
}

// pastBoundOnce returns the report of schema, and true the first time a run asks
// for a Truncated schema: a warning at its own pointer that it is read from the
// keys within its merges alone, so a keyword merged in past them, or one a
// source past them outranks, is not read (docs/compilers/openapi.md#references).
func pastBoundOnce(loweringContext schemactx.Context, schema *schemaast.Schema) (ir.Diagnostic, bool) {
	if !schema.Truncated {
		return ir.Diagnostic{}, false
	}
	reported := schemactx.Memoize(loweringContext, mergedPastOf{schema}, func() *bool { return new(bool) })
	if *reported {
		return ir.Diagnostic{}, false
	}
	*reported = true
	there, _ := schemactx.InDocument(loweringContext, schema.At.Doc)
	return there.DiagAt(ir.SeverityWarning, diag.DegradedConstruct, schema.At.Pointer,
		"the schema merges through `<<` deeper than %d levels and is read from the keys within them; "+
			"a keyword merged in past them, or one a source past them outranks, is not read",
		yamltree.MergeDepthLimit), true
}

// falseSchema hoists a boolean `false` schema as a closed empty model (it
// matches nothing), returning the interned ID and the one info diagnostic that
// announces it.
func falseSchema(loweringContext schemactx.Context, types *compilerkit.TypeInterner, pointer jsontext.Pointer) (ir.TypeID, []ir.Diagnostic) {
	// Captured from inside the build rather than reported around it, which keeps
	// the report tied to the node actually being constructed. Reporting eagerly
	// would be indistinguishable today — a second visit produces the identical
	// diagnostic, which Diags.Append drops — so nothing observable rests on this;
	// it is the honest place for it, not a load-bearing one.
	var diags []ir.Diagnostic
	built := internNode(loweringContext, types, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		// Kept verbatim beside the approximation, which is what
		// docs/ir/boundaries.md#degraded-constructs asks of every degraded
		// lowering that loses something, and what the composition half of this
		// same rule already did. Without it a `false` schema and a schema that
		// merely wrote `additionalProperties: false` are the same node, so
		// nothing downstream can tell "no instance" from "the empty object" —
		// the diagnostic says which one it was, but a diagnostic is not part of
		// the document.
		//
		// The key names the position rather than a keyword, because a boolean
		// schema writes none. Nothing can collide with it: a schema that is a
		// boolean has no other keywords to preserve.
		unmodeled.KeepInto(&common.Unmodeled, "openapi:schema",
			ir.RawValue("false"), ir.ReasonDegradedLowering, loweringContext.Place().At(pointer))

		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.FalseSchema, pointer,
			"boolean false schema matches nothing; lowered as a closed empty model "+
				"with the schema kept verbatim under Unmodeled"))
		return &ir.Model{TypeCommon: common, AdditionalPropertiesMode: ir.AdditionalClosed}, 0
	})
	return built.id, diags
}

// schemaNode lowers a concrete (non-reference) schema to a TypeRef, the
// schema's declaration finishing whatever node the lowering builds at pointer,
// or the home hoisted here where it lowered to a node it does not own. Its one
// caller is schemaRefHomed, the implementation of LowerTypeRef and LowerUseSiteRef, for a
// position that is no $ref site (refSiteRef takes those). A rule about the
// declaration itself is checked here, above the dispatch that picks what it
// lowers to (missingArrayItems). The findings keep their order: the schema's,
// the home's, what the position keeps beside it.
func schemaNode(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer, home annotation.Owner,
) (ir.TypeRef, []ir.Diagnostic) {
	diags := slices.Concat(missingArrayItems(loweringContext, schema, pointer), scalarChainPastBound(loweringContext, schema, pointer))
	built, target, nodeDiags, afterDiags := lowerSchemaNode(loweringContext, types, depth, schema, pointer, nodePlacement{})
	diags = append(diags, nodeDiags...)
	if built.node != nil {
		ownTarget := ir.TypeRef{Target: built.id}
		declDiags := declarationOn(loweringContext, schema, ownTarget, pointer, home, &built)
		keptDiags := keptOn(loweringContext, schema, ownTarget, pointer, &built, 0)
		settledDiags := settleNode(loweringContext, schema, ownTarget, pointer, &built)
		findings := slices.Concat(diags, settledDiags, afterDiags, declDiags, keptDiags)
		if built.pending {
			return hoistOneReference(loweringContext, types, pointer, target, home, built.node, findings)
		}
		return target, findings
	}
	diags = append(diags, afterDiags...)
	// A schema kept its unread keywords where its node was built, the only thing
	// that can say what was read. A revisit finding the own node already built
	// skips keepsAtOutcome and writes nothing. One lowering to a reference
	// built none, so it keeps them as a position lowered to one does, and that
	// answer homes an alias.
	if LoweredToOwnNode(loweringContext, pointer, target) {
		return target, diags
	}
	encoding, encDiags := restrictionEncoding(loweringContext, types, depth, schema, pointer)
	diags = append(diags, encDiags...)
	if home != annotation.OwnerTypeNode && encoding != nil {
		// The carrier holds what else the position declares; the Encoding needs
		// a node.
		return restrictedUse(loweringContext, types, target, pointer, encoding), diags
	}
	if !homesDeclaration(loweringContext, schema, target, pointer, home,
		keepsAtOutcome(loweringContext, schema, target, pointer).holdsAny() || declaresScoped(loweringContext, positionFlattenedEntries(loweringContext, schema, pointer, target))) {
		return target, append(diags, unhomedFindings(loweringContext, schema, target, pointer, home)...)
	}
	ref, homeDiags := hoistUseHome(loweringContext, types, schema, target, pointer, home, encoding)
	return ref, append(diags, homeDiags...)
}

// hoistOneReference registers typeDef, the Model the position at pointer
// composes of one reference and what is written beside it, and returns the
// reference the position resolves to: its Base where typeDef holds nothing, as
// the reference alone lowers (hoistHolding). A carrier-held or nullable use
// keeps typeDef as built: the carrier's keywords never fill its node, and a
// Base carries no null.
func hoistOneReference(loweringContext schemactx.Context, types *compilerkit.TypeInterner, pointer jsontext.Pointer, own ir.TypeRef, home annotation.Owner, typeDef ir.TypeDef,
	findings []ir.Diagnostic,
) (ir.TypeRef, []ir.Diagnostic) {
	use := own
	if model, isModel := typeDef.(*ir.Model); isModel && model.Base != nil && home == annotation.OwnerTypeNode && !own.Nullable {
		use.Target = model.Base.Target
	}
	if use.Target == own.Target {
		internNode(loweringContext, types, pointer, func(ir.TypeCommon) (ir.TypeDef, keySet) { return typeDef, 0 })
		return own, findings
	}
	_, ref, findings := hoistHolding(loweringContext, types, pointer, use, typeDef, findings)
	return ref, findings
}

// keptOn adds pending keeps on built, the node the position schema, written at
// pointer, lowered to target, sits at, what it keeps there: what a lowering to
// a reference keeps unread, but what its node's build read, and the entries its
// refinement left (keepsAtOutcome). A carrier keeps them where the position
// owns no node (KeepRefSiteKeywords).
func keptOn(loweringContext schemactx.Context, schema *schemaast.Schema, target ir.TypeRef, pointer jsontext.Pointer, built *builtPosition,
	read keySet,
) []ir.Diagnostic {
	keeps := keepsAtOutcome(loweringContext, schema, target, pointer)
	keeps.keywords = slices.DeleteFunc(keeps.keywords, read.has)
	if _, composes := built.node.(*ir.Model); composes && target.Target != built.node.Common().ID {
		// The Model composing the use is what the position lowered to, as
		// its $ref twin's own Model is.
		keeps.shape = positionShape(built.node, schema)
	}
	if !keeps.holdsAny() {
		return nil
	}
	var positionNode ir.TypeDef
	if LoweredToOwnNode(loweringContext, pointer, target) {
		positionNode = built.node
	}
	return keeps.record(loweringContext, &built.pendingKeeps, schema, pointer, positionNode, built.shape, nil)
}

// lowerSchemaNode lowers the schema itself, handling the $dynamicRef expansion
// and the oneOf/anyOf dispatch that precede structural lowering. It returns
// apart the findings reported after the position's settlement (settleNode): a
// refinement's disjoint conjuncts, an entry's dead union and the null the
// position admits.
func lowerSchemaNode(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer,
	placement nodePlacement,
) (builtPosition, ir.TypeRef, []ir.Diagnostic, []ir.Diagnostic) {
	if at, _, expanded := dynamicExpansion(loweringContext, schema, pointer); expanded {
		// The expansion settled that the target resolves, by what resolveAt
		// reads in its own document (resolvesAt), so nothing falls through: that
		// would drop the reference unrecorded, as recordUnexpandedDynamicRef
		// keeps only one that does not expand, where an empty target fails
		// irverify.
		target, _ := resolveAt(loweringContext, types, at, loweringContext.Statements().At(at))
		ref, nullDiags := schemaNullRef(loweringContext, target, schema, pointer)
		return builtPosition{}, ref, []ir.Diagnostic{dynamicExpanded(loweringContext, schema, pointer, target)}, nullDiags
	}
	if _, filtered := readLoweredUnion(loweringContext, schema).besideRest.(unionMembersFilteredByRest); placement.position == nil && filtered {
		built, diags := lowerMembersFilteredByRest(loweringContext, types, schema, pointer)
		ref, nullDiags := schemaNullRef(loweringContext, built.id, schema, pointer)
		return built, ref, diags, nullDiags
	}
	if built, ref, diags, afterDiags, lowered := lowerConjunctionUnion(loweringContext, types, depth, schema, pointer, placement); lowered {
		if placement.position == nil {
			afterDiags = append(afterDiags, diagNullRefusedTwice(loweringContext, schema, pointer)...)
		}
		return built, ref, diags, afterDiags
	}
	built, nodeDiags, afterDiags := lower(loweringContext, types, depth, schema, pointer, placement)
	if placement.position == nil {
		nodeDiags = append(nodeDiags, keepLiftedNulls(loweringContext, schema, pointer, placement.position, placement.positionPointer, &built)...)
	}
	if _, refines := decisionRefines(decisionOf(loweringContext, schema)); placement.position == nil && built.node != nil && !refines {
		// A refinement keeps them as it keeps what its conjuncts leave (keptUnion).
		nodeDiags = append(nodeDiags, keepOwnUnions(loweringContext, &built.node.Common().Unmodeled, schema, pointer)...)
	}
	if placement.position == nil {
		afterDiags = append(afterDiags, diagDeadWhereNoUnionChosen(loweringContext, schema, pointer)...)
		afterDiags = append(afterDiags, diagNullRefusedTwice(loweringContext, schema, pointer)...)
	}
	if placement.position == nil && keepsEntryUnion(loweringContext, schema) {
		if built.node == nil && !LoweredToOwnNode(loweringContext, pointer, ir.TypeRef{Target: built.id}) {
			// The rest reduced to a shared target, so an alias the position
			// owns keeps the union, as one beside the allOf is kept
			// (lowerBesideUnmodeledUnion).
			var aliasDiags []ir.Diagnostic
			built, aliasDiags = internAlias(loweringContext, types, schema, pointer, scalarBase(loweringContext, schema, built.id), nil, "")
			nodeDiags = append(nodeDiags, aliasDiags...)
		}
		afterDiags = append(afterDiags, keptEntryUnion(loweringContext, schema, pointer, built)...)
	}
	ref, nullDiags := schemaNullRef(loweringContext, built.id, schema, pointer)
	return built, ref, nodeDiags, append(afterDiags, nullDiags...)
}

// lowerConjunctionUnion lowers schema, written at pointer, where the union its
// conjunction chooses is its lowering: schema's own, or an entry's distributed
// across the composition or composed as a routed subtype's mixin. It returns
// the findings apart as lowerSchemaNode does; lowered is false where schema
// lowers by its rest (lower), as where an entry's union is kept or lowered as
// the principal.
func lowerConjunctionUnion(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer,
	placement nodePlacement,
) (built builtPosition, ref ir.TypeRef, diags, afterDiags []ir.Diagnostic, lowered bool) {
	if declaresUnion(schema) && unionLoweredAlone(loweringContext, placement.positionOrSchema(schema), schema) {
		if placement.position == nil {
			// The union's homes are decided here, the frame dispatching to it,
			// as lowerPrincipal decides an inline principal's.
			placement.homes = boundsHeldAt(loweringContext, schema, pointer)
		}
		built, ref, diags = lowerOneOfAnyOf(loweringContext, types, depth, schema, pointer, placement)
		return built, ref, diags, nil, true
	}
	if declaresUnion(schema) && (placement.position != nil || loweredUnionWrittenBy(loweringContext, schema, schema)) {
		built, diags = lowerCoDeclaredUnion(loweringContext, types, depth, schema, pointer, placement)
		ref, afterDiags = schemaNullRef(loweringContext, built.id, schema, pointer)
		return built, ref, diags, afterDiags, true
	}
	unionSite, how, ok := entryUnion(loweringContext, schema, pointer)
	if !ok {
		return builtPosition{}, ir.TypeRef{}, nil, nil, false
	}
	routedSubtype := unionIsComposed(how, composedRoutedSubtype)
	lowerUnion := lowerDistributedUnion
	if routedSubtype {
		lowerUnion = lowerSubtypeUnion
	}
	built, diags = lowerUnion(loweringContext, types, depth, schema, unionSite, pointer)
	if built.node != nil && !routedSubtype {
		// A routed subtype's mixin keeps the unions it passes over
		// (keepMixinPassedUnions).
		diags = append(diags, keepOwnUnions(loweringContext, &built.node.Common().Unmodeled, schema, pointer)...)
	}
	ref, afterDiags = schemaNullRef(loweringContext, built.id, schema, pointer)
	return built, ref, diags, afterDiags, true
}

// keepsEntryUnion reports whether an inline entry of schema's allOf writes the
// union its conjunction chooses, which the rest's node keeps
// (loweredUnionKeptReason).
func keepsEntryUnion(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	loweredUnion, ok := readConjunction(loweringContext, schema).loweredUnion()
	if !ok || loweredUnion.holder == schema {
		return false
	}
	_, kept := loweredUnionKeptReason(loweringContext, schema)
	return kept
}

// keptEntryUnion finishes built, schema's node, where an inline entry of its
// allOf writes the union its conjunction chooses and keeps it: the
// discriminator written with the union stays on the node, held to its routes,
// and the union's dead branches are reported as beside the allOf.
func keptEntryUnion(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, built builtPosition) []ir.Diagnostic {
	unionSite, lowersUnion := loweredUnionAt(loweringContext, schema, pointer)
	if !lowersUnion || !unionSite.holderIsAllOfEntry {
		return nil
	}
	besideRest := readLoweredUnion(loweringContext, schema).besideRest
	_, noneLowered := besideRest.(unionNoneLowered)
	_, alone := besideRest.(unionAlone)
	if built.node != nil && !noneLowered && !alone {
		deferDiscriminatorBesideUnion(loweringContext, schema, unionSite.holder, built.node)
	}
	switch outcome := besideRest.(type) {
	case unionKeptByRest:
		if outcome.shape == keptRestWithDeadBranch {
			return diagDeadAtUnion(loweringContext, schema, pointer, false)
		}
	case unionLeavesNoBranch:
		return diagDeadEntryUnion(loweringContext, schema, unionSite.holder, unionSite.pointer, unionSite.holderIsAllOfEntry, unionSite.deadBranchesAdmitOnlyNull, unionSite.deadRoutes, pointer, keptRestShape(built))
	case unionNoneLowered, unionAlone, unionLeavesNullAlone, unionLiftsNull, unionConjoined,
		unionMembersFilteredByRest, unionSaysNothing, unionComposedWithRest:
	default:
	}
	return nil
}

// allOfComposes reports whether schema writes an allOf that composes rather
// than refines, the one a union beside it distributes across or is kept beside.
func allOfComposes(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	if !writesConjuncts(schema) {
		return false
	}
	_, refines := decisionRefines(decisionOf(loweringContext, schema))
	return !refines
}

// lower interns the inline schema at pointer and returns its builtPosition. An
// allOf that refines decides the position
// (docs/compilers/openapi.md#allof-refinement): its principal, or where no
// entry is one, the keywords beside it as if no allOf were written, an enum or
// a const there being one of its conjuncts rather than its rival. A value set
// an inline principal writes sits at the position, as one written beside the
// allOf does, and either is typed by every conjunct (valueSetSite.valueType).
// Any other schema lowers by its dispatch (lowerDispatched). Findings reported
// after the settled ones (settleNode) are returned apart.
func lower(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer, placement nodePlacement,
) (builtPosition, []ir.Diagnostic, []ir.Diagnostic) {
	if placement.position != nil {
		// schema is the inline principal of the refinement at placement's position, a
		// wrapper's allOf being the position's conjuncts and no rival of its
		// keywords (principalDispatch).
		built, diags := lowerDispatched(loweringContext, types, depth, schema, pointer, dispatchOf(schema).besideAllOf(), placement, registeredAtBuild)
		return built, diags, nil
	}
	dispatch, picked := dispatchAt(loweringContext, schema, pointer)
	refinement, refines := refinementOf(loweringContext, schema, pointer)
	if !refines {
		// What this position composes is finished by the frame lowering it,
		// which registers it where it holds anything (schemaNode).
		built, diags := lowerDispatched(loweringContext, types, depth, schema, pointer, dispatch, placement, registeredWhenFinished)
		return built, diags, nil
	}
	// The node the position owns is reported on by the visit building it, as
	// what it keeps unread is (finishUnread); a node it does not own, by each
	// visit.
	var built builtPosition
	var diags, ownDiags []ir.Diagnostic
	switch entry, isValueSet := valueSetPrincipal(refinement); {
	case isValueSet:
		resolvePassedOverRefs(loweringContext, types, refinement.comp.entries, refinement.principal)
		built, diags, ownDiags = lowerPrincipalValueSet(loweringContext, types, schema, entry, pointer)
	case picked && refinement.sharesNoMember && dispatch.lowered == "":
		// Only $ref targets state the sets, which share no member.
		resolvePassedOverRefs(loweringContext, types, refinement.comp.entries, refinement.principal)
		built, diags = finishUnread(loweringContext, types, schema, pointer, dispatch, placement.position, placement.positionPointer, lowerRefSets(loweringContext, types, schema, pointer, refinement.admittedTogether.kinds), 0)
	case picked:
		resolvePassedOverRefs(loweringContext, types, refinement.comp.entries, refinement.principal)
		built, diags = lowerDispatched(loweringContext, types, depth, schema, pointer, dispatch, placement, registeredAtBuild)
	default:
		built, diags = lowerPrincipal(loweringContext, types, depth, schema, pointer, refinement)
	}
	var disjointDiags []ir.Diagnostic
	switch {
	case built.node != nil:
		disjointDiags = refinedDisjoint(loweringContext, schema, refinement, built.node, built.shape, built.id)
	case !LoweredToOwnNode(loweringContext, pointer, ir.TypeRef{Target: built.id}):
		disjointDiags = refinedDisjoint(loweringContext, schema, refinement, nil, "", built.id)
	}
	return built, diags, slices.Concat(ownDiags, disjointDiags)
}

// refinedDisjoint reports the refinement refined of schema whose union
// beside the allOf shares no kind with the rest (unionLeavesNoBranch), or whose
// conjuncts share no value and lowered to the value set chosen before them or
// to what the keywords beside the allOf say (contradictionShape), at schema, as
// a composition reports conjuncts sharing no value, positionNode being the node
// the position owns, nil where it owns none, and named how its builder names it
// (refinedShape).
func refinedDisjoint(loweringContext schemactx.Context, schema *schemaast.Schema, refined refinement, positionNode ir.TypeDef, named string,
	target ir.TypeID,
) []ir.Diagnostic {
	comp := refined.comp
	comp.disjoint = refinedDisjointNames(loweringContext, schema, refined)
	shape := refinedShape(loweringContext, schema, refined.comp.subject(), refined.principal, positionNode, named)
	_, leavesNoBranch := readLoweredUnion(loweringContext, schema).besideRest.(unionLeavesNoBranch)
	switch {
	case leavesNoBranch:
	case refined.contradicts:
		shape = contradictionShape(refined, schema)
	default:
		shape = unionShape(loweringContext, schema)
	}
	if shape == undecidedShape {
		// The report says what was built, not the rule that built it.
		shape = builtShape(positionNode, target)
	}
	return diagDisjointConjuncts(loweringContext, schema, comp.disjoint, comp.pointer, shape)
}

// refinedDisjointNames names the conjuncts refinedDisjoint's report of
// refined names: where its union beside the allOf leaves no branch, its
// conjuncts contradict, or an entry's union with no branch dead is the position
// (lowerOneOfAnyOf). Elsewhere it draws no report, and none are named.
func refinedDisjointNames(loweringContext schemactx.Context, schema *schemaast.Schema, refined refinement) []string {
	_, leavesNoBranch := readLoweredUnion(loweringContext, schema).besideRest.(unionLeavesNoBranch)
	switch {
	case leavesNoBranch, refined.contradicts:
	case unionPrincipal(loweringContext, schema) != nil && !slices.Contains(readLoweredUnion(loweringContext, schema).dead, true):
	default:
		return nil
	}
	names := disjointAtoms(loweringContext, schema, refinedAtoms(loweringContext, schema, refined))
	if len(names) == 0 {
		names = pairReadingOf(loweringContext, schema).apart
	}
	if len(names) == 0 && refined.contradicts {
		names = conjunctsApart(loweringContext, schema)
	}
	return names
}

// dispatchAt returns the dispatch lower lowers schema by, written at pointer,
// and false where an allOf refining it has a principal, which decides the
// position instead: the keywords beside the allOf, as if none were written, for
// one refining with none.
func dispatchAt(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) (dispatch, bool) {
	if refinement, refines := refinementOf(loweringContext, schema, pointer); refines && refinement.principal != nil {
		return dispatch{}, false
	}
	return ownDispatch(loweringContext, schema, bottomAt(loweringContext, schema)), true
}

// ownDispatch returns the dispatch among the keywords schema writes itself: its
// own (dispatchOf), that of the keywords beside a refining allOf (besideAllOf),
// or the allOf where bottom says it is the bottom (composing). It is what lower
// lowers schema by where no allOf entry decides the position (dispatchAt), so a
// reader asking ahead of the build asks it too. The caller reads bottom once
// (bottomAt) and hands it to every reader of the dispatch.
func ownDispatch(loweringContext schemactx.Context, schema *schemaast.Schema, bottom bool) dispatch {
	dispatched := dispatchOf(schema)
	_, refines := decisionRefines(decisionOf(loweringContext, schema))
	switch {
	case refines:
		return dispatched.besideAllOf()
	case bottom:
		return dispatched.composing()
	default:
		return dispatched
	}
}

// composing returns d with the allOf picked and every other family passed over,
// as an allOf whose conjuncts' kinds share none is the bottom, which no value
// set beside it decides (docs/compilers/openapi.md#allof-refinement).
func (d dispatch) composing() dispatch {
	if d.lowered == "allOf" {
		return d
	}
	return dispatch{lowered: "allOf", skipped: slices.DeleteFunc(append([]string{d.lowered}, d.skipped...), func(family string) bool { return family == "allOf" })}
}

// lowersTypeArray reports whether schema, written at pointer, lowers by its
// type list (lowerTypeList): its types are those it writes, more than one
// (typingOf), and lower picks no family. Nothing lowerSchemaNode tries first
// takes such a schema: a type is a shape, so no $dynamicRef expands and no
// union collapses beside it, and a union beside it or on an allOf entry
// distributes only over the allOf, which the dispatch picks.
func lowersTypeArray(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) bool {
	if typing := typingOf(loweringContext, schema); typing.by != byType || len(typing.types) < 2 {
		return false
	}
	dispatch, picked := dispatchAt(loweringContext, schema, pointer)
	return picked && dispatch.lowered == ""
}

// lowerDispatched lowers schema, at pointer, by the family dispatched picks,
// which takes precedence over the structural type, else by its types
// (lowerTyping). The families are conjoined where a schema writes more than
// one, so picking one is a degradation
// (docs/compilers/openapi.md#competing-keywords): the ones passed over are kept
// verbatim beside it (recordSkippedFamilies). A keyword the picked lowering
// never reads, such as `type: string` beside an allOf, is kept unread
// (finishUnread), which keeps what the build did not read.
func lowerDispatched(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer, dispatched dispatch,
	placement nodePlacement, when registration,
) (builtPosition, []ir.Diagnostic) {
	var built builtPosition
	var diags []ir.Diagnostic
	switch dispatched.lowered {
	case "const":
		built, diags = lowerConst(loweringContext, types, placedValueSet(schema, pointer, placement.position, placement.positionPointer))
	case "enum":
		built, diags = lowerEnum(loweringContext, types, placedValueSet(schema, pointer, placement.position, placement.positionPointer))
	case "allOf":
		built, diags = lowerAllOf(loweringContext, types, depth, schema, pointer, !slices.Contains(dispatched.restated, "discriminator"), dispatched.mixin, when)
	default:
		// lowered is "": the schema declares no family, or only an allOf that
		// refines with no entry deciding what the position is, so its types
		// decide.
		homes := placement.homes
		if placement.position == nil {
			homes = boundsHeldAt(loweringContext, schema, pointer)
		}
		return lowerTyping(loweringContext, types, depth, schema, pointer, dispatched, typingOfFlatSpelling(typingOf(loweringContext, schema), placement.flatSpellingType), homes, placement)
	}
	built, unreadDiags := finishUnread(loweringContext, types, schema, pointer, dispatched, placement.position, placement.positionPointer, built, 0)
	return built, slices.Concat(diags, unreadDiags)
}

// typedBy is what names the types a schema picking no family lowers by.
type typedBy uint8

const (
	// byType marks the types the schema writes, null aside.
	byType typedBy = iota + 1
	// byNull marks a type naming null alone, which leaves no type to build.
	byNull
	// byNullIntersection marks the conjuncts of an allOf admitting null alone
	// together (decision.intersectionIsNullAlone), lowering as `{type: 'null'}`
	// does.
	byNullIntersection
	// byShape marks an object, an array or both, as the schema's shape keywords
	// speak of them (untypedKinds).
	byShape
	// byConjuncts marks the primitive kinds the conjuncts of an allOf refining
	// with no principal admit (undecidedTypes), none being the top type.
	byConjuncts
)

// typing is how a schema whose dispatch picks no family lowers: the types its
// nodes are built for, one node for one type and a Union of a variant each for
// more, what names them, and whether the kind-inference policy read them.
type typing struct {
	types    []schemaast.JSONSchemaTypeName
	by       typedBy
	inferred bool
}

// top reports whether t lowers to the top type: nothing names a kind.
func (t typing) top() bool { return t.by == byConjuncts && len(t.types) == 0 }

// object reports whether t lowers to one node built for an object, a Model.
func (t typing) object() bool { return len(t.types) == 1 && t.types[0] == schemaast.KindObject }

// typingOf returns how schema lowers where its dispatch picks no family: by the
// types it writes, null aside; else, where it writes a type, as null alone
// (docs/compilers/openapi.md#null-alone); else by the kinds its shape keywords
// speak of (untypedKinds), in the order a type array listing both writes
// them; else by what the conjuncts of its allOf admit (undecidedTypes). It is
// the one reading of that: lowerTyping builds by it, and a reader asking ahead
// of the build what will sit there reads it too (nodeHomes).
func typingOf(loweringContext schemactx.Context, schema *schemaast.Schema) typing {
	if _, isNullIntersection := decisionOf(loweringContext, schema).(refinedNullIntersectionDecision); isNullIntersection {
		return typing{by: byNullIntersection}
	}
	if types := effectiveTypes(schema); len(types) > 0 {
		return typing{types: types, by: byType}
	}
	if writesType(schema) {
		return typing{by: byNull}
	}
	kinds, inferred := untypedKinds(loweringContext, schema)
	if kinds == 0 {
		return typing{types: undecidedTypes(loweringContext, schema), by: byConjuncts}
	}
	types := slices.DeleteFunc(slices.Clone(inferredKinds), func(typeName schemaast.JSONSchemaTypeName) bool { return kindsOfTypeNameOrAny(typeName)&kinds == 0 })
	return typing{types: types, by: byShape, inferred: inferred}
}

// lowerTyping lowers schema, at pointer, whose dispatch dispatched picks no
// family, by typed (typingOf): a type list by one variant per type, each
// from this same schema; one type by its structural or scalar form, an object
// or an array its shape keywords speak of marked where the kind-inference
// policy read the kind; a type naming null alone to the value set of null; and
// nothing naming a kind to the top type. The keywords the node cannot hold are
// kept beside it (finishUnread, keepUnreadAcross).
func lowerTyping(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer, dispatched dispatch, schemaTyping typing,
	homes boundHomes, placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	if len(schemaTyping.types) > 1 {
		return lowerTypeList(loweringContext, types, depth, schema, pointer, schemaTyping, placement)
	}
	var built builtPosition
	var shared keySet
	var diags []ir.Diagnostic
	switch {
	case schemaTyping.by == byNull:
		// Every type schema names is null, so its value space is null and nothing
		// else, which is no schemaless position's (docs/compilers/openapi.md#null-alone).
		site := placedValueSet(schema, pointer, placement.position, placement.positionPointer)
		built = lowerNullAlone(loweringContext, types, schema, site.nodePointer(), site.enumType(loweringContext, admitsEvery, ir.PrimitiveAny))
	case schemaTyping.by == byNullIntersection:
		built = lowerNullIntersection(loweringContext, types, schema, placement.pointer(pointer))
	case schemaTyping.top():
		built = builtPosition{id: types.PrimitiveID(ir.PrimitiveAny)}
	case schemaTyping.by == byShape && schemaTyping.object():
		// The node asserts an object, as the bounds beside it read it
		// (boundKinds): one an object does not take is kept.
		built, diags = lowerModelAt(loweringContext, types, depth, schema, pointer, pointer, lowersDiscriminator, boundKinds(loweringContext, schema), nil, nil)
	case schemaTyping.by == byShape:
		built, diags = lowerArray(loweringContext, types, depth, schema, pointer, placement.position, placement.positionPointer, placement.flattenedEntries(loweringContext, schema, pointer), homes.collection)
	default:
		built, shared, diags = lowerTyped(loweringContext, types, depth, schema, pointer, schemaTyping.types[0], homes, placement)
	}
	if schemaTyping.inferred && built.node != nil {
		markKindInferred(built.node)
	}
	built, unreadDiags := finishUnread(loweringContext, types, schema, pointer, dispatched, placement.position, placement.positionPointer, built, shared)
	return built, slices.Concat(diags, unreadDiags)
}

// lowerTyped dispatches a single-typed schema to its structural or scalar form
// and returns what a lowering to a shared primitive read.
func lowerTyped(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer, kind schemaast.JSONSchemaTypeName,
	homes boundHomes, placement nodePlacement,
) (builtPosition, keySet, []ir.Diagnostic) {
	switch kind {
	case schemaast.KindObject:
		// An object composes, so no refinement's principal reaches here.
		built, diags := lowerModelAt(loweringContext, types, depth, schema, pointer, pointer, lowersDiscriminator, kindObject, nil, nil)
		return built, 0, diags
	case schemaast.KindArray:
		built, diags := lowerArray(loweringContext, types, depth, schema, pointer, placement.position, placement.positionPointer, placement.flattenedEntries(loweringContext, schema, pointer), homes.collection)
		return built, 0, diags
	default:
		return scalarTypeID(loweringContext, types, depth, schema, kind, pointer, homes, placement)
	}
}

// familyOrder is the order lower() tries the keyword families that outrank the
// structural type, and dispatchOf is the sole reader of it. First match wins, so
// a schema declaring more than one of them lowers as the first and passes over
// the rest — which is why the two are derived together rather than separately.
var familyOrder = []string{"const", "enum", "allOf"}

// declaresFamily reports whether schema declares the named family. It is the
// single definition of each family's guard: lower() lowers what dispatchOf
// picks and recordSkippedFamilies keeps what the same walk passed over, so the
// one picked and the ones passed over can never be read off two tests that
// disagree. A name it does not know declares nothing, rather than falling
// through to another family's guard: a familyOrder entry added without a case
// here would otherwise report whichever guard the default happened to hold,
// picking that name on schemas that never wrote it.
func declaresFamily(schema *schemaast.Schema, family string) bool {
	switch family {
	case "const":
		return schema.Const() != nil
	case "enum":
		return enumWritten(schema)
	case "allOf":
		return writesConjuncts(schema)
	default:
		return false
	}
}

// enumWritten reports whether schema writes `enum` at all, an empty member list
// included. `enum: []` is legal JSON Schema and fixes the value space to the
// empty set, so it declares one as a populated list does; testing len > 0
// instead would widen the position to whatever its siblings admit, in silence
// (GitHub #278).
//
// Nilness is what the parser keeps: an absent keyword leaves the field nil, an
// empty list leaves it non-nil. A member list the model layer could not parse
// reads as absent, which is a document the loader already refuses.
func enumWritten(schema *schemaast.Schema) bool {
	return schema.Enum() != nil
}

// dispatch records how lower() resolved a schema's competing keyword families:
// the one it lowered, and the ones it passed over. lowered is "" when the
// schema declares none of them and the type set decides the lowering instead.
// restated names the keywords a union's branches all restate
// (keywordsBranchesRestate), which the position consumes though its node has no
// field for them.
type dispatch struct {
	lowered  string
	skipped  []string
	restated []string
	// mixin is the union a routed subtype composes (lowerSubtypeUnion), which
	// the build of its model mints, nil where the position composes none.
	mixin *loweredUnionSite
}

// handled returns the keys of readDomain the dispatch accounted for: the
// families it passed over, which recordSkippedFamilies keeps, and the keywords
// the branches say.
func (d dispatch) handled() keySet {
	return keySetOf(d.skipped...) | keySetOf(d.restated...)
}

// besideAllOf returns the dispatch lower() makes of the keywords beside a
// schema's allOf, d being that schema's own: the one of a schema writing no
// allOf, as a refinement whose principal is no entry lowers. allOf is the last
// of familyOrder, so it wins only where no other family is written.
func (d dispatch) besideAllOf() dispatch {
	out := dispatch{skipped: slices.DeleteFunc(slices.Clone(d.skipped), func(family string) bool { return family == "allOf" })}
	if d.lowered != "allOf" {
		out.lowered = d.lowered
	}
	return out
}

// dispatchOf picks the family lower() lowers and collects the rest. A schema
// declaring none leaves lowered empty and skipped nil.
//
// familyOrder, declaresFamily and lowerDispatched's switch must name the same
// families. A name declaresFamily does not know is never picked, and a family
// passed over reaches recordSkippedFamilies whether or not lowerDispatched can
// lower it, but a family picked that lowerDispatched has no arm for is neither
// lowered nor skipped: the switch falls through to the type-set arms and drops
// the keyword in silence (GitHub #35). Adding a family means adding all three.
func dispatchOf(schema *schemaast.Schema) dispatch {
	var dispatched dispatch
	for _, family := range familyOrder {
		if !declaresFamily(schema, family) {
			continue
		}
		if dispatched.lowered == "" {
			dispatched.lowered = family
			continue
		}
		dispatched.skipped = append(dispatched.skipped, family)
	}
	return dispatched
}

// recordSkippedFamilies keeps verbatim on unmodeled, typeDef's map, nil for an
// entry owning no node, the keyword families lower()'s dispatch passed over,
// and reports them once.
//
// JSON Schema conjoins keywords, so `{const: a, enum: [a, b]}` admits a alone.
// The IR has no intersection combinator
// (docs/ir/boundaries.md#deliberate-exclusions), so only one family can be the
// value, the one passed over kept beside it
// (docs/compilers/openapi.md#competing-keywords).
//
// It reports what it stored (keepConjuncts), never what it was handed, each
// report paired with its family's key, the first stored's for all. An allOf
// whose conjuncts share no value draws its warning, stored or not.
func recordSkippedFamilies(loweringContext schemactx.Context, typeDef ir.TypeDef, keptMap *ir.Unmodeled, schema *schemaast.Schema, dispatched dispatch,
	pointer jsontext.Pointer,
) unmodeled.KeptReports {
	if len(dispatched.skipped) == 0 {
		return nil
	}
	var reports unmodeled.KeptReports
	written := make([]string, 0, len(dispatched.skipped))
	named := make([]string, 0, len(dispatched.skipped))
	apart := dispatched.lowered == "const" && emptySetNode(typeDef) && constEnumDisjointAt(loweringContext, schema)
	for _, keyword := range dispatched.skipped {
		if keyword == "enum" && dispatched.lowered == "const" && constEnumOverlapOf(loweringContext, schema) == constBesideEmptyEnum {
			// The empty enum is the node the const lowered to (lowerConst).
			continue
		}
		if apart && keyword == "enum" {
			reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", keyword), keepSetApart(loweringContext, typeDef, keptMap, schema, pointer)...)...)
			continue
		}
		if keyword == "allOf" {
			conjuncts, as, keptDiags := keepConjuncts(loweringContext, keptMap, schema, pointer)
			reports = append(reports, unmodeled.ReportsOf("", keptDiags...)...)
			written, named = append(written, conjuncts...), append(named, as...)
			continue
		}
		stored, storedDiags := keepSchemaKeyword(loweringContext, keptMap, schema, keyword,
			ir.ReasonDegradedLowering, pointer)
		reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", keyword), storedDiags...)...)
		if stored {
			written, named = append(written, keyword), append(named, keyword)
		}
	}
	// The bottom, which keeps every keyword, reports them in its one warning
	// (composeBottom).
	if len(written) > 0 && (dispatched.lowered != "allOf" || !bottomAt(loweringContext, schema)) {
		reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", written[0]), loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
			"this position declares %s beside its %s, and JSON Schema conjoins them where only "+
				"one can be the value; it lowered as the %s, with %s kept verbatim under Unmodeled",
			diag.Series(written), dispatched.lowered, dispatched.lowered, diag.Series(named)))...)
	}
	if !slices.Contains(dispatched.skipped, "allOf") {
		return reports
	}
	// An allOf that refines is no rival of the value set (lower), so one passed
	// over composes, and its conjuncts may share no value, as they are read where
	// it wins (lowerAllOf), whether or not the allOf could be kept.
	comp := readAllOf(loweringContext, schema, pointer)
	return append(reports, unmodeled.ReportsOf("", diagDisjointConjuncts(loweringContext, schema, comp.disjoint, comp.pointer, "its "+dispatched.lowered)...)...)
}

// constEnumDisjointAt reports whether the const and the enum schema writes
// share no member, and the node they lower to admits no value
// (constEnumOverlapOf).
func constEnumDisjointAt(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	apart := constEnumOverlapOf(loweringContext, schema)
	return apart == constEnumEmpty || apart == constEnumBottom
}

// emptySetNode reports whether typeDef admits no value: a closed Enum with no
// member, or the closed Model with no member a false schema lowers to.
func emptySetNode(typeDef ir.TypeDef) bool {
	switch node := typeDef.(type) {
	case *ir.Enum:
		return node.Closed && len(node.Members) == 0
	case *ir.Model:
		return node.AdditionalPropertiesMode == ir.AdditionalClosed && len(node.Properties) == 0
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return false
}

// keepSetApart keeps verbatim the enum schema writes beside a const sharing no
// member with it, which the dispatch passed over, and reports that no instance
// satisfies schema: typeDef admits no value, so it holds the members of neither
// set (docs/compilers/openapi.md#enum-const).
func keepSetApart(loweringContext schemactx.Context, typeDef ir.TypeDef, keptMap *ir.Unmodeled, schema *schemaast.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	_, diags := keepSchemaKeyword(loweringContext, keptMap, schema, "enum", ir.ReasonDegradedLowering, pointer)
	shape := "a closed enum with no member"
	if isKind(typeDef, ir.KindModel) {
		shape = "the closed model with no member a false schema lowers to"
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, pointer,
		"the const and enum this schema writes share no member, so no instance satisfies it; it lowered as %s, "+
			"which holds the members of neither", shape))
}

// writesType reports whether schema writes a type. A YAML null, which the
// parser reads as a type spelled ""
// (docs/parser-library.md#null-type-is-empty), declares none: `type: null` is
// the keyword left out, unlike `type: "null"`
// (docs/compilers/openapi.md#null-keywords).
func writesType(schema *schemaast.Schema) bool {
	return slices.ContainsFunc(schema.Types(), func(jsonSchemaTypeName schemaast.JSONSchemaTypeName) bool { return jsonSchemaTypeName != "" })
}

// effectiveTypes returns a schema's declared types with the JSON Schema "null"
// member removed, and any null that declares none (writesType); nullability is
// normalized onto the TypeRef, not the type set.
func effectiveTypes(schema *schemaast.Schema) []schemaast.JSONSchemaTypeName {
	types := schema.Types()
	out := make([]schemaast.JSONSchemaTypeName, 0, len(types))
	for _, jsonSchemaTypeName := range types {
		if jsonSchemaTypeName == schemaast.KindNull || jsonSchemaTypeName == "" {
			continue
		}
		out = append(out, jsonSchemaTypeName)
	}
	return out
}

// nullableTrue reports whether schema's `nullable` reads true whatever the
// dialect defines, as a policy reads a 3.0 keyword in a 3.1 schema: the model's
// true states it only where the key schema lists is a boolean, never a string
// the model decodes as true, such as "yes" (docs/compilers/openapi.md#nullable,
// GitHub
// #2007). The key is the node the model read, as the statement lists no
// other (schemaast.Schema.Truncated).
func nullableTrue(schema *schemaast.Schema) bool {
	if schema == nil || schema.Kinds == nil || schema.Kinds.Nullable == nil || !*schema.Kinds.Nullable {
		return false
	}
	key, _ := schema.Key("nullable")
	written, err := value.Classify(key.Node)
	return err == nil && written.Kind == value.ScalarBool
}

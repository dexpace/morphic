// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"context"
	"encoding/json/jsontext"
	"iter"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable/typed"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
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
func LowerComponentSchemas(ctx context.Context, loweringContext lowering.Ctx, types *compile.Types,
	schemas iter.Seq2[string, *statement.Statement],
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	// The declared-name index the $ref and discriminator-mapping resolutions read
	// arrives with the context (lowering.Loaded), so a component declared later
	// in the document is already a valid target here regardless of source order.
	for name, schemaStatement := range schemas {
		if ctx.Err() != nil {
			return diags
		}
		diags = append(diags, lowerComponentSchema(loweringContext, types, schemaStatement, ids.Ptr("components", "schemas", name))...)
	}
	return diags
}

// lowerComponentSchema lowers one named component schema and guarantees a node
// is registered at the component's own TypeID even when its body reduces to a
// shared primitive/any or aliases another type. Without this, a component like
// `MyId: {type: string, format: uuid}` would leave nothing at its component
// pointer and every $ref to it would dangle (invariants 1 and 2).
func lowerComponentSchema(loweringContext lowering.Ctx, types *compile.Types, schemaStatement *statement.Statement, pointer jsontext.Pointer) []ir.Diagnostic {
	schemaPositionAnnotationSources := annotation.At(schemaStatement)
	ref, diags := Ref(loweringContext, types, TopLevelDepth, schemaStatement, pointer)
	// A body that lowered to the component's own node needs no alias, and its
	// annotations were attached where it was lowered.
	if LoweredToOwnNode(loweringContext, pointer, ref) {
		return diags
	}
	// This node is the first the pointer owns, so the annotations schemaBody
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

// Ref is the schema entry point for a position no carrier holds — items, a
// catch-all, a media type, a union branch — and CarriedRef the one for a
// property, header or parameter. Either yields a TypeRef into the type
// registry, normalizes the two nullability dialects onto the single IR bit, and
// never lowers a $ref target from the reference site.
//
// It defaults to annotation.HomeOwnNode deliberately: a position added later
// inherits the lossless behaviour, and only a caller that can prove it already
// carries the annotations opts out through CarriedRef.
func Ref(loweringContext lowering.Ctx, types *compile.Types, depth int, schemaStatement *statement.Statement, pointer jsontext.Pointer) (ir.TypeRef, []ir.Diagnostic) {
	return schemaRefHomed(loweringContext, types, depth, schemaStatement, pointer, annotation.HomeOwnNode)
}

// CarriedRef lowers a schema whose annotations the calling position
// already carries — a model property, a header, a parameter. Those callers
// copy the declaration onto their own ir.Property/ir.Parameter, so the pointer
// must not also hoist a node to hold it: one home per declaration.
func CarriedRef(loweringContext lowering.Ctx, types *compile.Types, depth int, schemaStatement *statement.Statement, pointer jsontext.Pointer) (ir.TypeRef, []ir.Diagnostic) {
	return schemaRefHomed(loweringContext, types, depth, schemaStatement, pointer, annotation.HomeCarrier)
}

// schemaRefHomed is the shared body of the two entry points above; home only
// reaches the two places that can hoist an annotation-holding alias.
func schemaRefHomed(loweringContext lowering.Ctx, types *compile.Types, depth int, schemaStatement *statement.Statement, pointer jsontext.Pointer, home annotation.Home,
) (ir.TypeRef, []ir.Diagnostic) {
	// depth counts the active frames of this function, which is where every
	// recursive descent re-enters. Incrementing on entry and passing the result
	// down is the parameter form of a counter that used to live on a shared
	// struct, back when one held the whole compile.
	if schemaStatement == nil || schemaStatement.Truth == statement.Unwritten {
		// None, or a null, which states nothing: an entry written so — a
		// property, a branch, a component, items — lowers as the empty schema.
		// A keyword whose absence differs from the empty schema reads a null as
		// left out before it gets here (docs/compilers/openapi.md#null-schema).
		// It nests nothing, so the depth bound reports none at its pointer, as
		// a tuple's absent rest would otherwise draw.
		return types.PrimitiveRef(ir.PrimitiveAny), nil
	}
	if depth == TopLevelDepth {
		recordReachedSchema(loweringContext, loweringContext.Position(pointer))
	}
	depth++
	if depth > maxSchemaDepth {
		return types.PrimitiveRef(ir.PrimitiveAny), []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.DegradedConstruct, pointer,
			"schema nesting exceeds %d; lowered as any", maxSchemaDepth)}
	}
	switch schemaStatement.Truth {
	case statement.Unread:
		// A mapping the parser read as false: the load phase decodes it again
		// unless it lies past typed.MaxMends
		// (docs/parser-library.md#failure-beneath-itself), so it says nothing of
		// the values there.
		return types.PrimitiveRef(ir.PrimitiveAny), []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.DegradedConstruct, pointer,
			"schema read as false, as the parser fails to decode a keyword beneath it under its own name "+
				"and the load phase decodes no more than %d such schemas one below another; lowered as any; "+
				"moving the schemas below it into a component reads them",
			typed.MaxMends)}
	case statement.Nothing:
		id, diags := falseSchema(loweringContext, types, pointer)
		return ir.TypeRef{Target: id}, diags
	case statement.Anything:
		return types.PrimitiveRef(ir.PrimitiveAny), nil
	default:
		// Stated: a schema object, which a reference site writes too.
	}
	diags := mergedPastBound(loweringContext, schemaStatement)
	if schemaStatement.Ref != nil {
		ref, refDiags := refSiteRef(loweringContext, types, schemaStatement, schemaStatement.Schema, pointer, home)
		return ref, append(diags, refDiags...)
	}
	ref, bodyDiags := schemaBody(loweringContext, types, depth, schemaStatement.Schema, pointer, home)
	return ref, append(diags, bodyDiags...)
}

// mergedPastOf keys whether mergedPastBound has reported one schema.
type mergedPastOf struct {
	schema *statement.Schema
}

// mergedPastBound reports each schema object of schemaStatement, its own and
// its inline allOf entries', whose `<<` merges run past
// nodeview.MergeDepthLimit (pastBoundOnce).
func mergedPastBound(loweringContext lowering.Ctx, schemaStatement *statement.Statement) []ir.Diagnostic {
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
func pastBoundOnce(loweringContext lowering.Ctx, schema *statement.Schema) (ir.Diagnostic, bool) {
	if !schema.Truncated {
		return ir.Diagnostic{}, false
	}
	reported := lowering.ReadOncePerRun(loweringContext, mergedPastOf{schema}, func() *bool { return new(bool) })
	if *reported {
		return ir.Diagnostic{}, false
	}
	*reported = true
	there, _ := lowering.InDocument(loweringContext, schema.At.Doc)
	return there.DiagAt(ir.SeverityWarning, diag.DegradedConstruct, schema.At.Pointer,
		"the schema merges through `<<` deeper than %d levels and is read from the keys within them; "+
			"a keyword merged in past them, or one a source past them outranks, is not read",
		nodeview.MergeDepthLimit), true
}

// falseSchema hoists a boolean `false` schema as a closed empty model (it
// matches nothing), returning the interned ID and the one info diagnostic that
// announces it.
func falseSchema(loweringContext lowering.Ctx, types *compile.Types, pointer jsontext.Pointer) (ir.TypeID, []ir.Diagnostic) {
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
		annotation.KeepInto(&common.Unmodeled, "openapi:schema",
			ir.RawValue("false"), ir.ReasonDegradedLowering, loweringContext.Place().At(pointer))

		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.FalseSchema, pointer,
			"boolean false schema matches nothing; lowered as a closed empty model "+
				"with the schema kept verbatim under Unmodeled"))
		return &ir.Model{TypeCommon: common, Additional: ir.AdditionalClosed}, 0
	})
	return built.id, diags
}

// schemaBody lowers a concrete (non-reference) schema body to a TypeRef, the
// schema's declaration finishing whatever node the lowering builds at pointer,
// or the home hoisted here where it lowered to a node it does not own. Its one
// caller is schemaRefHomed, the body of Ref and CarriedRef, for a position that
// is no $ref site (refSiteRef takes those). A rule about the declaration itself
// is checked here, above the dispatch that picks what it lowers to
// (missingArrayItems). The findings keep their order: the body's, the home's,
// what the position keeps beside it.
func schemaBody(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer, home annotation.Home,
) (ir.TypeRef, []ir.Diagnostic) {
	diags := slices.Concat(missingArrayItems(loweringContext, schema, pointer), scalarChainPastBound(loweringContext, schema, pointer))
	built, target, bodyDiags, afterDiags := lowerSchemaBody(loweringContext, types, depth, schema, pointer, nodePlacement{})
	diags = append(diags, bodyDiags...)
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
	// A body kept its unread keywords where its node was built, the only thing
	// that can say what was read. A revisit finding the own node already built
	// skips keepsAtOutcome and writes nothing. One lowering to a reference
	// built none, so it keeps them as a position lowered to one does, and that
	// answer homes an alias.
	if LoweredToOwnNode(loweringContext, pointer, target) {
		return target, diags
	}
	enc, encDiags := restrictionEncoding(loweringContext, types, depth, schema, pointer)
	diags = append(diags, encDiags...)
	if home != annotation.HomeOwnNode && enc != nil {
		// The carrier holds what else the position declares; the Encoding needs
		// a node.
		return restrictedUse(loweringContext, types, target, pointer, enc), diags
	}
	if !homesDeclaration(loweringContext, schema, target, pointer, home,
		keepsAtOutcome(loweringContext, schema, target, pointer).holdsAny() || declaresScoped(loweringContext, positionFlattenedEntries(loweringContext, schema, pointer, target))) {
		return target, append(diags, unhomedFindings(loweringContext, schema, target, pointer, home)...)
	}
	ref, homeDiags := hoistUseHome(loweringContext, types, schema, target, pointer, home, enc)
	return ref, append(diags, homeDiags...)
}

// hoistOneReference registers typeDef, the finished Model the position written
// at pointer composes of one reference and what is written beside it
// (composesOneReference), where it holds anything (hoistHolding), and returns
// the reference the position resolves to: own, typeDef's, or where typeDef
// holds nothing the one its Base names, as the reference alone lowers, its
// findings remaining. It is registered as built where a carrier holds the
// position (home), whose own node the carrier's keywords never fill, where the
// use admits null, which a Base does not carry, and where it is no Model naming
// a Base.
func hoistOneReference(loweringContext lowering.Ctx, types *compile.Types, pointer jsontext.Pointer, own ir.TypeRef, home annotation.Home, typeDef ir.TypeDef,
	findings []ir.Diagnostic,
) (ir.TypeRef, []ir.Diagnostic) {
	use := own
	if model, isModel := typeDef.(*ir.Model); isModel && model.Base != nil && home == annotation.HomeOwnNode && !own.Nullable {
		use.Target = model.Base.Target
	}
	if use.Target == own.Target {
		internNode(loweringContext, types, pointer, func(ir.TypeCommon) (ir.TypeDef, keySet) { return typeDef, 0 })
		return own, findings
	}
	_, ref, findings := hoistHolding(loweringContext, types, pointer, use, typeDef, findings)
	return ref, findings
}

// keptOn adds pending keeps on built, the node the position s, written at
// pointer, lowered to target, sits at, what it keeps there: what a lowering to
// a reference keeps unread, but what its node's build read, and the entries its
// refinement left (keepsAtOutcome). A carrier keeps them where the position
// owns no node (KeepRefSiteKeywords).
func keptOn(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer, built *builtPosition,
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

// lowerSchemaBody lowers the body itself, handling the $dynamicRef expansion and
// the oneOf/anyOf dispatch that precede structural lowering. It returns the
// body's findings, and apart those reported after what an inline principal's
// readers keep once the position has written (settleNode): a
// refinement's disjoint conjuncts, an entry's dead union and the null the
// position admits.
func lowerSchemaBody(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer,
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
	if placement.position == nil && readLoweredUnion(loweringContext, schema).besideRest == unionMembersFilteredByRest {
		built, diags := lowerMembersFilteredByRest(loweringContext, types, schema, pointer, placement)
		ref, nullDiags := schemaNullRef(loweringContext, built.id, schema, pointer)
		return built, ref, diags, nullDiags
	}
	if built, ref, diags, afterDiags, lowered := lowerConjunctionUnion(loweringContext, types, depth, schema, pointer, placement); lowered {
		if placement.position == nil {
			afterDiags = append(afterDiags, diagNullRefusedTwice(loweringContext, schema, pointer)...)
		}
		return built, ref, diags, afterDiags
	}
	built, bodyDiags, afterDiags := lower(loweringContext, types, depth, schema, pointer, placement)
	if placement.position == nil {
		bodyDiags = append(bodyDiags, keepLiftedNulls(loweringContext, schema, pointer, placement, &built)...)
	}
	if placement.position == nil && built.node != nil && !decisionOf(loweringContext, schema).refines() {
		// A refinement keeps them as it keeps what its conjuncts leave (keptUnion).
		bodyDiags = append(bodyDiags, keepOwnUnions(loweringContext, &built.node.Common().Unmodeled, schema, pointer)...)
	}
	if placement.position == nil {
		afterDiags = append(afterDiags, diagDeadWhereNoUnionChosen(loweringContext, schema, pointer)...)
		afterDiags = append(afterDiags, diagNullRefusedTwice(loweringContext, schema, pointer)...)
	}
	if placement.position == nil && keepsEntryUnion(loweringContext, schema) {
		if built.node == nil && !LoweredToOwnNode(loweringContext, pointer, ir.TypeRef{Target: built.id}) {
			// The body reduced to a shared target, so an alias the position
			// owns keeps the union, as one beside the allOf is kept
			// (lowerBesideUnmodeledUnion).
			var aliasDiags []ir.Diagnostic
			built, aliasDiags = internAlias(loweringContext, types, schema, pointer, scalarBase(loweringContext, schema, placement, built.id), placement)
			bodyDiags = append(bodyDiags, aliasDiags...)
		}
		afterDiags = append(afterDiags, keptEntryUnion(loweringContext, schema, pointer, built)...)
	}
	ref, nullDiags := schemaNullRef(loweringContext, built.id, schema, pointer)
	return built, ref, bodyDiags, append(afterDiags, nullDiags...)
}

// lowerConjunctionUnion lowers the union schema's conjunction chooses
// (readConjunction), written at pointer, where its lowering is the union's:
// schema's own, lowered as its union reading says (readLoweredUnion), or
// schema as the principal its position's conjunction chooses alone
// (lowerCoDeclaredUnion); an entry's distributed across the rest of the
// composition (lowerDistributedUnion), or composed as a routed subtype's mixin
// (lowerSubtypeUnion). It returns the findings apart as lowerSchemaBody does.
// lowered is false where schema lowers by its body (lower), an entry's union
// kept as its position's conjunction says (keptEntryUnion) or lowered as the
// principal.
func lowerConjunctionUnion(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer,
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
	lowerUnion := lowerDistributedUnion
	if how == unionRoutedSubtype {
		lowerUnion = lowerSubtypeUnion
	}
	built, diags = lowerUnion(loweringContext, types, depth, schema, unionSite, pointer)
	if built.node != nil && how != unionRoutedSubtype {
		// A routed subtype's mixin keeps the unions it passes over
		// (keepMixinPassedUnions).
		diags = append(diags, keepOwnUnions(loweringContext, &built.node.Common().Unmodeled, schema, pointer)...)
	}
	ref, afterDiags = schemaNullRef(loweringContext, built.id, schema, pointer)
	return built, ref, diags, afterDiags, true
}

// keepsEntryUnion reports whether an inline entry of schema's allOf writes the
// union its conjunction chooses, which the body's node keeps
// (loweredUnionKeptReason).
func keepsEntryUnion(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	loweredUnion, ok := readConjunction(loweringContext, schema).loweredUnion()
	if !ok || loweredUnion.holder == schema {
		return false
	}
	_, kept := loweredUnionKeptReason(loweringContext, schema)
	return kept
}

// keptEntryUnion finishes built, the node schema, written at pointer, lowered
// to by its body, where an inline entry of its allOf writes the union its
// conjunction chooses and keeps it (entryKeeps): the discriminator written
// with the union stays on that node, held to its routes as one beside a kept
// union is, and the union's dead branches are reported as beside the allOf.
func keptEntryUnion(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, built builtPosition) []ir.Diagnostic {
	unionSite, lowersUnion := loweredUnionAt(loweringContext, schema, pointer)
	if !lowersUnion || !unionSite.holderIsAllOfEntry {
		return nil
	}
	besideRest := readLoweredUnion(loweringContext, schema).besideRest
	if built.node != nil && besideRest != unionNoneLowered && besideRest != unionAlone {
		deferDiscriminatorBesideUnion(loweringContext, schema, unionSite.holder, built.node)
	}
	switch besideRest {
	case unionKeptWithDeadBranch:
		return diagDeadAtUnion(loweringContext, schema, pointer, false)
	case unionLeavesNoBranch:
		return diagDeadEntryUnion(loweringContext, schema, unionSite, pointer, keptBodyShape(built))
	default:
		return nil
	}
}

// allOfComposes reports whether schema writes an allOf that composes rather
// than refines, the one a union beside it distributes across or is kept beside.
func allOfComposes(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	if !writesConjuncts(schema) {
		return false
	}
	return !decisionOf(loweringContext, schema).refines()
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
func lower(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer, placement nodePlacement,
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
		// which registers it where it holds anything (schemaBody).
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
		resolvePassedOverRefs(loweringContext, types, refinement)
		built, diags, ownDiags = lowerPrincipalValueSet(loweringContext, types, schema, entry, pointer)
	case picked && refinement.sharesNoMember && dispatch.lowered == "":
		// Only $ref targets state the sets, which share no member.
		resolvePassedOverRefs(loweringContext, types, refinement)
		built, diags = finishUnread(loweringContext, types, schema, pointer, dispatch, placement, lowerRefSets(loweringContext, types, schema, pointer, refinement.admittedTogether), 0)
	case picked:
		resolvePassedOverRefs(loweringContext, types, refinement)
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

// refinedDisjoint reports the refinement refinementValue of schema whose union
// beside the allOf shares no kind with the rest (unionLeavesNoBranch), or whose
// conjuncts share no value and lowered to the value set chosen before them or
// to what the keywords beside the allOf say (contradictionShape), at schema, as
// a composition reports conjuncts sharing no value, positionNode being the node
// the position owns, nil where it owns none, and held how its builder names it
// (refinedShape).
func refinedDisjoint(loweringContext lowering.Ctx, schema *statement.Schema, refinementValue refinement, positionNode ir.TypeDef, named string,
	target ir.TypeID,
) []ir.Diagnostic {
	comp := refinementValue.comp
	comp.disjoint = refinedDisjointNames(loweringContext, schema, refinementValue)
	shape := refinedShape(loweringContext, schema, refinementValue.comp, refinementValue.principal, positionNode, named)
	switch {
	case readLoweredUnion(loweringContext, schema).besideRest == unionLeavesNoBranch:
	case refinementValue.contradicts:
		shape = contradictionShape(refinementValue, schema)
	default:
		shape = unionShape(loweringContext, schema)
	}
	if shape == undecidedShape {
		// The report says what was built, not the rule that built it.
		shape = builtShape(positionNode, target)
	}
	return diagDisjointConjuncts(loweringContext, schema, comp, shape)
}

// refinedDisjointNames names the conjuncts the report of refinementValue,
// schema's refinement, names (refinedDisjoint), and none where it draws no
// report: where no union beside the allOf shares no kind with the rest, the
// conjuncts do not contradict, and no union an entry writes is the position
// with no branch dead, a pair the position lowers as its entry's union being
// read as one beside the allOf (lowerOneOfAnyOf).
func refinedDisjointNames(loweringContext lowering.Ctx, schema *statement.Schema, refinementValue refinement) []string {
	switch {
	case readLoweredUnion(loweringContext, schema).besideRest == unionLeavesNoBranch, refinementValue.contradicts:
	case unionPrincipal(loweringContext, schema) != nil && !slices.Contains(readLoweredUnion(loweringContext, schema).dead, true):
	default:
		return nil
	}
	names := disjointAtoms(loweringContext, schema, refinedAtoms(loweringContext, schema, refinementValue))
	if len(names) == 0 {
		names = pairReadingOf(loweringContext, schema).apart
	}
	if len(names) == 0 && refinementValue.contradicts {
		names = conjunctsApart(loweringContext, schema)
	}
	return names
}

// dispatchAt returns the dispatch lower lowers s by, written at pointer, and
// false where an allOf refining it has a principal, which decides the position
// instead: the keywords beside the allOf, as if none were written, for one
// refining with none.
func dispatchAt(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) (dispatch, bool) {
	if refinement, refines := refinementOf(loweringContext, schema, pointer); refines && refinement.principal != nil {
		return dispatch{}, false
	}
	return ownDispatch(loweringContext, schema, bottomAt(loweringContext, schema)), true
}

// ownDispatch returns the dispatch among the keywords schema writes itself: its
// own (dispatchOf), or, where its allOf refines, that of the keywords beside
// the allOf, as if none were written (besideAllOf), or, where bottom says its
// allOf is the bottom, the allOf (composing). It is what lower lowers schema
// by where no entry of the allOf decides the position (dispatchAt), so a
// reader asking ahead of the build what those keywords build asks it too
// (boundsHeldAt, lowersTypeArray). The caller reads bottom once, before it
// (bottomAt), and hands it to every reader of the dispatch.
func ownDispatch(loweringContext lowering.Ctx, schema *statement.Schema, bottom bool) dispatch {
	dispatchValue := dispatchOf(schema)
	switch {
	case decisionOf(loweringContext, schema).refines():
		return dispatchValue.besideAllOf()
	case bottom:
		return dispatchValue.composing()
	default:
		return dispatchValue
	}
}

// composing returns d with the allOf winning, every other family it picked
// or passed over kept beside it, as where the conjuncts' kinds share none the
// allOf is the bottom, which no value set beside it decides
// (docs/compilers/openapi.md#allof-refinement).
func (d dispatch) composing() dispatch {
	if d.lowered == "allOf" {
		return d
	}
	return dispatch{lowered: "allOf", skipped: slices.DeleteFunc(append([]string{d.lowered}, d.skipped...), func(family string) bool { return family == "allOf" })}
}

// lowersTypeArray reports whether s, written at pointer, lowers by its type list
// (lowerTypeList): its types are those it writes, more than one (typingOf), and
// lower picks no family. Nothing lowerSchemaBody tries first takes such a
// schema: a type is a shape, so no $dynamicRef expands and no union collapses
// beside it, and a union beside it or on an allOf entry distributes only over
// the allOf, which the dispatch picks.
func lowersTypeArray(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) bool {
	if typing := typingOf(loweringContext, schema); typing.by != byType || len(typing.types) < 2 {
		return false
	}
	dispatch, picked := dispatchAt(loweringContext, schema, pointer)
	return picked && dispatch.lowered == ""
}

// lowerDispatched lowers schema, at pointer, by the family dispatchValue picks,
// which takes precedence over the structural type, else by its types
// (lowerTyping). The families are conjoined where a schema writes more than
// one, so picking one is a degradation
// (docs/compilers/openapi.md#competing-keywords): the ones passed over are kept
// verbatim beside it (recordSkippedFamilies). A keyword the picked lowering
// never reads, such as `type: string` beside an allOf, is kept unread
// (finishUnread), which keeps what the build did not read.
func lowerDispatched(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer, dispatchValue dispatch,
	placement nodePlacement, when registration,
) (builtPosition, []ir.Diagnostic) {
	var built builtPosition
	var diags []ir.Diagnostic
	switch dispatchValue.lowered {
	case "const":
		built, diags = lowerConst(loweringContext, types, placedValueSet(schema, pointer, placement))
	case "enum":
		built, diags = lowerEnum(loweringContext, types, placedValueSet(schema, pointer, placement))
	case "allOf":
		built, diags = lowerAllOf(loweringContext, types, depth, schema, pointer, !slices.Contains(dispatchValue.restated, "discriminator"), dispatchValue.mixin, when)
	default:
		// lowered is "": the schema declares no family, or only an allOf that
		// refines with no entry deciding what the position is, so its types
		// decide.
		homes := placement.homes
		if placement.position == nil {
			homes = boundsHeldAt(loweringContext, schema, pointer)
		}
		return lowerTyping(loweringContext, types, depth, schema, pointer, dispatchValue, typingOfFlatSpelling(typingOf(loweringContext, schema), placement.flatSpellingType), homes, placement)
	}
	built, unreadDiags := finishUnread(loweringContext, types, schema, pointer, dispatchValue, placement, built, 0)
	return built, slices.Concat(diags, unreadDiags)
}

// typedBy is what names the types a schema picking no family lowers by.
type typedBy uint8

const (
	// byType marks the types the schema writes, null aside.
	byType typedBy = iota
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
	types    []statement.JSONSchemaTypeName
	by       typedBy
	inferred bool
}

// top reports whether t lowers to the top type: nothing names a kind.
func (t typing) top() bool { return t.by == byConjuncts && len(t.types) == 0 }

// object reports whether t lowers to one node built for an object, a Model.
func (t typing) object() bool { return len(t.types) == 1 && t.types[0] == statement.KindObject }

// typingOf returns how schema lowers where its dispatch picks no family: by the
// types it writes, null aside; else, where it writes a type, as null alone
// (docs/compilers/openapi.md#null-alone); else by the kinds its shape keywords
// speak of (untypedKinds), in the order a type array listing both writes
// them; else by what the conjuncts of its allOf admit (undecidedTypes). It is
// the one reading of that: lowerTyping builds by it, and a reader asking ahead
// of the build what will sit there reads it too (nodeHomes).
func typingOf(loweringContext lowering.Ctx, schema *statement.Schema) typing {
	if decisionOf(loweringContext, schema).outcome == decisionRefinesNullIntersection {
		return typing{by: byNullIntersection}
	}
	if types := effectiveTypes(schema); len(types) > 0 {
		return typing{types: types}
	}
	if writesType(schema) {
		return typing{by: byNull}
	}
	kinds, inferred := untypedKinds(loweringContext, schema)
	if kinds == 0 {
		return typing{types: undecidedTypes(loweringContext, schema), by: byConjuncts}
	}
	types := slices.DeleteFunc(slices.Clone(inferredKinds), func(typeName statement.JSONSchemaTypeName) bool { return kindsOfTypeNameOrAny(typeName)&kinds == 0 })
	return typing{types: types, by: byShape, inferred: inferred}
}

// lowerTyping lowers schema, at pointer, whose dispatch dispatchValue picks no
// family, by typingValue (typingOf): a type list by one variant per type, each
// from this same schema; one type by its structural or scalar form, an object
// or an array its shape keywords speak of marked where the kind-inference
// policy read the kind; a type naming null alone to the value set of null; and
// nothing naming a kind to the top type. The keywords the node cannot hold are
// kept beside it (finishUnread, keepUnreadAcross).
func lowerTyping(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer, dispatchValue dispatch, typingValue typing,
	homes boundHomes, placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	if len(typingValue.types) > 1 {
		return lowerTypeList(loweringContext, types, depth, schema, pointer, typingValue, placement)
	}
	var built builtPosition
	var shared keySet
	var diags []ir.Diagnostic
	switch {
	case typingValue.by == byNull:
		// Every type schema names is null, so its value space is null and nothing
		// else, which is no schemaless position's (docs/compilers/openapi.md#null-alone).
		built = lowerNullAlone(loweringContext, types, placedValueSet(schema, pointer, placement))
	case typingValue.by == byNullIntersection:
		built = lowerNullIntersection(loweringContext, types, placedValueSet(schema, pointer, placement))
	case typingValue.top():
		built = builtPosition{id: types.PrimitiveID(ir.PrimitiveAny)}
	case typingValue.by == byShape && typingValue.object():
		// The node asserts an object, as the bounds beside it read it
		// (boundKinds): one an object does not take is kept.
		built, diags = lowerModelAt(loweringContext, types, depth, schema, pointer, pointer, lowersDiscriminator, boundKinds(loweringContext, schema), nil, nil)
	case typingValue.by == byShape:
		built, diags = lowerArray(loweringContext, types, depth, schema, pointer, placement, placement.flattenedEntries(loweringContext, schema, pointer), homes)
	default:
		built, shared, diags = lowerTyped(loweringContext, types, depth, schema, pointer, typingValue.types[0], homes, placement)
	}
	if typingValue.inferred && built.node != nil {
		markKindInferred(built.node)
	}
	built, unreadDiags := finishUnread(loweringContext, types, schema, pointer, dispatchValue, placement, built, shared)
	return built, slices.Concat(diags, unreadDiags)
}

// lowerTyped dispatches a single-typed schema to its structural or scalar form
// and returns what a lowering to a shared primitive read.
func lowerTyped(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer, kind statement.JSONSchemaTypeName,
	homes boundHomes, placement nodePlacement,
) (builtPosition, keySet, []ir.Diagnostic) {
	switch kind {
	case statement.KindObject:
		// An object composes, so no refinement's principal reaches here.
		built, diags := lowerModelAt(loweringContext, types, depth, schema, pointer, pointer, lowersDiscriminator, kindObject, nil, nil)
		return built, 0, diags
	case statement.KindArray:
		built, diags := lowerArray(loweringContext, types, depth, schema, pointer, placement, placement.flattenedEntries(loweringContext, schema, pointer), homes)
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

// declaresFamily reports whether s declares the named family. It is the single
// definition of each family's guard: lower() lowers what dispatchOf picks and
// recordSkippedFamilies keeps what the same walk passed over, so the one picked
// and the ones passed over can never be read off two tests that disagree. A
// name it does not know declares nothing, rather than falling through to
// another family's guard: a familyOrder entry added without a case here would
// otherwise report whichever guard the default happened to hold, picking that
// name on schemas that never wrote it.
func declaresFamily(schema *statement.Schema, family string) bool {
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
func enumWritten(schema *statement.Schema) bool {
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

// besideAllOf returns the dispatch lower() makes of the keywords beside s's
// allOf, d being s's own: the one of a schema writing no allOf, as a refinement
// whose principal is no entry lowers. allOf is the last of familyOrder, so it
// wins only where no other family is written.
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
func dispatchOf(schema *statement.Schema) dispatch {
	var dispatchValue dispatch
	for _, family := range familyOrder {
		if !declaresFamily(schema, family) {
			continue
		}
		if dispatchValue.lowered == "" {
			dispatchValue.lowered = family
			continue
		}
		dispatchValue.skipped = append(dispatchValue.skipped, family)
	}
	return dispatchValue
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
func recordSkippedFamilies(loweringContext lowering.Ctx, typeDef ir.TypeDef, unmodeled *ir.Unmodeled, schema *statement.Schema, dispatchValue dispatch,
	pointer jsontext.Pointer,
) annotation.KeptReports {
	if len(dispatchValue.skipped) == 0 {
		return nil
	}
	var reports annotation.KeptReports
	written := make([]string, 0, len(dispatchValue.skipped))
	named := make([]string, 0, len(dispatchValue.skipped))
	apart := dispatchValue.lowered == "const" && emptySetNode(typeDef) && constEnumDisjointAt(loweringContext, schema)
	for _, keyword := range dispatchValue.skipped {
		if keyword == "enum" && dispatchValue.lowered == "const" && constEnumOverlapOf(loweringContext, schema) == constBesideEmptyEnum {
			// The empty enum is the node the const lowered to (lowerConst).
			continue
		}
		if apart && keyword == "enum" {
			reports = append(reports, annotation.ReportsOf(annotation.EntryKey("", keyword), keepSetApart(loweringContext, typeDef, unmodeled, schema, pointer)...)...)
			continue
		}
		if keyword == "allOf" {
			conjuncts, as, keptDiags := keepConjuncts(loweringContext, unmodeled, schema, pointer)
			reports = append(reports, annotation.ReportsOf("", keptDiags...)...)
			written, named = append(written, conjuncts...), append(named, as...)
			continue
		}
		stored, storedDiags := keepSchemaKeyword(loweringContext, unmodeled, schema, keyword,
			ir.ReasonDegradedLowering, pointer)
		reports = append(reports, annotation.ReportsOf(annotation.EntryKey("", keyword), storedDiags...)...)
		if stored {
			written, named = append(written, keyword), append(named, keyword)
		}
	}
	// The bottom, which keeps every keyword, reports them in its one warning
	// (composeBottom).
	if len(written) > 0 && (dispatchValue.lowered != "allOf" || !bottomAt(loweringContext, schema)) {
		reports = append(reports, annotation.ReportsOf(annotation.EntryKey("", written[0]), loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
			"this position declares %s beside its %s, and JSON Schema conjoins them where only "+
				"one can be the value; it lowered as the %s, with %s kept verbatim under Unmodeled",
			strings.Join(written, " and "), dispatchValue.lowered, dispatchValue.lowered, strings.Join(named, " and ")))...)
	}
	if !slices.Contains(dispatchValue.skipped, "allOf") {
		return reports
	}
	// An allOf that refines is no rival of the value set (lower), so one passed
	// over composes, and its conjuncts may share no value, as they are read where
	// it wins (lowerAllOf), whether or not the allOf could be kept.
	return append(reports, annotation.ReportsOf("", diagDisjointConjuncts(loweringContext, schema, readAllOf(loweringContext, schema, pointer), "its "+dispatchValue.lowered)...)...)
}

// constEnumDisjointAt reports whether the const and the enum schema writes
// share no member, and the node they lower to admits no value
// (constEnumOverlapOf).
func constEnumDisjointAt(loweringContext lowering.Ctx, schema *statement.Schema) bool {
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
		return node.Additional == ir.AdditionalClosed && len(node.Properties) == 0
	default:
		return false
	}
}

// keepSetApart keeps verbatim on typeDef the enum schema, written at pointer,
// writes beside a const sharing no member with it, which the dispatch passed
// over, and reports at schema that no instance satisfies it: typeDef admits no
// value, so it holds the members of neither set
// (docs/compilers/openapi.md#enum-const).
func keepSetApart(loweringContext lowering.Ctx, typeDef ir.TypeDef, unmodeled *ir.Unmodeled, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	_, diags := keepSchemaKeyword(loweringContext, unmodeled, schema, "enum", ir.ReasonDegradedLowering, pointer)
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
func writesType(schema *statement.Schema) bool {
	return slices.ContainsFunc(schema.Types(), func(jsonSchemaTypeName statement.JSONSchemaTypeName) bool { return jsonSchemaTypeName != "" })
}

// effectiveTypes returns a schema's declared types with the JSON Schema "null"
// member removed, and any null that declares none (writesType); nullability is
// normalized onto the TypeRef, not the type set.
func effectiveTypes(schema *statement.Schema) []statement.JSONSchemaTypeName {
	types := schema.Types()
	out := make([]statement.JSONSchemaTypeName, 0, len(types))
	for _, jsonSchemaTypeName := range types {
		if jsonSchemaTypeName == statement.KindNull || jsonSchemaTypeName == "" {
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
// other (statement.Schema.Truncated).
func nullableTrue(schema *statement.Schema) bool {
	if schema == nil || schema.Kinds == nil || schema.Kinds.Nullable == nil || !*schema.Kinds.Nullable {
		return false
	}
	key, _ := schema.Key("nullable")
	written, err := value.Classify(key.Node)
	return err == nil && written.Kind == value.ScalarBool
}

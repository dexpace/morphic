// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// unreadKeys returns the keys of readDomain s writes that read does not
// hold, in readDomain order: what the node a position lowered to keeps
// verbatim, as no build read it into a field and no choice accounted for it.
// A key written as it left out says nothing to keep
// (annotation.WritesKeywordLeftOut).
func unreadKeys(schema *statement.Schema, read keySet) []string {
	var out []string
	for _, key := range readDomain {
		if hasKey(schema, key) && !read.has(key) && !annotation.WritesKeywordLeftOut(schema, key) {
			out = append(out, key)
		}
	}
	return out
}

// unreadByReference is unreadKeys for a position schema lowered to a reference,
// whose alias or carrier, holding homes, reads what referenceReads says,
// beside what is read outside a node's build (readElsewhere) and what the
// position's lowering accounted for itself, handled.
func unreadByReference(schema *statement.Schema, homes boundHomes, handled keySet) []string {
	return unreadKeys(schema, referenceReads(schema, homes)|readElsewhere(schema)|handled)
}

// What a position lowering to a reference lowered to, for the diagnostic
// recordUnread reports.
const (
	collapsedShape = "a nullable reference to its one non-null branch"
	expandedShape  = "a reference to the type its $dynamicRef expands to"
)

// expandedShapeOf is what schema, written as a dynamic reference that expanded,
// lowered to, naming the keyword it expanded through: a $dynamicRef wherever
// schema writes one, as dynamicRefOf reads it, else its $recursiveRef.
func expandedShapeOf(schema *statement.Schema) string {
	if hasKey(schema, "$dynamicRef") {
		return expandedShape
	}
	return "a reference to the type its $recursiveRef expands to"
}

// referenceOutcome returns what schema, written at pointer, lowered to where it
// lowers to a reference to a node that is not its own: a collapsed union
// (lowerOneOfAnyOf), or an expanded $dynamicRef, which a lowering of schema
// decides first, and what that lowering accounted for itself. The shape is ""
// for any other outcome. The target belongs to its declaration as a $ref
// site's does to the referent, so only what the position's alias or carrier
// reads is homed (unreadByReference). Those two write few: neither expands or
// collapses beside a shape (GitHub #595).
func referenceOutcome(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) (shape string, handled keySet) {
	if _, _, expanded := dynamicExpansion(loweringContext, schema, pointer); expanded {
		conjunctSchema, _ := dynamicRefConjunct(loweringContext, schema, pointer)
		return expandedShapeOf(conjunctSchema), idiomsNullKeys(loweringContext, schema)
	}
	if hasUnionSiblings(loweringContext, schema) {
		return "", 0
	}
	if _, _, collapses := nullUnionCollapse(loweringContext, schema, ""); !collapses || leavesNullAlone(loweringContext, schema, schema) ||
		leavesDead(loweringContext, schema, schema) {
		return "", 0
	}
	return collapsedShape, keySetOf(keywordsBranchesRestate(loweringContext, schema, schema)...)
}

// idiomsNullKeys is the value keywords schema writes beside the dynamic
// reference it expands that say the null the nullable-inference policy widens
// that reference by (nullIdiomConsumes), which the reference holds: read, so
// kept nowhere, as beside a $ref.
func idiomsNullKeys(loweringContext lowering.Ctx, schema *statement.Schema) keySet {
	if !nullIdiomConsumes(loweringContext, schema, schema) {
		return 0
	}
	return keySetOf("type", "const", "enum")
}

// finishUnread keeps what the build of schema, written at pointer, did not
// read: on built.node where the visit built a node there (keepUnread), or on an
// alias hoisted over a shared primitive (keepUnreadShared) where it lowered to
// one. A node the position owns that this visit found already built was
// finished by the visit building it. docs/compilers/openapi.md#shape-applicator
// covers a contradictory schema's dropped half and an untyped applicator such
// as `items`.
func finishUnread(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, pointer jsontext.Pointer,
	dispatchValue dispatch, placement nodePlacement, built builtPosition, shared keySet,
) (builtPosition, []ir.Diagnostic) {
	if built.node != nil {
		diags := keepUnread(loweringContext, schema, pointer, &built, dispatchValue, placement)
		return built, diags
	}
	if LoweredToOwnNode(loweringContext, placement.pointer(pointer), ir.TypeRef{Target: built.id}) {
		return built, nil
	}
	return keepUnreadShared(loweringContext, types, schema, pointer, built.id, dispatchValue, shared, placement)
}

// keepUnread keeps verbatim on built.node, the node the position owns, in hand,
// each key of readDomain schema, written at pointer, writes that the build of
// built.node did not read, nor a reader beside it (readBeside), nor
// dispatchValue's choice skipped or said, and the families it skipped.
//
// A multipart body keys no part for `properties` the node lacks
// (docs/compilers/openapi.md#multipart-encoding).
func keepUnread(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer,
	built *builtPosition, dispatchValue dispatch, placement nodePlacement,
) []ir.Diagnostic {
	typeDef := built.node
	unread := unreadKeys(schema, built.read|readBeside(schema, typeDef)|dispatchValue.handled())
	if placement.position == nil {
		var diags []ir.Diagnostic
		if len(unread) > 0 {
			diags = recordUnread(loweringContext, &typeDef.Common().Unmodeled, schema, unread, positionShape(typeDef, schema), pointer)
		}
		return append(diags, recordSkippedFamilies(loweringContext, typeDef, &typeDef.Common().Unmodeled, schema, dispatchValue, pointer).Diagnostics()...)
	}
	shape := positionShape(typeDef, schema)
	keepingValue := keeping{keys: unread, reason: ir.ReasonDegradedLowering, shape: shape, keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
		return recordUnread(loweringContext, unmodeled, schema, keys, shape, pointer)
	}}
	diags := keepAround(loweringContext, placement, built, schema, pointer, keepingValue)
	keeps := builtKeeps{pendingKeeps: &built.pendingKeeps, pointer: pointer, placement: placement}
	return append(diags, keeps.keep(loweringContext, &typeDef.Common().Unmodeled, func(unmodeled *ir.Unmodeled) annotation.KeptReports {
		// What the principal's own choice passed over is reported where
		// drawn, whatever the position keeps of it, as written alone.
		return annotation.ReportsOf("", recordSkippedFamilies(loweringContext, typeDef, unmodeled, schema, dispatchValue, pointer).Diagnostics()...)
	})...)
}

// besideBoundsUntaken reports whether the position principal names
// (placement), beside its allOf or on an entry of it other than principal,
// writes a bound the node, holding homes, neither holds nor keeps itself as
// text of another kind (valueReads): written flat, the bound is the hoisted
// alias's, so the alias sits at the position to hold it there too (#2116).
func besideBoundsUntaken(loweringContext lowering.Ctx, placement nodePlacement, principal *statement.Schema, homes boundHomes) bool {
	if placement.position == nil {
		return false
	}
	untaken := func(conjunctSchema *statement.Schema) bool {
		return declaresBound(conjunctSchema) && boundsRead(conjunctSchema, everyKindButNull, nil)&^homes.valueReads(conjunctSchema) != 0
	}
	if untaken(placement.position) {
		return true
	}
	return slices.ContainsFunc(allOfEntries(loweringContext, placement.position, placement.positionPointer).entries, func(entry allOfEntry) bool {
		entrySchema := entry.schema.Schema
		return entry.schema.Ref == nil && entrySchema != principal && stated(entrySchema) && untaken(entrySchema)
	})
}

// keepUnreadShared is keepUnread for a position that lowered to id, a shared
// primitive, which read shared of schema: the alias hoisted over it where
// placement says holds what neither read, the alias reading the bounds the
// types the position admits take. It returns builtPosition{id: id} where
// nothing is kept.
func keepUnreadShared(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, pointer jsontext.Pointer, id ir.TypeID,
	dispatchValue dispatch, shared keySet, placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	homes := aliasHomes(loweringContext, schema, pointer, ir.TypeRef{Target: id}, placement)
	unread := unreadKeys(schema, shared|homes.valueReads(schema)|readElsewhere(schema)|dispatchValue.handled())
	untaken := besideBoundsUntaken(loweringContext, placement, schema, homes)
	if len(unread) == 0 && len(dispatchValue.skipped) == 0 && !untaken {
		return builtPosition{id: id}, nil
	}
	// What is kept settles on the Scalar aliasing the primitive, which the
	// report names (aliasHolding).
	shape := nodeShape(ir.KindScalar)
	// Whether the alias is hoisted turns on what it would keep, its keeping
	// run on a scratch alias: a finding needs no node, and sits at the
	// position. An inline principal's reader keeps what it keeps alike.
	cons, kept, reports := aliasBounds(loweringContext, schema, pointer, ir.TypeRef{Target: id}, placement)
	at, base := placement.pointer(pointer), scalarBase(loweringContext, schema, placement, id)
	scratch := aliasHolding(commonFor(loweringContext, loweringContext.IDs().ForPointer(at), at), cons, base)
	// The scratch is judged settled, as a declaration's home is
	// (homeDeclaration): what no field holds of its bounds settles on it
	// first, reported where it was read.
	var scratchPendingKeeps annotation.PendingKeeps
	boundsDiags := addBuiltPendingKeeps(loweringContext, placement, &scratchPendingKeeps, pointer, kept, reports)
	boundsDiags = append(boundsDiags, settleOn(loweringContext, &scratch.Unmodeled, &scratchPendingKeeps, at)...)
	findings := slices.Concat(boundsDiags, recordUnread(loweringContext, &scratch.Unmodeled, schema, unread, shape, pointer),
		recordSkippedFamilies(loweringContext, scratch, &scratch.Unmodeled, schema, dispatchValue, pointer).Diagnostics())
	if placement.position == nil {
		built, _, diags := hoistHolding(loweringContext, types, at, ir.TypeRef{Target: id}, scratch, findings)
		return built, diags
	}
	// The alias names the position, which keeps on it what the
	// principal's discriminator declares that reaches no field
	// (principalDiscriminatorKeys), and whose findings remain where none does.
	discriminatorKeys, discriminatorDiags := annotation.DiscriminatorKeys(schema, pointer, loweringContext.Place())
	if !nodeHolds(scratch) && len(discriminatorKeys) == 0 && !untaken {
		// A bound beside the position no kind of the node takes is the
		// alias's, as written flat, though its keeping comes after.
		return builtPosition{id: id}, append(findings, discriminatorDiags.Diagnostics()...)
	}
	// Taking the place of an inline principal's position, the alias keeps what is
	// unread once that position has written (keepAround), so the scratch only
	// says whether it holds anything, and the alias holds its bounds alone.
	built := internAliasHolding(loweringContext, types, cons, at, base)
	if built.node == nil {
		return built, nil
	}
	keepingValue := keeping{keys: unread, reason: ir.ReasonDegradedLowering, shape: shape, keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
		return recordUnread(loweringContext, unmodeled, schema, keys, shape, pointer)
	}}
	keptDiags := keepAround(loweringContext, placement, &built, schema, pointer, keepingValue)
	boundsDiags = addBuiltPendingKeeps(loweringContext, placement, &built.pendingKeeps, pointer, kept, reports)
	keeps := builtKeeps{pendingKeeps: &built.pendingKeeps, pointer: pointer, placement: placement}
	skippedDiags := keeps.keep(loweringContext, &built.node.Common().Unmodeled, func(unmodeled *ir.Unmodeled) annotation.KeptReports {
		return recordSkippedFamilies(loweringContext, built.node, unmodeled, schema, dispatchValue, pointer)
	})
	return built, slices.Concat(boundsDiags, keptDiags, skippedDiags)
}

// nodeShape describes a node of kind k, for that same diagnostic.
func nodeShape(kind ir.TypeKind) string { return fmt.Sprintf("a node of kind %q", kind) }

// positionShape is nodeShape for the node typeDef, the position's declaration
// schema lowered to. An Enum's ValueType is the home of its type and of any
// format the table pairs, so an enum that left one verbatim says its members
// are why: its kind alone would deny the home. So does a node that reads
// schema's discriminator and holds none (taglessShape): a Model, or a Union
// schema's oneOf or anyOf builds, as the Union an enum lowers to reads none,
// whatever its tag.
func positionShape(typeDef ir.TypeDef, schema *statement.Schema) string {
	if enum, ok := typeDef.(*ir.Enum); ok {
		if !membersTyped(enum.Members, schema) {
			return "an enum whose members are not all values of its declared type"
		}
		if primitive, paired := formatPrimitive(schema); paired && !enumMembersAre(enum.Members, primitive) {
			return fmt.Sprintf("an enum whose members are not all values of %s", primitive)
		}
	}
	shape := nodeShape(typeDef.Kind())
	if model, ok := typeDef.(*ir.Model); ok {
		return taglessShape(model, schema, shape)
	}
	if isKind(typeDef, ir.KindUnion) && declaresUnion(schema) {
		return taglessShape(nil, schema, shape)
	}
	return shape
}

// taglessShape is shape, what schema lowered to as a node reading schema's
// discriminator, model where that is a Model and nil for a Union, unless the IR
// cannot locate the tag it names on the node (tagLocated), the reason the node
// holds none: then it says so, as shape alone would deny a node of that kind
// the field.
func taglessShape(model *ir.Model, schema *statement.Schema, shape string) string {
	discriminator := schema.Discriminator()
	if discriminator == nil || tagLocated(discriminator, model) {
		return shape
	}
	kind := ir.KindUnion
	if model != nil {
		kind = ir.KindModel
	}
	return fmt.Sprintf("a %s routed by no tag (the IR's PropertyName cannot hold the empty name its "+
		"discriminator gives the tag property)", kind)
}

// distributedShape describes the Union a body distributed across its variants
// lowers to, for that same diagnostic.
const distributedShape = "a union of models conjoining its body with each branch"

// keepUnreadAcross keeps on the Union built.node holds what schema writes that
// neither it nor a variant read (built.read), nor its lowering accounted for
// (handled). A discriminator the Union holds is homed there, routing its
// variants. shape describes the Union.
func keepUnreadAcross(loweringContext lowering.Ctx, schema *statement.Schema, shape string, handled keySet, pointer jsontext.Pointer,
	placement nodePlacement, built *builtPosition,
) []ir.Diagnostic {
	union, isUnion := built.node.(*ir.Union)
	if !isUnion {
		return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, pointer,
			"internal: type %q is not the union its variants were built for", built.node.Common().ID)}
	}
	read := built.read | readElsewhere(schema) | handled
	if union.Discriminator != nil {
		read |= keyBit("discriminator")
	}
	keepingValue := keeping{keys: unreadKeys(schema, read), reason: ir.ReasonDegradedLowering, shape: shape, keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
		return recordUnread(loweringContext, unmodeled, schema, keys, shape, pointer)
	}}
	return keepAround(loweringContext, placement, built, schema, pointer, keepingValue)
}

// isKind reports whether typeDef is a live node of kind typeKind.
func isKind(typeDef ir.TypeDef, typeKind ir.TypeKind) bool {
	return !ir.IsNilTypeDef(typeDef) && typeDef.Kind() == typeKind
}

// recordUnread keeps each unhomed keyword verbatim in p and reports them once
// (keepUnreadKeys), saying what the position lowered to, its shape. Where a
// bound cut the read of schema's allOf, the keywords beside it are a conjunct
// the bound's one report names (outcomeKeeps.reportCutRead), and at the bottom
// (bottomAt, constEnumBottom), which reads none, its one warning reports them,
// as the warning that no value satisfies schema reports a union it keeps
// (unionsFolded).
func recordUnread(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, schema *statement.Schema, unhomed []string, shape string, pointer jsontext.Pointer) []ir.Diagnostic {
	kept, diags := keepUnreadKeys(loweringContext, unmodeled, schema, unhomed, pointer)
	if unionsFolded(loweringContext, schema) {
		// The warning that no value satisfies schema says it keeps them.
		kept = slices.DeleteFunc(kept, isUnionKeyword)
	}
	if len(kept) == 0 || decisionOf(loweringContext, schema).refinement.cutBy != "" || bottomAt(loweringContext, schema) || constEnumOverlapOf(loweringContext, schema) == constEnumBottom {
		return diags
	}
	if typeExcludesEnumMember(schema) && slices.Contains(kept, "enum") {
		// The node is an Enum, but of the null the type decides over the enum.
		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
			"the type null beside this enum decides over it, so this position is the null type, and the enum, "+
				"listing members that type excludes, is kept verbatim under Unmodeled"))
		if kept = slices.DeleteFunc(kept, func(keyword string) bool { return keyword == "enum" }); len(kept) == 0 {
			return diags
		}
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer, unreadReport, shape, strings.Join(kept, ", ")))
}

// unreadReport words the report of keywords a position keeps unread beside
// the shape it lowered to: the shape, then the keywords.
const unreadReport = "this position lowered to %s, which has no home for %s declared beside it; kept verbatim under Unmodeled"

// keepUnreadKeys keeps each unhomed keyword s, the schema at pointer, writes
// verbatim in p as degraded_lowering, reports a collection count no field states
// (keptCount) apart, as keptCounts reports a value count, and returns the rest
// it kept, for its caller to report once.
//
// It returns the keywords it stored, never the ones it was handed, so no report
// claims one that failed to convert (GitHub #144). A discriminator it keeps, or
// one within a keyword it keeps, is kept whole as it is kept
// (keepSchemaKeyword).
func keepUnreadKeys(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, schema *statement.Schema, unhomed []string, pointer jsontext.Pointer) ([]string, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	kept := make([]string, 0, len(unhomed))
	for _, keyword := range unhomed {
		ok, keptDiags := keepSchemaKeyword(loweringContext, unmodeled, schema, keyword,
			ir.ReasonDegradedLowering, pointer)
		diags = append(diags, keptDiags...)
		if ok {
			kept = append(kept, keyword)
		}
	}
	counts := slices.DeleteFunc(slices.Clone(kept), func(keyword string) bool {
		return keyword != "maxItems" && keyword != "minItems" || !keptCount(schema, keyword, countOf(schema, keyword))
	})
	kept = slices.DeleteFunc(kept, func(keyword string) bool { return slices.Contains(counts, keyword) })
	if len(counts) > 0 {
		diags = append(diags, countsKept(loweringContext, counts, pointer))
	}
	return kept, diags
}

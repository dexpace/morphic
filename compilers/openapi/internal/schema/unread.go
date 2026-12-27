// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// unreadKeys returns the keys of readDomain schema writes that read does not
// hold, in readDomain order: what the node a position lowered to keeps
// verbatim, as no build read it into a field and no choice accounted for it.
// A key written as it left out says nothing to keep
// (unmodeled.WritesKeywordLeftOut) and is excluded here (not only inside
// keepSchemaKeyword) so callers checking holdsAny or entry collisions do not
// hoist aliases or report collisions for absent-equivalent keywords.
func unreadKeys(schema *schemaast.Schema, read keySet) []string {
	var out []string
	for _, key := range readDomain {
		if hasKey(schema, key) && !read.has(key) && !unmodeled.WritesKeywordLeftOut(schema, key) {
			out = append(out, key)
		}
	}
	return out
}

// unreadByReference is unreadKeys for a position schema lowered to a reference,
// whose alias or carrier, holding homes, reads what referenceReads says,
// beside what is read outside a node's build (readElsewhere) and what the
// position's lowering accounted for itself, handled.
func unreadByReference(schema *schemaast.Schema, valueKinds kindSet, heldText keySet, handled keySet) []string {
	return unreadKeys(schema, referenceReads(schema, valueKinds, heldText)|readElsewhere(schema)|handled)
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
func expandedShapeOf(schema *schemaast.Schema) string {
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
func referenceOutcome(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) (shape string, handled keySet) {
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
func idiomsNullKeys(loweringContext schemactx.Context, schema *schemaast.Schema) keySet {
	if !nullIdiomConsumes(loweringContext, schema, schema) {
		return 0
	}
	return keySetOf("type", "const", "enum")
}

// finishUnread keeps what the build of schema, written at pointer, did not
// read, on the node it built or on an alias over the shared primitive it
// lowered to; a node another visit built was finished by that visit.
// docs/compilers/openapi.md#shape-applicator covers a contradictory schema's
// dropped half and an untyped applicator such as `items`.
func finishUnread(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, pointer jsontext.Pointer,
	dispatched dispatch, position *schemaast.Schema, positionPointer jsontext.Pointer, built builtPosition, shared keySet,
) (builtPosition, []ir.Diagnostic) {
	if built.node != nil {
		diags := keepUnread(loweringContext, schema, pointer, &built, dispatched, position, positionPointer)
		return built, diags
	}
	if LoweredToOwnNode(loweringContext, placedPointer(positionPointer, pointer), ir.TypeRef{Target: built.id}) {
		return built, nil
	}
	return keepUnreadShared(loweringContext, types, schema, pointer, built.id, dispatched, shared, position, positionPointer)
}

// keepUnread keeps verbatim on built.node, the node the position owns, in hand,
// each key of readDomain schema, written at pointer, writes that the build of
// built.node did not read, nor a reader beside it (readBeside), nor
// dispatched's choice skipped or said, and the families it skipped.
//
// A multipart body keys no part for `properties` the node lacks
// (docs/compilers/openapi.md#multipart-encoding).
func keepUnread(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer,
	built *builtPosition, dispatched dispatch, position *schemaast.Schema, positionPointer jsontext.Pointer,
) []ir.Diagnostic {
	typeDef := built.node
	unread := unreadKeys(schema, built.read|readBeside(schema, typeDef)|dispatched.handled())
	if position == nil {
		var diags []ir.Diagnostic
		if len(unread) > 0 {
			diags = recordUnread(loweringContext, &typeDef.Common().Unmodeled, schema, unread, positionShape(typeDef, schema), pointer)
		}
		return append(diags, recordSkippedFamilies(loweringContext, typeDef, &typeDef.Common().Unmodeled, schema, dispatched, pointer).Diagnostics()...)
	}
	shape := positionShape(typeDef, schema)
	keepSpec := keeping{keys: unread, reason: ir.ReasonDegradedLowering, shape: shape, keep: func(keptMap *ir.Unmodeled, keys []string) []ir.Diagnostic {
		return recordUnread(loweringContext, keptMap, schema, keys, shape, pointer)
	}}
	diags := keepAround(loweringContext, position, positionPointer, built, schema, pointer, keepSpec)
	keeps := builtKeeps{pendingKeeps: &built.pendingKeeps, pointer: pointer, position: position, positionPointer: positionPointer}
	return append(diags, keeps.keep(loweringContext, &typeDef.Common().Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
		// What the principal's own choice passed over is reported where
		// drawn, whatever the position keeps of it, as written alone.
		return unmodeled.ReportsOf("", recordSkippedFamilies(loweringContext, typeDef, keptMap, schema, dispatched, pointer).Diagnostics()...)
	})...)
}

// besideBoundsUntaken reports whether position (at positionPointer), beside its
// allOf or on an entry of it other than principal, writes a bound the node,
// holding homes, neither holds nor keeps itself as text of another kind
// (valueReads): written flat, the bound is the hoisted alias's, so the alias
// sits at the position to hold it there too (#2116).
func besideBoundsUntaken(loweringContext schemactx.Context, position *schemaast.Schema, positionPointer jsontext.Pointer, principal *schemaast.Schema, homes boundHomes) bool {
	if position == nil {
		return false
	}
	untaken := func(conjunctSchema *schemaast.Schema) bool {
		return declaresBound(conjunctSchema) && boundsRead(conjunctSchema, everyKindButNull, nil)&^homes.valueReads(conjunctSchema) != 0
	}
	if untaken(position) {
		return true
	}
	return slices.ContainsFunc(allOfEntries(loweringContext, position, positionPointer).entries, func(entry allOfEntry) bool {
		entrySchema := entry.schema.Schema
		return entry.schema.Ref == nil && entrySchema != principal && stated(entrySchema) && untaken(entrySchema)
	})
}

// keepUnreadShared is keepUnread for a position that lowered to id, a shared
// primitive, which read shared of schema: the alias hoisted over it at
// position/positionPointer holds what neither read, the alias reading the
// bounds the types the position admits take. It returns builtPosition{id: id}
// where nothing is kept.
func keepUnreadShared(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, pointer jsontext.Pointer, id ir.TypeID,
	dispatched dispatch, shared keySet, position *schemaast.Schema, positionPointer jsontext.Pointer,
) (builtPosition, []ir.Diagnostic) {
	homes := aliasHomes(loweringContext, schema, pointer, ir.TypeRef{Target: id}, position, positionPointer)
	unread := unreadKeys(schema, shared|homes.valueReads(schema)|readElsewhere(schema)|dispatched.handled())
	untaken := besideBoundsUntaken(loweringContext, position, positionPointer, schema, homes)
	if len(unread) == 0 && len(dispatched.skipped) == 0 && !untaken {
		return builtPosition{id: id}, nil
	}
	// What is kept settles on the Scalar aliasing the primitive, which the
	// report names (aliasHolding).
	shape := nodeShape(ir.KindScalar)
	// Whether the alias is hoisted turns on what it would keep, its keeping
	// run on a scratch alias: a finding needs no node, and sits at the
	// position. An inline principal's reader keeps what it keeps alike.
	cons, kept, reports := aliasBounds(loweringContext, schema, pointer, ir.TypeRef{Target: id}, position, positionPointer)
	baseSchema := schema
	if position != nil {
		baseSchema = position
	}
	at, base := placedPointer(positionPointer, pointer), scalarBase(loweringContext, baseSchema, id)
	scratch := aliasHolding(commonFor(loweringContext, loweringContext.IDs().ForPointer(at), at), cons, base)
	// The scratch is judged settled, as a declaration's home is
	// (homeDeclaration): what no field holds of its bounds settles on it
	// first, reported where it was read.
	var scratchPendingKeeps unmodeled.Collector
	boundsDiags := addBuiltPendingKeeps(loweringContext, position, positionPointer, &scratchPendingKeeps, pointer, kept, reports)
	boundsDiags = append(boundsDiags, ResolveUnmodeled(loweringContext, &scratch.Unmodeled, &scratchPendingKeeps, at)...)
	findings := slices.Concat(boundsDiags, recordUnread(loweringContext, &scratch.Unmodeled, schema, unread, shape, pointer),
		recordSkippedFamilies(loweringContext, scratch, &scratch.Unmodeled, schema, dispatched, pointer).Diagnostics())
	if position == nil {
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
	keepSpec := keeping{keys: unread, reason: ir.ReasonDegradedLowering, shape: shape, keep: func(keptMap *ir.Unmodeled, keys []string) []ir.Diagnostic {
		return recordUnread(loweringContext, keptMap, schema, keys, shape, pointer)
	}}
	keptDiags := keepAround(loweringContext, position, positionPointer, &built, schema, pointer, keepSpec)
	boundsDiags = addBuiltPendingKeeps(loweringContext, position, positionPointer, &built.pendingKeeps, pointer, kept, reports)
	keeps := builtKeeps{pendingKeeps: &built.pendingKeeps, pointer: pointer, position: position, positionPointer: positionPointer}
	skippedDiags := keeps.keep(loweringContext, &built.node.Common().Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
		return recordSkippedFamilies(loweringContext, built.node, keptMap, schema, dispatched, pointer)
	})
	return built, slices.Concat(boundsDiags, keptDiags, skippedDiags)
}

// nodeShape describes a node of the kind given, for that same diagnostic.
func nodeShape(kind ir.TypeKind) string { return fmt.Sprintf("a node of kind %q", kind) }

// positionShape is nodeShape for the node typeDef, the position's declaration
// schema lowered to. An Enum's ValueType is the home of its type and of any
// format the table pairs, so an enum that left one verbatim says its members
// are why: its kind alone would deny the home. So does a node that reads
// schema's discriminator and holds none (taglessShape): a Model, or a Union
// schema's oneOf or anyOf builds, as the Union an enum lowers to reads none,
// whatever its tag.
func positionShape(typeDef ir.TypeDef, schema *schemaast.Schema) string {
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
func taglessShape(model *ir.Model, schema *schemaast.Schema, shape string) string {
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

// distributedShape describes the Union a rest distributed across its variants
// lowers to, for that same diagnostic.
const distributedShape = "a union of models conjoining its rest with each branch"

// keepUnreadAcross keeps on the Union built.node holds what schema writes that
// neither it nor a variant read (built.read), nor its lowering accounted for
// (handled). A discriminator the Union holds is homed there, routing its
// variants. shape describes the Union.
func keepUnreadAcross(loweringContext schemactx.Context, schema *schemaast.Schema, shape string, handled keySet, pointer jsontext.Pointer,
	position *schemaast.Schema, positionPointer jsontext.Pointer, built *builtPosition,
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
	keepSpec := keeping{keys: unreadKeys(schema, read), reason: ir.ReasonDegradedLowering, shape: shape, keep: func(keptMap *ir.Unmodeled, keys []string) []ir.Diagnostic {
		return recordUnread(loweringContext, keptMap, schema, keys, shape, pointer)
	}}
	return keepAround(loweringContext, position, positionPointer, built, schema, pointer, keepSpec)
}

// isKind reports whether typeDef is a live node of kind typeKind.
func isKind(typeDef ir.TypeDef, typeKind ir.TypeKind) bool {
	return !ir.IsNilTypeDef(typeDef) && typeDef.Kind() == typeKind
}

// recordUnread keeps each unhomed keyword verbatim in unmodeled and reports
// them once (keepUnreadKeys), saying what the position lowered to, its shape,
// unless one report already names them: that of a bound cutting the read of
// schema's allOf (outcomeKeeps.reportCutRead), or the warning that no value
// satisfies schema (bottomAt, constEnumBottom, unionsFolded).
func recordUnread(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, unhomed []string, shape string, pointer jsontext.Pointer) []ir.Diagnostic {
	kept, diags := keepUnreadKeys(loweringContext, keptMap, schema, unhomed, pointer)
	if unionsFolded(loweringContext, schema) {
		// The warning that no value satisfies schema says it keeps them.
		kept = slices.DeleteFunc(kept, isUnionKeyword)
	}
	if len(kept) == 0 || decisionCutBy(decisionOf(loweringContext, schema)) != "" || bottomAt(loweringContext, schema) || constEnumOverlapOf(loweringContext, schema) == constEnumBottom {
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

// keepUnreadKeys keeps each unhomed keyword schema, written at pointer, writes
// verbatim in unmodeled as degraded_lowering, reports a collection count no
// field states (keptCount) apart, as keptCounts reports a value count, and
// returns the rest it kept, for its caller to report once.
//
// It returns the keywords it stored, never the ones it was handed, so no report
// claims one that failed to convert (GitHub #144). A discriminator it keeps, or
// one within a keyword it keeps, is kept whole as it is kept
// (keepSchemaKeyword).
func keepUnreadKeys(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, unhomed []string, pointer jsontext.Pointer) ([]string, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	kept := make([]string, 0, len(unhomed))
	for _, keyword := range unhomed {
		ok, keptDiags := keepSchemaKeyword(loweringContext, keptMap, schema, keyword,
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

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// homeDeclaration gives what schema writes at this position a home and returns
// the built node (if hoisted) and the reference the position resolves to — an
// alias over target where the keywords need a node of their own, target itself
// where the position declares none.
//
// It is the one statement of that step, so its two callers, a $ref site
// (refSiteRef) and an allOf entry's $ref (fillRefEntry), keep a declaration
// the same way; a position skipping it would drop what was written at it
// without a word (GitHub #116, #143).
func homeDeclaration(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, target ir.TypeRef, pointer jsontext.Pointer, home annotation.Owner,
	unhomed bool,
) (builtPosition, ir.TypeRef, []ir.Diagnostic) {
	if !homesDeclaration(loweringContext, schema, target, pointer, home, unhomed || declaresScoped(loweringContext, positionFlattenedEntries(loweringContext, schema, pointer, target))) {
		return builtPosition{}, target, unhomedFindings(loweringContext, schema, target, pointer, home)
	}
	var scratch builtPosition
	alias, findings := scratchAlias(loweringContext, schema, target, pointer, nil, &scratch.pendingKeeps)
	// The scratch home is settled before it is judged, so what its keeping steps
	// add as pending keeps is what it holds, and the node registered is settled once.
	scratch.node, scratch.id = alias, alias.ID
	findings = append(findings, declarationOn(loweringContext, schema, target, pointer, home, &scratch)...)
	findings = append(findings, settleNode(loweringContext, schema, target, pointer, &scratch)...)
	return hoistHolding(loweringContext, types, pointer, target, alias, findings)
}

// scratchAlias builds, on no registry, the alias over target homing the
// declaration schema, written at pointer, where its lowering left it no node,
// holding the bounds a reference's home holds and encoding, a restriction's
// Encoding; what no field holds goes to pendingKeeps. A position that reached a
// shared node with one written had its alias hoisted by the keeping of unread
// keywords first, so this reads none it also keeps.
func scratchAlias(loweringContext schemactx.Context, schema *schemaast.Schema, target ir.TypeRef, pointer jsontext.Pointer, encoding *ir.Encoding,
	pendingKeeps *unmodeled.Collector,
) (*ir.Scalar, []ir.Diagnostic) {
	cons, kept, reports := referenceBoundsKept(loweringContext, nil, schema, positionFlattenedEntries(loweringContext, schema, pointer, target), target, pointer)
	alias := aliasHolding(commonFor(loweringContext, loweringContext.IDs().ForPointer(pointer), pointer), cons, target)
	alias.Encoding = encoding
	return alias, addBuiltPendingKeeps(loweringContext, nil, "", pendingKeeps, pointer, kept, reports)
}

// declarationOn adds to built's pending keeps what the declaration schema,
// written at pointer and lowered to target, keeps on its node: its annotations,
// and where that node is its home, what binds a use, which a carrier keeps
// itself. The frame owning the node settles the pending keeps (settleNode).
func declarationOn(loweringContext schemactx.Context, schema *schemaast.Schema, target ir.TypeRef, pointer jsontext.Pointer, home annotation.Owner,
	built *builtPosition,
) []ir.Diagnostic {
	if !stated(schema) {
		// No schema object, so nothing written for a node to keep.
		return nil
	}
	diags := attachDeclaredAnnotations(loweringContext, schema, pointer, target, built)
	if home != annotation.OwnerTypeNode {
		return diags
	}
	diags = append(diags, recordFlattenedEntryKeeps(loweringContext, &built.pendingKeeps, schema, pointer, positionFlattenedEntries(loweringContext, schema, pointer, target))...)
	return append(diags, addUseBoundPendingKeeps(loweringContext, &built.pendingKeeps, positionSite(pointer), schema, pointer)...)
}

// settleNode settles built's pending keeps onto its node, then reads the
// promotions off what the node holds, as a promotion reads the kept entries.
func settleNode(loweringContext schemactx.Context, schema *schemaast.Schema, target ir.TypeRef, pointer jsontext.Pointer, built *builtPosition) []ir.Diagnostic {
	common := built.node.Common()
	diags := ResolveUnmodeled(loweringContext, &common.Unmodeled, &built.pendingKeeps, pointer)
	if !stated(schema) {
		return diags
	}
	return append(diags, promoteNode(loweringContext, schema, pointer, target, built.node)...)
}

// homesDeclaration reports whether the declaration schema, written at pointer and
// lowered to ref, may take a node of its own (hoistHolding): its lowering
// left it none and it wrote something only a node can hold
// (declaresPositionScoped; GitHub #116), since a shared node must never carry
// one declaration's annotations. One owning its node keeps it, checked after
// that gate so a position declaring nothing resolves to its target. unhomed is
// the answer on what a position lowered to a reference keeps unread
// (referenceOutcome, or a $ref site), which declaresPositionScoped
// cannot judge.
func homesDeclaration(loweringContext schemactx.Context, schema *schemaast.Schema, ref ir.TypeRef, pointer jsontext.Pointer, home annotation.Owner, unhomed bool) bool {
	if home != annotation.OwnerTypeNode || !stated(schema) {
		return false
	}
	if !unhomed && !declaresPositionScoped(loweringContext, schema, pointer) {
		return false
	}
	return !LoweredToOwnNode(loweringContext, pointer, ref)
}

// unhomedFindings returns what reading the annotations of the declaration
// schema, written at pointer and lowered to target, reports where no node holds
// them. A finding needs no node, so it is reported as the alias holding them
// would report it (attachDeclaredAnnotations).
func unhomedFindings(loweringContext schemactx.Context, schema *schemaast.Schema, target ir.TypeRef, pointer jsontext.Pointer, home annotation.Owner,
) []ir.Diagnostic {
	if home != annotation.OwnerTypeNode || !stated(schema) || LoweredToOwnNode(loweringContext, pointer, target) {
		return nil
	}
	_, reports := ReadAnnotations(loweringContext, nodeUse(loweringContext, schema, pointer, target).SiteAt(loweringContext, schema, pointer), pointer)
	return reports.Diagnostics()
}

// hoistUseHome hoists the home of the declaration schema, written at pointer,
// whose schema lowered to ref, a use of what it names, where it holds anything,
// and returns the reference the position resolves to. The home is built once,
// on no registry, so no keeping runs on it twice.
func hoistUseHome(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, ref ir.TypeRef, pointer jsontext.Pointer, home annotation.Owner,
	encoding *ir.Encoding,
) (ir.TypeRef, []ir.Diagnostic) {
	scratch, diags := useHome(loweringContext, types, schema, ref, pointer, encoding)
	// The home is settled before it is judged (homeDeclaration).
	diags = slices.Concat(diags, declarationOn(loweringContext, schema, ref, pointer, home, &scratch),
		keptOn(loweringContext, schema, ref, pointer, &scratch, scratch.read), settleNode(loweringContext, schema, ref, pointer, &scratch))
	_, out, diags := hoistHolding(loweringContext, types, pointer, ref, scratch.node, diags)
	return out, diags
}

// useHome builds, on no registry, the home of the declaration schema, written
// at pointer, whose schema lowered to ref, a use of what it names. Over an object
// alone it is the Model composing it, so no Scalar sits over a model.
func useHome(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, ref ir.TypeRef, pointer jsontext.Pointer,
	encoding *ir.Encoding,
) (builtPosition, []ir.Diagnostic) {
	if usesAlias(loweringContext, schema, ref) {
		var built builtPosition
		alias, diags := scratchAlias(loweringContext, schema, ref, pointer, encoding, &built.pendingKeeps)
		built.node, built.id = alias, alias.ID
		return built, diags
	}
	var built builtPosition
	typeDef, read, diags := buildOwnNode(loweringContext, types, loweringContext.Statements().Read(schema), pointer, ref,
		commonFor(loweringContext, loweringContext.IDs().ForPointer(pointer), pointer), &built.pendingKeeps)
	built.node, built.id, built.read, built.closesAfterComposition = typeDef, typeDef.Common().ID, read, closedAfterComposition(typeDef)
	return built, diags
}

// usesAlias reports whether useHome homes the declaration schema, lowered to
// ref, on an alias rather than on the Model buildOwnNode builds.
func usesAlias(loweringContext schemactx.Context, schema *schemaast.Schema, ref ir.TypeRef) bool {
	kinds, _ := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	return kinds != kindObject || ref.Nullable
}

// declaresPositionScoped reports whether schema, written at pointer, writes
// anything that binds the position rather than the shape it lowers to: a cheap
// necessary condition for building a home (hoistHolding). Each disjunct reads
// through its keeping's own list or predicate: one too narrow drops what the
// home would hold, one too wide costs only the dry run.
func declaresPositionScoped(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) bool {
	dialect := dialectIn(loweringContext.Rules().RulesAt(loweringContext.DocPointer(pointer)), schema)
	return annotation.HasAnnotationsOrUnmodeled(schema, dialect) || // attachDeclaredAnnotations
		declaresBound(schema) || // scratchAlias
		hasAnyKey(schema, useBoundKeywords) || // recordUseBound
		declaresContentVocabulary(schema) || // recordUnplacedContent
		besideRefOf(loweringContext, schema).outcome == (besideRefRestricts{}) || // scratchAlias
		keepsUnexpandedDynamicRef(loweringContext, schema, pointer) ||
		keepsUnknownKeywords(loweringContext, schema, pointer)
}

// keepsUnexpandedDynamicRef reports whether recordUnexpandedDynamicRef keeps
// the dynamic reference schema writes at pointer. An expanded one is a
// reference, as a $ref is, which no keeping holds.
func keepsUnexpandedDynamicRef(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) bool {
	_, _, kept := unexpandedDynamicRef(loweringContext, schema, pointer)
	return kept
}

// written reports whether sub is a schema written at its position, which a
// value written as no schema is not (schemaast.FormAbsent).
func written(sub schemaast.Subschema) bool {
	return sub.SchemaValueForm() != schemaast.FormAbsent
}

// stated reports whether schema is a schema object, which alone has keys and
// slots to read: a nil schema, a boolean schema, a value written as no schema
// and a mapping the parser read as a boolean are none
// (schemaast.SchemaValueForm).
func stated(schema *schemaast.Schema) bool {
	return schema != nil && schema.Form == schemaast.FormObject
}

// closureTyped reports whether built, the node schema lowered to, holds
// schema's `unevaluatedProperties: false` as a model's openness, so no entry
// keeps it: the keyword is live (unmodeled.ClosesAfterComposition), and
// built.node is a Model closed after composition, or a Union whose variants
// schema builds itself (buildsVariants), one of them such a Model. A `false`
// allOf entry that closed the model outright leaves it holding the keyword no
// longer.
func closureTyped(loweringContext schemactx.Context, schema *schemaast.Schema, built builtPosition) bool {
	if !closesAfterComposition(loweringContext, schema) {
		return false
	}
	switch built.node.(type) {
	case *ir.Model:
		return built.closesAfterComposition
	case *ir.Union:
		return buildsVariants(loweringContext, schema) && built.closesAfterComposition
	case *ir.Primitive, *ir.Scalar, *ir.Enum, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return false
}

// principalDiscriminatorKeys returns what the discriminator the inline
// principal of schema's allOf writes declares that reaches no IR field, where
// the principal's node sits at schema's position, written at pointer and
// lowered to target (inlinePrincipalBuiltPositionNode): that node holds the
// discriminator as one written at the position, so it keeps the object's keys
// as the position's own (annotation.DiscriminatorKeys), which no flattened
// entry's read keeps.
func principalDiscriminatorKeys(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, target ir.TypeRef,
) (ir.Unmodeled, unmodeled.KeptReports) {
	refinement, refines := refinementOf(loweringContext, schema, pointer)
	if !refines || !inlinePrincipalBuiltPositionNode(loweringContext, refinement.principal, target, pointer) {
		return nil, nil
	}
	return annotation.DiscriminatorKeys(refinement.principal.schema.Schema, refinement.principal.pointer, loweringContext.Place())
}

// entryDiscriminatorKeys returns what the discriminator an inline entry of
// schema's allOf writes, written at pointer, declares that reaches no IR field,
// where schema's model holds it as one written beside the allOf
// (modelDiscriminator): the node keeps the object's keys under the keys and
// reasons that one keeps them (annotation.DiscriminatorKeys), which no
// flattened entry's read keeps. A discriminator kept whole holds them instead
// (keepDiscriminator), as one written beside the allOf does.
func entryDiscriminatorKeys(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) (ir.Unmodeled, unmodeled.KeptReports) {
	entryDiscriminator := modelDiscriminator(loweringContext, schema)
	if entryDiscriminator.discriminator == nil || entryDiscriminator.conjunctSchema == schema {
		return nil, nil
	}
	return annotation.DiscriminatorKeys(entryDiscriminator.conjunctSchema, pointer+entryDiscriminator.rel, loweringContext.Place())
}

// closedAfterComposition reports whether typeDef is a Model closed once
// composition is resolved.
func closedAfterComposition(typeDef ir.TypeDef) bool {
	model, ok := typeDef.(*ir.Model)
	return ok && model.AdditionalPropertiesMode == ir.AdditionalClosedAfterComposition
}

// attachDeclaredAnnotations records every annotation schema declares on
// built.node, the type node pointer owns (ir.TypeCommon), and adds to built's
// pending keeps what it keeps verbatim there.
//
// Every declaration's annotations are read here, through the node its position
// builds or an alias, so no lowering destination forgets them (GitHub #114). A
// schema reduced to a shared primitive owns no node; its annotations stay with
// its carrier (FillPropertyDetail).
func attachDeclaredAnnotations(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, target ir.TypeRef,
	built *builtPosition,
) []ir.Diagnostic {
	typeDef := built.node
	site := nodeUse(loweringContext, schema, pointer, target).SiteAt(loweringContext, schema, pointer)
	site.LoweredUnevaluated = unevaluatedTyped(loweringContext, schema, *built)
	annotations, reports := ReadAnnotations(loweringContext, site, pointer)
	held, heldReports := principalDiscriminatorKeys(loweringContext, schema, pointer, target)
	entryKeys, entryReports := entryDiscriminatorKeys(loweringContext, schema, pointer)
	kept := unmodeled.MergeUnmodeled(annotations.Unmodeled, unmodeled.MergeUnmodeled(held, entryKeys))
	reports = append(append(reports, heldReports...), entryReports...)

	common := typeDef.Common()
	common.Docs = annotations.Docs
	if annotations.Deprecated {
		common.Deprecation = &ir.Deprecation{}
	}
	if annotations.Sensitive {
		common.Sensitive = true
	}
	if annotations.XML != nil {
		common.XML = annotations.XML
	}
	if len(annotations.Examples) > 0 {
		common.Examples = annotations.Examples
	}
	reports = append(reports, recordUnplacedContent(loweringContext, &kept, schema, typeDef, pointer)...)
	reports = append(reports, recordUnexpandedDynamicRef(loweringContext, &kept, schema, pointer)...)
	reports = append(reports, KeepUnknownKeywords(loweringContext, &kept, schema, pointer, typeDef)...)
	diags := addPendingKeepsKeptAs(loweringContext, &built.pendingKeeps, positionSite(pointer), kept, reports, unmodeled.KeptByReader, nil, false)
	return append(diags, addFlattenedEntryPendingKeeps(loweringContext, &built.pendingKeeps, schema, pointer, annotations.FlattenedEntries)...)
}

// promoteNode reads the promotions off what typeDef, the node schema written at
// pointer lowered to, holds once settled. A discriminator the node keeps whole
// holds the extensions read out of it, which the node keeps no second time
// (keepNodeDiscriminators, GitHub #849).
func promoteNode(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, target ir.TypeRef, typeDef ir.TypeDef) []ir.Diagnostic {
	common := typeDef.Common()
	diags := keepNodeDiscriminators(loweringContext, &common.Unmodeled)
	if isKind(typeDef, ir.KindModel) && bottomAt(loweringContext, schema) {
		// The bottom keeps each entry whole (composeBottom), so what an entry's
		// fold kept beside it is kept once, inside the entry.
		promotion.DropContained(loweringContext.Promoter(), &common.Unmodeled)
	}
	from := nodeUse(loweringContext, schema, pointer, target).fallbackKeys(loweringContext)
	diags = append(diags, loweringContext.Promoter().Deprecation(common.Unmodeled, from, &common.Deprecation, &common.Provenance)...)
	diags = append(diags, loweringContext.Promoter().Redaction(common.Unmodeled, from, &common.Sensitive, &common.Provenance)...)
	switch node := typeDef.(type) {
	case *ir.Enum:
		diags = append(diags, promotion.EnumOpenness(loweringContext.Promoter(), common.Unmodeled, &node.Closed, &common.Provenance)...)
	case *ir.Union:
		// A target names what the document writes, so the union a mixed enum
		// lowers to reads the enum's, as the enum would, and only that one: one
		// fact read through two targets would let either override the other.
		openness := promotion.UnionOpenness
		if dispatchOf(schema).lowered == "enum" {
			openness = promotion.EnumOpenness
		}
		diags = append(diags, openness(loweringContext.Promoter(), common.Unmodeled, &node.Closed, &common.Provenance)...)
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
		// Openness is a fact of an enum's or a union's value space alone.
	default:
	}
	return diags
}

// addFlattenedEntryPendingKeeps adds as pending keeps what each of
// flattenedEntries, the flattened entries of schema written at pointer, keeps,
// each as the entry it is: one the position lowers from, or one beside it.
func addFlattenedEntryPendingKeeps(loweringContext schemactx.Context, pendingKeeps *unmodeled.Collector, schema *schemaast.Schema, pointer jsontext.Pointer,
	flattenedEntries []annotation.FlattenedEntryKept,
) []ir.Diagnostic {
	addUnwidenedEntryNullablePendingKeeps(loweringContext, pendingKeeps, schema, pointer)
	if len(flattenedEntries) == 0 {
		return nil
	}
	comp := allOfEntries(loweringContext, schema, pointer)
	var diags []ir.Diagnostic
	for _, flattenedEntry := range flattenedEntries {
		site := flattenedEntrySite(loweringContext, schema, comp, flattenedEntry.At)
		if len(flattenedEntry.Unmodeled) > 0 {
			recordFlattenedEntry(loweringContext, pendingKeeps, comp.entries, site)
		}
		var entrySchema *schemaast.Schema
		if i, listed := site.Order.Entry(); listed {
			entrySchema = comp.entries[i].schema.Schema
		}
		diags = append(diags, addPendingKeepsKeptAs(loweringContext, pendingKeeps, site, flattenedEntry.Unmodeled, flattenedEntry.Reports, unmodeled.KeptByFold, entrySchema, false)...)
	}
	return diags
}

// addUnwidenedEntryNullablePendingKeeps records unwidened OAS 3.1/3.2
// `nullable: true` written on inline allOf entries as pending keeps so they
// settle into Unmodeled (out_of_scope) without duplicating whole-kept entries.
func addUnwidenedEntryNullablePendingKeeps(loweringContext schemactx.Context, pendingKeeps *unmodeled.Collector, schema *schemaast.Schema, pointer jsontext.Pointer) {
	if !loweringContext.NullableInference.Enabled() || len(schema.AllOf) == 0 {
		return
	}
	schemaStatement := loweringContext.Statements().Read(schema)
	read := settledNullRead(loweringContext, schemaStatement, nullSkip{})
	if read.references == 0 || read.widens() || read.total.underInference == nullAdmittedByReference {
		return
	}
	comp := allOfEntries(loweringContext, schema, pointer)
	for conj := range eachNullConjunct(schemaStatement) {
		if conj.Rel == "" || conj.Ref != nil || !stated(conj.Schema) || !nullableTrue(conj.Schema) || definesNullableFor(loweringContext, conj.Schema) {
			continue
		}
		at := pointer + conj.Rel
		site := flattenedEntrySite(loweringContext, schema, comp, at)
		recordFlattenedEntry(loweringContext, pendingKeeps, comp.entries, site)
		pendingKeep := pendingKeepOf(loweringContext, site, unmodeled.EntryKey("", "nullable"), "nullable", ir.RawValue("true"), ir.ReasonOutOfScope, 0)
		pendingKeep.Provenance = loweringContext.Place().At(nullableAt(at))
		pendingKeep.Source = unmodeled.KeptByFold
		pendingKeeps.Add(pendingKeep)
	}
}

// flattenedEntrySite is the conjunct site of the flattened entry of comp, the
// allOf schema writes, written at at: an entry the position lowers from where
// its refinement's inline principal is it or lies inside it.
func flattenedEntrySite(loweringContext schemactx.Context, schema *schemaast.Schema, comp allOfComposition, at jsontext.Pointer) unmodeled.ConjunctSite {
	role := unmodeled.WritesBeside
	if refinement, refined := refinementOf(loweringContext, schema, comp.pointer); refined {
		principal, inline := inlinePrincipal(refinement.principal)
		if i := slices.IndexFunc(comp.entries, func(entry allOfEntry) bool { return entry.pointer == at }); inline && i >= 0 && lowersFrom(principal, comp.entries[i]) {
			role = unmodeled.WritesLoweredFrom
		}
	}
	return entrySiteAt(comp, at, role)
}

// useBoundKeywords are the keywords a schema can write that bind a *use* of the
// type rather than the type itself, so no type node has a field to hold them:
// `default` (Property/Parameter.Default is its only home) and
// readOnly/writeOnly (Property.Visibility is theirs).
//
// One list, read by both the predicate that hoists a node for them
// (declaresPositionScoped, via hasAnyKey) and the recorder that
// fills it (recordUseBound), so the two can never drift into either half of
// declaresPositionScoped's trap.
var useBoundKeywords = []string{"default", "readOnly", "writeOnly"}

// UseBoundKeywords returns that list, for the carrier lowerings outside this
// package that keep the same set at their own positions.
//
// It hands back a copy rather than the slice. Being one list is the whole point
// — a keyword added here has to reach every position that keeps one — and an
// exported slice is a mutable global: any importer could rewrite what every
// schema position in the process keeps, unreported and for good.
func UseBoundKeywords() []string { return slices.Clone(useBoundKeywords) }

// addUseBoundPendingKeeps adds a pending keep of each use-bound keyword schema,
// written at pointer by site, declares, kept verbatim and reported at the
// keyword's own pointer (recordUseBound).
func addUseBoundPendingKeeps(loweringContext schemactx.Context, pendingKeeps *unmodeled.Collector, site unmodeled.ConjunctSite, schema *schemaast.Schema,
	pointer jsontext.Pointer,
) []ir.Diagnostic {
	var kept ir.Unmodeled
	return addPendingKeepsKeptAs(loweringContext, pendingKeeps, site, kept, recordUseBound(loweringContext, &kept, schema, pointer), unmodeled.KeptByReader, nil, false)
}

// recordUseBound keeps each declared use-bound keyword verbatim in keptMap and
// reports it at the keyword's own pointer.
//
// The message says the keyword is applied wherever a carrier has a field for
// it: `default` at every carrier, readOnly/writeOnly at a property or header
// but not at a parameter, which has no Visibility field. So a $ref'd
// declaration's readOnly reaches a referencing parameter only here, on the
// declaration's own node. A default no ir.Value holds reaches no carrier
// (useBoundScope).
func recordUseBound(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, pointer jsontext.Pointer) unmodeled.KeptReports {
	reports := make(unmodeled.KeptReports, 0, len(useBoundKeywords))
	for _, keyword := range useBoundKeywords {
		reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", keyword), recordUseBoundKeyword(loweringContext, keptMap, schema, keyword, pointer)...)...)
	}
	return reports
}

// recordUseBoundKeyword keeps keyword, a use-bound keyword schema writes at
// pointer, as recordUseBound keeps each.
func recordUseBoundKeyword(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, keyword string, pointer jsontext.Pointer) []ir.Diagnostic {
	kept, diags := keepSchemaKeyword(loweringContext, keptMap, schema, keyword, ir.ReasonUnimplemented, pointer)
	if !kept {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, jsonpointer.Append(pointer, keyword),
		"%s on a type declaration binds a use of the type, not the type; it is kept "+
			"verbatim under Unmodeled and %s", keyword, useBoundScope(schema, keyword)))
}

// useBoundScope says where the use-bound keyword schema writes reaches: each
// referencing carrier with a field for it, but for a default no ir.Value
// holds, which no carrier takes (PositionAnnotationSources.Default, which reports it).
func useBoundScope(schema *schemaast.Schema, keyword string) string {
	if keyword == "default" {
		if _, err := value.FromNode(schema.Default()); err != nil {
			return "applied to no carrier, as no IR value holds it"
		}
	}
	return "applied to a referencing property, header or parameter wherever that carrier has a field for it"
}

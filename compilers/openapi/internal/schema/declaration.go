// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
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
func homeDeclaration(loweringContext lowering.Ctx, ts *compile.Types, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer, home annotation.Home,
	unhomed bool,
) (builtPosition, ir.TypeRef, []ir.Diagnostic) {
	if !homesDeclaration(loweringContext, schema, target, pointer, home, unhomed || declaresScoped(loweringContext, positionFoldedEntries(loweringContext, schema, pointer, target))) {
		return builtPosition{}, target, nil
	}
	built, ref, diags := hoistDeclarationHome(loweringContext, ts, schema, target, pointer, nil)
	if built.node != nil {
		diags = append(diags, declarationOn(loweringContext, schema, target, pointer, home, &built)...)
		diags = append(diags, settleNode(loweringContext, schema, target, pointer, &built)...)
	}
	return built, ref, diags
}

// declarationOn claims, on built, the node standing at pointer, what the
// declaration schema, written at pointer and lowered to target, keeps there:
// its annotations (attachDeclaredAnnotations), and where that node is its
// home, what binds a use, its folded entries' with its own
// (recordFoldedEntryResidue, claimResidue). A carrier keeps the latter itself.
// The frame owning the node settles the claims (settleNode).
func declarationOn(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer, home annotation.Home,
	built *builtPosition,
) []ir.Diagnostic {
	if !stated(schema) {
		// No schema object, so nothing written for a node to keep.
		return nil
	}
	diags := attachDeclaredAnnotations(loweringContext, schema, pointer, target, built)
	if home != annotation.HomeOwnNode {
		return diags
	}
	diags = append(diags, recordFoldedEntryResidue(loweringContext, &built.claims, schema, pointer, positionFoldedEntries(loweringContext, schema, pointer, target))...)
	return append(diags, claimResidue(loweringContext, &built.claims, positionSite(pointer), schema, pointer)...)
}

// settleNode settles what the writers of built.node, the node schema, written
// at pointer and lowered to target, stands for, claimed there, then reads the
// promotions off what it holds, as a promotion reads the kept entries
// (promoteNode).
func settleNode(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer, built *builtPosition) []ir.Diagnostic {
	common := built.node.Common()
	diags := settleOn(loweringContext, &common.Unmodeled, &built.claims, pointer)
	if !stated(schema) {
		return diags
	}
	return append(diags, promoteNode(loweringContext, schema, pointer, target, built.node)...)
}

// homesDeclaration reports whether the declaration s, written at pointer and
// lowered to ref, takes a node of its own (hoistDeclarationHome): its lowering
// left it none and it wrote something only a node can hold
// (declaresPositionScoped; GitHub #116), since a shared node must never carry
// one declaration's annotations. One owning its node keeps it, checked after
// that gate so a position declaring nothing resolves to its target. unhomed is
// the verdict on what a position lowered to a reference keeps unread
// (referenceOutcomeKeywords, or a $ref site), which declaresPositionScoped
// cannot judge.
func homesDeclaration(loweringContext lowering.Ctx, schema *statement.Schema, ref ir.TypeRef, pointer jsontext.Pointer, home annotation.Home, unhomed bool) bool {
	if home != annotation.HomeOwnNode || !stated(schema) {
		return false
	}
	if !unhomed && !declaresPositionScoped(loweringContext, schema, pointer) {
		return false
	}
	return !LoweredToOwnNode(loweringContext, pointer, ref)
}

// hoistDeclarationHome interns the alias over ref a declaration homesDeclaration
// gives a node of its own, which the position's first lowering builds, so no
// home turns on declaration order (docs/ir/models.md#composition-beside-a-union).
func hoistDeclarationHome(loweringContext lowering.Ctx, ts *compile.Types, schema *statement.Schema, ref ir.TypeRef, pointer jsontext.Pointer,
	enc *ir.Encoding,
) (builtPosition, ir.TypeRef, []ir.Diagnostic) {
	// The home stands where its target stood, so it keeps what the reference
	// said of null, the marker naming a heuristic that read it in included.
	out := ref
	built, diags := internReferenceAlias(loweringContext, ts, schema, pointer, ref, enc)
	out.Target = built.id
	return built, out, diags
}

// hoistUseHome hoists the home of the declaration schema, written at pointer,
// whose body lowered to ref, a use of what it names: over an object alone the
// Model composing it, as internOwnNode builds one, so no Scalar stands over a
// model, a position a carrier holds that a $ref naming it reaches among them
// (usesOneRef); over anything else the alias hoistDeclarationHome builds.
func hoistUseHome(loweringContext lowering.Ctx, ts *compile.Types, schema *statement.Schema, ref ir.TypeRef, pointer jsontext.Pointer,
	enc *ir.Encoding,
) (builtPosition, ir.TypeRef, []ir.Diagnostic) {
	js := loweringContext.Statements().Read(schema)
	if kinds, _ := lowersTo(loweringContext, js); kinds != kindObject || ref.Nullable {
		return hoistDeclarationHome(loweringContext, ts, schema, ref, pointer, enc)
	}
	out := ref
	built, diags := internOwnNode(loweringContext, ts, js, pointer, ref)
	out.Target = built.id
	return built, out, diags
}

// declaresPositionScoped reports whether schema, written at pointer, writes
// anything that binds the position rather than the shape it lowers to: the gate
// on hoisting an alias. It is the disjunction of what each keeper writing on
// that alias keeps there, each read through the list or the predicate that
// keeper itself reads rather than through a list of the gate's own.
func declaresPositionScoped(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) bool {
	return declaresAnnotations(schema) || declaresValidationOnly(schema) || declaresDialectKeyword(schema) || // attachDeclaredAnnotations
		declaresValueConstraints(schema) || hasAnyKey(schema, collectionBoundKeywords) || // internReferenceAlias
		hasAnyKey(schema, residueKeywords) || // recordResidue
		declaresContentVocabulary(schema) || // recordUnplacedContent
		besideRefOf(loweringContext, schema).outcome == besideRefRestricts || // internAliasHolding
		keepsUnexpandedDynamicRef(loweringContext, schema, pointer) ||
		keepsUnknownKeywords(loweringContext, schema, pointer)
}

// keepsUnexpandedDynamicRef reports whether recordUnexpandedDynamicRef keeps
// the dynamic reference schema writes at pointer. An expanded one is a
// reference, as a $ref is, which no keeper holds.
func keepsUnexpandedDynamicRef(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) bool {
	_, _, kept := unexpandedDynamicRef(loweringContext, schema, pointer)
	return kept
}

// declaresDialectKeyword reports whether schema writes one of the dialect
// keywords annotation keeps out of scope, read from its keys as hasAnyKey
// reads.
func declaresDialectKeyword(schema *statement.Schema) bool {
	for keyword := range annotation.DialectKeywords() {
		if hasKey(schema, keyword) {
			return true
		}
	}
	return false
}

// declaresAnnotations reports whether schema carries documentation,
// deprecation, a redaction, XML hints, vendor extensions, or examples — the
// TypeCommon fields attachDeclaredAnnotations fills.
func declaresAnnotations(schema *statement.Schema) bool {
	if notes := schema.Notes; notes != nil {
		if notes.Title != "" || notes.Description != "" || notes.ExternalDocs != nil || notes.XML != nil {
			return true
		}
		if notes.Example != nil || len(notes.Examples) > 0 {
			return true
		}
	}
	if annotation.EffectiveDeprecated([]*statement.Schema{schema}) || annotation.DeclaresRedaction(schema) {
		return true
	}
	return len(schema.Extensions) > 0
}

// declaresValidationOnly reports whether schema writes a validation-only
// keyword that annotation.Read keeps verbatim under Unmodeled. A `false`
// unevaluatedProperties counts: only a Model, which owns its pointer and so
// needs no node hoisted, holds it as its openness (closureTyped).
func declaresValidationOnly(schema *statement.Schema) bool {
	if a := schema.Array; a != nil {
		if written(a.Contains) || written(a.UnevaluatedItems) || a.MinContains != nil || a.MaxContains != nil {
			return true
		}
	}
	if object := schema.Object; object != nil && (written(object.PropertyNames) || written(object.UnevaluatedProperties)) {
		return true
	}
	if logic := schema.Logic; logic != nil {
		if written(logic.Not) || written(logic.If) || written(logic.Then) || written(logic.Else) || len(logic.DependentSchemas) > 0 {
			return true
		}
	}
	return hasKey(schema, "dependentRequired") && !annotation.WritesEmptyDependencyMap(schema, "dependentRequired")
}

// written reports whether sub is a schema written at its position, which a
// value written as no schema is not (statement.Unwritten).
func written(sub statement.Subschema) bool {
	return sub.SchemaValueForm() != statement.Unwritten
}

// stated reports whether schema is a schema object, which alone has keys and
// slots to read: a nil schema, a boolean schema, a value written as no schema
// and a mapping the parser read as a boolean are none
// (statement.SchemaValueForm).
func stated(schema *statement.Schema) bool {
	return schema != nil && schema.Truth == statement.Stated
}

// closureTyped reports whether built, the node schema lowered to, holds
// schema's `unevaluatedProperties: false` as a model's openness, so no entry
// keeps it: the keyword is live (annotation.ClosesAfterComposition), and
// built.node is a Model closed after composition, or a Union whose variants
// schema builds itself (buildsVariants), one of them such a Model. A `false`
// allOf entry that closed the model outright leaves it holding the keyword no
// longer.
func closureTyped(loweringContext lowering.Ctx, schema *statement.Schema, built builtPosition) bool {
	if !annotation.ClosesAfterComposition(schema) {
		return false
	}
	switch built.node.(type) {
	case *ir.Model:
		return built.closesAfterComposition
	case *ir.Union:
		return buildsVariants(loweringContext, schema) && built.closesAfterComposition
	default:
		return false
	}
}

// principalDiscriminatorKeys returns what the discriminator the inline
// principal of schema's allOf writes declares that reaches no IR field, where
// the principal's node stands at schema's position, written at pointer and
// lowered to target (standsAtPosition): that node holds the discriminator as
// one written at the position, so it keeps the object's keys as the position's
// own (annotation.DiscriminatorKeys), which no folded entry's read keeps.
func principalDiscriminatorKeys(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, target ir.TypeRef,
) (ir.Unmodeled, []ir.Diagnostic) {
	refinement, refines := refinementOf(loweringContext, schema, pointer)
	if !refines || !standsAtPosition(loweringContext, refinement, target, pointer) {
		return nil, nil
	}
	return annotation.DiscriminatorKeys(refinement.principal.schema.Schema, refinement.principal.pointer, loweringContext.Place())
}

// closedAfterComposition reports whether td is a Model closed once composition
// is resolved.
func closedAfterComposition(td ir.TypeDef) bool {
	model, ok := td.(*ir.Model)
	return ok && model.Additional == ir.AdditionalClosedAfterComposition
}

// attachDeclaredAnnotations records every annotation schema declares on
// built.node, in hand, the type node pointer owns (ir.TypeCommon), and claims
// on built what it keeps verbatim there, each voice's apart from the
// position's (annotation.Read).
//
// It reads every declaration's annotations, above lower()'s dispatch, through
// the finishing of the node its position builds (declarationOn) or an alias
// fallback, so no lowering destination forgets them (GitHub #114). A schema
// reduced to a shared primitive owns no node; its annotations stay with its
// carrier (FillPropertyDetail). target says what speaks there (nodeUse).
func attachDeclaredAnnotations(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, target ir.TypeRef,
	built *builtPosition,
) []ir.Diagnostic {
	td := built.node
	site := nodeUse(loweringContext, schema, pointer, target).SiteAt(loweringContext, schema, pointer)
	site.Closure = closureTyped(loweringContext, schema, *built)
	a, diags := ReadAnnotations(loweringContext, site, pointer)
	held, heldDiags := principalDiscriminatorKeys(loweringContext, schema, pointer, target)
	kept := annotation.MergeUnmodeled(a.Unmodeled, held)
	diags = append(diags, heldDiags...)

	common := td.Common()
	common.Docs = a.Docs
	if a.Deprecated {
		common.Deprecation = &ir.Deprecation{}
	}
	if a.Sensitive {
		common.Sensitive = true
	}
	if a.XML != nil {
		common.XML = a.XML
	}
	if len(a.Examples) > 0 {
		common.Examples = a.Examples
	}
	diags = append(diags, recordUnplacedContent(loweringContext, &kept, schema, td, pointer)...)
	diags = append(diags, recordUnexpandedDynamicRef(loweringContext, &kept, schema, pointer)...)
	diags = append(diags, PreserveUnknownKeywords(loweringContext, &kept, schema, pointer, td)...)
	diags = claimKept(loweringContext, &built.claims, positionSite(pointer), kept, diags)
	return append(diags, claimVoices(loweringContext, &built.claims, schema, pointer, a.Voices)...)
}

// promoteNode reads the promotions off what td, the node schema written at
// pointer and lowered to target stands for, holds once settled: deprecation,
// redaction and an enum's or a union's openness. A discriminator kept whole as
// unread holds the extensions read out of it, which the node keeps no second
// time (GitHub #849).
func promoteNode(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, target ir.TypeRef, td ir.TypeDef) []ir.Diagnostic {
	common := td.Common()
	promotion.DropContained(loweringContext.Promoter(), &common.Unmodeled, "openapi:discriminator")
	if isKind(td, ir.KindModel) && bottomAt(loweringContext, schema) {
		// The bottom keeps each entry whole, one writing a $ref among them
		// (composeBottom), so what an entry's fold kept beside it is kept once,
		// inside the entry.
		promotion.DropContained(loweringContext.Promoter(), &common.Unmodeled)
	}
	from := nodeUse(loweringContext, schema, pointer, target).fallbackKeys(loweringContext)
	diags := loweringContext.Promoter().Deprecation(common.Unmodeled, from, &common.Deprecation, &common.Provenance)
	diags = append(diags, loweringContext.Promoter().Redaction(common.Unmodeled, from, &common.Sensitive, &common.Provenance)...)
	switch n := td.(type) {
	case *ir.Enum:
		diags = append(diags, promotion.EnumOpenness(loweringContext.Promoter(), common.Unmodeled, &n.Closed, &common.Provenance)...)
	case *ir.Union:
		// A target names what the document writes, so the union a mixed enum
		// lowers to reads the enum's, as the enum would, and only that one: one
		// fact read through two targets would let either override the other.
		openness := promotion.UnionOpenness
		if dispatchOf(schema).won == "enum" {
			openness = promotion.EnumOpenness
		}
		diags = append(diags, openness(loweringContext.Promoter(), common.Unmodeled, &n.Closed, &common.Provenance)...)
	default:
		// Openness is a fact of an enum's or a union's value space alone.
	}
	return diags
}

// claimVoices claims what each of voices, the folded entries of schema
// written at pointer, keeps, each as the entry it is: one the position lowers
// from, or one beside it.
func claimVoices(loweringContext lowering.Ctx, claims *annotation.KeptKeywordClaims, schema *statement.Schema, pointer jsontext.Pointer,
	voices []annotation.VoiceKept,
) []ir.Diagnostic {
	if len(voices) == 0 {
		return nil
	}
	comp := allOfEntries(loweringContext, schema, pointer)
	var diags []ir.Diagnostic
	for _, voice := range voices {
		diags = append(diags, claimKeptAs(loweringContext, claims, voiceSite(loweringContext, schema, comp, voice.At), voice.Unmodeled, voice.Diags, keptByFold)...)
	}
	return diags
}

// voiceSite is the writing site of the folded entry of comp, the allOf schema
// writes, written at at: an entry the position lowers from where its
// refinement's inline principal is it or lies inside it.
func voiceSite(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, at jsontext.Pointer) annotation.WritingSite {
	role := annotation.WritesBeside
	if refinement, refined := refinementOf(loweringContext, schema, comp.pointer); refined {
		if i := slices.IndexFunc(comp.entries, func(entry allOfEntry) bool { return entry.pointer == at }); i >= 0 && lowersFrom(refinement.principal, comp.entries[i]) {
			role = annotation.WritesLoweredFrom
		}
	}
	return entrySiteAt(comp, at, role)
}

// residueKeywords are the keywords a schema can write that bind a *use* of the
// type rather than the type itself, so no type node has a field to hold them:
// `default` (Property/Parameter.Default is its only home) and
// readOnly/writeOnly (Property.Visibility is theirs).
//
// One list, read by both the predicate that hoists a node for them
// (declaresPositionScoped, via hasAnyKey) and the recorder that
// fills it (recordResidue), so the two can never drift into either half of
// declaresPositionScoped's trap.
var residueKeywords = []string{"default", "readOnly", "writeOnly"}

// ResidueKeywords returns that list, for the carrier lowerings outside this
// package that preserve the same set at their own positions.
//
// It hands back a copy rather than the slice. Being one list is the whole point
// — a keyword added here has to reach every position that preserves one — and an
// exported slice is a mutable global: any importer could rewrite what every
// schema position in the process preserves, silently and for good.
func ResidueKeywords() []string { return slices.Clone(residueKeywords) }

// claimResidue claims each residue keyword schema, written at pointer by
// site, declares, kept verbatim and reported at the keyword's own pointer
// (recordResidue).
func claimResidue(loweringContext lowering.Ctx, claims *annotation.KeptKeywordClaims, site annotation.WritingSite, schema *statement.Schema,
	pointer jsontext.Pointer,
) []ir.Diagnostic {
	var kept ir.Unmodeled
	diags := recordResidue(loweringContext, &kept, schema, pointer)
	return claimKept(loweringContext, claims, site, kept, diags)
}

// recordResidue keeps each declared residue keyword verbatim in unmodeled and
// reports it at the keyword's own pointer.
//
// The message says the keyword is applied wherever a carrier has a field for
// it: `default` at every carrier, readOnly/writeOnly at a property or header
// but not at a parameter, which has no Visibility field. So a $ref'd
// declaration's readOnly reaches a referencing parameter only here, on the
// declaration's own node. A default no ir.Value holds reaches no carrier
// (residueReach).
func recordResidue(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	diags := make([]ir.Diagnostic, 0, len(residueKeywords))
	for _, keyword := range residueKeywords {
		diags = append(diags, recordResidueKeyword(loweringContext, unmodeled, schema, keyword, pointer)...)
	}
	return diags
}

// recordResidueKeyword keeps keyword, a residue keyword schema writes at
// pointer, as recordResidue keeps each.
func recordResidueKeyword(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, schema *statement.Schema, keyword string, pointer jsontext.Pointer) []ir.Diagnostic {
	kept, diags := preserveSchemaKeyword(loweringContext, unmodeled, schema, keyword, ir.ReasonNoIRHome, pointer)
	if !kept {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer+ids.Ptr(keyword),
		"%s on a type declaration binds a use of the type, not the type; it is kept "+
			"verbatim under Unmodeled and %s", keyword, residueReach(schema, keyword)))
}

// residueReach says where the residue keyword schema writes reaches: each
// referencing carrier with a field for it, but for a default no ir.Value
// holds, which no carrier takes (Use.Default, which reports it).
func residueReach(schema *statement.Schema, keyword string) string {
	if keyword == "default" {
		if _, err := value.FromNode(schema.Default()); err != nil {
			return "applied to no carrier, as no IR value holds it"
		}
	}
	return "applied to a referencing property, header or parameter wherever that carrier has a field for it"
}

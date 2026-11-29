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
	if !homesDeclaration(loweringContext, schema, target, pointer, home, unhomed || declaresScoped(loweringContext, declarationFoldedEntries(loweringContext, schema, target, pointer))) {
		return builtPosition{}, target, unhomedFindings(loweringContext, schema, target, pointer, home)
	}
	alias, findings := scratchAlias(loweringContext, schema, target, pointer)
	findings = append(findings, declarationOn(loweringContext, schema, target, pointer, home, builtPosition{node: alias, id: alias.ID})...)
	if !nodeHolds(alias) {
		return builtPosition{}, target, findings
	}
	built, ref, diags := hoistDeclarationHome(loweringContext, ts, schema, target, pointer)
	if built.node != nil {
		diags = append(diags, declarationOn(loweringContext, schema, target, pointer, home, built)...)
	}
	return built, ref, diags
}

// scratchAlias builds the alias hoistDeclarationHome would intern over target
// for the declaration schema, written at pointer, on no registry, holding the
// bounds that alias holds, with its build's findings. Its keepers run on it to
// tell whether the alias would hold anything (nodeHolds): whether a position
// takes an alias turns on what they keep, not on which keys it writes.
func scratchAlias(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer) (*ir.Scalar, []ir.Diagnostic) {
	var kept ir.Unmodeled
	cons, diags := referenceConstraintsOf(loweringContext, &kept, schema, positionFoldedEntries(loweringContext, schema, pointer, target), target, pointer)
	return aliasHolding(commonFor(loweringContext, loweringContext.IDs().ForPointer(pointer), pointer), cons, kept, target), diags
}

// declarationFoldedEntries returns the folded entries of the position schema,
// written at pointer and lowered to target, each marked where its entry is kept
// whole.
func declarationFoldedEntries(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer) []annotation.FoldedAllOfEntry {
	return markKeptWhole(loweringContext, schema, pointer, target, positionFoldedEntries(loweringContext, schema, pointer, target))
}

// declarationOn writes the declaration schema, written at pointer and lowered
// to target, on built.node, in hand, the node standing there: its annotations
// (attachDeclaredAnnotations), and where that node is its home, what binds a
// use, its folded entries' first (recordFoldedEntryResidue, recordResidue). A
// carrier keeps the latter itself.
func declarationOn(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer, home annotation.Home,
	built builtPosition,
) []ir.Diagnostic {
	if !stated(schema) {
		// No schema object, so nothing written for a node to keep.
		return nil
	}
	diags := attachDeclaredAnnotations(loweringContext, schema, pointer, target, built)
	if home != annotation.HomeOwnNode {
		return diags
	}
	diags = append(diags, recordFoldedEntryResidue(loweringContext, built.node, schema, declarationFoldedEntries(loweringContext, schema, target, pointer))...)
	leaves := leftToWhole(loweringContext, schema, target, pointer)
	return append(diags, recordResidue(loweringContext, built.node.Common(), schema, pointer, func(keyword string) bool { return slices.Contains(leaves, keyword) })...)
}

// leftToWhole returns the keywords schema, written at pointer and lowered to
// target, writes as the inline principal of its allOf does where it keeps that
// principal whole, or a wrapper around it: the entry holds the one writing, so
// no reader of schema keeps it again, but an extension the promotion policy
// reads, which stays where a promotion finds it
// (docs/compilers/openapi.md#allof-refinement).
func leftToWhole(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer) []string {
	if !writesConjuncts(schema) {
		return nil
	}
	refinement, refined := refinementOf(loweringContext, schema, pointer)
	if !refined || refinement.principal == nil || refinement.principal.schema.Ref != nil {
		return nil
	}
	var alike []string
	for _, key := range schema.Keys {
		if keyWrittenAlike(schema, refinement.principal.schema.Schema, key.Name) && !loweringContext.Promoter().Reads(annotation.EntryKey("", key.Name)) {
			alike = append(alike, key.Name)
		}
	}
	if len(alike) == 0 {
		return nil
	}
	for _, keptEntry := range keepsAtOutcome(loweringContext, schema, target, pointer).entries {
		if !keptEntry.keptWhole() || !lowersFrom(refinement.principal, keptEntry.entry) {
			continue
		}
		if _, err := annotation.RawFromNode(keptEntry.entry.schema.Node); err == nil {
			return alike
		}
	}
	return nil
}

// homesDeclaration reports whether the declaration s, written at pointer and
// lowered to ref, takes a node of its own (hoistDeclarationHome): its lowering
// left it none and it wrote something only a node can hold
// (declaresPositionScoped; GitHub #116), since a shared node must never carry
// one declaration's annotations. One owning its node keeps it, checked after
// that gate so a position declaring nothing resolves to its target. unhomed is
// the verdict on what a position lowered to a reference keeps unread
// (referenceOutcome, or a $ref site), which declaresPositionScoped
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

// unhomedFindings returns what reading the annotations of the declaration
// schema, written at pointer and lowered to target, reports where no node
// reads them: its home is its own node, it owns none, and homesDeclaration
// hoists none, as Read keeps nothing of it. A finding needs no node, so it is
// reported at the position as the alias holding the annotations would report
// it (attachDeclaredAnnotations).
func unhomedFindings(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer, home annotation.Home,
) []ir.Diagnostic {
	if home != annotation.HomeOwnNode || !stated(schema) || LoweredToOwnNode(loweringContext, pointer, target) {
		return nil
	}
	site := nodeUse(loweringContext, schema, pointer, target).SiteAt(loweringContext, schema, pointer)
	site.Leaves = leftToWhole(loweringContext, schema, target, pointer)
	_, diags := ReadAnnotations(loweringContext, site, pointer)
	return diags
}

// hoistDeclarationHome interns the alias over ref a declaration homesDeclaration
// gives a node of its own, which the position's first lowering builds, so no
// home turns on declaration order (docs/ir/models.md#composition-beside-a-union).
func hoistDeclarationHome(loweringContext lowering.Ctx, ts *compile.Types, schema *statement.Schema, ref ir.TypeRef, pointer jsontext.Pointer,
) (builtPosition, ir.TypeRef, []ir.Diagnostic) {
	// The home stands where its target stood, so it keeps what the reference
	// said of null, the marker naming a heuristic that read it in included.
	out := ref
	built, diags := internReferenceAlias(loweringContext, ts, schema, pointer, ref)
	out.Target = built.id
	return built, out, diags
}

// hoistUseHome hoists the home of the declaration schema, written at pointer,
// whose body lowered to ref, a use of what it names, where it holds anything
// once what the position writes is written on it (declarationOn, keptOn;
// hoistHolding), and returns the reference the position resolves to with the
// home's findings. The home is built once, on no registry (useHome), so no
// keeper runs on it twice.
func hoistUseHome(loweringContext lowering.Ctx, ts *compile.Types, schema *statement.Schema, ref ir.TypeRef, pointer jsontext.Pointer, home annotation.Home,
) (ir.TypeRef, []ir.Diagnostic) {
	td, diags := useHome(loweringContext, ts, schema, ref, pointer)
	diags = slices.Concat(diags, declarationOn(loweringContext, schema, ref, pointer, home, builtPosition{node: td, id: td.Common().ID}),
		keptOn(loweringContext, ts, schema, ref, pointer, td, nil))
	_, out, diags := hoistHolding(loweringContext, ts, pointer, ref, td, diags)
	return out, diags
}

// useHome builds, on no registry, the home of the declaration schema, written
// at pointer, whose body lowered to ref, a use of what it names: over an object
// alone the Model composing it, as buildOwnNode builds one, so no Scalar
// stands over a model, a position a carrier holds that a $ref naming it
// reaches among them (usesOneRef); over anything else the alias holding the
// bounds a reference's home holds (scratchAlias).
func useHome(loweringContext lowering.Ctx, ts *compile.Types, schema *statement.Schema, ref ir.TypeRef, pointer jsontext.Pointer,
) (ir.TypeDef, []ir.Diagnostic) {
	if usesAlias(loweringContext, schema, ref) {
		return scratchAlias(loweringContext, schema, ref, pointer)
	}
	td, _, diags := buildOwnNode(loweringContext, ts, loweringContext.Statements().Read(schema), pointer, ref,
		commonFor(loweringContext, loweringContext.IDs().ForPointer(pointer), pointer))
	return td, diags
}

// usesAlias reports whether useHome homes the declaration schema, lowered to
// ref, on an alias (scratchAlias) rather than on the Model buildOwnNode
// builds: where it lowers to no object alone, or ref admits null.
func usesAlias(loweringContext lowering.Ctx, schema *statement.Schema, ref ir.TypeRef) bool {
	kinds, _ := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	return kinds != kindObject || ref.Nullable
}

// declaresPositionScoped reports whether schema, written at pointer, writes
// anything that binds the position rather than the shape it lowers to: the gate
// on hoisting an alias. It is the disjunction of what each keeper writing on
// that alias keeps there, each read through the list or the predicate that
// keeper itself reads rather than through a list of the gate's own.
func declaresPositionScoped(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) bool {
	dialect := dialectIn(loweringContext.Rules().At(loweringContext.Position(pointer)), schema)
	return annotation.ReadKeeps(schema, dialect) || // attachDeclaredAnnotations
		declaresBound(schema) || // internReferenceAlias
		hasAnyKey(schema, residueKeywords) || // recordResidue
		declaresContentVocabulary(schema) || // recordUnplacedContent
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
// built.node, in hand, the type node pointer owns, the one structural home they
// have (ir.TypeCommon).
//
// It reads every declaration's annotations, above lower()'s dispatch: each
// reaches it through the finishing of the node its position builds
// (declarationOn) or an alias fallback, so a new lowering destination cannot
// forget to read them (GitHub #114).
//
// A schema whose body reduced to a shared primitive owns no node; its
// annotations stay with the declaring property (FillPropertyDetail). Only the
// build of the node converts them, so its conversion diagnostics are drawn
// once. target says what speaks there (nodeUse).
func attachDeclaredAnnotations(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, target ir.TypeRef,
	built builtPosition,
) []ir.Diagnostic {
	td := built.node
	use := nodeUse(loweringContext, schema, pointer, target)
	site := use.SiteAt(loweringContext, schema, pointer)
	site.Closure = closureTyped(loweringContext, schema, built)
	site.Leaves = leftToWhole(loweringContext, schema, target, pointer)
	a, diags := ReadAnnotations(loweringContext, site, pointer)
	held, heldDiags := principalDiscriminatorKeys(loweringContext, schema, pointer, target)
	a.Unmodeled = annotation.MergeUnmodeled(a.Unmodeled, held)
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
	common.Unmodeled = annotation.MergeUnmodeled(common.Unmodeled, a.Unmodeled)
	// A discriminator kept whole as unread holds the extensions just read out
	// of it, which the node keeps no second time (GitHub #849).
	promotion.DropContained(loweringContext.Promoter(), &common.Unmodeled, "openapi:discriminator")
	dropFoldedIntoWhole(loweringContext, &common.Unmodeled)
	from := use.fallbackKeys(loweringContext)
	diags = append(diags, loweringContext.Promoter().Deprecation(common.Unmodeled, from, &common.Deprecation, &common.Provenance)...)
	diags = append(diags, loweringContext.Promoter().Redaction(common.Unmodeled, from, &common.Sensitive, &common.Provenance)...)
	// The openness promotions are applied here rather than where the Enum or
	// Union is built, for the same reason the deprecation one is: a promotion
	// reads the preserved Unmodeled entries, and this is the point at which the
	// declaration's extensions have reached the node's map.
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
	if len(a.Examples) > 0 {
		common.Examples = a.Examples
	}
	diags = append(diags, recordUnplacedContent(loweringContext, &common.Unmodeled, schema, td, pointer)...)
	diags = append(diags, recordUnexpandedDynamicRef(loweringContext, &common.Unmodeled, schema, pointer)...)
	return append(diags, PreserveUnknownKeywords(loweringContext, &common.Unmodeled, schema, pointer, td, site.Leaves...)...)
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

// recordResidue keeps each declared residue keyword verbatim in
// common.Unmodeled and reports it at the keyword's own pointer.
//
// The message says the keyword is applied wherever a carrier has a field for
// it: `default` at every carrier, readOnly/writeOnly at a property or header
// but not at a parameter, which has no Visibility field. So a $ref'd
// declaration's readOnly reaches a referencing parameter only here, on the
// declaration's own node. A default no ir.Value holds reaches no carrier
// (residueReach).
func recordResidue(loweringContext lowering.Ctx, common *ir.TypeCommon, schema *statement.Schema, pointer jsontext.Pointer, left func(string) bool,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for _, keyword := range residueKeywords {
		if left(keyword) {
			continue
		}
		kept, keptDiags := preserveSchemaKeyword(loweringContext, &common.Unmodeled, schema, keyword, ir.ReasonNoIRHome, pointer)
		diags = append(diags, keptDiags...)
		if !kept {
			continue
		}
		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer+ids.Ptr(keyword),
			"%s on a type declaration binds a use of the type, not the type; it is kept "+
				"verbatim under Unmodeled and %s", keyword, residueReach(schema, keyword)))
	}
	return diags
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

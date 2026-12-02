// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// builtPosition is what one lowering visit made at its position: the ID it
// lowered to, and, where this visit built the node there, that node in hand,
// what an inline principal's readers and build add of it as pending keeps for
// the frame owning the node to settle, how its builder names it (shape), what
// the build read of the schema, whether it holds unevaluatedProperties:false as
// a closure (a Model closed after composition, or a union one of whose own
// variants is), and whether the node is registered nowhere yet, which
// schemaBody does once it is finished (registeredWhenFinished).
type builtPosition struct {
	node                   ir.TypeDef // nil: found built, a shared primitive, or a reference
	pendingKeeps           annotation.PendingKeeps
	id                     ir.TypeID
	shape                  string
	read                   keySet
	closesAfterComposition bool
	pending                bool
}

// internNode derives pointer's stable TypeID and TypeCommon once, then interns
// build's result under that ID. It returns a builtPosition whose node is set
// only on the visit that built it, so outer frames finish the node as the
// stack unwinds and revisits write nothing. build receives the shared
// TypeCommon and returns what it read of the schema it builds from.
//
// A $ref promises the node rather than building it (resolvePointer), so every
// lowering reaching pointer does so in its own position's context, and the
// first build names all.
func internNode(loweringContext lowering.Ctx, types *compile.Types, pointer jsontext.Pointer, build func(common ir.TypeCommon) (ir.TypeDef, keySet)) builtPosition {
	id := loweringContext.IDs().ForPointer(pointer)
	var built builtPosition
	buildNode := func() ir.TypeDef {
		typeDef, read := build(commonFor(loweringContext, id, pointer))
		if !ir.IsNilTypeDef(typeDef) {
			built.node = typeDef
			built.read = read
			built.closesAfterComposition = closedAfterComposition(typeDef)
		}
		return typeDef
	}
	coordinate := loweringContext.IDs().Coordinate(pointer)
	if _, minted := loweringContext.IDs().Minted(pointer); minted {
		// A node minted in place of the position's own claims a minted
		// namespace (lowering.Minting).
		built.id = types.InternMinted(coordinate, id, buildNode)
		return built
	}
	built.id = types.Intern(coordinate, id, buildNode)
	return built
}

// commonFor builds the TypeCommon shared by every hoisted node at pointer. A
// top-level component schema is named (source + canonical words); any deeper
// inline position is anonymous and carries only the hint its coordinate names
// it by (lowering.NameAt), whichever lowering builds it. A node minted in
// place of the position's own sits at its key, placed and named by the
// pointer the context gives (lowering.Minting).
func commonFor(loweringContext lowering.Ctx, id ir.TypeID, pointer jsontext.Pointer) ir.TypeCommon {
	key, placedBy, minted := loweringContext.MintedAt(pointer)
	if !minted {
		key, placedBy = pointer, pointer
	}
	common := ir.TypeCommon{
		ID:         id,
		Provenance: loweringContext.Place().At(key, placedBy),
	}
	switch name, state := ids.ComponentSchema(placedBy); state {
	case ids.NamedComponent:
		common.Name = ir.NamingFor(name)
	case ids.UnnamedComponent:
		// A component schema keyed "" is a declared top-level component in
		// OpenAPISpace (Anonymous: false), carrying a minted "empty" hint
		// (departing from GitHub #405).
		common.Name = compile.NamingHint(lowering.NameAt(loweringContext, placedBy))
	default:
		common.Anonymous = true
		common.Name = compile.NamingHint(lowering.NameAt(loweringContext, placedBy))
	}
	return common
}

// internOwnNode interns the node the position schemaStatement, written at
// pointer, owns where it lowered to ref, a use of what ref names, and nothing
// else built one (buildOwnNode).
func internOwnNode(loweringContext lowering.Ctx, types *compile.Types, schemaStatement *statement.Statement, pointer jsontext.Pointer, ref ir.TypeRef,
) (builtPosition, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	var pendingKeeps annotation.PendingKeeps
	built := internNode(loweringContext, types, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		typeDef, read, buildDiags := buildOwnNode(loweringContext, types, schemaStatement, pointer, ref, common, &pendingKeeps)
		diags = buildDiags
		return typeDef, read
	})
	built.pendingKeeps.AddAll(pendingKeeps)
	return built, diags
}

// buildOwnNode builds of common, on no registry, the node the position
// schemaStatement, written at pointer, owns where it lowered to ref, a use of
// what ref names: over an object alone the Model composing it, as the allOf of
// its $ref alone composes it, so no Scalar sits over a model; over any other
// target, one no node answers, or where the use admits null, which a Base does
// not carry, the Scalar alias (docs/compilers/openapi.md#allof-classification).
func buildOwnNode(loweringContext lowering.Ctx, types *compile.Types, schemaStatement *statement.Statement, pointer jsontext.Pointer, ref ir.TypeRef,
	common ir.TypeCommon, pendingKeeps *annotation.PendingKeeps,
) (ir.TypeDef, keySet, []ir.Diagnostic) {
	if kinds, _ := lowersTo(loweringContext, schemaStatement); ref.Nullable || kinds != kindObject || !stated(schemaStatement.Schema) {
		return ownAlias(loweringContext, schemaStatement.Schema, pointer, ref, common, pendingKeeps)
	}
	if at, _, expanded := dynamicExpansion(loweringContext, schemaStatement.Schema, pointer); expanded {
		return composeExpansion(loweringContext, types, schemaStatement.Schema, pointer, at, common, pendingKeeps)
	}
	comp := newAllOfComposition(pointer, []allOfEntry{{schema: schemaStatement, pointer: pointer}})
	if schemaStatement.Ref == nil {
		comp = readAllOf(loweringContext, schemaStatement.Schema, pointer)
	}
	if !slices.ContainsFunc(comp.entries, func(allOfEntryValue allOfEntry) bool {
		if allOfEntryValue.schema.Ref == nil {
			return false
		}
		_, resolved := resolveSchemaRef(loweringContext, types, allOfEntryValue.schema)
		return resolved
	}) {
		// The reference lowered to the top type, already reported.
		return ownAlias(loweringContext, schemaStatement.Schema, pointer, ref, common, pendingKeeps)
	}
	return composeModel(loweringContext, types, TopLevelDepth, schemaStatement.Schema, pointer, true, common, comp, pendingKeeps)
}

// composeExpansion builds of common the Model composing the object at, which
// the expanded dynamic reference schema writes at pointer names, itself or on
// the one entry its allOf holds in place (dynamicRefConjunct), as its $ref twin
// is composed: the reference is its one entry (statement's Expansion), and
// every keyword beside it is read as the twin's are, so no Scalar sits over a
// model and the Model homes what the twin's does, its conjuncts adding what
// they keep as pending keeps, for the frame owning it to settle.
func composeExpansion(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, pointer jsontext.Pointer, at reftable.DocumentPointer,
	common ir.TypeCommon, pendingKeeps *annotation.PendingKeeps,
) (ir.TypeDef, keySet, []ir.Diagnostic) {
	conjunctSchema, writtenAt := dynamicRefConjunct(loweringContext, schema, pointer)
	written, _ := dynamicRefOf(loweringContext, conjunctSchema, writtenAt)
	comp := readAllOf(loweringContext, schema, pointer)
	comp.entries = []allOfEntry{{schema: loweringContext.Statements().Expansion(conjunctSchema, written.keyword, written.node, at), pointer: pointer, split: true}}
	return composeModel(loweringContext, types, TopLevelDepth, schema, pointer, true, common, comp, pendingKeeps)
}

// ownAlias builds of common the alias over ref buildOwnNode gives the position
// schema, written at pointer, holding the bounds internAlias's alias holds,
// what no field holds of them added to pendingKeeps (addBuiltPendingKeeps).
func ownAlias(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, ref ir.TypeRef, common ir.TypeCommon,
	pendingKeeps *annotation.PendingKeeps,
) (ir.TypeDef, keySet, []ir.Diagnostic) {
	cons, kept, reports := aliasBounds(loweringContext, schema, pointer, ref, nodePlacement{})
	return aliasHolding(common, cons, ref), 0, addBuiltPendingKeeps(loweringContext, nodePlacement{}, pendingKeeps, pointer, kept, reports)
}

// nodeHolds reports whether typeDef, a node a dry run built to sit at a
// position over what the position uses, holds anything beside that use: what
// its TypeCommon holds of the source (commonHolds), or a field of its kind's
// own but the Base a Scalar or a Model holds that use by. A node of another
// kind is a shape of its own. A position a dry run decides hoists only a node
// holding something, and what its keepers reported sits at the position
// either way.
func nodeHolds(typeDef ir.TypeDef) bool {
	if commonHolds(typeDef.Common()) {
		return true
	}
	if scalar, isScalar := typeDef.(*ir.Scalar); isScalar {
		return scalar.Constraints != nil || scalar.Encoding != nil
	}
	model, isModel := typeDef.(*ir.Model)
	return !isModel || modelHolds(model)
}

// commonHolds reports whether common holds anything the source wrote beside
// the node's identity, name and place: docs, a namespace, tags, a redaction, an
// access, a deprecation, an availability, wire names, a media type, XML hints,
// an empty set of them among them as the IR records one, examples, an
// instantiation or an Unmodeled entry.
func commonHolds(common *ir.TypeCommon) bool {
	docs := common.Docs
	if docs.Summary != "" || docs.Description != "" || len(docs.Refs) > 0 || len(docs.ExternalDocs) > 0 {
		return true
	}
	return len(common.Namespace) > 0 || len(common.Tags) > 0 || common.Sensitive || common.Access != "" ||
		common.Deprecation != nil || common.Availability != nil || len(common.WireNameByFormat) > 0 ||
		common.MediaTypeHint != "" || common.XML != nil || len(common.Examples) > 0 ||
		common.Instantiation != nil || len(common.Unmodeled) > 0
}

// modelHolds reports whether model holds a field of its own beside its Base,
// the use it names.
func modelHolds(model *ir.Model) bool {
	return len(model.Properties) > 0 || len(model.Requires) > 0 || len(model.Implements) > 0 || len(model.Mixins) > 0 ||
		model.AdditionalProperties != nil || model.Additional != ir.AdditionalUnspecified || model.Constraints != nil ||
		model.Abstract || model.Positional || len(model.ExtensionRanges) > 0 || model.Discriminator != nil ||
		model.DiscriminatorValue != "" || model.InputOnly
}

// hoistHolding registers typeDef, the node a dry run built and finished to
// sit at pointer over ref, where it holds anything (nodeHolds), and returns
// what the visit built and the reference the position resolves to: ref
// retargeted to typeDef, or ref itself where typeDef holds nothing. findings
// are what typeDef's build and keepers reported, which sit at the position
// either way, but on a revisit finding a node registered there, whose first
// visit reported them.
func hoistHolding(loweringContext lowering.Ctx, types *compile.Types, pointer jsontext.Pointer, ref ir.TypeRef, typeDef ir.TypeDef,
	findings []ir.Diagnostic,
) (builtPosition, ir.TypeRef, []ir.Diagnostic) {
	if !nodeHolds(typeDef) {
		forgetDiscarded(loweringContext, typeDef)
		return builtPosition{id: ref.Target}, ref, findings
	}
	built := internNode(loweringContext, types, pointer, func(ir.TypeCommon) (ir.TypeDef, keySet) { return typeDef, 0 })
	// The home sits where its target sat, so it keeps what the reference
	// said of null, the marker naming a heuristic that read it in included.
	out := ref
	out.Target = built.id
	if built.node == nil {
		forgetDiscarded(loweringContext, typeDef)
		return built, out, nil
	}
	return built, out, findings
}

// forgetDiscarded drops what the run recorded of typeDef, a node a dry run
// built and registered nowhere: the members a Model's build noted
// (members.forget).
func forgetDiscarded(loweringContext lowering.Ctx, typeDef ir.TypeDef) {
	if model, isModel := typeDef.(*ir.Model); isModel {
		membersOf(loweringContext).forget(model)
		modelDiscriminatorsOf(loweringContext).forget(model)
	}
}

// internAlias interns a Scalar at pointer whose Base is target, so a component
// (or a sibling-carrying schema) whose body lowered to a shared or referenced
// target still owns a resolvable node at its own TypeID. It carries the value
// constraints schema writes of the kinds its position's homes take
// (aliasHomes), and adds to its pending keeps the exclusive modifier no
// Constraints field holds, for the reason hoistScalar records
// (addBuiltPendingKeeps). A revisit builds no node, so no frame settles what it
// adds: its first visit kept and reported it.
func internAlias(loweringContext lowering.Ctx, types *compile.Types, schema *statement.Schema, pointer jsontext.Pointer, target ir.TypeRef,
	placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	cons, kept, reports := aliasBounds(loweringContext, schema, pointer, target, placement)
	built := internAliasHolding(loweringContext, types, cons, placement.pointer(pointer), target)
	diags := addBuiltPendingKeeps(loweringContext, placement, &built.pendingKeeps, pointer, kept, reports)
	return built, diags
}

// aliasBounds returns what the alias internAlias hoists holds of the bounds
// schema, written at pointer and placed where placement says, writes, and
// what no field holds of them, each report paired with its key.
func aliasBounds(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, target ir.TypeRef, placement nodePlacement,
) (*ir.Constraints, ir.Unmodeled, annotation.KeptReports) {
	flattenedEntries := positionFlattenedEntries(loweringContext, schema, pointer, target)
	if placement.position != nil {
		flattenedEntries = placement.flattenedEntries(loweringContext, schema, pointer)
	}
	homes := aliasHomes(loweringContext, schema, pointer, target, placement)
	cons, kept, reports := boundsKept(loweringContext, nil, schema, flattenedEntries, pointer, homes.value)
	text, textReports := heldTextKept(loweringContext, schema, flattenedEntries, pointer, homes)
	return cons, annotation.MergeUnmodeled(kept, text), append(reports, textReports...)
}

// scalarBase is the Base of the Scalar a schema's position builds over target,
// that position placed where placement says: target admitting null where the
// position's own schema does, as every Scalar's Base says
// (docs/ir/scalars.md#aliases), so an alias keeping a keyword beside its body,
// or a restriction its format names, says of null what an alias keeping
// nothing does.
func scalarBase(loweringContext lowering.Ctx, schema *statement.Schema, placement nodePlacement, target ir.TypeID) ir.TypeRef {
	return nullAnswerReadingsOf(loweringContext, loweringContext.Statements().Read(placement.positionOrSchema(schema))).ref(loweringContext, target)
}

// aliasHomes returns the homes of the alias over target hoisted for schema,
// written at pointer and placed where placement says: those homesAt gives the
// position, whose visit built no node.
func aliasHomes(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, target ir.TypeRef, placement nodePlacement) boundHomes {
	if placement.position != nil {
		return homesAt(loweringContext, placement.position, target, placement.positionPointer)
	}
	return homesAt(loweringContext, schema, target, pointer)
}

// internAliasHolding interns the alias over target, holding cons, the bounds
// its caller read.
func internAliasHolding(loweringContext lowering.Ctx, types *compile.Types, cons *ir.Constraints, pointer jsontext.Pointer, target ir.TypeRef) builtPosition {
	return internNode(loweringContext, types, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		// No reader asks what an alias read: what its position leaves unread
		// is decided before it is hoisted (keepUnreadShared, keepsAtOutcome).
		return aliasHolding(common, cons, target), 0
	})
}

// aliasHolding returns the alias over target of common, holding cons: what no
// field holds of the bounds its caller read is added to the alias's pending
// keeps.
func aliasHolding(common ir.TypeCommon, cons *ir.Constraints, target ir.TypeRef) *ir.Scalar {
	return &ir.Scalar{TypeCommon: common, Base: new(target), Constraints: cons}
}

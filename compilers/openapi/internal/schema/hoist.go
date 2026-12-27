// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// builtPosition is what one lowering visit made at its position: the ID it
// lowered to and, where this visit built the node there, that node in hand,
// the pending keeps its readers and build add for the frame owning it to
// settle, its builder's name for it (shape), what the build read, whether it
// holds unevaluatedProperties:false as a closure, and whether it is registered
// nowhere yet (registeredWhenFinished).
type builtPosition struct {
	node                   ir.TypeDef // nil: found built, a shared primitive, or a reference
	pendingKeeps           unmodeled.Collector
	id                     ir.TypeID
	shape                  string
	read                   keySet
	closesAfterComposition bool
	pending                bool
}

// internNode derives pointer's stable TypeID and TypeCommon once, then interns
// build's result under that ID. It returns a builtPosition whose node is set
// only on the visit that built it, so outer frames finish the node as the
// stack unwinds and revisits write nothing.
//
// A $ref promises the node rather than building it (resolvePointer), so every
// lowering reaching pointer does so in its own position's context, and the
// first build names all.
func internNode(loweringContext schemactx.Context, types *compilerkit.TypeInterner, pointer jsontext.Pointer, build func(common ir.TypeCommon) (ir.TypeDef, keySet)) builtPosition {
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
	if _, minted := loweringContext.IDs().SyntheticID(pointer); minted {
		// A node minted in place of the position's own claims a minted
		// namespace (schemactx.WithSyntheticID).
		built.id = types.InternSynthetic(coordinate, id, buildNode)
		return built
	}
	built.id = types.Intern(coordinate, id, buildNode)
	return built
}

// commonFor builds the TypeCommon shared by every hoisted node at pointer. A
// top-level component schema is named (source + canonical words); any deeper
// inline position is anonymous and carries only the hint its coordinate names
// it by (schemactx.NameAt), whichever lowering builds it. A node minted in
// place of the position's own sits at its key, placed and named by the
// pointer the context gives (schemactx.WithSyntheticID).
func commonFor(loweringContext schemactx.Context, id ir.TypeID, pointer jsontext.Pointer) ir.TypeCommon {
	key, placedBy, minted := loweringContext.SyntheticIDAt(pointer)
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
		common.Name = compilerkit.NamingHint(schemactx.NameAt(loweringContext, placedBy))
	default:
		common.Anonymous = true
		common.Name = compilerkit.NamingHint(schemactx.NameAt(loweringContext, placedBy))
	}
	return common
}

// internOwnNode interns the node the position schemaStatement, written at
// pointer, owns where it lowered to ref, a use of what ref names, and nothing
// else built one (buildOwnNode).
func internOwnNode(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schemaStatement *schemaast.NormalizedSchema, pointer jsontext.Pointer, ref ir.TypeRef,
) (builtPosition, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	var pendingKeeps unmodeled.Collector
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
func buildOwnNode(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schemaStatement *schemaast.NormalizedSchema, pointer jsontext.Pointer, ref ir.TypeRef,
	common ir.TypeCommon, pendingKeeps *unmodeled.Collector,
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
	if !slices.ContainsFunc(comp.entries, func(entry allOfEntry) bool {
		if entry.schema.Ref == nil {
			return false
		}
		_, resolved := resolveSchemaRef(loweringContext, types, entry.schema)
		return resolved
	}) {
		// The reference lowered to the top type, already reported.
		return ownAlias(loweringContext, schemaStatement.Schema, pointer, ref, common, pendingKeeps)
	}
	return composeModel(loweringContext, types, TopLevelDepth, schemaStatement.Schema, pointer, true, common, comp, pendingKeeps)
}

// composeExpansion builds of common the Model composing the object at, which
// the expanded dynamic reference schema writes at pointer names, as its $ref
// twin is composed: the reference is its one entry, and every keyword beside
// it is read as the twin's are, so no Scalar sits over a model.
func composeExpansion(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, pointer jsontext.Pointer, at reftable.DocumentPointer,
	common ir.TypeCommon, pendingKeeps *unmodeled.Collector,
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
func ownAlias(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, ref ir.TypeRef, common ir.TypeCommon,
	pendingKeeps *unmodeled.Collector,
) (ir.TypeDef, keySet, []ir.Diagnostic) {
	cons, kept, reports := aliasBounds(loweringContext, schema, pointer, ref, nil, "")
	return aliasHolding(common, cons, ref), 0, addBuiltPendingKeeps(loweringContext, nil, "", pendingKeeps, pointer, kept, reports)
}

// nodeHolds reports whether typeDef, a node a dry run built to sit at a
// position over what the position uses, holds anything beside that use. A node
// of a kind other than a Scalar or a Model is a shape of its own. A position a
// dry run decides hoists only a node holding something.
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
// the node's identity, name and place, an empty set of XML hints among them as
// the IR records one.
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
	return len(model.Properties) > 0 || len(model.RequiredProperties) > 0 || len(model.Implements) > 0 || len(model.Mixins) > 0 ||
		model.AdditionalProperties != nil || model.AdditionalPropertiesMode != ir.AdditionalUnspecified || model.Constraints != nil ||
		model.Abstract || model.Positional || len(model.ExtensionRanges) > 0 || model.Discriminator != nil ||
		model.DiscriminatorValue != "" || model.InputOnly
}

// hoistHolding registers typeDef, the node a dry run built and finished to
// sit at pointer over ref, where it holds anything (nodeHolds), and returns
// what the visit built and the reference the position resolves to. findings,
// what typeDef's build and keeping steps reported, sit at the position either
// way, but on a revisit, whose first visit reported them.
func hoistHolding(loweringContext schemactx.Context, types *compilerkit.TypeInterner, pointer jsontext.Pointer, ref ir.TypeRef, typeDef ir.TypeDef,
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
// built and registered nowhere.
func forgetDiscarded(loweringContext schemactx.Context, typeDef ir.TypeDef) {
	if model, isModel := typeDef.(*ir.Model); isModel {
		membersOf(loweringContext).forget(model)
		modelDiscriminatorsOf(loweringContext).forget(model)
	}
}

// internAlias interns a Scalar at pointer whose Base is target, so a component
// (or a sibling-carrying schema) whose schema lowered to a shared or referenced
// target still owns a resolvable node at its own TypeID. It carries the value
// constraints schema writes of the kinds its position's homes take
// (aliasHomes), and adds what no Constraints field holds to its pending keeps.
// A revisit builds no node, so no frame settles what it adds: its first visit
// kept and reported it.
func internAlias(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schema *schemaast.Schema, pointer jsontext.Pointer, target ir.TypeRef,
	position *schemaast.Schema, positionPointer jsontext.Pointer,
) (builtPosition, []ir.Diagnostic) {
	cons, kept, reports := aliasBounds(loweringContext, schema, pointer, target, position, positionPointer)
	built := internAliasHolding(loweringContext, types, cons, placedPointer(positionPointer, pointer), target)
	diags := addBuiltPendingKeeps(loweringContext, position, positionPointer, &built.pendingKeeps, pointer, kept, reports)
	return built, diags
}

// aliasBounds returns what the alias internAlias hoists holds of the bounds
// schema, written at pointer and placed at position/positionPointer, writes,
// and what no field holds of them, each report paired with its key.
func aliasBounds(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, target ir.TypeRef, position *schemaast.Schema, positionPointer jsontext.Pointer,
) (*ir.Constraints, ir.Unmodeled, unmodeled.KeptReports) {
	flattenedEntries := positionFlattenedEntries(loweringContext, schema, pointer, target)
	if position != nil {
		flattenedEntries = placedFlattenedEntries(loweringContext, schema, pointer, position, positionPointer)
	}
	homes := aliasHomes(loweringContext, schema, pointer, target, position, positionPointer)
	cons, kept, reports := boundsKept(loweringContext, nil, schema, flattenedEntries, pointer, homes.value)
	text, textReports := heldTextKept(loweringContext, schema, flattenedEntries, pointer, homes.heldText, homes.root)
	return cons, unmodeled.MergeUnmodeled(kept, text), append(reports, textReports...)
}

// scalarBase is the Base of the Scalar position builds over target: target
// admitting null where position does (docs/ir/scalars.md#aliases), so an alias
// keeping a keyword beside its rest, or a restriction its format names, says of
// null what an alias keeping nothing does.
func scalarBase(loweringContext schemactx.Context, position *schemaast.Schema, target ir.TypeID) ir.TypeRef {
	return nullAnswerReadingsOf(loweringContext, loweringContext.Statements().Read(position)).ref(loweringContext, target)
}

// aliasHomes returns the homes of the alias over target hoisted for schema,
// written at pointer and placed at position/positionPointer where non-nil:
// those homesAt gives the position, whose visit built no node.
func aliasHomes(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, target ir.TypeRef, position *schemaast.Schema, positionPointer jsontext.Pointer) boundHomes {
	if position != nil {
		return homesAt(loweringContext, position, target, positionPointer)
	}
	return homesAt(loweringContext, schema, target, pointer)
}

// internAliasHolding interns the alias over target, holding cons, the bounds
// its caller read.
func internAliasHolding(loweringContext schemactx.Context, types *compilerkit.TypeInterner, cons *ir.Constraints, pointer jsontext.Pointer, target ir.TypeRef) builtPosition {
	return internNode(loweringContext, types, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		// No reader asks what an alias read: what its position leaves unread
		// is decided before it is hoisted (keepUnreadShared, keepsAtOutcome).
		return aliasHolding(common, cons, target), 0
	})
}

// aliasHolding returns the alias over target of common, holding cons.
func aliasHolding(common ir.TypeCommon, cons *ir.Constraints, target ir.TypeRef) *ir.Scalar {
	return &ir.Scalar{TypeCommon: common, Base: new(target), Constraints: cons}
}

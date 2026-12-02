// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// lowerPrincipal lowers the entry r uses where s, written at pointer, refines.
// A $ref goes through Ref, as fillRefEntry's does, keeping the alias what is
// written beside it always has, in a frame of its own. An inline entry lowers
// by its own keywords, its node at pointer for the whole conjunction so outer
// frames finish it, its children and the reports on what it writes where they
// are written (docs/compilers/openapi.md#allof-refinement). A $ref the
// principal was chosen over is still resolved: nothing else may lower what it
// names.
func lowerPrincipal(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer, refinementValue refinement,
) (builtPosition, []ir.Diagnostic) {
	entry := refinementValue.principal
	resolvePassedOverRefs(loweringContext, types, refinementValue)
	if entry.schema.Ref != nil {
		ref, diags := schemaRefHomed(loweringContext, types, depth, entry.schema, entry.pointer, annotation.HomeOwnNode)
		return builtPosition{id: ref.Target}, diags
	}
	placement := nodePlacement{position: schema, positionPointer: pointer, homes: boundsHeldAt(loweringContext, schema, pointer), flatSpellingType: refinementValue.besideRef.flatSpellingTypeOf(entry.schema.Schema)}
	built, ref, bodyDiags, afterDiags := lowerSchemaBody(loweringContext, types, depth, entry.schema.Schema, entry.pointer, placement)
	diags := slices.Concat(bodyDiags, afterDiags)
	if built.node != nil {
		// The node keeps the content vocabulary the entry writes where it holds
		// none, as the entry's own node would (recordUnplacedContent).
		keeping := unplacedContent(loweringContext, entry.schema.Schema, built.node, entry.pointer)
		diags = append(diags, keepAround(loweringContext, placement, &built, entry.schema.Schema, entry.pointer, keeping)...)
	} else {
		built.id = ref.Target
	}
	return built, diags
}

// resolvePassedOverRefs resolves each $ref of refinementValue but its
// principal: nothing else may lower what a $ref the principal was chosen over
// names.
func resolvePassedOverRefs(loweringContext lowering.Ctx, types *compile.Types, refinementValue refinement) {
	for _, entry := range refinementValue.comp.entries {
		if entry.schema.Ref != nil && !refinementValue.principalIs(entry) {
			resolveSchemaRef(loweringContext, types, entry.schema)
		}
	}
}

// refinedShape describes what the position the refinement of comp decides
// lowered to, for the reports of what it keeps and of conjuncts sharing no
// value, principal being the entry chosen and positionNode the node the
// position owns, nil for none. Only a $ref principal makes it a use of a
// conjunct, named as comp's subject names them; choosing none lowers by the
// keywords beside them (undecidedShape); an inline principal is named as
// written alone: the reference it collapses or expands to (referenceOutcome),
// its node as its builder names it (named), else the node at the position or
// the Scalar keeping.
func refinedShape(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, principal *allOfEntry, positionNode ir.TypeDef,
	named string,
) string {
	switch {
	case principal == nil && decisionOf(loweringContext, schema).outcome == decisionRefinesNullIntersection:
		return nodeShape(ir.KindEnum)
	case principal == nil:
		return undecidedShape
	case principal.schema.Ref != nil && comp.subject() == "this schema":
		return "a use of one of its conjuncts"
	case principal.schema.Ref != nil:
		return "a use of one of its allOf conjuncts"
	}
	if entryUnionPassesOverAnother(loweringContext, schema) {
		// The union passed over conjoins, so the chosen one collapses no more
		// than one schema writing both does (passesOverAnother).
		if _, ok := positionNode.(*ir.Union); ok {
			key := loweredKeyword(loweringContext, schema, principal.schema.Schema)
			return "the Union of its " + string(key)
		}
	} else if shape, _ := referenceOutcome(loweringContext, principal.schema.Schema, principal.pointer); shape == expandedShape ||
		shape == collapsedShape && unionCollapses(loweringContext, schema, principal.schema.Schema) {
		// A union the position's conjunction leaves null alone or with a dead
		// branch is no collapse there, however it reads alone.
		return shape
	}
	if named != "" {
		return named
	}
	if positionNode != nil {
		return nodeShape(positionNode.Kind())
	}
	return nodeShape(ir.KindScalar)
}

// primitiveKinds are the kinds a primitive holds.
const primitiveKinds = kindString | kindNumber | kindBoolean

// undecidedTypes returns the types s lowers by where its allOf refines choosing
// no entry: the kinds its conjuncts admit together, null aside (lowersTo), and
// where they state value sets of the members those share (sharedKinds), in one
// order whatever the order written. It returns none, the top type, where those
// are none, every kind, or read by the kind-inference policy, or hold an
// object or an array no entry was chosen to shape, but for a read a bound cut,
// which names its kinds (cutRead). The decision turns on no pointer.
func undecidedTypes(loweringContext lowering.Ctx, schema *statement.Schema) []statement.JSONSchemaTypeName {
	decision := decisionOf(loweringContext, schema)
	// A principal the keywords beside the allOf are chooses no entry, so the
	// types are read here as where none is chosen.
	if _, principalIsEntry := namedEntry(decision.principal()); !decision.refines() || principalIsEntry || decision.outcome == decisionRefinesKeepingAllOfWhole {
		return nil
	}
	kinds, inferred := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	kinds &= sharedKinds(decision.refinement.admittedTogether) &^ kindNull
	named := decision.refinement.kindsNamed && kinds != everyKindButNull
	if kinds == 0 || !named && (kinds&^primitiveKinds != 0 || inferred) {
		return nil
	}
	var out []statement.JSONSchemaTypeName
	if kinds&kindObject != 0 {
		out = append(out, statement.KindObject)
	}
	if kinds&kindArray != 0 {
		out = append(out, statement.KindArray)
	}
	if kinds&kindString != 0 {
		out = append(out, statement.KindString)
	}
	switch kinds & kindNumber {
	case 0:
	case kindInteger:
		out = append(out, statement.KindInteger)
	default:
		out = append(out, statement.KindNumber)
	}
	if kinds&kindBoolean != 0 {
		out = append(out, statement.KindBoolean)
	}
	return out
}

// sharedKinds returns the kinds of what admittedTogether, what the conjuncts of
// a refinement admit together as its choice reads them, holds: where they
// state value sets, the kinds of the members every set shares, as an instance
// satisfies each set only as a member of it; else its kinds.
func sharedKinds(admittedTogether admitted) kindSet {
	if !admittedTogether.fixed {
		return admittedTogether.kinds
	}
	var out kindSet
	for _, kind := range admittedTogether.members {
		out |= kind
	}
	return out
}

// undecidedShape describes what a refinement choosing no entry lowers to, for
// the report of what an entry of it keeps.
const undecidedShape = "what the keywords beside it say, as no entry of it is the one it lowers from " +
	"(where they name no kind, the primitive kinds its entries admit together, else the top type)"

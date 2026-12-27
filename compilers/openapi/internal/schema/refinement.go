// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// lowerPrincipal lowers refined's principal where schema, written at
// pointer, refines (docs/compilers/openapi.md#allof-refinement): an inline
// entry's node sits at pointer for the whole conjunction, its children and
// reports where they are written.
func lowerPrincipal(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer, refined refinement,
) (builtPosition, []ir.Diagnostic) {
	entry := refined.principal
	resolvePassedOverRefs(loweringContext, types, refined.comp.entries, entry)
	if entry.schema.Ref != nil {
		ref, diags := schemaRefHomed(loweringContext, types, depth, entry.schema, entry.pointer, annotation.OwnerTypeNode)
		return builtPosition{id: ref.Target}, diags
	}
	placement := nodePlacement{position: schema, positionPointer: pointer, homes: boundsHeldAt(loweringContext, schema, pointer), flatSpellingType: refined.besideRef.flatSpellingTypeOf(entry.schema.Schema)}
	built, ref, nodeDiags, afterDiags := lowerSchemaNode(loweringContext, types, depth, entry.schema.Schema, entry.pointer, placement)
	diags := slices.Concat(nodeDiags, afterDiags)
	if built.node != nil {
		// The node keeps the content vocabulary the entry writes where it holds
		// none, as the entry's own node would (recordUnplacedContent).
		keeping := unplacedContent(loweringContext, entry.schema.Schema, built.node, entry.pointer)
		diags = append(diags, keepAround(loweringContext, placement.position, placement.positionPointer, &built, entry.schema.Schema, entry.pointer, keeping)...)
	} else {
		built.id = ref.Target
	}
	return built, diags
}

// resolvePassedOverRefs resolves each $ref of entries but principal: nothing
// else may lower what a $ref the principal was chosen over names.
func resolvePassedOverRefs(loweringContext schemactx.Context, types *compilerkit.TypeInterner, entries []allOfEntry, principal *allOfEntry) {
	for _, entry := range entries {
		if entry.schema.Ref != nil && (principal == nil || principal.pointer != entry.pointer || principal.schema != entry.schema) {
			resolveSchemaRef(loweringContext, types, entry.schema)
		}
	}
}

// refinedShape describes what the position the refinement of comp decides
// lowered to, for the reports of what it keeps and of conjuncts sharing no
// value: a use of a conjunct for a $ref principal, and for an inline one what
// it lowers to written alone.
func refinedShape(loweringContext schemactx.Context, schema *schemaast.Schema, subject string, principal *allOfEntry, positionNode ir.TypeDef,
	named string,
) string {
	_, isNullIntersection := decisionOf(loweringContext, schema).(refinedNullIntersectionDecision)
	switch {
	case principal == nil && isNullIntersection:
		return nodeShape(ir.KindEnum)
	case principal == nil:
		return undecidedShape
	case principal.schema.Ref != nil && subject == "this schema":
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

// undecidedTypes returns the types schema lowers by where its allOf refines
// choosing no entry: the kinds its conjuncts admit together, null aside, in
// one order whatever the order written. It returns none, the top type, for
// kinds holding an object or an array, or inferred, unless a bound cut named
// them.
func undecidedTypes(loweringContext schemactx.Context, schema *schemaast.Schema) []schemaast.JSONSchemaTypeName {
	decision := decisionOf(loweringContext, schema)
	// A principal the keywords beside the allOf are chooses no entry, so the
	// types are read here as where none is chosen.
	refined, refines := decisionRefines(decision)
	_, keepsAllOfWhole := decision.(refinedKeepingAllOfWholeDecision)
	if _, principalIsEntry := namedEntry(decisionPrincipal(decision)); !refines || principalIsEntry || keepsAllOfWhole {
		return nil
	}
	kinds, inferred := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	kinds &= sharedKinds(refined.admittedTogether) &^ kindNull
	named := refined.kindsNamed && kinds != everyKindButNull
	if kinds == 0 || !named && (kinds&^primitiveKinds != 0 || inferred) {
		return nil
	}
	var out []schemaast.JSONSchemaTypeName
	if kinds&kindObject != 0 {
		out = append(out, schemaast.KindObject)
	}
	if kinds&kindArray != 0 {
		out = append(out, schemaast.KindArray)
	}
	if kinds&kindString != 0 {
		out = append(out, schemaast.KindString)
	}
	switch kinds & kindNumber {
	case 0:
	case kindInteger:
		out = append(out, schemaast.KindInteger)
	default:
		out = append(out, schemaast.KindNumber)
	}
	if kinds&kindBoolean != 0 {
		out = append(out, schemaast.KindBoolean)
	}
	return out
}

// sharedKinds returns the kinds admittedTogether holds: where the conjuncts
// state value sets, the kinds of the members they share, as an instance
// satisfies each set only as a member of it.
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

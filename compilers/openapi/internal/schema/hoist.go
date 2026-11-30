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
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// builtPosition is what one lowering visit made at its position: the ID it
// lowered to, and, where this visit built the node there, that node in hand,
// what an inline principal's readers and build claim of it for the frame
// owning the node to settle, how its builder names it (shape), what the build
// read of the schema, and whether it holds unevaluatedProperties:false as a
// closure (a Model closed after composition, or a union one of whose own
// variants is).
type builtPosition struct {
	node                   ir.TypeDef // nil: found built, a shared primitive, or a reference
	claims                 annotation.KeptKeywordClaims
	id                     ir.TypeID
	shape                  string
	read                   keySet
	closesAfterComposition bool
}

// internNode derives pointer's stable TypeID and TypeCommon once, then interns
// build's result under that ID. It returns a builtPosition whose node is set
// only on the visit that built it, so outer frames finish the node as the
// stack unwinds and revisits write nothing. build receives the shared
// TypeCommon and returns what it read of the schema it builds from.
//
// A $ref promises the node rather than building it (resolvePointer), so every
// lowering reaching pointer does so in its own position's context, and the
// first build stands for all.
func internNode(loweringContext lowering.Ctx, ts *compile.Types, pointer jsontext.Pointer, build func(common ir.TypeCommon) (ir.TypeDef, keySet)) builtPosition {
	id := loweringContext.IDs().ForPointer(pointer)
	var built builtPosition
	built.id = ts.Intern(loweringContext.IDs().Coordinate(pointer), id, func() ir.TypeDef {
		td, read := build(commonFor(loweringContext, id, pointer))
		if !ir.IsNilTypeDef(td) {
			built.node = td
			built.read = read
			built.closesAfterComposition = closedAfterComposition(td)
		}
		return td
	})
	return built
}

// commonFor builds the TypeCommon shared by every hoisted node at pointer. A
// top-level component schema is named (source + canonical words); any deeper
// inline position is anonymous and carries only the hint its coordinate names
// it by (lowering.NameAt), whichever lowering builds it.
func commonFor(loweringContext lowering.Ctx, id ir.TypeID, pointer jsontext.Pointer) ir.TypeCommon {
	common := ir.TypeCommon{
		ID:         id,
		Provenance: loweringContext.Place().At(pointer),
	}
	switch name, state := ids.ComponentSchema(pointer); state {
	case ids.NamedComponent:
		common.Name = ir.NamingFor(name)
	case ids.UnnamedComponent:
		// A component schema keyed "" is a declared top-level component in
		// OpenAPISpace (Anonymous: false), carrying a minted "empty" hint
		// (departing from GitHub #405).
		common.Name = compile.NamingHint(lowering.NameAt(loweringContext, pointer))
	default:
		common.Anonymous = true
		common.Name = compile.NamingHint(lowering.NameAt(loweringContext, pointer))
	}
	return common
}

// internOwnNode interns the node the position js, written at pointer, owns
// where it lowered to ref, a use of what ref names, and nothing else built one:
// over an object alone the Model composing it, as the allOf of its $ref alone
// composes it, so no Scalar stands over a model; over any other target, one
// no node answers, or where the use admits null, which a Base does not carry,
// the Scalar alias (docs/compilers/openapi.md#allof-classification).
func internOwnNode(loweringContext lowering.Ctx, ts *compile.Types, js *statement.Statement, pointer jsontext.Pointer, ref ir.TypeRef,
) (builtPosition, []ir.Diagnostic) {
	if kinds, _ := lowersTo(loweringContext, js); ref.Nullable || kinds != kindObject || !stated(js.Schema) {
		return internAlias(loweringContext, ts, js.Schema, pointer, ref, stand{})
	}
	comp := newAllOfComposition(pointer, []allOfEntry{{schema: js, pointer: pointer}})
	if js.Ref == nil {
		comp = readAllOf(loweringContext, js.Schema, pointer)
	}
	if !slices.ContainsFunc(comp.entries, func(allOfEntryValue allOfEntry) bool {
		if allOfEntryValue.schema.Ref == nil {
			return false
		}
		_, resolved := resolveSchemaRef(loweringContext, ts, allOfEntryValue.schema)
		return resolved
	}) {
		// The reference lowered to the top type, already reported.
		return internAlias(loweringContext, ts, js.Schema, pointer, ref, stand{})
	}
	var diags []ir.Diagnostic
	var claims annotation.KeptKeywordClaims
	built := internNode(loweringContext, ts, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		td, read, modelDiags := composeModel(loweringContext, ts, TopLevelDepth, js.Schema, pointer, true, common, comp, &claims)
		diags = modelDiags
		return td, read
	})
	built.claims.Join(claims)
	return built, diags
}

// internAlias interns a Scalar at pointer whose Base is target, so a component
// (or a sibling-carrying schema) whose body lowered to a shared or referenced
// target still owns a resolvable node at its own TypeID. It carries the value
// constraints schema writes that the types the position admits take
// (boundKinds), and the exclusive modifier no Constraints field holds, for the
// reason hoistScalar records.
func internAlias(loweringContext lowering.Ctx, ts *compile.Types, schema *statement.Schema, pointer jsontext.Pointer, target ir.TypeRef,
	st stand,
) (builtPosition, []ir.Diagnostic) {
	var kept ir.Unmodeled
	foldedEntries := positionFoldedEntries(loweringContext, schema, pointer, target)
	if st.of != nil {
		foldedEntries = st.foldedEntries(loweringContext, schema, pointer)
	}
	cons, diags := ConstraintsOf(loweringContext, &kept, schema, foldedEntries, pointer, boundHomes{value: st.takes(loweringContext, schema)})
	return internAliasHolding(loweringContext, ts, cons, kept, boundsRead(schema, st.takes(loweringContext, schema), nil), st.pointer(pointer), target), diags
}

// scalarBase is the Base of the Scalar a schema's position builds over target,
// that position standing where st says: target admitting null where the
// position's own schema does, as every Scalar's Base says
// (docs/ir/scalars.md#aliases), so an alias keeping a keyword beside its body,
// or a restriction its format names, says of null what an alias keeping
// nothing does.
func scalarBase(loweringContext lowering.Ctx, schema *statement.Schema, st stand, target ir.TypeID) ir.TypeRef {
	return nullVerdictOf(loweringContext, loweringContext.Statements().Read(st.position(schema))).ref(loweringContext, target)
}

// internReferenceAlias is internAlias for the home of a declaration whose
// unread keywords left it no node, which also holds the collection bounds s
// writes. A position that reached a shared node with one written had its alias
// hoisted by the keeping of unread keywords first, so this reads none it also
// keeps.
func internReferenceAlias(loweringContext lowering.Ctx, ts *compile.Types, schema *statement.Schema, pointer jsontext.Pointer, target ir.TypeRef,
) (builtPosition, []ir.Diagnostic) {
	var kept ir.Unmodeled
	cons, diags := referenceConstraintsOf(loweringContext, &kept, schema, positionFoldedEntries(loweringContext, schema, pointer, target), target, pointer)
	return internAliasHolding(loweringContext, ts, cons, kept, referenceReads(loweringContext, schema), pointer, target), diags
}

// internAliasHolding interns the alias over target, holding the bounds its caller
// read, those of read, and the keyword kept beside them.
func internAliasHolding(loweringContext lowering.Ctx, ts *compile.Types, cons *ir.Constraints, kept ir.Unmodeled, read keySet,
	pointer jsontext.Pointer, target ir.TypeRef,
) builtPosition {
	return internNode(loweringContext, ts, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		common.Unmodeled = annotation.MergeUnmodeled(common.Unmodeled, kept)
		return &ir.Scalar{TypeCommon: common, Base: new(target), Constraints: cons}, read
	})
}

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

// oneRefRest is the rest of a position's conjunction where it holds one $ref,
// to a scalar no enum is (oneRefRestOf): root, what that chain of $refs ends
// on, and unionEntryRel, the Rel of the inline entry writing the union the
// conjunction lowers, empty where the position writes it.
type oneRefRest struct {
	root          scalarRoot
	unionEntryRel jsontext.Pointer
}

// oneRefRestOf returns the body of schema's conjunction where it holds one
// $ref, whose chain ends within its bounds on a schema of one primitive kind no
// enum is (scalarChainOf), and beside it, of a shape, only a type naming that
// kind and value bounds, on schema or its inline entries; the union it chooses,
// passing over none, written by schema or by any inline entry of its flattened
// allOf, the $ref's own among them. Each live branch of that union is the allOf
// of the body and itself (refConjoinedVariant), wherever each is written.
func oneRefRestOf(loweringContext lowering.Ctx, schema *statement.Schema) (oneRefRest, bool) {
	conjunctionRead := readConjunction(loweringContext, schema)
	loweredUnion, ok := conjunctionRead.loweredUnion()
	if !ok || len(conjunctionRead.passed()) > 0 {
		return oneRefRest{}, false
	}
	holder := loweredUnion.rel
	if loweredUnion.holder == schema {
		holder = ""
	}
	ref, one := oneRefEntry(loweringContext, schema)
	if !one {
		return oneRefRest{}, false
	}
	chain, within := scalarChainOf(loweringContext, ref)
	if !within || !chain.ok || chain.root.enum || slices.ContainsFunc(readConjunction(loweringContext, schema).written, func(written *statement.Schema) bool {
		return !writesOnlyBound(written, chain.root.jsonType)
	}) {
		return oneRefRest{}, false
	}
	return oneRefRest{root: chain.root, unionEntryRel: holder}, true
}

// oneRefEntry returns the one $ref among the conjuncts of schema's flattened
// allOf, its own $ref among them, and false where it writes none or several, or
// nests one past statement.MaxFlattenDepth. oneRefRestOf holds schema and its
// inline conjuncts, the union's holder and each wrapper among them, to a type
// naming the $ref's kind and bounds (writesOnlyBound).
func oneRefEntry(loweringContext lowering.Ctx, schema *statement.Schema) (*statement.Statement, bool) {
	var ref *statement.Statement
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		switch {
		case !stated(entry.Schema):
		case entry.Ref != nil && ref != nil, entry.Capped:
			return nil, false
		case entry.Ref != nil:
			ref = loweringContext.Statements().Read(entry.Schema)
		}
	}
	return ref, ref != nil
}

// writesOnlyBound reports whether schema writes, of a shape, only a type
// naming kind, any one where kind is empty, and value bounds, beside keys
// saying nothing of a value, a discriminator and its own allOf and unions.
func writesOnlyBound(schema *statement.Schema, kind statement.JSONSchemaTypeName) bool {
	return !slices.ContainsFunc(schema.Keys, func(key statement.Key) bool {
		switch {
		case !bodyKeyword(schema, key):
			return false
		case key.Name == "type":
			types := schema.Types()
			return len(types) != 1 || kind != "" && types[0] != kind
		default:
			return !slices.Contains(valueConstraintKeywords, key.Name)
		}
	})
}

// bodyKeyword reports whether key, which schema, a body, writes beside its
// unions, says what each variant conjoins: none saying nothing of a value
// (keySaysNothing), a discriminator, an allOf or a union, which the
// position's own node keeps.
func bodyKeyword(schema *statement.Schema, key statement.Key) bool {
	return !isUnionKeyword(key.Name) && key.Name != "allOf" && key.Name != "discriminator" && !keySaysNothing(schema, key)
}

// writesBesideUnion reports whether schema writes a keyword beside its
// unions, its allOf and its $ref that says anything of a value but a
// discriminator: a type, a value set, a bound or another keyword saying more
// of the body.
func writesBesideUnion(schema *statement.Schema) bool {
	return slices.ContainsFunc(schema.Keys, func(key statement.Key) bool { return bodyKeyword(schema, key) })
}

// notBodyKeywords returns the keys schema and its inline entries write that no
// variant of the union beside its body conjoins (bodyKeyword): its unions,
// their notes and the rest the position's own node keeps.
func notBodyKeywords(loweringContext lowering.Ctx, schema *statement.Schema) []string {
	var out []string
	conjunctList := []*statement.Schema{schema}
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if entry.Ref == nil {
			conjunctList = append(conjunctList, entry.Schema)
		}
	}
	for _, conjunctSchema := range conjunctList {
		for _, key := range conjunctSchema.Keys {
			if !bodyKeyword(conjunctSchema, key) && key.Name != "allOf" && !slices.Contains(out, key.Name) {
				out = append(out, key.Name)
			}
		}
	}
	return out
}

// conjoinedOneRefRest returns the body of schema's conjunction where the union
// it chooses lowers as the Union of its live branches, each conjoined with a
// body holding one $ref (oneRefRestOf), and false otherwise.
func conjoinedOneRefRest(loweringContext lowering.Ctx, schema *statement.Schema) (oneRefRest, bool) {
	if readLoweredUnion(loweringContext, schema).besideRest != unionConjoined {
		return oneRefRest{}, false
	}
	return oneRefRestOf(loweringContext, schema)
}

// oneRefRestBounds returns the value bounds rest, the body of position's
// conjunction, written at at, writes beside its $ref, on position and on each
// of its inline entries, of the kind its $ref's target is: those the Union
// holds, as beside a body naming its type inline, the variants holding none
// (refConjoinedVariant), and none a variant's root marks, which the Union
// keeps where each is written (conjoinedUnionRoot). It returns what it read of
// reader, the position or the inline principal taking its place.
func oneRefRestBounds(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, reader, position *statement.Schema, at jsontext.Pointer, rest oneRefRest,
) (*ir.Constraints, keySet, annotation.KeptReports) {
	var entries []annotation.FlattenedAllOfEntry
	for _, entry := range loweringContext.Statements().Read(position).Entries {
		if entry.Ref == nil && stated(entry.Schema) {
			entries = append(entries, flattenedEntryAt(loweringContext, entry.Schema, at+entry.Rel))
		}
	}
	takes := kindsOfTypeName(rest.root.jsonType)
	root, _ := conjoinedUnionRoot(loweringContext, position)
	homes := boundHomes{value: takes}.heldOver(root, takes)
	cons, kept, reports := boundsKept(loweringContext, *unmodeled, position, entries, at, homes.value)
	*unmodeled = annotation.MergeUnmodeled(*unmodeled, kept)
	reports = append(reports, textBoundsKept(loweringContext, unmodeled, position, writtenKept(position, homes.heldText), at, root)...)
	for _, entry := range entries {
		reports = append(reports, textBoundsKept(loweringContext, unmodeled, entry.Node, writtenKept(entry.Node, homes.heldText), entry.At, root)...)
	}
	return cons, nodeBoundsRead(reader, homes.value, cons, *unmodeled), reports
}

// conjoinedEntry reports whether entry, of schema's allOf, is a conjunct of
// the body each variant of the union schema's conjunction chooses conjoins
// (refConjoinedVariant), so no refinement of schema keeps it: one but the
// entry writing that union.
func conjoinedEntry(loweringContext lowering.Ctx, schema *statement.Schema, entry allOfEntry) bool {
	if _, conjoined := conjoinedOneRefRest(loweringContext, schema); !conjoined {
		return false
	}
	loweredUnion, _ := readConjunction(loweringContext, schema).loweredUnion()
	return entry.schema.Schema != loweredUnion.holder
}

// refConjoinedVariant is the variant over branch, a live branch written at
// variantPointer, of a union beside body, whose conjunction's body is one $ref
// (oneRefRestOf): what the allOf of that $ref, the type written beside it, and
// branch lowers to, lowered by the conjunction lowering itself over them
// (statement.MemoizingSchemaReader.Conjoined), its node minted at the branch's
// key (composedVariantKey) in place of the position's own (lowering.Minting).
// The body's notes and its own bounds stay the position's, which the Union
// holds as beside a body naming its type inline.
func refConjoinedVariant(loweringContext lowering.Ctx, types *compile.Types, depth int, branch *statement.Statement, variantPointer jsontext.Pointer,
	body composedBody, rest oneRefRest,
) (ir.TypeRef, []ir.Diagnostic) {
	position := body.comp.pointer
	conjunction := loweringContext.Statements().Conjoined(body.schema, slices.Concat(notBodyKeywords(loweringContext, body.schema), valueConstraintKeywords), rest.unionEntryRel, branch,
		variantPointer[len(position):])
	minting := lowering.Minting(loweringContext, position, composedVariantKey(body, variantPointer), variantPointer)
	return Ref(minting, types, depth, conjunction, position)
}

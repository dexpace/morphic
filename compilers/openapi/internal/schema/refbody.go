// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// refBody is the body of a position's conjunction where it holds one $ref, to
// a scalar no enum is (refBodyOf): what that chain of $refs ends on, and the
// Rel of the inline entry writing the union the conjunction elects, empty
// where the position writes it.
type refBody struct {
	root   scalarRoot
	holder jsontext.Pointer
}

// refBodyOf returns the body of schema's conjunction where it holds one $ref,
// whose chain ends within its bounds on a schema of one primitive kind no enum
// is (scalarChainOf), and beside it, of a shape, only a type naming that kind
// and value bounds, on schema or its inline entries; the union it elects, passing over none,
// written by schema or by an inline entry of its allOf writing nothing else of
// a shape. Each live branch of that union is the allOf of the body and itself
// (refConjoinedVariant).
func refBodyOf(loweringContext lowering.Ctx, schema *statement.Schema) (refBody, bool) {
	c := readConjunction(loweringContext, schema)
	elected, ok := c.electedUnion()
	if !ok || len(c.passed()) > 0 {
		return refBody{}, false
	}
	holder := elected.rel
	if elected.holder == schema {
		holder = ""
	}
	ref, writers, one := oneRefEntry(loweringContext, schema, holder)
	if !one {
		return refBody{}, false
	}
	chain, within := scalarChainOf(loweringContext, ref)
	if !within || !chain.ok || chain.root.enum || slices.ContainsFunc(writers, func(writer *statement.Schema) bool {
		return !writesOnlyBound(writer, chain.root.jsonType)
	}) {
		return refBody{}, false
	}
	return refBody{root: chain.root, holder: holder}, true
}

// oneRefEntry returns the one $ref among the conjuncts of schema's flattened
// allOf, its own $ref among them, and schema and its other inline conjuncts,
// which refBodyOf holds to a type naming the $ref's kind and bounds
// (writesOnlyBound), where holder is a direct entry writing the union and
// nothing else of a shape, no $ref and no allOf; and false otherwise.
func oneRefEntry(loweringContext lowering.Ctx, schema *statement.Schema, holder jsontext.Pointer) (*statement.Statement, []*statement.Schema, bool) {
	if holder != "" && (strings.Count(string(holder), "/") != 2 || !strings.HasPrefix(string(holder), "/allOf/")) {
		return nil, nil, false
	}
	var ref *statement.Statement
	writers := []*statement.Schema{schema}
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		held := holder != "" && (entry.Rel == holder || strings.HasPrefix(string(entry.Rel), string(holder)+"/"))
		switch {
		case held && (entry.Rel != holder || entry.Ref != nil || entry.Wrapper || writesBesideUnion(entry.Schema)):
			// The conjunction leaves the holder out whole, so it holds the
			// union alone.
			return nil, nil, false
		case held, !stated(entry.Schema):
		case entry.Ref != nil && ref != nil, entry.Wrapper, entry.Capped:
			return nil, nil, false
		case entry.Ref != nil:
			ref = loweringContext.Statements().Read(entry.Schema)
		default:
			writers = append(writers, entry.Schema)
		}
	}
	return ref, writers, ref != nil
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
	return !slices.Contains([]string{"oneOf", "anyOf", "allOf", "discriminator"}, key.Name) && !keySaysNothing(schema, key)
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
	writers := []*statement.Schema{schema}
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if entry.Ref == nil {
			writers = append(writers, entry.Schema)
		}
	}
	for _, writer := range writers {
		for _, key := range writer.Keys {
			if !bodyKeyword(writer, key) && key.Name != "allOf" && !slices.Contains(out, key.Name) {
				out = append(out, key.Name)
			}
		}
	}
	return out
}

// conjoinedRefBody returns the body of schema's conjunction where the union it
// elects lowers as the Union of its live branches, each conjoined with a body
// holding one $ref (refBodyOf), and false otherwise.
func conjoinedRefBody(loweringContext lowering.Ctx, schema *statement.Schema) (refBody, bool) {
	if readElectedUnion(loweringContext, schema).standing != unionConjoined {
		return refBody{}, false
	}
	return refBodyOf(loweringContext, schema)
}

// refBodyBounds returns the value bounds ref, the body of position's
// conjunction, written at at, writes beside its $ref, on position and on its
// inline entries but the union's holder, of the kind its $ref's target is:
// those the Union holds, as beside a body naming its type inline, the
// variants holding none (refConjoinedVariant), and none a variant's root
// marks, which the Union keeps where each is written (conjoinedUnionRoot). It
// returns what it read of position.
func refBodyBounds(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, position *statement.Schema, at jsontext.Pointer, ref refBody,
) (*ir.Constraints, keySet, []ir.Diagnostic) {
	var entries []annotation.FoldedAllOfEntry
	for _, entry := range loweringContext.Statements().Read(position).Entries {
		if entry.Ref == nil && stated(entry.Schema) && entry.Rel != ref.holder {
			entries = append(entries, foldedEntryAt(loweringContext, entry.Schema, at+entry.Rel))
		}
	}
	takes := kindOfType(ref.root.jsonType)
	root, _ := conjoinedUnionRoot(loweringContext, position)
	homes := boundHomes{value: takes}.heldOver(root, takes)
	cons, diags := ConstraintsOf(loweringContext, unmodeled, position, entries, at, homes.value)
	diags = append(diags, keepTextBounds(loweringContext, unmodeled, position, writtenKept(position, homes.heldText), at, root)...)
	for _, entry := range entries {
		diags = append(diags, keepTextBounds(loweringContext, unmodeled, entry.Node, writtenKept(entry.Node, homes.heldText), entry.At, root)...)
	}
	return cons, nodeBoundsRead(position, homes.value, cons, *unmodeled), diags
}

// conjoinedEntry reports whether entry, of schema's allOf, is a conjunct of
// the body each variant of the union schema's conjunction elects conjoins
// (refConjoinedVariant), so no refinement of schema keeps it: one but the
// entry writing that union.
func conjoinedEntry(loweringContext lowering.Ctx, schema *statement.Schema, entry allOfEntry) bool {
	if _, conjoined := conjoinedRefBody(loweringContext, schema); !conjoined {
		return false
	}
	elected, _ := readConjunction(loweringContext, schema).electedUnion()
	return entry.schema.Schema != elected.holder
}

// refConjoinedVariant is the variant over b, a live branch written at vptr,
// of a union beside body, whose conjunction's body is one $ref (refBodyOf):
// what the allOf of that $ref, the type written beside it, and b lowers to,
// lowered by the conjunction lowering itself over them
// (statement.MemoizingSchemaReader.Conjoined), its node minted at the branch's
// key (composedVariantKey) in place of the position's own (lowering.Minting).
// The body's notes and its own bounds stay the position's, which the Union
// holds as beside a body naming its type inline.
func refConjoinedVariant(loweringContext lowering.Ctx, ts *compile.Types, depth int, b *statement.Statement, vptr jsontext.Pointer,
	body composedBody, ref refBody,
) (ir.TypeRef, []ir.Diagnostic) {
	position := body.comp.pointer
	conjunction := loweringContext.Statements().Conjoined(body.schema, slices.Concat(notBodyKeywords(loweringContext, body.schema), valueConstraintKeywords), ref.holder, b,
		vptr[len(position):])
	minting := lowering.Minting(loweringContext, position, composedVariantKey(body, vptr), vptr)
	return Ref(minting, ts, depth, conjunction, position)
}

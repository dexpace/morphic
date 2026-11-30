// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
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
// naming kind, any one where kind is empty, and value bounds, beside notes,
// extensions, identifiers, a discriminator and its own allOf and unions.
func writesOnlyBound(schema *statement.Schema, kind statement.JSONSchemaTypeName) bool {
	return !slices.ContainsFunc(schema.Keys, func(key statement.Key) bool {
		switch {
		case !bodyKeyword(key.Name):
			return false
		case key.Name == "type":
			types := schema.Types()
			return len(types) != 1 || kind != "" && types[0] != kind
		default:
			return !slices.Contains(valueConstraintKeywords, key.Name)
		}
	})
}

// bodyKeyword reports whether a keyword a body writes beside its unions says
// what each variant conjoins: none of a note, an extension, an identifier, a
// discriminator, an allOf or a union, which the position's own node keeps.
func bodyKeyword(name string) bool {
	return !slices.Contains([]string{"oneOf", "anyOf", "allOf", "discriminator"}, name) && !slices.Contains(noteKeywords, name) &&
		!strings.HasPrefix(name, "x-") && !strings.HasPrefix(name, "$")
}

// writesBesideUnion reports whether schema writes a keyword beside its
// unions, its allOf and its $ref but for notes, extensions, identifiers and a
// discriminator: a type, a value set, a bound or another keyword saying more
// of the body.
func writesBesideUnion(schema *statement.Schema) bool {
	return slices.ContainsFunc(schema.Keys, func(key statement.Key) bool { return bodyKeyword(key.Name) })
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
			if !bodyKeyword(key.Name) && key.Name != "allOf" && !slices.Contains(out, key.Name) {
				out = append(out, key.Name)
			}
		}
	}
	return out
}

// conjoinsRefBody reports whether the union schema's conjunction elects lowers
// as the Union of its live branches, each conjoined with a body that is one
// $ref (refBodyOf).
func conjoinsRefBody(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	if readElectedUnion(loweringContext, schema).standing != unionConjoined {
		return false
	}
	_, isRef := refBodyOf(loweringContext, schema)
	return isRef
}

// conjoinedEntry reports whether entry, of schema's allOf, is a conjunct of
// the body each variant of the union schema's conjunction elects conjoins
// (refConjoinedVariant), so no refinement of schema keeps it: one but the
// entry writing that union.
func conjoinedEntry(loweringContext lowering.Ctx, schema *statement.Schema, entry allOfEntry) bool {
	if !conjoinsRefBody(loweringContext, schema) {
		return false
	}
	elected, _ := readConjunction(loweringContext, schema).electedUnion()
	return entry.schema.Schema != elected.holder
}

// refConjoinedVariant is the variant over b, a live branch written at vptr,
// of a union beside body, whose conjunction's body is one $ref (refBodyOf):
// what the allOf of that body and b lowers to, lowered by the conjunction
// lowering itself over the two (statement.MemoizingSchemaReader.Conjoined), its
// node minted at the branch's key (composedVariantKey) in place of the
// position's own (lowering.Minting). The body's notes stay the position's.
func refConjoinedVariant(loweringContext lowering.Ctx, ts *compile.Types, depth int, b *statement.Statement, vptr jsontext.Pointer,
	body composedBody, ref refBody,
) (ir.TypeRef, []ir.Diagnostic) {
	position := body.comp.pointer
	conjunction := loweringContext.Statements().Conjoined(body.schema, notBodyKeywords(loweringContext, body.schema), ref.holder, b,
		vptr[len(position):])
	minting := lowering.Minting(loweringContext, position, composedVariantKey(body, vptr), vptr)
	return Ref(minting, ts, depth, conjunction, position)
}

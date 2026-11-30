// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// refBody is the one $ref the body of a conjunction is: its statement, written
// at rel below the position, and the scalar its chain of $refs ends on.
type refBody struct {
	st   *statement.Statement
	rel  jsontext.Pointer
	root scalarRoot
}

// refBodyOf returns the $ref the body of schema's conjunction is, where the
// body is that one $ref, to a scalar no enum is: schema and its inline entries
// write no type, value set or keyword of a shape or a narrowing beside the
// unions, and one entry alone is a $ref, whose chain ends within its bounds on
// a schema of one primitive kind (scalarChainOf). Its branches are each
// conjoined with it (refConjoinedVariant).
func refBodyOf(loweringContext lowering.Ctx, schema *statement.Schema) (refBody, bool) {
	st, rel, one := oneRefEntry(loweringContext, schema)
	if !one {
		return refBody{}, false
	}
	chain, within := scalarChainOf(loweringContext, st)
	if !within || !chain.ok || chain.root.enum {
		return refBody{}, false
	}
	return refBody{st: st, rel: rel, root: chain.root}, true
}

// oneRefEntry returns the one $ref entry of schema's flattened allOf, its own
// $ref among them, and where it is written below schema, where schema and its
// inline entries write nothing beside their unions (writesBesideUnion), and
// false otherwise.
func oneRefEntry(loweringContext lowering.Ctx, schema *statement.Schema) (*statement.Statement, jsontext.Pointer, bool) {
	if writesBesideUnion(schema) {
		return nil, "", false
	}
	var st *statement.Statement
	var rel jsontext.Pointer
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		switch {
		case !stated(entry.Schema):
		case entry.Ref == nil && writesBesideUnion(entry.Schema), entry.Ref != nil && st != nil:
			return nil, "", false
		case entry.Ref != nil:
			st, rel = loweringContext.Statements().Read(entry.Schema), entry.Rel
		}
	}
	return st, rel, st != nil
}

// writesBesideUnion reports whether schema writes a keyword beside its
// unions, its allOf and its $ref but for notes, extensions, identifiers and a
// discriminator: a type, a value set, a bound or another keyword saying more
// of the body.
func writesBesideUnion(schema *statement.Schema) bool {
	return slices.ContainsFunc(schema.Keys, func(key statement.Key) bool {
		switch {
		case slices.Contains([]string{"oneOf", "anyOf", "allOf", "discriminator"}, key.Name), slices.Contains(noteKeywords, key.Name):
			return false
		default:
			return !strings.HasPrefix(key.Name, "x-") && !strings.HasPrefix(key.Name, "$")
		}
	})
}

// conjoinedRef reports whether entry, of schema's allOf, is the $ref its body
// is (refBodyOf), which each variant of the union its conjunction elects
// conjoins with (unionConjoined), so no refinement of schema keeps it.
func conjoinedRef(loweringContext lowering.Ctx, schema *statement.Schema, entry allOfEntry) bool {
	if entry.schema.Ref == nil || readElectedUnion(loweringContext, schema).standing != unionConjoined {
		return false
	}
	ref, isRef := refBodyOf(loweringContext, schema)
	return isRef && ref.st == entry.schema
}

// refConjoinedVariant is the variant over b, a live branch written at vptr,
// of a union beside ref, the body's one $ref: what an allOf of that $ref and
// b lowers to (docs/compilers/openapi.md#union-beside-structure). A $ref
// branch is one of two $refs (refPairVariant); an inline one's format reads
// over the target's type as beside any $ref (keywordBesideRef): one electing
// a narrower primitive is that primitive, the $ref kept, and any other
// restricts the target. The target's own bounds stay its own.
func refConjoinedVariant(loweringContext lowering.Ctx, ts *compile.Types, depth int, b *statement.Statement, vptr jsontext.Pointer,
	body composedBody, ref refBody,
) (ir.TypeRef, []ir.Diagnostic) {
	refAt := body.comp.pointer + ref.rel
	if b.Ref != nil || b.BesideRef != nil {
		return refPairVariant(loweringContext, ts, depth, b, vptr, body, ref)
	}
	target, diags := Ref(loweringContext, ts, depth, ref.st, refAt)
	over := formatOverRef(ref, b.Schema)
	shape := scalarShapeOf(b.Schema, ref.root.jsonType, writtenFormat(b.Schema))
	takes := kindOfType(ref.root.jsonType)
	read := scalarTypeRead(b.Schema) | readElsewhere(b.Schema)
	if over.outcome != besideRefNone && over.outcome != besideRefKept {
		read |= shape.read
	}
	key := composedVariantKey(body, vptr)
	common := commonFor(loweringContext, loweringContext.IDs().ComposedType(key), vptr)
	common.Provenance = loweringContext.Place().At(key, vptr)
	scalar := &ir.Scalar{TypeCommon: common, Base: &ir.TypeRef{Target: target.Target}}
	switch over.outcome {
	case besideRefElects:
		diags = append(diags, electOverRef(loweringContext, ts, depth, scalar, b, vptr, shape, ref, refAt)...)
	case besideRefRestricts:
		scalar.Encoding = &ir.Encoding{Name: restrictionName(over)}
	default: // besideRefNone, besideRefRestates and besideRefKept leave the target the base.
	}
	cons, consDiags := ConstraintsOf(loweringContext, &scalar.Unmodeled, b.Schema, nil, vptr, takes)
	scalar.Constraints = cons
	diags = append(diags, consDiags...)
	read |= nodeBoundsRead(b.Schema, takes, cons, scalar.Unmodeled)
	unread := unreadKeys(b.Schema, read)
	if over.outcome != besideRefElects && scalar.Encoding == nil && cons == nil && len(unread) == 0 &&
		!declaresPositionScoped(loweringContext, b.Schema, vptr) {
		// The branch says nothing the target does not: the variant is it.
		return target, diags
	}
	return ir.TypeRef{Target: scalar.ID}, append(diags, registerConjoined(loweringContext, ts, scalar, b, vptr, unread)...)
}

// registerConjoined keeps on scalar, the node the branch b written at vptr
// stands for as a variant, what b writes unread, and what b declares, as the
// branch's own node would hold it, and registers it.
func registerConjoined(loweringContext lowering.Ctx, ts *compile.Types, scalar *ir.Scalar, b *statement.Statement, vptr jsontext.Pointer,
	unread []string,
) []ir.Diagnostic {
	diags := recordUnread(loweringContext, ts, &scalar.Unmodeled, b.Schema, unread, positionShape(scalar, b.Schema), vptr)
	built := builtPosition{node: scalar, id: scalar.ID}
	diags = append(diags, declarationOn(loweringContext, b.Schema, ir.TypeRef{Target: scalar.ID}, vptr, annotation.HomeOwnNode, &built)...)
	diags = append(diags, settleNode(loweringContext, b.Schema, ir.TypeRef{Target: scalar.ID}, vptr, &built)...)
	ts.Register(scalar.ID, scalar)
	return diags
}

// refPairVariant is refConjoinedVariant for b, a $ref branch: of the two
// $refs, the one lying within the most of the two, a tie going to the least
// reference text, then to the least text of its entry (narrowestRef), is the
// base of the variant, and the other is kept verbatim on it, as an allOf of
// the two keeps it. A branch writing beside its $ref is its own node, as no
// one entry holds what it writes.
func refPairVariant(loweringContext lowering.Ctx, ts *compile.Types, depth int, b *statement.Statement, vptr jsontext.Pointer,
	body composedBody, ref refBody,
) (ir.TypeRef, []ir.Diagnostic) {
	if b.Ref == nil || writesMoreThanRef(b.Schema) {
		return Ref(loweringContext, ts, depth, b, vptr)
	}
	admissionReaderValue := newAdmissionReader(loweringContext)
	pair := []conjunct{
		{entry: &allOfEntry{schema: ref.st, pointer: body.comp.pointer + ref.rel}, read: admissionReaderValue.of(ref.st)},
		{entry: &allOfEntry{schema: b, pointer: vptr}, at: 1, read: admissionReaderValue.of(b)},
	}
	won := narrowestRef(&admissionReaderValue, pair, []*conjunct{&pair[0], &pair[1]})
	lost := &pair[1-won.at]
	target, diags := Ref(loweringContext, ts, depth, won.entry.schema, won.entry.pointer)
	resolveSchemaRef(loweringContext, ts, lost.entry.schema)
	key := composedVariantKey(body, vptr)
	common := commonFor(loweringContext, loweringContext.IDs().ComposedType(key), vptr)
	common.Provenance = loweringContext.Place().At(key, vptr)
	scalar := &ir.Scalar{TypeCommon: common, Base: &ir.TypeRef{Target: target.Target}}
	keyword, _ := refSpelling(lost.entry.schema)
	kept, keptDiags := preserveSchemaKeyword(loweringContext, &scalar.Unmodeled, lost.entry.schema.Schema, keyword, ir.ReasonDegradedLowering, lost.entry.pointer)
	diags = append(diags, keptDiags...)
	if kept {
		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, vptr,
			"this branch's $ref and the one it conjoins with each name a target, and a use names one: the one lying within "+
				"as many of the two or more, a tie going to the least reference text, then to the least text of its entry, is "+
				"this branch's variant, and the other $ref is kept verbatim under Unmodeled on it"))
	}
	ts.Register(scalar.ID, scalar)
	return ir.TypeRef{Target: scalar.ID}, diags
}

// formatOverRef is how what b writes of a format or the content vocabulary
// reads beside ref, as written beside the $ref itself (linkConjuncts.read),
// and the zero reading, besideRefNone, where b writes none.
func formatOverRef(ref refBody, b *statement.Schema) keywordBesideRef {
	link := linkConjuncts{ref: ref.st, refAt: 0, formatAt: -1, encodingAt: -1, mediaAt: -1}
	text := b.TextKeywords()
	if writtenFormat(b) != "" {
		link.format, link.formatAt = b, 1
	}
	if text.ContentEncoding != "" {
		link.encoding, link.encodingAt = b, 1
	}
	if text.ContentMediaType != "" || written(text.ContentSchema) {
		link.media, link.mediaAt = b, 1
	}
	if writer, _ := link.writer(); writer == nil || link.formatBesideContent() {
		return keywordBesideRef{}
	}
	return link.read(ref.root)
}

// electOverRef roots scalar, the variant over b written at vptr beside ref,
// at the primitive b's format elects over the target's type, shape being b's
// twin there, and keeps the $ref, written at refAt, verbatim on it, saying
// why at the branch.
func electOverRef(loweringContext lowering.Ctx, ts *compile.Types, depth int, scalar *ir.Scalar, b *statement.Statement, vptr jsontext.Pointer,
	shape scalarShape, ref refBody, refAt jsontext.Pointer,
) []ir.Diagnostic {
	enc, diags := scalarEncoding(loweringContext, ts, depth, contentWriters(b.Schema, vptr, nil), shape.format, false, &scalar.TypeCommon)
	if shape.wire != nil {
		wireRef := ts.PrimitiveRef(*shape.wire)
		enc.WireType = &wireRef
	}
	if *enc != (ir.Encoding{}) {
		scalar.Encoding = enc
	}
	base := ts.PrimitiveRef(shape.base)
	scalar.Base = &base
	keyword, _ := refSpelling(ref.st)
	kept, keptDiags := preserveSchemaKeyword(loweringContext, &scalar.Unmodeled, ref.st.Schema, keyword, ir.ReasonDegradedLowering, refAt)
	diags = append(diags, keptDiags...)
	if kept {
		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, vptr,
			"the format this branch writes, read over the type of the target of the $ref it conjoins with, selects a primitive "+
				"narrower than the one the target is rooted at, and one node is rooted at one primitive, so the $ref is kept "+
				"verbatim under Unmodeled on this branch's variant"))
	}
	return diags
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// referentRoot returns the boundRoot of what the nodes over starts reference
// that a reading of the schemas alone (boundRootOf) leaves out: of each schema
// a $ref lands on, from starts and down their union branches, its node read
// where it is written (siteRoot), so a bound beside a reference or a union
// binds a kind only where each referent's value is of it. The walk reads at
// most maxAdmissionReads schemas, each once.
func referentRoot(loweringContext lowering.Ctx, starts ...*statement.Statement) boundRoot {
	var out boundRoot
	seen := map[*statement.Statement]bool{}
	work := slices.Clone(starts)
	for reads := 0; len(work) > 0 && reads < maxAdmissionReads; reads++ {
		st := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[st] || st.Truth != statement.Stated {
			continue
		}
		seen[st] = true
		if next, at := declaredOf(loweringContext, st); next != nil && next.Truth == statement.Stated {
			out |= siteRoot(loweringContext, next.Schema, at)
			work = append(work, next)
		}
		choice := st.ChoiceKeywords()
		for _, b := range slices.Concat(choice.OneOf, choice.AnyOf) {
			work = append(work, loweringContext.Statements().Subschema(b))
		}
	}
	return out
}

// siteRoot returns the boundRoot of the node schema, written at at, lowers to
// that a reading of its schemas alone leaves out: an Enum's or a Literal's
// ValueType as every conjunct narrows it (valueSetRootAt), and the variants of
// a union conjoined with its body's kind, the referents of whose $refs the walk
// reading it follows itself (conjoinedVariantsRoot).
func siteRoot(loweringContext lowering.Ctx, schema *statement.Schema, at reftable.DocumentPointer) boundRoot {
	inDocument, ok := lowering.InDocument(loweringContext, at.Doc)
	if !ok {
		return rootIsValue
	}
	refinementValue, _ := refinementOf(inDocument, schema, at.Pointer)
	variants, _, _ := conjoinedVariantsRoot(inDocument, schema)
	return valueSetRootAt(inDocument, refinementValue, schema, at.Pointer) | variants
}

// unionNodeRoot returns the boundRoot of the Union the position lowers to
// where that node is the union its conjunction elects (unionLoweredAlone):
// each live variant's, a branch conjoined with the body's kind as
// conjoinedUnionRoot reads it and any other as its schemas and referents read
// it, so a bound beside it binds a kind only where every variant of that kind
// is its value. It returns false where the position lowers to another node.
func unionNodeRoot(loweringContext lowering.Ctx, position *statement.Schema) (boundRoot, bool) {
	if !declaresUnion(position) && !writesConjuncts(position) && position.Ref == nil {
		return rootIsValue, false
	}
	elected, ok := readConjunction(loweringContext, position).electedUnion()
	if !ok || !unionLoweredAlone(loweringContext, position, elected.holder) {
		return rootIsValue, false
	}
	if root, conjoined := conjoinedUnionRoot(loweringContext, position); conjoined {
		return root, true
	}
	dead := readElectedUnion(loweringContext, position).dead
	var out boundRoot
	for i, b := range elected.branches() {
		if i < len(dead) && dead[i] {
			continue
		}
		branch := loweringContext.Statements().Subschema(b)
		out |= admissionOf(loweringContext, branch).admitted.root | referentRoot(loweringContext, branch)
	}
	return out, true
}

// conjoinedUnionRoot returns the boundRoot of the Union the union position's
// conjunction elects lowers to where it stands as the Union of its live
// branches, each conjoined with the body's one kind (unionConjoined): each
// variant's (conjoinedVariantsRoot), a $ref branch's along its chain
// (referentRoot), so a bound beside it binds a kind only where every variant
// of that kind is its value. It returns false where the union stands
// otherwise.
func conjoinedUnionRoot(loweringContext lowering.Ctx, position *statement.Schema) (boundRoot, bool) {
	variants, refs, conjoined := conjoinedVariantsRoot(loweringContext, position)
	if !conjoined {
		return rootIsValue, false
	}
	return variants | referentRoot(loweringContext, refs...), true
}

// conjoinedVariantsRoot returns, where the union position's conjunction elects
// stands conjoined with the body's one kind (unionConjoined), the boundRoot of
// its live variants as conjoinedVariant builds them (conjoinedVariantRoot),
// read without following a $ref, and the live branches writing one; false
// where it stands otherwise.
func conjoinedVariantsRoot(loweringContext lowering.Ctx, position *statement.Schema) (boundRoot, []*statement.Statement, bool) {
	if !declaresUnion(position) && !writesConjuncts(position) && position.Ref == nil {
		return rootIsValue, nil, false
	}
	reading := readElectedUnion(loweringContext, position)
	elected, ok := readConjunction(loweringContext, position).electedUnion()
	if !ok || reading.standing != unionConjoined {
		return rootIsValue, nil, false
	}
	var ref *statement.Statement
	if body, refBodied := refBodyOf(loweringContext, position); refBodied {
		ref, _, _ = oneRefEntry(loweringContext, position, body.holder)
	}
	var out boundRoot
	var refs []*statement.Statement
	for i, b := range elected.branches() {
		if reading.dead[i] {
			continue
		}
		branch := loweringContext.Statements().Subschema(b)
		out |= conjoinedVariantRoot(loweringContext, branch, reading.kind, ref)
		if branch.Ref != nil {
			refs = append(refs, branch)
		}
	}
	return out, refs, true
}

// conjoinedVariantRoot returns the boundRoot of the variant conjoinedVariant
// builds over b, a live branch conjoined with kind, as its schemas read: beside
// a body that is the $ref ref, the conjunction of the two, read as one
// (refConjoinedVariant); b's node where b is a $ref or admits no kind but
// kind; else the Scalar of kind b's format and content vocabulary select.
func conjoinedVariantRoot(loweringContext lowering.Ctx, b *statement.Statement, kind statement.JSONSchemaTypeName, ref *statement.Statement) boundRoot {
	switch {
	case ref != nil:
		return admissionOf(loweringContext, ref).admitted.and(admissionOf(loweringContext, b).admitted).settledRoot(b.Schema)
	case !stated(b.Schema) || b.Ref != nil:
		return admissionOf(loweringContext, b).admitted.root
	}
	if kinds, _ := lowersTo(loweringContext, b); kinds&^kindNull&^kindOfType(kind) == 0 {
		return admissionOf(loweringContext, b).admitted.root
	}
	return formRoot(b.Schema, writtenFormat(b.Schema), kindOfType(kind))
}

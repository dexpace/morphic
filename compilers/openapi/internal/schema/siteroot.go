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
// ValueType as every conjunct narrows it (valueSetRootAt).
func siteRoot(loweringContext lowering.Ctx, schema *statement.Schema, at reftable.DocumentPointer) boundRoot {
	inDocument, ok := lowering.InDocument(loweringContext, at.Doc)
	if !ok {
		return rootIsValue
	}
	refinementValue, _ := refinementOf(inDocument, schema, at.Pointer)
	return valueSetRootAt(inDocument, refinementValue, schema, at.Pointer)
}

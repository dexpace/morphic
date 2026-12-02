// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"iter"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// refBranchTarget returns the schema the chain of references from branch, an
// allOf entry's or a union branch's statement, ends on, as the bindings
// resolved it (Reference.Entry), and nil where branch is no reference site
// (typed.Bindings.RefSite).
// Where the chain ends on no schema, or on a bare boolean schema, it returns
// one that is no schema object (stated).
func refBranchTarget(loweringContext lowering.Ctx, branch *statement.Statement) *statement.Schema {
	if branch.Ref == nil {
		return nil
	}
	if end, ok := runEnd(loweringContext, branch); ok {
		return end.Schema
	}
	return loweringContext.Statements().Read(nil).Schema
}

// maxRefHops bounds the $refs a walk reads of a chain the bindings resolve no
// end for, running into a loop or failing at a hop, each reported where it is
// written; one they resolve is read to its end (reftable.Chain.Hops).
const maxRefHops = 64

// chainStep is a statement a walk reaches: its start, with no from, or where
// the $ref from writes lands, at at, nil where it lands on none.
type chainStep struct {
	statement, from *statement.Statement
	at              reftable.DocumentPointer
}

// refChain yields start, then each statement the chain of $refs from it lands
// on, each $ref read alone or beside keywords (referenceOf) through its first
// hop (declaredOf), ending at a statement writing none or after a hop landing
// on none. A reader stops it where its own rule says.
func refChain(loweringContext lowering.Ctx, start *statement.Statement) iter.Seq[chainStep] {
	return func(yield func(chainStep) bool) {
		from, hops := referenceOf(loweringContext, start), maxRefHops
		if from != nil && from.Ref.Bound && from.Ref.Entry.Chain.Status == reftable.Resolved {
			hops = from.Ref.Entry.Chain.Hops
		}
		if !yield(chainStep{statement: start}) {
			return
		}
		for ; from != nil && hops > 0; hops-- {
			to, at := declaredOf(loweringContext, from)
			if !yield(chainStep{statement: to, from: from, at: at}) || to == nil {
				return
			}
			from = referenceOf(loweringContext, to)
		}
	}
}

// runEnd returns the statement the run of $refs from schemaStatement ends on:
// the first schema it reaches writing no $ref, or writing keys beside one,
// which conjoins the two rather than naming one (statement.Schema.BesideRef),
// whether or not the chain the bindings follow past it resolves. It is false
// where a hop before it lands on no schema, and for a loop of $refs.
func runEnd(loweringContext lowering.Ctx, schemaStatement *statement.Statement) (*statement.Statement, bool) {
	for step := range refChain(loweringContext, schemaStatement) {
		if step.from != nil && (step.statement == nil || step.statement.Ref == nil) {
			return step.statement, step.statement != nil
		}
	}
	return nil, false
}

// declaredOf returns the statement of the schema written where
// schemaStatement's $ref lands, as the bindings resolved its first hop
// (typed.Bindings.DeclaredAt), and the position it lands at; nil and the zero
// position where it lands on none.
func declaredOf(loweringContext lowering.Ctx, schemaStatement *statement.Statement) (*statement.Statement, reftable.DocumentPointer) {
	if schemaStatement.Ref == nil || !schemaStatement.Ref.Bound || schemaStatement.Ref.Entry.Hop.Status != reftable.Resolved {
		return nil, reftable.DocumentPointer{}
	}
	return loweringContext.Statements().At(schemaStatement.Ref.Entry.Hop.Target), schemaStatement.Ref.Entry.Hop.Target
}

// declared returns the statement of the schema written where schemaStatement's
// $ref lands, as declaredOf reads it, and an Unwritten one where it lands on
// none, for a reader taking the statement of none (fallbackAnnotationsOf).
func declared(loweringContext lowering.Ctx, schemaStatement *statement.Statement) *statement.Statement {
	if schemaStatement, _ := declaredOf(loweringContext, schemaStatement); schemaStatement != nil {
		return schemaStatement
	}
	return loweringContext.Statements().Read(nil)
}

// siteOf returns the position the bindings read schema at, and false for a
// schema they do not place, which the statement reads at the zero position.
func siteOf(schema *statement.Schema) (reftable.DocumentPointer, bool) {
	if schema == nil || schema.At == (reftable.DocumentPointer{}) {
		return reftable.DocumentPointer{}, false
	}
	return schema.At, true
}

// refKeyword returns the keyword schemaStatement is a reference site under
// (typed.Bindings.RefKeyword), "" for one writing no reference.
func refKeyword(schemaStatement *statement.Statement) string {
	if schemaStatement.Ref == nil {
		return ""
	}
	return schemaStatement.Ref.Keyword
}

// writesConjuncts reports whether schema says what an allOf says: it writes
// one, or it is the rest of an object writing a reference beside it, whose
// conjuncts are the reference and the rest (statement.Schema.BesideRef).
func writesConjuncts(schema *statement.Schema) bool {
	return schema != nil && (len(schema.AllOf) > 0 || schema.BesideRef != nil)
}

// conjunctsIn returns the statements of the conjuncts schema writes beside its
// own keywords, unflattened: the reference written beside them
// (writesConjuncts), then each schema its allOf lists.
func conjunctsIn(loweringContext lowering.Ctx, schema *statement.Schema) []*statement.Statement {
	if schema == nil {
		return nil
	}
	out := make([]*statement.Statement, 0, 1+len(schema.AllOf))
	if schema.BesideRef != nil {
		out = append(out, loweringContext.Statements().Read(schema.BesideRef))
	}
	for _, branch := range schema.AllOf {
		out = append(out, loweringContext.Statements().Subschema(branch))
	}
	return out
}

// referenceOf returns the statement of the $ref schemaStatement writes:
// schemaStatement where it writes one alone, the reference written beside its
// keywords where it writes both (statement.Schema.BesideRef), and nil where it
// writes none.
func referenceOf(loweringContext lowering.Ctx, schemaStatement *statement.Statement) *statement.Statement {
	switch {
	case schemaStatement.Ref != nil:
		return schemaStatement
	case schemaStatement.BesideRef != nil:
		return loweringContext.Statements().Read(schemaStatement.BesideRef)
	default:
		return nil
	}
}

// refWritten reports whether schema writes `$ref`, as the parser's model holds
// it: a reference site under that keyword, not a $dynamicRef the bindings read
// as one (statement.Reference).
func refWritten(schema *statement.Schema) bool {
	return schema != nil && schema.Ref != nil && schema.Ref.Keyword == "$ref"
}

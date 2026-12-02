// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// referentRoot returns the boundRoot of what the nodes over starts reference
// that a reading of the schemas alone (boundRootOf) leaves out: of each schema
// a $ref from starts, or from their union branches, lands on, what it and all
// it reaches read (reachedRoot), so a bound beside a reference or a union
// binds a kind only where each referent's value is of it.
func referentRoot(loweringContext lowering.Ctx, starts ...*statement.Statement) boundRoot {
	var out boundRoot
	reads := budget.New(budget.AtMost(maxAdmissionReads))
	for _, target := range referencedFrom(loweringContext, starts, &reads) {
		out |= reachedRoot(loweringContext, target.schemaStatement, target.at)
	}
	return out
}

// reachedKey keys reachedRoot's reading of the schema a $ref lands on.
type reachedKey struct {
	target *statement.Statement
}

// reachedRoot returns the boundRoot of target, a schema a $ref lands on at
// at, and of each schema the $refs from it and its union branches reach, every
// one read where it is written (siteRoot): read once a run, so each reference
// to a target shares one reading of what it reaches. It reads at most
// maxAdmissionReads schemas, each once.
func reachedRoot(loweringContext lowering.Ctx, target *statement.Statement, at reftable.DocumentPointer) boundRoot {
	return lowering.ReadOncePerRun(loweringContext, reachedKey{target}, func() boundRoot {
		referentReadCount(loweringContext).reached++
		var out boundRoot
		reads := budget.New(budget.AtMost(maxAdmissionReads))
		seen := map[*statement.Statement]bool{target: true}
		work := []referenced{{schemaStatement: target, at: at}}
		for len(work) > 0 {
			next := work[len(work)-1]
			work = work[:len(work)-1]
			out |= siteRoot(loweringContext, next.schemaStatement.Schema, next.at)
			for _, onward := range referencedFrom(loweringContext, []*statement.Statement{next.schemaStatement}, &reads) {
				if !seen[onward.schemaStatement] {
					seen[onward.schemaStatement] = true
					work = append(work, onward)
				}
			}
		}
		return out
	})
}

// referenced is a schema a $ref lands on, and where.
type referenced struct {
	schemaStatement *statement.Statement
	at              reftable.DocumentPointer
}

// referencedFrom returns the schemas the $refs of starts and of their union
// branches land on, walking no $ref, each schema it reads charged to reads,
// past which it reads none.
func referencedFrom(loweringContext lowering.Ctx, starts []*statement.Statement, reads *budget.Budget) []referenced {
	var out []referenced
	seen := map[*statement.Statement]bool{}
	work := slices.Clone(starts)
	for len(work) > 0 && reads.Spend(1) {
		schemaStatement := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[schemaStatement] || schemaStatement.Truth != statement.Stated {
			continue
		}
		seen[schemaStatement] = true
		if next, at := declaredOf(loweringContext, schemaStatement); next != nil && next.Truth == statement.Stated {
			out = append(out, referenced{schemaStatement: next, at: at})
		}
		choice := schemaStatement.ChoiceKeywords()
		for _, branch := range slices.Concat(choice.OneOf, choice.AnyOf) {
			work = append(work, loweringContext.Statements().Subschema(branch))
		}
	}
	return out
}

// siteKey keys siteRoot's reading of the schema written at at.
type siteKey struct {
	schema *statement.Schema
	at     reftable.DocumentPointer
}

// referentReads is how many schemas siteRoot and reachedRoot each read in a
// run, which only the tests read.
type referentReads struct {
	sites, reached int
}

// referentReadsKey keys the run's referentReads.
type referentReadsKey struct{}

// referentReadCount returns the run's referentReads.
func referentReadCount(loweringContext lowering.Ctx) *referentReads {
	return lowering.ReadOncePerRun(loweringContext, referentReadsKey{}, func() *referentReads { return &referentReads{} })
}

// siteRoot returns the boundRoot of the node schema, written at at, lowers to
// that a reading of its schemas alone leaves out, read once a run: an Enum's
// or a Literal's ValueType as every conjunct narrows it (valueSetRootAt), and
// the variants of a union conjoined with its body's kind, the referents of
// whose $refs the walk reading it follows itself (conjoinedVariantsRoot).
func siteRoot(loweringContext lowering.Ctx, schema *statement.Schema, at reftable.DocumentPointer) boundRoot {
	return lowering.ReadOncePerRun(loweringContext, siteKey{schema, at}, func() boundRoot {
		referentReadCount(loweringContext).sites++
		inDocument, ok := lowering.InDocument(loweringContext, at.Doc)
		if !ok {
			return rootIsValue
		}
		refinementValue, _ := refinementOf(inDocument, schema, at.Pointer)
		variants, _, _ := conjoinedVariantsRoot(inDocument, schema)
		return valueSetRootAt(inDocument, refinementValue, schema, at.Pointer) | variants
	})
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
	loweredUnion, ok := readConjunction(loweringContext, position).loweredUnion()
	if !ok || !unionLoweredAlone(loweringContext, position, loweredUnion.holder) {
		return rootIsValue, false
	}
	if root, conjoined := conjoinedUnionRoot(loweringContext, position); conjoined {
		return root, true
	}
	dead := readLoweredUnion(loweringContext, position).dead
	var out boundRoot
	for i, branch := range loweredUnion.branches() {
		if i < len(dead) && dead[i] {
			continue
		}
		branch := loweringContext.Statements().Subschema(branch)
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
	reading := readLoweredUnion(loweringContext, position)
	loweredUnion, ok := readConjunction(loweringContext, position).loweredUnion()
	if !ok || reading.besideRest != unionConjoined {
		return rootIsValue, nil, false
	}
	var ref *statement.Statement
	if _, refBodied := oneRefRestOf(loweringContext, position); refBodied {
		ref, _ = oneRefEntry(loweringContext, position)
	}
	var out boundRoot
	var refs []*statement.Statement
	for i, branch := range loweredUnion.branches() {
		if reading.dead[i] {
			continue
		}
		branch := loweringContext.Statements().Subschema(branch)
		out |= conjoinedVariantRoot(loweringContext, branch, reading.kind, ref)
		if branch.Ref != nil {
			refs = append(refs, branch)
		}
	}
	return out, refs, true
}

// conjoinedVariantRoot returns the boundRoot of the variant conjoinedVariant
// builds over branch, a live branch conjoined with kind, as its schemas read:
// beside a body that is the $ref ref, the conjunction of the two, read as one
// (refConjoinedVariant); branch's node where branch is a $ref or admits no kind
// but kind; else the Scalar of kind branch's format and content vocabulary
// select.
func conjoinedVariantRoot(loweringContext lowering.Ctx, branch *statement.Statement, kind statement.JSONSchemaTypeName, ref *statement.Statement) boundRoot {
	switch {
	case ref != nil:
		return admissionOf(loweringContext, ref).admitted.and(admissionOf(loweringContext, branch).admitted).settledRoot(branch.Schema)
	case !stated(branch.Schema) || branch.Ref != nil:
		return admissionOf(loweringContext, branch).admitted.root
	}
	if kinds, _ := lowersTo(loweringContext, branch); kinds&^kindNull&^kindsOfTypeName(kind) == 0 {
		return admissionOf(loweringContext, branch).admitted.root
	}
	return formRoot(branch.Schema, writtenFormat(branch.Schema), kindsOfTypeName(kind))
}

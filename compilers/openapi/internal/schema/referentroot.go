// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
)

// referentRoot returns the boundRoot that reading the schemas alone
// (boundRootOf) leaves out of what starts reference, through their union
// branches too, so a bound beside a reference or a union binds a kind only
// where each referent's value is of it.
func referentRoot(loweringContext schemactx.Context, starts ...*schemaast.NormalizedSchema) boundRoot {
	var out boundRoot
	for _, target := range referencedFrom(loweringContext, starts) {
		out |= reachedRoot(loweringContext, target.schemaStatement, target.at)
	}
	return out
}

// reachedRoot returns the boundRoot of target, landed on at at, and of every
// schema its $refs reach, each read where it is written (siteRoot), settled
// once a run in component order so shared targets and cycles are walked once.
func reachedRoot(loweringContext schemactx.Context, target *schemaast.NormalizedSchema, at reftable.DocumentPointer) boundRoot {
	store := schemaRunStoresOf(loweringContext).reachedRoots
	if root, settled := store[target]; settled {
		return root
	}
	atOf := map[*schemaast.NormalizedSchema]reftable.DocumentPointer{target: at}
	edges := map[*schemaast.NormalizedSchema][]*schemaast.NormalizedSchema{}
	walkComponentsIn(statementWalkPool(loweringContext), target,
		func(from *schemaast.NormalizedSchema) []*schemaast.NormalizedSchema {
			onward := referencedFrom(loweringContext, []*schemaast.NormalizedSchema{from})
			next := make([]*schemaast.NormalizedSchema, 0, len(onward))
			for _, ref := range onward {
				if _, known := atOf[ref.schemaStatement]; !known {
					atOf[ref.schemaStatement] = ref.at
				}
				next = append(next, ref.schemaStatement)
			}
			edges[from] = next
			return next
		},
		func(next *schemaast.NormalizedSchema) bool { _, settled := store[next]; return settled },
		func(component closedComponent[*schemaast.NormalizedSchema]) {
			var out boundRoot
			for _, member := range component.members {
				referentReadCount(loweringContext).reached++
				out |= siteRoot(loweringContext, member.Schema, atOf[member])
				for _, edge := range edges[member] {
					if settledRoot, settled := store[edge]; settled {
						out |= settledRoot
					}
				}
			}
			for _, member := range component.members {
				store[member] = out
				delete(edges, member)
			}
		})
	return store[target]
}

// referenced is a schema a $ref lands on, and where.
type referenced struct {
	schemaStatement *schemaast.NormalizedSchema
	at              reftable.DocumentPointer
}

// referencedFrom returns what the $refs of starts and of their union branches
// land on, without walking a $ref, visiting each statement at most once.
func referencedFrom(loweringContext schemactx.Context, starts []*schemaast.NormalizedSchema) []referenced {
	var out []referenced
	seen := map[*schemaast.NormalizedSchema]bool{}
	work := slices.Clone(starts)
	for len(work) > 0 {
		schemaStatement := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[schemaStatement] || schemaStatement.Form != schemaast.FormObject {
			continue
		}
		seen[schemaStatement] = true
		if next, at := declaredOf(loweringContext, schemaStatement); next != nil && next.Form == schemaast.FormObject {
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
	schema *schemaast.Schema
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
func referentReadCount(loweringContext schemactx.Context) *referentReads {
	return schemactx.Memoize(loweringContext, referentReadsKey{}, func() *referentReads { return &referentReads{} })
}

// siteRoot returns the boundRoot of the node schema, written at at, lowers to
// that a reading of its schemas alone leaves out, read once a run: an Enum's or
// a Literal's ValueType as every conjunct narrows it, and a conjoined union's
// variants. The referents of its $refs are the caller's to walk.
func siteRoot(loweringContext schemactx.Context, schema *schemaast.Schema, at reftable.DocumentPointer) boundRoot {
	return schemactx.Memoize(loweringContext, siteKey{schema, at}, func() boundRoot {
		referentReadCount(loweringContext).sites++
		inDocument, ok := schemactx.InDocument(loweringContext, at.Doc)
		if !ok {
			return rootIsValue
		}
		refined, _ := refinementOf(inDocument, schema, at.Pointer)
		variants, _, _ := conjoinedVariantsRoot(inDocument, schema)
		return valueSetRootAt(inDocument, refined, schema, at.Pointer) | variants
	})
}

// unionNodeRoot returns the boundRoot of the Union the position lowers to, each
// live variant's, so a bound beside it binds a kind only where every variant of
// that kind is its value. It returns false where the position lowers to another
// node than the union its conjunction chooses (unionLoweredAlone).
func unionNodeRoot(loweringContext schemactx.Context, position *schemaast.Schema) (boundRoot, bool) {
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
		branchStatement := loweringContext.Statements().Subschema(branch)
		out |= admissionOf(loweringContext, branchStatement).admitted.root | referentRoot(loweringContext, branchStatement)
	}
	return out, true
}

// conjoinedUnionRoot is unionNodeRoot for a union whose live branches are each
// conjoined with the rest's one kind (unionConjoined), a $ref branch's
// boundRoot read along its chain; false for any other union.
func conjoinedUnionRoot(loweringContext schemactx.Context, position *schemaast.Schema) (boundRoot, bool) {
	variants, refs, conjoined := conjoinedVariantsRoot(loweringContext, position)
	if !conjoined {
		return rootIsValue, false
	}
	return variants | referentRoot(loweringContext, refs...), true
}

// conjoinedVariantsRoot returns, for a union conjoined with the rest's one kind
// (unionConjoined), the boundRoot of its live variants read without following
// a $ref, and the live branches writing one; false for any other union.
func conjoinedVariantsRoot(loweringContext schemactx.Context, position *schemaast.Schema) (boundRoot, []*schemaast.NormalizedSchema, bool) {
	if !declaresUnion(position) && !writesConjuncts(position) && position.Ref == nil {
		return rootIsValue, nil, false
	}
	reading := readLoweredUnion(loweringContext, position)
	loweredUnion, ok := readConjunction(loweringContext, position).loweredUnion()
	conjoined, isConjoined := reading.besideRest.(unionConjoined)
	if !ok || !isConjoined {
		return rootIsValue, nil, false
	}
	var ref *schemaast.NormalizedSchema
	if _, hasRefRest := oneRefRestOf(loweringContext, position); hasRefRest {
		ref, _ = oneRefEntry(loweringContext, position)
	}
	var out boundRoot
	var refs []*schemaast.NormalizedSchema
	for i, branch := range loweredUnion.branches() {
		if reading.dead[i] {
			continue
		}
		branchStatement := loweringContext.Statements().Subschema(branch)
		out |= conjoinedVariantRoot(loweringContext, branchStatement, conjoined.kind, ref)
		if branchStatement.Ref != nil {
			refs = append(refs, branchStatement)
		}
	}
	return out, refs, true
}

// conjoinedVariantRoot returns the boundRoot of the variant conjoinedVariant
// builds over branch, a live branch conjoined with kind, as its schemas read;
// ref, a $ref rest, conjoins with branch as refConjoinedVariant reads the two.
func conjoinedVariantRoot(loweringContext schemactx.Context, branch *schemaast.NormalizedSchema, kind schemaast.JSONSchemaTypeName, ref *schemaast.NormalizedSchema) boundRoot {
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

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
)

// maxValueSetSchemas bounds the schemas pureValueSets reads of one union, its
// branches and the unions they nest.
const maxValueSetSchemas = 256

// readValueSetUnion reads loweredUnion, where every branch is a value set
// (pureValueSets), as one value-set conjunct: its branches' members, a oneOf's
// those one branch alone holds (docs/compilers/openapi.md#allof-refinement).
// Beside a union passed over, it reads a rest stating a value set, which that
// union narrows (restOfConjunction), and keeps the union chosen, saying nothing
// or not, as the one passed over is kept beside it. It returns false for any
// other union, which the branches' kinds decide.
func readValueSetUnion(loweringContext schemactx.Context, schema *schemaast.Schema, conjunctionRead conjunction, loweredUnion conjunctionUnion, rest conjunctionRest,
) (unionReading, bool) {
	passed := len(conjunctionRead.passed()) > 0
	if passed && !rest.set.fixed || !pureValueSets(loweringContext, loweredUnion.branches()) {
		return unionReading{}, false
	}
	if !rest.set.fixed {
		return readMembersFilteredByRest(loweringContext, schema, loweredUnion, rest)
	}
	reader := newAdmissionReader(loweringContext)
	union := reader.union(loweredUnion.branches())
	if loweredUnion.keyword.Exclusive() {
		union = reader.matchedOnce(loweredUnion.branches(), union)
	}
	if reader.incomplete() {
		// A read past the admission's bounds weighs the branches by kind.
		return unionReading{}, false
	}
	out := unionReading{dead: make([]bool, len(loweredUnion.branches()))}
	// A set the union passed over leaves no member lies within every union
	// and holds no value: the node holds none.
	within := reader.setWithin(rest.set, union) && (!passed || rest.set.size() > 0)
	if within && !passed && branchesSayNothingBeside(loweringContext, loweredUnion.branches()) {
		out.besideRest = unionSaysNothing{judgedBesideSet: true}
		return out, true
	}
	for i, branch := range loweredUnion.branches() {
		out.dead[i] = reader.of(loweringContext.Statements().Subschema(branch)).and(rest.set).size() == 0
	}
	out.besideRest = unionKeptByRest{shape: keptRestDegraded, judgedBesideSet: true}
	node := rest.set
	if !within {
		node = rest.set.and(union)
		out.sharedMembers = &unionSharedMembers{members: node}
	}
	if !passed && !slices.Contains(out.dead, true) && setHoldsUnion(loweringContext, schema, loweredUnion, rest, node.hasMember) {
		out.besideRest = unionSaysNothing{judgedBesideSet: true}
	}
	return out, true
}

// pureValueSets reports whether every one of branches is an inline value set:
// an enum, a const or a union of such schemas, beside which nothing says
// anything. A read past maxValueSetSchemas is none.
func pureValueSets(loweringContext schemactx.Context, branches []schemaast.Subschema) bool {
	return everyNestedBranch(loweringContext, branches, inlineValueSet)
}

// everyNestedBranch reports whether holds is true of each of branches and of
// each branch of a union one nests, at any depth, and false past
// maxValueSetSchemas of them.
func everyNestedBranch(loweringContext schemactx.Context, branches []schemaast.Subschema, holds func(*schemaast.NormalizedSchema) bool) bool {
	pending := slices.Clone(branches)
	for read := 0; len(pending) > 0; read++ {
		if read == maxValueSetSchemas {
			return false
		}
		schemaStatement := loweringContext.Statements().Subschema(pending[len(pending)-1])
		pending = pending[:len(pending)-1]
		if !holds(schemaStatement) {
			return false
		}
		choice := schemaStatement.ChoiceKeywords()
		pending = append(pending, choice.OneOf...)
		pending = append(pending, choice.AnyOf...)
	}
	return true
}

// inlineValueSet reports whether schemaStatement, a union branch, is written in
// place and is a value set or a union (writesValueSetOnly).
func inlineValueSet(schemaStatement *schemaast.NormalizedSchema) bool {
	return schemaStatement.Ref == nil && stated(schemaStatement.Schema) && writesValueSetOnly(schemaStatement.Schema)
}

// writesValueSetOnly reports whether schema writes an enum, a const or a union,
// and nothing else saying anything of a value.
func writesValueSetOnly(schema *schemaast.Schema) bool {
	sets := false
	for _, key := range schema.Keys {
		switch {
		case key.Name == "enum", key.Name == "const", isUnionKeyword(key.Name):
			sets = true
		case keySaysNothing(schema, key):
		default:
			return false
		}
	}
	return sets
}

// matchedOnce is union, what branches admit together, less each member more
// than one of them holds, which a oneOf refuses.
func (reader *admissionReader) matchedOnce(branches []schemaast.Subschema, union admitted) admitted {
	held := map[string]int{}
	for _, branch := range branches {
		for key := range reader.of(reader.loweringContext.Statements().Subschema(branch)).members {
			held[key]++
		}
	}
	out := admitted{kinds: union.kinds, fixed: true, values: map[string]kindSet{}}
	for key, kind := range union.members {
		if held[key] == 1 {
			out.values[key] = kind
		}
	}
	return out
}

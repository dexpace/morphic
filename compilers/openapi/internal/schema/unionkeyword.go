// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"strconv"

	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// unionKeyword is the keyword a union is written under, as it is spelled.
type unionKeyword string

const (
	// oneOfKeyword is oneOf: an instance matches exactly one branch.
	oneOfKeyword unionKeyword = "oneOf"
	// anyOfKeyword is anyOf: an instance matches one branch or more.
	anyOfKeyword unionKeyword = "anyOf"
)

// unionKeywords are the union keywords, in the order a schema's are read.
var unionKeywords = []unionKeyword{oneOfKeyword, anyOfKeyword}

// Exclusive reports whether the branches k lists exclude each other, as a
// oneOf's do.
func (k unionKeyword) Exclusive() bool { return k == oneOfKeyword }

// other is the union keyword k is not: what a schema writing both passes over
// where it lowers k.
func (k unionKeyword) other() unionKeyword {
	if k == oneOfKeyword {
		return anyOfKeyword
	}
	return oneOfKeyword
}

// branchesOf returns the branches holder lists under k.
func (k unionKeyword) branchesOf(holder *statement.Schema) []statement.Subschema {
	choice := holder.ChoiceKeywords()
	if k == oneOfKeyword {
		return choice.OneOf
	}
	return choice.AnyOf
}

// keywordAt is the pointer of the keyword k the schema at at writes.
func (k unionKeyword) keywordAt(at jsontext.Pointer) jsontext.Pointer {
	return at + ids.Ptr(string(k))
}

// branchAt is the pointer of the branch at index i of the union written
// under k by the schema at at.
func (k unionKeyword) branchAt(at jsontext.Pointer, i int) jsontext.Pointer {
	return at + ids.Ptr(string(k), strconv.Itoa(i))
}

// branchPath is the path of the branch at index i of the union written under
// k from the schema writing it.
func (k unionKeyword) branchPath(i int) string {
	return string(k) + "/" + strconv.Itoa(i)
}

// loweredKeyword is the keyword of the union holder lowers at the position
// written by position, holder itself or the schema writing the allOf holding
// it. Of both, the oneOf wins unless only the anyOf declares shape against the
// position (anyOfChosen), so every caller owns the set it passed over:
// buildUnion keeps it on the Union (keepUnusedCombinatorReports),
// nullUnionCollapse declines to collapse past it, and the verbatim lowering
// keeps both keywords (lowerBesideUnmodeledUnion). Reading the preference as
// one only that last lowering could reach is what dropped the anyOf in silence
// (GitHub #35).
func loweredKeyword(loweringContext lowering.Ctx, position, holder *statement.Schema) unionKeyword {
	choice := holder.ChoiceKeywords()
	if len(choice.OneOf) > 0 && (len(choice.AnyOf) == 0 || !anyOfChosen(loweringContext, position, holder)) {
		return oneOfKeyword
	}
	return anyOfKeyword
}

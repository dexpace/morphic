// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// maxNamedMembers bounds the members a report names of one value set; it
// counts the rest.
const maxNamedMembers = 5

// writtenSet returns the members of the value set schemaStatement writes, its
// enum where it writes one and else its const, read through the $refs it lands
// on, up to maxAdmissionReads hops, with the keyword writing them; false where
// none of them writes one.
func writtenSet(loweringContext lowering.Ctx, schemaStatement *statement.Statement) (string, []*yaml.Node, bool) {
	for hops := 0; schemaStatement != nil && schemaStatement.Truth == statement.Stated && hops < maxAdmissionReads; hops++ {
		if enumWritten(schemaStatement.Schema) {
			return "enum", schemaStatement.Enum(), true
		}
		if constant := schemaStatement.Const(); constant != nil {
			return "const", []*yaml.Node{constant}, true
		}
		schemaStatement, _ = declaredOf(loweringContext, schemaStatement)
	}
	return "", nil, false
}

// setWords spells a value set written under keyword with members, for a
// conjunct named otherwise: the keyword, then the members (membersWords).
func setWords(keyword string, members []*yaml.Node) string {
	return keyword + " " + membersWords(keyword, members)
}

// membersWords spells the members of a value set written under keyword: a
// const by its value, an enum by its first maxNamedMembers members in brackets,
// counting the rest.
func membersWords(keyword string, members []*yaml.Node) string {
	if keyword == "const" {
		return memberText(members[0])
	}
	shown := members[:min(len(members), maxNamedMembers)]
	texts := make([]string, 0, len(shown)+1)
	for _, member := range shown {
		texts = append(texts, memberText(member))
	}
	if rest := len(members) - len(shown); rest > 0 {
		texts = append(texts, "… "+strconv.Itoa(rest)+" more")
	}
	return "[" + strings.Join(texts, ", ") + "]"
}

// memberText spells one member of a value set: a list or an object by its
// brackets alone, and a scalar as an enum member's finding names it
// (describeEntry), a string quoted.
func memberText(node *yaml.Node) string {
	member, err := value.FromNode(node)
	switch {
	case err == nil && member.Kind == ir.ValueList:
		return "[…]"
	case err == nil && member.Kind == ir.ValueObject:
		return "{…}"
	default:
		return describeEntry(enumEntry{node: node, err: err, val: member})
	}
}

// fixedWords spells a value set read as read that schemaStatement, a conjunct
// of a disjoint report, holds: the one schemaStatement writes, read through its
// $refs (writtenSet), as setWords spells it, and else, where it is held another
// way, as by an allOf of sets, by its size. A union of sets on an entry is the
// union's to report (readLoweredUnion), so none is read here.
func fixedWords(loweringContext lowering.Ctx, schemaStatement *statement.Statement, read admitted) string {
	if keyword, members, ok := writtenSet(loweringContext, schemaStatement); ok {
		return setWords(keyword, members)
	}
	return "a value set of size " + strconv.Itoa(read.size())
}

// branchSetWords spells the members of the value sets branches, those of one
// union, each write (writtenSet), in branch order, as one of them, and false
// where some branch writes none, or there is none.
func branchSetWords(loweringContext lowering.Ctx, branches []statement.Subschema) (string, bool) {
	var members []*yaml.Node
	for _, branch := range branches {
		_, set, ok := writtenSet(loweringContext, loweringContext.Statements().Subschema(branch))
		if !ok {
			return "", false
		}
		members = append(members, set...)
	}
	return "one of " + membersWords("enum", members), len(members) > 0
}

// atomWords spells what atom, a conjunct of a disjoint report admitting some
// value, states: a value set by its members, the keywords beside the allOf
// writing one being named by its keyword already (valueSetAtom), any other
// conjunct writing one, read through its $refs, as setWords spells it, and
// else the kinds atom admits.
func atomWords(loweringContext lowering.Ctx, atom conjunctAtom) string {
	switch {
	case atom.schemaStatement == nil && atom.written != nil && atom.keywordsSchema != nil:
		_, keyword := splitConjunctName(atom.name)
		if keyword == "const" {
			return membersWords(keyword, []*yaml.Node{atom.keywordsSchema.Const()})
		}
		return membersWords("enum", atom.keywordsSchema.Enum())
	case atom.schemaStatement != nil:
		if keyword, members, ok := writtenSet(loweringContext, atom.schemaStatement); ok {
			return setWords(keyword, members)
		}
	}
	return instanceWords(atom.admits)
}

// unionWords spells what a union of branches, read as read, admits for a
// disjoint report: the value sets its branches write, by their members
// (branchSetWords), else what readWords spells.
func unionWords(loweringContext lowering.Ctx, branches []statement.Subschema, read admitted) string {
	if read.fixed {
		if words, ok := branchSetWords(loweringContext, branches); ok {
			return words
		}
		return "a value set of size " + strconv.Itoa(read.size())
	}
	return readWords(read)
}

// deadBranchWords spells what schemaStatement, a branch a report names dead,
// admits: the value set it writes, read through its $refs, by its members
// (setWords), else the kinds it lowers to, else null where it admits null
// alone, and else no value.
func deadBranchWords(loweringContext lowering.Ctx, schemaStatement *statement.Statement) string {
	if keyword, members, ok := writtenSet(loweringContext, schemaStatement); ok {
		return setWords(keyword, members)
	}
	switch kinds, _ := lowersTo(loweringContext, schemaStatement); {
	case kinds != 0:
		return instanceWords(kinds)
	case nullVerdictReadingsOf(loweringContext, schemaStatement).mayAdmit(loweringContext):
		return "null"
	default:
		return noValue
	}
}

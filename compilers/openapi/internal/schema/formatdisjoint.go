// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// maxNamedMembers bounds the members a report names of one value set; it
// counts the rest.
const maxNamedMembers = 5

// writtenSet returns the keyword and members of the value set schemaStatement
// writes, its enum before its const, read through the $refs it lands on; false
// where none of them writes one.
func writtenSet(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) (string, []*yaml.Node, bool) {
	for hops := 0; schemaStatement != nil && schemaStatement.Form == schemaast.FormObject && hops < maxAdmissionReads; hops++ {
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

// memberText spells one member of a value set, a scalar as an enum member's
// finding names it.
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

// fixedWords spells the value set schemaStatement, a conjunct of a disjoint
// report, holds as read: by the members it writes, else, where it is held
// another way, as by an allOf of sets, by its size. A union of sets on an
// entry is the union's to report (readLoweredUnion), so none is read here.
func fixedWords(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, setSize int) string {
	if keyword, members, ok := writtenSet(loweringContext, schemaStatement); ok {
		return setWords(keyword, members)
	}
	return "a value set of size " + strconv.Itoa(setSize)
}

// branchSetWords spells the members of the value sets the branches of one
// union write, in branch order; false where some branch writes none, or none
// holds a member.
func branchSetWords(loweringContext schemactx.Context, branches []schemaast.Subschema) (string, bool) {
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
// value, states. The keywords beside the allOf are named by their keyword
// already (valueSetAtom), so their value set is spelt by its members alone.
func atomWords(loweringContext schemactx.Context, atom conjunctAtom) string {
	switch {
	case atom.schemaStatement == nil && atom.written != nil && atom.keywordsSchema != nil:
		_, keyword := splitConjunctName(atom.name)
		if keyword == "const" {
			return membersWords(keyword, []*yaml.Node{atom.keywordsSchema.Const()})
		}
		return membersWords("enum", atom.keywordsSchema.Enum())
	case atom.schemaStatement != nil:
		if setKeyword, members, ok := writtenSet(loweringContext, atom.schemaStatement); ok {
			return setWords(setKeyword, members)
		}
	}
	return instanceWords(atom.admits)
}

// unionWords spells what a union of branches admits for a disjoint report.
func unionWords(loweringContext schemactx.Context, branches []schemaast.Subschema, fixed bool, setSize int, kinds kindSet, forms []scalarForm) string {
	if fixed {
		if words, ok := branchSetWords(loweringContext, branches); ok {
			return words
		}
		return "a value set of size " + strconv.Itoa(setSize)
	}
	return readWords(kinds, forms)
}

// deadBranchWords spells what schemaStatement, a branch a report names dead,
// admits.
func deadBranchWords(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) string {
	if keyword, members, ok := writtenSet(loweringContext, schemaStatement); ok {
		return setWords(keyword, members)
	}
	switch kinds, _ := lowersTo(loweringContext, schemaStatement); {
	case kinds != 0:
		return instanceWords(kinds)
	case nullAnswerReadingsOf(loweringContext, schemaStatement).mayAdmit(loweringContext):
		return "null"
	default:
		return noValue
	}
}

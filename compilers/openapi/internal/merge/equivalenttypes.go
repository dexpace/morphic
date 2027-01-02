// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// markApart marks each declaration whose member at pos is a node
// declared apart from target, the node the position names, yet alike to it
// (alikeApart): nothing there names the member's node, so keepApart keeps
// that declaration verbatim. held says which members the position's node holds.
func markApart(reports *foldReports, pos position, held memberPredicate, target ir.TypeID, depth int) {
	named := pos.naming(target)
	for index, member := range pos.members {
		if !held(index) || member.ref.Target == pos.members[named].ref.Target || !alikeApart(reports, pos, named, index, depth) {
			continue
		}
		reports.apart[member.decl] = true
	}
}

// naming returns the member of p whose type is target, the chosen member where
// it is one or none is: an intersection names the least of the nodes it equals
// (reusedNode), which need not be the chosen member's.
func (p position) naming(target ir.TypeID) int {
	if p.members[p.chosen].ref.Target == target {
		return p.chosen
	}
	for index, member := range p.members {
		if member.ref.Target == target {
			return index
		}
	}
	return p.chosen
}

// alikeApart reports whether member index of pos names a node declared apart
// from member named's (hoistedAt) that admits the same values: the two are one
// type, or would be but for which of the two admits null.
func alikeApart(reports *foldReports, pos position, named, index, depth int) bool {
	current, namedMember := pos.members[index], pos.members[named]
	typeDef, ok := reports.merger.resolve(current.ref.Target)
	if !ok || hoistedAt(typeDef, reports.declarations[current.decl].sites()) {
		return false
	}
	switch pos.rel[named][index] {
	case relSame:
		return true
	case relFirstNarrower:
		memberNull, _ := reports.merger.registryReader().nullAdmission(current.ref, depth)
		namedMember.ref.Nullable = memberNull
		judge := reports.merger.judgeAt(reports.declarations[namedMember.decl].sites(), reports.declarations[current.decl].sites())
		return judge.relateFrom(namedMember.ref, current.ref, depth) == relSame
	default:
		return false
	}
}

// keepApart keeps verbatim beside merged, under chosenDeclarationKey and
// with an info, each declaration the model holds alone that markApart marked
// and the fold passed over nothing else of. One another model's declaration
// brings stays declared there, naming its node.
func keepApart(reports *foldReports, merged *ir.Property, fieldPointer jsontext.Pointer) {
	for i, decl := range reports.declarations {
		if !reports.apart[i] || reports.passedOver[i] || decl.via != nil {
			continue
		}
		place := reports.keepUnderOwnKey(&merged.Unmodeled, fieldPointer, declarationIndex(i))
		reports.note(declarationIndex(i), ir.SeverityInfo, diag.DegradedConstruct,
			"field %q names one of two types declared apart that admit the same values; the declaration at %s names "+
				"the other, and is kept verbatim under Unmodeled", reports.wireName, place)
	}
}

// keepUnderOwnKey keeps declarations[index] verbatim on target, under the key
// naming it (chosenDeclarationKey), notes there what keeping it reports, and
// returns how a report there names its place.
func (reports *foldReports) keepUnderOwnKey(target *ir.Unmodeled, fieldPointer jsontext.Pointer, index declarationIndex) string {
	decl := reports.declarations[index]
	at := decl.property.Provenance
	for _, diagnostic := range reports.merger.keepVerbatim(target, chosenDeclarationKey(fieldPointer, at.Pointer), at, decl.source) {
		reports.notes[index] = append(reports.notes[index], note{Diagnostic: diagnostic})
	}
	place := fieldPlace(reports.merger.places(), decl, fieldGivenTogether)
	return placeName(reports.merger.Sources, place, place.Source)
}

// chosenDeclarationKey is the Unmodeled key a fold keeps the declaration written
// at declarationPointer under: its pointer below the schema fieldPointer,
// <schema>/allOf/properties/<name>, names, so no two declarations of the field
// share one.
func chosenDeclarationKey(fieldPointer, declarationPointer jsontext.Pointer) string {
	schema := fieldPointer.Parent().Parent().Parent()
	return unmodeled.EntryKey("", "") + strings.TrimPrefix(strings.TrimPrefix(string(declarationPointer), string(schema)), "/")
}

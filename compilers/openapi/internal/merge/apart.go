// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// markApart marks each declaration whose member at the position p judges, at
// depth, is a node declared apart from target, the node the position names,
// yet alike to it (sameNodes): nothing there names the member's node, so
// keepApart keeps that declaration verbatim. The member naming target is
// judged against (naming), whichever member won, and the chosen member where the fold
// minted target, its node representing target. held says which members the
// position's node holds; a dry run marks nothing.
func markApart(f *fieldFold, p position, held func(k int) bool, target ir.TypeID, depth int) {
	named := p.naming(target)
	for k, memberValue := range p.members {
		if !held(k) || memberValue.ref.Target == p.members[named].ref.Target || !alikeApart(f, p, named, k, depth) {
			continue
		}
		f.apart[memberValue.decl] = true
	}
}

// naming returns the member of p whose type is target, the chosen member where it
// is one or none is, as where the fold minted target: a intersect names the least
// of the nodes it equals (reusedNode), which need not be the chosen member's.
func (p position) naming(target ir.TypeID) int {
	if p.members[p.chosen].ref.Target == target {
		return p.chosen
	}
	for k, memberValue := range p.members {
		if memberValue.ref.Target == target {
			return k
		}
	}
	return p.chosen
}

// alikeApart reports whether member k of p names a node declared apart from
// member named's (hoistedAt) that admits the same values: the two are one
// type, or would be but for which of the two admits null.
func alikeApart(f *fieldFold, p position, named, k, depth int) bool {
	memberValue, namedValue := p.members[k], p.members[named]
	typeDef, ok := f.g.resolve(memberValue.ref.Target)
	if !ok || hoistedAt(typeDef, f.decls[memberValue.decl].sites()) {
		return false
	}
	switch p.rel[named][k] {
	case relSame:
		return true
	case firstTypeIsNarrower:
		namedValue.ref.Nullable = memberValue.ref.Nullable
		judge := f.g.judgeAt(f.decls[namedValue.decl].sites(), f.decls[memberValue.decl].sites())
		return judge.relateFrom(namedValue.ref, memberValue.ref, depth) == relSame
	default:
		return false
	}
}

// keepApart keeps verbatim beside the field each declaration the model holds
// alone that markApart marked and the fold lost nothing else of, as one
// position keeps each $ref of its allOf it does not name: under the key its
// pointer below the schema holding every declaration names
// (chosenDeclarationKey), with an info. One another model's declaration brings
// stays declared there, naming its node.
func keepApart(f *fieldFold) {
	for i, declaration := range f.decls {
		if !f.apart[i] || f.lost[i] || declaration.via != nil {
			continue
		}
		at := declaration.property.Provenance
		for _, diagnostic := range f.g.keepVerbatim(&f.merged.Unmodeled, chosenDeclarationKey(f.fieldPointer, at.Pointer), at, declaration.source) {
			f.notes[i] = append(f.notes[i], note{sev: diagnostic.Severity, code: diagnostic.Code, message: diagnostic.Message,
				at: diagnostic.Provenance})
		}
		place := fieldPlace(f.g, declaration, fieldGivenTogether)
		f.note(i, ir.SeverityInfo, diag.DegradedConstruct,
			"field %q names one of two types declared apart that admit the same values; the declaration at %s names "+
				"the other, and is kept verbatim under Unmodeled", f.merged.WireName, placeName(f.g.Sources, place, place.Source))
	}
}

// chosenDeclarationKey is the Unmodeled key a fold keeps the declaration written
// at at under: its pointer below the schema holding every declaration, which
// field, the fold's key <schema>/allOf/properties/<name>, names (fieldSpan), so
// no two declarations of the field share one.
func chosenDeclarationKey(fieldPointer, at jsontext.Pointer) string {
	schema := fieldPointer.Parent().Parent().Parent()
	return annotation.EntryKey("", "") + strings.TrimPrefix(strings.TrimPrefix(string(at), string(schema)), "/")
}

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
// depth, names a node declared apart from target, the node the position names,
// yet alike to it: of target's class (AlikeClasses), or alike to the winner's
// node (sameNodes's reading, copies). Nothing there names the member's node,
// so keepApart keeps its declaration verbatim. Where target is a node the fold
// minted, the winner's node stands for it. held says which members the
// position's node holds; a dry run marks nothing.
func markApart(f *folding, p position, held func(k int) bool, target ir.TypeID, depth int) {
	named := target
	if composedSpace(target) {
		named = p.members[p.winner].ref.Target
	}
	for k, memberValue := range p.members {
		if !held(k) || memberValue.ref.Target == named || !declaredApart(f, memberValue) {
			continue
		}
		if f.g.AlikeClasses.Representative(memberValue.ref.Target) == named || alikeToWinner(f, p, k, depth) {
			f.apart[memberValue.decl] = true
		}
	}
}

// declaredApart reports whether memberValue names a node its declaration did
// not hoist (hoistedAt): a component, or a node a $ref reached.
func declaredApart(f *folding, memberValue member) bool {
	td, ok := f.g.resolve(memberValue.ref.Target)
	return ok && !hoistedAt(td, f.decls[memberValue.decl].sites())
}

// alikeToWinner reports whether member k of p admits the same values as the
// winner's node: the two are one type, or would be but for which of the two
// admits null.
func alikeToWinner(f *folding, p position, k, depth int) bool {
	memberValue, winner := p.members[k], p.members[p.winner]
	switch p.rel[p.winner][k] {
	case relSame:
		return true
	case firstTypeIsNarrower:
		winner.ref.Nullable = memberValue.ref.Nullable
		judge := f.g.judgeAt(f.decls[winner.decl].sites(), f.decls[memberValue.decl].sites())
		return judge.relateFrom(winner.ref, memberValue.ref, depth) == relSame
	default:
		return false
	}
}

// keepApart keeps verbatim beside the field each declaration the model holds
// alone that markApart marked and the fold lost nothing else of, as one
// position keeps each $ref of its allOf it does not name: under the key its
// pointer below the schema holding every declaration names
// (keptDeclarationKey), with an info. One another model's declaration brings
// stays declared there, naming its node.
func keepApart(f *folding) {
	for i, declaration := range f.decls {
		if !f.apart[i] || f.lost[i] || declaration.via != nil {
			continue
		}
		at := declaration.property.Provenance
		for _, diagnostic := range f.g.keepVerbatim(&f.merged.Unmodeled, keptDeclarationKey(f.field, at.Pointer), at, declaration.source) {
			f.notes[i] = append(f.notes[i], note{sev: diagnostic.Severity, code: diagnostic.Code, message: diagnostic.Message,
				at: diagnostic.Provenance})
		}
		f.note(i, ir.SeverityInfo, diag.DegradedConstruct,
			"field %q names one of two types declared apart that admit the same values; the declaration at %s names "+
				"the other, and is kept verbatim under Unmodeled", f.merged.WireName, f.at(i, i))
	}
}

// keptDeclarationKey is the Unmodeled key a fold keeps the declaration written
// at at under: its pointer below the schema holding every declaration, which
// field, the fold's key <schema>/allOf/properties/<name>, names (fieldSpan), so
// no two declarations of the field share one.
func keptDeclarationKey(field, at jsontext.Pointer) string {
	schema := field.Parent().Parent().Parent()
	return annotation.EntryKey("", "") + strings.TrimPrefix(strings.TrimPrefix(string(at), string(schema)), "/")
}

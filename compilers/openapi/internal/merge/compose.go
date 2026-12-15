// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// conjunct is one type a position composes: the member naming it, and the node
// that member's type represents.
type conjunct struct {
	node ir.TypeDef
	member
}

// composition returns the types the position composes
// (docs/compilers/openapi.md#allof-redeclared-property): those of the members
// no other member's type holds, each once, in declaration order, where at
// least two remain, one is a model and each is a model, a map or a union. An
// instance satisfies all of them, so the type there is a model composing them.
func (p position) composition(registry registryReader) []conjunct {
	var conjuncts []conjunct
	model := false
	for i, member := range p.members {
		if p.heldByAnother(i) {
			continue
		}
		node, ok := registry.composable(member.ref)
		if !ok {
			return nil
		}
		_, isModel := node.(*ir.Model)
		model = model || isModel
		conjuncts = append(conjuncts, conjunct{member: member, node: node})
	}
	if len(conjuncts) < 2 || !model {
		return nil
	}
	return conjuncts
}

// heldByAnother reports whether some other member's type already says all
// member i's does: one narrower, or the same one representing it (represents).
func (p position) heldByAnother(i int) bool {
	for j := range p.members {
		if p.rel[j][i] == firstTypeIsNarrower || (p.rel[j][i] == relSame && p.represents(j, i)) {
			return true
		}
	}
	return false
}

// compose returns the model that composes conjuncts' parts, minted at pointer,
// as a written allOf of them composes: SelectBase picks its Base among those
// written as a $ref, and the rest are Mixins in declaration order. The pointer
// is the declaration last to widen the field (fieldSpan), so swapping two
// entries renames the model, and moves a report on a member it settles
// (GitHub #1921, #1992).
func (b *builder) compose(conjuncts []conjunct, pointer jsontext.Pointer) ir.TypeID {
	parts := b.composedParts(conjuncts)
	var refs []int
	for index, part := range parts {
		if part.ref {
			refs = append(refs, index)
		}
	}
	base, hasBase := SelectBase(refs, func(index int) bool { return b.reports.merger.Walk.InDiscriminatorHierarchy(parts[index].place) })
	composed := &ir.Model{}
	var partPointers []jsontext.Pointer
	for index, part := range parts {
		ref := ir.TypeRef{Target: part.target}
		if hasBase && index == base {
			composed.Base = &ref
			partPointers = append([]jsontext.Pointer{part.writtenAt}, partPointers...)
			continue
		}
		composed.Mixins = append(composed.Mixins, ref)
		partPointers = append(partPointers, part.writtenAt)
	}
	return b.mint(pointer, composed, partPointers)
}

// composedPart is one part of a model a fold composes: its type, the node the
// judgment read it as, where the model writes it (carried), where its
// declaration is written, and whether that writes it as a $ref, which may make
// it the Base.
type composedPart struct {
	node      ir.TypeDef
	place     ir.Provenance
	target    ir.TypeID
	writtenAt jsontext.Pointer
	ref       bool
}

// composedParts returns the parts the model composing conjuncts composes, one
// for each conjunct, in declaration order. A conjunct handed in before one it
// follows is an internal error, noted at its declaration outside a dry run,
// and composed where it sits.
func (b *builder) composedParts(conjuncts []conjunct) []composedPart {
	places := b.reports.merger.places()
	parts := make([]composedPart, 0, len(conjuncts))
	for index, part := range conjuncts {
		decl := b.reports.declarations[part.decl]
		if index > 0 && part.decl < conjuncts[index-1].decl && !b.dry {
			at := fieldPlace(places, decl, fieldGivenTogether)
			b.reports.note(part.decl, ir.SeverityError, diag.InternalInvariant,
				"internal: field %q composes the declaration at %s after a later one", b.reports.wireName,
				placeName(b.reports.merger.Sources, at, at.Source))
		}
		parts = append(parts, composedPart{
			node: part.node, target: part.ref.Target, writtenAt: decl.assemblyPointer(),
			place: fieldPlace(places, decl, fieldGivenTogether), ref: !hoistedAt(part.node, decl.sites()),
		})
	}
	return parts
}

// SelectBase returns which entry of a composition becomes Model.Base, given
// refs, the entries written as a $ref in the order the caller ranks them: the
// only one, or else the first of those whose target takes part in a
// discriminator hierarchy, and false where none does, which leaves them all
// Mixins (docs/compilers/openapi.md#allof-classification).
func SelectBase(refs []int, takesPart func(i int) bool) (int, bool) {
	if len(refs) == 1 {
		return refs[0], true
	}
	for _, i := range refs {
		if takesPart(i) {
			return i, true
		}
	}
	return 0, false
}

// composable returns the node ref names, directly or through aliases, where
// it is a Model, a MapT or a Union, and false where it names anything else.
func (r registryReader) composable(ref ir.TypeRef) (ir.TypeDef, bool) {
	typeDef, ok := r.lookup(ref.Target)
	if !ok {
		return nil, false
	}
	switch node := r.unaliased(typeDef).(type) {
	case *ir.Model, *ir.MapT, *ir.Union:
		return node, true
	case *ir.Primitive, *ir.Scalar, *ir.Enum, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return nil, false
}

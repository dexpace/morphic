// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package componentlookup

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable/typed"
)

// Referenced is what Object reads of a reference-or-inline wrapper, each soa
// "Referenced*" alias and ReferencedMediaType alike: the object an inline one
// holds. Whether it is a reference, and where its chain ends, the bindings say
// (typed.Bindings.Reference), never the wrapper, whose resolution the compiler
// does not use (docs/compilers/openapi.md#references).
type Referenced[T any] interface {
	GetObject() *T
}

// Object returns what the reference-or-inline wrapper ref stands for: the
// object the chain of the Reference Object written where ref was read ends on,
// in whichever document, or ref's own object where the table reads no $ref
// there. It is nil for a nil ref and for a chain that does not resolve. The *S
// term constrains R to a pointer type so `ref == nil` is legal in generic code.
func Object[T, S any, R interface {
	*S
	Referenced[T]
}](bindings *typed.Bindings, ref R) *T {
	obj, _ := objectAt[T, S](bindings, ref)
	return obj
}

// ObjectAt is Object with the position declaring what it returns, and use for
// an inline entry, which declares its own object where it is written, and the
// chain's hops (Hops), read once for a caller that reads them too: none for an
// inline entry or one that resolves to nothing. It notes in scope.Reached each
// position of the source the chain passes, its end included: the declarations
// the IR carries through their uses.
func ObjectAt[T, S any, R interface {
	*S
	Referenced[T]
}](scope Scope, ref R, use reftable.DocumentPointer) (*T, reftable.DocumentPointer, []Hop[R]) {
	obj, reference := objectAt[T, S](scope.Bindings, ref)
	if obj == nil || reference == nil {
		return obj, use, nil
	}
	hops := Hops[T, S](scope.Bindings, ref)
	for _, hop := range hops {
		scope.Reached.noteSource(hop.At)
	}
	scope.Reached.noteSource(reference.Chain.End)
	return obj, reference.Chain.End, hops
}

// objectAt is Object with the table's entry for ref's Reference Object, or nil
// for an inline entry.
func objectAt[T, S any, R interface {
	*S
	Referenced[T]
}](bindings *typed.Bindings, ref R) (*T, *reftable.Reference) {
	if ref == nil {
		return nil, nil
	}
	reference, ok := bindings.Reference(ref)
	if !ok {
		return ref.GetObject(), nil
	}
	if reference.Chain.Status != reftable.Resolved {
		return nil, &reference
	}
	end, ok := bindings.ObjectAt(reference.Chain.End, reference.Kind).(R)
	if !ok {
		return nil, &reference
	}
	return end.GetObject(), &reference
}

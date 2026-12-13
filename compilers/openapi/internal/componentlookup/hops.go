// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package componentlookup

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable/typed"
)

// Hop is one reference a chain passes after its entry: the wrapper read where
// it is written, and that position, in whichever document.
type Hop[R any] struct {
	Ref R
	At  reftable.DocumentPointer
}

// Hops returns the references the chain of ref passes after ref itself, nearest
// first, as the bindings' table follows it: each position a hop lands on that
// writes a $ref of its own. The position the chain ends at is no hop, and
// neither an inline entry nor one whose chain does not resolve has any. It
// follows as many hops as the chain counts (reftable.Chain.Hops), so a loop,
// which resolves nowhere, is never followed.
func Hops[T, S any, R interface {
	*S
	Referenced[T]
}](bindings *typed.Bindings, ref R) []Hop[R] {
	reference, ok := bindings.Reference(ref)
	if !ok || reference.Chain.Status != reftable.Resolved {
		return nil
	}
	hops := make([]Hop[R], 0, max(reference.Chain.Hops-1, 0))
	for range reference.Chain.Hops - 1 {
		at := reference.Hop.Target
		next, ok := bindings.Table().Reference(at, reference.Kind)
		wrapper, held := bindings.ObjectAt(at, reference.Kind).(R)
		if !ok || !held {
			break
		}
		hops = append(hops, Hop[R]{Ref: wrapper, At: at})
		reference = next
	}
	return hops
}

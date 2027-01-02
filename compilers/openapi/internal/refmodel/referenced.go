// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package refmodel

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// ReferencedPointers records the positions in the source a lowering resolved a reference
// to, each hop of a chain included: the declarations the IR carries through
// their uses rather than on a node of their own (GitHub #616).
//
// Only the document's lowering reads it, and only once every other lowering
// has returned, so what it holds cannot change their answers, and as a set it
// cannot depend on the order they ran in. That is why sharing it between
// copies of a context is safe, as sharing a memo is.
type ReferencedPointers struct {
	at map[jsontext.Pointer]bool
}

// NewReferencedPointers returns an empty record.
func NewReferencedPointers() *ReferencedPointers {
	return &ReferencedPointers{at: map[jsontext.Pointer]bool{}}
}

// Has reports whether a lowering resolved a reference to pointer. A nil record
// has recorded nothing.
func (r *ReferencedPointers) Has(pointer jsontext.Pointer) bool {
	return r != nil && r.at[pointer]
}

// noteSource records the pointer of documentPointer, a position of the source,
// unless r is nil or documentPointer is another document's.
func (r *ReferencedPointers) noteSource(documentPointer reftable.DocumentPointer) {
	if r != nil && documentPointer.Doc == reftable.Source {
		r.at[documentPointer.Pointer] = true
	}
}

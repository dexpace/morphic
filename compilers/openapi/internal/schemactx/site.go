// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemactx

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/ir"
)

// DocScope is one document of a compile as a lowering places and names
// what it reads there: the BoundDocument.Sources entry its positions are
// recorded in, how the IDs of what it declares are qualified, and its number in
// the bindings' table. A context holds the site of the document whose content
// it reads, which InDocument alone sets, so no lowering spells a source index.
type DocScope struct {
	place provenance.DocLocator
	ids   ids.DocNamespace
	doc   reftable.DocID
	// mintedFrom places and names the node ids mints in place of a
	// position's own (WithComposedKey).
	mintedFrom jsontext.Pointer
}

// Place returns where the site places a pointer of its document: in another
// document's own BoundDocument.Sources entry, and otherwise in the source's,
// the overlay named as its writer for a position the overlay introduced or
// rewrote.
//
// Every lowering places a pointer through it, entities and diagnostics alike
// (GitHub #86), so an overlay's contribution is traced without touching any
// of them.
func (s DocScope) Place() provenance.DocLocator { return s.place }

// DiagAt builds one diagnostic at pointer of the site's document, placed as
// Place places it.
//
// It returns rather than records: GitHub #86 wants provenance built in one
// place, because hand-writing it is how a diagnostic shipped with none (GitHub
// #43), and micro-compiler-design §4 wants diagnostics returned rather than
// accumulated through a handle. A constructor that stamps and hands back
// satisfies both.
func (s DocScope) DiagAt(sev ir.Severity, code string, pointer jsontext.Pointer, format string, args ...any) ir.Diagnostic {
	return diag.Newf(sev, code, s.place.At(pointer), format, args...)
}

// IDs returns how the IDs of what the site's document declares name it.
func (s DocScope) IDs() ids.DocNamespace { return s.ids }

// WithComposedKey returns loweringContext lowering the schema at pointer, of its
// document, to a node minted in the composed namespace at key in place of its
// own (ids.DocNamespace.WithComposedKey), placed and named by from, where the
// source writes what that node names. Every other position lowers as in
// loweringContext, and so does the schema at pointer once another document is
// entered.
func WithComposedKey(loweringContext Context, pointer, key, from jsontext.Pointer) Context {
	loweringContext.ids = loweringContext.ids.WithComposedKey(pointer, key)
	loweringContext.mintedFrom = from
	return loweringContext
}

// ComposedKeyAt returns the key the node of the schema at pointer is minted at
// (WithComposedKey) and the pointer placing and naming it, and false where that node
// is hoisted at pointer.
func (s DocScope) ComposedKeyAt(pointer jsontext.Pointer) (key, from jsontext.Pointer, minted bool) {
	key, minted = s.ids.ComposedKey(pointer)
	if !minted {
		return "", "", false
	}
	return key, s.mintedFrom, true
}

// DocPointer returns where pointer of the site's document is in the bindings'
// table.
func (s DocScope) DocPointer(pointer jsontext.Pointer) reftable.DocumentPointer {
	return reftable.DocumentPointer{Doc: s.doc, Pointer: pointer}
}

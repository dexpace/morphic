// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"errors"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// passedOverDeclarationKey prefixes the Unmodeled entry a redeclaration the merge could not
// fold whole is kept under. The "openapi:" namespace is what keeps two source
// formats' keys from colliding on one node (docs/ir/unmodeled.md#keys); the
// redeclaration's own pointer completes it, the way an allOf entry's index
// completes the composition's keys.
const passedOverDeclarationKey = "openapi:conflicting-redeclaration"

// errNoSource is why a declaration that must be kept verbatim cannot be: no
// Source was recorded for it.
var errNoSource = errors.New("no source was recorded for the declaration")

// keepPassedOverDeclaration keeps the declaration at passedOver verbatim under
// Unmodeled beside the merged property, so a document consumer sees what the
// merge did not carry (GitHub #424).
//
// The value is the construct source renders, not the dropped IR values (GitHub
// #445): Unmodeled holds what the document wrote (docs/ir/unmodeled.md), and a
// TypeID in a byte slice is invisible to irverify. The key ends in passedOver's
// pointer, so each declaration keeps its own entry.
//
// A declaration with no pointer is skipped, since KeepInto overwrites a
// collapsed key; no production path produces one. A source that will not
// render is reported as an error (GitHub #144).
func (g *Merger) keepPassedOverDeclaration(dst *ir.Property, passedOver ir.Provenance, source DeclarationConstructRenderer) []ir.Diagnostic {
	if passedOver.Pointer == "" {
		return nil
	}
	return g.keepVerbatim(&dst.Unmodeled, passedOverDeclarationKey+string(passedOver.Pointer), passedOver, source)
}

// keepVerbatim keeps the declaration at passedOver, rendered by source,
// verbatim under key in dst, and reports, as an error, a source that will not
// render (keepPassedOverDeclaration).
func (g *Merger) keepVerbatim(dst *ir.Unmodeled, key string, passedOver ir.Provenance, source DeclarationConstructRenderer) []ir.Diagnostic {
	pointer := passedOver.Pointer
	raw, err := render(source)
	if err != nil {
		at := g.Doc.At(pointer)
		if g.DiscardedSites != nil {
			*g.DiscardedSites = append(*g.DiscardedSites, at)
		}
		return []ir.Diagnostic{diag.Newf(ir.SeverityError, diag.UnpreservableConstruct, at,
			"%s could not be kept verbatim under Unmodeled and is represented in the IR "+
				"in no form at all: %s", key, err.Error())}
	}
	// Degraded lowering (docs/ir/boundaries.md#degraded-constructs,
	// docs/compilers/openapi.md#allof-redeclared-property): the IR has no
	// combinator for two shapes or two defaults at one position.
	annotation.KeepInto(dst, key, raw, ir.ReasonDegradedLowering, passedOver)
	return nil
}

// render calls source, or fails with errNoSource when there is none.
func render(source DeclarationConstructRenderer) (ir.RawValue, error) {
	if source == nil {
		return nil, errNoSource
	}
	return source()
}

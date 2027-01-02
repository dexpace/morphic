// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync

import (
	"cmp"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// placedDiagnostic is a diagnostic with the path under the root it is about, ""
// the root itself, by which a changeset's diagnostics are ordered.
type placedDiagnostic struct {
	path       string
	diagnostic ir.Diagnostic
}

// newDiagnostic returns a diagnostic about path. An output file is no place in
// a spec, so it carries ir.NoSource and names no node.
func newDiagnostic(path string, severity ir.Severity, code, message string) placedDiagnostic {
	return placedDiagnostic{path: path, diagnostic: ir.NewDiagnostic(severity, code, message, ir.Provenance{Source: ir.NoSource})}
}

// sortDiagnostics returns found's diagnostics in byte order of path, then of
// code.
func sortDiagnostics(found []placedDiagnostic) []ir.Diagnostic {
	slices.SortStableFunc(found, func(a, b placedDiagnostic) int {
		return cmp.Or(cmp.Compare(a.path, b.path), cmp.Compare(a.diagnostic.Code, b.diagnostic.Code))
	})
	diagnostics := make([]ir.Diagnostic, len(found))
	for index, placed := range found {
		diagnostics[index] = placed.diagnostic
	}
	return diagnostics
}

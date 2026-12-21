// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"cmp"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// placedFinding is a finding with the path under the root it is about, ""
// the root itself, by which a plan's findings are ordered.
type placedFinding struct {
	path       string
	diagnostic ir.Diagnostic
}

// newFinding returns a finding about path. An output file is no place in a
// spec, so it carries ir.NoSource and names no node.
func newFinding(path string, severity ir.Severity, code, message string) placedFinding {
	return placedFinding{path: path, diagnostic: ir.NewDiagnostic(severity, code, message, ir.Provenance{Source: ir.NoSource})}
}

// sortFindings returns found's diagnostics in byte order of path, then of code.
func sortFindings(found []placedFinding) []ir.Diagnostic {
	slices.SortStableFunc(found, func(one, other placedFinding) int {
		return cmp.Or(cmp.Compare(one.path, other.path), cmp.Compare(one.diagnostic.Code, other.diagnostic.Code))
	})
	diagnostics := make([]ir.Diagnostic, len(found))
	for index, placed := range found {
		diagnostics[index] = placed.diagnostic
	}
	return diagnostics
}

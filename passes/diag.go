// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

import "github.com/dexpace/morphic/ir"

// diag builds a Diagnostic located in the document rather than in a source.
// node is an IR-space location — a stable ID, or a path through the document's
// own fields as the reference walk spells it — so it is Provenance.Node, and
// Source is ir.NoSource to stop renderers fabricating a file location for it.
func diag(severity ir.Severity, code, message, node string) ir.Diagnostic {
	return ir.NewDiagnostic(severity, code, message, ir.Provenance{Source: ir.NoSource, Node: node})
}

// diagAt builds a warning on the entity at node, carrying that entity's own
// provenance, from, with Node set: the finding is placed at the entity and
// points into its source as well.
func diagAt(code, message, node string, from ir.Provenance) ir.Diagnostic {
	return diagAtSeverity(ir.SeverityWarning, code, message, node, from)
}

// diagAtSeverity builds a diagnostic of severity on the entity at node,
// carrying that entity's own provenance, from, with Node set.
func diagAtSeverity(severity ir.Severity, code, message, node string, from ir.Provenance) ir.Diagnostic {
	from.Node = node
	return ir.NewDiagnostic(severity, code, message, from)
}

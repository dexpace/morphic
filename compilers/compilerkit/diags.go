// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compilerkit

import "github.com/dexpace/morphic/ir"

// Diags accumulates a compile's diagnostics, dropping any whose full identity —
// severity, code, message and provenance — repeats one already recorded.
//
// Dedup makes lowering a referenced component once at its declaration safe to
// report on: every use site would otherwise repeat the diagnostic. The key is
// the whole value (ir.Diagnostic.Key), as in the engine's merge.
//
// Suppression broader than identity, such as silencing a pointer once any
// diagnostic lands there, is compiler policy, not part of Diags.
//
// The zero value is ready to use. It is single-compile state, not safe for
// concurrent use.
type Diags struct {
	list    []ir.Diagnostic
	emitted map[ir.DiagnosticKey]bool
}

// Append records d unless one identical to it was already recorded.
func (d *Diags) Append(diagnostic ir.Diagnostic) {
	if d.emitted[diagnostic.Key()] {
		return
	}
	if d.emitted == nil {
		d.emitted = make(map[ir.DiagnosticKey]bool)
	}
	d.emitted[diagnostic.Key()] = true
	d.list = append(d.list, diagnostic)
}

// AppendAll records each of xs in order, deduping as Append does. It is the
// entry point for a pure reader that returns its findings as a slice.
func (d *Diags) AppendAll(xs []ir.Diagnostic) {
	for _, diagnostic := range xs {
		d.Append(diagnostic)
	}
}

// List returns the recorded diagnostics in the order they were first appended.
//
// The slice is the live backing array, not a copy: it is handed to the compiler
// that owns this Diags, on its way out of Compile. Callers must not retain or
// mutate it across further Append calls.
func (d *Diags) List() []ir.Diagnostic { return d.list }

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package engine orchestrates the Morphic pipeline: it asks the registered
// compilers which of them recognizes the source, dispatches to that one, runs
// its ordered list of IR passes, judges whether the run failed, and generates
// the targets a run names, planning their writes. It is the only package that
// composes compilers, passes and targets, and it knows no source format or
// target.
//
// It also owns every read, write and rendering a run needs: engine/docloader
// loads what references name, engine/irwrite writes the document,
// engine/filesync reconciles and applies a generation's writes, engine/report
// renders diagnostics, and engine/cache keeps what a run compiled.
package engine

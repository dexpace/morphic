// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package harness runs specs through the engine as `morphic compile --verify`
// does, including default passes, and applies the bug-catching oracles
// (Oracles). It returns a Result per spec holding each oracle's OracleResult:
// what failed, or why it was skipped. Summary counts them. CheckCases runs
// CaseOracles over a format's product of documents (Cases), two comparing each
// with its neighbours. It also defines the annotation-retention vocabulary
// (Annotation, SiteKind, Cell) and Cells/MissingCells helpers so a format's
// test suite tracks what its compiler retains. It is test and tooling
// infrastructure, not part of the compile pipeline.
package harness

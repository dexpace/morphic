// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Command morphic is the Morphic CLI: it lowers an API spec into Morphic IR,
// and generates from it the targets a project configures.
//
// It parses flags, runs the engine and turns the run into an exit code. What
// it prints is the engine's to produce: engine/report renders the findings
// and --explain, engine/irwrite writes the document, and engine/filesync
// applies the changesets a run reconciled. The CLI chooses only the streams;
// every stage below the engine emits typed ir.Diagnostic values and never
// writes to stderr (architecture §4).
package main

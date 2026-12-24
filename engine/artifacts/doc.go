// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package artifacts plans a generation's writes and prunes under its output
// root before the run's verdict, and carries a plan out after it
// (docs/emitters/write-integrate.md). Plan reads the root and both manifests,
// reconciles every path the generation produces or a manifest tracks, and
// writes nothing. Apply decides nothing: it executes the WritePlan, so an
// interrupted write is recovered on the next run.
//
// A path is read segment by segment off each directory's listing, never
// following a symlink, so symlinks are read with Lstat and nothing is
// reconciled through one. It knows nothing of how a generation was made.
package artifacts

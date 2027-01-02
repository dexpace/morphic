// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package filesync reconciles a generation's writes and prunes under its
// output root before the run's verdict, and applies a changeset after it
// (docs/emitters/write-integrate.md). Reconcile reads the root, the
// manifest and the write journal, reconciles every path the generation
// produces or either of the two tracks, and writes nothing. Apply decides
// nothing: it executes the Changeset, so an interrupted write is recovered on
// the next run.
//
// A path is read segment by segment off each directory's listing, never
// following a symlink, so symlinks are read with Lstat and nothing is
// reconciled through one. It knows nothing of how a generation was made.
package filesync

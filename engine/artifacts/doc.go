// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package artifacts plans a generation's writes and prunes under its output
// root before the run's verdict, and carries a plan out after it
// (docs/emitters/write-integrate.md). Plan reads the root and both manifests,
// judges every path the generation holds or a manifest lists, and writes
// nothing. Apply decides nothing: it makes what the plan judged, so an
// interrupted write heals on the next run.
//
// A path is read segment by segment off each directory's listing, never
// following a link, so a link is met as itself and nothing is judged through
// one. It knows nothing of how a generation was made.
package artifacts

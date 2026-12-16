// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package artifacts plans a generation's writes and prunes under its output
// root before the run's verdict (docs/emitters/write-integrate.md). Planning
// reads the root, its manifest and any pending manifest an interrupted run
// left, judges every path the generation holds or a manifest lists, and
// writes nothing; what it finds joins the run's findings.
//
// It reads a path segment by segment off each directory's listing, never
// following a link, so a link is met as itself and nothing is judged through
// one. It knows nothing of how a generation was made: it reads artifacts and
// what they were built from.
package artifacts

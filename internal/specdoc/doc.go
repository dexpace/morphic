// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package specdoc parses the repository's keyed Markdown documents: pages whose
// entries are third-level headings naming a stable key, each carrying named
// bullet fields and inline code spans.
//
// docs/parser-library.md, docs/compilers/openapi.md and each format's coverage
// manifest under testdata/conformance are such pages, and the tests that hold
// each to the code read it through this package so no two parse the grammar
// apart.
package specdoc

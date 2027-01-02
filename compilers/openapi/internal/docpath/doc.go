// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package docpath resolves and canonicalizes OpenAPI document locations:
// joining a reference's URI against its base document, percent-decoding file
// path parts, classifying URLs against local file paths, and resolving
// directory paths through a compiler reader's locator so every spelling of one
// file compares equal.
package docpath

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package costtest holds the scaling assertions the cost tests share, and how
// they count the bytes work allocates, so tests across the module judge
// marginal growth across doubling sizes the same way.
// It is test infrastructure outside the compile pipeline.
package costtest

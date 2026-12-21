// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package pathquote quotes a slash-separated path, a file's or a JSON
// pointer's, for a one-line message within a bound that keeps its tail, since
// the tail is what tells a path from its neighbours. It knows no morphic
// concept, so the packages that report a path share one quote from below them.
package pathquote

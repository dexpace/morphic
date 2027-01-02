// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package pathfmt quotes a slash-separated path, a file's or a JSON pointer's,
// for a one-line message within a bound that keeps its tail, since the tail is
// what tells a path from its neighbours. It knows no morphic concept, so any
// package that reports a path can share the one quote from below it.
// StripErrorPath leaves the path out of the system's error such a message
// wraps.
package pathfmt

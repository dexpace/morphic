// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Command morphic-covergate judges a coverage profile against the gate's rule
// that every statement runs. make coverage hands it the suite's profile.
//
// It counts statements rather than reading go test's "coverage: N%" lines,
// which are rounded: a package at 99.96% prints "100.0%". Blocks are merged by
// position first: go test can write one package's blocks twice when it rejects
// a cached result (#369), and a raw count would measure the test cache.
// -all lists every uncovered block, not only the first screenful.
//
// Exit code is 0 when every statement ran, 1 when one did not or the profile
// cannot be judged, and 2 on a usage error.
package main

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package emittertest holds what every emitter's tests share: Fake, a target
// that configures and generates as the functions a test hands it say;
// Configure, which registers one and configures it through the registry's
// checked call; and CompareTree, which holds a generation's artifacts to a
// golden tree of files that -update rewrites (docs/emitters/packages.md). It
// records nothing itself, so a fake's generator stays immutable as the contract
// asks: a test records through the functions it hands.
package emittertest

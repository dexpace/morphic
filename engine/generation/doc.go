// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package generation is the engine's generation stage, with no I/O: Configure
// binds each target a run names to its options before the spec is read, and
// Run builds the document's facts, digest and plan once and generates each
// configured target in byte order of key through the contract's checked call
// (docs/emitters/contract/registry.md, docs/emitters/contract/emitter.md).
// It starts no goroutine: targets generate one after another.
package generation

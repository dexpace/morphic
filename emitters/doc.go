// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package emitters holds the contract a target implements
// (docs/emitters/contract/emitter.md): the Emitter the registry lists, the
// Generator one configuration binds it to, what a generation is handed and
// what it returns, and the one rule a TargetKey meets. It sits above the
// kernel of shared packages and beneath every target, and imports no
// compiler, no engine and no target (docs/emitters/packages.md).
package emitters

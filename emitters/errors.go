// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

import "errors"

// ErrContract is what a target breaking a duty of the contract is reported
// under: a bug in the target, never a finding about the user's document
// (docs/emitters/contract/emitter.md#the-checked-calls). A caller's own
// mistake, such as a nil emitter, is an error that does not wrap it.
var ErrContract = errors.New("emitter broke its contract")

// ErrUnknownTarget is what Registry.Configure reports for a key no target is
// registered under: the caller's mistake, so it does not wrap ErrContract.
var ErrUnknownTarget = errors.New("target is not registered")

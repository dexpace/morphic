// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

import (
	"errors"
	"fmt"
)

// ErrContract is what a target breaking a duty of the contract is reported
// under: a bug in the target, never a finding about the user's document
// (docs/emitters/contract/emitter.md#the-checked-calls). A caller's own
// mistake, such as a nil emitter, is an error that does not wrap it. A breach
// also wraps what the target panicked with, so a caller tests for ErrContract
// first: an error matching it is a breach, whatever else it matches. Only the
// registry assigns it: a target's own error carrying it when Configure reads
// it is a breach, which does not wrap that error.
var ErrContract = errors.New("emitter broke its contract")

// ErrUnknownTarget is what Registry.Configure reports for a key no target is
// registered under: the caller's mistake, so it does not wrap ErrContract.
// Only the registry assigns it: a target's own error carrying it when
// Configure reads it is a breach, which does not wrap that error. A breach can
// still match it, as one wrapping a target's panic with it does, so a caller
// tests ErrContract first.
var ErrUnknownTarget = errors.New("target is not registered")

// quoteBounded returns text quoted as a Go string literal, cut to its first 64
// runes, so a string a caller or a target supplies cannot size the message
// quoting it. Every quote in this package goes through it but an artifact's
// path, which pathquote cuts at its head, since its tail tells it apart.
func quoteBounded(text string) string {
	return fmt.Sprintf("%.64q", text)
}

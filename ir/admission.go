// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "strconv"

// MatchResult is a reader's answer to whether a type admits a value: yes or no
// where the facts it read decide, and unknown where a fact it could not read
// might (docs/ir/values.md#admission-answers). Its zero value is MatchUnknown.
type MatchResult uint8

const (
	// MatchUnknown is the zero default: the answer where a fact the reader did
	// not read might decide.
	MatchUnknown MatchResult = iota
	// MatchValid is the answer where every fact the reader read about the type
	// admits the value, and none is left unread.
	MatchValid
	// MatchInvalid is the answer where a fact the reader read refuses the value.
	MatchInvalid
)

// MatchResultFromBool is a judged answer: yes where holds, no otherwise.
func MatchResultFromBool(holds bool) MatchResult {
	if holds {
		return MatchValid
	}
	return MatchInvalid
}

// String names the answer: valid, invalid or unknown, and match_result(n) for
// a value n no constant names.
func (result MatchResult) String() string {
	switch result {
	case MatchValid:
		return "valid"
	case MatchInvalid:
		return "invalid"
	case MatchUnknown:
		return "unknown"
	default:
		return "match_result(" + strconv.Itoa(int(result)) + ")"
	}
}

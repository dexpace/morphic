// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"encoding/json/jsontext"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// writtenBefore reports whether a is written before b (compareSourceOrder).
func writtenBefore(a, b ir.Provenance) bool {
	return compareSourceOrder(a, b) < 0
}

// compareSourceOrder orders two places as a document set is written: by the
// document listed first, which the load phase orders by name, not as
// declarations reach it, then by pointer (ComparePointers). Two files each
// holding one schema write the same pointers.
func compareSourceOrder(a, b ir.Provenance) int {
	return cmp.Or(cmp.Compare(a.Source, b.Source), ComparePointers(a.Pointer, b.Pointer))
}

// ComparePointers orders two JSON Pointers as a document is written, token by
// token: an array index, a decimal with no leading zero, by its number and
// before any other token, and any other by its text, so /allOf/9 comes before
// /allOf/10, and a pointer before every one beneath it.
func ComparePointers(a, b jsontext.Pointer) int {
	rest, other := string(a), string(b)
	for rest != "" && other != "" {
		var token, otherToken string
		token, rest = nextToken(rest)
		otherToken, other = nextToken(other)
		if order := compareTokens(token, otherToken); order != 0 {
			return order
		}
	}
	return cmp.Compare(len(rest), len(other))
}

// nextToken splits pointer, a JSON Pointer holding a token, into its first
// token, still escaped, and what follows it.
func nextToken(pointer string) (token, rest string) {
	pointer = strings.TrimPrefix(pointer, "/")
	if i := strings.IndexByte(pointer, '/'); i >= 0 {
		return pointer[:i], pointer[i:]
	}
	return pointer, ""
}

// compareTokens orders two tokens of one position: two array indices by their
// number, an index before any other token, and two other tokens by their text.
func compareTokens(a, b string) int {
	switch aIndex, bIndex := isArrayIndex(a), isArrayIndex(b); {
	case aIndex && bIndex:
		return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	case aIndex:
		return -1
	case bIndex:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

// isArrayIndex reports whether token is written as RFC 6901 writes an array
// index: 0, or a decimal with no leading zero.
func isArrayIndex(token string) bool {
	if token == "0" {
		return true
	}
	return token != "" && token[0] >= '1' && token[0] <= '9' && strings.Trim(token, "0123456789") == ""
}

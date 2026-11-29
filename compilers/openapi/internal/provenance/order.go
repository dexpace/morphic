// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package provenance

import (
	"cmp"
	"encoding/json/jsontext"
	"strings"
)

// ComparePointers orders two JSON Pointers as a document is written, token by
// token: an array index, a decimal with no leading zero, by its number and
// before any other token, and any other by its text, unescaped, so /allOf/9
// comes before /allOf/10, a key `a/` before `a~`, and a pointer before every
// one beneath it. The tokens both open with alike are skipped unread.
func ComparePointers(a, b jsontext.Pointer) int {
	shared := sharedTokens(string(a), string(b))
	rest, other := string(a[shared:]), string(b[shared:])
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

// sharedTokens is how many bytes the tokens a and b, two JSON Pointers, open
// with alike take: up to the `/` starting the token holding their first
// difference, which escapes no token holds.
func sharedTokens(a, b string) int {
	alike := 0
	for alike < len(a) && alike < len(b) && a[alike] == b[alike] {
		alike++
	}
	return max(strings.LastIndexByte(a[:alike], '/'), 0)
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

// compareTokens orders two tokens of one position, each still escaped: two
// array indices by their number, an index before any other token, and two
// other tokens by the text they escape.
func compareTokens(a, b string) int {
	switch aIndex, bIndex := isArrayIndex(a), isArrayIndex(b); {
	case aIndex && bIndex:
		return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	case aIndex:
		return -1
	case bIndex:
		return 1
	default:
		return compareUnescaped(a, b)
	}
}

// compareUnescaped orders two JSON Pointer tokens, each still escaped, as
// strings.Compare orders the texts they escape (RFC 6901, section 4), reading
// each escape where it stands rather than building either text, so a token
// holding one costs no allocation.
func compareUnescaped(a, b string) int {
	for a != "" && b != "" {
		var aByte, bByte byte
		aByte, a = nextUnescaped(a)
		bByte, b = nextUnescaped(b)
		if aByte != bByte {
			return cmp.Compare(aByte, bByte)
		}
	}
	return cmp.Compare(len(a), len(b))
}

// nextUnescaped splits token, a non-empty escaped JSON Pointer token, into
// the byte its first character escapes, `~1` escaping `/` and `~0` `~`, and
// what follows it. A `~` starting no escape stands for itself.
func nextUnescaped(token string) (byte, string) {
	if token[0] == '~' && len(token) > 1 {
		switch token[1] {
		case '0':
			return '~', token[2:]
		case '1':
			return '/', token[2:]
		}
	}
	return token[0], token[1:]
}

// isArrayIndex reports whether token is written as RFC 6901 writes an array
// index: 0, or a decimal with no leading zero.
func isArrayIndex(token string) bool {
	if token == "0" {
		return true
	}
	return token != "" && token[0] >= '1' && token[0] <= '9' && strings.Trim(token, "0123456789") == ""
}

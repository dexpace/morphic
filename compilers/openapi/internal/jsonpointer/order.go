// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package jsonpointer

import (
	"cmp"
	"encoding/binary"
	"encoding/json/jsontext"
	"strings"
)

// ComparePointers orders two JSON Pointers as a document is written, token by
// token: an array index by its number and before any other token, any other by
// its unescaped text, so /allOf/9 comes before /allOf/10, a key `a/` before
// `a~`, and a pointer before every one beneath it. It agrees with
// AppendPointerSortKey's keys compared as bytes.
func ComparePointers(a, b jsontext.Pointer) int {
	shared := sharedTokens(string(a), string(b))
	rest, other := string(a[shared:]), string(b[shared:])
	for rest != "" && other != "" {
		var token, otherToken string
		token, rest = nextToken(rest)
		otherToken, other = nextToken(other)
		if order := compareTokenKeys(newTokenKey(token), newTokenKey(otherToken)); order != 0 {
			return order
		}
	}
	return cmp.Compare(len(rest), len(other))
}

// AppendPointerSortKey appends to key the bytes pointer sorts by, which
// compare as ComparePointers compares the pointers, so a sort can write each
// key once.
func AppendPointerSortKey(key []byte, pointer jsontext.Pointer) []byte {
	for rest := string(pointer); rest != ""; {
		var token string
		token, rest = nextToken(rest)
		key = appendTokenKey(key, token)
	}
	return key
}

// appendTokenKey appends to key the tokenKey of token, an escaped JSON Pointer
// token, a run at a time where its text holds no 0x00.
func appendTokenKey(key []byte, token string) []byte {
	if IsArrayIndex(token) || strings.IndexByte(token, 0) >= 0 {
		encoded := newTokenKey(token)
		return encoded.appendTo(key)
	}
	key = append(key, textTag)
	for {
		escape := strings.IndexByte(token, '~')
		if escape < 0 {
			return append(append(key, token...), 0, 0)
		}
		var textByte byte
		key = append(key, token[:escape]...)
		textByte, token = nextUnescaped(token[escape:])
		key = append(key, textByte)
	}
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
	if slash := strings.IndexByte(pointer, '/'); slash >= 0 {
		return pointer[:slash], pointer[slash:]
	}
	return pointer, ""
}

// The first byte of a token's key, which puts an array index before any
// other token.
const (
	indexTag byte = 1
	textTag  byte = 2
)

// tokenKey reads the sort key of one escaped JSON Pointer token a byte at a
// time, the one definition of the order AppendPointerSortKey writes and
// ComparePointers reads. An array index is indexTag, its length as eight
// bytes and its digits, so indices sort by number. Any other token is
// textTag, the text it escapes with each 0x00 written 0x00 0xff, and 0x00
// 0x00, which sorts a token before every longer one it opens.
type tokenKey struct {
	// remaining is what is left of the token, escaped.
	remaining string
	// heads is how many bytes of head belong to the key, and read how many
	// have been read.
	heads, read int
	// tail is how many bytes of the closing 0x00 0x00 are due.
	tail int
	// head is the tag, and an index's length.
	head [9]byte
	// index reports whether the token is an array index, whose digits are read
	// as written.
	index bool
	// zero reports whether the 0xff after a 0x00 of the text is due.
	zero bool
}

// newTokenKey is the key of token, an escaped JSON Pointer token, none read.
func newTokenKey(token string) tokenKey {
	if IsArrayIndex(token) {
		key := tokenKey{remaining: token, index: true, heads: len(tokenKey{}.head)}
		key.head[0] = indexTag
		binary.BigEndian.PutUint64(key.head[1:], uint64(len(token)))
		return key
	}
	return tokenKey{head: [9]byte{textTag}, heads: 1, remaining: token, tail: 2}
}

// next returns the key's next byte, and false once it is read in full.
func (k *tokenKey) next() (byte, bool) {
	switch {
	case k.read < k.heads:
		k.read++
		return k.head[k.read-1], true
	case k.zero:
		k.zero = false
		return 0xff, true
	case k.remaining != "" && k.index:
		digit := k.remaining[0]
		k.remaining = k.remaining[1:]
		return digit, true
	case k.remaining != "":
		var textByte byte
		textByte, k.remaining = nextUnescaped(k.remaining)
		k.zero = textByte == 0
		return textByte, true
	case k.tail > 0:
		k.tail--
		return 0, true
	default:
		return 0, false
	}
}

// appendTo appends to key what next reads of k: an index's at once, and any
// other a byte at a time.
func (k *tokenKey) appendTo(key []byte) []byte {
	if k.index {
		return append(append(key, k.head[:k.heads]...), k.remaining...)
	}
	for {
		keyByte, more := k.next()
		if !more {
			return key
		}
		key = append(key, keyByte)
	}
}

// compareTokenKeys orders two token keys as bytes, reading each only as far
// as they differ. No token's key opens another's, as no text's holds its
// closing 0x00 0x00 sooner and two indices of one length end together, so
// two keys ending at once are alike.
func compareTokenKeys(a, b tokenKey) int {
	for {
		aByte, aMore := a.next()
		bByte, bMore := b.next()
		switch {
		case !aMore || !bMore:
			return 0
		case aByte != bByte:
			return cmp.Compare(aByte, bByte)
		}
	}
}

// nextUnescaped splits token, a non-empty escaped JSON Pointer token, into
// the byte its first character escapes, `~1` escaping `/` and `~0` `~`, and
// what follows it. A `~` starting no escape names itself.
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

// IsArrayIndex reports whether token is written as RFC 6901 writes an array
// index: 0, or a decimal with no leading zero.
func IsArrayIndex(token string) bool {
	digits := 0
	for digits < len(token) && '0' <= token[digits] && token[digits] <= '9' {
		digits++
	}
	return token != "" && digits == len(token) && (token[0] != '0' || token == "0")
}

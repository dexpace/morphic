// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package jsonpointer

import (
	"encoding/json/jsontext"
	"strings"
	"unicode/utf8"
)

// Append returns base with each of tokens appended as one more reference
// token, spelled as the library's base.AppendToken spells each: '~' as "~0",
// '/' as "~1", and a byte that is not UTF-8 as U+FFFD. Appended to the empty
// pointer, the whole document, tokens make a pointer of their own. It returns
// base itself for no token. A source that is not UTF-8 is refused before
// anything lowers, so no two keys a document writes spell one pointer.
func Append(base jsontext.Pointer, tokens ...string) jsontext.Pointer {
	if len(tokens) == 0 {
		return base
	}
	var b strings.Builder
	b.Grow(len(base) + tokensLen(tokens))
	b.WriteString(string(base))
	writeTokens(&b, tokens)
	return jsontext.Pointer(b.String())
}

// tokensLen is how many bytes tokens take appended to a pointer, each after a
// separator.
func tokensLen(tokens []string) int {
	size := 0
	for _, token := range tokens {
		size += 1 + escapedLen(token)
	}
	return size
}

// writeTokens writes tokens to b, each after a separator.
func writeTokens(b *strings.Builder, tokens []string) {
	for _, token := range tokens {
		b.WriteByte('/')
		writeEscaped(b, token)
	}
}

// AppendEscaped appends token to dst as a reference token is spelled, with no
// separator before it, for a caller building a pointer in a buffer of its own.
func AppendEscaped(dst []byte, token string) []byte {
	if !needsEscape(token) {
		return append(dst, token...)
	}
	for _, r := range token {
		dst = appendRune(dst, r)
	}
	return dst
}

// writeEscaped writes token to b as AppendEscaped appends it.
func writeEscaped(b *strings.Builder, token string) {
	if !needsEscape(token) {
		b.WriteString(token)
		return
	}
	var spelled [utf8.UTFMax]byte
	for _, r := range token {
		b.Write(appendRune(spelled[:0], r))
	}
}

// appendRune appends r to dst as a reference token spells it.
func appendRune(dst []byte, r rune) []byte {
	switch r {
	case '~':
		return append(dst, "~0"...)
	case '/':
		return append(dst, "~1"...)
	default:
		return utf8.AppendRune(dst, r)
	}
}

// escapedLen is how many bytes token takes spelled as a reference token. A
// rune read from a byte that is not UTF-8 is utf8.RuneError, whose length
// counts the U+FFFD it is spelled as.
func escapedLen(token string) int {
	if !needsEscape(token) {
		return len(token)
	}
	size := 0
	for _, r := range token {
		switch r {
		case '~', '/':
			size += 2
		default:
			size += utf8.RuneLen(r)
		}
	}
	return size
}

// needsEscape reports whether token is spelled otherwise than it is written:
// it holds '~' or '/', or a byte that is not UTF-8.
func needsEscape(token string) bool {
	return strings.ContainsAny(token, "~/") || !utf8.ValidString(token)
}

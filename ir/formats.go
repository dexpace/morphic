// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"net/url"
	"strings"
	"time"
)

// isAbsoluteURI reports whether text is an RFC 3986 URI with a scheme. The
// bytes are scanned first, since url.Parse accepts what the grammar does not (a
// space, a brace, a non-ASCII byte). The scan and ipLiteralPlaced own the
// characters and where brackets sit; url.Parse owns the structure and the
// IP-literal's content. An IPvFuture host ([v1.x]) is refused, since url.Parse
// refuses it, though RFC 3986 allows one: the url primitive admits no such
// value.
func isAbsoluteURI(text string) bool {
	if !uriBytesValid(text) {
		return false
	}
	parsed, err := url.Parse(text)
	return err == nil && parsed.Scheme != ""
}

// uriBytesValid reports whether text is a scheme, a colon and then a tail
// uriTailValid admits.
func uriBytesValid(text string) bool {
	if text == "" || !isLetter(text[0]) {
		return false
	}
	i := 1
	for i < len(text) && (isLetter(text[i]) || isDigit(text[i]) || strings.IndexByte("+-.", text[i]) >= 0) {
		i++
	}
	if i == len(text) || text[i] != ':' {
		return false
	}
	return uriTailValid(text[i+1:])
}

// uriTailValid reports whether rest, what follows a URI's scheme colon, holds
// only bytes RFC 3986 allows: unreserved, a gen-delim, a sub-delim or a
// percent-encoded octet. A bracket is allowed only in the authority (an
// IP-literal host), an "@" at most once there, and a fragment delimiter only
// once.
func uriTailValid(rest string) bool {
	authorityEnd := 0
	if strings.HasPrefix(rest, "//") {
		authorityEnd = 2 + strings.IndexAny(rest[2:]+"/", "/?#")
	}
	if !ipLiteralPlaced(rest[:authorityEnd]) || strings.Count(rest[:authorityEnd], "@") > 1 {
		return false
	}
	fragments := 0
	for i := 0; i < len(rest); i++ {
		switch character := rest[i]; {
		case character == '%':
			if i+2 >= len(rest) || !isHex(rest[i+1]) || !isHex(rest[i+2]) {
				return false
			}
			i += 2
		case character == '[' || character == ']':
			if i >= authorityEnd {
				return false
			}
		case character == '#':
			if fragments++; fragments > 1 {
				return false
			}
		case !isLetter(character) && !isDigit(character) && strings.IndexByte("-._~:/?@!$&'()*+,;=", character) < 0:
			return false
		}
	}
	return true
}

// ipLiteralPlaced reports whether authority's brackets, if it has any, enclose
// its whole host, which RFC 3986 allows only for an IP-literal: one "[" right
// after "//" or the userinfo's "@", and one "]" ending the authority or
// followed by the port's ":".
func ipLiteralPlaced(authority string) bool {
	if !strings.ContainsAny(authority, "[]") {
		return true
	}
	host := authority[2:]
	if at := strings.LastIndexByte(host, '@'); at >= 0 {
		host = host[at+1:]
	}
	end := strings.IndexByte(host, ']')
	return strings.HasPrefix(host, "[") && end > 0 &&
		strings.Count(authority, "[") == 1 && strings.Count(authority, "]") == 1 &&
		(end == len(host)-1 || host[end+1] == ':')
}

// isLetter reports whether character is an ASCII letter.
func isLetter(character byte) bool {
	return character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z'
}

// isDigit reports whether character is an ASCII decimal digit. The grammars read
// here and by scanDecimal are ASCII alone, so a byte scan is exact.
func isDigit(character byte) bool { return character >= '0' && character <= '9' }

// parses reports whether text is a time in layout. Calendar fields are
// checked, so 2024-02-30 is refused.
func parses(layout, text string) bool {
	_, err := time.Parse(layout, text)
	return err == nil
}

// uuidLength is the length of the 8-4-4-4-12 form isUUID reads: 32
// hexadecimal digits and four hyphens.
const uuidLength = 36

// isUUID reports whether text is the 8-4-4-4-12 hexadecimal form.
func isUUID(text string) bool {
	if len(text) != uuidLength {
		return false
	}
	for i := range len(text) {
		switch i {
		case 8, 13, 18, 23:
			if text[i] != '-' {
				return false
			}
		default:
			if !isHex(text[i]) {
				return false
			}
		}
	}
	return true
}

// isHex reports whether character is a hexadecimal digit.
func isHex(character byte) bool {
	return isDigit(character) || character >= 'a' && character <= 'f' || character >= 'A' && character <= 'F'
}

// isDuration reports whether text is an ISO 8601 duration as RFC 3339 Appendix
// A writes it: P, then a week count alone, or a date part and a time part, each
// a run of consecutive designators from years to days and from hours to
// seconds, at least one present.
func isDuration(text string) bool {
	rest, ok := strings.CutPrefix(text, "P")
	if !ok || rest == "" {
		return false
	}
	if weeks, found := strings.CutSuffix(rest, "W"); found {
		return isDigitRun(weeks)
	}
	datePart, timePart, hasTime := strings.Cut(rest, "T")
	if hasTime && timePart == "" || !hasTime && datePart == "" {
		return false
	}
	return consecutiveDesignators(datePart, "YMD") && consecutiveDesignators(timePart, "HMS")
}

// consecutiveDesignators reports whether text is empty or a run of digit-led
// designators each following the previous in order, starting anywhere.
func consecutiveDesignators(text, order string) bool {
	next := 0
	for text != "" {
		end := strings.IndexFunc(text, func(character rune) bool { return character < '0' || character > '9' })
		if end <= 0 || end == len(text) {
			return false
		}
		at := strings.IndexByte(order[next:], text[end])
		if at < 0 || (next > 0 && at != 0) {
			return false
		}
		next += at + 1
		text = text[end+1:]
	}
	return true
}

// isDigitRun reports whether text is a non-empty run of decimal digits.
func isDigitRun(text string) bool {
	return text != "" && strings.IndexFunc(text, func(character rune) bool { return character < '0' || character > '9' }) < 0
}

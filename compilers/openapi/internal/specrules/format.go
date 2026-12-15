// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import (
	"mime"
	"net/url"
	"slices"
	"strings"
	"unicode"
)

// ValidFormat reports whether text has the syntax format names. The binder reads
// an anchor's name through it, so a declaration is checked and resolved by one
// grammar. The checks refuse what no reading of the grammar admits and nothing
// finer: a URI is judged by the standard library's parser, which takes the
// braces real documents write in a path.
func ValidFormat(format Format, text string) bool {
	switch format {
	case URI:
		return validURI(text) != nil
	case AbsoluteURI:
		parsed := validURI(text)
		return parsed != nil && parsed.Scheme != ""
	case Email:
		return validEmail(text)
	case ComponentName:
		return validComponentName(text)
	case Token, FieldName:
		return validToken(text)
	case AuthScheme:
		return text == "" || validToken(text)
	case RuntimeExpression:
		return validEmbedding(text)
	case VersionNumber:
		return validVersion(text)
	case ServerURL:
		return validServerURL(text)
	case MediaRanges:
		return validMediaRanges(text)
	case MediaTypeKey:
		return validMediaType(text)
	case AnchorName:
		return validAnchorName(text)
	case ResourceURI:
		parsed := validURI(text)
		return parsed != nil && parsed.Fragment == ""
	case SelfURI:
		return validURI(text) != nil && !strings.Contains(text, "#")
	case PlainName:
		return validPlainName(text)
	case PlainNameURI:
		if name, alone := strings.CutPrefix(text, "#"); alone && name != "" && !strings.HasPrefix(name, "/") {
			return validPlainName(name)
		}
		return validURI(text) != nil
	default:
		return true
	}
}

// validVersion reports whether text is major.minor.patch, three runs of decimal
// digits joined by dots.
func validVersion(text string) bool {
	parts := strings.Split(text, ".")
	return len(parts) == 3 && !slices.ContainsFunc(parts, func(part string) bool {
		return part == "" || strings.ContainsFunc(part, func(character rune) bool { return character < '0' || character > '9' })
	})
}

// validServerURL reports whether text writes only what a URL may hold, its
// variables' braces aside, which 3.2's template rule judges: no space, control
// or other character RFC 3986 leaves out, and a percent sign only as an escape
// of two hex digits. A template is no URL until its variables are substituted,
// so nothing finer is judged.
func validServerURL(text string) bool {
	for i := range len(text) {
		switch character := text[i]; {
		case character <= ' ' || character == 0x7f || strings.IndexByte(`"<>\^`+"`"+`|`, character) >= 0:
			return false
		case character == '%' && (i+2 >= len(text) || !isHex(text[i+1]) || !isHex(text[i+2])):
			return false
		}
	}
	return true
}

// isHex reports whether character is a hexadecimal digit.
func isHex(character byte) bool {
	return '0' <= character && character <= '9' || 'a' <= character && character <= 'f' || 'A' <= character && character <= 'F'
}

// validMediaRanges reports whether text is a comma-separated list of media types
// (RFC 9110 §8.3.1) or ranges of them (§12.5.1). An empty element names
// nothing and is read past, as an HTTP list's is, but a list must name one.
func validMediaRanges(text string) bool {
	named := false
	for element := range strings.SplitSeq(text, ",") {
		element = strings.TrimSpace(element)
		if element == "" {
			continue
		}
		if !validMediaType(element) {
			return false
		}
		named = true
	}
	return named
}

// validMediaType reports whether text is a media type or a media type range, its
// parameters included: a type and a subtype, each a token, so a wildcard
// either side passes and no finer reading of a range is made.
func validMediaType(text string) bool {
	mediaType, _, err := mime.ParseMediaType(text)
	return err == nil && strings.Contains(mediaType, "/")
}

// validURI parses text as a URI reference, or returns nil when it holds a space
// or a control character, or the parser refuses it.
func validURI(text string) *url.URL {
	if strings.ContainsFunc(text, func(character rune) bool { return character <= ' ' || unicode.IsControl(character) }) {
		return nil
	}
	parsed, err := url.Parse(text)
	if err != nil {
		return nil
	}
	return parsed
}

// validAnchorName reports whether text is a name a $anchor may declare, by JSON
// Schema 2020-12 section 8.2.2: a letter or '_', then letters, digits, '-',
// '_' and '.'. The binder reads a $ref's plain-name fragment through it.
func validAnchorName(text string) bool {
	for i, character := range text {
		switch {
		case character >= 'a' && character <= 'z', character >= 'A' && character <= 'Z', character == '_':
		case i > 0 && (character >= '0' && character <= '9' || character == '-' || character == '.'):
		default:
			return false
		}
	}
	return text != ""
}

// validPlainName reports whether text is a plain name JSON Schema drafts 6, 7 and
// 2019-09 declare an anchor by (draft-handrews-json-schema-02 §8.2.3): a
// letter, then letters, digits, '-', '_', ':' and '.'. The binder reads a
// declaration in such a draft through it.
func validPlainName(text string) bool {
	for i, character := range text {
		switch {
		case character >= 'a' && character <= 'z', character >= 'A' && character <= 'Z':
		case i > 0 && (character >= '0' && character <= '9' || character == '-' || character == '_' || character == ':' || character == '.'):
		default:
			return false
		}
	}
	return text != ""
}

// validEmail reports whether text is a name, one @, and a domain, with no space.
func validEmail(text string) bool {
	local, domain, ok := strings.Cut(text, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") {
		return false
	}
	return !strings.ContainsFunc(text, func(character rune) bool { return unicode.IsSpace(character) || unicode.IsControl(character) })
}

// validComponentName reports whether text matches ^[a-zA-Z0-9\.\-_]+$.
func validComponentName(text string) bool {
	if text == "" {
		return false
	}
	for _, character := range text {
		switch {
		case character >= 'a' && character <= 'z', character >= 'A' && character <= 'Z', character >= '0' && character <= '9', character == '.', character == '-', character == '_':
		default:
			return false
		}
	}
	return true
}

// validToken reports whether text is one or more tchar (RFC 9110 §5.6.2).
func validToken(text string) bool {
	if text == "" {
		return false
	}
	for _, character := range text {
		switch {
		case character >= 'a' && character <= 'z', character >= 'A' && character <= 'Z', character >= '0' && character <= '9':
		case character < 0x80 && strings.ContainsRune("!#$%&'*+-.^_`|~", character):
		default:
			return false
		}
	}
	return true
}

// validEmbedding reports whether text is a string a callback key may be: text
// whose every braced group is a runtime expression, or, with no brace and a
// leading $, a runtime expression bare. Text with no brace and no leading $
// holds no expression and is a fixed URL.
func validEmbedding(text string) bool {
	if !strings.ContainsAny(text, "{}") {
		return !strings.HasPrefix(text, "$") || validExpression(text)
	}
	rest := text
	for {
		before, after, open := strings.Cut(rest, "{")
		if strings.Contains(before, "}") {
			return false
		}
		if !open {
			return true
		}
		group, tail, closed := strings.Cut(after, "}")
		if !closed || !validExpression(group) {
			return false
		}
		rest = tail
	}
}

// validExpression reports whether text is a runtime expression, by the ABNF each
// specification gives under "Runtime Expressions". A name is any string, so
// "$request.query." holds an empty one.
func validExpression(text string) bool {
	switch text {
	case "$url", "$method", "$statusCode":
		return true
	}
	rest, ok := strings.CutPrefix(text, "$request.")
	if !ok {
		rest, ok = strings.CutPrefix(text, "$response.")
	}
	if !ok {
		return false
	}
	if header, isHeader := strings.CutPrefix(rest, "header."); isHeader {
		return validToken(header)
	}
	if strings.HasPrefix(rest, "query.") || strings.HasPrefix(rest, "path.") {
		return true
	}
	if rest == "body" {
		return true
	}
	pointer, isBody := strings.CutPrefix(rest, "body#")
	return isBody && validPointer(pointer)
}

// validPointer reports whether text is a JSON pointer as RFC 6901 writes it: empty,
// or "/"-led tokens in which "~" is followed by 0 or 1.
func validPointer(text string) bool {
	if text == "" {
		return true
	}
	if !strings.HasPrefix(text, "/") {
		return false
	}
	for i := range len(text) {
		if text[i] == '~' && (i+1 == len(text) || (text[i+1] != '0' && text[i+1] != '1')) {
			return false
		}
	}
	return true
}

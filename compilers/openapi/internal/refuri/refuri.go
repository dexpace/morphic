// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package refuri

import (
	"encoding/json/jsontext"
	"net/url"
	"strings"
)

// Pointer returns the JSON pointer ref's fragment spells, the text between its
// first '#' and the next, trimmed, read as RFC 3986 and RFC 6901 read it:
// percent escapes decoded and nothing else, so '+' names itself, where the
// parser library reads a space. A fragment that does not decode is kept as
// written, as the library keeps one. It returns "" for a ref with no fragment.
func Pointer(ref string) jsontext.Pointer {
	_, rest, _ := strings.Cut(ref, "#")
	fragment, _, _ := strings.Cut(rest, "#")
	fragment = strings.TrimSpace(fragment)
	if decoded, err := url.PathUnescape(fragment); err == nil {
		fragment = decoded
	}
	return jsontext.Pointer(fragment)
}

// HasURIScheme reports whether ref is an absolute URI, which no base moves: one
// with a scheme of more than one letter, as a drive's is a path's.
func HasURIScheme(ref string) bool {
	u, err := url.Parse(ref)
	return err == nil && len(u.Scheme) > 1
}

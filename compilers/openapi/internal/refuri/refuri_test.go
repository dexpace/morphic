// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package refuri_test

import (
	"encoding/json/jsontext"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/references"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/refuri"
)

// readings holds each $ref spelling the tests read, with the pointer it names.
var readings = []struct {
	name    string
	ref     string
	pointer jsontext.Pointer
}{
	{"plus is a plus", "#/a+b", "/a+b"},
	{"escaped plus is a plus", "#/a%2Bb", "/a+b"},
	{"lower-case escape is a plus", "#/a%2bb", "/a+b"},
	{"escaped space is a space", "#/a%20b", "/a b"},
	{"a space stays a space", "#/a b", "/a b"},
	{"decoded once", "#/a%252Bb", "/a%2Bb"},
	{"every plus", "#/a+b+c%20d", "/a+b+c d"},
	{"adjacent pluses", "#/a++b", "/a++b"},
	{"undecodable keeps its plus", "#/a+b%zz", "/a+b%zz"},
	{"trailing space is trimmed", "#/a+b ", "/a+b"},
	{"leading space is trimmed", "# /a+b", "/a+b"},
	{"space before the hash is trimmed", " #/a+b", "/a+b"},
	{"another document", "other.yaml#/x+y", "/x+y"},
	{"plus in the document part", "a+b.yaml#/c", "/c"},
	{"plus in both parts", "a+b.yaml#/c+d", "/c+d"},
	{"no fragment", "other.yaml", ""},
	{"plus and no fragment", "a+b", ""},
	{"bare hash", "#", ""},
	{"anchor", "#a+b", "a+b"},
	{"a second hash ends the fragment", "#/a+b#c+d", "/a+b"},
	{"tilde escapes are kept", "#/~1a+b", "/~1a+b"},
	{"nothing to escape", "#/components/schemas/A", "/components/schemas/A"},
	{"empty", "", ""},
}

func TestPointer_ReadsPlusAsItself(t *testing.T) {
	t.Parallel()
	for _, tc := range readings {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.pointer, refuri.Pointer(tc.ref))
		})
	}
}

// libraryReads is the pointer the parser library reads from ref.
func libraryReads(ref string) jsontext.Pointer {
	return jsontext.Pointer(references.Reference(ref).GetJSONPointer())
}

// requireLibraryReadingButPlus holds Pointer to the parser library's reading of
// ref with each '+' escaped, which the library would read as a space, or of ref
// as written where the library cannot decode its fragment and keeps it raw.
func requireLibraryReadingButPlus(t *testing.T, ref string) {
	t.Helper()
	escaped := strings.ReplaceAll(ref, "+", "%2B")
	if parts := strings.Split(ref, "#"); len(parts) > 1 {
		if _, err := url.QueryUnescape(strings.TrimSpace(parts[1])); err != nil {
			escaped = ref
		}
	}
	require.Equal(t, libraryReads(escaped), refuri.Pointer(ref), "%q", ref)
}

func TestPointer_PartsFromTheLibraryOnPlusAlone(t *testing.T) {
	t.Parallel()
	for _, tc := range readings {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireLibraryReadingButPlus(t, tc.ref)
		})
	}
	assert.NotEqual(t, libraryReads("#/a+b"), refuri.Pointer("#/a+b"), "the library reads '+' as a space")
}

// percentEncoded spells pointer as a fragment with every byte outside a plain
// set percent-encoded, '+', '%', '#' and whitespace included, so a reader that
// decodes escapes and nothing else reads exactly pointer back.
func percentEncoded(pointer jsontext.Pointer) string {
	const plain = "/~$-_.!*'(),;:@&=abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	out := make([]byte, 0, len(pointer))
	for i := range len(pointer) {
		b := pointer[i]
		if strings.IndexByte(plain, b) >= 0 {
			out = append(out, b)
			continue
		}
		out = append(out, fmt.Sprintf("%%%02X", b)...)
	}
	return string(out)
}

// TestPointer_AgreesWithTheLibraryOnAnEncodedFragment pins that Pointer and
// the parser library read a fragment spelling every special byte as an escape back as
// the same pointer: neither is left a '+' to read apart.
func TestPointer_AgreesWithTheLibraryOnAnEncodedFragment(t *testing.T) {
	t.Parallel()
	tests := []jsontext.Pointer{
		"/$defs/a+b",
		"/$defs/50%",
		"/$defs/a#b",
		"/$defs/a b",
		"/$defs/héllo",
	}
	for _, pointer := range tests {
		t.Run(string(pointer), func(t *testing.T) {
			t.Parallel()
			ref := "#" + percentEncoded(pointer)
			assert.Equal(t, pointer, refuri.Pointer(ref))
			assert.Equal(t, pointer, jsontext.Pointer(references.Reference(ref).GetJSONPointer()))
		})
	}
}

// TestPointer_ReadsEveryEncodedByte holds the same property for every byte
// value at the start, the middle and the end of a key. Each reading trims the
// fragment before it decodes it, and a '#' ends it, so those are the places a
// byte left unencoded would be lost.
func TestPointer_ReadsEveryEncodedByte(t *testing.T) {
	t.Parallel()
	for b := range 256 {
		for _, key := range []string{string([]byte{byte(b), 'a'}), string([]byte{'a', byte(b), 'b'}), string([]byte{'a', byte(b)})} {
			pointer := jsontext.Pointer("/$defs/" + key)
			ref := references.Reference("#" + percentEncoded(pointer))
			require.Equal(t, pointer, jsontext.Pointer(ref.GetJSONPointer()), "byte 0x%02x in %q", b, key)
			require.Equal(t, pointer, refuri.Pointer(string(ref)), "byte 0x%02x in %q", b, key)
			require.Empty(t, ref.GetURI(), "byte 0x%02x in %q", b, key)
		}
	}
}

func FuzzPointer(f *testing.F) {
	for _, tc := range readings {
		f.Add(tc.ref)
	}
	f.Fuzz(requireLibraryReadingButPlus)
}

// TestAbsolute_TellsAReferenceNoBaseMoves pins what reads the same under any
// base: a URI with a scheme of two letters or more. A relative path, a fragment
// alone, a drive letter and text that is no URI are moved by the base, or read
// as if they were.
func TestAbsolute_TellsAReferenceNoBaseMoves(t *testing.T) {
	t.Parallel()
	for ref, want := range map[string]bool{
		"https://ex.test/a/n.json":    true,
		"urn:example:n":               true,
		"file:///tmp/n.json#/$defs/a": true,
		"n.json":                      false,
		"../b/n.json":                 false,
		"#/components/schemas/A":      false,
		"/abs/n.json":                 false,
		"c:/n.json":                   false,
		"%zz":                         false,
	} {
		assert.Equal(t, want, refuri.HasURIScheme(ref), ref)
	}
}

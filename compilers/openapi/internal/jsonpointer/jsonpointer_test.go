// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package jsonpointer_test

import (
	"encoding/json/jsontext"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
)

// tokens are the reference tokens every test spells: plain, each escaped
// character alone and beside the other, an escape already spelled, multi-byte
// runes, U+FFFD written as UTF-8, and bytes that are not UTF-8, a truncated
// sequence and an encoded surrogate among them.
var tokens = []string{
	"", "a", "paths", "~", "/", "~/", "/~", "~0", "~1", "a/b~c", "é", "日本", "😀", "�",
	"\xff", "a\xffb", "\xe2\x82", "\xe2\x82a", "\xed\xa0\x80", "~\xff/",
}

// TestAppend_SpellsAsTheLibrary holds Append and AppendEscaped to the library's
// spelling of every token, after an empty pointer and a written one.
func TestAppend_SpellsAsTheLibrary(t *testing.T) {
	t.Parallel()
	for _, base := range []jsontext.Pointer{"", "/components/schemas"} {
		for _, token := range tokens {
			assertSpellsAsTheLibrary(t, base, token)
		}
	}
}

// FuzzAppend_SpellsAsTheLibrary searches for a pointer and a token that
// Append or AppendEscaped spells otherwise than the library.
func FuzzAppend_SpellsAsTheLibrary(f *testing.F) {
	for _, token := range tokens {
		f.Add("/x", token)
	}
	f.Fuzz(func(t *testing.T, base, token string) {
		assertSpellsAsTheLibrary(t, jsontext.Pointer(base), token)
	})
}

// assertSpellsAsTheLibrary compares each function's spelling of token, after
// base, with the library's.
func assertSpellsAsTheLibrary(t *testing.T, base jsontext.Pointer, token string) {
	t.Helper()
	want := base.AppendToken(token)
	escaped := string(jsontext.Pointer("").AppendToken(token))[1:]

	assert.Equal(t, want, jsonpointer.Append(base, token), "Append(%q, %q)", base, token)
	assert.Equal(t, want.AppendToken(token), jsonpointer.Append(base, token, token), "Append(%q, %q, %q)", base, token, token)
	assert.Equal(t, jsontext.Pointer("").AppendToken(string(base)).AppendToken(token),
		jsonpointer.Append("", string(base), token), "Append(\"\", %q, %q)", base, token)
	assert.Equal(t, escaped, string(jsonpointer.AppendEscaped(nil, token)), "AppendEscaped(%q)", token)
}

// TestAppend_ReturnsThePointerForNoToken pins a call appending nothing: the
// pointer itself, the empty one included.
func TestAppend_ReturnsThePointerForNoToken(t *testing.T) {
	t.Parallel()
	assert.Equal(t, jsontext.Pointer(""), jsonpointer.Append(""))
	assert.Equal(t, jsontext.Pointer("/a~1b"), jsonpointer.Append("/a~1b"))
}

// TestAppend_AllocatesOnce counts each function's allocations for every token:
// one for a pointer, of one token or of several, whatever they hold, none for
// no token, and none for an escape into a buffer that holds it. It runs alone,
// as the counts are the process's.
func TestAppend_AllocatesOnce(t *testing.T) {
	buffer := make([]byte, 0, 64)
	var spelled jsontext.Pointer
	for _, token := range tokens {
		appended := testing.AllocsPerRun(10, func() { spelled = jsonpointer.Append("/components/schemas", token) })
		joined := testing.AllocsPerRun(10, func() { spelled = jsonpointer.Append("", "components", token, "x") })
		none := testing.AllocsPerRun(10, func() { spelled = jsonpointer.Append("/components/schemas") })
		escaped := testing.AllocsPerRun(10, func() { buffer = jsonpointer.AppendEscaped(buffer[:0], token) })

		assert.Equal(t, 1.0, appended, "Append of %q", token)
		assert.Equal(t, 1.0, joined, "Append of three tokens, %q among them", token)
		assert.Zero(t, none, "Append of no token")
		assert.Zero(t, escaped, "AppendEscaped(%q)", token)
	}
	assert.NotEmpty(t, spelled)
}

// TestAppend_EscapesPerRFC6901 pins the escaping every ID the compiler derives
// is built on. A segment that escapes wrongly derives an ID for a coordinate the source
// never wrote, and two coordinates that should differ can collapse onto one.
func TestAppend_EscapesPerRFC6901(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		segments []string
		want     jsontext.Pointer
	}{
		{name: "plain", segments: []string{"components", "schemas", "User"}, want: "/components/schemas/User"},
		{name: "slash in segment", segments: []string{"paths", "/users/{id}", "get"}, want: "/paths/~1users~1{id}/get"},
		{name: "tilde in segment", segments: []string{"components", "schemas", "a~b"}, want: "/components/schemas/a~0b"},
		{name: "tilde before slash, so a ~1 in the source survives", segments: []string{"x", "~/"}, want: "/x/~0~1"},
		{name: "no segments is the whole document", segments: nil, want: ""},
		{name: "an empty segment is still a segment", segments: []string{""}, want: "/"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, jsonpointer.Append("", tc.segments...))
		})
	}
}

// TestAppend_TokensRoundTripAndValidate pins that a pointer Append builds reads back
// token for token through jsontext.Pointer, which is how every component name is
// recovered, and is a valid RFC 6901 pointer. A name holding a slash or a tilde
// that did not come back would be read as a different name.
func TestAppend_TokensRoundTripAndValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		tokens []string
	}{
		{name: "plain", tokens: []string{"User"}},
		{name: "tilde", tokens: []string{"a~b"}},
		{name: "slash", tokens: []string{"a/b"}},
		{name: "a name spelled like the escape of a slash", tokens: []string{"~1"}},
		{name: "a name spelled like the escape of a tilde", tokens: []string{"~0"}},
		{name: "tilde zero one", tokens: []string{"~01"}},
		{name: "empty token", tokens: []string{""}},
		{name: "tilde then slash", tokens: []string{"a~b/c"}},
		{name: "non-ASCII", tokens: []string{"é"}},
		{name: "multiple tokens including an empty one", tokens: []string{"a", "", "b~c"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pointer := jsonpointer.Append("", tc.tokens...)
			assert.Equal(t, tc.tokens, slices.Collect(pointer.Tokens()),
				"escaping %q produced %q, which does not come back", tc.tokens, pointer)
			assert.True(t, pointer.IsValid(), "%q is not a valid RFC 6901 pointer", pointer)
		})
	}
}

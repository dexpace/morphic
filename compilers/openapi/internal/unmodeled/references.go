// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package unmodeled

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/refuri"
	"github.com/dexpace/morphic/ir"
)

// referenceKeywords are the keywords whose value a schema resolves against its
// base URI, 2019-09's $recursiveRef among them whatever the dialect, as asking
// more often errs safely.
var referenceKeywords = []string{"$ref", "$dynamicRef", "$recursiveRef"}

// KeptReferenceKey reports whether key keeps verbatim a reference naming no
// schema, as a lowering keeps one it reads no target through: under the key
// of the keyword it is written with, openapi:$ref, openapi:$dynamicRef or
// openapi:$recursiveRef, or, where several are kept, under that key and its
// rank, as openapi:$ref/1. Such an entry admits every kind and narrows
// nothing.
func KeptReferenceKey(key string) bool {
	rest, ours := strings.CutPrefix(key, entryPrefix)
	keyword, suffix, ranked := strings.Cut(rest, "/")
	return ours && slices.Contains(referenceKeywords, keyword) && (!ranked || jsonpointer.IsArrayIndex(suffix))
}

// WritesReference reports whether raw, a schema or keyword value rendered as
// JSON, names a member referenceKeywords lists at any depth whose value is no
// absolute URI (refuri.HasURIScheme), so that what it says turns on the base it
// is read against. Text with none says the same under every base. A member
// written as data, under `default` or `examples`, counts, as does a value that
// is no string and text that does not decode: each errs towards comparing the
// bases. Every token read consumes input, so the walk is bounded by raw's length.
func WritesReference(raw ir.RawValue) bool {
	decoder := jsontext.NewDecoder(bytes.NewReader(raw))
	for {
		token, err := decoder.ReadToken()
		if err != nil {
			return !errors.Is(err, io.EOF)
		}
		// In an object a name is each odd token, its value each even one.
		kind, index := decoder.StackIndex(decoder.StackDepth())
		if token.Kind() != '"' || kind != '{' || index%2 != 1 || !slices.Contains(referenceKeywords, token.String()) {
			continue
		}
		value, err := decoder.ReadToken()
		if err != nil || !refuri.HasURIScheme(value.String()) {
			return true
		}
	}
}

// ReferenceSites returns where raw writes each member referenceKeywords lists
// whose value is no absolute URI (WritesReference): the pointer, from raw's
// root, of the object writing it, in the order written. It is false where raw
// does not decode or such a value is no string, which no site names. Every
// token read consumes input, so the walk is bounded by raw's length.
func ReferenceSites(raw ir.RawValue) ([]jsontext.Pointer, bool) {
	decoder := jsontext.NewDecoder(bytes.NewReader(raw))
	var sites []jsontext.Pointer
	for {
		token, err := decoder.ReadToken()
		if err != nil {
			return sites, errors.Is(err, io.EOF)
		}
		kind, index := decoder.StackIndex(decoder.StackDepth())
		if token.Kind() != '"' || kind != '{' || index%2 != 1 || !slices.Contains(referenceKeywords, token.String()) {
			continue
		}
		at := decoder.StackPointer().Parent()
		value, err := decoder.ReadToken()
		if err != nil || value.Kind() != '"' {
			return nil, false
		}
		if !refuri.HasURIScheme(value.String()) {
			sites = append(sites, at)
		}
	}
}

// ReferenceAlone reports whether raw is an object writing one member, a
// reference keyword referenceKeywords lists whose value is a string: what it
// says is what that reference names, however a dialect reads other keywords.
func ReferenceAlone(raw ir.RawValue) bool {
	var members map[string]jsontext.Value
	if json.Unmarshal(raw, &members) != nil || len(members) != 1 {
		return false
	}
	alone := false
	for keyword, value := range members {
		alone = slices.Contains(referenceKeywords, keyword) && value.Kind() == '"'
	}
	return alone
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/fragment"
	"github.com/dexpace/morphic/ir"
)

// referenceKeywords are the keywords whose value a schema resolves against its
// base URI, 2019-09's $recursiveRef among them whatever the dialect, as asking
// more often errs safely.
var referenceKeywords = []string{"$ref", "$dynamicRef", "$recursiveRef"}

// WritesReference reports whether raw, a schema or keyword value rendered as
// JSON, names a member referenceKeywords lists at any depth whose value is no
// absolute URI (fragment.Absolute), so that what it says turns on the base it
// is read against. Text with none says the same under every base. A member
// written as data, under `default` or `examples`, counts, as does a value that
// is no string and text that does not decode: each errs towards comparing the
// bases. Every token read consumes input, so the walk is bounded by raw's length.
func WritesReference(raw ir.RawValue) bool {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.ReadToken()
		if err != nil {
			return !errors.Is(err, io.EOF)
		}
		// In an object a name is each odd token, its value each even one.
		kind, n := dec.StackIndex(dec.StackDepth())
		if tok.Kind() != '"' || kind != '{' || n%2 != 1 || !slices.Contains(referenceKeywords, tok.String()) {
			continue
		}
		value, err := dec.ReadToken()
		if err != nil || !fragment.Absolute(value.String()) {
			return true
		}
	}
}

// ReferenceSites returns where raw writes each member referenceKeywords lists
// whose value is no absolute URI (WritesReference): the pointer, from raw's
// root, of the object writing it, in the order written. It is false where raw
// does not decode or such a value is no string, which no site stands for.
// Every token read consumes input, so the walk is bounded by raw's length.
func ReferenceSites(raw ir.RawValue) ([]jsontext.Pointer, bool) {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	var sites []jsontext.Pointer
	for {
		tok, err := dec.ReadToken()
		if err != nil {
			return sites, errors.Is(err, io.EOF)
		}
		kind, n := dec.StackIndex(dec.StackDepth())
		if tok.Kind() != '"' || kind != '{' || n%2 != 1 || !slices.Contains(referenceKeywords, tok.String()) {
			continue
		}
		at := dec.StackPointer().Parent()
		value, err := dec.ReadToken()
		if err != nil || value.Kind() != '"' {
			return nil, false
		}
		if !fragment.Absolute(value.String()) {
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

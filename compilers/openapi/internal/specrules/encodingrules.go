// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import (
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
)

// EncodingRules is the Encoding Object's rows at one minor, as SchemaRules is
// the Schema Object's: what a part takes where its Encoding Object leaves a
// field unwritten, asked of the table rather than of the version. The zero
// EncodingRules, a version the table does not cover, states no default.
type EncodingRules struct{ rows *encodingRows }

// encodingRows is the defaults the Encoding Object's fields take at one minor,
// by field and case, the fields the table limits to some media types, and the
// media types each takes effect under there. It is built once and never
// written.
type encodingRows struct {
	defaults map[defaultKey]string
	limited  map[string]bool
	within   map[withinKey]bool
}

// defaultKey keys a field's default in one case.
type defaultKey struct {
	field       string
	defaultCase DefaultCase
}

// withinKey keys a field taking effect under one media type.
type withinKey struct{ field, mediaType string }

// EncodingRules returns the Encoding Object's rows at the minor version names,
// and the zero EncodingRules for a version the table does not cover or a Spec
// holding no Encoding Object.
func (s Spec) EncodingRules(version string) EncodingRules {
	minor, ok := ParseMinor(version)
	if !ok {
		return EncodingRules{}
	}
	obj, ok := s.object(Encoding)
	if !ok {
		return EncodingRules{}
	}
	rows := &encodingRows{defaults: map[defaultKey]string{}, limited: map[string]bool{}, within: map[withinKey]bool{}}
	for _, row := range obj.Defaults {
		if row.Span.Holds(minor) {
			rows.defaults[defaultKey{field: row.Field, defaultCase: row.Case}] = row.Value
		}
	}
	for _, specField := range obj.Fields {
		for _, within := range specField.Within {
			rows.limited[specField.Name] = true
			if within.Span.Holds(minor) {
				rows.within[withinKey{field: specField.Name, mediaType: within.MediaType}] = true
			}
		}
	}
	return EncodingRules{rows: rows}
}

// ContentType returns the contentType a value of case defaultCase takes where
// its Encoding Object writes none, and false where the minor gives that case no
// default.
func (r EncodingRules) ContentType(defaultCase DefaultCase) (string, bool) {
	if r.rows == nil {
		return "", false
	}
	defaultRow, ok := r.rows.defaults[defaultKey{field: "contentType", defaultCase: defaultCase}]
	return defaultRow, ok
}

// TakesEffect reports whether the Encoding Object's fieldName takes effect
// under mediaType, which names no parameters and is in lower case: under every
// media type where the table limits it to none, else under those it names at
// the minor, by name or by its type's range. The zero EncodingRules answers
// false.
func (r EncodingRules) TakesEffect(fieldName, mediaType string) bool {
	if r.rows == nil {
		return false
	}
	mediaPrefix, _, _ := strings.Cut(mediaType, "/")
	return !r.rows.limited[fieldName] || r.rows.within[withinKey{field: fieldName, mediaType: mediaType}] ||
		r.rows.within[withinKey{field: fieldName, mediaType: mediaPrefix + "/*"}]
}

// Ignores reports whether the table says the Encoding Object's fieldName has
// no effect under mediaType at the minor, as TakesEffect reads it. The zero
// EncodingRules, which states nothing, answers false.
func (r EncodingRules) Ignores(fieldName, mediaType string) bool {
	return r.rows != nil && !r.TakesEffect(fieldName, mediaType)
}

// NoEffect is the code of a finding that a field is written where the
// specification gives it no effect, which a lowering reading that off the
// table (EncodingRules.Ignores) reports as the check reports its own.
const NoEffect = diag.Validation + "/" + classNoEffect

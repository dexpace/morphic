// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import "strings"

// KeywordScope says where a keyword constrains the instance a conjunction
// describes: wherever it is written, beside its group's anchors alone, in its
// own schema object alone, or as a conjunct itself.
type KeywordScope uint8

// The scopes a keyword takes (docs/compilers/openapi.md#allof-inline-residue).
const (
	// KeywordScopeAnyConjunct is a keyword constraining the same instance
	// wherever it is written, so a conjunct's writing of it is the
	// conjunction's.
	KeywordScopeAnyConjunct KeywordScope = iota + 1
	// KeywordScopeWithGroup is a keyword its group's anchors in its own object
	// qualify, which moves only with them.
	KeywordScopeWithGroup
	// KeywordScopeOwnObject is a keyword scoped to the schema object writing
	// it, as an identifier, a comment, an unevaluated keyword and a key no
	// dialect defines are.
	KeywordScopeOwnObject
	// KeywordScopeConjunct is a reference or an applicator: a conjunct of the
	// conjunction itself, not a keyword to fold.
	KeywordScopeConjunct
)

// KeywordScopeOf returns name's scope in a conjunction read with the rows:
// an extension's is any conjunct, and a key the rows neither define nor define
// later is its own object's, as unknown keys are kept where written. A keyword
// the rows define later takes the scope the dialect defining it reads it in.
func (r SchemaRules) KeywordScopeOf(name string) KeywordScope {
	switch {
	case strings.HasPrefix(name, "x-"):
		return KeywordScopeAnyConjunct
	case !r.reads(name):
		return KeywordScopeOwnObject
	case len(r.GroupAnchorKeywords(name)) > 0:
		return KeywordScopeWithGroup
	}
	switch ParamKeyOf(name) {
	case SlotReference, SlotConjunction, SlotChoice:
		return KeywordScopeConjunct
	case SlotResource:
		return KeywordScopeOwnObject
	}
	switch name {
	case "$comment", "unevaluatedProperties", "unevaluatedItems":
		return KeywordScopeOwnObject
	default:
		return KeywordScopeAnyConjunct
	}
}

// GroupAnchorKeywords returns the anchors name moves with where the rows
// read it as qualified by them in its own object, nil for a keyword of any
// other scope: 2020-12's `items` moves with `prefixItems`, a draft's
// `additionalItems` with an array `items`, and a boolean exclusive bound, as
// 3.0 and draft 4 spell it, with the bound it qualifies.
func (r SchemaRules) GroupAnchorKeywords(name string) []string {
	if !r.reads(name) {
		return nil
	}
	switch name {
	case "additionalProperties":
		return []string{"properties", "patternProperties"}
	case "items":
		if r.Defines("prefixItems") {
			return []string{"prefixItems"}
		}
	case "additionalItems":
		return []string{"items"}
	case "minContains", "maxContains":
		return []string{"contains"}
	case "then", "else":
		return []string{"if"}
	case "contentSchema":
		return []string{"contentMediaType"}
	case "nullable":
		return []string{"type"}
	case "exclusiveMaximum":
		if r.Takes(name, Boolean) {
			return []string{"maximum"}
		}
	case "exclusiveMinimum":
		if r.Takes(name, Boolean) {
			return []string{"minimum"}
		}
	}
	return nil
}

// reads reports whether the rows define name or define it later.
func (r SchemaRules) reads(name string) bool {
	return r.Defines(name) || r.Later(name)
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import "strings"

// KeywordReach says where a keyword constrains the instance a conjunction
// describes: wherever it is written, beside its group's anchors alone, in its
// own schema object alone, or as a conjunct itself.
type KeywordReach uint8

// The reaches a keyword takes (docs/compilers/openapi.md#allof-inline-residue).
const (
	// KeywordReachAnyConjunct is a keyword constraining the same instance
	// wherever it is written, so a conjunct's writing of it is the
	// conjunction's.
	KeywordReachAnyConjunct KeywordReach = iota + 1
	// KeywordReachWithGroup is a keyword its group's anchors in its own object
	// qualify, which moves only with them.
	KeywordReachWithGroup
	// KeywordReachOwnObject is a keyword scoped to the schema object writing
	// it, as an identifier, a comment, an unevaluated keyword and a key no
	// dialect defines are.
	KeywordReachOwnObject
	// KeywordReachConjunct is a reference or an applicator: a conjunct of the
	// conjunction itself, not a keyword to fold.
	KeywordReachConjunct
)

// KeywordReachOf returns where keyword reaches in a conjunction read with the
// rows: an extension reaches any conjunct, and a key the rows neither define
// nor define later is its own object's, as unknown keys are kept where
// written. A keyword the rows define later reaches as the dialect defining it
// reads it.
func (r SchemaRules) KeywordReachOf(keyword string) KeywordReach {
	switch {
	case strings.HasPrefix(keyword, "x-"):
		return KeywordReachAnyConjunct
	case !r.reads(keyword):
		return KeywordReachOwnObject
	case len(r.GroupAnchorKeywords(keyword)) > 0:
		return KeywordReachWithGroup
	}
	switch SlotOf(keyword) {
	case SlotReference, SlotConjunction, SlotChoice:
		return KeywordReachConjunct
	case SlotResource:
		return KeywordReachOwnObject
	}
	switch keyword {
	case "$comment", "unevaluatedProperties", "unevaluatedItems":
		return KeywordReachOwnObject
	default:
		return KeywordReachAnyConjunct
	}
}

// GroupAnchorKeywords returns the anchors keyword moves with where the rows
// read it as qualified by them in its own object, nil for a keyword of any
// other reach: 2020-12's `items` moves with `prefixItems`, a draft's
// `additionalItems` with an array `items`, and a boolean exclusive bound, as
// 3.0 and draft 4 spell it, with the bound it qualifies.
func (r SchemaRules) GroupAnchorKeywords(keyword string) []string {
	if !r.reads(keyword) {
		return nil
	}
	switch keyword {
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
		if r.Takes(keyword, Boolean) {
			return []string{"maximum"}
		}
	case "exclusiveMinimum":
		if r.Takes(keyword, Boolean) {
			return []string{"minimum"}
		}
	}
	return nil
}

// reads reports whether the rows define keyword or define it later.
func (r SchemaRules) reads(keyword string) bool {
	return r.Defines(keyword) || r.Later(keyword)
}

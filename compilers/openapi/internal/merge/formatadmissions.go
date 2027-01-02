// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/v2"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// NewFoldValueChecker returns the value admission reader a fold asks
// whether a type admits a value, over the types lookup finds and their alias
// chains, index, sharing patterns for regex compilation and reading what ir
// cannot as OpenAPI reads it. A run builds one and sets it on each Merger.
func NewFoldValueChecker(lookup ir.TypeLookup, index *ir.AliasChainIndex, patterns *ir.PatternCache) *ir.ValueChecker {
	return ir.NewValueChecker(lookup, index, sourceFormatAdmissions{}, patterns)
}

// withFoldReader returns g with a value admission reader of one fold's own
// (ir.ValueChecker.WithoutModelCache): a settlement places a model's members
// between two folds, so no reading outlives the fold that took it. It panics
// when ValueChecker is nil, which no production path passes.
func (g *Merger) withFoldReader() *Merger {
	if g.ValueChecker == nil {
		panic("merge: Merger.ValueChecker must not be nil")
	}
	fold := *g
	fold.ValueChecker = g.ValueChecker.WithoutModelCache()
	return &fold
}

// sourceFormatAdmissions judges a value against what the IR keeps of the
// OpenAPI source but does not read (ir.FormatChecker): a
// format the compiler holds the grammar of and no kind holds, and a keyword
// kept verbatim with no IR home.
type sourceFormatAdmissions struct{}

// CheckEncoding judges value against encoding where it names a format
// whose grammar the compiler holds (heldFormat), and answers unknown for any
// other.
func (sourceFormatAdmissions) CheckEncoding(encoding *ir.Encoding, value ir.Value) ir.MatchResult {
	format, held := heldFormat(encoding)
	if !held {
		return ir.MatchUnknown
	}
	admits, _ := admitsFormat(format, value)
	return ir.MatchResultFromBool(admits)
}

// CheckUnmodeled judges value against the keyword entry keeps, by the
// keyword its key names: a value of no kind the keyword applies to is
// admitted, a length and a numeric bound are read, a keyword asserting nothing
// of a value admits it, and any other answers unknown, as does a value of no
// JSON kind.
func (sourceFormatAdmissions) CheckUnmodeled(key string, entry ir.UnmodeledEntry, value ir.Value) ir.MatchResult {
	keyword, _ := annotation.EntryKeyword(key)
	kinds, isInstance := typeformat.KindsOfValue(value)
	switch {
	case !isInstance:
		return ir.MatchUnknown
	case typeformat.InstanceKindsKeywordAppliesTo(keyword, entry.Value)&kinds == 0:
		return ir.MatchValid
	}
	switch keyword {
	case "minLength", "maxLength":
		return lengthAdmission(keyword, entry.Value, value)
	case "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf":
		return numberAdmission(keyword, entry.Value, value)
	case "default", "example", "examples", "contentMediaType", "contentEncoding", "contentSchema":
		return ir.MatchValid
	default:
		if fieldNoteKeyword(keyword) {
			return ir.MatchValid
		}
		return ir.MatchUnknown
	}
}

// fieldNoteKeyword reports whether keyword says something of a field rather
// than of its values: a note, a use-bound keyword or an extension.
func fieldNoteKeyword(keyword string) bool {
	switch keyword {
	case "$comment", "title", "description", "readOnly", "writeOnly", "deprecated", "externalDocs", "xml":
		return true
	default:
		return strings.HasPrefix(keyword, "x-")
	}
}

// withoutShapeEntries returns given, what the declaration written at declared,
// one the field drops, keeps on its property, less each entry the declaration
// writes itself that describes the type passed over, which goes with it as
// its constraints do (docs/compilers/openapi.md#allof-redeclared-property). An
// entry saying something of the field (fieldNoteKeyword) stays. It writes to
// no map it was given.
func withoutShapeEntries(declared ir.Provenance, given ir.Unmodeled) ir.Unmodeled {
	var out ir.Unmodeled
	for key, entry := range given {
		keyword, ok := strings.CutPrefix(key, annotation.EntryKey("", ""))
		shape := ok && !strings.Contains(keyword, "/") && !fieldNoteKeyword(keyword) && writtenAtOrUnder(entry.Provenance, declared)
		if shape {
			continue
		}
		if out == nil {
			out = ir.Unmodeled{}
		}
		out[key] = entry
	}
	return out
}

// writtenAtOrUnder reports whether at is declared or a place within it, in its
// document.
func writtenAtOrUnder(at, declared ir.Provenance) bool {
	return at.Source == declared.Source && declared.Pointer.Contains(at.Pointer)
}

// lengthAdmission judges value, a string, against a kept length via
// ir.CheckConstraints; a count that is no whole number at least zero answers
// unknown.
func lengthAdmission(keyword string, written ir.RawValue, value ir.Value) ir.MatchResult {
	var count int64
	if err := json.Unmarshal(written, &count); err != nil || count < 0 {
		return ir.MatchUnknown
	}
	var constraints ir.Constraints
	if keyword == "minLength" {
		constraints.MinLength = &count
	} else {
		constraints.MaxLength = &count
	}
	return ir.CheckConstraints(&constraints, value)
}

// numberAdmission judges value, a JSON number, against a kept numeric bound or
// step via ir.CheckConstraints; non-finite values and bounds that read as no
// decimal answer unknown.
func numberAdmission(keyword string, written ir.RawValue, value ir.Value) ir.MatchResult {
	// Non-finite values have no JSON number form, so raw numeric keywords kept
	// verbatim leave them unjudged rather than reading IEEE ordering into source
	// keywords.
	if value.Kind != ir.ValueNumber {
		return ir.MatchUnknown
	}
	raw := strings.TrimSpace(string(written))
	if _, err := ir.ParseDecimal(raw); err != nil {
		return ir.MatchUnknown
	}
	bound := ir.DecimalLiteral(raw)
	var constraints ir.Constraints
	switch keyword {
	case "minimum":
		constraints.Min = &bound
	case "maximum":
		constraints.Max = &bound
	case "exclusiveMinimum":
		constraints.ExclusiveMin = &bound
	case "exclusiveMaximum":
		constraints.ExclusiveMax = &bound
	default:
		constraints.MultipleOf = &bound
	}
	return ir.CheckConstraints(&constraints, value)
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/v2"
	"strings"
	"unicode/utf8"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// NewFoldValueAdmissionReader returns the value admission reader a fold asks
// whether a type admits a value, over the types node finds and their alias
// chains, index, reading what ir cannot as OpenAPI reads it. A run builds one
// and sets it on each Merger.
func NewFoldValueAdmissionReader(node func(ir.TypeID) (ir.TypeDef, bool), index *ir.AliasChainIndex) *ir.ValueAdmissionReader {
	return ir.NewValueAdmissionReader(node, index, sourceFormatAdmissions{}, nil)
}

// withFoldReader returns g with a value admission reader of one fold's own
// (ir.ValueAdmissionReader.Fresh): a settlement places a model's members
// between two folds, so no reading outlives the fold that took it.
func (g *Merger) withFoldReader() *Merger {
	if g.ValueAdmissionReader == nil {
		return g
	}
	fold := *g
	fold.ValueAdmissionReader = g.ValueAdmissionReader.Fresh()
	return &fold
}

// sourceFormatAdmissions judges a value against what the IR keeps of the
// OpenAPI source but does not read (ir.SourceFormatAdmissions): a
// format the compiler holds the grammar of and no kind holds, and a keyword
// kept verbatim with no IR home.
type sourceFormatAdmissions struct{}

// AdmitsUnderEncoding judges value against encoding where it names a format
// whose grammar the compiler holds (heldFormat), and answers unknown for any
// other.
func (sourceFormatAdmissions) AdmitsUnderEncoding(encoding *ir.Encoding, value ir.Value) ir.Admission {
	format, held := heldFormat(encoding)
	if !held {
		return ir.AdmitsUnknown
	}
	admits, _ := admitsFormat(format, value)
	return ir.AdmissionOf(admits)
}

// AdmitsUnderUnmodeledEntry judges value against the keyword entry keeps, by the
// keyword its key names: a value of no kind the keyword applies to is
// admitted, a length and a numeric bound are read, a keyword asserting nothing
// of a value admits it, and any other answers unknown, as does a value of no
// JSON kind.
func (sourceFormatAdmissions) AdmitsUnderUnmodeledEntry(key string, entry ir.UnmodeledEntry, value ir.Value) ir.Admission {
	keyword := keptEntryKeyword(key)
	kinds, isInstance := typeformat.KindsOfValue(value)
	switch {
	case !isInstance:
		return ir.AdmitsUnknown
	case typeformat.InstanceKindsKeywordAppliesTo(keyword, entry.Value)&kinds == 0:
		return ir.AdmitsYes
	}
	switch keyword {
	case "minLength", "maxLength":
		return lengthAdmission(keyword, entry.Value, value)
	case "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf":
		return numberAdmission(keyword, entry.Value, value)
	case "default", "example", "examples", "contentMediaType", "contentEncoding", "contentSchema":
		return ir.AdmitsYes
	default:
		if fieldNoteKeyword(keyword) {
			return ir.AdmitsYes
		}
		return ir.AdmitsUnknown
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

// keptEntryKeyword is the keyword an Unmodeled key of the OpenAPI compiler
// names: what follows its prefix, up to the first path separator.
func keptEntryKeyword(key string) string {
	keyword, ok := strings.CutPrefix(key, annotation.EntryKey("", ""))
	if !ok {
		return ""
	}
	keyword, _, _ = strings.Cut(keyword, "/")
	return keyword
}

// lengthAdmission judges value, a string, against a kept length, keyword
// holding the count written: by its code points, and a count that is no whole
// number unknown.
func lengthAdmission(keyword string, written ir.RawValue, value ir.Value) ir.Admission {
	var count int64
	if err := json.Unmarshal(written, &count); err != nil || count < 0 {
		return ir.AdmitsUnknown
	}
	length := int64(utf8.RuneCountInString(value.String))
	if keyword == "minLength" {
		return ir.AdmissionOf(length >= count)
	}
	return ir.AdmissionOf(length <= count)
}

// numberAdmission judges value, a number, against a kept numeric bound or
// step, and a bound or a value that reads as no number answers unknown.
func numberAdmission(keyword string, written ir.RawValue, value ir.Value) ir.Admission {
	bound, err := ir.ParseDecimal(strings.TrimSpace(string(written)))
	if err != nil {
		return ir.AdmitsUnknown
	}
	number, err := value.Number.Decimal()
	if err != nil {
		return ir.AdmitsUnknown
	}
	order := number.Cmp(bound)
	switch keyword {
	case "minimum":
		return ir.AdmissionOf(order >= 0)
	case "maximum":
		return ir.AdmissionOf(order <= 0)
	case "exclusiveMinimum":
		return ir.AdmissionOf(order > 0)
	case "exclusiveMaximum":
		return ir.AdmissionOf(order < 0)
	default:
		return ir.MultipleOfAdmits(bound, number)
	}
}

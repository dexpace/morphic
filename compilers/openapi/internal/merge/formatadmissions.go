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
// whether a type admits a value: one over the types node finds and their alias
// chains, index, reading what ir cannot as OpenAPI, the source format, reads it
// (sourceFormatAdmissions). A run builds one and sets it on each Merger, and
// each fold reads through a Fresh one of its own (withFoldReader).
func NewFoldValueAdmissionReader(node func(ir.TypeID) (ir.TypeDef, bool), index *ir.AliasChainIndex) *ir.ValueAdmissionReader {
	return ir.NewValueAdmissionReader(node, index, sourceFormatAdmissions{})
}

// withFoldReader returns g with a value admission reader of one fold's own
// (ir.ValueAdmissionReader.Fresh), which the values the fold judges share: a
// settlement places a model's members between two folds, so no reading
// outlives the fold that took it.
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
	return admissionOf(admits)
}

// AdmitsUnderUnmodeledEntry judges value against the keyword entry keeps, by the
// keyword its key names (keptEntryKeyword): a value of no kind the keyword
// applies to (typeformat.InstanceKindsKeywordAppliesTo) is admitted, a length
// bounds a string's code points and a numeric bound a number; a pattern or a
// format answers unknown, as the compiler reads neither here; a note, a
// use-bound keyword, a kept default and the content vocabulary assert nothing
// of a value; any other answers unknown, as does a value of no JSON kind.
func (sourceFormatAdmissions) AdmitsUnderUnmodeledEntry(key string, entry ir.UnmodeledEntry, value ir.Value) ir.Admission {
	keyword := keptEntryKeyword(key)
	kinds, isInstance := valueInstanceKinds(value)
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

// withoutShapeEntries returns given, what the declaration written at
// declared, one the field drops, keeps on its property, less each entry
// describing the type that lost, which goes with it as its default,
// constraints and examples do (docs/compilers/openapi.md#allof-redeclared-property):
// a keyword the declaration writes itself, kept under its own key for want of
// a home on its type, but one saying something of the field
// (fieldNoteKeyword), which folds as its docs do. What a fold kept of other
// declarations stays. It writes to no map it was given.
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
	return at.Source == declared.Source &&
		(at.Pointer == declared.Pointer || strings.HasPrefix(string(at.Pointer), string(declared.Pointer)+"/"))
}

// valueInstanceKinds returns the JSON instance kind value is, a number with
// no fraction an integer, and false for a value no JSON instance spells, a
// symbol, bytes, a reference or a constructor.
func valueInstanceKinds(value ir.Value) (typeformat.JSONInstanceKinds, bool) {
	switch value.Kind {
	case ir.ValueNull:
		return typeformat.InstanceNull, true
	case ir.ValueBool:
		return typeformat.InstanceBool, true
	case ir.ValueString:
		return typeformat.InstanceText, true
	case ir.ValueNumber:
		if number, err := value.Number.Decimal(); err == nil && number.IsInt() {
			return typeformat.InstanceInteger, true
		}
		return typeformat.InstanceNumber, true
	case ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN:
		return typeformat.InstanceNumber, true
	case ir.ValueList:
		return typeformat.InstanceArray, true
	case ir.ValueObject:
		return typeformat.InstanceObject, true
	case ir.ValueBytes, ir.ValueSymbol, ir.ValueRefKind, ir.ValueConstructor:
		return 0, false
	default:
		return 0, false
	}
}

// keptEntryKeyword is the keyword an Unmodeled key of the OpenAPI compiler
// names: what follows its prefix, up to the first path separator, so a key
// scoped below its carrier names its first segment, which no keyword above
// reads.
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
		return admissionOf(length >= count)
	}
	return admissionOf(length <= count)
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
		return admissionOf(order >= 0)
	case "maximum":
		return admissionOf(order <= 0)
	case "exclusiveMinimum":
		return admissionOf(order > 0)
	case "exclusiveMaximum":
		return admissionOf(order < 0)
	default:
		return ir.MultipleOfAdmits(bound, number)
	}
}

// admissionOf is a judged answer: yes where admits, no otherwise.
func admissionOf(admits bool) ir.Admission {
	if admits {
		return ir.AdmitsYes
	}
	return ir.AdmitsNo
}

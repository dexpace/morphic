// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/v2"
	"strings"
	"unicode/utf8"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/ir"
)

// NewFoldValueAdmissionReader returns the value admission reader a fold asks
// whether a type admits a value: one over the types node finds and their alias
// chains, index, reading what ir cannot through the OpenAPI vocabulary
// (sourceVocabularyAdmission). A run builds one and sets it on each Merger.
func NewFoldValueAdmissionReader(node func(ir.TypeID) (ir.TypeDef, bool), index *ir.AliasChainIndex) *ir.ValueAdmissionReader {
	return ir.NewValueAdmissionReader(node, index, sourceVocabularyAdmission{})
}

// sourceVocabularyAdmission judges a value against what the IR keeps of the
// OpenAPI source but does not read (ir.SourceVocabularyAdmissionReader): a
// format the compiler holds the grammar of and no kind holds, and a keyword
// kept verbatim with no IR home.
type sourceVocabularyAdmission struct{}

// AdmitsUnderEncoding judges value against encoding where it names a format
// whose grammar the compiler holds (heldFormat), and answers unknown for any
// other.
func (sourceVocabularyAdmission) AdmitsUnderEncoding(encoding *ir.Encoding, value ir.Value) ir.Admission {
	format, held := heldFormat(encoding)
	if !held {
		return ir.AdmitsUnknown
	}
	admits, _ := admitsFormat(format, value)
	return admissionOf(admits)
}

// AdmitsUnderKeptEntry judges value against the keyword entry keeps, by the
// keyword its key names (keptEntryKeyword): a length bounds a string's code
// points and a numeric bound a number, each admitting a value of another kind;
// a pattern or a format answers unknown, as the compiler reads neither here;
// a note, a use-bound keyword, a kept default and the content vocabulary
// assert nothing of a value; any other answers unknown.
func (sourceVocabularyAdmission) AdmitsUnderKeptEntry(key string, entry ir.UnmodeledEntry, value ir.Value) ir.Admission {
	switch keyword := keptEntryKeyword(key); keyword {
	case "minLength", "maxLength":
		return lengthAdmission(keyword, entry.Value, value)
	case "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf":
		return numberAdmission(keyword, entry.Value, value)
	case "$comment", "title", "description", "readOnly", "writeOnly", "default", "example", "examples",
		"deprecated", "externalDocs", "xml", "contentMediaType", "contentEncoding", "contentSchema":
		return ir.AdmitsYes
	default:
		if strings.HasPrefix(keyword, "x-") {
			return ir.AdmitsYes
		}
		return ir.AdmitsUnknown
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

// lengthAdmission judges value against a kept length, keyword holding the
// count written: a string by its code points, any other value admitted, and a
// count that is no whole number unknown.
func lengthAdmission(keyword string, written ir.RawValue, value ir.Value) ir.Admission {
	if value.Kind != ir.ValueString {
		return ir.AdmitsYes
	}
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

// numberAdmission judges value against a kept numeric bound or step: a number
// by the bound, any other value admitted, and a bound that reads as no number
// unknown.
func numberAdmission(keyword string, written ir.RawValue, value ir.Value) ir.Admission {
	if value.Kind != ir.ValueNumber {
		return ir.AdmitsYes
	}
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
		return ir.IsMultipleOf(number, bound)
	}
}

// admissionOf is a judged answer: yes where admits, no otherwise.
func admissionOf(admits bool) ir.Admission {
	if admits {
		return ir.AdmitsYes
	}
	return ir.AdmitsNo
}

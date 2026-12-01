// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// verdict is one judgment a [ValueAdmissionReader] makes: its answer; for a
// yes whether it rests on a fact no reader read, a kept entry or an encoding
// with no source format to ask, which a oneOf counts as unknown; and for a
// no whether it rests only on members a model closed after composition does
// not evaluate, which an anyOf's other variants may (unevaluatedOnly).
type verdict struct {
	admission       Admission
	unread          bool
	unevaluatedOnly bool
}

// admitted, refused and undecided are the three answers, a yes resting on no
// unread fact.
func admitted() verdict  { return verdict{admission: AdmitsYes} }
func refused() verdict   { return verdict{admission: AdmitsNo} }
func undecided() verdict { return verdict{admission: AdmitsUnknown} }

// verdictOf is a yes or a no as ok says.
func verdictOf(ok bool) verdict {
	if ok {
		return admitted()
	}
	return refused()
}

// and is both judgments at once: no where either refuses, resting only on
// members left unevaluated where every no does, unknown where either cannot
// say, and otherwise a yes resting on what either rests on.
func (judged verdict) and(other verdict) verdict {
	switch {
	case judged.admission == AdmitsNo || other.admission == AdmitsNo:
		return verdict{admission: AdmitsNo,
			unevaluatedOnly: judged.leftUnevaluatedOrNotNo() && other.leftUnevaluatedOrNotNo()}
	case judged.admission == AdmitsUnknown || other.admission == AdmitsUnknown:
		return undecided()
	default:
		return verdict{admission: AdmitsYes, unread: judged.unread || other.unread}
	}
}

// leftUnevaluatedOrNotNo reports whether judged is no refusal, or one resting
// only on members left unevaluated.
func (judged verdict) leftUnevaluatedOrNotNo() bool {
	return judged.admission != AdmitsNo || judged.unevaluatedOnly
}

// capped is the judgment where a fact the reader cannot read bears on it: a
// yes is unknown, and a no stays a no.
func (judged verdict) capped() verdict {
	if judged.admission == AdmitsYes {
		return undecided()
	}
	return judged
}

// sourceAnswer is an answer a source format gave, as a verdict: a yes or a no
// is a fact read, and no source format leaves a yes resting on what it did not
// read.
func sourceAnswer(answer Admission, asked bool) verdict {
	if !asked {
		return verdict{admission: AdmitsYes, unread: true}
	}
	return verdict{admission: answer}
}

// keptEntryVerdict judges value against the entries unmodeled keeps, in key
// order: an entry validating what the IR does not model, or a degraded one,
// makes a yes unknown; a no_ir_home entry is sourceFormats' to judge; any other
// asserts nothing of a value. A node keeping none, as most do, costs no
// allocation.
func keptEntryVerdict(unmodeled Unmodeled, sourceFormats SourceFormatAdmissions, value *Value) verdict {
	judged := admitted()
	if len(unmodeled) == 0 {
		return judged
	}
	for _, key := range slices.Sorted(maps.Keys(unmodeled)) {
		entry := unmodeled[key]
		switch entry.Reason {
		case ReasonValidationOnly, ReasonDegradedLowering:
			judged = judged.capped()
		case ReasonNoIRHome:
			judged = judged.and(askKeptEntry(sourceFormats, key, entry, value))
		case ReasonVendorExtension, ReasonOutOfScope:
		}
	}
	return judged
}

// askKeptEntry is sourceFormats' judgment of value against a kept no_ir_home
// entry, unread where there is no source format.
func askKeptEntry(sourceFormats SourceFormatAdmissions, key string, entry UnmodeledEntry, value *Value) verdict {
	if sourceFormats == nil {
		return sourceAnswer(AdmitsUnknown, false)
	}
	return sourceAnswer(sourceFormats.AdmitsUnderUnmodeledEntry(key, entry, *value), true)
}

// askEncoding is sourceFormats' judgment of value against an encoding, unread
// where there is no source format.
func askEncoding(sourceFormats SourceFormatAdmissions, encoding *Encoding, value *Value) verdict {
	if sourceFormats == nil {
		return sourceAnswer(AdmitsUnknown, false)
	}
	return sourceAnswer(sourceFormats.AdmitsUnderEncoding(encoding, *value), true)
}

// intersectionVerdict judges value against an intersection of bounds: no where
// an agreeing keyword refuses it, unknown where a conflicting keyword applies
// to a value of its kind and it would otherwise say yes.
func intersectionVerdict(bounds ConstraintIntersection, value *Value, depth int) verdict {
	if bounds.conflicting == 0 {
		return constraintsVerdict(bounds.constraints, value, depth)
	}
	conflicting := bounds.ConflictingKeywords()
	judged := constraintsVerdict(bounds.Constraints().WithoutKeywords(conflicting...), value, depth)
	for _, keyword := range conflicting {
		if keywordBinds(keyword, value.Kind) {
			judged = judged.capped()
		}
	}
	return judged
}

// keywordBinds reports whether keyword bounds a value of kind: a number's
// bounds and digits a number, a length or a pattern a text, a length bytes too,
// an item count a list and a member count an object. Every other kind JSON
// Schema leaves the keyword to ignore.
func keywordBinds(keyword ConstraintKeyword, kind ValueKind) bool {
	switch keyword {
	case ConstraintKeywordMin, ConstraintKeywordExclusiveMin, ConstraintKeywordMax, ConstraintKeywordExclusiveMax,
		ConstraintKeywordMultipleOf, ConstraintKeywordPrecision, ConstraintKeywordScale:
		return kind == ValueNumber
	case ConstraintKeywordMinLength, ConstraintKeywordMaxLength:
		return kind == ValueString || kind == ValueBytes
	case ConstraintKeywordPattern, ConstraintKeywordPatternMessage:
		return kind == ValueString
	case ConstraintKeywordMinItems, ConstraintKeywordMaxItems:
		return kind == ValueList
	case ConstraintKeywordMinProperties, ConstraintKeywordMaxProperties:
		return kind == ValueObject
	default:
		return false
	}
}

// ConstraintsAdmit judges value against the keywords of constraints alone, as
// a [ValueAdmissionReader] judges the bounds beside a type: no where a bound
// or a count binding a value of its kind excludes it, unknown where a pattern,
// a precision or a scale, which ir does not read, would otherwise admit it,
// and yes otherwise, a keyword of another kind saying nothing. Nil
// constraints admit every value.
func ConstraintsAdmit(constraints *Constraints, value Value) Admission {
	return constraintsVerdict(constraints, &value, 0).admission
}

// constraintsVerdict judges value against every keyword of constraints that
// bounds a value of its kind: a bound or a count excluding it refuses it, a
// pattern, a precision or a scale, which ir does not read, answers unknown, and
// a keyword of another kind says nothing.
func constraintsVerdict(constraints *Constraints, value *Value, depth int) verdict {
	if constraints == nil {
		return admitted()
	}
	switch value.Kind {
	case ValueNumber:
		return numberVerdict(constraints, value.Number)
	case ValueString:
		judged := verdictOf(within(int64(utf8.RuneCountInString(value.String)), constraints.MinLength, constraints.MaxLength))
		if constraints.Pattern != "" {
			judged = judged.capped()
		}
		return judged
	case ValueBytes:
		return verdictOf(within(int64(len(value.Bytes)), constraints.MinLength, constraints.MaxLength))
	case ValueList:
		judged := verdictOf(within(int64(len(value.List)), constraints.MinItems, constraints.MaxItems))
		if constraints.UniqueItems {
			judged = judged.and(distinctVerdict(value.List, depth))
		}
		return judged
	case ValueObject:
		return verdictOf(within(int64(len(value.Object)), constraints.MinProperties, constraints.MaxProperties))
	case ValueNull, ValueBool, ValueSymbol, ValueRefKind, ValueConstructor, ValueInfinity, ValueNegativeInfinity, ValueNaN:
		return admitted()
	default:
		return admitted()
	}
}

// numberVerdict judges a number against the numeric keywords of constraints:
// each bound, then multipleOf (MultipleOfAdmits), and a precision or a scale, which
// ir does not read, as unknown. A bound or a number no Decimal holds is
// unknown too.
func numberVerdict(constraints *Constraints, number BigVal) verdict {
	decimal, err := number.Decimal()
	if err != nil {
		return undecided()
	}
	judged := admitted()
	for _, bound := range []struct {
		value *BigVal
		holds func(order int) bool
	}{
		{constraints.Min, func(order int) bool { return order >= 0 }},
		{constraints.ExclusiveMin, func(order int) bool { return order > 0 }},
		{constraints.Max, func(order int) bool { return order <= 0 }},
		{constraints.ExclusiveMax, func(order int) bool { return order < 0 }},
	} {
		if bound.value == nil {
			continue
		}
		limit, err := bound.value.Decimal()
		if err != nil {
			judged = judged.and(undecided())
			continue
		}
		judged = judged.and(verdictOf(bound.holds(decimal.Cmp(limit))))
	}
	if constraints.MultipleOf != nil {
		step, err := constraints.MultipleOf.Decimal()
		if err != nil {
			judged = judged.and(undecided())
		} else {
			judged = judged.and(verdict{admission: MultipleOfAdmits(step, decimal)})
		}
	}
	if constraints.Precision != nil || constraints.Scale != nil {
		judged = judged.capped()
	}
	return judged
}

// within reports whether n lies between the inclusive counts low and high,
// either of which may be absent.
func within(n int64, low, high *int64) bool {
	return (low == nil || n >= *low) && (high == nil || n <= *high)
}

// distinctVerdict judges whether no two of values are one JSON value: unknown
// where one cannot be spelled canonically (canonicalValue).
func distinctVerdict(values []Value, depth int) verdict {
	seen := make(map[string]bool, len(values))
	for i := range values {
		spelled, ok := canonicalValue(&values[i], depth+1)
		if !ok {
			return undecided()
		}
		if seen[spelled] {
			return refused()
		}
		seen[spelled] = true
	}
	return admitted()
}

// sameValueVerdict judges whether a and b are one JSON value, a number by its
// magnitude and an object whatever its members' order: unknown where either
// cannot be spelled canonically. Two scalars compare as their spellings would,
// without spelling them (sameScalar).
func sameValueVerdict(a, b *Value, depth int) verdict {
	if same, compared := sameScalar(a, b); compared {
		return verdictOf(same)
	}
	x, okX := canonicalValue(a, depth)
	y, okY := canonicalValue(b, depth)
	if !okX || !okY {
		return undecided()
	}
	return verdictOf(x == y)
}

// CanonicalValueSpelling spells value as one JSON text whatever its spelling,
// the one reading of whether two values are one JSON value: a number by its
// Decimal, so 1 and 1.0 spell alike, and an object's members sorted by name,
// so their order does not count. It reports false for a value JSON does not
// spell (bytes, a symbol, a reference, a constructor, a non-finite number), a
// number no Decimal holds, and one nested past maxAdmitsDepth.
func CanonicalValueSpelling(value Value) (string, bool) {
	return canonicalValue(&value, 0)
}

// sameScalar reports whether a and b, each a null, a bool, a string or a
// number, are one value, as their canonical spellings say: two kinds never,
// two numbers by magnitude. compared is false where either is of another kind
// or a number no Decimal holds, which only spelling them decides.
func sameScalar(a, b *Value) (same, compared bool) {
	if !spelledAlone(a.Kind) || !spelledAlone(b.Kind) {
		return false, false
	}
	switch {
	case a.Kind != b.Kind:
		return false, true
	case a.Kind == ValueBool:
		return a.Bool == b.Bool, true
	case a.Kind == ValueString:
		return a.String == b.String, true
	case a.Kind == ValueNumber:
		x, errX := a.Number.Decimal()
		y, errY := b.Number.Decimal()
		return x.Cmp(y) == 0, errX == nil && errY == nil
	default:
		return true, true // two nulls
	}
}

// spelledAlone reports whether a value of kind is a JSON scalar, which
// canonicalValue spells from itself alone: a null, a bool, a string or a
// number.
func spelledAlone(kind ValueKind) bool {
	return kind == ValueNull || kind == ValueBool || kind == ValueString || kind == ValueNumber
}

// canonicalValue spells value as one JSON text whatever its spelling: a number
// by its Decimal, an object's members sorted by name. It reports false for a
// value JSON does not spell, a number no Decimal holds, and one nested past
// maxAdmitsDepth.
func canonicalValue(value *Value, depth int) (string, bool) {
	if depth > maxAdmitsDepth {
		return "", false
	}
	switch value.Kind {
	case ValueNull:
		return "null", true
	case ValueBool:
		return strconv.FormatBool(value.Bool), true
	case ValueString:
		return strconv.Quote(value.String), true
	case ValueNumber:
		decimal, err := value.Number.Decimal()
		if err != nil {
			return "", false
		}
		return decimal.String(), true
	case ValueList:
		parts := make([]string, len(value.List))
		for i := range value.List {
			part, ok := canonicalValue(&value.List[i], depth+1)
			if !ok {
				return "", false
			}
			parts[i] = part
		}
		return "[" + strings.Join(parts, ",") + "]", true
	case ValueObject:
		return canonicalObject(value.Object, depth)
	case ValueBytes, ValueSymbol, ValueRefKind, ValueConstructor, ValueInfinity, ValueNegativeInfinity, ValueNaN:
		return "", false
	default:
		return "", false
	}
}

// canonicalObject spells an object's members sorted by name.
func canonicalObject(fields []Field, depth int) (string, bool) {
	parts := make([]string, len(fields))
	for i := range fields {
		member, ok := canonicalValue(&fields[i].Value, depth+1)
		if !ok {
			return "", false
		}
		parts[i] = strconv.Quote(fields[i].Name) + ":" + member
	}
	slices.Sort(parts)
	return "{" + strings.Join(parts, ",") + "}", true
}

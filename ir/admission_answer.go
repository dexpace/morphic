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

// admissionAnswer is one judgment a [ValueChecker] makes: its answer, and for
// an invalid answer whether it rests only on members a model closed after composition does
// not evaluate, which an anyOf's other variants may (unevaluatedOnly).
type admissionAnswer struct {
	admission       MatchResult
	unevaluatedOnly bool
}

// admitted, refused and undecided are the three answers.
func admitted() admissionAnswer  { return admissionAnswer{admission: MatchValid} }
func refused() admissionAnswer   { return admissionAnswer{admission: MatchInvalid} }
func undecided() admissionAnswer { return admissionAnswer{admission: MatchUnknown} }

// answerOf is valid or invalid as ok says.
func answerOf(ok bool) admissionAnswer {
	return admissionAnswer{admission: MatchResultFromBool(ok)}
}

// and is both judgments at once, an invalid one resting only on members left
// unevaluated where every invalid one does.
func (judged admissionAnswer) and(other admissionAnswer) admissionAnswer {
	switch {
	case judged.admission == MatchInvalid || other.admission == MatchInvalid:
		return admissionAnswer{admission: MatchInvalid,
			unevaluatedOnly: judged.leftUnevaluatedOrNotNo() && other.leftUnevaluatedOrNotNo()}
	case judged.admission == MatchUnknown || other.admission == MatchUnknown:
		return undecided()
	default:
		return admitted()
	}
}

// leftUnevaluatedOrNotNo reports whether judged is no refusal, or one resting
// only on members left unevaluated.
func (judged admissionAnswer) leftUnevaluatedOrNotNo() bool {
	return judged.admission != MatchInvalid || judged.unevaluatedOnly
}

// validToUnknown is the judgment where a fact the reader cannot read bears on it: a valid
// answer is unknown, and an invalid one stays invalid.
func (judged admissionAnswer) validToUnknown() admissionAnswer {
	if judged.admission == MatchValid {
		return undecided()
	}
	return judged
}

// keptEntryAnswer judges value against the entries unmodeled keeps, in key
// order: a validation-only or degraded entry makes a valid answer unknown, an unimplemented
// entry is sourceFormats' to judge, and any other asserts nothing of a value.
func keptEntryAnswer(unmodeled Unmodeled, sourceFormats FormatChecker, value *Value) admissionAnswer {
	judged := admitted()
	if len(unmodeled) == 0 {
		return judged
	}
	for _, key := range slices.Sorted(maps.Keys(unmodeled)) {
		entry := unmodeled[key]
		switch entry.Reason {
		case ReasonUnimplemented:
			judged = judged.and(askKeptEntry(sourceFormats, key, entry, value))
		case ReasonValidationOnly, ReasonDegradedLowering, ReasonVendorExtension, ReasonOutOfScope:
		}
	}
	if unmodeled.HasUnmodeledConstraint() {
		judged = judged.validToUnknown()
	}
	return judged
}

// askKeptEntry is sourceFormats' judgment of value against a kept unimplemented
// entry, unknown where there is no source format to ask.
func askKeptEntry(sourceFormats FormatChecker, key string, entry UnmodeledEntry, value *Value) admissionAnswer {
	if sourceFormats == nil {
		return undecided()
	}
	return admissionAnswer{admission: sourceFormats.CheckUnmodeled(key, entry, *value)}
}

// askEncoding is sourceFormats' judgment of value against an encoding, unknown
// where there is no source format to ask.
func askEncoding(sourceFormats FormatChecker, encoding *Encoding, value *Value) admissionAnswer {
	if sourceFormats == nil {
		return undecided()
	}
	return admissionAnswer{admission: sourceFormats.CheckEncoding(encoding, *value)}
}

// intersectionAnswer judges value against an intersection of bounds: a
// disagreeing keyword binding a value of its kind makes a valid answer unknown.
func intersectionAnswer(bounds ConstraintIntersection, value *Value, depth int, patterns *PatternCache,
	judgmentsLeft *int) admissionAnswer {
	if bounds.disagreeing == 0 {
		return constraintsAnswer(bounds.constraints, value, depth, patterns, judgmentsLeft)
	}
	judged := constraintsAnswer(bounds.ConsistentConstraints(), value, depth, patterns, judgmentsLeft)
	for _, keyword := range bounds.ConflictingKeywords() {
		if keyword.AppliesTo(value.Kind) {
			judged = judged.validToUnknown()
		}
	}
	return judged
}

// CheckConstraints judges value against the keywords of constraints alone, as
// a [ValueChecker] judges the bounds beside a type: invalid where a bound,
// a count or a pattern binding a value of its kind excludes it, unknown where
// a pattern outside the subset ir reads or beside bytes, a precision or a
// scale would otherwise admit it, and valid otherwise, a keyword of another
// kind saying nothing. Nil constraints admit every value. It compiles a
// pattern for each call.
func CheckConstraints(constraints *Constraints, value Value) MatchResult {
	return constraintsAnswer(constraints, &value, 0, nil, nil).admission
}

// constraintsAnswer is CheckConstraints's judgment, depth levels into a
// value. patterns caches compiled patterns when non-nil, and judgmentsLeft
// bounds regex compilation and UniqueItems canonicalization when non-nil.
func constraintsAnswer(constraints *Constraints, value *Value, depth int, patterns *PatternCache,
	judgmentsLeft *int) admissionAnswer {
	if constraints == nil {
		return admitted()
	}
	switch value.Kind {
	case ValueNumber, ValueInfinity, ValueNegativeInfinity, ValueNaN:
		return numberAnswer(constraints, value)
	case ValueString, ValueSymbol:
		judged := answerOf(within(int64(utf8.RuneCountInString(value.String)), constraints.MinLength, constraints.MaxLength))
		if constraints.Pattern != "" {
			judged = judged.and(patternAnswer(constraints.Pattern, value.String, patterns, judgmentsLeft))
		}
		return judged
	case ValueBytes:
		judged := answerOf(within(int64(len(value.Bytes)), constraints.MinLength, constraints.MaxLength))
		if constraints.Pattern != "" {
			judged = judged.and(undecided())
		}
		return judged
	case ValueList:
		judged := answerOf(within(int64(len(value.List)), constraints.MinItems, constraints.MaxItems))
		if constraints.UniqueItems {
			judged = judged.and(distinctAnswer(value.List, depth, judgmentsLeft))
		}
		return judged
	case ValueObject:
		return answerOf(within(int64(len(value.Object)), constraints.MinProperties, constraints.MaxProperties))
	case ValueNull, ValueBool, ValueReference, ValueConstructor:
		return admitted()
	default:
		return admitted()
	}
}

// numberAnswer judges a number, an infinity or NaN against the numeric
// keywords of constraints. A precision or a scale, which ir does not read, and
// a bound or a number no Decimal holds answer unknown.
func numberAnswer(constraints *Constraints, value *Value) admissionAnswer {
	var decimal Decimal
	if value.Kind == ValueNumber {
		read, err := value.Number.Decimal()
		if err != nil {
			return undecided()
		}
		decimal = read
	}
	judged := admitted()
	for _, bound := range []struct {
		value *DecimalLiteral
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
		order, ordered := numericOrder(value.Kind, decimal, limit)
		judged = judged.and(answerOf(ordered && bound.holds(order)))
	}
	if constraints.MultipleOf != nil {
		judged = judged.and(multipleOfAnswer(*constraints.MultipleOf, value.Kind, decimal))
	}
	if constraints.Precision != nil || constraints.Scale != nil {
		judged = judged.validToUnknown()
	}
	return judged
}

// numericOrder is how a value of kind, decimal where it is a number, compares
// with a finite limit, as Decimal.Cmp answers: an infinity lies past every
// limit on its side, and NaN is ordered against none, so ordered is false and
// no bound holds it.
func numericOrder(kind ValueKind, decimal, limit Decimal) (order int, ordered bool) {
	switch kind {
	case ValueNumber:
		return decimal.Cmp(limit), true
	case ValueInfinity:
		return 1, true
	case ValueNegativeInfinity:
		return -1, true
	case ValueNaN, ValueNull, ValueBool, ValueString, ValueBytes, ValueSymbol, ValueList, ValueObject, ValueReference, ValueConstructor:
		// numberAnswer asks of a number, an infinity or NaN alone.
		return 0, false
	default:
		return 0, false
	}
}

// multipleOfAnswer judges a value of kind, decimal where it is a number,
// against the step multipleOf: an infinity or NaN, which no division by a
// step makes an integer, is refused, and a step no Decimal holds is unknown.
func multipleOfAnswer(multipleOf DecimalLiteral, kind ValueKind, decimal Decimal) admissionAnswer {
	step, err := multipleOf.Decimal()
	switch {
	case err != nil:
		return undecided()
	case kind != ValueNumber:
		return refused()
	default:
		return admissionAnswer{admission: multipleOfAdmits(step, decimal)}
	}
}

// within reports whether count lies between the inclusive counts low and
// high, either of which may be absent.
func within(count int64, low, high *int64) bool {
	return (low == nil || count >= *low) && (high == nil || count <= *high)
}

// distinctAnswer judges whether no two of values are one JSON value: unknown
// where one cannot be spelled canonically or judgmentsLeft runs out.
func distinctAnswer(values []Value, depth int, judgmentsLeft *int) admissionAnswer {
	seen := make(map[string]bool, len(values))
	for i := range values {
		spelled, ok := canonicalValue(&values[i], depth+1, judgmentsLeft)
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

// sameValueAnswer judges whether a and b are one JSON value, as their
// canonical spellings say: unknown where either has none. Two scalars compare
// without being spelled (sameScalar).
func sameValueAnswer(a, b *Value, depth int, judgmentsLeft *int) admissionAnswer {
	if same, compared := sameScalar(a, b); compared {
		return answerOf(same)
	}
	leftSpelled, leftOK := canonicalValue(a, depth, judgmentsLeft)
	if !leftOK {
		return undecided()
	}
	rightSpelled, rightOK := canonicalValue(b, depth, judgmentsLeft)
	if !rightOK {
		return undecided()
	}
	return answerOf(leftSpelled == rightSpelled)
}

// CanonicalValueSpelling spells value as one JSON text whatever its spelling,
// the one reading of whether two values are one JSON value: a number by its
// Decimal, so 1 and 1.0 spell alike, and an object's members sorted by name,
// so their order does not count. It reports false for a value JSON does not
// spell (bytes, a symbol, a reference, a constructor, a non-finite number), a
// number no Decimal holds, and one nested past maxAdmitsDepth.
func CanonicalValueSpelling(value Value) (string, bool) {
	return canonicalValue(&value, 0, nil)
}

// sameScalar reports whether a and b are one value, as their canonical
// spellings say. compared is false where either is no JSON scalar or is a
// number no Decimal holds, which only spelling them decides.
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
		left, errLeft := a.Number.Decimal()
		right, errRight := b.Number.Decimal()
		return left.Cmp(right) == 0, errLeft == nil && errRight == nil
	default:
		return true, true // two nulls
	}
}

// spelledAlone reports whether a value of kind is a JSON scalar: a null, a
// bool, a string or a number.
func spelledAlone(kind ValueKind) bool {
	return kind == ValueNull || kind == ValueBool || kind == ValueString || kind == ValueNumber
}

// canonicalValue is CanonicalValueSpelling, depth levels into a value, charging
// each visited node against judgmentsLeft when non-nil.
func canonicalValue(value *Value, depth int, judgmentsLeft *int) (string, bool) {
	if depth > maxAdmitsDepth {
		return "", false
	}
	if judgmentsLeft != nil {
		*judgmentsLeft--
		if *judgmentsLeft < 0 {
			return "", false
		}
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
			part, ok := canonicalValue(&value.List[i], depth+1, judgmentsLeft)
			if !ok {
				return "", false
			}
			parts[i] = part
		}
		return "[" + strings.Join(parts, ",") + "]", true
	case ValueObject:
		return canonicalObject(value.Object, depth, judgmentsLeft)
	case ValueBytes, ValueSymbol, ValueReference, ValueConstructor, ValueInfinity, ValueNegativeInfinity, ValueNaN:
		return "", false
	default:
		return "", false
	}
}

// canonicalObject spells an object's members sorted by name, charging each
// visited member value against judgmentsLeft when non-nil.
func canonicalObject(fields []ObjectField, depth int, judgmentsLeft *int) (string, bool) {
	parts := make([]string, len(fields))
	for i := range fields {
		member, ok := canonicalValue(&fields[i].Value, depth+1, judgmentsLeft)
		if !ok {
			return "", false
		}
		parts[i] = strconv.Quote(fields[i].Name) + ":" + member
	}
	slices.Sort(parts)
	return "{" + strings.Join(parts, ",") + "}", true
}

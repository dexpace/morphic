// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"fmt"
	"strings"
)

// DecimalLiteral is an arbitrary-precision numeric value carried as its decimal string
// form. The IR never stores float64 (the TypeSpec Numeric lesson); [Decimal] is
// the one reading of it.
//
// A DecimalLiteral is always a JSON-valid numeric literal: NewDecimalLiteral canonicalizes
// non-JSON but numerically valid spellings (a leading dot as in ".5", a
// trailing dot as in "5.", a leading "+", a redundant leading zero as in "09")
// into JSON form, leaving every significant digit, the exponent, and its case
// untouched — so a stored value round-trips through JSON unchanged.
type DecimalLiteral string

// NewDecimalLiteral validates text as a decimal or scientific-notation numeric literal
// and returns it in canonical JSON form. It rejects the empty string, hex, a
// binary (p/P) exponent, NaN and infinities with [ErrNotDecimal], and a nonzero
// value whose leading digit carries a power of ten past [MaxDecimalExp] with
// [ErrExponentRange]. It never rounds or reformats the significant digits: a
// high-precision decimal and an exponential literal are preserved verbatim, and
// only JSON-invalid affixes are normalized. A literal in JSON form already is
// returned as it is, allocating nothing.
func NewDecimalLiteral(text string) (DecimalLiteral, error) {
	scanned, _, err := readDecimal(text)
	if err != nil {
		return "", fmt.Errorf("decimal literal: %q: %w", text, err)
	}
	if scanned.spelledForJSON(text) {
		return DecimalLiteral(text), nil
	}
	return DecimalLiteral(jsonSpelling(scanned)), nil
}

// spelledForJSON reports whether text, the text l was scanned from, is what
// jsonSpelling makes of l already: no leading "+", an integer part that is "0"
// or opens with another digit, and a point only where digits follow it. Those
// are the only affixes jsonSpelling rewrites, and it keeps every other part as
// written.
func (l scannedDecimal) spelledForJSON(text string) bool {
	whole := l.intPart == "0" || (l.intPart != "" && l.intPart[0] != '0')
	return whole && text[0] != '+' && l.point == (l.frac != "")
}

// jsonSpelling rewrites the JSON-invalid affixes of a scanned literal into JSON
// form without altering its value: it drops a leading "+", gives the integer
// part its one leading digit (".5" → "0.5", "09" → "9"), and drops a trailing
// dot ("5." → "5", "5.e3" → "5e3"). Significant digits, the exponent and its
// case are left as written. A leading zero is JSON-invalid rather than merely
// unusual, so keeping it would break DecimalLiteral's round-trip guarantee.
func jsonSpelling(scanned scannedDecimal) string {
	var builder strings.Builder
	if scanned.neg {
		builder.WriteByte('-')
	}
	if whole := strings.TrimLeft(scanned.intPart, "0"); whole != "" {
		builder.WriteString(whole)
	} else {
		builder.WriteByte('0')
	}
	if scanned.frac != "" {
		builder.WriteByte('.')
		builder.WriteString(scanned.frac)
	}
	builder.WriteString(scanned.exponent)
	return builder.String()
}

// Decimal reads v as a [Decimal]. A DecimalLiteral built by [NewDecimalLiteral] always reads;
// one that was not, such as a value a decoder produced, reads or is refused as
// [ParseDecimal] says.
func (v DecimalLiteral) Decimal() (Decimal, error) { return ParseDecimal(string(v)) }

// String returns the literal decimal form.
func (v DecimalLiteral) String() string { return string(v) }

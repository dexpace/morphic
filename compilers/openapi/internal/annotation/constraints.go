// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"encoding/json/jsontext"
	"math"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// numericSide is one side of a schema's numeric bounds: the keyword bounding it
// inclusively and the one bounding it exclusively, the arm the second was read
// as, and the field of ir.Constraints each fills. The two keywords are
// independent and both apply where both are declared, so neither is written
// over the other, which published a bound the source never wrote (GitHub #33)
// and hid a change to the overwritten one (GitHub #425).
type numericSide struct {
	inclusive, exclusive  string
	bound, exclusiveBound **ir.DecimalLiteral
	form                  schemaast.Exclusive
}

// numericSides returns the lower and the upper side of schema's numeric
// bounds, each filling its fields of constraints.
func numericSides(constraints *ir.Constraints, schema *schemaast.Schema) [2]numericSide {
	var number schemaast.Number
	if schema.Number != nil {
		number = *schema.Number
	}
	return [2]numericSide{
		{inclusive: "minimum", exclusive: "exclusiveMinimum", bound: &constraints.Min, exclusiveBound: &constraints.ExclusiveMin,
			form: number.ExclusiveMinimumForm},
		{inclusive: "maximum", exclusive: "exclusiveMaximum", bound: &constraints.Max, exclusiveBound: &constraints.ExclusiveMax,
			form: number.ExclusiveMaximumForm},
	}
}

// Bounds names the groups of value bounds a reader takes, each the keywords JSON
// Schema applies to one kind of instance alone.
type Bounds uint8

// The groups of Bounds.
const (
	// NumberBounds are minimum, maximum, their exclusive forms and multipleOf.
	NumberBounds Bounds = 1 << iota
	// StringBounds are minLength, maxLength and pattern.
	StringBounds
	// ObjectBounds are minProperties and maxProperties.
	ObjectBounds

	// AllBounds is every group, for a reader of a value of any kind.
	AllBounds = NumberBounds | StringBounds | ObjectBounds
)

// Constraints reads the value constraints of the groups take names that schema
// writes, nil when none is, and nothing of a group not taken. Numeric bounds
// come from the raw YAML nodes, never the *float64 model fields. A literal no
// DecimalLiteral holds, an exclusive bound in the other form than exclusiveBoolean
// selects, or a count the model misreads (ExactCount) is skipped, for the rule
// table's check to report (docs/compilers/openapi.md#constraints) or the caller
// to keep. It keeps, placed by pointer and doc and reported under its key, a
// 3.0 exclusive modifier with no bound beside it (applyExclusiveFlag).
func Constraints(schema *schemaast.Schema, take Bounds, exclusiveBoolean bool, pointer jsontext.Pointer, doc provenance.DocLocator) (*ir.Constraints, ir.Unmodeled, unmodeled.KeptReports) {
	if schema == nil || schema.Form != schemaast.FormObject {
		return nil, nil, nil
	}
	constraints := &ir.Constraints{}
	keeping := keptBounds{pointer: pointer, doc: doc}
	var diags unmodeled.KeptReports
	if take&NumberBounds != 0 {
		fillDecimal(&constraints.MultipleOf, schema, "multipleOf")
		for _, side := range numericSides(constraints, schema) {
			fillDecimal(side.bound, schema, side.inclusive)
			diags = append(diags, applyExclusive(schema, side, &keeping, exclusiveBoolean)...)
		}
	}
	if take&StringBounds != 0 && schema.String != nil {
		constraints.MinLength = ExactCount(schema, "minLength", schema.String.MinLength)
		constraints.MaxLength = ExactCount(schema, "maxLength", schema.String.MaxLength)
		constraints.Pattern = schema.String.Pattern
	}
	if take&ObjectBounds != 0 && schema.Object != nil {
		constraints.MinProperties = ExactCount(schema, "minProperties", schema.Object.MinProperties)
		constraints.MaxProperties = ExactCount(schema, "maxProperties", schema.Object.MaxProperties)
	}
	if emptyConstraints(constraints) {
		return nil, keeping.kept, diags
	}
	return constraints, keeping.kept, diags
}

// ExactCount returns the count the integer keyword schema writes states, where the
// parser's model holds one, count, and nil where the literal states no count:
// no number, or none that is a non-negative integer within int64. The count is the literal's, read as
// YAML 1.2's core schema reads it (value.NumericLiteral,
// docs/parser-library.md#scalar-resolution), never the model's,
// which reads 010 as 8, holds an integer past int64 as 0 and cuts a fraction to
// an integer. A negative one is the load phase's to report.
func ExactCount(schema *schemaast.Schema, keyword string, count *int64) *int64 {
	node := unmodeled.KeyNode(schema, keyword)
	if count == nil || node == nil || (node.ShortTag() != "!!int" && node.ShortTag() != "!!float") {
		return nil
	}
	literal, err := value.NumericLiteral(node)
	if err != nil {
		return nil
	}
	stated, err := literal.Decimal()
	most, mostErr := ir.ParseDecimal(strconv.FormatInt(math.MaxInt64, 10))
	if err != nil || mostErr != nil || !stated.IsInt() || stated.Sign() < 0 || stated.Cmp(most) > 0 {
		return nil
	}
	// Within int64, the digits and the zeros the exponent adds are at most 19.
	var spelled int64
	zeros := max(int(stated.Exponent())+1-len(stated.Digits()), 0)
	for _, digit := range stated.Digits() + strings.Repeat("0", zeros) {
		spelled = spelled*10 + int64(digit-'0')
	}
	if spelled == *count {
		return count
	}
	return &spelled
}

// CountIsExact reports whether the integer keyword schema writes states a
// count, the parser's model holding one, count (ExactCount).
func CountIsExact(schema *schemaast.Schema, keyword string, count *int64) bool {
	return ExactCount(schema, keyword, count) != nil
}

// keptBounds is where a schema's bounds were written, and what became of a
// bound keyword that reached no field of ir.Constraints.
//
// One value serves both sides, so a schema leaving a kept bound on each leaves two
// entries and each keyword survives; writing the map rather than adding to it
// would keep whichever side ran second.
//
// The keyword is recorded here, not handed back, so the diagnostic naming it is
// written at the statement that keeps it. Announcing a preservation elsewhere
// is how a message comes to assert one that never happened (GitHub #144).
type keptBounds struct {
	kept    ir.Unmodeled
	doc     provenance.DocLocator
	pointer jsontext.Pointer
}

// keepUnmodifiable keeps a 3.0 exclusive-bound modifier that had no bound to
// modify, and returns the diagnostic reporting it.
//
// The literal is the boolean the keyword was written as, which is the whole of
// what it said; there is no numeric bound here to write back, because the
// absence of one is the reason it is being kept at all.
func (b *keptBounds) keepUnmodifiable(inclProperty, exclProperty string) ir.Diagnostic {
	unmodeled.KeepInto(&b.kept, unmodeled.EntryKey("", exclProperty), ir.RawValue("true"),
		ir.ReasonDegradedLowering, b.doc.At(jsonpointer.Append(b.pointer, exclProperty)))
	return unmodifiableExclusiveDiag(inclProperty, exclProperty)
}

// fillDecimal fills bound with the number schema writes under keyword, its
// exact decimal text read from the raw node, and leaves it for a keyword not
// written and a literal no decimal spells.
func fillDecimal(bound **ir.DecimalLiteral, schema *schemaast.Schema, keyword string) {
	node := unmodeled.KeyNode(schema, keyword)
	if node == nil {
		return
	}
	if decimalLiteral, err := value.NumericLiteral(node); err == nil {
		*bound = &decimalLiteral
	}
}

// applyExclusive reads side's exclusive keyword, exclusiveMinimum or
// exclusiveMaximum, in either form. The boolean arm (3.0, draft 4) modifies the
// bound beside it (see applyExclusiveFlag). The 2020-12 arm (3.1, 3.2) carries
// the bound itself, and fills the side's exclusive field beside any
// minimum/maximum rather than in place of it. exclusiveBoolean is true for
// 3.0's dialect and draft 4's. A value in the wrong form for the dialect, or a
// literal no decimal spells, is dropped, and the rule table's check reports it
// (Constraints).
func applyExclusive(schema *schemaast.Schema, side numericSide, keeping *keptBounds, exclusiveBoolean bool) unmodeled.KeptReports {
	if side.form == schemaast.NoExclusive || unmodeled.KeyNode(schema, side.exclusive) == nil {
		return nil
	}
	flag := side.form != schemaast.ExclusiveBound
	if flag != exclusiveBoolean {
		return nil
	}
	if flag {
		return applyExclusiveFlag(schema, side, keeping)
	}
	fillDecimal(side.exclusiveBound, schema, side.exclusive)
	return nil
}

// applyExclusiveFlag reads the 3.0 boolean arm, where exclusiveMinimum modifies
// the minimum beside it: "minimum: 5, exclusiveMinimum: true" is "x > 5", which
// ir.Constraints spells as ExclusiveMin. The literal moves to the exclusive
// slot, so a 3.0 document and its 3.1 translation lower alike.
//
// A true modifier with no bound beside it (invalid in draft-4) has nothing to
// make exclusive; it is kept verbatim under Unmodeled and reported.
//
// Absence is read off the raw node, because the parsed slot is also nil for a
// bound fillDecimal could not read. That bound has drawn its own error, and
// its modifier is dropped without a report.
func applyExclusiveFlag(schema *schemaast.Schema, side numericSide, keeping *keptBounds) unmodeled.KeptReports {
	if side.form != schemaast.ExclusiveTrue {
		return nil
	}
	if unmodeled.KeyNode(schema, side.inclusive) == nil {
		return unmodeled.ReportsOf(unmodeled.EntryKey("", side.exclusive), keeping.keepUnmodifiable(side.inclusive, side.exclusive))
	}
	*side.exclusiveBound, *side.bound = *side.bound, nil
	return nil
}

// unmodifiableExclusiveDiag reports a 3.0 exclusive-bound modifier written
// without the bound it modifies. Draft-4 requires minimum wherever
// exclusiveMinimum appears (and maximum wherever exclusiveMaximum does), so the
// schema is invalid; but the keyword is one the loader hands to Morphic
// unchecked, and an invalid schema is still a schema whose text a consumer may
// need, so this is a warning over a kept construct rather than an error over a
// dropped one.
func unmodifiableExclusiveDiag(inclProperty, exclProperty string) ir.Diagnostic {
	return diag.Newf(ir.SeverityWarning, diag.DegradedConstruct, ir.Provenance{},
		"%s is true with no %s beside it to make exclusive, so it bounds nothing; "+
			"kept verbatim under Unmodeled", exclProperty, inclProperty)
}

// emptyConstraints reports whether constraints carries no scalar constraint set
// by Constraints (collection bounds are not read here). Every scalar field that
// Constraints populates must appear in this check; a missing field leaks a
// non-nil *Constraints without a report when it should be nil.
func emptyConstraints(constraints *ir.Constraints) bool {
	return constraints.Min == nil && constraints.Max == nil && constraints.ExclusiveMin == nil && constraints.ExclusiveMax == nil &&
		constraints.MultipleOf == nil && constraints.Precision == nil && constraints.Scale == nil &&
		constraints.MinLength == nil && constraints.MaxLength == nil &&
		constraints.Pattern == "" && constraints.PatternMessage == "" &&
		constraints.MinProperties == nil && constraints.MaxProperties == nil
}

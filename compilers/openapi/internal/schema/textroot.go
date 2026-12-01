// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// textRoot is what the string instances of a node are the text of, as the
// root its chain ends on reads them (docs/ir/constraints.md#constraints): text
// itself, a string's, the top type's or binary's octets; a value of another
// kind written as text, an instant, a date, a duration, a uuid, a url, or
// bytes written as base64; or a number written as its text. A keyword of the
// text binds only text, so the other two keep it verbatim. Their order is the
// order a reading of several conjuncts or branches settles on the greatest.
type textRoot uint8

const (
	rootText textRoot = iota
	rootValue
	rootNumber
)

// textBoundKeys are the value bounds of a string instance, its length and its
// pattern (keywordAppliesTo), and numericBoundKeys those of a number.
var (
	textBoundKeys    = boundKeysOf(kindString)
	numericBoundKeys = boundKeysOf(kindNumber)
)

// boundKeysOf returns the value bounds applying to a value of one of kinds.
func boundKeysOf(kinds kindSet) keySet {
	var out keySet
	for _, keyword := range valueConstraintKeywords {
		if taken(kinds, keyword) {
			out |= keyBit(keyword)
		}
	}
	return out
}

// shapeTextRoot returns the textRoot of a Scalar of type st over shape,
// content writing the contentEncoding beside it: text where its base is a
// string and no WireType names another, or bytes no encoding writes, whose
// length counts octets; a number written as its text; and for any other root a
// value written as text. A type other than string admits no string instance,
// so it reads as text.
func shapeTextRoot(content *statement.Schema, st statement.JSONSchemaTypeName, shape scalarShape) textRoot {
	switch {
	case st != statement.KindString:
		return rootText
	case shape.wire == nil && shape.base == ir.PrimitiveString,
		shape.wire == nil && shape.base == ir.PrimitiveBytes && shape.format == "" && content.TextKeywords().ContentEncoding == "":
		return rootText
	case shape.format == numberTextEncoding && shape.wire != nil:
		return rootNumber
	default:
		return rootValue
	}
}

// formTextRoot returns the textRoot of the string instances schema holds to
// the format it writes, as its own string Scalar would be built
// (shapeTextRoot): text where it writes none, lists no string type, or writes
// one pairing with another listed type (variantFormat).
func formTextRoot(schema *statement.Schema) textRoot {
	format := writtenFormat(schema)
	types := effectiveTypes(schema)
	if format == "" || !slices.Contains(types, statement.KindString) {
		return rootText
	}
	format = variantFormat(format, statement.KindString, types)
	return shapeTextRoot(schema, statement.KindString, scalarShapeOf(schema, statement.KindString, format))
}

// ownKept returns the value bounds the Scalar a position builds over r, a
// root of text of another kind, keeps verbatim: beside a number written as its
// text every one, as none bounds the number its Constraints speak of, and
// beside another value's text its length and pattern.
func (r textRoot) ownKept() keySet {
	if r == rootNumber {
		return keySetOf(valueConstraintKeywords...)
	}
	return textBoundKeys
}

// heldKept returns the value bounds a node or carrier over r, holding the
// bounds of the kinds admits, keeps verbatim itself: the length and pattern of
// text of another kind, and of a number written as text its numeric bounds
// too where no number instance takes them.
func (r textRoot) heldKept(admits kindSet) keySet {
	switch {
	case r == rootNumber && admits&kindNumber == 0:
		return textBoundKeys | numericBoundKeys
	case r != rootText:
		return textBoundKeys
	default:
		return 0
	}
}

// heldTakes returns the kinds of admits whose bounds a holder over r holds:
// none of a string's where its instances are text of another kind.
func (r textRoot) heldTakes(admits kindSet) kindSet {
	if r == rootText {
		return admits
	}
	return admits &^ kindString
}

// boundRootOf returns the textRoot of the string instances the position schema
// admits, read off every schema its reading takes in, its $ref's target and
// its conjuncts and branches among them, from their schemas, so it holds where
// a referent's node is not built yet (admission). Where schema and its inline
// entries write no bound (writesBound), nothing asks, and it reads as text.
func boundRootOf(loweringContext lowering.Ctx, schema *statement.Schema) textRoot {
	if !stated(schema) || !writesBound(loweringContext, schema) {
		return rootText
	}
	return admissionOf(loweringContext, loweringContext.Statements().Read(schema)).admitted.text
}

// valuePrimitives are the shared primitives whose value a string is the text
// of: an instant, a date, a time, a duration, a url and a uuid.
var valuePrimitives = []ir.PrimitiveKind{
	ir.PrimitiveDate, ir.PrimitiveTime, ir.PrimitiveDatetime, ir.PrimitiveDatetimeOffset, ir.PrimitiveDuration,
	ir.PrimitiveURL, ir.PrimitiveUUID,
}

// targetRootOf returns the textRoot of a position schema lowered to target, a
// reference: that of the shared primitive it names, as the lowering selected
// it whichever conjunct wrote the format, and for any other node what the
// schemas read say (boundRootOf).
func targetRootOf(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef) textRoot {
	if slices.ContainsFunc(valuePrimitives, func(primitiveKind ir.PrimitiveKind) bool { return target.Target == ir.PrimitiveTypeID(primitiveKind) }) {
		return rootValue
	}
	return boundRootOf(loweringContext, schema)
}

// writtenKept returns the value bounds of keys schema writes, in
// valueConstraintKeywords order.
func writtenKept(schema *statement.Schema, keys keySet) []string {
	return slices.DeleteFunc(declaredConstraints(schema), func(keyword string) bool { return !keys.has(keyword) })
}

// boundsNone completes a report of a bound kept beside text of r's kind,
// whose subject is the keyword: what it bounds, and why the node's
// Constraints, which speak of the value, hold none of it.
func (r textRoot) boundsNone() string {
	if r == rootNumber {
		return " bounds no number written as text, whose Constraints speak of the number: a length or a pattern bounds " +
			"the text, and any other bound no string instance"
	}
	return " bounds the text a value of another kind is written as, not the value its Constraints speak of: " +
		"a keyword of the text binds only text"
}

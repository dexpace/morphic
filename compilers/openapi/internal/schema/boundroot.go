// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// boundRoot is what the string and number instances of a node are, as the
// root its chain ends on reads them (docs/ir/constraints.md#constraints): the
// zero rootIsValue where each is the value itself, else a mark for each kind
// whose instances are the written form of a value of another kind. A bound
// binds only the kind its node's value is, so a holder keeps verbatim a bound
// of a marked kind; its keepers (keepTextBounds) and homes call each marked
// kind text of another kind, a number carrying another value among them. A
// reading of several conjuncts or branches combines their marks.
type boundRoot uint8

// rootIsValue marks no kind: a string is the text itself, a string's, the top
// type's or binary's octets, and a number a numeric primitive's, carried as a
// JSON number.
const rootIsValue boundRoot = 0

const (
	// rootTextOfValue marks string instances that are the text of a value of
	// another kind: an instant, a date, a time, a duration, a uuid, a url, or
	// bytes written as base64.
	rootTextOfValue boundRoot = 1 << iota
	// rootTextOfNumber marks string instances that are a number's text.
	rootTextOfNumber
	// rootNumberOfValue marks number instances that are the written form of a
	// value of another kind: an instant's seconds since the epoch.
	rootNumberOfValue
)

// textBoundKeys are the value bounds of a string instance, its length and its
// pattern (typeformat.InstanceKindsKeywordAppliesTo), and numericBoundKeys those of a number.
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

// shapeBoundRoot returns the boundRoot of a Scalar of type typeName over shape,
// content writing the contentEncoding beside it. A string is text where its
// base is a string and no WireType names another, or bytes no encoding writes,
// whose length counts octets; a number written as its text; and for any other
// root a value written as text. A number is a value of another kind where a
// WireType carries it, an instant's seconds, and a type of neither kind is its
// value.
func shapeBoundRoot(content *statement.Schema, typeName statement.JSONSchemaTypeName, shape scalarShape) boundRoot {
	switch {
	case typeName == statement.KindInteger || typeName == statement.KindNumber:
		if shape.wire != nil {
			return rootNumberOfValue
		}
		return rootIsValue
	case typeName != statement.KindString:
		return rootIsValue
	case shape.wire == nil && shape.base == ir.PrimitiveString,
		shape.wire == nil && shape.base == ir.PrimitiveBytes && shape.format == "" && content.TextKeywords().ContentEncoding == "":
		return rootIsValue
	case shape.format == numberTextEncoding && shape.wire != nil:
		return rootTextOfNumber
	default:
		return rootTextOfValue
	}
}

// settledRoot returns the boundRoot of the node the reading a, of the
// statement whose own schema is own, lowers to: a value set's or a union's
// marks, and where no value set fixes it, those of the Scalar of each type its
// conjunction writes (formRoot), over the format a Scalar takes of those its
// conjuncts write (settledFormat) and the first contentEncoding written, own
// where none is, whichever conjunct writes each, as the build reads them
// (contentConjuncts). A conjunction writing no type names no Scalar.
func (a admitted) settledRoot(own *statement.Schema) boundRoot {
	if a.fixed || !a.typed {
		return a.marks
	}
	return a.marks | formRoot(cmp.Or(a.content, own), a.settledFormat(), a.types)
}

// settledFormat returns the format the Scalar a's conjunction lowers to takes:
// of those it writes, the first, but one narrower written after it, as
// formatConjunct chooses one among conjuncts.
func (a admitted) settledFormat() string {
	var chosenConjunct *statement.Schema
	for _, form := range a.forms {
		if chosenConjunct == nil || narrowerFormat(form.conjunctSchema, chosenConjunct) {
			chosenConjunct = form.conjunctSchema
		}
	}
	if chosenConjunct == nil {
		return ""
	}
	return writtenFormat(chosenConjunct)
}

// formRoot returns the boundRoot of the string and number instances of the
// Scalars a schema of the types kinds names lowers to with format, content
// writing the contentEncoding, each as its own Scalar would be built
// (shapeBoundRoot), with the format a type list's variant of that type takes
// (variantFormat). A type no format pairs with is its value.
func formRoot(content *statement.Schema, format string, kinds kindSet) boundRoot {
	types := scalarTypesOf(kinds)
	var out boundRoot
	for _, typeName := range types {
		out |= shapeBoundRoot(content, typeName, scalarShapeOf(content, typeName, variantFormat(format, typeName, types)))
	}
	return out
}

// scalarTypesOf returns the types of the string and number instances kinds
// names: a string, and a number, or an integer where no fraction is named.
func scalarTypesOf(kinds kindSet) []statement.JSONSchemaTypeName {
	var out []statement.JSONSchemaTypeName
	if kinds&kindString != 0 {
		out = append(out, statement.KindString)
	}
	switch {
	case kinds&kindFraction != 0:
		out = append(out, statement.KindNumber)
	case kinds&kindInteger != 0:
		out = append(out, statement.KindInteger)
	}
	return out
}

// writtenTypes reports whether schema writes a `type`, and the kinds it
// names, null aside (effectiveTypes): a word no dialect defines names none.
func writtenTypes(schema *statement.Schema) (bool, kindSet) {
	if !writesType(schema) {
		return false, 0
	}
	var out kindSet
	for _, jsonSchemaTypeName := range effectiveTypes(schema) {
		out |= kindsOfTypeName(jsonSchemaTypeName)
	}
	return true, out
}

// primitiveRoot returns the boundRoot of a value typed primitive, as an Enum's
// ValueType or a Literal's types its members: the text of a value of another
// kind for one a string writes as its text (valuePrimitives), and the value
// itself for any other.
func primitiveRoot(primitive ir.PrimitiveKind) boundRoot {
	if slices.Contains(valuePrimitives, primitive) {
		return rootTextOfValue
	}
	return rootIsValue
}

// writtenSetRoot returns the boundRoot of the node the value set schema writes
// lowers to as schema's own keywords type it, and false where it writes none:
// an Enum's ValueType's (enumValueType), and a union of literals' or a
// const's Literal's each member's (literalValueType). A set past the enum
// budget lowers as the top type, and one a member of which converts to no
// value is no set the admission reading holds (valueSet). A conjunct's format
// narrowing the ValueType (valueSetSite.valueType) is read where the set is
// written, by a reader of a reference to it (referentRoot).
func writtenSetRoot(loweringContext lowering.Ctx, schema *statement.Schema) (boundRoot, bool) {
	members, enum := schema.Enum(), enumWritten(schema)
	switch {
	case enum && !loweringContext.Limits.MaxEnumMembers.Admits(len(members)):
		return rootIsValue, true
	case !enum && schema.Const() == nil:
		return rootIsValue, false
	case !enum:
		members = []*yaml.Node{schema.Const()}
	}
	entries := slices.DeleteFunc(readEnum(members, ""), enumEntry.isNull)
	if slices.ContainsFunc(entries, func(entry enumEntry) bool { return entry.err != nil }) {
		return rootIsValue, false
	}
	if primitive, one := enumMemberPrimitive(entries); one && enum {
		fits := func(primitiveKind ir.PrimitiveKind) bool { return entriesAre(entries, primitiveKind) }
		return primitiveRoot(enumValueType(schema, fits, primitive)), true
	}
	var out boundRoot
	for _, entry := range entries {
		out |= primitiveRoot(literalValueType(schema, entry.val))
	}
	return out, true
}

// valueSetNodeRoot returns the boundRoot of typeDef, the node a value set
// listing entries lowered to at site: an Enum's is its ValueType's, a union of
// literals' each Literal's, as site types its member (literalType), and the top
// type's, past the enum budget, the value itself.
func valueSetNodeRoot(loweringContext lowering.Ctx, site valueSetSite, typeDef ir.TypeDef, entries []enumEntry) boundRoot {
	switch node := typeDef.(type) {
	case *ir.Enum:
		return primitiveRoot(node.ValueType)
	case *ir.Union:
		var out boundRoot
		for _, entry := range entries {
			if entry.err == nil && !entry.isNull() {
				out |= primitiveRoot(site.memberSite(entry.at).literalType(loweringContext, entry.val))
			}
		}
		return out
	default:
		return rootIsValue
	}
}

// valueSetRootAt returns the boundRoot of the node the value set of
// refinementValue's position schema, written at pointer, lowers to, as its
// build types it, read from the source alone: an Enum's ValueType's
// (refinedValueType), and otherwise each member's as its set's own keywords
// type it (writtenSetRoot), as a union of literals' Literals are.
func valueSetRootAt(loweringContext lowering.Ctx, refinementValue refinement, schema *statement.Schema, pointer jsontext.Pointer) boundRoot {
	if primitive, typed := refinedValueType(loweringContext, refinementValue, schema, pointer).valueType(); typed {
		return primitiveRoot(primitive)
	}
	set := schema
	if entry, ok := valueSetPrincipal(refinementValue); ok {
		set = entry.schema.Schema
	}
	root, _ := writtenSetRoot(loweringContext, set)
	return root
}

// marksText reports whether r marks string instances as the text of a value of
// another kind or of a number.
func (r boundRoot) marksText() bool {
	return r&(rootTextOfValue|rootTextOfNumber) != 0
}

// ownKept returns the value bounds the Scalar a position builds over r keeps
// verbatim: beside a number written as its text every one, as none bounds the
// number its Constraints speak of, beside another value's text its length and
// pattern, and beside a number carrying another value its numeric bounds.
func (r boundRoot) ownKept() keySet {
	if r&rootTextOfNumber != 0 {
		return keySetOf(valueConstraintKeywords...)
	}
	var out keySet
	if r&rootTextOfValue != 0 {
		out |= textBoundKeys
	}
	if r&rootNumberOfValue != 0 {
		out |= numericBoundKeys
	}
	return out
}

// heldKept returns the value bounds a node or carrier over r, holding the
// bounds of the kinds admits, keeps verbatim itself: the length and pattern of
// text r marks, the numeric bounds of a number carrying another value, and of
// a number written as text its numeric bounds too where no number instance
// takes them.
func (r boundRoot) heldKept(admits kindSet) keySet {
	var out keySet
	if r.marksText() {
		out |= textBoundKeys
	}
	if r&rootNumberOfValue != 0 || r&rootTextOfNumber != 0 && admits&kindNumber == 0 {
		out |= numericBoundKeys
	}
	return out
}

// heldTakes returns the kinds of admits whose bounds a holder over r holds:
// none of a kind r marks.
func (r boundRoot) heldTakes(admits kindSet) kindSet {
	if r.marksText() {
		admits &^= kindString
	}
	if r&rootNumberOfValue != 0 {
		admits &^= kindNumber
	}
	return admits
}

// boundRootOf returns the boundRoot of the instances the position schema
// admits, read off every schema its reading takes in, its $ref's target and
// its conjuncts and branches among them, from their schemas, so it holds where
// a referent's node is not built yet (admission). Where schema and its inline
// entries write no bound (writesBound), nothing asks, and it reads as the
// value.
func boundRootOf(loweringContext lowering.Ctx, schema *statement.Schema) boundRoot {
	if !stated(schema) || !writesBound(loweringContext, schema) {
		return rootIsValue
	}
	return admissionOf(loweringContext, loweringContext.Statements().Read(schema)).admitted.root
}

// valuePrimitives are the shared primitives whose value a string is the text
// of: an instant, a date, a time, a duration, a url and a uuid.
var valuePrimitives = []ir.PrimitiveKind{
	ir.PrimitiveDate, ir.PrimitiveTime, ir.PrimitiveDatetime, ir.PrimitiveDatetimeOffset, ir.PrimitiveDuration,
	ir.PrimitiveURL, ir.PrimitiveUUID,
}

// targetRootOf returns the boundRoot of a position schema lowered to target, a
// reference: that of the shared primitive it names, as the lowering selected
// it whichever conjunct wrote the format, and for any other node what the
// schemas read say (boundRootOf).
func targetRootOf(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef) boundRoot {
	if slices.ContainsFunc(valuePrimitives, func(primitiveKind ir.PrimitiveKind) bool { return target.Target == ir.PrimitiveTypeID(primitiveKind) }) {
		return rootTextOfValue
	}
	return boundRootOf(loweringContext, schema)
}

// writtenKept returns the value bounds of keys schema writes, in
// valueConstraintKeywords order.
func writtenKept(schema *statement.Schema, keys keySet) []string {
	return slices.DeleteFunc(declaredConstraints(schema), func(keyword string) bool { return !keys.has(keyword) })
}

// boundsNone completes a report of keyword, a bound kept beside a kind r
// marks: what it bounds, and why the node's Constraints, which speak of the
// value, hold none of it.
func (r boundRoot) boundsNone(keyword string) string {
	switch {
	case r&rootNumberOfValue != 0 && numericBoundKeys.has(keyword):
		return " bounds the number a value of another kind is written as, not the value its Constraints speak of: " +
			"a bound binds only the kind its node's value is"
	case r&rootTextOfNumber != 0:
		return " bounds no number written as text, whose Constraints speak of the number: a length or a pattern bounds " +
			"the text, and any other bound no string instance"
	default:
		return " bounds the text a value of another kind is written as, not the value its Constraints speak of: " +
			"a keyword of the text binds only text"
	}
}

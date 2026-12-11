// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// boundRoot marks each kind whose instances at a node are the written form of a
// value of another kind, as the root its chain ends on reads them
// (docs/ir/constraints.md#constraints). A bound binds only the kind its node's
// value is, so a holder keeps verbatim a bound of a marked kind.
type boundRoot uint16

// rootIsValue marks no kind: every string and number instance is the value
// itself.
const rootIsValue boundRoot = 0

const (
	// rootTextOfValue marks string instances that are the text of a value of
	// another kind, such as an instant or bytes written as base64.
	rootTextOfValue boundRoot = 1 << iota
	// rootTextOfNumber marks string instances that are a number's text.
	rootTextOfNumber
	// rootNumberOfValue marks number instances that are the written form of a
	// value of another kind: an instant's seconds since the epoch.
	rootNumberOfValue
	// Kind bits recording which IR value kind(s) the text or number encodes,
	// so unhomed-construct diagnostics name the kind rather than saying "a
	// value of another kind".
	rootKindDate
	rootKindTime
	rootKindDatetime
	rootKindDatetimeOffset
	rootKindDuration
	rootKindURL
	rootKindUUID
	rootKindBytes
)

// rootKindEntry pairs one IR primitive kind bit with its diagnostic name.
type rootKindEntry struct {
	bit  boundRoot
	kind ir.PrimitiveKind
}

// rootKindEntries lists every non-string, non-number value kind a boundRoot
// carries, in deterministic diagnostic order.
var rootKindEntries = []rootKindEntry{
	{rootKindBytes, ir.PrimitiveBytes},
	{rootKindDate, ir.PrimitiveDate},
	{rootKindTime, ir.PrimitiveTime},
	{rootKindDatetime, ir.PrimitiveDatetime},
	{rootKindDatetimeOffset, ir.PrimitiveDatetimeOffset},
	{rootKindDuration, ir.PrimitiveDuration},
	{rootKindURL, ir.PrimitiveURL},
	{rootKindUUID, ir.PrimitiveUUID},
}

// rootKindBits maps each encoded IR primitive kind to its boundRoot kind bit.
var rootKindBits = map[ir.PrimitiveKind]boundRoot{
	ir.PrimitiveBytes:          rootKindBytes,
	ir.PrimitiveDate:           rootKindDate,
	ir.PrimitiveTime:           rootKindTime,
	ir.PrimitiveDatetime:       rootKindDatetime,
	ir.PrimitiveDatetimeOffset: rootKindDatetimeOffset,
	ir.PrimitiveDuration:       rootKindDuration,
	ir.PrimitiveURL:            rootKindURL,
	ir.PrimitiveUUID:           rootKindUUID,
}

// rootKindBit returns the kind bit for primitive, or 0 if primitive is not one
// of the encoded value kinds.
func rootKindBit(primitive ir.PrimitiveKind) boundRoot {
	return rootKindBits[primitive]
}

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
// content writing the contentEncoding beside it. Bytes no encoding writes are
// their own value: a length counts their octets.
func shapeBoundRoot(content *statement.Schema, typeName statement.JSONSchemaTypeName, shape scalarShape) boundRoot {
	switch {
	case typeName == statement.KindInteger || typeName == statement.KindNumber:
		if shape.wire != nil {
			return rootNumberOfValue | rootKindBit(shape.base)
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
		return rootTextOfValue | rootKindBit(shape.base)
	}
}

// settledRoot returns the boundRoot of the node the reading a, of the
// statement whose own schema is own, lowers to. It reads the format and the
// contentEncoding whichever conjunct writes each, as the build does
// (contentConjuncts).
func (a admitted) settledRoot(own *statement.Schema) boundRoot {
	if a.fixed || !a.typed {
		return a.marks
	}
	return a.marks | formRoot(cmp.Or(a.content, own), a.settledFormat(), a.types)
}

// settledFormat returns the format the Scalar a's conjunction lowers to takes,
// chosen as formatConjunct chooses one among conjuncts.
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

// formRoot returns the boundRoot of the Scalars a schema of the types kinds
// names lowers to with format, content writing the contentEncoding, each type
// taking the format its variant would (variantFormat).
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

// primitiveRoot returns the boundRoot of a value an Enum's ValueType or a
// Literal types as primitive.
func primitiveRoot(primitive ir.PrimitiveKind) boundRoot {
	if slices.Contains(valuePrimitives, primitive) {
		return rootTextOfValue | rootKindBit(primitive)
	}
	return rootIsValue
}

// writtenSetRoot returns the boundRoot of the node the value set schema writes
// lowers to, as schema's own keywords type it, and false where it writes none
// or a member converts to no value (valueSet). A conjunct's format narrowing the
// ValueType is read by a reader of a reference to the set (referentRoot).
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
// listing entries lowered to at site.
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
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return rootIsValue
}

// valueSetRootAt returns the boundRoot of the node the value set of
// refinementValue's position schema, written at pointer, lowers to, read from
// the source alone as its build types it.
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
// verbatim. Beside a number written as text it keeps every one: none bounds the
// number its Constraints speak of.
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
// bounds of the kinds admits, keeps verbatim itself. A number written as text
// keeps its numeric bounds only where no number instance takes them.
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
// admits, read from the schemas its reading takes in (admission), so it holds
// before a referent's node is built. Where schema writes no bound
// (writesBound), nothing asks, and it reads as the value.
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

// targetRootOf returns the boundRoot of a position schema lowered to target. A
// shared primitive is read off target, as the lowering selected it whichever
// conjunct wrote the format.
func targetRootOf(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef) boundRoot {
	for _, primitiveKind := range valuePrimitives {
		if target.Target == ir.PrimitiveTypeID(primitiveKind) {
			return rootTextOfValue | rootKindBit(primitiveKind)
		}
	}
	return boundRootOf(loweringContext, schema)
}

// writtenKept returns the value bounds of keys schema writes, in
// valueConstraintKeywords order.
func writtenKept(schema *statement.Schema, keys keySet) []string {
	return slices.DeleteFunc(declaredConstraints(schema), func(keyword string) bool { return !keys.has(keyword) })
}

// valueKindPhrase names the IR value kind(s) recorded on r for unhomed-construct
// reports.
func (r boundRoot) valueKindPhrase() string {
	var names []string
	for _, entry := range rootKindEntries {
		if r&entry.bit != 0 {
			names = append(names, string(entry.kind))
		}
	}
	return "a " + strings.Join(names, " or ") + " value"
}

// boundsNone completes a report of keyword, a bound kept beside a kind r
// marks: what it bounds, naming the encoded value kind, and why the node's
// Constraints, which speak of the value, hold none of it.
func (r boundRoot) boundsNone(keyword string) string {
	switch {
	case r&rootNumberOfValue != 0 && numericBoundKeys.has(keyword):
		return " bounds the number " + r.valueKindPhrase() + " is written as, not the value its Constraints speak of: " +
			"a bound binds only the kind its node's value is"
	case r&rootTextOfNumber != 0:
		return " bounds no number written as text, whose Constraints speak of the number: a length or a pattern bounds " +
			"the text, and any other bound no string instance"
	default:
		return " bounds the text " + r.valueKindPhrase() + " is written as, not the value its Constraints speak of: " +
			"a keyword of the text binds only text"
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// kindSet is a set of JSON instance kinds, the one type the applies-to table
// (typeformat.InstanceKindsKeywordAppliesTo) and the lowering name them by. An
// integer and a number with a fraction are two kinds, since `integer` admits
// one of them and `number` both.
type kindSet = typeformat.JSONInstanceKinds

const (
	kindString   = typeformat.InstanceString
	kindInteger  = typeformat.InstanceInteger
	kindFraction = typeformat.InstanceFraction
	kindBoolean  = typeformat.InstanceBoolean
	kindArray    = typeformat.InstanceArray
	kindObject   = typeformat.InstanceObject
	kindNull     = typeformat.InstanceNull

	kindNumber = kindInteger | kindFraction
	kindAny    = typeformat.EveryInstanceKind
)

// kindCount counts the kinds of kinds, null aside, a number one kind whether
// integer or not.
func kindCount(kinds kindSet) int {
	count := 0
	for _, kind := range []kindSet{kindObject, kindArray, kindString, kindNumber, kindBoolean} {
		if kinds&kind != 0 {
			count++
		}
	}
	return count
}

// typeNameKinds pairs each `type` word with the instance kind merge names it
// by and the kinds it admits.
var typeNameKinds = []struct {
	typeName schemaast.JSONSchemaTypeName
	instance merge.JSONInstanceType
	kinds    kindSet
}{
	{schemaast.KindString, merge.InstanceString, kindString},
	{schemaast.KindInteger, merge.InstanceInteger, kindInteger},
	{schemaast.KindNumber, merge.InstanceNumber, kindNumber},
	{schemaast.KindBoolean, merge.InstanceBoolean, kindBoolean},
	{schemaast.KindArray, merge.InstanceArray, kindArray},
	{schemaast.KindObject, merge.InstanceObject, kindObject},
	{schemaast.KindNull, merge.InstanceNull, kindNull},
}

// kindsOfTypeName returns the kinds a `type` member admits, and none for a
// spelling no schema defines.
func kindsOfTypeName(jsonSchemaTypeName schemaast.JSONSchemaTypeName) kindSet {
	for _, row := range typeNameKinds {
		if row.typeName == jsonSchemaTypeName {
			return row.kinds
		}
	}
	return 0
}

// instanceKinds returns the kinds an instance of kind may be, none for the
// null, which a reader of what a schema admits leaves to nulls.
func instanceKinds(kind merge.JSONInstanceType) kindSet {
	for _, row := range typeNameKinds {
		if row.instance == kind && kind != merge.InstanceNull {
			return row.kinds
		}
	}
	return 0
}

// kindsOfTypeNameOrString returns the kinds a schema writing the `type` word
// typeName alone lowers to: those typeName names, and for a word no dialect
// defines the string its scalar lowers over (baseForType), so a conjunct
// writing it admits what the same schema written alone does.
func kindsOfTypeNameOrString(typeName schemaast.JSONSchemaTypeName) kindSet {
	if kinds := kindsOfTypeName(typeName); kinds != 0 {
		return kinds
	}
	return kindString
}

// kindOfValue returns the JSON kind of value (typeformat.KindsOfValue): a
// symbol and bytes are the text they spell, and a reference, a constructor and
// a non-finite number are no JSON instance's value.
func kindOfValue(value ir.Value) kindSet {
	switch value.Kind {
	case ir.ValueSymbol, ir.ValueBytes:
		return kindString
	case ir.ValueNull, ir.ValueBool, ir.ValueString, ir.ValueNumber, ir.ValueList, ir.ValueObject:
		kinds, _ := typeformat.KindsOfValue(value)
		return kinds
	case ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN, ir.ValueReference, ir.ValueConstructor:
		return 0
	default:
		return 0
	}
}

// everyKindButNull is what a schema writing no `type` admits, null aside: nulls
// is the one reading of null, so a set here holds no kindNull, and its zero is
// a schema writing `type: "null"`.
const everyKindButNull = kindAny &^ kindNull

// kindWords spells the members of a kindSet in the order a diagnostic lists
// them. A number holds an integer and a number with a fraction, so it is
// spelled before either: each is named only where the other is not left
// beside it, the second as no type names it.
var kindWords = []struct {
	kinds kindSet
	word  string
}{
	{kindObject, string(schemaast.KindObject)},
	{kindArray, string(schemaast.KindArray)},
	{kindString, string(schemaast.KindString)},
	{kindNumber, string(schemaast.KindNumber)},
	{kindInteger, string(schemaast.KindInteger)},
	{kindFraction, "number that is no integer"},
	{kindBoolean, string(schemaast.KindBoolean)},
}

// instanceWords spells kindMask, a set of instance types, for a diagnostic.
func instanceWords(kindMask kindSet) string {
	if kindMask == 0 {
		return string(schemaast.KindNull)
	}
	out := make([]string, 0, len(kindWords))
	for _, w := range kindWords {
		if kindMask&w.kinds == w.kinds {
			out = append(out, w.word)
			kindMask &^= w.kinds
		}
	}
	return strings.Join(out, " or ")
}

// declaredInstanceTypes is the set schema's own `type` keyword states. A schema
// writing none excludes nothing, whatever else it writes: `properties` alone
// constrains objects and admits a string. A word no dialect defines, which load
// reports, excludes nothing in this reading; the kinds a conjunction admits
// read it as its scalar lowers (kindsOfTypeNameOrString).
func declaredInstanceTypes(schema *schemaast.Schema) kindSet {
	declared := schema.Types()
	if len(declared) == 0 {
		return everyKindButNull
	}
	var out kindSet
	for _, typeName := range declared {
		kinds := kindsOfTypeName(typeName)
		if kinds == 0 {
			kinds = everyKindButNull
		}
		out |= kinds &^ kindNull
	}
	return out
}

// kindsOfTypeNameOrAny returns the kinds typeName, one type a type array lists,
// admits, and every kind but null for a spelling no dialect defines, as
// declaredInstanceTypes reads one.
func kindsOfTypeNameOrAny(typeName schemaast.JSONSchemaTypeName) kindSet {
	if kinds := kindsOfTypeName(typeName) &^ kindNull; kinds != 0 {
		return kinds
	}
	return everyKindButNull
}

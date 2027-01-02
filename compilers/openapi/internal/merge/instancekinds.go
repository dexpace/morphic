// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/v2"
	"maps"

	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// instanceKindsOf is the set of JSON instance kinds a value of kind may be,
// the one conversion between the two readings: a number is an integer or one
// with a fraction, and every other kind, the null among them, is its own.
func instanceKindsOf(kind JSONInstanceType) typeformat.JSONInstanceKinds {
	switch kind {
	case InstanceString:
		return typeformat.InstanceString
	case InstanceInteger:
		return typeformat.InstanceInteger
	case InstanceNumber:
		return typeformat.InstanceInteger | typeformat.InstanceFraction
	case InstanceBoolean:
		return typeformat.InstanceBoolean
	case InstanceArray:
		return typeformat.InstanceArray
	case InstanceObject:
		return typeformat.InstanceObject
	default:
		return typeformat.InstanceNull
	}
}

// primitiveKinds is the set of JSON instance kinds a value of primitiveKind
// may be (primitiveInstance), every kind for the top type.
func primitiveKinds(primitiveKind ir.PrimitiveKind) typeformat.JSONInstanceKinds {
	if primitiveKind == ir.PrimitiveAny {
		return typeformat.EveryInstanceKind
	}
	return instanceKindsOf(primitiveInstance(primitiveKind))
}

// scalarKinds is the set of JSON instance kinds the values of scalar are:
// those of the type they are instances of (instanceTypeOf, registry.kindOf), every kind
// where the walk reads none.
func (r registryReader) scalarKinds(scalar *ir.Scalar) typeformat.JSONInstanceKinds {
	if scalar.Base == nil {
		return typeformat.EveryInstanceKind
	}
	kind, ok := r.kindOf(ir.TypeRef{Target: instanceTypeOf(r.lookup, scalar)})
	if !ok {
		return typeformat.EveryInstanceKind
	}
	return primitiveKinds(kind.primitive)
}

// saysNothingBeside reports whether the entry kept under key applies to none of
// kinds, so it is no part of an answer on what a node holding it admits
// against a node of those kinds
// (docs/compilers/openapi.md#allof-redeclared-property).
func saysNothingBeside(key string, entry ir.UnmodeledEntry, kinds typeformat.JSONInstanceKinds) bool {
	keyword, _ := unmodeled.EntryKeyword(key)
	return typeformat.InstanceKindsKeywordAppliesTo(keyword, entry.Value)&kinds == 0
}

// judgedAgainst returns the entries of keptMap judgedEntries reads, less
// each saying nothing beside kinds. It writes to no map it was given.
func judgedAgainst(keptMap ir.Unmodeled, kinds typeformat.JSONInstanceKinds) ir.Unmodeled {
	judged := judgedEntries(keptMap)
	var out ir.Unmodeled
	for key, entry := range judged {
		if saysNothingBeside(key, entry, kinds) {
			if out == nil {
				out = maps.Clone(judged)
			}
			delete(out, key)
		}
	}
	if out == nil {
		return judged
	}
	return out
}

// formatIntersectionKind returns the primitive typeDef intersects the bare kind
// bareKind at, and false where it intersects none: typeDef is an alias of the
// top type keeping only a format bareKind's JSON type pairs with in the format
// table, so `{format: uuid}` beside `string` intersects at `uuid`.
func formatIntersectionKind(lookup ir.TypeLookup, typeDef ir.TypeDef, bareKind ir.PrimitiveKind) (ir.PrimitiveKind, bool) {
	scalar, ok := typeDef.(*ir.Scalar)
	if !ok || scalar.Base == nil || scalar.Encoding != nil || scalar.Constraints != nil {
		return "", false
	}
	formatKey := unmodeled.EntryKey("", "format")
	base, held := lookup(scalar.Base.Target)
	entry, kept := scalar.Unmodeled[formatKey]
	jsonType, typed := bareJSONType(bareKind)
	if !held || !isTop(base) || !kept || !typed {
		return "", false
	}
	kinds := primitiveKinds(bareKind)
	for key, other := range scalar.Unmodeled {
		if key != formatKey && !saysNothingBeside(key, other, kinds) {
			return "", false
		}
	}
	var format string
	if saysNothingBeside(formatKey, entry, kinds) || json.Unmarshal(entry.Value, &format) != nil {
		return "", false
	}
	return typeformat.Lookup(jsonType + "/" + format)
}

// bareJSONType returns the JSON type the bare kind primitiveKind is written
// as, the type a format table row pairs a format with, and false for a kind
// no row is written on bare.
func bareJSONType(primitiveKind ir.PrimitiveKind) (string, bool) {
	if primitiveKind == ir.PrimitiveString {
		return "string", true
	}
	if primitiveKind == ir.PrimitiveInteger {
		return "integer", true
	}
	if primitiveKind == ir.PrimitiveNumber {
		return "number", true
	}
	return "", false
}

// formatIntersection returns the node alias, an alias of the top type keeping a
// format, intersects bare at (formatIntersectionKind): alias over the
// primitive the format pairs bare's type with, which then holds the format.
// It is false where the two intersect at none.
func (b *builder) formatIntersection(alias *ir.Scalar, bare *ir.Primitive) (ir.TypeDef, bool) {
	intersected, ok := formatIntersectionKind(b.reports.merger.resolve, alias, bare.PrimitiveKind)
	if !ok {
		return nil, false
	}
	target := ir.PrimitiveTypeID(intersected)
	if !b.dry {
		target = b.reports.merger.Context.Primitive(intersected)
	}
	out := *alias
	out.Base = &ir.TypeRef{Target: target}
	out.Unmodeled = maps.Clone(alias.Unmodeled)
	delete(out.Unmodeled, unmodeled.EntryKey("", "format"))
	if len(out.Unmodeled) == 0 {
		out.Unmodeled = nil
	}
	return &out, true
}

// boundKinds is the set of JSON instance kinds the bounds constraints holds
// apply to, none for nil: those each keyword it sets binds
// (keywordBoundKinds), and an array's for UniqueItems, which is no keyword.
func boundKinds(constraints *ir.Constraints) typeformat.JSONInstanceKinds {
	if constraints == nil {
		return 0
	}
	var kinds typeformat.JSONInstanceKinds
	if constraints.UniqueItems {
		kinds |= typeformat.InstanceArray
	}
	for keyword := range ir.ConstraintKeywords() {
		if constraints.SetsKeyword(keyword) {
			kinds |= keywordBoundKinds(keyword)
		}
	}
	return kinds
}

// instanceValues holds a value of each JSON instance kind, one integer and one
// number with a fraction among them.
var instanceValues = [...]ir.Value{
	{Kind: ir.ValueString}, {Kind: ir.ValueNumber, Number: "0"}, {Kind: ir.ValueNumber, Number: "0.5"},
	{Kind: ir.ValueBool}, {Kind: ir.ValueList}, {Kind: ir.ValueObject}, {Kind: ir.ValueNull},
}

// keywordBoundKinds is the set of JSON instance kinds keyword binds, as
// ir.ConstraintKeyword.AppliesTo reads it: the kind (typeformat.KindsOfValue) of
// each of instanceValues it binds.
func keywordBoundKinds(keyword ir.ConstraintKeyword) typeformat.JSONInstanceKinds {
	var kinds typeformat.JSONInstanceKinds
	for _, value := range instanceValues {
		if keyword.AppliesTo(value.Kind) {
			valueKinds, _ := typeformat.KindsOfValue(value)
			kinds |= valueKinds
		}
	}
	return kinds
}

// typeKinds is the set of JSON instance kinds the values of ref, naming
// typeDef, are, every kind for a type it reads no kind of.
func (r registryReader) typeKinds(ref ir.TypeRef, typeDef ir.TypeDef) typeformat.JSONInstanceKinds {
	if kind, ok := r.kindOf(ref); ok {
		return primitiveKinds(kind.primitive)
	}
	end := r.unaliased(typeDef)
	if literal, ok := end.(*ir.Literal); ok {
		if kinds, isInstance := typeformat.KindsOfValue(literal.Value); isInstance {
			return kinds
		}
		return typeformat.EveryInstanceKind
	}
	kind := instanceKind(end)
	if kind == ir.KindModel {
		return typeformat.InstanceObject
	}
	if kind == ir.KindList {
		return typeformat.InstanceArray
	}
	return typeformat.EveryInstanceKind
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// lowerTypeArrayUnion hoists a multi-typed schema (e.g. type: [string,
// integer]) as an untagged union with one variant per declared type, exclusive
// unless two of them overlap (typesDisjoint). A type array asks for one of its
// types, not for exactly one, so overlapping variants must not exclude each
// other; with an integer width, integer and number name the same primitive, and
// the two variants stay, for an emitter to keep apart
// (docs/emitters/targets/go/unions.md). The Union is placed where placement
// says, each variant under it (typeVariantAt), reading schema where it is
// written, at pointer.
func lowerTypeArrayUnion(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer, list typeArray,
	placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	var variantCloses bool
	listedKinds := list.types
	at := placement.pointer(pointer)
	built := internNode(loweringContext, types, at, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		list.flattenedEntries = placement.flattenedEntries(loweringContext, schema, pointer)
		list.keptWholeByPosition = placement.keptWhole(loweringContext, pointer)
		list.objectConjuncts = objectConjunctsBeside(loweringContext, schema, pointer, placement.position, placement.positionPointer)
		var read keySet
		variants := make([]ir.Variant, 0, len(listedKinds))
		for i, variantKind := range listedKinds {
			vb, shared, vDiags := lowerTypeVariant(loweringContext, types, depth, schema, pointer, typeVariantAt(at, i), variantKind, list)
			read |= vb.read | shared
			variantCloses = variantCloses || vb.closesAfterComposition
			diags = append(diags, vDiags...)
			variants = append(variants, ir.Variant{
				Name: compilerkit.NamingHint(string(variantKind)),
				Type: ir.TypeRef{Target: vb.id},
			})
		}
		return &ir.Union{
			TypeCommon: common,
			Variants:   variants,
			Exclusive:  typesDisjoint(listedKinds),
			Closed:     true,
		}, read
	})
	if built.node != nil {
		built.closesAfterComposition = variantCloses
	}
	return built, diags
}

// typeArray is what every variant of one type array reads beside its schema:
// the types it lists, the flattened entries of the position it is written at,
// and whether an object or array variant's build marks kind-inference
// (lowerTypeList).
type typeArray struct {
	types            []schemaast.JSONSchemaTypeName
	flattenedEntries []annotation.FlattenedAllOfEntry
	// inferred marks object and array variants with the kind-inference policy.
	inferred bool
	// keptWholeByPosition says the position keeps the principal writing the list
	// whole, so a variant keeps none of its bounds verbatim
	// (nodePlacement.keptWholeByPosition).
	keptWholeByPosition bool
	// objectConjuncts are the conjuncts beside the list whose members its
	// object variant composes (objectConjunctsBeside).
	objectConjuncts []objectConjunct
}

// listComposesMembers reports whether the type list refined lowers
// position by, the inline principal's or else position's own, lists an object
// whose variant composes what the conjuncts beside it write of key, a
// `properties` or a `required` (objectConjunctsBeside).
func listComposesMembers(loweringContext schemactx.Context, refined refinement, position *schemaast.Schema, key string) bool {
	if key != "properties" && key != "required" {
		return false
	}
	conjunctSchema := position
	if principal := refined.principal; principal != nil && principal.schema.Ref == nil {
		conjunctSchema = principal.schema.Schema
	}
	types := typingOf(loweringContext, conjunctSchema).types
	return len(types) > 1 && slices.Contains(types, schemaast.KindObject)
}

// objectConjunct is a conjunct beside a type list, schema written at at, whose
// properties and required list the list's object variant composes.
type objectConjunct struct {
	schema *schemaast.Schema
	at     jsontext.Pointer
}

// objectConjunctsBeside returns the conjuncts of the type list schema writes at
// pointer that write object members: the position holding it as an entry, where
// placement names one, and the inline entries of the position's allOf but the
// list's own, each as its flat twin would merge them, by kind
// (docs/compilers/openapi.md#type-arrays).
func objectConjunctsBeside(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, position *schemaast.Schema, positionPointer jsontext.Pointer) []objectConjunct {
	at := pointer
	var out []objectConjunct
	if position != nil {
		at = positionPointer
		out = append(out, objectConjunct{schema: position, at: positionPointer})
	} else {
		position = schema
	}
	for _, entry := range allOfEntries(loweringContext, position, at).entries {
		if entry.schema.Ref == nil && entry.schema.Schema != schema {
			out = append(out, objectConjunct{schema: entry.schema.Schema, at: entry.pointer})
		}
	}
	return slices.DeleteFunc(out, func(objectConjunct objectConjunct) bool {
		keywords := objectConjunct.schema.ObjectKeywords()
		return len(keywords.Properties) == 0 && len(keywords.Required) == 0
	})
}

// typeVariantAt is where the variant of index i of the type list a position
// at at writes sits, which no source pointer names: its node's own
// pointer, for every reader minting or naming the variant.
func typeVariantAt(at jsontext.Pointer, i int) jsontext.Pointer {
	return jsonpointer.Append(at, "type", strconv.Itoa(i))
}

// lowerTypeVariant lowers the variant of schema's type array that typeName
// names, at at, reading schema where it is written, at pointer, as lowerTyped
// lowers typeName alone, but for what applies to another listed type
// (docs/compilers/openapi.md#type-arrays). An object variant holds no
// discriminator, which no $ref or mapping can name it by. A variant reads, of
// schema and list's flattened entries, the value bounds of the kinds of
// typeName the position admits (boundKinds), an array one the collection
// bounds. A scalar one holding them, the format or the content vocabulary is a
// Scalar, else the shared primitive, returning what it read.
func lowerTypeVariant(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer, at jsontext.Pointer, typeName schemaast.JSONSchemaTypeName,
	list typeArray,
) (builtPosition, keySet, []ir.Diagnostic) {
	takes := kindsOfTypeNameOrAny(typeName) & boundKinds(loweringContext, schema)
	contentConjuncts := contentConjuncts(schema, pointer, list.flattenedEntries)
	content := contentConjuncts.encoding.Node
	variantHomes := typeHome(contentConjuncts, typeName, list.types, takes)
	switch typeName {
	case schemaast.KindObject:
		built, diags := lowerModelAt(loweringContext, types, depth, schema, pointer, at, leavesDiscriminator, takes, list.flattenedEntries, list.objectConjuncts)
		if list.inferred && built.node != nil {
			markKindInferred(built.node)
		}
		return built, 0, diags
	case schemaast.KindArray:
		built, diags := lowerArray(loweringContext, types, depth, schema, pointer, nil, at, list.flattenedEntries, variantHomes.collection)
		if list.inferred && built.node != nil {
			markKindInferred(built.node)
		}
		return built, 0, diags
	default:
		shape := scalarShapeOf(content, typeName, variantFormat(writtenFormat(formatConjunct(schema, "", list.flattenedEntries).Node), typeName, list.types))
		shape.shared = shape.shared && !flattenedEntryWritesContent(typeName, list.flattenedEntries)
		if shape.shared && !statesBounds(loweringContext, schema, list.flattenedEntries, pointer, variantHomes) {
			return builtPosition{id: types.PrimitiveID(shape.base)}, shape.read, nil
		}
		var text textBoundIntersection
		if variantHomes.otherText != 0 && !list.keptWholeByPosition {
			text = intersectTextBounds(loweringContext, schema, list.flattenedEntries, variantHomes.otherText)
			variantHomes.textYields = text.yields
		}
		built, diags := hoistScalar(loweringContext, types, depth, schema, shape, takesContent(kindsOfTypeNameOrAny(typeName)), variantHomes, list.flattenedEntries, pointer, nodePlacement{positionPointer: at, keptWholeByPosition: list.keptWholeByPosition})
		if built.node != nil {
			// A variant carrying text of another kind keeps the value its list and
			// flattened entries intersect in, as one written flat keeps the list's own.
			diags = append(diags, text.keep(loweringContext, &built.node.Common().Unmodeled, schema, list.flattenedEntries, pointer, variantHomes.root)...)
		}
		return built, 0, diags
	}
}

// variantFormat returns format, the one a type array's node takes, for its
// variant of type typeName among types: the format where it pairs with
// typeName, or with no listed type, since nothing then says which type it
// describes, and a format validates only the instances of the types it is
// defined for (JSON Schema Validation 2020-12 §7.1); none where it pairs with
// another listed type.
func variantFormat(format string, typeName schemaast.JSONSchemaTypeName, types []schemaast.JSONSchemaTypeName) string {
	if format == "" || pairs(typeName, format) {
		return format
	}
	if slices.ContainsFunc(types, func(jsonSchemaTypeName schemaast.JSONSchemaTypeName) bool { return pairs(jsonSchemaTypeName, format) }) {
		return ""
	}
	return format
}

// pairs reports whether format pairs with typeName: typeformat.Lookup lists the
// pairing, or typeformat.LookupEncoded does, as it does byte beside a string.
func pairs(typeName schemaast.JSONSchemaTypeName, format string) bool {
	key := string(typeName) + "/" + format
	_, listed := typeformat.Lookup(key)
	_, encoded := typeformat.LookupEncoded(key)
	return listed || encoded
}

// statesBounds reports whether schema or one of flattenedEntries, read at
// pointer, writes a value bound a reader of the kinds homes.value names holds:
// one ConstraintsOf reads into a field or keeps, as an empty pattern or a
// keyword written null is not; or one the Scalar keeps verbatim, its value
// text of another kind (homes.otherText). It reads apart from the node, so
// what it reads is reported where hoistScalar reads it.
func statesBounds(loweringContext schemactx.Context, schema *schemaast.Schema, flattenedEntries []annotation.FlattenedAllOfEntry, pointer jsontext.Pointer, homes boundHomes) bool {
	keepsText := func(conjunctSchema *schemaast.Schema) bool {
		return len(writtenKept(conjunctSchema, homes.otherText)) > 0
	}
	if keepsText(schema) || slices.ContainsFunc(flattenedEntries, func(flattenedEntry annotation.FlattenedAllOfEntry) bool { return keepsText(flattenedEntry.Node) }) {
		return true
	}
	var kept ir.Unmodeled
	cons, _ := ConstraintsOf(loweringContext, &kept, schema, flattenedEntries, pointer, homes.value)
	return cons != nil || len(kept) > 0
}

// typesDisjoint reports whether no instance has two of types. A type listed
// twice overlaps itself, and JSON's types are otherwise disjoint but for one
// pair: every integer is a number.
func typesDisjoint(types []schemaast.JSONSchemaTypeName) bool {
	if len(slices.Compact(slices.Sorted(slices.Values(types)))) != len(types) {
		return false
	}
	return !slices.Contains(types, schemaast.KindInteger) || !slices.Contains(types, schemaast.KindNumber)
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// aboutPair is the message of a report at decls[passedOver], written at
// passedOverAt, about a field it and the declaration written at chosenPlace
// give otherwise: the field, the two places, the chosen one's first, what they
// give (gives), what the field took of the first (chosenWhat), and what becomes
// of the second (declaration.keptAs). It names no model: every model composing
// the two draws it alike, and the run names them as it says it once
// (ReportOnce).
func aboutPair(fieldFold *fieldFold, passedOver declarationIndex, passedOverAt, chosenPlace ir.Provenance, gives, chosenWhat string) string {
	return fmt.Sprintf("field %q: %s and %s %s; kept %s, and the second %s", fieldFold.merged.WireName,
		placeName(fieldFold.g.Sources, chosenPlace, passedOverAt.Source), placeName(fieldFold.g.Sources, passedOverAt, passedOverAt.Source), gives, chosenWhat,
		fieldFold.decls[passedOver].keptAs())
}

// listed joins names as a sentence lists them: "A", "A and B", "A, B and C".
func listed(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// typeNamed is how a report names the type id refers to, as an author wrote
// it, never by its ID, which no author wrote and pruning may remove: by the
// name its source gives it (sourceNamed), or else by that of what its alias
// chain ends in (registry.unaliased), or else by that end's kind in words
// (kindInWords). One reg does not hold is "a type".
func typeNamed(reg registryReader, id ir.TypeID) string {
	typeDef, held := reg.resolve(id)
	if !held || ir.IsNilTypeDef(typeDef) {
		return "a type"
	}
	if name, named := sourceNamed(typeDef); named {
		return name
	}
	end := reg.unaliased(typeDef)
	if name, named := sourceNamed(end); named {
		return name
	}
	return kindInWords(end)
}

// sourceNamed returns the name a report gives td where it has one: a
// primitive's kind, as `string`, or, quoted, the name the source gives a type
// it declares, as a component schema's key. An anonymous type has none.
func sourceNamed(typeDef ir.TypeDef) (string, bool) {
	if primitive, isPrimitive := typeDef.(*ir.Primitive); isPrimitive {
		return string(primitive.PrimitiveKind), true
	}
	typeCommon := typeDef.Common()
	if typeCommon.Anonymous || typeCommon.Name.Source == "" {
		return "", false
	}
	return strconv.Quote(typeCommon.Name.Source), true
}

// kindInWords names an anonymous type by its kind, as a reader of the schema
// would: "an object", "a list", "an enum". A primitive, which sourceNamed
// names, and an opaque scalar, which ends no alias chain in a kind, read as
// "a scalar".
func kindInWords(typeDef ir.TypeDef) string {
	switch typeDef.(type) {
	case *ir.Model:
		return "an object"
	case *ir.MapT:
		return "a map"
	case *ir.List:
		return "a list"
	case *ir.Tuple:
		return "a tuple"
	case *ir.Union:
		return "a union"
	case *ir.Enum:
		return "an enum"
	case *ir.Literal:
		return "a constant"
	case *ir.External:
		return "an external type"
	case *ir.Any:
		return "any value"
	default:
		return "a scalar"
	}
}

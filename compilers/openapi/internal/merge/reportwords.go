// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// aboutPair is the message of a report at decls[lost], written at lostAt,
// about a field it and decls[kept], written at keptAt, give otherwise: the
// field, the parts composing the two (composing), the two places, kept's
// first, what they give (gives), what the field kept of the first (keptWhat),
// and what becomes of the second (declaration.keptAs).
func aboutPair(f *folding, lost, kept int, lostAt, keptAt ir.Provenance, gives, keptWhat string) string {
	return fmt.Sprintf("field %q%s: %s and %s %s; kept %s, and the second %s", f.merged.WireName,
		composing(f, lostAt.Source, kept, lost), placeName(f.g.Sources, keptAt, lostAt.Source), placeName(f.g.Sources, lostAt, lostAt.Source),
		gives, keptWhat, f.decls[lost].keptAs())
}

// composing is what a report standing in the document in says of the parts
// the declarations decls index were composed from: " (composing B and C)",
// naming by its place each part an entry brings one of them from
// (composedEntry.target), once each in the order decls lists them. A
// declaration the model writes itself names none, and where none is brought,
// it is empty.
func composing(f *folding, in int, decls ...int) string {
	var parts []string
	for _, i := range decls {
		if f.decls[i].via == nil {
			continue
		}
		td, held := f.g.resolve(f.decls[i].via.target)
		if !held || ir.IsNilTypeDef(td) {
			continue
		}
		if name := placeName(f.g.Sources, td.Common().Provenance, in); !slices.Contains(parts, name) {
			parts = append(parts, name)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " (composing " + listed(parts) + ")"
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
func typeNamed(reg registry, id ir.TypeID) string {
	td, held := reg.resolve(id)
	if !held || ir.IsNilTypeDef(td) {
		return "a type"
	}
	if name, named := sourceNamed(td); named {
		return name
	}
	end := reg.unaliased(td)
	if name, named := sourceNamed(end); named {
		return name
	}
	return kindInWords(end)
}

// sourceNamed returns the name a report gives td where it has one: a
// primitive's kind, as `string`, or, quoted, the name the source gives a type
// it declares, as a component schema's key. An anonymous type has none.
func sourceNamed(td ir.TypeDef) (string, bool) {
	if primitive, isPrimitive := td.(*ir.Primitive); isPrimitive {
		return string(primitive.PrimitiveKind), true
	}
	typeCommon := td.Common()
	if typeCommon.Anonymous || typeCommon.Name.Source == "" {
		return "", false
	}
	return strconv.Quote(typeCommon.Name.Source), true
}

// kindInWords names an anonymous type by its kind, as a reader of the schema
// would: "an object", "a list", "an enum". A primitive, which sourceNamed
// names, and an opaque scalar, which ends no alias chain in a kind, read as
// "a scalar".
func kindInWords(td ir.TypeDef) string {
	switch td.(type) {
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

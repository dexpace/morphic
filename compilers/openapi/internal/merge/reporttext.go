// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// notePair marks declarations[passedOver] passed over and notes there, as an
// info, that it and declarations[chosen] give reportedField as gives says, and
// what the field takes, a format naming where the chosen one is written. It
// names the two places directly so the sentence reads one way regardless of
// declaration order, and names no model: every model composing the two draws
// it alike, and ReportOnce names them once. It returns the note for its caller
// to say what else it is.
func (reports *foldReports) notePair(passedOver, chosen declarationIndex, reportedField, gives, takes string) *note {
	reports.passedOver[passedOver] = true
	places, sources := reports.merger.places(), reports.merger.Sources
	at := fieldPlace(places, reports.declarations[passedOver], reportedField)
	chosenPlace := fieldPlace(places, reports.declarations[chosen], reportedField)
	chosenName, otherName := placeName(sources, chosenPlace, at.Source), placeName(sources, at, at.Source)
	diagnostic := diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, at, "field %q: %s and %s %s; chose %s; %s %s", reports.wireName,
		chosenName, otherName, gives, fmt.Sprintf(takes, chosenName), otherName, reports.declarations[passedOver].keptAs())
	diagnostic.Related = []ir.Related{{Role: ir.RelatedPrevailing, Provenance: chosenPlace}}
	reports.notes[passedOver] = append(reports.notes[passedOver], note{Diagnostic: diagnostic})
	return &reports.notes[passedOver][len(reports.notes[passedOver])-1]
}

// maxNamedEnumMembers bounds the members enumInWords lists when distinguishing
// two anonymous enums in a diagnostic.
const maxNamedEnumMembers = 3

// typePairNames returns how a diagnostic names chosenID and otherID together:
// each by typeNamed, or by its enum members where both would otherwise read
// identically as "an enum".
func typePairNames(registry registryReader, chosenID, otherID ir.TypeID) (string, string) {
	chosenName, otherName := typeNamed(registry, chosenID), typeNamed(registry, otherID)
	if chosenName == "an enum" && otherName == "an enum" {
		chosenDef, _ := registry.lookup(chosenID)
		otherDef, _ := registry.lookup(otherID)
		if firstEnum, secondEnum, ok := bothEnums(registry.unaliased(chosenDef), registry.unaliased(otherDef)); ok {
			return enumInWords(firstEnum), enumInWords(secondEnum)
		}
	}
	return chosenName, otherName
}

// enumInWords describes an anonymous enum by up to maxNamedEnumMembers of its
// member values so two disagreeing anonymous enums read distinctly.
func enumInWords(enum *ir.Enum) string {
	if len(enum.Members) == 0 {
		return "an empty enum"
	}
	limit := min(len(enum.Members), maxNamedEnumMembers)
	values := make([]string, 0, limit+1)
	for _, member := range enum.Members[:limit] {
		values = append(values, valueInWords(member.Value))
	}
	if len(enum.Members) > maxNamedEnumMembers {
		values = append(values, "...")
	}
	return "enum [" + strings.Join(values, ", ") + "]"
}

// FormatScalarValue formats a scalar ir.Value concisely for diagnostics:
// quoted strings and symbols, decimal numbers, booleans, and "null". It
// returns "", false for any non-scalar value kind.
func FormatScalarValue(value ir.Value) (string, bool) {
	switch value.Kind {
	case ir.ValueString, ir.ValueSymbol:
		return strconv.Quote(value.String), true
	case ir.ValueNumber:
		return string(value.Number), true
	case ir.ValueBool:
		return strconv.FormatBool(value.Bool), true
	case ir.ValueNull:
		return "null", true
	case ir.ValueBytes, ir.ValueList, ir.ValueObject, ir.ValueReference,
		ir.ValueConstructor, ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN:
	default:
	}
	return "", false
}

// valueInWords formats one enum member value concisely for a diagnostic.
func valueInWords(value ir.Value) string {
	if formatted, ok := FormatScalarValue(value); ok {
		return formatted
	}
	return string(value.Kind)
}

// typeNamed is how a report names the type id refers to, as an author wrote
// it, never by its ID, which no author wrote and pruning may remove: by its
// source name, or else by that of its alias chain's end, or else by that end's
// kind in words.
func typeNamed(registry registryReader, id ir.TypeID) string {
	typeDef, held := registry.lookup(id)
	if !held || ir.IsNilTypeDef(typeDef) {
		return "a type"
	}
	if name, named := sourceNamed(typeDef); named {
		return name
	}
	end := registry.unaliased(typeDef)
	if name, named := sourceNamed(end); named {
		return name
	}
	return kindInWords(end)
}

// sourceNamed returns the name a report gives typeDef where it has one: a
// primitive's kind, as `string`, or, quoted, the name the source gives a type
// it declares. An anonymous type has none.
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
// would.
func kindInWords(typeDef ir.TypeDef) string {
	switch typeDef.(type) {
	case *ir.Model:
		return "an object"
	case *ir.Map:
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
	case *ir.Primitive, *ir.Scalar:
	default:
	}
	return "a scalar"
}

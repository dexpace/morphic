// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"context"
	"slices"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"

	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/ir"
)

// contentEncoding is what a part's declarations say of contentEncoding, which
// the IR's Encoding.Name does not tell from a format's name: none writes it,
// each writes it, or some do and some do not.
type contentEncoding uint8

const (
	// unencoded is the zero default: no declaration writes contentEncoding.
	unencoded contentEncoding = iota
	// encoded is every declaration writing it.
	encoded
	// partlyEncoded is some declarations writing it and some not.
	partlyEncoded
)

// readContentEncoding reads whether schemas, a part's declarations, write
// contentEncoding, each read through its $ref chain and a refinement to the
// schema deciding it (schema.DecidingSchema), or beside a $ref it restricts
// (schema.RestrictionContentEncoding), as the type lowering reads it.
func readContentEncoding(serviceContext servicectx.Context, schemas []*oas3.JSONSchema[oas3.Referenceable]) contentEncoding {
	writes, omits := false, false
	for _, js := range schemas {
		statementSchema := statementOf(serviceContext.Context, js)
		if schemaast.Parsed(statementSchema) == nil {
			continue
		}
		if schema.RestrictionContentEncoding(serviceContext.Context, serviceContext.Statements().Of(js).Schema) != "" ||
			schemaast.Parsed(schema.DecidingSchema(serviceContext.Context, statementSchema)).GetContentEncoding() != "" {
			writes = true
		} else {
			omits = true
		}
	}
	switch {
	case writes && omits:
		return partlyEncoded
	case writes:
		return encoded
	default:
		return unencoded
	}
}

// partValues returns the types of the values a part's Encoding Object applies
// to, decls declaring the part: each declaration's type, a union's members in
// its place (unionMembers), and a list's or a tuple's elements in place of the
// list, since an encoding applies to each item of an array part (OpenAPI 3.2
// §4.15.1). ok is false where a union's members are not read. A union's values
// are read once a run (partUnions.valuesOf), and a part declared once by a
// union takes them as they are, a list it only reads.
func partValues(unions *partUnions, chains *runChains, decls []*ir.Property) (values []ir.TypeRef, ok bool) {
	for _, property := range decls {
		union, isUnion := bodyNode(chains, property.Type.Target).(*ir.Union)
		if !isUnion || union == nil {
			values = append(values, itemsOf(chains, property.Type)...)
			continue
		}
		held, read := unions.valuesOf(chains, union)
		switch {
		case !read:
			return nil, false
		case len(decls) == 1:
			return held, true
		}
		values = append(values, held...)
	}
	return values, true
}

// withDefaultContentType returns pe, the encoding of a part decls declare,
// with the content type OpenAPI gives it by default, encodedBy saying what its
// declarations write of contentEncoding, and decl the one declaration of the
// part. The run's store reads it once for every part so declared
// (partUnions.partDefault).
func withDefaultContentType(unions *partUnions, chains *runChains, rules specrules.EncodingRules, decl *ir.Property, encodedBy contentEncoding, pe ir.PartEncoding) ir.PartEncoding {
	if types, ok := unions.partDefault(chains, rules, decl, encodedBy); ok {
		pe.ContentTypes = slices.Clone(types)
	}
	return pe
}

// itemsOf returns the element types of ref where it names a list or a
// tuple (elementsOf), and ref itself otherwise.
func itemsOf(chains *runChains, ref ir.TypeRef) []ir.TypeRef {
	if elements, isArray := elementsOf(bodyNode(chains, ref.Target)); isArray {
		return elements
	}
	return []ir.TypeRef{ref}
}

// elementsOf returns the element types of typeDef where it is a list or a tuple, a
// tuple's rest included.
func elementsOf(typeDef ir.TypeDef) (elements []ir.TypeRef, isArray bool) {
	switch typed := typeDef.(type) {
	case *ir.List:
		return []ir.TypeRef{typed.ElementType}, true
	case *ir.Tuple:
		elements = append(elements, typed.ElementTypes...)
		if typed.Rest != nil {
			elements = append(elements, *typed.Rest)
		}
		return elements, true
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Union, *ir.Enum, *ir.Map, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return nil, false
}

// maxDefaultValues bounds the values defaultContentType reads, a nested
// array's and a nested union's counted in (styleguide bounded-everything
// rule). A part whose values run past it takes no default.
const maxDefaultValues = 256

// defaultContentType returns the content type OpenAPI gives a part whose
// Encoding Object names none and the values it applies to are of the types
// values lists, as rules state it at the document's minor
// (docs/compilers/openapi.md#multipart-encoding): the one every value takes,
// a null passed over, and none where two differ, a value takes none, or none
// is left to read. encodedBy is what the part's declarations say of
// contentEncoding.
func defaultContentType(unions *partUnions, chains *runChains, rules specrules.EncodingRules, values []ir.TypeRef, encodedBy contentEncoding) []string {
	pending := append([]ir.TypeRef(nil), values...)
	taken := ""
	for range maxDefaultValues {
		if len(pending) == 0 {
			break
		}
		reading := readValue(unions, chains, rules, pending[0], encodedBy)
		pending = append(pending[1:], reading.instead...)
		switch {
		case reading.null || len(reading.instead) > 0:
		case reading.contentType == "" || taken != "" && reading.contentType != taken:
			return nil
		default:
			taken = reading.contentType
		}
	}
	if len(pending) > 0 || taken == "" {
		return nil
	}
	return []string{taken}
}

// valueReading is what one value says of its default content type: the one
// it takes, "" for none; that it is null, which takes none and needs none; or
// the values whose content types name its own, a nested union's members
// or, where the minor gives an array inside an array no row, its items.
type valueReading struct {
	contentType string
	instead     []ir.TypeRef
	null        bool
}

// readValue reads the value of type ref as its default content type is keyed
// (valueReading), through the alias scalars on its chain, however long, noting
// the encoding the first scalar naming one names. A chain naming no node, or
// repeating an alias, reads nothing (runChains.end).
func readValue(unions *partUnions, chains *runChains, rules specrules.EncodingRules, ref ir.TypeRef, encodedBy contentEncoding) valueReading {
	end := chains.end(ref.Target)
	if !end.found || end.cyclic {
		return valueReading{}
	}
	return readNode(unions, chains, rules, end.typeDef, chains.firstEncoding(ref.Target), encodedBy)
}

// readNode reads typeDef, the node a value's alias chain ends on, encoding being
// the one a scalar on the chain names: a primitive, an enum and a literal by
// their primitive (primitiveCase), a model and a map as objects, an array
// inside an array by its row or else its items, and a union by its members.
func readNode(unions *partUnions, chains *runChains, rules specrules.EncodingRules, typeDef ir.TypeDef, encoding string, encodedBy contentEncoding) valueReading {
	if elements, isArray := elementsOf(typeDef); isArray {
		if ct, ok := rules.ContentType(specrules.DefaultNestedArray); ok {
			return valueReading{contentType: ct}
		}
		return valueReading{instead: elements}
	}
	switch typed := typeDef.(type) {
	case *ir.Primitive:
		return byCase(rules, primitiveCase(typed.PrimitiveKind, encoding, encodedBy))
	case *ir.Enum:
		return byCase(rules, primitiveCase(typed.ValueType, encoding, encodedBy))
	case *ir.Literal:
		return readLiteral(rules, typed, encoding, encodedBy)
	case *ir.Model, *ir.Map:
		return byCase(rules, specrules.DefaultObject)
	case *ir.Union:
		if members, ok := unions.membersOf(chains, typed); ok && len(members) > 0 {
			return valueReading{instead: members}
		}
		return valueReading{}
	case *ir.Scalar, *ir.List, *ir.Tuple, *ir.External, *ir.Any:
	default:
	}
	return valueReading{}
}

// readLiteral reads a literal by its primitive, or, where it has none, by its
// value: null takes no content type, and an object one as an object does.
func readLiteral(rules specrules.EncodingRules, literal *ir.Literal, encoding string, encodedBy contentEncoding) valueReading {
	switch {
	case literal.ValueType != "":
		return byCase(rules, primitiveCase(literal.ValueType, encoding, encodedBy))
	case literal.Value.Kind == ir.ValueNull:
		return valueReading{null: true}
	case literal.Value.Kind == ir.ValueObject:
		return byCase(rules, specrules.DefaultObject)
	default:
		return valueReading{}
	}
}

// byCase reads the content type rules give case defaultCase, none for the zero
// case.
func byCase(rules specrules.EncodingRules, defaultCase specrules.DefaultCase) valueReading {
	ct, _ := rules.ContentType(defaultCase)
	return valueReading{contentType: ct}
}

// byteFormatEncoding is the encoding the schema lowering names `format: byte`
// by: of the formats it lowers to bytes sent as text, the one OpenAPI 3.0's
// table gives a row of its own, where `base64url` takes a string's.
const byteFormatEncoding = "base64"

// primitiveCase is the case OpenAPI's table keys a value of primitive kind
// primitiveKind by, encoding being the one a scalar over it names: bytes no
// scalar re-encodes are raw binary, bytes base64 re-encodes a string of format
// byte, bytes another encoding re-encodes, as base64url does, any other string,
// and strings are keyed by whether they write contentEncoding (encodedCase).
// The zero case, which has no row, is a kind of none.
func primitiveCase(primitiveKind ir.PrimitiveKind, encoding string, encodedBy contentEncoding) specrules.DefaultCase {
	switch primitiveKind {
	case ir.PrimitiveAny:
		return specrules.DefaultUntyped
	case ir.PrimitiveBytes:
		switch encoding {
		case "":
			return specrules.DefaultRawBinary
		case byteFormatEncoding:
			return encodedCase(encodedBy, specrules.DefaultByteFormat, specrules.DefaultEncodedByteFormat)
		default:
			return encodedCase(encodedBy, specrules.DefaultString, specrules.DefaultContentEncoded)
		}
	case ir.PrimitiveString, ir.PrimitiveDate, ir.PrimitiveTime, ir.PrimitiveDatetime, ir.PrimitiveDatetimeOffset, ir.PrimitiveDuration,
		ir.PrimitiveURL, ir.PrimitiveUUID:
		return encodedCase(encodedBy, specrules.DefaultString, specrules.DefaultContentEncoded)
	case ir.PrimitiveBool, ir.PrimitiveInt8, ir.PrimitiveInt16, ir.PrimitiveInt32, ir.PrimitiveInt64, ir.PrimitiveUint8, ir.PrimitiveUint16,
		ir.PrimitiveUint32, ir.PrimitiveUint64, ir.PrimitiveInteger, ir.PrimitiveFloat32, ir.PrimitiveFloat64, ir.PrimitiveFloat, ir.PrimitiveNumber,
		ir.PrimitiveDecimal, ir.PrimitiveDecimal128:
		return specrules.DefaultScalar
	default:
		return 0
	}
}

// encodedCase returns plain where a value's declarations write no
// contentEncoding, written where each does, and the zero case, none, where
// they disagree.
func encodedCase(encodedBy contentEncoding, plain, written specrules.DefaultCase) specrules.DefaultCase {
	switch encodedBy {
	case unencoded:
		return plain
	case encoded:
		return written
	default:
		return 0
	}
}

// itemDefault fills the content type of the items of a multipart sequential
// body whose item encoding names none, once the registry is whole
// (compilerkit.Fixup): each item is one value of type item, so a list item is
// an array inside the array the encoding applies to. encoded is what the item
// schema says of contentEncoding, and c the context the content lowered in.
type itemDefault struct {
	c        servicectx.Context
	encoding *ir.PartEncoding
	item     ir.TypeRef
	encoded  contentEncoding
}

// Apply writes the default to the item encoding and no node of registry.
func (d itemDefault) Apply(_ context.Context, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
	types := partUnionsOf(d.c).itemDefault(runChainsOf(d.c, registry, aliases), servicectx.EncodingRules(d.c), d.item, d.encoded)
	d.encoding.ContentTypes = slices.Clone(types)
	return nil
}

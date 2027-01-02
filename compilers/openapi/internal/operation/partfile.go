// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"slices"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"

	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/ir"
)

// partFile is what a part's declarations and encoding entry say of it being a
// file, beside what its type says (partTypeFlags): whether they make it one,
// and the heuristics that read it in, empty where the source declares it.
type partFile struct {
	inferred ir.Inferred
	file     bool
}

// apply returns pe marked a file where f reads it one and its type did not, so
// the marker names the heuristic only where the file rests on it.
func (f partFile) apply(pe ir.PartEncoding) ir.PartEncoding {
	if !f.file || pe.HasFilename {
		return pe
	}
	pe.HasFilename, pe.Inferred = true, f.inferred
	return pe
}

// readPartFile reads part, a part of a multipart body or not as multipart says,
// as a file (docs/compilers/openapi.md#multipart-encoding): every declaration
// of it must read so (readDeclaration), as fileFor judges it. Only a multipart
// part can carry raw bytes.
func readPartFile(serviceContext servicectx.Context, part bodyPart, contentTypes []string, multipart bool) partFile {
	if !multipart || len(part.schemas) == 0 {
		return partFile{}
	}
	return fileFor(serviceContext, leastOf(serviceContext, part.schemas, readDeclaration), contentTypes)
}

// fileFor judges a multipart part or item whose schemas read as least, with
// contentTypes its encoding entry's: a file where it declares raw bytes; where
// it leaves its media type to say, one where the entry names only binary media
// types (partContentFile), or, naming none, as the media type its encoding
// defaults to (untypedPartFile).
func fileFor(serviceContext servicectx.Context, least binaryKind, contentTypes []string) partFile {
	switch {
	case least == schemaBinary:
		return partFile{file: true}
	case !least.open():
		return partFile{}
	case len(contentTypes) > 0:
		return partContentFile(serviceContext, contentTypes)
	default:
		return untypedPartFile(serviceContext, least)
	}
}

// untypedPartFile judges a part read as least whose encoding names no media
// type: one writing no type is judged as naming the contentType the Encoding
// Object's rows default that case to (servicectx.EncodingRules), which from
// OpenAPI 3.1 is application/octet-stream, and any other is no file.
func untypedPartFile(serviceContext servicectx.Context, least binaryKind) partFile {
	contentType, ok := servicectx.EncodingRules(serviceContext).ContentType(specrules.DefaultUntyped)
	if least != schemaUntyped || !ok {
		return partFile{}
	}
	return partContentFile(serviceContext, []string{contentType})
}

// readDeclaration reads js, one declaration of a part, as a file: an array
// through its elements (readElements), else as a body's schema is (readFile)
// but for an array branch of a union it writes, read through its elements too
// (readPartBranch).
func readDeclaration(serviceContext servicectx.Context, js *oas3.JSONSchema[oas3.Referenceable]) binaryKind {
	if oasSchema := schemaOf(serviceContext.Bindings(), js); isArraySchema(oasSchema) {
		return readElements(serviceContext, js, oasSchema)
	}
	return readSchema(serviceContext, js, branchReading{read: readPartBranch, part: true})
}

// readPartBranch reads branch, one of a union a part's declaration writes, as a
// body's union branch is read (readBranch), but an array through its elements
// (readElements), as the part repeats where the branch holds.
func readPartBranch(serviceContext servicectx.Context, branch *oas3.JSONSchema[oas3.Referenceable]) binaryKind {
	if oasSchema := schemaOf(serviceContext.Bindings(), branch); isArraySchema(oasSchema) {
		return readElements(serviceContext, branch, oasSchema)
	}
	return readBranch(serviceContext, branch)
}

// isArraySchema reports whether oasSchema writes the type array, alone or with null.
func isArraySchema(oasSchema *oas3.Schema) bool {
	return oasSchema != nil && slices.Equal(withoutNull(oasSchema.GetType()), []oas3.SchemaType{oas3.SchemaTypeArray})
}

// readElements reads the elements of the array js, whose schema is oasSchema, as one:
// a draft's tuple entries and the additionalItems past them
// (schema.ListedTuple), else its prefixItems and the items following them, a
// rest of false admitting none. An array writing no rest reads as other, as
// one admitting no element does: what its elements past its prefix are is
// left unsaid, not said to be anything.
func readElements(serviceContext servicectx.Context, js *oas3.JSONSchema[oas3.Referenceable], oasSchema *oas3.Schema) binaryKind {
	elements, rest, tuple := schema.ListedTuple(serviceContext.Context, serviceContext.Statements().Of(js))
	if !tuple {
		rest = serviceContext.Statements().Of(oasSchema.GetItems())
		for _, item := range oasSchema.GetPrefixItems() {
			elements = append(elements, serviceContext.Statements().Of(item))
		}
	}
	if rest.Form == schemaast.FormAbsent {
		return schemaNotBinary
	}
	if !rest.Form.IsFalseSchema() {
		elements = append(elements, rest)
	}
	if len(elements) == 0 {
		return schemaNotBinary
	}
	return leastOf(serviceContext, elements, func(elementContext servicectx.Context, schemaStatement *schemaast.NormalizedSchema) binaryKind {
		return readFile(elementContext, schemaast.ParsedAt(schemaStatement))
	})
}

// partContentFile reads a part whose schema leaves its media type to say, and
// whose encoding entry names contentTypes, as a file where every type named is
// binary: application/octet-stream as declared, any other the binary policy
// names marked as its reading.
func partContentFile(serviceContext servicectx.Context, contentTypes []string) partFile {
	out := partFile{file: true}
	for _, ct := range contentTypes {
		switch {
		case servicectx.NormalizeMediaType(ct) == octetStream:
		case serviceContext.MediaTypeBinary(ct):
			out.inferred = servicectx.BinaryInferenceHeuristic
		default:
			return partFile{}
		}
	}
	return out
}

// rawTuple reports whether every element tuple admits is raw bytes (rawBytes):
// each of ElementTypes and, where elements may follow them, Rest. A tuple
// admitting no element at all is no file.
func rawTuple(chains *runChains, tuple *ir.Tuple) bool {
	if len(tuple.ElementTypes) == 0 && tuple.Rest == nil {
		return false
	}
	for _, element := range tuple.ElementTypes {
		if !rawBytes(chains, element) {
			return false
		}
	}
	return tuple.Rest == nil || rawBytes(chains, *tuple.Rest)
}

// rawBytes reports whether ref ends in bytes that travel raw, through the alias
// scalars a hoisted position puts over the primitive, none of which re-encodes
// it: a `format: byte` element is base64 text. A chain naming no node or
// repeating an alias ends in none (runChains.end).
func rawBytes(chains *runChains, ref ir.TypeRef) bool {
	typeDef := chains.end(ref.Target).typeDef
	primitive, isPrimitive := typeDef.(*ir.Primitive)
	return isPrimitive && primitive.PrimitiveKind == ir.PrimitiveBytes && chains.firstEncoding(ref.Target) == ""
}

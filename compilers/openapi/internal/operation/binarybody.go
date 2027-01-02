// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"slices"
	"strings"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// binaryKind is what a schema says of a body or part being a file
// (docs/compilers/openapi.md#file-bodies). The readings run from saying the
// value is no file to declaring one, so several schemas read together read as
// the least of them, the most each one allows.
type binaryKind uint8

const (
	// schemaNotBinary is the zero default: a schema saying the value is something
	// other than raw bytes: another type, a format, contentEncoding or
	// constraint naming a text, a composition, or false.
	schemaNotBinary binaryKind = iota
	// schemaPlainString is a schema saying no more than that the value is a string,
	// which leaves its media type to say how it travels.
	schemaPlainString
	// schemaUntyped is a schema writing no type and nothing else that constrains
	// the value: absent, true, or annotations alone.
	schemaUntyped
	// schemaBinary is a schema declaring raw bytes: format binary on a string
	// or on a schema writing no type.
	schemaBinary
)

// open reports whether r leaves the media type to decide whether the value is
// a file.
func (r binaryKind) open() bool { return r == schemaPlainString || r == schemaUntyped }

// readFile reads js, a body's or a part's schema, as a file: through a $ref to
// the schema its chain ends on, and through the branches of a union it writes
// (readUnion), each as readBranch reads it. Raw bytes are read through a
// refinement to the schema deciding it (schema.DecidingSchema). An absent
// schema, and a null written for one, is untyped.
func readFile(serviceContext servicectx.Context, js *oas3.JSONSchema[oas3.Referenceable]) binaryKind {
	return readSchema(serviceContext, js, branchReading{read: readBranch})
}

// readSchema reads js as readFile does, with branch reading each branch of a
// union js writes. A union is read once a run for each way its branches are
// read (unionFileKey), however many contents and parts name it (GitHub #1460).
func readSchema(serviceContext servicectx.Context, js *oas3.JSONSchema[oas3.Referenceable], branch branchReading) binaryKind {
	statementSchema, head, decided := readHead(serviceContext, serviceContext.Statements().Of(js))
	if decided {
		return head
	}
	if !besideRefsOpen(serviceContext, js) {
		return schemaNotBinary
	}
	own := readOpen(serviceContext, statementSchema, true /* unions */)
	union := slices.Concat(schemaast.Parsed(statementSchema).GetAnyOf(), schemaast.Parsed(statementSchema).GetOneOf())
	if !own.open() || len(union) == 0 {
		return own
	}
	// The union holds beside what statementSchema says itself, so a string
	// statementSchema keeps its branches to strings.
	read := schemactx.Memoize(serviceContext.Context, unionFileKey{schema: statementSchema, part: branch.part}, func() binaryKind {
		return readUnion(serviceContext, union, branch.read)
	})
	if own != schemaPlainString || read != schemaUntyped {
		return read
	}
	return schemaPlainString
}

// branchReader reads one branch of a union as a file.
type branchReader func(servicectx.Context, *oas3.JSONSchema[oas3.Referenceable]) binaryKind

// branchReading is how readSchema reads a union's branches: by read, which is
// a part's reader (readPartBranch) where part is set and a body's (readBranch)
// otherwise.
type branchReading struct {
	read branchReader
	part bool
}

// unionFileKey is what a union's reading as a file is remembered under
// (schemactx.Memoize): schema, the schema writing the union, which a $ref
// chain ends on, and whether its branches are read as a part's, which reads a
// list of bytes through its elements where a body's does not. The reading turns
// on nothing else: the documents, and the bindings of their $refs.
type unionFileKey struct {
	schema *schemaast.Schema
	part   bool
}

// readBranch reads js, a union's branch, as readFile does, but a branch that
// is itself a union reads as other, so no reading descends past one union.
func readBranch(serviceContext servicectx.Context, js *oas3.JSONSchema[oas3.Referenceable]) binaryKind {
	statementSchema, head, decided := readHead(serviceContext, serviceContext.Statements().Of(js))
	if decided {
		return head
	}
	if !besideRefsOpen(serviceContext, js) {
		return schemaNotBinary
	}
	return readOpen(serviceContext, statementSchema, false /* unions */)
}

// maxFileRefHops bounds the $refs besideRefsOpen follows (styleguide
// bounded-everything rule). A chain of more reads as saying something else, the
// answer a schema leaving its media type to say had before this reading.
const maxFileRefHops = 64

// besideRefsOpen reports whether each $ref on the chain from js writes beside it
// only what a file's schema may (openKeyword), type aside: a keyword beside a
// $ref holds with what the $ref names, beside a 3.0 $ref too as the schema
// lowering reads one, so `{$ref: X, contentEncoding: base64}` says a body is
// text where X says nothing.
func besideRefsOpen(serviceContext servicectx.Context, js *oas3.JSONSchema[oas3.Referenceable]) bool {
	for range maxFileRefHops + 1 {
		keyword := serviceContext.Bindings().RefKeyword(js)
		if keyword == "" {
			return true
		}
		if !writesOnly(serviceContext.Statements().Of(js).Schema, func(key string) bool {
			return key == keyword || key != "type" && openKeyword(schema.CanonicalKeyword(serviceContext.Context, serviceContext.Statements().Of(js).Schema, key), false /* unions */)
		}) {
			return false
		}
		js = serviceContext.Bindings().DirectTarget(js)
	}
	return false
}

// readHead reads what decides js, through the chain of $refs it starts, without
// its keywords: its absence, a boolean or a null, or raw bytes it declares.
// Where none does, decided is false and statementSchema is the schema whose
// keywords the caller reads, never nil, as a position holding no schema reads
// as a boolean.
func readHead(serviceContext servicectx.Context, js *schemaast.NormalizedSchema) (statementSchema *schemaast.Schema, reading binaryKind, decided bool) {
	end := serviceContext.Statements().Of(refEnd(serviceContext.Bindings(), schemaast.ParsedAt(js)))
	switch {
	case end.Form.IsFalseSchema():
		return nil, schemaNotBinary, true
	case end.Form != schemaast.FormObject:
		return nil, schemaUntyped, true
	}
	statementSchema = end.Schema
	if declaresBinary(schemaast.Parsed(schema.DecidingSchema(serviceContext.Context, statementSchema))) {
		return nil, schemaBinary, true
	}
	return statementSchema, schemaNotBinary, false
}

// refEnd returns the schema position the chain of $refs from js ends on, as
// refs resolved it, so a $ref to a boolean schema reads as that boolean; js
// itself where it is no $ref or its chain ends nowhere.
func refEnd(refs *refmodel.Bindings, js *oas3.JSONSchema[oas3.Referenceable]) *oas3.JSONSchema[oas3.Referenceable] {
	if !refs.RefSite(js) {
		return js
	}
	if end := refs.ResolvedTarget(js); end != nil {
		return end
	}
	return js
}

// declaresBinary reports whether oasSchema declares raw bytes: format binary on a
// schema whose type includes string or is unwritten, and that names no
// contentEncoding, which makes the bytes text as the type lowering reads it.
func declaresBinary(oasSchema *oas3.Schema) bool {
	if oasSchema == nil || oasSchema.GetFormat() != "binary" || oasSchema.GetContentEncoding() != "" {
		return false
	}
	types := oasSchema.GetType()
	return len(types) == 0 || slices.Contains(types, oas3.SchemaTypeString)
}

// readOpen reads statementSchema, a schema declaring no raw bytes, as a string,
// untyped or other: other where it writes a keyword no file leaves open
// (openKeyword), or a type other than string, alone or with null.
func readOpen(serviceContext servicectx.Context, statementSchema *schemaast.Schema, unions bool) binaryKind {
	parsed := schemaast.Parsed(statementSchema)
	if !writesOnlyOpenKeywords(serviceContext, statementSchema, unions) {
		return schemaNotBinary
	}
	types := withoutNull(parsed.GetType())
	switch {
	case len(parsed.GetType()) == 0:
		return schemaUntyped
	case len(types) == 1 && types[0] == oas3.SchemaTypeString:
		return schemaPlainString
	default:
		return schemaNotBinary
	}
}

// writesOnlyOpenKeywords reports whether every keyword statementSchema, a
// schema of serviceContext, writes is one a file's schema may write
// (openKeyword), a draft's spelling of one read as its twin
// (schema.CanonicalKeyword).
func writesOnlyOpenKeywords(serviceContext servicectx.Context, statementSchema *schemaast.Schema, unions bool) bool {
	return writesOnly(statementSchema, func(key string) bool {
		return openKeyword(schema.CanonicalKeyword(serviceContext.Context, statementSchema, key), unions)
	})
}

// writesOnly reports whether every keyword statementSchema writes is one
// allowed takes, a null naming a keyword left out passing whatever its
// key. The keys are the statement's, so a key it leaves out
// (schemaast.Schema.Truncated) is not read here either.
func writesOnly(statementSchema *schemaast.Schema, allowed func(string) bool) bool {
	for _, key := range statementSchema.Keys {
		if !allowed(key.Name) && !unmodeled.WritesKeywordLeftOut(statementSchema, key.Name) {
			return false
		}
	}
	return true
}

// openKeyword reports whether a schema writing key can still leave its media
// type to say how its value travels: an annotation, an anchor, a resource or
// dialect keyword (annotation.DialectKeyword) or a store of schemas, which say
// nothing of the value, a length bound, which OpenAPI applies to a binary
// payload's octets, contentMediaType, which a media type set by the content's
// key or an encoding entry overrides, its own extensions, type, which readOpen
// reads, and a union, where unions says so.
func openKeyword(key string, unions bool) bool {
	switch key {
	case "type", "$anchor", "$comment", "$defs", "$dynamicAnchor", "contentMediaType", "default",
		"deprecated", "description", "example", "examples", "externalDocs", "maxLength", "minLength", "nullable",
		"readOnly", "title", "writeOnly", "xml":
		return true
	case "anyOf", "oneOf":
		return unions
	default:
		return annotation.DialectKeyword(key) || strings.HasPrefix(key, "x-")
	}
}

// readUnion reads the branches of an anyOf or oneOf as one, each as read reads
// it: the least of them, since a file must be every value any branch admits. A
// branch admitting no value but null, or none at all, says nothing of the
// bytes, so it is passed over; a union of nothing else is other.
func readUnion(serviceContext servicectx.Context, branches []*oas3.JSONSchema[oas3.Referenceable], read branchReader) binaryKind {
	if !slices.ContainsFunc(branches, func(branch *oas3.JSONSchema[oas3.Referenceable]) bool {
		return !admitsNoBytes(serviceContext, branch)
	}) {
		return schemaNotBinary
	}
	return leastOf(serviceContext, branches, func(branchContext servicectx.Context, branch *oas3.JSONSchema[oas3.Referenceable]) binaryKind {
		if admitsNoBytes(branchContext, branch) {
			return schemaBinary // the top, which leaves the least of the others
		}
		return read(branchContext, branch)
	})
}

// leastOf returns the least reading read gives any of items, schemaBinary for
// none. It stops at schemaNotBinary, which no item read later can lower, so a wide
// union that one branch decides is read no further than that branch.
func leastOf[T any](serviceContext servicectx.Context, items []T, read func(servicectx.Context, T) binaryKind) binaryKind {
	least := schemaBinary
	for _, item := range items {
		if least = min(least, read(serviceContext, item)); least == schemaNotBinary {
			return schemaNotBinary
		}
	}
	return least
}

// admitsNoBytes reports whether branch, one of a union's, admits no value but
// null, or none at all, read through the $refs it starts: a false schema, or a
// schema of null alone in any spelling (schema.NullAlone) writing nothing else
// a reader of a file looks at, the enum or const saying its null aside.
func admitsNoBytes(serviceContext servicectx.Context, branch *oas3.JSONSchema[oas3.Referenceable]) bool {
	if serviceContext.Statements().Of(refEnd(serviceContext.Bindings(), branch)).Form.IsFalseSchema() {
		return true
	}
	statementSchema := statementOf(serviceContext.Context, branch)
	return schemaast.Parsed(statementSchema) != nil && schema.NullAlone(serviceContext.Context, statementSchema) && writesOnly(statementSchema, func(key string) bool {
		key = schema.CanonicalKeyword(serviceContext.Context, statementSchema, key)
		return openKeyword(key, false /* unions */) || key == "enum" || key == "const"
	})
}

// withoutNull returns types with null removed, a copy so the schema's own
// list is left as written.
func withoutNull(types []oas3.SchemaType) []oas3.SchemaType {
	return slices.DeleteFunc(slices.Clone(types), func(schemaType oas3.SchemaType) bool {
		return schemaType == oas3.SchemaTypeNull
	})
}

// bodyFile returns the FileInfo of a content entry under mediaType whose schema
// reads as reading, or nil where it is no file body: declared where the
// schema declares raw bytes, or where it leaves the media type to say and that
// is application/octet-stream, which RFC 2046 defines as arbitrary octets;
// marked where it leaves it to a media type the binary policy names.
func bodyFile(serviceContext servicectx.Context, mediaType string, reading binaryKind) *ir.FileInfo {
	file := &ir.FileInfo{IsText: false, ContentTypes: []string{mediaType}}
	switch {
	case reading == schemaBinary:
		return file
	case !reading.open():
		return nil
	case servicectx.NormalizeMediaType(mediaType) == octetStream:
		return file
	case serviceContext.MediaTypeBinary(mediaType):
		file.Inferred = servicectx.BinaryInferenceHeuristic
		return file
	default:
		return nil
	}
}

// octetStream is the media type RFC 2046 defines as arbitrary octets, which
// OpenAPI's multipart defaults also name.
const octetStream = "application/octet-stream"

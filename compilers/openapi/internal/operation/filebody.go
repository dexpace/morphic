// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"slices"
	"strings"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable/typed"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/service"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// fileReading is what a schema says of a body or part being a file
// (docs/compilers/openapi.md#file-bodies). The readings run from saying the
// value is no file to declaring one, so several schemas read together read as
// the least of them, the most each one allows.
type fileReading uint8

const (
	// readsOther is the zero default: a schema saying the value is something
	// other than raw bytes: another type, a format, contentEncoding or
	// constraint naming a text, a composition, or false.
	readsOther fileReading = iota
	// readsString is a schema saying no more than that the value is a string,
	// which leaves its media type to say how it travels.
	readsString
	// readsUntyped is a schema writing no type and nothing else that constrains
	// the value: absent, true, or annotations alone.
	readsUntyped
	// readsBinary is a schema declaring raw bytes: format binary on a string
	// or on a schema writing no type.
	readsBinary
)

// open reports whether r leaves the media type to decide whether the value is
// a file.
func (r fileReading) open() bool { return r == readsString || r == readsUntyped }

// readFile reads js, a body's or a part's schema, as a file: through a $ref to
// the schema its chain ends on, and through the branches of a union it writes
// (readUnion), each as readBranch reads it. Raw bytes are read through a
// refinement to the schema deciding it (schema.DecidingSchema). An absent
// schema, and a null written for one, is untyped.
func readFile(serviceContext service.Ctx, js *oas3.JSONSchema[oas3.Referenceable]) fileReading {
	return readSchema(serviceContext, js, branchReading{read: readBranch})
}

// readSchema reads js as readFile does, with branch reading each branch of a
// union js writes. A union is read once a run for each way its branches are
// read (unionFileKey), however many contents and parts name it (GitHub #1460).
func readSchema(serviceContext service.Ctx, js *oas3.JSONSchema[oas3.Referenceable], branch branchReading) fileReading {
	statementSchema, head, decided := readHead(serviceContext, serviceContext.Statements().Of(js))
	if decided {
		return head
	}
	if !besideRefsOpen(serviceContext, js) {
		return readsOther
	}
	own := readOpen(serviceContext, statementSchema, true /* unions */)
	union := slices.Concat(statement.Parsed(statementSchema).GetAnyOf(), statement.Parsed(statementSchema).GetOneOf())
	if !own.open() || len(union) == 0 {
		return own
	}
	// The union holds beside what statementSchema says itself, so a string
	// statementSchema keeps its branches to strings.
	read := lowering.ReadOncePerRun(serviceContext.Ctx, unionFileKey{schema: statementSchema, part: branch.part}, func() fileReading {
		return readUnion(serviceContext, union, branch.read)
	})
	if own != readsString || read != readsUntyped {
		return read
	}
	return readsString
}

// branchReader reads one branch of a union as a file.
type branchReader func(service.Ctx, *oas3.JSONSchema[oas3.Referenceable]) fileReading

// branchReading is how readSchema reads a union's branches: by read, which is
// a part's reader (readPartBranch) where part is set and a body's (readBranch)
// otherwise.
type branchReading struct {
	read branchReader
	part bool
}

// unionFileKey is what a union's reading as a file is remembered under
// (lowering.ReadOncePerRun): schema, the schema writing the union, which a $ref
// chain ends on, and whether its branches are read as a part's, which reads a
// list of bytes through its elements where a body's does not. The reading turns
// on nothing else: the documents, and the bindings of their $refs.
type unionFileKey struct {
	schema *statement.Schema
	part   bool
}

// readBranch reads js, a union's branch, as readFile does, but a branch that
// is itself a union reads as other, so no reading descends past one union.
func readBranch(serviceContext service.Ctx, js *oas3.JSONSchema[oas3.Referenceable]) fileReading {
	statementSchema, head, decided := readHead(serviceContext, serviceContext.Statements().Of(js))
	if decided {
		return head
	}
	if !besideRefsOpen(serviceContext, js) {
		return readsOther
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
func besideRefsOpen(serviceContext service.Ctx, js *oas3.JSONSchema[oas3.Referenceable]) bool {
	for range maxFileRefHops + 1 {
		keyword := serviceContext.Bindings().RefKeyword(js)
		if keyword == "" {
			return true
		}
		if !writesOnly(serviceContext.Statements().Of(js).Schema, func(key string) bool {
			return key == keyword || key != "type" && openKeyword(schema.TwinKeyword(serviceContext.Ctx, serviceContext.Statements().Of(js).Schema, key), false /* unions */)
		}) {
			return false
		}
		js = serviceContext.Bindings().Declared(js)
	}
	return false
}

// readHead reads what decides js, through the chain of $refs it starts, without
// its keywords: its absence, a boolean or a null, or raw bytes it declares.
// Where none does, decided is false and statementSchema is the schema whose
// keywords the caller reads, never nil, as a position holding no schema reads
// as a boolean.
func readHead(serviceContext service.Ctx, js *statement.Statement) (statementSchema *statement.Schema, reading fileReading, decided bool) {
	end := serviceContext.Statements().Of(refEnd(serviceContext.Bindings(), statement.ParsedAt(js)))
	switch {
	case end.Truth.ReadsFalse():
		return nil, readsOther, true
	case end.Truth != statement.Stated:
		return nil, readsUntyped, true
	}
	statementSchema = end.Schema
	if declaresBinary(statement.Parsed(schema.DecidingSchema(serviceContext.Ctx, statementSchema))) {
		return nil, readsBinary, true
	}
	return statementSchema, readsOther, false
}

// refEnd returns the schema position the chain of $refs from js ends on, as
// refs resolved it, so a $ref to a boolean schema reads as that boolean; js
// itself where it is no $ref or its chain ends nowhere.
func refEnd(refs *typed.Bindings, js *oas3.JSONSchema[oas3.Referenceable]) *oas3.JSONSchema[oas3.Referenceable] {
	if !refs.RefSite(js) {
		return js
	}
	if end := refs.End(js); end != nil {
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
func readOpen(serviceContext service.Ctx, statementSchema *statement.Schema, unions bool) fileReading {
	parsed := statement.Parsed(statementSchema)
	if !writesOnlyOpenKeywords(serviceContext, statementSchema, unions) {
		return readsOther
	}
	types := withoutNull(parsed.GetType())
	switch {
	case len(parsed.GetType()) == 0:
		return readsUntyped
	case len(types) == 1 && types[0] == oas3.SchemaTypeString:
		return readsString
	default:
		return readsOther
	}
}

// writesOnlyOpenKeywords reports whether every keyword statementSchema, a
// schema of serviceContext, writes is one a file's schema may write
// (openKeyword), a draft's spelling of one read as its twin
// (schema.TwinKeyword).
func writesOnlyOpenKeywords(serviceContext service.Ctx, statementSchema *statement.Schema, unions bool) bool {
	return writesOnly(statementSchema, func(key string) bool {
		return openKeyword(schema.TwinKeyword(serviceContext.Ctx, statementSchema, key), unions)
	})
}

// writesOnly reports whether every keyword statementSchema writes is one
// allowed takes, a null naming a keyword left out passing whatever its
// key. The keys are the statement's, so a key it leaves out
// (statement.Schema.Truncated) is not read here either.
func writesOnly(statementSchema *statement.Schema, allowed func(string) bool) bool {
	for _, key := range statementSchema.Keys {
		if !allowed(key.Name) && !annotation.WritesKeywordLeftOut(statementSchema, key.Name) {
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
func readUnion(serviceContext service.Ctx, branches []*oas3.JSONSchema[oas3.Referenceable], read branchReader) fileReading {
	if !slices.ContainsFunc(branches, func(branch *oas3.JSONSchema[oas3.Referenceable]) bool {
		return !admitsNoBytes(serviceContext, branch)
	}) {
		return readsOther
	}
	return leastOf(serviceContext, branches, func(branchContext service.Ctx, branch *oas3.JSONSchema[oas3.Referenceable]) fileReading {
		if admitsNoBytes(branchContext, branch) {
			return readsBinary // the top, which leaves the least of the others
		}
		return read(branchContext, branch)
	})
}

// leastOf returns the least reading read gives any of items, readsBinary for
// none. It stops at readsOther, which no item read later can lower, so a wide
// union that one branch decides is read no further than that branch.
func leastOf[T any](serviceContext service.Ctx, items []T, read func(service.Ctx, T) fileReading) fileReading {
	least := readsBinary
	for _, item := range items {
		if least = min(least, read(serviceContext, item)); least == readsOther {
			return readsOther
		}
	}
	return least
}

// admitsNoBytes reports whether branch, one of a union's, admits no value but
// null, or none at all, read through the $refs it starts: a false schema, or a
// schema of null alone in any spelling (schema.NullAlone) writing nothing else
// a reader of a file looks at, the enum or const saying its null aside.
func admitsNoBytes(serviceContext service.Ctx, branch *oas3.JSONSchema[oas3.Referenceable]) bool {
	if serviceContext.Statements().Of(refEnd(serviceContext.Bindings(), branch)).Truth.ReadsFalse() {
		return true
	}
	statementSchema := statementOf(serviceContext.Ctx, branch)
	return statement.Parsed(statementSchema) != nil && schema.NullAlone(serviceContext.Ctx, statementSchema) && writesOnly(statementSchema, func(key string) bool {
		key = schema.TwinKeyword(serviceContext.Ctx, statementSchema, key)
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
func bodyFile(serviceContext service.Ctx, mediaType string, reading fileReading) *ir.FileInfo {
	file := &ir.FileInfo{IsText: false, ContentTypes: []string{mediaType}}
	switch {
	case reading == readsBinary:
		return file
	case !reading.open():
		return nil
	case service.NormalizeMediaType(mediaType) == octetStream:
		return file
	case serviceContext.MediaTypeBinary(mediaType):
		file.Inferred = service.BinaryInferenceHeuristic
		return file
	default:
		return nil
	}
}

// octetStream is the media type RFC 2046 defines as arbitrary octets, which
// OpenAPI's multipart defaults also name.
const octetStream = "application/octet-stream"

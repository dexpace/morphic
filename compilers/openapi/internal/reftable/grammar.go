// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"encoding/json/jsontext"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// grammarState is where the OpenAPI grammar is after reading a pointer's tokens.
type grammarState uint8

const (
	// sRaw is raw YAML, the zero grammarState's default.
	sRaw grammarState = iota
	sScalar
	sDocument
	sComponents
	sSchemaMap
	sSchema
	sSchemaList
	sPaths
	sPathItemMap
	sPathItem
	sOperationMap
	sOperation
	sParameterList
	sParameterMap
	sParameter
	sHeaderMap
	sHeader
	sRequestBodyMap
	sRequestBody
	sResponses
	sResponseMap
	sResponse
	sMediaTypeMap
	sMediaType
	sEncodingMap
	sEncodingList
	sEncoding
	sCallbackMap
	sCallback
	sExampleMap
	sExample
	sLinkMap
	sLink
	sSecuritySchemeMap
	sSecurityScheme
	// sSecurityList is a `security` list, and sSecurityRequirement one of its
	// Security Requirement Objects, whose keys name schemes (requirementKeys).
	sSecurityList
	sSecurityRequirement
	sObject
	sRawEntries
	// sLoose is a position of a document that is no OpenAPI document, which no
	// grammar places: read as a schema for what it declares (loadedDocument.identityState).
	sLoose
)

// fields maps the fields each object state defines to the state each leads
// to: every field the rule table gives the object, at any minor
// (objectFields), and the Schema Object's keywords. A field an object leaves
// out is raw YAML, as is every x- key. A schema's keyword grammar is its
// dialect's, not the object grammar's, so it stays hand-written
// (schemaFields, dialectStep).
var fields = withSchema(objectFields(specrules.Table()))

// withSchema returns objectTables with the Schema Object's keywords beside them.
func withSchema(objectTables map[grammarState]map[string]grammarState) map[grammarState]map[string]grammarState {
	objectTables[sSchema] = schemaFields()
	return objectTables
}

// unheld holds the fields the grammar places whose content no model holds,
// the parser's or the load phase's: the Encoding Objects OpenAPI 3.2 nests
// under another's encoding, prefixEncoding and itemEncoding. The load phase
// models none, as it models components/mediaTypes, and the IR has no home for
// one, so the lowering keeps each verbatim. grammarPlace.below is its one reader.
var unheld = map[grammarState]map[string]bool{sEncoding: {"encoding": true, "prefixEncoding": true, "itemEncoding": true}}

// grammarPlace is where a read is in the grammar: the state it reads a position
// at, and whether a token it read since it began, or since the last reference
// it passed, named a field whose content no model holds (unheld). Beneath one a
// schema is raw YAML to the model, as one under an extension is
// (docs/compilers/openapi.md#references). A read past a reference starts
// afresh, as under an extension: the object its chain ends on is built where
// no model holds one.
type grammarPlace struct {
	state   grammarState
	beneath bool
}

// below is the grammarPlace one token below p. Every read asking what the model holds
// steps by it. A walk placing what the grammar reads, as the finder's for
// references, the identifiers' and Kinds' do, steps by step instead, since the
// grammar places each such field
// (docs/compilers/openapi.md#unmodeled-dialect-fields).
func (p grammarPlace) below(token string) grammarPlace {
	return grammarPlace{state: step(p.state, token), beneath: p.beneath || unheld[p.state][token]}
}

// along is the grammarPlace tokens reach from p.
func (p grammarPlace) along(tokens []string) grammarPlace {
	for _, token := range tokens {
		p = p.below(token)
	}
	return p
}

// role is what a reference landing at p reads there (Role): a schema beneath a
// field no model holds is raw YAML, and any other position is what its state
// reads.
func (p grammarPlace) role() Role {
	if role := roleOf(p.state); role != Schema || !p.beneath {
		return role
	}
	return Raw
}

// held reports whether the model holds p as an object or a list of its own:
// one the grammar models (modelled), beneath no field no model holds.
func (p grammarPlace) held() bool { return modelled(p.state) && !p.beneath }

// schemaFields is what a Schema Object holds under each keyword the model
// reads: a schema, a map or list of them, a literal kept raw, a list of
// literals, or a value.
func schemaFields() map[string]grammarState {
	transitions := map[string]grammarState{}
	for _, keyword := range []string{"not", "if", "then", "else", "additionalProperties", "items", "contains",
		"propertyNames", "unevaluatedItems", "unevaluatedProperties", "contentSchema"} {
		transitions[keyword] = sSchema
	}
	for _, keyword := range []string{"properties", "patternProperties", "dependentSchemas", "$defs"} {
		transitions[keyword] = sSchemaMap
	}
	for _, keyword := range []string{"allOf", "anyOf", "oneOf", "prefixItems"} {
		transitions[keyword] = sSchemaList
	}
	for _, keyword := range []string{"example", "default", "const"} {
		transitions[keyword] = sRaw
	}
	for _, keyword := range []string{"enum", "examples"} {
		transitions[keyword] = sRawEntries
	}
	for _, keyword := range []string{"$ref", "$id", "$schema", "$anchor", "type", "title", "description", "format",
		"multipleOf", "maximum", "minimum", "exclusiveMaximum", "exclusiveMinimum", "maxLength", "minLength",
		"pattern", "maxItems", "minItems", "uniqueItems", "maxProperties", "minProperties", "required",
		"minContains", "maxContains", "contentEncoding", "contentMediaType", "nullable", "readOnly", "writeOnly",
		"deprecated", "discriminator", "xml", "externalDocs", "$vocabulary", "dependentRequired"} {
		// The rule table judges such a value entry by entry and places a finding
		// at each it refuses, so NamedPointerBytes names it node by node.
		transitions[keyword] = sScalar
	}
	return transitions
}

// entries maps a container state to the state of each of its entries.
var entries = map[grammarState]grammarState{
	sSchemaMap:         sSchema,
	sSchemaList:        sSchema,
	sPaths:             sPathItem,
	sPathItemMap:       sPathItem,
	sOperationMap:      sOperation,
	sParameterList:     sParameter,
	sParameterMap:      sParameter,
	sHeaderMap:         sHeader,
	sRequestBodyMap:    sRequestBody,
	sResponses:         sResponse,
	sResponseMap:       sResponse,
	sMediaTypeMap:      sMediaType,
	sEncodingMap:       sEncoding,
	sEncodingList:      sEncoding,
	sCallbackMap:       sCallback,
	sCallback:          sPathItem,
	sExampleMap:        sExample,
	sLinkMap:           sLink,
	sSecuritySchemeMap: sSecurityScheme,
	sSecurityList:      sSecurityRequirement,
	sRawEntries:        sRaw,
}

// extensible holds the containers whose x- keys are extensions rather than
// entries: those the specification gives patterned fields of their own.
var extensible = map[grammarState]bool{sPaths: true, sResponses: true, sCallback: true}

// refKinds holds the states of the objects modelled as a Reference Object when
// they write a $ref, each with the kind of object the reference names: the
// parser's own kinds, and a Media Type Object, which the load phase models
// (GitHub #856). A pointer read through one reads on in the object its chain
// ends on (resolver.through).
var refKinds = map[grammarState]RefKind{
	sPathItem: RefPathItem, sParameter: RefParameter, sHeader: RefHeader, sRequestBody: RefRequestBody,
	sResponse: RefResponse, sCallback: RefCallback, sExample: RefExample, sLink: RefLink,
	sSecurityScheme: RefSecurityScheme, sMediaType: RefMediaType,
}

// refStates is the state each RefKind reads its object at, refKinds turned
// round, by the kind less one.
var refStates = []grammarState{sPathItem, sParameter, sHeader, sRequestBody, sResponse, sCallback, sExample, sLink,
	sSecurityScheme, sMediaType}

// state is the state an object of kind k is read at.
func (k RefKind) state() grammarState { return refStates[k-1] }

// step is the state one token below from.
func step(from grammarState, token string) grammarState {
	switch from {
	case sRaw:
		return sRaw
	case sScalar, sObject:
		return sScalar
	case sLoose:
		return looseStep(token)
	}
	if entryState, ok := entries[from]; ok {
		if strings.HasPrefix(token, "x-") && extensible[from] {
			return sRaw
		}
		return entryState
	}
	if next, ok := fields[from][token]; ok {
		return next
	}
	return sRaw
}

// looseStep is the state one token below a position of a document no grammar
// places: a keyword of a schema reads as it does in one, so a literal or a value
// holds nothing and a schema map holds schemas; an extension is raw, as a
// schema's is; and any other key stays loose, since a document of schemas keeps
// them under keys of its own.
func looseStep(token string) grammarState {
	if strings.HasPrefix(token, "x-") {
		return sRaw
	}
	if next, ok := fields[sSchema][token]; ok {
		return next
	}
	return sLoose
}

// stateOf is the state tokens reach from start.
func stateOf(start grammarState, tokens []string) grammarState {
	current := start
	for _, token := range tokens {
		current = step(current, token)
	}
	return current
}

// roleOf is the role a position read at state has.
func roleOf(state grammarState) Role {
	switch state {
	case sSchema:
		return Schema
	case sRaw:
		return Raw
	default:
		return Object
	}
}

// modelled reports whether the model holds a position read at state as an
// object or a list of its own, rather than as raw YAML or a scalar value.
func modelled(state grammarState) bool {
	return state != sRaw && state != sScalar
}

// DefinitionsCeiling returns the shallowest ancestor pointer of at in at.Doc
// from which at is reachable without stepping through a $defs or definitions
// table. Reaching any ancestor of at from at.Pointer up to and including the
// returned ceiling activates at; reaching an ancestor strictly above the
// ceiling crosses a definitions table or an unmodelled boundary and does not.
func DefinitionsCeiling(table *ReferenceTargetTable, at DocumentPointer) jsontext.Pointer {
	if table == nil {
		return at.Pointer
	}
	for rootEnd := 0; rootEnd <= len(at.Pointer); rootEnd++ {
		if rootEnd > 0 && rootEnd < len(at.Pointer) && at.Pointer[rootEnd] != '/' {
			continue
		}
		rootPtr := at.Pointer[:rootEnd]
		start, ok := table.roots[DocumentPointer{Doc: at.Doc, Pointer: rootPtr}]
		if !ok {
			continue
		}
		if ceiling, found := definitionsCeilingFrom(at.Pointer, rootEnd, start); found {
			return ceiling
		}
	}
	return at.Pointer
}

// definitionsCeilingFrom walks full[rootLen:] from state start and reports
// whether it reaches a schema position through modelled states, returning the
// deepest $defs/<name> or definitions/<name> pointer entered along the way (or
// full[:rootLen] when none is entered).
func definitionsCeilingFrom(full jsontext.Pointer, rootLen int, start grammarState) (jsontext.Pointer, bool) {
	current := start
	ceilingEnd := rootLen
	var afterItems, enteringDef bool
	for offset := rootLen; offset < len(full); {
		next := strings.IndexByte(string(full[offset+1:]), '/')
		end := len(full)
		if next >= 0 {
			end = offset + 1 + next
		}
		token := string(full[offset+1 : end])
		offset = end
		if enteringDef {
			ceilingEnd, current, enteringDef, afterItems = end, sSchema, false, false
			continue
		}
		if current == sSchema || current == sLoose {
			if token == "$defs" || token == "definitions" {
				current, enteringDef, afterItems = sSchemaMap, true, false
				continue
			}
			if nextState, ok := dialectSchemaStep(token, afterItems); ok {
				current, afterItems = nextState, false
				continue
			}
		}
		afterItems = (current == sSchema || current == sLoose) && token == "items"
		current = step(current, token)
		if !modelled(current) {
			return "", false
		}
	}
	return full[:ceilingEnd], current == sSchema
}

// dialectSchemaStep handles draft 4-7 schema keywords absent from 2020-12's
// schemaFields (dependencies, additionalItems, and tuple items indices) so
// definitionsCeilingFrom keeps sites inside them reachable.
func dialectSchemaStep(token string, afterItems bool) (grammarState, bool) {
	switch {
	case token == "dependencies":
		return sSchemaMap, true
	case token == "additionalItems":
		return sSchema, true
	case afterItems && jsonpointer.IsArrayIndex(token):
		return sSchema, true
	default:
		return 0, false
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import "github.com/dexpace/morphic/compilers/openapi/internal/specrules"

// kindStates names the state each object of the rule table is read at; a kind
// it leaves out is read as an object the binder holds no state for (sObject).
var kindStates = map[specrules.Kind]grammarState{
	specrules.Document: sDocument, specrules.Components: sComponents, specrules.Paths: sPaths, specrules.PathItem: sPathItem,
	specrules.Operation: sOperation, specrules.Parameter: sParameter, specrules.RequestBody: sRequestBody,
	specrules.MediaType: sMediaType, specrules.Encoding: sEncoding, specrules.Responses: sResponses, specrules.Response: sResponse,
	specrules.Callback: sCallback, specrules.Example: sExample, specrules.Link: sLink, specrules.Header: sHeader, specrules.Schema: sSchema,
	specrules.SecurityScheme: sSecurityScheme, specrules.SecurityRequirement: sSecurityRequirement,
}

// The containers of each state, keyed by what they hold: a map of it, and a
// list of it.
var (
	mapsOf = map[grammarState]grammarState{
		sSchema: sSchemaMap, sPathItem: sPathItemMap, sOperation: sOperationMap, sParameter: sParameterMap,
		sHeader: sHeaderMap, sRequestBody: sRequestBodyMap, sResponse: sResponseMap, sMediaType: sMediaTypeMap,
		sEncoding: sEncodingMap, sCallback: sCallbackMap, sExample: sExampleMap, sLink: sLinkMap,
		sSecurityScheme: sSecuritySchemeMap, sRaw: sRawEntries,
	}
	listsOf = map[grammarState]grammarState{
		sSchema: sSchemaList, sParameter: sParameterList, sEncoding: sEncodingList,
		sSecurityRequirement: sSecurityList, sRaw: sRawEntries,
	}
)

// objectFields maps the fields each object of spec defines, at any minor, to
// the state each leads to (leads), for every object state but a container's,
// whose keys are entries, and sSchema's, whose keywords are its dialect's
// (schemaFields). Every kind kindStates names is an object of the table
// (TestObjectFields_ReadsEveryObjectOfTheTable).
func objectFields(spec specrules.Spec) map[grammarState]map[string]grammarState {
	out := make(map[grammarState]map[string]grammarState, len(kindStates))
	for kind, kindState := range kindStates {
		if _, container := entries[kindState]; container || kindState == sSchema {
			continue
		}
		object, _ := spec.Object(kind)
		fieldStates := make(map[string]grammarState, len(object.Fields))
		for _, field := range object.Fields {
			fieldStates[field.Name] = leads(field.Shape, field.Of)
		}
		out[kindState] = fieldStates
	}
	return out
}

// leads is the state a field of shape, holding objects of kind of where its
// shape holds objects, leads to: raw YAML for an unchecked value, a value for
// a scalar, an object for strings, and for an object of a kind the binder
// reads, that kind's state or the map or list of it.
func leads(shape specrules.Shape, of specrules.Kind) grammarState {
	switch shape {
	case specrules.AnyShapeUnchecked:
		return sRaw
	case specrules.String, specrules.Boolean, specrules.Number, specrules.PositiveNumber, specrules.Natural:
		return sScalar
	case specrules.RawMap, specrules.RawList:
		return sRawEntries
	case specrules.Nested:
		if mapped, ok := kindStates[of]; ok {
			return mapped
		}
	case specrules.Map:
		return containerOf(mapsOf, of)
	case specrules.List:
		return containerOf(listsOf, of)
	}
	return sObject
}

// containerOf is the container state in gives for the state an object of kind
// of is read at, or sObject where the binder reads no such container.
func containerOf(in map[grammarState]grammarState, of specrules.Kind) grammarState {
	if targetState, hasKind := kindStates[of]; hasKind {
		if containerState, hasContainer := in[targetState]; hasContainer {
			return containerState
		}
	}
	return sObject
}

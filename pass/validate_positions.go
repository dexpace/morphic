// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"cmp"
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchstate"
)

// position is a place where a type, bounds and a value meet: a property, a
// parameter or a header. Each check of what a source says about a value reads
// all of them alike, so they are read through one list.
type position struct {
	// node is the ID a finding at the position is placed at.
	node string
	// from is the provenance of the position's entity.
	from ir.Provenance
	typ  ir.TypeRef
	own  *ir.Constraints
	// encoded says the value is written in an encoding of its own, so its kind
	// says nothing of what the type holds.
	encoded bool
	// mediaTyped says a media type serializes the position, so an example is in
	// its format. Its default is a value of the type all the same.
	mediaTyped bool
	// writtenShapes are the structured shapes the position's style can write
	// as text, so a scalar example of one of them may be that value written
	// out, as writtenOut judges.
	// Its default is a value of the type all the same. An example does not say
	// which form it is in, so a string written as the value's data goes
	// unjudged (docs/ir/values.md#values-held-to-their-type).
	writtenShapes shapeSet
	// nullExampleLeftOut says the position is not required and is written in a
	// style as a field of text, which has no null to write, so a null example
	// is the value left out, not a null sent: a header, whatever the protocol,
	// or a parameter HTTP alone writes whole. A media type may write a null,
	// and the body and another protocol a parameter, so it is judged there,
	// every media type alike, as is a parameter no HTTP binding writes whole.
	// Its default is a value of the type all the same
	// (docs/ir/values.md#values-held-to-their-type).
	nullExampleLeftOut bool
	def                *ir.Value
	examples           []ir.Example
}

// positionScratch holds reusable index and key slices across one eachPosition
// walk so sorting mapping-derived collections allocates at most once per run,
// and how the HTTP bindings of one operation write each parameter they write
// whole, emptied between operations.
type positionScratch struct {
	keys      []ir.PropertyID
	items     []int
	services  []int
	responses []int
	errors    []int
	contents  []int
	whole     scratchstate.Map[ir.ParameterID, wholeWriting]
}

// wholeWriting is how an operation's HTTP bindings write one parameter whole:
// the structured shapes their styles can write as text, whether a content
// type serializes it, and whether a binding writes it into the body.
type wholeWriting struct {
	shapes     shapeSet
	mediaTyped bool
	inBody     bool
}

// eachPosition calls visit for each live model property (in liveTypeIDs and
// sorted property-ID order), each service common-error header (by service ID
// and canonical error-case order), and each operation parameter, response,
// default, error header, and content-part header in canonical order, stopping
// immediately once visit returns false. visit must not retain its argument.
//
// Excludes Property.Args (GraphQL) and resource properties (#1413). Any
// ir.ForEachOperation stop is reported once by Validate.
func eachPosition(doc *ir.Document, live []ir.TypeID, visit func(*position) bool) {
	var current position
	var scratch positionScratch
	for _, id := range live {
		model, ok := doc.Types[id].(*ir.Model)
		if !ok {
			continue
		}
		if !propertyPositions(&current, model.Properties, string(id), &scratch.items, visit) {
			return
		}
	}
	serviceIndices := sortedIndices(&scratch.services, len(doc.Services), func(a, b int) int {
		return cmp.Compare(doc.Services[a].ID, doc.Services[b].ID)
	})
	for _, index := range serviceIndices {
		if !commonErrorPositions(&current, doc.Services[index].CommonErrors, string(doc.Services[index].ID), &scratch, visit) {
			return
		}
	}
	operations := sortedOperations(doc)
	for i := range operations {
		if !operationPositions(&current, &operations[i].operation, &scratch, visit) {
			return
		}
	}
}

// propertyPositions visits properties of owner in sorted property-ID order,
// reusing order for index sorting, and returns false once visit asks to stop.
func propertyPositions(current *position, properties []ir.Property, owner string, order *[]int, visit func(*position) bool) bool {
	indices := sortedIndices(order, len(properties), func(a, b int) int {
		return cmp.Or(
			cmp.Compare(properties[a].ID, properties[b].ID),
			cmp.Compare(properties[a].EffectiveWireName(), properties[b].EffectiveWireName()),
		)
	})
	for _, index := range indices {
		if !visit(propertyPosition(current, &properties[index], owner)) {
			return false
		}
	}
	return true
}

// commonErrorPositions visits the headers of commonErrors for owner in
// canonical error-case order, reusing scratch for index sorting, and returns
// false once visit asks to stop.
func commonErrorPositions(current *position, commonErrors []ir.ErrorCase, owner string, scratch *positionScratch, visit func(*position) bool) bool {
	indices := sortedIndices(&scratch.errors, len(commonErrors), func(a, b int) int {
		return compareErrorCases(&commonErrors[a], &commonErrors[b])
	})
	for _, index := range indices {
		if !headerPositions(current, commonErrors[index].Headers, owner, &scratch.items, visit) {
			return false
		}
	}
	return true
}

// orderedOperation wraps ir.Operation for sorting outside ir without building
// a []ir.Operation service-tree slice or escaping each operation to the heap.
type orderedOperation struct {
	operation ir.Operation
}

// sortedOperations collects doc's operations via ir.ForEachOperation and
// returns them sorted stably by Operation.ID so budget-charged checks do not
// depend on operation declaration order.
func sortedOperations(doc *ir.Document) []orderedOperation {
	var operations []orderedOperation
	ir.ForEachOperation(doc, func(operation ir.Operation) {
		operations = append(operations, orderedOperation{operation: operation})
	})
	slices.SortStableFunc(operations, func(a, b orderedOperation) int {
		return cmp.Or(
			cmp.Compare(a.operation.ID, b.operation.ID),
			cmp.Compare(a.operation.Provenance.Pointer, b.operation.Provenance.Pointer),
		)
	})
	return operations
}

// sortedIndices fills *order with 0..count-1 reusing its backing array and
// sorts it stably using compare.
func sortedIndices(order *[]int, count int, compare func(a, b int) int) []int {
	indices := resetIndices(order, count)
	slices.SortStableFunc(indices, compare)
	return indices
}

// resetIndices resizes *order to 0..count-1 reusing its backing array.
func resetIndices(order *[]int, count int) []int {
	indices := slices.Grow((*order)[:0], count)[:count]
	for i := range indices {
		indices[i] = i
	}
	*order = indices
	return indices
}

// propertyPosition fills parent from property, a property of owner, which
// takes the place of the property's own ID where that is empty.
func propertyPosition(parent *position, property *ir.Property, owner string) *position {
	node := string(property.ID)
	if node == "" {
		node = owner
	}
	*parent = position{
		node: node, from: property.Provenance, typ: property.Type, own: property.Constraints,
		encoded: property.Encoding.Encodes(), mediaTyped: mediaTypeAlone(property.Encoding),
		def: property.Default, examples: property.Examples,
	}
	return parent
}

// mediaTypeAlone reports whether enc names a media type and nothing else, as
// the Encoding of a header declared by content does: a media type serializes
// the value, so its examples are in that format, while its default is a value
// of the type, which an encoding of another kind may write another way.
func mediaTypeAlone(enc *ir.Encoding) bool {
	return enc != nil && enc.MediaType != "" && *enc == ir.Encoding{MediaType: enc.MediaType}
}

// headerPositions visits each of headers, which belong to owner, in sorted
// property-ID order, reusing order for index sorting, and returns false once
// visit asks to stop. A header stating no style is written in simple's, unless
// an encoding or a media type serializes it, which encoded or mediaTyped says
// already.
func headerPositions(current *position, headers []ir.Header, owner string, order *[]int, visit func(*position) bool) bool {
	indices := sortedIndices(order, len(headers), func(a, b int) int {
		return cmp.Or(
			cmp.Compare(headers[a].ID, headers[b].ID),
			cmp.Compare(headers[a].EffectiveWireName(), headers[b].EffectiveWireName()),
		)
	})
	for _, index := range indices {
		header := &headers[index]
		propertyPosition(current, &header.Property, owner)
		style := header.Style
		if style == "" {
			style = "simple"
		}
		current.writtenShapes = shapesWritten(style, header.Explode)
		current.nullExampleLeftOut = !header.Required && !current.mediaTyped
		if !visit(current) {
			return false
		}
	}
	return true
}

// shapeSet is a set of the structured shapes, shapeList and shapeObject.
type shapeSet uint8

const (
	shapeSetList shapeSet = 1 << iota
	shapeSetObject
)

// has reports whether sh is a shape of the set.
func (set shapeSet) has(sh shape) bool {
	switch sh {
	case shapeList:
		return set&shapeSetList != 0
	case shapeObject:
		return set&shapeSetObject != 0
	default:
		return false
	}
}

// shapesWritten returns the structured shapes a value written in style,
// exploded as explode says, may be: OpenAPI's style table gives a list and an
// object a text under every style it defines, but a list none under
// deepObject, whatever explode says, and neither under a delimited style that
// explodes, which it does not by default. A style the table does not define
// writes neither (docs/ir/values.md#values-held-to-their-type).
func shapesWritten(style string, explode *bool) shapeSet {
	switch style {
	case "simple", "form", "label", "matrix", "cookie":
		return shapeSetList | shapeSetObject
	case "spaceDelimited", "pipeDelimited":
		if explode == nil || !*explode {
			return shapeSetList | shapeSetObject
		}
		return 0
	case "deepObject":
		return shapeSetObject
	default:
		return 0
	}
}

// wholeParameters returns how the HTTP bindings of operation write each
// parameter a binding writes whole, rather than a member of, in the emptied map
// whole holds. What any binding writes counts: the shapes of every style, and a
// content type or the body whichever binding states it.
func wholeParameters(operation *ir.Operation, whole *scratchstate.Map[ir.ParameterID, wholeWriting]) map[ir.ParameterID]wholeWriting {
	written := whole.Emptied()
	for i := range operation.Bindings.HTTP {
		for j := range operation.Bindings.HTTP[i].ParamBindings {
			pb := &operation.Bindings.HTTP[i].ParamBindings[j]
			if len(pb.ParamPath) != 0 {
				continue
			}
			writing := written[pb.Param]
			writing.shapes |= shapesWritten(pb.Style, pb.Explode)
			writing.mediaTyped = writing.mediaTyped || pb.ContentType != ""
			writing.inBody = writing.inBody || pb.Location == ir.HTTPLocationBody || pb.Location == ir.HTTPLocationBodyProperty
			written[pb.Param] = writing
		}
	}
	return written
}

// operationPositions visits the positions of operation in canonical order,
// reusing scratch for index and key sorting, and returns false once visit
// asks to stop.
func operationPositions(parent *position, operation *ir.Operation, scratch *positionScratch, visit func(*position) bool) bool {
	if !parameterPositions(parent, operation, scratch, visit) {
		return false
	}
	owner := string(operation.ID)
	if !operationHeaderPositions(parent, operation, owner, scratch, visit) {
		return false
	}
	return operationPayloadPositions(parent, operation, owner, scratch, visit)
}

// parameterPositions visits operation's parameters in sorted ID order, reusing
// scratch, and returns false once visit asks to stop. A parameter is serialized
// by a media type where its own Encoding names one alone or a binding's content
// type writes it whole, as a header declared by content is. Its own Encoding
// naming anything else leaves its values judged as an unencoded parameter's
// are, until #2178 decides which checks an encoding excuses
// (docs/ir/values.md#values-held-to-their-type). A null example stays judged
// under another protocol's binding, which may write one, and where no HTTP
// binding writes the parameter whole.
func parameterPositions(parent *position, operation *ir.Operation, scratch *positionScratch, visit func(*position) bool) bool {
	whole := wholeParameters(operation, &scratch.whole)
	httpAlone := operation.Bindings.RPC == nil && operation.Bindings.Message == nil &&
		operation.Bindings.GraphQL == nil && operation.Bindings.OTP == nil
	params := operation.Params
	paramIndices := sortedIndices(&scratch.items, len(params), func(a, b int) int {
		return cmp.Or(
			cmp.Compare(params[a].ID, params[b].ID),
			cmp.Compare(params[a].Name.Source, params[b].Name.Source),
		)
	})
	for _, index := range paramIndices {
		parameter := &params[index]
		writing, bound := whole[parameter.ID]
		mediaTyped := mediaTypeAlone(parameter.Encoding) || writing.mediaTyped
		*parent = position{
			node: string(parameter.ID), from: parameter.Provenance, typ: parameter.Type, own: parameter.Constraints,
			mediaTyped: mediaTyped, writtenShapes: writing.shapes, def: parameter.Default, examples: parameter.Examples,
			nullExampleLeftOut: bound && httpAlone && !parameter.Required && !mediaTyped && !writing.inBody,
		}
		if !visit(parent) {
			return false
		}
	}
	return true
}

// operationHeaderPositions visits response, default, and error headers of
// operation in canonical order, filling scratch.responses and scratch.errors
// for operationPayloadPositions, and returns false once visit asks to stop.
func operationHeaderPositions(parent *position, operation *ir.Operation, owner string, scratch *positionScratch, visit func(*position) bool) bool {
	responseIndices := sortedIndices(&scratch.responses, len(operation.Responses), func(a, b int) int {
		return compareResponses(&operation.Responses[a], &operation.Responses[b])
	})
	for _, index := range responseIndices {
		if !headerPositions(parent, operation.Responses[index].Headers, owner, &scratch.items, visit) {
			return false
		}
	}
	if operation.Default != nil && !headerPositions(parent, operation.Default.Headers, owner, &scratch.items, visit) {
		return false
	}
	errorIndices := sortedIndices(&scratch.errors, len(operation.Errors), func(a, b int) int {
		return compareErrorCases(&operation.Errors[a], &operation.Errors[b])
	})
	for _, index := range errorIndices {
		if !headerPositions(parent, operation.Errors[index].Headers, owner, &scratch.items, visit) {
			return false
		}
	}
	return true
}

// operationPayloadPositions visits part headers of operation's request,
// responses, default response, and errors using the sorted index slices
// prepared by operationHeaderPositions, returning false once visit stops.
func operationPayloadPositions(parent *position, operation *ir.Operation, owner string, scratch *positionScratch, visit func(*position) bool) bool {
	if !partPositions(parent, operation.Request, owner, scratch, visit) {
		return false
	}
	for _, index := range scratch.responses {
		if !partPositions(parent, operation.Responses[index].Payload, owner, scratch, visit) {
			return false
		}
	}
	if operation.Default != nil && !partPositions(parent, operation.Default.Payload, owner, scratch, visit) {
		return false
	}
	for _, index := range scratch.errors {
		if !partPositions(parent, operation.Errors[index].Payload, owner, scratch, visit) {
			return false
		}
	}
	return true
}

// partPositions visits the headers of the parts of each content of payload in
// canonical content order: the item's, then each part's in sorted key order.
// It returns false once visit asks to stop.
func partPositions(current *position, payload *ir.Payload, owner string, scratch *positionScratch, visit func(*position) bool) bool {
	if payload == nil {
		return true
	}
	contentIndices := sortedIndices(&scratch.contents, len(payload.Contents), func(a, b int) int {
		return compareContents(&payload.Contents[a], &payload.Contents[b])
	})
	for _, index := range contentIndices {
		content := &payload.Contents[index]
		if content.ItemEncoding != nil && !headerPositions(current, content.ItemEncoding.Headers, owner, &scratch.items, visit) {
			return false
		}
		scratch.keys = scratch.keys[:0]
		for propertyID := range content.Encoding {
			scratch.keys = append(scratch.keys, propertyID)
		}
		slices.Sort(scratch.keys)
		for _, propertyID := range scratch.keys {
			part := content.Encoding[propertyID]
			if !headerPositions(current, part.Headers, owner, &scratch.items, visit) {
				return false
			}
		}
	}
	return true
}

// compareResponses orders responses by status conditions and naming so
// budget-charged checks do not depend on response declaration order.
func compareResponses(a, b *ir.Response) int {
	return cmp.Or(
		compareStatusRanges(a.Conditions.StatusCodes, b.Conditions.StatusCodes),
		compareNaming(a.Name, b.Name),
	)
}

// compareErrorCases orders error cases by status conditions, naming, and fault
// so budget-charged checks do not depend on error declaration order.
func compareErrorCases(a, b *ir.ErrorCase) int {
	return cmp.Or(
		compareStatusRanges(a.Conditions.StatusCodes, b.Conditions.StatusCodes),
		compareNaming(a.Name, b.Name),
		cmp.Compare(a.Fault, b.Fault),
	)
}

// compareContents orders payload contents by media type, schema format, and
// target type so budget-charged checks do not depend on content map order.
func compareContents(a, b *ir.Content) int {
	return cmp.Or(
		cmp.Compare(a.MediaType, b.MediaType),
		cmp.Compare(a.SchemaFormat, b.SchemaFormat),
		cmp.Compare(a.Type.Target, b.Type.Target),
	)
}

// compareNaming orders two ir.Naming values by Source, Hint, and Canonical.
func compareNaming(a, b ir.Naming) int {
	return cmp.Or(
		cmp.Compare(a.Source, b.Source),
		cmp.Compare(a.Hint, b.Hint),
		cmp.Compare(a.Canonical, b.Canonical),
	)
}

// compareStatusRanges orders two HTTP status-range slices lexicographically.
func compareStatusRanges(a, b []ir.StatusRange) int {
	return slices.CompareFunc(a, b, func(left, right ir.StatusRange) int {
		return cmp.Or(
			cmp.Compare(left.From, right.From),
			cmp.Compare(left.To, right.To),
		)
	})
}

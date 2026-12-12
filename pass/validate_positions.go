// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"cmp"
	"slices"

	"github.com/dexpace/morphic/ir"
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
	encoded  bool
	def      *ir.Value
	examples []ir.Example
}

// eachPosition calls visit with each property of a live model, in liveTypeIDs
// and sorted property-ID order, then each header of a service's common errors
// in sorted service-ID order, then each parameter and header of each operation
// in sorted operation-ID order: its parameters by parameter ID, the headers of
// its responses, its default and its errors, and last the headers of a
// content's parts, the parts in sorted order, read through keys. visit must
// not keep its argument.
//
// Not read: Property.Args, which is GraphQL's, and a resource's properties,
// which no compiler writes (#1413). A stop of ir.ForEachOperation is the one
// Validate reports for each check that visits operations.
func eachPosition(doc *ir.Document, live []ir.TypeID, keys *[]ir.PropertyID, visit func(*position)) {
	var pos position
	var order, serviceOrder []int
	for _, id := range live {
		model, ok := doc.Types[id].(*ir.Model)
		if !ok {
			continue
		}
		indices := resetIndices(&order, len(model.Properties))
		slices.SortStableFunc(indices, func(a, b int) int {
			return cmp.Or(
				cmp.Compare(model.Properties[a].ID, model.Properties[b].ID),
				cmp.Compare(model.Properties[a].EffectiveWireName(), model.Properties[b].EffectiveWireName()),
			)
		})
		for _, i := range indices {
			visit(propertyPosition(&pos, &model.Properties[i], string(id)))
		}
	}
	services := resetIndices(&serviceOrder, len(doc.Services))
	slices.SortStableFunc(services, func(a, b int) int {
		return cmp.Compare(doc.Services[a].ID, doc.Services[b].ID)
	})
	for _, i := range services {
		for j := range doc.Services[i].CommonErrors {
			headerPositions(&pos, doc.Services[i].CommonErrors[j].Headers, string(doc.Services[i].ID), &order, visit)
		}
	}
	for _, operation := range sortedOperations(doc) {
		operationPositions(&pos, &operation, keys, &order, visit)
	}
}

// sortedOperations collects doc's operations via ir.ForEachOperation and
// returns them sorted stably by Operation.ID so budget-charged checks do not
// depend on operation declaration order.
func sortedOperations(doc *ir.Document) []ir.Operation {
	var operations []ir.Operation
	ir.ForEachOperation(doc, func(operation ir.Operation) {
		operations = append(operations, operation)
	})
	slices.SortStableFunc(operations, func(a, b ir.Operation) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return operations
}

// resetIndices resizes *buf to 0..count-1 reusing its backing array.
func resetIndices(buf *[]int, count int) []int {
	indices := slices.Grow((*buf)[:0], count)[:count]
	for i := range indices {
		indices[i] = i
	}
	*buf = indices
	return indices
}

// propertyPosition fills parent from pr, a property of owner, which
// takes the place of the property's own ID where that is empty.
func propertyPosition(parent *position, pr *ir.Property, owner string) *position {
	node := string(pr.ID)
	if node == "" {
		node = owner
	}
	*parent = position{
		node: node, from: pr.Provenance, typ: pr.Type, own: pr.Constraints,
		encoded: pr.Encoding.Encodes(), def: pr.Default, examples: pr.Examples,
	}
	return parent
}

// headerPositions visits each of headers, which belong to owner, in sorted
// property-ID order, reusing order for index sorting.
func headerPositions(pos *position, headers []ir.Header, owner string, order *[]int, visit func(*position)) {
	indices := resetIndices(order, len(headers))
	slices.SortStableFunc(indices, func(a, b int) int {
		return cmp.Or(
			cmp.Compare(headers[a].ID, headers[b].ID),
			cmp.Compare(headers[a].EffectiveWireName(), headers[b].EffectiveWireName()),
		)
	})
	for _, i := range indices {
		visit(propertyPosition(pos, &headers[i].Property, owner))
	}
}

// operationPositions visits the positions of operation in canonical order,
// reusing keys and order for sorting.
func operationPositions(parent *position, operation *ir.Operation, keys *[]ir.PropertyID, order *[]int, visit func(*position)) {
	indices := resetIndices(order, len(operation.Params))
	slices.SortStableFunc(indices, func(a, b int) int {
		return cmp.Or(
			cmp.Compare(operation.Params[a].ID, operation.Params[b].ID),
			cmp.Compare(operation.Params[a].Name.Source, operation.Params[b].Name.Source),
		)
	})
	for _, i := range indices {
		pm := &operation.Params[i]
		*parent = position{
			node: string(pm.ID), from: pm.Provenance, typ: pm.Type, own: pm.Constraints,
			def: pm.Default, examples: pm.Examples,
		}
		visit(parent)
	}
	owner := string(operation.ID)
	for i := range operation.Responses {
		headerPositions(parent, operation.Responses[i].Headers, owner, order, visit)
	}
	if operation.Default != nil {
		headerPositions(parent, operation.Default.Headers, owner, order, visit)
	}
	for i := range operation.Errors {
		headerPositions(parent, operation.Errors[i].Headers, owner, order, visit)
	}
	partPositions(parent, operation.Request, owner, keys, order, visit)
	for i := range operation.Responses {
		partPositions(parent, operation.Responses[i].Payload, owner, keys, order, visit)
	}
	if operation.Default != nil {
		partPositions(parent, operation.Default.Payload, owner, keys, order, visit)
	}
	for i := range operation.Errors {
		partPositions(parent, operation.Errors[i].Payload, owner, keys, order, visit)
	}
}

// partPositions visits the headers of the parts of each content of payload: the
// item's, then each part's, in the order of its sorted keys.
func partPositions(pos *position, payload *ir.Payload, owner string, keys *[]ir.PropertyID, order *[]int, visit func(*position)) {
	if payload == nil {
		return
	}
	for i := range payload.Contents {
		content := &payload.Contents[i]
		if content.ItemEncoding != nil {
			headerPositions(pos, content.ItemEncoding.Headers, owner, order, visit)
		}
		*keys = (*keys)[:0]
		for propertyID := range content.Encoding {
			*keys = append(*keys, propertyID)
		}
		slices.Sort(*keys)
		for _, propertyID := range *keys {
			part := content.Encoding[propertyID]
			headerPositions(pos, part.Headers, owner, order, visit)
		}
	}
}

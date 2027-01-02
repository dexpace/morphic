// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irindex

import (
	"maps"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// operations returns every operation svc holds, those of nested groups
// included to ir.MaxGroupDepth, as pointers into the groups holding them: what
// a step reading the document once it is whole writes an operation through.
// New is its one caller, so no step lists the operations for itself.
func operations(svc *ir.Service) []*ir.Operation {
	type level struct {
		groups []ir.OperationGroup
		depth  int
	}
	var irOperations []*ir.Operation
	stack := []level{{groups: svc.Groups}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top.depth > ir.MaxGroupDepth {
			continue
		}
		for gi := range top.groups {
			operationGroup := &top.groups[gi]
			for oi := range operationGroup.Operations {
				irOperations = append(irOperations, &operationGroup.Operations[oi])
			}
			stack = append(stack, level{groups: operationGroup.Groups, depth: top.depth + 1})
		}
	}
	return irOperations
}

// Response is what every response of an operation holds, whichever list it sits
// in: its headers and its body.
type Response struct {
	Payload *ir.Payload
	Headers []ir.Header
}

// Responses returns each response of operation, its success responses, its
// errors, then its default. Each shares its headers' array with operation.
func Responses(operation *ir.Operation) []Response {
	out := make([]Response, 0, len(operation.Responses)+len(operation.Errors)+1)
	for i := range operation.Responses {
		out = append(out, Response{Payload: operation.Responses[i].Payload, Headers: operation.Responses[i].Headers})
	}
	for i := range operation.Errors {
		out = append(out, Response{Payload: operation.Errors[i].Payload, Headers: operation.Errors[i].Headers})
	}
	if operation.Default != nil {
		out = append(out, Response{Payload: operation.Default.Payload, Headers: operation.Default.Headers})
	}
	return out
}

// PartHeaders returns the header lists the encodings of payload, a body or
// none, give a part or a stream's items, in the order of its contents and,
// within one, of their parts' IDs. A part's encoding is a map value, whose
// Headers still share their array with payload.
func PartHeaders(payload *ir.Payload) [][]ir.Header {
	if payload == nil {
		return nil
	}
	var lists [][]ir.Header
	for i := range payload.Contents {
		content := &payload.Contents[i]
		if content.ItemEncoding != nil {
			lists = append(lists, content.ItemEncoding.Headers)
		}
		for _, part := range slices.Sorted(maps.Keys(content.Encoding)) {
			lists = append(lists, content.Encoding[part].Headers)
		}
	}
	return lists
}

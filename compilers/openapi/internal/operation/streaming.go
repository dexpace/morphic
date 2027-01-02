// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"context"
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/ir"
)

// streamCandidate is one lowered content that streams, and what it offers as a
// frame. item says events is a 3.2 itemSchema, which states each item outright,
// rather than a schema of the whole body, and inferred is the content's own
// ContentStream.Inferred, the heuristics that read it as a stream.
type streamCandidate struct {
	events   ir.TypeRef
	inferred ir.Inferred
	item     bool
}

// frame is what one frame of the candidate holds. An itemSchema states it. A
// media type's schema applies to the whole body, which OpenAPI maps to an array
// of its values (3.2 §4.14.3.1), so a list describes the body and its Elem one
// frame. Any other schema has no array to read, and is the frame itself.
func (s streamCandidate) frame(chains *runChains) ir.TypeRef {
	if s.item {
		return s.events
	}
	if list, ok := listBehind(chains, s.events.Target); ok {
		return list.ElementType
	}
	return s.events
}

// listBehind returns the List id names, read through the alias scalars a
// $ref with siblings hoists however many there are, and false where it is
// for anything else, a cycle of aliases among them (runChains.end).
func listBehind(chains *runChains, id ir.TypeID) (*ir.List, bool) {
	typeDef := chains.end(id).typeDef
	list, ok := typeDef.(*ir.List)
	return list, ok
}

// contentStream is whether a content written under mediaType, declaring item,
// streams (docs/compilers/openapi.md#streaming-media): an itemSchema declares it
// on any media type, and otherwise the streaming policy guesses it from the
// media type, the guess marked. Every content is read here, an error's and the
// default's too, and applyStreaming reads the answer back rather than asking the
// policy again, so the operation and its contents never disagree.
func contentStream(serviceContext servicectx.Context, mediaType string, item *ir.TypeRef) *ir.ContentStream {
	switch {
	case item != nil:
		return &ir.ContentStream{}
	case serviceContext.MediaTypeStreams(mediaType):
		return &ir.ContentStream{Inferred: servicectx.StreamingInferenceHeuristic}
	default:
		return nil
	}
}

// applyStreaming writes the operation's streaming summary and per-direction
// details from the contents that stream, and returns the heuristic markers its
// provenance should carry: those of every such content ("" when each declared
// its stream).
//
// It runs over the lowered operation rather than the source, so it reads one
// answer per direction no matter how many places a payload was assembled from,
// and it is the only writer of the three streaming fields. What each direction
// streams is settled later (streamElement); that it streams needs no other node.
func applyStreaming(serviceContext servicectx.Context, types *compilerkit.TypeInterner, operation *ir.Operation, declPtr jsontext.Pointer) ir.Inferred {
	request := streamCandidates(types, operation.Request)
	response := responseCandidates(types, operation.Responses)
	if len(request) == 0 && len(response) == 0 {
		return ""
	}
	operation.RequestStream = chooseStreamElement(serviceContext, types, request, jsonpointer.Append(declPtr, "requestBody"), "request")
	operation.ResponseStream = chooseStreamElement(serviceContext, types, response, jsonpointer.Append(declPtr, "responses"), "response")
	operation.Streaming = streamingMode(operation.RequestStream != nil, operation.ResponseStream != nil)
	var markers []ir.Inferred
	for _, candidate := range slices.Concat(request, response) {
		markers = append(markers, candidate.inferred)
	}
	return ir.JoinInferred(markers...)
}

// chooseStreamElement returns the detail of a direction with candidates, nil for one
// with none, and queues the choice of its element. pointer and direction name
// the direction in the report a disagreement draws.
func chooseStreamElement(serviceContext servicectx.Context, types *compilerkit.TypeInterner, candidates []streamCandidate, pointer jsontext.Pointer, direction string) *ir.StreamDetail {
	if len(candidates) == 0 {
		return nil
	}
	detail := &ir.StreamDetail{}
	types.Defer(streamElement{serviceContext: serviceContext, detail: detail, candidates: candidates, pointer: pointer, direction: direction})
	return detail
}

// streamElement chooses one direction's Events once the registry is whole
// (compilerkit.Fixup): a frame can be a node a $ref promised, not built mid-walk,
// so reading it there would follow declaration order.
//
// Candidates that disagree choose nothing, and unchosenElementDiag reports it:
// StreamDetail holds one Events per direction while Payload keeps every media type,
// so naming one would be the primary-content selection invariant 2 forbids. They are
// compared, not counted: one frame under two media types is content negotiation. ==
// reads all an ir.TypeRef states, so which copy Events holds follows no map order.
type streamElement struct {
	detail         *ir.StreamDetail
	candidates     []streamCandidate
	pointer        jsontext.Pointer
	direction      string
	serviceContext servicectx.Context
}

// Apply writes the element to the detail and no node of registry.
func (e streamElement) Apply(_ context.Context, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
	chains := runChainsOf(e.serviceContext, registry, aliases)
	events := e.candidates[0].frame(chains)
	for _, candidate := range e.candidates[1:] {
		if candidate.frame(chains) != events {
			return []ir.Diagnostic{unchosenElementDiag(e.serviceContext, e.pointer, e.direction)}
		}
	}
	e.detail.Events = &events
	return nil
}

// responseCandidates collects the streaming contents of every success response.
// Error responses are deliberately not read: an operation's ResponseStream
// describes what it streams back, and a 4xx body is what it sends instead of
// streaming. Nor is the default, whose class only the plan's policy decides
// (docs/ir/responses.md): a stream it alone declares sets no ResponseStream,
// and a plan taking it for the success response reads its Contents itself.
func responseCandidates(types *compilerkit.TypeInterner, responses []ir.Response) []streamCandidate {
	out := make([]streamCandidate, 0, len(responses))
	for i := range responses {
		out = append(out, streamCandidates(types, responses[i].Payload)...)
	}
	return out
}

// streamCandidates collects the contents of one payload that stream
// (contentStream). A declared itemSchema is the frame at its content, so the
// content's own schema is not read as a second one there.
func streamCandidates(types *compilerkit.TypeInterner, payload *ir.Payload) []streamCandidate {
	if payload == nil {
		return nil
	}
	var out []streamCandidate
	for _, content := range payload.Contents {
		switch {
		case content.Stream == nil:
			continue
		case content.Item != nil:
			out = append(out, streamCandidate{events: *content.Item, inferred: content.Stream.Inferred, item: true})
		default:
			out = append(out, streamCandidate{events: frameType(types, content), inferred: content.Stream.Inferred})
		}
	}
	return out
}

// frameType is what a streaming content offers as its frame: its Type, which
// streamCandidate.frame reads for a list. A file body's schema describes the
// file, which has no frames (docs/emitters/plan/streams.md): what travels is
// bytes, whatever its docs or bounds say of the whole.
func frameType(types *compilerkit.TypeInterner, content ir.Content) ir.TypeRef {
	if content.File != nil {
		return types.PrimitiveRef(ir.PrimitiveBytes)
	}
	return content.Type
}

// streamingMode is the summary the two directions derive. It is only ever asked
// when at least one of them streams.
func streamingMode(request, response bool) ir.StreamingMode {
	switch {
	case request && response:
		return ir.StreamingBidirectional
	case request:
		return ir.StreamingClient
	default:
		return ir.StreamingServer
	}
}

// unchosenElementDiag reports a direction whose element type was left unnamed
// because its streaming contents name different ones. Nothing is lost — every
// content is still on the payload — but the IR now says less than the source
// did, which is what makes it a degradation rather than an unreported choice.
//
// It names the disagreement rather than counting media types: contents that
// agree keep their element, and one media type appearing on two responses is
// not several media types.
func unchosenElementDiag(serviceContext servicectx.Context, pointer jsontext.Pointer, direction string) ir.Diagnostic {
	return serviceContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"the %s streams more than one element type, so it is left unnamed rather than electing one", direction)
}

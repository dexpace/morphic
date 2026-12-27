// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"encoding/json/jsontext"

	soa "github.com/speakeasy-api/openapi/openapi"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/irindex"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// PendingLinks holds the links a service's responses declare until Resolve can read
// them: a link names an operation that may lower after the response carrying
// it, and a member of a type the registry may build only once every lowering
// has returned (docs/compilers/openapi.md#links). Its zero value holds none.
type PendingLinks struct {
	pending []pendingLink
}

// pendingLink is one drafted link and the response that carries it.
type pendingLink struct {
	from  ir.OperationID
	slot  responseSlot
	draft linkDraft
}

// responseSlot names one response of an operation: the index-th of its
// Responses or Errors, or its Default. Each list is filled in source order and
// never reordered, so an index taken as a response is appended still names it
// once the service is whole.
type responseSlot struct {
	list  irindex.ResponseList
	index int
}

// add holds drafts, the links of the response slot names on from.
func (l *PendingLinks) add(from ir.OperationID, slot responseSlot, drafts []linkDraft) {
	for i := range drafts {
		l.pending = append(l.pending, pendingLink{from: from, slot: slot, draft: drafts[i]})
	}
}

// linkDraft is a Link Object as its declaration reads, before what it names
// can be resolved.
type linkDraft struct {
	// at is the context of the response whose links map writes the entry, and
	// use the entry's pointer there, where a finding about it is reported: one
	// declaration shared by several responses can fail in one alone.
	at  servicectx.Context
	use jsontext.Pointer
	// c is the context of the document declaring the link, and ptr its pointer
	// there, which its provenance and its server's ID name.
	c   servicectx.Context
	ptr jsontext.Pointer

	name         string
	operationID  *string
	operationRef *string
	params       []draftParam
	body         *yaml.Node
	server       *soa.Server
	docs         ir.Docs
	extra        ir.Unmodeled // its extensions and undeclared keys
	node         *yaml.Node   // the link as it resolved, kept when it does not lower
}

// draftParam is one entry of a link's parameters map: a parameter name,
// qualified by its location or not, and the value as written.
type draftParam struct {
	key   string
	value *yaml.Node
}

// draftLinks drafts each link response, declared at rptr in serviceContext's
// document, names. A $ref the bindings could not follow is the load phase's
// finding, and drafts nothing. The summary and description written beside a link's $ref
// describe that use of it, so they fold over the declaration's docs
// (docs/compilers/openapi.md#reference-object-siblings).
func draftLinks(serviceContext servicectx.Context, response *soa.Response, rptr jsontext.Pointer) ([]linkDraft, []ir.Diagnostic) {
	links := response.GetLinks()
	if links == nil {
		return nil, nil
	}
	var drafts []linkDraft
	var diags []ir.Diagnostic
	for name, rl := range links.All() {
		use := jsonpointer.Append(rptr, "links", name)
		link, lc, lptr := servicectx.ResolveObjectRef[soa.Link](serviceContext, rl, use)
		if link == nil {
			continue
		}
		draft, draftDiags := draftLink(lc, link, lptr, name)
		draft.docs = refmodel.FoldRefDocs[soa.Link](serviceContext.Bindings(), rl, draft.docs)
		beside, besideDiags := servicectx.UnmodeledRefSiblings[soa.Link](serviceContext, rl, use, true)
		draft.extra = unmodeled.MergeUnmodeled(draft.extra, beside)
		diags = append(diags, besideDiags...)
		draft.at, draft.use = serviceContext, use
		drafts = append(drafts, draft)
		diags = append(diags, draftDiags...)
	}
	return drafts, diags
}

// draftLink drafts link, named name, declared at ptr in serviceContext's
// document. It holds link whole, as it resolved, for keep.
func draftLink(serviceContext servicectx.Context, link *soa.Link, ptr jsontext.Pointer, name string) (linkDraft, []ir.Diagnostic) {
	draft := linkDraft{
		c: serviceContext, ptr: ptr, name: name,
		operationID: link.OperationID, operationRef: link.OperationRef,
		body: link.GetRequestBody(), server: link.GetServer(),
		docs: ir.Docs{Description: link.GetDescription()}, node: link.GetRootNode(),
	}
	if params := link.GetParameters(); params != nil {
		for key, value := range params.All() {
			draft.params = append(draft.params, draftParam{key: key, value: value})
		}
	}
	extra, diags := annotation.ExtensionsFrom(link.GetExtensions(), serviceContext.Place(), ptr)
	draft.extra = extra
	return draft, append(diags, unmodeled.UnknownKeysIn(&draft.extra, link, serviceContext.Place(), ptr)...)
}

// keep records d verbatim in unmodeled, under openapi:links/<name>, reporting
// whether it wrote the entry and what preserving it reports. A link that does
// not lower is kept whole, as it resolved, so nothing of it is lost, a $ref'd
// one included; one that lowers is not converted at all, so nothing about its
// verbatim form is reported.
func (d *linkDraft) keep(keptMap *ir.Unmodeled) (bool, []ir.Diagnostic) {
	return unmodeled.KeepNodeInto(keptMap, "openapi:"+ids.Scope("links", d.name),
		d.node, ir.ReasonUnimplemented, d.c.Place().At(d.ptr))
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"encoding/json/jsontext"

	soa "github.com/speakeasy-api/openapi/openapi"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/compileddoc"
	"github.com/dexpace/morphic/compilers/openapi/internal/componentlookup"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/service"
	"github.com/dexpace/morphic/ir"
)

// Links holds the links a service's responses declare until Resolve can read
// them: a link names an operation that may lower after the response carrying
// it, and a member of a type the registry may build only once every lowering
// has returned (docs/compilers/openapi.md#links). Its zero value holds none.
type Links struct {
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
	list  compileddoc.ResponseList
	index int
}

// add holds drafts, the links of the response slot names on from.
func (l *Links) add(from ir.OperationID, slot responseSlot, drafts []linkDraft) {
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
	at  service.Ctx
	use jsontext.Pointer
	// c is the context of the document declaring the link, and ptr its pointer
	// there, which its provenance and its server's ID name.
	c   service.Ctx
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

// draftLinks drafts each link the response r, declared at rptr in serviceContext's
// document, names. A $ref the bindings could not follow is the load phase's
// finding, and drafts nothing. The summary and description written beside a link's $ref
// describe that use of it, so they fold over the declaration's docs
// (docs/compilers/openapi.md#reference-object-siblings).
func draftLinks(serviceContext service.Ctx, r *soa.Response, rptr jsontext.Pointer) ([]linkDraft, []ir.Diagnostic) {
	links := r.GetLinks()
	if links == nil {
		return nil, nil
	}
	var drafts []linkDraft
	var diags []ir.Diagnostic
	for name, rl := range links.All() {
		use := jsonpointer.Append(rptr, "links", name)
		l, lc, lptr := service.Declared[soa.Link](serviceContext, rl, use)
		if l == nil {
			continue
		}
		linkDraft, draftDiags := draftLink(lc, l, lptr, name)
		linkDraft.docs = componentlookup.UseDocs[soa.Link](serviceContext.Bindings(), rl, linkDraft.docs)
		beside, besideDiags := service.Beside[soa.Link](serviceContext, rl, use, true)
		linkDraft.extra = annotation.MergeUnmodeled(linkDraft.extra, beside)
		diags = append(diags, besideDiags...)
		linkDraft.at, linkDraft.use = serviceContext, use
		drafts = append(drafts, linkDraft)
		diags = append(diags, draftDiags...)
	}
	return drafts, diags
}

// draftLink drafts the link l named name, declared at ptr in serviceContext's
// document. It holds l whole, as it resolved, for keep.
func draftLink(serviceContext service.Ctx, l *soa.Link, ptr jsontext.Pointer, name string) (linkDraft, []ir.Diagnostic) {
	linkDraftValue := linkDraft{
		c: serviceContext, ptr: ptr, name: name,
		operationID: l.OperationID, operationRef: l.OperationRef,
		body: l.GetRequestBody(), server: l.GetServer(),
		docs: ir.Docs{Description: l.GetDescription()}, node: l.GetRootNode(),
	}
	if params := l.GetParameters(); params != nil {
		for key, value := range params.All() {
			linkDraftValue.params = append(linkDraftValue.params, draftParam{key: key, value: value})
		}
	}
	extra, diags := annotation.ExtensionsFrom(l.GetExtensions(), serviceContext.Place(), ptr)
	linkDraftValue.extra = extra
	return linkDraftValue, append(diags, annotation.UnknownKeysIn(&linkDraftValue.extra, l, serviceContext.Place(), ptr)...)
}

// keep records d verbatim in unmodeled, under openapi:links/<name>, reporting
// whether it wrote the entry and what preserving it reports. A link that does
// not lower is kept whole, as it resolved, so nothing of it is lost, a $ref'd
// one included; one that lowers is not converted at all, so nothing about its
// verbatim form is reported.
func (d *linkDraft) keep(unmodeled *ir.Unmodeled) (bool, []ir.Diagnostic) {
	return annotation.PreserveNodeInto(unmodeled, "openapi:"+ids.Scope("links", d.name),
		d.node, ir.ReasonNoIRHome, d.c.Place().At(d.ptr))
}

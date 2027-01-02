// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"context"
	"encoding/json/jsontext"
	"strconv"

	soa "github.com/speakeasy-api/openapi/openapi"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/auth"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/servers"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// LowerService lowers one document's service, its operations grouped per the
// configured strategy (docs/ir/services.md), and its declared tags. It returns
// them beside every server it registers, every scheme in declared with each
// unresolved one a requirement names, the Document's kept entries and its
// links.
//
// ctx bounds the walk in time, for the reason LowerComponentSchemas takes one:
// a document mounts as many paths and webhooks as it likes. Cancellation stops
// both loops between path items and returns the groups filled so far; the
// compiler's run sees ctx.Err() at the phase boundary after this and refuses,
// rather than assembling a Document from them.
func LowerService(ctx context.Context, serviceContext servicectx.Context, types *compilerkit.TypeInterner, declared map[ir.AuthID]ir.AuthScheme) (ServiceResult, []ir.Diagnostic) {
	reg := servers.NewRegistry()
	schemes := auth.NewRegistry(serviceContext, declared)
	svc := ir.Service{
		ID:         ids.Service(serviceContext.SrcIndex),
		Provenance: serviceContext.Place().At(""),
	}
	if info := serviceContext.Doc.GetInfo(); info != nil {
		title := info.GetTitle()
		svc.Name = ir.NamingFor(title)
		svc.Docs.Description = info.GetDescription()
	}
	svcAuth, diags := schemes.Requirements(serviceContext, serviceContext.Doc.GetSecurity(), "")
	svc.Auth = svcAuth
	svcServers, serverDiags := reg.LowerRootServers(serviceContext)
	svc.Servers = svcServers
	diags = append(diags, serverDiags...)
	// The Paths Object admits x-* of its own, distinct from any path item's, and
	// lowers to no node — its entries become operations. The service is the
	// nearest node holding an Unmodeled map, so they are kept there under the
	// keyword they were written at.
	pathsExt, pathsDiags := annotation.ExtensionsUnder(serviceContext.Doc.GetPaths().GetExtensions(), serviceContext.Place(), jsonpointer.Append("", "paths"), "paths")
	svc.Unmodeled = unmodeled.MergeUnmodeled(svc.Unmodeled, pathsExt)
	diags = append(diags, pathsDiags...)
	groups := newServiceGroups(serviceContext.Doc.GetTags())
	loweringState := operationLoweringState{
		types: types, uses: newOperationIDUses(), servers: reg, schemes: schemes,
		kept: newKeptOnce(), links: &PendingLinks{},
	}
	diags = append(diags, lowerPaths(ctx, serviceContext, loweringState, groups, &svc)...)
	diags = append(diags, lowerWebhooks(ctx, serviceContext, loweringState, groups, &svc)...)
	// After both walks: whether an operationId is unique is a question about
	// every operation the service mounts, callbacks included.
	diags = append(diags, loweringState.uses.report(serviceContext)...)
	groups.markSharedRoutes()
	svc.Groups = groups.finalize()
	tagDefs, tagDiags := lowerTagDefs(serviceContext)
	diags = append(diags, tagDiags...)
	diags = append(diags, tagGroups(serviceContext.Promoter(), svc.Groups, tagDefs)...)
	return ServiceResult{
		Service:   svc,
		TagDefs:   tagDefs,
		Servers:   reg.Servers(),
		Auth:      schemes.Schemes(),
		Unmodeled: loweringState.kept.entries,
		Links:     *loweringState.links,
	}, diags
}

// ServiceResult is what LowerService builds from one document. Each field is the
// Document field of its name, bar Service, the one entry of Services, and
// Links, which PendingLinks.Resolve lowers onto Service once the type registry
// is whole. Unmodeled holds entries for the Document's, not all of them.
type ServiceResult struct {
	Service   ir.Service
	TagDefs   []ir.TagDef
	Servers   map[ir.ServerID]ir.Server
	Auth      map[ir.AuthID]ir.AuthScheme
	Unmodeled ir.Unmodeled
	Links     PendingLinks
}

// operationLoweringState is what lowering a service's operations accumulates
// across all of them, whichever route mounts each: the type registry, the
// operationId claims judged once every operation has lowered, the server
// registry a path item's and an operation's servers go into, the scheme
// registry a requirement's names go into, what the walk keeps for the Document,
// and the links resolved once the service is whole. One is built per service
// and handed down by value, since each field is the shared accumulator itself.
type operationLoweringState struct {
	types   *compilerkit.TypeInterner
	uses    *operationIDUses
	servers *servers.Registry
	schemes *auth.Registry
	kept    *keptOnce
	links   *PendingLinks
}

// operationPointers pairs the two pointers every operation lowering needs.
// mount is where the operation is mounted and fixes its identity — OperationID,
// its parameters' IDs, and the root its callback operations hang from. decl is
// where its body is declared, which its provenance names: the same node for an
// inline operation, the component's own pointer when the operation was reached
// through a $ref'd path item or callback (issue #107). Passing them as one
// value is what keeps two same-typed pointer arguments from being transposed at
// a call site.
type operationPointers struct {
	mount jsontext.Pointer
	decl  jsontext.Pointer
}

// operationContext carries the per-operation lowering inputs that do not come
// from the source Operation itself: its own two pointers, its HTTP binding
// shape, grouping provenance, and the path-item-merged parameter list — each
// entry still carrying the pointer of its own declaration site rather than a
// position in the merged list.
type operationContext struct {
	// method is the method as sent on the wire — a fixed field's name upper-cased,
	// or an additionalOperations key exactly as the source spelled it — so nothing
	// downstream has to know which of the two declared the operation.
	method string
	// key is the map key the route mounts its path item under: a path, a
	// webhooks-map key or a callback expression. It names an operation that
	// declares no operationId, whichever route mounted it, and a webhook's
	// binding (keyFields).
	key string
	// template is the URI template the route sends to: a path's key less its
	// fragment (pathRoute), a callback's expression as written, and none for a
	// webhook, whose key names an event.
	template string
	inbound  ir.HTTPInbound
	// nesting is how many callbacks the operation is declared in: none for a
	// path's or a webhook's, one more for each callback below one.
	nesting int
	// groups is what a path's route files each operation it mounts in, which
	// decides the operation's grouping marker, inferred; nil on a route
	// assigning none, whose inferred is the route's own.
	groups   *serviceGroups
	inferred ir.Inferred
	params   []sourcedParam
	ptrs     operationPointers
}

// keyFields returns the binding's route: a webhook's key names an event, so it
// is the WebhookName and the binding has no template; any other route's
// template is the URITemplate.
func (o operationContext) keyFields() (uriTemplate, webhookName string) {
	if o.inbound == ir.HTTPInboundWebhook {
		return "", o.key
	}
	return o.template, ""
}

// lowerOperation lowers one source operation into the neutral core plus its HTTP
// binding. It returns the operation and any callback operations that must be
// registered alongside it in the same group (docs/ir/operations.md,
// docs/ir/http-binding.md).
func lowerOperation(serviceContext servicectx.Context, loweringState operationLoweringState, src *soa.Operation, operationCtx operationContext) (ir.Operation, []ir.Operation, []ir.Diagnostic) {
	mount, decl := operationCtx.ptrs.mount, operationCtx.ptrs.decl
	// Built through the context so the source index is spelled in one place. Its
	// heuristic marker is filled in below, once every lowering that can add one
	// has run: the grouping choice is known here, but the streaming reading is
	// not known until the payloads are lowered.
	operationProv := serviceContext.Place().At(decl)
	operationAuth, diags := loweringState.schemes.Requirements(serviceContext, src.Security, decl)
	tags, tagDiags := operationTags(serviceContext, src.GetTags(), decl)
	diags = append(diags, tagDiags...)
	operation := ir.Operation{
		ID:   ids.Operation(mount),
		Name: operationName(src, operationCtx.method, operationCtx.key),
		Tags: tags,
		Auth: operationAuth,
		// The ID is the mount — two mounts of one $ref'd path item are two
		// operations — but provenance is where the operation is written, which
		// for those two is one component. A mount pointer under a $ref'd path
		// item addresses no node at all, and docs/ir/provenance.md defines
		// Pointer as a pointer into the source, so it has to name the
		// declaration.
		Provenance: operationProv,
	}
	fillOperationDocs(&operation.Docs, src)
	if src.GetDeprecated() {
		operation.Deprecation = &ir.Deprecation{}
	}
	params, bindings, paramDiags := lowerParameters(serviceContext, loweringState, mount, operationCtx.params)
	diags = append(diags, paramDiags...)
	operation.Params = params
	diags = append(diags, lowerResponses(serviceContext, loweringState, &operation, src, decl)...)
	if operationCtx.method == "" {
		diags = append(diags, serviceContext.DiagAt(ir.SeverityWarning, diag.InvalidMethodKey, decl,
			"additionalOperations key names no method; the operation lowers with an empty "+
				"HTTP method, which no request can be sent with"))
	}
	uriTemplate, webhookName := operationCtx.keyFields()
	hb := ir.HTTPBinding{
		Method:        operationCtx.method,
		URITemplate:   uriTemplate,
		WebhookName:   webhookName,
		Inbound:       operationCtx.inbound,
		ParamBindings: bindings,
	}
	diags = append(diags, lowerRequestBody(serviceContext, loweringState, &operation, &hb, src, decl)...)
	// After both payload lowerings, which are what it reads.
	streaming := applyStreaming(serviceContext, loweringState.types, &operation, decl)
	operation.Provenance.Inferred = ir.JoinInferred(operation.Provenance.Inferred, operationCtx.inferred, streaming)
	callbacks, extra, cbExt, cbDiags := operationCallbacks(serviceContext, loweringState, src, operationCtx)
	hb.Callbacks = callbacks
	hb.Unmodeled = unmodeled.MergeUnmodeled(hb.Unmodeled, cbExt)
	diags = append(diags, cbDiags...)
	operation.Bindings = ir.OperationBindings{HTTP: []ir.HTTPBinding{hb}}
	diags = append(diags, applyOperationAnnotations(serviceContext, &operation, src, decl)...)
	// mountPathItem names the path item's servers only where these name none,
	// since an operation's own override them.
	own, serverDiags := loweringState.servers.LowerServers(serviceContext, src.GetServers(), decl)
	operation.Servers = own
	diags = append(diags, serverDiags...)
	loweringState.uses.add(src, operationCtx.ptrs)
	return operation, extra, diags
}

// operationTags returns the tags written, the list an operation declared at decl
// writes, each kept once, at its first occurrence, beside a warning at each
// repeat: a tag names a group the operation is a member of, which it joins once
// however often the list names it. Tags compare as the text written.
func operationTags(serviceContext servicectx.Context, written []string, decl jsontext.Pointer) ([]string, []ir.Diagnostic) {
	tags, repeats := servicectx.DeduplicateStrings(written)
	diags := make([]ir.Diagnostic, 0, len(repeats))
	for _, repeat := range repeats {
		diags = append(diags, serviceContext.DiagAt(ir.SeverityWarning, diag.RepeatedEntry, jsonpointer.Append(decl, "tags", strconv.Itoa(repeat.At)),
			"tag %q repeats the entry at index %d; it is kept once", written[repeat.At], repeat.First))
	}
	return tags, diags
}

// applyOperationAnnotations keeps the operation's own x-* and undeclared keys,
// and those of the two objects beneath it that lower to no node of their own:
// its externalDocs, since ir.ExternalDoc holds no Unmodeled map, and its Responses
// Object, whose extensions are the map's own rather than any one response's.
//
// The Responses Object contributes extensions but no census: its keys are the
// status codes the document chooses, so an undeclared key there reads as one
// more response.
func applyOperationAnnotations(serviceContext servicectx.Context, operation *ir.Operation, src *soa.Operation, decl jsontext.Pointer) []ir.Diagnostic {
	docsPtr := jsonpointer.Append(decl, "externalDocs")
	ext, diags := annotation.ExtensionsAt(serviceContext.Place(),
		annotation.ExtensionSite{Owner: decl, Ext: src.GetExtensions()},
		annotation.ExtensionSite{Scope: "externalDocs", Owner: docsPtr,
			Ext: src.GetExternalDocs().GetExtensions()},
		annotation.ExtensionSite{Scope: "responses", Owner: jsonpointer.Append(decl, "responses"),
			Ext: src.GetResponses().GetExtensions()},
	)
	operation.Unmodeled = unmodeled.MergeUnmodeled(operation.Unmodeled, ext)
	diags = append(diags, unmodeled.UnknownKeysIn(&operation.Unmodeled, src, serviceContext.Place(), decl)...)
	return append(diags, unmodeled.UnknownKeysUnder(&operation.Unmodeled,
		src.GetExternalDocs(), serviceContext.Place(), docsPtr, "externalDocs")...)
}

// operationName builds an operation's neutral naming: the operationId when
// present (source + canonical words), else an empty source with a hint from
// the method and the route's key so emitters can synthesize a name.
func operationName(src *soa.Operation, method, key string) ir.Naming {
	if id := src.GetOperationID(); id != "" {
		return ir.NamingFor(id)
	}
	return compilerkit.NamingHint(method + " " + key)
}

// fillOperationDocs maps an operation's summary, description, and externalDocs
// onto Docs.
func fillOperationDocs(docs *ir.Docs, src *soa.Operation) {
	docs.Summary = src.GetSummary()
	docs.Description = src.GetDescription()
	if ed := src.GetExternalDocs(); ed != nil {
		docs.ExternalDocs = append(docs.ExternalDocs, ir.ExternalDoc{URL: ed.GetURL(), Description: ed.GetDescription()})
	}
}

// promoteOperation fills what operation's keys state of its deprecation and its
// tier, once its path item's are on it beside its own, since that is what it
// reads: a deprecation where operation or its path item states one, and the
// tier operation states, else its path item's
// (docs/compilers/openapi.md#extension-promotion).
func promoteOperation(promoter promotion.Promoter, operation *ir.Operation) []ir.Diagnostic {
	own := promotion.ScopedExtensions(promoter, operation.Unmodeled, pathItemScope)
	diags := promoter.Deprecation(own, promoter.WithOwnCarriedState(promotion.Referent{}, operation.Unmodeled, pathItemScope), &operation.Deprecation,
		&operation.Provenance)
	diags = append(diags, promotion.Stability(promoter, own, &operation.Stability, &operation.Provenance)...)
	// What the path item states behind the operation's own key is read for its
	// misfits alone, reported once at the path item's key.
	for _, layer := range promotion.Shadowed(promoter, operation.Unmodeled, pathItemScope) {
		var dep *ir.Deprecation
		var tier ir.Stability
		var prov ir.Provenance
		diags = append(diags, promoter.Deprecation(layer, promotion.Referent{}, &dep, &prov)...)
		diags = append(diags, promotion.Stability(promoter, layer, &tier, &prov)...)
	}
	return diags
}

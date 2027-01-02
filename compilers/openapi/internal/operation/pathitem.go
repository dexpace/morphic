// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	soa "github.com/speakeasy-api/openapi/openapi"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// additionalOperationsField is the Path Item Object key OpenAPI 3.2 gives to
// operations whose method has no fixed field of its own, spelled once so the
// pointer such an operation is mounted under and the field it is read from
// cannot drift apart.
const additionalOperationsField = "additionalOperations"

// httpMethods is the set of HTTP method accessors that are fixed fields on a
// PathItem, iterated in this order so operation lowering is deterministic across
// runs. The name is the field name, which is the wire method in lowercase;
// pointers and IDs derive from it.
//
// It is closed, and the fields outside it are not: OpenAPI 3.2 added `query`
// here and put every other method under `additionalOperations`, which
// pathOperations reads beside this table.
//
// TestHTTPMethods_AgreesWithLibraryVocabulary holds this table to the
// library's own soa.IsStandardMethod, so a method the library learns before
// this table does reddens the build instead of being silently unmounted
// (GitHub #413).
var httpMethods = []struct {
	name string
	get  func(*soa.PathItem) *soa.Operation
}{
	{"get", (*soa.PathItem).Get},
	{"put", (*soa.PathItem).Put},
	{"post", (*soa.PathItem).Post},
	{"delete", (*soa.PathItem).Delete},
	{"options", (*soa.PathItem).Options},
	{"head", (*soa.PathItem).Head},
	{"patch", (*soa.PathItem).Patch},
	{"trace", (*soa.PathItem).Trace},
	{"query", (*soa.PathItem).Query},
}

// pathOperation is one operation a path item declares: the method as sent on the
// wire, the operation's pointer relative to its path item, its source node, and
// whether additionalOperations declares it rather than a fixed method field.
type pathOperation struct {
	method     string
	seg        jsontext.Pointer
	src        *soa.Operation
	additional bool
}

// pathOperations returns every operation a path item declares: the fixed method
// fields first, in httpMethods order, then any 3.2 additionalOperations in
// source order. One list serves the three walks that reach a path item, so an
// operation is lowered on all of them or none; reading the fixed fields alone
// silently dropped additionalOperations entries (GitHub #293).
//
// An additionalOperations key is the method verbatim, neither upper-cased nor
// neutralized, since OpenAPI reads method names case-sensitively; a fixed
// field's name is upper-cased. An empty key still lowers, as an empty method,
// because dropping the entry would lose what it declares; lowerOperation
// reports it.
func pathOperations(pi *soa.PathItem) []pathOperation {
	operations := make([]pathOperation, 0, len(httpMethods))
	for _, method := range httpMethods {
		if src := method.get(pi); src != nil {
			operations = append(operations, pathOperation{method: strings.ToUpper(method.name), seg: jsonpointer.Append("", method.name), src: src})
		}
	}
	extra := pi.GetAdditionalOperations()
	if extra == nil {
		return operations
	}
	for method, src := range extra.All() {
		if src == nil {
			continue
		}
		operations = append(operations, pathOperation{
			method:     method,
			seg:        jsonpointer.Append("", additionalOperationsField, method),
			src:        src,
			additional: true,
		})
	}
	return operations
}

// lowerPaths lowers every path operation in source order into groups, stopping
// between path items when ctx is done. svc carries what a path item mounting no
// operation writes, which has no operation of its own to hold it.
func lowerPaths(ctx context.Context, serviceContext servicectx.Context, loweringState operationLoweringState, groups *serviceGroups, svc *ir.Service) []ir.Diagnostic {
	paths := serviceContext.Doc.GetPaths()
	if paths == nil {
		return nil
	}
	var diags []ir.Diagnostic
	for path, rp := range paths.All() {
		if ctx.Err() != nil {
			return diags
		}
		// Judged before its item resolves: a key is a path or not, whatever
		// the item turns out to be.
		diags = append(diags, pathKeyDiags(serviceContext, path)...)
		layers := pathItemLayers(serviceContext, rp, jsonpointer.Append("", "paths", path))
		if layers == nil {
			continue
		}
		diags = append(diags, lowerPathItem(serviceContext, loweringState, groups, svc, path, layers)...)
	}
	return diags
}

// lowerPathItem lowers each method operation the layers of one path declare
// into its group, carrying along any callback operations registered under the
// same group, and makes each group the operation's assignment names a remount
// under. Each operation keeps its mount pointer (under path) as its identity,
// and lowers from where its layer declares it (see pathItemLayers). A fragment
// the path's key carries is left out of the URI template and the grouping, and
// kept on each operation's binding (docs/compilers/openapi.md#path-keys).
func lowerPathItem(serviceContext servicectx.Context, loweringState operationLoweringState, groups *serviceGroups, svc *ir.Service, path string, layers []layer,
) []ir.Diagnostic {
	template, fragment, fragmented := pathRoute(path)
	route := operationContext{key: path, template: template, groups: groups}
	ptr := jsonpointer.Append("", "paths", path)
	mounted, diags := mountPathItem(loweringState, layers, mountSite{ptr: ptr, use: serviceContext, usePtr: ptr, orphanUnmodeled: &svc.Unmodeled}, route)
	for _, mountedOperation := range mounted {
		if fragmented {
			diags = append(diags, keepFragment(serviceContext, &mountedOperation.operation, ptr, fragment)...)
		}
		grp := groups.place(mountedOperation.levels)
		grp.Operations = append(grp.Operations, mountedOperation.operation)
		grp.Operations = append(grp.Operations, mountedOperation.extra...)
		for _, levels := range mountedOperation.secondaryGroupPaths {
			groups.place(levels)
		}
	}
	return diags
}

// keepFragment keeps on operation's HTTP binding the fragment the key at ptr
// carries, which its URI template leaves out, verbatim and without its "#". It
// is text whatever it spells, as a quoted scalar is, so "123" stays no number.
func keepFragment(serviceContext servicectx.Context, operation *ir.Operation, ptr jsontext.Pointer, fragment string) []ir.Diagnostic {
	text := &yaml.Node{Kind: yaml.ScalarNode, Style: yaml.DoubleQuotedStyle, Value: fragment}
	_, diags := unmodeled.KeepNodeInto(&operation.Bindings.HTTP[0].Unmodeled, unmodeled.EntryKey("", "fragment"), text,
		ir.ReasonDegradedLowering, serviceContext.Place().At(ptr))
	return diags
}

// mountedOperation is one operation a path item mounts, the callback operations
// lowered under it, the groups its route files it in, nil on a route assigning
// none, and the further groups its assignment names a remount under.
type mountedOperation struct {
	operation           ir.Operation
	extra               []ir.Operation
	levels              []groupLevel
	secondaryGroupPaths [][]groupLevel
}

// mountSite is where a route mounts a path item: the pointer the operations it
// mounts take their identity from, the use site writing the item, in the
// document use reads, where a finding about the mount as a whole is sited, and
// the carrier of what an item mounting no operation writes. A path's and a
// webhook's use site is the mount; a callback expression's is where its
// Callback Object writes it, which a mount below a $ref'd one does not address.
type mountSite struct {
	ptr             jsontext.Pointer
	use             servicectx.Context
	usePtr          jsontext.Pointer
	orphanUnmodeled *ir.Unmodeled
}

// mountPathItem lowers every operation the layers of one path item mount, below
// at.ptr, the one way a path, a webhook and a callback expression lower them.
// Each lowers from the nearest layer declaring it, in that layer's context and
// below its declaration pointer, in mountedOperations' order; it takes every
// layer's item parameters merged into its own, the mount's servers where it
// names none (itemServers), and what the layers keep (keepOn). A mount lowering
// none keeps what its layers declare in at.orphanUnmodeled instead
// (keepUnmounted). route holds what the route sets on every operation; each
// brings its own method, pointers and parameters.
func mountPathItem(loweringState operationLoweringState, layers []layer, at mountSite, route operationContext) ([]mountedOperation, []ir.Diagnostic) {
	mount := at.ptr
	operations := mountedOperations(layers)
	owner, diags := precedence(layers)
	params := itemParams(layers)
	named, serverDiags := itemServers(loweringState.servers, layers, owner)
	diags = append(diags, serverDiags...)
	if len(operations) == 0 {
		return nil, append(diags, keepUnmounted(layers, owner, named, at)...)
	}
	var kept ir.Unmodeled
	var docs ir.Docs
	diags = append(diags, applyLayers(layers, owner, onOperations(&kept, &docs))...)
	keptBytes, serverBytes := keptWeight(kept)+docsWeight(docs), serversWeight(named)
	mounted := make([]mountedOperation, 0, len(operations))
	for _, lo := range operations {
		itemLayer, po := layers[lo.layer], lo.operation
		// An additionalOperations entry is charged what it copies (chargeItemCopy),
		// as the fixed methods, which bound their own copies, are not; and none
		// lowers once the budget is crossed, whatever copy crossed it.
		if po.additional && servicectx.ExpansionBudgetExceeded(itemLayer.in) {
			break // the document is refused, so no copy past the budget lowers
		}
		operationCtx := route
		operationCtx.method = po.method
		operationCtx.ptrs = operationPointers{mount: mount + po.seg, decl: itemLayer.decl + po.seg}
		operationCtx.params = mergeParameters(itemLayer.in.Bindings(), params, po.src.GetParameters(), operationCtx.ptrs.decl)
		var filed groupAssignment
		if route.groups != nil {
			filed = route.groups.assignGroup(itemLayer.in, po.src, operationCtx.ptrs.decl, route.template)
			operationCtx.inferred = filed.inferred
			diags = append(diags, filed.diags...)
		}
		operation, extra, operationDiags := lowerOperation(itemLayer.in, loweringState, po.src, operationCtx)
		diags = append(diags, operationDiags...)
		takes := len(operation.Servers) == 0
		if takes {
			operation.Servers = slices.Clone(named)
		}
		diags = append(diags, keepOn(&operation, kept, docs, at.use.Sources())...)
		diags = append(diags, promoteOperation(itemLayer.in.Promoter(), &operation)...)
		mounted = append(mounted, mountedOperation{operation: operation, extra: extra, levels: filed.levels, secondaryGroupPaths: filed.secondaryGroupPaths})
		if po.additional {
			// mergeParameters puts the operation's own parameters first, so what
			// follows them is what it takes of its item's.
			chargeItemCopy(itemLayer.in, keptBytes, chosen(takes, serverBytes), operationCtx.params[len(po.src.GetParameters()):])
		}
	}
	return mounted, diags
}

// chosen is weight where taken holds, and nothing where it does not.
func chosen(taken bool, weight int) int {
	if taken {
		return weight
	}
	return 0
}

// keepOn writes onto operation a copy of each entry its mount's layers keep,
// and the path's documentation, docs, into the PathDocs of each of operation's
// HTTP bindings. Both are computed once a mount, since nothing in them depends
// on the operation; only the writing repeats (GitHub #414). An entry operation
// already holds is never replaced (unmodeled.CopyEntriesInto), though none
// should be: every kept key sits beneath pathItemScope, which none of
// operation's own writers spells, its census escaping a "/" in a key it keeps
// (GitHub #1323).
func keepOn(operation *ir.Operation, kept ir.Unmodeled, docs ir.Docs, sources []ir.SourceInfo) []ir.Diagnostic {
	for i := range operation.Bindings.HTTP {
		operation.Bindings.HTTP[i].PathDocs = docs
	}
	return unmodeled.CopyEntriesInto(&operation.Unmodeled, kept, sources)
}

// applyPathItem keeps, on the carrier into, what a path item declares besides
// its operations: its documentation, in the carrier's PathDocs where it has
// one, and its x-* extensions and undeclared keys, verbatim, less what isOverridden
// says a nearer layer of the mount keeps.
//
// They share one entry point because every route that lowers a path item (a
// path, a webhook, a callback expression) must reach each, and a second call
// beside the first is a chance to forget one on a route added later (GitHub
// #39). The undeclared keys come from undeclaredPathItemKeys: the library's
// GetUnknownProperties is empty for this object.
func applyPathItem(serviceContext servicectx.Context, into pathItemTarget, pi *soa.PathItem, declPtr jsontext.Pointer, isOverridden func(string) bool,
) []ir.Diagnostic {
	diags := applyPathItemDocs(serviceContext, into, pi, declPtr, isOverridden)
	ext, extDiags := annotation.ExtensionsUnder(keptExtensions(pi.GetExtensions(), isOverridden), serviceContext.Place(), declPtr, into.scope)
	*into.unmodeled = unmodeled.MergeUnmodeled(*into.unmodeled, ext)
	diags = append(diags, extDiags...)
	return append(diags, unmodeled.UnknownKeysNamed(into.unmodeled, keptKeys(undeclaredPathItemKeys(pi), isOverridden),
		pi.GetRootNode(), serviceContext.Place(), declPtr, into.scope).Diagnostics()...)
}

// pathItemTarget is where a path item's own declarations are kept, and under what key
// scope. A path item lowers to no node of its own, so they are copied onto each
// operation it produced (keepOn) or, for an item that produced none, kept by the
// nearest node holding an Unmodeled map (see onNearestNode), usually the
// service, where the Paths Object's own extensions already go.
//
// scope carries the item's own pointer in the second case, because one service
// holds every such item and a bare "pathItem" prefix would make two collide on
// one key, the survivor decided by iteration order.
type pathItemTarget struct {
	unmodeled *ir.Unmodeled
	// scope prefixes the keys built from a keyword name, as the extension and
	// undeclared-key writers do.
	scope string
	// docs is where the item's summary and description go, the PathDocs every
	// operation the mount produced takes; nil for an item mounting none, which
	// keeps them under scope instead.
	docs *ir.Docs
}

// pathItemScope is the key scope a path item's declarations take on an
// operation it mounts, as in openapi:pathItem/x-id. An item mounting none
// extends it with its own pointer (onNearestNode).
const pathItemScope = "pathItem"

// onOperations carries a path item's declarations into kept and its
// documentation into docs, for keepOn to copy onto every operation the mount
// produced.
func onOperations(kept *ir.Unmodeled, docs *ir.Docs) pathItemTarget {
	return pathItemTarget{unmodeled: kept, scope: pathItemScope, docs: docs}
}

// onNearestNode carries them on the nearest node holding an Unmodeled map, for
// an item that produced no operation to hold them: the service for an item
// under paths or webhooks, the parent operation's HTTP binding for a callback
// expression's, which is where the callback itself lives.
//
// mountPtr is the item's own mount pointer, and keys it apart from every other
// item kept on that node.
func onNearestNode(keptMap *ir.Unmodeled, mountPtr jsontext.Pointer) pathItemTarget {
	return pathItemTarget{unmodeled: keptMap, scope: pathItemScope + string(mountPtr)}
}

// keepUnmounted keeps what the layers of a mount that produced no
// operation write, and says so once, at the mount's use site: a reader seeing
// their declarations away from any operation needs to know why. Each layer
// keeps what applyPathItem keeps, and its parameters (keepItemParams), less
// what a nearer layer keeps. named is itemServers' result.
//
// The finding follows what landed, not what the item wrote: a construct merged
// in from past yamltree.MergeDepthLimit is read by the model and not by
// yamltree.Child, so a model predicate would claim a preservation that did not
// happen.
func keepUnmounted(layers []layer, owner owners, named []ir.ServerID, at mountSite) []ir.Diagnostic {
	into := onNearestNode(at.orphanUnmodeled, at.ptr)
	before := len(*into.unmodeled)
	var diags []ir.Diagnostic
	for i, layer := range layers {
		diags = append(diags, applyPathItem(layer.in, into, layer.item, layer.decl, owner.isOverridden(i))...)
		diags = append(diags, keepItemParams(layer.in, into, layer.item, at.ptr, layer.decl, owner.isOverridden(i))...)
	}
	var landed []string
	if len(named) > 0 {
		landed = append(landed, "its servers are registered, named by no operation")
	}
	if len(*into.unmodeled) > before {
		landed = append(landed, "what else it writes is kept beside it, having no operation to hold it")
	}
	if len(landed) == 0 {
		return diags // nothing landed, so there is no preservation to explain
	}
	return append(diags, at.use.DiagAt(ir.SeverityWarning, diag.DegradedConstruct, at.usePtr,
		"path item declares no operation this compiler lowers; %s", strings.Join(landed, ", and ")))
}

// undeclaredPathItemKeys returns the keys a path item writes that the Path Item
// Object does not define. The library presents no one place that holds them
// all, so it reads two. The first is the item's operations map less every key
// naming a standard method: the unmarshaller folds a key it does not recognize
// into that map (docs/parser-library.md#embedded-map-keys). The second is the
// raw mapping less every key pathItemDeclares.
//
// A method spelled in any case but lowercase is undeclared, since OpenAPI fixes
// the field names.
//
// pi is already resolved through any $ref and is never nil: every route checks
// it before lowering.
func undeclaredPathItemKeys(pi *soa.PathItem) []string {
	var keys []string
	for method := range pi.All() {
		// The library's vocabulary, not httpMethods: that says what this compiler
		// lowers, while this asks whether the key names a method the specification
		// defines, and grading one as undeclared would be false.
		// TestHTTPMethods_AgreesWithLibraryVocabulary keeps the two in step.
		if soa.IsStandardMethod(string(method)) {
			continue
		}
		keys = append(keys, string(method))
	}
	// The unmarshaller skips a key whose value carries a YAML anchor, so `bogus:
	// &a {...}` is in neither the map nor a field (GitHub #412). Anchors are
	// cleared before a model is built (GitHub #459, #501, #538), short of an
	// external document past the hop bound that recovery follows; the mapping,
	// read as the parser reads it, stays the one place such a key is found.
	for _, pair := range yamltree.Pairs(pi.GetRootNode()) {
		if pathItemDeclares(pi, pair.Key) {
			continue
		}
		keys = append(keys, pair.Key)
	}
	return keys
}

// pathItemFields are the keys the library's Path Item core model names a field
// for. The unmarshaller reads each into its field rather than folding it into the
// operations map, so a raw key spelling one is declared whether or not the map
// holds it. A hand-written list, held to the model's own key tags by
// TestPathItemFields_MatchTheLibraryModel so a field the library adds cannot
// start being reported as a key the document was not permitted to write.
var pathItemFields = []string{"summary", "description", "servers", "parameters", "additionalOperations"}

// pathItemDeclares reports whether key, read off a path item's raw mapping, is
// one the object accounts for: held in the operations map (the first reading of
// undeclaredPathItemKeys answers for it), a standard method, a field of the
// model, its own $ref, or an x- extension.
//
// A method held nowhere in the map is still declared: naming a standard method
// is enough. Where its anchor is left in place (see undeclaredPathItemKeys),
// `get: &g {...}` is skipped by the anchor rule and not lowered, but the
// specification defines the key, so the census cannot truthfully call it one
// the document may not write.
func pathItemDeclares(pi *soa.PathItem, key string) bool {
	return pi.Has(soa.HTTPMethod(key)) || soa.IsStandardMethod(key) || key == "$ref" ||
		strings.HasPrefix(key, "x-") || slices.Contains(pathItemFields, key)
}

// pathItemDocKeywords are the Path Item Object's documentation keywords. An
// operation the item mounts holds them in its HTTP binding's PathDocs. An item
// mounting none keeps each under its carrier's scope, as its extensions and
// undeclared keys are, the item's pointer inside the scope.
var pathItemDocKeywords = []string{"summary", "description"}

// applyPathItemDocs writes a path item's summary and description into the
// PathDocs into holds, less what isOverridden says another layer of the mount writes,
// so a $ref site's summary sits in front of its target's. Nothing is
// reported: the pair reaches a field. An item mounting none keeps the pair
// verbatim beside what else it keeps on the nearest node, which
// preserveUnmountedPathItem announces (GitHub #383).
func applyPathItemDocs(serviceContext servicectx.Context, into pathItemTarget, pi *soa.PathItem, declPtr jsontext.Pointer,
	isOverridden func(string) bool,
) []ir.Diagnostic {
	if pi.GetSummary() == "" && pi.GetDescription() == "" {
		return nil
	}
	if into.docs != nil {
		writePathDocs(into.docs, pi, isOverridden)
		return nil
	}
	var diags []ir.Diagnostic
	for _, keyword := range pathItemDocKeywords {
		if isOverridden(constructOf(constructDoc, keyword)) {
			continue
		}
		_, fieldDiags := unmodeled.KeepNodeInto(into.unmodeled, unmodeled.EntryKey(into.scope, keyword),
			yamltree.Child(pi.GetRootNode(), keyword), ir.ReasonUnimplemented,
			serviceContext.Place().At(jsonpointer.Append(declPtr, keyword)))
		diags = append(diags, fieldDiags...)
	}
	return diags
}

// writePathDocs writes into docs the summary and description pi declares, each
// unless isOverridden says another layer of the mount writes it. A layer leaving one
// out cedes it to any layer writing it, as only a written keyword is owned
// (declaresText), so its empty text lands only where no layer writes one.
func writePathDocs(docs *ir.Docs, pi *soa.PathItem, isOverridden func(string) bool) {
	if !isOverridden(constructOf(constructDoc, "summary")) {
		docs.Summary = pi.GetSummary()
	}
	if !isOverridden(constructOf(constructDoc, "description")) {
		docs.Description = pi.GetDescription()
	}
}

// keepItemParams keeps the parameters of a path item that mounts no operation
// verbatim on into (GitHub #1080). They lower only by merging into each
// operation the item mounts (itemParams), and here there is none.
//
// Each entry is kept as written, a $ref included, under the item's scope and
// the path ids.ParamPath gives its slot, numbered for a repeat as a parameter's
// ID would be, less what isOverridden says a nearer layer keeps. An entry whose $ref
// resolves to nothing has no slot: it is reported where the reference is
// written, and lowers nowhere, as on an operation.
func keepItemParams(serviceContext servicectx.Context, into pathItemTarget, pi *soa.PathItem, mountPtr, declPtr jsontext.Pointer,
	isOverridden func(string) bool,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	numbering := newParameterNumbering(mountPtr)
	for i, rp := range pi.GetParameters() {
		slot, ok := paramKey(serviceContext.Bindings(), rp)
		if !ok || isOverridden(paramConstruct(slot)) {
			continue
		}
		parameter := refmodel.ResolveObject[soa.Parameter](serviceContext.Bindings(), rp)
		entry := jsonpointer.Append(declPtr, "parameters", strconv.Itoa(i))
		occurrence := numbering.count(parameter.GetName(), string(parameter.GetIn()))
		key := "openapi:" + into.scope + string(ids.ParamPath(parameter.GetName(), string(parameter.GetIn()), occurrence))
		kept, keepDiags := unmodeled.KeepNodeInto(into.unmodeled, key, rp.GetCore().GetRootNode(),
			ir.ReasonUnimplemented, serviceContext.Place().At(entry))
		diags = append(diags, keepDiags...)
		if kept {
			diags = append(diags, schema.KeptVerbatimAt(serviceContext.Context, entry)...)
		}
	}
	return diags
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/speakeasy-api/openapi/extensions"
	soa "github.com/speakeasy-api/openapi/openapi"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/servers"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/ir"
)

// layer is one declaration a path item mount lowers: the fields one use site
// writes beside a $ref, or the item its chain ends at. A Path Item Object may
// carry fields beside its $ref (GitHub #577), so a mount reads the fields beside
// every $ref of its chain, nearest the use site first, then the item.
type layer struct {
	item *soa.PathItem
	// decl is where the layer's constructs are declared, and name how a finding
	// names that position: decl itself, but for an item another document holds,
	// which no pointer here addresses.
	decl jsontext.Pointer
	name string
	in   servicectx.Context
}

// pathItemLayers returns the layers of the path item rp, written at usePtr and
// read in use, or none when it resolves to nothing: the fields beside each $ref
// of its chain, nearest first, each declared at the position the bindings'
// table reads that $ref at, in whichever document, then the item the chain
// ends at. The load phase models the fields beside every $ref the bindings'
// table lands a path item on (load.PathItemSiblings), so none is left unread.
func pathItemLayers(use servicectx.Context, rp *soa.ReferencedPathItem, usePtr jsontext.Pointer) []layer {
	pi, dc, declPtr := servicectx.ResolveObjectRef[soa.PathItem](use, rp, usePtr)
	if pi == nil {
		return nil
	}
	sibs := use.Siblings()
	var layers []layer
	// visit reads one $ref of the chain, written at decl in in's document.
	visit := func(hop *soa.ReferencedPathItem, in servicectx.Context, decl jsontext.Pointer) {
		if sib, ok := sibs.Of(hop); ok {
			layers = append(layers, layer{item: sib.Item, decl: decl, name: string(decl), in: in})
		}
	}
	visit(rp, use, usePtr) // an alias's own position, as for an inline item
	last := rp
	for _, hop := range refmodel.Hops[soa.PathItem](use.Bindings(), rp) {
		in, _ := servicectx.InDocument(use, hop.At.Doc)
		visit(hop.Ref, in, hop.At.Pointer)
		last = hop.Ref
	}
	return append(layers, referent(use, dc, last, pi, declPtr))
}

// writtenRef is the $ref the reference object hop writes, as the bindings'
// table read it.
func writtenRef(serviceContext servicectx.Context, hop *soa.ReferencedPathItem) string {
	reference, _ := serviceContext.Bindings().Reference(hop)
	return reference.Hop.Ref
}

// referent returns the layer of pi, the item a chain ends at through last,
// declared at declPtr in dc's document (servicectx.ResolveObjectRef). A finding made in
// use's document names a position in another by the reference
// (referenceName).
func referent(use, dc servicectx.Context, last *soa.ReferencedPathItem, pi *soa.PathItem, declPtr jsontext.Pointer,
) layer {
	ref := layer{item: pi, decl: declPtr, name: string(declPtr), in: dc}
	if dc.IDs() != use.IDs() {
		ref.name = referenceName(writtenRef(use, last))
	}
	return ref
}

// referenceName is how a finding names the position a $ref written as ref
// names: the reference as written, with an empty fragment when it has none.
func referenceName(ref string) string {
	if !strings.Contains(ref, "#") {
		ref += "#"
	}
	return ref
}

// construct keys name what a layer declares that a nearer one can take over.
// Two layers declaring one key are a collision, and only the nearer keeps it.
const (
	constructOperation = "operation"
	constructDoc       = "doc"
	constructServers   = "servers"
	constructExtension = "extension"
	constructKey       = "key"
	constructParameter = "parameter"
)

// constructOf returns the key of one construct of kind named name.
func constructOf(kind, name string) string { return kind + "\x00" + name }

// paramConstruct returns the key of the construct a parameter of slot is, so
// two layers declaring one slot, a header's in any case, declare one construct.
func paramConstruct(slot ids.ParamKey) string {
	return constructOf(constructParameter, slot.In+"\x00"+slot.Name)
}

// itemConstruct is one construct a layer declares: its key, how a finding
// names it, and where it is written relative to the layer.
type itemConstruct struct {
	key, label string
	rel        jsontext.Pointer
}

// itemConstructs returns what layer declares, in the order its findings
// are reported.
func itemConstructs(layer layer) []itemConstruct {
	var out []itemConstruct
	add := func(kind, name, label string, rel jsontext.Pointer) {
		out = append(out, itemConstruct{key: constructOf(kind, name), label: label, rel: rel})
	}
	for _, po := range pathOperations(layer.item) {
		add(constructOperation, string(po.seg), "the "+po.method+" operation", po.seg)
	}
	for _, keyword := range pathItemDocKeywords {
		if declaresText(layer.item, keyword) {
			add(constructDoc, keyword, "the "+keyword, jsonpointer.Append("", keyword))
		}
	}
	if len(layer.item.GetServers()) > 0 {
		add(constructServers, "", "the servers list", jsonpointer.Append("", "servers"))
	}
	for _, name := range extensionNames(layer.item) {
		add(constructExtension, name, "the extension "+strconv.Quote(name), jsonpointer.Append("", name))
	}
	for _, key := range slices.Sorted(slices.Values(undeclaredPathItemKeys(layer.item))) {
		add(constructKey, key, "the undeclared key "+strconv.Quote(key), jsonpointer.Append("", key))
	}
	for i, rp := range layer.item.GetParameters() {
		if slot, ok := paramKey(layer.in.Bindings(), rp); ok {
			parameter := refmodel.ResolveObject[soa.Parameter](layer.in.Bindings(), rp)
			out = append(out, itemConstruct{key: paramConstruct(slot),
				label: fmt.Sprintf("the parameter %q in %s", parameter.GetName(), parameter.GetIn()),
				rel:   jsonpointer.Append("", "parameters", strconv.Itoa(i))})
		}
	}
	return out
}

// declaresText reports whether an item declares a text keyword at all, as a
// non-empty value: an empty pair is nothing to keep, so it cannot collide with
// anything.
func declaresText(pi *soa.PathItem, keyword string) bool {
	if keyword == "summary" {
		return pi.GetSummary() != ""
	}
	return pi.GetDescription() != ""
}

// extensionNames returns the x-* names an item declares, sorted so the findings
// that name them do not depend on the order a map iterates in.
func extensionNames(pi *soa.PathItem) []string {
	var names []string
	for name := range pi.GetExtensions().All() {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// owners records which layer keeps each construct a mount's layers declare: the
// nearest one declaring it.
type owners map[string]int

// isOverridden returns whether layer i gives up the construct key, which a nearer
// layer keeps.
func (o owners) isOverridden(i int) func(key string) bool {
	return func(key string) bool {
		at, ok := o[key]
		return ok && at != i
	}
}

// precedence returns which of layers keeps each construct, and one finding for
// each declaration a nearer layer takes over, sited at the chosen layer's and
// naming the other's position, so neither goes unreported. One layer, every
// mount with nothing beside a $ref, keeps all it declares.
//
// A farther layer is looked up by key, never scanned, so the work is the
// constructs times the layers, which the reference chain bound caps.
func precedence(layers []layer) (owners, []ir.Diagnostic) {
	if len(layers) == 1 {
		return nil, nil
	}
	decls := make([][]itemConstruct, len(layers))
	first := make([]map[string]itemConstruct, len(layers))
	for i, layer := range layers {
		decls[i] = itemConstructs(layer)
		first[i] = firstDeclared(decls[i])
	}
	owner := owners{}
	var diags []ir.Diagnostic
	for i, layer := range layers {
		for _, itemConstruct := range decls[i] {
			if _, kept := owner[itemConstruct.key]; kept {
				continue
			}
			owner[itemConstruct.key] = i
			for j := i + 1; j < len(layers); j++ {
				if other, ok := first[j][itemConstruct.key]; ok {
					diags = append(diags, layer.in.DiagAt(ir.SeverityWarning, diag.PathItemRefCollision, layer.decl+itemConstruct.rel,
						"%s is declared here, beside the path item's $ref, and again at %s in the item it "+
							"references; OpenAPI leaves which applies undefined, and this mount keeps the one declared here",
						itemConstruct.label, layers[j].name+string(other.rel)))
				}
			}
		}
	}
	return owner, diags
}

// firstDeclared indexes one layer's constructs by key, each to the first that
// declares it, which is the one a finding names.
func firstDeclared(decls []itemConstruct) map[string]itemConstruct {
	first := make(map[string]itemConstruct, len(decls))
	for _, itemConstruct := range decls {
		if _, seen := first[itemConstruct.key]; !seen {
			first[itemConstruct.key] = itemConstruct
		}
	}
	return first
}

// itemParams is a mount's path-item parameter list: each layer's entries,
// nearest first, less any (in, name) a nearer layer declares, each paired with
// the pointer of its own declaration and its layer's context, whose document
// that pointer is in, since one operation lowers every layer's.
func itemParams(layers []layer) []sourcedParam {
	if len(layers) == 1 {
		// One layer's entries are read in its operations' own scope.
		return appendSourced(layers[0].in.Bindings(), nil, layers[0].item.GetParameters(), layers[0].decl, nil, nil)
	}
	var params []sourcedParam
	shadowed := map[ids.ParamKey]bool{}
	for _, layer := range layers {
		params = appendSourced(layer.in.Bindings(), params, layer.item.GetParameters(), layer.decl, shadowed, &layer.in)
		for key := range shadowedKeys(layer.in.Bindings(), layer.item.GetParameters()) {
			shadowed[key] = true
		}
	}
	return params
}

// layerOperation is one operation a mount lowers and the index of the layer
// declaring it.
type layerOperation struct {
	layer     int
	operation pathOperation
}

// mountedOperations returns the operations a mount's layers declare, each from
// the nearest layer declaring it, which is the one precedence lets keep it. They
// come in the order one item holding them all would list them (pathOperations):
// the fixed methods in httpMethods order, then the additionalOperations keys,
// the farthest layer's first, each layer's in source order, a nearer layer's
// declaration taking the place of the key it repeats. So a mount lists the
// methods written beside a $ref where the same fields written inline would put
// them.
func mountedOperations(layers []layer) []layerOperation {
	if len(layers) == 1 {
		declared := pathOperations(layers[0].item)
		out := make([]layerOperation, 0, len(declared))
		for _, po := range declared {
			out = append(out, layerOperation{operation: po})
		}
		return out
	}
	declared := make([]map[jsontext.Pointer]pathOperation, len(layers))
	var extra []jsontext.Pointer
	listed := map[jsontext.Pointer]bool{}
	for i, layer := range slices.Backward(layers) {
		declared[i] = map[jsontext.Pointer]pathOperation{}
		for _, po := range pathOperations(layer.item) {
			declared[i][po.seg] = po
			if po.additional && !listed[po.seg] {
				listed[po.seg] = true
				extra = append(extra, po.seg)
			}
		}
	}
	var out []layerOperation
	take := func(seg jsontext.Pointer) {
		for i := range layers {
			if po, ok := declared[i][seg]; ok {
				out = append(out, layerOperation{layer: i, operation: po})
				return
			}
		}
	}
	for _, method := range httpMethods {
		take(jsonpointer.Append("", method.name))
	}
	for _, seg := range extra {
		take(seg)
	}
	return out
}

// itemServers registers the servers list a mount keeps and returns their IDs, or
// nil when no layer declares one. It runs once a mount, however many operations
// that mounts, and an operation naming servers of its own takes none of these,
// which are registered all the same: its override loses no declaration. A list
// a nearer layer overrides is not registered, as with every construct two
// layers declare (docs/compilers/openapi.md#path-item-ref-fields).
func itemServers(reg *servers.Registry, layers []layer, owner owners) ([]ir.ServerID, []ir.Diagnostic) {
	var named []ir.ServerID
	var diags []ir.Diagnostic
	for i, layer := range layers {
		if owner.isOverridden(i)(constructOf(constructServers, "")) {
			continue
		}
		declared, listDiags := reg.LowerServers(layer.in, layer.item.GetServers(), layer.decl)
		named = append(named, declared...)
		diags = append(diags, listDiags...)
	}
	return named, diags
}

// applyLayers keeps on into what every layer declares and keeps at the mount,
// farthest first, as applyPathItem does for one item.
func applyLayers(layers []layer, owner owners, into pathItemTarget) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for k, layer := range slices.Backward(layers) {
		diags = append(diags, applyPathItem(layer.in, into, layer.item, layer.decl, owner.isOverridden(k))...)
	}
	return diags
}

// keptExtensions returns the x-* entries of ext that isOverridden does not give up:
// ext itself when it gives up none.
func keptExtensions(ext *extensions.Extensions, isOverridden func(string) bool) *extensions.Extensions {
	anyOverridden := false
	for name := range ext.All() {
		anyOverridden = anyOverridden || isOverridden(constructOf(constructExtension, name))
	}
	if !anyOverridden {
		return ext
	}
	var kept []*extensions.Element
	for name, node := range ext.All() {
		if !isOverridden(constructOf(constructExtension, name)) {
			kept = append(kept, extensions.NewElem(name, node))
		}
	}
	return extensions.New(kept...)
}

// keptKeys returns the undeclared keys that isOverridden does not give up.
func keptKeys(keys []string, isOverridden func(string) bool) []string {
	return slices.DeleteFunc(keys, func(key string) bool { return isOverridden(constructOf(constructKey, key)) })
}

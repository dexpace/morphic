// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/fragment"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
)

// dynamicRefs is what a pass reads of the $dynamicRefs schemas write beside no
// $ref, which is that schema's entry where it writes one. JSON Schema 2020-12 §8.2.3.2 resolves one as a $ref, and
// reads it as dynamic only where that lands on a fragment a $dynamicAnchor
// created: named holds each verdict known so far, true for such a one, and
// spelled each position whose hop read one (ReferenceSite.Keyword). waiting is each
// site settled as a $ref while its verdict waits for a document (resettle).
type dynamicRefs struct {
	named   map[DocumentPointer]bool
	spelled map[DocumentPointer]bool
	waiting map[DocumentPointer]string
}

// newDynamicRefs returns a pass's reading of $dynamicRefs, holding none.
func newDynamicRefs() *dynamicRefs {
	return &dynamicRefs{named: map[DocumentPointer]bool{}, spelled: map[DocumentPointer]bool{}, waiting: map[DocumentPointer]string{}}
}

// dynamicRefValue is the $dynamicRef the schema node of document id writes,
// read as refOf reads a $ref, and whether it writes a string one.
func dynamicRefValue(docs *docs, id DocID, node *yaml.Node) (string, bool) {
	if node = nodeview.Deref(node); node == nil || node.Kind != yaml.MappingNode {
		return "", false
	}
	dynamicRefNode := nodeview.Deref(docs.list[id].view.ChildByToken(node, "$dynamicRef"))
	if dynamicRefNode == nil || dynamicRefNode.Kind != yaml.ScalarNode || dynamicRefNode.Tag == "!!null" {
		return "", false
	}
	return dynamicRefNode.Value, true
}

// namesDynamic reports whether the $dynamicRef value, written at
// documentPointer and reached along path, is dynamic: its fragment is a plain
// name and it resolves, as a $ref, onto a $dynamicAnchor of that name. It is
// not shown to be the $ref it spells where the resource it names declares the
// name more than once, one of the declarations a $dynamicAnchor
// (duplicateDynamic), nor where a merge past the bound or the budget may hide
// the anchor: the lowering keeps those (docs/compilers/openapi.md#dynamic-ref).
// known is false, and nothing kept, while its hop waits for a document not yet
// read.
func namesDynamic(binder *binder, documentPointer DocumentPointer, path []*yaml.Node, value string) (dynamic, known bool) {
	if named, ok := binder.dyn.named[documentPointer]; ok {
		return named, true
	}
	name := string(fragment.Pointer(value))
	if name == "" || strings.HasPrefix(name, "/") {
		binder.dyn.named[documentPointer] = false
		return false, true
	}
	hop := binder.resolve(documentPointer, path, value, true)
	switch {
	case hop.Reason == PendingExternalDocumentRead:
		return false, false
	case binder.work.over():
		return true, true
	case hop.Status == Resolved:
		dynamic = slices.Contains(binder.ids.dynamic[dynamicKey{doc: hop.Target.Doc, name: name}], hop.Target)
	case hop.Reason == DuplicateAnchor:
		dynamic = duplicateDynamic(binder, documentPointer, path, value, name)
	default:
		dynamic = hop.Reason == MergeBound
	}
	binder.dyn.named[documentPointer] = dynamic
	return dynamic, true
}

// duplicateDynamic reports whether one of the declarations of the plain name
// name that the resource the $dynamicRef value, written at documentPointer and
// reached along path, names holds two or more of is a $dynamicAnchor: the
// resource's own, as resolve read them, and no other resource's of its
// document. A resource it cannot name again, which resolve named, reads as
// dynamic.
func duplicateDynamic(binder *binder, documentPointer DocumentPointer, path []*yaml.Node, value, name string) bool {
	in, known := binder.resources.holding(documentPointer, path, true, binder.ids.readsDialects(documentPointer.Doc))
	uri, _, _ := strings.Cut(value, "#")
	to, reason, _ := binder.named(in, uri)
	dynamic := binder.ids.dynamic[dynamicKey{doc: to.root.Doc, name: name}]
	return !known || reason != NoReason || slices.ContainsFunc(binder.ids.anchors[anchorKey{root: to.root, name: name}],
		func(at DocumentPointer) bool { return slices.Contains(dynamic, at) })
}

// staticSites moves each $dynamicRef noted since the table last settled that
// is the $ref it spells, or may be once the document its hop waits for is
// read, among the sites to settle, as a $ref written there would be. The
// dynamic ones, and those beside a $ref, are left to land (landDynamic). A
// binding its context stopped reads none further.
func staticSites(binder *binder) {
	dynamic := binder.find.freshDynamic[:0]
	for _, dynamicSite := range binder.find.freshDynamic {
		if binder.work.cancelled() {
			break
		}
		if dynamicSite.beside {
			dynamic = append(dynamic, dynamicSite)
			continue
		}
		path, _ := binder.docs.path(dynamicSite.at)
		named, known := namesDynamic(binder, dynamicSite.at, path, dynamicSite.value)
		if named {
			dynamic = append(dynamic, dynamicSite)
			continue
		}
		if !known {
			binder.dyn.waiting[dynamicSite.at] = dynamicSite.value
		}
		if !binder.find.sites[dynamicSite.at] {
			binder.find.sites[dynamicSite.at] = true
			binder.find.fresh = append(binder.find.fresh, dynamicSite.at)
		}
	}
	binder.find.freshDynamic = dynamic
}

// resettle reports whether site, settled as a $ref while its $dynamicRef's
// verdict waited for a document, is dynamic now that verdict is known, and
// leaves it to land (landDynamic) where it is: it has no entry.
func resettle(binder *binder, site DocumentPointer) bool {
	value, waited := binder.dyn.waiting[site]
	if !waited {
		return false
	}
	path, _ := binder.docs.path(site)
	named, known := namesDynamic(binder, site, path, value)
	if known {
		delete(binder.dyn.waiting, site)
	}
	if named {
		binder.find.freshDynamic = append(binder.find.freshDynamic, dynamicSite{at: site, value: value})
	}
	return named
}

// keywordAt is the keyword the reference whose hop the pass read at
// documentPointer is written under.
func keywordAt(binder *binder, documentPointer DocumentPointer) string {
	if binder.dyn.spelled[documentPointer] {
		return "$dynamicRef"
	}
	return "$ref"
}

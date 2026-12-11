// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"net/url"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/fragment"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
)

// dynamicRefs is what a pass reads of the $dynamicRefs schemas write beside no
// $ref, which is that schema's entry where it writes one. JSON Schema 2020-12
// §8.2.3.2 resolves one as a $ref, and reads it as dynamic only where that
// lands on a fragment a $dynamicAnchor created: named holds each answer known
// so far, true for such a one, and spelled each position whose hop read one
// (ReferenceSite.Keyword). waiting is each site settled as a $ref while its
// answer waits for a document (resettle).
type dynamicRefs struct {
	res     *resolver
	named   map[DocumentPointer]bool
	spelled map[DocumentPointer]bool
	waiting map[DocumentPointer]string
}

// newDynamicRefs returns a pass's reading of $dynamicRefs, holding none.
func newDynamicRefs() *dynamicRefs {
	return &dynamicRefs{named: map[DocumentPointer]bool{}, spelled: map[DocumentPointer]bool{}, waiting: map[DocumentPointer]string{}}
}

// dynamicRefValue is the $dynamicRef the schema node writes, read through view
// as refOf reads a $ref, and whether it writes a string one.
func dynamicRefValue(view *nodeview.View, node *yaml.Node) (string, bool) {
	if node = nodeview.Deref(node); node == nil || node.Kind != yaml.MappingNode {
		return "", false
	}
	dynamicRefNode := nodeview.Deref(view.ChildByToken(node, "$dynamicRef"))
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
func (d *dynamicRefs) namesDynamic(documentPointer DocumentPointer, path []*yaml.Node, value string) (dynamic, known bool) {
	if isDynamic, ok := d.named[documentPointer]; ok {
		return isDynamic, true
	}
	name := string(fragment.Pointer(value))
	if name == "" || strings.HasPrefix(name, "/") {
		d.named[documentPointer] = false
		return false, true
	}
	hop := d.res.resolve(documentPointer, path, value, true)
	switch {
	case hop.Reason == PendingExternalDocumentRead:
		return false, false
	case d.res.work.over():
		return true, true
	case hop.Status == Resolved:
		dynamic = slices.Contains(d.res.ids.dynamic[documentDynamicKey{doc: hop.Target.Doc, name: name}], hop.Target)
	case hop.Reason == DuplicateAnchor:
		dynamic = d.duplicateDynamic(documentPointer, path, value, name)
	default:
		dynamic = hop.Reason == MergeBound
	}
	d.named[documentPointer] = dynamic
	return dynamic, true
}

// duplicateDynamic reports whether one of the declarations of the plain name
// name that the resource the $dynamicRef value, written at documentPointer and
// reached along path, names holds two or more of is a $dynamicAnchor: the
// resource's own, as resolve read them, and no other resource's of its
// document. A resource it cannot name again, which resolve named, reads as
// dynamic.
func (d *dynamicRefs) duplicateDynamic(documentPointer DocumentPointer, path []*yaml.Node, value, name string) bool {
	in, known := d.res.resources.holding(documentPointer, path, true, d.res.ids.readsDialects(documentPointer.Doc))
	uri, _, _ := strings.Cut(value, "#")
	to, reason, _ := d.res.named(in, uri)
	dynamic := d.res.ids.dynamic[documentDynamicKey{doc: to.root.Doc, name: name}]
	return !known || reason != NoReason || slices.ContainsFunc(d.res.ids.anchors[resourceAnchorKey{root: to.root, name: name}],
		func(at DocumentPointer) bool { return slices.Contains(dynamic, at) })
}

// staticSites moves each $dynamicRef noted since the table last settled that
// is the $ref it spells, or may be once the document its hop waits for is
// read, among the sites to settle, as a $ref written there would be. The
// dynamic ones, and those beside a $ref, are left to land (landDynamic). A
// binding its context stopped reads none further.
func (d *dynamicRefs) staticSites() {
	dynamic := d.res.find.freshDynamic[:0]
	for _, siteEntry := range d.res.find.freshDynamic {
		if d.res.work.cancelled() {
			break
		}
		if siteEntry.beside {
			dynamic = append(dynamic, siteEntry)
			continue
		}
		path, _ := d.res.docs.path(siteEntry.at)
		isDynamic, known := d.namesDynamic(siteEntry.at, path, siteEntry.value)
		if isDynamic {
			dynamic = append(dynamic, siteEntry)
			continue
		}
		if !known {
			d.waiting[siteEntry.at] = siteEntry.value
		}
		if !d.res.find.sites[siteEntry.at] {
			d.res.find.sites[siteEntry.at] = true
			d.res.find.fresh = append(d.res.find.fresh, siteEntry.at)
		}
	}
	d.res.find.freshDynamic = dynamic
}

// resettle reports whether site, settled as a $ref while its $dynamicRef's
// answer waited for a document, is dynamic now that answer is known, and
// leaves it to land (landDynamic) where it is: it has no entry.
func (d *dynamicRefs) resettle(site DocumentPointer) bool {
	value, waited := d.waiting[site]
	if !waited {
		return false
	}
	path, _ := d.res.docs.path(site)
	isDynamic, known := d.namesDynamic(site, path, value)
	if known {
		delete(d.waiting, site)
	}
	if isDynamic {
		d.res.find.freshDynamic = append(d.res.find.freshDynamic, dynamicRefSite{at: site, value: value})
	}
	return isDynamic
}

// keywordAt is the keyword the reference whose hop the pass read at
// documentPointer is written under.
func (d *dynamicRefs) keywordAt(documentPointer DocumentPointer) string {
	if d.spelled[documentPointer] {
		return "$dynamicRef"
	}
	return "$ref"
}

// landDynamic lands on what each dynamic reference noted since the table last
// settled names, as the $ref naming its anchor would, for the schema an
// expansion builds where the model holds none: the one schema declaring a
// $dynamicRef's anchor, and the root of a $recursiveRef's resource, which a
// $ref of "#" written there resolves to. staticSites, asking namesDynamic, has
// taken each $dynamicRef that is the $ref it spells, so those left are
// dynamic. A hop left unresolved lands nowhere. A name is asked only of a
// document open, whose identifiers are read whole. It asks no context
// between sites (GitHub #1968).
func (d *dynamicRefs) landDynamic() {
	dynamic, recursive := d.res.find.freshDynamic, d.res.find.freshRecursive
	d.res.find.freshDynamic, d.res.find.freshRecursive = nil, nil
	for _, siteEntry := range dynamic {
		name, _, ok := DynamicFragment(siteEntry.value)
		if !ok {
			continue
		}
		d.res.find.identify(siteEntry.at.Doc)
		at := d.res.ids.dynamic[documentDynamicKey{doc: siteEntry.at.Doc, name: name}]
		if len(at) != 1 {
			continue
		}
		path, _ := d.res.docs.path(siteEntry.at)
		if hop := d.res.resolve(siteEntry.at, path, "#"+url.PathEscape(name), true); hop.Status == Resolved && hop.Target == at[0] {
			d.res.find.landOn(siteEntry.at, hop)
		}
	}
	for _, site := range recursive {
		path, _ := d.res.docs.path(site)
		if hop := d.res.resolve(site, path, "#", true); hop.Status == Resolved {
			d.res.find.landOn(site, hop)
		}
	}
}

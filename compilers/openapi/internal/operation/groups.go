// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	soa "github.com/speakeasy-api/openapi/openapi"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// lowerTagDefs registers the document's declared tag metadata into TagDefs; tag
// membership itself stays as []string on each tagged operation.
//
// Parent and Kind are recorded as declared (OpenAPI 3.2's tag hierarchy and tag
// role, both dropped until GitHub #613). Reading a role out of Kind is grouping
// policy rather than a property of the document, so it is not interpreted here.
func lowerTagDefs(serviceContext servicectx.Context) ([]ir.TagDef, []ir.Diagnostic) {
	tags := serviceContext.Doc.GetTags()
	if len(tags) == 0 {
		return nil, nil
	}
	defs := make([]ir.TagDef, 0, len(tags))
	var diags []ir.Diagnostic
	for i, t := range tags {
		if t == nil {
			continue
		}
		kept, keptDiags := tagKeys(serviceContext, t, jsonpointer.Append("", "tags", strconv.Itoa(i)))
		diags = append(diags, keptDiags...)
		defs = append(defs, ir.TagDef{
			Name:      t.GetName(),
			Docs:      tagDocsFrom(t),
			Parent:    t.GetParent(),
			Kind:      t.GetKind(),
			Unmodeled: kept,
		})
	}
	return defs, diags
}

// tagKeys returns what the tag t, written at ptr, writes that its TagDef has
// no field for: its x-* and undeclared keys unscoped, and its externalDocs
// object's under externalDocs (docs/ir/unmodeled.md#carriers).
func tagKeys(serviceContext servicectx.Context, t *soa.Tag, ptr jsontext.Pointer) (ir.Unmodeled, []ir.Diagnostic) {
	kept, diags := annotation.ExtensionsFrom(t.GetExtensions(), serviceContext.Place(), ptr)
	diags = append(diags, unmodeled.UnknownKeysIn(&kept, t, serviceContext.Place(), ptr)...)
	ed, edPtr := t.GetExternalDocs(), jsonpointer.Append(ptr, "externalDocs")
	edExt, edDiags := annotation.ExtensionsUnder(ed.GetExtensions(), serviceContext.Place(), edPtr, "externalDocs")
	kept = unmodeled.MergeUnmodeled(kept, edExt)
	diags = append(diags, edDiags...)
	return kept, append(diags, unmodeled.UnknownKeysUnder(&kept, ed, serviceContext.Place(), edPtr, "externalDocs")...)
}

// tagGroups gives each group a declared tag forms the vendor extensions of the
// tag's first declaration and the tier they state, recorded in its Inferred,
// and reports a tier stated on a tag that forms no group, and a deprecation
// stated on any, which fill nothing (docs/compilers/openapi.md#tag-groups).
func tagGroups(promoter promotion.Promoter, groups []ir.OperationGroup, defs []ir.TagDef) []ir.Diagnostic {
	first := map[ir.GroupID]int{}
	for i := range slices.Backward(defs) {
		first[ids.TagGroup(defs[i].Name)] = i
	}
	formed := map[string]bool{}
	var diags []ir.Diagnostic
	stack := make([]*ir.OperationGroup, 0, len(groups))
	for i := range groups {
		stack = append(stack, &groups[i])
	}
	for len(stack) > 0 {
		operationGroup := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for i := range operationGroup.Groups {
			stack = append(stack, &operationGroup.Groups[i])
		}
		i, declared := first[operationGroup.ID]
		if !declared {
			continue
		}
		formed[defs[i].Name] = true
		operationGroup.Unmodeled = unmodeled.MergeUnmodeled(operationGroup.Unmodeled, vendorExtensions(defs[i].Unmodeled))
		diags = append(diags, promotion.GroupStability(promoter, operationGroup.Unmodeled, &operationGroup.Stability, &operationGroup.Inferred)...)
	}
	for _, def := range defs {
		if !formed[def.Name] {
			diags = append(diags, promotion.ReportUnattachedStability(promoter, def.Name, def.Unmodeled)...)
		}
		diags = append(diags, promotion.ReportUnattachedDeprecation(promoter, def.Name, formed[def.Name], def.Unmodeled)...)
	}
	return diags
}

// vendorExtensions returns the entries of unmodeled kept as the tag's own
// vendor extensions, unscoped: its externalDocs object's stay on the tag alone.
func vendorExtensions(keptMap ir.Unmodeled) ir.Unmodeled {
	var out ir.Unmodeled
	for key, entry := range keptMap {
		if entry.Reason == ir.ReasonVendorExtension && !strings.Contains(strings.TrimPrefix(key, "openapi:"), "/") {
			if out == nil {
				out = ir.Unmodeled{}
			}
			out[key] = entry
		}
	}
	return out
}

// tagDocsFrom maps a Tag's summary, description, and externalDocs onto Docs.
func tagDocsFrom(t *soa.Tag) ir.Docs {
	docs := ir.Docs{Summary: t.GetSummary(), Description: t.GetDescription()}
	if ed := t.GetExternalDocs(); ed != nil {
		docs.ExternalDocs = append(docs.ExternalDocs, ir.ExternalDoc{URL: ed.GetURL(), Description: ed.GetDescription()})
	}
	return docs
}

// groupAssignment is where an operation is filed: the groups it nests in, outermost
// first, the heuristic that chose them, empty where the document declares them,
// the further groups the document exposes it under, each nested as levels is,
// and what reading the document for them found.
type groupAssignment struct {
	levels              []groupLevel
	secondaryGroupPaths [][]groupLevel
	inferred            ir.Inferred
	diags               []ir.Diagnostic
}

// assignGroup resolves where the active strategy files src, declared at decl in
// serviceContext's document and mounted at path. A group is resolved by
// identity: its ID is its key here and in the IR, so two operations share a
// group exactly when they share an ID. GroupByExtension files src by the first
// path its extension states, or by GroupingExtension.Fallback where it states
// none, and names a remount for each other path it or its aliases state,
// whichever strategy files it (docs/compilers/openapi.md#extension-groups).
func (g *serviceGroups) assignGroup(serviceContext servicectx.Context, src *soa.Operation, decl jsontext.Pointer, path string) groupAssignment {
	if serviceContext.Grouping != servicectx.GroupByExtension {
		return g.assignGroupBy(serviceContext.Grouping, src, path)
	}
	paths, aliases, diags := extensionPaths(serviceContext, src, decl)
	var filed groupAssignment
	if len(paths) == 0 {
		filed = g.assignGroupBy(serviceContext.GroupingExtension.Fallback, src, path)
	} else {
		filed = groupAssignment{levels: extensionLevels(paths[0]), inferred: servicectx.GroupExtensionHeuristic}
		paths = paths[1:]
	}
	for _, groupPath := range slices.Concat(paths, aliases) {
		filed.secondaryGroupPaths = append(filed.secondaryGroupPaths, extensionLevels(groupPath))
	}
	filed.diags = diags
	return filed
}

// assignGroupBy files src, mounted at path, by its path's first segment under
// GroupByPathPrefix and by its tags under any other strategy: in the first
// navigational tag's group, nested under the tags its declared parents name
// (GitHub #613), or in the untagged group. That group's hint stays "default"
// beside a tag of that name: the IDs differ, the emitter names the tag before a
// hint that meets it (docs/emitters/refine/naming.md), and the names pass
// reports this one.
func (g *serviceGroups) assignGroupBy(strategy servicectx.GroupingStrategy, src *soa.Operation, path string) groupAssignment {
	if strategy == servicectx.GroupByPathPrefix {
		seg := firstPathSegment(pathOnly(path))
		levels := []groupLevel{{id: ids.PathPrefixGroup(seg), name: ir.NamingFor(seg)}}
		return groupAssignment{levels: levels, inferred: servicectx.GroupPathPrefixHeuristic}
	}
	for _, tag := range src.GetTags() {
		if g.tags.navigational(tag) {
			return groupAssignment{levels: g.tags.levels(tag)}
		}
	}
	return groupAssignment{levels: []groupLevel{{id: ids.DefaultGroup(), name: compilerkit.NamingHint("default")}}}
}

// extensionPaths returns the group paths src's grouping extension states and
// those its aliases state, each outermost segment first, nil where a key states
// none. A value stating no path is reported at its key, as the document means
// something else by it, and read as if the key were absent. A value that does
// not serialize is absent here, as applyOperationAnnotations reports it.
func extensionPaths(serviceContext servicectx.Context, src *soa.Operation, decl jsontext.Pointer) (paths, aliases [][]string, diags []ir.Diagnostic) {
	ext := serviceContext.GroupingExtension
	written := annotation.ExtensionsNamed(src.GetExtensions(), slices.Values(ext.Keys(serviceContext.Grouping)))
	if entry, ok := written["openapi:"+ext.Key]; ok {
		var fits bool
		if paths, fits = ext.Paths(entry.Value); !fits {
			diags = append(diags, serviceContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, jsonpointer.Append(decl, ext.Key),
				"extension %q names no group path of at most %d segments, none empty, written as text whose dots "+
					"separate them or as a list of such text, so the operation is grouped as if it were absent",
				ext.Key, servicectx.MaxGroupPathDepth))
		}
	}
	if entry, ok := written["openapi:"+ext.Aliases]; ok {
		var fits bool
		if aliases, fits = ext.AliasPaths(entry.Value); !fits {
			diags = append(diags, serviceContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, jsonpointer.Append(decl, ext.Aliases),
				"extension %q is no list of aliases, each an object stating group paths under %q as that key "+
					"states them, so none of its paths gets a group", ext.Aliases, ext.Key))
		}
	}
	return paths, aliases, diags
}

// extensionLevels returns the groups path nests an operation in, outermost
// first, each named by its segment and identified by the path to it.
func extensionLevels(path []string) []groupLevel {
	levels := make([]groupLevel, 0, len(path))
	for i, seg := range path {
		levels = append(levels, groupLevel{id: ids.ExtensionGroup(path[:i+1]), name: ir.NamingFor(seg)})
	}
	return levels
}

// groupLevel is one group an operation is filed under: its ID, and the naming
// and docs it is created with.
type groupLevel struct {
	id   ir.GroupID
	name ir.Naming
	docs ir.Docs
}

// navigationalKind is the tag kind OpenAPI 3.2's registry defines for a tag
// that groups operations into sections.
const navigationalKind = "nav"

// tagIndex is a document's declared tags by name, the first declaration of a
// name winning, so which one supplies a tag's kind, parent and docs does not
// depend on the order operations are lowered in.
type tagIndex map[string]*soa.Tag

// indexTags indexes tags by name.
func indexTags(tags []*soa.Tag) tagIndex {
	out := make(tagIndex, len(tags))
	for _, t := range tags {
		if _, seen := out[t.GetName()]; t != nil && !seen {
			out[t.GetName()] = t
		}
	}
	return out
}

// navigational reports whether tag groups operations into sections: one the
// document does not declare, or one declaring no kind or the navigational one.
// Any other kind is skipped, registered or not, as reading a section out of an
// unregistered string would be an inference (invariant 6). Nothing is reported:
// TagDef keeps the kind and Operation.Tags every membership.
func (x tagIndex) navigational(tag string) bool {
	kind := x[tag].GetKind()
	return kind == "" || kind == navigationalKind
}

// parent returns the tag tag nests under: the parent it declares, when that is
// itself a declared navigational tag, and "" otherwise.
func (x tagIndex) parent(tag string) string {
	parent := x[tag].GetParent()
	if parent == "" || x[parent] == nil || !x.navigational(parent) {
		return ""
	}
	return parent
}

// chain returns the tags tag nests under, outermost first and ending with tag,
// following each declared parent. Where the walk meets a tag it already passed,
// the parents form a cycle: the chain starts at the first tag of the cycle it
// reached, so the tags on a cycle nest under none of one another while every
// tag outside it keeps its parent. Any suffix of a walk is the walk from that
// tag, so every tag's chain agrees with its descendants'. A walk passes each
// declared tag at most once, which bounds it.
func (x tagIndex) chain(tag string) []string {
	walk := []string{tag}
	at := map[string]int{tag: 0}
	for range len(x) {
		parent := x.parent(walk[len(walk)-1])
		if parent == "" {
			break
		}
		if i, seen := at[parent]; seen {
			walk = walk[:i+1]
			break
		}
		at[parent] = len(walk)
		walk = append(walk, parent)
	}
	slices.Reverse(walk)
	return walk
}

// levels returns the groups an operation filed under tag nests in, outermost
// first.
func (x tagIndex) levels(tag string) []groupLevel {
	chain := x.chain(tag)
	out := make([]groupLevel, 0, len(chain))
	for _, t := range chain {
		out = append(out, groupLevel{id: ids.TagGroup(t), name: ir.NamingFor(t), docs: tagDocsFrom(x[t])})
	}
	return out
}

// firstPathSegment returns the first non-empty segment of a path, or "" when the
// path has none.
func firstPathSegment(path string) string {
	for seg := range strings.SplitSeq(path, "/") {
		if seg != "" {
			return seg
		}
	}
	return ""
}

// serviceGroups accumulates operation groups by ID while preserving first-seen
// insertion order, so a group's operations gather across paths without
// reordering the groups themselves. A group nested under another (an OpenAPI
// 3.2 tag parent) is recorded in parentOf and attached to it by finalize.
type serviceGroups struct {
	tags     tagIndex
	order    []ir.GroupID
	byID     map[ir.GroupID]*ir.OperationGroup
	parentOf map[ir.GroupID]ir.GroupID
}

// newServiceGroups returns an empty group accumulator over the declared tags.
func newServiceGroups(tags []*soa.Tag) *serviceGroups {
	return &serviceGroups{
		tags:     indexTags(tags),
		byID:     make(map[ir.GroupID]*ir.OperationGroup),
		parentOf: make(map[ir.GroupID]ir.GroupID),
	}
}

// group returns the group with the given ID, creating it via mk on first sight
// and recording its insertion order. It stamps the ID itself, so a group's ID is
// its key by construction rather than by every caller repeating it.
func (g *serviceGroups) group(id ir.GroupID, mk func() ir.OperationGroup) *ir.OperationGroup {
	if existing, ok := g.byID[id]; ok {
		return existing
	}
	created := mk()
	created.ID = id
	g.byID[id] = &created
	g.order = append(g.order, id)
	return &created
}

// place returns the innermost group of levels, creating each level on first
// sight nested under the one before it. A level's parent is fixed when it is
// created, which is sound because every operation reaching a group reaches it
// through the same outer levels: a tag's chain is its descendants' too
// (tagIndex.chain), and a group path's prefix names the group it nests in
// (ids.ExtensionGroup). It puts each parent before its children in the
// insertion order.
func (g *serviceGroups) place(levels []groupLevel) *ir.OperationGroup {
	var grp *ir.OperationGroup
	var parent ir.GroupID
	for _, groupLevel := range levels {
		if _, seen := g.byID[groupLevel.id]; !seen && parent != "" {
			g.parentOf[groupLevel.id] = parent
		}
		grp = g.group(groupLevel.id, func() ir.OperationGroup { return ir.OperationGroup{Name: groupLevel.name, Docs: groupLevel.docs} })
		parent = groupLevel.id
	}
	return grp
}

// finalize returns the accumulated groups in insertion order, each carrying the
// groups nested under it in insertion order, and only those with no parent at
// the top level. It builds from the end of the order, where a parent's children
// are already built, so it needs no recursion.
func (g *serviceGroups) finalize() []ir.OperationGroup {
	children := make(map[ir.GroupID][]ir.GroupID, len(g.parentOf))
	for _, id := range g.order {
		if parent, nested := g.parentOf[id]; nested {
			children[parent] = append(children[parent], id)
		}
	}
	built := make(map[ir.GroupID]ir.OperationGroup, len(g.order))
	for _, id := range slices.Backward(g.order) {
		grp := *g.byID[id]
		for _, child := range children[id] {
			grp.Groups = append(grp.Groups, built[child])
		}
		built[id] = grp
	}
	out := make([]ir.OperationGroup, 0, len(g.order))
	for _, id := range g.order {
		if _, nested := g.parentOf[id]; !nested {
			out = append(out, built[id])
		}
	}
	return out
}

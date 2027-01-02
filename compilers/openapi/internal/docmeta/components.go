// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package docmeta

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// retainedSections are the components sections with no registry. Schemas and
// security schemes are lowered whole and unconditionally; an entry of one of
// these reaches the IR only where a lowering follows a reference to it.
// mediaTypes is OpenAPI 3.2's, which the parser does not model and the load
// phase does (load.MediaTypes).
func retainedSections() []string {
	return []string{"responses", "parameters", "examples", "requestBodies", "headers", "links", "callbacks",
		"pathItems", "mediaTypes"}
}

// retainUnreferencedComponents keeps every entry of a retainedSections section
// that no lowering resolved a reference to verbatim on the document, under
// openapi:components/<section>/<name> with ReasonUnimplemented and no diagnostic
// (GitHub #616), and returns the JSON Pointer of each kept entry. It must run
// after every lowering that follows a reference: only they know what they
// followed (servicectx.Context.Reached), and a $ref string they never follow, in an
// x- extension or an example's value, carries nothing of its target into the
// IR. A section is read through `<<` merge keys, so a merged-in entry is kept
// under its own name.
func retainUnreferencedComponents(serviceContext servicectx.Context) (ir.Unmodeled, []jsontext.Pointer, []ir.Diagnostic) {
	view := yamltree.New()
	components := view.ChildByToken(yamltree.DocumentRoot(serviceContext.Doc.GetRootNode()), "components")
	var out ir.Unmodeled
	var retained []jsontext.Pointer
	var diags []ir.Diagnostic
	for _, section := range retainedSections() {
		for _, entry := range view.MappingPairs(view.ChildByToken(yamltree.Deref(components), section)) {
			pointer := jsonpointer.Append("", "components", section, entry.Key)
			if serviceContext.Reached(pointer) {
				continue
			}
			kept, keptDiags := unmodeled.KeepNodeInto(&out, "openapi:"+ids.Scope("components", section, entry.Key),
				entry.Val, ir.ReasonUnimplemented, serviceContext.Place().At(pointer))
			diags = append(diags, keptDiags...)
			if kept {
				retained = append(retained, pointer)
			}
		}
	}
	if view.Exhausted() {
		diags = append(diags, serviceContext.DiagAt(ir.SeverityWarning, diag.DegradedConstruct, jsonpointer.Append("", "components"),
			"components merges through `<<` deeper than %d levels; entries past that are not kept", yamltree.MergeDepthLimit))
	}
	return out, retained, diags
}

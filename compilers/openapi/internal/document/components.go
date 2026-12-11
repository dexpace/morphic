// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package document

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/service"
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
// openapi:components/<section>/<name> with ReasonNoIRHome and no diagnostic
// (GitHub #616). It must run after every lowering that follows a reference:
// only they know what they followed (service.Ctx.Reached), and a $ref string
// they never follow, in an x- extension or an example's value, carries nothing
// of its target into the IR. A section is read as the parser reads it, through `<<` merge keys,
// so a merged-in entry is kept under its own name. One whose $ref names
// nothing is kept too, as written.
func retainUnreferencedComponents(serviceContext service.Ctx) (ir.Unmodeled, []ir.Diagnostic) {
	view := nodeview.New()
	components := view.ChildByToken(nodeview.DocumentRoot(serviceContext.Doc.GetRootNode()), "components")
	var out ir.Unmodeled
	var diags []ir.Diagnostic
	for _, section := range retainedSections() {
		for _, entry := range view.MappingPairs(view.ChildByToken(nodeview.Deref(components), section)) {
			pointer := jsonpointer.Append("", "components", section, entry.Key)
			if serviceContext.Reached(pointer) {
				continue
			}
			kept, keptDiags := annotation.KeepNodeInto(&out, "openapi:"+ids.Scope("components", section, entry.Key),
				entry.Val, ir.ReasonNoIRHome, serviceContext.Place().At(pointer))
			diags = append(diags, keptDiags...)
			if kept {
				// A discriminator's values are references wherever it is kept.
				diags = append(diags, schema.KeepDiscriminatorsWithin(serviceContext.Ctx, nil, pointer)...)
			}
		}
	}
	if view.Exhausted() {
		diags = append(diags, serviceContext.DiagAt(ir.SeverityWarning, diag.DegradedConstruct, jsonpointer.Append("", "components"),
			"components merges through `<<` deeper than %d levels; entries past that are not kept", nodeview.MergeDepthLimit))
	}
	return out, diags
}

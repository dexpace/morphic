// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"encoding/json/jsontext"
	"slices"

	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/speakeasy-api/openapi/sequencedmap"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// lowerHeaders lowers a header map into Headers in source order. Each
// entry's own pointer stays its ID and Provenance (two keys $ref'ing the same
// header must not collide), but its schema — and the name hint that schema is
// hoisted under — follow the ref target's declaration instead (issue #107).
func lowerHeaders(serviceContext servicectx.Context, loweringState operationLoweringState, headers *sequencedmap.Map[string, *soa.ReferencedHeader], basePtr jsontext.Pointer) ([]ir.Header, []ir.Diagnostic) {
	if headers == nil || headers.Len() == 0 {
		return nil, nil
	}
	var diags []ir.Diagnostic
	out := make([]ir.Header, 0, headers.Len())
	for name, rh := range headers.All() {
		hptr := jsonpointer.Append(basePtr, "headers", name)
		declaredHeader, dc, hdecl := servicectx.ResolveObjectRef[soa.Header](serviceContext, rh, hptr)
		if declaredHeader == nil {
			continue
		}
		lowered, headerDiags := lowerHeader(serviceContext, dc, loweringState, declaredHeader, name, hptr, hdecl)
		diags = append(diags, headerDiags...)
		// A summary or description beside a $ref of the entry's chain documents
		// this header rather than the declaration it names (GitHub #610).
		lowered.Docs = refmodel.FoldRefDocs[soa.Header](serviceContext.Bindings(), rh, lowered.Docs)
		beside, besideDiags := servicectx.UnmodeledRefSiblings[soa.Header](serviceContext, rh, hptr, true)
		lowered.Unmodeled = unmodeled.MergeUnmodeled(lowered.Unmodeled, beside)
		diags = append(diags, besideDiags...)
		out = append(out, lowered)
	}
	return out, diags
}

// lowerHeader lowers one header entry into a Header. Its schema goes through
// schema.FillPropertyDetail like a model property's: a header schema declares
// docs, constraints, xml, examples and validation-only keywords the same way,
// and ir.Property has a field for each, so the header path had no reason to drop
// them (GitHub #116). Its style and explode are what Header.Style and Explode
// hold, as declared: undeclared, each stays unset rather than being written as
// the default. Written beside content, where they have no effect, they lower
// as declared, and load's rule table reports them, as a parameter's.
func lowerHeader(serviceContext, dc servicectx.Context, loweringState operationLoweringState, header *soa.Header, name string, hptr, hdecl jsontext.Pointer) (ir.Header, []ir.Diagnostic) {
	chosen, diags := chooseTypeSpelling(dc, loweringState, header.GetSchema(), header.GetContent(), header.GetRootNode(), hdecl,
		"header", "ir.Property")
	// The schema is named after the key the header is declared under, never
	// this mount's, and lowered in its declaration's document (dc), so every
	// response mounting one header builds the same nodes beneath it, in
	// whichever order they lower (GitHub #433).
	headerType, headerDiags := schema.LowerUseSiteRef(chosen.ctx.Context, loweringState.types, schema.TopLevelDepth, serviceContext.Statements().Of(chosen.js), chosen.pointer)
	diags = append(diags, headerDiags...)
	property := ir.Property{
		ID:         serviceContext.IDs().Property(hptr),
		Name:       ir.NamingFor(name),
		WireName:   name,
		Type:       headerType,
		Required:   header.GetRequired(),
		Provenance: serviceContext.Place().At(hptr),
	}
	if chosen.mediaType != "" {
		// The media type a content-style header serializes its value in, which is
		// what ir.Encoding.MediaType holds. Nothing else on this path writes
		// Property.Encoding, so the content spelling loses nothing the schema
		// spelling keeps.
		property.Encoding = &ir.Encoding{MediaType: chosen.mediaType}
	}
	// The property holds what the schema writes beside what the header object
	// writes, so the schema's entries are kept beneath its scope: the two can
	// spell one key.
	diags = append(diags, schema.FillPropertyDetail(chosen.ctx.Context, loweringState.types, &property, serviceContext.Statements().Of(chosen.js), chosen.pointer)...)
	promotion.DropContained(dc.Promoter(), &property.Unmodeled)
	property.Unmodeled = unmodeled.MergeUnmodeled(unmodeled.Under(chosen.schemaScope(), property.Unmodeled), chosen.unmodeled)
	diags = append(diags, applyHeaderAnnotations(dc, &property, header, hdecl, chosen.examples)...)
	fallbackReferent := dc.Promoter().WithOwnCarriedState(schema.UseSiteExtensionFallbacks(dc.Context, serviceContext.Statements().Of(chosen.js), property.Type, chosen.pointer), property.Unmodeled,
		chosen.carries...)
	own := promotion.ScopedExtensions(dc.Promoter(), property.Unmodeled, chosen.carries...)
	diags = append(diags, schema.PromoteUse(dc.Context, fallbackReferent, own, &property.Deprecation, &property.Secret, &property.Provenance)...)
	diags = append(diags, promoteShadowed(dc, property.Unmodeled, chosen.carries...)...)
	lowered := ir.Header{Property: property, Explode: header.Explode}
	if header.Style != nil {
		lowered.Style = string(*header.Style)
	}
	return lowered, diags
}

// applyHeaderAnnotations overlays the annotations the header object writes on
// itself onto property, after its schema's. A header carries both, and the
// header's own are the more specific of the two — they describe this header
// rather than the type it happens to be. media is what its chosen content
// entry wrote.
func applyHeaderAnnotations(serviceContext servicectx.Context, property *ir.Property, header *soa.Header, hdecl jsontext.Pointer, media []ir.Example) []ir.Diagnostic {
	if description := header.GetDescription(); description != "" {
		property.Docs.Description = description
	}
	if header.GetDeprecated() {
		property.Deprecation = &ir.Deprecation{}
	}
	own, diags := exampleList(serviceContext, header.GetExample(), header.GetExamples(), hdecl)
	// The examples a position writes and its media type writes replace the
	// schema's, neither replacing the other (GitHub #611).
	if ex := slices.Concat(own, media); len(ex) > 0 {
		property.Examples = ex
	}
	hExt, extDiags := annotation.ExtensionsFrom(header.GetExtensions(), serviceContext.Place(), hdecl)
	diags = append(diags, extDiags...)
	property.Unmodeled = unmodeled.MergeUnmodeled(property.Unmodeled, hExt)
	return append(diags, unmodeled.UnknownKeysIn(&property.Unmodeled, header, serviceContext.Place(), hdecl)...)
}

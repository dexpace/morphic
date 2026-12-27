// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package docmeta

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// Meta is the document-level metadata: what ir.Document carries that belongs
// to neither the type graph nor the service graph. RetainedComponentPointers lists the JSON
// Pointers of unreferenced components kept verbatim in Unmodeled so the caller
// can keep any discriminators written within them before finishing the registry.
//
// It exists so the lowering can return what it read instead of writing into the
// document as it goes. The caller owns the document and does the assigning,
// which is what lets every lowering in this package be checked against a
// literal context and nothing else.
type Meta struct {
	Contact                   *ir.Contact
	License                   *ir.License
	Unmodeled                 ir.Unmodeled
	RetainedComponentPointers []jsontext.Pointer
	Name                      string
	Version                   string
	TermsOfService            string
	Docs                      ir.Docs
}

// Lower lowers the document-level metadata that is not part of the type or
// service graph: info, and what the document writes that lowers to no node of
// its own, kept verbatim (docs/ir/unmodeled.md).
//
// It must run after every lowering that follows a reference, as which
// components it keeps depends on what they reached (servicectx.Context.Reached). The
// promotions run after it, reading the root's kept keys, and follow none.
func Lower(serviceContext servicectx.Context) (Meta, []ir.Diagnostic) {
	meta := lowerInfo(serviceContext)

	ext, diags := documentExtensions(serviceContext)
	meta.Unmodeled = ext

	retained, pointers, retainDiags := retainUnreferencedComponents(serviceContext)
	meta.Unmodeled = unmodeled.MergeUnmodeled(meta.Unmodeled, retained)
	meta.RetainedComponentPointers = pointers
	diags = append(diags, retainDiags...)

	diags = append(diags, keepJSONSchemaDialect(serviceContext, &meta.Unmodeled)...)
	return meta, append(diags, documentUnknownKeys(serviceContext, &meta.Unmodeled)...)
}

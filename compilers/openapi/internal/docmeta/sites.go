// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package docmeta

import (
	"encoding/json/jsontext"

	"github.com/speakeasy-api/openapi/extensions"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// documentExtensions collects the x-* of every site. ir.Document is the nearest
// node with an Unmodeled map for all of them, so each object's entries are keyed
// under the source path it was written at — see annotation.ExtensionsUnder for
// why one unscoped key for all of them would not do.
func documentExtensions(serviceContext servicectx.Context) (ir.Unmodeled, []ir.Diagnostic) {
	all := sites(serviceContext)
	ext := make([]annotation.ExtensionSite, 0, len(all))
	for _, site := range all {
		ext = append(ext, annotation.ExtensionSite{Scope: site.scope, Owner: site.owner, Ext: site.model.GetExtensions()})
	}
	return annotation.ExtensionsAt(serviceContext.Place(), ext...)
}

// documentUnknownKeys collects the keys the OpenAPI model names no field for
// from every site.
//
// ir.Document is the nearest node with an Unmodeled map for all of them, so each
// object's keys are scoped by the source path they were written at. One unscoped
// "openapi:status" would be a single key for every object, and the entry that
// survived would be whichever site ran last.
func documentUnknownKeys(serviceContext servicectx.Context, target *ir.Unmodeled) []ir.Diagnostic {
	all := sites(serviceContext)
	diags := make([]ir.Diagnostic, 0, len(all))
	for _, site := range all {
		diags = append(diags, unmodeled.UnknownKeysUnder(target, site.model, serviceContext.Place(), site.owner, site.scope, site.taken...)...)
	}
	return diags
}

// metadataObjectSite is one object around the document metadata that lowers to
// no node of its own, so its x-* and its undeclared keys ride on ir.Document,
// keyed under scope: the path from the root down to the object, empty for the
// root itself, which ir.Document names.
type metadataObjectSite struct {
	scope string
	owner jsontext.Pointer
	model extensible
	// taken lists the keys a reader of the compiler's own reads on the object,
	// which the parser's model names no member for.
	taken []string
}

// extensible is a parsed object that carries x-* extensions.
type extensible interface {
	GetExtensions() *extensions.Extensions
}

// sites returns every metadata site: the root, info with its contact and
// license, the root externalDocs, and the components object. Tags keep their
// own keys on ir.TagDef rather than on the document.
//
// The components object is a site, unlike the maps beneath it: `paths`,
// `responses` and a callback each embed a sequenced map, so every key they hold
// is an entry of it (docs/parser-library.md#embedded-map-keys), while the
// Components Object is a fixed-field struct and a key it does not define is as
// undeclared as one on any other site.
func sites(serviceContext servicectx.Context) []metadataObjectSite {
	info := serviceContext.Doc.GetInfo()
	infoPtr := jsonpointer.Append("", "info")
	out := []metadataObjectSite{
		{scope: "", owner: "", model: serviceContext.Doc},
		{scope: "info", owner: infoPtr, model: info},
		{scope: "info/contact", owner: jsonpointer.Append(infoPtr, "contact"), model: info.GetContact()},
		{scope: "info/license", owner: jsonpointer.Append(infoPtr, "license"), model: info.GetLicense()},
		{scope: "externalDocs", owner: jsonpointer.Append("", "externalDocs"), model: serviceContext.Doc.GetExternalDocs()},
		// The load phase reads OpenAPI 3.2's mediaTypes at every version, and
		// retainUnreferencedComponents keeps each entry no reference reached.
		{scope: "components", owner: jsonpointer.Append("", "components"), model: serviceContext.Doc.GetComponents(),
			taken: []string{"mediaTypes"}},
	}
	return out
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package servers

import (
	"encoding/json/jsontext"
	"maps"
	"strconv"

	soa "github.com/speakeasy-api/openapi/openapi"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// unnamedServerHint names a server whose URL template holds no word to derive a
// hint from — "/" in practice, the server OpenAPI supplies for a document
// declaring none. The word says what the entity is; the shared mint for a name
// the source left out would report an omission that never happened, since below
// 3.2 a document has no way to name a server at all.
const unnamedServerHint = "server"

// defaultServerURL is the URL of the server OpenAPI supplies when the
// document's servers field is absent or empty.
const defaultServerURL = "/"

// Registry is every server lowered so far, keyed by ID, for one compile. A
// declaration is lowered once: a path item two paths mount registers its
// servers at the first mount and names the same IDs at the second, reporting
// nothing twice. The zero value is not usable; NewRegistry builds one.
type Registry struct {
	byID map[ir.ServerID]ir.Server
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	return &Registry{byID: map[ir.ServerID]ir.Server{}}
}

// CloneRegistry returns a Registry holding a copy of held, the servers an earlier
// Registry returned, so a lowering after it registers beside them and never
// into the caller's map.
func CloneRegistry(held map[ir.ServerID]ir.Server) *Registry {
	byID := make(map[ir.ServerID]ir.Server, len(held))
	maps.Copy(byID, held)
	return &Registry{byID: byID}
}

// LowerRootServers registers the document's own servers and returns their IDs in source
// order: the servers its service is sent to. A document whose servers field is
// absent or empty is served at "/", which OpenAPI supplies in its place and
// which is minted at ids.DefaultServer with no pointer, since nothing in the
// source writes it (GitHub #672).
func (r *Registry) LowerRootServers(serviceContext servicectx.Context) ([]ir.ServerID, []ir.Diagnostic) {
	// The field, not GetServers, which puts in a "/" server in place of an
	// empty list: the default below is minted as no declaration.
	if declared := serviceContext.Doc.Servers; len(declared) > 0 {
		return r.LowerServers(serviceContext, declared, "")
	}
	id := ids.DefaultServer()
	r.byID[id] = ir.Server{
		ID:          id,
		Name:        serverName(&soa.Server{URL: defaultServerURL}),
		URLTemplate: defaultServerURL,
		Provenance:  serviceContext.Place().At(""),
	}
	return []ir.ServerID{id}, nil
}

// LowerServers registers the servers list the object at owner declares and returns
// their IDs in source order, or nil when it lowers none. serviceContext is the
// context of the document that declares the list, so each server's ID and
// provenance name its own position there, whichever mount reached it.
//
// A nil entry, which no valid document writes, lowers nothing and keeps the
// index it occupies, so the next entry's ID is still its own position. An empty
// list declares nothing, as an absent one does, and so overrides nothing above
// it (docs/compilers/openapi.md#path-item-servers).
func (r *Registry) LowerServers(serviceContext servicectx.Context, list []*soa.Server, owner jsontext.Pointer) ([]ir.ServerID, []ir.Diagnostic) {
	if len(list) == 0 {
		return nil, nil
	}
	out := make([]ir.ServerID, 0, len(list))
	var diags []ir.Diagnostic
	for i, s := range list {
		if s == nil {
			continue
		}
		id, serverDiags := r.LowerServer(serviceContext, s, jsonpointer.Append(owner, "servers", strconv.Itoa(i)))
		out = append(out, id)
		diags = append(diags, serverDiags...)
	}
	if len(out) == 0 {
		return nil, diags
	}
	return out, diags
}

// LowerServer registers the server s declared at at and returns its ID, lowering it the
// first time any mount reaches it. serviceContext is the context of the
// document declaring it, as for LowerServers. A Link Object's server is one no list
// holds.
func (r *Registry) LowerServer(serviceContext servicectx.Context, s *soa.Server, at jsontext.Pointer) (ir.ServerID, []ir.Diagnostic) {
	id := serviceContext.IDs().Server(at)
	if _, held := r.byID[id]; held {
		return id, nil
	}
	one, diags := lowerServer(serviceContext, s, id, at)
	r.byID[id] = one
	return id, diags
}

// Servers returns a copy of the registry, or nil when nothing was registered,
// so a Document declaring no server leaves the field unset.
func (r *Registry) Servers() map[ir.ServerID]ir.Server {
	if len(r.byID) == 0 {
		return nil
	}
	return maps.Clone(r.byID)
}

// lowerServer lowers one server declared at sptr as id, keeping its x-* and
// undeclared keys on the ir.Server itself.
func lowerServer(serviceContext servicectx.Context, s *soa.Server, id ir.ServerID, sptr jsontext.Pointer) (ir.Server, []ir.Diagnostic) {
	vars, diags := serverVariables(serviceContext, s, sptr)
	ext, extDiags := annotation.ExtensionsFrom(s.GetExtensions(), serviceContext.Place(), sptr)
	diags = append(diags, extDiags...)
	out := ir.Server{
		ID:          id,
		Name:        serverName(s),
		URLTemplate: s.GetURL(),
		Docs:        ir.Docs{Description: s.GetDescription()},
		Variables:   vars,
		Unmodeled:   ext,
		Provenance:  serviceContext.Place().At(sptr),
	}
	diags = append(diags, unmodeled.UnknownKeysIn(&out.Unmodeled, s, serviceContext.Place(), sptr)...)
	if s.GetName() != "" {
		return out, diags
	}
	// Only a name the document declares nowhere else is a key's to give.
	name, promoted := promotion.ServerName(serviceContext.Promoter(), out.Unmodeled, &out.Provenance)
	if name != "" {
		out.Name = ir.NamingFor(name)
	}
	return out, append(diags, promoted...)
}

// serverName builds a server's neutral naming: the declared name (only OpenAPI
// 3.2 has one), else a hint derived from the URL template, as operation's
// operationName does for an operation with no operationId (GitHub #258). It
// names by the URL, not the position in servers[], which shifts when the list
// is reordered, and by the whole template, not a part: choosing a part is a
// policy and drops what the rest distinguishes, since one host serving /v1 and
// /v2 is two servers.
//
// Distinct servers can collide (".../v1" and ".../v-1" reduce to one word
// sequence), as two enum members can; an emitter uniquifies.
func serverName(s *soa.Server) ir.Naming {
	if name := s.GetName(); name != "" {
		return ir.NamingFor(name)
	}
	if words := ir.CanonicalWords(s.GetURL()); words != "" {
		return compilerkit.NamingHint(words)
	}
	return compilerkit.NamingHint(unnamedServerHint)
}

// serverVariables lowers a server's URL template variables in source order, or
// nil when it declares none.
func serverVariables(serviceContext servicectx.Context, s *soa.Server, sptr jsontext.Pointer) ([]ir.ServerVariable, []ir.Diagnostic) {
	vars := s.GetVariables()
	if vars == nil || vars.Len() == 0 {
		return nil, nil
	}
	out := make([]ir.ServerVariable, 0, vars.Len())
	var diags []ir.Diagnostic
	for name, v := range vars.All() {
		if v == nil {
			continue
		}
		vptr := jsonpointer.Append(sptr, "variables", name)
		// ServerVariable exposes no GetExtensions at this library version, so the
		// field is read directly — as annotation.XMLHints already reads its own.
		ext, extDiags := annotation.ExtensionsFrom(v.Extensions, serviceContext.Place(), vptr)
		diags = append(diags, extDiags...)
		one := ir.ServerVariable{
			Name:      name,
			Default:   variableDefault(v),
			Enum:      v.GetEnum(),
			Docs:      ir.Docs{Description: v.GetDescription()},
			Unmodeled: ext,
		}
		diags = append(diags, unmodeled.UnknownKeysIn(&one.Unmodeled, v, serviceContext.Place(), vptr)...)
		out = append(out, one)
	}
	return out, diags
}

// variableDefault is the default v writes, nil where it writes none. OpenAPI
// requires the key, so the empty string it may hold substitutes nothing; the
// model's field reads an absent key as that string too, and the core's Present
// tells the two apart.
func variableDefault(v *soa.ServerVariable) *string {
	if !v.GetCore().Default.Present {
		return nil
	}
	return new(v.GetDefault())
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package auth

import (
	"encoding/json/jsontext"
	"strconv"

	soa "github.com/speakeasy-api/openapi/openapi"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// Requirements lowers an OR-of-ANDs security list (docs/ir/auth.md) declared
// under base: "" at the root, else an operation's own declaration, never its
// mount. A nil list stays nil, apart from an empty one, which stays []. A
// non-nil list yields one AuthRequirement per option, diagnosed at
// base+/security/<index>; an empty option {} means "no auth is one acceptable
// choice".
//
// A security written as no list arrives nil, beside the loader's report, and so
// does one under a local tag, with none (#1368). A list of entries naming no
// option (isValidRequirementObject) yields none, beside the loader's report, and collapses
// to nil, since [] would read as public.
func (r *Registry) Requirements(serviceContext servicectx.Context, reqs []*soa.SecurityRequirement, base jsontext.Pointer) ([]ir.AuthRequirement, []ir.Diagnostic) {
	if reqs == nil {
		return nil, nil
	}
	out := make([]ir.AuthRequirement, 0, len(reqs))
	var diags []ir.Diagnostic
	for i, req := range reqs {
		if !isValidRequirementObject(req) {
			continue
		}
		pointer := jsonpointer.Append(base, "security", strconv.Itoa(i))
		option, optionDiags := r.requirement(serviceContext, req, pointer)
		diags = append(diags, optionDiags...)
		out = append(out, option)
	}
	if len(reqs) > 0 && len(out) == 0 {
		return nil, diags
	}
	return out, diags
}

// requirement lowers one option declared at pointer. A requirement is a
// conjunction, so a member naming no mechanism stays, diagnosed: dropping it would
// demand less than the source does, and dropping the option would leave no
// requirement or one way fewer.
//
// Names and scopes come from the core: the model holds only a member whose
// scopes it could read (docs/parser-library.md#requirement-scopes), and one it
// left out still demands its scheme.
//
// A key names a securitySchemes entry of the source, matched exactly, so a typo
// is reported and never guessed at, unless the table reads it as a reference
// (scheme).
func (r *Registry) requirement(serviceContext servicectx.Context, req *soa.SecurityRequirement, pointer jsontext.Pointer,
) (ir.AuthRequirement, []ir.Diagnostic) {
	var uses []ir.SchemeUse
	var diags []ir.Diagnostic
	for key, member := range req.GetCore().All() {
		id, schemeDiags := r.scheme(serviceContext, key, pointer)
		diags = append(diags, schemeDiags...)
		written, _ := yamltree.Strings(member.ValueNode)
		scopes, scopeDiags := requiredScopes(serviceContext, written, key, pointer)
		diags = append(diags, scopeDiags...)
		uses = append(uses, ir.SchemeUse{Scheme: id, Scopes: scopes})
	}
	return ir.AuthRequirement{Schemes: uses}, diags
}

// scheme returns the ID of the scheme key names in a requirement serviceContext
// lowers at pointer, and what reading it reported. Where the document's minor
// reads a key as a URI and it names no entry of the source, the table reads it
// as a reference, against the document writing it (reftable.Config.KeysByURI);
// any other key is the name of an entry of the source.
func (r *Registry) scheme(serviceContext servicectx.Context, key string, pointer jsontext.Pointer) (ir.AuthID, []ir.Diagnostic) {
	if referenceTargetTable := serviceContext.Bindings().Table(); referenceTargetTable != nil {
		if ref, isRef := referenceTargetTable.ObjectRef(serviceContext.DocPointer(jsonpointer.Append(pointer, key)), reftable.RefSecurityScheme); isRef {
			return r.referenced(serviceContext, key, ref, pointer)
		}
	}
	return r.named(serviceContext, key, key, pointer, nil)
}

// named returns the ID of the entry of the source called name, which the key
// a requirement writes at pointer names, and reports a name reaching no
// mechanism. ref is the reference the key is read as where its chain does not
// resolve, which grades and words the report, else nil.
// "Unresolved", not "undeclared": the name may be declared as a $ref resolving
// to nothing, or as an entry naming no mechanism (#294).
func (r *Registry) named(serviceContext servicectx.Context, key, name string, pointer jsontext.Pointer, ref *reftable.ObjectRef,
) (ir.AuthID, []ir.Diagnostic) {
	id := ids.DeclaredAuth(name)
	if _, declared := r.byID[id]; declared {
		return id, nil
	}
	id, near := r.unresolved(ids.UnresolvedAuthByName(name), name)
	return id, []ir.Diagnostic{unresolvedDiag(serviceContext, pointer, key, near, ref)}
}

// referenced returns the ID of the scheme ref, the reference the key a
// requirement writes at pointer is read as, lands on: an entry of the source as
// that entry's, and any other Security Scheme Object lowered once where it is
// declared (lowerSchemeOutsideComponents). One landing on none is minted from the key and the
// document writing it, so one key in two documents is two schemes.
func (r *Registry) referenced(serviceContext servicectx.Context, key string, ref reftable.ObjectRef, pointer jsontext.Pointer,
) (ir.AuthID, []ir.Diagnostic) {
	if ref.Chain.Status != reftable.Resolved {
		if name, ok := sourceEntry(serviceContext, key); ok {
			return r.named(serviceContext, key, name, pointer, &ref)
		}
		id, near := r.unresolved(serviceContext.IDs().UnresolvedAuthAt(key), key)
		return id, []ir.Diagnostic{unresolvedDiag(serviceContext, pointer, key, near, &ref)}
	}
	end := ref.Chain.End
	if kind, name, ok := ids.ComponentEntry(end.Pointer); ok && end.Doc == reftable.Source && kind == "securitySchemes" {
		return r.named(serviceContext, key, name, pointer, nil)
	}
	return r.lowerSchemeOutsideComponents(serviceContext, end)
}

// sourceEntry returns the name of the entry of the source's securitySchemes key
// names, read as a reference against the document serviceContext reads,
// declared or not, so a URI and the name it spells are one scheme.
func sourceEntry(serviceContext servicectx.Context, key string) (string, bool) {
	pointer, ok := serviceContext.RefScope().InternalPointer(key)
	if !ok {
		return "", false
	}
	kind, name, ok := ids.ComponentEntry(pointer)
	return name, ok && kind == "securitySchemes"
}

// refFailureReason says why ref, a requirement key's reference whose chain does not
// resolve, names no Security Scheme Object.
func refFailureReason(ref reftable.ObjectRef) string {
	if ref.Hop.Status != reftable.Resolved {
		return ref.Hop.FailureReason()
	}
	return "the chain of references it starts ends on no Security Scheme Object"
}

// lowerSchemeOutsideComponents returns the ID of the Security Scheme Object at end, a position the
// bindings hold one at outside the source's securitySchemes, lowering it in its
// own document the first time a requirement reaches it, so which reaches it
// first decides nothing. One naming no mechanism, or that nothing could be
// built for, is minted in the space ir reserves for that kind, at its position
// in its document, as a key naming nothing is
// (ids.DocNamespace.UnresolvedAuthAt).
func (r *Registry) lowerSchemeOutsideComponents(serviceContext servicectx.Context, end reftable.DocumentPointer) (ir.AuthID, []ir.Diagnostic) {
	dc, read := servicectx.InDocument(serviceContext, end.Doc)
	id := dc.IDs().AuthAt(end.Pointer)
	if _, lowered := r.byID[id]; lowered {
		return id, nil
	}
	rs, _ := serviceContext.Bindings().ObjectAt(end, reftable.RefSecurityScheme).(*soa.ReferencedSecurityScheme)
	ss := refmodel.ResolveObject[soa.SecurityScheme](serviceContext.Bindings(), rs)
	missing, name := dc.IDs().UnresolvedAuthAt(string(end.Pointer)), landingName(dc, end)
	if !read || ss == nil {
		// The load phase reports a landing it could build nothing at.
		minted, _ := r.unresolved(missing, name)
		return minted, nil
	}
	scheme, diags := lowerSecurityScheme(dc, dc, name, ss, end.Pointer, end.Pointer)
	if scheme.Kind == ir.AuthKindUnresolved {
		// lowerSecurityScheme reported what the object lacks, at the object.
		minted, _ := r.unresolved(missing, name)
		return minted, diags
	}
	scheme.ID = id
	r.byID[id] = scheme
	return id, diags
}

// landingName returns the name of the Security Scheme Object at end: the key it
// is declared under, and at a document's root, which no key names, the
// document's name, as a schema there is named (schemactx.NameOfDocument).
func landingName(serviceContext servicectx.Context, end reftable.DocumentPointer) string {
	if end.Pointer == "" {
		return schemactx.NameOfDocument(serviceContext.Context, end.Doc)
	}
	return end.Pointer.LastToken()
}

// unresolvedDiag reports, at pointer, the requirement key key naming no scheme
// with a mechanism, and the declared scheme near names, if any. ref is the
// reference the key is read as where its chain does not resolve, else nil.
func unresolvedDiag(serviceContext servicectx.Context, pointer jsontext.Pointer, key, near string, ref *reftable.ObjectRef) ir.Diagnostic {
	severity, why := ir.SeverityWarning, ""
	if ref != nil {
		severity, why = referenceSeverity(key, ref.Hop), refFailureReason(*ref)
	}
	return serviceContext.DiagAt(severity, diag.UnresolvedSecurityScheme, pointer,
		"security requirement references unresolved scheme %q: the requirement is kept, and the scheme has no mechanism%s",
		key, unresolvedClauses(near, why))
}

// referenceSeverity returns the severity of a requirement key that is read as a
// reference, whose hop is hop, and reaches no mechanism: an error where the hop
// names nothing, as for a $ref. It is a warning where the hop lands, as what it
// lands on draws an error of its own, and where no document was read for a key a
// component could be named by, as for a name no entry declares.
func referenceSeverity(key string, hop reftable.Hop) ir.Severity {
	unread := hop.Reason == reftable.ExternalOff || hop.Reason == reftable.Unreadable
	if hop.Status == reftable.Resolved || unread && specrules.ValidFormat(specrules.ComponentName, key) {
		return ir.SeverityWarning
	}
	return ir.SeverityError
}

// requiredScopes returns the scopes written, the list an option at pointer
// writes under key, each kept once, at its first occurrence, beside a warning at
// each repeat: the scopes a scheme is required to hold are a set. Scopes compare
// as the text written, and one scheme's list folds apart from another's.
func requiredScopes(serviceContext servicectx.Context, written []string, key string, pointer jsontext.Pointer) ([]string, []ir.Diagnostic) {
	scopes, repeats := servicectx.DeduplicateStrings(written)
	diags := make([]ir.Diagnostic, 0, len(repeats))
	for _, repeat := range repeats {
		diags = append(diags, serviceContext.DiagAt(ir.SeverityWarning, diag.RepeatedEntry, jsonpointer.Append(pointer, key, strconv.Itoa(repeat.At)),
			"scope %q of scheme %q repeats the entry at index %d; it is kept once", written[repeat.At], key, repeat.First))
	}
	return scopes, diags
}

// isValidRequirementObject reports whether req lowers to an option: an object naming a
// scheme, or {} as the document wrote it, meaning "no auth is one acceptable
// choice".
//
// Null, a scalar and a sequence unmarshal to a requirement with no members, like
// {} (issue #284); the marshaller records a root node only for a mapping, tested
// through compiled documents. A memberless mapping wrote {} only where every
// `<<` it merges through names a mapping: one naming none merges nothing
// (docs/parser-library.md#merge-keys), and reading the entry as {} would grant
// access the document never wrote. Only a hand-built requirement is nil or has a
// root that is no mapping.
func isValidRequirementObject(req *soa.SecurityRequirement) bool {
	if req == nil {
		return false
	}
	root := req.GetRootNode()
	if root == nil || yamltree.NotMapping(root) {
		return false
	}
	return req.GetCore().Len() > 0 || !yamltree.MergesNothing(root)
}

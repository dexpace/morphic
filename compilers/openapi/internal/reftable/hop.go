// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/fragment"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// resolver resolves a single reference hop (URI naming, document opening,
// pointer/anchor/$defs landing, and stepping through Reference Objects) within
// one binding pass.
type resolver struct {
	docs      *documentSet
	work      *workBudget
	defs      definitions
	resources resources
	find      *finder
	ids       *identifiers
	reads     *reads
	wait      *deferredWaits
	hops      map[DocumentPointer]Hop
	objs      *objects
	dyn       *dynamicRefs
}

// resolve is where ref, written at site, reached along path, lands: in the
// resource its document part names against the resource site is in
// (resources.holding), at the position its fragment names there. schema says
// whether site is read as a schema whatever the grammar reads it as, as a
// $ref's is and a discriminator's mapping value's is not: its own $id then
// counts, and a "#/$defs/..." pointer nothing answers says whether its own
// definitions hold the name.
func (r *resolver) resolve(site DocumentPointer, path []*yaml.Node, ref string, schema bool) Hop {
	hop := Hop{Ref: ref, Status: Unresolved}
	uri, frag, _ := strings.Cut(ref, "#")
	if strings.Contains(frag, "#") {
		hop.Reason = BadPointer
		return hop
	}
	in, known := r.resources.holding(site, path, schema, r.ids.readsDialects(site.Doc))
	if !known {
		hop.Reason = MergeBound
		return hop
	}
	to, reason, detail := r.named(in, uri)
	if reason != NoReason {
		hop.Reason, hop.Detail = reason, detail
		return hop
	}
	target, reason := r.land(site, path, to, ref, schema, &hop)
	if reason != NoReason {
		hop.Reason = reason
		return hop
	}
	// A schema no model holds is raw YAML, which the table builds as a
	// landing (finder.landed), and which answers only where shaped as one.
	if !answers(target.role(), target.node) {
		hop.Reason = NotSchema
		return hop
	}
	hop.Status, hop.Target, hop.Role = Resolved, target.at, target.role()
	return hop
}

// named is the resource the document part uri of a reference read in the
// resource in names: in itself for none, else the one the URI it names against
// in's identifies: a resource an $id names, in whichever document, the source,
// or the document there, opened. A relative URI read against an $id that no
// schema declares names the document at the URI the $id makes of it (readAt);
// an absolute one names what it names wherever it is written. A location the
// document in is read from may not reach (Reachable) is refused unread.
func (r *resolver) named(in schemaResource, uri string) (schemaResource, Reason, string) {
	if uri = strings.TrimSpace(uri); uri == "" {
		return in, NoReason, ""
	}
	key, ok := r.resources.resolveURI(uri, in.uri)
	if !ok {
		return schemaResource{}, Unreadable, "it names no document a reference can"
	}
	if r.resources.names(Source, key) {
		switch {
		case reachable(r.docs, in, r.docs.cfg.Self):
			return r.resources.document(Source), NoReason, ""
		case key != r.docs.at(Source).self:
			return schemaResource{}, Unreadable, OffNetwork
		}
		// Named by its $self alone, the source answers no document that could
		// not read it: the URI is a location to this one (admitted).
	}
	// A miss the merge bound may explain is read as a location all the same:
	// the table says it is truncated.
	foundRoot, found, why, waitOn := r.ids.lookupURI(key, func(decl DocID) bool {
		return admitted(r.docs, decl, in.root.Doc, key) && r.reads.admits(r.docs, decl, in.root.Doc)
	}, !r.wait.unwaited)
	switch {
	case found:
		r.ids.keep(key)
		r.docs.reach(foundRoot.Doc)
		return schemaResource{root: foundRoot, uri: key, namedByDollarID: true}, NoReason, ""
	case why == DuplicateID:
		r.ids.keep(key)
		return schemaResource{}, why, key
	case len(waitOn) > 0:
		// A document read and not yet reached declares it: the hop waits for
		// that document as a held one waits for its read (goOn).
		r.wait.declaring = append(r.wait.declaring, waitOn...)
		return schemaResource{}, PendingExternalDocumentRead, ""
	}
	located, reason, detail := r.locatedAt(in, uri, key)
	if reason != PendingExternalDocumentRead {
		r.ids.keep(key)
	}
	return located, reason, detail
}

// locatedAt is the resource of the document uri, written in the resource in,
// names as a location, key being the URI it resolves to: read against an
// $id's or a $self's base where only those name it (readAt), else where it
// is written (opened).
func (r *resolver) locatedAt(in schemaResource, uri, key string) (schemaResource, Reason, string) {
	if (in.namedByDollarID || in.based) && !fragment.Absolute(uri) {
		return r.readAt(in, uri, key)
	}
	return r.opened(in, uri, key)
}

// opened is the resource of the document uri, written in the resource in,
// names, placed by Config.Locate, or why not: key, the URI it resolves to, is
// no location in's document may reach, or Config.Refuse refuses that spelling,
// each judged before Config.Locate asks anything of a reader, it names no
// document, or the read fails (read). An identifier is never refused, since no
// document is read for one.
func (r *resolver) opened(in schemaResource, uri, key string) (schemaResource, Reason, string) {
	if !reachable(r.docs, in, key) {
		return schemaResource{}, Unreadable, OffNetwork
	}
	if why := r.docs.refusal(uri); why != "" {
		return schemaResource{}, Unreadable, why
	}
	name, ok := r.docs.opening(uri, in.uri)
	if !ok {
		return schemaResource{}, Unreadable, "it names no document a reference can"
	}
	// Where the URL is read from, a location the caller mapped it to among
	// them, is judged too: a mapping never lands a fetched document on a file.
	if !reachable(r.docs, in, name) {
		return schemaResource{}, Unreadable, OffNetwork
	}
	return r.read(name, in)
}

// readAt is the resource of the document a relative URI uri names, written in
// the resource in, whose base an $id or a $self gives: key, the URI that base
// makes of it by RFC 3986, normalized (NormalURI). Config.Refuse judges uri as
// written where only relative paths moved the base, and key once an absolute
// one detached it, so a base cannot make a refused read pass as relative. A
// key that is a URL is located as one and opened where a caller's mapping puts
// it (opening), and where it lands is judged too.
func (r *resolver) readAt(in schemaResource, uri, key string) (schemaResource, Reason, string) {
	spelled := uri
	if in.detached {
		spelled = key
	}
	if !reachable(r.docs, in, key) {
		return schemaResource{}, Unreadable, OffNetwork
	}
	if why := r.docs.refusal(spelled); why != "" {
		return schemaResource{}, Unreadable, why
	}
	name := key
	if parsed, err := url.Parse(key); err == nil && len(parsed.Scheme) > 1 {
		if located, ok := r.docs.opening(key, key); ok {
			name = located
		}
	}
	if !reachable(r.docs, in, name) {
		return schemaResource{}, Unreadable, OffNetwork
	}
	return r.read(name, in)
}

// OffNetwork is why a reference written in a document read over the network
// is not read, where it names a document by no http or https URL (Reachable).
const OffNetwork = "a reference in a document read over http or https reads only http and https URLs"

// reachable reports whether a reference written in the resource in, of one of
// docs's documents, may read the document named name: judged by the
// location in's document was read from, never by a URI an $id gives in, so that
// no $id moves a reference in a document read over the network onto a file.
func reachable(docs *documentSet, in schemaResource, name string) bool {
	return Reachable(docs.name(in.root.Doc), name)
}

// Reachable reports whether a reference written in the document read from
// from may read the document at target. One read over http or https reads
// only another so read, as its author owns no file of the reader's: a path, a
// file URI, a drive's path or a URL of any other scheme is read nowhere. Any
// other document may read any. It is the one judgement every route reading a
// reference makes, before the document is read.
func Reachable(from, target string) bool {
	return !OverNetwork(from) || OverNetwork(target)
}

// OverNetwork reports whether location names a document read over the
// network: an http or https URL, its scheme in any case. A file URI, a path
// and a URL of any other scheme are not.
func OverNetwork(location string) bool {
	parsed, err := url.Parse(location)
	return err == nil && (strings.EqualFold(parsed.Scheme, "http") || strings.EqualFold(parsed.Scheme, "https"))
}

// read is the resource of the document named name, read through Config.Open as
// a reference written in the resource in reads it, which the hop then reaches,
// or why the read failed. The first read of a document waits until the pass's
// walks are done (PendingExternalDocumentRead), since a document read meanwhile
// may declare its name, and an identifier is not a location to read (goOn).
func (r *resolver) read(name string, in schemaResource) (schemaResource, Reason, string) {
	from := r.docs.name(in.root.Doc)
	if r.reads.unread(r.docs, name, from) {
		r.reads.hold(name, in.root.Doc)
		return schemaResource{}, PendingExternalDocumentRead, ""
	}
	id, err := r.reads.open(r.docs, name, from)
	var unparsable *UnparsableError
	switch {
	case errors.Is(err, errNotRead):
		return schemaResource{}, ExternalOff, ""
	case errors.As(err, &unparsable):
		return schemaResource{}, Unparsable, unparsable.Err.Error()
	case errors.Is(err, ErrEmptyDocument):
		return schemaResource{}, Empty, ""
	case err != nil:
		return schemaResource{}, Unreadable, err.Error()
	}
	r.docs.reach(id)
	return r.resources.document(id), NoReason, ""
}

// land reads where the fragment of ref, written at site and reached along
// path, names in the resource to: a JSON pointer from its root, a
// "#/$defs/..." one in a document's own resource by the $defs rule
// (definition), or the schema a plain name names (anchored). It notes in hop
// the URI of a resource it names nothing in.
func (r *resolver) land(site DocumentPointer, path []*yaml.Node, to schemaResource, ref string, schema bool, hop *Hop,
) (pointerReading, Reason) {
	pointer := fragment.Pointer(ref)
	switch {
	case pointer != "" && !strings.HasPrefix(string(pointer), "/"):
		return r.anchored(to, string(pointer))
	case !pointer.IsValid() || !utf8.ValidString(string(pointer)):
		return pointerReading{}, BadPointer
	}
	if uri, _, _ := strings.Cut(ref, "#"); strings.TrimSpace(uri) == "" && !to.namedByDollarID && isDefs(pointer) {
		target, reason := r.readPointer(site.Doc, pointer)
		return r.defs.definition(site, path, pointer, schema, target, reason)
	}
	target, reason := r.readPointer(to.root.Doc, to.root.Pointer+pointer)
	if reason == NoTarget && to.namedByDollarID {
		reason, hop.Detail = NoResourceTarget, to.uri
	}
	return target, reason
}

// anchored reads the schema the resource to declares the plain name name in, as
// its $anchor, its $dynamicAnchor or an identifier naming that fragment alone,
// whichever document holds it: any fragment no JSON pointer spells is a plain
// name, as every JSON Schema dialect reads one (2020-12 §5). A name no grammar
// admits, which only draft 4's `id` can declare, is BadPointer where no schema
// declares it and none past a merge bound may: no other dialect could, so it
// is likelier a pointer written wrong.
func (r *resolver) anchored(to schemaResource, name string) (pointerReading, Reason) {
	r.find.identify(to.root.Doc)
	at, why := r.ids.lookupAnchor(to.root, name)
	switch {
	case why == NoReason:
		return r.readPointer(to.root.Doc, at.Pointer)
	case why != NoAnchor || specrules.ValidFormat(specrules.AnchorName, name) || specrules.ValidFormat(specrules.PlainName, name):
		return pointerReading{}, why
	default:
		return pointerReading{}, BadPointer
	}
}

// hop is the hop of the $ref written at documentPointer, read once and
// remembered. Only a position writing a $ref is asked, a site or a hop's target
// that writes one, or a $dynamicRef that is the $ref it spells (holdsRef).
func (r *resolver) hop(documentPointer DocumentPointer) Hop {
	if cached, ok := r.hops[documentPointer]; ok {
		return cached
	}
	// Only a position its document holds writes a $ref, so the path reaches it.
	path, _ := r.docs.path(documentPointer)
	doc := r.docs.at(documentPointer.Doc)
	ref, written := doc.refOf(path[len(path)-1])
	if !written {
		ref, _ = dynamicRefValue(doc.view, path[len(path)-1])
		r.dyn.spelled[documentPointer] = true
	}
	hop := r.resolve(documentPointer, path, ref, true)
	if r.work.over() {
		hop = Hop{Ref: ref, Status: OverBudget}
	}
	r.hops[documentPointer] = hop
	if hop.Status == Resolved {
		r.find.landed(hop)
	}
	if hop.Reason == PendingExternalDocumentRead {
		r.wait.held = append(r.wait.held, documentPointer)
	}
	return hop
}

// DynamicFragment returns the anchor name a $dynamicRef written as ref
// addresses, or the reason it addresses none: its fragment, after any URI
// part, unless that is empty or holds a '/', as a JSON pointer does. A
// $dynamicRef the table reads as dynamic names a $dynamicAnchor by a plain
// name, so only one written past what the table read hits the refusal.
//
// The name is the fragment percent-decoded once (RFC 3986): `#my%2Danchor` and
// `#my-anchor` name one anchor. PathUnescape keeps `+` literal, as a fragment
// needs, and a fragment it cannot decode is refused, not matched raw.
func DynamicFragment(ref string) (name, why string, ok bool) {
	_, spelled, found := strings.Cut(ref, "#")
	if !found || spelled == "" || strings.Contains(spelled, "/") {
		return "", fmt.Sprintf("%q names no anchor by a plain-name fragment", ref), false
	}
	decoded, err := url.PathUnescape(spelled)
	if err != nil {
		return "", fmt.Sprintf("%q is not valid percent-encoded text: %s", ref, err.Error()), false
	}
	return decoded, "", true
}

// anchorNamed reports whether text is a name the anchor keyword can declare in a
// schema read as rule says: by the plain-name grammar for `$anchor` where the
// dialect gives it that grammar (DialectRule.PlainNames), as 2019-09 does; by
// 2020-12's for any other, as for `$dynamicAnchor`, which 2020-12 added, and
// for an `$anchor` in a draft defining none, read as 2020-12 reads it. An
// identifier's name is fragmentName's.
func anchorNamed(rule DialectRule, keyword, text string) bool {
	if keyword == "$anchor" && rule.PlainNames {
		return specrules.ValidFormat(specrules.PlainName, text)
	}
	return specrules.ValidFormat(specrules.AnchorName, text)
}

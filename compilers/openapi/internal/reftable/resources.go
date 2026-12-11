// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/fragment"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// schemaResource is a schema resource (JSON Schema 2020-12 §8.2.1): the
// content of a document, rooted at its root and named by its name, or a schema
// whose $id names another URI than the resource holding it, rooted there and
// named by that URI. A reference written in one resolves against its name.
type schemaResource struct {
	root DocumentPointer
	uri  string
	// namedByDollarID reports whether an $id names it, so that its name is an
	// identifier rather than a document's location.
	namedByDollarID bool
	// detached reports that an $id on the way to it from its document's own,
	// or the document's $self, names an absolute URI or path, so a read
	// against its base is judged by the URI it resolves to rather than by its
	// own relative spelling.
	detached bool
	// based reports that a document's $self names it, so a relative
	// reference written in it is read against that URI, as under an $id.
	based bool
}

// resources reads the schema resources of the documents a table reads: where
// each begins, the URI naming it, and the base a reference written in one is
// read against.
type resources struct {
	docs *documentSet
}

// document is the resource of document id's own content.
// A document whose $self names a URI is named and based by it
// (docs/compilers/openapi.md#self-uri).
func (r resources) document(id DocID) schemaResource {
	doc := r.docs.at(id)
	if doc.self == "" {
		return schemaResource{root: DocumentPointer{Doc: id}, uri: doc.name}
	}
	return schemaResource{root: DocumentPointer{Doc: id}, uri: doc.self, based: true, detached: doc.absolute}
}

// identifiers is every identifier the documents' schemas declare: each URI an
// $id names, and each plain name an $anchor or a $dynamicAnchor declares, read
// off the node, as the model has no field for the last
// (docs/parser-library.md#unmodeled-keywords), by the root of the resource it is
// in. Only schemas are read (loadedDocument.identityState).
//
// A plain name is asked only of a document already open, so it answers once
// that document is read. A URI names no document, so a pass reads one against
// what the documents the pass before it reached declare (reread).
type identifiers struct {
	// resources is every resource read, each document's own among them, which
	// a walk's frame names by index; own is the index of each document's.
	resources []schemaResource
	own       map[DocID]int32
	// declared is each URI an $id names, by the schemas declaring it, in every
	// document read, and uris those of them the documents counted declare,
	// which alone answer, or all of them once every is set (commit). byDoc is
	// the URIs each document declares (grow), and scanned how many documents
	// identifyAll has read.
	declared map[string][]DocumentPointer
	uris     map[string][]DocumentPointer
	counted  map[DocID]bool
	every    bool
	byDoc    map[DocID][]string
	scanned  DocID
	// asked is each URI a pass has asked for, whatever uris held, and readings
	// each set of documents counted a pass has begun with (reading).
	asked    map[string]bool
	readings map[string]bool
	anchors  map[resourceAnchorKey][]DocumentPointer
	// dynamic is every $dynamicAnchor by document and name, in any resource: a
	// reference expands only against the one declaration a document makes of
	// a name, so one in a resource of its own counts (docs/compilers/openapi.md#dynamic-ref).
	dynamic map[documentDynamicKey][]DocumentPointer
	// recursive is every `$recursiveAnchor` of true by document, where its
	// schema's dialect defines the keyword (DialectRule.Recursive).
	recursive map[DocID][]DocumentPointer
	// truncated holds each document with a schema merging through `<<` deeper
	// than the view expands, so an identifier past the bound may be missing.
	truncated map[DocID]bool
	read      map[DocID]bool
	// dialects is each schema resource root that writes a `$schema`, by where
	// it is: a schema no other holds (heldBySchema), or one whose identifier
	// roots a resource of its own (enterIn), and named each document holding
	// one.
	dialects map[DocumentPointer]DialectRoot
	named    map[DocID]bool
}

// resourceAnchorKey is a plain name and the root of the resource declaring it.
type resourceAnchorKey struct {
	root DocumentPointer
	name string
}

// documentDynamicKey is a $dynamicAnchor's name and the document declaring it.
type documentDynamicKey struct {
	name string
	doc  DocID
}

// newIdentifiers returns an index holding no identifier, whose first resource
// is source, the source document's own.
func newIdentifiers(source schemaResource) *identifiers {
	return &identifiers{resources: []schemaResource{source}, own: map[DocID]int32{Source: 0},
		declared: map[string][]DocumentPointer{}, uris: map[string][]DocumentPointer{}, counted: map[DocID]bool{Source: true},
		byDoc: map[DocID][]string{},
		asked: map[string]bool{}, readings: map[string]bool{}, anchors: map[resourceAnchorKey][]DocumentPointer{},
		dynamic: map[documentDynamicKey][]DocumentPointer{}, recursive: map[DocID][]DocumentPointer{}, truncated: map[DocID]bool{},
		read:     map[DocID]bool{},
		dialects: map[DocumentPointer]DialectRoot{}, named: map[DocID]bool{}}
}

// readsDialects reports whether a base in document id is read through the
// dialects its schemas name (resources.holding): where the document holds a
// dialect root, or is not read yet, as a chain followed into a document
// before any walk of it is, so it may hold any. One read holding none is read
// in its own dialect alone, which needs no `$schema` read on the way.
func (ix *identifiers) readsDialects(id DocID) bool {
	return ix.named[id] || !ix.read[id]
}

// document adds res, doc's own resource, and returns its index.
// Another document than the source declares the URI its $self names at its
// root, as an $id declares one; the source is named by its $self directly
// (names).
func (ix *identifiers) document(doc DocID, res schemaResource) int32 {
	i := int32(len(ix.resources))
	ix.resources = append(ix.resources, res)
	ix.own[doc] = i
	if res.based && doc != Source {
		ix.declared[res.uri] = append(ix.declared[res.uri], res.root)
		ix.byDoc[doc] = append(ix.byDoc[doc], res.uri)
	}
	return i
}

// declare notes what the schema node, read at at in the resource indexed in and
// with its parent in the dialect enclosing, declares, the dialect its `$schema`
// names among it where node roots a resource (enterIn), and returns the index
// of the resource its content is in, its own where it writes an identifier
// naming another URI, and the dialect that content is read in.
func (ix *identifiers) declare(resReader resources, in int32, at DocumentPointer, node *yaml.Node, enclosing string) (int32, string) {
	held := ix.resources[in]
	entry := resReader.enterIn(held, at, node, enclosing, func() bool { return heldAt(resReader.docs, at) })
	res := entry.res
	ix.truncated[at.Doc] = ix.truncated[at.Doc] || !entry.known
	switch {
	case entry.rooted:
		res.root = at
		ix.declared[res.uri] = append(ix.declared[res.uri], at)
		ix.byDoc[at.Doc] = append(ix.byDoc[at.Doc], res.uri)
		ix.resources = append(ix.resources, res)
		in = int32(len(ix.resources) - 1)
	case res != held:
		in = ix.own[at.Doc]
	}
	view := resReader.docs.at(at.Doc).view
	if entry.names {
		ix.dialects[at] = DialectRoot{At: at, URI: entry.dialect, Node: nodeview.Deref(node)}
		ix.named[at.Doc] = true
	}
	rule := resReader.docs.dialectRule(at.Doc, entry.dialect)
	for _, keyword := range []string{"$anchor", "$dynamicAnchor", rule.Keyword} {
		name, ok := scalarOf(view.ChildByToken(nodeview.Deref(node), keyword))
		switch {
		case keyword == rule.Keyword:
			name, ok = fragmentName(rule, name, ok && rule.Fragments && !resReader.ignoresIdentifier(at.Doc, node, rule))
		case ok:
			ok = anchorNamed(rule, keyword, name)
		}
		if !ok {
			continue
		}
		anchor := resourceAnchorKey{root: res.root, name: name}
		ix.anchors[anchor] = append(ix.anchors[anchor], at)
		if keyword == "$dynamicAnchor" {
			dynKey := documentDynamicKey{doc: at.Doc, name: name}
			ix.dynamic[dynKey] = append(ix.dynamic[dynKey], at)
		}
	}
	if rule.Recursive && recursiveAnchored(view, node) {
		ix.recursive[at.Doc] = append(ix.recursive[at.Doc], at)
	}
	return in, entry.dialect
}

// admitted reports whether a declaration in document decl answers a reference
// to uri written in document from: only where from could read decl
// (docs/compilers/openapi.md#references). A document answers itself, so a
// compound one resolves within itself. One read over http(s) answers others
// only for a URI of its own origin, scheme, host and port, so it supplies no
// other host's content; and a document read over http(s) is answered by no
// file, nor by a source that is one, which it reaches by no route.
func admitted(docs *documentSet, decl, from DocID, uri string) bool {
	declarer, asker := docs.name(decl), docs.name(from)
	switch {
	case decl == from:
		return true
	case !Reachable(asker, declarer):
		return false
	case !OverNetwork(declarer):
		return true
	}
	return sameOrigin(uri, declarer)
}

// sameOrigin reports whether the URIs a and b, each spelled as NormalURI
// spells one, share a scheme and an authority; a URI with none, such as a
// urn:, shares it with nothing.
func sameOrigin(a, b string) bool {
	u, errU := url.Parse(a)
	v, errV := url.Parse(b)
	return errU == nil && errV == nil && u.Host != "" && u.Scheme == v.Scheme && u.Host == v.Host
}

// recursiveAnchored reports whether the schema node writes `$recursiveAnchor`
// as the boolean true, which marks its resource for a `$recursiveRef`; false,
// the default, and any other value mark none.
func recursiveAnchored(view *nodeview.View, node *yaml.Node) bool {
	recursiveAnchorNode := nodeview.Deref(view.ChildByToken(nodeview.Deref(node), "$recursiveAnchor"))
	return recursiveAnchorNode != nil && recursiveAnchorNode.Kind == yaml.ScalarNode && recursiveAnchorNode.Tag == "!!bool" && strings.EqualFold(recursiveAnchorNode.Value, "true")
}

// commit makes the URIs the documents counted declare answer, and reports
// whether that changes the declarations of a URI a pass asked for, so its
// answer is not theirs: a document read since declares it, or one a pass no
// longer reaches withdraws it (ReferencedDocument.Unreached). Where what is
// reached turns on what is declared, no pass may agree with the one before it,
// so once a change would return to declarations a pass read against, every
// document read counts, as one read declares what it declares however it was
// reached, and that only grows.
func (ix *identifiers) commit(counted map[DocID]bool) bool {
	ix.counted = maps.Clone(counted)
	uris := ix.answering()
	if !ix.every && ix.changes(uris) && ix.readings[ix.reading()] {
		ix.every = true
		uris = ix.answering()
	}
	changed := ix.changes(uris)
	ix.uris = uris
	return changed
}

// begin makes the declarations commit counts answer for a pass, and notes that
// a pass read against them.
func (ix *identifiers) begin() {
	ix.uris = ix.answering()
	ix.readings[ix.reading()] = true
}

// answering returns the declarations commit counts, by URI.
func (ix *identifiers) answering() map[string][]DocumentPointer {
	uris := map[string][]DocumentPointer{}
	for uri := range ix.declared {
		if at := ix.answer(uri); len(at) > 0 {
			uris[uri] = at
		}
	}
	return uris
}

// answer returns the declarations of uri commit counts.
func (ix *identifiers) answer(uri string) []DocumentPointer {
	var at []DocumentPointer
	for _, documentPointer := range ix.declared[uri] {
		if ix.every || ix.counted[documentPointer.Doc] {
			at = append(at, documentPointer)
		}
	}
	return at
}

// grow counts the documents reached as well, for a pass that has only added
// to what it reached since uris was last answered, and reports whether that
// changes the declarations of a URI a pass asked for, which it then leaves
// for commit to judge. A document is reached when it is opened and read by the
// drain that counts it, so only the URIs those documents declare are answered
// again, and a pass that goes on past what it held pays for what it adds.
func (ix *identifiers) grow(reached []DocID) bool {
	affected := map[string]bool{}
	for _, docID := range reached {
		ix.counted[docID] = true
		for _, uri := range ix.byDoc[docID] {
			affected[uri] = true
		}
	}
	// Each URI here is declared by a document now counted, so none answers
	// with no declaration.
	next := map[string][]DocumentPointer{}
	for uri := range affected {
		next[uri] = ix.answer(uri)
		if ix.asked[uri] && !slices.Equal(next[uri], ix.uris[uri]) {
			return true
		}
	}
	maps.Copy(ix.uris, next)
	return false
}

// changes reports whether uris changes the declarations of a URI a pass asked
// for from those it read.
func (ix *identifiers) changes(uris map[string][]DocumentPointer) bool {
	for uri := range ix.asked {
		if !slices.Equal(uris[uri], ix.uris[uri]) {
			return true
		}
	}
	return false
}

// reading names the declarations answering counts, before every document read
// counts, by the documents counted: each is read whole before a drain counts it
// (settled), and what one read and not counted declares answers nothing.
func (ix *identifiers) reading() string {
	return fmt.Sprint(slices.Sorted(maps.Keys(ix.counted)))
}

// lookupURI returns the root of the one resource uri identifies to an asker,
// and whether one does, counting only the declarations of documents permits
// says answer it. Where none does, why is DuplicateID for two or more, and
// NoReason otherwise, uri then naming a document; waitOn is the documents read
// and not yet counted that declare it to the asker, where mayWait lets the
// asker wait for one to be reached rather than read uri as a location. Which
// URIs a pass asked for is the caller's to note, once its answer is kept
// (keep).
func (ix *identifiers) lookupURI(uri string, permits func(decl DocID) bool, mayWait bool) (DocumentPointer, bool, Reason, []DocID) {
	var found []DocumentPointer
	for _, documentPointer := range ix.uris[uri] {
		if permits(documentPointer.Doc) {
			found = append(found, documentPointer)
		}
	}
	switch {
	case len(found) == 1:
		return found[0], true, NoReason, nil
	case len(found) > 1:
		return DocumentPointer{}, false, DuplicateID, nil
	case !mayWait || ix.every:
		return DocumentPointer{}, false, NoReason, nil
	}
	return DocumentPointer{}, false, NoReason, ix.pending(uri, permits)
}

// pending returns the documents read and not counted that declare uri to an
// asker permits admits: each declaration answers once its document is reached.
func (ix *identifiers) pending(uri string, permits func(decl DocID) bool) []DocID {
	var waitingDocs []DocID
	for _, documentPointer := range ix.declared[uri] {
		if !ix.counted[documentPointer.Doc] && permits(documentPointer.Doc) {
			waitingDocs = append(waitingDocs, documentPointer.Doc)
		}
	}
	return waitingDocs
}

// keep notes that a pass asked for uri and kept the answer it got, so a later
// change of its declarations changes an answer the pass gave (commit, grow).
func (ix *identifiers) keep(uri string) { ix.asked[uri] = true }

// lookupAnchor returns the schema the resource rooted at resourceRoot declares
// name in, or why none answers: DuplicateAnchor for two or more, MergeBound
// where a merge past the bound may hide the one that would, and NoAnchor
// otherwise.
func (ix *identifiers) lookupAnchor(resourceRoot DocumentPointer, name string) (DocumentPointer, Reason) {
	found := ix.anchors[resourceAnchorKey{root: resourceRoot, name: name}]
	switch {
	case len(found) == 1:
		return found[0], NoReason
	case len(found) > 1:
		return DocumentPointer{}, DuplicateAnchor
	case ix.truncated[resourceRoot.Doc]:
		return DocumentPointer{}, MergeBound
	default:
		return DocumentPointer{}, NoAnchor
	}
}

// enter is the resource the content of the schema node, held in the resource in
// and read as rule says, is in: a new one, named by its identifier, where it
// writes one naming another URI than in's; the document's own where its
// identifier names its document; else in. An identifier naming in's own URI
// starts none, and so does one beside a `$ref` rule ignores
// (ignoresIdentifier). rooted reports that node roots the resource returned,
// whose root the caller sets. known is false where node writes no identifier
// and merges past the view's bound, which may hide one.
func (r resources) enter(in schemaResource, node *yaml.Node, rule DialectRule) schemaEntry {
	if r.ignoresIdentifier(in.root.Doc, node, rule) {
		return schemaEntry{res: in, known: true}
	}
	id, written := r.idOf(in.root.Doc, node, rule.Keyword)
	if !written {
		return schemaEntry{res: in, known: r.docs.at(in.root.Doc).view.Expanded(nodeview.Deref(node))}
	}
	uri, part, ok := r.identify(id, in.uri)
	switch {
	case !ok || uri == in.uri:
		return schemaEntry{res: in, known: true}
	case r.names(in.root.Doc, uri):
		return schemaEntry{res: r.document(in.root.Doc), known: true}
	default:
		detached := in.detached || fragment.Absolute(part) || strings.HasPrefix(part, "/")
		return schemaEntry{res: schemaResource{uri: uri, namedByDollarID: true, detached: detached}, rooted: true, known: true}
	}
}

// names reports whether uri, as resolveURI spells one, names document id: its
// name, the URI its $self names, or the name normalized where it is an
// absolute URI.
func (r resources) names(id DocID, uri string) bool {
	doc := r.docs.at(id)
	if uri == doc.name || uri == doc.self {
		return true
	}
	parsed, err := url.Parse(doc.name)
	return err == nil && len(parsed.Scheme) > 1 && uri == NormalURI(parsed)
}

// identify is the URI an $id of id names, written where the base is base, and
// the part it is spelled by: its part before the '#', trimmed, resolved
// against base (resolveURI), or base for an $id naming no document. An $id
// with a fragment that is not empty names none, as JSON Schema 2020-12 §8.2.1
// admits none.
func (r resources) identify(id, base string) (uri, part string, ok bool) {
	rawPart, frag, _ := strings.Cut(id, "#")
	if frag != "" {
		return "", "", false
	}
	if part = strings.TrimSpace(rawPart); part == "" {
		return base, part, true
	}
	uri, ok = r.resolveURI(part, base)
	return uri, part, ok
}

// resolveURI is the URI ref names, written where the base is base: resolved by
// RFC 3986 §5.2 where base is an absolute URI, as an $id gives one, and placed
// as a $ref's document part is (documentSet.locate) where base is a document's
// location, such as a file's path. An absolute result is spelled as RFC 3986
// §6.2.2 normalizes one (NormalURI), so two spellings of one identifier match.
func (r resources) resolveURI(ref, base string) (string, bool) {
	parsedBase, err := url.Parse(base)
	if err != nil || len(parsedBase.Scheme) < 2 {
		located, ok := r.docs.locate(ref, base)
		if parsed, parseErr := url.Parse(located); ok && parseErr == nil && len(parsed.Scheme) > 1 {
			return NormalURI(parsed), true
		}
		return located, ok
	}
	parsed, err := url.Parse(ref)
	if err != nil {
		return "", false
	}
	return NormalURI(parsedBase.ResolveReference(parsed)), true
}

// NormalURI is the absolute URI uri spelled as RFC 3986 §6.2.2 normalizes it,
// and an http or https one as §6.2.3 does too: its scheme and host in lower
// case; each escape of an unreserved character decoded and every other one's
// hex in upper case (normalEscapes), before its dot segments are removed, so
// an escaped dot segment is removed and a second pass changes nothing; and
// for http and https an empty path made "/", and an empty or default port
// dropped. An empty query's "?" and a host's final dot stay.
func NormalURI(uri *url.URL) string {
	normal := *uri
	normal.Host = strings.ToLower(normal.Host)
	if normal.Opaque != "" {
		return normalEscapes(normal.String())
	}
	path := removeDots(normalEscapes(normal.EscapedPath()))
	if normal.Scheme == "http" || normal.Scheme == "https" {
		normal.Host = strings.TrimSuffix(strings.TrimSuffix(normal.Host, ":"), defaultPort(normal.Scheme))
		path = cmp.Or(path, "/")
	}
	hasQuery, hasFragment := normal.ForceQuery || normal.RawQuery != "", normal.Fragment != ""
	rawQuery, rawFragment := normal.RawQuery, normal.EscapedFragment()
	// A path of "/" has String write the authority's "//" wherever the URL
	// wrote one, an empty host's included, which is then trimmed to the "/".
	normal.Path, normal.RawPath, normal.RawQuery, normal.ForceQuery, normal.Fragment, normal.RawFragment = "/", "", "", false, "", ""
	var builder strings.Builder
	builder.WriteString(strings.TrimSuffix(normal.String(), "/") + path)
	if hasQuery {
		builder.WriteString("?" + normalEscapes(rawQuery))
	}
	if hasFragment {
		builder.WriteString("#" + normalEscapes(rawFragment))
	}
	return builder.String()
}

// defaultPort is the port RFC 3986 §6.2.3 has an http or https URL default
// to, scheme naming which, as a host's suffix.
func defaultPort(scheme string) string {
	if scheme == "https" {
		return ":443"
	}
	return ":80"
}

// removeDots is the path path, escaped and holding no escape of a dot, with its
// dot segments removed as RFC 3986 §5.2.4 removes them: "." is no segment,
// ".." takes the one before it away, and either ending path leaves path ending in
// "/".
func removeDots(path string) string {
	if !strings.Contains(path, ".") {
		return path
	}
	segments := strings.Split(path, "/")
	out := make([]string, 0, len(segments))
	for i, segment := range segments {
		switch {
		case segment == "..":
			out = out[:max(len(out)-1, min(len(out), 1))]
		case segment != ".":
			out = append(out, segment)
			continue
		}
		if i == len(segments)-1 {
			out = append(out, "")
		}
	}
	return strings.Join(out, "/")
}

// normalEscapes is text with each percent-encoding of an unreserved character
// decoded and every other one's hex digits in upper case (RFC 3986 §6.2.2.1,
// §6.2.2.2). An encoding of any other character, such as "%2F", keeps its
// meaning, so it stays encoded, and a '%' opening none, which an opaque URI
// or a query may hold, stays as written.
func normalEscapes(text string) string {
	var builder strings.Builder
	for i := 0; i < len(text); i++ {
		decoded, ok := escaped(text, i)
		switch {
		case !ok:
			builder.WriteByte(text[i])
			continue
		case unreserved(decoded):
			builder.WriteByte(decoded)
		default:
			builder.WriteString(strings.ToUpper(text[i : i+3]))
		}
		i += 2
	}
	return builder.String()
}

// escaped is the byte the percent-encoding at text[offset] spells, and false
// where none starts there.
func escaped(text string, offset int) (byte, bool) {
	if text[offset] != '%' || offset+2 >= len(text) {
		return 0, false
	}
	hi, okHi := hexValue(text[offset+1])
	lo, okLo := hexValue(text[offset+2])
	return hi<<4 | lo, okHi && okLo
}

// hexValue is the value of the hex digit digit, and false for a byte that is none.
func hexValue(digit byte) (byte, bool) {
	switch {
	case digit >= '0' && digit <= '9':
		return digit - '0', true
	case digit >= 'a' && digit <= 'f':
		return digit - 'a' + 10, true
	case digit >= 'A' && digit <= 'F':
		return digit - 'A' + 10, true
	default:
		return 0, false
	}
}

// unreserved reports whether character is an unreserved character of RFC 3986 §2.3.
func unreserved(character byte) bool {
	return character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9' || strings.IndexByte("-._~", character) >= 0
}

// idOf is the identifier node writes in document id under keyword, and whether
// it writes a non-empty string one: a null one is none, as refOf reads a null
// $ref.
func (r resources) idOf(id DocID, node *yaml.Node, keyword string) (string, bool) {
	return scalarOf(r.docs.at(id).view.ChildByToken(nodeview.Deref(node), keyword))
}

// ignoresIdentifier reports whether the schema node of document id, read as rule
// says, writes a $ref whose siblings rule ignores (DialectRule.IgnoresRefFields),
// so that its identifier names no resource, gives no base and declares no name,
// as the JSON Schema drafts before 2019-09 have it.
func (r resources) ignoresIdentifier(id DocID, node *yaml.Node, rule DialectRule) bool {
	if !rule.IgnoresRefFields {
		return false
	}
	_, ref := r.docs.at(id).refOf(node)
	return ref
}

// fragmentName returns the plain name the identifier id declares in a schema
// read as rule says, where it names a fragment alone, "#name", as the drafts
// before 2019-09 have one: of the plain-name grammar where rule gives it
// (DialectRule.PlainFragments), as drafts 6 and 7 do, else any no JSON pointer
// spells, as in draft 4, read as land reads a $ref's fragment. It is false for
// any other, a fragment holding a second '#' among them, as a $ref writing one
// names nothing, or where written is false.
func fragmentName(rule DialectRule, id string, written bool) (string, bool) {
	raw, ok := strings.CutPrefix(id, "#")
	switch {
	case !written || !ok || raw == "" || strings.Contains(raw, "#"):
		return "", false
	case rule.PlainFragments:
		return raw, specrules.ValidFormat(specrules.PlainName, raw)
	}
	name := string(fragment.Pointer(id))
	return name, name != "" && !strings.HasPrefix(name, "/") && utf8.ValidString(name)
}

// scalarOf is the string node holds, and whether it holds a non-empty one that
// is not null.
func scalarOf(node *yaml.Node) (string, bool) {
	dereferenced := nodeview.Deref(node)
	if dereferenced == nil || dereferenced.Kind != yaml.ScalarNode || dereferenced.Tag == "!!null" || dereferenced.Value == "" {
		return "", false
	}
	return dereferenced.Value, true
}

// holding is the resource the position documentPointer, reached along path, is
// in: the one each schema on path enters in turn (enter), from its document's
// own. With schema, documentPointer is read as a schema whatever the grammar
// reads it as, as a $ref site is, so its own $id counts. Where hasDialects, a
// schema of the documents names its dialect, and each schema on path is read in
// the one the schema holding it enters (enterIn); else every schema is read in
// its document's. known is false where a schema on path may hide an identifier
// past the merge bound.
func (r resources) holding(documentPointer DocumentPointer, path []*yaml.Node, schema, hasDialects bool) (schemaResource, bool) {
	res, known := r.document(documentPointer.Doc), true
	doc := r.docs.at(documentPointer.Doc)
	curState, tokens := doc.identityState(), slices.Collect(documentPointer.Pointer.Tokens())
	dialect, held := doc.defaultDialect(), false
	rule := r.docs.dialectRule(documentPointer.Doc, dialect)
	for i, node := range path {
		if i > 0 {
			held = held || curState == sSchema || curState == sLoose
			curState = stepIn(r.docs, documentPointer.Doc, path[i-1], curState, tokens[i-1], dialect)
		}
		if curState != sSchema && curState != sLoose && (i < len(path)-1 || !schema) {
			continue
		}
		entry := schemaEntry{dialect: dialect}
		if hasDialects {
			entry = r.enterIn(res, DocumentPointer{Doc: documentPointer.Doc}, node, dialect, func() bool { return held })
		} else {
			entry = r.enter(res, node, rule)
			entry.dialect = dialect
		}
		known = known && entry.known
		if entry.rooted {
			entry.res.root = DocumentPointer{Doc: documentPointer.Doc, Pointer: jsontext.Pointer(prefix(documentPointer.Pointer, i))}
		}
		res, dialect = entry.res, entry.dialect
	}
	return res, known
}

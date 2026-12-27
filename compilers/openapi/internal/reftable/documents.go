// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"encoding/json/jsontext"
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
)

// maxPointerTokens bounds the tokens a pointer is read through, as
// nodeview's own walk bounds them: no document the compiler admits nests
// deeper.
const maxPointerTokens = 1024

// errNotRead is why a reference to another document fails when the table
// reads none (Config.Open is nil).
var errNotRead = errors.New("other documents are not read")

// loadedDocument is one document a table reads: its name, its root, the view
// that reads it as the parser does, whether its positions are read by the
// OpenAPI grammar, as the source's are, another's being raw YAML, and whether
// its root is an OpenAPI Object, which places its schemas (identityState).
type loadedDocument struct {
	root *yaml.Node
	view *yamltree.View
	name string
	// self is the URI the document's $self names, resolved against its name,
	// its base and a second name of it, or empty for none (selfOf).
	self    string
	grammar bool
	openapi bool
	// absolute reports whether $self is written as a URI or an absolute path.
	absolute bool
}

// rootState is the state this document's root is read at.
func (doc *loadedDocument) rootState() grammarState {
	if doc.grammar {
		return sDocument
	}
	return sRaw
}

// identityState is the state this document's root is read at for what its
// schemas declare, for the resource a position of it is in, and for the
// reference objects a pointer passes (resolver.readFrom): the grammar's where
// it is an OpenAPI document, which places them as the source does. Any other
// has no grammar, so its mappings are schemas but for what a schema's keywords
// say is not one, as OAS 3.1 §4.3.1 leaves such a document to the reader.
func (doc *loadedDocument) identityState() grammarState {
	if doc.openapi {
		return sDocument
	}
	return sLoose
}

// stateAt is the state the OpenAPI grammar reads pointer at in doc: its own
// document's, not that of a reference read through on the way.
func (doc *loadedDocument) stateAt(pointer jsontext.Pointer) grammarState {
	return stateOf(doc.rootState(), slices.Collect(pointer.Tokens()))
}

// refOf is the $ref node carries, read through doc's view as the model reads
// the mapping, a `<<` merging one in included, and whether it carries a string
// one: a null $ref is none, as the parser reads it.
func (doc *loadedDocument) refOf(node *yaml.Node) (string, bool) {
	if node = yamltree.Deref(node); node == nil || node.Kind != yaml.MappingNode {
		return "", false
	}
	refNode := yamltree.Deref(doc.view.ChildByToken(node, "$ref"))
	if refNode == nil || refNode.Kind != yaml.ScalarNode || refNode.Tag == "!!null" {
		return "", false
	}
	return refNode.Value, true
}

// writesRef reports whether node, read at a reference object's state, writes a
// $ref, which makes it a reference.
func (doc *loadedDocument) writesRef(node *yaml.Node) bool {
	_, ok := doc.refOf(node)
	return ok
}

// child is the node token names below node in doc, read as RFC 6901 reads a
// token (section 4): a key of a mapping, or an index of a sequence, written as
// a decimal with no leading zero. nodeview reads any integer strconv.Atoi does,
// "00" and "+0" too, which would place one node at two positions (GitHub #843).
func (doc *loadedDocument) child(node *yaml.Node, token string) *yaml.Node {
	if node = yamltree.Deref(node); node != nil && node.Kind == yaml.SequenceNode && !jsonpointer.IsArrayIndex(token) {
		return nil
	}
	return yamltree.Deref(doc.view.ChildByToken(node, token))
}

// absent is why no child of node in doc answers a token: node merges deeper
// than its view expands, so the child may lie past the bound, or it holds none.
func (doc *loadedDocument) absent(node *yaml.Node) Reason {
	if !doc.view.Expanded(node) {
		return MergeBound
	}
	return NoTarget
}

// defaultDialect returns the dialect the schemas of doc naming none of their
// own are read in: an OpenAPI document's jsonSchemaDialect, or "".
func (doc *loadedDocument) defaultDialect() string {
	if !doc.openapi {
		return ""
	}
	uri, _ := scalarOf(doc.view.ChildByToken(doc.root, "jsonSchemaDialect"))
	return uri
}

// documentSet is every document a table has read, and the work reading them
// costs. reached is those the pass under way asked for, which a document read
// for a pass before it need not be, and fresh those of them it reached since a
// drain last took them (takeFresh).
type documentSet struct {
	work    *workBudget
	byName  map[string]DocID
	failed  map[string]error
	reached map[DocID]bool
	// components is Config.Components as a set, which a mapping value spelling
	// one names (finder.mappingsOf), and schemes Config.SecuritySchemes, which
	// a requirement key spelling one names (finder.requirementKeys).
	components map[string]bool
	schemes    map[string]bool
	// keyRefs is the key each requirement key position is read as a
	// reference by, which no $ref spells (objects.refAt).
	keyRefs  map[DocumentPointer]string
	list     []*loadedDocument
	fresh    []DocID
	dialects dialectRules
	sortKeys positionSortKeyWriter
	cfg      Config
}

// newDocs returns the documents of a table over the source tree treeRoot.
func newDocs(treeRoot *yaml.Node, cfg Config, work *workBudget) *documentSet {
	src := &loadedDocument{name: cfg.Self, root: yamltree.DocumentRoot(treeRoot), view: yamltree.New(), grammar: true,
		openapi: true}
	components := make(map[string]bool, len(cfg.Components))
	for _, name := range cfg.Components {
		components[name] = true
	}
	created := &documentSet{cfg: cfg, list: []*loadedDocument{src}, byName: map[string]DocID{cfg.Self: Source},
		failed: map[string]error{}, work: work, reached: map[DocID]bool{Source: true}, dialects: newDialectRules(cfg.Dialect),
		components: components, schemes: setOf(cfg.SecuritySchemes), keyRefs: map[DocumentPointer]string{}}
	src.self, src.absolute = created.selfOf(src)
	return created
}

// selfOf is the URI the $self doc's OpenAPI Object writes names, resolved
// against where doc was read (resources.resolveURI), and whether it is written
// as a URI or an absolute path; or empty: for a document no OpenAPI Object
// roots, one writing no string $self, one whose $self holds a `#`, which
// OpenAPI 3.2 forbids and the rule table reports, and one that resolves to
// nothing. A URI is a name, not a location, so no mapping the caller wrote
// moves it (Config.Locate): it is spelled one way.
func (d *documentSet) selfOf(doc *loadedDocument) (string, bool) {
	written, ok := scalarOf(doc.view.ChildByToken(doc.root, "$self"))
	written = strings.TrimSpace(written)
	if !doc.openapi || !ok || strings.Contains(written, "#") {
		return "", false
	}
	if parsed, err := url.Parse(written); err == nil && len(parsed.Scheme) > 1 {
		return NormalURI(parsed), true
	}
	uri, ok := resources{d}.resolveURI(written, doc.name)
	if !ok {
		return "", false
	}
	return uri, filepath.IsAbs(written)
}

// setOf returns names as a set.
func setOf(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}

// at returns the loaded document id names.
func (d *documentSet) at(id DocID) *loadedDocument { return d.list[id] }

// count returns how many documents have been opened, the source included.
func (d *documentSet) count() int { return len(d.list) }

// resetPass clears the per-pass reached set back to Source alone.
func (d *documentSet) resetPass() {
	d.reached, d.fresh = map[DocID]bool{Source: true}, nil
}

// dialectRule returns how the table reads a schema of document id read in
// dialect (Config.Dialect), with `$id` as the default keyword.
func (d *documentSet) dialectRule(id DocID, dialect string) DialectRule {
	return d.dialects.rule(id, d.list[id].name, dialect)
}

// keysByURI reports whether document id's minor reads a requirement key as a
// URI (Config.KeysByURI).
func (d *documentSet) keysByURI(id DocID) bool {
	return d.cfg.KeysByURI != nil && d.cfg.KeysByURI(d.list[id].name)
}

// locate is the name of the document uri names, written in the document
// named base: Config.Locate's answer, or uri itself without one.
func (d *documentSet) locate(uri, base string) (string, bool) {
	if d.cfg.Locate == nil {
		return uri, true
	}
	return d.cfg.Locate(uri, base)
}

// opening is the name the document uri names, written in the document named
// base, is opened under: located (locate), then put where the caller mapped it
// (Config.Map).
func (d *documentSet) opening(uri, base string) (string, bool) {
	name, ok := d.locate(uri, base)
	if !ok || d.cfg.Map == nil {
		return name, ok
	}
	return d.cfg.Map(name), true
}

// refusal is why Config.Refuse refuses a reference whose document part is
// spelled uri, unread, or empty where it refuses none.
func (d *documentSet) refusal(uri string) string {
	if refuse := d.cfg.Refuse; refuse != nil {
		if err := refuse(uri); err != nil {
			return err.Error()
		}
	}
	return ""
}

// open returns the document named name, reading it through Config.Open the
// first time it is asked for, by from, and the same answer every later time.
// A read refused to from alone (AccessDeniedError) is no answer of the document's.
// Opening reaches nothing: a hop that resolves into the document does
// (resolver.read), so a document read for a reference that a declaration then
// answers declares nothing.
func (d *documentSet) open(name, from string) (DocID, error) {
	if id, ok := d.byName[name]; ok {
		return id, nil
	}
	if err, ok := d.failed[name]; ok {
		return 0, err
	}
	if d.cfg.Open == nil {
		return 0, errNotRead
	}
	tree, err := d.askOpen(name, from)
	if err == nil && IsEmpty(tree) {
		err = ErrEmptyDocument
	}
	if barred := (*AccessDeniedError)(nil); errors.As(err, &barred) {
		return 0, err
	}
	if err != nil {
		d.failed[name] = err
		return 0, err
	}
	id := DocID(len(d.list))
	docRoot := yamltree.DocumentRoot(tree)
	view := yamltree.New()
	opened := &loadedDocument{name: name, root: docRoot, view: view, openapi: writesOpenAPI(view, docRoot)}
	opened.self, opened.absolute = d.selfOf(opened)
	d.list = append(d.list, opened)
	d.byName[name] = id
	return id, nil
}

// judge returns the refusal Config.Open gives the document from for name,
// one read before, or nil where from may read it. Only a document Open read
// is read before, the source aside, which a reference reaches unasked, so
// Open is set; were it not, the document is refused, as one never read.
func (d *documentSet) judge(name, from string) error {
	if d.cfg.Open == nil {
		return errNotRead
	}
	_, err := d.askOpen(name, from)
	return err
}

// askOpen asks Config.Open, which is set, for the document named name as from
// reads it, a step of the work: the one call bind makes into the reader, for a
// read and a judgement alike.
func (d *documentSet) askOpen(name, from string) (*yaml.Node, error) {
	d.work.spend(1)
	return d.cfg.Open(name, from)
}

// reach notes that the pass under way asked for document id.
func (d *documentSet) reach(id DocID) {
	if !d.reached[id] {
		d.reached[id] = true
		d.fresh = append(d.fresh, id)
	}
}

// takeFresh returns the documents reached since it last ran, and forgets them.
func (d *documentSet) takeFresh() []DocID {
	fresh := d.fresh
	d.fresh = nil
	return fresh
}

// writesOpenAPI reports whether docRoot, a document's, is an OpenAPI Object:
// one naming its version, which OAS 3.1 §4.3.1 lets a read detect a document by.
func writesOpenAPI(view *yamltree.View, docRoot *yaml.Node) bool {
	_, ok := scalarOf(view.ChildByToken(yamltree.Deref(docRoot), "openapi"))
	return ok
}

// unread reports whether a read of name would be the first, one that a compile
// reading other documents has yet to make, for any asker (reads.unread).
func (d *documentSet) unread(name string) bool {
	_, opened := d.byName[name]
	_, failed := d.failed[name]
	return !opened && !failed && d.cfg.Open != nil
}

// path returns the nodes along documentPointer's pointer from its document's
// root, aliases dereferenced, and whether it reaches documentPointer, charging
// a step a node.
func (d *documentSet) path(documentPointer DocumentPointer) ([]*yaml.Node, bool) {
	doc := d.list[documentPointer.Doc]
	path, complete := doc.view.DocumentPath(doc.root, documentPointer.Pointer)
	d.work.spend(len(path))
	return path, complete
}

// node returns the node at documentPointer, or nil where its document holds
// none.
func (d *documentSet) node(documentPointer DocumentPointer) *yaml.Node {
	path, ok := d.path(documentPointer)
	if !ok {
		return nil
	}
	return path[len(path)-1]
}

// compare orders positions as a table reads them: the source's first,
// another document's by its name, then by pointer (comparePositions).
func (d *documentSet) compare(documentPointer, otherDocumentPointer DocumentPointer) int {
	return compareNamed(documentPointer, otherDocumentPointer, d.name)
}

// name returns the name of the document id names.
func (d *documentSet) name(id DocID) string { return d.list[id].name }

// pointerReading is where a read of a pointer is: the position, the node there,
// and its place in the grammar.
type pointerReading struct {
	node *yaml.Node
	at   DocumentPointer
	grammarPlace
}

// spelledAs is r at the pointer spelled in spelling.
func (r pointerReading) spelledAs(spelling []byte) pointerReading {
	r.at.Pointer = jsontext.Pointer(spelling)
	return r
}

// schemaShaped reports whether node can be read as a schema: a mapping, or a
// boolean.
func schemaShaped(node *yaml.Node) bool {
	node = yamltree.Deref(node)
	return node != nil && (node.Kind == yaml.MappingNode || node.Kind == yaml.ScalarNode && node.Tag == "!!bool")
}

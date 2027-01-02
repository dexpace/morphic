// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package load

import (
	"context"
	"encoding/json/jsontext"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/docpath"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/treescan"
	"github.com/dexpace/morphic/ir"
)

// ExternalDocument is a document the compile read beside the source because a reference
// named it: where ir.Document.Sources records it, how the IDs of what
// it declares name it, and the minor it is read at, which is the one it
// declares, or the source's where it declares none the table covers.
type ExternalDocument struct {
	// Index is its position in ir.Document.Sources.
	Index int
	// Label is its location as the source's directory reaches it, which
	// qualifies the IDs of what it declares (ids.ForDocument).
	Label string
	// Info is its ir.Document.Sources entry, whose Format names the
	// minor.
	Info ir.SourceInfo
	// RuleSet is what the table says at the minor in the dialect its
	// jsonSchemaDialect names, which its Encoding Objects and its schemas where
	// none names its own (Dialects) are read with.
	RuleSet RuleSet
	// version is the minor's version as the document, or the source, writes
	// it, which an object a reference reaches in it is held to (reached.check),
	// and dialect its jsonSchemaDialect.
	version, dialect string
}

// ExternalDocuments is every document a reference reached beside the source, in the order
// ir.Document.Sources lists them, the names a reference reads each
// by, and where each one's trees write a node (see tree).
type ExternalDocuments struct {
	list   []ExternalDocument
	byName map[string]int
	trees  []provenance.NodeLocator
	// found is what reading each document found in its own entry: a stream past
	// its first document, and a YAML version it declares and is not read as.
	// repeats is each key one of its mappings writes twice
	// (specrules.CheckRepeatedKeys), reported unless a reached object's check
	// reports it first (unreportedRepeats).
	found, repeats []ir.Diagnostic
}

// tree returns where a node of the document a reference reads by name is
// placed, as the source's tree places its own: in that document's
// ir.Document.Sources entry, at the node's line and column, and at
// its pointer in whichever of the document's trees holds it. It returns false
// for a document the compile did not read beside the source.
func (o ExternalDocuments) tree(name string) (provenance.NodeLocator, bool) {
	i, ok := o.index(name)
	if !ok {
		return provenance.NodeLocator{}, false
	}
	return o.trees[i], true
}

// List returns the documents, in the order ir.Document.Sources lists
// them.
func (o ExternalDocuments) List() []ExternalDocument { return slices.Clone(o.list) }

// At returns the document at index in ir.Document.Sources, and false
// for an index no document of o is at.
func (o ExternalDocuments) At(index int) (ExternalDocument, bool) {
	if len(o.list) == 0 {
		return ExternalDocument{}, false
	}
	i := index - o.list[0].Index
	if i < 0 || i >= len(o.list) {
		return ExternalDocument{}, false
	}
	return o.list[i], true
}

// Named returns the document a reference reads by name, as the binder spells
// it, and false for one the compile did not read beside the source.
func (o ExternalDocuments) Named(name string) (ExternalDocument, bool) {
	i, ok := o.index(name)
	if !ok {
		return ExternalDocument{}, false
	}
	return o.list[i], true
}

// index returns where in list the document a reference reads by name is.
func (o ExternalDocuments) index(name string) (int, bool) {
	i, ok := o.byName[name]
	return i, ok
}

// unreachedKeys is the key of each document table read that nothing it holds is
// in (reftable.ReferencedDocument.Unreached). Such a document lowers nothing
// and is no input of the result.
func unreachedKeys(table *reftable.ReferenceTargetTable) map[string]bool {
	unused := map[string]bool{}
	for id := range reftable.DocID(table.DocumentCount()) {
		if referencedDocument := table.Document(id); referencedDocument.Unreached {
			unused[referencedDocument.Name] = true
		}
	}
	return unused
}

// newOthers lists the documents read prepares beside the source, the first at
// ir.Document.Sources index first, but those under the keys unused
// holds. They are ordered by label, not as they were read, so the order no
// declaration order changes; two names one label reaches, a file spelled two
// ways, are one document, as RFC 3986 reads a path. Each is read at the minor
// it declares, one declaring none the table covers at the source's (dialects),
// and in the dialect its jsonSchemaDialect names. It asks the context before
// each document and once after the last, and returns its error once done.
func newOthers(ctx context.Context, read *externalReads, first int, source *dialects, unused map[string]bool) (ExternalDocuments, error) {
	read.mu.Lock()
	defer read.mu.Unlock()
	byLabel := map[string][]string{}
	for key := range read.data {
		if unused[key] {
			continue
		}
		label, _ := read.self.labelOf(key)
		byLabel[label] = append(byLabel[label], key)
	}
	others := ExternalDocuments{byName: map[string]int{}}
	for i, label := range slices.Sorted(maps.Keys(byLabel)) {
		if err := ctx.Err(); err != nil {
			return ExternalDocuments{}, err
		}
		keys := slices.Sorted(slices.Values(byLabel[label]))
		data := read.data[keys[0]]
		declared, dialect := declaredVersion(read.trees[keys[0]]), declaredDialect(read.trees[keys[0]])
		version, minor, rows := source.of(declared, dialect)
		others.list = append(others.list, ExternalDocument{Index: first + i, Label: label, Info: ir.SourceInfo{
			Format: "openapi@" + minor, Path: read.self.shownPathOf(keys[0]), Hash: ir.SourceHash(data),
		}, RuleSet: rows, version: version, dialect: dialect})
		tree := provenance.NodeLocator{Doc: provenance.DocLocator{Source: first + i}, Pointers: pointersIn(ctx, read.trees, keys)}
		others.trees = append(others.trees, tree)
		doc := read.read[keys[0]]
		others.found = slices.Concat(others.found, streamDiagnostics(first+i, externalStream, doc.Trailing), versionDiagnostics(tree, doc))
		root := read.trees[keys[0]]
		others.repeats = append(others.repeats, specrules.CheckRepeatedKeys(ctx, root, version, specrules.Options{
			Locate: walkedFrom(root, tree.Node), Budget: budget.AtMost(maxTreeNodes)})...)
		for _, key := range keys {
			others.byName[key] = i
		}
	}
	if err := ctx.Err(); err != nil {
		return ExternalDocuments{}, err
	}
	return others, nil
}

// pointersIn returns treescan.NewPointerIndex over the trees read prepared under keys, all
// one document's, each indexed under ctx: a file spelled two ways is prepared
// under each spelling, and a node of any of them is placed where the tree
// holding it writes it.
func pointersIn(ctx context.Context, trees map[string]*yaml.Node, keys []string) func(*yaml.Node) (jsontext.Pointer, bool) {
	var finds []func(*yaml.Node) (jsontext.Pointer, bool)
	var indexed []*yaml.Node
	for _, key := range keys {
		if tree := trees[key]; !slices.Contains(indexed, tree) {
			indexed = append(indexed, tree)
			finds = append(finds, treescan.NewPointerIndex(ctx, tree))
		}
	}
	return func(node *yaml.Node) (jsontext.Pointer, bool) {
		for _, find := range finds {
			if pointer, held := find(node); held {
				return pointer, true
			}
		}
		return "", false
	}
}

// labelOf is the label of the document read under key, from the source: a
// file's path, where it lies, relative to the source's directory, with '/'
// between its segments whatever the system, or its cleaned path where no
// relative path reaches it, as from a relative directory to an absolute path,
// which nothing relates without the working directory; a URL as key spells
// it. A file URI names a file (docpath.FileResolver.FileOf), so the file is
// one label however a reference spells it. relative reports the first.
func (s sourceDocument) labelOf(key string) (label string, relative bool) {
	file, ok := s.places.FileOf(key)
	if !ok {
		return key, false
	}
	dir, clean := filepath.Dir(s.path), filepath.Clean(file)
	if filepath.IsAbs(dir) == filepath.IsAbs(clean) {
		if rel, err := filepath.Rel(dir, clean); err == nil {
			return filepath.ToSlash(rel), true
		}
	}
	return filepath.ToSlash(clean), false
}

// shownPathOf is the path ir.Document.Sources records for the
// document read under key: a URL's as spelled, and a file's as the path the
// caller handed names the source, so a source named relatively lists the
// documents beside it relatively too, wherever its Location lies. That is its
// label joined to the handed path's directory, keeping the dot segments a label
// climbing out of that directory starts with, since a link may place the
// directory elsewhere than cleaning them away would. A file no relative path
// reaches from the source is its path as read (fileNamed).
func (s sourceDocument) shownPathOf(key string) string {
	label, relative := s.labelOf(key)
	dir, local := filepath.Dir(s.handed), filepath.FromSlash(label)
	switch {
	case docpath.IsURL(key):
		return key
	case !relative || s.handed == "" || s.handed == s.path || docpath.IsURL(s.handed):
		return fileNamed(key)
	case dir != "." && (label == ".." || strings.HasPrefix(label, "../")):
		return dir + string(filepath.Separator) + local
	default:
		return fileNamed(filepath.Join(dir, local))
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemactx

import (
	"encoding/json/jsontext"
	"maps"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/dialect"
	"github.com/dexpace/morphic/compilers/openapi/internal/docpath"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaname"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/ir"
)

// Context is everything the schema lowering may read: the document whose content it
// reads (DocScope), the caller's policies, and the indexes derived
// from the load once at entry. New builds one; the zero Context is invalid.
//
// It is a value: a function taking one takes a copy, and every lowering takes
// it as a parameter (#177). Copies share what the load read, which no lowering
// changes. The maps stay unexported because a copy shares a map, which an
// exported one would let a callee write through.
//
// Call sites bind it to c: ctx names the context.Context a Compile takes.
type Context struct {
	// DocScope is the document whose content the context reads (InDocument).
	DocScope

	// Limits is the caller's budget for the constructs the walk builds. It
	// arrives already resolved: the compiler's Options fills the unset budgets
	// in and translates its own spelling of "unbounded" before building a
	// context, so the zero value here simply bounds nothing.
	Limits Limits

	// promoter is the vendor-extension promotion policy, normalized, and read
	// through Promoter. It is unexported because it holds a map, which a struct
	// copy would share. It sits behind one pointer for the reason shared does.
	promoter *promotion.Promoter

	// schemas is the set of component-schema names the document declares, read
	// through DeclaresSchema and handed to each scope RefScope builds. Every copy
	// shares it, and a refmodel.Names lets none write to it.
	schemas refmodel.Names

	// NullableInference is the nullable-inference policy,
	// DiscriminatorInference the discriminator-inference policy, and
	// KindInference the kind-inference policy.
	NullableInference      NullableInference
	DiscriminatorInference DiscriminatorInference
	KindInference          KindInference

	// shared is what the load phase resolved with the document. It sits behind
	// one pointer because every lowering takes a copy of the context, and a
	// closure over one that escapes moves it to the heap, with every word the
	// context holds.
	shared *shared

	// reached records where each reference a lowering resolved landed in the
	// source. Copies share it on purpose: only the document's lowering reads it,
	// once every other lowering has returned (Reached), so it cannot change their
	// answers.
	reached *refmodel.ReferencedPointers
}

// shared holds what every copy of a context reads of the load phase (see
// New): the readings RefScope hands every scope over the raw YAML the model
// reads on in, and over the schema bindings. They come with the document
// rather than being derived from it, since resolving them reads every document
// the source names, which only the load phase may (GitHub #757). The readings
// are bound once, here: binding them in RefScope would allocate each time.
type shared struct {
	// names names the nodes built at the positions of the documents the
	// bindings read, remembering each name (NameAt). Copies share it on
	// purpose: a name reads only those documents, which no lowering changes,
	// so what one copy remembers is what another would read.
	names *schemaname.Namer
	// documents is each document of the bindings' table the compile read, as
	// a lowering places and names what it reads there (InDocument), and
	// dialects the rows each schema is read with: the load phase read them off
	// the one table it built, so no context builds another. Copies share them
	// on purpose: nothing writes either after the load, so no lowering changes
	// what another reads.
	documents map[reftable.DocID]BoundDocument
	dialects  dialect.Table
	// bySource is, for each Provenance.Source a document's positions are
	// recorded in, the least of the documents recorded there (InDocumentOf).
	bySource map[int]reftable.DocID
	// sources is the compile's input files, in the order Provenance.Source
	// indexes them (Sources).
	sources []ir.SourceInfo
	// reads holds those readings in the scope fields they fill: SelfPath, and
	// Bindings over every $ref.
	reads refmodel.Scope
	// runMemos remembers each value Memoize computed, in a map per type
	// of key and value (memo). Copies share it on purpose: a reading reads
	// only the documents and their bindings, which no lowering changes, so what
	// one copy remembers is what another would compute.
	runMemos map[any]any
	// statements reads each schema the bindings hold into its statement, once
	// for the run (Statements). Copies share it on purpose: a statement reads
	// only the documents, their bindings and their rows, which no lowering
	// changes, so what one copy reads is what another would.
	statements *schemaast.SchemaCache
	// settled holds each store FixupStore built, by its type (store). Copies share
	// it on purpose, so every settlement of a run reads one store. Unlike a
	// value in runMemos, what a store holds reads the registry, so it would
	// change a later settlement's reading were a settlement between the two to
	// rewrite what it read (FixupStore).
	settled map[any]any
}

// Policy is the caller's choice of how a source is lowered, as the compiler's
// Options resolve it.
type Policy struct {
	Limits                 Limits
	Promotions             promotion.ExtensionPromotions
	NullableInference      NullableInference
	DiscriminatorInference DiscriminatorInference
	KindInference          KindInference
	TitleNames             TitleNames
}

// BoundDocument is one document of the bindings' table the compile read, as a
// lowering places and names what it reads there (DocScope): the name
// the bindings read it by, which a reference in it is resolved against, where
// its positions are recorded, and how the IDs of what it declares name it.
type BoundDocument struct {
	Name  string
	Place provenance.DocLocator
	IDs   ids.DocNamespace
}

// Inputs is what New reads of the load phase, as values of the packages
// below: where the source lies and where the compile's files lie, as its
// references are read against; where each $ref lands; the component schemas
// the source declares; each document of the bindings' table the compile read,
// the source at reftable.Source; the rows each schema is read with; and the
// compile's input files, in the order Provenance.Source indexes them.
type Inputs struct {
	Location     string
	FileResolver *docpath.FileResolver
	Bindings     *refmodel.Bindings
	Declares     refmodel.Names
	Documents    map[reftable.DocID]BoundDocument
	Rules        dialect.Table
	Sources      []ir.SourceInfo
}

// New derives the context for in under policy, reading the source's own
// content: in.Documents holds the source at reftable.Source.
//
// The schema-name index arrives built, not built on first use, so every reader
// sees the same set whatever the source order: a $ref resolved mid-lowering
// must see a component declared later. The promotion policy is copied so no
// lowering can write through the context into the caller's map.
func New(in Inputs, policy Policy) Context {
	promoter := promotion.New(policy.Promotions)
	statements := schemaast.NewSchemaCache(schemaast.Source{Bindings: in.Bindings, Rules: in.Rules})
	return Context{
		DocScope:               siteOf(reftable.Source, in.Documents[reftable.Source]),
		Limits:                 policy.Limits,
		schemas:                in.Declares,
		promoter:               &promoter,
		NullableInference:      policy.NullableInference,
		DiscriminatorInference: policy.DiscriminatorInference,
		KindInference:          policy.KindInference,

		shared: &shared{documents: maps.Clone(in.Documents), bySource: bySource(in.Documents), dialects: in.Rules, sources: slices.Clone(in.Sources),
			names:    schemaname.New(statements, policy.TitleNames.Enabled()),
			reads:    refmodel.Scope{SelfPath: in.Location, FileResolver: in.FileResolver, Bindings: in.Bindings},
			runMemos: map[any]any{}, settled: map[any]any{}, statements: statements},
		reached: refmodel.NewReferencedPointers(),
	}
}

// bySource returns, for each Provenance.Source one of documents records its
// positions in, the least of the documents recorded there: two names one
// document is read by record it once.
func bySource(documents map[reftable.DocID]BoundDocument) map[int]reftable.DocID {
	out := make(map[int]reftable.DocID, len(documents))
	for _, id := range slices.Sorted(maps.Keys(documents)) {
		if _, recorded := out[documents[id].Place.Source]; !recorded {
			out[documents[id].Place.Source] = id
		}
	}
	return out
}

// siteOf returns the site of document id, which boundDocument is.
func siteOf(id reftable.DocID, boundDocument BoundDocument) DocScope {
	return DocScope{place: boundDocument.Place, ids: boundDocument.IDs, doc: id}
}

// Promoter returns the vendor-extension promotion policy this context carries.
func (c Context) Promoter() promotion.Promoter {
	return *c.promoter
}

// Reached reports whether a lowering run under this context, or any copy of it,
// resolved a reference to pointer in the source. It is meant to be asked once
// every lowering that follows a reference has returned: before that it answers
// for those that have.
func (c Context) Reached(pointer jsontext.Pointer) bool {
	return c.reached.Has(pointer)
}

// Sources is the compile's input files, in the order Provenance.Source
// indexes them: the source being lowered, then the overlay applied to it if
// there was one, then each document a reference read beside it.
//
// It is read here rather than paired by the compiler that assembles the
// Document because the source index each Site places a position in is the
// context's, and a second place that pairs a source index with a SourceInfo
// is a second place they can disagree — which would misattribute every node
// rather than fail.
func (c Context) Sources() []ir.SourceInfo {
	return slices.Clone(c.shared.sources)
}

// Bindings returns where the document's schema $refs land, as the load phase
// resolved them.
func (c Context) Bindings() *refmodel.Bindings {
	return c.shared.reads.Bindings
}

// Statements returns the run's statements: what each schema the documents
// write says, read once for every copy of c.
func (c Context) Statements() *schemaast.SchemaCache {
	return c.shared.statements
}

// Memoize returns read's value for key, computed once and remembered for
// every copy of loweringContext. read must turn only on the documents and their
// bindings, which no lowering changes, and key on all else it turns on; a
// package's own key type keeps its readings from another's. Each type of key
// and value has a map of its own, so neither is boxed to be found or kept, and
// a key read for two value types is read once for each.
func Memoize[K comparable, V any](loweringContext Context, key K, read func() V) V {
	values, ok := loweringContext.shared.runMemos[memo[K, V]{}].(map[K]V)
	if !ok {
		// Kept before read runs, so a reading that asks Memoize for values
		// of the same types keeps them here rather than in a map this one replaces.
		values = map[K]V{}
		loweringContext.shared.runMemos[memo[K, V]{}] = values
	}
	if cached, seen := values[key]; seen {
		return cached
	}
	computed := read()
	values[key] = computed
	return computed
}

// memo is what the map of Memoize's values of type V, to keys of type
// K, is kept under. It holds nothing, so it is boxed without allocating.
type memo[K comparable, V any] struct{}

// FixupStore returns the run's store of type S, which build makes on the first ask
// of any copy of loweringContext, for what settlements (compilerkit.Fixup)
// read of the registry. Memoize may not keep such a reading, as it reads
// what the settlements before it left: it is sound only while no settlement
// after it rewrites what it read. The run takes every completion
// (compilerkit.TypeInterner.QueueFixupFirst) before any deferred
// settlement, so a store only deferred settlements fill is sound where only
// completions rewrite what it reads. S's documentation names them, and each
// reports a store it finds filled.
func FixupStore[S any](loweringContext Context, build func() *S) *S {
	if s, ok := loweringContext.shared.settled[store[S]{}].(*S); ok {
		return s
	}
	s := build()
	loweringContext.shared.settled[store[S]{}] = s
	return s
}

// store is what FixupStore keeps the store of type S under. It holds nothing, so
// it is boxed without allocating.
type store[S any] struct{}

// DeclaresSchema reports whether the document declares a component schema of
// this name. A name it does not declare is not a resolvable $ref target.
func (c Context) DeclaresSchema(name string) bool { return c.schemas.Has(name) }

// SchemaRules returns the Schema Object's rows of the document whose content c
// reads, where no root names a dialect (dialect.Table.DocumentDefaultRules). A
// reading only a minor decides, such as a required `items` or the effect
// `nullable` has, asks these rather than the version; a keyword's shape, which
// a schema's dialect decides, asks Rules.
func (c Context) SchemaRules() specrules.SchemaRules { return c.Rules().DocumentDefaultRules(c.doc) }

// Rules returns the rows each schema of the compile is read with, which the
// load phase read off the one table it judged the documents against.
func (c Context) Rules() dialect.Table { return c.shared.dialects }

// RefScope is the context seen as a reference-resolution scope: the document's
// own path, what it declares, and the parsed document itself.
//
// It is derived on use rather than stored beside the context. A stored copy
// would be a second place the same facts live, free to disagree with the
// context after any change to it — and the whole point of the context is that
// there is one answer.
func (c Context) RefScope() refmodel.Scope {
	baseScope := c.shared.reads
	scope := refmodel.Scope{SelfPath: baseScope.SelfPath, FileResolver: baseScope.FileResolver, Declares: c.schemas, ReferencedPointers: c.reached,
		Bindings: baseScope.Bindings}
	if c.doc != reftable.Source {
		scope.IsExternalDocument, scope.ExternalDocumentName = true, c.shared.documents[c.doc].Name
	}
	return scope
}

// NameAt returns the hint the node built at pointer in loweringContext's
// document is named by (schemaname.Namer.At): a function of the documents and the
// coordinate alone, whichever lowering builds the node, read once for every
// copy of loweringContext.
func NameAt(loweringContext Context, pointer jsontext.Pointer) string {
	return loweringContext.shared.names.At(loweringContext.DocPointer(pointer))
}

// NameTitle returns the name the title of the schema at pointer in
// loweringContext's document gives the node built there (schemaname.Namer.Title),
// and false where it gives none.
func NameTitle(loweringContext Context, pointer jsontext.Pointer) (string, bool) {
	return loweringContext.shared.names.Title(loweringContext.DocPointer(pointer))
}

// NameThrough returns the name the $ref written at pointer in loweringContext's
// document suggests (schemaname.Namer.Through), and "" where it suggests none.
func NameThrough(loweringContext Context, pointer jsontext.Pointer) string {
	return loweringContext.shared.names.Through(loweringContext.DocPointer(pointer))
}

// NameOfDocument returns the hint what is declared at the root of document doc
// of the bindings' table is named by (schemaname.Namer.Document).
func NameOfDocument(loweringContext Context, doc reftable.DocID) string {
	return loweringContext.shared.names.Document(doc)
}

// InDocument returns loweringContext for lowering what document id of the
// bindings' table declares, at that document's own coordinates
// (DocScope): the source's, or another's, whose references are read in
// its scope, whose positions are its own, so each Provenance names it, and
// whose IDs it qualifies. It is the one way to another document, or back to the
// source. It is false, loweringContext unchanged, for a document the compile
// did not read beside the source.
func InDocument(loweringContext Context, id reftable.DocID) (Context, bool) {
	boundDocument, ok := loweringContext.shared.documents[id]
	if !ok {
		return loweringContext, false
	}
	loweringContext.DocScope = siteOf(id, boundDocument)
	return loweringContext, true
}

// InDocumentOf returns loweringContext for reading what at names, in the
// document whose positions its Source records (InDocument), so a site is read
// in its own document and dialect whoever asks. It is false, loweringContext
// unchanged, for a Source no document the compile read records.
func InDocumentOf(loweringContext Context, at ir.Provenance) (Context, bool) {
	id, recorded := loweringContext.shared.bySource[at.Source]
	if !recorded {
		return loweringContext, false
	}
	return InDocument(loweringContext, id)
}

// DynamicAnchor returns what c's document's declarations of the
// $dynamicAnchor name say (reftable.ReferenceTargetTable.DynamicAnchor).
func (c Context) DynamicAnchor(name string) reftable.DynamicAnchor {
	return c.Bindings().Table().DynamicAnchor(c.doc, name)
}

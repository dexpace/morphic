// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package servicectx

import (
	"encoding/json/jsontext"
	"slices"

	soa "github.com/speakeasy-api/openapi/openapi"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/ir"
)

// Context is everything a service lowering may read: the schema lowering's
// context, which it embeds, and what only the service lowerings read beside
// it. New builds one; the zero Context is invalid.
//
// It is a value, as schemactx.Context is, and its maps stay unexported for the
// same reason: a copy shares a map, which an exported one would let a callee
// write through. Of what copies share, only expansion changes an answer: past
// its budget, no $ref resolves.
type Context struct {
	schemactx.Context

	// Doc is the parsed, reference-resolved source document. Lowering reads it
	// and never writes through it.
	Doc *soa.OpenAPI
	// SrcIndex is the source's index within the compile.
	SrcIndex int
	// Grouping selects how operations are grouped into OperationGroups, and
	// GroupingExtension is what GroupByExtension reads. Both arrive as the
	// caller wrote them: the compiler's Options fills an unset one in, and a
	// strategy the operation lowering does not recognize groups by tags, which
	// is what makes the unnormalized zero value harmless.
	Grouping          GroupingStrategy
	GroupingExtension GroupingExtension

	// streaming and binary are the media-type policies, normalized into the
	// sets MediaTypeStreams and MediaTypeBinary answer from, and nil when the
	// caller disabled one.
	streaming, binary map[string]bool

	// loaded is what the load phase resolved with the document that only the
	// service lowerings read. It sits behind one pointer for the reason
	// schemactx.Context's shared state does: every lowering takes a copy.
	loaded *loaded

	// expansion charges each $ref ResolveObjectRef resolves what the declarations its
	// chain names weigh, and each additionalOperations entry what it copies of
	// its path item (ChargeExpansion). Copies share it on purpose: the budget is
	// the run's, so once it is crossed no copy lowers a $ref or such an entry,
	// and the run is refused (ExpansionBudgetDiagnostic).
	expansion *expansion
}

// loaded holds what a service lowering reads of the load phase: the fields
// the path items write beside their $refs (Siblings), each media type written
// as a $ref (MediaTypeUse), every document a reference read beside the
// source, and the rows each document's Encoding Objects are read with. Copies
// share it on purpose: nothing writes it after the load, so no lowering
// changes what another reads.
type loaded struct {
	siblings load.PathItemSiblings
	media    load.MediaTypes
	others   load.ExternalDocuments
	encoding map[reftable.DocID]specrules.EncodingRules
}

// Policy is the caller's choice of how a source is lowered, as the compiler's
// Options resolve it: the schema lowering's, and what only the service
// lowerings honour.
type Policy struct {
	Schema                schemactx.Policy
	Grouping              GroupingStrategy
	GroupingExtension     GroupingExtension
	MaxReferenceExpansion budget.Limit
	StreamingInference    StreamingInference
	BinaryInference       BinaryInference
}

// New derives the context for doc, at srcIndex, under policy. doc must not be
// nil: the compiler lowers only a document its load returned. The streaming and
// binary policies are normalized here so readers cannot disagree about a media
// type.
//
// It is the one place the load phase's document and the schema lowering's
// values meet: what schemactx.New reads of the load is built here.
func New(srcIndex int, doc *load.Document, policy Policy) Context {
	documents, encoding := documentsOf(srcIndex, doc)
	streaming, binary := policy.StreamingInference, policy.BinaryInference
	return Context{
		Context: schemactx.New(schemactx.Inputs{Location: doc.Location, FileResolver: doc.FileResolver, Bindings: doc.Bindings,
			Declares:  refmodel.NewNames(slices.Collect(doc.Doc.Components.GetSchemas().Keys())...),
			Documents: documents, Rules: doc.Dialects, Sources: sourcesOf(doc)}, policy.Schema),
		Doc:               doc.Doc,
		SrcIndex:          srcIndex,
		Grouping:          policy.Grouping,
		GroupingExtension: policy.GroupingExtension,
		streaming:         mediaTypeSet(streaming.Disabled, streaming.MediaTypes, DefaultStreamingMediaTypes()),
		binary:            mediaTypeSet(binary.Disabled, binary.MediaTypes, DefaultBinaryMediaTypes()),
		loaded:            &loaded{siblings: doc.PathItemSiblings, media: doc.MediaTypes, others: doc.ExternalDocuments, encoding: encoding},
		expansion:         newExpansion(policy.MaxReferenceExpansion),
	}
}

// documentsOf returns each document of doc's bindings' table the compile
// read, as a lowering places and names what it reads there, and the rows each
// reads its Encoding Objects with: the source at srcIndex, where the overlay
// is named as the writer of a position it introduced or rewrote, read with its
// own rows, and each other whose name the documents a reference read beside
// the source know (load.ExternalDocuments.Named), at the minor and in the dialect it is
// read in (load.ExternalDocument.RuleSet). Two names one document is read by are two
// entries naming one Document.Sources entry.
func documentsOf(srcIndex int, doc *load.Document) (map[reftable.DocID]schemactx.BoundDocument, map[reftable.DocID]specrules.EncodingRules) {
	documents := map[reftable.DocID]schemactx.BoundDocument{
		reftable.Source: {Place: provenance.DocLocator{Source: srcIndex, Overlay: doc.Overlay.Attribution()}},
	}
	encoding := map[reftable.DocID]specrules.EncodingRules{reftable.Source: doc.RuleSet.Encoding}
	table := doc.Bindings.Table()
	if table == nil {
		return documents, encoding
	}
	for id := range reftable.DocID(table.DocumentCount()) {
		name := table.Document(id).Name
		other, ok := doc.ExternalDocuments.Named(name)
		if !ok || id == reftable.Source {
			continue
		}
		documents[id] = schemactx.BoundDocument{Name: name, Place: provenance.DocLocator{Source: other.Index}, IDs: ids.ForDocument(other.Label)}
		encoding[id] = other.RuleSet.Encoding
	}
	return documents, encoding
}

// sourcesOf returns doc's input files, in the order Provenance.Source indexes
// them: the source being lowered, then the overlay applied to it if there was
// one, then each document a reference read beside it (load.ExternalDocuments).
func sourcesOf(doc *load.Document) []ir.SourceInfo {
	out := []ir.SourceInfo{doc.Source}
	if doc.Overlay.Applied() {
		out = append(out, doc.Overlay.Source())
	}
	for _, other := range doc.ExternalDocuments.List() {
		out = append(out, other.Info)
	}
	return out
}

// InDocument returns serviceContext for lowering what document id of the
// bindings' table declares, at that document's own coordinates
// (schemactx.InDocument), and false, serviceContext unchanged, for a document
// the compile did not read beside the source.
func InDocument(serviceContext Context, id reftable.DocID) (Context, bool) {
	in, ok := schemactx.InDocument(serviceContext.Context, id)
	if !ok {
		return serviceContext, false
	}
	serviceContext.Context = in
	return serviceContext, true
}

// ExpansionBudgetDiagnostic returns the finding refusing the document when the
// copies its $refs and path items made weighed past [Policy.MaxReferenceExpansion], and
// false when they did not. It is meant to be asked once every lowering has
// returned: a copy past the budget lowers nothing, so a crossing after the
// question goes unreported.
func (c Context) ExpansionBudgetDiagnostic() (ir.Diagnostic, bool) {
	return c.expansion.refusal(c.SrcIndex)
}

// ExternalDocumentNamespaces returns how the IDs of what each document a reference read beside
// the source declares name it, in the order Document.Sources lists them: the
// documents whose namespaces the compile declares beside the source's.
func ExternalDocumentNamespaces(serviceContext Context) []ids.DocNamespace {
	others := serviceContext.loaded.others.List()
	out := make([]ids.DocNamespace, 0, len(others))
	for _, other := range others {
		out = append(out, ids.ForDocument(other.Label))
	}
	return out
}

// Siblings returns the fields the load phase modelled beside the document's
// path item $refs (see New). A load.PathItemSiblings only answers questions, so
// handing it out lets no copy of c change what another reads.
func (c Context) Siblings() load.PathItemSiblings {
	return c.loaded.siblings
}

// MediaTypeUse returns the model the load phase built of media, a content
// entry, and whether media is written as a $ref (load.MediaTypes.Use).
func (c Context) MediaTypeUse(media *soa.MediaType) (*refmodel.ReferencedMediaType, bool) {
	return c.loaded.media.Use(media)
}

// EncodingRules returns the Encoding Object's rows an encoding serviceContext
// lowers is read with, those of the document whose content serviceContext
// reads, as serviceContext.SchemaRules returns the Schema Object's: what a part
// takes where its encoding leaves a field unwritten.
func EncodingRules(serviceContext Context) specrules.EncodingRules {
	return serviceContext.loaded.encoding[serviceContext.DocPointer("").Doc]
}

// ResolveObjectRef returns what the entry ref, written at usePtr in serviceContext's
// document, resolves to, with the context its declaration is lowered in and the
// pointer declaring it there: the position the chain of its Reference Object
// ends on, in whichever document (InDocument), as the bindings' table places
// it, or, for an inline entry, serviceContext and usePtr themselves. Past
// [Policy.MaxReferenceExpansion] a $ref resolves to nothing
// ([Context.ExpansionBudgetDiagnostic]).
func ResolveObjectRef[T, S any, R chainable[T, S], P interface {
	*T
	GetRootNode() *yaml.Node
}](serviceContext Context, ref R, usePtr jsontext.Pointer) (*T, Context, jsontext.Pointer) {
	// Past the budget a $ref resolves to nothing without reading its chain,
	// which costs the chain's length at every use and is charged nothing.
	if _, isRef := serviceContext.Bindings().Reference(ref); isRef && ExpansionBudgetExceeded(serviceContext) {
		return nil, serviceContext, usePtr
	}
	use := serviceContext.DocPointer(usePtr)
	obj, decl, hops := refmodel.ResolveObjectAt[T, S](serviceContext.RefScope(), ref, use)
	if obj == nil || decl == use {
		return obj, serviceContext, usePtr
	}
	// The caller lowers a copy of what a $ref's chain names, so each is charged
	// what that weighs. One past the budget resolves to nothing, as an unresolved
	// $ref does, so no caller lowers another copy and none costs anything. An
	// inline entry is not charged here: a path item's own inline parameters are
	// charged where its additionalOperations entries take them
	// (ChargeExpansionAt).
	if !serviceContext.expansion.admit(readingOf(serviceContext, usePtr), P(obj).GetRootNode(), collectRefHopNodes[T, S](ref, hops)...) {
		return nil, serviceContext, usePtr
	}
	there, ok := InDocument(serviceContext, decl.Doc)
	if !ok {
		return nil, serviceContext, usePtr
	}
	return obj, there, decl.Pointer
}

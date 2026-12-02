// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strconv"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// EffectiveDeprecated reports whether a schema of chain
// (SchemaPositionAnnotationSources.Chain) is deprecated. JSON Schema reads a
// location deprecated where any occurrence of the keyword applying to it is
// true, and an occurrence false as one omitted, so no schema of a chain
// withdraws another's.
func EffectiveDeprecated(chain []*statement.Schema) bool {
	return anyFlag(chain, func(notes *statement.Notes) *bool { return notes.Deprecated })
}

// EffectiveVisibility maps readOnly/writeOnly to a lifecycle visibility set
// (docs/ir/properties.md#visibility): readOnly is present in every response
// lifecycle and absent only from requests; writeOnly is create+update. The bool
// reports both flags in force, which no lifecycle satisfies. It is not a
// diagnostic because this reader has no provenance of its own.
//
// Each flag is in force where any schema of chain sets it, as JSON Schema
// reads both (docs/compilers/openapi.md#ref-use-site).
//
// Both in force is contradictory but legal: JSON Schema forbids neither. Read
// as sets they leave nothing, which Visibility{InvisibleInEveryLifecycle: true}
// states, as merge.mergeVisibility answers for the pair spread over two allOf
// entries (GitHub #276).
func EffectiveVisibility(chain []*statement.Schema) (ir.Visibility, bool) {
	readOnly := anyFlag(chain, func(notes *statement.Notes) *bool { return notes.ReadOnly })
	writeOnly := anyFlag(chain, func(notes *statement.Notes) *bool { return notes.WriteOnly })

	switch {
	case readOnly && writeOnly:
		return ir.Visibility{InvisibleInEveryLifecycle: true}, true
	case readOnly:
		return ir.Visibility{Only: []ir.Lifecycle{ir.LifecycleRead, ir.LifecycleDelete, ir.LifecycleQuery}}, false
	case writeOnly:
		return ir.Visibility{Only: []ir.Lifecycle{ir.LifecycleCreate, ir.LifecycleUpdate}}, false
	default:
		return ir.Visibility{}, false
	}
}

// anyFlag reports whether a schema of chain sets the bool field accessor
// extracts. It is the one reading of the boolean annotations JSON Schema
// defines (deprecated, readOnly, writeOnly): each in force where any
// occurrence is true, and false the same as absent.
func anyFlag(chain []*statement.Schema, accessor func(*statement.Notes) *bool) bool {
	return slices.ContainsFunc(chain, func(schema *statement.Schema) bool {
		flag := (*bool)(nil)
		if notes := notesIn(schema); notes != nil {
			flag = accessor(notes)
		}
		return flag != nil && *flag
	})
}

// FillTypeDocs maps a schema's title, description, and externalDocs onto Docs.
// Every field is assigned, never accumulated: a schema declares at most one
// externalDocs, and a pointer read twice (a sub-schema lowered both in place
// and through a $ref that hoists it) must not end up with two copies of it.
func FillTypeDocs(docs *ir.Docs, schema *statement.Schema) {
	notes := notesIn(schema)
	if notes == nil {
		return
	}
	if notes.Title != "" {
		docs.Summary = notes.Title
	}
	if notes.Description != "" {
		docs.Description = notes.Description
	}
	if ed := notes.ExternalDocs; ed != nil {
		docs.ExternalDocs = []ir.Link{{URL: ed.URL, Description: ed.Description}}
	}
}

// FillCarrierDocs fills the ir.Property or ir.Parameter carrying a position
// with the documentation effective there: the title, description and
// externalDocs of chain's farthest schema first, then each nearer one's over
// them, field by field. A bare `$ref` therefore reads all three from the
// referent.
//
// Both ends are deliberate. The use site is the only home a keyword written at
// the position has once the body reduced to a shared node (GitHub #116). The
// referent is the rule docs/compilers/openapi.md#ref-use-site: ref-target
// annotations merge onto the referencing Property/Parameter with use-site
// precedence, uniformly, constraints excepted, while the referent keeps its own
// copy on its node.
func FillCarrierDocs(docs *ir.Docs, chain []*statement.Schema) {
	for _, schema := range slices.Backward(chain) {
		FillTypeDocs(docs, schema)
	}
}

// XMLHints maps an OpenAPI XML object onto ir.XMLHints; an attribute flag
// becomes the "attribute" node type. A field xml leaves unset stays unset, so a
// declared false can override a type's true field by field.
func XMLHints(xml *statement.XML) *ir.XMLHints {
	if xml == nil {
		return nil
	}
	xmlHints := &ir.XMLHints{}
	if xml.Name != nil {
		xmlHints.Name = *xml.Name
	}
	if xml.Namespace != nil {
		xmlHints.Namespace = *xml.Namespace
	}
	if xml.Prefix != nil {
		xmlHints.Prefix = *xml.Prefix
	}
	if xml.Wrapped != nil {
		xmlHints.Wrapped = new(*xml.Wrapped)
	}
	if xml.Attribute != nil {
		xmlHints.Attribute = new(*xml.Attribute)
	}
	return xmlHints
}

// The two site kinds. Declaration is a position that writes a schema of its
// own; Reference is one that points at another and may still annotate the
// pointer.
const (
	Declaration Kind = iota
	Reference
)

const (
	// HomeOwnNode marks a position with no home but a type node: items,
	// additionalProperties, prefixItems, patternProperties, a union branch, a
	// media-type schema, a component, a $ref-hoisted sub-schema. A declaration
	// there hoists an alias rather than lose what it wrote.
	HomeOwnNode Home = iota
	// HomeCarrier marks a position whose caller carries an ir.Property or
	// ir.Parameter that holds the declaration's annotations itself
	// (FillPropertyDetail, fillParamSchema): a model property, a response or
	// part header, an operation parameter. Hoisting there would give one
	// declaration two homes.
	HomeCarrier
)

// Kind distinguishes a position that declares a type from one that
// references another type and may carry annotations of its own.
type Kind int

// SchemaRole is the part a schema plays in a position's conjunction: the
// schema written at the position, or one of its allOf entries. A reader takes
// some keywords from one part and not the other.
type SchemaRole int

// The two parts a schema plays at a position.
const (
	// PositionSchema is the schema written at the position, beside its allOf.
	PositionSchema SchemaRole = iota
	// AllOfEntrySchema is an allOf entry of the schema written at the position.
	AllOfEntrySchema
)

// SchemaPositionAnnotationSources is what a schema position declares: Node is
// the schema written there, FlattenedAllOfEntries the inline allOf entries read
// as written beside it, and Referents, honoured only for a reference site, what a
// use site's annotations fall back to, nearest first.
//
// A SchemaPositionAnnotationSources At builds carries none of either: a
// declaration's annotations bind the position they are written at
// (attachDeclaredAnnotations), and a component that aliases another keeps the
// target's annotations reachable through its Base. A reader that inherits,
// FillPropertyDetail (schema/property.go) or fillParamSchema, builds its own
// SchemaPositionAnnotationSources (schema.UseOf).
type SchemaPositionAnnotationSources struct {
	Kind Kind
	Node *statement.Schema
	// FlattenedAllOfEntries are the entries read as written at Node
	// (docs/compilers/openapi.md#allof-inline-residue).
	FlattenedAllOfEntries []FlattenedAllOfEntry
	// Referents is empty when Kind is Reference but the $ref's chain ends on no
	// schema; refTypeRef is what diagnoses that, not this.
	Referents []*statement.Schema
	// Dialect is what the dialect Node is read in spells otherwise than 2020-12.
	Dialect Dialect
	// Typed says which unevaluated keywords of Node the node it lowered to
	// holds, so no entry keeps them. The zero value keeps each.
	Typed Typed
}

// Typed says which unevaluated keywords of a schema the node it lowered to
// holds (docs/compilers/openapi.md#validation-only).
type Typed struct {
	// Closure says the node holds `unevaluatedProperties: false` as its
	// openness.
	Closure bool
	// CatchAll says it holds an unevaluatedProperties schema as its catch-all.
	CatchAll bool
	// Items says it holds unevaluatedItems as its elements or its rest.
	Items bool
}

// Dialect is what a schema's dialect spells otherwise than JSON Schema
// 2020-12, as the readers here need it: the Identifier keyword
// (specrules.SchemaRules.Identifier), "" for `$id`, whether the identifier is
// IdentifierIgnored, as the drafts before 2019-09 ignore every keyword beside
// a `$ref` (specrules.SchemaRules.IgnoresRefFields), whether it defines
// Dependencies, the drafts' validation-only keyword 2019-09 split in two, and
// whether it reads a ListedTuple, an `items` list whose rest is the
// `additionalItems` beside it, as the drafts before 2020-12 spell a tuple.
type Dialect struct {
	Identifier        string
	IdentifierIgnored bool
	Dependencies      bool
	ListedTuple       bool
}

// FlattenedAllOfEntry is an inline allOf entry and where it is written, so what
// it declares is read, and reported, at its own pointer, in its own dialect.
type FlattenedAllOfEntry struct {
	Node *statement.Schema
	At   jsontext.Pointer
	// Dependencies says the dialect Node is written in defines `dependencies`
	// (Dialect.Dependencies), which an entry naming its own may, whatever the
	// position's.
	Dependencies bool
	// Beside says Node is the position's own schema, read beside the inline
	// allOf entry its node is built from: what it writes stands before that
	// entry's, as the keywords beside an allOf do before an entry's.
	Beside bool
}

// Chain returns what speaks for the site, nearest first: its own schema, its
// folded entries, then the referents a reference site falls back to.
func (st SchemaPositionAnnotationSources) Chain() []*statement.Schema {
	chain := make([]*statement.Schema, 0, 1+len(st.FlattenedAllOfEntries)+len(st.Referents))
	chain = append(chain, st.Node)
	for _, foldedAllOfEntry := range st.FlattenedAllOfEntries {
		chain = append(chain, foldedAllOfEntry.Node)
	}
	if st.Kind == Declaration {
		return chain // a declaration has no target to fall back to
	}
	return append(chain, st.Referents...)
}

// At builds the site for js, a reference site's without its Referents (see
// SchemaPositionAnnotationSources).
//
// A schema whose $ref is present but empty ({$ref: ""}) is a declaration, not a
// reference site: an empty ref resolves nowhere, so its Text is empty.
//
// At trusts its caller that js is the schema at the position being modeled.
func At(js *statement.Statement) SchemaPositionAnnotationSources {
	schemaPositionAnnotationSources := SchemaPositionAnnotationSources{Kind: Declaration}
	if js == nil || js.Truth != statement.Stated {
		return schemaPositionAnnotationSources
	}
	schemaPositionAnnotationSources.Node = js.Schema
	if js.Ref != nil && js.Ref.Text != "" {
		schemaPositionAnnotationSources.Kind = Reference
	}
	return schemaPositionAnnotationSources
}

// Home names where the annotations a schema position declares are
// kept. It is what decides whether a position that lowered to a shared node
// hoists one of its own, so the two homes can never both hold the same
// declaration (GitHub #116).
type Home int

// The readers below consume a SchemaPositionAnnotationSources the caller
// supplies rather than resolving one themselves, since obtaining a referent is
// reference resolution — walk work. SchemaPositionAnnotationSources.Referents
// holds each hop of the $ref's chain, nearest first.

// Set is everything a site's annotations yield, before any of it is
// attached to a carrier.
//
// The readers produce a value; the caller decides what its carrier can hold. A
// Parameter has no XML field and a TypeCommon has no Required, so the shape of
// the write differs per carrier while the reading does not.
type Set struct {
	Docs       ir.Docs
	Deprecated bool
	// Sensitive is a redaction the site or its referent asks for
	// (DeclaresRedaction). A type node holds it as Sensitive, and a property or
	// a parameter as Secret.
	Sensitive bool
	XML       *ir.XMLHints
	Examples  []ir.Example
	Unmodeled ir.Unmodeled
	// FlattenedEntries are what each flattened entry keeps, apart from what the
	// site's own schema keeps (Unmodeled).
	FlattenedEntries []FlattenedEntryKept
	Unpreserved      []ir.Provenance
}

// redactionFormat is the one format OpenAPI defines that names no shape: its
// format table gives it as a hint to obscure the value.
const redactionFormat = "password"

// DeclaresRedaction reports whether schema asks for its value to be redacted,
// by writing `format: password`. It is honoured whatever type schema declares:
// the table lists it for strings, but hiding a value no one needed hidden is
// the safe reading. It is an annotation rather than a (type, format) pairing,
// so the shape a position lowers to is read without it.
func DeclaresRedaction(schema *statement.Schema) bool {
	return schema != nil && schema.Format != nil && schema.Format.Name == redactionFormat
}

// Read reads every site-local annotation at st: what its schema writes at
// pointer, and what each flattened entry writes at its own
// (Set.FlattenedEntries), each keeping what its schema writes as written flat,
// for the node's pending keeps to settle with the other conjuncts of the node
// (PendingKeeps). A flattened entry's unevaluated keywords fold nowhere
// (schema.foldKey): the entry, kept whole, is their one record.
//
// This is the one place the site-versus-referent choice is made, so no
// position attaching annotations makes it apart.
func Read(st SchemaPositionAnnotationSources, pointer jsontext.Pointer, doc provenance.Doc) (Set, KeptReports) {
	out, reports := readLocal(st.Node, pointer, doc, PositionSchema, st.Dialect, st.Typed)
	for _, foldedAllOfEntry := range st.FlattenedAllOfEntries {
		foldedEntry, foldedEntryReports := readLocal(foldedAllOfEntry.Node, foldedAllOfEntry.At, doc, AllOfEntrySchema, Dialect{Dependencies: foldedAllOfEntry.Dependencies}, Typed{})
		out.Unpreserved = append(out.Unpreserved, foldedEntry.Unpreserved...)
		if out.XML == nil {
			out.XML = foldedEntry.XML
		}
		if len(out.Examples) == 0 {
			out.Examples = foldedEntry.Examples
		}
		out.FlattenedEntries = append(out.FlattenedEntries, FlattenedEntryKept{At: foldedAllOfEntry.At, Unmodeled: foldedEntry.Unmodeled, Reports: foldedEntryReports})
	}
	chain := st.Chain()
	FillCarrierDocs(&out.Docs, chain)
	out.Deprecated = EffectiveDeprecated(chain)
	out.Sensitive = slices.ContainsFunc(chain, DeclaresRedaction)
	return out, reports
}

// ReadKeeps reports whether Read, reading schema as a declaration's own schema
// in dialect, with no folded entry, referent or closure, keeps anything of it
// that only a node holds: a doc, a deprecation, a redaction, XML hints, an
// example or an Unmodeled entry. It asks Read itself, as a cheap necessary
// condition a caller checks before building a node to judge what it holds:
// answering false where that node would hold something drops it, a defect
// tests catch, while answering true where it holds nothing costs only that
// build, so XML hints count however empty.
func ReadKeeps(schema *statement.Schema, dialect Dialect) bool {
	set, _ := Read(SchemaPositionAnnotationSources{Kind: Declaration, Node: schema, Dialect: dialect}, "", provenance.Doc{})
	if set.Deprecated || set.Sensitive || set.XML != nil {
		return true
	}
	if set.Docs.Summary != "" || set.Docs.Description != "" || len(set.Docs.ExternalDocs) > 0 {
		return true
	}
	return len(set.Examples) > 0 || len(set.Unmodeled) > 0
}

// FlattenedEntryKept is what one flattened entry of a site keeps verbatim,
// written at At, and the reports of its reading, each paired with the key of
// the entry it reports.
type FlattenedEntryKept struct {
	At        jsontext.Pointer
	Unmodeled ir.Unmodeled
	Reports   KeptReports
}

// readLocal reads what schema, written at pointer, says of the position alone:
// the annotations no use inherits. role says whether schema is the schema
// written at the position or a folded allOf entry, whose dialect keywords,
// discriminator and unevaluated keywords no fold reads and whose residue keeps
// them, dialect is what its dialect spells otherwise
// (SchemaPositionAnnotationSources.Dialect), and typed is
// SchemaPositionAnnotationSources.Typed.
func readLocal(schema *statement.Schema, pointer jsontext.Pointer, doc provenance.Doc, role SchemaRole, dialect Dialect, typed Typed) (Set, KeptReports) {
	var out Set
	out.XML = XMLHints(schema.XML())

	examples, exDiags := schemaExamplesAt(schema, pointer, doc)
	out.Examples = examples

	ext, extDiags := SchemaExtensions(extensionsIn(schema), doc, pointer, "")
	sub, subReports := subObjectKeys(schema, out.XML, pointer, doc, role == PositionSchema)
	kept, unpreserved, keptReports := unmodeledAt(schema, pointer, doc, role, dialect, typed)

	reports := slices.Concat(ReportsOf("", exDiags...), ReportsOf("", extDiags...), subReports, keptReports)
	out.Unmodeled = MergeUnmodeled(MergeUnmodeled(ext, sub), kept)
	out.Unpreserved = unpreserved
	return out, reports
}

// subObjectKeys collects what a schema's xml, discriminator and externalDocs
// declare that reaches no IR field: the x-* they carry and the keys the
// specification defines for none of them. None of those IR types holds an
// Unmodeled map, so the entries ride on the schema's node, keyed apart by the
// keyword each was written under. The census is graded as an OpenAPI object's,
// not a schema keyword's. It first reads the XML object's nodeType into hints
// (applyNodeType). discriminator says whether schema's discriminator is read.
// An object schema does not write is not asked, so a schema writing none costs
// nothing.
func subObjectKeys(schema *statement.Schema, hints *ir.XMLHints, pointer jsontext.Pointer, doc provenance.Doc, discriminator bool) (ir.Unmodeled, KeptReports) {
	var out ir.Unmodeled
	var reports KeptReports
	keep := func(keyword string, unknown []string, node *yaml.Node, ext []statement.Extension, taken []string) {
		owner := pointer + ids.Ptr(keyword)
		kept, extDiags := SchemaExtensions(ext, doc, owner, keyword)
		out = MergeUnmodeled(out, kept)
		reports = append(reports, ReportsOf("", extDiags...)...)
		reports = append(reports, UnknownKeysNamed(&out, unknown, node, doc, owner, keyword, taken...)...)
	}
	if xml := schema.XML(); xml != nil {
		taken, xmlReports := applyNodeType(&out, hints, xml, doc, pointer+ids.Ptr("xml"))
		reports = append(reports, xmlReports...)
		keep("xml", xml.Unknown, xml.Node, xml.Extensions, taken)
	}
	if discriminator {
		kept, keptReports := DiscriminatorKeys(schema, pointer, doc)
		out = MergeUnmodeled(out, kept)
		reports = append(reports, keptReports...)
	}
	if externalDocs := schema.ExternalDocs(); externalDocs != nil {
		keep("externalDocs", externalDocs.Unknown, externalDocs.Node, externalDocs.Extensions, nil)
	}
	return out, reports
}

// DiscriminatorKeys returns what the discriminator schema writes, at pointer,
// declares that reaches no IR field, as Read keeps a site's own schema's: the
// x-* it carries and the keys the specification does not define for it. A node
// holding the discriminator of a schema written elsewhere, an allOf entry whose
// union stands at the entry's position, keeps them so.
func DiscriminatorKeys(schema *statement.Schema, pointer jsontext.Pointer, doc provenance.Doc) (ir.Unmodeled, KeptReports) {
	discriminator := schema.Discriminator()
	if discriminator == nil {
		return nil, nil
	}
	owner := pointer + ids.Ptr("discriminator")
	out, diags := SchemaExtensions(discriminator.Extensions, doc, owner, "discriminator")
	return out, append(ReportsOf("", diags...), UnknownKeysNamed(&out, discriminator.Unknown, discriminator.Node, doc, owner, "discriminator")...)
}

// applyNodeType places the nodeType the XML object xml writes on hints, which
// the parser's model has no field for (GitHub #615), and returns the keys it
// read for the census to leave alone. It reads at every version, as load
// reports the field below 3.2 (diag.LaterVersionConstruct). A non-empty value
// outside the five the specification defines is kept verbatim on unmodeled
// instead, as nothing else may fill XMLHints.NodeType. An attribute flag the
// nodeType contradicts, which 3.2 forbids writing beside it, is kept verbatim
// on unmodeled rather than placed, so the hints never name two kinds of node.
func applyNodeType(unmodeled *ir.Unmodeled, hints *ir.XMLHints, xml *statement.XML, doc provenance.Doc, owner jsontext.Pointer) ([]string, KeptReports) {
	nodeType, read, diags := TakeString(unmodeled, xml.Node, "nodeType", definedNodeType, doc, owner, "xml")
	reports := ReportsOf(EntryKey("xml", "nodeType"), diags...)
	if !read {
		return nil, reports
	}
	if nodeType == "" {
		return []string{"nodeType"}, reports
	}
	if xml.Attribute != nil && *xml.Attribute != (nodeType == "attribute") {
		hints.Attribute = nil
		at := doc.At(owner + ids.Ptr("attribute"))
		key := EntryKey("xml", "attribute")
		PreserveInto(unmodeled, key, ir.RawValue(strconv.FormatBool(*xml.Attribute)), ir.ReasonDegradedLowering, at)
		reports = append(reports, ReportsOf(key, diag.Newf(ir.SeverityWarning, diag.DegradedConstruct, at,
			"attribute contradicts nodeType %q, which replaces it; nodeType is placed and attribute "+
				"kept verbatim under Unmodeled", nodeType))...)
	}
	hints.NodeType = nodeType
	return []string{"nodeType"}, reports
}

// definedNodeType reports whether v is a node type OpenAPI 3.2 defines, the
// domain ir.XMLHints.NodeType holds.
func definedNodeType(typeName string) bool {
	switch typeName {
	case "element", "attribute", "text", "cdata", "none":
		return true
	}
	return false
}

// unmodeledAt collects every keyword a site declares that the IR keeps verbatim
// instead of modelling, each under the reason saying which it is
// (docs/ir/unmodeled.md#reasons): validation logic the IR draws a boundary
// against (docs/ir/boundaries.md#validation-only-constructs), and JSON Schema
// resource/dialect metadata the IR excludes on purpose. role and typed are
// readLocal's.
//
// The content vocabulary is not read here even though it is data with an IR
// home: whether contentEncoding, contentMediaType and contentSchema reached
// ir.Encoding depends on what the position lowered to, which only the schema
// package can answer — schema.recordUnplacedContent asks the node that was
// built rather than the keyword that was written.
func unmodeledAt(schema *statement.Schema, pointer jsontext.Pointer, doc provenance.Doc, role SchemaRole, dialect Dialect,
	typed Typed,
) (ir.Unmodeled, []ir.Provenance, KeptReports) {
	vOnly, unpreserved, reports := validationOnlyAt(schema, pointer, doc, dialect, role, typed)
	if role != PositionSchema {
		return vOnly, unpreserved, reports
	}
	kept, dialectReports := dialectAt(schema, pointer, doc, dialect)
	return MergeUnmodeled(vOnly, kept), unpreserved, append(reports, dialectReports...)
}

// dialectKeywords are the JSON Schema resource and dialect keywords the IR
// excludes on purpose. It identifies every type by a synthetic ID derived from
// its source pointer rather than by `$id` (docs/ir/identity.md), and describes
// one API surface rather than a JSON Schema resource graph, so it has no
// dialect axis for `$schema`/`$vocabulary` to land on and none is coming —
// ReasonOutOfScope rather than ReasonNoIRHome (docs/ir/unmodeled.md#reasons).
//
// `$id` is kept and read besides, where docs/compilers/openapi.md#references
// reads one, as the identifier and base URI a $ref resolves against, and
// `$schema` as the dialect a schema it roots is read in.
var dialectKeywords = [...]string{"$id", "$schema", "$vocabulary"}

// DialectKeyword reports whether keyword is one of the JSON Schema resource and
// dialect keywords the IR keeps out of scope (dialectKeywords).
func DialectKeyword(keyword string) bool { return slices.Contains(dialectKeywords[:], keyword) }

// dialectRead is what keyword, one of dialectKeywords or draft 4's `id`, is
// read for beyond being kept, its schema's dialect reading its identifier as
// dialect says: an identifier for reference resolution alone, and for nothing
// where the dialect ignores it, or spells it `id` and keyword is `$id`;
// $schema for the dialect of a schema resource it roots
// (docs/compilers/openapi.md#dialect-keywords); and $vocabulary for nothing.
// The words hold at every site, as the reader cannot tell a root: a $schema
// rooting no resource, or in a 3.0 document, chooses nothing.
func dialectRead(keyword string, dialect Dialect) string {
	switch {
	case keyword == "$id" && dialect.Identifier == "id":
		return "is read for nothing, as this schema's dialect spells an identifier id"
	case (keyword == "$id" || keyword == "id") && dialect.IdentifierIgnored:
		return "is read for nothing, as this schema's dialect ignores the keywords beside a $ref"
	case keyword == "$id", keyword == "id":
		return "is read only for reference resolution"
	case keyword == "$schema":
		return "is read only where it roots a schema resource of a 3.1 or 3.2 document, to choose " +
			"that resource's dialect, never for reference resolution"
	default:
		return "is not honoured for reference resolution"
	}
}

// dialectAt keeps each dialect keyword schema declares verbatim and announces
// it, so the exclusion is visible in the output rather than only in this
// comment: those dialectKeywords names, and draft 4's `id` where dialect says
// schema is read in a dialect spelling its identifier so.
func dialectAt(schema *statement.Schema, pointer jsontext.Pointer, doc provenance.Doc, dialect Dialect) (ir.Unmodeled, KeptReports) {
	var unmodeled ir.Unmodeled
	var reports KeptReports
	if dialect.Identifier == "id" {
		reports = append(reports, ReportsOf(EntryKey("", "id"), KeepDialectKeyword(&unmodeled, schema, "id", pointer, doc, dialect)...)...)
	}
	for _, keyword := range dialectKeywords {
		reports = append(reports, ReportsOf(EntryKey("", keyword), KeepDialectKeyword(&unmodeled, schema, keyword, pointer, doc, dialect)...)...)
	}
	return unmodeled, reports
}

// KeepDialectKeyword keeps keyword, one of dialectKeywords or draft 4's `id`,
// verbatim on unmodeled where schema, the schema at pointer, writes it, out of
// scope, and announces it at the keyword, as dialectAt does for each one a site
// writes.
func KeepDialectKeyword(unmodeled *ir.Unmodeled, schema *statement.Schema, keyword string, pointer jsontext.Pointer,
	doc provenance.Doc, dialect Dialect,
) []ir.Diagnostic {
	kept, diags := PreserveSchemaKeyword(unmodeled, schema, keyword, ir.ReasonOutOfScope, pointer, doc)
	if !kept {
		return diags
	}
	return append(diags, diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, doc.At(pointer+ids.Ptr(keyword)),
		"%s identifies or configures a JSON Schema resource rather than describing data; "+
			"the IR models no such axis, so it is kept verbatim under Unmodeled and %s", keyword,
		dialectRead(keyword, dialect)))
}

// schemaExamplesAt reads a schema's example and examples keywords.
//
// Site-only: an example written beside a $ref describes the position, never the
// referent, which is the class of annotation the $ref-sibling defect broke.
func schemaExamplesAt(schema *statement.Schema, pointer jsontext.Pointer, doc provenance.Doc) ([]ir.Example, []ir.Diagnostic) {
	var out []ir.Example
	var diags []ir.Diagnostic
	add := func(node *yaml.Node, seg ...string) {
		var exDiags []ir.Diagnostic
		out, exDiags = AppendExample(out, ir.Example{}, node, doc, pointer, seg...)
		diags = append(diags, exDiags...)
	}
	notes := notesIn(schema)
	if notes == nil {
		return out, diags
	}
	if notes.Example != nil {
		add(notes.Example, "example")
	}
	for i, node := range notes.Examples {
		add(node, "examples", strconv.Itoa(i))
	}
	return out, diags
}

// AppendExample converts node into proto's value and appends the result to out.
// An unconvertible node is skipped and yields a warning diagnostic for the
// caller to record: an example is an annotation, not a structural hole, so
// losing it is fine as long as it is not silent. proto carries the annotations
// around the value (name, summary, description); base and seg locate the node,
// joined into a pointer only on the failure path.
func AppendExample(out []ir.Example, proto ir.Example, node *yaml.Node,
	doc provenance.Doc, base jsontext.Pointer, seg ...string,
) ([]ir.Example, []ir.Diagnostic) {
	result, err := value.FromNode(node)
	if err != nil {
		return out, []ir.Diagnostic{diag.Newf(ir.SeverityWarning, diag.DegradedConstruct,
			doc.At(base+ids.Ptr(seg...)), "example: %s", err.Error())}
	}
	proto.Value = &result
	return append(out, proto), nil
}

// String renders k by name; an assertion failure or test diff over a bare
// Kind would otherwise print the underlying int (0 or 1).
func (k Kind) String() string {
	switch k {
	case Declaration:
		return "Declaration"
	case Reference:
		return "Reference"
	default:
		return fmt.Sprintf("Kind(%d)", int(k))
	}
}

// notesIn returns what schema says of itself, nil for none. It steps past a
// nil schema, not a nil slot, and is no method of statement.Schema since it
// and extensionsIn together would take that type toward the method cap.
func notesIn(schema *statement.Schema) *statement.Notes {
	if schema == nil {
		return nil
	}
	return schema.Notes
}

// extensionsIn returns the extensions schema writes, nil for none. It steps
// past a nil schema, as notesIn does, and is a function for the same reason.
func extensionsIn(schema *statement.Schema) []statement.Extension {
	if schema == nil {
		return nil
	}
	return schema.Extensions
}

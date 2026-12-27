// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// besideRefOutcome is how a format or content keyword written on a conjunct
// beside one $ref to a scalar lowers, read as its flat twin, the keyword over
// the target's JSON type, reads it (docs/compilers/openapi.md#allof-refinement;
// GitHub #2426).
type besideRefOutcome interface {
	besideRefOutcome()
}

// besideRefNone marks a conjunction writing no such keyword.
type besideRefNone struct{}

// besideRefRestricts marks a keyword selecting no primitive of its own:
// the position restricts the reference, carrying the twin's Encoding.
type besideRefRestricts struct{}

// besideRefConjunctIsPrincipal marks a format selecting a primitive narrower
// than the target's root, or a contentEncoding beside a root read from the
// text: the conjunct writing it is the principal, the $ref kept.
type besideRefConjunctIsPrincipal struct{}

// besideRefRestates marks a format the target's root already is, or lies
// within: it says nothing.
type besideRefRestates struct{}

// besideRefKept marks a keyword kept as written beside any use: the
// target carries an Encoding of another name, or the format selects a
// primitive neither within nor wider than the target's.
type besideRefKept struct{}

func (besideRefNone) besideRefOutcome()                {}
func (besideRefRestricts) besideRefOutcome()           {}
func (besideRefConjunctIsPrincipal) besideRefOutcome() {}
func (besideRefRestates) besideRefOutcome()            {}
func (besideRefKept) besideRefOutcome()                {}

// keywordBesideRef is the reading of a format, or the content vocabulary,
// written beside a conjunction's one $ref to a scalar: the conjunct writing
// the format or contentEncoding, else contentMediaType, and where it is among
// the conjuncts; the conjunct writing contentMediaType or contentSchema where
// another, and where it is; where the $ref is, the target's JSON type and the
// schema of its chain writing those two (scalarRoot.media), what the flat twin
// lowers to, the outcome, and whether the $ref's chain lands on more than
// maxScalarChainNodes schemas, which leaves the keyword unread against the
// scalar it ends on.
type keywordBesideRef struct {
	outcome        besideRefOutcome
	conjunctSchema *schemaast.Schema // conjunct writing the chosen format, contentEncoding, or contentMediaType
	media          *schemaast.Schema
	chainMedia     *schemaast.Schema
	jsonType       schemaast.JSONSchemaTypeName
	flatShape      scalarShape
	conjunctAt     unmodeled.ConjunctIndex
	mediaAt        unmodeled.ConjunctIndex
	refAt          unmodeled.ConjunctIndex
	cut            bool
}

// writes reports whether schema writes a keyword r reads: it is the conjunct,
// or the conjunct writing contentMediaType or contentSchema.
func (r keywordBesideRef) writes(schema *schemaast.Schema) bool {
	return schema != nil && (schema == r.conjunctSchema || schema == r.media)
}

// consumes reports whether the outcome reads key, a keyword schema writes, as
// said: the conjunct's keyword where it restricts the reference or restates it.
func (r keywordBesideRef) consumes(schema *schemaast.Schema, key string) bool {
	if !r.writes(schema) {
		return false
	}
	switch r.outcome.(type) {
	case besideRefRestricts, besideRefRestates:
		return key == "format" || slices.Contains(contentKeywords, key)
	case besideRefNone, besideRefConjunctIsPrincipal, besideRefKept:
	default:
	}
	return false
}

// principalAt returns where the conjunct the position lowers from is among the
// conjuncts: the conjunct where it is chosen, else the $ref.
func (r keywordBesideRef) principalAt() unmodeled.ConjunctIndex {
	if _, ok := r.outcome.(besideRefConjunctIsPrincipal); ok {
		return r.conjunctAt
	}
	return r.refAt
}

// scalarRoot is what a chain of $refs ends on, read as the lowering roots it:
// the JSON type, the primitive the chain is rooted at, whether the chain
// carries an Encoding and the name it carries, its nearest one, the nearest
// schema of the chain writing contentMediaType or contentSchema, nil for
// none, and whether it ends on an enum rather than a scalar.
type scalarRoot struct {
	media    *schemaast.Schema
	jsonType schemaast.JSONSchemaTypeName
	root     ir.PrimitiveKind
	encoding string
	carries  bool
	enum     bool
}

// chainNodeConjuncts is a conjunction holding one $ref beside conjuncts that
// write nothing of a shape but a type naming one kind: where that $ref is, each
// type a conjunct names, and the conjuncts writing a format, a contentEncoding
// and contentMediaType or contentSchema, each by one conjunct at most, with
// where each is among the conjuncts, read only where it is written. A hop
// writes a format beside none of the content vocabulary (chainNodeConjunctsOf);
// a target holding no $ref may (conjoinedRoot).
type chainNodeConjuncts struct {
	ref        *schemaast.NormalizedSchema
	format     *schemaast.Schema
	encoding   *schemaast.Schema
	media      *schemaast.Schema
	types      []schemaast.JSONSchemaTypeName
	refAt      unmodeled.ConjunctIndex
	formatAt   unmodeled.ConjunctIndex
	encodingAt unmodeled.ConjunctIndex
	mediaAt    unmodeled.ConjunctIndex
}

// conjunctSchema returns the conjunct whose keyword decides the reading, the
// format's, else contentEncoding's, else the content vocabulary's, and where it
// is among the conjuncts, nil where none writes one.
func (l chainNodeConjuncts) conjunctSchema() (*schemaast.Schema, unmodeled.ConjunctIndex) {
	switch {
	case l.format != nil:
		return l.format, l.formatAt
	case l.encoding != nil:
		return l.encoding, l.encodingAt
	default:
		return l.media, l.mediaAt
	}
}

// encodingName returns the contentEncoding the conjuncts write, "" for none.
func (l chainNodeConjuncts) encodingName() string {
	if l.encoding == nil {
		return ""
	}
	return l.encoding.StringKeywords().ContentEncoding
}

// besideRefsOfRun keys the run's store of the readings of keywords beside a
// $ref.
type besideRefsOfRun struct{}

// besideRefStore is what a run has read of keywords beside a $ref: each
// position's reading, and what the chain from each hop or end it walked
// reaches.
type besideRefStore struct {
	read  map[*schemaast.Schema]keywordBesideRef
	roots map[*schemaast.Schema]chainedRoot
}

// besideRefsOf returns the run's store.
func besideRefsOf(loweringContext schemactx.Context) *besideRefStore {
	return schemactx.Memoize(loweringContext, besideRefsOfRun{}, func() *besideRefStore {
		return &besideRefStore{read: map[*schemaast.Schema]keywordBesideRef{}, roots: map[*schemaast.Schema]chainedRoot{}}
	})
}

// besideRefOf returns how schema's conjunction reads a format or content
// keyword written beside its one $ref to a scalar (keywordBesideRef), read
// once a run, and the zero reading where it writes no such conjunction.
func besideRefOf(loweringContext schemactx.Context, schema *schemaast.Schema) keywordBesideRef {
	if !writesConjuncts(schema) {
		return keywordBesideRef{outcome: besideRefNone{}}
	}
	store := besideRefsOf(loweringContext)
	if read, ok := store.read[schema]; ok {
		return read
	}
	read := readBesideRef(loweringContext, schema)
	store.read[schema] = read
	return read
}

// readBesideRef reads what besideRefOf remembers. The target is read through
// its chain of $refs and the hops writing beside them, which no bound of an
// admission's read cuts, so a long chain follows the same outcome, up to
// maxScalarChainNodes schemas.
func readBesideRef(loweringContext schemactx.Context, schema *schemaast.Schema) keywordBesideRef {
	chainNode, ok := chainNodeConjunctsOf(loweringContext, schema)
	conjunctSchema, _ := chainNode.conjunctSchema()
	if !ok || conjunctSchema == nil {
		return keywordBesideRef{outcome: besideRefNone{}}
	}
	target, within := scalarChainOf(loweringContext, chainNode.ref)
	if !within {
		return keywordBesideRef{outcome: besideRefNone{}, conjunctSchema: conjunctSchema, cut: true}
	}
	if !target.ok || !chainNode.typesWithin(target.root.jsonType) {
		return keywordBesideRef{outcome: besideRefNone{}}
	}
	return chainNode.read(target.root)
}

// scalarChainPastBound returns the error schema, written at pointer, draws
// where the chain of $refs beside whose one $ref it writes a format or content
// keyword lands on more than maxScalarChainNodes schemas
// (keywordBesideRef.cut): the keyword is then not read against the scalar the
// chain ends on.
func scalarChainPastBound(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	if !besideRefOf(loweringContext, schema).cut {
		return nil
	}
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.BudgetExceeded, pointer,
		"the chain of $refs beside which this schema writes a format or content keyword lands on more than %d schemas, "+
			"past which the keyword is not read against the scalar the chain ends on", maxScalarChainNodes)}
}

// chainNodeConjunctsOf reads schema's flattened conjunction as
// chainNodeConjuncts, and false where it holds no $ref, scalarConjunctsOf reads
// none, or a format is written beside the content vocabulary.
func chainNodeConjunctsOf(loweringContext schemactx.Context, schema *schemaast.Schema) (chainNodeConjuncts, bool) {
	chainNode, ok := scalarConjunctsOf(loweringContext, schema)
	return chainNode, ok && chainNode.ref != nil && !chainNode.formatBesideContent()
}

// formatBesideContent reports whether the conjuncts write a format and any of
// the content vocabulary, on one conjunct or several.
func (l chainNodeConjuncts) formatBesideContent() bool {
	return l.format != nil && (l.encoding != nil || l.media != nil)
}

// scalarConjunctsOf reads schema's flattened conjunction as chainNodeConjuncts,
// and false where it holds more than one $ref, a boolean `false`, an allOf
// nested past the flattening depth, or a conjunct writing more.
func scalarConjunctsOf(loweringContext schemactx.Context, schema *schemaast.Schema) (chainNodeConjuncts, bool) {
	var chainNode chainNodeConjuncts
	if !chainNode.take(schema, unmodeled.BesideAllOf) {
		return chainNodeConjuncts{}, false
	}
	for i, entry := range allOfEntries(loweringContext, schema, "").entries {
		switch {
		case entry.capped || entry.schema.Form.IsFalseSchema():
			return chainNodeConjuncts{}, false
		case entry.schema.Form != schemaast.FormObject:
		case entry.schema.Ref != nil && chainNode.ref != nil:
			return chainNodeConjuncts{}, false
		case entry.schema.Ref != nil:
			chainNode.ref, chainNode.refAt = entry.schema, unmodeled.EntryConjunct(i)
		case !chainNode.take(entry.schema.Schema, unmodeled.EntryConjunct(i)):
			return chainNodeConjuncts{}, false
		}
	}
	return chainNode, true
}

// conjoinedRoot returns the scalar schema, whose conjunction l reads, lowers
// to as its flat twin does where it holds no $ref: the one kind its conjuncts
// name, rooted where the format one writes selects beside the content
// vocabulary the others write, each read off the conjunct writing it; and
// false where it holds a $ref or they name no kind, several, an object or an
// array.
func (l chainNodeConjuncts) conjoinedRoot(schema *schemaast.Schema) (scalarRoot, bool) {
	if l.ref != nil || len(l.types) == 0 || !l.typesWithin(l.types[0]) || l.types[0] == schemaast.KindObject || l.types[0] == schemaast.KindArray {
		return scalarRoot{}, false
	}
	format := ""
	if l.format != nil {
		format = writtenFormat(l.format)
	}
	content := cmp.Or(l.encoding, l.media, l.format, schema)
	return rootOfConjuncts(content, format, l.media, l.types[0]), true
}

// take reads schema, a conjunct but the $ref, at at among the conjuncts: it
// writes no union, dynamic reference, value set or shape keyword, a type
// naming one kind alone where it writes one, and a format, a contentEncoding
// or contentMediaType with contentSchema no other conjunct writes where it
// writes one.
func (l *chainNodeConjuncts) take(schema *schemaast.Schema, at unmodeled.ConjunctIndex) bool {
	if declaresUnion(schema) || declaresDynamicRef(schema) || slices.ContainsFunc(siblingKeywords(schema), func(key string) bool {
		return key != "type" && key != "allOf"
	}) {
		return false
	}
	if writesType(schema) {
		if len(effectiveTypes(schema)) != 1 {
			return false
		}
		l.types = append(l.types, effectiveTypes(schema)[0])
	}
	text := schema.StringKeywords()
	format, encoding, media := writtenFormat(schema) != "", text.ContentEncoding != "", text.ContentMediaType != "" || written(text.ContentSchema)
	if format && l.format != nil || encoding && l.encoding != nil || media && l.media != nil {
		return false
	}
	if format {
		l.format, l.formatAt = schema, at
	}
	if encoding {
		l.encoding, l.encodingAt = schema, at
	}
	if media {
		l.media, l.mediaAt = schema, at
	}
	return true
}

// typesWithin reports whether every type the conjuncts name is jsonType.
func (l chainNodeConjuncts) typesWithin(jsonType schemaast.JSONSchemaTypeName) bool {
	return !slices.ContainsFunc(l.types, func(named schemaast.JSONSchemaTypeName) bool { return named != jsonType })
}

// read returns how the conjunct's keyword reads beside a $ref to target.
func (l chainNodeConjuncts) read(target scalarRoot) keywordBesideRef {
	conjunctSchema, conjunctAt := l.conjunctSchema()
	out := keywordBesideRef{conjunctSchema: conjunctSchema, conjunctAt: conjunctAt, refAt: l.refAt, jsonType: target.jsonType, chainMedia: target.media}
	if l.media != conjunctSchema {
		out.media, out.mediaAt = l.media, l.mediaAt
	}
	if target.enum {
		out.flatShape = scalarShape{base: target.root, format: writtenFormat(conjunctSchema)}
		out.outcome = enumOutcome(target, conjunctSchema, scalarShapeOf(conjunctSchema, target.jsonType, writtenFormat(conjunctSchema)))
		return out
	}
	out.flatShape = scalarShapeOf(conjunctSchema, target.jsonType, writtenFormat(conjunctSchema))
	if l.format == nil {
		out.outcome = contentOutcome(target, l.encodingName())
		return out
	}
	out.outcome = formatOutcome(target, out.flatShape)
	return out
}

// enumOutcome is how the keyword conjunct writes reads beside a $ref to target,
// an enum, whose flat twin lowers to flatShape: a format selecting no primitive
// of its own restricts the reference with an Encoding naming it, as it
// restricts one to a scalar, so the enum's members stay the target's alone,
// unless a hop nearer the enum carries an Encoding, which one of the same name
// restates and one of another keeps beside it. A format selecting a primitive
// no use of the enum is rooted at is kept, as is the content vocabulary, as at
// any use.
func enumOutcome(target scalarRoot, conjunctSchema *schemaast.Schema, flatShape scalarShape) besideRefOutcome {
	switch {
	case declaresContentVocabulary(conjunctSchema):
		return besideRefNone{}
	case !flatShape.selectsNoPrimitive(target.jsonType):
		return besideRefKept{}
	case !target.carries:
		return besideRefRestricts{}
	case target.encoding == writtenFormat(conjunctSchema):
		return besideRefRestates{}
	default:
		return besideRefKept{}
	}
}

// contentOutcome is how the content vocabulary, content its contentEncoding,
// reads beside a $ref to target, as its flat twin, the vocabulary over the
// target, reads: a contentEncoding of another name over a root read from the
// text makes the string that encoding's text, its conjunct chosen; otherwise a
// restriction, unless target carries an Encoding naming another encoding,
// where it is kept, and none beside a root no string is, which takes no
// content.
func contentOutcome(target scalarRoot, content string) besideRefOutcome {
	switch {
	case target.jsonType != schemaast.KindString:
		return besideRefNone{}
	case encodesTextRoot(target, content):
		return besideRefConjunctIsPrincipal{}
	case target.carries && target.encoding != "" && target.encoding != content:
		return besideRefKept{}
	default:
		return besideRefRestricts{}
	}
}

// encodesTextRoot reports whether content, a contentEncoding, written beside a
// $ref to target, a string's root, makes the string that encoding's text where
// the root is a value read from the text: no plain string or bytes, and no
// Encoding of content's own name that the root carries, which it restates.
func encodesTextRoot(target scalarRoot, content string) bool {
	if content == "" || target.root == ir.PrimitiveString || target.root == ir.PrimitiveBytes {
		return false
	}
	return !target.carries || target.encoding != content
}

// selectsNoPrimitive reports whether s, the flat twin of a format over
// jsonType, selects no primitive of its own: it is the type's plain primitive,
// travelling as itself.
func (s scalarShape) selectsNoPrimitive(jsonType schemaast.JSONSchemaTypeName) bool {
	return s.base == baseForType(jsonType) && s.wire == nil
}

// formatOutcome is how a format whose flat twin lowers to flatShape reads
// beside a $ref to target (docs/compilers/openapi.md#allof-refinement):
// selecting no primitive of its own, it restricts the reference where target
// carries no Encoding, restates the one of its own name and is kept beside
// another; selecting the target's root, or one wider than a format root, it
// says nothing; one narrower, or another over a plain root, is chosen; any
// other is kept.
func formatOutcome(target scalarRoot, flatShape scalarShape) besideRefOutcome {
	plain := baseForType(target.jsonType)
	switch {
	case flatShape.selectsNoPrimitive(target.jsonType) && target.carries:
		if target.encoding == flatShape.format {
			return besideRefRestates{}
		}
		return besideRefKept{}
	case flatShape.selectsNoPrimitive(target.jsonType):
		return besideRefRestricts{}
	case flatShape.base == target.root:
		return besideRefRestates{}
	case target.root == plain, typeformat.Relate(flatShape.base, target.root) == typeformat.ANarrower:
		return besideRefConjunctIsPrincipal{}
	case typeformat.Relate(target.root, flatShape.base) == typeformat.ANarrower:
		return besideRefRestates{}
	default:
		return besideRefKept{}
	}
}

// maxScalarChainNodes bounds the schemas a chain of $refs to a scalar target
// may land on, its hops and its end, for a keyword beside its first $ref to
// read it (scalarChainOf), as the compiler bounds nesting at 1024: an
// admission's bounds do not cut the chain, and each hop's reading is kept
// once a run, so the reads of a document's chains are linear in their hops
// together.
const maxScalarChainNodes = 1024

// chainedRoot is a hop's reading kept once a run: the scalar its chain ends
// on, whether it ends on one, and the schemas its chain lands on from it,
// itself included, which a chain through it counts against
// maxScalarChainNodes.
type chainedRoot struct {
	root      scalarRoot
	nodeCount int
	ok        bool
}

// scalarChainOf returns what the chain of $refs from ref reaches: the scalar it
// ends on, read through each hop writing a conjunction of one $ref
// (chainNodeConjunctsOf), and not ok where it ends on anything else, lands
// nowhere or closes a loop; and false where it lands on more than
// maxScalarChainNodes schemas, counted whole, so no other reading decides where
// it is cut. A hop's keyword moves the root or the Encoding (readChainNodes).
// The walk goes forward to the first schema the run has read, then reads back,
// each schema once a run.
func scalarChainOf(loweringContext schemactx.Context, ref *schemaast.NormalizedSchema) (chainedRoot, bool) {
	store := besideRefsOf(loweringContext).roots
	var chainNodes []*schemaast.Schema
	seen := map[*schemaast.Schema]bool{}
	for schemaStatement := ref; len(chainNodes) < maxScalarChainNodes; {
		end, ok := runEnd(loweringContext, schemaStatement)
		if !ok || end.Form != schemaast.FormObject || seen[end.Schema] {
			return readChainNodes(loweringContext, store, chainNodes, chainedRoot{}), true
		}
		if read, known := store[end.Schema]; known {
			return readChainNodes(loweringContext, store, chainNodes, read), len(chainNodes)+read.nodeCount <= maxScalarChainNodes
		}
		seen[end.Schema] = true
		if !writesConjuncts(end.Schema) {
			root, ok := scalarRootOf(end.Schema)
			store[end.Schema] = chainedRoot{root: root, nodeCount: 1, ok: ok}
			return readChainNodes(loweringContext, store, chainNodes, store[end.Schema]), true
		}
		chainNode, ok := scalarConjunctsOf(loweringContext, end.Schema)
		if !ok || chainNode.ref == nil || chainNode.formatBesideContent() {
			root, scalar := chainNode.conjoinedRoot(end.Schema)
			store[end.Schema] = chainedRoot{root: root, nodeCount: 1, ok: ok && scalar}
			return readChainNodes(loweringContext, store, chainNodes, store[end.Schema]), true
		}
		chainNodes = append(chainNodes, end.Schema)
		schemaStatement = chainNode.ref
	}
	return chainedRoot{}, false
}

// readChainNodes reads hops, each writing one $ref to the next and the last to
// what read says its chain reaches, back from the last, keeping each one's
// reading in store, and returns the first's: each hop's types within the
// root's, a restriction carrying its Encoding and a chosen format rooting
// it at its primitive, and the schemas from it counted.
func readChainNodes(loweringContext schemactx.Context, store map[*schemaast.Schema]chainedRoot, chainNodes []*schemaast.Schema, read chainedRoot) chainedRoot {
	count := read.nodeCount
	for _, schema := range slices.Backward(chainNodes) {
		chainNode, _ := chainNodeConjunctsOf(loweringContext, schema)
		count++
		read = chainNodeOver(chainNode, read)
		read.nodeCount = count
		store[schema] = read
	}
	return read
}

// chainNodeOver returns what the chain from chainNode reaches, read being what
// its $ref's chain does.
func chainNodeOver(chainNode chainNodeConjuncts, read chainedRoot) chainedRoot {
	if !read.ok || !chainNode.typesWithin(read.root.jsonType) {
		return chainedRoot{}
	}
	if conjunctSchema, _ := chainNode.conjunctSchema(); conjunctSchema == nil {
		return read
	}
	over := chainNode.read(read.root)
	switch over.outcome.(type) {
	case besideRefRestricts:
		read.root.encoding, read.root.carries = restrictionName(over), true
		read.root.media = over.mediaConjunct()
	case besideRefConjunctIsPrincipal:
		if chainNode.format == nil {
			read.root.root, read.root.encoding, read.root.carries = ir.PrimitiveString, restrictionName(over), true
			read.root.media = over.mediaConjunct()
			break
		}
		read.root.root, read.root.encoding, read.root.carries = over.flatShape.base, over.flatShape.format, !over.flatShape.shared
	case besideRefNone, besideRefRestates, besideRefKept:
	default:
	}
	return read
}

// mediaConjunct returns the schema whose contentMediaType and contentSchema a
// restriction or a chosen contentEncoding beside the $ref carries: the
// conjunct writing them, else the nearest schema of the target's chain, nil
// for none.
func (r keywordBesideRef) mediaConjunct() *schemaast.Schema {
	switch {
	case r.media != nil:
		return r.media
	case r.conjunctSchema != nil && writesMedia(r.conjunctSchema):
		return r.conjunctSchema
	default:
		return r.chainMedia
	}
}

// writesMedia reports whether schema writes contentMediaType or contentSchema.
func writesMedia(schema *schemaast.Schema) bool {
	text := schema.StringKeywords()
	return text.ContentMediaType != "" || written(text.ContentSchema)
}

// restrictionName is the name the Encoding a restriction carries holds: its
// conjunct's contentEncoding, else the format.
func restrictionName(read keywordBesideRef) string {
	if content := read.conjunctSchema.StringKeywords().ContentEncoding; content != "" {
		return content
	}
	return read.flatShape.format
}

// scalarRootOf returns the scalar schema, ending a chain of $refs, lowers to:
// one writing a type naming one primitive kind and nothing of a shape, value
// set or union beside it, rooted where its type and format select, carrying
// the Encoding its Scalar holds where it is no shared primitive; or the enum of
// such a type writing nothing else of a shape (enumRootOf).
func scalarRootOf(schema *schemaast.Schema) (scalarRoot, bool) {
	types := effectiveTypes(schema)
	if len(types) != 1 || types[0] == schemaast.KindObject || types[0] == schemaast.KindArray ||
		declaresUnion(schema) || declaresDynamicRef(schema) {
		return scalarRoot{}, false
	}
	switch keywords := siblingKeywords(schema); {
	case slices.Equal(keywords, []string{"enum", "type"}):
		return enumRootOf(schema, types[0])
	case !slices.Equal(keywords, []string{"type"}):
		return scalarRoot{}, false
	}
	return rootOfShape(schema, types[0]), true
}

// rootOfShape returns the root a scalar of jsonType that schema writes, with
// its format and content vocabulary, is (rootOfConjuncts).
func rootOfShape(schema *schemaast.Schema, jsonType schemaast.JSONSchemaTypeName) scalarRoot {
	var media *schemaast.Schema
	if writesMedia(schema) {
		media = schema
	}
	return rootOfConjuncts(schema, writtenFormat(schema), media, jsonType)
}

// rootOfConjuncts returns the root a scalar of jsonType is, its format given
// and content writing its contentEncoding, or else the rest of its content
// vocabulary, as scalarShapeOf reads them: where its type and format select,
// carrying the Encoding its Scalar holds where it is no shared primitive, and
// media, the schema writing contentMediaType or contentSchema, nil for none,
// for a type that takes them.
func rootOfConjuncts(content *schemaast.Schema, format string, media *schemaast.Schema, jsonType schemaast.JSONSchemaTypeName) scalarRoot {
	shape := scalarShapeOf(content, jsonType, format)
	root := scalarRoot{jsonType: jsonType, root: shape.base, carries: !shape.shared}
	if media != nil && takesContent(kindsOfTypeNameOrAny(jsonType)) {
		root.media = media
	}
	if root.carries {
		root.encoding = shape.format
		if encoding := content.StringKeywords().ContentEncoding; encoding != "" && takesContent(kindsOfTypeNameOrAny(jsonType)) {
			root.encoding = encoding
		}
	}
	return root
}

// enumRootOf returns the root a chain ending on schema, an enum of jsonType,
// reads: the enum, beside whose reference a format carries an Encoding naming
// it (enumOutcome), its members read nowhere, so no bound on reading them cuts
// it. One writing a format or the content vocabulary of its own, which an Enum
// holds no field for, is none, and a keyword beside it is kept as at any use
// (docs/compilers/openapi.md#allof-refinement).
func enumRootOf(schema *schemaast.Schema, jsonType schemaast.JSONSchemaTypeName) (scalarRoot, bool) {
	if schema.FormatName() != "" || declaresContentVocabulary(schema) {
		return scalarRoot{}, false
	}
	return scalarRoot{jsonType: jsonType, root: baseForType(jsonType), enum: true}, true
}

// besideRefDecision returns the decision on schema, whose conjuncts, comp's
// as admissionReader read them, write a format or content keyword beside one
// $ref to a scalar (besideRefOf), and false where they write none. The $ref is
// the principal, or the conjunct writing a format it chooses, read as its flat
// twin, the $ref then kept as a passed-over conjunct; on both sides of a bound of
// the read alike, as the chain's root is read whole.
func besideRefDecision(loweringContext schemactx.Context, schema *schemaast.Schema, entryCount int, conjuncts []conjunct) (refinementDecision, bool) {
	read := besideRefOf(loweringContext, schema)
	if _, none := read.outcome.(besideRefNone); none {
		return nil, false
	}
	at := slices.IndexFunc(conjuncts, func(conjunct conjunct) bool { return conjunct.entryIndex == read.principalAt() })
	if at < 0 {
		return nil, false
	}
	refChoiceReasons := make([]refChoiceReason, entryCount)
	if _, chosen := read.outcome.(besideRefConjunctIsPrincipal); chosen {
		refOffset, _ := read.refAt.Entry()
		refChoiceReasons[refOffset] = refChoiceReasonBesideConjunct(read)
		conjuncts[at].read = flatSpellingRead(conjuncts[at].read, read)
	}
	admittedTogether := conjuncts[0].read
	for _, conjunct := range conjuncts[1:] {
		admittedTogether = admittedTogether.and(conjunct.read)
	}
	principal := &conjuncts[at]
	refined := refinement{refChoiceReasons: refChoiceReasons, admittedTogether: admittedTogether, loweredAdmits: loweredAdmitsOf(loweringContext, schema, principal), besideRef: read}
	refAt, readsThrough := readThrough(conjuncts, principal)
	out := refinedDecision{refinement: refined, principal: new(principal.entryIndex)}
	if readsThrough {
		out.ref = new(refAt)
	}
	return out, true
}

// refChoiceReasonBesideConjunct returns how the $ref a chosen conjunct passed
// over fared: beside a format narrowing its target's root, or beside a
// contentEncoding making the string the text its root is read from.
func refChoiceReasonBesideConjunct(read keywordBesideRef) refChoiceReason {
	if declaresContentVocabulary(read.conjunctSchema) {
		return refContentEncodesText
	}
	return refFormatNarrows
}

// flatSpellingRead is what a chosen conjunct's conjunct, read as admitted,
// admits as its flat twin does: the kinds of the target's JSON type, null as it
// reads it, held to the format the twin's primitive is where it writes one.
func flatSpellingRead(read admitted, beside keywordBesideRef) admitted {
	read.kinds &= kindsOfTypeName(beside.jsonType) | kindNull
	format := writtenFormat(beside.conjunctSchema)
	if format == "" {
		return read
	}
	primitive, listed := typeformat.Lookup(string(beside.jsonType) + "/" + format)
	read.forms = []scalarForm{{conjunctSchema: beside.conjunctSchema, spelled: format, primitive: primitive, listed: listed}}
	return read
}

// flatSpellingTypeOf returns the type schema, the principal, lowers by as its
// flat twin: the target's JSON type where schema is the chosen format's
// conjunct writing no type, and "" for any other.
func (r keywordBesideRef) flatSpellingTypeOf(schema *schemaast.Schema) schemaast.JSONSchemaTypeName {
	if _, chosen := r.outcome.(besideRefConjunctIsPrincipal); !chosen || schema != r.conjunctSchema || writesType(schema) {
		return ""
	}
	return r.jsonType
}

// typingOfFlatSpelling returns typed, a schema's own typing, or, where it
// names no type and flatSpellingType does, the type it names
// (nodePlacement.flatSpellingType).
func typingOfFlatSpelling(typed typing, flatSpellingType schemaast.JSONSchemaTypeName) typing {
	if flatSpellingType == "" || !typed.top() {
		return typed
	}
	return typing{types: []schemaast.JSONSchemaTypeName{flatSpellingType}, by: byType}
}

// restrictionEncoding returns the Encoding schema, written at pointer,
// restricts its reference with (besideRefRestricts), built as the flat twin's
// is (scalarEncoding): named by the conjunct, its media type and content
// schema, lowered at depth, those the conjuncts write, else the target's
// chain's (mediaConjunct); nil for none. A format is written beside none of the
// content vocabulary, so no name of the one is kept for the other's.
func restrictionEncoding(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer,
) (*ir.Encoding, []ir.Diagnostic) {
	read := besideRefOf(loweringContext, schema)
	if _, restricts := read.outcome.(besideRefRestricts); !restricts {
		return nil, nil
	}
	if !takesContent(kindsOfTypeNameOrAny(read.jsonType)) {
		return &ir.Encoding{Name: read.flatShape.format}, nil
	}
	encoding := &ir.Encoding{Name: restrictionName(read)}
	media := read.mediaConjunct()
	if media == nil {
		return encoding, nil
	}
	writing := contentWriting{media: annotation.FlattenedAllOfEntry{Node: media}, chained: media == read.chainMedia}
	switch media {
	case read.media:
		writing.media.At = conjunctPointer(loweringContext, schema, pointer, read.mediaAt)
	case read.conjunctSchema:
		writing.media.At = conjunctPointer(loweringContext, schema, pointer, read.conjunctAt)
	default:
	}
	content, diags := writing.contentSchema(loweringContext, types, depth)
	encoding.MediaType, encoding.Schema = media.StringKeywords().ContentMediaType, content
	return encoding, diags
}

// conjunctPointer returns where the conjunct of schema, written at pointer, at
// at among its conjuncts is written: pointer for unmodeled.BesideAllOf, the
// position's own keywords, else where its flattened entry is.
func conjunctPointer(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, at unmodeled.ConjunctIndex) jsontext.Pointer {
	i, isEntry := at.Entry()
	if !isEntry {
		return pointer
	}
	return allOfEntries(loweringContext, schema, pointer).entries[i].pointer
}

// chosenEncodingMedia returns the schema of the target's chain writing
// contentMediaType or contentSchema that a contentEncoding chosen beside the
// $ref reads where no conjunct writes them, as its flat twin reads the
// target's, nil where none does or the reading chooses no contentEncoding.
func (r keywordBesideRef) chosenEncodingMedia() *schemaast.Schema {
	if _, chosen := r.outcome.(besideRefConjunctIsPrincipal); !chosen || r.conjunctSchema == nil || writtenFormat(r.conjunctSchema) != "" {
		return nil
	}
	return r.chainMedia
}

// readsContentOf reports whether the content vocabulary schema writes is read
// beside the reference rather than kept as content no node holds: schema
// writes it as a conjunct whose restriction carries it, or keeps it as a
// keyword beside a target carrying an Encoding of another name (keptContent).
func (r keywordBesideRef) readsContentOf(schema *schemaast.Schema) bool {
	if !r.writes(schema) || !declaresContentVocabulary(schema) {
		return false
	}
	switch r.outcome.(type) {
	case besideRefRestricts, besideRefKept:
		return true
	case besideRefNone, besideRefConjunctIsPrincipal, besideRefRestates:
	default:
	}
	return false
}

// keptContent returns the content keywords schema, the position, writes that
// it keeps beside a target carrying an Encoding of another name, as a format
// written there is kept, where it writes them as its own keywords.
func (r keywordBesideRef) keptContent(schema *schemaast.Schema) []string {
	if _, kept := r.outcome.(besideRefKept); !kept || !r.writes(schema) {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(contentKeywords), func(key string) bool { return !hasKey(schema, key) })
}

// keepsContentOf reports whether the content vocabulary schema, a conjunct,
// writes is kept beside a target carrying an Encoding of another name, so
// it is reported as a kept format is, not as content no shape holds.
func (r keywordBesideRef) keepsContentOf(schema *schemaast.Schema) bool {
	_, kept := r.outcome.(besideRefKept)
	return kept && r.writes(schema) && declaresContentVocabulary(schema)
}

// restrictedUse interns at pointer the Scalar over target carrying encoding,
// the Encoding the schema written there restricts the reference with, as the
// flat twin's Scalar carries it, for a position whose carrier holds what else
// it declares, and returns the use of it, which keeps what target says of null.
func restrictedUse(loweringContext schemactx.Context, types *compilerkit.TypeInterner, target ir.TypeRef, pointer jsontext.Pointer, encoding *ir.Encoding) ir.TypeRef {
	out := target
	out.Target = internNode(loweringContext, types, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		alias := aliasHolding(common, nil, target)
		alias.Encoding = encoding
		return alias, 0
	}).id
	return out
}

// RestrictionContentEncoding returns the contentEncoding a conjunct writes
// beside schema's $ref to a string that restricts the reference with it
// (besideRefRestricts), which the node schema lowers to carries, and "" where
// none does: a reader of what that node carries reads it there, as it reads
// what the schema deciding it writes (DecidingSchema) otherwise.
func RestrictionContentEncoding(loweringContext schemactx.Context, schema *schemaast.Schema) string {
	read := besideRefOf(loweringContext, schema)
	if _, restricts := read.outcome.(besideRefRestricts); !restricts {
		return ""
	}
	return read.conjunctSchema.StringKeywords().ContentEncoding
}

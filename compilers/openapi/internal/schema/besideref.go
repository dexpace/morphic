// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// besideRefOutcome is how a format or content keyword written on a conjunct
// beside one $ref to a scalar lowers, read as its flat twin, the keyword over
// the target's JSON type, reads it (docs/compilers/openapi.md#allof-refinement).
type besideRefOutcome uint8

const (
	// besideRefNone marks a conjunction writing no such keyword.
	besideRefNone besideRefOutcome = iota
	// besideRefRestricts marks a keyword selecting no primitive of its own:
	// the position restricts the reference, carrying the twin's Encoding.
	besideRefRestricts
	// besideRefWriterIsPrincipal marks a format selecting a primitive narrower than
	// the target's root, or a contentEncoding beside a root read from the text: the
	// conjunct writing it is the principal, the $ref kept.
	besideRefWriterIsPrincipal
	// besideRefRestates marks a format the target's root already is, or lies
	// within: it says nothing.
	besideRefRestates
	// besideRefKept marks a keyword kept as written beside any use: the
	// target carries an Encoding of another name, or the format selects a
	// primitive neither within nor wider than the target's.
	besideRefKept
)

// keywordBesideRef is the reading of a format, or the content vocabulary,
// written beside a conjunction's one $ref to a scalar: the conjunct writing
// the format or contentEncoding, else contentMediaType, and where it is among
// the conjuncts; the conjunct writing contentMediaType or contentSchema where
// another, and where it is; where the $ref is, the target's JSON type and the
// schema of its chain writing those two (scalarRoot.media), what the flat twin
// lowers to, the outcome, and whether the $ref's chain lands on more than
// maxScalarChainLinks schemas, which leaves the keyword unread against the
// scalar it ends on.
type keywordBesideRef struct {
	writer     *statement.Schema
	media      *statement.Schema
	chainMedia *statement.Schema
	jsonType   statement.JSONSchemaTypeName
	flatShape  scalarShape
	writerAt   annotation.ConjunctIndex
	mediaAt    annotation.ConjunctIndex
	refAt      annotation.ConjunctIndex
	outcome    besideRefOutcome
	cut        bool
}

// writes reports whether schema writes a keyword r reads: it is the writer,
// or the conjunct writing contentMediaType or contentSchema.
func (r keywordBesideRef) writes(schema *statement.Schema) bool {
	return schema != nil && (schema == r.writer || schema == r.media)
}

// consumes reports whether the outcome reads key, a keyword schema writes, as
// said: the writer's keyword where it restricts the reference or restates it.
func (r keywordBesideRef) consumes(schema *statement.Schema, key string) bool {
	if !r.writes(schema) || r.outcome != besideRefRestricts && r.outcome != besideRefRestates {
		return false
	}
	return key == "format" || slices.Contains(contentKeywords, key)
}

// principalAt returns where the conjunct the position lowers from is among the
// conjuncts: the writer where it is elected, else the $ref.
func (r keywordBesideRef) principalAt() annotation.ConjunctIndex {
	if r.outcome == besideRefWriterIsPrincipal {
		return r.writerAt
	}
	return r.refAt
}

// scalarRoot is what a chain of $refs ends on, read as the lowering roots it:
// the JSON type, the primitive the chain is rooted at, whether the chain
// carries an Encoding and the name it carries, its nearest one, the nearest
// schema of the chain writing contentMediaType or contentSchema, nil for
// none, and whether it ends on an enum rather than a scalar.
type scalarRoot struct {
	media    *statement.Schema
	jsonType statement.JSONSchemaTypeName
	root     ir.PrimitiveKind
	encoding string
	carries  bool
	enum     bool
}

// linkConjuncts is a conjunction holding one $ref beside conjuncts that write
// nothing of a shape but a type naming one kind: where that $ref is, each type
// a conjunct names, and the conjuncts writing a format, a contentEncoding and
// contentMediaType or contentSchema, each by one conjunct at most, with where
// each is among the conjuncts, read only where it is written. A link writes a
// format beside none of the content vocabulary (linkConjunctsOf); a target
// holding no $ref may (conjoinedRoot).
type linkConjuncts struct {
	ref        *statement.Statement
	format     *statement.Schema
	encoding   *statement.Schema
	media      *statement.Schema
	types      []statement.JSONSchemaTypeName
	refAt      annotation.ConjunctIndex
	formatAt   annotation.ConjunctIndex
	encodingAt annotation.ConjunctIndex
	mediaAt    annotation.ConjunctIndex
}

// writer returns the conjunct whose keyword decides the reading, the format's,
// else contentEncoding's, else the content vocabulary's, and where it is among
// the conjuncts, nil where none writes one.
func (l linkConjuncts) writer() (*statement.Schema, annotation.ConjunctIndex) {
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
func (l linkConjuncts) encodingName() string {
	if l.encoding == nil {
		return ""
	}
	return l.encoding.TextKeywords().ContentEncoding
}

// besideRefsOfRun keys the run's store of the readings of keywords beside a
// $ref.
type besideRefsOfRun struct{}

// besideRefStore is what a run has read of keywords beside a $ref: each
// position's reading, and what the chain from each link or end it walked
// reaches.
type besideRefStore struct {
	read  map[*statement.Schema]keywordBesideRef
	roots map[*statement.Schema]chainedRoot
}

// besideRefsOf returns the run's store.
func besideRefsOf(loweringContext lowering.Ctx) *besideRefStore {
	return lowering.ReadOncePerRun(loweringContext, besideRefsOfRun{}, func() *besideRefStore {
		return &besideRefStore{read: map[*statement.Schema]keywordBesideRef{}, roots: map[*statement.Schema]chainedRoot{}}
	})
}

// besideRefOf returns how schema's conjunction reads a format or content
// keyword written beside its one $ref to a scalar (keywordBesideRef), read
// once a run, and the zero reading where it writes no such conjunction.
func besideRefOf(loweringContext lowering.Ctx, schema *statement.Schema) keywordBesideRef {
	if !writesConjuncts(schema) {
		return keywordBesideRef{}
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
// its chain of $refs and the links writing beside them, which no bound of an
// admission's read cuts, so a long chain follows the same outcome, up to
// maxScalarChainLinks schemas.
func readBesideRef(loweringContext lowering.Ctx, schema *statement.Schema) keywordBesideRef {
	link, ok := linkConjunctsOf(loweringContext, schema)
	writer, _ := link.writer()
	if !ok || writer == nil {
		return keywordBesideRef{}
	}
	target, within := scalarChainOf(loweringContext, link.ref)
	if !within {
		return keywordBesideRef{writer: writer, cut: true}
	}
	if !target.ok || !link.typesWithin(target.root.jsonType) {
		return keywordBesideRef{}
	}
	return link.read(target.root)
}

// scalarChainPastBound returns the error schema, written at pointer, draws
// where the chain of $refs beside whose one $ref it writes a format or content
// keyword lands on more than maxScalarChainLinks schemas
// (keywordBesideRef.cut): the keyword is then not read against the scalar the
// chain ends on.
func scalarChainPastBound(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	if !besideRefOf(loweringContext, schema).cut {
		return nil
	}
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.BudgetExceeded, pointer,
		"the chain of $refs beside which this schema writes a format or content keyword lands on more than %d schemas, "+
			"past which the keyword is not read against the scalar the chain ends on", maxScalarChainLinks)}
}

// linkConjunctsOf reads schema's flattened conjunction as linkConjuncts, and
// false where it holds no $ref, scalarConjunctsOf reads none, or a format is
// written beside the content vocabulary.
func linkConjunctsOf(loweringContext lowering.Ctx, schema *statement.Schema) (linkConjuncts, bool) {
	link, ok := scalarConjunctsOf(loweringContext, schema)
	return link, ok && link.ref != nil && !link.formatBesideContent()
}

// formatBesideContent reports whether the conjuncts write a format and any of
// the content vocabulary, on one conjunct or several.
func (l linkConjuncts) formatBesideContent() bool {
	return l.format != nil && (l.encoding != nil || l.media != nil)
}

// scalarConjunctsOf reads schema's flattened conjunction as linkConjuncts, and false
// where it holds more than one $ref, a boolean `false`, an allOf nested past
// the flattening depth, or a conjunct writing more.
func scalarConjunctsOf(loweringContext lowering.Ctx, schema *statement.Schema) (linkConjuncts, bool) {
	var link linkConjuncts
	if !link.take(schema, annotation.BesideAllOf) {
		return linkConjuncts{}, false
	}
	for i, entry := range allOfEntries(loweringContext, schema, "").entries {
		switch {
		case entry.capped || entry.schema.Truth.ReadsFalse():
			return linkConjuncts{}, false
		case entry.schema.Truth != statement.Stated:
		case entry.schema.Ref != nil && link.ref != nil:
			return linkConjuncts{}, false
		case entry.schema.Ref != nil:
			link.ref, link.refAt = entry.schema, annotation.ConjunctIndex(i)
		case !link.take(entry.schema.Schema, annotation.ConjunctIndex(i)):
			return linkConjuncts{}, false
		}
	}
	return link, true
}

// conjoinedRoot returns the scalar schema, whose conjunction l reads, lowers
// to as its flat twin does where it holds no $ref: the one kind its conjuncts
// name, rooted where the format one writes selects beside the content
// vocabulary the others write, each read off the conjunct writing it; and
// false where it holds a $ref or they name no kind, several, an object or an
// array.
func (l linkConjuncts) conjoinedRoot(schema *statement.Schema) (scalarRoot, bool) {
	if l.ref != nil || len(l.types) == 0 || !l.typesWithin(l.types[0]) || l.types[0] == statement.KindObject || l.types[0] == statement.KindArray {
		return scalarRoot{}, false
	}
	format := ""
	if l.format != nil {
		format = writtenFormat(l.format)
	}
	content := cmp.Or(l.encoding, l.media, l.format, schema)
	return rootOfWriters(content, format, l.media, l.types[0]), true
}

// take reads schema, a conjunct but the $ref, at at among the conjuncts: it
// writes no union, dynamic reference, value set or shape keyword, a type
// naming one kind alone where it writes one, and a format, a contentEncoding
// or contentMediaType with contentSchema no other conjunct writes where it
// writes one.
func (l *linkConjuncts) take(schema *statement.Schema, at annotation.ConjunctIndex) bool {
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
	text := schema.TextKeywords()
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
func (l linkConjuncts) typesWithin(jsonType statement.JSONSchemaTypeName) bool {
	return !slices.ContainsFunc(l.types, func(named statement.JSONSchemaTypeName) bool { return named != jsonType })
}

// read returns how the writer's keyword reads beside a $ref to target.
func (l linkConjuncts) read(target scalarRoot) keywordBesideRef {
	writer, writerAt := l.writer()
	out := keywordBesideRef{writer: writer, writerAt: writerAt, refAt: l.refAt, jsonType: target.jsonType, chainMedia: target.media}
	if l.media != writer {
		out.media, out.mediaAt = l.media, l.mediaAt
	}
	if target.enum {
		out.flatShape = scalarShape{base: target.root, format: writtenFormat(writer)}
		out.outcome = enumOutcome(target, writer, scalarShapeOf(writer, target.jsonType, writtenFormat(writer)))
		return out
	}
	out.flatShape = scalarShapeOf(writer, target.jsonType, writtenFormat(writer))
	if l.format == nil {
		out.outcome = contentOutcome(target, l.encodingName())
		return out
	}
	out.outcome = formatOutcome(target, out.flatShape)
	return out
}

// enumOutcome is how the keyword writer writes reads beside a $ref to target,
// an enum, whose flat twin lowers to flatShape: a format selecting no primitive
// of its own restricts the reference with an Encoding naming it, as it
// restricts one to a scalar, so the enum's members stay the target's alone,
// unless a link nearer the enum carries an Encoding, which one of the same name
// restates and one of another keeps beside it. A format selecting a primitive
// no use of the enum is rooted at is kept, as is the content vocabulary, as at
// any use.
func enumOutcome(target scalarRoot, writer *statement.Schema, flatShape scalarShape) besideRefOutcome {
	switch {
	case declaresContentVocabulary(writer):
		return besideRefNone
	case !flatShape.selectsNoPrimitive(target.jsonType):
		return besideRefKept
	case !target.carries:
		return besideRefRestricts
	case target.encoding == writtenFormat(writer):
		return besideRefRestates
	default:
		return besideRefKept
	}
}

// contentOutcome is how the content vocabulary, content its contentEncoding,
// reads beside a $ref to target, as its flat twin, the vocabulary over the
// target, reads: a contentEncoding of another name over a root read from the
// text makes the string that encoding's text, its writer elected; otherwise a
// restriction, unless target carries an Encoding naming another encoding,
// where it is kept, and none beside a root no string is, which takes no
// content.
func contentOutcome(target scalarRoot, content string) besideRefOutcome {
	switch {
	case target.jsonType != statement.KindString:
		return besideRefNone
	case encodesTextRoot(target, content):
		return besideRefWriterIsPrincipal
	case target.carries && target.encoding != "" && target.encoding != content:
		return besideRefKept
	default:
		return besideRefRestricts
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
func (s scalarShape) selectsNoPrimitive(jsonType statement.JSONSchemaTypeName) bool {
	return s.base == baseForType(jsonType) && s.wire == nil
}

// formatOutcome is how a format whose flat twin lowers to flatShape reads
// beside a $ref to target (docs/compilers/openapi.md#allof-refinement):
// selecting no primitive of its own, it restricts the reference where target
// carries no Encoding, restates the one of its own name and is kept beside
// another; selecting the target's root, or one wider than a format root, it
// says nothing; one narrower, or another over a plain root, is elected; any
// other is kept.
func formatOutcome(target scalarRoot, flatShape scalarShape) besideRefOutcome {
	plain := baseForType(target.jsonType)
	switch {
	case flatShape.selectsNoPrimitive(target.jsonType) && target.carries:
		if target.encoding == flatShape.format {
			return besideRefRestates
		}
		return besideRefKept
	case flatShape.selectsNoPrimitive(target.jsonType):
		return besideRefRestricts
	case flatShape.base == target.root:
		return besideRefRestates
	case target.root == plain, typeformat.Relate(flatShape.base, target.root) == typeformat.ANarrower:
		return besideRefWriterIsPrincipal
	case typeformat.Relate(target.root, flatShape.base) == typeformat.ANarrower:
		return besideRefRestates
	default:
		return besideRefKept
	}
}

// maxScalarChainLinks bounds the schemas a chain of $refs to a scalar target
// may land on, its links and its end, for a keyword beside its first $ref to
// read it (scalarChainOf), as the compiler bounds nesting at 1024: an
// admission's bounds do not cut the chain, and each link's reading is kept
// once a run, so the reads of a document's chains are linear in their links
// together.
const maxScalarChainLinks = 1024

// chainedRoot is a link's reading kept once a run: the scalar its chain ends
// on, whether it ends on one, and the schemas its chain lands on from it,
// itself included, which a chain through it counts against
// maxScalarChainLinks.
type chainedRoot struct {
	root  scalarRoot
	links int
	ok    bool
}

// scalarChainOf returns what the chain of $refs from ref reaches: the scalar
// it ends on, read through each link writing a conjunction of one $ref
// (linkConjunctsOf), and not ok where it ends on anything else, lands nowhere
// or closes a loop; and false where it lands on more than maxScalarChainLinks
// schemas, counted whole, so no other reading decides where it is cut. A
// link's keyword moves the root or the Encoding (readLinks). The walk goes
// forward to the first schema the run has read, then reads back, each schema
// once a run.
func scalarChainOf(loweringContext lowering.Ctx, ref *statement.Statement) (chainedRoot, bool) {
	store := besideRefsOf(loweringContext).roots
	var links []*statement.Schema
	seen := map[*statement.Schema]bool{}
	for schemaStatement := ref; len(links) < maxScalarChainLinks; {
		end, ok := runEnd(loweringContext, schemaStatement)
		if !ok || end.Truth != statement.Stated || seen[end.Schema] {
			return readLinks(loweringContext, store, links, chainedRoot{}), true
		}
		if read, known := store[end.Schema]; known {
			return readLinks(loweringContext, store, links, read), len(links)+read.links <= maxScalarChainLinks
		}
		seen[end.Schema] = true
		if !writesConjuncts(end.Schema) {
			root, ok := scalarRootOf(end.Schema)
			store[end.Schema] = chainedRoot{root: root, links: 1, ok: ok}
			return readLinks(loweringContext, store, links, store[end.Schema]), true
		}
		link, ok := scalarConjunctsOf(loweringContext, end.Schema)
		if !ok || link.ref == nil || link.formatBesideContent() {
			root, scalar := link.conjoinedRoot(end.Schema)
			store[end.Schema] = chainedRoot{root: root, links: 1, ok: ok && scalar}
			return readLinks(loweringContext, store, links, store[end.Schema]), true
		}
		links = append(links, end.Schema)
		schemaStatement = link.ref
	}
	return chainedRoot{}, false
}

// readLinks reads links, each writing one $ref to the next and the last to
// what read says its chain reaches, back from the last, keeping each one's
// reading in store, and returns the first's: each link's types within the
// root's, a restriction carrying its Encoding and an elected format rooting
// it at its primitive, and the schemas from it counted.
func readLinks(loweringContext lowering.Ctx, store map[*statement.Schema]chainedRoot, links []*statement.Schema, read chainedRoot) chainedRoot {
	count := read.links
	for _, schema := range slices.Backward(links) {
		link, _ := linkConjunctsOf(loweringContext, schema)
		count++
		read = linkOver(link, read)
		read.links = count
		store[schema] = read
	}
	return read
}

// linkOver returns what the chain from link reaches, read being what its $ref's
// chain does.
func linkOver(link linkConjuncts, read chainedRoot) chainedRoot {
	if !read.ok || !link.typesWithin(read.root.jsonType) {
		return chainedRoot{}
	}
	if writer, _ := link.writer(); writer == nil {
		return read
	}
	switch over := link.read(read.root); over.outcome {
	case besideRefRestricts:
		read.root.encoding, read.root.carries = restrictionName(over), true
		read.root.media = over.mediaWriter()
	case besideRefWriterIsPrincipal:
		if link.format == nil {
			read.root.root, read.root.encoding, read.root.carries = ir.PrimitiveString, restrictionName(over), true
			read.root.media = over.mediaWriter()
			break
		}
		read.root.root, read.root.encoding, read.root.carries = over.flatShape.base, over.flatShape.format, !over.flatShape.shared
	default:
	}
	return read
}

// mediaWriter returns the schema whose contentMediaType and contentSchema a
// restriction or an elected contentEncoding beside the $ref carries: the
// conjunct writing them, else the nearest schema of the target's chain, nil
// for none.
func (r keywordBesideRef) mediaWriter() *statement.Schema {
	switch {
	case r.media != nil:
		return r.media
	case r.writer != nil && writesMedia(r.writer):
		return r.writer
	default:
		return r.chainMedia
	}
}

// writesMedia reports whether schema writes contentMediaType or contentSchema.
func writesMedia(schema *statement.Schema) bool {
	text := schema.TextKeywords()
	return text.ContentMediaType != "" || written(text.ContentSchema)
}

// restrictionName is the name the Encoding a restriction carries holds: its
// writer's contentEncoding, else the format.
func restrictionName(read keywordBesideRef) string {
	if content := read.writer.TextKeywords().ContentEncoding; content != "" {
		return content
	}
	return read.flatShape.format
}

// scalarRootOf returns the scalar schema, ending a chain of $refs, lowers to:
// one writing a type naming one primitive kind and nothing of a shape, value
// set or union beside it, rooted where its type and format select, carrying
// the Encoding its Scalar holds where it is no shared primitive; or the enum of
// such a type writing nothing else of a shape (enumRootOf).
func scalarRootOf(schema *statement.Schema) (scalarRoot, bool) {
	types := effectiveTypes(schema)
	if len(types) != 1 || types[0] == statement.KindObject || types[0] == statement.KindArray ||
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
// its format and content vocabulary, is (rootOfWriters).
func rootOfShape(schema *statement.Schema, jsonType statement.JSONSchemaTypeName) scalarRoot {
	var media *statement.Schema
	if writesMedia(schema) {
		media = schema
	}
	return rootOfWriters(schema, writtenFormat(schema), media, jsonType)
}

// rootOfWriters returns the root a scalar of jsonType is, its format given
// and content writing its contentEncoding, or else the rest of its content
// vocabulary, as scalarShapeOf reads them: where its type and format select,
// carrying the Encoding its Scalar holds where it is no shared primitive, and
// media, the schema writing contentMediaType or contentSchema, nil for none,
// for a type that takes them.
func rootOfWriters(content *statement.Schema, format string, media *statement.Schema, jsonType statement.JSONSchemaTypeName) scalarRoot {
	shape := scalarShapeOf(content, jsonType, format)
	root := scalarRoot{jsonType: jsonType, root: shape.base, carries: !shape.shared}
	if media != nil && takesContent(kindsOfTypeNameOrAny(jsonType)) {
		root.media = media
	}
	if root.carries {
		root.encoding = shape.format
		if encoding := content.TextKeywords().ContentEncoding; encoding != "" && takesContent(kindsOfTypeNameOrAny(jsonType)) {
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
func enumRootOf(schema *statement.Schema, jsonType statement.JSONSchemaTypeName) (scalarRoot, bool) {
	if schema.FormatName() != "" || declaresContentVocabulary(schema) {
		return scalarRoot{}, false
	}
	return scalarRoot{jsonType: jsonType, root: baseForType(jsonType), enum: true}, true
}

// besideRefDecision returns the decision on schema, whose conjuncts, comp's
// as admissionReader read them, write a format or content keyword beside one
// $ref to a scalar (besideRefOf), and false where they write none. The $ref is
// the principal, or the conjunct writing a format it elects, read as its flat
// twin, the $ref then kept as a beaten conjunct; on both sides of a bound of
// the read alike, as the chain's root is read whole.
func besideRefDecision(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, conjuncts []conjunct) (refinementDecision, bool) {
	read := besideRefOf(loweringContext, schema)
	if read.outcome == besideRefNone {
		return refinementDecision{}, false
	}
	at := slices.IndexFunc(conjuncts, func(conjunct conjunct) bool { return conjunct.entryIndex == read.principalAt() })
	if at < 0 {
		return refinementDecision{}, false
	}
	refKeptReasons := make([]refKeptReason, len(comp.entries))
	if read.outcome == besideRefWriterIsPrincipal {
		refKeptReasons[read.refAt] = refKeptReasonBesideWriter(read)
		conjuncts[at].read = flatSpellingRead(conjuncts[at].read, read)
	}
	admittedTogether := conjuncts[0].read
	for _, conjunct := range conjuncts[1:] {
		admittedTogether = admittedTogether.and(conjunct.read)
	}
	principal := &conjuncts[at]
	refinementValue := refinement{refKeptReasons: refKeptReasons, admittedTogether: admittedTogether, loweredAdmits: loweredAdmitsOf(loweringContext, schema, principal), besideRef: read}
	refAt, readsThrough := readThrough(conjuncts, principal)
	return refinementDecision{refinement: refinementValue, principalAt: principal.entryIndex, refAt: refAt, outcome: decisionRefines, hasPrincipal: true, readsThrough: readsThrough}, true
}

// refKeptReasonBesideWriter returns how the $ref an elected writer beat stood:
// beside a format narrowing its target's root, or beside a contentEncoding
// making the string the text its root is read from.
func refKeptReasonBesideWriter(read keywordBesideRef) refKeptReason {
	if declaresContentVocabulary(read.writer) {
		return refContentEncodesText
	}
	return refFormatNarrows
}

// flatSpellingRead is what an elected writer's conjunct, read as admitted,
// admits as its flat twin does: the kinds of the target's JSON type, null as it
// reads it, held to the format the twin's primitive is where it writes one.
func flatSpellingRead(read admitted, besideRefValue keywordBesideRef) admitted {
	read.kinds &= kindsOfTypeName(besideRefValue.jsonType) | kindNull
	format := writtenFormat(besideRefValue.writer)
	if format == "" {
		return read
	}
	primitive, listed := typeformat.Lookup(string(besideRefValue.jsonType) + "/" + format)
	read.forms = []scalarForm{{writer: besideRefValue.writer, spelled: format, primitive: primitive, listed: listed}}
	return read
}

// flatSpellingTypeOf returns the type schema, the principal, lowers by as its
// flat twin: the target's JSON type where schema is the elected format's writer
// writing no type, and "" for any other.
func (r keywordBesideRef) flatSpellingTypeOf(schema *statement.Schema) statement.JSONSchemaTypeName {
	if r.outcome != besideRefWriterIsPrincipal || schema != r.writer || writesType(schema) {
		return ""
	}
	return r.jsonType
}

// typingOfFlatSpelling returns typingValue, a schema's own typing, or, where it
// names no type and flatSpellingType does, the type it names
// (nodePlacement.flatSpellingType).
func typingOfFlatSpelling(typingValue typing, flatSpellingType statement.JSONSchemaTypeName) typing {
	if flatSpellingType == "" || !typingValue.top() {
		return typingValue
	}
	return typing{types: []statement.JSONSchemaTypeName{flatSpellingType}}
}

// restrictionEncoding returns the Encoding schema, written at pointer,
// restricts its reference with (besideRefRestricts), built as the flat twin's
// is (scalarEncoding): named by the writer, its media type and content schema,
// lowered at depth, those the conjuncts write, else the target's chain's
// (mediaWriter); nil for none. A format is written beside none of the content
// vocabulary, so no name of the one is kept for the other's.
func restrictionEncoding(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer,
) (*ir.Encoding, []ir.Diagnostic) {
	read := besideRefOf(loweringContext, schema)
	if read.outcome != besideRefRestricts {
		return nil, nil
	}
	if !takesContent(kindsOfTypeNameOrAny(read.jsonType)) {
		return &ir.Encoding{Name: read.flatShape.format}, nil
	}
	enc := &ir.Encoding{Name: restrictionName(read)}
	media := read.mediaWriter()
	if media == nil {
		return enc, nil
	}
	writing := contentWriting{media: annotation.FlattenedAllOfEntry{Node: media}, chained: media == read.chainMedia}
	switch media {
	case read.media:
		writing.media.At = conjunctPointer(loweringContext, schema, pointer, read.mediaAt)
	case read.writer:
		writing.media.At = conjunctPointer(loweringContext, schema, pointer, read.writerAt)
	default:
	}
	content, diags := writing.contentSchema(loweringContext, types, depth)
	enc.MediaType, enc.Schema = media.TextKeywords().ContentMediaType, content
	return enc, diags
}

// conjunctPointer returns where the conjunct of schema, written at pointer, at
// at among its conjuncts is written: pointer for annotation.BesideAllOf, the
// position's own keywords, else where its flattened entry is.
func conjunctPointer(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, at annotation.ConjunctIndex) jsontext.Pointer {
	i, isEntry := at.Entry()
	if !isEntry {
		return pointer
	}
	return allOfEntries(loweringContext, schema, pointer).entries[i].pointer
}

// chosenEncodingMedia returns the schema of the target's chain writing
// contentMediaType or contentSchema that a contentEncoding elected beside the
// $ref reads where no conjunct writes them, as its flat twin reads the
// target's, nil where none does or the reading elects no contentEncoding.
func (r keywordBesideRef) chosenEncodingMedia() *statement.Schema {
	if r.outcome != besideRefWriterIsPrincipal || r.writer == nil || writtenFormat(r.writer) != "" {
		return nil
	}
	return r.chainMedia
}

// readsContentOf reports whether the content vocabulary schema writes is read
// beside the reference rather than kept as content no node holds: schema
// writes it as a conjunct whose restriction carries it, or keeps it as a
// keyword beside a target carrying an Encoding of another name (keptContent).
func (r keywordBesideRef) readsContentOf(schema *statement.Schema) bool {
	return r.writes(schema) && (r.outcome == besideRefRestricts || r.outcome == besideRefKept) && declaresContentVocabulary(schema)
}

// keptContent returns the content keywords schema, the position, writes that
// it keeps beside a target carrying an Encoding of another name, as a format
// written there is kept, where it writes them as its own keywords.
func (r keywordBesideRef) keptContent(schema *statement.Schema) []string {
	if !r.writes(schema) || r.outcome != besideRefKept {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(contentKeywords), func(key string) bool { return !hasKey(schema, key) })
}

// keepsContentOf reports whether the content vocabulary schema, a conjunct,
// writes is kept beside a target carrying an Encoding of another name, so
// it is reported as a kept format is, not as content no shape holds.
func (r keywordBesideRef) keepsContentOf(schema *statement.Schema) bool {
	return r.outcome == besideRefKept && r.writes(schema) && declaresContentVocabulary(schema)
}

// restrictedUse interns at pointer the Scalar over target carrying enc, the
// Encoding the schema written there restricts the reference with, as the flat
// twin's Scalar carries it, for a position whose carrier holds what else it
// declares, and returns the use of it, which keeps what target says of null.
func restrictedUse(loweringContext lowering.Ctx, types *compile.Types, target ir.TypeRef, pointer jsontext.Pointer, enc *ir.Encoding) ir.TypeRef {
	out := target
	out.Target = internNode(loweringContext, types, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		alias := aliasHolding(common, nil, target)
		alias.Encoding = enc
		return alias, 0
	}).id
	return out
}

// RestrictionContentEncoding returns the contentEncoding a conjunct writes
// beside schema's $ref to a string that restricts the reference with it
// (besideRefRestricts), which the node schema lowers to carries, and "" where
// none does: a reader of what that node carries reads it there, as it reads
// what the schema deciding it writes (DecidingSchema) otherwise.
func RestrictionContentEncoding(loweringContext lowering.Ctx, schema *statement.Schema) string {
	read := besideRefOf(loweringContext, schema)
	if read.outcome != besideRefRestricts {
		return ""
	}
	return read.writer.TextKeywords().ContentEncoding
}

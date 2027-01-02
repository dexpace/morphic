// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// A position's reading of what a schema admits is cut twice: past
// maxAdmissionReads schemas taken in, each counted per path to it, and past
// maxAdmissionMembers value-set members. Past either, what a choice compares
// says nothing (admission.past), and the position stays the composition it would
// be with no reading at all, which loses nothing; the kinds the read admits and
// lowers to stay whole. What each statement admits is read once a run
// (admissionOf), and a position spends what that read takes in, so its answer
// is the one a read of its own would reach.
const (
	maxAdmissionReads   = 256
	maxAdmissionMembers = 4096
)

// admissionReader reads what schemas admit, across each $ref along its chain and each
// conjunct and union branch, within one budget for the whole read. It asks what
// values a schema admits and mirrors no lowering's dispatch. A reading cut short
// is told by incomplete, and says nothing.
type admissionReader struct {
	loweringContext schemactx.Context
	// nullable reports whether the dialect loweringContext reads its schemas in
	// defines the nullable keyword (specrules.SchemaRules.Defines). A schema the
	// read reaches elsewhere is read in its own document's (definesNullableFor).
	nullable bool
	reads    budget.Counter
	members  budget.Counter
	// walked hears how many members each value set comparison of the choice
	// looks up, for a test to hold it to the sets it compares; a compile leaves
	// it nil.
	walked func(int)
	// compared hears each comparison of two readings (within), for a test to
	// hold a choice to one per pair of conjuncts; a compile leaves it nil.
	compared func()
}

// newAdmissionReader returns a read with the whole budget, in the dialect
// loweringContext reads its schemas in. It returns a value so the read lives on
// its caller's stack.
func newAdmissionReader(loweringContext schemactx.Context) admissionReader {
	return admissionReader{loweringContext: loweringContext, nullable: loweringContext.SchemaRules().Defines("nullable"),
		reads: budget.New(budget.AtMost(maxAdmissionReads)), members: budget.New(budget.AtMost(maxAdmissionMembers))}
}

// newAdmissionReaderFor returns a read with the whole budget configured for
// schema's own document dialect (definesNullableFor), so memoized cross-document
// reads do not depend on the caller document's dialect.
func newAdmissionReaderFor(loweringContext schemactx.Context, schema *schemaast.Schema) admissionReader {
	reader := newAdmissionReader(loweringContext)
	reader.nullable = definesNullableFor(loweringContext, schema)
	return reader
}

// incomplete reports whether the read met what it cannot answer for: more
// schemas or value-set members than its budget takes. A cycle, a $ref landing
// on no schema and a value set no reading converts each admit every kind, and
// cut nothing.
func (reader *admissionReader) incomplete() bool {
	return reader.reads.Exhausted() || reader.members.Exhausted()
}

// of is what schemaStatement, a schema of any form written anywhere, admits, as
// the run reads it once (admissionOf): what its keywords say, in the dialect of
// the document holding it, conjoined with its allOf, its unions and what its
// $ref lands on. It spends what that read takes in, so a read past either cap
// is cut short here as reading it would be. A $dynamicRef the read meets masks
// no kind: one the position expands is read as what it names, and any other
// admits every kind.
func (reader *admissionReader) of(schemaStatement *schemaast.NormalizedSchema) admitted {
	return reader.take(admissionOf(reader.loweringContext, schemaStatement))
}

// take is what admission admits, spending what its read takes in.
func (reader *admissionReader) take(admission *admission) admitted {
	reader.reads.Spend(admission.reads)
	reader.members.Spend(admission.members)
	return admission.admitted
}

// lowered is what schemaStatement admits as the node it lowers to does: what
// reader reads of it, narrowed to the kinds the kind-inference
// policy read off shape keywords where nothing schemaStatement declares names a
// kind (asLowered). A choice weighs what each conjunct declares, and reads
// admissionReader.of; a reader asking whether a position already says what a
// keyword does reads this.
func lowered(reader *admissionReader, schemaStatement *schemaast.NormalizedSchema) admitted {
	return reader.loweredFrom(admissionOf(reader.loweringContext, schemaStatement))
}

// loweredFrom is what admission admits as the node its statement lowers to
// does (asLowered), spending what its read takes in. Where the statement is an
// allOf entry, admission is the reading of the composition listing it
// (composedEntryAdmission).
func (reader *admissionReader) loweredFrom(admission *admission) admitted {
	read := reader.take(admission)
	read.kinds = narrowedLoweredKinds(admission, read.kinds)
	return read
}

// narrowedLoweredKinds is kinds narrowed to the kinds admission lowers to
// where the kind-inference policy read them (settleKinds), as the node it
// lowers to excludes every other kind.
func narrowedLoweredKinds(admission *admission, kinds kindSet) kindSet {
	if admission.inferred {
		return kinds & admission.kinds
	}
	return kinds
}

// lowersTo returns the kinds schemaStatement lowers to, null aside, and whether
// the kind-inference policy read them: what the run's admission of it settles
// (settleKinds), read whole at any size.
func lowersTo(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) (kindSet, bool) {
	admission := admissionOf(loweringContext, schemaStatement)
	return admission.kinds, admission.inferred
}

// writtenLowered is what schema's own keywords admit as reader
// reads them (admissionReader.written), narrowed, where it writes no type, to
// the kinds it lowers to (untypedKinds): those its conjuncts declare where its
// keywords speak of them, else those the kind-inference policy reads off them.
// So a rest beside branches each declaring an object admits what it would
// writing `type: object`.
func writtenLowered(reader *admissionReader, schema *schemaast.Schema, nullable bool) admitted {
	read := reader.written(schema, nullable)
	if writesType(schema) {
		return read
	}
	if kinds, _ := untypedKinds(reader.loweringContext, schema); kinds != 0 {
		read.kinds &= kinds
	}
	return read
}

// declarationSet is a set of schemas declaring together, with every schema they
// compose, as the walk gathering them reached it, and the place of their
// `items`, nil where none writes one. The place of a property is gathered from
// the schemas the first time a claim asks for it, since a claim names few of
// those a rest declares.
type declarationSet struct {
	schemas    []*schemaast.Schema
	composed   []*schemaast.NormalizedSchema
	properties map[string]*place
	items      *place
}

// place is one property or element a set of schemas declares: each declaration
// of it, and what they admit together and declare of what they nest, each read
// the first time it is asked for and kept, so every claim restating the place
// shares one reading.
type place struct {
	decls          []*schemaast.NormalizedSchema
	admitsTogether *admitted
	inner          *declarationSet
}

// newDeclarationSet returns an empty set, the one form property can be asked
// of.
func newDeclarationSet() declarationSet {
	return declarationSet{properties: map[string]*place{}}
}

// add records schema and its `items`. An schema holding no schema object, a
// boolean schema's, declares nothing: it writes no `items` and no property
// (schemaast.Schema.Property).
func (d *declarationSet) add(memoizingSchemaReader *schemaast.SchemaCache, schema *schemaast.Schema) {
	d.schemas = append(d.schemas, schema)
	if items := memoizingSchemaReader.Subschema(itemsSchema(schema)); items.Form != schemaast.FormAbsent {
		if d.items == nil {
			d.items = &place{}
		}
		d.items.decls = append(d.items.decls, items)
	}
}

// property returns the place of the property name, nil where no schema of d
// declares it, gathered once and read from memoizingSchemaReader.
func (d *declarationSet) property(memoizingSchemaReader *schemaast.SchemaCache, name string) *place {
	if at, ok := d.properties[name]; ok {
		return at
	}
	var at *place
	for _, schema := range d.schemas {
		if subschema, ok := schema.Property(name); ok {
			if at == nil {
				at = &place{}
			}
			at.decls = append(at.decls, memoizingSchemaReader.Subschema(subschema))
		}
	}
	d.properties[name] = at
	return at
}

// declarationsOf returns what schema declares: itself, each allOf conjunct and
// what a $ref lands on, read as reader reads them and within the
// same budget.
func declarationsOf(reader *admissionReader, schema *schemaast.Schema) declarationSet {
	out := newDeclarationSet()
	out.add(reader.loweringContext.Statements(), schema)
	out.declare(reader, conjunctsIn(reader.loweringContext, schema))
	return out
}

// admits returns what place's declarations admit together, as
// reader reads them, read once.
func (place *place) admits(reader *admissionReader) admitted {
	if place.admitsTogether == nil {
		admitsTogether := lowered(reader, place.decls[0])
		for _, schemaStatement := range place.decls[1:] {
			admitsTogether = admitsTogether.and(lowered(reader, schemaStatement))
		}
		place.admitsTogether = &admitsTogether
	}
	return *place.admitsTogether
}

// declares returns what place's declarations declare together, as
// declarationsOf reads one, read once.
func (place *place) declares(reader *admissionReader) declarationSet {
	if place.inner == nil {
		inner := newDeclarationSet()
		inner.declare(reader, slices.Clone(place.decls))
		place.inner = &inner
	}
	return *place.inner
}

// declare adds to d what each schema on stack declares, its conjuncts
// (conjunctsIn) and what its $ref lands on. A union's branches are left out, since an
// instance need match only one. A declaration the walk does not reach, past the
// budget or a $ref landing nowhere, is one fewer to restate, which errs towards
// shape. The walk keeps its own stack, so it adds no recursion cycle, and the
// order of each list is no answer.
func (d *declarationSet) declare(reader *admissionReader, stack []*schemaast.NormalizedSchema) {
	for len(stack) > 0 && reader.reads.Spend(1) {
		schemaStatement := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		d.composed = append(d.composed, schemaStatement)
		d.add(reader.loweringContext.Statements(), schemaStatement.Schema)
		stack = append(stack, conjunctsIn(reader.loweringContext, schemaStatement.Schema)...)
		if next, _ := declaredOf(reader.loweringContext, schemaStatement); next != nil {
			stack = append(stack, next)
		}
	}
}

// statementsOf returns the statements of the schemas list names, in its
// order.
func statementsOf(loweringContext schemactx.Context, list []schemaast.Subschema) []*schemaast.NormalizedSchema {
	out := make([]*schemaast.NormalizedSchema, len(list))
	for i, branch := range list {
		out[i] = loweringContext.Statements().Subschema(branch)
	}
	return out
}

// union reads a oneOf's or anyOf's branches, any of which an instance may be.
func (reader *admissionReader) union(branches []schemaast.Subschema) admitted {
	out := reader.of(reader.loweringContext.Statements().Subschema(branches[0]))
	for _, branch := range branches[1:] {
		out = out.or(reader.of(reader.loweringContext.Statements().Subschema(branch)))
	}
	return out
}

// written reads the keywords schema itself writes that say what a value is, in
// a dialect defining nullable where nullable says: `type`, which a `nullable`
// adds null to there, `format`, `enum`, `const` and `items`. A schema in c's
// document is read in reader.nullable's dialect.
func (reader *admissionReader) written(schema *schemaast.Schema, nullable bool) admitted {
	out := admitted{kinds: writtenKinds(schema, nullable)}
	// `items: true` admits what no `items` does, so it holds an element to nothing.
	if items := reader.loweringContext.Statements().Subschema(itemsSchema(schema)); items.Form == schemaast.FormObject || items.Form.IsFalseSchema() {
		out.items = items
	}
	if form, ok := formOf(schema); ok {
		out.forms = []scalarForm{form}
		if form.listed && form.primitive.StrictlyWithin(ir.PrimitiveInteger) {
			out.kinds &= kindInteger | kindNull
		}
	}
	out.typed, out.types = writtenTypes(schema)
	if schema.StringKeywords().ContentEncoding != "" {
		out.content = schema
	}
	if root, set := writtenSetRoot(reader.loweringContext, schema); set {
		// A value set's members are what its node's ValueType types them.
		out.marks = root
	}
	if enumWritten(schema) {
		out = out.and(reader.valueSet(valueSetOf{schema, "enum"}, schema.Enum()))
	}
	if constant := schema.Const(); constant != nil {
		out = out.and(reader.valueSet(valueSetOf{schema, "const"}, []*yaml.Node{constant}))
	}
	return out
}

// writtenKinds reads a schema's `type`, with the null a `nullable: true` adds
// to it, beside a $ref as anywhere, where the dialect defines the keyword, as
// nullable says, each word as a schema writing it alone lowers it
// (kindsOfTypeNameOrString). A schema writing none, a null `type` among them
// (writesType), admits every kind, whatever shape keywords it writes: each
// passes an instance of another kind
// (docs/compilers/openapi.md#shape-applicator).
func writtenKinds(schema *schemaast.Schema, nullable bool) kindSet {
	if !writesType(schema) {
		return kindAny
	}
	var out kindSet
	for _, jsonSchemaTypeName := range schema.Types() {
		out |= kindsOfTypeNameOrString(jsonSchemaTypeName)
	}
	if nullable && nullableTrue(schema) {
		out |= kindNull
	}
	return out
}

// formOf returns the format schema holds a value to. The redaction names no
// shape.
func formOf(schema *schemaast.Schema) (scalarForm, bool) {
	format := schema.FormatName()
	if format == "" || annotation.DeclaresRedaction(schema) {
		return scalarForm{}, false
	}
	primitive, listed := formatPrimitive(schema)
	return scalarForm{conjunctSchema: schema, spelled: format, primitive: primitive, listed: listed}, true
}

// valueSetOf keys the members one keyword of one schema writes.
type valueSetOf struct {
	schema  *schemaast.Schema
	keyword string
}

// memberSet is a value set as a run remembers it, unread where a member has no
// reading.
type memberSet struct {
	values map[string]kindSet
	kinds  kindSet
	unread bool
}

// valueSet reads the members of an enum or a const. Reading them is remembered,
// so a shared enum costs its members once and not at each position naming it, but
// spending is not: a read's answer turns on what it spends, so a remembered set
// must cut a read as reading it would, or lowering order would decide. A set no
// reading converts is no conjunct of the reading, which it leaves every kind
// (docs/compilers/openapi.md#allof-refinement).
func (reader *admissionReader) valueSet(key valueSetOf, members []*yaml.Node) admitted {
	if !reader.members.Spend(len(members)) {
		return admitted{fixed: true}
	}
	set := memberSetOf(reader.loweringContext, key, members)
	if set.unread {
		return admitted{kinds: kindAny}
	}
	return admitted{kinds: set.kinds, fixed: true, values: set.values}
}

// memberSetOf returns the members of the set key names, members, read once a
// run.
func memberSetOf(loweringContext schemactx.Context, key valueSetOf, members []*yaml.Node) memberSet {
	return schemactx.Memoize(loweringContext, key, func() memberSet { return readMembers(members) })
}

// valueKinds returns the kinds the enum and the const schema writes leave, null
// aside: every kind where it writes neither, or one no reading converts, which
// is no conjunct of the reading (valueSet).
func valueKinds(loweringContext schemactx.Context, schema *schemaast.Schema) kindSet {
	kinds := everyKindButNull
	if set := memberSetOf(loweringContext, valueSetOf{schema, "enum"}, schema.Enum()); enumWritten(schema) && !set.unread {
		kinds &= set.kinds
	}
	if constant := schema.Const(); constant != nil {
		if set := memberSetOf(loweringContext, valueSetOf{schema, "const"}, []*yaml.Node{constant}); !set.unread {
			kinds &= set.kinds
		}
	}
	return kinds
}

// readMembers reads each member's key with its kind.
func readMembers(members []*yaml.Node) memberSet {
	out := memberSet{values: make(map[string]kindSet, len(members))}
	for _, node := range members {
		key, kind, ok := memberOf(node)
		if !ok {
			return memberSet{unread: true}
		}
		out.values[key] = kind
		out.kinds |= kind
	}
	return out
}

// within reports whether every value a admits b admits, so far as what a reading
// holds can say.
func (reader *admissionReader) within(a, b admitted) bool {
	if reader.compared != nil {
		reader.compared()
	}
	return a.kindsWithin(b) && a.valuesWithin(b) && a.formsWithin(b) && reader.itemsWithin(a, b)
}

// itemsWithin reports whether a's elements are all b's elements can be.
func (reader *admissionReader) itemsWithin(a, b admitted) bool {
	if b.items == nil || a.items == b.items {
		return true
	}
	return a.items != nil && reader.restates(reader.of(a.items), a.items, b.items)
}

// restates reports whether what held admits, read from from, says all that
// schemaStatement writes: the same schema written twice, nothing a keyword of
// schemaStatement adds, or no value at all, which is within anything. A keyword
// no reading compares, a $ref among them, says what it cannot tell, and a null
// one says nothing.
func (reader *admissionReader) restates(held admitted, from, schemaStatement *schemaast.NormalizedSchema) bool {
	if !held.reachable() || sameText(reader.loweringContext, from, schemaStatement) {
		return true
	}
	if schemaStatement.Form != schemaast.FormObject || reader.reads.Exhausted() {
		return false
	}
	return !slices.ContainsFunc(schemaStatement.Keys, func(key schemaast.Key) bool {
		return !unmodeled.WritesKeywordLeftOut(schemaStatement.Schema, key.Name) && !reader.holds(held, schemaStatement.Schema, key.Name)
	})
}

// holds reports whether what held admits says all that schema's keyword key
// does, so a position lowered to held loses nothing leaving it unread.
func (reader *admissionReader) holds(held admitted, schema *schemaast.Schema, key string) bool {
	switch key {
	case "type":
		return held.kindsWithin(admitted{kinds: writtenKinds(schema, reader.nullable)})
	case "format":
		return held.formsWithin(reader.written(schema, reader.nullable))
	case "enum", "const":
		// A set no reading converts is no conjunct of the reading, which
		// leaves it every kind: kept and reported as written, never said.
		members := schema.Enum()
		if key == "const" {
			members = []*yaml.Node{schema.Const()}
		}
		if memberSetOf(reader.loweringContext, valueSetOf{schema, key}, members).unread {
			return false
		}
		return held.valuesWithin(reader.written(schema, reader.nullable))
	case "items":
		return reader.itemsWithin(held, reader.written(schema, reader.nullable))
	default:
		return false
	}
}

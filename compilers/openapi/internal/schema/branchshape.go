// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
)

// shapelessKeywords are the keywords a union branch, or a property one
// declares, may write whatever they hold and declare no shape: each documents
// the instance, names the schema or holds schemas it does not apply, or narrows
// what the rest already shapes. `nullable` is among them because admitting null
// or not is no shape here, as admission's kindsWithin reads it. Every other
// keyword declares shape unless the rest's reading holds it
// (docs/compilers/openapi.md#union-beside-structure).
var shapelessKeywords = slices.Concat(
	[]string{"title", "description", "$comment", "deprecated", "examples", "example", "externalDocs"},
	[]string{"$anchor", "$dynamicAnchor", "$defs", "$schema", "$vocabulary"},
	[]string{
		"required", "nullable", "not", "if", "then", "else", "dependentSchemas", "dependentRequired",
		"propertyNames", "contains", "minContains", "maxContains", "unevaluatedItems",
	},
	valueConstraintKeywords, collectionBoundKeywords,
)

// restReading is what a union's branches are judged against: what the rest's
// own keywords and its allOf admit, its unions apart, and what it declares of
// its properties and elements, read once a branch nests a restated schema. One
// admissionReader reads all of it, so a rest's branches share one budget, and
// each place they restate is read once, so repeating a restatement reads no
// more of the rest. What each branch writes is still read within it, an enum's
// members included.
type restReading struct {
	schema     *schemaast.Schema
	decls      *declarationSet
	reader     admissionReader
	restAdmits admitted
	// own marks a reading of the rest's own keywords and declarations alone,
	// nothing it composes (readOwnRest).
	own bool
}

// readRest reads schema, the schema at a union's position, for the branches
// to be judged against: what its conjunction admits outside every union, so a
// union is judged by the rest whichever conjunct writes it, and by no other
// union.
func readRest(loweringContext schemactx.Context, schema *schemaast.Schema) *restReading {
	reading := &restReading{reader: newAdmissionReaderFor(loweringContext, schema), schema: schema}
	reading.restAdmits = restWithoutUnions(&reading.reader, schema)
	return reading
}

// restWithoutUnions is what schema's conjunction admits outside every union
// it writes: each inline conjunct by its own keywords, and each $ref entry as
// what it lowers to, its target's unions its own.
func restWithoutUnions(reader *admissionReader, schema *schemaast.Schema) admitted {
	read := writtenLowered(reader, schema, reader.nullable)
	for _, entry := range reader.loweringContext.Statements().Read(schema).Entries {
		switch {
		case !stated(entry.Schema):
		case entry.Ref != nil:
			schemaStatement := reader.loweringContext.Statements().Read(entry.Schema)
			read = read.and(reader.loweredFrom(composedEntryAdmission(reader.loweringContext, schema, schemaStatement)))
		default:
			read = read.and(writtenLowered(reader, entry.Schema, reader.nullable))
		}
	}
	return read
}

// readOwnRest reads only what schema itself writes: its own keywords, and its
// own properties and items as the declarations of what a branch nests, each
// read whole as readRest reads it. It spends a budget of its own, so what it
// reads the whole reading does not pay for.
func readOwnRest(loweringContext schemactx.Context, schema *schemaast.Schema) *restReading {
	reading := &restReading{reader: newAdmissionReaderFor(loweringContext, schema), schema: schema, own: true}
	reading.restAdmits = writtenLowered(&reading.reader, schema, reading.reader.nullable)
	return reading
}

// declared returns what the rest declares of its properties and elements, read
// the first time a branch nests a restated schema, so an answer needing none
// spends none of the budget on them.
func (r *restReading) declared() declarationSet {
	if r.decls == nil {
		declarationSet := newDeclarationSet()
		if r.own {
			declarationSet.add(r.reader.loweringContext.Statements(), r.schema)
		} else {
			declarationSet = declarationsOf(&r.reader, r.schema)
		}
		r.decls = &declarationSet
	}
	return *r.decls
}

// unionBranchesDeclareShape reports whether any oneOf/anyOf branch declares
// data shape schema does not. When none does — `oneOf: [{required: [a]},
// {required: [b]}]`, the commonest instance — the union narrows what the rest
// accepts without reshaping it, which is validation logic
// (docs/ir/boundaries.md#validation-only-constructs). A $ref branch always
// declares shape, so the rest is read only once an inline branch needs it, and
// a reading its budget cut short says nothing, so it counts as one that does.
func unionBranchesDeclareShape(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	choice := schema.ChoiceKeywords()
	return setsDeclareShape(loweringContext, schema, choice.OneOf, choice.AnyOf)
}

// setsDeclareShape is unionBranchesDeclareShape for the branches of sets,
// written by schema or an allOf entry of it. A branch restating schema's own
// keywords is settled before the whole rest is read: it would restate that
// too, as more declarations admit less.
func setsDeclareShape(loweringContext schemactx.Context, schema *schemaast.Schema, sets ...[]schemaast.Subschema) bool {
	branches := statementsOf(loweringContext, slices.Concat(sets...))
	if slices.ContainsFunc(branches, func(branch *schemaast.NormalizedSchema) bool { return referenceOf(loweringContext, branch) != nil }) {
		return true
	}
	settled := ownRestatements(loweringContext, schema, branches)
	var reading *restReading
	rest := func() *restReading {
		if reading == nil {
			reading = readRest(loweringContext, schema)
		}
		return reading
	}
	found := false
	for i, branch := range branches {
		if (settled == nil || !settled[i]) && branchDeclaresShape(loweringContext, rest, branch) {
			found = true
			break
		}
	}
	return found || reading != nil && reading.reader.incomplete()
}

// ownRestatements marks, by index, the inline branches of branches that restate
// schema read alone (readOwnRest), judged all, and none where that reading ran
// out: which branches it settled before running out would follow their order,
// and with it what the whole reading is left to read (GitHub #1423).
func ownRestatements(loweringContext schemactx.Context, schema *schemaast.Schema, branches []*schemaast.NormalizedSchema) []bool {
	var reading *restReading
	rest := func() *restReading {
		if reading == nil {
			reading = readOwnRest(loweringContext, schema)
		}
		return reading
	}
	settled := make([]bool, len(branches))
	for i, branch := range branches {
		if !branchDeclaresShape(loweringContext, rest, branch) {
			settled[i] = true
		}
	}
	if reading != nil && reading.reader.incomplete() {
		return nil
	}
	return settled
}

// branchDeclaresShape reports whether the inline union branch declares data
// shape beside what rest reads, its schemas read through loweringContext. A
// boolean never does, and any other does where one keyword it writes does: bare
// or beside a repeated `type`, a keyword is judged alike, so restating the rest
// changes no answer. A branch writing no key judged against the rest,
// `required` alone the commonest, leaves it unread.
func branchDeclaresShape(loweringContext schemactx.Context, rest func() *restReading, branch *schemaast.NormalizedSchema) bool {
	if branch.Form != schemaast.FormObject {
		return false
	}
	writesJudged := slices.ContainsFunc(branch.Keys, func(key schemaast.Key) bool {
		return judged(loweringContext, branch.Schema, key.Name)
	})
	if !writesJudged {
		return false
	}
	reading := rest()
	return !reading.restates(restatedSchema{written: branch, restAdmits: reading.restAdmits})
}

// judged reports whether schema's key is judged against what the rest says: it
// is neither shapeless nor a `type` naming only null, which contributes the
// null.
func judged(loweringContext schemactx.Context, schema *schemaast.Schema, key string) bool {
	return !shapeless(loweringContext, schema, key) && (key != "type" || len(effectiveTypes(schema)) > 0)
}

// restatedSchema is a schema a branch writes, for itself, a property or an
// element, or as an allOf conjunct of one, with what the rest admits there and
// the place the rest declares it, nil for the branch itself, which restates the
// rest whole.
type restatedSchema struct {
	written    *schemaast.NormalizedSchema
	restPlace  *place
	restAdmits admitted
}

// nestedSchema is a property or an element a restated schema writes, and the
// place the rest declares it, nil where the rest declares none.
type nestedSchema struct {
	written   *schemaast.NormalizedSchema
	restPlace *place
}

// restates reports whether top, and each conjunct, property and element it
// writes at any depth, says nothing of shape the rest does not. They are judged
// off a stack, so the walk adds no recursion cycle, and it visits the branch's
// tree once: bounded by the size of a tree the load phase holds
// (docs/compilers/openapi.md#source-budgets), while what each restates is read
// within the admissionReader's budget. Comparing a nested schema's text renders it again
// at each level, so restating one d levels deep renders about d squared nodes.
func (r *restReading) restates(top restatedSchema) bool {
	restatedSchemas := []restatedSchema{top}
	for len(restatedSchemas) > 0 {
		restated := restatedSchemas[len(restatedSchemas)-1]
		restatedSchemas = restatedSchemas[:len(restatedSchemas)-1]
		conjuncts, inner, ok := r.keysRestate(restated)
		if !ok {
			return false
		}
		for _, subschema := range conjuncts {
			restatedSchemas = append(restatedSchemas, restatedSchema{written: r.reader.loweringContext.Statements().Subschema(subschema), restAdmits: restated.restAdmits, restPlace: restated.restPlace})
		}
		for _, nested := range inner {
			restatedInner, restatement := r.checkNested(nested)
			switch restatement {
			case nestedNewShape:
				return false
			case nestedOpen:
				restatedSchemas = append(restatedSchemas, restatedInner)
			case nestedSaysNothing:
			}
		}
	}
	return true
}

// keysRestate reports whether each key restated writes says nothing of shape
// the rest does not, and returns the allOf conjuncts, which restate what
// restated does, and the properties and element it writes, for restates to
// judge. A key declares none where it is not judged, a `$ref` landing where
// restated's declarations compose, or a `type`, `format`, `enum` or `const`
// every value restated.restAdmits admits holds to. A boolean conjunct says
// nothing or only forbids. Keys are the statement's, which hold the keywords
// the model has no field for (docs/parser-library.md#unmodeled-keywords).
func (r *restReading) keysRestate(restated restatedSchema) ([]schemaast.Subschema, []nestedSchema, bool) {
	if !stated(restated.written.Schema) {
		return nil, nil, true
	}
	memoizingSchemaReader := r.reader.loweringContext.Statements()
	var inner []nestedSchema
	var conjuncts []schemaast.Subschema
	for _, key := range restated.written.Keys {
		switch {
		case !judged(r.reader.loweringContext, restated.written.Schema, key.Name):
		case key.Name == "allOf":
			conjuncts = restated.written.AllOf
		case key.Name == "properties":
			decls := r.declarationsAt(restated)
			for _, subschema := range restated.written.ObjectKeywords().Properties {
				inner = append(inner, nestedSchema{written: memoizingSchemaReader.Subschema(subschema), restPlace: decls.property(memoizingSchemaReader, subschema.Name)})
			}
		case key.Name == "items":
			if _, listed := listedItems(restated.written.Schema); listed {
				// A tuple, or a malformed list, which no element the rest declares restates.
				return nil, nil, false
			}
			inner = append(inner, nestedSchema{written: memoizingSchemaReader.Subschema(restated.written.ArrayKeywords().Items), restPlace: r.declarationsAt(restated).items})
		case key.Name == refKeyword(restated.written):
			if !r.lands(restated) {
				return nil, nil, false
			}
		case !r.reader.holds(restated.restAdmits, restated.written.Schema, key.Name):
			return nil, nil, false
		}
	}
	return conjuncts, inner, true
}

// declarationsAt returns what the rest declares of what restated nests: its
// own declarations for the branch itself, and what restated's place declares
// otherwise, each read the first time a restated schema nests something.
func (r *restReading) declarationsAt(restated restatedSchema) declarationSet {
	if restated.restPlace == nil {
		return r.declared()
	}
	return restated.restPlace.declares(&r.reader)
}

// nestedRestatement is what a property or an element a restated schema writes
// says of shape against what the rest declares there (checkNested).
type nestedRestatement uint8

const (
	// nestedNewShape marks one the rest declares nothing at: new shape.
	nestedNewShape nestedRestatement = iota + 1
	// nestedSaysNothing marks one saying nothing whatever its keys.
	nestedSaysNothing
	// nestedOpen marks one whose own restated schema is judged in turn.
	nestedOpen
)

// checkNested returns the restated schema nested makes and what it says: a
// boolean, a declaration written alike against one base, or declarations
// admitting nothing together say nothing. What it restates is what its
// declarations say together (docs/compilers/openapi.md#ref-use-site).
func (r *restReading) checkNested(nested nestedSchema) (restatedSchema, nestedRestatement) {
	if nested.restPlace == nil {
		return restatedSchema{}, nestedNewShape
	}
	alike := func(schemaStatement *schemaast.NormalizedSchema) bool {
		return sameText(r.reader.loweringContext, schemaStatement, nested.written)
	}
	if nested.written.Form != schemaast.FormObject || slices.ContainsFunc(nested.restPlace.decls, alike) {
		return restatedSchema{}, nestedSaysNothing
	}
	restAdmits := nested.restPlace.admits(&r.reader)
	if !restAdmits.reachable() {
		return restatedSchema{}, nestedSaysNothing
	}
	return restatedSchema{written: nested.written, restAdmits: restAdmits, restPlace: nested.restPlace}, nestedOpen
}

// lands reports whether the $ref restated writes lands on a schema
// restated's declarations compose, through allOf conjuncts and $refs, so it
// names what they already imply. The branch itself restates no declaration:
// unionBranchesDeclareShape settles a $ref branch, and a $ref conjunct of one
// declares shape as it does.
func (r *restReading) lands(restated restatedSchema) bool {
	if restated.restPlace == nil {
		return false
	}
	at, _ := declaredOf(r.reader.loweringContext, restated.written)
	return at != nil && slices.Contains(restated.restPlace.declares(&r.reader).composed, at)
}

// shapeless reports whether schema's keyword key declares no shape whatever it
// holds. An unevaluatedProperties other than false is validation logic, where
// false closes the object (docs/ir/boundaries.md#validation-only-constructs).
func shapeless(loweringContext schemactx.Context, schema *schemaast.Schema, key string) bool {
	if unmodeled.WritesKeywordLeftOut(schema, key) || strings.HasPrefix(key, "x-") || slices.Contains(shapelessKeywords, key) {
		return true
	}
	if CanonicalKeyword(loweringContext, schema, key) == "$id" {
		return namesNoBase(schema)
	}
	return key == "unevaluatedProperties" && !loweringContext.Statements().Subschema(schema.ObjectKeywords().UnevaluatedProperties).Form.IsFalseSchema()
}

// namesNoBase reports whether schema, which writes an identifier, writes no
// relative reference at any depth: then the base the identifier names is read
// by nothing, and it declares no shape.
func namesNoBase(schema *schemaast.Schema) bool {
	raw, err := unmodeled.RawFromNode(schema.Node)
	return err == nil && !unmodeled.WritesReference(raw)
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// shapelessKeywords are the keywords a union branch, or a property one
// declares, may write whatever they hold and declare no shape: each documents
// the instance, names the schema or holds schemas it does not apply, or narrows
// what the body already shapes. `nullable` is among them because admitting null
// or not is no shape here, as admission's kindsWithin reads it. Every other
// keyword declares shape unless the body's reading holds it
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

// bodyReading is what a union's branches are judged against: what the body's
// own keywords and its allOf admit, its unions apart, and what it declares of
// its properties and elements, read once a branch nests a restated schema. One
// admissionReader reads all of it, so a body's branches share one budget, and
// each place they restate is read once, so repeating a restatement reads no
// more of the body. What each branch writes is still read within it, an enum's
// members included.
type bodyReading struct {
	reader     admissionReader
	body       *statement.Schema
	bodyAdmits admitted
	decls      *declarationSet
	// own marks a reading of the body's own keywords and declarations alone,
	// nothing it composes (readOwnBody).
	own bool
}

// readBody reads schema, the schema at the position of a union, for the
// union's branches to be judged against: what its conjunction admits outside
// every union it writes, wherever written (bodyWithoutUnions), so a union is
// judged by the rest whichever conjunct writes it, and two unions judge each
// other by neither.
func readBody(loweringContext lowering.Ctx, schema *statement.Schema) *bodyReading {
	bodyReadingValue := &bodyReading{reader: newAdmissionReader(loweringContext), body: schema}
	bodyReadingValue.bodyAdmits = bodyWithoutUnions(&bodyReadingValue.reader, schema)
	return bodyReadingValue
}

// bodyWithoutUnions is what schema's conjunction admits outside every union
// it writes, as admissionReaderValue reads it: schema's own keywords, each
// inline entry of its flattened allOf by its own, and each $ref entry as what
// it lowers to as schema's allOf lists it (composedEntryAdmission), whose
// target's unions are its own.
func bodyWithoutUnions(admissionReaderValue *admissionReader, schema *statement.Schema) admitted {
	read := writtenLowered(admissionReaderValue, schema, admissionReaderValue.nullable)
	for _, entry := range admissionReaderValue.loweringContext.Statements().Read(schema).Entries {
		switch {
		case !stated(entry.Schema):
		case entry.Ref != nil:
			schemaStatement := admissionReaderValue.loweringContext.Statements().Read(entry.Schema)
			read = read.and(admissionReaderValue.loweredFrom(composedEntryAdmission(admissionReaderValue.loweringContext, schema, schemaStatement)))
		default:
			read = read.and(writtenLowered(admissionReaderValue, entry.Schema, admissionReaderValue.nullable))
		}
	}
	return read
}

// readOwnBody reads only what schema itself writes: its own keywords, and its
// own properties and items as the declarations of what a branch nests, each
// read whole as readBody reads it. It spends a budget of its own, so what it
// reads the whole reading does not pay for.
func readOwnBody(loweringContext lowering.Ctx, schema *statement.Schema) *bodyReading {
	bodyReadingValue := &bodyReading{reader: newAdmissionReader(loweringContext), body: schema, own: true}
	bodyReadingValue.bodyAdmits = writtenLowered(&bodyReadingValue.reader, schema, bodyReadingValue.reader.nullable)
	return bodyReadingValue
}

// declared returns what the body declares of its properties and elements, read
// the first time a branch nests a restated schema, so a verdict needing none
// spends none of the budget on them.
func (r *bodyReading) declared() declarationSet {
	if r.decls == nil {
		declarationSet := newDeclarationSet()
		if r.own {
			declarationSet.add(r.reader.loweringContext.Statements(), r.body)
		} else {
			declarationSet = declarationsOf(&r.reader, r.body)
		}
		r.decls = &declarationSet
	}
	return *r.decls
}

// unionBranchesDeclareShape reports whether any oneOf/anyOf branch declares
// data shape schema does not. When none does — `oneOf: [{required: [a]},
// {required: [b]}]`, the commonest instance — the union narrows what the body
// accepts without reshaping it, which is validation logic
// (docs/ir/boundaries.md#validation-only-constructs). A $ref branch always
// declares shape, so the body is read only once an inline branch needs it, and
// a reading its budget cut short says nothing, so it counts as one that does.
func unionBranchesDeclareShape(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	choice := schema.ChoiceKeywords()
	return setsDeclareShape(loweringContext, schema, choice.OneOf, choice.AnyOf)
}

// setsDeclareShape is unionBranchesDeclareShape for the branches of sets,
// written by schema or an allOf entry of it, judged against schema's body,
// read without any union (readBody). The body's own reading settles first
// each branch restating what schema itself writes (ownRestatements), and only
// the rest are judged against the whole reading, which they would restate
// under too, as more declarations admit less.
func setsDeclareShape(loweringContext lowering.Ctx, schema *statement.Schema, sets ...[]statement.Subschema) bool {
	branches := statementsOf(loweringContext, slices.Concat(sets...))
	if slices.ContainsFunc(branches, func(branch *statement.Statement) bool { return referenceOf(loweringContext, branch) != nil }) {
		return true
	}
	settled := ownRestatements(loweringContext, schema, branches)
	var bodyReadingValue *bodyReading
	body := func() *bodyReading {
		if bodyReadingValue == nil {
			bodyReadingValue = readBody(loweringContext, schema)
		}
		return bodyReadingValue
	}
	found := false
	for i, branch := range branches {
		if (settled == nil || !settled[i]) && branchDeclaresShape(loweringContext, body, branch) {
			found = true
			break
		}
	}
	return found || bodyReadingValue != nil && bodyReadingValue.reader.incomplete()
}

// ownRestatements marks, by index, the inline branches of branches that restate
// schema read alone (readOwnBody), judged all, and none where that reading ran
// out: which branches it settled before running out would follow their order,
// and with it what the whole reading is left to read (GitHub #1423).
func ownRestatements(loweringContext lowering.Ctx, schema *statement.Schema, branches []*statement.Statement) []bool {
	var bodyReadingValue *bodyReading
	body := func() *bodyReading {
		if bodyReadingValue == nil {
			bodyReadingValue = readOwnBody(loweringContext, schema)
		}
		return bodyReadingValue
	}
	settled := make([]bool, len(branches))
	for i, branch := range branches {
		if !branchDeclaresShape(loweringContext, body, branch) {
			settled[i] = true
		}
	}
	if bodyReadingValue != nil && bodyReadingValue.reader.incomplete() {
		return nil
	}
	return settled
}

// branchDeclaresShape reports whether the inline union branch declares data
// shape beside the body body reads, its schemas read from
// memoizingSchemaReader. A boolean never does, and any other does where one
// keyword it writes does: bare or beside a repeated `type`, a keyword is judged
// alike, so restating the body changes no verdict. A branch writing no key
// judged against the body, `required` alone the commonest, leaves it unread.
func branchDeclaresShape(loweringContext lowering.Ctx, body func() *bodyReading, branch *statement.Statement) bool {
	if branch.Truth != statement.Stated {
		return false
	}
	writesJudged := slices.ContainsFunc(branch.Keys, func(key statement.Key) bool {
		return judged(loweringContext, branch.Schema, key.Name)
	})
	if !writesJudged {
		return false
	}
	bodyReadingValue := body()
	return !bodyReadingValue.restates(restatedSchema{written: branch, bodyAdmits: bodyReadingValue.bodyAdmits})
}

// judged reports whether schema's key is judged against what the body says: it
// is neither shapeless nor a `type` naming only null, which contributes the
// null.
func judged(loweringContext lowering.Ctx, schema *statement.Schema, key string) bool {
	return !shapeless(loweringContext, schema, key) && (key != "type" || len(effectiveTypes(schema)) > 0)
}

// restatedSchema is a schema a branch writes, for itself, a property or an
// element, or as an allOf conjunct of one, with what the body admits there and
// the place the body declares it, nil for the branch itself, which restates the
// body whole.
type restatedSchema struct {
	written    *statement.Statement
	bodyAdmits admitted
	bodyPlace  *place
}

// nestedSchema is a property or an element a restated schema writes, and the
// place the body declares it, nil where the body declares none.
type nestedSchema struct {
	written   *statement.Statement
	bodyPlace *place
}

// restates reports whether top, and each conjunct, property and element it
// writes at any depth, says nothing of shape the body does not. They are judged
// off a stack, so the walk adds no recursion cycle, and it visits the branch's
// tree once: bounded by the size of a tree the load phase holds
// (docs/compilers/openapi.md#source-budgets), while what each restates is read
// within the admissionReader's budget. Comparing a nested schema's text renders it again
// at each level, so restating one d levels deep renders about d squared nodes.
func (r *bodyReading) restates(top restatedSchema) bool {
	restatedSchemas := []restatedSchema{top}
	for len(restatedSchemas) > 0 {
		restated := restatedSchemas[len(restatedSchemas)-1]
		restatedSchemas = restatedSchemas[:len(restatedSchemas)-1]
		conjuncts, inner, ok := r.keysRestate(restated)
		if !ok {
			return false
		}
		for _, subschema := range conjuncts {
			restatedSchemas = append(restatedSchemas, restatedSchema{written: r.reader.loweringContext.Statements().Subschema(subschema), bodyAdmits: restated.bodyAdmits, bodyPlace: restated.bodyPlace})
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
// the body does not, and returns the allOf conjuncts, which restate what
// restated does, and the properties and element it writes, for restates to
// judge. A key declares none where it is not judged, a `$ref` landing where
// restated's declarations compose, or a `type`, `format`, `enum` or `const`
// every value c.bodyAdmits admits holds to. A boolean conjunct says nothing or
// only forbids. Keys are the statement's, which hold the keywords the model has
// no field for (docs/parser-library.md#unmodeled-keywords).
func (r *bodyReading) keysRestate(restated restatedSchema) ([]statement.Subschema, []nestedSchema, bool) {
	if !stated(restated.written.Schema) {
		return nil, nil, true
	}
	memoizingSchemaReader := r.reader.loweringContext.Statements()
	var inner []nestedSchema
	var conjuncts []statement.Subschema
	for _, key := range restated.written.Keys {
		switch {
		case !judged(r.reader.loweringContext, restated.written.Schema, key.Name):
		case key.Name == "allOf":
			conjuncts = restated.written.AllOf
		case key.Name == "properties":
			decls := r.declarationsAt(restated)
			for _, subschema := range restated.written.ObjectKeywords().Properties {
				inner = append(inner, nestedSchema{written: memoizingSchemaReader.Subschema(subschema), bodyPlace: decls.property(memoizingSchemaReader, subschema.Name)})
			}
		case key.Name == "items":
			if _, listed := listedItems(restated.written.Schema); listed {
				// A tuple, or a malformed list, which no element the body declares restates.
				return nil, nil, false
			}
			inner = append(inner, nestedSchema{written: memoizingSchemaReader.Subschema(restated.written.ArrayKeywords().Items), bodyPlace: r.declarationsAt(restated).items})
		case key.Name == refKeyword(restated.written):
			if !r.lands(restated) {
				return nil, nil, false
			}
		case !r.reader.holds(restated.bodyAdmits, restated.written.Schema, key.Name):
			return nil, nil, false
		}
	}
	return conjuncts, inner, true
}

// declarationsAt returns what the body declares of what restated nests: its
// own declarations for the branch itself, and what restated's place declares
// otherwise, each read the first time a restated schema nests something.
func (r *bodyReading) declarationsAt(restated restatedSchema) declarationSet {
	if restated.bodyPlace == nil {
		return r.declared()
	}
	return restated.bodyPlace.declares(&r.reader)
}

// nestedRestatement is what a property or an element a restated schema writes
// says of shape against what the body declares there (checkNested).
type nestedRestatement uint8

const (
	// nestedNewShape marks one the body declares nothing at: new shape.
	nestedNewShape nestedRestatement = iota
	// nestedSaysNothing marks one saying nothing whatever its keys.
	nestedSaysNothing
	// nestedOpen marks one whose own restated schema is judged in turn.
	nestedOpen
)

// checkNested returns the restated schema nested makes and what it says
// (nestedRestatement): new shape where the body declares nothing there; nothing
// whatever its keys where a boolean says nothing or only forbids what it is
// written for, a declaration written alike against one base says the same, or
// declarations admitting nothing together leave nothing to say; else its
// restated schema, open. What nested restates is what its declarations say
// together, each read as an admissionReader reads it, the keywords beside a
// $ref conjoining with it at every version
// (docs/compilers/openapi.md#ref-use-site).
func (r *bodyReading) checkNested(nested nestedSchema) (restatedSchema, nestedRestatement) {
	if nested.bodyPlace == nil {
		return restatedSchema{}, nestedNewShape
	}
	alike := func(schemaStatement *statement.Statement) bool {
		return sameText(r.reader.loweringContext, schemaStatement, nested.written)
	}
	if nested.written.Truth != statement.Stated || slices.ContainsFunc(nested.bodyPlace.decls, alike) {
		return restatedSchema{}, nestedSaysNothing
	}
	bodyAdmits := nested.bodyPlace.admits(&r.reader)
	if !bodyAdmits.reachable() {
		return restatedSchema{}, nestedSaysNothing
	}
	return restatedSchema{written: nested.written, bodyAdmits: bodyAdmits, bodyPlace: nested.bodyPlace}, nestedOpen
}

// lands reports whether the $ref restated writes lands on a schema
// restated's declarations compose, through allOf conjuncts and $refs, so it
// names what they already imply. The branch itself restates no declaration:
// unionBranchesDeclareShape settles a $ref branch, and a $ref conjunct of one
// declares shape as it does.
func (r *bodyReading) lands(restated restatedSchema) bool {
	if restated.bodyPlace == nil {
		return false
	}
	at, _ := declaredOf(r.reader.loweringContext, restated.written)
	return at != nil && slices.Contains(restated.bodyPlace.declares(&r.reader).composed, at)
}

// shapeless reports whether schema's keyword key declares no shape whatever it
// holds: a null that reads as the keyword left out, an extension, a keyword
// shapelessKeywords names, an identifier where nothing beneath it is read
// against it (namesNoBase), or an unevaluatedProperties other than false,
// which is validation logic where false closes the object
// (docs/ir/boundaries.md#validation-only-constructs).
func shapeless(loweringContext lowering.Ctx, schema *statement.Schema, key string) bool {
	if annotation.WritesKeywordLeftOut(schema, key) || strings.HasPrefix(key, "x-") || slices.Contains(shapelessKeywords, key) {
		return true
	}
	if TwinKeyword(loweringContext, schema, key) == "$id" {
		return namesNoBase(schema)
	}
	return key == "unevaluatedProperties" && !loweringContext.Statements().Subschema(schema.ObjectKeywords().UnevaluatedProperties).Truth.ReadsFalse()
}

// namesNoBase reports whether schema, which writes an identifier, writes no
// relative reference at any depth: then the base the identifier names is read
// by nothing, and it declares no shape. One that does names what that
// reference reaches.
func namesNoBase(schema *statement.Schema) bool {
	raw, err := annotation.RawFromNode(schema.Node)
	return err == nil && !annotation.WritesReference(raw)
}

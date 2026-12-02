// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// conjunctAtom is one conjunct of an allOf, as a disjoint report names it:
// its name below the composing schema, what it admits, and whether its read
// was cut short. Its null is the statement schemaStatement's, or, for keywords
// read apart from a $ref or an allOf they stand beside, those of the schema
// keywordsSchema.
// written is where the conjunct is written apart from the allOf, whose report
// of admitting nothing would be its own (toldWhereWritten): what a $ref entry
// lands on, or a `false` entry itself, and nil for any other.
type conjunctAtom struct {
	name            string
	admits          kindSet
	schemaStatement *statement.Statement
	keywordsSchema  *statement.Schema
	written         *statement.Statement
	// union is the branch set of a union read as one conjunct (unionAtoms),
	// whose null is any branch's.
	union []statement.Subschema
	cut   bool
	// null marks an atom whose own read admits null, which admits holds apart from
	// (entryAtomWithChosenUnion), so it admits a value whatever schemaStatement
	// reads.
	null bool
}

// noValue is how a disjoint report names a conjunct admitting no value at all.
const noValue = "no value"

// disjointNames names what each conjunct of comp, the allOf schema writes,
// states where they share no value: what their kinds leave (disjointAtoms),
// else, where those share a kind, what the election found apart
// (conjunctsApart).
func disjointNames(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition) []string {
	if names := disjointAtoms(loweringContext, schema, conjunctAtoms(loweringContext, schema, comp)); len(names) > 0 {
		return names
	}
	return conjunctsApart(loweringContext, schema)
}

// conjunctsApart names what each conjunct of the allOf schema writes states
// where the election reads them sharing no value though their kinds share one,
// as two enums sharing no member do: a value set by its member count
// (decision.apart). A null they share (nullShared) is a value, so it names none
// there.
func conjunctsApart(loweringContext lowering.Ctx, schema *statement.Schema) []string {
	names := decisionOf(loweringContext, schema).apart
	if len(names) == 0 {
		return nil
	}
	if nullShared(loweringContext, schema) {
		return nil
	}
	return names
}

// apartNames names what each conjunct of schema, as the election reads it,
// states where their reads share no value, the null included, admittedTogether
// being what they admit together: a value set by its members, any other by the
// kinds and formats it admits (conjunctWords), one admitting every kind left
// out, in the order of conjuncts. It names none where a conjunct admits no
// value by itself, which its own schema reports, or fewer than two are named;
// at the bottom, which reports itself, one is enough, such a conjunct named as
// admitting none.
func apartNames(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, conjuncts []conjunct, admittedTogether admitted, bottom bool) []string {
	if admittedTogether.reachable() {
		return nil
	}
	names := make([]string, 0, len(conjuncts))
	for _, conjunct := range conjuncts {
		name := conjunctName(schema, comp, conjunct)
		word := conjunctWords(loweringContext, name, conjunct)
		switch {
		case conjunct.read.reachable():
		case !bottom:
			return nil
		default:
			word = noValue
		}
		if word != "" {
			names = append(names, name+": "+word)
		}
	}
	if len(names) < 2 && !bottom || len(names) == 0 {
		return nil
	}
	return names
}

// conjunctWords spells what conjunct, a conjunct of a disjoint report named
// name, states: a value set by its members, the keywords beside the allOf
// writing one being named by its keyword already, and any other read as
// readWords spells it.
func conjunctWords(loweringContext lowering.Ctx, name string, conjunct conjunct) string {
	switch {
	case !conjunct.read.fixed:
		return readWords(conjunct.read)
	case conjunct.entry != nil:
		return fixedWords(loweringContext, conjunct.entry.schema, conjunct.read)
	case name == "const":
		return membersWords(name, []*yaml.Node{conjunct.schema.Const()})
	default:
		return membersWords("enum", conjunct.schema.Enum())
	}
}

// conjunctName is how a disjoint report names conjunct, a conjunct of comp, the
// allOf s writes, as conjunctAtoms names one: the keywords beside the allOf by
// the value set or the type they write, an entry by its path, a $ref written
// beside other keys by its own.
func conjunctName(schema *statement.Schema, comp allOfComposition, conjunct conjunct) string {
	switch {
	case conjunct.entry != nil && conjunct.entry.split && comp.writesBeside(conjunct.entry.pointer):
		return comp.entryPath(conjunct.entry.pointer) + "/$ref"
	case conjunct.entry != nil:
		return comp.entryPath(conjunct.entry.pointer)
	case schema.Const() != nil:
		return "const"
	case enumWritten(schema):
		return "enum"
	default:
		return "type"
	}
}

// readWords spells what read, no value set, admits for a disjoint report: its
// kinds, null aside, with the formats it is held to, and nothing for a read
// admitting every kind and held to none.
func readWords(read admitted) string {
	formats := make([]string, 0, len(read.forms))
	for _, scalarForm := range read.forms {
		formats = append(formats, scalarForm.spelled)
	}
	kinds := read.kinds &^ kindNull
	switch {
	case len(formats) == 0 && kinds == everyKindButNull:
		return ""
	case len(formats) == 0:
		return instanceWords(kinds)
	case kinds == everyKindButNull:
		return "format " + strings.Join(formats, ", ")
	default:
		return instanceWords(kinds) + " of format " + strings.Join(formats, ", ")
	}
}

// contradictionShape describes what the refinement refinementValue of schema,
// whose conjuncts share no value, lowered as, for diagDisjointConjuncts: the
// closed empty Enum of sets sharing no member, else the value set elected
// before them, else what the keywords beside the allOf write, a family or a
// type, else the top type, where they write neither. No union is the principal
// of conjuncts sharing no value: decideRefinement reads them so only where none
// is (unionPrincipal).
func contradictionShape(refinementValue refinement, schema *statement.Schema) string {
	if refinementValue.sharesNoMember {
		// The set elected lowers to the closed empty Enum, a const among them.
		return "a closed enum with no member"
	}
	if chosenSet := chosenSetKeyword(refinementValue, schema); chosenSet != "" {
		return "its " + chosenSet
	}
	if kinds := declaredInstanceTypes(schema); kinds != everyKindButNull {
		return "the " + instanceWords(kinds) + " its type names"
	}
	return "the top type"
}

// builtShape names what a position electing no allOf entry lowered as, for
// diagDisjointConjuncts: target, the reference it lowered to, where that is a
// primitive, the top type for any, and else positionNode, the node it built and
// target names, by its kind (nodeShape).
func builtShape(positionNode ir.TypeDef, target ir.TypeID) string {
	primitive, isPrimitive := strings.CutPrefix(string(target), string(ir.PrimitiveTypeID("")))
	switch {
	case !isPrimitive:
		return nodeShape(positionNode.Kind())
	case ir.PrimitiveKind(primitive) == ir.PrimitiveAny:
		return "the top type"
	default:
		return primitiveNoun(ir.PrimitiveKind(primitive))
	}
}

// disjointAtoms names what each of atoms, the conjuncts of the allOf schema
// writes, admits where they share no value, and returns nil where they share
// one (docs/compilers/openapi.md#allof-disjoint-conjuncts), a null every
// conjunct may admit among them (nullShared). A read cut short decides nothing.
// A conjunct admitting nothing whose schema reports it where it is written
// leaves the report to it, but at the bottom, schema's own lowering. One
// conjunct contradicts nothing, so a lone `type: "null"` beside what takes its
// null away draws nil too, but one admitting nothing by itself is named.
func disjointAtoms(loweringContext lowering.Ctx, schema *statement.Schema, atoms []conjunctAtom) []string {
	kindsTogether := everyKindButNull
	for _, atom := range atoms {
		if atom.cut {
			return nil
		}
		kindsTogether &= atom.admits
	}
	if kindsTogether != 0 {
		return nil
	}
	if nullShared(loweringContext, schema) {
		return nil
	}
	var names []string
	// A false entry leaves the composition no value, as the bottom does, so
	// the position reports itself beside the entry's own report.
	void, bottom := false, bottomAt(loweringContext, schema) || slices.ContainsFunc(atoms, func(atom conjunctAtom) bool {
		return atom.written != nil && atom.written.Truth.ReadsFalse()
	})
	for _, atom := range atoms {
		switch {
		case !admitsNoValue(loweringContext, atom):
			if atom.admits != everyKindButNull {
				names = append(names, atom.name+": "+atomWords(loweringContext, atom))
			}
		case !bottom && atom.written != nil && toldWhereWritten(loweringContext, atom.written):
			return nil
		default:
			names, void = append(names, atom.name+": "+noValue), true
		}
	}
	if len(names) < 2 && !void {
		return nil
	}
	return names
}

// conjunctAtoms returns the conjuncts of comp, in order: the `type` s writes
// beside it, the value set it writes there (valueSetAtom), each union s writes
// beside it that shares no kind with the rest (unionLeavesNoBranch) or declares no
// shape, else the one it passes over (passedOver), and each flattened entry:
// a wrapper by its own `type`, an entry nested past statement.MaxFlattenDepth
// as cut, an inline entry writing two unions as the one it elects and the
// other, and a $ref entry writing keywords that narrow what it admits as the
// reference and the keywords beside it.
func conjunctAtoms(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition) []conjunctAtom {
	out := make([]conjunctAtom, 0, 4+len(comp.entries))
	out = append(out, conjunctAtom{name: "type", admits: declaredInstanceTypes(schema), keywordsSchema: schema})
	if atom, ok := valueSetAtom(loweringContext, schema); ok {
		out = append(out, atom)
	}
	if readLoweredUnion(loweringContext, schema).besideRest == unionLeavesNoBranch || declaresUnion(schema) && !unionBranchesDeclareShape(loweringContext, schema) {
		out = append(out, writtenUnionAtoms(loweringContext, "", schema)...)
	} else if passed, ok := passedOver(loweringContext, schema, schema); ok {
		out = append(out, unionAtoms(loweringContext, string(passed), passed.branchesOf(schema))...)
	}
	for _, entry := range comp.entries {
		name := comp.entryPath(entry.pointer)
		admission := composedEntryAdmission(loweringContext, schema, entry.schema)
		ref, _ := declaredOf(loweringContext, entry.schema)
		passed, passes := passedOver(loweringContext, schema, entry.schema.Schema)
		switch {
		case entry.wrapper:
			out = append(out, conjunctAtom{name: name, admits: declaredInstanceTypes(entry.schema.Schema), keywordsSchema: entry.schema.Schema})
		case entry.split && comp.writesBeside(entry.pointer):
			out = append(out, conjunctAtom{name: name + "/$ref", admits: admission.admits, schemaStatement: entry.schema, written: ref})
		case passes && entry.schema.Ref == nil:
			out = append(out, entryAtomWithChosenUnion(loweringContext, schema, entry, name, ref))
			out = append(out, unionAtoms(loweringContext, joinedPath(name, string(passed)), passed.branchesOf(entry.schema.Schema))...)
		default:
			atom := conjunctAtom{name: name, admits: admission.admits, schemaStatement: entry.schema, cut: entry.capped, written: ref}
			if entry.schema.Truth.ReadsFalse() {
				atom.written = entry.schema
			}
			out = append(out, atom)
		}
	}
	return out
}

// refinedAtoms returns the conjuncts of r's composition as conjunctAtoms reads
// them, but for an inline principal lowering to a value set whose keywords
// leave it no kind, which is read as the same keywords beside the allOf are:
// its `type`, its set and each union it writes, a set holding no value its own
// type admits saying so where it is written (valueSetAtom), as the dispatch of
// competing keywords lowers it there (chosenSetConjunct).
func refinedAtoms(loweringContext lowering.Ctx, schema *statement.Schema, refinementValue refinement) []conjunctAtom {
	atoms := conjunctAtoms(loweringContext, schema, refinementValue.comp)
	entry, ok := valueSetPrincipal(refinementValue)
	if !ok {
		return atoms
	}
	at := slices.IndexFunc(atoms, func(atom conjunctAtom) bool { return atom.schemaStatement == entry.schema })
	if at < 0 || atoms[at].admits != 0 {
		return atoms
	}
	name, entrySchema := atoms[at].name, entry.schema.Schema
	own := []conjunctAtom{{name: name + "/type", admits: declaredInstanceTypes(entrySchema), keywordsSchema: entrySchema}}
	if atom, written := valueSetAtom(loweringContext, entrySchema); written {
		atom.name = name + "/" + atom.name
		own = append(own, atom)
	}
	own = append(own, writtenUnionAtoms(loweringContext, name, entrySchema)...)
	return slices.Concat(atoms[:at], own, atoms[at+1:])
}

// valueSetAtom returns the enum or the const schema writes beside its allOf as
// a conjunct, as one an entry writes is
// (docs/compilers/openapi.md#allof-refinement): the kinds its members leave,
// null aside (valueKinds), its read cut where no reading converts them, and
// false where schema writes neither. It is written at schema, whose report that
// the set holds no value its type admits leaves this report none to make
// (toldWhereWritten).
func valueSetAtom(loweringContext lowering.Ctx, schema *statement.Schema) (conjunctAtom, bool) {
	name, members := "enum", schema.Enum()
	switch {
	case enumWritten(schema):
	case schema.Const() != nil:
		name, members = "const", []*yaml.Node{schema.Const()}
	default:
		return conjunctAtom{}, false
	}
	unread := memberSetOf(loweringContext, valueSetOf{schema, name}, members).unread
	return conjunctAtom{name: name, admits: valueKinds(loweringContext, schema), keywordsSchema: schema, written: loweringContext.Statements().Read(schema), cut: unread}, true
}

// toldWhereWritten reports whether schemaStatement, written apart from the
// allOf naming it and admitting no value, says so where it is written, so the
// allOf need not: it reads as `false`
// (docs/compilers/openapi.md#allof-false-branch), its value set holds no value
// its own type admits (docs/compilers/openapi.md#enum-const), its allOf's
// conjuncts share no kind, which this report reads at it, or no branch of a
// union beside its body lives, of whatever kind the body is (keepsDeadUnion). A
// $ref to a schema admitting no value is read through, up to maxAdmissionReads
// hops; nothing else is reported elsewhere.
func toldWhereWritten(loweringContext lowering.Ctx, schemaStatement *statement.Statement) bool {
	for range maxAdmissionReads {
		switch {
		case schemaStatement.Truth.ReadsFalse():
			return true
		case schemaStatement.Truth != statement.Stated:
			return false
		case (enumWritten(schemaStatement.Schema) || schemaStatement.Const() != nil) && declaredInstanceTypes(schemaStatement.Schema)&valueKinds(loweringContext, schemaStatement.Schema) == 0:
			return true
		case schemaStatement.Ref == nil && len(schemaStatement.AllOf) > 0:
			return conjunctsShareNothing(loweringContext, schemaStatement.Schema)
		case schemaStatement.Ref == nil && keepsDeadUnion(loweringContext, schemaStatement.Schema):
			return true
		}
		next, _ := declaredOf(loweringContext, schemaStatement)
		if next == nil || !admitsNoValue(loweringContext, conjunctAtom{admits: admissionOf(loweringContext, next).admits, schemaStatement: next}) {
			return false
		}
		schemaStatement = next
	}
	return false
}

// conjunctsShareNothing reports whether the conjuncts of the allOf schema
// writes, read as a disjoint report reads them, share no kind. A read cut short
// admits more than the schema does, never less, so it never makes them share
// nothing.
func conjunctsShareNothing(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	at, _ := siteOf(schema)
	kindsTogether := everyKindButNull
	for _, atom := range conjunctAtoms(loweringContext, schema, allOfEntries(loweringContext, schema, at.Pointer)) {
		kindsTogether &= atom.admits
	}
	return kindsTogether == 0
}

// entryAtomWithChosenUnion is the inline entry allOfEntryValue of schema's
// allOf, named name, writing two unions, as a conjunct beside the one it passes
// over: its own keywords and the union it elects.
func entryAtomWithChosenUnion(loweringContext lowering.Ctx, schema *statement.Schema, allOfEntryValue allOfEntry, name string, ref *statement.Statement) conjunctAtom {
	admissionReader := newAdmissionReader(loweringContext)
	chosenBranches := loweredKeyword(loweringContext, schema, allOfEntryValue.schema.Schema).branchesOf(allOfEntryValue.schema.Schema)
	read := admissionReader.written(allOfEntryValue.schema.Schema, admissionReader.nullable).and(admissionReader.union(chosenBranches))
	return conjunctAtom{name: name, admits: read.kinds &^ kindNull, null: read.kinds&kindNull != 0, schemaStatement: allOfEntryValue.schema,
		cut: admissionReader.incomplete() || allOfEntryValue.capped, written: ref}
}

// writtenUnionAtoms returns the atoms of the oneOf and the anyOf schema
// writes, in that order, each named by its path from the position below path
// (unionAtoms).
func writtenUnionAtoms(loweringContext lowering.Ctx, path string, schema *statement.Schema) []conjunctAtom {
	out := make([]conjunctAtom, 0, len(unionKeywords))
	for _, union := range unionKeywords {
		out = append(out, unionAtoms(loweringContext, joinedPath(path, string(union)), union.branchesOf(schema))...)
	}
	return out
}

// unionAtoms returns the union keyword names, written beside an allOf with
// branches, as one conjunct admitting what any branch does, and none where it
// writes none.
func unionAtoms(loweringContext lowering.Ctx, keyword string, branches []statement.Subschema) []conjunctAtom {
	if len(branches) == 0 {
		return nil
	}
	atom := conjunctAtom{name: keyword, union: branches}
	for _, branch := range branches {
		admission := admissionOf(loweringContext, loweringContext.Statements().Subschema(branch))
		atom.admits |= admission.admits
	}
	return []conjunctAtom{atom}
}

// nullShared reports whether the conjuncts of the allOf schema writes may share
// a null: the schema's verdict admits it wherever the IR holds it, so one
// keeping it out, a union none of whose branches admits it among them, leaves
// none to share.
func nullShared(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return nullVerdictReadingsOf(loweringContext, loweringContext.Statements().Read(schema)).mayAdmit(loweringContext)
}

// admitsNoValue reports whether atom admits no value by itself, the null
// included as nulls reads it, which makes it its own schema's to report rather
// than the allOf's.
func admitsNoValue(loweringContext lowering.Ctx, atom conjunctAtom) bool {
	if atom.admits != 0 || atom.null {
		return false
	}
	switch {
	case atom.schemaStatement != nil:
		return !nullVerdictReadingsOf(loweringContext, atom.schemaStatement).mayAdmit(loweringContext)
	case atom.union != nil:
		return !slices.ContainsFunc(atom.union, func(branch statement.Subschema) bool {
			return nullVerdictReadingsOf(loweringContext, loweringContext.Statements().Subschema(branch)).mayAdmit(loweringContext)
		})
	default:
		return typeNullVerdict(atom.keywordsSchema) != nullAdmittedByReference
	}
}

// diagDisjointConjuncts is the one report an allOf whose conjuncts share no
// value draws, at schema, which writes them and lowered as shape: what it
// names the conjuncts of (disjointSubject), each with what it states, what
// schema lowered as and the unions it keeps (keptDeadUnions), and that one of
// them is to be removed or corrected.
func diagDisjointConjuncts(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, shape string) []ir.Diagnostic {
	if len(comp.disjoint) == 0 {
		return nil
	}
	names := slices.Clone(comp.disjoint)
	slices.SortStableFunc(names, compareConjunctNames)
	subject, one := disjointSubject(names)
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, comp.pointer,
		"no value satisfies %s (%s); lowered as %s%s — remove or correct %s",
		subject, strings.Join(names, ", "), shape, keptDeadUnions(loweringContext, schema), one)}
}

// disjointSubject is what a disjoint report naming names says no value
// satisfies, and which of them to correct: each keyword beside the allOf it
// names, then every allOf entry where it names one, and one entry where it
// names entries alone, one of them otherwise.
func disjointSubject(names []string) (string, string) {
	var items []string
	entries := false
	for _, name := range names {
		path, _, _ := strings.Cut(name, ": ")
		switch {
		case strings.HasPrefix(path, "allOf/"):
			entries = true
		case !slices.Contains(items, "the "+path):
			items = append(items, "the "+path)
		}
	}
	one := "one of them"
	if entries {
		if len(items) == 0 {
			one = "one entry"
		}
		items = append(items, "every allOf entry")
	}
	switch len(items) {
	case 1:
		return items[0], one
	case 2:
		return "both " + items[0] + " and " + items[1], one
	default:
		return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1] + " together", one
	}
}

// composedShape is the shape a composition lowers to, for diagDisjointConjuncts,
// as nodeShape names a Model.
const composedShape = `a node of kind "model"`

// bottomShape is the shape conjuncts sharing no kind lower to, for
// diagDisjointConjuncts.
const bottomShape = "the closed model with no member a false schema lowers to"

// unionShape is the shape schema, a position lowering to the union its
// conjunction elects of two, lowers to, for diagDisjointConjuncts: that union,
// by its path from the position.
func unionShape(loweringContext lowering.Ctx, schema *statement.Schema) string {
	loweredUnion, _ := readConjunction(loweringContext, schema).loweredUnion()
	return "its " + strings.TrimPrefix(string(loweredUnion.rel)+"/"+string(loweredUnion.keyword), "/")
}

// diagUnionsShareNothing is the warning schema, written at pointer and writing
// a oneOf and an anyOf, draws where the two share no value (pairApart), a null
// only where both may admit it, as the same two on its allOf's entries draw
// (docs/compilers/openapi.md#allof-disjoint-conjuncts): each named by its
// keyword, and the position lowered as shape.
func diagUnionsShareNothing(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, shape string) []ir.Diagnostic {
	comp := allOfComposition{pointer: pointer}
	comp.disjoint = pairApart(loweringContext, schema)
	return diagDisjointConjuncts(loweringContext, schema, comp, shape)
}

// keywordRank orders the keywords a disjoint report names a conjunct by: an
// entry itself, then the type, the value set, the $ref, the oneOf and the
// anyOf it writes.
var keywordRank = map[string]int{"": -1, "type": 0, "enum": 1, "const": 1, "$ref": 2, string(oneOfKeyword): 3, string(anyOfKeyword): 4}

// compareConjunctNames orders two names of a disjoint report as every report
// lists them: by where each is written (provenance.ComparePointers), the
// keywords beside the allOf, which have no path, first, and an entry before
// its own keywords, the keywords of one schema by keywordRank.
func compareConjunctNames(a, b string) int {
	pathA, _, _ := strings.Cut(a, ": ")
	pathB, _, _ := strings.Cut(b, ": ")
	pointerA, keywordA := splitConjunctName(pathA)
	pointerB, keywordB := splitConjunctName(pathB)
	if pointerA != pointerB {
		return provenance.ComparePointers(jsontext.Pointer("/"+pointerA), jsontext.Pointer("/"+pointerB))
	}
	return cmp.Compare(keywordRank[keywordA], keywordRank[keywordB])
}

// splitConjunctName is the path of the schema name is written on and the
// keyword it names there, empty where name is a whole entry's path.
func splitConjunctName(name string) (string, string) {
	path, keyword, ok := strings.CutLast(name, "/")
	switch {
	case !ok:
		return "", name
	case keywordRank[keyword] > 0 || keyword == "type":
		return path, keyword
	default:
		return name, ""
	}
}

// pairApartKey keys what pairApart read of a position.
type pairApartKey struct{ schema *statement.Schema }

// pairApart names the oneOf and the anyOf written for the position schema,
// beside its allOf or on its inline entries at any depth, where they share no
// value as an admissionReader reads them, value sets included and a null only
// where both admit it: each by where it is written and what it admits, nothing
// being noValue, in the order every report names them (compareConjunctNames).
// It is nil where they share one, the read is cut short, or no pair is written.
// Read once a run, so every spelling reads one answer
// (docs/compilers/openapi.md#competing-keywords).
func pairApart(loweringContext lowering.Ctx, schema *statement.Schema) []string {
	return pairReadingOf(loweringContext, schema).apart
}

// unionPairReading is what a position's oneOf and anyOf admit together: named
// apart where nothing, and whether null alone.
type unionPairReading struct {
	apart     []string
	nullAlone bool
}

// pairReadingOf reads the pair pairApart describes, once a run.
func pairReadingOf(loweringContext lowering.Ctx, schema *statement.Schema) unionPairReading {
	return lowering.ReadOncePerRun(loweringContext, pairApartKey{schema}, func() unionPairReading {
		comp := allOfEntries(loweringContext, schema, "")
		if !writesUnionPair(schema, comp) {
			return unionPairReading{}
		}
		admissionReader := newAdmissionReader(loweringContext)
		admissionReader.nullable = definesNullableFor(loweringContext, schema)
		tally := unionPairTally{admittedTogether: admitted{kinds: kindAny}}
		tally.read(&admissionReader, "", schema)
		for _, entry := range comp.entries {
			if entry.schema.Ref == nil && declaresUnion(entry.schema.Schema) {
				tally.read(&admissionReader, comp.entryPath(entry.pointer), entry.schema.Schema)
			}
		}
		if admissionReader.incomplete() {
			return unionPairReading{}
		}
		if tally.admittedTogether.reachable() || len(tally.names) < 2 {
			return unionPairReading{nullAlone: tally.admittedTogether.reachable() && tally.admittedTogether.kinds == kindNull && !tally.nullUnion}
		}
		slices.SortFunc(tally.names, compareConjunctNames)
		return unionPairReading{apart: tally.names}
	})
}

// unionPairTally is what pairApart has read of a position's unions: what they
// admit together, each named by what it admits, and whether one admits null
// alone.
type unionPairTally struct {
	admittedTogether admitted
	names            []string
	nullUnion        bool
}

// read adds the oneOf and the anyOf schema writes, at the path at from the
// position, as admissionReaderValue reads each.
func (tally *unionPairTally) read(admissionReaderValue *admissionReader, at string, schema *statement.Schema) {
	for _, union := range unionKeywords {
		branches := union.branchesOf(schema)
		if len(branches) == 0 {
			continue
		}
		read := admissionReaderValue.union(branches)
		tally.admittedTogether = tally.admittedTogether.and(read)
		tally.nullUnion = tally.nullUnion || read.reachable() && read.kinds == kindNull
		// A union admitting no value leaves every branch of the other dead,
		// so no union read here is one (readLoweredUnion).
		if word := unionWords(admissionReaderValue.loweringContext, branches, read); word != "" {
			tally.names = append(tally.names, strings.TrimPrefix(at+"/"+string(union), "/")+": "+word)
		}
	}
}

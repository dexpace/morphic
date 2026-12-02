// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/ir"
)

// Merger is what folding the declarations of one field reads besides them, as
// values, so a test drives a fold with a map and a stub walk rather than a
// document. ModelPropertyDeclarations.Settle runs it once every node exists.
type Merger struct {
	// Reg is the registry every lowering left. The judgment compares what two
	// references point at there, not the references themselves.
	Reg ir.TypeRegistry
	// IDs derives, for the model's document, the identity a field named for a
	// pointer takes (identify).
	IDs ids.DocumentIDNamespace
	// Doc places what a fold reports.
	Doc provenance.Doc
	// Sources names the documents a declaration's Provenance.Source indexes,
	// so a report names the one an entry carried a declaration from
	// (placeName).
	Sources []ir.SourceInfo
	// AliasChainAnswerMemos holds merge's answers about the run's alias
	// chains, through the index the run's settlements are handed: built once a
	// run, so a chain many models' folds read is read once.
	AliasChainAnswerMemos *AliasChainAnswerMemos
	// ValueAdmissionReader judges whether a type admits a value
	// (NewFoldValueAdmissionReader), over the registry the run's memos
	// read: a fold judges each value a declaration gives with it (adopts).
	ValueAdmissionReader *ir.ValueAdmissionReader
	// Discarded, when non-nil, records every TypeID carried by a declaration
	// that a fold superseded or dropped so post-settlement pruning can remove
	// it if nothing else reaches it.
	Discarded map[ir.TypeID]bool
	// DiscardedSites, when non-nil, records source provenances whose losing
	// declaration could not be preserved verbatim under Unmodeled so
	// post-settlement pruning can seed any landings beneath them.
	DiscardedSites *[]ir.Provenance
	// Walk is the walk that declared the field.
	Walk FieldDeclarationContext
}

// FieldDeclarationContext is what a fold asks of the walk that declared the
// field.
type FieldDeclarationContext interface {
	// Mint registers node, which represents the declarations of the field
	// pointer names (fieldSpan), or for what their types hold at a position
	// below it, and returns the ID it is registered under. It fills what in
	// node's TypeCommon names and places the node, and an enum's member IDs:
	// the lowering's to derive. The fold reads what it mints, so it registers
	// at once. carried holds where each part of a model composing the
	// declarations' types, Base first (ir.ComposedOf), was carried, and assembled
	// what a node no schema is written at is assembled from
	// (folding.assembled); each is nil otherwise.
	Mint(pointer jsontext.Pointer, node ir.TypeDef, brought, assembled []jsontext.Pointer) ir.TypeID
	// Primitive returns the ID of the primitive of kind, registering it where
	// no lowering has: a node the fold builds may name a primitive no
	// declaration's type names, as a format a intersect gives a bare kind does.
	Primitive(kind ir.PrimitiveKind) ir.TypeID
	// Interned reports whether a node sits at the pointer at names, read in
	// at's own document, which only the finished registry can answer.
	Interned(at ir.Provenance) bool
	// InDiscriminatorHierarchy reports whether the declaration written at at,
	// read in its own document, writes a $ref landing on a schema that takes
	// part in a discriminator hierarchy, as a written allOf's choice reads one:
	// the fold chooses the Base of a field's composition alike.
	InDiscriminatorHierarchy(at ir.Provenance) bool
	// IsComposedOf reports whether id is composed of target: a path of one
	// edge or more along ir.ComposedOf leads from one to the other, at any
	// depth.
	IsComposedOf(id, target ir.TypeID) bool
	// DeclarationsAdmitAlike reports whether the declarations at a and at b
	// admit exactly the same values, each read in its own document and
	// dialect, judged on the
	// nodes they lowered to, or on the text each writes and what each $ref in
	// it lands on: under an $id naming another URI, or in another document, a
	// $ref spelled alike may name another schema. Where that cannot be shown
	// they are not alike. The fold asks it only of nodes or text keeping a
	// reference (annotation.WritesReference).
	DeclarationsAdmitAlike(a, b ir.Provenance) bool
	// NodesAdmitAlike reports whether the nodes a and b admit exactly the same
	// values, each read where it was written, an alias adding nothing read as
	// the end of its chain; where that cannot be shown, they do not.
	NodesAdmitAlike(a, b ir.TypeID) bool
	// AnnotationsCarried reports whether the nodes chosen and other admit
	// alike, as NodesAdmitAlike reads them, and, where they do, whether
	// chosen's nodes give every annotation other's give: each title,
	// description, external link and deprecation, at the same place, or for one
	// an alias says, anywhere on the chain. A field taking chosen for other
	// drops what it does not.
	AnnotationsCarried(kept, other ir.TypeID) AnnotationCarriage
	// Admits reports what the schema written at a node's provenance, read in
	// its own document and dialect, admits of the instances of kind: every
	// one, as `properties` alone admits a string
	// (docs/compilers/openapi.md#allof-redeclared-property); none, as `not`
	// of a type refuses that type's; or some, as a bound refuses some
	// integers. It is exact where the read follows all the source writes; one
	// it cannot place, or one writing what the read does not follow but which
	// could refuse a value of some kind, is not, and decides nothing.
	Admits(at ir.Provenance, kind JSONInstanceKind) (admits KindAdmission, exact bool)
}

// AnnotationCarriage is what a type chosen for another carries of it
// (FieldDeclarationContext.AnnotationsCarried).
type AnnotationCarriage uint8

// What a type chosen for another carries of it.
const (
	// TypesAdmitApart is two types not shown to admit alike, whose
	// annotations are read for nothing.
	TypesAdmitApart AnnotationCarriage = iota
	// AlikeAnnotatedApart is two types admitting alike, the chosen one's nodes
	// dropping an annotation the other's give.
	AlikeAnnotatedApart
	// AlikeAnnotationsCarried is two types admitting alike, the chosen one's
	// nodes giving every annotation the other's give.
	AlikeAnnotationsCarried
)

// KindAdmission is what a schema's source admits of the instances of one
// kind (FieldDeclarationContext.Admits).
type KindAdmission uint8

// What a schema's source admits of one kind's instances.
const (
	// AdmitsSomeOfKind is a source admitting some instances of the kind and
	// refusing others, or one whose read cannot tell.
	AdmitsSomeOfKind KindAdmission = iota
	// AdmitsEveryOfKind is a source admitting every instance of the kind.
	AdmitsEveryOfKind
	// AdmitsNoneOfKind is a source refusing every instance of the kind.
	AdmitsNoneOfKind
)

// JSONInstanceKind is a kind of JSON instance, which every value of a type a
// structure is judged against is (FieldDeclarationContext.Admits).
type JSONInstanceKind uint8

// The kinds of JSON instance. An integer is a number with no fraction, which
// a schema may admit apart from the others.
const (
	InstanceString JSONInstanceKind = iota + 1
	InstanceInteger
	InstanceNumber
	InstanceBoolean
	InstanceArray
	InstanceObject
	InstanceNull
)

// resolve looks the type id names up in the registry.
func (g *Merger) resolve(id ir.TypeID) (ir.TypeDef, bool) {
	typeDef, ok := g.Reg[id]
	return typeDef, ok
}

// judgeAt is the judgment over g's registry of two declarations whose types
// are written at a and b (declaration.sites).
func (g *Merger) judgeAt(a, b []ir.Provenance) typeJudge {
	return typeJudge{registryReader: g.registryReader(), sites: declarationSites{walk: g.Walk, written: [2][]ir.Provenance{a, b}}}
}

// registryReader is what g's judgments read of the registryReader and its alias chains.
func (g *Merger) registryReader() registryReader {
	return registryReader{resolve: g.resolve, answerMemos: g.AliasChainAnswerMemos, admission: g.ValueAdmissionReader}
}

// declarationIndex is where a declaration sits among the declarations of one
// field a fold judges, in declaration order. A member's index among its
// position's members is a plain int, since a position nested below the field
// holds fewer members than the field has declarations.
type declarationIndex int

// declaration is one declaration of a field, as the walk lowered it, and how
// to render it verbatim.
type declaration struct {
	property ir.Property
	source   DeclarationConstructRenderer
	// secretBy names the heuristics that set property.Secret, empty where a
	// keyword declared it. property.Provenance.Inferred cannot say: one marker
	// covers every fact a promotion read into the declaration.
	secretBy ir.Inferred
	// order is where the walk met the declaration among the model's
	// declarations and entries (ModelPropertyDeclarations).
	order int
	// via is the entry bringing a declaration another model holds, which stays
	// declared there, so nothing keeps it verbatim and a report about it sits
	// at the entry; nil for one the model declares itself.
	via *composedEntry
	// typeAt is where the nodes of the type of a declaration an entry brings
	// may be written (Declared.TypeAt), and owner the model declaring it.
	typeAt []ir.Provenance
	owner  ir.TypeID
	// valueWrittenAt is, for a settled member an entry brings, where the value of
	// each field its fold took from one declaration is written
	// (Declared.ValueAt), by the field's name in a report.
	valueWrittenAt map[string]ir.Provenance
}

// sites is where the nodes of d's type may be written, which tells one
// hoisted at its declaration from one a $ref carried there (hoistedAt): where
// d is written, or, for a declaration an entry brings, where its part says,
// since a member a part settled keeps its first declaration's identity
// whichever gave its type.
func (d declaration) sites() []ir.Provenance {
	if d.via != nil {
		return d.typeAt
	}
	return []ir.Provenance{d.property.Provenance}
}

// assemblyPointer is where the model writes d, the entry bringing it or d
// itself, which places a node the fold assembles from d or mints for it
// (assembledFrom, builder.compose). A report about d sits where d is written
// (fieldPlace).
func (d declaration) assemblyPointer() jsontext.Pointer {
	if d.via != nil {
		return d.via.at
	}
	return d.property.Provenance.Pointer
}

// keptAs says what becomes of d where the field does not carry all it says:
// kept verbatim beside the field, or left declared on the model holding it,
// which the flattening still reads.
func (d declaration) keptAs() string {
	if d.via != nil {
		return "stays declared on its model"
	}
	return "is kept verbatim under Unmodeled"
}

// fold returns the property decls make together under allOf intersection
// (docs/compilers/openapi.md#allof-redeclared-property), its value sites
// (singleSource), and what it reports. decls is every declaration of one wire
// name, at least two, in declaration order; the field keeps the identity of the
// one identityDeclaration chooses unless another model carries it (identify).
// Declaration order decides only a tie, reported, going to the later as the
// flattening's override does. What a declaration says that the field does not
// carry is reported there and kept verbatim.
//
// A fold judges every pair of declarations, so it judges at most
// maxFoldDeclarations of them (judgedFirst, keepUnjudged).
func (g *Merger) fold(decls []declaration) (ir.Property, map[string]ir.Provenance, []ir.Diagnostic) {
	judged, _ := judgedFirst(g, decls)
	schema, key := fieldSpan(judged)
	merged, valueWrittenAt, diags := g.foldAt(decls, key, nil)
	g.identify(&merged, judged, schema, key)
	return merged, valueWrittenAt, diags
}

// foldAt is fold with no identity of its own, minting what it must under
// field, placed by assembled where no declaration names field
// (folding.assembled).
func (g *Merger) foldAt(decls []declaration, fieldPointer jsontext.Pointer, assembled []jsontext.Pointer) (ir.Property, map[string]ir.Provenance, []ir.Diagnostic) {
	folding, past := g.runFold(decls, fieldPointer, assembled)
	merged, diags := folding.finish()
	return merged, folding.valueWrittenAt, append(diags, g.keepUnjudged(&merged, past)...)
}

// runFold runs the fold of decls but those past maxFoldDeclarations, which it
// returns, to its last setting, its reports noted and not yet said
// (folding.finish).
func (g *Merger) runFold(decls []declaration, field jsontext.Pointer, assembled []jsontext.Pointer) (*fieldFold, []declaration) {
	judged, past := judgedFirst(g, decls)
	folding := newFieldFold(g.withFoldReader(), judged, field)
	folding.assembled = assembled
	folding.foldType()
	keepAnnotatedCopies(folding)
	folding.foldConstraints()
	folding.foldValues()
	folding.foldUse()
	folding.foldDocs()
	folding.foldAnnotations()
	folding.foldUnmodeled()
	keepApart(folding)
	return folding, past
}

// maxFoldDeclarations bounds the declarations of one field a fold judges
// (styleguide bounded-everything rule). Judging every pair costs the square of
// their number, which a document of many allOf entries redeclaring one field
// could drive past any time budget; a real one declares a field a handful of
// times.
const maxFoldDeclarations = 64

// judgedFirst splits decls, in declaration order, into the declarations a
// fold judges, the first maxFoldDeclarations written (compareSourceOrder),
// still in declaration order, and the rest, the first written first, so no
// order of the declarations decides which are cut.
func judgedFirst(merger *Merger, decls []declaration) (judged, past []declaration) {
	if len(decls) <= maxFoldDeclarations {
		return decls, nil
	}
	order := writtenOrder(merger, decls)
	cut := make([]bool, len(decls))
	for _, i := range order[maxFoldDeclarations:] {
		cut[i] = true
		past = append(past, decls[i])
	}
	for i, declaration := range decls {
		if !cut[i] {
			judged = append(judged, declaration)
		}
	}
	return judged, past
}

// keepUnjudged keeps each declaration past the bound that the model declares
// verbatim beside merged, leaves each another model holds declared there, and
// reports at the first of them written, where it is written (fieldPlace), that
// the fold judged none: what they say is kept, not taken into the field.
func (g *Merger) keepUnjudged(merged *ir.Property, past []declaration) []ir.Diagnostic {
	if len(past) == 0 {
		return nil
	}
	diags := []ir.Diagnostic{diag.Newf(ir.SeverityError, diag.BudgetExceeded, fieldPlace(g, past[0], fieldGivenTogether),
		"field %q is declared %d times, past the %d declarations one fold judges; the %d written after them are "+
			"unjudged, and each the model declares is kept verbatim under Unmodeled",
		merged.WireName, maxFoldDeclarations+len(past), maxFoldDeclarations, len(past))}
	for _, declaration := range past {
		if declaration.via == nil {
			diags = append(diags, g.keepPassedOverDeclaration(merged, declaration.property.Provenance, declaration.source)...)
		}
	}
	return diags
}

// fieldFold is one fold in progress.
type fieldFold struct {
	g     *Merger
	decls []declaration
	// fieldPointer is the pointer the nodes the fold mints are named for: the
	// declaration naming the field (fieldSpan), or the member a composing model
	// declares, which no schema is written at, so assembled holds the positions
	// it is assembled from, which place what it mints
	// (FieldDeclarationContext.Mint); nil where a declaration names the field.
	fieldPointer jsontext.Pointer
	assembled    []jsontext.Pointer
	// pos is the declarations' types judged against each other, and rel, chosen declaration
	// and conjuncts what it holds.
	pos position
	// rel[i][j] is the judgment of decls[i]'s type against decls[j]'s.
	rel [][]relation
	// chosen is the declaration whose type the field takes, and cone marks
	// each declaration whose type is the same as the chosen's, broader, or
	// intersects it: the field's type holds every one of them, so it adopts their
	// shape detail. A intersecting no node holds takes its declarations out of the
	// cone (intersectionField).
	chosen declarationIndex
	cone   []bool
	// conjuncts lists the types the field composes, which puts every
	// declaration in the cone, or nothing where the chosen declaration's type is the field's
	// (composition).
	conjuncts []conjunct
	merged    ir.Property
	// typeAt is where the nodes of the field's type may be written
	// (Merger.typeSites), once foldType has settled it: a node the fold built
	// holds members of declarations other than the chosen declaration.
	typeAt []ir.Provenance
	// notes holds what the fold reports at each declaration, in order, and
	// passedOver marks each declaration something of which the field does not
	// carry.
	notes      [][]note
	passedOver []bool
	// apart marks each declaration naming, at some position, a node alike to
	// the one there but declared apart (markApart), kept verbatim (keepApart).
	apart []bool
	// valueWrittenAt is where the value of each field the fold takes from one
	// declaration is written (singleSource), nil until it takes one.
	valueWrittenAt map[string]ir.Provenance
}

// note is one diagnostic the fold reports at a declaration.
type note struct {
	sev     ir.Severity
	code    string
	message string
	// disagreesOver is what a disagreement is over, and empty on any other note.
	disagreesOver string
	// heldField is, for a note that a declaration gives a field of a type the
	// field holds otherwise (builder.differ), the name a document spells that
	// field with, and empty on any other note.
	heldField string
	// at is where the note sits: where the declaration it is about is written
	// (fieldPlace).
	at ir.Provenance
	// chosenAt is, for a note about a pair, where the declaration whose say the
	// field took is written (ir.RelatedChosen), and nil on one about a single
	// declaration.
	chosenAt *ir.Provenance
}

// newFieldFold judges every pair of decls once, picks the chosen declaration (widestCone) or
// the types to compose (composition), and starts the field from the first
// declaration, marked by no heuristic: the field names one only for a fact it
// keeps that one promoted (foldUse, foldAnnotations).
func newFieldFold(merger *Merger, decls []declaration, field jsontext.Pointer) *fieldFold {
	declarationCount := len(decls)
	ms := make([]member, declarationCount)
	for i, declaration := range decls {
		ms[i] = member{ref: declaration.property.Type, decl: declarationIndex(i)}
	}
	position := merger.judgePosition(decls, ms, 0)
	folding := &fieldFold{
		g: merger, decls: decls, fieldPointer: field, pos: position, rel: position.rel, chosen: declarationIndex(position.chosen), conjuncts: position.conjuncts,
		cone: make([]bool, declarationCount), notes: make([][]note, declarationCount), passedOver: make([]bool, declarationCount), apart: make([]bool, declarationCount), merged: decls[0].property,
	}
	folding.merged.Provenance.Inferred = ""
	for i := range declarationCount {
		folding.cone[i] = len(folding.conjuncts) > 0 || position.subsumes(int(folding.chosen), i)
	}
	return folding
}

// foldType settles the field's type: the model composing the conjuncts, or the
// node the chosen declaration and the declarations intersecting it rest on (intersectionField), admitting
// null as position.null reads the cone. Every declaration outside the cone loses
// its type (drop).
func (f *fieldFold) foldType() {
	target := f.intersectionField()
	f.merged.Type = f.pos.null(f.g.registryReader(), func(i int) bool { return f.cone[i] }, 0)
	f.merged.Type.Target = target
	for i := range declarationIndex(len(f.decls)) {
		if !f.cone[i] {
			f.drop(i)
		}
	}
	if len(f.conjuncts) == 0 {
		markApart(f, f.pos, func(i int) bool { return f.cone[i] }, target, 0)
	}
	f.typeAt = f.g.typeSites(f.merged, f.decls)
}

// intersectionField returns the field's target: the model the conjuncts compose, or the
// node the chosen declaration and the declarations intersecting it rest on (builder). A dry run
// first, so a field whose intersecting no node holds registers nothing: it keeps the
// chosen declaration's type, and each declaration intersecting it leaves the cone, to be dropped
// and reported as an overlap.
func (f *fieldFold) intersectionField() ir.TypeID {
	nodeBuilder := builder{f: f}
	if len(f.conjuncts) > 0 {
		return nodeBuilder.compose(f.conjuncts, f.fieldPointer)
	}
	cone := func(i int) bool { return f.cone[i] }
	base, partners := f.pos.intersecting(cone, unheldCopy(f, f.pos))
	dry := builder{f: f, dry: true}
	dry.intersectionNode(base, partners, f.fieldPointer, 0)
	if dry.failed {
		for _, member := range partners {
			f.cone[member.decl] = false
		}
		return base.ref.Target
	}
	return nodeBuilder.intersectionNode(base, partners, f.fieldPointer, 0)
}

// unheldCopy reports, of the members of p, whether member k is written by a
// declaration the model holds alone, at a node hoisted there (hoistedAt):
// nothing but this field holds that node, so what it says the node the field
// takes must hold, and a report about what two copies say otherwise names the
// first written of those agreeing, an identical copy among them. A node another
// model's declaration brings stays there, and one declared apart sits where it
// was declared. A copy of a model adds only where it says what the chosen one's
// does not.
func unheldCopy(fieldFold *fieldFold, position position) func(k int) bool {
	return func(k int) bool {
		declaration := fieldFold.decls[position.members[k].decl]
		typeDef, ok := fieldFold.g.resolve(position.members[k].ref.Target)
		chosenNode, held := fieldFold.g.resolve(position.members[position.chosen].ref.Target)
		_, model := chosenNode.(*ir.Model)
		return declaration.via == nil && ok && hoistedAt(typeDef, declaration.sites()) &&
			(!held || !model || !reflect.DeepEqual(siteless(*typeDef.Common()), siteless(*chosenNode.Common())))
	}
}

// drop reports how decls[i]'s type, which the field does not hold, relates to
// the chosen declaration's (typeJudge.relateFrom), even where nothing says how,
// since the type the field keeps then follows declaration order; and it marks
// the declaration passed over. A type narrower than the chosen declaration that
// is still passed over shares its values. Its default, constraints and examples
// go with its type: they describe the shape passed over, and nothing downstream
// compares a Value's kind to its property's type, so adopting them would leave
// one field asserting two contradictory things.
func (f *fieldFold) drop(i declarationIndex) {
	f.passedOver[i] = true
	chosenType, passedOverType := f.merged.Type.Target, f.decls[i].property.Type.Target
	switch f.rel[f.chosen][i] {
	case relDisjoint:
		registry := f.g.registryReader()
		disagreesOver := fmt.Sprintf("incompatible types %s and %s", typeNamed(registry, chosenType), typeNamed(registry, passedOverType))
		f.disagree(i, f.chosen, fieldGivenTogether, disagreesOver, typedAs(f, f.chosen))
	case relOverlap, secondTypeIsNarrower, relIntersect:
		reportPassedOver(f, i, f.chosen, chosenType, passedOverType, "whose values overlap but that the merge does not narrow to one")
	case relUndecided:
		reportPassedOver(f, i, f.chosen, chosenType, passedOverType, "that the merge cannot show to share a value or to share none")
	default:
		reportPassedOver(f, i, f.chosen, chosenType, passedOverType, "that the merge does not compare")
	}
}

// keepAnnotatedCopies marks passed over each declaration of the cone whose type
// the field does not take but one it takes admits alike, where none of those
// carries every annotation its type gives (annotatedApart): choosing one of two
// copies documented apart would drop the other's docs. A declaration so passed
// over is kept verbatim, its annotations with it (keepPassedOver).
func keepAnnotatedCopies(fieldFold *fieldFold) {
	for i := range declarationIndex(len(fieldFold.decls)) {
		if !fieldFold.cone[i] {
			continue
		}
		chosenIndex, apart := annotatedApart(fieldFold, i)
		if !apart {
			continue
		}
		fieldFold.passedOver[i] = true
		chosenType := fieldFold.merged.Type.Target
		if len(fieldFold.conjuncts) > 0 {
			chosenType = fieldFold.decls[chosenIndex].property.Type.Target
		}
		relation := "that admit the same values but are annotated apart"
		if held := annotationsHeldApart(fieldFold, i); len(held) > 0 {
			relation += " in the " + strings.Join(held, " and ") + " of a type it holds"
		}
		reportPassedOver(fieldFold, i, chosenIndex, chosenType, fieldFold.decls[i].property.Type.Target, relation)
	}
}

// annotationFields are the names a document spells the fields of a type's
// TypeCommon with that give its annotations, as AnnotationsCarried reads them:
// its docs and its deprecation.
var annotationFields = []string{"deprecation", "docs"}

// annotationsHeldApart takes from decls[i]'s notes each saying it gives an
// annotation of a type the field holds otherwise (builder.differ), which
// states the loss the report of a copy annotated apart states, and returns
// the annotations they name, sorted, each once, for that one report to name.
func annotationsHeldApart(fieldFold *fieldFold, i declarationIndex) []string {
	var held []string
	fieldFold.notes[i] = slices.DeleteFunc(fieldFold.notes[i], func(note note) bool {
		if !slices.Contains(annotationFields, note.heldField) {
			return false
		}
		held = append(held, note.heldField)
		return true
	})
	slices.Sort(held)
	return slices.Compact(held)
}

// annotatedApart returns the declaration whose type, one the field takes,
// admits what decls[i]'s does, and true where none such carries every
// annotation decls[i]'s gives (FieldDeclarationContext.AnnotationsCarried).
// The field takes the conjuncts' types where it composes them, and the
// chosen declaration's otherwise.
func annotatedApart(fieldFold *fieldFold, i declarationIndex) (declarationIndex, bool) {
	chosenIndexes := []declarationIndex{fieldFold.chosen}
	if len(fieldFold.conjuncts) > 0 {
		chosenIndexes = chosenIndexes[:0]
		for _, conjunct := range fieldFold.conjuncts {
			chosenIndexes = append(chosenIndexes, conjunct.decl)
		}
	}
	other := fieldFold.decls[i].property.Type.Target
	found, apart := declarationIndex(0), false
	for _, chosenIndex := range chosenIndexes {
		target := fieldFold.decls[chosenIndex].property.Type.Target
		if target == other {
			return chosenIndex, false
		}
		switch fieldFold.g.Walk.AnnotationsCarried(target, other) {
		case AlikeAnnotationsCarried:
			return chosenIndex, false
		case AlikeAnnotatedApart:
			if !apart {
				found, apart = chosenIndex, true
			}
		default: // TypesAdmitApart: no copy of other.
		}
	}
	return found, apart
}

// reportPassedOver notes at decls[i] that its type, passedOverType, which the
// field does not take, and chosenType, the type decls[chosenIndex] gives,
// relate as relation says, naming as chosen the first written of the
// declarations giving chosenType (chosenDeclaration).
func reportPassedOver(fold *fieldFold, i, chosenIndex declarationIndex, chosenType, passedOverType ir.TypeID, relation string) {
	chosenFirst := chosenDeclaration(fold, chosenIndex, typedAs(fold, chosenIndex), fieldGivenTogether)
	passedOverAt, chosenPlace := fieldPlace(fold.g, fold.decls[i], fieldGivenTogether), fieldPlace(fold.g, fold.decls[chosenFirst], fieldGivenTogether)
	registry := fold.g.registryReader()
	gives := fmt.Sprintf("give types %s and %s %s", typeNamed(registry, chosenType), typeNamed(registry, passedOverType), relation)
	fold.notes[i] = append(fold.notes[i], note{sev: ir.SeverityInfo, code: diag.DegradedConstruct, at: passedOverAt, chosenAt: &chosenPlace,
		message: aboutPair(fold, i, passedOverAt, chosenPlace, gives, "the type the first gives")})
}

// disagree notes the conflicting-redeclaration warning at decls[i], which says
// something of the field, detail, that decls[chosenIndex] says otherwise, and
// marks it passed over. Warning, not info: the two cannot both hold, or no one
// value states them. It says "declarations", since one can sit beside allOf,
// not in an entry. A keyword a position writes on its node and its property is
// read twice, and said once. It names as chosen the first written of the
// declarations agreeing with decls[chosenIndex] (chosenDeclaration), agrees
// saying which, each placed where it writes field, a bound or the type
// (fieldPlace).
func (f *fieldFold) disagree(i, chosenIndex declarationIndex, reportedField, disagreesOver string, agrees func(declarationIndex) bool) {
	f.passedOver[i] = true
	if slices.ContainsFunc(f.notes[i], func(note note) bool { return note.disagreesOver == disagreesOver }) {
		return
	}
	chosenFirst := chosenDeclaration(f, chosenIndex, agrees, reportedField)
	passedOverAt, chosenPlace := fieldPlace(f.g, f.decls[i], reportedField), fieldPlace(f.g, f.decls[chosenFirst], reportedField)
	f.notes[i] = append(f.notes[i], note{sev: ir.SeverityWarning, code: diag.ConflictingRedecl, disagreesOver: disagreesOver, at: passedOverAt, chosenAt: &chosenPlace,
		message: aboutPair(f, i, passedOverAt, chosenPlace, "disagree: "+disagreesOver, "what the first says")})
}

// fieldPlace is where declarationValue writes field, the field a report about
// it is about, in its own document: for a settled member whose fold took field
// from one declaration, where that one writes it (declaration.valueAt); else,
// as for fieldGivenTogether, where it is written, a $ref property's at the property, a
// member an entry brings at the one place its type is written, or else where
// the member is written, or, written nowhere, at the model settling it
// (unwrittenOwner). A place in the composing model's document, or in none in
// range, reads as g.Doc places it.
func fieldPlace(merger *Merger, declaration declaration, field string) ir.Provenance {
	written, single := declaration.valueWrittenAt[field]
	if !single {
		written = declaration.property.Provenance
		if declaration.via != nil && len(declaration.typeAt) == 1 {
			written = declaration.typeAt[0]
		}
		if written.Pointer == declaration.property.Provenance.Pointer {
			if owner, unwritten := unwrittenOwner(merger, declaration); unwritten {
				written = owner.Provenance
			}
		}
	}
	if written.Source == merger.Doc.Source || written.Source < 0 || written.Source >= len(merger.Sources) {
		return merger.Doc.At(written.Pointer)
	}
	return ir.Provenance{Source: written.Source, Pointer: written.Pointer, WrittenBy: written.WrittenBy}
}

// placeName is how a report written in the document in names place: its
// pointer, followed by the name sources gives its document where that is
// another, in which the pointer alone would read as one in the report's; a
// document's root, which the empty pointer names, by that name alone, or as
// the document root in the report's own. A source out of range is the
// report's.
func placeName(sources []ir.SourceInfo, place ir.Provenance, in int) string {
	another := place.Source != in && place.Source >= 0 && place.Source < len(sources)
	switch {
	case !another && place.Pointer == "":
		return "the document root"
	case !another:
		return string(place.Pointer)
	case place.Pointer == "":
		return sources[place.Source].Path
	default:
		return string(place.Pointer) + " in " + sources[place.Source].Path
	}
}

// chosenDeclaration is the declaration a report about a pair names as chosen:
// the first written (writtenBefore) of decls[chosenIndex] and the declarations
// agrees says give what it gives, so no order of the declarations decides which
// of several agreeing ones a report names. Each declaration is placed where it
// writes field, the field the report is about (fieldPlace).
func chosenDeclaration(fieldFold *fieldFold, chosenIndex declarationIndex, agrees func(declarationIndex) bool, reportedField string) declarationIndex {
	out := chosenIndex
	for j := range declarationIndex(len(fieldFold.decls)) {
		if j != out && agrees(j) && writtenBefore(fieldPlace(fieldFold.g, fieldFold.decls[j], reportedField), fieldPlace(fieldFold.g, fieldFold.decls[out], reportedField)) {
			out = j
		}
	}
	return out
}

// writtenFirst orders two of f's declarations, by index, as a report about
// what they give together places them (fieldPlace): whether the first is written
// before the second.
func writtenFirst(fieldFold *fieldFold) func(i, j declarationIndex) bool {
	return func(i, j declarationIndex) bool {
		return writtenBefore(fieldPlace(fieldFold.g, fieldFold.decls[i], fieldGivenTogether), fieldPlace(fieldFold.g, fieldFold.decls[j], fieldGivenTogether))
	}
}

// fieldGivenTogether names no field one declaration gives: a report about the type,
// its bounds or its visibility, which several declarations give jointly.
const fieldGivenTogether = ""

// typedAs is the agreement of a type drop: a declaration agrees with
// decls[chosenIndex] where it names the type that one does.
func typedAs(fieldFold *fieldFold, chosenIndex declarationIndex) func(declarationIndex) bool {
	target := fieldFold.decls[chosenIndex].property.Type.Target
	return func(j declarationIndex) bool { return fieldFold.decls[j].property.Type.Target == target }
}

// unwrittenOwner returns the model declaring declarationValue, and whether
// that is a member an entry brings that the model's composition settled where
// no schema is written (settledAt).
func unwrittenOwner(merger *Merger, declaration declaration) (*ir.Model, bool) {
	if declaration.via == nil {
		return nil, false
	}
	typeDef, _ := merger.resolve(declaration.owner)
	model, isModel := typeDef.(*ir.Model)
	if !isModel {
		return nil, false
	}
	at, wire := declaration.property.Provenance.Pointer, declaration.property.WireName
	return model, at == settledAt(model, wire, false) || at == settledAt(model, wire, true)
}

// foldConstraints intersects the constraints the cone writes on the property. Where
// the fold composes the field's model, which holds no bound, the bounds of each
// declaration's own node intersect there too (ownBounds): its property leaves them to
// that node, which the composed model does not represent.
func (f *fieldFold) foldConstraints() {
	sets := make([]*ir.Constraints, len(f.decls))
	for i, declaration := range f.decls {
		switch {
		case !f.cone[i]:
		case len(f.conjuncts) > 0:
			sets[i] = intersectedOrNil(declaration.property.Constraints, f.ownBounds(declarationIndex(i)))
		default:
			sets[i] = declaration.property.Constraints
		}
	}
	f.merged.Constraints = intersectConstraints(sets, writtenFirst(f), f.disagree)
}

// ownBounds returns the value bounds held by the node decls[i]'s type names
// where that node is hoisted at the declaration, its position's own, and nil
// otherwise: a property owning its node leaves those bounds to it
// (docs/compilers/openapi.md#constraints). A List's or a Tuple's are read by
// no property, which never held them.
func (f *fieldFold) ownBounds(i declarationIndex) *ir.Constraints {
	declaration := f.decls[i]
	typeDef, ok := f.g.resolve(declaration.property.Type.Target)
	if !ok || !hoistedAt(typeDef, declaration.sites()) {
		return nil
	}
	switch node := typeDef.(type) {
	case *ir.Model:
		return node.Constraints
	case *ir.MapT:
		return node.Constraints
	case *ir.Scalar:
		return node.Constraints
	case *ir.Union:
		return node.Constraints
	default:
		return nil
	}
}

// intersectedOrNil returns a copy of a and b intersected (Constraints), writing
// to neither, or nil where both are.
func intersectedOrNil(a, b *ir.Constraints) *ir.Constraints {
	if a == nil && b == nil {
		return nil
	}
	var intersected ir.Constraints
	return Constraints(Constraints(&intersected, a), b)
}

// foldValues settles the default and the examples from the cone. A value the
// field does not take (takes) is refused, reported and kept at the declaration
// that wrote it; of the rest, the last written is chosen, and a declaration
// writing another is reported and kept. Refusing first means a value the field
// takes is chosen whichever order the declarations come in.
func (f *fieldFold) foldValues() {
	takesDefault := make([]bool, len(f.decls))
	takesExamples := make([]bool, len(f.decls))
	for i, declaration := range f.decls {
		if !f.cone[i] {
			continue
		}
		var refused []string
		takesDefault[i] = declaration.property.Default == nil || f.adopts(declarationIndex(i), *declaration.property.Default)
		if !takesDefault[i] {
			refused = append(refused, "default")
		}
		takesExamples[i] = !slices.ContainsFunc(declaration.property.Examples, func(example ir.Example) bool {
			return example.Value != nil && !f.adopts(declarationIndex(i), *example.Value)
		})
		if !takesExamples[i] {
			refused = append(refused, "examples")
		}
		if len(refused) > 0 {
			f.passedOver[i] = true
			f.refuse(declarationIndex(i), refused)
		}
	}
	f.merged.Default = lastWritten(f, "default", func(i declarationIndex, property *ir.Property) (*ir.Value, bool) {
		return property.Default, takesDefault[i] && property.Default != nil
	}, func(a, b *ir.Value) bool { return sameValue(*a, *b) })
	f.merged.Examples = lastWritten(f, "examples", func(i declarationIndex, property *ir.Property) ([]ir.Example, bool) {
		return property.Examples, takesExamples[i] && len(property.Examples) > 0
	}, sameExamples)
}

// refuse notes at decls[i] that the field does not adopt the values it gives,
// what, its default, its examples or both, which the merged type is not shown
// to admit: both in one note where one place writes them, and each in its own
// at its place where a settled member took them from two (fieldPlace).
func (f *fieldFold) refuse(i declarationIndex, what []string) {
	if len(what) > 1 && fieldPlace(f.g, f.decls[i], what[0]) != fieldPlace(f.g, f.decls[i], what[1]) {
		for _, field := range what {
			noteRefusal(f, i, []string{field})
		}
		return
	}
	noteRefusal(f, i, what)
}

// noteRefusal notes at decls[i] that the field does not adopt what it gives,
// values one place writes, there and naming it.
func noteRefusal(fieldFold *fieldFold, i declarationIndex, what []string) {
	at := fieldPlace(fieldFold.g, fieldFold.decls[i], what[0])
	fieldFold.notes[i] = append(fieldFold.notes[i], note{sev: ir.SeverityInfo, code: diag.DegradedConstruct, at: at, message: fmt.Sprintf(
		"field %q: the merge cannot show that the type its declarations merge to admits the %s %s gives; not adopted, "+
			"and that declaration %s", fieldFold.merged.WireName, strings.Join(what, " and "), placeName(fieldFold.g.Sources, at, at.Source),
		fieldFold.decls[i].keptAs())})
}

// sameExamples reports whether two example lists say the same, each example's
// value compared as one JSON value (sameValue) and the rest of it deeply.
func sameExamples(a, b []ir.Example) bool {
	return slices.EqualFunc(a, b, func(example, irExample ir.Example) bool {
		xv, yv := example.Value, irExample.Value
		example.Value, irExample.Value = nil, nil
		if !reflect.DeepEqual(example, irExample) || (xv == nil) != (yv == nil) {
			return false
		}
		return xv == nil || sameValue(*xv, *yv)
	})
}

// adopts reports whether the field adopts value, which decls[i] wrote: unless
// something shows the value outside what the field admits. It is refused only
// where a bound another declaration carried, an entry another kept verbatim,
// or the run's value admission reader, judging it against the field's type
// and the bounds decls[i]'s property states, says no; a fact none of them can
// read, as a pattern it cannot evaluate, refuses nothing.
func (f *fieldFold) adopts(i declarationIndex, value ir.Value) bool {
	own := &f.decls[i].property
	judge := f.g.judgeAt(f.typeAt, f.decls[i].sites())
	beyond := boundsBeyond(allBounds(judge, &f.merged), allBounds(judge, own))
	return ir.ConstraintsAdmit(beyond, value) != ir.AdmitsNo && othersEntriesAdmit(f, i, value) &&
		valueAdmission(f.g.registryReader()).AdmitsAtPosition(f.merged.Type, own.Constraints, value) != ir.AdmitsNo
}

// othersEntriesAdmit reports whether each keyword a declaration of the cone
// but decls[i] keeps verbatim with no IR home on its carrier, and decls[i]
// does not keep alike, admits value as OpenAPI, the source format, reads it
// (carriedEntriesAdmit): a text bound kept beside a type that does not take it
// binds the field's value as one typed would.
func othersEntriesAdmit(fieldFold *fieldFold, i declarationIndex, value ir.Value) bool {
	own := fieldFold.decls[i].property.Unmodeled
	for j, declaration := range fieldFold.decls {
		if declarationIndex(j) == i || !fieldFold.cone[j] {
			continue
		}
		fromEntries := maps.Clone(declaration.property.Unmodeled)
		maps.DeleteFunc(fromEntries, func(key string, entry ir.UnmodeledEntry) bool {
			mine, held := own[key]
			return held && bytes.Equal(mine.Value, entry.Value)
		})
		if !carriedEntriesAdmit(fromEntries, value) {
			return false
		}
	}
	return true
}

// carriedEntriesAdmit reports whether no keyword a field keeps verbatim with no
// IR home, a text bound its type does not take among them, refuses value as
// OpenAPI, the source format, reads it (sourceFormatAdmissions).
func carriedEntriesAdmit(unmodeled ir.Unmodeled, value ir.Value) bool {
	for key, entry := range unmodeled {
		if entry.Reason == ir.ReasonNoIRHome && (sourceFormatAdmissions{}).AdmitsUnderUnmodeledEntry(key, entry, value) == ir.AdmitsNo {
			return false
		}
	}
	return true
}

// foldUse settles who sends the field and sees it: required and secret where
// any declaration says so, and visible only in the lifecycles every declaration
// admits (mergeVisibility). A promoted redaction brings its marker (secretBy)
// in either order, and a declared one brings none, whatever else that
// declaration's marker covers. Declarations that empty a set none empties on
// its own are reported once (reportDisjointVisibility); one that does is its
// own reader's to report, as one schema writing both flags or a part whose
// fold emptied it. Nothing is discarded, so nothing is kept.
func (f *fieldFold) foldUse() {
	for i, declaration := range f.decls {
		f.merged.Required = f.merged.Required || declaration.property.Required
		f.merged.Secret = f.merged.Secret || declaration.property.Secret
		f.merged.Provenance.Inferred = ir.JoinInferred(f.merged.Provenance.Inferred, declaration.secretBy)
		if i > 0 {
			f.merged.Visibility = mergeVisibility(f.merged.Visibility, declaration.property.Visibility)
		}
	}
	emptiedAlone := slices.ContainsFunc(f.decls, func(declaration declaration) bool {
		return declaration.property.Visibility.InvisibleInEveryLifecycle
	})
	if f.merged.Visibility.InvisibleInEveryLifecycle && !emptiedAlone {
		reportDisjointVisibility(f)
	}
}

// reportDisjointVisibility reports that the declarations restricting the
// field's lifecycles, each writing readOnly or writeOnly, leave it visible in
// none: at the first of them written (writtenBefore), naming each in that
// order, so no order of the declarations decides where it sits or what it says.
// foldUse calls it only where no declaration is visible in none alone, so each
// restricting one names the lifecycles it keeps (ir.Visibility.Only).
func reportDisjointVisibility(fieldFold *fieldFold) {
	var restricting []declarationIndex
	for i, declaration := range fieldFold.decls {
		if len(declaration.property.Visibility.Only) > 0 {
			restricting = append(restricting, declarationIndex(i))
		}
	}
	places := make([]ir.Provenance, len(fieldFold.decls))
	for _, i := range restricting {
		places[i] = fieldPlace(fieldFold.g, fieldFold.decls[i], fieldGivenTogether)
	}
	slices.SortStableFunc(restricting, func(a, b declarationIndex) int { return compareSourceOrder(places[a], places[b]) })
	first := restricting[0]
	named := make([]string, len(restricting))
	for k, i := range restricting {
		named[k] = placeName(fieldFold.g.Sources, places[i], places[first].Source) + " (" + listed(fieldFold.decls[i].property.Visibility.Only) + ")"
	}
	fieldFold.note(first, ir.SeverityWarning, diag.DisjointVisibility,
		"field %q: its declarations restrict it to disjoint lifecycles, %s; the merged field is visible in none",
		fieldFold.merged.WireName, listed(slices.Compact(named)))
}

// foldDocs settles the field's title, description and external links, each the
// last declaration's to give one (lastWritten), from every declaration: docs
// describe the field, not a shape, so a dropped declaration's count too.
func (f *fieldFold) foldDocs() {
	same := func(a, b string) bool { return a == b }
	f.merged.Docs.Summary = lastWritten(f, "title", func(_ declarationIndex, property *ir.Property) (string, bool) {
		return property.Docs.Summary, property.Docs.Summary != ""
	}, same)
	f.merged.Docs.Description = lastWritten(f, "description", func(_ declarationIndex, property *ir.Property) (string, bool) {
		return property.Docs.Description, property.Docs.Description != ""
	}, same)
	f.merged.Docs.ExternalDocs = lastWritten(f, "external docs", func(_ declarationIndex, property *ir.Property) ([]ir.Link, bool) {
		return property.Docs.ExternalDocs, len(property.Docs.ExternalDocs) > 0
	}, slices.Equal[[]ir.Link])
}

// sameDeprecation reports whether a and b state one deprecation, field by
// field and the replacements in order. TestSameDeprecation_ReadsEveryField
// holds it to every field ir.Deprecation declares.
func sameDeprecation(a, b *ir.Deprecation) bool {
	return a.Message == b.Message && a.Since == b.Since && a.RemovalVersion == b.RemovalVersion &&
		a.RemovalDate == b.RemovalDate && slices.Equal(a.ReplacedBy, b.ReplacedBy)
}

// foldAnnotations settles the field's deprecation and XML hints as foldDocs
// settles its docs: neither is bound to a shape. A promotion marks the
// declaration it read (promotion.Promoter.Deprecation), so the field takes the
// marker of the declaration whose deprecation it keeps, whichever declaration
// that is.
func (f *fieldFold) foldAnnotations() {
	f.merged.Deprecation = lastWritten(f, "deprecation", func(_ declarationIndex, property *ir.Property) (*ir.Deprecation, bool) {
		return property.Deprecation, property.Deprecation != nil
	}, sameDeprecation)
	for _, declaration := range slices.Backward(f.decls) {
		if declaration.property.Deprecation != nil {
			f.merged.Provenance.Inferred = ir.JoinInferred(f.merged.Provenance.Inferred, declaration.property.Provenance.Inferred)
			break
		}
	}
	// XMLHints.Wrapped is a pointer, which == would compare by address.
	f.merged.XML = lastWritten(f, "xml", func(_ declarationIndex, property *ir.Property) (*ir.XMLHints, bool) {
		return property.XML, property.XML != nil
	}, func(a, b *ir.XMLHints) bool { return reflect.DeepEqual(a, b) })
}

// lastWritten returns the last value of detail a declaration gives (of), or the
// zero value when none gives one: a later declaration is where a spec writes
// the specialization. An earlier one giving a value that is not the same is
// reported and kept: the field has one slot for it.
//
// Each caller says what is the same. A Value or an example list compares
// deeply, which tells a nil slice from an empty one, but every declaration was
// lowered by the same code, so two spellings the source wrote alike cannot land
// on opposite sides.
func lastWritten[T any](folding *fieldFold, reportedField string, of func(i declarationIndex, property *ir.Property) (T, bool), same func(a, b T) bool) T {
	var chosen T
	at, found := declarationIndex(0), false
	givesKept := func(j declarationIndex) bool {
		otherValue, givesToo := of(j, &folding.decls[j].property)
		return givesToo && same(chosen, otherValue)
	}
	for i := declarationIndex(len(folding.decls)) - 1; i >= 0; i-- {
		declaredValue, gives := of(i, &folding.decls[i].property)
		switch {
		case !gives:
		case !found:
			chosen, at, found = declaredValue, i, true
		case !same(chosen, declaredValue):
			folding.passedOver[i] = true
			chosenFirst := chosenDeclaration(folding, at, givesKept, reportedField)
			passedOverAt, chosenPlace := fieldPlace(folding.g, folding.decls[i], reportedField), fieldPlace(folding.g, folding.decls[chosenFirst], reportedField)
			folding.notes[i] = append(folding.notes[i], note{sev: ir.SeverityInfo, code: diag.DegradedConstruct, at: passedOverAt, chosenAt: &chosenPlace,
				message: aboutPair(folding, i, passedOverAt, chosenPlace, "give its "+reportedField+" differently", "the one the first gives")})
		}
	}
	if found {
		singleSource(folding, reportedField, at, givesKept)
	}
	return chosen
}

// singleSource records that field's value is the one decls[chosenIndex] and
// those agrees names give, and so is written where the first written of them
// writes it (folding.valueSites).
func singleSource(fieldFold *fieldFold, reportedField string, chosenIndex declarationIndex, agrees func(declarationIndex) bool) {
	if fieldFold.valueWrittenAt == nil {
		fieldFold.valueWrittenAt = map[string]ir.Provenance{}
	}
	fieldFold.valueWrittenAt[reportedField] = fieldPlace(fieldFold.g, fieldFold.decls[chosenDeclaration(fieldFold, chosenIndex, agrees, reportedField)], reportedField)
}

// note records a diagnostic about decls[i] alone, reported when the fold
// finishes where that declaration is written (fieldPlace).
func (f *fieldFold) note(i declarationIndex, sev ir.Severity, code, format string, args ...any) {
	f.notes[i] = append(f.notes[i], note{sev: sev, code: code, message: fmt.Sprintf(format, args...), at: fieldPlace(f.g, f.decls[i], fieldGivenTogether)})
}

// foldUnmodeled unions every declaration's Unmodeled into the field's. The keys
// are namespaced, so each entry lands; a key two declarations give is the last
// one's, and an earlier one keeping another construct under it is reported and
// kept, as lastWritten keeps a detail. Of two keeping one construct, the one
// written first in the documents' order (writtenBefore) is chosen, so no order
// of the declarations decides where the field says it was written. Keys are
// read in order, so the reports are. A structure the field's type narrows gives
// the $ref it keeps verbatim with the rest (keptReferences).
func (f *fieldFold) foldUnmodeled() {
	var merged ir.Unmodeled
	from := map[string]declarationIndex{}
	for i := declarationIndex(len(f.decls)) - 1; i >= 0; i-- {
		declaration := f.decls[i]
		given := declaration.property.Unmodeled
		if f.cone[i] && declaration.property.Type.Target != f.merged.Type.Target {
			given = withNarrowedStructureReferences(f.g.registryReader(), declaration.property.Type.Target, given)
		}
		if !f.cone[i] {
			given = withoutShapeEntries(declaration.property.Provenance, given)
		}
		for _, key := range slices.Sorted(maps.Keys(given)) {
			entry := given[key]
			at, seen := from[key]
			switch {
			case !seen:
				if merged == nil {
					merged = make(ir.Unmodeled, len(given))
				}
				merged[key], from[key] = entry, i
			case sameEntry(f.g.Walk, merged[key], entry):
				if writtenBefore(entry.Provenance, merged[key].Provenance) {
					merged[key] = entry
				}
			default:
				f.passedOver[i] = true
				chosenFirst := chosenDeclaration(f, at, keepsEntry(f, merged, key), key)
				passedOverAt, chosenPlace := fieldPlace(f.g, f.decls[i], key), fieldPlace(f.g, f.decls[chosenFirst], key)
				f.notes[i] = append(f.notes[i], note{sev: ir.SeverityInfo, code: diag.DegradedConstruct, at: passedOverAt, chosenAt: &chosenPlace,
					message: aboutPair(f, i, passedOverAt, chosenPlace, "give its "+key+" differently", "the one the first gives")})
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(from)) {
		singleSource(f, key, from[key], keepsEntry(f, merged, key))
	}
	f.merged.Unmodeled = merged
}

// withNarrowedStructureReferences returns given, what a declaration whose type is target
// keeps, with the references a structure target represents keeps verbatim
// (keptReferences): the field's type narrows the structure, which no node
// then holds.
func withNarrowedStructureReferences(reg registryReader, target ir.TypeID, given ir.Unmodeled) ir.Unmodeled {
	typeDef, ok := reg.resolve(target)
	if !ok {
		return given
	}
	end := reg.unaliased(typeDef)
	references := keptReferences(end.Common().Unmodeled)
	if !isStructural(end) || len(references) == 0 {
		return given
	}
	out := maps.Clone(references)
	maps.Copy(out, given)
	return out
}

// keepsEntry is which declarations give key the entry merged keeps under it.
func keepsEntry(fieldFold *fieldFold, merged ir.Unmodeled, key string) func(declarationIndex) bool {
	return func(j declarationIndex) bool {
		other, holds := fieldFold.decls[j].property.Unmodeled[key]
		return holds && sameEntry(fieldFold.g.Walk, merged[key], other)
	}
}

// sameEntry reports whether a and b, the entry two declarations give one key,
// are one: written alike, and, where they write a reference, admitting alike
// where each is written (FieldDeclarationContext.DeclarationsAdmitAlike), as the same text may
// name another schema under another base.
func sameEntry(walk FieldDeclarationContext, a, b ir.UnmodeledEntry) bool {
	return bytes.Equal(a.Value, b.Value) && (!annotation.WritesReference(a.Value) || walk.DeclarationsAdmitAlike(a.Provenance, b.Provenance))
}

// finish returns the field and, declaration by declaration, what the fold noted
// there (note.at), keeping each declaration the model declares that it passed
// over something of verbatim (keepPassedOver).
func (f *fieldFold) finish() (ir.Property, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	for i := range declarationIndex(len(f.decls)) {
		diags = appendNoteDiagnostics(diags, f.notes[i]...)
		diags = append(diags, f.keepPassedOver(i)...)
	}
	return f.merged, diags
}

// keepPassedOver keeps decls[i] verbatim beside the field where the fold passed
// over something of it and the model declares it (keepPassedOverDeclaration),
// and returns what keeping it reports.
func (f *fieldFold) keepPassedOver(i declarationIndex) []ir.Diagnostic {
	declaration := f.decls[i]
	if !f.passedOver[i] || declaration.via != nil {
		return nil
	}
	return f.g.keepPassedOverDeclaration(&f.merged, declaration.property.Provenance, declaration.source)
}

// appendNoteDiagnostics appends to diags what notes say, each where it sits
// (note.at), naming where the declaration it chose is written where it is
// about a pair (ir.RelatedChosen).
func appendNoteDiagnostics(diags []ir.Diagnostic, notes ...note) []ir.Diagnostic {
	for _, note := range notes {
		diagnostic := diag.Newf(note.sev, note.code, note.at, "%s", note.message)
		if note.chosenAt != nil {
			diagnostic.Related = []ir.Related{{Role: ir.RelatedChosen, Provenance: *note.chosenAt}}
		}
		diags = append(diags, diagnostic)
	}
	return diags
}

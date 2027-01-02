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

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// Merger is what folding the declarations of one field reads besides them, as
// values, so a test drives a fold with a map and a stub walk rather than a
// document. ModelPropertyDeclarations.Reconcile runs it once every node exists.
type Merger struct {
	// Context is the walk that declared the field.
	Context FieldDeclarationContext
	// Registry is the registry every lowering left. The judgment compares what two
	// references point at there, not the references themselves.
	Registry ir.TypeRegistry
	// AliasChainMemos holds merge's answers about the run's alias
	// chains, through the index the run's settlements are handed: built once a
	// run, so a chain many models' folds read is read once.
	AliasChainMemos *AliasChainMemos
	// ValueChecker judges whether a type admits a value
	// (NewFoldValueAdmissionReader), over the registry the run's memos
	// read: a fold judges each value a declaration gives with it (adopts).
	ValueChecker *ir.ValueChecker
	// Discarded, when non-nil, records every TypeID carried by a declaration
	// that a fold superseded or dropped so post-settlement pruning can remove
	// it if nothing else reaches it.
	Discarded map[ir.TypeID]bool
	// DiscardedSites, when non-nil, records source provenances whose losing
	// declaration could not be preserved verbatim under Unmodeled so
	// post-settlement pruning can seed any landings beneath them.
	DiscardedSites *[]ir.Provenance
	// IDs derives, for the model's document, the identity a field named for a
	// pointer takes (identify).
	IDs ids.DocNamespace
	// Doc places what a fold reports.
	Doc provenance.DocLocator
	// Sources names the documents a declaration's Provenance.Source indexes,
	// so a report names the one an entry carried a declaration from
	// (placeName).
	Sources []ir.SourceInfo
}

// FieldDeclarationContext is what a fold asks of the walk that declared the
// field.
type FieldDeclarationContext interface {
	// SynthesizeType registers node, which represents the declarations of the field
	// pointer names (fieldSpan), or what their types hold at a position below
	// it, and returns its ID, filling what in node's TypeCommon names and
	// places it and an enum's member IDs. The fold reads what it mints, so it
	// registers at once. brought holds where each part of a model composing
	// the declarations' types, Base first, was carried, and assembled what a
	// node no schema is written at is assembled from; each is nil otherwise.
	SynthesizeType(pointer jsontext.Pointer, node ir.TypeDef, brought, assembled []jsontext.Pointer) ir.TypeID
	// Primitive returns the ID of the primitive of kind, registering it where
	// no lowering has: a node the fold builds may name a primitive no
	// declaration's type names, as the intersection of a format and a bare
	// kind does.
	Primitive(kind ir.PrimitiveKind) ir.TypeID
	// Interned reports whether a node sits at the pointer at names, read in
	// at's own document, which only the finished registry can answer.
	Interned(at ir.Provenance) bool
	// InDiscriminatorHierarchy reports whether the declaration written at
	// place, read in its own document, writes a $ref landing on a schema that
	// takes part in a discriminator hierarchy, as a written allOf's choice
	// reads one: the fold chooses the Base of a field's composition alike.
	InDiscriminatorHierarchy(place ir.Provenance) bool
	// IsComposedOf reports whether id is composed of target: a path of one
	// edge or more along ir.ComposedOf leads from one to the other, at any
	// depth.
	IsComposedOf(id, target ir.TypeID) bool
	// DeclarationsEquivalent reports whether the declarations at a and at b
	// admit exactly the same values, each read in its own document and
	// dialect: under an $id naming another URI, or in another document, a
	// $ref spelled alike may name another schema. Where that cannot be shown
	// they are not alike. The fold asks it only of declarations keeping a
	// reference (unmodeled.WritesReference).
	DeclarationsEquivalent(a, b ir.Provenance) bool
	// TypesEquivalent reports whether the nodes a and b admit exactly the same
	// values, each read where it was written, an alias adding nothing read as
	// the end of its chain; where that cannot be shown, they do not.
	TypesEquivalent(a, b ir.TypeID) bool
	// CompareTypeAnnotations reports whether the nodes kept and other admit
	// alike, as TypesEquivalent reads them, and, where they do, whether kept's
	// nodes give every annotation other's give: each title, description,
	// external link and deprecation, at the same place, or for one an alias
	// says, anywhere on the chain.
	CompareTypeAnnotations(kept, other ir.TypeID) AnnotationCarriage
	// InstanceTypeAcceptance reports what the schema written at a node's provenance, read in
	// its own document and dialect, admits of the instances of kind: every
	// one, as `properties` alone admits a string
	// (docs/compilers/openapi.md#allof-redeclared-property); none, as `not`
	// of a type refuses that type's; or some, as a bound refuses some
	// integers. It is exact where the read follows all the source writes; one
	// it cannot place, or one writing what the read does not follow but which
	// could refuse a value of some kind, is not, and decides nothing.
	InstanceTypeAcceptance(at ir.Provenance, kind JSONTypeKeyword) (admits TypeAcceptance, exact bool)
}

// AnnotationCarriage is what a type chosen for another carries of it
// (FieldDeclarationContext.CompareTypeAnnotations).
type AnnotationCarriage uint8

// What a type chosen for another carries of it.
const (
	// TypesNotEquivalent is two types not shown to admit alike, whose
	// annotations are read for nothing.
	TypesNotEquivalent AnnotationCarriage = iota + 1
	// AnnotationsDiffer is two types admitting alike, the chosen one's nodes
	// dropping an annotation the other's give.
	AnnotationsDiffer
	// AnnotationsSubsumed is two types admitting alike, the chosen one's
	// nodes giving every annotation the other's give.
	AnnotationsSubsumed
)

// TypeAcceptance is what a schema's source admits of the instances of one
// kind (FieldDeclarationContext.InstanceTypeAcceptance).
type TypeAcceptance uint8

// What a schema's source admits of one kind's instances.
const (
	// AdmitsSomeOfKind is a source admitting some instances of the kind and
	// refusing others, or one whose read cannot tell.
	AdmitsSomeOfKind TypeAcceptance = iota + 1
	// AdmitsEveryOfKind is a source admitting every instance of the kind.
	AdmitsEveryOfKind
	// AdmitsNoneOfKind is a source refusing every instance of the kind.
	AdmitsNoneOfKind
)

// JSONTypeKeyword is a kind of JSON instance, which every value of a type a
// structure is judged against is (FieldDeclarationContext.InstanceTypeAcceptance).
type JSONTypeKeyword uint8

// The kinds of JSON instance, one for each `type` word. An integer is a number
// with no fraction, which a schema may admit apart from the others, and
// InstanceNumber is any number, as `type: number` admits, where the applies-to
// reading's typeformat.InstanceFraction is a number with a fraction alone
// (instanceKindsOf).
const (
	InstanceString JSONTypeKeyword = iota + 1
	InstanceInteger
	InstanceNumber
	InstanceBoolean
	InstanceArray
	InstanceObject
	InstanceNull
)

// resolve looks the type id names up in the registry.
func (g *Merger) resolve(id ir.TypeID) (ir.TypeDef, bool) {
	typeDef, ok := g.Registry[id]
	return typeDef, ok
}

// places returns the placement and ordering context read from g.
func (g *Merger) places() placeContext {
	return placeContext{registry: g.Registry, sources: g.Sources, doc: g.Doc}
}

// judgeAt is the judgment over g's registry of two declarations whose types
// are written at firstSites and secondSites (declaration.sites).
func (g *Merger) judgeAt(firstSites, secondSites []ir.Provenance) typeComparator {
	return typeComparator{
		registryReader: g.registryReader(),
		sites:          declarationSites{walk: g.Context, written: [2][]ir.Provenance{firstSites, secondSites}},
	}
}

// registryReader is what g's judgments read of the registry and its alias
// chains.
func (g *Merger) registryReader() registryReader {
	return newRegistryReader(g.resolve, g.AliasChainMemos, g.ValueChecker)
}

// declarationIndex is where a declaration sits among the declarations of one
// field a fold judges, in declaration order. A member's index among its
// position's members is a plain int, since a position nested below the field
// holds fewer members than the field has declarations.
type declarationIndex int

// declarationPredicate reports whether a fold's declaration at the given index
// satisfies a condition, such as agreeing with a chosen value.
type declarationPredicate func(declarationIndex) bool

// memberPredicate reports whether a position's member at the given index
// satisfies a condition, such as belonging to the chosen cone or agreeing with
// a kept value.
type memberPredicate func(int) bool

// declaration is one declaration of a field, as the walk lowered it, and how
// to render it verbatim.
type declaration struct {
	source DeclarationConstructRenderer
	// via is the entry bringing a declaration another model holds, which stays
	// declared there, so nothing keeps it verbatim and a report about it sits
	// at the entry; nil for one the model declares itself.
	via *composedEntry
	// valueWrittenAt is, for a settled member an entry brings, where the value of
	// each field its fold took from one declaration is written
	// (Declared.ValueAt), by the field's name in a report.
	valueWrittenAt map[string]ir.Provenance
	// owner is the model declaring this property, for a declaration an entry
	// brings or a cycle's own declaration (unwrittenOwner, settleAcross).
	owner ir.TypeID
	// secretBy names the heuristics that set property.Secret, empty where a
	// keyword declared it. property.Provenance.Inferred cannot say: one marker
	// covers every fact a promotion read into the declaration.
	secretBy ir.Inferred
	property ir.Property
	// typeAt is where the nodes of the type of a declaration an entry brings
	// may be written (Declared.TypeAt).
	typeAt []ir.Provenance
	// order is where the walk met the declaration among the model's
	// declarations and entries (ModelPropertyDeclarations).
	order int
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
// (docs/compilers/openapi.md#allof-redeclared-property), its value sites, and
// what it reports. decls is every declaration of one wire name, at least two,
// in declaration order. Declaration order decides only a tie, reported, going
// to the later as the flattening's override does. What a declaration says
// that the field does not carry is reported there and kept verbatim. It
// judges every pair, so it judges at most maxFoldDeclarations declarations.
func (g *Merger) fold(decls []declaration) (ir.Property, map[string]ir.Provenance, []ir.Diagnostic) {
	judged, _ := judgedFirst(g.places(), decls)
	schema, key := fieldSpan(judged)
	merged, valueWrittenAt, diags := g.foldAt(decls, key, nil)
	g.identify(&merged, judged, schema, key)
	return merged, valueWrittenAt, diags
}

// foldAt is fold with no identity of its own, minting what it must under
// fieldPointer, placed by assembled where no declaration names the field.
func (g *Merger) foldAt(decls []declaration, fieldPointer jsontext.Pointer, assembled []jsontext.Pointer) (ir.Property, map[string]ir.Provenance, []ir.Diagnostic) {
	judged, past := judgedFirst(g.places(), decls)
	merged, valueWrittenAt, diags := g.foldJudged(judged, fieldPointer, assembled)
	return merged, valueWrittenAt, append(diags, g.keepUnjudged(&merged, past)...)
}

// foldJudged runs the pairwise fold over judged (at most maxFoldDeclarations),
// minting any built node at fieldPointer placed by assembled, using a fresh
// per-fold ValueChecker.
func (g *Merger) foldJudged(judged []declaration, fieldPointer jsontext.Pointer, assembled []jsontext.Pointer) (ir.Property, map[string]ir.Provenance, []ir.Diagnostic) {
	folding := newFieldFold(g.withFoldReader(), judged, fieldPointer)
	folding.assembled = assembled
	folding.foldType()
	folding.keepAnnotatedCopies()
	folding.foldConstraints()
	folding.foldValues()
	folding.foldUse()
	folding.foldDocs()
	folding.foldAnnotations()
	folding.foldUnmodeled()
	keepApart(folding.reports, &folding.merged, folding.fieldPointer)
	merged, diags := folding.finish()
	return merged, folding.reports.valueWrittenAt, diags
}

// maxFoldDeclarations bounds the declarations of one field a fold judges
// (styleguide bounded-everything rule). Judging every pair costs the square of
// their number, which a document of many allOf entries redeclaring one field
// could drive past any time budget; a real one declares a field a handful of
// times.
const maxFoldDeclarations = 64

// budgetExceededDiag returns the single openapi/budget-exceeded error for a
// field whose declarations exceeded maxFoldDeclarations, anchored at past[0].
func (g *Merger) budgetExceededDiag(wireName string, past []declaration) ir.Diagnostic {
	return diag.Newf(ir.SeverityError, diag.BudgetExceeded, fieldPlace(g.places(), past[0], fieldGivenTogether),
		"field %q is declared %d times, past the %d declarations one fold judges; the %d written after them are "+
			"unjudged, and each the model declares is kept verbatim under Unmodeled",
		wireName, maxFoldDeclarations+len(past), maxFoldDeclarations, len(past))
}

// keepUnjudged keeps each declaration past the bound that the model declares
// verbatim beside merged, leaves each another model holds declared there, and
// reports at the first of them written, where it is written (fieldPlace), that
// the fold judged none: what they say is kept, not taken into the field.
func (g *Merger) keepUnjudged(merged *ir.Property, past []declaration) []ir.Diagnostic {
	if len(past) == 0 {
		return nil
	}
	diags := []ir.Diagnostic{g.budgetExceededDiag(merged.WireName, past)}
	for _, decl := range past {
		if decl.via == nil {
			diags = append(diags, g.keepPassedOverDeclaration(merged, decl.property.Provenance, decl.source)...)
		}
	}
	return diags
}

// foldReports holds the diagnostics, passed-over flags, apart marks, and
// single-source provenance sites collected during one field fold.
type foldReports struct {
	merger         *Merger
	valueWrittenAt map[string]ir.Provenance
	wireName       string
	declarations   []declaration
	notes          [][]note
	passedOver     []bool
	apart          []bool
}

// fieldFold is one fold in progress.
type fieldFold struct {
	reports      *foldReports
	fieldPointer jsontext.Pointer
	rel          [][]relation
	cone         []bool
	conjuncts    []conjunct
	typeAt       []ir.Provenance
	assembled    []jsontext.Pointer
	merged       ir.Property
	pos          position
	chosen       declarationIndex
}

// note is one diagnostic the fold reports at a declaration.
type note struct {
	chosenAt      *ir.Provenance
	at            ir.Provenance
	code          string
	message       string
	disagreesOver string
	heldField     string
	severity      ir.Severity
}

// newFieldFold judges every pair of decls once, picks the chosen declaration
// (widestCone) or the types to compose (composition), and starts the field
// from the first declaration, marked by no heuristic: the field names one only
// for a fact it keeps that one promoted (foldUse, foldAnnotations).
func newFieldFold(merger *Merger, decls []declaration, field jsontext.Pointer) *fieldFold {
	declarationCount := len(decls)
	members := make([]member, declarationCount)
	for i, decl := range decls {
		members[i] = member{ref: decl.property.Type, decl: declarationIndex(i)}
	}
	pos := merger.judgePosition(decls, members, 0)
	folding := &fieldFold{
		reports: &foldReports{
			merger:       merger,
			declarations: decls,
			notes:        make([][]note, declarationCount),
			passedOver:   make([]bool, declarationCount),
			apart:        make([]bool, declarationCount),
			wireName:     decls[0].property.WireName,
		},
		fieldPointer: field,
		pos:          pos,
		rel:          pos.rel,
		chosen:       declarationIndex(pos.chosen),
		conjuncts:    pos.conjuncts,
		cone:         make([]bool, declarationCount),
		merged:       decls[0].property,
	}
	folding.merged.Provenance.Inferred = ""
	for i := range declarationCount {
		folding.cone[i] = len(folding.conjuncts) > 0 || pos.subsumes(int(folding.chosen), i)
	}
	return folding
}

// foldType settles the field's type: the model composing the conjuncts, or the
// node the chosen declaration and the declarations intersecting it rest on
// (intersectionField), admitting null as position.null reads the cone. Every
// declaration outside the cone loses its type (drop).
func (f *fieldFold) foldType() {
	target := f.intersectionField()
	f.merged.Type = f.pos.null(f.reports.merger.registryReader(), func(positionIndex int) bool { return f.cone[positionIndex] }, target, 0)
	for i := range declarationIndex(len(f.reports.declarations)) {
		if !f.cone[i] {
			f.drop(i)
		}
	}
	if len(f.conjuncts) == 0 {
		markApart(f.reports, f.pos, func(positionIndex int) bool { return f.cone[positionIndex] }, target, 0)
	}
	f.typeAt = typeSites(f.reports.merger.resolve, f.merged, f.reports.declarations)
}

// intersectionField returns the field's target: the model the conjuncts
// compose, or the node the chosen declaration and the declarations
// intersecting it rest on. A dry run comes first, so a field whose
// intersection no node holds registers nothing: it keeps the chosen
// declaration's type, and each declaration intersecting it leaves the cone, to
// be dropped and reported as an overlap.
func (f *fieldFold) intersectionField() ir.TypeID {
	nodeBuilder := builder{reports: f.reports, fieldPointer: f.fieldPointer, assembled: f.assembled}
	if len(f.conjuncts) > 0 {
		return nodeBuilder.compose(f.conjuncts, f.fieldPointer)
	}
	cone := func(positionIndex int) bool { return f.cone[positionIndex] }
	base, partners := f.pos.intersecting(cone, unheldCopy(f.reports.merger.resolve, f.reports.declarations, f.pos))
	dry := builder{reports: f.reports, fieldPointer: f.fieldPointer, assembled: f.assembled, dry: true}
	dry.intersectionNode(base, partners, f.fieldPointer, 0)
	if dry.failed {
		for _, partner := range partners {
			f.cone[partner.decl] = false
		}
		return base.ref.Target
	}
	return nodeBuilder.intersectionNode(base, partners, f.fieldPointer, 0)
}

// unheldCopy reports, of the members of pos, whether member positionIndex is
// written by a declaration the model holds alone, at a node hoisted there:
// nothing but this field holds that node, so what it says the node the field
// takes must hold. A node another model's declaration brings stays there, and
// one declared apart sits where it was declared.
func unheldCopy(lookup ir.TypeLookup, declarations []declaration, pos position) memberPredicate {
	return func(positionIndex int) bool {
		decl := declarations[pos.members[positionIndex].decl]
		typeDef, ok := lookup(pos.members[positionIndex].ref.Target)
		chosenNode, held := lookup(pos.members[pos.chosen].ref.Target)
		_, model := chosenNode.(*ir.Model)
		return decl.via == nil && ok && hoistedAt(typeDef, decl.sites()) &&
			(!held || !model || !reflect.DeepEqual(siteless(*typeDef.Common()), siteless(*chosenNode.Common())))
	}
}

// drop reports how declarations[index]'s type, which the field does not hold,
// relates to the chosen declaration's, even where nothing says how, since the
// type the field keeps then follows declaration order; and it marks the
// declaration passed over. Its default, constraints and examples go with its
// type: they describe the shape passed over, and adopting them would leave one
// field asserting two contradictory things.
func (f *fieldFold) drop(index declarationIndex) {
	f.reports.passedOver[index] = true
	chosenType, passedOverType := f.merged.Type.Target, f.reports.declarations[index].property.Type.Target
	switch f.rel[f.chosen][index] {
	case relDisjoint:
		chosenName, otherName := typePairNames(f.reports.merger.registryReader(), chosenType, passedOverType)
		disagreesOver := fmt.Sprintf("incompatible types %s and %s", chosenName, otherName)
		f.reports.disagree(index, f.chosen, fieldGivenTogether, disagreesOver, typedAs(f.reports.declarations, f.chosen))
	case relOverlap, relSecondNarrower, relIntersect:
		f.reports.reportPassedOver(index, f.chosen, chosenType, passedOverType, "whose values overlap but that the merge does not narrow to one")
	case relUndecided:
		f.reports.reportPassedOver(index, f.chosen, chosenType, passedOverType, "that the merge cannot show to share a value or to share none")
	default:
		f.reports.reportPassedOver(index, f.chosen, chosenType, passedOverType, "that the merge does not compare")
	}
}

// keepAnnotatedCopies marks passed over each declaration of the cone whose type
// the field does not take but one it takes admits alike, where none of those
// carries every annotation its type gives (annotatedApart): choosing one of two
// copies documented apart would drop the other's docs. A declaration so passed
// over is kept verbatim, its annotations with it (keepPassedOver).
func (f *fieldFold) keepAnnotatedCopies() {
	for i := range declarationIndex(len(f.reports.declarations)) {
		if !f.cone[i] {
			continue
		}
		chosenIndex, apart := f.annotatedApart(i)
		if !apart {
			continue
		}
		f.reports.passedOver[i] = true
		chosenType := f.merged.Type.Target
		if len(f.conjuncts) > 0 {
			chosenType = f.reports.declarations[chosenIndex].property.Type.Target
		}
		relation := "that admit the same values but are annotated apart"
		if held := f.reports.annotationsHeldApart(i); len(held) > 0 {
			relation += " in the " + diag.Series(held) + " of a type it holds"
		}
		f.reports.reportPassedOver(i, chosenIndex, chosenType, f.reports.declarations[i].property.Type.Target, relation)
	}
}

// annotationFields are the names a document spells the fields of a type's
// TypeCommon with that give its annotations, as CompareTypeAnnotations reads them:
// its docs, its deprecation, and its examples.
var annotationFields = []string{"deprecation", "docs", "examples"}

// annotationsHeldApart takes from declarations[index]'s notes each saying it
// gives an annotation of a type the field holds otherwise (builder.differ),
// which states the loss the report of a copy annotated apart states, and
// returns the annotations they name, sorted, each once, for that one report to
// name.
func (reports *foldReports) annotationsHeldApart(index declarationIndex) []string {
	var held []string
	reports.notes[index] = slices.DeleteFunc(reports.notes[index], func(item note) bool {
		if !slices.Contains(annotationFields, item.heldField) {
			return false
		}
		held = append(held, item.heldField)
		return true
	})
	slices.Sort(held)
	return slices.Compact(held)
}

// annotatedApart returns the declaration whose type, one the field takes,
// admits what declarations[index]'s does, and true where none such carries
// every annotation declarations[index]'s gives
// (FieldDeclarationContext.CompareTypeAnnotations).
func (f *fieldFold) annotatedApart(index declarationIndex) (declarationIndex, bool) {
	chosenIndexes := []declarationIndex{f.chosen}
	if len(f.conjuncts) > 0 {
		chosenIndexes = chosenIndexes[:0]
		for _, part := range f.conjuncts {
			chosenIndexes = append(chosenIndexes, part.decl)
		}
	}
	other := f.reports.declarations[index].property.Type.Target
	found, apart := declarationIndex(0), false
	for _, chosenIndex := range chosenIndexes {
		target := f.reports.declarations[chosenIndex].property.Type.Target
		if target == other {
			return chosenIndex, false
		}
		switch f.reports.merger.Context.CompareTypeAnnotations(target, other) {
		case AnnotationsSubsumed:
			return chosenIndex, false
		case AnnotationsDiffer:
			if !apart {
				found, apart = chosenIndex, true
			}
		default: // TypesNotEquivalent: no copy of other.
		}
	}
	return found, apart
}

// reportPassedOver notes at declarations[index] that its type, passedOverType,
// which the field does not take, and chosenType, the type
// declarations[chosenIndex] gives, relate as relation says, naming as chosen
// the first written of the declarations giving chosenType (chosenDeclaration).
func (reports *foldReports) reportPassedOver(index, chosenIndex declarationIndex, chosenType, passedOverType ir.TypeID, relation string) {
	places := reports.merger.places()
	chosenFirst := reports.chosenDeclaration(chosenIndex, typedAs(reports.declarations, chosenIndex), fieldGivenTogether)
	passedOverAt := fieldPlace(places, reports.declarations[index], fieldGivenTogether)
	chosenPlace := fieldPlace(places, reports.declarations[chosenFirst], fieldGivenTogether)
	chosenPlaceName := placeName(reports.merger.Sources, chosenPlace, passedOverAt.Source)
	chosenName, otherName := typePairNames(reports.merger.registryReader(), chosenType, passedOverType)
	gives := fmt.Sprintf("give types %s and %s %s", chosenName, otherName, relation)
	reports.notes[index] = append(reports.notes[index], note{severity: ir.SeverityInfo, code: diag.DegradedConstruct, at: passedOverAt, chosenAt: &chosenPlace,
		message: reports.aboutPair(index, passedOverAt, chosenPlace, gives, "the type "+chosenPlaceName+" gives")})
}

// disagree notes the conflicting-redeclaration warning at declarations[index],
// which says something of reportedField, disagreesOver, that
// declarations[chosenIndex] says otherwise, and marks it passed over. Warning,
// not info: the two cannot both hold, or no one value states them. It names as
// chosen the first written of the declarations agreeing with
// declarations[chosenIndex], agrees saying which.
func (reports *foldReports) disagree(index, chosenIndex declarationIndex, reportedField, disagreesOver string, agrees declarationPredicate) {
	reports.passedOver[index] = true
	if slices.ContainsFunc(reports.notes[index], func(item note) bool { return item.disagreesOver == disagreesOver }) {
		return
	}
	places := reports.merger.places()
	chosenFirst := reports.chosenDeclaration(chosenIndex, agrees, reportedField)
	passedOverAt := fieldPlace(places, reports.declarations[index], reportedField)
	chosenPlace := fieldPlace(places, reports.declarations[chosenFirst], reportedField)
	chosenPlaceName := placeName(reports.merger.Sources, chosenPlace, passedOverAt.Source)
	reports.notes[index] = append(reports.notes[index], note{severity: ir.SeverityWarning, code: diag.ConflictingRedeclaration,
		disagreesOver: disagreesOver, at: passedOverAt, chosenAt: &chosenPlace,
		message: reports.aboutPair(index, passedOverAt, chosenPlace, "disagree: "+disagreesOver, "what "+chosenPlaceName+" says")})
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
// the first written (writtenBefore) of declarations[chosenIndex] and the
// declarations agrees says give what it gives, so no order of the declarations
// decides which of several agreeing ones a report names. Each declaration is
// placed where it writes reportedField (fieldPlace).
func (reports *foldReports) chosenDeclaration(chosenIndex declarationIndex, agrees declarationPredicate, reportedField string) declarationIndex {
	places := reports.merger.places()
	out := chosenIndex
	for j := range declarationIndex(len(reports.declarations)) {
		if j != out && agrees(j) && writtenBefore(fieldPlace(places, reports.declarations[j], reportedField), fieldPlace(places, reports.declarations[out], reportedField)) {
			out = j
		}
	}
	return out
}

// writtenFirst orders two declarations by index as a report about what they
// give together places them (fieldPlace): whether the first is written before
// the second.
func (reports *foldReports) writtenFirst() func(first, second declarationIndex) bool {
	places := reports.merger.places()
	return func(first, second declarationIndex) bool {
		return writtenBefore(fieldPlace(places, reports.declarations[first], fieldGivenTogether), fieldPlace(places, reports.declarations[second], fieldGivenTogether))
	}
}

// fieldGivenTogether names no field one declaration gives: a report about the
// type, its bounds or its visibility, which several declarations give jointly.
const fieldGivenTogether = ""

// typedAs is the agreement of a type drop: a declaration agrees with
// declarations[chosenIndex] where it names the type that one does.
func typedAs(declarations []declaration, chosenIndex declarationIndex) declarationPredicate {
	target := declarations[chosenIndex].property.Type.Target
	return func(index declarationIndex) bool { return declarations[index].property.Type.Target == target }
}

// foldConstraints intersects the constraints the cone writes on the property.
// Where the fold composes the field's model, which holds no bound, the bounds
// of each declaration's own node intersect there too (ownBounds): its property
// leaves them to that node, which the composed model does not represent.
func (f *fieldFold) foldConstraints() {
	sets := make([]*ir.Constraints, len(f.reports.declarations))
	for i, decl := range f.reports.declarations {
		switch {
		case !f.cone[i]:
		case len(f.conjuncts) > 0:
			sets[i] = intersectedOrNil(decl.property.Constraints, f.ownBounds(declarationIndex(i)))
		default:
			sets[i] = decl.property.Constraints
		}
	}
	f.merged.Constraints = intersectConstraints(sets, f.reports.writtenFirst(), f.reports.disagree)
}

// ownBounds returns the value bounds held by the node declarations[index]'s
// type names where that node is hoisted at the declaration, its position's
// own, and nil otherwise: a property owning its node leaves those bounds to it
// (docs/compilers/openapi.md#constraints). A List's or a Tuple's are read by
// no property, which never held them.
func (f *fieldFold) ownBounds(index declarationIndex) *ir.Constraints {
	decl := f.reports.declarations[index]
	typeDef, ok := f.reports.merger.resolve(decl.property.Type.Target)
	if !ok || !hoistedAt(typeDef, decl.sites()) {
		return nil
	}
	switch node := typeDef.(type) {
	case *ir.Model:
		return node.Constraints
	case *ir.Map, *ir.Scalar, *ir.Union, *ir.Enum:
		return boundsOf(node)
	case *ir.Primitive, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return nil
}

// intersectedOrNil returns a copy of first and second intersected
// (Constraints), writing to neither, or nil where both are.
func intersectedOrNil(first, second *ir.Constraints) *ir.Constraints {
	if first == nil && second == nil {
		return nil
	}
	var intersected ir.Constraints
	return Constraints(Constraints(&intersected, first), second)
}

// foldValues settles the default and the examples from the cone. A value the
// field does not adopt (adopts) is refused, reported and kept at the
// declaration that wrote it; of the rest, the last written is chosen, and a
// declaration writing another is reported and kept. Refusing first means a
// value the field takes is chosen whichever order the declarations come in.
func (f *fieldFold) foldValues() {
	declarations := f.reports.declarations
	takesDefault := make([]bool, len(declarations))
	takesExamples := make([]bool, len(declarations))
	for i := range declarations {
		if !f.cone[i] {
			continue
		}
		takesDefault[i], takesExamples[i] = f.judgeDeclarationValues(declarationIndex(i))
	}
	f.merged.Default, _ = lastWritten(f.reports, "default", func(index declarationIndex, property *ir.Property) (*ir.Value, bool) {
		return property.Default, takesDefault[index] && property.Default != nil
	}, func(first, second *ir.Value) bool { return sameValue(*first, *second) }, nil)
	f.merged.Examples, _ = lastWritten(f.reports, "examples", func(index declarationIndex, property *ir.Property) ([]ir.Example, bool) {
		return property.Examples, takesExamples[index] && len(property.Examples) > 0
	}, sameExamples, nil)
}

// judgeDeclarationValues checks whether the merged field adopts
// declarations[index]'s default and examples, recording refusal diagnostics
// and marking the declaration passed over whenever either is refused.
func (f *fieldFold) judgeDeclarationValues(index declarationIndex) (takesDefault, takesExamples bool) {
	prop := f.reports.declarations[index].property
	var refused []string
	ownRefused := map[string]bool{}
	takesDefault = true
	if prop.Default != nil {
		admitted, ownRefuses := f.adopts(index, *prop.Default)
		takesDefault = admitted
		if !admitted {
			refused = append(refused, "default")
			ownRefused["default"] = ownRefuses
		}
	}
	takesExamples, examplesOwnRefuses := f.adoptsExamples(index, prop.Examples)
	if !takesExamples {
		refused = append(refused, "examples")
		ownRefused["examples"] = examplesOwnRefuses
	}
	if len(refused) > 0 {
		f.reports.passedOver[index] = true
		f.reports.refuse(index, refused, ownRefused)
	}
	return takesDefault, takesExamples
}

// adoptsExamples reports whether every valued example in examples is adopted by
// the merged field, and whether any refused example is already refused by
// declarations[index]'s own declaration.
func (f *fieldFold) adoptsExamples(index declarationIndex, examples []ir.Example) (admitted, ownRefuses bool) {
	admitted = true
	for _, example := range examples {
		if example.Value == nil {
			continue
		}
		ok, own := f.adopts(index, *example.Value)
		if !ok {
			admitted = false
			ownRefuses = ownRefuses || own
		}
	}
	return admitted, ownRefuses
}

// refuse notes at declarations[index] that the merged type refuses the values
// it gives, what, its default, its examples or both: both in one note where one
// place writes them with one severity, and each in its own where a settled
// member took them from two places or only one is refused by its own
// declaration.
func (reports *foldReports) refuse(index declarationIndex, what []string, ownRefused map[string]bool) {
	places := reports.merger.places()
	if len(what) > 1 && (fieldPlace(places, reports.declarations[index], what[0]) != fieldPlace(places, reports.declarations[index], what[1]) ||
		ownRefused[what[0]] != ownRefused[what[1]]) {
		for _, fieldName := range what {
			reports.noteRefusal(index, []string{fieldName}, ownRefused[fieldName])
		}
		return
	}
	reports.noteRefusal(index, what, ownRefused[what[0]])
}

// noteRefusal notes at declarations[index] that the merged type refuses what it
// gives, values one place writes, there and naming it. A value already refused
// by its own declaration keeps warning severity (matching
// pass/invalid-default-value on a standalone declaration); one refused only by
// another declaration's narrowing is an info.
func (reports *foldReports) noteRefusal(index declarationIndex, what []string, ownRefuses bool) {
	at := fieldPlace(reports.merger.places(), reports.declarations[index], what[0])
	severity := ir.SeverityInfo
	if ownRefuses {
		severity = ir.SeverityWarning
	}
	reports.notes[index] = append(reports.notes[index], note{severity: severity, code: diag.DegradedConstruct, at: at, message: fmt.Sprintf(
		"field %q: the type its declarations merge to refuses the %s %s gives; not adopted, "+
			"and that declaration %s", reports.wireName, diag.Series(what), placeName(reports.merger.Sources, at, at.Source),
		reports.declarations[index].keptAs())})
}

// sameExamples reports whether two example lists say the same, each example's
// value compared as one JSON value (sameValue) and the rest of it deeply.
func sameExamples(first, second []ir.Example) bool {
	return slices.EqualFunc(first, second, func(example, irExample ir.Example) bool {
		firstVal, secondVal := example.Value, irExample.Value
		example.Value, irExample.Value = nil, nil
		if !reflect.DeepEqual(example, irExample) || (firstVal == nil) != (secondVal == nil) {
			return false
		}
		return firstVal == nil || sameValue(*firstVal, *secondVal)
	})
}

// maxFoldAdmissionJudgments bounds value-admission judgments for one property
// value adoption check during allOf field folding.
const maxFoldAdmissionJudgments = 1 << 18

// adopts reports whether the field adopts value, which declarations[index]
// wrote, and whether declarations[index]'s own type and constraints already
// refuse value. A value is refused only where a bound another declaration
// carried, an entry another kept verbatim, or the fold's value admission
// reader says no; an unknown answer refuses nothing.
func (f *fieldFold) adopts(index declarationIndex, value ir.Value) (admitted, ownRefuses bool) {
	own := &f.reports.declarations[index].property
	registry := f.reports.merger.registryReader()
	beyond := boundsBeyond(allBounds(registry.lookup, &f.merged), allBounds(registry.lookup, own))
	admission, used, ok := registry.admission.Check(f.merged.Type, own.Constraints, value, maxFoldAdmissionJudgments)
	beyondAdmission, _, beyondOK := registry.admission.CheckConstraintsWithin(beyond, value, maxFoldAdmissionJudgments-used)
	admitted = (!beyondOK || beyondAdmission != ir.MatchInvalid) &&
		othersEntriesAdmit(f.reports.declarations, f.cone, index, value) && (!ok || admission != ir.MatchInvalid)
	if !admitted {
		ownAdmission, _, ownOK := registry.admission.Check(own.Type, own.Constraints, value, maxFoldAdmissionJudgments)
		ownRefuses = ownOK && ownAdmission == ir.MatchInvalid
	}
	return admitted, ownRefuses
}

// othersEntriesAdmit reports whether each keyword a declaration of the cone
// but declarations[index] keeps verbatim with no IR home on its carrier, and
// declarations[index] does not keep alike, admits value as OpenAPI, the source
// format, reads it (carriedEntriesAdmit): a text bound kept beside a type that
// does not take it binds the field's value as one typed would.
func othersEntriesAdmit(declarations []declaration, cone []bool, index declarationIndex, value ir.Value) bool {
	own := declarations[index].property.Unmodeled
	for j, decl := range declarations {
		if declarationIndex(j) == index || !cone[j] {
			continue
		}
		fromEntries := maps.Clone(decl.property.Unmodeled)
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
func carriedEntriesAdmit(keptMap ir.Unmodeled, value ir.Value) bool {
	for key, entry := range keptMap {
		if entry.Reason == ir.ReasonUnimplemented && (sourceFormatAdmissions{}).CheckUnmodeled(key, entry, value) == ir.MatchInvalid {
			return false
		}
	}
	return true
}

// foldUse settles who sends the field and sees it: required and secret where
// any declaration says so, and visible only in the lifecycles every
// declaration admits. A promoted redaction brings its marker in either order,
// and a declared one brings none. Declarations that empty a set none empties
// on its own are reported once (reportDisjointVisibility); one that does is
// its own reader's to report.
func (f *fieldFold) foldUse() {
	for i, decl := range f.reports.declarations {
		f.merged.Required = f.merged.Required || decl.property.Required
		f.merged.Secret = f.merged.Secret || decl.property.Secret
		f.merged.Provenance.Inferred = ir.JoinInferred(f.merged.Provenance.Inferred, decl.secretBy)
		if i > 0 {
			f.merged.Visibility = mergeVisibility(f.merged.Visibility, decl.property.Visibility)
		}
	}
	emptiedAlone := slices.ContainsFunc(f.reports.declarations, func(decl declaration) bool {
		return decl.property.Visibility.None
	})
	if f.merged.Visibility.None && !emptiedAlone {
		f.reports.reportDisjointVisibility()
	}
}

// reportDisjointVisibility reports that the declarations restricting the
// field's lifecycles, each writing readOnly or writeOnly, leave it visible in
// none: at the first of them written (writtenBefore), naming each in that
// order, so no order of the declarations decides where it sits or what it says.
// foldUse calls it only where no declaration is visible in none alone, so each
// restricting one names the lifecycles it keeps (ir.Visibility.Only).
func (reports *foldReports) reportDisjointVisibility() {
	var restricting []declarationIndex
	for i, decl := range reports.declarations {
		if len(decl.property.Visibility.Only) > 0 {
			restricting = append(restricting, declarationIndex(i))
		}
	}
	placesCtx := reports.merger.places()
	places := make([]ir.Provenance, len(reports.declarations))
	for _, i := range restricting {
		places[i] = fieldPlace(placesCtx, reports.declarations[i], fieldGivenTogether)
	}
	slices.SortStableFunc(restricting, func(first, second declarationIndex) int { return compareSourceOrder(places[first], places[second]) })
	first := restricting[0]
	named := make([]string, len(restricting))
	for index, i := range restricting {
		named[index] = placeName(reports.merger.Sources, places[i], places[first].Source) + " (" + diag.Series(reports.declarations[i].property.Visibility.Only) + ")"
	}
	reports.note(first, ir.SeverityWarning, diag.DisjointVisibility,
		"field %q: its declarations restrict it to disjoint lifecycles, %s; the merged field is visible in none",
		reports.wireName, diag.Series(slices.Compact(named)))
}

// Detail precedence tiers for docs and deprecation (#2184): a detail written on
// the declaration itself outranks one borrowed from a $ref referent, and a
// detail borrowed from the field's chosen type outranks one borrowed from a
// passed-over referent. Zero is unset.
const (
	detailOtherReferent = iota + 1
	detailChosenReferent
	detailWritten
)

// detailRank classifies where declarations[index]'s detail came from: written
// on the declaration itself (detailWritten), borrowed from the field's chosen
// target (detailChosenReferent), or borrowed from another referent
// (detailOtherReferent).
func (f *fieldFold) detailRank(index declarationIndex, matchesNode func(ir.TypeCommon) bool) int {
	decl := f.reports.declarations[index]
	typeDef, ok := f.reports.merger.resolve(decl.property.Type.Target)
	if !ok || hoistedAt(typeDef, decl.sites()) {
		return detailWritten
	}
	view := f.reports.merger.registryReader().view(typeDef, "")
	if !matchesNode(*view.Common()) {
		return detailWritten
	}
	if decl.property.Type.Target == f.merged.Type.Target {
		return detailChosenReferent
	}
	return detailOtherReferent
}

// foldDocs settles the field's title, description and external links from every
// declaration (docs describe the field, not a shape, so a dropped declaration's
// count too): written details are chosen over borrowed ones, details borrowed
// from the chosen type are chosen over those borrowed from passed-over
// referents (#2184), and ties go to the last written.
func (f *fieldFold) foldDocs() {
	same := func(first, second string) bool { return first == second }
	f.merged.Docs.Summary, _ = lastWritten(f.reports, "title", func(_ declarationIndex, property *ir.Property) (string, bool) {
		return property.Docs.Summary, property.Docs.Summary != ""
	}, same, func(index declarationIndex, value string) int {
		return f.detailRank(index, func(common ir.TypeCommon) bool { return common.Docs.Summary == value })
	})
	f.merged.Docs.Description, _ = lastWritten(f.reports, "description", func(_ declarationIndex, property *ir.Property) (string, bool) {
		return property.Docs.Description, property.Docs.Description != ""
	}, same, func(index declarationIndex, value string) int {
		return f.detailRank(index, func(common ir.TypeCommon) bool { return common.Docs.Description == value })
	})
	f.merged.Docs.ExternalDocs, _ = lastWritten(f.reports, "external docs", func(_ declarationIndex, property *ir.Property) ([]ir.ExternalDoc, bool) {
		return property.Docs.ExternalDocs, len(property.Docs.ExternalDocs) > 0
	}, slices.Equal[[]ir.ExternalDoc], func(index declarationIndex, value []ir.ExternalDoc) int {
		return f.detailRank(index, func(common ir.TypeCommon) bool { return slices.Equal(common.Docs.ExternalDocs, value) })
	})
}

// sameDeprecation reports whether first and second state one deprecation, field
// by field and the replacements in order. TestSameDeprecation_ReadsEveryField
// holds it to every field ir.Deprecation declares.
func sameDeprecation(first, second *ir.Deprecation) bool {
	return first.Message == second.Message && first.Since == second.Since && first.RemovalVersion == second.RemovalVersion &&
		first.RemovalDate == second.RemovalDate && slices.Equal(first.ReplacedBy, second.ReplacedBy)
}

// foldAnnotations settles the field's deprecation and XML hints as foldDocs
// settles its docs: neither is bound to a shape. A promotion marks the
// declaration it read (promotion.Promoter.Deprecation), so the field takes the
// marker of the declaration whose deprecation it keeps, whichever declaration
// that is.
func (f *fieldFold) foldAnnotations() {
	dep, depAt := lastWritten(f.reports, "deprecation", func(_ declarationIndex, property *ir.Property) (*ir.Deprecation, bool) {
		return property.Deprecation, property.Deprecation != nil
	}, sameDeprecation, func(index declarationIndex, value *ir.Deprecation) int {
		return f.detailRank(index, func(common ir.TypeCommon) bool {
			return common.Deprecation != nil && sameDeprecation(common.Deprecation, value)
		})
	})
	f.merged.Deprecation = dep
	if dep != nil {
		f.merged.Provenance.Inferred = ir.JoinInferred(f.merged.Provenance.Inferred, f.reports.declarations[depAt].property.Provenance.Inferred)
	}
	// XMLHints.Wrapped is a pointer, which == would compare by address.
	f.merged.XML, _ = lastWritten(f.reports, "xml", func(_ declarationIndex, property *ir.Property) (*ir.XMLHints, bool) {
		return property.XML, property.XML != nil
	}, func(first, second *ir.XMLHints) bool { return reflect.DeepEqual(first, second) }, nil)
}

// lastWritten returns the highest-ranked (last on ties) value of reportedField
// a declaration gives (of), along with the chosen declaration's index, or the
// zero value when none gives one. When rank is nil, every declaration ranks
// equally so the last written is chosen. Every other declaration giving a
// differing value is reported and kept verbatim: the field has one slot for it.
func lastWritten[T any](reports *foldReports, reportedField string,
	of func(index declarationIndex, property *ir.Property) (T, bool),
	same func(first, second T) bool,
	rank func(index declarationIndex, value T) int,
) (T, declarationIndex) {
	var chosen T
	at, found, bestRank := declarationIndex(0), false, 0
	for i := declarationIndex(len(reports.declarations)) - 1; i >= 0; i-- {
		declaredValue, gives := of(i, &reports.declarations[i].property)
		if !gives {
			continue
		}
		currentRank := 0
		if rank != nil {
			currentRank = rank(i, declaredValue)
		}
		if !found || currentRank > bestRank {
			chosen, at, found, bestRank = declaredValue, i, true, currentRank
		}
	}
	if !found {
		return chosen, 0
	}
	givesKept := func(index declarationIndex) bool {
		otherValue, givesToo := of(index, &reports.declarations[index].property)
		return givesToo && same(chosen, otherValue)
	}
	places := reports.merger.places()
	chosenFirst := reports.chosenDeclaration(at, givesKept, reportedField)
	for i := declarationIndex(len(reports.declarations)) - 1; i >= 0; i-- {
		declaredValue, gives := of(i, &reports.declarations[i].property)
		if !gives || same(chosen, declaredValue) {
			continue
		}
		reports.passedOver[i] = true
		passedOverAt := fieldPlace(places, reports.declarations[i], reportedField)
		chosenPlace := fieldPlace(places, reports.declarations[chosenFirst], reportedField)
		chosenPlaceName := placeName(reports.merger.Sources, chosenPlace, passedOverAt.Source)
		reports.notes[i] = append(reports.notes[i], note{severity: ir.SeverityInfo, code: diag.DegradedConstruct,
			at: passedOverAt, chosenAt: &chosenPlace,
			message: reports.aboutPair(i, passedOverAt, chosenPlace, "give its "+reportedField+" differently",
				"the one "+chosenPlaceName+" gives")})
	}
	reports.singleSource(reportedField, at, givesKept)
	return chosen, at
}

// singleSource records that reportedField's value is the one
// declarations[chosenIndex] and those agrees names give, and so is written
// where the first written of them writes it (foldReports.valueWrittenAt).
func (reports *foldReports) singleSource(reportedField string, chosenIndex declarationIndex, agrees declarationPredicate) {
	if reports.valueWrittenAt == nil {
		reports.valueWrittenAt = map[string]ir.Provenance{}
	}
	reports.valueWrittenAt[reportedField] = fieldPlace(reports.merger.places(),
		reports.declarations[reports.chosenDeclaration(chosenIndex, agrees, reportedField)], reportedField)
}

// note records a diagnostic about declarations[index] alone, reported when the
// fold finishes where that declaration is written (fieldPlace).
func (reports *foldReports) note(index declarationIndex, severity ir.Severity, code, format string, args ...any) {
	reports.notes[index] = append(reports.notes[index], note{severity: severity, code: code, message: fmt.Sprintf(format, args...),
		at: fieldPlace(reports.merger.places(), reports.declarations[index], fieldGivenTogether)})
}

// foldUnmodeled unions every declaration's Unmodeled into the field's: a key
// two declarations give is the last one's, and an earlier one keeping another
// construct under it is reported and kept. Of two keeping one construct, the
// first written is chosen, so no order of the declarations decides where the
// field says it was written. A structure the field's type narrows gives the
// $ref it keeps verbatim with the rest (keptReferences).
func (f *fieldFold) foldUnmodeled() {
	var merged ir.Unmodeled
	from := map[string]declarationIndex{}
	places := f.reports.merger.places()
	for i := declarationIndex(len(f.reports.declarations)) - 1; i >= 0; i-- {
		decl := f.reports.declarations[i]
		given := decl.property.Unmodeled
		if f.cone[i] && decl.property.Type.Target != f.merged.Type.Target {
			given = withNarrowedStructureReferences(f.reports.merger.registryReader(), decl.property.Type.Target, given)
		}
		if !f.cone[i] {
			given = withoutShapeEntries(decl.property.Provenance, given)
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
			case sameEntry(f.reports.merger.Context, merged[key], entry):
				if writtenBefore(entry.Provenance, merged[key].Provenance) {
					merged[key] = entry
				}
			default:
				f.reports.passedOver[i] = true
				chosenFirst := f.reports.chosenDeclaration(at, keepsEntry(f.reports.declarations, f.reports.merger.Context, merged, key), key)
				passedOverAt := fieldPlace(places, f.reports.declarations[i], key)
				chosenPlace := fieldPlace(places, f.reports.declarations[chosenFirst], key)
				chosenPlaceName := placeName(f.reports.merger.Sources, chosenPlace, passedOverAt.Source)
				f.reports.notes[i] = append(f.reports.notes[i], note{severity: ir.SeverityInfo, code: diag.DegradedConstruct,
					at: passedOverAt, chosenAt: &chosenPlace,
					message: f.reports.aboutPair(i, passedOverAt, chosenPlace, "give its "+key+" differently",
						"the one "+chosenPlaceName+" gives")})
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(from)) {
		f.reports.singleSource(key, from[key], keepsEntry(f.reports.declarations, f.reports.merger.Context, merged, key))
	}
	f.merged.Unmodeled = merged
}

// withNarrowedStructureReferences returns given, what a declaration whose type
// is target keeps, with the references a structure target represents keeps
// verbatim (keptReferences): the field's type narrows the structure, which no
// node then holds.
func withNarrowedStructureReferences(registry registryReader, target ir.TypeID, given ir.Unmodeled) ir.Unmodeled {
	typeDef, ok := registry.lookup(target)
	if !ok {
		return given
	}
	end := registry.unaliased(typeDef)
	references := keptReferences(end.Common().Unmodeled)
	if !isStructural(end) || len(references) == 0 {
		return given
	}
	out := maps.Clone(references)
	maps.Copy(out, given)
	return out
}

// keepsEntry is which declarations give key the entry merged keeps under it.
func keepsEntry(declarations []declaration, walk FieldDeclarationContext, merged ir.Unmodeled, key string) declarationPredicate {
	return func(index declarationIndex) bool {
		other, holds := declarations[index].property.Unmodeled[key]
		return holds && sameEntry(walk, merged[key], other)
	}
}

// sameEntry reports whether first and second, the entry two declarations give
// one key, are one: written alike, and, where they write a reference, admitting
// alike where each is written (FieldDeclarationContext.DeclarationsEquivalent),
// as the same text may name another schema under another base.
func sameEntry(walk FieldDeclarationContext, first, second ir.UnmodeledEntry) bool {
	return bytes.Equal(first.Value, second.Value) && (!unmodeled.WritesReference(first.Value) || walk.DeclarationsEquivalent(first.Provenance, second.Provenance))
}

// finish returns the field and, declaration by declaration, what the fold noted
// there (note.at), keeping each declaration the model declares that it passed
// over something of verbatim (keepPassedOver).
func (f *fieldFold) finish() (ir.Property, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	for i := range declarationIndex(len(f.reports.declarations)) {
		diags = appendNoteDiagnostics(diags, f.reports.notes[i]...)
		diags = append(diags, f.reports.keepPassedOver(&f.merged, i)...)
	}
	return f.merged, diags
}

// keepPassedOver keeps declarations[index] verbatim beside merged where the
// fold passed over something of it and the model declares it
// (keepPassedOverDeclaration), and returns what keeping it reports.
func (reports *foldReports) keepPassedOver(merged *ir.Property, index declarationIndex) []ir.Diagnostic {
	decl := reports.declarations[index]
	if !reports.passedOver[index] || decl.via != nil {
		return nil
	}
	return reports.merger.keepPassedOverDeclaration(merged, decl.property.Provenance, decl.source)
}

// appendNoteDiagnostics appends to diags what notes say, each where it sits
// (note.at), naming where the declaration it chose is written where it is
// about a pair (ir.RelatedPrecedent).
func appendNoteDiagnostics(diags []ir.Diagnostic, notes ...note) []ir.Diagnostic {
	for _, current := range notes {
		diagnostic := diag.Newf(current.severity, current.code, current.at, "%s", current.message)
		if current.chosenAt != nil {
			diagnostic.Related = []ir.Related{{Role: ir.RelatedPrecedent, Provenance: *current.chosenAt}}
		}
		diags = append(diags, diagnostic)
	}
	return diags
}

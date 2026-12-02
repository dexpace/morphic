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
	// so a report names the one an entry brought a declaration from (at).
	Sources []ir.SourceInfo
	// AliasChainIndex is the run's index of its alias chains, over the
	// registry its settlements receive, and AliasChainReadings what merge reads
	// of them through it: each built once a run, so a chain many models' folds
	// read is read once.
	AliasChainIndex    *ir.AliasChainIndex
	AliasChainReadings *AliasChainReadings
	// ValueAdmissionReader judges whether a type admits a value
	// (NewFoldValueAdmissionReader), over the registry the run's readings
	// read: a fold judges each value a declaration gives with it (adopts).
	ValueAdmissionReader *ir.ValueAdmissionReader
	// PrunedDiagnostics, when non-nil, records alternate messages for drop
	// diagnostics naming an anonymous losing TypeID so post-settlement pruning
	// can substitute them if and only if that TypeID is actually removed.
	PrunedDiagnostics *[]PrunedDiagnostic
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
	// valueSites, when non-nil, records where the value of each field a fold
	// takes from one declaration is written (singleSource), for the member a
	// settlement folds, whose reports a fold composing it sites there.
	valueSites map[string]ir.Provenance
	// staged, when non-nil, holds the nodes the steps of a cycle's fold have
	// minted, which no registry holds (stagedMints), and is read before the
	// registry.
	staged *stagedMints
}

// FieldDeclarationContext is what a fold asks of the walk that declared the
// field.
type FieldDeclarationContext interface {
	// Mint registers node, which stands for the declarations of the field
	// pointer names (fieldSpan), or for what their types hold at a position
	// below it, and returns the ID it is registered under. It fills what in
	// node's TypeCommon names and places the node, and an enum's member IDs:
	// the lowering's to derive. The fold reads what it mints, so it registers
	// at once. brought holds where each part of a model composing the
	// declarations' types, Base first (ir.ComposedOf), was brought, and assembled
	// what a node no schema is written at is assembled from
	// (folding.assembled); each is nil otherwise.
	Mint(pointer jsontext.Pointer, node ir.TypeDef, brought, assembled []jsontext.Pointer) ir.TypeID
	// Stage places node as Mint would, filling its TypeCommon and an enum's
	// member IDs, and returns the ID Mint registers it under, registering and
	// noting nothing: the working value of a step of a cycle's fold
	// (SettleCompositionCycle). Mint of a node Stage placed at pointer places
	// it alike.
	Stage(pointer jsontext.Pointer, node ir.TypeDef, assembled []jsontext.Pointer) ir.TypeID
	// Primitive returns the ID of the primitive of kind, registering it where
	// no lowering has: a node the fold builds may name a primitive no
	// declaration's type names, as a format a meet gives a bare kind does.
	Primitive(kind ir.PrimitiveKind) ir.TypeID
	// Interned reports whether a node stands at the pointer at names, read in
	// at's own document, which only the finished registry can answer.
	Interned(at ir.Provenance) bool
	// InDiscriminatorHierarchy reports whether the declaration written at at,
	// read in its own document, writes a $ref landing on a schema that takes
	// part in a discriminator hierarchy, as a written allOf's election reads
	// one: the fold elects the Base of a field's composition alike.
	InDiscriminatorHierarchy(at ir.Provenance) bool
	// IsComposedOf reports whether id is composed of target: a path of one
	// edge or more along ir.ComposedOf leads from one to the other, at any
	// depth.
	IsComposedOf(id, target ir.TypeID) bool
	// Alike reports whether the declarations at a and at b admit exactly the
	// same values, each read in its own document and dialect, judged on the
	// nodes they lowered to, or on the text each writes and what each $ref in
	// it lands on: under an $id naming another URI, or in another document, a
	// $ref spelled alike may name another schema. Where that cannot be shown
	// they are not alike. The fold asks it only of nodes or text keeping a
	// reference (annotation.WritesReference).
	Alike(a, b ir.Provenance) bool
	// AdmitsAlike reports whether the nodes a and b admit exactly the same
	// values, each read where it was written, an alias adding nothing read as
	// the end of its chain; where that cannot be shown, they do not.
	AdmitsAlike(a, b ir.TypeID) bool
	// AnnotationsCarried reports whether the nodes kept and other admit alike,
	// as AdmitsAlike reads them, and, where they do, whether kept's nodes give
	// every annotation other's give: each title, description, external link
	// and deprecation, at the same place, or for one an alias says, anywhere
	// on the chain. A field taking kept for other drops what it does not.
	AnnotationsCarried(kept, other ir.TypeID) (alike, carried bool)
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

// resolve looks the type id names up in the registry, or, for a step of a
// cycle's fold, among the nodes the steps staged first (stagedMints.lookup).
func (g *Merger) resolve(id ir.TypeID) (ir.TypeDef, bool) {
	if g.staged != nil {
		return g.staged.lookup(id)
	}
	td, ok := g.Reg[id]
	return td, ok
}

// registryLookup is the lookup g's registry is read through: the one the
// run's readings read, or for a Merger naming none its own over Reg.
func (g *Merger) registryLookup() func(ir.TypeID) (ir.TypeDef, bool) {
	if g.AliasChainReadings != nil {
		return g.AliasChainReadings.node
	}
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		td, ok := g.Reg[id]
		return td, ok
	}
}

// judgeAt is the judgment over g's registry of two declarations whose types
// are written at a and b (declaration.sites).
func (g *Merger) judgeAt(a, b []ir.Provenance) typeJudge {
	return typeJudge{registry: g.registry(), sites: declarationSites{walk: g.Walk, written: [2][]ir.Provenance{a, b}}}
}

// registry is what g's judgments read of the registry and its alias chains.
// A step of a cycle's fold asks the run's readings of a chain from a
// registered type alone (registry.chainsFrom), and judges values through a
// reader of its own (valueAdmission): a node it staged at one ID is replaced
// by the next step's, which no reading held for the run may read.
func (g *Merger) registry() registry {
	if g.staged != nil {
		return registry{resolve: g.resolve, readings: g.AliasChainReadings, staged: g.staged}
	}
	return registry{resolve: g.resolve, readings: g.AliasChainReadings, admission: g.ValueAdmissionReader}
}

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
	// valueAt is, for a settled member an entry brings, where the value of
	// each field its fold took from one declaration is written
	// (Declared.ValueAt), by the field's name in a report.
	valueAt map[string]ir.Provenance
	// carries holds, for what the chain of a cycle's fold has folded so far
	// (foldedSoFar), the own declarations of the component's members whose
	// say it carries, which a step it loses keeps verbatim
	// (SettleCompositionCycle).
	carries []declaration
}

// sites is where the nodes of d's type may be written, which tells one
// hoisted at its declaration from one a $ref brought there (hoistedAt): where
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
// (declarationPlace).
func (d declaration) assemblyPointer() jsontext.Pointer {
	if d.via != nil {
		return d.via.at
	}
	return d.property.Provenance.Pointer
}

// keptAs says what becomes of d where the field does not carry all it says:
// kept verbatim beside the field, or left declared on the model holding it,
// which the flattening still reads. What a cycle's chain folded so far stands
// for its members' own declarations, which are kept verbatim.
func (d declaration) keptAs() string {
	if d.via != nil && len(d.carries) == 0 {
		return "stays declared on its model"
	}
	return "is kept verbatim under Unmodeled"
}

// fold returns the property decls make together under allOf intersection
// (docs/compilers/openapi.md#allof-redeclared-property), and what it reports.
// decls is every declaration of one wire name, at least two, in declaration
// order; the field keeps the identity of the one identityDeclaration elects
// unless another model carries it (identify). Declaration order decides only
// a tie, reported, going to the later as the flattening's override does. What
// a declaration says that the field does not carry is reported there, and it
// is kept verbatim beside the field.
//
// A fold judges every pair of declarations, so it judges at most
// maxFoldDeclarations of them (judgedFirst, keepUnjudged).
func (g *Merger) fold(decls []declaration) (ir.Property, []ir.Diagnostic) {
	judged, _ := judgedFirst(g, decls)
	schema, key := fieldSpan(judged)
	merged, diags := g.foldAt(decls, key, nil)
	g.identify(&merged, judged, schema, key)
	return merged, diags
}

// foldAt is fold with no identity of its own, minting what it must under
// field, placed by assembled where no declaration names field
// (folding.assembled).
func (g *Merger) foldAt(decls []declaration, field jsontext.Pointer, assembled []jsontext.Pointer) (ir.Property, []ir.Diagnostic) {
	folding, past := g.folded(decls, field, assembled)
	merged, diags := folding.finish()
	return merged, append(diags, g.keepUnjudged(&merged, past)...)
}

// folded runs the fold of decls but those past maxFoldDeclarations, which it
// returns, to its last setting, its reports noted and not yet said
// (folding.finish).
func (g *Merger) folded(decls []declaration, field jsontext.Pointer, assembled []jsontext.Pointer) (*folding, []declaration) {
	judged, past := judgedFirst(g, decls)
	folding := newFolding(g.withFoldReader(), judged, field)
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
func judgedFirst(g *Merger, decls []declaration) (judged, past []declaration) {
	if len(decls) <= maxFoldDeclarations {
		return decls, nil
	}
	places := make([]ir.Provenance, len(decls))
	order := make([]int, len(decls))
	for i, declarationValue := range decls {
		places[i], order[i] = declarationPlace(g, declarationValue), i
	}
	slices.SortStableFunc(order, func(a, b int) int { return compareSourceOrder(places[a], places[b]) })
	cut := make([]bool, len(decls))
	for _, i := range order[maxFoldDeclarations:] {
		cut[i] = true
		past = append(past, decls[i])
	}
	for i, declarationValue := range decls {
		if !cut[i] {
			judged = append(judged, declarationValue)
		}
	}
	return judged, past
}

// keepUnjudged keeps each declaration past the bound that the model declares
// verbatim beside merged, leaves each another model holds declared there, and
// reports at the first of them written, where it is written (declarationPlace),
// that the fold judged none: what they say is kept, not folded.
func (g *Merger) keepUnjudged(merged *ir.Property, past []declaration) []ir.Diagnostic {
	if len(past) == 0 {
		return nil
	}
	diags := []ir.Diagnostic{diag.Newf(ir.SeverityError, diag.BudgetExceeded, declarationPlace(g, past[0]),
		"field %q is declared %d times, past the %d declarations one fold judges; the %d written after them are "+
			"unjudged, and each the model declares is kept verbatim under Unmodeled",
		merged.WireName, maxFoldDeclarations+len(past), maxFoldDeclarations, len(past))}
	for _, declaration := range past {
		if declaration.via == nil {
			diags = append(diags, g.keepLosingDeclaration(merged, declaration.property.Provenance, declaration.source)...)
		}
	}
	return diags
}

// folding is one fold in progress.
type folding struct {
	g     *Merger
	decls []declaration
	// field is the pointer the nodes the fold mints are named for: the
	// declaration naming the field (fieldSpan), or the member a composing model
	// declares, which no schema is written at, so assembled holds the positions
	// it is assembled from, which place what it mints
	// (FieldDeclarationContext.Mint); nil where a declaration names the field.
	field     jsontext.Pointer
	assembled []jsontext.Pointer
	// pos is the declarations' types judged against each other, and rel, winner
	// and conjuncts what it holds.
	pos position
	// rel[i][j] is the judgment of decls[i]'s type against decls[j]'s.
	rel [][]relation
	// winner is the declaration whose type the field takes, and cone marks
	// each declaration whose type is the same as the winner's, broader, or
	// meets it: the field's type holds every one of them, so it adopts their
	// shape detail. A meeting no node holds takes its declarations out of the
	// cone (meetField).
	winner int
	cone   []bool
	// conjuncts lists the types the field composes, which puts every
	// declaration in the cone, or nothing where the winner's type is the field's
	// (composition).
	conjuncts []conjunct
	merged    ir.Property
	// typeAt is where the nodes of the field's type may be written
	// (Merger.typeSites), once foldType has settled it: a node the fold built
	// holds members of declarations other than the winner.
	typeAt []ir.Provenance
	// notes holds what the fold reports at each declaration, in order, and
	// lost marks each declaration something of which the field does not carry.
	notes [][]note
	lost  []bool
	// apart marks each declaration naming, at some position, a node alike to
	// the one there but declared apart (markApart), kept verbatim (keepApart).
	apart []bool
}

// note is one diagnostic the fold reports at a declaration.
type note struct {
	sev     ir.Severity
	code    string
	message string
	// detail is what a disagreement is over, and empty on any other note.
	detail string
	// at is where the note sits: where the declaration it is about is written
	// (folding.place).
	at ir.Provenance
	// kept is, for a note about a pair, where the declaration whose say the
	// field kept is written (ir.RelatedKept), and nil on one about a single
	// declaration.
	kept *ir.Provenance
}

// newFolding judges every pair of decls once, picks the winner (widestCone) or
// the types to compose (composition), and starts the field from the first
// declaration, marked by no heuristic: the field names one only for a fact it
// keeps that one promoted (foldUse, foldAnnotations).
func newFolding(merger *Merger, decls []declaration, field jsontext.Pointer) *folding {
	n := len(decls)
	ms := make([]member, n)
	for i, declaration := range decls {
		ms[i] = member{ref: declaration.property.Type, decl: i}
	}
	position := merger.judgePosition(decls, ms, 0)
	foldingValue := &folding{
		g: merger, decls: decls, field: field, pos: position, rel: position.rel, winner: position.winner, conjuncts: position.conjuncts,
		cone: make([]bool, n), notes: make([][]note, n), lost: make([]bool, n), apart: make([]bool, n), merged: decls[0].property,
	}
	foldingValue.merged.Provenance.Inferred = ""
	for i := range n {
		foldingValue.cone[i] = len(foldingValue.conjuncts) > 0 || position.holds(foldingValue.winner, i)
	}
	return foldingValue
}

// foldType settles the field's type: the model composing the conjuncts, or the
// node the winner and the declarations meeting it stand on (meetField), admitting
// null as position.null reads the cone. Every declaration outside the cone loses
// its type (drop).
func (f *folding) foldType() {
	target := f.meetField()
	f.merged.Type = f.pos.null(f.g.registry(), func(i int) bool { return f.cone[i] }, 0)
	f.merged.Type.Target = target
	for i := range f.decls {
		if !f.cone[i] {
			f.drop(i)
		}
	}
	if len(f.conjuncts) == 0 {
		markApart(f, f.pos, func(i int) bool { return f.cone[i] }, target, 0)
	}
	f.typeAt = f.g.typeSites(f.merged, f.decls)
}

// meetField returns the field's target: the model the conjuncts compose, or the
// node the winner and the declarations meeting it stand on (builder). A dry run
// first, so a field whose meeting no node holds registers nothing: it keeps the
// winner's type, and each declaration meeting it leaves the cone, to be dropped
// and reported as an overlap.
func (f *folding) meetField() ir.TypeID {
	b := builder{f: f}
	if len(f.conjuncts) > 0 {
		return b.compose(f.conjuncts, f.field)
	}
	cone := func(i int) bool { return f.cone[i] }
	base, partners := f.pos.meeting(cone, unheldCopy(f, f.pos))
	dry := builder{f: f, dry: true}
	dry.meetNode(base, partners, f.field, 0)
	if dry.failed {
		for _, member := range partners {
			f.cone[member.decl] = false
		}
		return base.ref.Target
	}
	return b.meetNode(base, partners, f.field, 0)
}

// unheldCopy reports, of the members of p, whether member k is written by a
// declaration the model holds alone, at a node hoisted there (hoistedAt):
// nothing but this field holds that node, so what it says the node the field
// takes must hold, and a report about what two copies say otherwise names the
// first written of those agreeing, an identical copy among them. A node
// another model's declaration brings stays there, and one declared apart
// stands where it was declared. A copy of a model, which no meeting builds,
// joins only where it says what the winner's does not.
func unheldCopy(f *folding, p position) func(k int) bool {
	return func(k int) bool {
		declaration := f.decls[p.members[k].decl]
		td, ok := f.g.resolve(p.members[k].ref.Target)
		winner, held := f.g.resolve(p.members[p.winner].ref.Target)
		_, model := winner.(*ir.Model)
		return declaration.via == nil && ok && hoistedAt(td, declaration.sites()) &&
			(!held || !model || !reflect.DeepEqual(siteless(*td.Common()), siteless(*winner.Common())))
	}
}

// PrunedDiagnostic pairs a drop diagnostic's full message (naming an anonymous
// losing TypeID) with the replacement message to substitute after
// post-settlement pruning if Loser is actually removed from Document.Types.
type PrunedDiagnostic struct {
	Code       string
	Provenance ir.Provenance
	Full       string
	Pruned     string
	Loser      ir.TypeID
}

// drop reports how decls[i]'s type, which the field does not hold, relates to
// the winner's (typeJudge.relateFrom), even where nothing says how, since the type
// the field keeps then follows declaration order; and it marks the declaration
// lost. A type narrower than the winner that still lost shares its values. Its
// default, constraints and examples go with its type: they describe the shape
// that lost, and nothing downstream compares a Value's kind to its property's
// type, so adopting them would leave one field asserting two contradictory
// things.
func (f *folding) drop(i int) {
	f.lost[i] = true
	kept, loser := f.merged.Type.Target, f.decls[i].property.Type.Target
	switch f.rel[f.winner][i] {
	case relDisjoint:
		fullDetail := fmt.Sprintf("incompatible types %s and %s", kept, loser)
		f.disagree(i, f.winner, jointField, fullDetail, typedAs(f, f.winner))
		if isAnonymousType(f, loser) {
			prunedDetail := fmt.Sprintf("incompatible types (%s vs the declaration at %s)", kept, f.at(i, i))
			last := f.notes[i][len(f.notes[i])-1]
			recordPrunedDiagnostic(f, last.code, last.at, last.message,
				strings.Replace(last.message, fullDetail, prunedDetail, 1), loser)
		}
	case relOverlap, secondTypeIsNarrower, relMeet:
		reportLoss(f, i, f.winner, kept, loser, "whose values overlap but that the merge does not narrow to one")
	case relUndecided:
		reportLoss(f, i, f.winner, kept, loser, "that the merge cannot show to share a value or to share none")
	default:
		reportLoss(f, i, f.winner, kept, loser, "that the merge does not compare")
	}
}

// keepAnnotatedCopies marks lost each declaration of the cone whose type the
// field does not take but one it takes admits alike, where none of those
// carries every annotation its type gives (annotatedApart): choosing one of
// two copies documented apart would drop the other's docs. A declaration so
// lost is kept verbatim, its annotations with it (keepLost).
func keepAnnotatedCopies(f *folding) {
	for i := range f.decls {
		if !f.cone[i] {
			continue
		}
		keeper, apart := annotatedApart(f, i)
		if !apart {
			continue
		}
		f.lost[i] = true
		kept := f.merged.Type.Target
		if len(f.conjuncts) > 0 {
			kept = f.decls[keeper].property.Type.Target
		}
		reportLoss(f, i, keeper, kept, f.decls[i].property.Type.Target, "that admit the same values but are annotated apart")
	}
}

// annotatedApart returns the declaration whose type, one the field takes,
// admits what decls[i]'s does, and true where none such carries every
// annotation decls[i]'s gives (FieldDeclarationContext.AnnotationsCarried).
// The field takes the conjuncts' types where it composes them, and the
// winner's otherwise.
func annotatedApart(f *folding, i int) (int, bool) {
	keepers := []int{f.winner}
	if len(f.conjuncts) > 0 {
		keepers = keepers[:0]
		for _, conjunct := range f.conjuncts {
			keepers = append(keepers, conjunct.decl)
		}
	}
	other := f.decls[i].property.Type.Target
	found, apart := 0, false
	for _, keeper := range keepers {
		target := f.decls[keeper].property.Type.Target
		if target == other {
			return keeper, false
		}
		alike, carried := f.g.Walk.AnnotationsCarried(target, other)
		if alike && carried {
			return keeper, false
		}
		if alike && !apart {
			found, apart = keeper, true
		}
	}
	return found, apart
}

// isAnonymousType reports whether id resolves in fold's registry to an
// anonymous type.
func isAnonymousType(fold *folding, id ir.TypeID) bool {
	td, ok := fold.g.resolve(id)
	return ok && td.Common().Anonymous
}

// reportLoss records a degraded-construct diagnostic at decls[i], whose type
// loser the field does not take, naming kept, the type decls[keeper] gives,
// and registers the alternate location-based message to substitute if
// post-settlement pruning removes an anonymous loser.
func reportLoss(fold *folding, i, keeper int, kept, loser ir.TypeID, relation string) {
	anonLoser := isAnonymousType(fold, loser)
	keptBy := keptDeclaration(fold, keeper, typedAs(fold, keeper), jointField)
	full := fmt.Sprintf("declarations of field %q give types %s and %s %s; kept the type the declaration at %s gives over the one at %s, which %s",
		fold.merged.WireName, kept, loser, relation, atOf(fold, keptBy, i, jointField), atOf(fold, i, i, jointField), fold.decls[i].keptAs())
	notePair(fold, i, keptBy, ir.SeverityInfo, diag.DegradedConstruct, full, jointField)
	if anonLoser {
		last := fold.notes[i][len(fold.notes[i])-1]
		pruned := fmt.Sprintf("declarations of field %q give types %s; kept %s (from %s) over the declaration at %s, which %s",
			fold.merged.WireName, relation, kept, atOf(fold, keptBy, i, jointField), atOf(fold, i, i, jointField), fold.decls[i].keptAs())
		recordPrunedDiagnostic(fold, last.code, last.at, full, pruned, loser)
	}
}

// recordPrunedDiagnostic appends an alternate post-pruning message to fold's
// Merger.PrunedDiagnostics slice when the caller collects them.
func recordPrunedDiagnostic(fold *folding, code string, at ir.Provenance, full, pruned string, loser ir.TypeID) {
	if fold.g.PrunedDiagnostics == nil {
		return
	}
	*fold.g.PrunedDiagnostics = append(*fold.g.PrunedDiagnostics, PrunedDiagnostic{
		Code:       code,
		Provenance: at,
		Full:       full,
		Pruned:     pruned,
		Loser:      loser,
	})
}

// disagree notes the conflicting-redeclaration warning at decls[i], which says
// something of the field, detail, that decls[kept] says otherwise, and marks it
// lost. Warning, not info: the two cannot both hold, or no one value states
// them. It says "declarations", since one can sit beside allOf, not in an
// entry. A keyword a position writes on its node and its property is met
// twice, and said once. It names as kept the first written of the
// declarations agreeing with decls[kept] (keptDeclaration), agrees saying
// which, each placed where it writes field, a bound or the type (placeOf).
func (f *folding) disagree(i, kept int, field, detail string, agrees func(j int) bool) {
	f.lost[i] = true
	if slices.ContainsFunc(f.notes[i], func(noteValue note) bool { return noteValue.detail == detail }) {
		return
	}
	keptBy := keptDeclaration(f, kept, agrees, field)
	notePair(f, i, keptBy, ir.SeverityWarning, diag.ConflictingRedecl, fmt.Sprintf("declarations of field %q disagree: %s; "+
		"kept what the declaration at %s says over the one at %s, which %s", f.merged.WireName, detail, atOf(f, keptBy, i, field),
		atOf(f, i, i, field), f.decls[i].keptAs()), field)
	f.notes[i][len(f.notes[i])-1].detail = detail
}

// at is how a report the fold makes about decls[site], which sits where that
// declaration is written, names where decls[j] was written (place): by its
// pointer alone where the two share a document.
func (f *folding) at(j, site int) string {
	return f.named(f.place(j), f.place(site).Source)
}

// atOf is at for a report about field: the places it names are where each
// declaration writes field (placeOf).
func atOf(f *folding, j, site int, field string) string {
	return f.named(placeOf(f, j, field), placeOf(f, site, field).Source)
}

// named is how a report standing in the document in names irProvenance, a
// place: its pointer, followed by its document's name where that is another
// document, in which the pointer alone would read as one in the report's.
func (f *folding) named(irProvenance ir.Provenance, in int) string {
	if irProvenance.Source == in {
		return string(irProvenance.Pointer)
	}
	return string(irProvenance.Pointer) + " in " + f.g.Sources[irProvenance.Source].Path
}

// place is where decls[i] was written, in its own document, as a declaration
// an entry brings may be written in another, for a report about what several
// declarations give together, its type, bounds or visibility: where it is
// written, a $ref property's at the property, and a member an entry brings
// at the one place its type is written, or else where the member is written,
// or, written nowhere, as one its model's composition settled
// (unwrittenOwner), at that model, which no model composing it moves. A
// source out of range reads as the composing model's document.
func (f *folding) place(i int) ir.Provenance { return declarationPlace(f.g, f.decls[i]) }

// placeOf is where decls[i] writes field, the field a report is about: for a
// settled member whose fold took field from one declaration, where that one
// writes it (declaration.valueAt), and else where place places it, a field
// several declarations give jointly belonging to the type.
func placeOf(f *folding, i int, field string) ir.Provenance {
	return valuePlace(f.g, f.decls[i], field)
}

// valuePlace is placeOf for declarationValue, which no fold need hold.
func valuePlace(g *Merger, declarationValue declaration, field string) ir.Provenance {
	if at, single := declarationValue.valueAt[field]; single {
		return placed(g, at)
	}
	return declarationPlace(g, declarationValue)
}

// declarationPlace is where declarationValue was written, as folding.place
// reads it, for a declaration no fold holds, as one past the fold's bound.
func declarationPlace(g *Merger, declarationValue declaration) ir.Provenance {
	irProvenance := declarationValue.property.Provenance
	if declarationValue.via != nil && len(declarationValue.typeAt) == 1 {
		irProvenance = declarationValue.typeAt[0]
	}
	if irProvenance.Pointer == declarationValue.property.Provenance.Pointer {
		if owner, unwritten := unwrittenOwner(g, declarationValue); unwritten {
			irProvenance = owner.Provenance
		}
	}
	return placed(g, irProvenance)
}

// placed is irProvenance as a fold's report names it: in the composing
// model's document, through g.Doc, where it is that one's or its source is
// out of range, and as written in its own otherwise.
func placed(g *Merger, irProvenance ir.Provenance) ir.Provenance {
	if irProvenance.Source == g.Doc.Source || irProvenance.Source < 0 || irProvenance.Source >= len(g.Sources) {
		return g.Doc.At(irProvenance.Pointer)
	}
	return ir.Provenance{Source: irProvenance.Source, Pointer: irProvenance.Pointer, WrittenBy: irProvenance.WrittenBy}
}

// keptDeclaration is the declaration a report about a pair names as kept: the
// first written (writtenBefore) of decls[kept] and the declarations agrees
// says give what it gives, so no order of the declarations decides which of
// several agreeing ones a report names.
// Each declaration is placed where it writes field, the field the report is
// about (placeOf).
func keptDeclaration(f *folding, kept int, agrees func(j int) bool, field string) int {
	out := kept
	for j := range f.decls {
		if j != out && agrees(j) && writtenBefore(placeOf(f, j, field), placeOf(f, out, field)) {
			out = j
		}
	}
	return out
}

// writtenFirst orders two of f's declarations, by index, as a report about
// what they give together places them (placeOf): whether the first is written
// before the second.
func writtenFirst(f *folding) func(i, j int) bool {
	return func(i, j int) bool { return writtenBefore(placeOf(f, i, jointField), placeOf(f, j, jointField)) }
}

// jointField names no field one declaration gives: a report about the type,
// its bounds or its visibility, which several declarations give jointly.
const jointField = ""

// typedAs is the agreement of a type drop: a declaration agrees with
// decls[kept] where it names the type that one does.
func typedAs(f *folding, kept int) func(j int) bool {
	target := f.decls[kept].property.Type.Target
	return func(j int) bool { return f.decls[j].property.Type.Target == target }
}

// notePair records a diagnostic about decls[i], which gives something other
// than what decls[kept] gives, the place of which it carries (ir.RelatedKept).
// Each is placed where it writes field, the field the report is about
// (placeOf).
func notePair(f *folding, i, kept int, sev ir.Severity, code, message, field string) {
	keptAt := placeOf(f, kept, field)
	f.notes[i] = append(f.notes[i], note{sev: sev, code: code, message: message, at: placeOf(f, i, field), kept: &keptAt})
}

// unwrittenOwner returns the model declaring declarationValue, and whether
// that is a member an entry brings that the model's composition settled where
// no schema is written (settledAt).
func unwrittenOwner(g *Merger, declarationValue declaration) (*ir.Model, bool) {
	if declarationValue.via == nil {
		return nil, false
	}
	td, _ := g.resolve(declarationValue.owner)
	model, isModel := td.(*ir.Model)
	if !isModel {
		return nil, false
	}
	at, wire := declarationValue.property.Provenance.Pointer, declarationValue.property.WireName
	return model, at == settledAt(model, wire, false) || at == settledAt(model, wire, true)
}

// foldConstraints meets the constraints the cone writes on the property. Where
// the fold composes the field's model, which holds no bound, the bounds of each
// declaration's own node meet there too (ownBounds): its property leaves them to
// that node, which the composed model does not stand for.
func (f *folding) foldConstraints() {
	sets := make([]*ir.Constraints, len(f.decls))
	for i, declaration := range f.decls {
		switch {
		case !f.cone[i]:
		case len(f.conjuncts) > 0:
			sets[i] = metOrNil(declaration.property.Constraints, f.ownBounds(i))
		default:
			sets[i] = declaration.property.Constraints
		}
	}
	f.merged.Constraints = meetConstraints(sets, writtenFirst(f), f.disagree)
}

// ownBounds returns the value bounds held by the node decls[i]'s type names
// where that node is hoisted at the declaration, its position's own, and nil
// otherwise: a property owning its node leaves those bounds to it
// (docs/compilers/openapi.md#constraints). A List's or a Tuple's are read by
// no property, which never held them.
func (f *folding) ownBounds(i int) *ir.Constraints {
	declaration := f.decls[i]
	td, ok := f.g.resolve(declaration.property.Type.Target)
	if !ok || !hoistedAt(td, declaration.sites()) {
		return nil
	}
	switch n := td.(type) {
	case *ir.Model:
		return n.Constraints
	case *ir.MapT:
		return n.Constraints
	case *ir.Scalar:
		return n.Constraints
	case *ir.Union:
		return n.Constraints
	default:
		return nil
	}
}

// metOrNil returns a copy of a and b met (Constraints), writing to neither, or
// nil where both are.
func metOrNil(a, b *ir.Constraints) *ir.Constraints {
	if a == nil && b == nil {
		return nil
	}
	var met ir.Constraints
	return Constraints(Constraints(&met, a), b)
}

// foldValues settles the default and the examples from the cone. A value the
// field does not take (takes) is refused, reported and kept at the declaration
// that wrote it; of the rest, the last written is kept, and a declaration
// writing another is reported and kept. Refusing first means a value the field
// takes is kept whichever order the declarations come in.
func (f *folding) foldValues() {
	takesDefault := make([]bool, len(f.decls))
	takesExamples := make([]bool, len(f.decls))
	for i, declaration := range f.decls {
		if !f.cone[i] {
			continue
		}
		var refused []string
		takesDefault[i] = declaration.property.Default == nil || f.adopts(i, *declaration.property.Default)
		if !takesDefault[i] {
			refused = append(refused, "default")
		}
		takesExamples[i] = !slices.ContainsFunc(declaration.property.Examples, func(example ir.Example) bool {
			return example.Value != nil && !f.adopts(i, *example.Value)
		})
		if !takesExamples[i] {
			refused = append(refused, "examples")
		}
		if len(refused) > 0 {
			f.lost[i] = true
			f.refuse(i, refused)
		}
	}
	f.merged.Default = lastWritten(f, "default", func(i int, property *ir.Property) (*ir.Value, bool) {
		return property.Default, takesDefault[i] && property.Default != nil
	}, func(a, b *ir.Value) bool { return sameValue(*a, *b) })
	f.merged.Examples = lastWritten(f, "examples", func(i int, property *ir.Property) ([]ir.Example, bool) {
		return property.Examples, takesExamples[i] && len(property.Examples) > 0
	}, sameExamples)
}

// refuse notes at decls[i] that the field does not adopt the values it gives,
// what, its default, its examples or both, which the merged type is not shown
// to admit: both in one note where one place writes them, and each in its own
// at its place where a settled member took them from two (placeOf).
func (f *folding) refuse(i int, what []string) {
	if len(what) > 1 && placeOf(f, i, what[0]) != placeOf(f, i, what[1]) {
		for _, field := range what {
			noteRefusal(f, i, []string{field})
		}
		return
	}
	noteRefusal(f, i, what)
}

// noteRefusal notes at decls[i] that the field does not adopt what it gives,
// values one place writes, there and naming it.
func noteRefusal(f *folding, i int, what []string) {
	field := what[0]
	f.notes[i] = append(f.notes[i], note{sev: ir.SeverityInfo, code: diag.DegradedConstruct, at: placeOf(f, i, field), message: fmt.Sprintf(
		"the merge cannot show that the type the declarations of field %q merge to admits the %s the "+
			"declaration at %s gives; not adopted, and that declaration %s",
		f.merged.WireName, strings.Join(what, " and "), atOf(f, i, i, field), f.decls[i].keptAs())})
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

// adopts reports whether the field adopts value, which decls[i] wrote. A null,
// which no bound binds, needs the run's value admission reader to say the
// field's type admits it. Any other value needs every bound another declaration
// brought and every entry another kept verbatim to admit it, no bound decls[i]'s
// property states to refuse it, and the reader to say the field's type admits
// it, or, where that is decls[i]'s own type but for bounds (ownType), judging it
// at decls[i]'s position, not to say no. A composed field is no declaration's
// own type.
func (f *folding) adopts(i int, value ir.Value) bool {
	reader := valueAdmission(f.g.registry())
	if value.Kind == ir.ValueNull {
		return reader.Admits(f.merged.Type, value) == ir.AdmitsYes
	}
	own := &f.decls[i].property
	judge := f.g.judgeAt(f.typeAt, f.decls[i].sites())
	beyond := boundsBeyond(allBounds(judge, &f.merged), allBounds(judge, own))
	if ir.ConstraintsAdmit(beyond, value) != ir.AdmitsYes || !othersEntriesAdmit(f, i, value) {
		return false
	}
	if len(f.conjuncts) == 0 && f.ownType(judge, i) {
		return reader.AdmitsAtPosition(f.merged.Type, own.Constraints, value) != ir.AdmitsNo
	}
	return reader.Admits(f.merged.Type, value) == ir.AdmitsYes && ir.ConstraintsAdmit(own.Constraints, value) != ir.AdmitsNo
}

// othersEntriesAdmit reports whether each keyword a declaration of the cone
// but decls[i] keeps verbatim with no IR home on its carrier, and decls[i]
// does not keep alike, admits value as OpenAPI, the source format, reads it
// (carriedEntriesAdmit): a text bound kept beside a type that does not take it
// binds the field's value as one typed would.
func othersEntriesAdmit(f *folding, i int, value ir.Value) bool {
	own := f.decls[i].property.Unmodeled
	for j, declaration := range f.decls {
		if j == i || !f.cone[j] {
			continue
		}
		brought := maps.Clone(declaration.property.Unmodeled)
		maps.DeleteFunc(brought, func(key string, entry ir.UnmodeledEntry) bool {
			mine, held := own[key]
			return held && bytes.Equal(mine.Value, entry.Value)
		})
		if !carriedEntriesAdmit(brought, value) {
			return false
		}
	}
	return true
}

// carriedEntriesAdmit reports whether each keyword a field keeps verbatim with
// no IR home, a text bound its type does not take among them, admits value as
// OpenAPI, the source format, reads it (sourceFormatAdmissions).
func carriedEntriesAdmit(unmodeled ir.Unmodeled, value ir.Value) bool {
	for key, entry := range unmodeled {
		if entry.Reason == ir.ReasonNoIRHome && (sourceFormatAdmissions{}).AdmitsUnderUnmodeledEntry(key, entry, value) != ir.AdmitsYes {
			return false
		}
	}
	return true
}

// ownType reports whether decls[i]'s type is the field's but for bounds: the
// same as the winner's or alike it, where the field keeps the winner's node,
// and alike the node the merge built for the field otherwise, which can hold
// members or values the winner's does not (builder).
func (f *folding) ownType(judge typeJudge, i int) bool {
	winner, own := f.decls[f.winner].property.Type, f.decls[i].property.Type
	if f.merged.Type.Target == winner.Target {
		return f.rel[f.winner][i] == relSame || sameTypeIgnoringBounds(judge, winner, own)
	}
	return sameTypeIgnoringBounds(judge, f.merged.Type, own)
}

// foldUse settles who sends the field and sees it: required and secret where
// any declaration says so, and visible only in the lifecycles every declaration
// admits (mergeVisibility). A promoted redaction brings its marker (secretBy)
// in either order, and a declared one brings none, whatever else that
// declaration's marker covers. Declarations that empty a set none empties on
// its own are reported once (reportDisjointVisibility); one that does is its
// own reader's to report, as one schema writing both flags or a part whose
// fold emptied it. Nothing is discarded, so nothing is kept.
func (f *folding) foldUse() {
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
func reportDisjointVisibility(f *folding) {
	var restricting []int
	for i, declaration := range f.decls {
		if len(declaration.property.Visibility.Only) > 0 {
			restricting = append(restricting, i)
		}
	}
	slices.SortStableFunc(restricting, func(a, b int) int { return compareSourceOrder(f.place(a), f.place(b)) })
	first := restricting[0]
	named := make([]string, len(restricting))
	for k, i := range restricting {
		named[k] = "the declaration at " + f.at(i, first)
	}
	named = slices.Compact(named)
	listed := named[len(named)-1]
	if len(named) > 1 {
		listed = strings.Join(named[:len(named)-1], ", ") + " and " + listed
	}
	f.note(first, ir.SeverityWarning, diag.DisjointVisibility,
		"allOf entries restrict field %q to disjoint lifecycles, %s; the merged field is visible in none",
		f.merged.WireName, listed)
}

// foldDocs settles the field's title, description and external links, each the
// last declaration's to give one (lastWritten), from every declaration: docs
// describe the field, not a shape, so a dropped declaration's count too.
func (f *folding) foldDocs() {
	same := func(a, b string) bool { return a == b }
	f.merged.Docs.Summary = lastWritten(f, "title", func(_ int, property *ir.Property) (string, bool) {
		return property.Docs.Summary, property.Docs.Summary != ""
	}, same)
	f.merged.Docs.Description = lastWritten(f, "description", func(_ int, property *ir.Property) (string, bool) {
		return property.Docs.Description, property.Docs.Description != ""
	}, same)
	f.merged.Docs.ExternalDocs = lastWritten(f, "external docs", func(_ int, property *ir.Property) ([]ir.Link, bool) {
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
func (f *folding) foldAnnotations() {
	f.merged.Deprecation = lastWritten(f, "deprecation", func(_ int, property *ir.Property) (*ir.Deprecation, bool) {
		return property.Deprecation, property.Deprecation != nil
	}, sameDeprecation)
	for _, declaration := range slices.Backward(f.decls) {
		if declaration.property.Deprecation != nil {
			f.merged.Provenance.Inferred = ir.JoinInferred(f.merged.Provenance.Inferred, declaration.property.Provenance.Inferred)
			break
		}
	}
	// XMLHints.Wrapped is a pointer, which == would compare by address.
	f.merged.XML = lastWritten(f, "xml", func(_ int, property *ir.Property) (*ir.XMLHints, bool) {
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
func lastWritten[T any](foldingValue *folding, detail string, of func(i int, property *ir.Property) (T, bool), same func(a, b T) bool) T {
	var kept T
	at := -1
	givesKept := func(j int) bool {
		w, givesToo := of(j, &foldingValue.decls[j].property)
		return givesToo && same(kept, w)
	}
	for i := len(foldingValue.decls) - 1; i >= 0; i-- {
		v, gives := of(i, &foldingValue.decls[i].property)
		switch {
		case !gives:
		case at < 0:
			kept, at = v, i
		case !same(kept, v):
			foldingValue.lost[i] = true
			keptBy := keptDeclaration(foldingValue, at, givesKept, detail)
			notePair(foldingValue, i, keptBy, ir.SeverityInfo, diag.DegradedConstruct, fmt.Sprintf(
				"declarations of field %q give its %s differently; kept the one the declaration at %s gives over the one "+
					"at %s, which %s",
				foldingValue.merged.WireName, detail, atOf(foldingValue, keptBy, i, detail), atOf(foldingValue, i, i, detail),
				foldingValue.decls[i].keptAs()), detail)
		}
	}
	if at >= 0 {
		singleSource(foldingValue, detail, at, givesKept)
	}
	return kept
}

// singleSource records, where the fold records value sites (Merger.valueSites),
// that field's value is the one decls[kept] and those agrees names give, and
// so is written where the first written of them writes it.
func singleSource(f *folding, field string, kept int, agrees func(j int) bool) {
	if f.g.valueSites != nil {
		f.g.valueSites[field] = placeOf(f, keptDeclaration(f, kept, agrees, field), field)
	}
}

// note records a diagnostic about decls[i] alone, reported when the fold
// finishes where that declaration is written (place).
func (f *folding) note(i int, sev ir.Severity, code, format string, args ...any) {
	f.notes[i] = append(f.notes[i], note{sev: sev, code: code, message: fmt.Sprintf(format, args...), at: f.place(i)})
}

// foldUnmodeled unions every declaration's Unmodeled into the field's. The keys
// are namespaced, so each entry lands; a key two declarations give is the last
// one's, and an earlier one keeping another construct under it is reported and
// kept, as lastWritten keeps a detail. Of two keeping one construct, the one
// written first in the documents' order (writtenBefore) is kept, so no order
// of the declarations decides where the field says it was written. Keys are
// read in order, so the reports are. A structure the field's type narrows
// gives the $ref it keeps verbatim with the rest (keptReferences).
func (f *folding) foldUnmodeled() {
	var merged ir.Unmodeled
	from := map[string]int{}
	for i := len(f.decls) - 1; i >= 0; i-- {
		declaration := f.decls[i]
		given := declaration.property.Unmodeled
		if f.cone[i] && declaration.property.Type.Target != f.merged.Type.Target {
			given = narrowedUnmodeled(f.g.registry(), declaration.property.Type.Target, given)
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
				f.lost[i] = true
				keptBy := keptDeclaration(f, at, keepsEntry(f, merged, key), key)
				notePair(f, i, keptBy, ir.SeverityInfo, diag.DegradedConstruct, fmt.Sprintf(
					"declarations of field %q give its %s differently; kept the one the declaration at %s gives over the "+
						"one at %s, which %s",
					f.merged.WireName, key, atOf(f, keptBy, i, key), atOf(f, i, i, key), f.decls[i].keptAs()), key)
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(from)) {
		singleSource(f, key, from[key], keepsEntry(f, merged, key))
	}
	f.merged.Unmodeled = merged
}

// narrowedUnmodeled returns given, what a declaration whose type is target
// keeps, with the references a structure target stands for keeps verbatim
// (keptReferences): the field's type narrows the structure, which no node
// then holds.
func narrowedUnmodeled(reg registry, target ir.TypeID, given ir.Unmodeled) ir.Unmodeled {
	td, ok := reg.resolve(target)
	if !ok {
		return given
	}
	end := reg.unaliased(td)
	references := keptReferences(end.Common().Unmodeled)
	if !isStructural(end) || len(references) == 0 {
		return given
	}
	out := maps.Clone(references)
	maps.Copy(out, given)
	return out
}

// keepsEntry is which declarations give key the entry merged keeps under it.
func keepsEntry(f *folding, merged ir.Unmodeled, key string) func(j int) bool {
	return func(j int) bool {
		other, holds := f.decls[j].property.Unmodeled[key]
		return holds && sameEntry(f.g.Walk, merged[key], other)
	}
}

// sameEntry reports whether a and b, the entry two declarations give one key,
// are one: written alike, and, where they write a reference, admitting alike
// where each is written (FieldDeclarationContext.Alike), as the same text may
// name another schema under another base.
func sameEntry(walk FieldDeclarationContext, a, b ir.UnmodeledEntry) bool {
	return bytes.Equal(a.Value, b.Value) && (!annotation.WritesReference(a.Value) || walk.Alike(a.Provenance, b.Provenance))
}

// finish returns the field and, declaration by declaration, what the fold
// noted there (note.at), keeping each declaration the model declares that it
// lost something of verbatim (keepLost).
func (f *folding) finish() (ir.Property, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	for i := range f.decls {
		diags = appendNoteDiagnostics(diags, f.notes[i]...)
		diags = append(diags, f.keepLost(i)...)
	}
	return f.merged, diags
}

// keepLost keeps decls[i] verbatim beside the field where the fold lost
// something of it and the model declares it (keepLosingDeclaration), and
// returns what keeping it reports.
func (f *folding) keepLost(i int) []ir.Diagnostic {
	declaration := f.decls[i]
	if !f.lost[i] || declaration.via != nil {
		return nil
	}
	return f.g.keepLosingDeclaration(&f.merged, declaration.property.Provenance, declaration.source)
}

// appendNoteDiagnostics appends to diags what notes say, each where it sits
// (note.at), naming where the declaration it kept is written where it is about
// a pair (ir.RelatedKept).
func appendNoteDiagnostics(diags []ir.Diagnostic, notes ...note) []ir.Diagnostic {
	for _, note := range notes {
		diagnostic := diag.Newf(note.sev, note.code, note.at, "%s", note.message)
		if note.kept != nil {
			diagnostic.Related = []ir.Related{{Role: ir.RelatedKept, Provenance: *note.kept}}
		}
		diags = append(diags, diagnostic)
	}
	return diags
}

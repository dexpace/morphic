// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"reflect"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// relation is the verdict of comparing the types of one field declared twice
// under allOf (docs/compilers/openapi.md#allof-redeclared-property).
type relation int

const (
	// relUnrelated is a pair nothing relates, such as two composites of one
	// kind neither says it is, a union or an opaque scalar against a kind or a
	// structure, an alias of the top type saying something of its values, a
	// degraded node, nesting past maxJudgeDepth, or a type the registry does
	// not hold. The fold composes two models, or a model and a map or a union
	// (composition), and otherwise drops the second and says it does not
	// compare.
	relUnrelated relation = iota
	// relDisjoint is a pair no value satisfies together, but a null both sides
	// admit.
	relDisjoint
	// relOverlap is a pair that shares values and that the judgment does not
	// narrow to one.
	relOverlap
	// relSame is a pair that is one type.
	relSame
	// firstTypeIsNarrower says the first type is within the second.
	firstTypeIsNarrower
	// secondTypeIsNarrower says the second type is within the first.
	secondTypeIsNarrower
	// relMeet is a pair of nodes each saying what the other lacks, in their
	// bounds, members or what else they say (verdict): a value of both is one of
	// a node holding both, so each folds into the field (builder).
	relMeet
	// relUndecided is a pair the judgment cannot show to share a value or to
	// share none: a source read it does not follow, a value the value admission
	// reader cannot judge, or two nodes keeping references not shown alike. The
	// fold lowers it as an overlap and says only that it cannot tell.
	relUndecided
)

// flipped is the relation seen from the other side.
func (r relation) flipped() relation {
	if r == firstTypeIsNarrower {
		return secondTypeIsNarrower
	}
	if r == secondTypeIsNarrower {
		return firstTypeIsNarrower
	}
	return r
}

// maxJudgeDepth bounds the nesting of containers the judgment compares, so a
// deep or cyclic registry cannot recurse without end. A value is judged and
// spelled by ir, to ir's own bound.
const maxJudgeDepth = 8

// typeJudge compares two types of one field, and judges whether a value is one
// of a type's. It is a type of its own, not methods on Merger, so that the
// conflict lattice's size stays the lattice's.
type typeJudge struct {
	registry
	// modelPairs is what remains of the model pairs a judgment compares
	// (maxModelPairs), shared by its every depth; relate starts it, and nil
	// compares none.
	modelPairs *budget.Budget
	// variants is what remains of the union variants a judgment reads
	// (maxVariantReads), started and shared as modelPairs is.
	variants *budget.Budget
	// sites is where the declarations a and b were written.
	sites declarationSites
}

// registry reads what the registry says of one type, whichever declarations a
// judgment compares: what an alias stands for, the kind its values are read as,
// what it composes, and which values it admits.
type registry struct {
	// resolve looks a type up in the registry: Merger.resolve, which a test
	// counts the reads of.
	resolve func(ir.TypeID) (ir.TypeDef, bool)
	// readings are the run's readings of its alias chains, which every alias
	// walk reads through (Merger.AliasChainReadings).
	readings *AliasChainReadings
	// staged holds what the steps of a cycle's fold have staged, which no
	// reading of the run holds (stagedMints), nil for any other fold.
	staged *stagedMints
	// admission is the fold's value admission reader
	// (Merger.ValueAdmissionReader), nil where a cycle's fold staged nodes.
	admission *ir.ValueAdmissionReader
}

// valueAdmission returns the value admission reader r judges values through:
// the fold's, or, for a registry naming none, one of its own over resolve, as
// a step of a cycle's fold reads the nodes it staged, which no reader held for
// the run reads.
func valueAdmission(r registry) *ir.ValueAdmissionReader {
	if r.admission != nil {
		return r.admission
	}
	return NewFoldValueAdmissionReader(r.resolve, ir.NewAliasChainIndex(r.resolve))
}

// chains returns the readings r reads alias chains through: the run's, or,
// for a registry naming none, readings of its own over resolve, which read
// each chain afresh.
func (r registry) chains() *AliasChainReadings {
	return r.chainsFrom()
}

// chainsFrom returns the readings r reads the chains from starts through: the
// run's for registered starts, whose chains pass through no staged type
// (stagedMints.Mint), and readings of their own over resolve, which reads a
// staged type, where a start is one a step staged, or a registry names none.
func (r registry) chainsFrom(starts ...ir.TypeID) *AliasChainReadings {
	if r.readings != nil && !slices.ContainsFunc(starts, r.staged.holds) {
		return r.readings
	}
	return NewAliasChainReadings(r.resolve, ir.NewAliasChainIndex(r.resolve), nil)
}

// declarationSites is where the two declarations a judgment compares were
// written, which decides whether two nodes alike are copies of one declaration,
// and the walk that reads what the source writes at a node's site.
type declarationSites struct {
	// written is where declarations a and b were written: one place, or, for a
	// member a part settled, each place a node of its type may be written at
	// (declaration.sites). A node is a hoisted copy only where it was written
	// at or under one of them, in the same document; one a $ref reached
	// elsewhere was declared apart.
	written [2][]ir.Provenance
	// walk is Merger.Walk, whose Alike says two nodes held alike keeping a
	// reference are one type only where they admit alike, and whose Admits
	// says whether a node's source admits a kind of instance.
	walk FieldDeclarationContext
}

// relateFrom compares a with b, two types at depth: a field's own at 0, a
// container's members a level down, with budgets of its own. The winner never
// depends on which is which: swapping the arguments, and written's two pointers
// with them, flips a narrowing and leaves any other verdict as it was. The arms,
// in order: the same target; a degraded Any node, unrelated to every type; the
// top type, or an alias read as it (topAt), losing to anything but another;
// then arms, a union's variants (unionArms) and classify, each where those
// before find nothing.
func (j typeJudge) relateFrom(a, b ir.TypeRef, depth int) relation {
	j.modelPairs = modelPairs()
	variants := budget.New(budget.AtMost(maxVariantReads))
	j.variants = &variants
	return j.relateAt(a, b, depth)
}

// relateAt is relateFrom within one judgment's budget.
func (j typeJudge) relateAt(a, b ir.TypeRef, depth int) relation {
	if a.Target == b.Target {
		return relSame
	}
	if depth > maxJudgeDepth {
		return relUnrelated
	}
	at, aok := j.resolve(a.Target)
	bt, bok := j.resolve(b.Target)
	if !aok || !bok {
		return relUnrelated
	}
	if isDegraded(at) || isDegraded(bt) {
		return relUnrelated
	}
	aTop, bTop := j.topAt(at, depth), j.topAt(bt, depth)
	switch {
	case aTop && bTop:
		// Neither loses for being the top type; what else each says decides.
	case aTop:
		return secondTypeIsNarrower
	case bTop:
		return firstTypeIsNarrower
	}
	if rel, decided := nullAlone(j, a, at, b, bt); decided {
		return rel
	}
	rel := j.arms(a, at, b, bt, depth)
	if rel == relUnrelated {
		rel = unionArms(j, a, at, b, bt, depth)
	}
	if rel == relUnrelated {
		rel = j.classify(a, at, b, bt, depth)
	}
	return nullMeet(j, a, at, b, bt, rel)
}

// nullAlone relates a type admitting null alone, a nullable reference to a
// closed enum of no member (admitsNullAlone), to another: within it where the
// value admission reader says the other admits null, disjoint where it says it
// does not, and unrelated where it cannot tell (GitHub #1857). It decides
// nothing where neither or both admit null alone.
func nullAlone(j typeJudge, a ir.TypeRef, at ir.TypeDef, b ir.TypeRef, bt ir.TypeDef) (relation, bool) {
	aAlone, bAlone := admitsNullAlone(j, a, at), admitsNullAlone(j, b, bt)
	if aAlone == bAlone {
		return relUnrelated, false
	}
	other, flip := b, false
	if bAlone {
		other, flip = a, true
	}
	rel := relUnrelated
	switch valueAdmission(j.registry).Admits(other, ir.Value{Kind: ir.ValueNull}) {
	case ir.AdmitsYes:
		rel = firstTypeIsNarrower
	case ir.AdmitsNo:
		rel = relDisjoint
	case ir.AdmitsUnknown:
	}
	if flip {
		return rel.flipped(), true
	}
	return rel, true
}

// admitsNullAlone reports whether ref, naming td, admits null and nothing
// else: it admits null, and td stands for a closed enum of no member.
func admitsNullAlone(j typeJudge, ref ir.TypeRef, td ir.TypeDef) bool {
	enum, ok := j.unaliased(td).(*ir.Enum)
	return ref.Nullable && ok && enum.Closed && len(enum.Members) == 0
}

// nullMeet returns rel, but where two value sets sharing no member both admit
// null through their references: they share null, so they meet at null alone,
// in a closed enum of no member behind a nullable reference (GitHub #1894).
func nullMeet(j typeJudge, a ir.TypeRef, at ir.TypeDef, b ir.TypeRef, bt ir.TypeDef, rel relation) relation {
	if rel != relDisjoint || !a.Nullable || !b.Nullable {
		return rel
	}
	_, _, both := bothEnums(j.unaliased(at), j.unaliased(bt))
	if !both {
		return rel
	}
	return relMeet
}

// arms relates two resolved types, neither the top type nor degraded, that it
// can narrow: two bare primitives (typeformat.Relate); a Scalar, Enum or
// Literal against a bare primitive; an alias against the type it stands for, by
// what it adds (standsFor); then each as the node it stands for (view): two
// identical such nodes; two literals of different values, disjoint; two enums
// (enums); two models alike (models); two nodes holding bounds (boundedNodes),
// two alike in every member and detail taking the copy rule (sameNodes); and a
// structure against one it says it is (structures). Any other pair is unrelated
// here.
func (j typeJudge) arms(a ir.TypeRef, at ir.TypeDef, b ir.TypeRef, bt ir.TypeDef, depth int) relation {
	ap, aBare := at.(*ir.Primitive)
	bp, bBare := bt.(*ir.Primitive)
	aFor, bFor := j.standsFor(at, b.Target, a.Nullable), j.standsFor(bt, a.Target, b.Nullable).flipped()
	switch {
	case aBare && bBare:
		return fromTypeformat(typeformat.Relate(ap.PrimitiveKind, bp.PrimitiveKind))
	case bBare:
		return j.nodeAgainstBare(a, at, j.sites.written[0], depth, b, bp.PrimitiveKind)
	case aBare:
		return j.nodeAgainstBare(b, bt, j.sites.written[1], depth, a, ap.PrimitiveKind).flipped()
	case aFor != relUnrelated && bFor == relUnrelated:
		return aFor
	case bFor != relUnrelated && aFor == relUnrelated:
		return bFor
	}
	stop := j.sharedLink(at, bt)
	at, bt = j.view(at, stop), j.view(bt, stop)
	switch {
	case sameNode(at, bt):
		return j.sites.copies(a, at, b, bt)
	case differentLiterals(at, bt):
		return relDisjoint
	}
	if ae, be, ok := bothEnums(at, bt); ok {
		if rel := j.enums(ae, be); rel != relUnrelated {
			return rel
		}
	}
	if am, bm, ok := bothModels(at, bt); ok {
		if rel := j.models(a, am, b, bm, depth); rel != relUnrelated {
			return rel
		}
	}
	rel := j.boundedNodes(at, bt, depth)
	if rel == relSame {
		// Two distinct nodes alike in member and detail: copies, by the rule
		// sameNodes states for the others.
		return j.sites.alikeInValues(a, at, b, bt)
	}
	if rel == relUnrelated {
		return unrelatedNodes(j, a, at, b, bt)
	}
	return rel
}

// unrelatedNodes relates two nodes j found no relation between in their
// bounds: by what one says of the other (structures), and where that says
// nothing either, as copies, by the rule sameNodes states, where the walk
// shows the types a and b name admit exactly the same values, an alias adding
// nothing read as its chain's end (FieldDeclarationContext.AdmitsAlike), as
// an alias of a model and an inline copy of that model do.
func unrelatedNodes(j typeJudge, a ir.TypeRef, at ir.TypeDef, b ir.TypeRef, bt ir.TypeDef) relation {
	rel := j.structures(a, at, b, bt)
	if rel == relUnrelated && at.Kind() == bt.Kind() && j.sites.walk.AdmitsAlike(a.Target, b.Target) {
		return j.sites.copies(a, at, b, bt)
	}
	return rel
}

// structures relates two types by what one says of the other, read off the
// nodes the walk built. Each is within the other in a cycle, or where both say
// nothing but object, and those take the copy rule (sameNodes).
func (j typeJudge) structures(a ir.TypeRef, at ir.TypeDef, b ir.TypeRef, bt ir.TypeDef) relation {
	aWithin, bWithin := j.within(a, at, b, bt), j.within(b, bt, a, at)
	switch {
	case aWithin && bWithin:
		return j.sites.copies(a, at, b, bt)
	case aWithin:
		return firstTypeIsNarrower
	case bWithin:
		return secondTypeIsNarrower
	default:
		return relUnrelated
	}
}

// within reports whether every value of a is a value of b, a structure: a is
// composed of b (composes), or b says nothing but object and a describes one. An
// alias of such a model does not count, since it may say more than the model.
func (j typeJudge) within(a ir.TypeRef, at ir.TypeDef, b ir.TypeRef, bt ir.TypeDef) bool {
	if !isStructural(j.unaliased(bt)) {
		return false
	}
	return j.composes(a.Target, b.Target) || (saysOnlyObject(bt) && instanceKind(j.unaliased(at)) == ir.KindModel)
}

// composes reports whether id is composed of target: a chain of alias scalars,
// Base and Mixins leads from one to the other, and every value of the first is
// a value of what it composes. A folded field names no such link, so the answer
// follows no fold. The walk answers it (FieldDeclarationContext.IsComposedOf),
// from an index a run builds once a round, so no depth decides it.
func (j typeJudge) composes(id, target ir.TypeID) bool {
	return j.sites.walk.IsComposedOf(id, target)
}

// bothModels returns a and b as models, and false where either is not one.
func bothModels(a, b ir.TypeDef) (*ir.Model, *ir.Model, bool) {
	am, aok := a.(*ir.Model)
	bm, bok := b.(*ir.Model)
	return am, bm, aok && bok
}

// saysOnlyObject reports whether td is a model saying nothing but that its
// values are objects, as a bare `type: object` lowers, however it is named
// (siteless). A type that composes another still reaches it, but one narrowing
// this model does not, so a title or an example here would be lost with it. It
// compares the whole model, so a field added to it counts.
func saysOnlyObject(td ir.TypeDef) bool {
	model, ok := td.(*ir.Model)
	if !ok {
		return false
	}
	bare := *model
	bare.TypeCommon = siteless(model.TypeCommon)
	return reflect.DeepEqual(bare, ir.Model{})
}

// classify judges a pair arms cannot narrow by what each type holds, an alias
// as the type it stands for. Two ending in kinds go through relateKinds: disjoint
// kinds, or an enum none of whose members the other kind admits, are disjoint,
// and any other pair overlaps. A literal against a type ending in a kind is
// judged by againstKind, and against a literal of its value overlaps. A value
// type against a structure, or two structures of different instance types
// (saysItsValues), are judged by what each structure's source states
// (againstOtherInstance). Anything else is unrelated: nothing says what they
// share.
func (j typeJudge) classify(a ir.TypeRef, at ir.TypeDef, b ir.TypeRef, bt ir.TypeDef, depth int) relation {
	ak, aok := j.kindOf(a)
	bk, bok := j.kindOf(b)
	au, bu := j.unaliased(at), j.unaliased(bt)
	aSites, bSites := j.sites.written[0], j.sites.written[1]
	switch {
	case aok && bok && (ak.primitive == ir.PrimitiveAny) != (bk.primitive == ir.PrimitiveAny):
		return topAliasAgainstKindNode(j, at, ak, aSites, bt, bk, bSites, depth)
	case aok && ak.primitive == ir.PrimitiveAny, bok && bk.primitive == ir.PrimitiveAny:
		return relUnrelated
	case aok && bok:
		if relateKinds(ak, bk) == relDisjoint || enumMisses(au, bk, b.Nullable) || enumMisses(bu, ak, a.Nullable) {
			return relDisjoint
		}
		return relOverlap
	case aok && isStructural(bu):
		return j.againstOtherInstance(bt, bSites, depth, primitiveInstance(ak.primitive), coversItsInstanceKind(at)).flipped()
	case bok && isStructural(au):
		return j.againstOtherInstance(at, aSites, depth, primitiveInstance(bk.primitive), coversItsInstanceKind(bt))
	case aok:
		return j.againstKind(j.view(bt, ""), a, j.view(at, ""), ak).flipped()
	case bok:
		return j.againstKind(j.view(at, ""), b, j.view(bt, ""), bk)
	case isLiteral(au) && isLiteral(bu):
		return relOverlap
	case saysItsValues(au) && saysItsValues(bu) && instanceKind(au) != instanceKind(bu):
		return acrossInstances(j.againstOtherInstance(at, aSites, depth, nodeInstance(bu), false),
			j.againstOtherInstance(bt, bSites, depth, nodeInstance(au), false))
	default:
		return relUnrelated
	}
}

// againstOtherInstance is the verdict on td, a structure through any aliases,
// against a type whose values are of the kind other, every one of them where
// otherWhole, from td's side, by what td's source and each alias's admit of
// that kind (instanceRelation): `properties` alone constrains objects and
// admits every string, so a string is narrower. A literal of another kind is
// disjoint from the other type.
func (j typeJudge) againstOtherInstance(td ir.TypeDef, sites []ir.Provenance, depth int, other JSONInstanceKind, otherWhole bool) relation {
	// A $ref carries the docs, deprecation and redaction of what it reaches
	// down to the property, so a field's own type the declaration written at
	// sites reached through one may hold them; one written there keeps them on
	// itself alone (docs/ir/annotations.md#what-a-reference-carries-down).
	carried := depth == 0 && !hoistedAt(td, sites)
	scalar, alias := td.(*ir.Scalar)
	if !alias || scalar.Base == nil {
		if !isStructural(td) {
			return relDisjoint
		}
		own, exact := sourceAdmission(j.sites.walk, td.Common().Provenance, other)
		return instanceRelation(own, exact, instanceAdmission{admits: true}, structureAddsNothingBeyondBase(td, carried), otherWhole)
	}
	below, read := chainsAsking(j.registry, j.sites.walk, scalar.Base.Target).admissionThrough(scalar.Base.Target, other)
	if !read {
		return relUndecided
	}
	own, exact := sourceAdmission(j.sites.walk, scalar.Provenance, other)
	return instanceRelation(own, exact, below, below.saysNothing && aliasAddsNothingBeyondBase(scalar, carried), otherWhole)
}

// instanceRelation is the other type's verdict against a source admitting own
// of the other's kind, by a read exact or not, below a chain admitting below of
// it, and saying nothing more where saysNothing: disjoint where either admits
// no instance of the kind; narrower, or overlapping where the source says
// more, where both admit every one; overlapping where they admit some and the
// other type holds every instance (otherWhole); and undecided where nothing
// shows a shared value or none.
func instanceRelation(own KindAdmission, exact bool, below instanceAdmission, saysNothing, otherWhole bool) relation {
	switch {
	case own == AdmitsNoneOfKind || below.none:
		return relDisjoint
	case !exact || !below.admits:
		return relUndecided
	case own == AdmitsEveryOfKind:
		return narrowerUnlessSaid(saysNothing)
	case otherWhole:
		return relOverlap
	default:
		return relUndecided
	}
}

// coversItsInstanceKind reports whether td is a bare primitive whose values are
// every instance of the JSON kind they are (wholeInstanceKind).
func coversItsInstanceKind(td ir.TypeDef) bool {
	primitive, ok := td.(*ir.Primitive)
	return ok && wholeInstanceKind(primitive.PrimitiveKind)
}

// wholeInstanceKind reports whether a value of kind may be any instance of the
// JSON kind it is (primitiveInstance): a string, an integer, a number or a
// boolean, which no format narrows.
func wholeInstanceKind(kind ir.PrimitiveKind) bool {
	return kind == ir.PrimitiveString || kind == ir.PrimitiveInteger || kind == ir.PrimitiveNumber || kind == ir.PrimitiveBool
}

// narrowerUnlessSaid is the other type's verdict against a structure admitting
// every instance of its kind: narrower where the structure says nothing else,
// and overlapping where it says more, which a type replacing it would lose.
func narrowerUnlessSaid(saysNothing bool) relation {
	if !saysNothing {
		return relOverlap
	}
	return secondTypeIsNarrower
}

// chainsAsking returns the readings registryValue reads the chain from start
// through (registry.chainsFrom), readings of its own asking walk.
func chainsAsking(registryValue registry, walk FieldDeclarationContext, start ir.TypeID) *AliasChainReadings {
	if registryValue.readings != nil && !registryValue.staged.holds(start) {
		return registryValue.readings
	}
	return NewAliasChainReadings(registryValue.resolve, ir.NewAliasChainIndex(registryValue.resolve), walk)
}

// sourceAdmission is what the source written at at admits of the instances of
// kind, by a read of walk's (FieldDeclarationContext.Admits), and whether that
// read follows all the source writes: one that does not decides nothing, read
// as admitting some.
func sourceAdmission(walk FieldDeclarationContext, at ir.Provenance, kind JSONInstanceKind) (admission KindAdmission, exact bool) {
	admission, exact = walk.Admits(at, kind)
	if !exact {
		return AdmitsSomeOfKind, false
	}
	return admission, true
}

// primitiveInstance returns the kind of JSON instance a value of primitiveKind
// is: a boolean, an integer, a number, or a string, which every other primitive
// is written as.
func primitiveInstance(primitiveKind ir.PrimitiveKind) JSONInstanceKind {
	switch {
	case primitiveKind == ir.PrimitiveBool:
		return InstanceBoolean
	case primitiveKind == ir.PrimitiveInteger || primitiveKind.StrictlyWithin(ir.PrimitiveInteger):
		return InstanceInteger
	case primitiveKind == ir.PrimitiveNumber || primitiveKind.StrictlyWithin(ir.PrimitiveNumber):
		return InstanceNumber
	default:
		return InstanceString
	}
}

// nodeInstance returns the kind of JSON instance td's values are, td being a
// literal or a structure (saysItsValues): an object for a model or a map, an
// array for a list or a tuple, and a literal's value's own.
func nodeInstance(td ir.TypeDef) JSONInstanceKind {
	kind := instanceKind(td)
	lit, isLit := td.(*ir.Literal)
	switch {
	case kind == ir.KindModel:
		return InstanceObject
	case kind == ir.KindList:
		return InstanceArray
	case !isLit:
		return 0
	case lit.Value.Kind == ir.ValueBool:
		return InstanceBoolean
	case lit.Value.Kind == ir.ValueNull:
		return InstanceNull
	case lit.Value.Kind == ir.ValueNumber && strings.ContainsAny(string(lit.Value.Number), ".eE"):
		return InstanceNumber
	case lit.Value.Kind == ir.ValueNumber:
		return InstanceInteger
	default:
		return InstanceString
	}
}

// structureAddsNothingBeyondBase reports whether td holds nothing in its
// TypeCommon but where it was declared, and, where carried, what a reference
// carries down to its use, as aliasAddsNothingBeyondBase reads an alias. What
// else a structure holds constrains only values of its own instance type. A
// $ref it keeps verbatim, naming no schema, admits every kind and cuts
// nothing, so it says nothing here; the field narrowing the structure carries
// it (keptReferences).
func structureAddsNothingBeyondBase(td ir.TypeDef, carried bool) bool {
	typeCommon := siteless(*td.Common())
	typeCommon.Unmodeled = withoutKeptReferences(typeCommon.Unmodeled)
	if carried {
		typeCommon.Docs, typeCommon.Deprecation, typeCommon.Sensitive = ir.Docs{}, nil, false
	}
	return reflect.DeepEqual(typeCommon, ir.TypeCommon{})
}

// keptReferences returns the entries of unmodeled keeping a $ref verbatim, one
// naming no schema, which lowers as the schema written without it does:
// `openapi:$ref`, or `openapi:$ref/<i>` where several are kept.
func keptReferences(unmodeled ir.Unmodeled) ir.Unmodeled {
	var out ir.Unmodeled
	for key, entry := range unmodeled {
		if key == keptReferenceKey || strings.HasPrefix(key, keptReferenceKey+"/") {
			if out == nil {
				out = ir.Unmodeled{}
			}
			out[key] = entry
		}
	}
	return out
}

// withoutKeptReferences returns unmodeled less its kept references
// (keptReferences), nil where nothing else is left.
func withoutKeptReferences(unmodeled ir.Unmodeled) ir.Unmodeled {
	kept := keptReferences(unmodeled)
	if len(kept) == 0 {
		return unmodeled
	}
	var out ir.Unmodeled
	for key, entry := range unmodeled {
		if _, reference := kept[key]; !reference {
			if out == nil {
				out = ir.Unmodeled{}
			}
			out[key] = entry
		}
	}
	return out
}

// keptReferenceKey is the key a $ref naming no schema is kept under.
const keptReferenceKey = "openapi:$ref"

// acrossInstances joins the verdicts againstOtherInstance gives two structures
// of different instance types, a's against b and b's against a, each from its
// own side. Where both admit every value of the other's type they share every
// value of a third, so they overlap; where neither verdict shows a shared value
// or none, nothing does.
func acrossInstances(a, b relation) relation {
	switch {
	case a == relDisjoint && b == relDisjoint:
		return relDisjoint
	case a == relUndecided && b == relUndecided:
		return relUndecided
	case a == relDisjoint:
		return b.flipped()
	case b == relDisjoint:
		return a
	default:
		return relOverlap
	}
}

// saysItsValues reports whether td is a literal or a structure, which classify
// can compare by kind. Nothing else that reaches it can be: a union or an
// external may hold a value of any kind, and an opaque scalar says nothing.
func saysItsValues(td ir.TypeDef) bool { return isLiteral(td) || isStructural(td) }

// unaliased returns the type td stands for: td itself, or what a chain of alias
// scalars ends in (docs/ir/scalars.md#aliases), td where the chain repeats a
// type or names one the registry lacks.
func (r registry) unaliased(td ir.TypeDef) ir.TypeDef {
	scalar, alias := td.(*ir.Scalar)
	if !alias || scalar.Base == nil {
		return td
	}
	return r.chainsFrom(scalar.Base.Target).endOf(scalar)
}

// againstKind judges td, which ends in no primitive kind and is no structure
// (classify judges those), against kindRef, a type that ends in valueKindValue
// and resolves to kindNode, from td's side. Anything but a literal is unrelated
// to it. A literal is disjoint where the value admission reader says kindRef
// refuses its value, undecided where the reader cannot tell, and overlapping
// where it admits it, unless a held format narrows valueKindValue: then it is
// narrower where kindRef says nothing more (saysOnlyFormat), and otherwise
// judged by what else kindNode says (literalBesideDetail).
func (j typeJudge) againstKind(td ir.TypeDef, kindRef ir.TypeRef, kindNode ir.TypeDef, valueKindValue valueKind) relation {
	lit, ok := td.(*ir.Literal)
	if !ok {
		return relUnrelated
	}
	switch valueAdmission(j.registry).Admits(kindRef, lit.Value) {
	case ir.AdmitsNo:
		return relDisjoint
	case ir.AdmitsUnknown:
		return relUndecided
	case ir.AdmitsYes:
	}
	if valueKindValue.format == "" {
		return relOverlap
	}
	if saysOnlyFormat(kindNode) {
		return firstTypeIsNarrower
	}
	return j.literalBesideDetail(lit, kindNode)
}

// saysOnlyFormat reports whether td is a Scalar saying nothing but its base, a
// held format and bounds: no documentation, example, deprecation, XML hint,
// Unmodeled entry or anything else, as saysOnlyObject reads a model. A
// narrower type replacing it loses none of it, since a value it admits meets
// the format and the bounds.
func saysOnlyFormat(td ir.TypeDef) bool {
	scalar, ok := td.(*ir.Scalar)
	return ok && scalarSaysOnlyFormat(scalar)
}

// scalarSaysOnlyFormat is saysOnlyFormat for the Scalar scalar.
func scalarSaysOnlyFormat(scalar *ir.Scalar) bool {
	_, held := heldFormat(scalar.Encoding)
	bare := *scalar
	bare.TypeCommon, bare.Base, bare.Encoding, bare.Constraints = siteless(scalar.TypeCommon), nil, nil, nil
	return held && reflect.DeepEqual(bare, ir.Scalar{})
}

// isLiteral reports whether td is a Literal.
func isLiteral(td ir.TypeDef) bool {
	_, ok := td.(*ir.Literal)
	return ok
}

// isStructural reports whether td can never be a value type under allOf
// intersection: a model, list, map or tuple. An Enum, Union or External is
// not, since a member or variant can itself be a value of the kind against it,
// nor is a base-less opaque scalar, which says nothing of its values.
func isStructural(td ir.TypeDef) bool {
	switch td.(type) {
	case *ir.Model, *ir.List, *ir.MapT, *ir.Tuple:
		return true
	default:
		return false
	}
}

// instanceKind folds td's kind onto the JSON instance type it describes: a MapT
// or an object literal into the Model kind, and a Tuple or a list literal into
// the List kind. One instance can satisfy a map and a struct at once, or a list
// and a tuple. Which of the two a position lowers to depends on what else it
// declares about its members (docs/ir/containers.md), not on a shape that could
// contradict the other.
func instanceKind(td ir.TypeDef) ir.TypeKind {
	if lit, ok := td.(*ir.Literal); ok && lit.Value.Kind == ir.ValueObject {
		return ir.KindModel
	}
	if lit, ok := td.(*ir.Literal); ok && lit.Value.Kind == ir.ValueList {
		return ir.KindList
	}
	typeKind := td.Kind()
	if typeKind == ir.KindMap {
		return ir.KindModel
	}
	if typeKind == ir.KindTuple {
		return ir.KindList
	}
	return typeKind
}

// hoistedAt reports whether td is a hoisted node written at or under one of
// sites, where the declaration that holds it is written (declaration.sites):
// in its document, at or below its pointer. A hoisted node a $ref reached from
// elsewhere, another schema's property, a parameter's schema or a position of
// another document that happens to share the pointer, was declared apart.
func hoistedAt(td ir.TypeDef, sites []ir.Provenance) bool {
	typeCommon := td.Common()
	return slices.ContainsFunc(sites, func(at ir.Provenance) bool { return hoistedUnder(typeCommon, at) })
}

// hoistedUnder reports whether the node typeCommon describes is a hoisted one
// written at or under at, in at's document.
func hoistedUnder(typeCommon *ir.TypeCommon, at ir.Provenance) bool {
	pointer := typeCommon.Provenance.Pointer
	return typeCommon.Anonymous && typeCommon.Provenance.Source == at.Source &&
		(pointer == at.Pointer || strings.HasPrefix(string(pointer), string(at.Pointer)+"/"))
}

// copies relates a and b, two nodes held alike, by sameNodes, each a copy
// where it was hoisted at its own declaration. Two nodes keeping a reference,
// a copy or two declared apart, are one type, or one gives way to the other,
// only where the two admit alike, each read where it is written
// (FieldDeclarationContext.Alike): elsewhere a $ref spelled alike may name
// another schema, so nothing shows whether they share a value.
func (d declarationSites) copies(a ir.TypeRef, at ir.TypeDef, b ir.TypeRef, bt ir.TypeDef) relation {
	keeps := keepsReference(at) || keepsReference(bt)
	if keeps && !d.walk.Alike(at.Common().Provenance, bt.Common().Provenance) {
		return relUndecided
	}
	return sameNodes(a, b, hoistedAt(at, d.written[0]), hoistedAt(bt, d.written[1]))
}

// alikeInValues relates a and b, two nodes a verdict on their values and
// detail holds the same (verdict): copies, but where the two keep entries
// apart, each inert beside the other (judgedAgainst), one type neither a copy
// of the other, so a node built of both holds what each keeps
// (position.meeting).
func (d declarationSites) alikeInValues(a ir.TypeRef, at ir.TypeDef, b ir.TypeRef, bt ir.TypeDef) relation {
	rel := d.copies(a, at, b, bt)
	if rel == relUndecided || sameKeptEntries(at, bt) {
		return rel
	}
	return byNull(a, b)
}

// sameKeptEntries reports whether a and b keep alike what a verdict on values
// reads under Unmodeled (judgedEntries), wherever each was written.
func sameKeptEntries(a, b ir.TypeDef) bool {
	ac, bc := siteless(*a.Common()), siteless(*b.Common())
	return reflect.DeepEqual(judgedEntries(ac.Unmodeled), judgedEntries(bc.Unmodeled))
}

// keepsReference reports whether td keeps a reference under Unmodeled
// (annotation.WritesReference), the one text of a node a base reads: what else
// it holds names nodes by ID, each resolved where it was written, and the nodes
// it names are judged as copies in turn.
func keepsReference(td ir.TypeDef) bool {
	for _, entry := range td.Common().Unmodeled {
		if annotation.WritesReference(entry.Value) {
			return true
		}
	}
	return false
}

// sameNodes judges two nodes sameNode holds equal, so admitting the same
// values. A node declared elsewhere, a component or one a $ref reached, wins
// over a hoisted copy of itself in either order. Two hoisted copies are one
// type, and so are two such nodes declared apart: the field names the least
// (position.stands), and a declaration naming the other is kept verbatim
// (folding.apart).
func sameNodes(a, b ir.TypeRef, aHoisted, bHoisted bool) relation {
	switch {
	case aHoisted == bHoisted:
		return byNull(a, b)
	case bHoisted:
		return firstTypeIsNarrower
	default:
		return secondTypeIsNarrower
	}
}

// sameNode reports whether a and b are two Literal, Enum, Scalar, List or
// MapT nodes equal but for what names their site and what says nothing of
// their values (unjudgedCommon), and their members' IDs: one declaration
// written twice, hoisted to two nodes, or two declarations saying one thing of
// their values.
func sameNode(a, b ir.TypeDef) bool {
	switch x := a.(type) {
	case *ir.Literal, *ir.Scalar, *ir.List, *ir.MapT:
		return sameBesideCommon(x, b)
	case *ir.Enum:
		enum, ok := b.(*ir.Enum)
		return ok && sameEnum(*x, *enum)
	default:
		return false
	}
}

// sameBesideCommon reports whether a and b are nodes of one kind equal but for
// what their TypeCommon says beside their values (unjudgedCommon). It reads
// copies, writing to neither node.
func sameBesideCommon(a, b ir.TypeDef) bool {
	av, bv := reflect.ValueOf(a), reflect.ValueOf(b)
	if av.Type() != bv.Type() {
		return false
	}
	x, y := reflect.New(av.Type().Elem()).Elem(), reflect.New(bv.Type().Elem()).Elem()
	x.Set(av.Elem())
	y.Set(bv.Elem())
	x.FieldByName("TypeCommon").Set(reflect.ValueOf(unjudgedCommon(*a.Common())))
	y.FieldByName("TypeCommon").Set(reflect.ValueOf(unjudgedCommon(*b.Common())))
	return reflect.DeepEqual(x.Interface(), y.Interface())
}

// sameEnum compares two enums as sameNode does, members by position.
func sameEnum(enum, irEnum ir.Enum) bool {
	enum.TypeCommon, irEnum.TypeCommon = unjudgedCommon(enum.TypeCommon), unjudgedCommon(irEnum.TypeCommon)
	enum.Members, irEnum.Members = idless(enum.Members), idless(irEnum.Members)
	return reflect.DeepEqual(enum, irEnum)
}

// unjudgedCommon returns typeCommon as a verdict on values reads it: siteless,
// with its notes and examples cleared and its kept use-bound keywords dropped
// (judgedEntries), none of which says anything of what the node admits.
func unjudgedCommon(typeCommon ir.TypeCommon) ir.TypeCommon {
	typeCommon = siteless(typeCommon)
	typeCommon.Docs, typeCommon.Examples, typeCommon.Unmodeled = ir.Docs{}, nil, judgedEntries(typeCommon.Unmodeled)
	return typeCommon
}

// siteless returns typeCommon with what names where its node was declared
// zeroed: ID, Name, Anonymous, Provenance and the Provenance of each Unmodeled
// entry. It copies the Unmodeled map, which belongs to the registry.
func siteless(typeCommon ir.TypeCommon) ir.TypeCommon {
	typeCommon.ID, typeCommon.Name, typeCommon.Anonymous, typeCommon.Provenance = "", ir.Naming{}, false, ir.Provenance{}
	if typeCommon.Unmodeled == nil {
		return typeCommon
	}
	um := make(ir.Unmodeled, len(typeCommon.Unmodeled))
	for k, unmodeledEntry := range typeCommon.Unmodeled {
		unmodeledEntry.Provenance = ir.Provenance{}
		um[k] = unmodeledEntry
	}
	typeCommon.Unmodeled = um
	return typeCommon
}

// idless copies members with their IDs cleared.
func idless(ms []ir.EnumMember) []ir.EnumMember {
	out := make([]ir.EnumMember, len(ms))
	for i, enumMember := range ms {
		enumMember.ID = ""
		out[i] = enumMember
	}
	return out
}

// fromTypeformat maps typeformat's verdict on two kinds to a relation.
func fromTypeformat(typeformatRelation typeformat.Relation) relation {
	if typeformatRelation == typeformat.Same {
		return relSame
	}
	if typeformatRelation == typeformat.ANarrower {
		return firstTypeIsNarrower
	}
	if typeformatRelation == typeformat.BNarrower {
		return secondTypeIsNarrower
	}
	if typeformatRelation == typeformat.Overlap {
		return relOverlap
	}
	return relDisjoint
}

// isTop reports whether td is the schemaless top type, a bare PrimitiveAny. An
// *ir.Any node is not: this compiler mints one only for a degraded lowering (an
// enum past its member budget, an unconvertible const), which stands for a
// narrower declaration.
func isTop(td ir.TypeDef) bool {
	primitive, ok := td.(*ir.Primitive)
	return ok && primitive.PrimitiveKind == ir.PrimitiveAny
}

// topAt reports whether a type a judgment at depth reads as td stands for the
// top type: td is (isTop), or is a chain of alias scalars ending in it that
// says nothing of its values. The chain's first alias may hold docs, a
// deprecation and redaction where it is a field's own type, since a reference
// carries those down to the property using it
// (docs/ir/annotations.md#what-a-reference-carries-down), and a property
// keeps what is written beside its $ref itself. Any other alias holds nothing
// but where it was declared, so no type replacing it loses anything.
func (r registry) topAt(td ir.TypeDef, depth int) bool {
	scalar, alias := td.(*ir.Scalar)
	if !alias {
		return isTop(td)
	}
	if scalar.Base == nil || !aliasAddsNothingBeyondBase(scalar, depth == 0) {
		return false
	}
	top, read := r.chainsFrom(scalar.Base.Target).top.AnswerFor(scalar.Base.Target)
	return read && top
}

// aliasAddsNothingBeyondBase reports whether the alias scalar holds nothing but
// its base and where it was declared, and, where carried, what a reference
// carries down to its use.
func aliasAddsNothingBeyondBase(scalar *ir.Scalar, carried bool) bool {
	bare := *scalar
	bare.TypeCommon, bare.Base = siteless(scalar.TypeCommon), nil
	if carried {
		bare.Docs, bare.Deprecation, bare.Sensitive = ir.Docs{}, nil, false
	}
	return reflect.DeepEqual(bare, ir.Scalar{})
}

// isDegraded reports whether td is an Any node. This compiler mints one only
// for a degraded lowering, so it stands for a declaration the judgment cannot
// see: it is related to nothing, and a drop against it is kept.
func isDegraded(td ir.TypeDef) bool {
	_, ok := td.(*ir.Any)
	return ok
}

// nodeAgainstBare compares a Scalar, Enum or Literal (ref, resolved to td,
// written at sites, judged at depth) against the bare primitive ref bare, of
// kind bareKind, from the node's side: a Scalar by its kind and held format
// (relateKinds), a format it meets the kind at (formatMeetKind), or what its
// source admits (topAliasAgainstKind). Any other node is unrelated. An Enum
// overlapping the kind is disjoint from it where the kind refuses every member
// (literalAgainst), as with no members. An enum or a literal behind aliases is
// judged by its members or its value, which the aliases only narrow.
func (j typeJudge) nodeAgainstBare(ref ir.TypeRef, td ir.TypeDef, sites []ir.Provenance, depth int, bare ir.TypeRef,
	bareKind ir.PrimitiveKind,
) relation {
	end := j.unaliased(td)
	if lit, ok := end.(*ir.Literal); ok {
		return literalAgainst(lit.Value, valueKind{primitive: bareKind}, bare.Nullable)
	}
	if _, ok := td.(*ir.Scalar); !ok {
		if _, ok = td.(*ir.Enum); !ok {
			return relUnrelated
		}
	}
	valueKindValue, ok := j.kindOf(ref)
	if !ok {
		return relUnrelated
	}
	bareK := valueKind{primitive: bareKind}
	rel := relateKinds(valueKindValue, bareK)
	if rel == relSame {
		return firstTypeIsNarrower
	}
	if _, met := formatMeetKind(j.registry, td, bareKind); met {
		return relMeet
	}
	if rel, read := topAliasAgainstKind(j, td, valueKindValue, sites, depth, primitiveInstance(bareKind), wholeInstanceKind(bareKind)); read {
		return rel
	}
	if rel == secondTypeIsNarrower {
		rel = relOverlap
	}
	if en, ok := end.(*ir.Enum); ok && rel == relOverlap && noMemberMeets(en, bareK, bare.Nullable) {
		return relDisjoint
	}
	return rel
}

// literalAgainst compares a literal's value with a kind: the literal is
// narrower where the kind admits it, the pair disjoint where the kind refuses
// it, and undecided where the kind has no judge (valueKind.admits), as bytes
// has none. A null is judged against the kind's side's nullability, not its
// kind: narrower where the side admits null, disjoint where it does not.
func literalAgainst(value ir.Value, kind valueKind, nullable bool) relation {
	if value.Kind == ir.ValueNull {
		if nullable {
			return firstTypeIsNarrower
		}
		return relDisjoint
	}
	switch kind.admits(value) {
	case ir.AdmitsYes:
		return firstTypeIsNarrower
	case ir.AdmitsNo:
		return relDisjoint
	case ir.AdmitsUnknown:
	}
	return relUndecided
}

// noMemberMeets reports whether kind refuses every member of en, each judged
// by literalAgainst: vacuously true for an enum with no members, and false
// where the kind has no judge, as bytes has none.
func noMemberMeets(en *ir.Enum, kind valueKind, nullable bool) bool {
	for _, enumMember := range en.Members {
		if literalAgainst(enumMember.Value, kind, nullable) != relDisjoint {
			return false
		}
	}
	return true
}

// enumMisses reports whether td is an Enum no member of which kind admits,
// judging each member as literalAgainst does: an enum with no members is
// vacuously disjoint, and a kind with no judge refuses nothing.
func enumMisses(td ir.TypeDef, kind valueKind, nullable bool) bool {
	en, isEnum := td.(*ir.Enum)
	return isEnum && noMemberMeets(en, kind, nullable)
}

// extras is what a list, map or tuple node holds beyond its members: its bounds,
// its encoding, and its TypeCommon, which detailOf reads but where it was
// declared. A node kept for two then loses nothing either holds, a deprecation
// or XML hints included. Kinds is the JSON instance kinds the node's values
// are, beside which what the other node keeps may be inert (judgedAgainst).
type extras struct {
	Constraints *ir.Constraints
	Encoding    *ir.Encoding
	Common      ir.TypeCommon
	Kinds       typeformat.JSONInstanceKinds
}

// boundedNodes compares two nodes of a kind that holds bounds: two Scalars of one
// base and encoding by their bounds and what else they say (scalars), two lists
// or two maps with an equal key by their element or value, recursively, and two
// tuples position by position. Only a field's own tuples compare: every other
// node has one member to follow, while a tuple has one per position, and $refs
// to a sibling position add width at no cost in document size, so tuples nested
// to depth d would cost width^d.
func (j typeJudge) boundedNodes(at, bt ir.TypeDef, depth int) relation {
	switch a := at.(type) {
	case *ir.Scalar:
		b, ok := bt.(*ir.Scalar)
		if !ok {
			return relUnrelated
		}
		return j.scalars(a, b)
	case *ir.List:
		b, ok := bt.(*ir.List)
		if !ok {
			return relUnrelated
		}
		return j.contained(a.ElementType, b.ElementType, extras{a.Constraints, a.Encoding, a.TypeCommon, typeformat.InstanceArray},
			extras{b.Constraints, b.Encoding, b.TypeCommon, typeformat.InstanceArray}, depth)
	case *ir.MapT:
		b, ok := bt.(*ir.MapT)
		if !ok || !reflect.DeepEqual(a.Key, b.Key) {
			return relUnrelated
		}
		return j.contained(a.Value, b.Value, extras{a.Constraints, nil, a.TypeCommon, typeformat.InstanceObject},
			extras{b.Constraints, nil, b.TypeCommon, typeformat.InstanceObject}, depth)
	case *ir.Tuple:
		b, ok := bt.(*ir.Tuple)
		if !ok || depth > 0 {
			return relUnrelated
		}
		return j.tuples(a, b, depth)
	default:
		return relUnrelated
	}
}

// scalars relates two Scalars of one base and encoding by their bounds and what
// else they say (verdict). Two of one set of values that say the rest
// differently are left unrelated, for classify to judge by their kinds, as are
// two of different bases or encodings.
func (j typeJudge) scalars(a, b *ir.Scalar) relation {
	if !reflect.DeepEqual(a.Base, b.Base) || !reflect.DeepEqual(a.Encoding, b.Encoding) {
		return relUnrelated
	}
	values := boundsHolding(a.Constraints, b.Constraints)
	kinds := j.scalarKinds(a)
	ac, bc := a.TypeCommon, b.TypeCommon
	if kinds&typeformat.InstanceText != 0 {
		var aLengths, bLengths ir.Unmodeled
		aLengths, ac.Unmodeled = splitKeptLengths(a.Unmodeled)
		bLengths, bc.Unmodeled = splitKeptLengths(b.Unmodeled)
		values = values.and(keptLengthsHolding(aLengths, bLengths))
	}
	detail := j.detailOf(extras{Common: ac, Kinds: kinds}, extras{Common: bc, Kinds: kinds})
	if values == bothNodesHoldPart && detail.besideNotes != bothNodesHoldPart {
		return relUnrelated
	}
	return verdict(values, detail)
}

// boundsHolding is the holding of two nodes' bounds (boundsRelation).
func boundsHolding(a, b *ir.Constraints) holding {
	holdingValue, _ := holdingOf(boundsRelation(a, b))
	return holdingValue
}

// tuples compares two tuples position by position, and what may follow the
// last, as contained compares two lists' elements: unrelated where their
// lengths differ, one alone admits more, or a position holds neither of the
// other's, and otherwise by verdict over every position, their bounds and what
// else they say.
func (j typeJudge) tuples(a, b *ir.Tuple, depth int) relation {
	if len(a.ElementTypes) != len(b.ElementTypes) || (a.Rest == nil) != (b.Rest == nil) {
		return relUnrelated
	}
	values := boundsHolding(a.Constraints, b.Constraints)
	for i := range a.ElementTypes {
		holding, ok := j.memberHolding(a.ElementTypes[i], b.ElementTypes[i], j.relateAt(a.ElementTypes[i], b.ElementTypes[i], depth+1))
		if !ok {
			return relUnrelated
		}
		values = values.and(holding)
	}
	if a.Rest != nil {
		holding, ok := j.memberHolding(*a.Rest, *b.Rest, j.relateAt(*a.Rest, *b.Rest, depth+1))
		if !ok {
			return relUnrelated
		}
		values = values.and(holding)
	}
	return verdict(values, j.detailOf(extras{Common: a.TypeCommon, Kinds: typeformat.InstanceArray},
		extras{Common: b.TypeCommon, Kinds: typeformat.InstanceArray}))
}

// memberHolding is the holding of typeRef and irTypeRef, two members of
// containers judged rel against each other, null included, and false where
// neither holds the other and the fold builds no member of the two: two members
// that meet are built into one, and two that compose, as two models or a model
// beside a map or a union do (composedBeside), are composed.
func (j typeJudge) memberHolding(typeRef, irTypeRef ir.TypeRef, rel relation) (holding, bool) {
	holdingValue, ok := holdingOf(rel)
	if !ok && j.composedBeside(typeRef, irTypeRef) {
		holdingValue, ok = holding{}, true
	}
	return holdingValue.and(nullHolding(typeRef, irTypeRef)), ok
}

// composedBeside reports whether the fold composes typeRef and irTypeRef beside
// each other: each a model, a map or a union, and one of them a model
// (position.composition).
func (r registry) composedBeside(typeRef, irTypeRef ir.TypeRef) bool {
	xn, xok := r.composable(typeRef)
	yn, yok := r.composable(irTypeRef)
	_, xModel := xn.(*ir.Model)
	_, yModel := yn.(*ir.Model)
	return xok && yok && (xModel || yModel)
}

// contained is the verdict on two containers whose members are ae and be:
// verdict over their members, null included, their bounds and what else they
// say. Disjoint members still overlap in a shared value: the empty container, or
// a null both members admit. Members neither holding the other nor built into
// one keep the verdict on them.
func (j typeJudge) contained(ae, be ir.TypeRef, ax, bx extras, depth int) relation {
	rel := j.relateAt(ae, be, depth+1)
	if rel == relDisjoint && (ae.Nullable && be.Nullable || admitsEmpty(ax) && admitsEmpty(bx)) {
		// An empty list or map, or one of nulls where both members admit null, is a
		// value of both, so disjoint members overlap.
		return relOverlap
	}
	member, ok := j.memberHolding(ae, be, rel)
	if !ok {
		return rel
	}
	values := member.and(boundsHolding(ax.Constraints, bx.Constraints))
	return verdict(values, j.detailOf(ax, bx))
}

// admitsEmpty reports whether a container with extrasValue admits the empty
// one: true when extrasValue.Constraints is nil or holds neither MinItems nor
// MinProperties above zero.
func admitsEmpty(extrasValue extras) bool {
	constraints := extrasValue.Constraints
	if constraints == nil {
		return true
	}
	return (constraints.MinItems == nil || *constraints.MinItems <= 0) && (constraints.MinProperties == nil || *constraints.MinProperties <= 0)
}

// byNull orders two members of one target by null: the one that admits less is
// narrower.
func byNull(a, b ir.TypeRef) relation {
	switch {
	case a.Nullable == b.Nullable:
		return relSame
	case a.Nullable:
		return secondTypeIsNarrower
	default:
		return firstTypeIsNarrower
	}
}

// valueKind is what the judgment reads a type's values as: the primitive kind
// the type ends in, and the held format that narrows it, if any. A held format
// is one a Scalar names whose grammar the compiler holds (heldFormat); it is a
// string format of its own, as the table's string formats are kinds
// (relateKinds).
type valueKind struct {
	primitive ir.PrimitiveKind
	format    string
	// unjudged marks a string format whose values an Encoding writes in a text
	// of its own, as http-date writes a datetime_offset, so primitive's
	// grammar, which reads primitive's own text, judges none of them
	// (rewritesText).
	unjudged bool
}

// admits judges whether value is a value of k: of its held format where it has
// one, which narrows string (kindOf), and otherwise of its primitive kind
// (ir.PrimitiveAdmits). It answers unknown where k has no judge: bytes has
// none, and neither has a kind an encoding leaves unjudged.
func (k valueKind) admits(value ir.Value) ir.Admission {
	switch {
	case k.unjudged:
		return ir.AdmitsUnknown
	case k.format == "":
		return ir.PrimitiveAdmits(k.primitive, value)
	default:
		inFormat, _ := admitsFormat(k.format, value)
		return admissionOf(inFormat)
	}
}

// heldFormat returns the format enc names where the compiler holds its grammar
// (admitsFormat) and enc says nothing else. An Encoding that also gives a wire
// type, a media type or a decoded schema says more of the value than the
// format's grammar does, so none of it is read as a format.
func heldFormat(enc *ir.Encoding) (string, bool) {
	if enc == nil || enc.WireType != nil || enc.MediaType != "" || enc.Schema != nil {
		return "", false
	}
	if _, held := admitsFormat(enc.Name, ir.Value{}); !held {
		return "", false
	}
	return enc.Name, true
}

// relateKinds relates two kinds as typeformat.Relate does, reading a held
// format as a string format of its own (formatAgainst).
func relateKinds(a, b valueKind) relation {
	switch {
	case a.format != "":
		return formatAgainst(a.format, b)
	case b.format != "":
		return formatAgainst(b.format, a).flipped()
	default:
		return fromTypeformat(typeformat.Relate(a.primitive, b.primitive))
	}
}

// formatAgainst relates the held format f to the kind valueKindValue, from f's
// side, as typeformat.Relate relates one string format to another kind: the
// same as itself, within string and the top, an overlap with bytes, which
// octets may spell, and disjoint from any other kind, a string format or
// another family, since no string satisfies two formats' grammars
// (TestAdmitsFormat_SharesNoStringWithAKind).
func formatAgainst(f string, valueKindValue valueKind) relation {
	switch {
	case valueKindValue.format == f:
		return relSame
	case valueKindValue.format == "" && (valueKindValue.primitive == ir.PrimitiveString || valueKindValue.primitive == ir.PrimitiveAny):
		return firstTypeIsNarrower
	case valueKindValue.format == "" && valueKindValue.primitive == ir.PrimitiveBytes:
		return relOverlap
	default:
		return relDisjoint
	}
}

// kindOf follows ref through the registry to the kind its values are read as
// (valueKind), reporting false when the target does not end in a single
// primitive kind (a model, union, list, tuple, literal, external, or a
// base-less opaque scalar). A Scalar leads to the type its values travel as
// (travelsAs), and the first Encoding met decides how the kind reached is read
// (kindUnder). Each type a walk passes is read once a run
// (AliasChainReadings.kindAt). An Enum resolves via its ValueType
// (docs/ir/enums.md); a Literal is left unresolved, as a ValueNumber literal
// spans integer, number, float and decimal.
func (r registry) kindOf(ref ir.TypeRef) (valueKind, bool) {
	link := r.kindLinkFrom(ref.Target)
	primitive, enum, ok := kindLinkAtEnd(r.resolve, link.end)
	switch {
	case !ok:
		return valueKind{}, false
	case enum:
		return valueKind{primitive: primitive}, true
	default:
		return kindUnder(link.encoding, primitive), true
	}
}

// kindLinkFrom is where the kind walk from id ends (AliasChainReadings.kindAt):
// the run's readings answer a registered start, and a type a step of a cycle's
// fold staged is walked one link at a time to the first registered type, whose
// walk they answer, each staged scalar's Encoding read as kindAt reads it. A
// walk meeting no registered type ends in no kind.
func (r registry) kindLinkFrom(id ir.TypeID) kindLink {
	var path []*ir.Scalar
	for r.staged.holds(id) {
		td, _ := r.resolve(id)
		scalar, isScalar := td.(*ir.Scalar)
		switch {
		case !isScalar:
			return kindLink{end: id}
		case scalar.Base == nil || len(path) == len(r.staged.nodes):
			return kindLink{}
		}
		path, id = append(path, scalar), travelsAs(r.resolve, scalar)
	}
	link := r.chains().kindAt(id)
	for _, scalar := range slices.Backward(path) {
		if link.end != "" && scalar.Encoding != nil {
			link.encoding = scalar.Encoding
		}
	}
	return link
}

// spelledIn reports whether JSON writes a value of primitiveKind as an instance
// of wire: primitiveKind is wire or narrows it, as bytes and datetime_offset
// narrow string.
func spelledIn(primitiveKind, wire ir.PrimitiveKind) bool {
	rel := typeformat.Relate(primitiveKind, wire)
	return rel == typeformat.Same || rel == typeformat.ANarrower
}

// kindUnder is the valueKind of the primitive primitiveKind, reached under enc,
// the first Encoding on the chain: a held format over string narrows it
// (heldFormat), and a text enc names over a string format leaves it unjudged
// (rewritesText).
func kindUnder(enc *ir.Encoding, primitiveKind ir.PrimitiveKind) valueKind {
	if format, held := heldFormat(enc); held && primitiveKind == ir.PrimitiveString {
		return valueKind{primitive: primitiveKind, format: format}
	}
	return valueKind{primitive: primitiveKind, unjudged: rewritesText(enc, primitiveKind)}
}

// rewritesText reports whether enc names a text for primitiveKind, a string
// format: primitiveKind's grammar reads primitiveKind's own text, as
// datetime_offset's reads RFC 3339, so it cannot judge a value enc writes
// otherwise, even under a name whose grammar the compiler holds, as time's is
// another text. A kind JSON spells otherwise, string itself included, is judged
// by its JSON type, which no encoding name changes.
func rewritesText(enc *ir.Encoding, primitiveKind ir.PrimitiveKind) bool {
	return enc != nil && enc.Name != "" && typeformat.Relate(primitiveKind, ir.PrimitiveString) == typeformat.ANarrower
}

// sameValue reports whether a and b are one JSON value: ir spells them alike
// (ir.CanonicalValueSpelling), so a number compares by magnitude, 1 and 1.0
// being one, and an object by its members whatever their order. A value ir
// cannot spell compares deeply.
func sameValue(a, b ir.Value) bool {
	ak, aok := ir.CanonicalValueSpelling(a)
	bk, bok := ir.CanonicalValueSpelling(b)
	if aok && bok {
		return ak == bk
	}
	return reflect.DeepEqual(a, b)
}

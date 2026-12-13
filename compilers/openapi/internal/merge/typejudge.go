// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"math"
	"reflect"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// relation is the answer of comparing the types of one field declared twice
// under allOf (docs/compilers/openapi.md#allof-redeclared-property). The zero
// value, relUnrelated, means the judgment finds no relation between the pair.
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
	// relIntersect is a pair of nodes each saying what the other lacks, in their
	// bounds, members or what else they say (relationOfValues): a value of both
	// is one of a node holding both, so each folds into the field (builder).
	relIntersect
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

// siteJudge compares two resolved types without recursing into nested
// containers, models, or unions, holding the registry reader and the two
// declarations' source sites.
type siteJudge struct {
	registryReader
	// sites is where the declarations being compared were written.
	sites declarationSites
}

// typeJudge compares two types of one field recursively across containers,
// models, and unions, sharing budgets across depths. It is a type of its own,
// not methods on Merger, so that the conflict lattice's size stays the
// lattice's.
type typeJudge struct {
	// modelPairs is what remains of the model pairs a judgment compares
	// (maxModelPairs), shared by its every depth; relateFrom starts it, and nil
	// compares none.
	modelPairs *budget.Budget
	// variants is what remains of the union variants a judgment reads
	// (maxVariantReads), started and shared as modelPairs is.
	variants *budget.Budget
	siteJudge
}

// registryReader reads what the registry says of one type, whichever
// declarations a judgment compares: what an alias represents, the kind its
// values are read as, what it composes, and which values it admits.
type registryReader struct {
	// lookup looks a type up in the registry: Merger.resolve, which a test
	// counts the reads of.
	lookup ir.TypeLookup
	// aliasMemos are the run's memos of answers along its alias chains, which
	// every alias walk reads through (Merger.AliasChainMemos).
	aliasMemos *AliasChainMemos
	// admission is the fold's value admission reader
	// (Merger.ValueAdmissionReader).
	admission *ir.ValueAdmissionReader
}

// newRegistryReader builds a registryReader over lookup, memos, and admission,
// asserting that none is nil so a caller cannot silently rebuild alias or
// admission state per query.
func newRegistryReader(lookup ir.TypeLookup, memos *AliasChainMemos, admission *ir.ValueAdmissionReader) registryReader {
	if lookup == nil || memos == nil || admission == nil {
		panic("merge: registryReader requires non-nil lookup, AliasChainMemos, and ValueAdmissionReader")
	}
	return registryReader{lookup: lookup, aliasMemos: memos, admission: admission}
}

// declarationSites is where the two declarations a judgment compares were
// written, which decides whether two nodes alike are copies of one declaration,
// and the walk that reads what the source writes at a node's site.
type declarationSites struct {
	// walk is Merger.Walk, whose DeclarationsAdmitAlike says two nodes held alike keeping a
	// reference are one type only where they admit alike, and whose Admits
	// says whether a node's source admits a kind of instance.
	walk FieldDeclarationContext
	// written is where declarations a and b were written: one place, or, for a
	// member a part settled, each place a node of its type may be written at
	// (declaration.sites). A node is a hoisted copy only where it was written
	// at or under one of them, in the same document; one a $ref reached
	// elsewhere was declared apart.
	written [2][]ir.Provenance
}

// relateFrom compares firstRef with secondRef, two types at depth: a field's
// own at 0, a container's members a level down, with budgets of its own. The
// chosen member never depends on which is which: swapping the arguments flips a
// narrowing and leaves any other answer as it was.
func (judge typeJudge) relateFrom(firstRef, secondRef ir.TypeRef, depth int) relation {
	judge.modelPairs = modelPairs()
	variants := budget.New(budget.AtMost(maxVariantReads))
	judge.variants = &variants
	return judge.relateAt(firstRef, secondRef, depth)
}

// relateAt is relateFrom within one judgment's budget.
func (judge typeJudge) relateAt(firstRef, secondRef ir.TypeRef, depth int) relation {
	if firstRef.Target == secondRef.Target {
		return relSame
	}
	if depth > maxJudgeDepth {
		return relUnrelated
	}
	firstType, firstOK := judge.lookup(firstRef.Target)
	secondType, secondOK := judge.lookup(secondRef.Target)
	if !firstOK || !secondOK {
		return relUnrelated
	}
	if isDegraded(firstType) || isDegraded(secondType) {
		return relUnrelated
	}
	firstTop, secondTop := judge.topAt(firstType, depth), judge.topAt(secondType, depth)
	switch {
	case firstTop && secondTop:
		// Neither loses for being the top type; what else each says decides.
	case firstTop:
		return secondTypeIsNarrower
	case secondTop:
		return firstTypeIsNarrower
	}
	if rel, decided := judge.nullAlone(firstRef, secondRef); decided {
		return rel
	}
	rel := judge.arms(firstRef, firstType, secondRef, secondType, depth)
	if rel == relUnrelated {
		rel = unionArms(judge, firstRef, firstType, secondRef, secondType, depth)
	}
	if rel == relUnrelated {
		rel = judge.classify(firstRef, firstType, secondRef, secondType, depth)
	}
	return judge.nullIntersection(firstRef, firstType, secondRef, secondType, depth, rel)
}

// nullAlone relates a type admitting null alone, a nullable reference to a
// closed enum of no member (ir.AliasChainIndex.AdmitsNullAlone), to another:
// within it where the value admission reader says the other admits null,
// disjoint where it says it does not, and unrelated where it cannot tell
// (GitHub #1857). It decides nothing where neither or both admit null alone.
func (judge siteJudge) nullAlone(firstRef, secondRef ir.TypeRef) (relation, bool) {
	firstAlone := judge.aliasMemos.index.AdmitsNullAlone(firstRef)
	secondAlone := judge.aliasMemos.index.AdmitsNullAlone(secondRef)
	if firstAlone == secondAlone {
		return relUnrelated, false
	}
	other, flip := secondRef, false
	if secondAlone {
		other, flip = firstRef, true
	}
	rel := relUnrelated
	admission, _, _ := judge.admission.Admits(other, nil, ir.Value{Kind: ir.ValueNull}, math.MaxInt)
	switch admission {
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

// nullIntersection returns rel, but where two value sets sharing no member both
// admit null: they share null, so they intersect at null alone, in a closed
// enum of no member behind a nullable reference (GitHub #1894).
func (judge siteJudge) nullIntersection(firstRef ir.TypeRef, firstType ir.TypeDef,
	secondRef ir.TypeRef, secondType ir.TypeDef, depth int, rel relation,
) relation {
	if rel != relDisjoint {
		return rel
	}
	firstNull, _ := judge.nullAdmission(firstRef, depth)
	secondNull, _ := judge.nullAdmission(secondRef, depth)
	if !firstNull || !secondNull {
		return rel
	}
	_, _, both := bothEnums(judge.unaliased(firstType), judge.unaliased(secondType))
	if !both {
		return rel
	}
	return relIntersect
}

// arms relates two resolved types, neither the top type nor degraded, that it
// can narrow: two bare primitives, a node against a bare primitive, an alias
// against the type it represents, and then each as the node it represents
// (view). Any other pair is unrelated here.
func (judge typeJudge) arms(firstRef ir.TypeRef, firstType ir.TypeDef, secondRef ir.TypeRef, secondType ir.TypeDef, depth int) relation {
	firstPrimitive, firstBare := firstType.(*ir.Primitive)
	secondPrimitive, secondBare := secondType.(*ir.Primitive)
	firstFor := judge.relateAliasChainTo(firstType, secondRef.Target, firstRef.Nullable)
	secondFor := judge.relateAliasChainTo(secondType, firstRef.Target, secondRef.Nullable).flipped()
	switch {
	case firstBare && secondBare:
		return fromTypeformat(typeformat.Relate(firstPrimitive.PrimitiveKind, secondPrimitive.PrimitiveKind))
	case secondBare:
		return judge.nodeAgainstBare(firstRef, firstType, judge.sites.written[0], depth, secondRef, secondPrimitive.PrimitiveKind)
	case firstBare:
		return judge.nodeAgainstBare(secondRef, secondType, judge.sites.written[1], depth, firstRef, firstPrimitive.PrimitiveKind).flipped()
	case firstFor != relUnrelated && secondFor == relUnrelated:
		return firstFor
	case secondFor != relUnrelated && firstFor == relUnrelated:
		return secondFor
	}
	stop := judge.sharedAlias(firstType, secondType)
	firstType, secondType = judge.view(firstType, stop), judge.view(secondType, stop)
	switch {
	case sameNode(firstType, secondType):
		return judge.sites.copies(judge.registryReader, firstRef, firstType, secondRef, secondType, depth)
	case differentLiterals(firstType, secondType):
		return relDisjoint
	}
	if firstEnum, secondEnum, ok := bothEnums(firstType, secondType); ok {
		if rel := judge.enums(firstEnum, secondEnum); rel != relUnrelated {
			return rel
		}
	}
	if firstModel, secondModel, ok := bothModels(firstType, secondType); ok {
		if rel := judge.models(firstRef, firstModel, secondRef, secondModel, depth); rel != relUnrelated {
			return rel
		}
	}
	rel := judge.boundedNodes(firstType, secondType, depth)
	if rel == relSame {
		// Two distinct nodes alike in member and detail: copies, by the rule
		// sameNodes states for the others.
		return judge.sites.alikeInValues(judge.registryReader, firstRef, firstType, secondRef, secondType, depth)
	}
	if rel == relUnrelated {
		return judge.unrelatedNodes(firstRef, firstType, secondRef, secondType, depth)
	}
	return rel
}

// unrelatedNodes relates two nodes no bound rule matched: by what one says of
// the other (structures), and where that says nothing either, as copies
// (sameNodes) where the walk shows the types firstRef and secondRef name admit
// exactly the same values, as an alias of a model and an inline copy of that
// model do.
func (judge siteJudge) unrelatedNodes(firstRef ir.TypeRef, firstType ir.TypeDef,
	secondRef ir.TypeRef, secondType ir.TypeDef, depth int,
) relation {
	rel := judge.structures(firstRef, firstType, secondRef, secondType, depth)
	if rel == relUnrelated && firstType.Kind() == secondType.Kind() &&
		judge.sites.walk.NodesAdmitAlike(firstRef.Target, secondRef.Target) {
		return judge.sites.copies(judge.registryReader, firstRef, firstType, secondRef, secondType, depth)
	}
	return rel
}

// structures relates two types by what one says of the other, read off the
// nodes the walk built. Each is within the other in a cycle, or where both say
// nothing but object, and those take the copy rule (sameNodes).
func (judge siteJudge) structures(firstRef ir.TypeRef, firstType ir.TypeDef,
	secondRef ir.TypeRef, secondType ir.TypeDef, depth int,
) relation {
	firstWithin := judge.within(firstRef, firstType, secondRef, secondType)
	secondWithin := judge.within(secondRef, secondType, firstRef, firstType)
	switch {
	case firstWithin && secondWithin:
		return judge.sites.copies(judge.registryReader, firstRef, firstType, secondRef, secondType, depth)
	case firstWithin:
		return firstTypeIsNarrower
	case secondWithin:
		return secondTypeIsNarrower
	default:
		return relUnrelated
	}
}

// within reports whether every value of firstRef is a value of secondRef, a
// structure: firstRef is composed of secondRef (FieldDeclarationContext.IsComposedOf),
// or secondType says nothing but object and firstType describes one. An alias
// of such a model does not count, since it may say more than the model.
func (judge siteJudge) within(firstRef ir.TypeRef, firstType ir.TypeDef, secondRef ir.TypeRef, secondType ir.TypeDef) bool {
	if !isStructural(judge.unaliased(secondType)) {
		return false
	}
	return judge.sites.walk.IsComposedOf(firstRef.Target, secondRef.Target) ||
		(saysOnlyObject(secondType) && instanceKind(judge.unaliased(firstType)) == ir.KindModel)
}

// bothModels returns first and second as models, and false where either is not
// one.
func bothModels(first, second ir.TypeDef) (*ir.Model, *ir.Model, bool) {
	firstModel, firstOK := first.(*ir.Model)
	secondModel, secondOK := second.(*ir.Model)
	return firstModel, secondModel, firstOK && secondOK
}

// saysOnlyObject reports whether typeDef is a model saying nothing but that its
// values are objects, as a bare `type: object` lowers, however it is named
// (siteless). A type that composes another still reaches it, but one narrowing
// this model does not, so a title or an example here would be lost with it. It
// compares the whole model, so a field added to it counts.
func saysOnlyObject(typeDef ir.TypeDef) bool {
	model, ok := typeDef.(*ir.Model)
	if !ok {
		return false
	}
	bare := *model
	bare.TypeCommon = siteless(model.TypeCommon)
	return reflect.DeepEqual(bare, ir.Model{})
}

// classify judges a pair arms cannot narrow by what each type holds, an alias
// as the type it represents: two ending in kinds by relateKinds, a literal
// against a kind by againstKind, and a value type against a structure, or two
// structures of different instance types, by what each structure's source
// states (againstOtherInstance). Anything else is unrelated: nothing says what
// they share.
func (judge siteJudge) classify(firstRef ir.TypeRef, firstType ir.TypeDef,
	secondRef ir.TypeRef, secondType ir.TypeDef, depth int,
) relation {
	firstKind, firstOK := judge.kindOf(firstRef)
	secondKind, secondOK := judge.kindOf(secondRef)
	firstUnaliased, secondUnaliased := judge.unaliased(firstType), judge.unaliased(secondType)
	firstSites, secondSites := judge.sites.written[0], judge.sites.written[1]
	switch {
	case firstOK && secondOK && (firstKind.primitive == ir.PrimitiveAny) != (secondKind.primitive == ir.PrimitiveAny):
		return topAliasAgainstKindNode(judge, firstType, firstKind, firstSites, secondType, secondKind, secondSites, depth)
	case firstOK && firstKind.primitive == ir.PrimitiveAny, secondOK && secondKind.primitive == ir.PrimitiveAny:
		return relUnrelated
	case firstOK && secondOK:
		firstNull, _ := judge.nullAdmission(firstRef, depth)
		secondNull, _ := judge.nullAdmission(secondRef, depth)
		if relateKinds(firstKind, secondKind) == relDisjoint ||
			enumMisses(firstUnaliased, secondKind, secondNull) || enumMisses(secondUnaliased, firstKind, firstNull) {
			return relDisjoint
		}
		return relOverlap
	case firstOK && isStructural(secondUnaliased):
		return judge.againstOtherInstance(secondType, secondSites, depth, primitiveInstance(firstKind.primitive), coversItsInstanceKind(firstType)).flipped()
	case secondOK && isStructural(firstUnaliased):
		return judge.againstOtherInstance(firstType, firstSites, depth, primitiveInstance(secondKind.primitive), coversItsInstanceKind(secondType))
	case firstOK:
		return judge.againstKind(judge.view(secondType, ""), firstRef, judge.view(firstType, ""), firstKind).flipped()
	case secondOK:
		return judge.againstKind(judge.view(firstType, ""), secondRef, judge.view(secondType, ""), secondKind)
	case isLiteral(firstUnaliased) && isLiteral(secondUnaliased):
		return relOverlap
	case saysItsValues(firstUnaliased) && saysItsValues(secondUnaliased) && instanceKind(firstUnaliased) != instanceKind(secondUnaliased):
		return acrossInstances(judge.againstOtherInstance(firstType, firstSites, depth, nodeInstance(secondUnaliased), false),
			judge.againstOtherInstance(secondType, secondSites, depth, nodeInstance(firstUnaliased), false))
	default:
		return relUnrelated
	}
}

// againstOtherInstance is the answer on typeDef, a structure through any
// aliases, against a type whose values are of the kind other, every one of
// them where otherWhole, from typeDef's side, by what its source and each
// alias's admit of that kind: `properties` alone constrains objects and admits
// every string, so a string is narrower. A literal of another kind is disjoint
// from the other type.
func (judge siteJudge) againstOtherInstance(typeDef ir.TypeDef, sites []ir.Provenance, depth int,
	other JSONInstanceKind, otherWhole bool,
) relation {
	// A $ref carries the docs, deprecation and redaction of what it reaches
	// down to the property, so a field's own type the declaration written at
	// sites reached through one may hold them; one written there keeps them on
	// itself alone (docs/ir/annotations.md#what-a-reference-carries-down).
	carried := depth == 0 && !hoistedAt(typeDef, sites)
	scalar, alias := typeDef.(*ir.Scalar)
	if !alias || scalar.Base == nil {
		if !isStructural(typeDef) {
			return relDisjoint
		}
		own, exact := sourceAdmission(judge.sites.walk, typeDef.Common().Provenance, other)
		return instanceRelation(own, exact, instanceAdmission{admits: true}, structureAddsNothingBeyondBase(typeDef, carried), otherWhole)
	}
	below, read := judge.aliasMemos.admissionThrough(scalar.Base.Target, other)
	if !read {
		return relUndecided
	}
	own, exact := sourceAdmission(judge.sites.walk, scalar.Provenance, other)
	addsNothing := aliasAddsNothingBeyondBase(scalar) || carried && aliasAddsNothingBeyondItsUse(scalar)
	return instanceRelation(own, exact, below, below.saysNothing && addsNothing, otherWhole)
}

// instanceRelation is the other type's answer against a source admitting own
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

// coversItsInstanceKind reports whether typeDef is a bare primitive whose
// values are every instance of the JSON kind they are (wholeInstanceKind).
func coversItsInstanceKind(typeDef ir.TypeDef) bool {
	primitive, ok := typeDef.(*ir.Primitive)
	return ok && wholeInstanceKind(primitive.PrimitiveKind)
}

// wholeInstanceKind reports whether a value of kind may be any instance of the
// JSON kind it is (primitiveInstance): a string, an integer, a number or a
// boolean, which no format narrows.
func wholeInstanceKind(kind ir.PrimitiveKind) bool {
	return kind == ir.PrimitiveString || kind == ir.PrimitiveInteger || kind == ir.PrimitiveNumber || kind == ir.PrimitiveBool
}

// narrowerUnlessSaid is the other type's answer against a structure admitting
// every instance of its kind: narrower where the structure says nothing else,
// and overlapping where it says more, which a type replacing it would lose.
func narrowerUnlessSaid(saysNothing bool) relation {
	if !saysNothing {
		return relOverlap
	}
	return secondTypeIsNarrower
}

// sourceAdmission is what the source written at place admits of the instances
// of kind, by a read of walk's (FieldDeclarationContext.Admits), and whether
// that read follows all the source writes: one that does not decides nothing,
// read as admitting some.
func sourceAdmission(walk FieldDeclarationContext, place ir.Provenance, kind JSONInstanceKind) (admission KindAdmission, exact bool) {
	admission, exact = walk.Admits(place, kind)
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

// nodeInstance returns the kind of JSON instance typeDef's values are, typeDef
// being a literal or a structure (saysItsValues): an object for a model or a
// map, an array for a list or a tuple, and a literal's value's own
// (valueInstance).
func nodeInstance(typeDef ir.TypeDef) JSONInstanceKind {
	kind := instanceKind(typeDef)
	literal, ok := typeDef.(*ir.Literal)
	switch {
	case kind == ir.KindModel:
		return InstanceObject
	case kind == ir.KindList:
		return InstanceArray
	case !ok:
		return 0
	default:
		return valueInstance(literal.Value)
	}
}

// valueInstance returns the kind of JSON instance value is, as
// typeformat.KindsOfValue reads it: the first of merge's kinds whose instances
// it may be (instanceKindsOf), so an integer is an integer and any other
// number a number. A value no JSON instance spells is asked as a string, the
// text a symbol or bytes is written as.
func valueInstance(value ir.Value) JSONInstanceKind {
	kinds, isInstance := typeformat.KindsOfValue(value)
	if !isInstance {
		return InstanceString
	}
	kind := InstanceString
	for kind < InstanceNull && instanceKindsOf(kind)&kinds == 0 {
		kind++
	}
	return kind
}

// structureAddsNothingBeyondBase reports whether typeDef holds nothing in its
// TypeCommon but where it was declared, and, where carried, what a reference
// carries down to its use. What else a structure holds constrains only values
// of its own instance type. A $ref it keeps verbatim, naming no schema, says
// nothing here; the field narrowing the structure carries it (keptReferences).
func structureAddsNothingBeyondBase(typeDef ir.TypeDef, carried bool) bool {
	typeCommon := siteless(*typeDef.Common())
	typeCommon.Unmodeled = withoutKeptReferences(typeCommon.Unmodeled)
	if carried {
		typeCommon.Docs, typeCommon.Deprecation, typeCommon.Sensitive = ir.Docs{}, nil, false
	}
	return reflect.DeepEqual(typeCommon, ir.TypeCommon{})
}

// keptReferences returns the entries of unmodeled keeping a reference verbatim,
// one naming no schema, which lowers as the schema written without it does
// (annotation.KeptReferenceKey): a $ref's, or a $dynamicRef's resolving as the
// $ref it spells.
func keptReferences(unmodeled ir.Unmodeled) ir.Unmodeled {
	var out ir.Unmodeled
	for key, entry := range unmodeled {
		if annotation.KeptReferenceKey(key) {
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

// acrossInstances combines the answers againstOtherInstance gives two
// structures of different instance types, first's against second and second's
// against first, each from its own side. Where both admit every value of the
// other's type they share every value of a third, so they overlap; where
// neither answer shows a shared value or none, nothing does.
func acrossInstances(first, second relation) relation {
	switch {
	case first == relDisjoint && second == relDisjoint:
		return relDisjoint
	case first == relUndecided && second == relUndecided:
		return relUndecided
	case first == relDisjoint:
		return second.flipped()
	case second == relDisjoint:
		return first
	default:
		return relOverlap
	}
}

// saysItsValues reports whether typeDef is a literal or a structure, which
// classify can compare by kind. Nothing else that reaches it can be: a union or
// an external may hold a value of any kind, and an opaque scalar says nothing.
func saysItsValues(typeDef ir.TypeDef) bool { return isLiteral(typeDef) || isStructural(typeDef) }

// unaliased returns the type typeDef represents: typeDef itself, or what a
// chain of alias scalars ends in (docs/ir/scalars.md#aliases), typeDef where
// the chain repeats a type or names one the registry lacks.
func (r registryReader) unaliased(typeDef ir.TypeDef) ir.TypeDef {
	scalar, alias := typeDef.(*ir.Scalar)
	if !alias || scalar.Base == nil {
		return typeDef
	}
	return r.aliasMemos.endOf(scalar)
}

// againstKind judges typeDef, which ends in no primitive kind and is no
// structure, against kindRef, a type that ends in kindInfo and resolves to
// kindNode, from typeDef's side. Anything but a literal is unrelated to it. A
// literal is disjoint where the value admission reader says kindRef refuses
// its value, undecided where it cannot tell, and overlapping where it admits
// it, unless a held format narrows kindInfo: then it is narrower where kindRef
// says nothing more (saysOnlyFormat), and otherwise judged by what else
// kindNode says (literalBesideDetail).
func (judge siteJudge) againstKind(typeDef ir.TypeDef, kindRef ir.TypeRef, kindNode ir.TypeDef, kindInfo valueKind) relation {
	literal, ok := typeDef.(*ir.Literal)
	if !ok {
		return relUnrelated
	}
	admission, _, _ := judge.admission.Admits(kindRef, nil, literal.Value, math.MaxInt)
	switch admission {
	case ir.AdmitsNo:
		return relDisjoint
	case ir.AdmitsUnknown:
		return relUndecided
	case ir.AdmitsYes:
	}
	if kindInfo.format == "" {
		return relOverlap
	}
	if saysOnlyFormat(kindNode) {
		return firstTypeIsNarrower
	}
	return judge.literalBesideDetail(literal, kindNode)
}

// saysOnlyFormat reports whether typeDef is a Scalar saying nothing but its
// base, a held format and bounds. A narrower type replacing it loses none of
// it, since a value it admits intersects the format and the bounds.
func saysOnlyFormat(typeDef ir.TypeDef) bool {
	scalar, ok := typeDef.(*ir.Scalar)
	return ok && scalarSaysOnlyFormat(scalar)
}

// scalarSaysOnlyFormat is saysOnlyFormat for the Scalar scalar.
func scalarSaysOnlyFormat(scalar *ir.Scalar) bool {
	_, held := heldFormat(scalar.Encoding)
	bare := *scalar
	bare.TypeCommon, bare.Base, bare.Encoding, bare.Constraints = siteless(scalar.TypeCommon), nil, nil, nil
	return held && reflect.DeepEqual(bare, ir.Scalar{})
}

// isLiteral reports whether typeDef is a Literal.
func isLiteral(typeDef ir.TypeDef) bool {
	_, ok := typeDef.(*ir.Literal)
	return ok
}

// isStructural reports whether typeDef can never be a value type under allOf
// intersection: a model, list, map or tuple. An Enum, Union or External is
// not, since a member or variant can itself be a value of the kind against it,
// nor is a base-less opaque scalar, which says nothing of its values.
func isStructural(typeDef ir.TypeDef) bool {
	switch typeDef.(type) {
	case *ir.Model, *ir.List, *ir.MapT, *ir.Tuple:
		return true
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return false
}

// instanceKind folds typeDef's kind onto the JSON instance type it describes: a
// MapT or an object literal into the Model kind, and a Tuple or a list literal
// into the List kind. One instance can satisfy a map and a struct at once, or a
// list and a tuple. Which of the two a position lowers to depends on what else
// it declares about its members (docs/ir/containers.md), not on a shape that
// could contradict the other.
func instanceKind(typeDef ir.TypeDef) ir.TypeKind {
	if literal, ok := typeDef.(*ir.Literal); ok && literal.Value.Kind == ir.ValueObject {
		return ir.KindModel
	}
	if literal, ok := typeDef.(*ir.Literal); ok && literal.Value.Kind == ir.ValueList {
		return ir.KindList
	}
	typeKind := typeDef.Kind()
	if typeKind == ir.KindMap {
		return ir.KindModel
	}
	if typeKind == ir.KindTuple {
		return ir.KindList
	}
	return typeKind
}

// hoistedAt reports whether typeDef is a hoisted node written at or under one
// of sites, where the declaration that holds it is written (declaration.sites):
// in its document, at or below its pointer. A hoisted node a $ref reached from
// elsewhere, another schema's property, a parameter's schema or a position of
// another document that happens to share the pointer, was declared apart.
func hoistedAt(typeDef ir.TypeDef, sites []ir.Provenance) bool {
	typeCommon := typeDef.Common()
	return slices.ContainsFunc(sites, func(at ir.Provenance) bool { return hoistedUnder(typeCommon, at) })
}

// hoistedUnder reports whether the node typeCommon describes is a hoisted one
// written at or under at, in at's document.
func hoistedUnder(typeCommon *ir.TypeCommon, at ir.Provenance) bool {
	return typeCommon.Anonymous && typeCommon.Provenance.Source == at.Source &&
		at.Pointer.Contains(typeCommon.Provenance.Pointer)
}

// copies relates firstRef and secondRef, two nodes held alike, by sameNodes,
// each a copy where it was hoisted at its own declaration. Two nodes keeping a
// reference, a copy or two declared apart, are one type, or one gives way to
// the other, only where the two admit alike, each read where it is written
// (FieldDeclarationContext.DeclarationsAdmitAlike): elsewhere a $ref spelled
// alike may name another schema, so nothing shows whether they share a value.
func (d declarationSites) copies(registry registryReader, firstRef ir.TypeRef, firstType ir.TypeDef,
	secondRef ir.TypeRef, secondType ir.TypeDef, depth int,
) relation {
	keeps := keepsReference(firstType) || keepsReference(secondType)
	if keeps && !d.walk.DeclarationsAdmitAlike(firstType.Common().Provenance, secondType.Common().Provenance) {
		return relUndecided
	}
	firstNull, _ := registry.nullAdmission(firstRef, depth)
	secondNull, _ := registry.nullAdmission(secondRef, depth)
	return sameNodes(firstNull, secondNull, hoistedAt(firstType, d.written[0]), hoistedAt(secondType, d.written[1]))
}

// alikeInValues relates firstRef and secondRef, two nodes an answer on their
// values and detail holds the same: copies, but where the two keep entries
// apart, each saying nothing beside the other (judgedAgainst), one type
// neither a copy of the other, so a node built of both holds what each keeps.
func (d declarationSites) alikeInValues(registry registryReader, firstRef ir.TypeRef, firstType ir.TypeDef,
	secondRef ir.TypeRef, secondType ir.TypeDef, depth int,
) relation {
	rel := d.copies(registry, firstRef, firstType, secondRef, secondType, depth)
	if rel == relUndecided || sameKeptEntries(firstType, secondType) {
		return rel
	}
	firstNull, _ := registry.nullAdmission(firstRef, depth)
	secondNull, _ := registry.nullAdmission(secondRef, depth)
	return byNull(firstNull, secondNull)
}

// sameKeptEntries reports whether first and second keep alike what an answer
// on values reads under Unmodeled (judgedEntries), wherever each was written.
func sameKeptEntries(first, second ir.TypeDef) bool {
	firstCommon, secondCommon := siteless(*first.Common()), siteless(*second.Common())
	return reflect.DeepEqual(judgedEntries(firstCommon.Unmodeled), judgedEntries(secondCommon.Unmodeled))
}

// keepsReference reports whether typeDef keeps a reference under Unmodeled
// (annotation.WritesReference), the one text of a node a base reads: what else
// it holds names nodes by ID, each resolved where it was written, and the nodes
// it names are judged as copies in turn.
func keepsReference(typeDef ir.TypeDef) bool {
	for _, entry := range typeDef.Common().Unmodeled {
		if annotation.WritesReference(entry.Value) {
			return true
		}
	}
	return false
}

// sameNodes judges two nodes sameNode holds equal, so admitting the same
// values. A node declared elsewhere, a component or one a $ref reached, is
// chosen over a hoisted copy of itself in either order. Two hoisted copies are
// one type, and so are two such nodes declared apart: the field names the least
// (position.represents), and a declaration naming the other is kept verbatim
// (foldReports.apart).
func sameNodes(firstAdmitsNull, secondAdmitsNull, firstHoisted, secondHoisted bool) relation {
	switch {
	case firstHoisted == secondHoisted:
		return byNull(firstAdmitsNull, secondAdmitsNull)
	case secondHoisted:
		return firstTypeIsNarrower
	default:
		return secondTypeIsNarrower
	}
}

// sameNode reports whether first and second are two Literal, Enum, Scalar, List
// or MapT nodes equal but for what names their site and what says nothing of
// their values (unjudgedCommon), and their members' IDs: one declaration
// written twice, hoisted to two nodes, or two declarations saying one thing of
// their values.
func sameNode(first, second ir.TypeDef) bool {
	switch typed := first.(type) {
	case *ir.Literal, *ir.Scalar, *ir.List, *ir.MapT:
		return sameBesideCommon(typed, second)
	case *ir.Enum:
		enum, ok := second.(*ir.Enum)
		return ok && sameEnum(*typed, *enum)
	case *ir.Primitive, *ir.Model, *ir.Union, *ir.Tuple, *ir.External, *ir.Any:
	default:
	}
	return false
}

// sameBesideCommon reports whether first and second are nodes of one kind equal
// but for what their TypeCommon says beside their values (unjudgedCommon): its
// site, its docs, its examples, and its kept use-bound keywords. It reads
// copies, writing to neither node.
func sameBesideCommon(first, second ir.TypeDef) bool {
	firstValue, secondValue := reflect.ValueOf(first), reflect.ValueOf(second)
	if firstValue.Type() != secondValue.Type() {
		return false
	}
	firstCopy := reflect.New(firstValue.Type().Elem()).Elem()
	secondCopy := reflect.New(secondValue.Type().Elem()).Elem()
	firstCopy.Set(firstValue.Elem())
	secondCopy.Set(secondValue.Elem())
	firstCopy.FieldByName("TypeCommon").Set(reflect.ValueOf(unjudgedCommon(*first.Common())))
	secondCopy.FieldByName("TypeCommon").Set(reflect.ValueOf(unjudgedCommon(*second.Common())))
	return reflect.DeepEqual(firstCopy.Interface(), secondCopy.Interface())
}

// sameEnum compares two enums as sameNode does, members by position and bounds
// by sameBounds.
func sameEnum(first, second ir.Enum) bool {
	if !sameBounds(first.Constraints, second.Constraints) {
		return false
	}
	first.TypeCommon, second.TypeCommon = unjudgedCommon(first.TypeCommon), unjudgedCommon(second.TypeCommon)
	first.Members, second.Members = idless(first.Members), idless(second.Members)
	first.Constraints, second.Constraints = nil, nil
	return reflect.DeepEqual(first, second)
}

// unjudgedCommon returns typeCommon as a copy check reads it: siteless, with
// its docs cleared, its examples cleared (compared separately by sameExamples),
// and its kept use-bound keywords dropped (judgedEntries).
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
	copied := make(ir.Unmodeled, len(typeCommon.Unmodeled))
	for key, unmodeledEntry := range typeCommon.Unmodeled {
		unmodeledEntry.Provenance = ir.Provenance{}
		copied[key] = unmodeledEntry
	}
	typeCommon.Unmodeled = copied
	return typeCommon
}

// idless copies members with their IDs cleared.
func idless(members []ir.EnumMember) []ir.EnumMember {
	out := make([]ir.EnumMember, len(members))
	for i, enumMember := range members {
		enumMember.ID = ""
		out[i] = enumMember
	}
	return out
}

// fromTypeformat maps typeformat's answer on two kinds to a relation.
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

// isTop reports whether typeDef is the schemaless top type, a bare
// PrimitiveAny. An *ir.Any node is not: this compiler mints one only for a
// degraded lowering (an enum past its member budget, an unconvertible const),
// which represents a narrower declaration.
func isTop(typeDef ir.TypeDef) bool {
	primitive, ok := typeDef.(*ir.Primitive)
	return ok && primitive.PrimitiveKind == ir.PrimitiveAny
}

// topAt reports whether a type a judgment at depth reads as typeDef
// represents the top type: typeDef is (isTop), or is a chain of alias scalars
// ending in it that says nothing of its values. The chain's first alias may
// hold docs, a deprecation and redaction where it is a field's own type, since
// a reference carries those down to the property using it
// (docs/ir/annotations.md#what-a-reference-carries-down).
func (r registryReader) topAt(typeDef ir.TypeDef, depth int) bool {
	scalar, alias := typeDef.(*ir.Scalar)
	if !alias {
		return isTop(typeDef)
	}
	if scalar.Base == nil || !aliasAddsNothingBeyondBase(scalar) && (depth != 0 || !aliasAddsNothingBeyondItsUse(scalar)) {
		return false
	}
	top, read := r.aliasMemos.endsOnTopType.ValueFor(scalar.Base.Target)
	return read && top
}

// aliasAddsNothingBeyondBase reports whether the alias scalar holds nothing but
// its base and where it was declared.
func aliasAddsNothingBeyondBase(scalar *ir.Scalar) bool {
	return reflect.DeepEqual(bareAlias(scalar), ir.Scalar{})
}

// aliasAddsNothingBeyondItsUse reports whether the alias scalar holds nothing
// but its base, where it was declared, and what a reference carries down to
// the use naming it, its docs, deprecation and redaction
// (docs/ir/annotations.md#what-a-reference-carries-down): an alias that is a
// field's own type adds nothing a type replacing it there loses.
func aliasAddsNothingBeyondItsUse(scalar *ir.Scalar) bool {
	bare := bareAlias(scalar)
	bare.Docs, bare.Deprecation, bare.Sensitive = ir.Docs{}, nil, false
	return reflect.DeepEqual(bare, ir.Scalar{})
}

// bareAlias is a copy of scalar with no Base, and siteless.
func bareAlias(scalar *ir.Scalar) ir.Scalar {
	bare := *scalar
	bare.TypeCommon, bare.Base = siteless(scalar.TypeCommon), nil
	return bare
}

// isDegraded reports whether typeDef is an Any node. This compiler mints one
// only for a degraded lowering, so it represents a declaration the judgment
// cannot see: it is related to nothing, and a drop against it is kept.
func isDegraded(typeDef ir.TypeDef) bool {
	_, ok := typeDef.(*ir.Any)
	return ok
}

// nodeAgainstBare compares a Scalar, Enum or Literal (ref, resolved to
// typeDef, written at sites, judged at depth) against the bare primitive ref
// bare, of kind bareKind, from the node's side. An Enum overlapping the kind is
// disjoint from it where the kind refuses every member, as with no members. An
// enum or a literal behind aliases is judged by its members or its value,
// which the aliases only narrow.
func (judge siteJudge) nodeAgainstBare(ref ir.TypeRef, typeDef ir.TypeDef, sites []ir.Provenance, depth int,
	bare ir.TypeRef, bareKind ir.PrimitiveKind,
) relation {
	end := judge.unaliased(typeDef)
	bareNull, _ := judge.nullAdmission(bare, depth)
	if lit, ok := end.(*ir.Literal); ok {
		return literalAgainst(lit.Value, valueKind{primitive: bareKind}, bareNull)
	}
	if _, ok := typeDef.(*ir.Scalar); !ok {
		if _, ok = typeDef.(*ir.Enum); !ok {
			return relUnrelated
		}
	}
	kind, ok := judge.kindOf(ref)
	if !ok {
		return relUnrelated
	}
	bareKindInfo := valueKind{primitive: bareKind}
	rel := relateKinds(kind, bareKindInfo)
	if rel == relSame {
		return firstTypeIsNarrower
	}
	if _, intersects := formatIntersectionKind(judge.lookup, typeDef, bareKind); intersects {
		return relIntersect
	}
	if topRel, read := topAliasAgainstKind(judge, typeDef, kind, sites, depth, primitiveInstance(bareKind), wholeInstanceKind(bareKind)); read {
		return topRel
	}
	if rel == secondTypeIsNarrower {
		rel = relOverlap
	}
	if enum, ok := end.(*ir.Enum); ok && rel == relOverlap && noMemberMeets(enum, bareKindInfo, bareNull) {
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

// noMemberMeets reports whether kind refuses every member of enum, each judged
// by literalAgainst: vacuously true for an enum with no members, and false
// where the kind has no judge, as bytes has none.
func noMemberMeets(enum *ir.Enum, kind valueKind, nullable bool) bool {
	for _, enumMember := range enum.Members {
		if literalAgainst(enumMember.Value, kind, nullable) != relDisjoint {
			return false
		}
	}
	return true
}

// enumMisses reports whether typeDef is an Enum no member of which kind admits,
// judging each member as literalAgainst does: an enum with no members is
// vacuously disjoint, and a kind with no judge refuses nothing.
func enumMisses(typeDef ir.TypeDef, kind valueKind, nullable bool) bool {
	enum, isEnum := typeDef.(*ir.Enum)
	return isEnum && noMemberMeets(enum, kind, nullable)
}

// extras is what a list, map or tuple node holds beyond its members: its
// bounds, its encoding, and its TypeCommon, which detailOf reads but where it
// was declared. A node chosen for two then loses nothing either holds, a
// deprecation or XML hints included. Kinds is the JSON instance kinds the
// node's values are, beside which what the other node keeps may say nothing
// (judgedAgainst).
type extras struct {
	Constraints *ir.Constraints
	Encoding    *ir.Encoding
	Common      ir.TypeCommon
	Kinds       typeformat.JSONInstanceKinds
}

// boundedNodes compares two nodes of a kind that holds bounds: two Scalars of
// one base and encoding by their bounds and what else they say (scalars), two
// lists or two maps with an equal key by their element or value, recursively,
// and two tuples position by position. Only a field's own tuples compare: every
// other node has one member to follow, while a tuple has one per position, and
// $refs to a sibling position add width at no cost in document size, so tuples
// nested to depth d would cost width^d.
func (judge typeJudge) boundedNodes(firstType, secondType ir.TypeDef, depth int) relation {
	switch first := firstType.(type) {
	case *ir.Scalar:
		second, ok := secondType.(*ir.Scalar)
		if !ok {
			return relUnrelated
		}
		return judge.scalars(first, second)
	case *ir.List:
		second, ok := secondType.(*ir.List)
		if !ok {
			return relUnrelated
		}
		return judge.contained(first.ElementType, second.ElementType,
			extras{Common: first.TypeCommon, Constraints: first.Constraints, Encoding: first.Encoding, Kinds: typeformat.InstanceArray},
			extras{Common: second.TypeCommon, Constraints: second.Constraints, Encoding: second.Encoding, Kinds: typeformat.InstanceArray}, depth)
	case *ir.MapT:
		second, ok := secondType.(*ir.MapT)
		if !ok || !reflect.DeepEqual(first.Key, second.Key) {
			return relUnrelated
		}
		return judge.contained(first.Value, second.Value,
			extras{Common: first.TypeCommon, Constraints: first.Constraints, Kinds: typeformat.InstanceObject},
			extras{Common: second.TypeCommon, Constraints: second.Constraints, Kinds: typeformat.InstanceObject}, depth)
	case *ir.Tuple:
		second, ok := secondType.(*ir.Tuple)
		if !ok || depth > 0 {
			return relUnrelated
		}
		return judge.tuples(first, second, depth)
	case *ir.Primitive, *ir.Model, *ir.Union, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return relUnrelated
}

// scalars relates two Scalars of one base and encoding by their bounds and what
// else they say (relationOfValues). Two of one set of values that say the rest
// differently are left unrelated, for classify to judge by their kinds, as are
// two of different bases or encodings.
func (judge siteJudge) scalars(first, second *ir.Scalar) relation {
	if !reflect.DeepEqual(first.Base, second.Base) || !reflect.DeepEqual(first.Encoding, second.Encoding) {
		return relUnrelated
	}
	values := boundsSubsumption(first.Constraints, second.Constraints)
	kinds := judge.scalarKinds(first)
	firstCommon, secondCommon := first.TypeCommon, second.TypeCommon
	if kinds&typeformat.InstanceString != 0 {
		var firstLengths, secondLengths ir.Unmodeled
		firstLengths, firstCommon.Unmodeled = splitKeptLengths(first.Unmodeled)
		secondLengths, secondCommon.Unmodeled = splitKeptLengths(second.Unmodeled)
		values = values.and(keptLengthsHolding(firstLengths, secondLengths))
	}
	detail := detailOf(judge.sites.walk, extras{Common: firstCommon, Kinds: kinds}, extras{Common: secondCommon, Kinds: kinds})
	if values == bothSubsume && detail.besideNotes != bothSubsume {
		return relUnrelated
	}
	return relationOfValues(values, detail)
}

// boundsSubsumption is the holding of two nodes' bounds (boundsRelation).
func boundsSubsumption(first, second *ir.Constraints) subsumption {
	combined, _ := subsumptionOf(boundsRelation(first, second))
	return combined
}

// tuples compares two tuples position by position, and what may follow the
// last, as contained compares two lists' elements: unrelated where their
// lengths differ, one alone admits more, or a position holds neither of the
// other's, and otherwise by relationOfValues over every position, their bounds
// and what else they say.
func (judge typeJudge) tuples(first, second *ir.Tuple, depth int) relation {
	if len(first.ElementTypes) != len(second.ElementTypes) || (first.Rest == nil) != (second.Rest == nil) {
		return relUnrelated
	}
	values := boundsSubsumption(first.Constraints, second.Constraints)
	for i := range first.ElementTypes {
		holding, ok := judge.memberSubsumption(first.ElementTypes[i], second.ElementTypes[i],
			judge.relateAt(first.ElementTypes[i], second.ElementTypes[i], depth+1), depth+1)
		if !ok {
			return relUnrelated
		}
		values = values.and(holding)
	}
	if first.Rest != nil {
		holding, ok := judge.memberSubsumption(*first.Rest, *second.Rest,
			judge.relateAt(*first.Rest, *second.Rest, depth+1), depth+1)
		if !ok {
			return relUnrelated
		}
		values = values.and(holding)
	}
	return relationOfValues(values, detailOf(judge.sites.walk,
		extras{Common: first.TypeCommon, Kinds: typeformat.InstanceArray},
		extras{Common: second.TypeCommon, Kinds: typeformat.InstanceArray}))
}

// memberSubsumption is the holding of firstRef and secondRef, two members of
// containers judged rel against each other, null included, and false where
// neither holds the other and the fold builds no member of the two: two members
// that intersect are built into one, and two that compose, as two models or a
// model beside a map or a union do (composedBeside), are composed.
func (judge typeJudge) memberSubsumption(firstRef, secondRef ir.TypeRef, rel relation, depth int) (subsumption, bool) {
	combined, ok := subsumptionOf(rel)
	if !ok && judge.composedBeside(firstRef, secondRef) {
		combined, ok = subsumption{}, true
	}
	firstNull, _ := judge.nullAdmission(firstRef, depth)
	secondNull, _ := judge.nullAdmission(secondRef, depth)
	return combined.and(nullSubsumption(firstNull, secondNull)), ok
}

// composedBeside reports whether the fold composes firstRef and secondRef
// beside each other: each a model, a map or a union, and one of them a model
// (position.composition).
func (r registryReader) composedBeside(firstRef, secondRef ir.TypeRef) bool {
	firstNode, firstOK := r.composable(firstRef)
	secondNode, secondOK := r.composable(secondRef)
	_, firstIsModel := firstNode.(*ir.Model)
	_, secondIsModel := secondNode.(*ir.Model)
	return firstOK && secondOK && (firstIsModel || secondIsModel)
}

// contained is the answer on two containers whose members are firstElement and
// secondElement: relationOfValues over their members, null included, their
// bounds and what else they say. Disjoint members still overlap in a shared
// value: the empty container, or a null both members admit. Members neither
// holding the other nor built into one keep the answer on them.
func (judge typeJudge) contained(firstElement, secondElement ir.TypeRef, firstExtras, secondExtras extras, depth int) relation {
	rel := judge.relateAt(firstElement, secondElement, depth+1)
	if rel == relDisjoint {
		firstNull, _ := judge.nullAdmission(firstElement, depth+1)
		secondNull, _ := judge.nullAdmission(secondElement, depth+1)
		if firstNull && secondNull || admitsEmpty(firstExtras) && admitsEmpty(secondExtras) {
			// An empty list or map, or one of nulls where both members admit null, is a
			// value of both, so disjoint members overlap.
			return relOverlap
		}
	}
	memberHolding, ok := judge.memberSubsumption(firstElement, secondElement, rel, depth+1)
	if !ok {
		return rel
	}
	values := memberHolding.and(boundsSubsumption(firstExtras.Constraints, secondExtras.Constraints))
	return relationOfValues(values, detailOf(judge.sites.walk, firstExtras, secondExtras))
}

// admitsEmpty reports whether a container with detail admits the empty one:
// true when detail.Constraints is nil or holds neither MinItems nor
// MinProperties above zero.
func admitsEmpty(detail extras) bool {
	constraints := detail.Constraints
	if constraints == nil {
		return true
	}
	return (constraints.MinItems == nil || *constraints.MinItems <= 0) && (constraints.MinProperties == nil || *constraints.MinProperties <= 0)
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

// admits judges whether value is a value of kind: of its held format where it
// has one, which narrows string (kindOf), and otherwise of its primitive kind
// (ir.PrimitiveAdmits). It answers unknown where kind has no judge: bytes has
// none, and neither has a kind an encoding leaves unjudged.
func (kind valueKind) admits(value ir.Value) ir.Admission {
	switch {
	case kind.unjudged:
		return ir.AdmitsUnknown
	case kind.format == "":
		return ir.PrimitiveAdmits(kind.primitive, value)
	default:
		inFormat, _ := admitsFormat(kind.format, value)
		return ir.AdmissionOf(inFormat)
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
func relateKinds(first, second valueKind) relation {
	switch {
	case first.format != "":
		return formatAgainst(first.format, second)
	case second.format != "":
		return formatAgainst(second.format, first).flipped()
	default:
		return fromTypeformat(typeformat.Relate(first.primitive, second.primitive))
	}
}

// formatAgainst relates format, a held format, to the kind kindInfo, from
// format's side, as typeformat.Relate relates one string format to another
// kind: the same as itself, within string and the top, an overlap with bytes,
// which octets may spell, and disjoint from any other kind, a string format or
// another family, since no string satisfies two formats' grammars
// (TestAdmitsFormat_SharesNoStringWithAKind).
func formatAgainst(format string, kindInfo valueKind) relation {
	switch {
	case kindInfo.format == format:
		return relSame
	case kindInfo.format == "" && (kindInfo.primitive == ir.PrimitiveString || kindInfo.primitive == ir.PrimitiveAny):
		return firstTypeIsNarrower
	case kindInfo.format == "" && kindInfo.primitive == ir.PrimitiveBytes:
		return relOverlap
	default:
		return relDisjoint
	}
}

// kindOf follows ref through the registry to the kind its values are read as
// (valueKind), reporting false when the target does not end in a single
// primitive kind (a model, union, list, tuple, literal, external, or a
// base-less opaque scalar). A Scalar leads to the type its values travel as
// (travelsAs), and the first Encoding met decides how the kind reached is
// read. Each type a walk passes is read once a run. An Enum resolves via its
// ValueType (docs/ir/enums.md); a Literal is left unresolved, as a ValueNumber
// literal spans integer, number, float and decimal.
func (r registryReader) kindOf(ref ir.TypeRef) (valueKind, bool) {
	walkEnd := r.aliasMemos.kindAt(ref.Target)
	end := kindWalkEndAtEnd(r.lookup, walkEnd.end)
	switch {
	case !end.read:
		return valueKind{}, false
	case end.isEnum:
		return valueKind{primitive: end.primitive}, true
	default:
		return kindUnder(walkEnd.encoding, end.primitive), true
	}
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

// sameValue reports whether first and second are one JSON value: ir spells them
// alike (ir.CanonicalValueSpelling), so a number compares by magnitude, 1 and
// 1.0 being one, and an object by its members whatever their order. A value ir
// cannot spell compares deeply.
func sameValue(first, second ir.Value) bool {
	firstKey, firstOK := ir.CanonicalValueSpelling(first)
	secondKey, secondOK := ir.CanonicalValueSpelling(second)
	if firstOK && secondOK {
		return firstKey == secondKey
	}
	return reflect.DeepEqual(first, second)
}

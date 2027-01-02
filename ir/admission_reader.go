// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "github.com/dexpace/morphic/stronglyconnected"

// FormatChecker answers what ir cannot read, in the terms of the
// source format the IR was compiled from: an encoding names a format ir holds
// no grammar of, and a kept unimplemented entry a keyword ir has no field for
// (docs/ir/values.md#admission-answers).
type FormatChecker interface {
	// CheckEncoding judges value against an encoding ir does not read.
	CheckEncoding(encoding *Encoding, value Value) MatchResult
	// CheckUnmodeled judges value against an unimplemented Unmodeled
	// entry a node keeps.
	CheckUnmodeled(key string, entry UnmodeledEntry, value Value) MatchResult
}

// maxAdmitsDepth bounds how deep into a value a [ValueChecker]
// judges, its one recursion: a member or an element nested deeper answers
// unknown.
const maxAdmitsDepth = 64

// ValueChecker judges values against the types one lookup finds, each
// answer a [MatchResult] (docs/ir/values.md#admission-answers). It reads each
// node, alias chain, model composition, union's variants and enum's members
// once for its life, so a change to one it has read goes unread: a caller
// whose types change between calls judges each span of them through its own
// (WithoutModelCache). A nil or zero value behaves like one over an empty registry. It is
// not safe for concurrent use, nor are two checkers WithoutModelCache relates.
type ValueChecker struct {
	lookup        TypeLookup
	aliasChains   *AliasChainIndex
	sourceFormats FormatChecker
	// chains holds what each alias chain adds to the type it ends on.
	chains *AliasChainValues[*aliasChainFacts]
	// enums holds each enum's members as a value is looked up among them, by
	// node: a caller changes no enum's members once it is built.
	enums map[*Enum]*enumMembers
	// patterns caches compiled regular expressions across judgments.
	patterns *PatternCache
	modelCache
}

// modelCache is what a [ValueChecker] has read of the nodes its lookup finds,
// but for alias chains and enums' members: what WithoutModelCache drops.
type modelCache struct {
	// propertyCounts reads the property counts of each model's composition
	// through the lookup, so it lives as long as the models it reads.
	propertyCounts *PropertyCountBounds
	// nodes holds each node the reader has read, nil where the lookup found
	// none; compositionSearch and flatteningSearch close the components
	// modelCompositions and modelFlattenings hold SCC-memoized facts of, per
	// model; memberDeclarations caches property declarations per (SCC, wire
	// name) up to maxMemberDeclarationCache; propertyMinRank tracks the lowest
	// topologicalRank declaring each wire name; chainPropertyDeclarers lists
	// the components declaring a wire name on each single-parent chain; unions
	// holds each union's variant edges (unionEdges).
	nodes                  map[TypeID]TypeDef
	compositionSearch      *stronglyconnected.Search[TypeID]
	modelCompositions      map[TypeID]*modelCompositionFacts
	flatteningSearch       *stronglyconnected.Search[TypeID]
	modelFlattenings       map[TypeID]*modelFlatteningFacts
	memberDeclarations     map[memberDeclarationKey]*factNode[*Property]
	propertyMinRank        map[string]int
	chainPropertyDeclarers map[memberDeclarationKey][]*modelFlatteningFacts
	unions                 map[TypeID][]admissionEdge
	nextFlatteningRank     int
}

// NewValueChecker returns a checker over the types lookup finds, reading
// alias chains through aliasChains (built over lookup when nil), asking
// sourceFormats (optional) what ir cannot read, and caching regexes in patterns
// (built with [DefaultPatternCompileBudget] when nil).
func NewValueChecker(lookup TypeLookup, aliasChains *AliasChainIndex,
	sourceFormats FormatChecker, patterns *PatternCache) *ValueChecker {
	if aliasChains == nil {
		aliasChains = NewAliasChainIndex(lookup)
	}
	if patterns == nil {
		patterns = NewPatternCache(DefaultPatternCompileBudget)
	}
	reader := &ValueChecker{
		lookup:        lookup,
		aliasChains:   aliasChains,
		sourceFormats: sourceFormats,
		chains:        NewAliasChainValues[*aliasChainFacts](aliasChains, aliasChainFactsStep{}),
		enums:         map[*Enum]*enumMembers{},
		patterns:      patterns,
	}
	reader.modelCache = newModelCache(reader)
	return reader
}

// newModelCache returns the cache of a reader that has read no node and no
// model.
func newModelCache(reader *ValueChecker) modelCache {
	compositions := &modelComponents{reader: reader, target: composedPart, closeComponent: reader.closeCompositionComponent}
	flattenings := &modelComponents{reader: reader, target: entry, closeComponent: reader.closeFlatteningComponent}
	return modelCache{
		propertyCounts:         NewPropertyCountBounds(reader.cachedLookup, reader.aliasChains),
		nodes:                  map[TypeID]TypeDef{},
		compositionSearch:      stronglyconnected.NewSearch[TypeID](compositions),
		modelCompositions:      map[TypeID]*modelCompositionFacts{},
		flatteningSearch:       stronglyconnected.NewSearch[TypeID](flattenings),
		modelFlattenings:       map[TypeID]*modelFlatteningFacts{},
		memberDeclarations:     map[memberDeclarationKey]*factNode[*Property]{},
		propertyMinRank:        map[string]int{},
		chainPropertyDeclarers: map[memberDeclarationKey][]*modelFlatteningFacts{},
		unions:                 map[TypeID][]admissionEdge{},
	}
}

// WithoutModelCache returns a checker over the same types that has read no node and no
// model, for the next span of calls of a caller whose models change between
// spans. It shares what reader holds of alias chains, enums' members and
// patterns, which settling no model changes.
func (reader *ValueChecker) WithoutModelCache() *ValueChecker {
	if reader == nil || reader.patterns == nil {
		return NewValueChecker(nil, nil, nil, nil)
	}
	fresh := *reader
	fresh.modelCache = newModelCache(&fresh)
	return &fresh
}

// CheckConstraints judges value against constraints alone, reusing reader's
// [PatternCache] when constructed via [NewValueChecker].
func (reader *ValueChecker) CheckConstraints(constraints *Constraints, value Value) MatchResult {
	return constraintsAnswer(constraints, &value, 0, reader.patternCache(), nil).admission
}

// patternCache returns reader's pattern cache, nil for a nil reader.
func (reader *ValueChecker) patternCache() *PatternCache {
	if reader == nil {
		return nil
	}
	return reader.patterns
}

// CheckConstraintsWithin judges value against constraints alone in at most
// limit judgments, reusing reader's [PatternCache] and charging pattern match
// work and UniqueItems canonicalization against limit. spent is the judgments
// taken, and ok is false when limit was exceeded.
func (reader *ValueChecker) CheckConstraintsWithin(constraints *Constraints, value Value,
	limit int) (admission MatchResult, spent int, ok bool) {
	if limit <= 0 {
		return MatchUnknown, 0, false
	}
	judgmentsLeft := limit
	judged := constraintsAnswer(constraints, &value, 0, reader.patternCache(), &judgmentsLeft)
	if judgmentsLeft < 0 {
		return MatchUnknown, limit, false
	}
	return judged.admission, limit - judgmentsLeft, true
}

// Check judges value at a position typed ref with optional own bounds in at
// most limit judgments, charging types judged, object fields/closures checked,
// canonicalized UniqueItems nodes, and pattern match work identically across
// cached and uncached lookups. spent is the judgments taken, and ok is false
// when limit was exceeded.
func (reader *ValueChecker) Check(ref TypeRef, own *Constraints, value Value,
	limit int) (admission MatchResult, spent int, ok bool) {
	if limit <= 0 {
		if limit == 0 && value.Kind == ValueNull && ref.Nullable {
			return MatchValid, 0, true
		}
		return MatchUnknown, 0, false
	}
	judgmentsLeft := limit
	judged, leaf := reader.judgeLeaf(ref, &value, &judgmentsLeft)
	if !leaf {
		judged, judgmentsLeft = reader.judgeWhole(ref, value, limit)
	}
	if judgmentsLeft < 0 {
		return MatchUnknown, limit, false
	}
	judged = judged.and(constraintsAnswer(own, &value, 0, reader.patternCache(), &judgmentsLeft))
	if judgmentsLeft < 0 {
		return MatchUnknown, limit, false
	}
	return judged.admission, limit - judgmentsLeft, true
}

// judgeLeaf judges value against the type ref names where its alias chain
// ends on a leaf (isLeafNode), which no walk of the value's nodes needs,
// taking one judgment for the leaf, and reports false for any other type. It
// allocates nothing on warm calls except what Go's regexp takes to match.
func (reader *ValueChecker) judgeLeaf(ref TypeRef, value *Value, judgmentsLeft *int) (judged admissionAnswer, leaf bool) {
	if value.Kind == ValueNull && ref.Nullable {
		return admitted(), true
	}
	if reader == nil || reader.lookup == nil {
		return undecided(), true
	}
	facts, held := reader.chains.ValueFor(ref.Target)
	if !held {
		return undecided(), true
	}
	end, _ := reader.aliasChains.End(ref.Target)
	node := reader.nodeOf(end)
	if !isLeafNode(node) {
		return admissionAnswer{}, false
	}
	*judgmentsLeft--
	chainAnswer := facts.judge(reader, value, 0, judgmentsLeft)
	if *judgmentsLeft < 0 {
		return undecided(), true
	}
	return chainAnswer.and(reader.leafAnswer(node, value, 0, judgmentsLeft)), true
}

// judgeWhole judges value against the type ref names by a walk of the
// value's nodes in at most limit judgments, holding what the walk settles for
// this call alone, and returns the judgments left, negative where it needed
// more.
func (reader *ValueChecker) judgeWhole(ref TypeRef, value Value, limit int) (admissionAnswer, int) {
	call := admissionCall{reader: reader, memo: map[admissionKey]admissionAnswer{}, judgmentsLeft: limit}
	judged := call.judgeRef(ref, &value, 0)
	return judged, call.judgmentsLeft
}

// nodeOf returns the node the lookup finds at id, reading it once for the
// reader's life, nil where there is none.
func (reader *ValueChecker) nodeOf(id TypeID) TypeDef {
	if typeDef, read := reader.nodes[id]; read {
		return typeDef
	}
	typeDef := reader.read(id)
	reader.nodes[id] = typeDef
	return typeDef
}

// read returns the node the lookup finds at id, nil where there is none,
// holding it nowhere.
func (reader *ValueChecker) read(id TypeID) TypeDef {
	typeDef, held := reader.lookup(id)
	if !held || IsNilTypeDef(typeDef) {
		return nil
	}
	return typeDef
}

// cachedLookup is nodeOf in the form a flattening or property-count reader
// reads.
func (reader *ValueChecker) cachedLookup(id TypeID) (TypeDef, bool) {
	typeDef := reader.nodeOf(id)
	return typeDef, typeDef != nil
}

// admissionKey is one type judged against one node of the value a Check
// call judges.
type admissionKey struct {
	value *Value
	id    TypeID
}

// admissionCall is one Check call's state: the answers its walks have
// settled, by type and value node, so a type reached by two paths is judged
// once against each node, and the judgments it may still take.
type admissionCall struct {
	reader *ValueChecker
	memo   map[admissionKey]admissionAnswer
	// judgmentsLeft is the judgments the call may still take, negative once it
	// needed one past them.
	judgmentsLeft int
}

// take spends one judgment, and reports false where none was left.
func (call *admissionCall) take() bool {
	call.judgmentsLeft--
	return call.judgmentsLeft >= 0
}

// judgeRef judges the value node value, depth levels into the value, against
// the type ref names.
func (call *admissionCall) judgeRef(ref TypeRef, value *Value, depth int) admissionAnswer {
	judged, end, endLeftToJudge := call.throughChain(ref, value, depth)
	if !endLeftToJudge {
		return judged
	}
	return judged.and(call.judgeNode(end, value, depth))
}

// throughChain judges what ref and its alias chain decide of value, and
// returns the type the chain ends on and whether that type is left to judge.
// The top type, at the end, admits null whatever ref says.
func (call *admissionCall) throughChain(ref TypeRef, value *Value, depth int) (admissionAnswer, TypeID, bool) {
	if depth > maxAdmitsDepth {
		return undecided(), "", false
	}
	if value.Kind == ValueNull && ref.Nullable {
		return admitted(), "", false
	}
	facts, held := call.reader.chains.ValueFor(ref.Target)
	if !held {
		return undecided(), "", false
	}
	end, _ := call.reader.aliasChains.End(ref.Target)
	return facts.judge(call.reader, value, depth, &call.judgmentsLeft), end, true
}

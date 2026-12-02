// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "math"

// SourceFormatAdmissions answers what ir cannot read, in the terms of the
// source format the IR was compiled from: an encoding names a format ir holds
// no grammar of, and a kept no_ir_home entry a keyword ir has no field for
// (docs/ir/values.md#admission-answers).
type SourceFormatAdmissions interface {
	// AdmitsUnderEncoding judges value against an encoding ir does not read.
	AdmitsUnderEncoding(encoding *Encoding, value Value) Admission
	// AdmitsUnderUnmodeledEntry judges value against a no_ir_home Unmodeled
	// entry a node keeps.
	AdmitsUnderUnmodeledEntry(key string, entry UnmodeledEntry, value Value) Admission
}

// maxAdmitsDepth bounds how deep into a value a [ValueAdmissionReader]
// judges, its one recursion: a member or an element nested deeper answers
// unknown.
const maxAdmitsDepth = 64

// ValueAdmissionReader judges values against the types one lookup finds, each
// answer an [Admission] (docs/ir/values.md#admission-answers). It reads each
// node, alias chain, model composition, union's variants and enum's members
// once for its life, so a change to one it has read goes unread: a caller
// whose types change between calls judges each span of them through its own
// (Fresh). It is not safe for concurrent use, nor are two readers Fresh
// relates, as an [AliasChainIndex] is not.
type ValueAdmissionReader struct {
	node          func(TypeID) (TypeDef, bool)
	aliasChains   *AliasChainIndex
	sourceFormats SourceFormatAdmissions
	// chains holds what each alias chain adds to the type it ends on.
	chains *AliasChainAnswers[*aliasChainFacts]
	// propertyCounts reads the property counts of each model's composition
	// through the lookup, so it lives as long as the models it reads.
	propertyCounts *PropertyCountBounds
	// nodes holds each node the reader has read, nil where the lookup found
	// none, models what each model judged reads of its composition, and
	// unions the edges to each union's variants (unionEdges).
	nodes  map[TypeID]TypeDef
	models map[TypeID]*modelFacts
	unions map[TypeID][]admissionEdge
	// enums holds each enum's members as a value is looked up among them, by
	// node: a caller changes no enum's members once it is built.
	enums map[*Enum]*enumMembers
	// patterns holds each pattern the reader has read.
	patterns patternMatchers
}

// NewValueAdmissionReader returns a reader over the types node finds, reading
// alias chains through aliasChains, an index over the same types, and asking
// sourceFormats, which may be nil, what ir cannot read. Where it is nil, what
// it would be asked answers unknown.
func NewValueAdmissionReader(node func(TypeID) (TypeDef, bool), aliasChains *AliasChainIndex,
	sourceFormats SourceFormatAdmissions) *ValueAdmissionReader {
	reader := &ValueAdmissionReader{node: node, aliasChains: aliasChains, sourceFormats: sourceFormats,
		nodes: map[TypeID]TypeDef{}, models: map[TypeID]*modelFacts{}, unions: map[TypeID][]admissionEdge{},
		enums: map[*Enum]*enumMembers{}, patterns: patternMatchers{}}
	reader.chains = NewAliasChainAnswers(aliasChains,
		func(TypeID, TypeDef) *aliasChainFacts { return &aliasChainFacts{} }, addAliasFacts)
	reader.propertyCounts = NewPropertyCountBounds(reader.lookup, aliasChains)
	return reader
}

// Fresh returns a reader over the same types that has read no node and no
// model, for the next span of calls of a caller whose models change between
// spans, as a compiler's do while it settles their members. It shares what
// reader holds of alias chains, enums' members and patterns, which settling no
// model changes.
func (reader *ValueAdmissionReader) Fresh() *ValueAdmissionReader {
	fresh := &ValueAdmissionReader{node: reader.node, aliasChains: reader.aliasChains, sourceFormats: reader.sourceFormats,
		chains: reader.chains, nodes: map[TypeID]TypeDef{}, models: map[TypeID]*modelFacts{},
		unions: map[TypeID][]admissionEdge{}, enums: reader.enums, patterns: reader.patterns}
	fresh.propertyCounts = NewPropertyCountBounds(fresh.lookup, fresh.aliasChains)
	return fresh
}

// Admits judges value against the type ref names. Null is read from ref and
// from a union's variant, never from a Base on an alias chain, and the top
// type a chain ends on admits it whatever ref says.
func (reader *ValueAdmissionReader) Admits(ref TypeRef, value Value) Admission {
	return reader.AdmitsAtPosition(ref, nil, value)
}

// AdmitsAtPosition judges value at a position typed ref that declares the
// bounds own beside its type, nil where it declares none: against the type,
// as Admits does, and against own, each bound binding a value of its kind
// (ConstraintsAdmit).
func (reader *ValueAdmissionReader) AdmitsAtPosition(ref TypeRef, own *Constraints, value Value) Admission {
	admission, _, _ := reader.AdmitsAtPositionWithin(ref, own, value, math.MaxInt)
	return admission
}

// AdmitsAtPositionWithin answers AdmitsAtPosition in at most limit
// judgments, one for each type judged against one node of value and one for
// each pattern the reader reads for the first time. spent is the judgments it
// took, and ok is false where it needed more than limit and stopped,
// answering unknown.
func (reader *ValueAdmissionReader) AdmitsAtPositionWithin(ref TypeRef, own *Constraints, value Value,
	limit int) (admission Admission, spent int, ok bool) {
	limit = max(limit, 0)
	patternsRead := len(reader.patterns)
	judged, took, leaf := reader.judgeLeaf(ref, &value)
	judgmentsLeft := limit - took
	if !leaf {
		judged, judgmentsLeft = reader.judgeWhole(ref, value, limit)
	}
	judged = judged.and(constraintsAnswer(own, &value, 0, reader.patterns))
	judgmentsLeft -= len(reader.patterns) - patternsRead
	if judgmentsLeft < 0 {
		return AdmitsUnknown, limit, false
	}
	return judged.admission, limit - judgmentsLeft, true
}

// judgeLeaf judges value against the type ref names where its alias chain
// ends on a leaf (leafAnswer), which no walk of the value's nodes needs,
// taking one judgment where it judges that type, and reports false for any
// other type. It keeps no state of its own, so it allocates nothing but an
// enum's members and a pattern's matcher, each read once a reader, and what
// Go's regexp takes to match.
func (reader *ValueAdmissionReader) judgeLeaf(ref TypeRef, value *Value) (judged admissionAnswer, took int, leaf bool) {
	if value.Kind == ValueNull && ref.Nullable {
		return admitted(), 0, true
	}
	facts, held := reader.chains.AnswerFor(ref.Target)
	if !held {
		return undecided(), 0, true
	}
	end, _ := reader.aliasChains.End(ref.Target)
	node := reader.nodeOf(end)
	if node == nil {
		return admissionAnswer{}, 0, false
	}
	local, leaf := reader.leafAnswer(node, value, 0)
	if !leaf {
		return admissionAnswer{}, 0, false
	}
	return facts.judge(reader, value, 0).and(local), 1, true
}

// judgeWhole judges value against the type ref names by a walk of the
// value's nodes in at most limit judgments, holding what the walk settles for
// this call alone, and returns the judgments left, negative where it needed
// more.
func (reader *ValueAdmissionReader) judgeWhole(ref TypeRef, value Value, limit int) (admissionAnswer, int) {
	call := admissionCall{reader: reader, memo: map[admissionKey]admissionAnswer{}, judgmentsLeft: limit}
	judged := call.judgeRef(ref, &value, 0)
	return judged, call.judgmentsLeft
}

// nodeOf returns the node the lookup finds at id, reading it once for the
// reader's life, nil where there is none.
func (reader *ValueAdmissionReader) nodeOf(id TypeID) TypeDef {
	if typeDef, read := reader.nodes[id]; read {
		return typeDef
	}
	typeDef := reader.read(id)
	reader.nodes[id] = typeDef
	return typeDef
}

// read returns the node the lookup finds at id, nil where there is none,
// holding it nowhere.
func (reader *ValueAdmissionReader) read(id TypeID) TypeDef {
	typeDef, held := reader.node(id)
	if !held || IsNilTypeDef(typeDef) {
		return nil
	}
	return typeDef
}

// lookup is nodeOf in the form a flattening reads.
func (reader *ValueAdmissionReader) lookup(id TypeID) (TypeDef, bool) {
	typeDef := reader.nodeOf(id)
	return typeDef, typeDef != nil
}

// admissionKey is one type judged against one node of the value an Admits
// call judges.
type admissionKey struct {
	id    TypeID
	value *Value
}

// admissionCall is one Admits call's state: the answers its walks have
// settled, by type and value node, so a type reached by two paths is judged
// once against each node, and the judgments it may still take.
type admissionCall struct {
	reader *ValueAdmissionReader
	memo   map[admissionKey]admissionAnswer
	// judgmentsLeft is the judgments the call may still take, negative once it needed
	// one past them.
	judgmentsLeft int
}

// take spends one judgment, and reports false where none was left.
func (call *admissionCall) take() bool {
	call.judgmentsLeft--
	return call.judgmentsLeft >= 0
}

// judgeRef judges the value node value, depth levels into the value, against
// the type ref names: null against ref and the top type, what an alias chain
// adds to the type it ends on, and that type.
func (call *admissionCall) judgeRef(ref TypeRef, value *Value, depth int) admissionAnswer {
	judged, end, endLeftToJudge := call.throughChain(ref, value, depth)
	if !endLeftToJudge {
		return judged
	}
	return judged.and(call.judgeNode(end, value, depth))
}

// throughChain judges what ref and its alias chain decide of value, and
// returns the type the chain ends on and true where that type is left to
// judge: not where depth passes maxAdmitsDepth, ref admits null, or the chain
// is cyclic or ends on a type the registry does not hold. The top type, at the
// end, admits null whatever ref says.
func (call *admissionCall) throughChain(ref TypeRef, value *Value, depth int) (admissionAnswer, TypeID, bool) {
	if depth > maxAdmitsDepth {
		return undecided(), "", false
	}
	if value.Kind == ValueNull && ref.Nullable {
		return admitted(), "", false
	}
	facts, held := call.reader.chains.AnswerFor(ref.Target)
	if !held {
		return undecided(), "", false
	}
	end, _ := call.reader.aliasChains.End(ref.Target)
	return facts.judge(call.reader, value, depth), end, true
}

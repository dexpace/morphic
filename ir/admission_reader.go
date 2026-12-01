// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// SourceVocabularyAdmissionReader answers what ir cannot read, in the caller's
// own vocabulary: an encoding names a format ir holds no grammar of, and a
// kept no_ir_home entry a keyword ir has no field for.
type SourceVocabularyAdmissionReader interface {
	// AdmitsUnderEncoding judges value against an encoding ir does not read.
	AdmitsUnderEncoding(encoding *Encoding, value Value) Admission
	// AdmitsUnderKeptEntry judges value against a no_ir_home entry a node keeps.
	AdmitsUnderKeptEntry(key string, entry UnmodeledEntry, value Value) Admission
}

// maxAdmitsDepth bounds how deep into a value a [ValueAdmissionReader]
// judges, its one recursion: a member or an element nested deeper answers
// unknown.
const maxAdmitsDepth = 64

// ValueAdmissionReader judges values against the types one lookup finds: yes
// only where it has read every fact the IR holds about the type that bears on
// the value, no where one of those facts refuses it, and unknown otherwise. It
// reads each alias chain's facts once for the life of the reader, and each
// node and model's composition once an Admits call, since what a model holds
// may change between calls while a compiler settles its members. It is not
// safe for concurrent use.
type ValueAdmissionReader struct {
	node             func(TypeID) (TypeDef, bool)
	aliasChains      *AliasChainIndex
	sourceVocabulary SourceVocabularyAdmissionReader
	// chains holds what each alias chain adds to the type it ends on.
	chains *AliasChainAnswers[*aliasChainFacts]
}

// NewValueAdmissionReader returns a reader over the types node finds, reading
// alias chains through aliasChains, an index over the same types, and asking
// sourceVocabulary, which may be nil, what ir cannot read. With no vocabulary,
// a yes resting on an unread fact stays a yes, but a oneOf counts it as
// unknown.
func NewValueAdmissionReader(node func(TypeID) (TypeDef, bool), aliasChains *AliasChainIndex,
	sourceVocabulary SourceVocabularyAdmissionReader) *ValueAdmissionReader {
	reader := &ValueAdmissionReader{node: node, aliasChains: aliasChains, sourceVocabulary: sourceVocabulary}
	reader.chains = NewAliasChainAnswers(aliasChains,
		func(TypeID, TypeDef) *aliasChainFacts { return &aliasChainFacts{} }, addAliasFacts)
	return reader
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
	judged, leaf := reader.judgeLeaf(ref, &value)
	if !leaf {
		judged = reader.judgeWhole(ref, value)
	}
	return judged.and(constraintsVerdict(own, &value, 0)).admission
}

// judgeLeaf judges value against the type ref names where its alias chain
// ends on a leaf (leafVerdict), which no walk of the value's nodes needs, and
// reports false for any other type. It keeps no state, so it allocates
// nothing of its own.
func (reader *ValueAdmissionReader) judgeLeaf(ref TypeRef, value *Value) (verdict, bool) {
	if value.Kind == ValueNull && ref.Nullable {
		return admitted(), true
	}
	facts, held := reader.chains.AnswerFor(ref.Target)
	if !held {
		return undecided(), true
	}
	end, _, _ := reader.aliasChains.ChainEnd(ref.Target)
	node := reader.nodeAt(end)
	if node == nil {
		return verdict{}, false
	}
	local, leaf := leafVerdict(node, reader.sourceVocabulary, value, 0)
	if !leaf {
		return verdict{}, false
	}
	return facts.judge(reader.sourceVocabulary, value, 0).and(local), true
}

// judgeWhole judges value against the type ref names by a walk of the
// value's nodes, holding what the walk reads for this call alone.
func (reader *ValueAdmissionReader) judgeWhole(ref TypeRef, value Value) verdict {
	call := admissionCall{reader: reader, memo: map[admissionKey]verdict{}, nodes: map[TypeID]TypeDef{}, models: map[TypeID]*modelFacts{}}
	return call.judgeRef(ref, &value, 0)
}

// nodeAt returns the node the lookup finds at id, nil where there is none.
func (reader *ValueAdmissionReader) nodeAt(id TypeID) TypeDef {
	typeDef, held := reader.node(id)
	if !held || IsNilTypeDef(typeDef) {
		return nil
	}
	return typeDef
}

// nodeOf returns the node at id, reading it once for the call, nil where
// there is none.
func (call *admissionCall) nodeOf(id TypeID) TypeDef {
	if typeDef, read := call.nodes[id]; read {
		return typeDef
	}
	typeDef := call.reader.nodeAt(id)
	call.nodes[id] = typeDef
	return typeDef
}

// lookup is nodeOf in the form a flattening reads.
func (call *admissionCall) lookup(id TypeID) (TypeDef, bool) {
	typeDef := call.nodeOf(id)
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
// once against each node, and the nodes and models' compositions it has read.
type admissionCall struct {
	reader *ValueAdmissionReader
	memo   map[admissionKey]verdict
	// nodes holds each node the call has read, nil where the lookup found none.
	nodes map[TypeID]TypeDef
	// models holds what each model judged reads of its composition.
	models map[TypeID]*modelFacts
}

// judgeRef judges the value node value, depth levels into the value, against
// the type ref names: null against ref and the top type, what an alias chain
// adds to the type it ends on, and that type.
func (call *admissionCall) judgeRef(ref TypeRef, value *Value, depth int) verdict {
	judged, end, open := call.throughChain(ref, value, depth)
	if !open {
		return judged
	}
	return judged.and(call.judgeNode(end, value, depth))
}

// throughChain judges what ref and its alias chain decide of value, and
// returns the type the chain ends on and true where that type is left to
// judge: not where depth passes maxAdmitsDepth, ref admits null, or the chain
// is cyclic or ends on a type the registry does not hold. The top type, at the
// end, admits null whatever ref says.
func (call *admissionCall) throughChain(ref TypeRef, value *Value, depth int) (verdict, TypeID, bool) {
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
	end, _, _ := call.reader.aliasChains.ChainEnd(ref.Target)
	return facts.judge(call.reader.sourceVocabulary, value, depth), end, true
}

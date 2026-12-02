// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "slices"

// modelFacts is what a [ValueAdmissionReader] reads of a model's composition,
// once for its life: its flattening, its members by wire name,
// and the models it composes along Base and Mixins through alias scalars, the
// model first, with what those and the aliases between them keep.
type modelFacts struct {
	flat     Flattening
	declared map[string]*FlatProperty
	// required lists the members the flattening requires, a name only a
	// Requires lists among them.
	required []string
	// composition holds the model and every model it composes, each once.
	composition []TypeID
	// aliases holds what each alias chain between them adds.
	aliases []*aliasChainFacts
	// holdsUnion reports that the composition names a union, whose variants
	// may evaluate a member no model of it declares.
	holdsUnion bool
	// holdsMap reports that the composition names a map, whose catch-all
	// evaluates every member, the map judging its value.
	holdsMap bool
}

// modelFactsOf returns the facts of the model at id, read once for the
// reader's life.
func (reader *ValueAdmissionReader) modelFactsOf(id TypeID) *modelFacts {
	if facts, read := reader.models[id]; read {
		return facts
	}
	facts := &modelFacts{flat: flattenedPropertiesOver(reader.lookup, reader.aliasChains, id), declared: map[string]*FlatProperty{}}
	for i := range facts.flat.Properties {
		member := &facts.flat.Properties[i]
		facts.declared[member.Property.EffectiveWireName()] = member
		if member.Required {
			facts.required = append(facts.required, member.Property.EffectiveWireName())
		}
	}
	facts.required = append(facts.required, facts.flat.Undeclared...)
	seen := map[TypeID]bool{id: true}
	for queue := []TypeID{id}; len(queue) > 0; queue = queue[1:] {
		facts.composition = append(facts.composition, queue[0])
		model, _ := reader.nodeOf(queue[0]).(*Model)
		for _, part := range ComposedOf(model) {
			chain, held := reader.chains.AnswerFor(part)
			end, _ := reader.aliasChains.End(part)
			if held && end != part {
				facts.aliases = append(facts.aliases, chain)
			}
			switch reader.nodeOf(end).(type) {
			case *Model:
				if !seen[end] {
					seen[end] = true
					queue = append(queue, end)
				}
			case *Union:
				facts.holdsUnion = true
			case *MapT:
				facts.holdsMap = true
			default:
			}
		}
	}
	reader.models[id] = facts
	return facts
}

// modelAnswer is what the model at id decides of value itself, judged as JSON
// Schema judges its composition, and its edges, the composition entries naming
// no model, each of which must admit value too: an object holding every
// required member, each member it holds admitted by every declaration of it,
// each member a model of the composition declares none for admitted by that
// model's closure, its member count within the composition's intersected
// bounds (PropertyCountBounds), and a yes unknown where a model or a
// declaration keeps an entry ir cannot read.
func (call *admissionCall) modelAnswer(id TypeID, value *Value, depth int) (admissionAnswer, []admissionEdge) {
	if value.Kind != ValueObject {
		return kindRefused(call.reader.nodeOf(id)), nil
	}
	reader := call.reader
	facts := reader.modelFactsOf(id)
	judged := constraintsAnswer(reader.propertyCounts.Of(id), value, depth, reader.patterns)
	for _, model := range facts.composition {
		judged = judged.and(keptEntryAnswer(reader.nodeOf(model).Common().Unmodeled, reader.sourceFormats, value))
	}
	for _, chain := range facts.aliases {
		judged = judged.and(chain.judge(reader, value, depth))
	}
	judged = judged.and(requiredAnswer(facts.required, &objectMembers{value: value}))
	for i := range value.Object {
		judged = judged.and(call.memberAnswer(facts, &value.Object[i], depth))
	}
	edges := make([]admissionEdge, len(facts.flat.Unflattened))
	for i, target := range facts.flat.Unflattened {
		edges[i] = admissionEdge{ref: TypeRef{Target: target}}
	}
	return judged, edges
}

// requiredAnswer refuses an object, whose members are members, missing one
// of required.
func requiredAnswer(required []string, members *objectMembers) admissionAnswer {
	for _, name := range required {
		if !members.holds(name) {
			return refused()
		}
	}
	return admitted()
}

// smallObject is the most members an objectMembers scans for a name before
// it reads them into a set.
const smallObject = 8

// objectMembers answers whether an object value holds a member of a name: a
// small object by a scan of its members, a larger one by a set of their names
// read at its first question.
type objectMembers struct {
	value *Value
	names map[string]bool
}

// holds reports whether the object holds a member named name.
func (members *objectMembers) holds(name string) bool {
	if len(members.value.Object) <= smallObject {
		return slices.ContainsFunc(members.value.Object, func(field Field) bool { return field.Name == name })
	}
	if members.names == nil {
		members.names = make(map[string]bool, len(members.value.Object))
		for i := range members.value.Object {
			members.names[members.value.Object[i].Name] = true
		}
	}
	return members.names[name]
}

// memberAnswer judges one member of an object a model judges: against every
// declaration of it, and against the closure of each model of the composition
// whose own flattening declares none.
func (call *admissionCall) memberAnswer(facts *modelFacts, field *Field, depth int) admissionAnswer {
	judged := admitted()
	if member, declared := facts.declared[field.Name]; declared {
		judged = judged.and(call.declarationAnswer(member.Property, &field.Value, depth))
		for _, overridden := range member.Overridden {
			judged = judged.and(call.declarationAnswer(overridden.Property, &field.Value, depth))
		}
	}
	for _, model := range facts.composition {
		own := call.reader.modelFactsOf(model)
		if _, declared := own.declared[field.Name]; !declared {
			judged = judged.and(call.closureAnswer(model, own, field, depth))
		}
	}
	return judged
}

// declarationAnswer judges a member's value against one declaration of it: its
// type, and its own bounds, encoding and kept Unmodeled entries.
func (call *admissionCall) declarationAnswer(property *Property, value *Value, depth int) admissionAnswer {
	sourceFormats := call.reader.sourceFormats
	judged := call.judgeRef(property.Type, value, depth+1)
	judged = judged.and(constraintsAnswer(property.Constraints, value, depth+1, call.reader.patterns))
	if property.Encoding != nil {
		judged = judged.and(askEncoding(sourceFormats, property.Encoding, value))
	}
	return judged.and(keptEntryAnswer(property.Unmodeled, sourceFormats, value))
}

// closureAnswer judges a member the model at id's own flattening declares
// none for by that model's closure: a catch-all's value type where it has
// one, and unknown where a pattern might match; else any member where the
// model is open, none where it is closed, and where it is closed after
// composition, one some model of its own composition evaluates.
func (call *admissionCall) closureAnswer(id TypeID, own *modelFacts, field *Field, depth int) admissionAnswer {
	model, _ := call.reader.nodeOf(id).(*Model)
	catchAll := model.AdditionalProperties
	switch {
	case catchAll != nil && len(catchAll.Patterns) > 0:
		return undecided()
	case catchAll != nil && catchAll.Value != nil:
		return call.keyAnswer(catchAll.Key, field.Name, depth).and(call.judgeRef(*catchAll.Value, &field.Value, depth+1))
	}
	switch model.Additional {
	case AdditionalUnspecified:
		return admitted()
	case AdditionalClosed:
		return refused()
	case AdditionalClosedAfterComposition:
		return call.evaluatedAnswer(own)
	default:
		return undecided()
	}
}

// evaluatedAnswer is whether a member a model closed after composition
// declares none for is one its own composition evaluates: yes where a model of
// it holds a catch-all with a value, which then judges the member as that
// model's closure, or where it names a map, whose catch-all evaluates every
// member and judges it as an entry of the composition; unknown where one holds
// patterns alone, keeps an entry ir cannot read, an applicator that may
// evaluate it among them, or the composition names a union, whose variants
// may evaluate it; and no otherwise.
func (call *admissionCall) evaluatedAnswer(own *modelFacts) admissionAnswer {
	if own.holdsMap {
		return admitted()
	}
	judged := refused()
	for _, id := range own.composition {
		model, _ := call.reader.nodeOf(id).(*Model)
		if keepsUnreadAssertion(model.Unmodeled) {
			judged = undecided()
		}
		switch catchAll := model.AdditionalProperties; {
		case catchAll == nil:
		case catchAll.Value != nil:
			return admitted()
		default:
			judged = undecided()
		}
	}
	if own.holdsUnion {
		return undecided()
	}
	if judged.admission == AdmitsNo {
		judged.unevaluatedOnly = true
	}
	return judged
}

// keepsUnreadAssertion reports whether unmodeled keeps an Unmodeled entry
// validating what the IR does not model, or a degraded one, which ir reads no
// further.
func keepsUnreadAssertion(unmodeled Unmodeled) bool {
	for _, entry := range unmodeled {
		if entry.Reason == ReasonValidationOnly || entry.Reason == ReasonDegradedLowering {
			return true
		}
	}
	return false
}

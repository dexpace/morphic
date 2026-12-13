// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/ir"
)

// subsumption is which of two nodes says all the other does of one part of them:
// both where they say the same, neither where each says what the other lacks.
type subsumption struct{ first, second bool }

// bothSubsume is the holding of a part two nodes say alike.
var bothSubsume = subsumption{first: true, second: true}

// and is the holding of two parts together.
func (holding subsumption) and(combined subsumption) subsumption {
	return subsumption{first: holding.first && combined.first, second: holding.second && combined.second}
}

// subsumptionOf reads an answer on two parts as a holding: the narrower says
// all the broader does, and two that intersect each say what the other lacks.
// Any other answer is no holding, since nothing builds a part saying both.
func subsumptionOf(rel relation) (subsumption, bool) {
	switch rel {
	case relSame:
		return bothSubsume, true
	case firstTypeIsNarrower:
		return subsumption{first: true}, true
	case secondTypeIsNarrower:
		return subsumption{second: true}, true
	case relIntersect:
		return subsumption{}, true
	default:
		return subsumption{}, false
	}
}

// relationOfValues judges two nodes of one kind by what they say of their
// values and else (nodeDetail). Two each saying what the other lacks intersect
// where one node can hold both (adoptable); where none can, one whose values
// the other holds overlaps it, and two neither holding the other's values, as
// two patterns, are undecided.
func relationOfValues(values subsumption, detail nodeDetail) relation {
	if values.first && values.second {
		if detail.besideNotes == bothSubsume {
			return relSame
		}
		return relOverlap
	}
	combined := values.and(detail.subsumption)
	switch {
	case combined.first:
		return firstTypeIsNarrower
	case combined.second:
		return secondTypeIsNarrower
	case detail.adoptable:
		return relIntersect
	case values.first || values.second:
		return relOverlap
	default:
		return relUndecided
	}
}

// nodeDetail is what two nodes say beside their values, as detailOf judges it:
// the holding of all of it, the holding of all but their notes (judgedEntries,
// unjudged), and whether one node could say all both do.
type nodeDetail struct {
	subsumption subsumption
	besideNotes subsumption
	adoptable   bool
}

// detailOf judges what two nodes say beside their values: their encoding and
// their TypeCommon but where each was declared (siteless). One node can say
// all both do where no field is set differently and no examples only one
// gives, since nothing shows the node built of the two admits them.
func detailOf(walk FieldDeclarationContext, first, second extras) nodeDetail {
	combined, adoptable := fieldSubsumption(reflect.ValueOf(first.Encoding), reflect.ValueOf(second.Encoding))
	unmodeled, unmodeledOK := unmodeledSubsumption(first.Common.Unmodeled, second.Common.Unmodeled, walk)
	judgedUnmodeled, _ := unmodeledSubsumption(judgedAgainst(first.Common.Unmodeled, second.Kinds),
		judgedAgainst(second.Common.Unmodeled, first.Kinds), walk)
	examples, examplesOK := examplesSubsumption(first.Common.Examples, second.Common.Examples)
	besideNotes := combined.and(judgedUnmodeled)
	combined, adoptable = combined.and(unmodeled).and(examples), adoptable && unmodeledOK && examplesOK && examples == bothSubsume
	firstCommon, secondCommon := siteless(first.Common), siteless(second.Common)
	firstCommon.Unmodeled, secondCommon.Unmodeled, firstCommon.Examples, secondCommon.Examples = nil, nil, nil, nil
	firstValue, secondValue := reflect.ValueOf(firstCommon), reflect.ValueOf(secondCommon)
	for i := range firstValue.NumField() {
		fieldHolding, ok := fieldSubsumption(firstValue.Field(i), secondValue.Field(i))
		combined, adoptable = combined.and(fieldHolding), adoptable && ok
		if firstValue.Type().Field(i).Name != "Docs" {
			besideNotes = besideNotes.and(fieldHolding)
		}
	}
	return nodeDetail{subsumption: combined, besideNotes: besideNotes, adoptable: adoptable}
}

// examplesSubsumption is the holding of two nodes' example lists (sameExamples),
// and false where both set differing examples.
func examplesSubsumption(first, second []ir.Example) (subsumption, bool) {
	switch {
	case sameExamples(first, second):
		return bothSubsume, true
	case len(second) == 0:
		return subsumption{first: true}, true
	case len(first) == 0:
		return subsumption{second: true}, true
	default:
		return subsumption{}, false
	}
}

// judgedEntries returns the entries of unmodeled an answer on values reads:
// every one but a kept readOnly or writeOnly, which binds a use of the type and
// says nothing of what it admits. It writes to no map it was given.
func judgedEntries(unmodeled ir.Unmodeled) ir.Unmodeled {
	readOnly, writeOnly := annotation.EntryKey("", "readOnly"), annotation.EntryKey("", "writeOnly")
	_, hasReadOnly := unmodeled[readOnly]
	_, hasWriteOnly := unmodeled[writeOnly]
	if !hasReadOnly && !hasWriteOnly {
		return unmodeled
	}
	out := maps.Clone(unmodeled)
	delete(out, readOnly)
	delete(out, writeOnly)
	return out
}

// fieldSubsumption is the holding of one field two nodes may set, and false where
// both set it differently.
func fieldSubsumption(first, second reflect.Value) (subsumption, bool) {
	switch {
	case reflect.DeepEqual(first.Interface(), second.Interface()):
		return bothSubsume, true
	case second.IsZero():
		return subsumption{first: true}, true
	case first.IsZero():
		return subsumption{second: true}, true
	default:
		return subsumption{}, false
	}
}

// unmodeledSubsumption is the holding of what two nodes keep under Unmodeled, key
// by key as fieldSubsumption reads a field, and false where both keep a key
// differently, as sameEntry reads two entries through walk.
func unmodeledSubsumption(first, second ir.Unmodeled, walk FieldDeclarationContext) (subsumption, bool) {
	combined := bothSubsume
	for _, key := range slices.Sorted(maps.Keys(first)) {
		other, ok := second[key]
		if !ok {
			combined.second = false
			continue
		}
		if !sameEntry(walk, first[key], other) {
			return subsumption{}, false
		}
	}
	for key := range second {
		if _, ok := first[key]; !ok {
			combined.first = false
		}
	}
	return combined, true
}

// adopt returns base holding, beside all it says, each field of others that
// base leaves empty, the first of others to set it giving it. differ hears of
// each later one setting it otherwise, and of each setting otherwise a field
// base sets, naming each node by its index among base and others, base at 0
// and others[k] at k+1. Base keeps its site, its examples and its Unmodeled.
func adopt(base ir.TypeCommon, others []ir.TypeCommon,
	differ func(passedOver, chosen int, field string, agrees memberPredicate),
) ir.TypeCommon {
	said := func(typeCommon ir.TypeCommon) reflect.Value {
		typeCommon = siteless(typeCommon)
		typeCommon.Unmodeled, typeCommon.Examples = nil, nil
		return reflect.ValueOf(typeCommon)
	}
	out := reflect.ValueOf(&base).Elem()
	nodes := make([]reflect.Value, 0, len(others)+1)
	nodes = append(nodes, said(base))
	for _, typeCommon := range others {
		nodes = append(nodes, said(typeCommon))
	}
	for i := range out.NumField() {
		adoptField(out.Field(i), nodes, i, jsonName(out.Type().Field(i)), differ)
	}
	return base
}

// adoptField settles field i of a node built from nodes[0], which out holds,
// from what each of nodes says, as adopt reads it: the first of them to set
// it gives it, and differ hears of each later one setting another.
func adoptField(out reflect.Value, nodes []reflect.Value, i int, name string,
	differ func(passedOver, chosen int, field string, agrees memberPredicate),
) {
	set, setter := false, 0
	gives := func(entryIndex int) bool {
		field := nodes[entryIndex].Field(i)
		return !field.IsZero() && reflect.DeepEqual(field.Interface(), out.Interface())
	}
	for k := range nodes {
		field := nodes[k].Field(i)
		switch {
		case field.IsZero():
		case !set:
			out.Set(field)
			set, setter = true, k
		case !reflect.DeepEqual(field.Interface(), out.Interface()):
			differ(k, setter, name, gives)
		}
	}
}

// jsonName is the name a document spells structField with, its JSON member's.
func jsonName(structField reflect.StructField) string {
	name, _, _ := strings.Cut(structField.Tag.Get("json"), ",")
	return name
}

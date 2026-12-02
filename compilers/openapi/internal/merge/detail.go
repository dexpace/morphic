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
type subsumption struct{ a, b bool }

// bothSubsume is the holding of a part two nodes say alike.
var bothSubsume = subsumption{a: true, b: true}

// and is the holding of two parts together.
func (h subsumption) and(combined subsumption) subsumption {
	return subsumption{a: h.a && combined.a, b: h.b && combined.b}
}

// subsumptionOf reads a answer on two parts as a holding: the narrower says all
// the broader does, and two that intersect each say what the other lacks. Any other
// answer is no holding, since nothing builds a part saying both.
func subsumptionOf(rel relation) (subsumption, bool) {
	switch rel {
	case relSame:
		return bothSubsume, true
	case firstTypeIsNarrower:
		return subsumption{a: true}, true
	case secondTypeIsNarrower:
		return subsumption{b: true}, true
	case relIntersect:
		return subsumption{}, true
	default:
		return subsumption{}, false
	}
}

// nullSubsumption is the holding of two references' null admission: the one
// admitting no null the other refuses says all the other does of null.
func nullSubsumption(a, b ir.TypeRef) subsumption {
	return subsumption{a: !a.Nullable || b.Nullable, b: !b.Nullable || a.Nullable}
}

// relationOfValues judges two nodes of one kind by what they say of their values and
// else (nodeDetail). Two saying one set of values are one type where they say
// the rest alike but for notes, and otherwise overlap. Otherwise the one saying
// all the other does is narrower, and two each saying what the other lacks intersect
// in a node the fold builds where one can hold both (adoptable). Where none
// can, one whose values the other holds overlaps it, and two neither holding
// the other's values, as two patterns, are undecided.
func relationOfValues(values subsumption, detail nodeDetail) relation {
	if values.a && values.b {
		if detail.besideNotes == bothSubsume {
			return relSame
		}
		return relOverlap
	}
	combined := values.and(detail.subsumption)
	switch {
	case combined.a:
		return firstTypeIsNarrower
	case combined.b:
		return secondTypeIsNarrower
	case detail.adoptable:
		return relIntersect
	case values.a || values.b:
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
// their TypeCommon but where each was declared (siteless). A field one sets
// and the other leaves empty is said by the first alone, and one both set
// differently by neither. adoptable reports whether one node could say all
// both do: no field set differently, and no examples only one gives, since
// nothing shows the node built of the two admits them. besideNotes leaves out
// a node's notes, examples and kept use-bound keywords, which say nothing of
// what it admits.
func (j typeJudge) detailOf(a, b extras) nodeDetail {
	combined, adoptable := fieldSubsumption(reflect.ValueOf(a.Encoding), reflect.ValueOf(b.Encoding))
	um, umOK := unmodeledSubsumption(a.Common.Unmodeled, b.Common.Unmodeled, j.sites.walk)
	judgedUm, _ := unmodeledSubsumption(judgedAgainst(a.Common.Unmodeled, b.Kinds), judgedAgainst(b.Common.Unmodeled, a.Kinds), j.sites.walk)
	ex, exOK := fieldSubsumption(reflect.ValueOf(a.Common.Examples), reflect.ValueOf(b.Common.Examples))
	besideNotes := combined.and(judgedUm)
	combined, adoptable = combined.and(um).and(ex), adoptable && umOK && exOK && ex == bothSubsume
	ac, bc := siteless(a.Common), siteless(b.Common)
	ac.Unmodeled, bc.Unmodeled, ac.Examples, bc.Examples = nil, nil, nil, nil
	av, bv := reflect.ValueOf(ac), reflect.ValueOf(bc)
	for i := range av.NumField() {
		fh, ok := fieldSubsumption(av.Field(i), bv.Field(i))
		combined, adoptable = combined.and(fh), adoptable && ok
		if av.Type().Field(i).Name != "Docs" {
			besideNotes = besideNotes.and(fh)
		}
	}
	return nodeDetail{subsumption: combined, besideNotes: besideNotes, adoptable: adoptable}
}

// judgedEntries returns the entries of unmodeled a answer on values reads:
// every one but a kept use-bound keyword, readOnly or writeOnly, which binds a
// use of the type and says nothing of what it admits. It writes to no map it
// was given.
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
func fieldSubsumption(a, b reflect.Value) (subsumption, bool) {
	switch {
	case reflect.DeepEqual(a.Interface(), b.Interface()):
		return bothSubsume, true
	case b.IsZero():
		return subsumption{a: true}, true
	case a.IsZero():
		return subsumption{b: true}, true
	default:
		return subsumption{}, false
	}
}

// unmodeledSubsumption is the holding of what two nodes keep under Unmodeled, key
// by key as fieldHolding reads a field, and false where both keep a key
// differently, as sameEntry reads two entries through walk.
func unmodeledSubsumption(a, b ir.Unmodeled, walk FieldDeclarationContext) (subsumption, bool) {
	combined := bothSubsume
	for _, k := range slices.Sorted(maps.Keys(a)) {
		other, ok := b[k]
		if !ok {
			combined.b = false
			continue
		}
		if !sameEntry(walk, a[k], other) {
			return subsumption{}, false
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			combined.a = false
		}
	}
	return combined, true
}

// adopt returns base holding, beside all it says, each field of others that
// base leaves empty, as a reference to each would read it: the first of others
// to set it gives it. differ hears of each later one setting it otherwise, and
// of each setting otherwise a field base sets, -1 naming base: by its index,
// the index of the one it took the value from, the name a document spells the
// field with, and which of others give that value. Base keeps its site, its
// examples (detailOf) and its Unmodeled (builder.intersectionEntries).
func adopt(base ir.TypeCommon, others []ir.TypeCommon,
	differ func(passedOver, chosen int, field string, agrees func(k int) bool),
) ir.TypeCommon {
	said := func(typeCommon ir.TypeCommon) reflect.Value {
		typeCommon = siteless(typeCommon)
		typeCommon.Unmodeled, typeCommon.Examples = nil, nil
		return reflect.ValueOf(typeCommon)
	}
	own, out := said(base), reflect.ValueOf(&base).Elem()
	theirs := make([]reflect.Value, len(others))
	for k, typeCommon := range others {
		theirs[k] = said(typeCommon)
	}
	for i := range out.NumField() {
		adoptField(own.Field(i), out.Field(i), theirs, i, jsonName(out.Type().Field(i)), differ)
	}
	return base
}

// adoptField settles field i of a node built from base, whose value base said
// is own, into out from theirs, as adopt reads it: own where base sets it,
// else the first of theirs to set it, differ hearing of each setting another.
func adoptField(own, out reflect.Value, theirs []reflect.Value, i int, name string,
	differ func(passedOver, chosen int, field string, agrees func(k int) bool),
) {
	set, setter := !own.IsZero(), -1
	gives := func(k int) bool {
		theirField := theirs[k].Field(i)
		return !theirField.IsZero() && reflect.DeepEqual(theirField.Interface(), out.Interface())
	}
	for k := range theirs {
		theirField := theirs[k].Field(i)
		switch {
		case theirField.IsZero():
		case !set:
			out.Set(theirField)
			set, setter = true, k
		case !reflect.DeepEqual(theirField.Interface(), out.Interface()):
			differ(k, setter, name, gives)
		}
	}
}

// jsonName is the name a document spells f with, its JSON member's.
func jsonName(structField reflect.StructField) string {
	name, _, _ := strings.Cut(structField.Tag.Get("json"), ",")
	return name
}

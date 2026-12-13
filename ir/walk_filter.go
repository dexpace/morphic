// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"reflect"
	"slices"
)

// WalkKind selects reflect.Kind and string-type categories for [FilterVisitor].
type WalkKind uint8

const (
	// WalkStructs matches every value whose reflect.Kind is reflect.Struct.
	WalkStructs WalkKind = 1 << iota
	// WalkStrings matches every value whose reflect.Kind is reflect.String.
	WalkStrings
	// WalkNamedStrings matches every string value whose reflect.Type is a
	// defined string type other than the built-in string.
	WalkNamedStrings
)

// WalkFilter describes which values [FilterVisitor] shows to its inner
// [Visitor]. A value matches when its reflect.Kind or string category matches a
// defined bit in Kinds or its exact reflect.Type appears in Types; unknown bits
// in Kinds are ignored. A zero WalkFilter matches no value, so the inner
// visitor skips Visit while still descending through the whole walk.
type WalkFilter struct {
	Types []reflect.Type
	Kinds WalkKind
}

var _ CycleVisitor = (*FilteredVisitor)(nil)

// FilteredVisitor wraps a [Visitor] with a [WalkFilter]. [WalkValues] calls the
// inner visitor only on matching values and treats every skipped value as if
// the inner visitor returned true, preserving per-visitor pruning, cycle
// reporting, and value limits.
type FilteredVisitor struct {
	inner Visitor
	types []reflect.Type
	kinds WalkKind
}

// FilterVisitor returns a [FilteredVisitor] that shows inner only values
// matching filter. A nil inner (including a nil or empty [*FilteredVisitor])
// yields nil, which [WalkValues] skips.
func FilterVisitor(inner Visitor, filter WalkFilter) *FilteredVisitor {
	if inner == nil {
		return nil
	}
	if innerFiltered, ok := inner.(*FilteredVisitor); ok && (innerFiltered == nil || innerFiltered.inner == nil) {
		return nil
	}
	var types []reflect.Type
	if len(filter.Types) > 0 {
		types = make([]reflect.Type, 0, len(filter.Types))
		for _, target := range filter.Types {
			if target != nil {
				types = append(types, target)
			}
		}
	}
	return &FilteredVisitor{
		inner: inner,
		types: types,
		kinds: filter.Kinds,
	}
}

// Visit forwards value to the inner visitor when value matches f's filter, and
// asks to descend without calling the inner visitor otherwise.
func (f *FilteredVisitor) Visit(value reflect.Value, at WalkPath) bool {
	if f == nil || f.inner == nil {
		return false
	}
	if !f.matches(value) {
		return true
	}
	return visitValue(f.inner, value, at)
}

// Cycle forwards a detected cycle to the inner visitor when it is a
// [CycleVisitor].
func (f *FilteredVisitor) Cycle(at, entered WalkPath, ref reflect.Type) {
	if f == nil {
		return
	}
	if cycleVisitor, asks := f.inner.(CycleVisitor); asks {
		reportCycle(cycleVisitor, at, entered, ref)
	}
}

// matches reports whether value satisfies f's kind or exact-type filter.
func (f *FilteredVisitor) matches(value reflect.Value) bool {
	if !value.IsValid() {
		return false
	}
	switch value.Kind() {
	case reflect.Struct:
		if f.kinds&WalkStructs != 0 {
			return true
		}
	case reflect.String:
		if f.kinds&WalkStrings != 0 {
			return true
		}
		if f.kinds&WalkNamedStrings != 0 && value.Type() != plainStringType {
			return true
		}
	}
	return slices.Contains(f.types, value.Type())
}

// plainStringType is the reflect.Type of Go's built-in string.
var plainStringType = reflect.TypeFor[string]()

// typeInterest pairs one exact reflect.Type with the bitmask of filtered
// visitors interested in it.
type typeInterest struct {
	target reflect.Type
	mask   visitorSet
}

// addFiltered registers filtered visitor bit into w's kind and type tables.
func (w *valueWalk) addFiltered(bit visitorSet, filtered *FilteredVisitor) {
	w.filtered |= bit
	if filtered.kinds&WalkStructs != 0 {
		w.onStruct |= bit
	}
	if filtered.kinds&WalkStrings != 0 {
		w.onString |= bit
	}
	if filtered.kinds&WalkNamedStrings != 0 {
		w.onNamedString |= bit
	}
	for _, target := range filtered.types {
		w.addFilterType(bit, target)
	}
}

// addFilterType registers bit for exact type target in the bucket matching its
// kind.
func (w *valueWalk) addFilterType(bit visitorSet, target reflect.Type) {
	switch target.Kind() {
	case reflect.Struct:
		if w.byStructType == nil {
			w.byStructType = make(map[reflect.Type]visitorSet, 24)
		}
		w.byStructType[target] |= bit
	case reflect.String:
		if target == plainStringType {
			w.onPlainString |= bit
			return
		}
		if w.byStringType == nil {
			w.byStringType = make(map[reflect.Type]visitorSet, 8)
		}
		w.byStringType[target] |= bit
	case reflect.Slice:
		w.onSlice = addTypeInterest(w.onSlice, target, bit)
	case reflect.Map:
		w.onMap = addTypeInterest(w.onMap, target, bit)
	case reflect.Pointer:
		w.onPointer = addTypeInterest(w.onPointer, target, bit)
	default:
		w.onOther = addTypeInterest(w.onOther, target, bit)
	}
}

// addTypeInterest sets bit on the entry for target in entries, appending one
// if absent.
func addTypeInterest(entries []typeInterest, target reflect.Type, bit visitorSet) []typeInterest {
	for i := range entries {
		if entries[i].target == target {
			entries[i].mask |= bit
			return entries
		}
	}
	return append(entries, typeInterest{target: target, mask: bit})
}

// interested returns the bitmask of visitors that should have Visit called on
// value: every unfiltered visitor plus any filtered visitor matching value.
func (w *valueWalk) interested(value reflect.Value) visitorSet {
	mask := w.always
	switch value.Kind() {
	case reflect.String:
		mask |= w.onString
		if valueType := value.Type(); valueType != plainStringType {
			mask |= w.onNamedString | w.byStringType[valueType]
		} else {
			mask |= w.onPlainString
		}
	case reflect.Struct:
		mask |= w.onStruct | w.byStructType[value.Type()]
	case reflect.Slice:
		mask |= typeMask(w.onSlice, value.Type())
	case reflect.Map:
		mask |= typeMask(w.onMap, value.Type())
	case reflect.Pointer:
		mask |= typeMask(w.onPointer, value.Type())
	default:
		if len(w.onOther) > 0 {
			mask |= typeMask(w.onOther, value.Type())
		}
	}
	return mask
}

// typeMask returns the bitmask for target in entries, or 0 when target is
// absent.
func typeMask(entries []typeInterest, target reflect.Type) visitorSet {
	for _, interest := range entries {
		if interest.target == target {
			return interest.mask
		}
	}
	return 0
}

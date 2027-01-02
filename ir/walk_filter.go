// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "reflect"

// WalkKindSet selects reflect.Kind and string-type categories for a
// [WalkFilter].
type WalkKindSet uint8

// The kinds a WalkFilter can name; a WalkKindSet holds any of them.
const (
	// WalkStructs matches every value whose reflect.Kind is reflect.Struct.
	WalkStructs WalkKindSet = 1 << iota
	// WalkStrings matches every value whose reflect.Kind is reflect.String.
	WalkStrings
	// WalkNamedStrings matches every string value whose reflect.Type is a
	// defined string type other than the built-in string.
	WalkNamedStrings
)

// WalkFilter describes which values [WalkDocument] shows to a [FilteredVisitor].
// A value matches when its reflect.Kind or string category matches a defined
// bit in Kinds or its exact reflect.Type appears in Types. Unknown bits in
// Kinds and nil entries in Types match nothing, as [WalkDocument] returns no
// error, never panics, and skips nil visitors. A zero WalkFilter matches no
// value, so the visitor skips Visit while still descending and receiving
// cycles.
type WalkFilter struct {
	Types []reflect.Type
	Kinds WalkKindSet
}

// FilteredVisitor is a [Visitor] naming the values it reads. [WalkDocument]
// shows it only values its WalkFilter matches and descends past every other as
// if its Visit returned true, so its pruning, cycles and limits are those of
// the same visitor shown every value. The walk asks each visitor whether it is
// one, so a type meant to be one carries var _ FilteredVisitor, which fails the
// build when the method goes, and internal/archtest requires it.
type FilteredVisitor interface {
	Visitor
	WalkFilter() WalkFilter
}

// plainStringType is the reflect.Type of Go's built-in string.
var plainStringType = reflect.TypeFor[string]()

// typeInterest pairs one exact reflect.Type with the bitmask of filtered
// visitors interested in it.
type typeInterest struct {
	target reflect.Type
	mask   visitorSet
}

// walkInterests holds which filtered visitors a value of each kind or exact
// type interests, built for a traversal only once it holds a [FilteredVisitor].
type walkInterests struct {
	// onStruct holds filtered visitors naming WalkStructs.
	onStruct visitorSet
	// onString holds filtered visitors naming WalkStrings.
	onString visitorSet
	// onPlainString holds filtered visitors naming built-in string in Types.
	onPlainString visitorSet
	// onNamedString holds filtered visitors naming WalkNamedStrings.
	onNamedString visitorSet
	// byStructType maps exact struct types in Types to interested visitors.
	byStructType map[reflect.Type]visitorSet
	// byStringType maps exact named string types in Types to interested visitors.
	byStringType map[reflect.Type]visitorSet
	// onSlice, onMap, onPointer and onOther hold exact non-struct/string types
	// bucketed by reflect.Kind; the inline storage arrays back up to 4 entries
	// per bucket without heap allocation, covering irverify's non-struct filters.
	onSlice        []typeInterest
	onMap          []typeInterest
	onPointer      []typeInterest
	onOther        []typeInterest
	sliceStorage   [4]typeInterest
	mapStorage     [4]typeInterest
	pointerStorage [4]typeInterest
}

// addFiltered registers filtered visitor bit for filter into w's dispatch
// tables, allocating w.interests on first use.
func (w *valueWalk) addFiltered(bit visitorSet, filter WalkFilter) {
	w.filtered |= bit
	if w.interests == nil {
		interests := &walkInterests{}
		interests.onSlice = interests.sliceStorage[:0]
		interests.onMap = interests.mapStorage[:0]
		interests.onPointer = interests.pointerStorage[:0]
		w.interests = interests
	}
	interests := w.interests
	if filter.Kinds&WalkStructs != 0 {
		interests.onStruct |= bit
	}
	if filter.Kinds&WalkStrings != 0 {
		interests.onString |= bit
	}
	if filter.Kinds&WalkNamedStrings != 0 {
		interests.onNamedString |= bit
	}
	for _, target := range filter.Types {
		if target != nil {
			interests.addType(bit, target)
		}
	}
}

// addType registers bit for exact type target in the bucket matching its kind.
func (w *walkInterests) addType(bit visitorSet, target reflect.Type) {
	switch target.Kind() {
	case reflect.Struct:
		if w.byStructType == nil {
			// irverify registers ~20 distinct struct types across its filtered
			// checks; sizing once avoids rehashing during walk setup.
			w.byStructType = make(map[reflect.Type]visitorSet, 24)
		}
		w.byStructType[target] |= bit
	case reflect.String:
		if target == plainStringType {
			w.onPlainString |= bit
			return
		}
		if w.byStringType == nil {
			// A handful of named string types (TypeID, DecimalLiteral, Inferred, ...).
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
	interests := w.interests
	switch value.Kind() {
	case reflect.String:
		mask |= interests.onString
		if valueType := value.Type(); valueType != plainStringType {
			mask |= interests.onNamedString | interests.byStringType[valueType]
		} else {
			mask |= interests.onPlainString
		}
	case reflect.Struct:
		mask |= interests.onStruct | interests.byStructType[value.Type()]
	case reflect.Slice:
		mask |= typeMask(interests.onSlice, value.Type())
	case reflect.Map:
		mask |= typeMask(interests.onMap, value.Type())
	case reflect.Pointer:
		mask |= typeMask(interests.onPointer, value.Type())
	default:
		if len(interests.onOther) > 0 {
			mask |= typeMask(interests.onOther, value.Type())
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

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/ir"
)

// DeclarationConstructRenderer renders the construct a declaration was written
// as, verbatim. It is a function because nearly every property is declared
// once, and rendering a node nobody will keep is a cost the merge asks for only
// when it has something to keep.
type DeclarationConstructRenderer func() (ir.RawValue, error)

// WireNameIndex maps each property's wire name to its position in properties,
// so a lookup by name is one map read rather than a rescan of a wide model.
func WireNameIndex(properties []ir.Property) map[string]int {
	index := make(map[string]int, len(properties))
	for i := range properties {
		index[properties[i].WireName] = i
	}
	return index
}

// ModelPropertyDeclarations is one Model's composition as the walk reads it:
// each property it declares and each entry it composes, in the order the walk
// meets them, which is the order the source writes them, a schema's own
// properties after its allOf. The first declaration of a wire name lands on the
// model at once, so the walk can read its ID and mark it required. The model's
// members settle once the registry is whole (Reconcile): which type a field folds
// to compares nodes the walk may not have built yet, so a fold mid-walk would
// follow declaration order (GitHub #898).
type ModelPropertyDeclarations struct {
	model  *ir.Model
	byWire map[string]*field
	// typeAt is where the nodes of the type of each member Reconcile folded may
	// be written, by wire name (Merger.typeSites).
	typeAt map[string][]ir.Provenance
	// valueWrittenAt is, for each member Reconcile folded, where the value of each
	// field its fold took from one declaration is written, by wire name
	// (Declared.ValueAt).
	valueWrittenAt map[string]map[string]ir.Provenance
	// entries are the types the model composes, as Compose records them.
	entries []composedEntry
	// read counts what the walk has met, declarations and entries alike.
	read int
	// redeclared reports whether a wire name has been declared twice.
	redeclared bool
}

// field is one wire name the model declares: where its property sits, and
// every declaration of it, the first one's property read off the model when
// the field settles.
type field struct {
	decls []declaration
	pos   int
}

// composedEntry is a type the model composes, where the model writes it, and
// when the walk met it among the model's declarations.
type composedEntry struct {
	target ir.TypeID
	at     jsontext.Pointer
	order  int
}

// NewModelPropertyDeclarations returns an empty index of model's properties;
// model holds none yet, so every property reaches it through MergeProperty.
func NewModelPropertyDeclarations(model *ir.Model) *ModelPropertyDeclarations {
	return &ModelPropertyDeclarations{model: model, byWire: map[string]*field{}, typeAt: map[string][]ir.Provenance{},
		valueWrittenAt: map[string]map[string]ir.Provenance{}}
}

// MergeProperty appends property to the model, or records it as one more
// declaration of the field that already carries its wire name: overlapping
// allOf entries (and properties co-declared alongside allOf) redeclare one
// logical field under allOf's intersection semantics
// (docs/compilers/openapi.md#allof-redeclared-property). Callers must set
// property.WireName (fillModelProperties always does); it keys declarations
// directly.
//
// property.Provenance alone locates the declaration, so no second copy can
// disagree. secretBy names the heuristics that set property.Secret, empty
// where a keyword declared it (fieldFold.foldUse). It reports whether property
// is the model's first redeclaration, from which the model has members to
// settle.
func (declarations *ModelPropertyDeclarations) MergeProperty(property ir.Property, source DeclarationConstructRenderer, secretBy ir.Inferred) (firstRedeclaration bool) {
	added := declaration{property: property, source: source, secretBy: secretBy, order: declarations.next()}
	existing, ok := declarations.byWire[property.WireName]
	if !ok {
		declarations.byWire[property.WireName] = &field{pos: len(declarations.model.Properties), decls: []declaration{added}}
		declarations.model.Properties = append(declarations.model.Properties, property)
		return false
	}
	first := !declarations.redeclared
	declarations.redeclared = true
	existing.decls = append(existing.decls, added)
	return first
}

// Compose records that the model composes target, written at at, after what
// the walk has met so far. The caller adds target to the model's Base or
// Mixins; the index reads it for the declarations it brings (Reconcile).
func (declarations *ModelPropertyDeclarations) Compose(target ir.TypeID, at jsontext.Pointer) {
	declarations.entries = append(declarations.entries, composedEntry{target: target, at: at, order: declarations.next()})
}

// next returns the place of what the walk meets next.
func (declarations *ModelPropertyDeclarations) next() int {
	declarations.read++
	return declarations.read
}

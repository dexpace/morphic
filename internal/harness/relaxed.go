// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pass"
)

// relaxedPrefix opens the ID of each node relaxedKinds adds, a namespace no
// compiler writes.
const relaxedPrefix = "type/harness-relaxed/"

// refusedPastKinds reports whether the validate pass still refuses each of
// nodes, carriers of doc, once every value judged against a node marked
// kind-inference, at any depth, is admitted whatever its kind (relaxedKinds):
// a refusal it no longer draws came from an inferred kind alone. Where doc
// holds no such node, or the run is cut short, every one is still refused.
func refusedPastKinds(ctx context.Context, doc *ir.Document, nodes []string) map[string]bool {
	refused := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		refused[node] = true
	}
	relaxed, relaxable := relaxedKinds(doc)
	if !relaxable {
		return refused
	}
	diags, err := pass.Validate(ctx, relaxed)
	if err != nil {
		return refused
	}
	clear(refused)
	for _, diagnostic := range diags {
		if diagnostic.Code == codeOutsideType {
			refused[diagnostic.Provenance.Node] = true
		}
	}
	return refused
}

// relaxedKinds returns a copy of doc in which every reference in a type's
// value position, a member, an element, a map's or a catch-all's value or a
// union's variant, whose alias chain ends at a node marked kind-inference
// names instead a union of that reference and of every other kind of JSON
// value, null included. A composition's references are left alone, since a
// part is no value. The copy shares what it does not rewrite with doc. It
// reports false where doc holds no such node.
func relaxedKinds(doc *ir.Document) (*ir.Document, bool) {
	inferred := inferredKinds(doc)
	if len(inferred) == 0 {
		return nil, false
	}
	relaxed := *doc
	relaxed.Types = make(ir.TypeRegistry, len(doc.Types)+len(inferred)+2)
	r := relaxer{doc: &relaxed, inferred: inferred, wrapped: map[ir.TypeID]ir.TypeID{}}
	for _, id := range slices.Sorted(maps.Keys(doc.Types)) {
		r.doc.Types[id] = doc.Types[id]
	}
	for _, id := range slices.Sorted(maps.Keys(doc.Types)) {
		r.doc.Types[id] = r.node(doc.Types[id])
	}
	r.addKinds()
	return &relaxed, true
}

// inferredKinds returns the IDs of doc's nodes marked kind-inference, each with
// the value kinds it holds: an object for a model or a map, a list for a list
// or a tuple, both for a union of the two the policy builds.
func inferredKinds(doc *ir.Document) map[ir.TypeID][]ir.ValueKind {
	out := map[ir.TypeID][]ir.ValueKind{}
	for id, td := range doc.Types {
		if !slices.Contains(strings.Split(string(td.Common().Provenance.Inferred), ","), kindInference) {
			continue
		}
		switch td.(type) {
		case *ir.Model, *ir.MapT:
			out[id] = []ir.ValueKind{ir.ValueObject}
		case *ir.List, *ir.Tuple:
			out[id] = []ir.ValueKind{ir.ValueList}
		case *ir.Union:
			out[id] = []ir.ValueKind{ir.ValueObject, ir.ValueList}
		default:
		}
	}
	return out
}

// relaxer rewrites the references of one copied document (relaxedKinds).
type relaxer struct {
	doc      *ir.Document
	inferred map[ir.TypeID][]ir.ValueKind
	// wrapped is the union each reference target is read through.
	wrapped map[ir.TypeID]ir.TypeID
}

// node returns td with the references in its value positions rewritten, a
// copy where it holds any, td itself where it holds none.
func (r *relaxer) node(td ir.TypeDef) ir.TypeDef {
	switch node := td.(type) {
	case *ir.Model:
		copied := *node
		copied.Properties = slices.Clone(node.Properties)
		for i := range copied.Properties {
			r.ref(&copied.Properties[i].Type)
		}
		copied.AdditionalProperties = r.catchAll(node.AdditionalProperties)
		return &copied
	case *ir.List:
		copied := *node
		r.ref(&copied.ElementType)
		return &copied
	case *ir.MapT:
		copied := *node
		r.ref(&copied.Value)
		return &copied
	case *ir.Tuple:
		copied := *node
		copied.ElementTypes = slices.Clone(node.ElementTypes)
		for i := range copied.ElementTypes {
			r.ref(&copied.ElementTypes[i])
		}
		if node.Rest != nil {
			rest := *node.Rest
			r.ref(&rest)
			copied.Rest = &rest
		}
		return &copied
	case *ir.Union:
		copied := *node
		copied.Variants = slices.Clone(node.Variants)
		for i := range copied.Variants {
			r.ref(&copied.Variants[i].Type)
		}
		return &copied
	default:
		return td
	}
}

// catchAll returns a copy of a model's catch-all with its value references
// rewritten, nil for none.
func (r *relaxer) catchAll(catchAll *ir.AdditionalProperties) *ir.AdditionalProperties {
	if catchAll == nil {
		return nil
	}
	copied := *catchAll
	if catchAll.Value != nil {
		value := *catchAll.Value
		r.ref(&value)
		copied.Value = &value
	}
	copied.Patterns = slices.Clone(catchAll.Patterns)
	for i := range copied.Patterns {
		r.ref(&copied.Patterns[i].Value)
	}
	return &copied
}

// ref points ref at the union reading its target with every other kind of
// value, where its alias chain ends at a node marked kind-inference.
func (r *relaxer) ref(ref *ir.TypeRef) {
	end := aliased(r.doc, ref.Target)
	if end == nil {
		return
	}
	kinds, inferred := r.inferred[end.Common().ID]
	if !inferred {
		return
	}
	union, made := r.wrapped[ref.Target]
	if !made {
		union = ir.TypeID(relaxedPrefix + string(ref.Target))
		r.wrapped[ref.Target] = union
		r.doc.Types[union] = r.union(union, ref.Target, kinds)
	}
	ref.Target = union
}

// union is an anyOf of target and of a value of each kind of JSON value but
// kinds, null among them.
func (r *relaxer) union(id, target ir.TypeID, kinds []ir.ValueKind) *ir.Union {
	others := []ir.TypeID{ir.PrimitiveTypeID(ir.PrimitiveString), ir.PrimitiveTypeID(ir.PrimitiveNumber),
		ir.PrimitiveTypeID(ir.PrimitiveBool)}
	if !slices.Contains(kinds, ir.ValueObject) {
		others = append(others, relaxedPrefix+"object")
	}
	if !slices.Contains(kinds, ir.ValueList) {
		others = append(others, relaxedPrefix+"list")
	}
	union := &ir.Union{ID: id, Anonymous: true, Closed: true, Variants: []ir.Variant{{Type: ir.TypeRef{Target: target}}}}
	for i, other := range others {
		union.Variants = append(union.Variants, ir.Variant{Type: ir.TypeRef{Target: other, Nullable: i == 0}})
	}
	return union
}

// addKinds registers the nodes the unions name beside the one each reads: the
// primitives, and a map and a list of anything.
func (r *relaxer) addKinds() {
	top := ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveAny)}
	for _, kind := range []ir.PrimitiveKind{ir.PrimitiveString, ir.PrimitiveNumber, ir.PrimitiveBool, ir.PrimitiveAny} {
		if _, ok := r.doc.Types[ir.PrimitiveTypeID(kind)]; !ok {
			r.doc.Types[ir.PrimitiveTypeID(kind)] = &ir.Primitive{ID: ir.PrimitiveTypeID(kind), PrimitiveKind: kind}
		}
	}
	r.doc.Types[relaxedPrefix+"object"] = &ir.MapT{ID: relaxedPrefix + "object", Anonymous: true, Value: top}
	r.doc.Types[relaxedPrefix+"list"] = &ir.List{ID: relaxedPrefix + "list", Anonymous: true, ElementType: top}
}

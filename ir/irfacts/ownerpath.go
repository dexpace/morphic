// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts

import (
	"cmp"
	"maps"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// OwnerPath returns the names that together name the anonymous type id, its
// owner's first and its own position last (docs/ir/derived-facts.md#owner-paths):
// Zone and plan for the enum the member plan of a component Zone holds. It is
// false for a type the source names, for one the document does not declare and
// for one no declaration holds. OperationsTruncated says when operations went unread. The
// slice is the caller's.
func (x *Index) OwnerPath(id ir.TypeID) ([]ir.Naming, bool) {
	path := x.ownerPathIndex()[id].path()
	return path, len(path) > 0
}

// ownerPathIndex returns every anonymous type's owner path, derived once.
func (x *Index) ownerPathIndex() map[ir.TypeID]*ownerStep {
	x.ownerPathOnce.Do(func() { x.ownerPaths = newOwnerPaths(x.doc) })
	return x.ownerPaths
}

// ownerStep is the last step of a path: its name, and the step before it, nil
// for the first. Steps share the paths they extend, so every type's path takes
// one step of its own however deep it nests.
type ownerStep struct {
	parent *ownerStep
	name   ir.Naming
	length int
	rank   int // its path's rank among those of its length, equal paths sharing one; 0 where no type takes it
}

// newOwnerStep returns the first step of a path, naming a declaration.
func newOwnerStep(name ir.Naming) *ownerStep { return &ownerStep{name: name, length: 1} }

// child returns the step after s, for a position name names.
func (s *ownerStep) child(name ir.Naming) *ownerStep {
	return &ownerStep{parent: s, name: name, length: s.length + 1}
}

// position is child for a position the source writes no name for, named by
// words in the IR's neutral form.
func (s *ownerStep) position(words string) *ownerStep {
	return s.child(ir.Naming{Hint: words})
}

// root returns the first step of the path s ends.
func (s *ownerStep) root() *ownerStep {
	for s.parent != nil {
		s = s.parent
	}
	return s
}

// path returns the names of the steps to s, the first first, leaving out one
// that holds no name, which no target could render. A nil s has none.
func (s *ownerStep) path() []ir.Naming {
	var names []ir.Naming
	for step := s; step != nil; step = step.parent {
		if step.name.Source != "" || neutralWords(step.name) != "" {
			names = append(names, step.name)
		}
	}
	slices.Reverse(names)
	return names
}

// compareOwnerSteps orders two paths by length, then by the first name they
// differ at, so of two paths to a type the one taken depends on the names alone
// and never on the order the document declares them in. It climbs both only
// until they meet or each has a rank, so a long path costs no more to compare.
func compareOwnerSteps(left, right *ownerStep) int {
	order := cmp.Compare(left.length, right.length)
	if order != 0 {
		return order
	}
	for left != right {
		if left.rank != 0 && right.rank != 0 {
			return cmp.Or(cmp.Compare(left.rank, right.rank), order)
		}
		if difference := compareNamings(left.name, right.name); difference != 0 {
			order = difference
		}
		left, right = left.parent, right.parent
	}
	return order
}

// compareNamings orders two names by the words a target renders them from, then
// by how the source spells them, then by the rest of what each holds, so names
// it finds equal are one value and the path taken is one however it was met.
func compareNamings(left, right ir.Naming) int {
	return cmp.Or(
		cmp.Compare(neutralWords(left), neutralWords(right)),
		cmp.Compare(left.Source, right.Source),
		cmp.Compare(left.Canonical, right.Canonical),
		cmp.Compare(left.Hint, right.Hint),
		slices.Compare(left.Aliases, right.Aliases),
	)
}

// neutralWords is the word sequence naming is rendered from, "" where it has
// none.
func neutralWords(naming ir.Naming) string {
	return cmp.Or(naming.Canonical, naming.Hint)
}

// newOwnerPaths derives the owner path of every anonymous type of doc that a
// declaration holds. What declared types hold is settled first, so nothing
// outside them, such as an operation, names it, and what only a stream or a
// long-running operation names is settled last. A nil doc has none.
func newOwnerPaths(doc *ir.Document) map[ir.TypeID]*ownerStep {
	if doc == nil {
		return nil
	}
	walk := &ownerPathWalk{types: doc.Types, visited: map[*ir.Model]bool{}, settled: map[ir.TypeID]*ownerStep{}}
	var declared []ownerCandidate
	for id, typeDef := range doc.Types {
		if !ir.IsNilTypeDef(typeDef) && !typeDef.Common().Anonymous {
			declared = append(declared, ownerCandidate{step: newOwnerStep(typeDef.Common().Name), id: id})
		}
	}
	walk.expandAll(declared)
	walk.settleAll()
	roots := ownerRoots{types: doc.Types, positions: map[ir.TypeID]*ownerStep{}, fallbacks: map[ir.TypeID]*ownerStep{}}
	roots.document(doc)
	for _, positions := range []map[ir.TypeID]*ownerStep{roots.positions, roots.fallbacks} {
		// A settled type keeps its path. Dropping it here spares reading the
		// registry again where, as in OpenAPI, a body holds all a stream names.
		maps.DeleteFunc(positions, func(id ir.TypeID, _ *ownerStep) bool { return walk.settled[id] != nil })
		share(doc.Types, positions)
		for id, step := range positions {
			walk.offer(step, id)
		}
		walk.settleAll()
	}
	return walk.settled
}

// ownerVisitor is called with each type a declaration holds and the step of the
// position holding it.
type ownerVisitor func(step *ownerStep, id ir.TypeID)

// ref visits the type ref names, when there is a reference.
func (visit ownerVisitor) ref(step *ownerStep, ref *ir.TypeRef) {
	if ref != nil {
		visit(step, ref.Target)
	}
}

// decoded visits the type encoding says a value holds once decoded.
func (visit ownerVisitor) decoded(step *ownerStep, encoding *ir.Encoding) {
	if encoding != nil {
		visit.ref(step.position("content"), encoding.Schema)
	}
}

// params visits the type each of parameters takes and what its encoding
// decodes to.
func (visit ownerVisitor) params(step *ownerStep, parameters []ir.Parameter) {
	for i := range parameters {
		at := step.child(parameters[i].Name)
		visit(at, parameters[i].Type.Target)
		visit.decoded(at, parameters[i].Encoding)
	}
}

// headers visits each header's type and what its encoding decodes to. A header
// holds no field arguments, so its Args are not read.
func (visit ownerVisitor) headers(step *ownerStep, headers []ir.Header) {
	for i := range headers {
		at := step.child(headers[i].Name)
		visit(at, headers[i].Type.Target)
		visit.decoded(at, headers[i].Encoding)
	}
}

// held visits everything typeDef, named by step, holds, each type a model
// composes by the field naming it.
func (visit ownerVisitor) held(step *ownerStep, typeDef ir.TypeDef) {
	switch node := typeDef.(type) {
	case *ir.Model:
		visit.ref(step.position("base"), node.Base)
		for i := range node.Mixins {
			visit(step.position("mixin"), node.Mixins[i].Target)
		}
		for i := range node.Implements {
			visit(step.position("interface"), node.Implements[i].Target)
		}
		visit.members(step, node)
	case *ir.Union:
		for i := range node.Variants {
			visit(step.child(node.Variants[i].Name), node.Variants[i].Type.Target)
		}
	case *ir.List:
		visit(step.position("item"), node.ElementType.Target)
		visit.decoded(step, node.Encoding)
	case *ir.Map:
		visit.ref(step.position("key"), node.Key)
		visit(step.position("value"), node.Value.Target)
	case *ir.Tuple:
		for i := range node.ElementTypes {
			visit(step.position("item_"+strconv.Itoa(i+1)), node.ElementTypes[i].Target)
		}
		visit.ref(step.position("rest"), node.Rest)
	case *ir.Scalar:
		visit.ref(step.position("base"), node.Base)
		visit.decoded(step, node.Encoding)
	case *ir.Primitive, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		// Primitive, Enum, Literal, External and Any hold no type.
	default:
	}
}

// members visits what irModel declares: what each property holds and its field
// arguments, what its catch-all types, and each subtype its discriminator
// routes to, by the tag, since nothing else need hold an anonymous one.
func (visit ownerVisitor) members(step *ownerStep, irModel *ir.Model) {
	for i := range irModel.Properties {
		property := &irModel.Properties[i]
		at := step.child(property.Name)
		visit(at, property.Type.Target)
		visit.decoded(at, property.Encoding)
		visit.params(at, property.Args)
	}
	if extra := irModel.AdditionalProperties; extra != nil {
		visit.ref(step.position("value"), extra.Value)
		visit.ref(step.position("key"), extra.Key)
		for i := range extra.Patterns {
			visit(step.position("pattern"), extra.Patterns[i].Value.Target)
		}
	}
	if discriminator := irModel.Discriminator; discriminator != nil {
		for _, routes := range []map[string]ir.TypeID{discriminator.Mapping, discriminator.DecodeOnlyRoutes} {
			for tag, target := range routes {
				visit(step.child(ir.NamingFor(tag)), target)
			}
		}
		visit(step.position("default"), discriminator.Default)
	}
}

// isAnonymous reports whether types declares a type id the source does not name.
func isAnonymous(types ir.TypeRegistry, id ir.TypeID) bool {
	typeDef := types[id]
	return !ir.IsNilTypeDef(typeDef) && typeDef.Common().Anonymous
}

// ownerCandidate is a path of the type id, offered or selected.
type ownerCandidate struct {
	step *ownerStep
	id   ir.TypeID
}

// ownerPathWalk settles each anonymous type's path, the shortest first: a type
// settled at one length offers what it holds a path one longer.
type ownerPathWalk struct {
	types   ir.TypeRegistry
	visited map[*ir.Model]bool // models whose members have been offered a path
	settled map[ir.TypeID]*ownerStep
	pending [][]ownerCandidate // by the length of the path offered
}

// settleAll settles every candidate pending, the shortest paths first. Each
// turn offers only longer ones, and a type is settled once, so it ends. It
// drops each turn's candidates once read, so the next call starts from none.
func (w *ownerPathWalk) settleAll() {
	for length := 0; length < len(w.pending); length++ {
		candidates := w.pending[length]
		w.pending[length] = nil
		w.settle(candidates)
	}
}

// offer proposes step as the path of the type id, where it is anonymous.
func (w *ownerPathWalk) offer(step *ownerStep, id ir.TypeID) {
	if !isAnonymous(w.types, id) {
		return
	}
	for len(w.pending) <= step.length {
		w.pending = append(w.pending, nil)
	}
	w.pending[step.length] = append(w.pending[step.length], ownerCandidate{id: id, step: step})
}

// settle gives each type offered a path here, and none shorter, the least of
// those offered, and then offers what the type holds.
func (w *ownerPathWalk) settle(candidates []ownerCandidate) {
	least := map[ir.TypeID]*ownerStep{}
	for _, offered := range candidates {
		if w.settled[offered.id] != nil {
			continue
		}
		if current := least[offered.id]; current == nil || compareOwnerSteps(offered.step, current) < 0 {
			least[offered.id] = offered.step
		}
	}
	selected := make([]ownerCandidate, 0, len(least))
	for id, step := range least {
		w.settled[id] = step
		selected = append(selected, ownerCandidate{step: step, id: id})
	}
	w.expandAll(selected)
}

// expandAll ranks the paths selected at one length and offers the path of what
// each type of one holds, the least path first, as model needs.
func (w *ownerPathWalk) expandAll(selected []ownerCandidate) {
	slices.SortFunc(selected, func(left, right ownerCandidate) int { return compareOwnerSteps(left.step, right.step) })
	for i, current := range selected {
		rank := i + 1
		if i > 0 && compareOwnerSteps(selected[i-1].step, current.step) == 0 {
			rank = selected[i-1].step.rank
		}
		current.step.rank = rank
		w.expand(current.step, w.types[current.id])
	}
}

// expand offers the path of everything typeDef, named by step, holds. The
// anonymous models a model composes in place are part of it, so what they
// declare is named as its own, a step shorter than through the conjunct, and
// each conjunct takes a path of its own too, a union the model narrows among
// them. A conjunct whose own path is settled names what it declares itself. A
// model is read once, for the least path reaching it, since any later one gives
// each member a greater path.
func (w *ownerPathWalk) expand(step *ownerStep, typeDef ir.TypeDef) {
	offer := ownerVisitor(w.offer)
	irModel, ok := typeDef.(*ir.Model)
	if !ok {
		offer.held(step, typeDef)
		return
	}
	pending := []*ir.Model{irModel}
	for len(pending) > 0 {
		declaring := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if w.visited[declaring] {
			continue
		}
		w.visited[declaring] = true
		offer.held(step, declaring)
		for _, target := range ir.AppendCompositionEntries(nil, declaring) {
			model, ok := w.types[target].(*ir.Model)
			if ok && model != nil && model.Anonymous && w.settled[target] == nil {
				pending = append(pending, model)
			}
		}
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// OwnerPath returns the names that together name the anonymous type id, its
// owner's first and its own place last (docs/ir/derived-facts.md#owner-paths):
// Zone and plan for the enum the member plan of a component Zone holds. It is
// false for a type the source names, for one the document does not declare and
// for one no declaration holds. Partial says when operations went unread. The
// slice is the caller's.
func (x *DocumentFacts) OwnerPath(id ir.TypeID) ([]ir.Naming, bool) {
	path := x.ownerPathIndex()[id].path()
	return path, len(path) > 0
}

// ownerPathIndex returns every anonymous type's owner path, derived once.
func (x *DocumentFacts) ownerPathIndex() map[ir.TypeID]*ownerStep {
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
	rank   int // its path's place among those of its length, equal paths sharing one; 0 where no type takes it
}

// newOwnerStep returns the first step of a path, naming a declaration.
func newOwnerStep(name ir.Naming) *ownerStep { return &ownerStep{name: name, length: 1} }

// child returns the step after s, for a place name names.
func (s *ownerStep) child(name ir.Naming) *ownerStep {
	return &ownerStep{parent: s, name: name, length: s.length + 1}
}

// position is child for a place the source writes no name for, named by words
// in the IR's neutral form.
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
// outside them, such as an operation, names it. A nil doc has none.
func newOwnerPaths(doc *ir.Document) map[ir.TypeID]*ownerStep {
	if doc == nil {
		return nil
	}
	walk := &ownerPathWalk{types: doc.Types, visited: map[ir.TypeID]bool{}, settled: map[ir.TypeID]*ownerStep{}}
	var declared []ownerCandidate
	for id, typeDef := range doc.Types {
		if !ir.IsNilTypeDef(typeDef) && !typeDef.Common().Anonymous {
			declared = append(declared, ownerCandidate{step: newOwnerStep(typeDef.Common().Name), id: id})
		}
	}
	walk.expandAll(declared)
	walk.settleAll()
	roots := ownerRoots{types: doc.Types, places: map[ir.TypeID]*ownerPlace{}}
	roots.document(doc)
	for id, place := range roots.places {
		if place.shared {
			place.step = newOwnerStep(doc.Types[id].Common().Name)
		}
		walk.offer(place.step, id)
	}
	walk.settleAll()
	return walk.settled
}

// ownerVisitor is called with each type a declaration holds and the step of the
// place holding it.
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

// isAnonymous reports whether types declares a type id the source does not name.
func isAnonymous(types ir.TypeRegistry, id ir.TypeID) bool {
	typeDef, ok := types[id]
	return ok && !ir.IsNilTypeDef(typeDef) && typeDef.Common().Anonymous
}

// ownerCandidate is a path of the type id, offered or taken.
type ownerCandidate struct {
	step *ownerStep
	id   ir.TypeID
}

// ownerPathWalk settles each anonymous type's path, the shortest first: a type
// settled at one length offers what it holds a path one longer.
type ownerPathWalk struct {
	types   ir.TypeRegistry
	visited map[ir.TypeID]bool // models whose members have been offered a path
	settled map[ir.TypeID]*ownerStep
	pending [][]ownerCandidate // by the length of the path offered
}

// settleAll settles every candidate pending, the shortest paths first. Each
// turn offers only longer ones, and a type is settled once, so it ends.
func (w *ownerPathWalk) settleAll() {
	for length := 0; length < len(w.pending); length++ {
		candidates := w.pending[length]
		w.pending[length] = nil
		w.settle(candidates)
	}
	w.pending = nil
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
	for _, candidate := range candidates {
		if w.settled[candidate.id] != nil {
			continue
		}
		if current := least[candidate.id]; current == nil || compareOwnerSteps(candidate.step, current) < 0 {
			least[candidate.id] = candidate.step
		}
	}
	taken := make([]ownerCandidate, 0, len(least))
	for id, step := range least {
		w.settled[id] = step
		taken = append(taken, ownerCandidate{step: step, id: id})
	}
	w.expandAll(taken)
}

// expandAll ranks the paths taken at one length and offers the path of what
// each type taking one holds, the least path first, as model needs.
func (w *ownerPathWalk) expandAll(taken []ownerCandidate) {
	slices.SortFunc(taken, func(left, right ownerCandidate) int { return compareOwnerSteps(left.step, right.step) })
	ranks := make([]int, len(taken))
	for i := range taken {
		ranks[i] = i + 1
		if i > 0 && compareOwnerSteps(taken[i-1].step, taken[i].step) == 0 {
			ranks[i] = ranks[i-1]
		}
	}
	for i, candidate := range taken {
		candidate.step.rank = ranks[i]
		w.expand(candidate.step, w.types[candidate.id])
	}
}

// expand offers the path of everything typeDef, named by step, holds.
func (w *ownerPathWalk) expand(step *ownerStep, typeDef ir.TypeDef) {
	offer := ownerVisitor(w.offer)
	switch node := typeDef.(type) {
	case *ir.Model:
		w.model(step, node)
	case *ir.Union:
		for i := range node.Variants {
			offer(step.child(node.Variants[i].Name), node.Variants[i].Type.Target)
		}
	case *ir.List:
		offer(step.position("item"), node.ElementType.Target)
		offer.decoded(step, node.Encoding)
	case *ir.MapT:
		offer.ref(step.position("key"), node.Key)
		offer(step.position("value"), node.Value.Target)
	case *ir.Tuple:
		for i := range node.ElementTypes {
			offer(step.position("item_"+strconv.Itoa(i+1)), node.ElementTypes[i].Target)
		}
		offer.ref(step.position("rest"), node.Rest)
	case *ir.Scalar:
		offer.ref(step.position("base"), node.Base)
		offer.decoded(step, node.Encoding)
	case *ir.Primitive, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		// Primitive, Enum, Literal, External and Any hold no type.
	default:
	}
}

// model offers the path of what irModel holds. The anonymous models it composes
// in place are part of it, so what they declare is named as its own, a step
// shorter than through the conjunct, and each conjunct takes a path of its own
// too, a union irModel narrows among them. A model is read once, for the least
// path reaching it, since any later one gives each member a greater path.
func (w *ownerPathWalk) model(step *ownerStep, irModel *ir.Model) {
	pending := []*ir.Model{irModel}
	for len(pending) > 0 {
		declaring := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if w.visited[declaring.ID] {
			continue
		}
		w.visited[declaring.ID] = true
		for _, conjunct := range composed(declaring) {
			w.offer(step.position("part"), conjunct.Target)
			if model, ok := w.types[conjunct.Target].(*ir.Model); ok && model != nil && model.Anonymous {
				pending = append(pending, model)
			}
		}
		for i := range declaring.Properties {
			w.property(step, &declaring.Properties[i])
		}
		w.catchAll(step, declaring.AdditionalProperties)
		w.routes(step, declaring.Discriminator)
	}
}

// property offers the path of what property, a member of what step names,
// holds: its type, what its encoding decodes to and its field arguments.
func (w *ownerPathWalk) property(step *ownerStep, property *ir.Property) {
	offer, at := ownerVisitor(w.offer), step.child(property.Name)
	offer(at, property.Type.Target)
	offer.decoded(at, property.Encoding)
	offer.params(at, property.Args)
}

// catchAll offers the path of what a catch-all types: its value, its key and
// each pattern's value.
func (w *ownerPathWalk) catchAll(step *ownerStep, extra *ir.AdditionalProperties) {
	if extra == nil {
		return
	}
	offer := ownerVisitor(w.offer)
	offer.ref(step.position("value"), extra.Value)
	offer.ref(step.position("key"), extra.Key)
	for i := range extra.Patterns {
		offer(step.position("pattern"), extra.Patterns[i].Value.Target)
	}
}

// routes offers the path of each subtype discriminator routes to, by the tag,
// since nothing else need hold an anonymous one.
func (w *ownerPathWalk) routes(step *ownerStep, discriminator *ir.Discriminator) {
	if discriminator == nil {
		return
	}
	for _, mapping := range []map[string]ir.TypeID{discriminator.Mapping, discriminator.DecodeOnlyRoutes} {
		for tag, target := range mapping {
			w.offer(step.child(ir.NamingFor(tag)), target)
		}
	}
	w.offer(step.position("default"), discriminator.Default)
}

// ownerPlace is where the document holds an anonymous type outside its
// registry, as in an operation's response. One held at several such places is
// no one place's: a place added later could have a lesser path, so the type is
// named by its own name, the hint its compiler composed.
type ownerPlace struct {
	step   *ownerStep
	shared bool // whether it is held at a place of another path too
}

// ownerRoots records the place of each anonymous type the document holds
// outside its registry.
type ownerRoots struct {
	types  ir.TypeRegistry
	places map[ir.TypeID]*ownerPlace
}

// hold records step as a place of the type id, where it is anonymous.
func (r ownerRoots) hold(step *ownerStep, id ir.TypeID) {
	if !isAnonymous(r.types, id) {
		return
	}
	place := r.places[id]
	if place == nil {
		r.places[id] = &ownerPlace{step: step}
		return
	}
	place.shared = place.shared || compareOwnerSteps(place.step, step) != 0
}

// restate is hold for a reference that can name again what a body of the same
// operation holds, as a stream names its content's item, and which is then no
// place of its own.
func (r ownerRoots) restate(step *ownerStep, ref *ir.TypeRef) {
	if ref == nil {
		return
	}
	if place := r.places[ref.Target]; place == nil || place.step.root() != step.root() {
		r.hold(step, ref.Target)
	}
}

// document records what each operation, service, channel, message and auth
// scheme of doc holds.
func (r ownerRoots) document(doc *ir.Document) {
	hold := ownerVisitor(r.hold)
	ir.ForEachOperation(doc, func(operation ir.Operation) { r.operation(&operation) })
	for i := range doc.Services {
		r.errors(newOwnerStep(doc.Services[i].Name), doc.Services[i].CommonErrors)
	}
	for _, channel := range doc.Channels {
		hold.params(newOwnerStep(channel.Name), channel.Params)
	}
	for _, message := range doc.Messages {
		at := newOwnerStep(message.Name)
		r.payload(at.position("payload"), &message.Payload)
		hold.ref(at.position("headers"), message.Headers)
	}
	for _, scheme := range doc.Auth {
		hold.ref(newOwnerStep(scheme.Name).position("credentials"), scheme.Credentials)
	}
}

// operation records what operation holds, each named from the operation and the
// role it plays there, the references that restate a body last.
func (r ownerRoots) operation(operation *ir.Operation) {
	hold, at := ownerVisitor(r.hold), newOwnerStep(operation.Name)
	hold.params(at, operation.Params)
	r.payload(at.position("request"), operation.Request)
	if rpc := operation.Bindings.RPC; rpc != nil {
		hold.ref(at.position("request"), rpc.InputType)
	}
	r.responses(at, operation.Responses)
	if response := operation.Default; response != nil {
		r.payload(at.position("default_response"), response.Payload)
		hold.headers(at.position("default_response"), response.Headers)
	}
	r.errors(at, operation.Errors)
	if stream := operation.RequestStream; stream != nil {
		r.restate(at.position("request_event"), stream.Events)
		r.restate(at.position("request_initial"), stream.Initial)
	}
	if stream := operation.ResponseStream; stream != nil {
		r.restate(at.position("event"), stream.Events)
		r.restate(at.position("initial"), stream.Initial)
	}
	if longRunning := operation.LongRunning; longRunning != nil {
		r.restate(at.position("polling"), longRunning.PollingType)
		r.restate(at.position("final"), longRunning.FinalType)
	}
}

// responses records what each of responses holds, under the operation step
// names. The one of the lowest success status is its response; any other says
// its status, so one declared above the lowest renames none.
func (r ownerRoots) responses(step *ownerStep, responses []ir.Response) {
	lowest := lowestSuccessStatus(responses)
	for i := range responses {
		response := &responses[i]
		at := step.position("response")
		if lowestStatus(response.Conditions) != lowest || response.Name.Source != "" {
			at = step.child(roleName(response.Name, "response"))
		}
		r.payload(at, response.Payload)
		ownerVisitor(r.hold).headers(at, response.Headers)
	}
}

// errors records what each of errorCases holds, under what step names. One
// answering every 4xx is the error; any other says its status.
func (r ownerRoots) errors(step *ownerStep, errorCases []ir.ErrorCase) {
	for i := range errorCases {
		errorCase := &errorCases[i]
		at := step.position("error")
		if !slices.Equal(errorCase.Conditions.StatusCodes, []ir.StatusRange{{From: 400, To: 499}}) || errorCase.Name.Source != "" {
			at = step.child(roleName(errorCase.Name, "error"))
		}
		r.payload(at, errorCase.Payload)
		ownerVisitor(r.hold).headers(at, errorCase.Headers)
	}
}

// roleName is the name of a response or an error case that is not its
// operation's plain one: its own where the source gives one, else its words,
// which its status gives, and then role.
func roleName(naming ir.Naming, role string) ir.Naming {
	if naming.Source != "" {
		return naming
	}
	if words := neutralWords(naming); words != "" {
		return ir.Naming{Hint: words + "_" + role}
	}
	return ir.Naming{Hint: role}
}

// lowestStatus is the least range statuses names, by its first status and then
// its last, so 200 is below 2XX. It is the zero range where it names none.
func lowestStatus(statuses ir.ResponseConditions) ir.StatusRange {
	if len(statuses.StatusCodes) == 0 {
		return ir.StatusRange{}
	}
	return slices.MinFunc(statuses.StatusCodes, compareStatusRanges)
}

// lowestSuccessStatus is the least range any of responses answers, leaving out
// the informational ones, which come before the response. One naming no status
// has the zero range, the least. Where each is informational it is the zero
// range too, which none of them answers.
func lowestSuccessStatus(responses []ir.Response) ir.StatusRange {
	var lowest ir.StatusRange
	found := false
	for i := range responses {
		status := lowestStatus(responses[i].Conditions)
		if status.From/100 == 1 || found && compareStatusRanges(status, lowest) >= 0 {
			continue
		}
		lowest, found = status, true
	}
	return lowest
}

// compareStatusRanges orders two ranges by their first status, then their last.
func compareStatusRanges(left, right ir.StatusRange) int {
	return cmp.Or(cmp.Compare(left.From, right.From), cmp.Compare(left.To, right.To))
}

// payload records what each content of payload holds.
func (r ownerRoots) payload(step *ownerStep, payload *ir.Payload) {
	if payload == nil {
		return
	}
	for i := range payload.Contents {
		content := &payload.Contents[i]
		r.hold(step, content.Type.Target)
		ownerVisitor(r.hold).ref(step.position("item"), content.Item)
		if content.File != nil {
			ownerVisitor(r.hold).ref(step.position("file"), content.File.Contents)
		}
		r.parts(step, content)
	}
}

// parts records the headers of each part of content.
func (r ownerRoots) parts(step *ownerStep, content *ir.Content) {
	hold := ownerVisitor(r.hold)
	if content.ItemEncoding != nil {
		hold.headers(step, content.ItemEncoding.Headers)
	}
	for _, encoding := range content.Encoding {
		hold.headers(step, encoding.Headers)
	}
	for _, catchAll := range content.CatchAllEncoding {
		if catchAll.Value != nil {
			hold.headers(step, catchAll.Value.Headers)
		}
		for _, encoding := range catchAll.Patterns {
			hold.headers(step, encoding.Headers)
		}
	}
}

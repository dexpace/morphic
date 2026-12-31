// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// OwnerPath returns the names that together name the anonymous type id, what
// holds it first and its own place last (docs/ir/derived-facts.md#owner-paths):
// for the enum a component Zone's member plan holds, Zone and plan. It is false
// for a type the source names, for one the document does not declare and for
// one nothing named holds. The slice is the caller's.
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
	holder *ownerStep
	name   ir.Naming
	length int
}

// then returns the step naming what the thing s names holds at name.
func (s *ownerStep) then(name ir.Naming) *ownerStep {
	if s == nil {
		return &ownerStep{name: name, length: 1}
	}
	return &ownerStep{holder: s, name: name, length: s.length + 1}
}

// thenWords is then for a place the source writes no name for, named by words
// in the IR's neutral form.
func (s *ownerStep) thenWords(words string) *ownerStep {
	return s.then(ir.Naming{Hint: words})
}

// path returns the names of the steps to s, the first first, leaving out one
// that holds no name, which no target could render. A nil s has none.
func (s *ownerStep) path() []ir.Naming {
	var names []ir.Naming
	for step := s; step != nil; step = step.holder {
		if step.name.Source != "" || neutralWords(step.name) != "" {
			names = append(names, step.name)
		}
	}
	slices.Reverse(names)
	return names
}

// compareOwnerSteps orders two paths of one length by the first name they
// differ at, so of two paths to a type the one taken depends on the names alone
// and never on the order the document declares them in. It climbs both until
// they meet.
func compareOwnerSteps(left, right *ownerStep) int {
	order := 0
	for left != right {
		if here := compareNamings(left.name, right.name); here != 0 {
			order = here
		}
		left, right = left.holder, right.holder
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

// ownerOffer proposes step as the path of the type id.
type ownerOffer struct {
	step *ownerStep
	id   ir.TypeID
}

// ownerPathWalk settles each anonymous type's path, the shortest first: a type
// settled at one length offers what it holds a path one longer.
type ownerPathWalk struct {
	types   ir.TypeRegistry
	inline  map[ir.TypeID]bool // anonymous models another model composes
	settled map[ir.TypeID]*ownerStep
	pending [][]ownerOffer // by the length of the path offered
}

// newOwnerPaths derives the owner path of every anonymous type of doc that
// something named holds. A nil doc has none.
func newOwnerPaths(doc *ir.Document) map[ir.TypeID]*ownerStep {
	if doc == nil {
		return nil
	}
	walk := &ownerPathWalk{types: doc.Types, inline: inlineConjuncts(doc.Types), settled: map[ir.TypeID]*ownerStep{}}
	roots := ownerRoots{walk: walk, bodies: map[ir.TypeID]*body{}}
	roots.document(doc)
	for id, held := range roots.bodies {
		if !held.shared {
			walk.offerAll(id, held.steps)
		}
	}
	for _, typeDef := range doc.Types {
		if !ir.IsNilTypeDef(typeDef) && !typeDef.Common().Anonymous {
			walk.expand((*ownerStep)(nil).then(typeDef.Common().Name), typeDef)
		}
	}
	walk.settleAll()
	for id, held := range roots.bodies {
		if name := doc.Types[id].Common().Name; held.shared && neutralWords(name) != "" {
			held.steps = []*ownerStep{(*ownerStep)(nil).then(name)}
		}
		walk.offerAll(id, held.steps)
	}
	walk.settleAll()
	return walk.settled
}

// settleAll settles every offer pending, the shortest paths first. Each turn
// offers only longer ones, and a type is settled once, so it ends.
func (w *ownerPathWalk) settleAll() {
	for length := 0; length < len(w.pending); length++ {
		offers := w.pending[length]
		w.pending[length] = nil
		w.settle(offers)
	}
	w.pending = nil
}

// offerAll offers each of steps to the type id.
func (w *ownerPathWalk) offerAll(id ir.TypeID, steps []*ownerStep) {
	for _, step := range steps {
		w.offer(id, step)
	}
}

// offer proposes step as the path of the type id, where it is anonymous.
func (w *ownerPathWalk) offer(id ir.TypeID, step *ownerStep) {
	typeDef, ok := w.types[id]
	if !ok || ir.IsNilTypeDef(typeDef) || !typeDef.Common().Anonymous {
		return
	}
	for len(w.pending) <= step.length {
		w.pending = append(w.pending, nil)
	}
	w.pending[step.length] = append(w.pending[step.length], ownerOffer{id: id, step: step})
}

// ref offers step to the type ref names, when there is a reference.
func (w *ownerPathWalk) ref(ref *ir.TypeRef, step *ownerStep) {
	if ref != nil {
		w.offer(ref.Target, step)
	}
}

// decoded offers step's content to the type encoding says a value holds once
// decoded.
func (w *ownerPathWalk) decoded(encoding *ir.Encoding, step *ownerStep) {
	if encoding != nil {
		w.ref(encoding.Schema, step.thenWords("content"))
	}
}

// settle gives each type offered a path here, and none shorter, the least of
// those offered, and then offers what the type holds.
func (w *ownerPathWalk) settle(offers []ownerOffer) {
	least := map[ir.TypeID]*ownerStep{}
	for _, offered := range offers {
		if w.settled[offered.id] != nil {
			continue
		}
		if held := least[offered.id]; held == nil || compareOwnerSteps(offered.step, held) < 0 {
			least[offered.id] = offered.step
		}
	}
	for id, step := range least {
		w.settled[id] = step
		w.expand(step, w.types[id])
	}
}

// expand offers the path of everything typeDef, named by step, holds.
func (w *ownerPathWalk) expand(step *ownerStep, typeDef ir.TypeDef) {
	switch node := typeDef.(type) {
	case *ir.Model:
		w.model(step, node)
	case *ir.Union:
		for i := range node.Variants {
			w.ref(&node.Variants[i].Type, step.then(node.Variants[i].Name))
		}
	case *ir.List:
		w.ref(&node.ElementType, step.thenWords("item"))
		w.decoded(node.Encoding, step)
	case *ir.MapT:
		w.ref(node.Key, step.thenWords("key"))
		w.ref(&node.Value, step.thenWords("value"))
	case *ir.Tuple:
		for i := range node.ElementTypes {
			w.ref(&node.ElementTypes[i], step.thenWords("item_"+strconv.Itoa(i+1)))
		}
		w.ref(node.Rest, step.thenWords("rest"))
	case *ir.Scalar:
		w.ref(node.Base, step.thenWords("base"))
		w.decoded(node.Encoding, step)
	case *ir.Primitive, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		// Primitive, Enum, Literal, External and Any hold no type.
	default:
	}
}

// model offers the path of what irModel holds. The anonymous models irModel
// composes in place are part of it, so what they hold is named as irModel's
// own, a step shorter than through the conjunct. A conjunct takes a path of its
// own, a union irModel narrows among them.
func (w *ownerPathWalk) model(step *ownerStep, irModel *ir.Model) {
	for _, part := range composedInPlace(w.types, w.inline, irModel) {
		for _, conjunct := range composed(part) {
			w.offer(conjunct.Target, step.thenWords("part"))
		}
		for i := range part.Properties {
			w.property(step, &part.Properties[i])
		}
		w.catchAll(step, part.AdditionalProperties)
	}
}

// property offers the path of what property, a member of what step names,
// holds: its type, what its encoding decodes to and its field arguments.
func (w *ownerPathWalk) property(step *ownerStep, property *ir.Property) {
	at := step.then(property.Name)
	w.ref(&property.Type, at)
	w.decoded(property.Encoding, at)
	w.params(at, property.Args)
}

// params offers the path of the type each of parameters takes and of what its
// encoding decodes to.
func (w *ownerPathWalk) params(step *ownerStep, parameters []ir.Parameter) {
	for i := range parameters {
		at := step.then(parameters[i].Name)
		w.ref(&parameters[i].Type, at)
		w.decoded(parameters[i].Encoding, at)
	}
}

// catchAll offers the path of what a catch-all types: its value, its key and
// each pattern's value.
func (w *ownerPathWalk) catchAll(step *ownerStep, extra *ir.AdditionalProperties) {
	if extra == nil {
		return
	}
	w.ref(extra.Value, step.thenWords("value"))
	w.ref(extra.Key, step.thenWords("key"))
	for i := range extra.Patterns {
		w.ref(&extra.Patterns[i].Value, step.thenWords("pattern"))
	}
}

// headers offers the path of each header's type and of what its encoding
// decodes to. A header holds no field arguments, so its Args are not read.
func (w *ownerPathWalk) headers(step *ownerStep, headers []ir.Header) {
	for i := range headers {
		at := step.then(headers[i].Name)
		w.ref(&headers[i].Type, at)
		w.decoded(headers[i].Encoding, at)
	}
}

// ownerRoots offers the path of every type the document holds outside its
// registry but its bodies', which it records.
type ownerRoots struct {
	walk   *ownerPathWalk
	bodies map[ir.TypeID]*body
}

// body is an anonymous type operations hold as a body, with each path they give
// it. One several hold is no one operation's, and an operation declared later
// could give it a lesser path, so a declared type's names it, else its own
// name, the hint its compiler composed of the component declaring it, does.
type body struct {
	steps     []*ownerStep
	operation ir.OperationID // the first to hold it
	shared    bool           // whether another does too
}

// document offers what each operation, service, channel, message and auth
// scheme of doc holds.
func (r ownerRoots) document(doc *ir.Document) {
	ir.ForEachOperation(doc, func(operation ir.Operation) { r.operation(&operation) })
	for i := range doc.Services {
		service := (*ownerStep)(nil).then(doc.Services[i].Name)
		r.errors("", service, doc.Services[i].CommonErrors)
	}
	for _, channel := range doc.Channels {
		r.walk.params((*ownerStep)(nil).then(channel.Name), channel.Params)
	}
	for _, message := range doc.Messages {
		at := (*ownerStep)(nil).then(message.Name)
		r.payload("", at.thenWords("payload"), &message.Payload)
		r.walk.ref(message.Headers, at.thenWords("headers"))
	}
	for _, scheme := range doc.Auth {
		r.walk.ref(scheme.Credentials, (*ownerStep)(nil).then(scheme.Name).thenWords("credentials"))
	}
}

// operation offers what operation holds, each named from the operation and the
// role it plays there. A body of its lowest success status is its response; any
// other says its status, so one declared above the lowest renames none.
func (r ownerRoots) operation(operation *ir.Operation) {
	at := (*ownerStep)(nil).then(operation.Name)
	r.walk.params(at, operation.Params)
	r.payload(operation.ID, at.thenWords("request"), operation.Request)
	r.stream(at.thenWords("request_event"), at.thenWords("request_initial"), operation.RequestStream)
	if rpc := operation.Bindings.RPC; rpc != nil {
		r.walk.ref(rpc.InputType, at.thenWords("request"))
	}
	lowest := lowestStatus(operation.Responses)
	for i := range operation.Responses {
		response := &operation.Responses[i]
		step := at.thenWords("response")
		if status := firstStatus(response.Conditions); status != lowest || response.Name.Source != "" {
			step = at.then(roleName(response.Name, "response"))
		}
		r.payload(operation.ID, step, response.Payload)
		r.walk.headers(step, response.Headers)
	}
	if response := operation.Default; response != nil {
		step := at.thenWords("default_response")
		r.payload(operation.ID, step, response.Payload)
		r.walk.headers(step, response.Headers)
	}
	r.stream(at.thenWords("event"), at.thenWords("initial"), operation.ResponseStream)
	if lro := operation.LongRunning; lro != nil {
		r.walk.ref(lro.PollingType, at.thenWords("polling"))
		r.walk.ref(lro.FinalType, at.thenWords("final"))
	}
	r.errors(operation.ID, at, operation.Errors)
}

// errors offers what each of errorCases holds, under what step names. One
// answering every 4xx is the error; any other says its status.
func (r ownerRoots) errors(operation ir.OperationID, step *ownerStep, errorCases []ir.ErrorCase) {
	for i := range errorCases {
		errorCase := &errorCases[i]
		at := step.thenWords("error")
		if !slices.Equal(errorCase.Conditions.StatusCodes, []ir.StatusRange{{From: 400, To: 499}}) || errorCase.Name.Source != "" {
			at = step.then(roleName(errorCase.Name, "error"))
		}
		r.payload(operation, at, errorCase.Payload)
		r.walk.headers(at, errorCase.Headers)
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

// firstStatus is the lowest status conditions names, 0 where it names none.
func firstStatus(conditions ir.ResponseConditions) int {
	lowest := 0
	for _, status := range conditions.StatusCodes {
		if lowest == 0 || status.From < lowest {
			lowest = status.From
		}
	}
	return lowest
}

// lowestStatus is the lowest status any of responses names, 0 where one names
// none.
func lowestStatus(responses []ir.Response) int {
	lowest := 0
	for i := range responses {
		if status := firstStatus(responses[i].Conditions); i == 0 || status < lowest {
			lowest = status
		}
	}
	return lowest
}

// stream offers the event and initial-message types of a stream.
func (r ownerRoots) stream(event, initial *ownerStep, streamDetail *ir.StreamDetail) {
	if streamDetail != nil {
		r.walk.ref(streamDetail.Events, event)
		r.walk.ref(streamDetail.Initial, initial)
	}
}

// payload offers what each content of payload holds, and records its own type
// as a body of operation, "" for a payload no operation holds.
func (r ownerRoots) payload(operation ir.OperationID, step *ownerStep, payload *ir.Payload) {
	if payload == nil {
		return
	}
	for i := range payload.Contents {
		content := &payload.Contents[i]
		r.body(operation, content.Type.Target, step)
		r.walk.ref(content.Item, step.thenWords("item"))
		if content.File != nil {
			r.walk.ref(content.File.Contents, step.thenWords("file"))
		}
		r.parts(step, content)
	}
}

// body records that operation holds the type id as a body at step.
func (r ownerRoots) body(operation ir.OperationID, id ir.TypeID, step *ownerStep) {
	typeDef, ok := r.walk.types[id]
	if !ok || ir.IsNilTypeDef(typeDef) || !typeDef.Common().Anonymous {
		return
	}
	held := r.bodies[id]
	if held == nil {
		held = &body{operation: operation}
		r.bodies[id] = held
	}
	held.shared = held.shared || held.operation != operation
	held.steps = append(held.steps, step)
}

// parts offers the headers of each part of content.
func (r ownerRoots) parts(step *ownerStep, content *ir.Content) {
	if content.ItemEncoding != nil {
		r.walk.headers(step, content.ItemEncoding.Headers)
	}
	for _, part := range content.Encoding {
		r.walk.headers(step, part.Headers)
	}
	for _, catchAll := range content.CatchAllEncoding {
		if catchAll.Value != nil {
			r.walk.headers(step, catchAll.Value.Headers)
		}
		for _, part := range catchAll.Patterns {
			r.walk.headers(step, part.Headers)
		}
	}
}

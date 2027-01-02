// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts

import (
	"cmp"
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/stronglyconnected"
)

// ownerRoots records the position of each anonymous type the document holds
// outside its registry, as in an operation's response, by the last step of the
// path it gives. A type held at several is named by none, as an owner added
// later could give it a lesser path, so its one step is its own name, the hint
// its compiler composed.
type ownerRoots struct {
	types     ir.TypeRegistry
	positions map[ir.TypeID]*ownerStep
	fallbacks map[ir.TypeID]*ownerStep // positions naming only a type no other gives a path
}

// hold records step as a position of the type id, where it is anonymous.
func (r ownerRoots) hold(step *ownerStep, id ir.TypeID) {
	if !isAnonymous(r.types, id) {
		return
	}
	held := r.positions[id]
	if held != nil && (held.root() != step.root() || compareOwnerSteps(held, step) != 0) {
		step = newOwnerStep(r.types[id].Common().Name)
	}
	r.positions[id] = step
}

// holdFallback records step as the position of the type ref names where no
// other, a body's at any depth among them, gives it a path: a stream or a
// long-running operation can name again what a body holds, and owns none of it
// then. Of two an operation gives, the one of the lesser path is kept.
func (r ownerRoots) holdFallback(step *ownerStep, ref *ir.TypeRef) {
	if ref == nil || !isAnonymous(r.types, ref.Target) {
		return
	}
	held := r.fallbacks[ref.Target]
	switch {
	case held == nil:
		r.fallbacks[ref.Target] = step
	case held.root() != step.root():
		r.fallbacks[ref.Target] = newOwnerStep(r.types[ref.Target].Common().Name)
	case compareOwnerSteps(step, held) < 0:
		r.fallbacks[ref.Target] = step
	}
}

// share names by itself each anonymous type that two owners of positions reach,
// two operations say, at a position or beneath one. What is reached through such
// a type alone is beneath it and has no other owner.
func share(types ir.TypeRegistry, positions map[ir.TypeID]*ownerStep) {
	if len(positions) == 0 {
		return
	}
	index, ids := map[ir.TypeID]int{}, []ir.TypeID{}
	for id := range types {
		if isAnonymous(types, id) {
			index[id] = len(ids)
			ids = append(ids, id)
		}
	}
	reach := newOwnerReach(heldTypes(types, ids, index))
	for id, step := range positions {
		reach.add(index[id], step.root())
	}
	reach.settle()
	for vertex, shared := range reach.shared {
		if shared {
			positions[ids[vertex]] = newOwnerStep(types[ids[vertex]].Common().Name)
		}
	}
}

// heldTypes returns, for each of ids, the types it holds, each by its position
// in ids, which index gives.
func heldTypes(types ir.TypeRegistry, ids []ir.TypeID, index map[ir.TypeID]int) [][]int {
	held := make([][]int, len(ids))
	for vertex, id := range ids {
		ownerVisitor(func(_ *ownerStep, target ir.TypeID) {
			if to, ok := index[target]; ok {
				held[vertex] = append(held[vertex], to)
			}
		}).held(&ownerStep{}, types[id])
	}
	return held
}

// ownerReach finds which vertices of a graph one owner alone reaches.
type ownerReach struct {
	next       [][]int      // the edges out of each vertex
	components [][]int      // its strongly connected components, each after those its edges reach
	component  []int        // the component of each vertex
	owners     []*ownerStep // an owner reaching each vertex, nil where none is known to
	shared     []bool       // whether another reaches it too
}

// newOwnerReach returns the reach over the graph next, with no owner yet.
func newOwnerReach(next [][]int) *ownerReach {
	reach := &ownerReach{next: next, components: stronglyconnected.Components(next), component: make([]int, len(next)),
		owners: make([]*ownerStep, len(next)), shared: make([]bool, len(next))}
	for i, members := range reach.components {
		for _, vertex := range members {
			reach.component[vertex] = i
		}
	}
	return reach
}

// add records that owner reaches vertex.
func (r *ownerReach) add(vertex int, owner *ownerStep) {
	r.shared[vertex] = r.shared[vertex] || r.owners[vertex] != nil && r.owners[vertex] != owner
	r.owners[vertex] = owner
}

// settle passes each owner along the graph, a component after every one
// reaching it.
func (r *ownerReach) settle() {
	for _, members := range slices.Backward(r.components) {
		r.settleComponent(members)
		for _, vertex := range members {
			for _, to := range r.next[vertex] {
				if r.component[to] != r.component[vertex] && r.owners[vertex] != nil {
					r.add(to, r.owners[vertex])
				}
			}
		}
	}
}

// settleComponent gives each of members, a component, its owner. One owner
// reaching it owns each. Where several do, a vertex they all enter it by is
// shared, and owns the rest; entering it by several, they leave each shared.
func (r *ownerReach) settleComponent(members []int) {
	var entries []int
	several := false
	for _, vertex := range members {
		if r.owners[vertex] != nil {
			entries = append(entries, vertex)
			several = several || r.shared[vertex] || r.owners[vertex] != r.owners[entries[0]]
		}
	}
	if len(entries) == 0 {
		return
	}
	owner := r.owners[entries[0]]
	if several {
		owner = &ownerStep{}
	}
	for _, vertex := range members {
		if several && len(entries) > 1 {
			owner = &ownerStep{}
			r.shared[vertex] = true
		}
		r.owners[vertex] = owner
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
// role it plays there, the references that can name a body's type again last.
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
		r.holdFallback(at.position("request_event"), stream.Events)
		r.holdFallback(at.position("request_initial"), stream.Initial)
	}
	if stream := operation.ResponseStream; stream != nil {
		r.holdFallback(at.position("event"), stream.Events)
		r.holdFallback(at.position("initial"), stream.Initial)
	}
	if longRunning := operation.LongRunning; longRunning != nil {
		r.holdFallback(at.position("polling"), longRunning.PollingType)
		r.holdFallback(at.position("final"), longRunning.FinalType)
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

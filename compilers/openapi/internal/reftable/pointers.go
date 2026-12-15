// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
)

// readPointer reads pointer from the root of document id, as RFC 6901 reads
// it, and through each reference object it passes, into what that object's
// chain ends on (through), settling each such chain first.
func (r *resolver) readPointer(id DocID, pointer jsontext.Pointer) (pointerReading, Reason) {
	result, reason, _ := r.readFrom(id, pointer, true)
	return result, reason
}

// readFrom is readPointer. With settle false it settles no chain: where it reaches a
// reference object whose chain is not settled, it stops and returns that
// chain's key as what it needs, so the read can be made again once that one is
// (objects.settle). The pointer read so far is kept as bytes and spelled
// into the reading only where one is passed or returned, so a read costs its
// pointer's length rather than its square.
func (r *resolver) readFrom(id DocID, pointer jsontext.Pointer, settle bool) (pointerReading, Reason, objectKey) {
	doc := r.docs.at(id)
	rootReading := pointerReading{at: DocumentPointer{Doc: id}, node: doc.root, state: doc.rootState()}
	// grammar is the state the grammar places rootReading's position at, which
	// says where a reference object sits: rootReading's own in the source, and
	// in another OpenAPI document what it places there although rootReading
	// reads raw YAML, which no model holds (loadedDocument.identityState).
	grammar := doc.identityState()
	var soFar []byte
	tokens := 0
	for token := range pointer.Tokens() {
		if tokens++; tokens > maxPointerTokens || !r.work.spend(1) {
			return rootReading.spelledAs(soFar), NoTarget, objectKey{}
		}
		if kind, isRef := refKinds[grammar]; isRef && r.docs.at(rootReading.at.Doc).writesRef(rootReading.node) {
			next, reason, need := r.through(rootReading.spelledAs(soFar), kind, token, settle)
			if reason != NoReason || need.kind != 0 {
				return next, reason, need
			}
			rootReading, soFar = next, append(soFar[:0], next.at.Pointer...)
		}
		curDoc := r.docs.at(rootReading.at.Doc)
		child := curDoc.child(rootReading.node, token)
		if child == nil {
			return rootReading.spelledAs(soFar), curDoc.absent(rootReading.node), objectKey{}
		}
		soFar = jsonpointer.AppendEscaped(append(soFar, '/'), token)
		rootReading = pointerReading{at: DocumentPointer{Doc: rootReading.at.Doc}, node: child, grammarPlace: rootReading.below(token)}
		grammar = step(grammar, token)
	}
	return rootReading.spelledAs(soFar), NoReason, objectKey{}
}

// through carries from, a reference object of kind with token left to
// read, on to where its chain ends, read at from's state afresh
// (grammarPlace): a pointer through a response reads on in the response it names, in
// whichever document. A path item's token the mapping writes beside its $ref is
// read where it is written, as a mount keeps the nearer layer
// (docs/compilers/openapi.md#path-item-ref-fields). A chain that does not
// resolve is Unpassable, and one that waits for documents a pass has yet to
// read is PendingExternalDocumentRead. Without settle, a chain not settled is
// returned as what the read needs.
func (r *resolver) through(from pointerReading, kind RefKind, token string, settle bool) (pointerReading, Reason, objectKey) {
	if kind == RefPathItem && token != "$ref" && r.docs.at(from.at.Doc).child(from.node, token) != nil {
		return from, NoReason, objectKey{}
	}
	key := objectKey{at: from.at, kind: kind}
	chain, isSettled := r.objs.chains[key]
	if !isSettled && settle && !r.wait.onObjects[key] {
		r.objs.settle(key)
		chain, isSettled = r.objs.chains[key]
	}
	switch {
	case !isSettled && r.wait.onObjects[key]:
		return from, PendingExternalDocumentRead, objectKey{}
	case !isSettled && !settle:
		return from, NoReason, key
	case chain.Status != Resolved:
		// A chain the budget left unsettled is no chain that resolved: the hop
		// reading through it is answered OverBudget (resolver.hop).
		return from, Unpassable, objectKey{}
	}
	return pointerReading{at: chain.End, node: r.docs.node(chain.End), state: from.state}, NoReason, objectKey{}
}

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
func (b *binder) readPointer(id DocID, pointer jsontext.Pointer) (reading, Reason) {
	reading, reason, _ := b.readFrom(id, pointer, true)
	return reading, reason
}

// readFrom is readPointer. With settle false it settles no chain: where it reaches a
// reference object whose chain is not settled, it stops and returns that
// chain's key as what it needs, so the read can be made again once that one is
// (objects.settle). The pointer read so far is kept as bytes and spelled
// into the reading only where one is passed or returned, so a read costs its
// pointer's length rather than its square.
func (b *binder) readFrom(id DocID, pointer jsontext.Pointer, settle bool) (reading, Reason, objectKey) {
	rootReading := reading{at: DocumentPointer{Doc: id}, node: b.docs.list[id].root, state: b.docs.rootState(id)}
	// grammar is the state the grammar places readingValue's position at, which
	// says where a reference object sits: readingValue's own in the source,
	// and in another OpenAPI document what it places there although
	// readingValue reads raw YAML, which no model holds (docs.identityState).
	grammar := b.docs.identityState(id)
	var soFar []byte
	tokens := 0
	for token := range pointer.Tokens() {
		if tokens++; tokens > maxPointerTokens || !b.work.spend(1) {
			return rootReading.spelledAs(soFar), NoTarget, objectKey{}
		}
		if kind, isRef := refKinds[grammar]; isRef && b.docs.writesRef(rootReading) {
			next, reason, need := b.through(rootReading.spelledAs(soFar), kind, token, settle)
			if reason != NoReason || need.kind != 0 {
				return next, reason, need
			}
			rootReading, soFar = next, append(soFar[:0], next.at.Pointer...)
		}
		child := b.docs.child(rootReading.at.Doc, rootReading.node, token)
		if child == nil {
			return rootReading.spelledAs(soFar), b.docs.absent(rootReading.at.Doc, rootReading.node), objectKey{}
		}
		soFar = jsonpointer.AppendEscaped(append(soFar, '/'), token)
		rootReading = reading{at: DocumentPointer{Doc: rootReading.at.Doc}, node: child, place: rootReading.below(token)}
		grammar = step(grammar, token)
	}
	return rootReading.spelledAs(soFar), NoReason, objectKey{}
}

// writesRef reports whether reading, read at a reference object's state,
// writes a $ref, which makes it a reference.
func (d *docs) writesRef(reading reading) bool {
	_, ok := d.refOf(reading.at.Doc, reading.node)
	return ok
}

// through carries from, a reference object of kind with token left to
// read, on to where its chain ends, read at from's state afresh
// (place): a pointer through a response reads on in the response it names, in
// whichever document. A path item's token the mapping writes beside its $ref is
// read where it is written, as a mount keeps the nearer layer
// (docs/compilers/openapi.md#path-item-ref-fields). A chain that does not
// resolve is Unpassable, and one that waits for documents a pass has yet to
// read is PendingExternalDocumentRead. Without settle, a chain not settled is
// returned as what the read needs.
func (b *binder) through(from reading, kind RefKind, token string, settle bool) (reading, Reason, objectKey) {
	if kind == RefPathItem && token != "$ref" && b.docs.child(from.at.Doc, from.node, token) != nil {
		return from, NoReason, objectKey{}
	}
	key := objectKey{at: from.at, kind: kind}
	chain, settled := b.objs.chains[key]
	if !settled && settle && !b.wait.onObjects[key] {
		b.objs.settle(key)
		chain, settled = b.objs.chains[key]
	}
	switch {
	case !settled && b.wait.onObjects[key]:
		return from, PendingExternalDocumentRead, objectKey{}
	case !settled && !settle:
		return from, NoReason, key
	case chain.Status != Resolved:
		// A chain the budget left unsettled is no chain that resolved: the hop
		// reading through it is answered OverBudget (binder.hop).
		return from, Unpassable, objectKey{}
	}
	return reading{at: chain.End, node: b.docs.node(chain.End), state: from.state}, NoReason, objectKey{}
}

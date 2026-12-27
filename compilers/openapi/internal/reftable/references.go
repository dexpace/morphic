// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/refuri"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
)

// objectKey is a position read as a Reference Object of a kind.
type objectKey struct {
	at   DocumentPointer
	kind RefKind
}

// objects is what a pass of the binder reads of reference objects: the hop
// each writes, read once whatever kind it is read as, and the chain each
// settles to, read as a kind. Its reads go through the resolver, whose pointer
// reads come back to it for each reference object they pass.
type objects struct {
	res    *resolver
	loops  *[]Loop
	hops   map[DocumentPointer]objectHop
	chains map[objectKey]Chain
}

// objectHop is the hop of the $ref a reference object writes, whichever kind
// it is read as, with what a kind is checked against (ofKind): the state the
// grammar reads its target at, whether that holds a mapping, and whether that
// writes a $ref, which a chain follows on.
type objectHop struct {
	hop     Hop
	target  grammarState
	mapping bool
	refs    bool
}

// hopAt is the hop of the reference object at documentPointer, read once and
// remembered, or the chain its pointer passes that must be settled first,
// having remembered nothing (settle).
func (o *objects) hopAt(documentPointer DocumentPointer) (objectHop, objectKey) {
	if cached, ok := o.hops[documentPointer]; ok {
		return cached, objectKey{}
	}
	if o.res.work.over() {
		o.hops[documentPointer] = objectHop{hop: Hop{Status: OverBudget}}
		return o.hops[documentPointer], objectKey{}
	}
	ref := o.refAt(documentPointer)
	landed, need := o.readRef(documentPointer.Doc, ref)
	if need.kind != 0 {
		return objectHop{}, need
	}
	if o.res.work.over() {
		landed = objectHop{hop: Hop{Ref: ref, Status: OverBudget}}
	}
	o.hops[documentPointer] = landed
	if landed.hop.Reason == PendingExternalDocumentRead {
		o.res.wait.heldObjects = append(o.res.wait.heldObjects, documentPointer)
	}
	return landed, objectKey{}
}

// readRef reads ref, a reference object's $ref written in document id: its
// document part as a schema's is (named), against id, which no $id rebases,
// and its fragment, empty, naming that document's root, or a JSON pointer read
// as RFC 6901 and the decoder read one, not as the parser's resolver does
// (docs/parser-library.md#trailing-empty-token,
// docs/parser-library.md#merge-list-pointer,
// docs/parser-library.md#pointer-token-range). A plain name, a second '#', an
// invalid escape or bytes that are not UTF-8 name no object. Where the pointer
// passes a reference whose chain is not settled, nothing is read and that
// chain is returned as what it needs.
func (o *objects) readRef(id DocID, ref string) (objectHop, objectKey) {
	hop := Hop{Ref: ref, Status: Unresolved}
	uri, frag, _ := strings.Cut(ref, "#")
	pointer := refuri.Pointer(ref)
	if strings.Contains(frag, "#") || pointer != "" && !strings.HasPrefix(string(pointer), "/") ||
		!pointer.IsValid() || !utf8.ValidString(string(pointer)) {
		hop.Reason = BadPointer
		return objectHop{hop: hop}, objectKey{}
	}
	to, reason, detail := o.res.named(o.res.resources.document(id), uri)
	if reason != NoReason {
		hop.Reason, hop.Detail = reason, detail
		return objectHop{hop: hop}, objectKey{}
	}
	target, reason, need := o.res.readFrom(to.root.Doc, to.root.Pointer+pointer, false)
	switch {
	case need.kind != 0:
		return objectHop{}, need
	case reason == NoTarget && to.namedByDollarID:
		hop.Reason, hop.Detail = NoResourceTarget, to.uri
	case reason != NoReason:
		hop.Reason = reason
	default:
		hop.Status, hop.Target, hop.Role = Resolved, target.at, target.role()
	}
	node := yamltree.Deref(target.node)
	_, refs := o.res.docs.at(target.at.Doc).refOf(node)
	return objectHop{hop: hop, target: target.state, mapping: node != nil && node.Kind == yaml.MappingNode, refs: refs}, objectKey{}
}

// ofKind is hopEntry read as a hop of a reference object of kind:
// hopEntry itself where it lands on a mapping the grammar reads as an
// object of kind, or raw YAML it reads as one, and NotObject where it lands on
// anything else, such as an object of another kind, a schema, a value, or no
// mapping.
func ofKind(hopEntry objectHop, kind RefKind) Hop {
	if hopEntry.hop.Status != Resolved || hopEntry.mapping && (hopEntry.target == kind.state() || hopEntry.target == sRaw) {
		return hopEntry.hop
	}
	return Hop{Ref: hopEntry.hop.Ref, Status: Unresolved, Reason: NotObject, Detail: kind.String()}
}

// settle settles the chain of the reference object key, and before it
// each chain the pointer of a hop on it passes, and each one theirs pass, held
// on an explicit stack rather than recursed into: a chain whose hop needs
// another is tried again once that one is settled. A chain needed while it is
// already on the stack closes a cycle of reads each needing the next, none of
// which can resolve before another, so each hop reading one of them is
// settled Unpassable, whichever the cycle was entered from.
func (o *objects) settle(key objectKey) {
	type settleFrame struct {
		key objectKey
		at  DocumentPointer
	}
	stack := []settleFrame{{key: key}}
	on := map[objectKey]int{key: 0}
	for len(stack) > 0 && !o.res.work.over() && !o.res.work.cancelled() {
		top := len(stack) - 1
		if _, done := o.chains[stack[top].key]; done || o.res.wait.onObjects[stack[top].key] {
			delete(on, stack[top].key)
			stack = stack[:top]
			continue
		}
		at, need := o.chain(stack[top].key)
		if need.kind == 0 {
			continue
		}
		stack[top].at = at
		if i, cyclic := on[need]; cyclic {
			for _, entry := range stack[i:] {
				o.hops[entry.at] = objectHop{hop: Hop{Ref: o.refAt(entry.at), Status: Unresolved, Reason: Unpassable}}
			}
			for _, entry := range stack[i+1:] {
				delete(on, entry.key)
			}
			stack = stack[:i+1]
			continue
		}
		on[need] = len(stack)
		stack = append(stack, settleFrame{key: need})
	}
}

// refAt is the $ref the reference object at documentPointer writes, or the key
// a requirement key at documentPointer is read by (finder.requirementKeys).
func (o *objects) refAt(documentPointer DocumentPointer) string {
	if key, ok := o.res.docs.keyRefs[documentPointer]; ok {
		return key
	}
	ref, _ := o.res.docs.at(documentPointer.Doc).refOf(o.res.docs.node(documentPointer))
	return ref
}

// chain settles where the chain of the reference object key ends,
// following each hop while its target is an object of the kind and writes a
// $ref, and every position it passes with it, as binder.chain does a schema
// $ref's. A chain encountering a hop held for documents the pass has yet to
// read waits, and is settled later (deferredWaits). Where a hop's pointer
// needs another chain settled first, it returns that hop's position and that
// chain, having settled nothing.
func (o *objects) chain(key objectKey) (DocumentPointer, objectKey) {
	var path []DocumentPointer
	on := map[DocumentPointer]int{}
	var end Chain
	for documentPointer := key.at; ; {
		keyed := objectKey{at: documentPointer, kind: key.kind}
		if chain, done := o.chains[keyed]; done {
			end = chain
			break
		}
		if o.res.wait.onObjects[keyed] {
			o.waitOn(path, key.kind)
			return DocumentPointer{}, objectKey{}
		}
		if i, looped := on[documentPointer]; looped {
			o.closeLoop(path[i:], key.kind)
			path, end = path[:i], Chain{Status: Cyclic}
			break
		}
		resolvedHop, need := o.hopAt(documentPointer)
		if need.kind != 0 {
			return documentPointer, need
		}
		if resolvedHop.hop.Status == OverBudget {
			end = Chain{Status: OverBudget}
			break
		}
		on[documentPointer] = len(path)
		path = append(path, documentPointer)
		hop := ofKind(resolvedHop, key.kind)
		if hop.Status != Resolved && hop.Reason == PendingExternalDocumentRead {
			o.waitOn(path, key.kind)
			return DocumentPointer{}, objectKey{}
		}
		if hop.Status != Resolved {
			end = Chain{Status: Unresolved}
			break
		}
		o.res.find.landedObject(hop.Target, key.kind, resolvedHop.target != key.kind.state())
		if !resolvedHop.refs {
			end = Chain{Status: Resolved, End: hop.Target}
			break
		}
		documentPointer = hop.Target
	}
	o.settleChain(path, key.kind, end)
	return DocumentPointer{}, objectKey{}
}

// settleChain settles each position on path, read as kind, with end, the
// answer of the position after the last, counting the hop each position adds
// to a chain that resolved. A loop's members were settled already, and taken
// off path, so every position left leads into what end is.
func (o *objects) settleChain(path []DocumentPointer, kind RefKind, end Chain) {
	end.PositionLiesOnReferenceCycle = false
	for _, documentPointer := range slices.Backward(path) {
		if end.Status == Resolved {
			end.Hops++
		}
		o.chains[objectKey{at: documentPointer, kind: kind}] = end
	}
}

// waitOn notes each position on path, read as kind, as waiting with the chain
// it is on for documents the pass has yet to read.
func (o *objects) waitOn(path []DocumentPointer, kind RefKind) {
	for _, documentPointer := range path {
		o.res.wait.onObjects[objectKey{at: documentPointer, kind: kind}] = true
	}
}

// closeLoop records members, reference objects read as kind, as a loop,
// each settled as its member, to be reported once, as the parser's resolver
// does not (docs/parser-library.md#reference-object-cycle).
func (o *objects) closeLoop(members []DocumentPointer, kind RefKind) {
	sorted := slices.SortedFunc(slices.Values(members), o.res.docs.compare)
	*o.loops = append(*o.loops, Loop{Members: sorted, Kind: kind})
	for _, documentPointer := range members {
		o.chains[objectKey{at: documentPointer, kind: kind}] = Chain{Status: Cyclic, PositionLiesOnReferenceCycle: true}
	}
}

// reference is the entry of the reference object key, its chain
// settled first, and reports that it waits for documents the pass has yet to
// read. One the budget, or a cancel, left unsettled is OverBudget.
func (o *objects) reference(key objectKey) (ObjectRef, bool) {
	if _, done := o.chains[key]; !done && !o.res.wait.onObjects[key] {
		o.settle(key)
	}
	if o.res.wait.onObjects[key] {
		return ObjectRef{}, true
	}
	_, isReqKey := o.res.docs.keyRefs[key.at]
	reference := ObjectRef{Site: key.at, Kind: key.kind, Hop: Hop{Status: OverBudget}, Chain: Chain{Status: OverBudget}, IsSecurityRequirementKey: isReqKey}
	if chain, done := o.chains[key]; done {
		reference.Chain = chain
	}
	if hopEntry, read := o.hops[key.at]; read {
		reference.Hop = ofKind(hopEntry, key.kind)
	}
	return reference, false
}

// compareKey orders two reference-object keys by position, then by kind.
func (o *objects) compareKey(a, b objectKey) int {
	return cmp.Or(o.res.docs.compare(a.at, b.at), cmp.Compare(a.kind, b.kind))
}

// settleAll answers each of keys, the reference objects binder.settle took,
// in order of position and then kind, as settle answers sites.
func (o *objects) settleAll(referenceTargetTable *ReferenceTargetTable, keys []objectKey) {
	sortByPositionKeys(o.res.docs, keys,
		func(positions positionSortKeyWriter, sortKey []byte, entry objectKey) []byte {
			return positions.appendObject(sortKey, entry.at, entry.kind)
		},
		o.compareKey,
	)
	for _, entry := range keys {
		if o.res.work.cancelled() {
			return
		}
		if reference, isWaiting := o.reference(entry); isWaiting {
			o.res.wait.objects[entry] = true
		} else {
			referenceTargetTable.references[entry] = reference
		}
	}
}

// landings returns the table's object landings, each placed at the least
// reference object whose chain reaches it (attribute), ordered by position and
// then kind.
func (o *objects) landings(referenceTargetTable *ReferenceTargetTable) []ExternalObjectTarget {
	attributed := o.attribute(referenceTargetTable)
	out := make([]ExternalObjectTarget, 0, len(o.res.find.objLandings))
	for entry := range o.res.find.objLandings {
		site, reached := attributed[entry]
		out = append(out, ExternalObjectTarget{At: entry.at, Kind: entry.kind, Name: referenceTargetTable.docs[entry.at.Doc].Name, Site: site, Reached: reached})
	}
	slices.SortFunc(out, func(objectLanding, otherLanding ExternalObjectTarget) int {
		if order := o.res.docs.compare(objectLanding.At, otherLanding.At); order != 0 {
			return order
		}
		return int(objectLanding.Kind) - int(otherLanding.Kind)
	})
	return out
}

// attribute returns, for each position read as a kind of object that a
// reference object's chain reaches, the least reference object of that kind
// whose chain does, in whichever document, as binder.attribute does for
// schemas.
func (o *objects) attribute(referenceTargetTable *ReferenceTargetTable) map[objectKey]DocumentPointer {
	starts := make([]ObjectRef, 0, len(referenceTargetTable.references))
	for _, reference := range referenceTargetTable.references {
		if reference.Hop.Status == Resolved {
			starts = append(starts, reference)
		}
	}
	sortByKeys(starts, positionSortKeyWriterOf(o.res.docs).appendReference)
	attributed := map[objectKey]DocumentPointer{}
	for _, reference := range starts {
		for documentPointer := reference.Hop.Target; ; {
			entry := objectKey{at: documentPointer, kind: reference.Kind}
			if _, seen := attributed[entry]; seen {
				break
			}
			attributed[entry] = reference.Site
			hopEntry, ok := o.hops[documentPointer]
			if !ok || ofKind(hopEntry, reference.Kind).Status != Resolved {
				break
			}
			documentPointer = hopEntry.hop.Target
		}
	}
	return attributed
}

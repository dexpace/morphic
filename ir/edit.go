// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"fmt"
	"strconv"
)

// EditRefused is the code of the error [Editor.Finish] reports for each call an
// [Editor] refused and each node it put back. It names a bug in the code
// editing the document, which no source can produce, so it locates nothing in a
// source.
const EditRefused = "ir/edit-refused"

// Editor is a copy-on-write edit of a [Document], how a pass changes one.
// It reads, changes and removes a type, service, group, operation, server,
// channel, message or auth scheme by ID, and the document's own fields through
// [Editor.UpdateDocument].
//
// It never writes the document it edits; a read stays as it was. It keeps each
// node at its ID's key and adds no ID at any depth but an enum member's own
// ([EnumMemberIDFor]): none collides or leaves a declared namespace (invariant
// 3). A write breaking either, or a bug's, is refused and [Editor.Finish]
// reports it. It is not safe for concurrent use.
type Editor struct {
	// doc is the document edited, which nothing here writes.
	doc *Document
	// out is the document the edit returns, a copy of doc's fields. Each
	// registry in it is doc's own until the edit first writes into it, as owns
	// records, and its services are doc's until tree has built them anew.
	out  *Document
	owns ownership
	tree serviceTree
	// refused holds the refusals made since Finish last reported them, as errors
	// rather than strings: irverify holds every []string ir declares to what a
	// document keeps in it, and this is no part of a document.
	refused []error
	// running names the update whose change is running, which may read the edit
	// but neither write to it nor end it, and intruded records that a call it
	// made was refused. finished records that Finish has returned out.
	running            string
	intruded, finished bool
	// copying holds the map entries an update's copy reads, and declared the IDs
	// its node declares, each kept from one update to the next, so neither
	// costs anything per entry once it has grown.
	copying  entryStack
	declared idCounts
}

// ownership records which of a document's registries an edit has copied, and
// so may write.
type ownership struct {
	types, servers, channels, messages, auth bool
}

// NewEditor starts an edit of doc. A nil doc is refused, and the edit then
// stands for an empty document, so Finish still returns one.
func NewEditor(doc *Document) *Editor {
	if doc == nil {
		editor := &Editor{doc: &Document{}, out: &Document{}}
		editor.refuse("edit rejected: no document to edit")
		return editor
	}
	out := *doc
	return &Editor{doc: doc, out: &out}
}

// nodeKind is what an update needs to know of one kind of node: the name of
// its update method, how to read the node's ID, and which fields hold nodes the
// edit keys apart.
type nodeKind[N any] struct {
	method string
	id     func(N) string
	// keyed names a field of a node holding nodes the edit changes by their own
	// IDs, which an update's copy leaves out, when a change has set one. It is
	// nil for a kind whose nodes hold none.
	keyed func(N) string
}

// updated returns a deep copy of node, the one the edit holds at id, as change
// leaves it, and whether to take it; at names node in refusals.
//
// It refuses a nil change, a node too deep to copy, and a change that writes to
// the edit or ends it, moves the node, sets a field kind.keyed names or
// declares an ID the node does not, or one more often, an enum member's own
// aside (withOwnMembers). A refused or panicking change leaves the edit as it
// was.
func updated[N any](editor *Editor, kind nodeKind[N], id string, at subject, node N, change func(N)) (N, bool) {
	var none N
	if change == nil {
		editor.refuse("update rejected: no change for %s", at)
		return none, false
	}
	next, copied := cloneNode(node, &editor.copying)
	if !copied {
		editor.refuse("update rejected: %s nests deeper than %d levels, past what an edit copies", at, MaxWalkDepth)
		return none, false
	}
	editor.declared.node = editor.declared.scan(editor.declared.node[:0], node)
	editor.apply(kind.method, func() { change(next) })
	moved := kind.id(next)
	switch {
	case editor.intruded:
		editor.refuse("update rejected: the change of %s wrote to the edit or ended it; a change alters its node alone", at)
	case moved != id:
		editor.refuse("update rejected: the change moved %s to %q; a node keeps its ID", at, moved)
	case kind.keyed != nil && kind.keyed(next) != "":
		editor.refuse("update rejected: the change of %s set its %s, whose nodes the edit changes by their own IDs",
			at, kind.keyed(next))
	default:
		editor.declared.change = editor.declared.scan(editor.declared.change[:0], next)
		editor.declared.node = editor.withOwnMembers(editor.declared.node, next)
		if added, idCount, ok := editor.declared.excess(); ok {
			editor.refuse("update rejected: the change of %s declares %s; an edit adds no ID", at, idCount.clause(added, "the node"))
			return none, false
		}
		return next, true
	}
	return none, false
}

// apply runs change as the change of the update method names, the edit
// counting as inside it until it returns, by a panic too: a caller recovering
// one finds the edit as it was rather than refusing every call as made from
// inside a change.
func (e *Editor) apply(method string, change func()) {
	e.running, e.intruded = method, false
	defer func() { e.running = "" }()
	change()
}

// acceptsWrite reports whether the edit takes a write verb names, at the node at names,
// refusing one after Finish and one from inside a change.
func (e *Editor) acceptsWrite(verb string, at subject) bool {
	switch {
	case e.finished:
		e.refuse("%s rejected: the edit is finished (%s)", verb, at)
	case e.running != "":
		e.refuse("%s rejected: called from inside an %s change (%s); a change alters its node alone",
			verb, e.running, at)
	default:
		return true
	}
	return false
}

// Finish ends the edit and returns its document: a new Document sharing with
// the edited one every container it wrote nothing into. Its caller writes
// none of it: the edit has a call for every part.
//
// It reports an EditRefused error for each refused call, in order, then for
// each type the edit took that has since moved off its key, putting the edited
// document's node back. A later call returns the same document and the
// refusals made since. Inside a change it ends nothing, returning the refusals
// not yet reported, its own included, which the next call reports again.
func (e *Editor) Finish() (*Document, []Diagnostic) {
	e.tree.settle(e.out)
	if e.running != "" {
		e.refuse("finish rejected: called from inside an %s change; a change alters its node alone", e.running)
		return e.out, e.diagnostics()
	}
	if !e.finished {
		e.finished = true
		e.refuseMoved()
	}
	diags := e.diagnostics()
	e.refused = nil
	return e.out, diags
}

// diagnostics returns an EditRefused error for each refusal not yet reported.
func (e *Editor) diagnostics() []Diagnostic {
	diags := make([]Diagnostic, 0, len(e.refused))
	for _, err := range e.refused {
		diags = append(diags, NewDiagnostic(SeverityError, EditRefused,
			"internal: edit: "+err.Error(), Provenance{Source: NoSource}))
	}
	return diags
}

// refuse records why the edit refused a call or put a node back, for Finish to
// report. The edit declines the call rather than returning an error, since its
// caller has no recovery but to stop, and recording it keeps the refusal from
// being lost. A refusal while a change runs is of a call the change made, so
// the update is refused with it, whichever check refused it.
func (e *Editor) refuse(format string, args ...any) {
	e.refused = append(e.refused, fmt.Errorf(format, args...))
	if e.running != "" {
		e.intruded = true
	}
}

// subject names the node a call is at in a refusal: by its ID, quoted, or as
// the document. It is spelled only when a call is refused.
type subject struct {
	id       string
	document bool
}

// String spells s.
func (s subject) String() string {
	if s.document {
		return "the document"
	}
	return strconv.Quote(s.id)
}

// subjectAt names the node at id.
func subjectAt[K ~string](id K) subject {
	return subject{id: string(id)}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"errors"
	"maps"
	"slices"
)

// AccessDeniedError is the failure of Config.Open for a read refused to the
// document that asked alone, such as one at an address more private than a
// document read from the network may reach: another asker may still read
// it, so it is never the document's answer.
type AccessDeniedError struct {
	// Reason is the refusal, as a reference naming the document reports it.
	Reason string
}

// Error implements error.
func (e *AccessDeniedError) Error() string { return e.Reason }

// readAsk is one document's read of another: the name read, and the name of
// the document whose reference asked.
type readAsk struct{ name, from string }

// reads is who asked for what: each name a pass held back, with the
// documents that asked for it, and, for the whole binding, each read refused
// to its asker alone and each asker a document read from the network was
// judged for. A read barred to one asker is no answer of the document's
// (documentSet.failed), so whether a document is read turns on the set of
// documents naming it and never on which asked first.
type reads struct {
	held   map[string]map[DocID]bool
	barred map[readAsk]error
	judged map[readAsk]bool
}

// newReads returns a record of nothing asked.
func newReads() *reads {
	return &reads{held: map[string]map[DocID]bool{}, barred: map[readAsk]error{}, judged: map[readAsk]bool{}}
}

// hold notes that the document from asked for name, held back for the
// pass's drain.
func (r *reads) hold(name string, from DocID) {
	if r.held[name] == nil {
		r.held[name] = map[DocID]bool{}
	}
	r.held[name][from] = true
}

// unread reports whether a read of name asked for by from would be the
// first: neither the document's read nor this asker's refusal is known.
func (r *reads) unread(docs *documentSet, name, from string) bool {
	_, barred := r.barred[readAsk{name, from}]
	return !barred && docs.unread(name)
}

// open returns the document named name, as the document from may read it:
// read through Config.Open the first time it is asked for, and judged by
// asking it again for each asker read from the network where another read it
// first, or failed to, since what such a document may reach turns on where
// both were read from, and a failure says what lies at an address. A refusal
// to from alone is kept for from alone.
func (r *reads) open(docs *documentSet, name, from string) (DocID, error) {
	ask := readAsk{name, from}
	if err, ok := r.barred[ask]; ok {
		return 0, err
	}
	_, opened := docs.byName[name]
	_, failed := docs.failed[name]
	if (opened || failed) && OverNetwork(from) && !r.judged[ask] {
		r.judged[ask] = true
		if err := docs.judge(name, from); err != nil {
			r.barred[ask] = err
			return 0, err
		}
	}
	r.judged[ask] = true
	id, err := docs.open(name, from)
	if barred := (*AccessDeniedError)(nil); errors.As(err, &barred) {
		r.barred[ask] = err
	}
	return id, err
}

// admits reports whether the document from may read the document decl,
// which declares a URI from asks for: the source and from itself always,
// any other where from is not read from the network or Config.Open judges
// that it may, as a declaration answers only an asker that could read it.
func (r *reads) admits(docs *documentSet, decl, from DocID) bool {
	if decl == Source || decl == from || !OverNetwork(docs.name(from)) {
		return true
	}
	_, err := r.open(docs, docs.name(decl), docs.name(from))
	return err == nil
}

// drain reads the names the pass held, in two tiers, and forgets them: first
// every file, a path or a file URI, which costs no request, then, once what
// every document open declares is read (identifyAll), every URL no document
// open declares to the document that asked for it, as an identifier is not a
// location to request. Each is read for each document that asked, in one
// order. A failure is kept for the hop that asks again (documentSet.open,
// reads.open).
func (r *reads) drain(docs *documentSet, identifyAll func(), declares func(uri string, from DocID) bool) {
	var urls []string
	for _, name := range slices.Sorted(maps.Keys(r.held)) {
		if OverNetwork(name) {
			urls = append(urls, name)
			continue
		}
		r.readFor(docs, name, func(DocID) bool { return true })
	}
	identifyAll()
	for _, name := range urls {
		r.readFor(docs, name, func(from DocID) bool { return !declares(name, from) })
	}
	identifyAll()
	clear(r.held)
}

// readFor reads name for each document that held it and wants says reads it.
func (r *reads) readFor(docs *documentSet, name string, wants func(from DocID) bool) {
	for _, from := range slices.Sorted(maps.Keys(r.held[name])) {
		if wants(from) {
			_, _ = r.open(docs, name, docs.name(from))
		}
	}
}

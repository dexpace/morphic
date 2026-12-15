// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"encoding/json/jsontext"
	"strings"
)

// Kind is what the OpenAPI grammar reads a position as, in the terms the nodes
// built beneath it are named in (ReferenceTargetTable.Kinds). An object or a
// list the grammar models and naming does not tell apart is KindOther.
type Kind uint8

const (
	// KindRaw is a position the model holds as raw YAML or as a value, the
	// zero Kind's default.
	KindRaw Kind = iota
	// KindOther is any other object or list the model holds.
	KindOther
	// KindComponents is the Components Object.
	KindComponents
	// KindSchemaMap is a map of schemas: a component section, or a schema's
	// properties, $defs or the like.
	KindSchemaMap
	// KindSchema is a Schema Object.
	KindSchema
	// KindOperation is an Operation Object.
	KindOperation
	// KindParameter is a Parameter Object.
	KindParameter
	// KindHeader is a Header Object.
	KindHeader
	// KindRequestBody is a Request Body Object.
	KindRequestBody
	// KindResponse is a Response Object.
	KindResponse
	// KindMediaType is a Media Type Object.
	KindMediaType
	// KindEncoding is an Encoding Object, a media type's or one another nests.
	KindEncoding
)

// kindOf is the Kind of a position read at state.
func kindOf(state grammarState) Kind {
	switch state {
	case sRaw, sScalar:
		return KindRaw
	case sComponents:
		return KindComponents
	case sSchemaMap:
		return KindSchemaMap
	case sSchema:
		return KindSchema
	case sOperation:
		return KindOperation
	case sParameter:
		return KindParameter
	case sHeader:
		return KindHeader
	case sRequestBody:
		return KindRequestBody
	case sResponse:
		return KindResponse
	case sMediaType:
		return KindMediaType
	case sEncoding:
		return KindEncoding
	default:
		return KindOther
	}
}

// Kinds returns how the grammar reads each position on the way to
// documentPointer from its document's root, the root's first: the source's own
// grammar from its root, and, at a position it reads as raw YAML, or in another
// document, the kind a reference read the position at, where one did (GitHub #981).
// A position written in the source is what its own position makes it, whatever
// a reference expects it to be; where references read one position as two
// kinds, the lesser counts, so the answer depends on no reading order.
func (t *ReferenceTargetTable) Kinds(documentPointer DocumentPointer) []Kind {
	var out []Kind
	statesTo(t.roots, documentPointer, func(state grammarState) { out = append(out, kindOf(state)) })
	return out
}

// Reading is how the grammar reads one position
// (ReferenceTargetTable.ReadingAt), so that a walk beneath it reads each
// position below without spelling out its pointer. The zero Reading reads raw
// YAML.
type Reading struct{ atPlace grammarPlace }

// ReadingAt returns how the grammar reads documentPointer, as Kinds reads the
// last position on the way to it: as a reference object written there reads
// what it names, afresh (grammarPlace). A pointer past the tokens Kinds reads, or a
// nil table, reads raw YAML.
func (t *ReferenceTargetTable) ReadingAt(documentPointer DocumentPointer) Reading {
	if t == nil {
		return Reading{}
	}
	var result Reading
	if !statesTo(t.roots, documentPointer, func(state grammarState) { result = Reading{atPlace: grammarPlace{state: state}} }) {
		return Reading{}
	}
	return result
}

// Below returns how the grammar reads the position token names directly
// beneath r's. Unlike Kinds, it does not read a position as a reference landing
// there reads it: beneath raw YAML, such as an extension's value, everything
// is raw YAML, as it is to the model beneath a field whose content no model
// holds, which a copy keeps verbatim, schemas included.
func (r Reading) Below(token string) Reading { return Reading{atPlace: r.atPlace.below(token)} }

// Schema reports whether r reads a Schema Object the model holds.
func (r Reading) Schema() bool { return r.atPlace.role() == Schema }

// Referable reports whether r reads an object the model holds that a reference
// object can name, so a $ref written there names an object of that kind.
func (r Reading) Referable() bool {
	_, ok := refKinds[r.atPlace.state]
	return ok && r.atPlace.held()
}

// statesTo hands visit how the grammar reads each position on the way to
// documentPointer, the root's first, as Kinds documents, roots holding what the
// references a table followed read positions as (rooted). It reports whether it
// read every token of documentPointer's pointer rather than stopping at
// maxPointerTokens.
func statesTo(roots map[DocumentPointer]grammarState, documentPointer DocumentPointer, visit func(grammarState)) bool {
	current := sRaw
	if documentPointer.Doc == Source {
		current = sDocument
	}
	current = rooted(roots, DocumentPointer{Doc: documentPointer.Doc}, current)
	visit(current)
	pointer := string(documentPointer.Pointer)
	i := 0
	for tokens := 0; i < len(pointer) && tokens < maxPointerTokens; tokens++ {
		end := strings.IndexByte(pointer[i+1:], '/')
		if end < 0 {
			end = len(pointer)
		} else {
			end += i + 1
		}
		token := jsontext.Pointer(pointer[i:end]).LastToken()
		current = rooted(roots, DocumentPointer{Doc: documentPointer.Doc, Pointer: jsontext.Pointer(pointer[:end])}, step(current, token))
		visit(current)
		i = end
	}
	return i >= len(pointer)
}

// rooted returns state, the state the grammar reads at, or, where that is
// raw YAML, the state a reference read at as a root of its own, where roots
// records one.
func rooted(roots map[DocumentPointer]grammarState, at DocumentPointer, state grammarState) grammarState {
	if state != sRaw {
		return state
	}
	if rootedState, ok := roots[at]; ok {
		return rootedState
	}
	return state
}

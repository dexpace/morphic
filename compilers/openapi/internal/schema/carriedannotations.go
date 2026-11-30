// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// givenAnnotation is one thing a node's encoding says that documents rather
// than admits: a member of a docs object (a title, a description, the types
// it names, its external links), or a deprecation whole, at the place in the
// encoding it is given, with its value's tokens.
type givenAnnotation struct {
	at    jsontext.Pointer
	value string
}

// carries reports whether kept's nodes give every annotation other's do, each
// read along its chain of bare aliases (chainAnnotations): what an alias says
// is given wherever on the chain it is written, and what a node says at a
// position below it, as a property's description, at that position.
func (m *sameMeaning) carries(kept, other ir.TypeID) bool {
	given := m.chainAnnotations(kept)
	for item := range m.chainAnnotations(other) {
		if !given[item] {
			return false
		}
	}
	return true
}

// chainAnnotations returns the annotations the node id names gives, with
// those of each node its chain of bare aliases reaches (bareAlias), as far as
// the judgment's bound.
func (m *sameMeaning) chainAnnotations(id ir.TypeID) map[givenAnnotation]bool {
	items := map[givenAnnotation]bool{}
	for range maxMeaningPairs {
		node, held := m.nodes.node(id)
		for _, item := range annotationsOf(node, held) {
			items[item] = true
		}
		base, bare := bareAlias(node, held)
		if !bare {
			break
		}
		id = base
	}
	return items
}

// annotationsOf returns the annotations td's encoding gives, wherever the
// encoding writes them (encodingTokens), and none for a node not held or
// not encoding.
func annotationsOf(td ir.TypeDef, held bool) []givenAnnotation {
	if !held {
		return nil
	}
	raw, err := json.Marshal(td, json.Deterministic(true))
	if err != nil {
		return nil
	}
	reading := annotationReading{tokens: newEncodingTokens(raw)}
	for token, place, err := reading.tokens.next(); err == nil; token, place, err = reading.tokens.next() {
		reading.read(token, place)
	}
	return reading.items
}

// annotationReading collects the annotations of one encoding, token by token
// (annotationsOf).
type annotationReading struct {
	tokens *encodingTokens
	items  []givenAnnotation
	// docsAt is the depth of the members of the docs object being read, and
	// 0 outside one.
	docsAt int
	// item is the annotation being read, its value's tokens in value, which
	// ends back at depth itemAt; itemAt is 0 where none is being read.
	item   givenAnnotation
	value  strings.Builder
	itemAt int
}

// read takes token, standing at place: a docs object's member or a
// deprecation starts an annotation, whose value's tokens follow, and a docs
// object holds such members.
func (r *annotationReading) read(token jsontext.Token, place tokenPlace) {
	depth := r.tokens.dec.StackDepth()
	switch name := token.String(); {
	case r.itemAt > 0:
		r.value.WriteString(token.Kind().String() + name + "\x00")
		if depth == r.itemAt {
			r.items = append(r.items, givenAnnotation{at: r.item.at, value: r.value.String()})
			r.itemAt = 0
		}
	case place != encodedName:
		if depth < r.docsAt {
			r.docsAt = 0
		}
	case depth == r.docsAt || name == "deprecation":
		r.item, r.itemAt = givenAnnotation{at: r.tokens.dec.StackPointer()}, depth
		r.value.Reset()
	case name == "docs":
		r.docsAt = depth + 1
	}
}

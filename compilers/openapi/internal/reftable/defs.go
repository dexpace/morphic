// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"
)

// defsRoot is the position a schema's definitions sit at, and defsPrefix opens
// every pointer the $defs rule reads.
const (
	defsRoot   jsontext.Pointer = "/$defs"
	defsPrefix                  = string(defsRoot) + "/"
)

// isDefs reports whether pointer is one the $defs rule reads, from where the
// $ref spelling it is written rather than from its document's root alone.
func isDefs(pointer jsontext.Pointer) bool {
	return strings.HasPrefix(string(pointer), defsPrefix)
}

// definitions reads "#/$defs/..." pointers by the $defs rule, over a table's
// documents and within its budget.
type definitions struct {
	docs *documentSet
	work *workBudget
}

// definition is where a "#/$defs/..." pointer written at site, reached along
// path, in its document's own resource, lands, by the rule
// docs/compilers/openapi.md#references states: the position it names from the
// document's root, which found and reason read, else the definitions of
// the nearest object above site holding "$defs" in the model, whatever was read
// before (docs/parser-library.md#defs-order, docs/parser-library.md#root-defs).
// A schema's own answer only where an identifier makes it a resource, which
// resolve reads instead; where schema says site's own hold the key, the reason
// says so. A read the merge bound stopped answers MergeBound.
func (d definitions) definition(site DocumentPointer, path []*yaml.Node, pointer jsontext.Pointer, schema bool,
	found pointerReading, reason Reason,
) (pointerReading, Reason) {
	switch {
	case reason == NoReason && answers(found.role(), found.node):
		return found, NoReason
	case reason == MergeBound:
		return pointerReading{}, MergeBound
	}
	ancestor, why := d.ancestorDefinition(site, path, pointer)
	if key, single := singleKey(pointer); schema && single && (why == NoDefinition || why == RawDefinition) &&
		d.holds(site.Doc, path[len(path)-1], []string{"$defs", key}) {
		why = OwnDefinition // the nearer definition left unread
	}
	return ancestor, why
}

// ancestorDefinition is the definition the nearest object above site that
// holds "$defs" in the model gives pointer, read on into raw YAML where the
// model leaves it, as the parser's resolver reads it (GitHub #997). The root
// is not such an object: definition has read it already. A read the merge
// bound stops makes it MergeBound, as a farther object would answer only
// where that one holds nothing. Where none answers and raw YAML above site
// holds the path, the reason is RawDefinition.
func (d definitions) ancestorDefinition(site DocumentPointer, path []*yaml.Node, pointer jsontext.Pointer) (pointerReading, Reason) {
	if !d.docs.at(site.Doc).grammar {
		return pointerReading{}, NoDefinition
	}
	tokens := slices.Collect(site.Pointer.Tokens())
	places := make([]grammarPlace, len(tokens)+1)
	places[0] = grammarPlace{state: sDocument}
	for i, token := range tokens {
		places[i+1] = places[i].below(token)
	}
	rest := slices.Collect(pointer.Tokens())
	why := NoDefinition
	for i := len(tokens) - 1; i >= 1; i-- {
		if !d.work.spend(1) {
			break
		}
		if !places[i].held() {
			if why == NoDefinition && d.holds(site.Doc, path[i], rest) {
				why = RawDefinition
			}
			continue
		}
		if !places[i].below("$defs").held() {
			continue
		}
		node, past := d.below(site.Doc, path[i], rest)
		if candidate := (pointerReading{node: node, grammarPlace: places[i].along(rest)}); node != nil && answers(candidate.role(), node) {
			candidate.at = DocumentPointer{Doc: site.Doc, Pointer: jsontext.Pointer(prefix(site.Pointer, i)) + pointer}
			return candidate, NoReason
		}
		if past {
			return pointerReading{}, MergeBound
		}
	}
	return pointerReading{}, why
}

// below is the node tokens name from node in document id, or nil, and whether
// the read stopped at a mapping merging past the view's bound (see absent).
func (d definitions) below(id DocID, node *yaml.Node, tokens []string) (*yaml.Node, bool) {
	doc := d.docs.at(id)
	for _, token := range tokens {
		if !d.work.spend(1) {
			return nil, false
		}
		next := doc.child(node, token)
		if next == nil {
			return nil, doc.absent(node) == MergeBound
		}
		node = next
	}
	return node, false
}

// holds reports whether tokens name a node read as a schema below node in
// document id.
func (d definitions) holds(id DocID, node *yaml.Node, tokens []string) bool {
	held, _ := d.below(id, node, tokens)
	return schemaShaped(held)
}

// answers reports whether node, a node a pointer reads, answers it at role: a
// schema of the model, which the parser builds whatever the YAML there holds,
// or raw YAML shaped as one.
func answers(role Role, node *yaml.Node) bool {
	switch role {
	case Schema:
		return node != nil
	case Raw:
		return schemaShaped(node)
	default:
		return false
	}
}

// prefix is the pointer to pointer's first count tokens: pointer up to the '/'
// opening the token after them, since an escaped token holds none.
func prefix(pointer jsontext.Pointer, count int) string {
	text := string(pointer)
	for i := range len(text) {
		if text[i] != '/' {
			continue
		}
		if count == 0 {
			return text[:i]
		}
		count--
	}
	return text
}

// singleKey is the one key "/$defs/key" names, and whether pointer names one
// key with no path beyond it.
func singleKey(pointer jsontext.Pointer) (string, bool) {
	tokens := slices.Collect(pointer.Tokens())
	if len(tokens) != 2 {
		return "", false
	}
	return tokens[1], true
}

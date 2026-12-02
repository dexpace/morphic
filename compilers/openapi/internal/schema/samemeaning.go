// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"iter"
	"maps"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/ir"
)

// maxMeaningPairs bounds the pairs of nodes one judgment of meaning compares
// (styleguide bounded-everything rule). A judgment past it shows nothing, so
// the two it was asked of are not alike.
const maxMeaningPairs = 1024

// sameMeaning judges whether two declarations admit exactly the same values,
// each read in its own document and dialect (docs/compilers/openapi.md#allof-refinement):
// on the nodes they lowered to where both lowered to one, and otherwise on
// what each writes, where the two read it alike and each reference it writes
// lands on targets admitting alike. Where that cannot be shown, as for a node
// lookup does not find, they are not alike.
type sameMeaning struct {
	loweringContext lowering.Ctx
	// nodes finds the ID of the node lowered at a coordinate, and the node
	// an ID names: before the nodes are lowered it finds none, so a judgment
	// then reads two targets alike only where they are one.
	nodes loweredNodes
	// judged holds each pair of nodes compared, taken as alike while it is
	// compared, so a cycle of references ends; comparisonsLeft counts what may
	// still be.
	judged          map[[2]ir.TypeID]bool
	comparisonsLeft int
	// annotated says the judgment also reads whether the first node of each pair
	// carries every annotation the second gives (carries), and firstDropsAnnotation
	// that one pair's first does not.
	annotated, firstDropsAnnotation bool
}

// loweredNodes finds the nodes a judgment of meaning reads (sameMeaning).
type loweredNodes struct {
	at   func(coordinate string) (ir.TypeID, bool)
	node func(ir.TypeID) (ir.TypeDef, bool)
}

// newSameMeaning returns a judgment of meaning reading the nodes found.
func newSameMeaning(loweringContext lowering.Ctx, found loweredNodes) *sameMeaning {
	return &sameMeaning{loweringContext: loweringContext, nodes: found, judged: map[[2]ir.TypeID]bool{}, comparisonsLeft: maxMeaningPairs}
}

// noneLowered finds no node: a judgment before the nodes are lowered.
func noneLowered() loweredNodes {
	return loweredNodes{at: func(string) (ir.TypeID, bool) { return "", false }, node: ir.TypeRegistry(nil).Lookup}
}

// declarations reports whether the declarations at a and at b admit alike:
// their lowered nodes where a node stands at each, else the text each
// writes. A site no document the compile read places is no match.
func (m *sameMeaning) declarations(a, b ir.Provenance) bool {
	ina, placedA := lowering.InDocumentOf(m.loweringContext, a)
	inb, placedB := lowering.InDocumentOf(m.loweringContext, b)
	if !placedA || !placedB {
		return false
	}
	nodeA, heldA := m.nodes.at(ina.IDs().Coordinate(a.Pointer))
	nodeB, heldB := m.nodes.at(inb.IDs().Coordinate(b.Pointer))
	if heldA || heldB {
		return heldA && heldB && m.admitAlike([][2]ir.TypeID{{nodeA, nodeB}})
	}
	atA, atB := ina.Position(a.Pointer), inb.Position(b.Pointer)
	text := writtenText(ina, ina.Statements().At(atA))
	return text != nil && bytes.Equal(text, writtenText(inb, inb.Statements().At(atB))) && m.text(atA, atB, text)
}

// text reports whether text, written alike at a and at b, says the same at
// both (textPairs), the nodes its references land on admitting alike.
func (m *sameMeaning) text(a, b reftable.DocumentPointer, text ir.RawValue) bool {
	pairs, alike := m.textPairs(a, b, text)
	return alike && m.admitAlike(pairs)
}

// textPairs reports whether text, written alike at a and at b, can say the
// same at both, and returns the pairs of nodes it does where each admits
// alike: the two documents read it alike, by one minor and one dialect
// (specrules.SchemaRules.ReadsAlike), unless it writes a reference alone,
// which reads alike in every one; and each reference it writes names one
// schema from both, read against one base, or lands, as the reference table
// resolved it, on two nodes, a pair returned. Text whose references cannot
// all be read, or one landing on no node, is not alike.
func (m *sameMeaning) textPairs(a, b reftable.DocumentPointer, text ir.RawValue) ([][2]ir.TypeID, bool) {
	if !m.loweringContext.Rules().At(a).ReadsAlike(m.loweringContext.Rules().At(b)) && !annotation.ReferenceAlone(text) {
		return nil, false
	}
	if !annotation.WritesReference(text) {
		return nil, true
	}
	// The same text read against one base names what it names alike.
	table := m.loweringContext.Bindings().Table()
	baseA, knownA := table.Base(a)
	baseB, knownB := table.Base(b)
	if knownA && knownB && baseA == baseB {
		return nil, true
	}
	sites, read := annotation.ReferenceSites(text)
	var pairs [][2]ir.TypeID
	for _, site := range sites {
		atA, heldA := table.ReferenceSiteAt(reftable.DocumentPointer{Doc: a.Doc, Pointer: a.Pointer + site})
		atB, heldB := table.ReferenceSiteAt(reftable.DocumentPointer{Doc: b.Doc, Pointer: b.Pointer + site})
		pair, lands := m.targets(atA.Hop.Target, atB.Hop.Target)
		if !heldA || !heldB || atA.Hop.Status != reftable.Resolved || atB.Hop.Status != reftable.Resolved ||
			atA.Keyword != atB.Keyword || !lands {
			return nil, false
		}
		pairs = append(pairs, pair)
	}
	return pairs, read
}

// targets returns the nodes the schemas two references land on lowered to,
// one node twice for one target, and false where either lowered to none.
func (m *sameMeaning) targets(a, b reftable.DocumentPointer) ([2]ir.TypeID, bool) {
	ina, placedA := lowering.InDocument(m.loweringContext, a.Doc)
	inb, placedB := lowering.InDocument(m.loweringContext, b.Doc)
	nodeA, heldA := m.nodes.at(ina.IDs().Coordinate(a.Pointer))
	nodeB, heldB := m.nodes.at(inb.IDs().Coordinate(b.Pointer))
	if a == b {
		return [2]ir.TypeID{nodeA, nodeA}, true
	}
	return [2]ir.TypeID{nodeA, nodeB}, placedA && placedB && heldA && heldB
}

// admitAlike reports whether the two nodes of each of pairs admit alike: of
// one kind, encoded alike but for what places and names them, and naming
// pairs of nodes, and keeping text, that admit alike in turn (nodePairs). A
// pair met again is taken as alike, so a cycle ends; past the judgment's
// bound, nothing is shown. An annotated judgment reads each pair's
// annotations too (readAnnotations).
func (m *sameMeaning) admitAlike(pairs [][2]ir.TypeID) bool {
	for queue := pairs; len(queue) > 0; queue = queue[1:] {
		entry := queue[0]
		pair := [2]ir.TypeID{m.throughBareAliases(entry[0]), m.throughBareAliases(entry[1])}
		if pair[0] != pair[1] && !m.judged[pair] {
			more, alike := m.judgePair(pair)
			if !alike {
				return false
			}
			queue = append(queue, more...)
		}
		m.readAnnotations(entry)
	}
	return true
}

// judgePair returns the pairs the nodes of pair name where the two can admit
// alike (nodePairs), taking pair as alike from then on, and false past the
// judgment's bound.
func (m *sameMeaning) judgePair(pair [2]ir.TypeID) ([][2]ir.TypeID, bool) {
	if m.comparisonsLeft == 0 {
		return nil, false
	}
	m.comparisonsLeft--
	m.judged[pair] = true
	return m.nodePairs(pair[0], pair[1])
}

// annotationsCarried reports whether kept and other admit alike (admitAlike),
// and, where they do, whether kept's nodes carry every annotation other's
// give, each pair of nodes compared read along its chains of bare aliases
// (carries).
func (m *sameMeaning) annotationsCarried(kept, other ir.TypeID) merge.AnnotationCarriage {
	m.annotated = true
	switch {
	case !m.admitAlike([][2]ir.TypeID{{kept, other}}):
		return merge.TypesAdmitApart
	case m.firstDropsAnnotation:
		return merge.AlikeAnnotatedApart
	default:
		return merge.AlikeAnnotationsCarried
	}
}

// readAnnotations notes, in an annotated judgment, a pair whose first node
// does not carry every annotation its second gives (carries).
func (m *sameMeaning) readAnnotations(pair [2]ir.TypeID) {
	if m.annotated && !m.firstDropsAnnotation && !m.carries(pair[0], pair[1]) {
		m.firstDropsAnnotation = true
	}
}

// nodePairs reports whether the nodes a and b can admit alike, and returns
// the pairs of nodes they do where each admits alike: of one kind, encoded
// alike but for what places and names them and for the nodes they name, each
// pair of which is returned, and each entry they keep verbatim writing a
// reference, taken in one order, saying alike where each is written
// (textPairs), the pairs its references land on returned too.
func (m *sameMeaning) nodePairs(a, b ir.TypeID) ([][2]ir.TypeID, bool) {
	nodeA, heldA := m.nodes.node(a)
	nodeB, heldB := m.nodes.node(b)
	if !heldA || !heldB || nodeA.Kind() != nodeB.Kind() {
		return nil, false
	}
	edgesA, edgesB := slices.Collect(ir.TypeEdges(nodeA)), slices.Collect(ir.TypeEdges(nodeB))
	textA, encodesA := meaningText(nodeA, edgesA)
	textB, encodesB := meaningText(nodeB, edgesB)
	if !encodesA || !encodesB || textA != textB || len(edgesA) != len(edgesB) {
		return nil, false
	}
	pairs := make([][2]ir.TypeID, 0, len(edgesA))
	for i := range edgesA {
		pairs = append(pairs, [2]ir.TypeID{edgesA[i], edgesB[i]})
	}
	keptA, keptB := keptTexts(nodeA), keptTexts(nodeB)
	for i := range keptA {
		inA, placedA := lowering.InDocumentOf(m.loweringContext, keptA[i].Provenance)
		inB, placedB := lowering.InDocumentOf(m.loweringContext, keptB[i].Provenance)
		more, alike := m.textPairs(inA.Position(keptA[i].Provenance.Pointer), inB.Position(keptB[i].Provenance.Pointer), keptA[i].Value)
		if !placedA || !placedB || !alike {
			return nil, false
		}
		pairs = append(pairs, more...)
	}
	return pairs, true
}

// throughBareAliases returns id, or, where it names an alias adding nothing to
// the node it names (bareAlias), the node its chain of such aliases ends on
// (bareAliasChain): an alias adding nothing admits what its chain's end does.
func (m *sameMeaning) throughBareAliases(id ir.TypeID) ir.TypeID {
	end := id
	for at := range m.bareAliasChain(id) {
		end = at
	}
	return end
}

// bareAliasChain yields id, then each node its chain of bare aliases
// (bareAlias) reaches, in order. A chain longer than the judgment's bound ends
// where the bound does, after maxMeaningPairs steps.
func (m *sameMeaning) bareAliasChain(id ir.TypeID) iter.Seq[ir.TypeID] {
	return func(yield func(ir.TypeID) bool) {
		for step := 0; yield(id) && step < maxMeaningPairs; step++ {
			base, bare := bareAlias(m.nodes.node(id))
			if !bare {
				return
			}
			id = base
		}
	}
}

// bareAlias returns the node node names as its Base, where it is a Scalar or a
// Model saying nothing beside that Base admitting no null: no constraint,
// encoding, member, value or kept text of its own, encoded alike but for its
// Base as a node of its kind holding nothing (meaningText).
func bareAlias(node ir.TypeDef, held bool) (ir.TypeID, bool) {
	if !held || ir.IsNilTypeDef(node) {
		return "", false
	}
	var base *ir.TypeRef
	var bare, empty ir.TypeDef
	switch typed := node.(type) {
	case *ir.Scalar:
		alone := *typed
		base, alone.Base, bare, empty = typed.Base, nil, &alone, &ir.Scalar{}
	case *ir.Model:
		alone := *typed
		base, alone.Base, bare, empty = typed.Base, nil, &alone, &ir.Model{}
	default:
		return "", false
	}
	if base == nil || base.Nullable {
		return "", false
	}
	textBare, encodes := meaningText(bare, nil)
	textEmpty, _ := meaningText(empty, nil)
	return base.Target, encodes && textBare == textEmpty
}

// keptTexts returns the entries typeDef keeps verbatim that write a reference
// (annotation.WritesReference), its own and then each property's, each set by
// key.
func keptTexts(typeDef ir.TypeDef) []ir.UnmodeledEntry {
	sets := []ir.Unmodeled{typeDef.Common().Unmodeled}
	if model, isModel := typeDef.(*ir.Model); isModel {
		for _, property := range model.Properties {
			sets = append(sets, property.Unmodeled)
		}
	}
	var out []ir.UnmodeledEntry
	for _, set := range sets {
		for _, key := range slices.Sorted(maps.Keys(set)) {
			if annotation.WritesReference(set[key].Value) {
				out = append(out, set[key])
			}
		}
	}
	return out
}

// placingMembers are the members of a node's encoding that say where it and
// what it holds were written, how they are named and documented, none of which
// changes what it admits.
var placingMembers = map[string]bool{"id": true, "provenance": true, "name": true, "anonymous": true, "docs": true, "deprecation": true}

// meaningText is typeDef's encoding as a stream of tokens, less each member
// placingMembers names and with each ID of edges, the nodes it names, spelled
// alike, so two nodes admitting alike but placed apart read alike. A value kept
// verbatim reads as written (encodingTokens). It is false where typeDef does
// not encode.
func meaningText(typeDef ir.TypeDef, edges []ir.TypeID) (string, bool) {
	raw, err := json.Marshal(typeDef, json.Deterministic(true))
	if err != nil {
		return "", false
	}
	edgeTexts := make(map[string]bool, len(edges))
	for _, edge := range edges {
		edgeTexts[string(edge)] = true
	}
	tokens := newEncodingTokens(raw)
	var out strings.Builder
	skipAt := -1
	for token, place, err := tokens.next(); err == nil; token, place, err = tokens.next() {
		// A token is read before the decoder moves on, which voids it.
		text, tokenKind := token.String(), token.Kind()
		depth := tokens.dec.StackDepth()
		switch {
		case skipAt >= 0:
			// The member's value ends with a token back at the member's depth.
			if depth == skipAt {
				skipAt = -1
			}
		case place == encodedName && placingMembers[text] && (text != "name" || tokens.dec.PeekKind() == '{'):
			// A name is a node's or a member's Naming, an object; an encoding's
			// or XML hint's name, a string, says what it reads.
			skipAt = depth
		case place != verbatimToken && tokenKind == '"' && edgeTexts[text]:
			out.WriteString("\"\x00")
		default:
			out.WriteString(tokenKind.String() + text + "\x00")
		}
	}
	return out.String(), true
}

// tokenPlace is where in a node's encoding a token stands (encodingTokens).
type tokenPlace uint8

const (
	// encodedToken is a token of the IR's encoding that names no member.
	encodedToken tokenPlace = iota
	// encodedName names a member of an object the IR's encoding writes.
	encodedName
	// verbatimToken is a token of a value kept verbatim under Unmodeled,
	// which says what the source wrote, whatever the names in it.
	verbatimToken
)

// encodingTokens reads a node's encoding token by token, telling the members
// the IR's encoding names from the tokens of a value kept verbatim under
// Unmodeled, where a member spelt "id" or "docs" is the source's own.
type encodingTokens struct {
	dec *jsontext.Decoder
	// verbatimAt is the depth of the Unmodeled entry whose value is being
	// read, and -1 outside one.
	verbatimAt int
}

// newEncodingTokens reads raw, a node's encoding.
func newEncodingTokens(raw []byte) *encodingTokens {
	return &encodingTokens{dec: jsontext.NewDecoder(bytes.NewReader(raw)), verbatimAt: -1}
}

// next reads the next token, and where it stands.
func (t *encodingTokens) next() (jsontext.Token, tokenPlace, error) {
	token, err := t.dec.ReadToken()
	depth := t.dec.StackDepth()
	if t.verbatimAt >= 0 {
		// The value ends with a token back at its entry's depth.
		if depth == t.verbatimAt {
			t.verbatimAt = -1
		}
		return token, verbatimToken, err
	}
	kind, n := t.dec.StackIndex(depth)
	if kind != '{' || n%2 != 1 {
		return token, encodedToken, err
	}
	if token.String() == "value" && keptVerbatimAt(t.dec.StackPointer()) {
		t.verbatimAt = depth
	}
	return token, encodedName, err
}

// keptVerbatimAt reports whether at is where an Unmodeled entry's value
// stands, which holds the source's own text.
func keptVerbatimAt(at jsontext.Pointer) bool {
	return at.LastToken() == "value" && at.Parent().Parent().LastToken() == "unmodeled"
}

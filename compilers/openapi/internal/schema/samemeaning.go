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

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// maxMeaningPairs bounds the pairs of nodes and alias hops one judgment of
// meaning (or one model fold) spends (styleguide bounded-everything rule). A
// judgment past it shows nothing, so the two it was asked of are not alike.
const maxMeaningPairs = 1024

// sameMeaning judges whether two declarations admit exactly the same values,
// each read in its own document and dialect (docs/compilers/openapi.md#allof-refinement).
// Where that cannot be shown, they are not alike.
type sameMeaning struct {
	loweringContext schemactx.Context
	// nodes finds the ID of the node lowered at a coordinate, and the node
	// an ID names: before the nodes are lowered it finds none, so a judgment
	// then reads two targets alike only where they are one.
	nodes loweredNodes
	// judged holds each pair of nodes compared, taken as alike while it is
	// compared, so a cycle of references ends; comparisons bounds pairs and
	// bare-alias hops spent.
	judged      map[[2]ir.TypeID]bool
	comparisons *budget.Counter
	// annotated says the judgment also reads whether the first node of each pair
	// carries every annotation the second gives (carries), and firstDropsAnnotation
	// that one pair's first does not.
	annotated, firstDropsAnnotation bool
}

// loweredNodes finds the nodes a judgment of meaning reads (sameMeaning).
type loweredNodes struct {
	at     func(coordinate string) (ir.TypeID, bool)
	lookup ir.TypeLookup
}

// newSameMeaning returns a judgment of meaning with its own maxMeaningPairs
// budget.
func newSameMeaning(loweringContext schemactx.Context, found loweredNodes) *sameMeaning {
	shared := budget.New(budget.AtMost(maxMeaningPairs))
	return newSameMeaningWithBudget(loweringContext, found, &shared)
}

// newSameMeaningWithBudget returns a judgment of meaning sharing comparisons
// across a fold while keeping its cycle-detection judged map per call.
func newSameMeaningWithBudget(loweringContext schemactx.Context, found loweredNodes, comparisons *budget.Counter) *sameMeaning {
	return &sameMeaning{loweringContext: loweringContext, nodes: found, judged: map[[2]ir.TypeID]bool{}, comparisons: comparisons}
}

// noneLowered finds no node: a judgment before the nodes are lowered.
func noneLowered() loweredNodes {
	return loweredNodes{at: func(string) (ir.TypeID, bool) { return "", false }, lookup: ir.TypeRegistry(nil).Lookup}
}

// declarations reports whether the declarations at a and at b admit alike:
// their lowered nodes where a node sits at each, else the text each
// writes. A site no document the compile read places is no match.
func (m *sameMeaning) declarations(a, b ir.Provenance) bool {
	inA, placedA := schemactx.InDocumentOf(m.loweringContext, a)
	inB, placedB := schemactx.InDocumentOf(m.loweringContext, b)
	if !placedA || !placedB {
		return false
	}
	nodeA, heldA := m.nodes.at(inA.IDs().Coordinate(a.Pointer))
	nodeB, heldB := m.nodes.at(inB.IDs().Coordinate(b.Pointer))
	if heldA || heldB {
		return heldA && heldB && m.admitAlike([][2]ir.TypeID{{nodeA, nodeB}})
	}
	atA, atB := inA.DocPointer(a.Pointer), inB.DocPointer(b.Pointer)
	text := writtenText(inA, inA.Statements().At(atA))
	return text != nil && bytes.Equal(text, writtenText(inB, inB.Statements().At(atB))) && m.text(atA, atB, text)
}

// text reports whether text, written alike at a and at b, says the same at
// both (textPairs), the nodes its references land on admitting alike.
func (m *sameMeaning) text(a, b reftable.DocumentPointer, text ir.RawValue) bool {
	pairs, alike := m.textPairs(a, b, text)
	return alike && m.admitAlike(pairs)
}

// textPairs reports whether text, written alike at a and at b, can say the
// same at both, and returns the pairs of nodes its references land on, each of
// which must admit alike for it to. A reference alone reads alike in every
// dialect. Text whose references cannot all be read, or one landing on no
// node, is not alike.
func (m *sameMeaning) textPairs(a, b reftable.DocumentPointer, text ir.RawValue) ([][2]ir.TypeID, bool) {
	if !m.loweringContext.Rules().RulesAt(a).ReadsAlike(m.loweringContext.Rules().RulesAt(b)) && !unmodeled.ReferenceAlone(text) {
		return nil, false
	}
	if !unmodeled.WritesReference(text) {
		return nil, true
	}
	// The same text read against one base names what it names alike.
	table := m.loweringContext.Bindings().Table()
	baseA, knownA := table.Base(a)
	baseB, knownB := table.Base(b)
	if knownA && knownB && baseA == baseB {
		return nil, true
	}
	sites, read := unmodeled.ReferenceSites(text)
	var pairs [][2]ir.TypeID
	for _, site := range sites {
		atA, heldA := table.SchemaRefAt(reftable.DocumentPointer{Doc: a.Doc, Pointer: a.Pointer + site})
		atB, heldB := table.SchemaRefAt(reftable.DocumentPointer{Doc: b.Doc, Pointer: b.Pointer + site})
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
	inA, placedA := schemactx.InDocument(m.loweringContext, a.Doc)
	inB, placedB := schemactx.InDocument(m.loweringContext, b.Doc)
	nodeA, heldA := m.nodes.at(inA.IDs().Coordinate(a.Pointer))
	nodeB, heldB := m.nodes.at(inB.IDs().Coordinate(b.Pointer))
	if a == b {
		return [2]ir.TypeID{nodeA, nodeA}, true
	}
	return [2]ir.TypeID{nodeA, nodeB}, placedA && placedB && heldA && heldB
}

// admitAlike reports whether the two nodes of each of pairs admit alike
// (nodePairs). A pair met again is taken as alike, so a cycle ends; past the
// judgment's bound, nothing is shown. An annotated judgment reads each pair's
// annotations too.
func (m *sameMeaning) admitAlike(pairs [][2]ir.TypeID) bool {
	for queue := pairs; len(queue) > 0; queue = queue[1:] {
		entry := queue[0]
		left, okA := m.throughBareAliases(entry[0])
		right, okB := m.throughBareAliases(entry[1])
		if !okA || !okB {
			return false
		}
		pair := [2]ir.TypeID{left, right}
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
	if !m.comparisons.Spend(1) {
		return nil, false
	}
	m.judged[pair] = true
	return m.nodePairs(pair[0], pair[1])
}

// annotationsCarried reports whether kept and other admit alike and, where
// they do, whether kept's nodes carry every annotation other's give.
func (m *sameMeaning) annotationsCarried(kept, other ir.TypeID) merge.AnnotationCarriage {
	m.annotated = true
	switch {
	case !m.admitAlike([][2]ir.TypeID{{kept, other}}):
		return merge.TypesNotEquivalent
	case m.firstDropsAnnotation:
		return merge.AnnotationsDiffer
	default:
		return merge.AnnotationsSubsumed
	}
}

// readAnnotations notes, in an annotated judgment, a pair whose first node
// does not carry every annotation its second gives (carries).
func (m *sameMeaning) readAnnotations(pair [2]ir.TypeID) {
	if m.annotated && !m.firstDropsAnnotation && !m.carries(pair[0], pair[1]) {
		m.firstDropsAnnotation = true
	}
}

// nodePairs reports whether the nodes a and b can admit alike, being of one
// kind and encoded alike but for what places and names them, and returns the
// pairs of nodes they do where each pair does: the nodes they name, and those
// the references they keep verbatim land on (textPairs).
func (m *sameMeaning) nodePairs(a, b ir.TypeID) ([][2]ir.TypeID, bool) {
	nodeA, heldA := m.nodes.lookup(a)
	nodeB, heldB := m.nodes.lookup(b)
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
		inA, placedA := schemactx.InDocumentOf(m.loweringContext, keptA[i].Provenance)
		inB, placedB := schemactx.InDocumentOf(m.loweringContext, keptB[i].Provenance)
		more, alike := m.textPairs(inA.DocPointer(keptA[i].Provenance.Pointer), inB.DocPointer(keptB[i].Provenance.Pointer), keptA[i].Value)
		if !placedA || !placedB || !alike {
			return nil, false
		}
		pairs = append(pairs, more...)
	}
	return pairs, true
}

// throughBareAliases returns id, or, where it names a bare alias
// (ir.AsBareAlias), the node its chain ends on, charging each hop against
// m.comparisons and returning false when the budget is exhausted.
func (m *sameMeaning) throughBareAliases(id ir.TypeID) (ir.TypeID, bool) {
	for {
		base, bare := bareAlias(m.nodes.lookup(id))
		if !bare {
			return id, true
		}
		if !m.comparisons.Spend(1) {
			return "", false
		}
		id = base
	}
}

// bareAliasChain yields id, then each node its chain of bare aliases
// (ir.AsBareAlias) reaches, in order, ending after maxMeaningPairs steps.
func (m *sameMeaning) bareAliasChain(id ir.TypeID) iter.Seq[ir.TypeID] {
	return func(yield func(ir.TypeID) bool) {
		steps := budget.New(budget.AtMost(maxMeaningPairs))
		for yield(id) {
			base, bare := bareAlias(m.nodes.lookup(id))
			if !bare || !steps.Spend(1) {
				return
			}
			id = base
		}
	}
}

// bareAlias returns the Base target of node where it is a non-nullable Scalar
// or Model adding nothing beyond that Base (ir.AsBareAlias).
func bareAlias(node ir.TypeDef, held bool) (ir.TypeID, bool) {
	if !held {
		return "", false
	}
	base, ok := ir.AsBareAlias(node)
	return base.Target, ok
}

// keptTexts returns the entries typeDef keeps verbatim that write a reference
// (unmodeled.WritesReference), its own and then each property's, each set by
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
			if unmodeled.WritesReference(set[key].Value) {
				out = append(out, set[key])
			}
		}
	}
	return out
}

// meaningText is typeDef's encoding as a stream of tokens, less each member
// ir.IsMetadataJSONField names and with each ID of edges, the nodes it names,
// spelled alike, so two nodes admitting alike but placed apart read alike. A
// value kept verbatim reads as written (encodingTokens). It is false where
// typeDef does not encode.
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
	skipAt := 0
	skipping := false
	for token, place, err := tokens.next(); err == nil; token, place, err = tokens.next() {
		// A token is read before the decoder moves on, which voids it.
		text, tokenKind := token.String(), token.Kind()
		depth := tokens.decoder.StackDepth()
		switch {
		case skipping:
			// The member's value ends with a token back at the member's depth.
			if depth == skipAt {
				skipping = false
			}
		case place == encodedName && ir.IsMetadataJSONField(text) && (text != "name" || tokens.decoder.PeekKind() == '{'):
			// A name is a node's or a member's Naming, an object; an encoding's
			// or XML hint's name, a string, says what it reads.
			skipAt, skipping = depth, true
		case place != verbatimToken && tokenKind == '"' && edgeTexts[text]:
			out.WriteString("\"\x00")
		default:
			out.WriteString(tokenKind.String() + text + "\x00")
		}
	}
	return out.String(), true
}

// tokenPlace is where in a node's encoding a token sits (encodingTokens).
type tokenPlace uint8

const (
	// encodedToken is a token of the IR's encoding that names no member.
	encodedToken tokenPlace = iota + 1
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
	decoder *jsontext.Decoder
	// verbatimAt is the depth of the Unmodeled entry whose value is being
	// read when hasVerbatim is true.
	verbatimAt  int
	hasVerbatim bool
}

// newEncodingTokens reads raw, a node's encoding.
func newEncodingTokens(raw []byte) *encodingTokens {
	return &encodingTokens{decoder: jsontext.NewDecoder(bytes.NewReader(raw))}
}

// next reads the next token, and where it sits.
func (t *encodingTokens) next() (jsontext.Token, tokenPlace, error) {
	token, err := t.decoder.ReadToken()
	depth := t.decoder.StackDepth()
	if t.hasVerbatim {
		// The value ends with a token back at its entry's depth.
		if depth == t.verbatimAt {
			t.hasVerbatim = false
		}
		return token, verbatimToken, err
	}
	kind, count := t.decoder.StackIndex(depth)
	if kind != '{' || count%2 != 1 {
		return token, encodedToken, err
	}
	if token.String() == "value" && keptVerbatimAt(t.decoder.StackPointer()) {
		t.verbatimAt, t.hasVerbatim = depth, true
	}
	return token, encodedName, err
}

// keptVerbatimAt reports whether at is where an Unmodeled entry's value
// sits, which holds the source's own text.
func keptVerbatimAt(at jsontext.Pointer) bool {
	return at.LastToken() == "value" && at.Parent().Parent().LastToken() == "unmodeled"
}

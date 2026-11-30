// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"hash/fnv"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/ir"
)

// AlikeClasses is a run's classes of nodes alike, each admitting exactly what
// the others admit as the judgment proves it (copies), and the representative
// a fold names for each: the least component, or the least node where the
// class holds none. A fold's choice among alike nodes is then a function of
// the document's content alone, never of which declarations a tie lets
// through. Build it with NewAlikeClasses.
type AlikeClasses struct {
	representative map[ir.TypeID]ir.TypeID
}

// maxAlikeConfirmations bounds the judgments NewAlikeClasses makes confirming
// that nodes whose keys match are alike, and maxClassesPerKey the classes of
// one key a node is judged against (styleguide bounded-everything rule), so
// the build costs at most maxClassesPerKey judgments a node. Past either, a
// node stays a class of its own, and a fold chooses as it would with no class.
const (
	maxAlikeConfirmations = 1 << 20
	maxClassesPerKey      = 16
)

// alikeKeyDepth bounds how deep a node's key reads the nodes it names, as
// deep as the judgment compares them (maxJudgeDepth), so a cyclic or deep
// registry keys in bounded time; below it a key reads kinds alone, which only
// grows a bucket the judgment then splits.
const alikeKeyDepth = maxJudgeDepth

// NewAlikeClasses builds the classes of g's registry: every node a run
// lowered, those the composed namespace holds aside, since a fold mints them,
// keyed by kind and what the judgment compares (alikeKey), then joined within
// each key by the judgment, union-find over the pairs it proves the same, at
// most maxAlikeConfirmations judgments in all.
func NewAlikeClasses(g Merger) *AlikeClasses {
	classes, _ := alikeClassesOf(g)
	return classes
}

// alikeClassesOf is NewAlikeClasses, with the judgments it made.
func alikeClassesOf(g Merger) (*AlikeClasses, int) {
	buckets := map[string][]ir.TypeID{}
	keys := alikeKeys{reg: g.registry(), memo: map[alikeKeyAt]string{}, content: map[ir.TypeID]alikeContent{}}
	for _, id := range slices.Sorted(maps.Keys(g.Reg)) {
		if key, ok := keys.of(id, alikeKeyDepth); ok && !composedSpace(id) {
			buckets[key] = append(buckets[key], id)
		}
	}
	judge := g.judgeAt(nil, nil)
	picking := classPicking{g: g, keys: keys, classOf: map[ir.TypeID]int{}, picked: map[int]ir.TypeID{}, visiting: map[int]bool{}}
	confirmations := 0
	for _, key := range slices.Sorted(maps.Keys(buckets)) {
		confirmations += picking.join(judge, buckets[key], maxAlikeConfirmations-confirmations)
	}
	classes := &AlikeClasses{representative: map[ir.TypeID]ir.TypeID{}}
	for _, class := range picking.classes {
		representative := picking.representativeOf(class[0], 0)
		for _, id := range class {
			classes.representative[id] = representative
		}
	}
	return classes, confirmations
}

// classPicking joins a registry's nodes into classes and picks each class's
// representative (representativeOf).
type classPicking struct {
	g        Merger
	keys     alikeKeys
	classes  [][]ir.TypeID
	classOf  map[ir.TypeID]int
	picked   map[int]ir.TypeID
	visiting map[int]bool
}

// join joins the nodes of one bucket into classes, each node the first of the
// bucket's first maxClassesPerKey classes whose first node the judgment proves
// it the same as, judging at most budget pairs. A class of one node is none.
// It returns the pairs it judged.
func (p *classPicking) join(judge typeJudge, bucket []ir.TypeID, budget int) int {
	if len(bucket) < 2 {
		return 0
	}
	var classes [][]ir.TypeID
	spent := 0
	for _, id := range bucket {
		joined := false
		for k := range classes[:min(len(classes), maxClassesPerKey)] {
			if spent >= budget {
				break
			}
			spent++
			if judge.relateFrom(ir.TypeRef{Target: classes[k][0]}, ir.TypeRef{Target: id}, 0) == relSame {
				classes[k], joined = append(classes[k], id), true
				break
			}
		}
		if !joined {
			classes = append(classes, []ir.TypeID{id})
		}
	}
	for _, class := range classes {
		if len(class) > 1 {
			for _, id := range class {
				p.classOf[id] = len(p.classes)
			}
			p.classes = append(p.classes, class)
		}
	}
	return spent
}

// representativeOf returns the representative of id's class, picked once,
// and id itself where it is in no class, or where reading it would pass
// maxJudgeDepth classes or meet one being picked, which a cycle of classes
// naming each other reaches.
func (p *classPicking) representativeOf(id ir.TypeID, depth int) ir.TypeID {
	k, held := p.classOf[id]
	if !held {
		return id
	}
	if picked, ok := p.picked[k]; ok {
		return picked
	}
	if p.visiting[k] || depth > maxJudgeDepth {
		return id
	}
	p.visiting[k] = true
	keys := make([]representativeKey, len(p.classes[k]))
	for i, member := range p.classes[k] {
		keys[i] = p.keyOf(member, depth)
	}
	least := slices.MinFunc(keys, compareRepresentatives).id
	delete(p.visiting, k)
	p.picked[k] = least
	return least
}

// representativeKey is what a class's representative is chosen by, read once
// a node (classPicking.keyOf).
type representativeKey struct {
	id          ir.TypeID
	node        ir.TypeDef
	anonymous   bool
	written     jsontext.Pointer
	source      int
	namesOthers int
	standsFor   string
}

// keyOf reads what id is ordered by among its class: whether it is hoisted
// inline, where it is written, its allOf indices erased
// (withoutAllOfIndices), its document, and what the nodes it names stand for
// (namesThrough).
func (p *classPicking) keyOf(id ir.TypeID, depth int) representativeKey {
	td, _ := p.g.resolve(id)
	typeCommon := td.Common()
	stands, others := p.namesThrough(id, depth)
	return representativeKey{id: id, node: td, anonymous: typeCommon.Anonymous,
		written: jsontext.Pointer(withoutAllOfIndices(typeCommon.Provenance.Pointer)), source: typeCommon.Provenance.Source,
		namesOthers: others, standsFor: stands}
}

// compareRepresentatives orders two nodes of a class as its representative is
// chosen, by what the document holds and never by the order of its allOf
// entries: a named component before any node hoisted inline, then where each
// is written, its document, the one naming fewer nodes that are not their own
// class's representative, what those stand for, what it says
// (erasedContent), read only where all else ties, and its ID.
func compareRepresentatives(a, b representativeKey) int {
	order := cmp.Or(compareBool(a.anonymous, b.anonymous), provenance.ComparePointers(a.written, b.written),
		cmp.Compare(a.source, b.source), cmp.Compare(a.namesOthers, b.namesOthers), strings.Compare(a.standsFor, b.standsFor))
	if order != 0 {
		return order
	}
	return cmp.Or(strings.Compare(erasedContent(a.node), erasedContent(b.node)), strings.Compare(string(a.id), string(b.id)))
}

// namesThrough returns what the nodes id names stand for, each its class's
// representative, allOf indices erased, and how many it names that are not.
func (p *classPicking) namesThrough(id ir.TypeID, depth int) (string, int) {
	content, _ := p.keys.contentOf(id)
	var stands strings.Builder
	others := 0
	for _, child := range content.children {
		representative := p.representativeOf(child.Target, depth+1)
		if representative != child.Target {
			others++
		}
		stands.WriteString(withoutAllOfIndexText(string(representative)) + "|")
	}
	return stands.String(), others
}

// erasedContent is td encoded but for where it was declared (siteless), each
// allOf index in the IDs it names erased, so two copies an allOf's entries
// write compare alike whichever entry writes which.
func erasedContent(td ir.TypeDef) string {
	value := reflect.ValueOf(td)
	copied := reflect.New(value.Type().Elem())
	copied.Elem().Set(value.Elem())
	copied.Elem().FieldByName("TypeCommon").Set(reflect.ValueOf(siteless(*td.Common())))
	return withoutAllOfIndexText(encodeKeyText(copied.Interface()))
}

// withoutAllOfIndexText is text with the index after each /allOf/ dropped.
func withoutAllOfIndexText(text string) string {
	var out strings.Builder
	for {
		before, after, found := strings.Cut(text, "/allOf/")
		if !found {
			out.WriteString(text)
			return out.String()
		}
		rest := strings.TrimLeft(after, "0123456789")
		out.WriteString(before + "/allOf")
		if len(rest) == len(after) {
			out.WriteString("/")
		}
		text = rest
	}
}

// compareBool orders false before true.
func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

// Representative returns the node a fold names for id: its class's
// representative, or id where it is alike to no other node or c is nil.
func (c *AlikeClasses) Representative(id ir.TypeID) ir.TypeID {
	if c == nil {
		return id
	}
	if representative, ok := c.representative[id]; ok {
		return representative
	}
	return id
}

// composedSpace reports whether id is in the composed namespace, where a fold
// mints what it builds.
func composedSpace(id ir.TypeID) bool {
	parts := strings.SplitN(string(id), "/", 3)
	space, _, _ := strings.Cut(parts[min(1, len(parts)-1)], "@")
	return space == string(ids.ComposedSpace)
}

// alikeKeyAt is a node and the depth its key reads to.
type alikeKeyAt struct {
	id    ir.TypeID
	depth int
}

// alikeContent is what a node says itself, hashed once: what the judgment
// compares of it beside the nodes it names, and those nodes, in order.
type alikeContent struct {
	hash     string
	children []ir.TypeRef
}

// alikeKeys keys the nodes of one registry: each node's content read once,
// and its key once per depth.
type alikeKeys struct {
	reg     registry
	memo    map[alikeKeyAt]string
	content map[ir.TypeID]alikeContent
}

// of returns the key of the node at id read depth levels down: its content
// (contentOf) with each node it names keyed a level down. Two nodes the
// judgment proves the same key alike; two keyed alike may still differ. It
// returns false for a node no other is alike to: a primitive, a degraded node,
// an external one, a model composing another, which a settlement may yet
// change, or one the registry does not hold.
func (k alikeKeys) of(id ir.TypeID, depth int) (string, bool) {
	at := alikeKeyAt{id, depth}
	if key, ok := k.memo[at]; ok {
		return key, key != ""
	}
	key := ""
	if content, ok := k.contentOf(id); ok {
		sum := fnv.New128a()
		sum.Write([]byte(content.hash))
		for i := range content.children {
			sum.Write([]byte("|" + k.ref(&content.children[i], depth)))
		}
		key = hex.EncodeToString(sum.Sum(nil))
	}
	k.memo[at] = key
	return key, key != ""
}

// contentOf returns the content of the node at id, read once, and false where
// no node is alike to it.
func (k alikeKeys) contentOf(id ir.TypeID) (alikeContent, bool) {
	if content, ok := k.content[id]; ok {
		return content, content.hash != ""
	}
	var content alikeContent
	if td, ok := k.reg.resolve(id); ok {
		content = localContent(td)
	}
	k.content[id] = content
	return content, content.hash != ""
}

// localContent is the content of td: the node as the judgment compares it,
// beside where it was declared and its notes (unjudgedCommon), each reference
// cleared of its target and the target listed among its children, and a model
// as its skeleton (modelSkeleton). A node no other is alike to has none.
func localContent(td ir.TypeDef) alikeContent {
	var parts []any
	var children []ir.TypeRef
	take := func(ref ir.TypeRef) ir.TypeRef {
		children = append(children, ref)
		return ir.TypeRef{Nullable: ref.Nullable}
	}
	switch node := td.(type) {
	case *ir.Literal:
		parts = []any{"literal", node.ValueType, node.Value}
	case *ir.Enum:
		parts = []any{"enum", node.ValueType, node.Closed, node.Flags, node.Constraints, idless(node.Members)}
	case *ir.Scalar:
		parts = []any{"scalar", node.Constraints, node.Encoding, takeAll(optionalRef(node.Base), take)}
	case *ir.List:
		parts = []any{"list", node.Constraints, node.Encoding, take(node.ElementType)}
	case *ir.MapT:
		parts = []any{"map", node.Constraints, takeAll(optionalRef(node.Key), take), take(node.Value)}
	case *ir.Tuple:
		parts = []any{"tuple", node.Constraints, takeAll(node.ElementTypes, take), takeAll(optionalRef(node.Rest), take)}
	case *ir.Union:
		variants := make([]ir.TypeRef, len(node.Variants))
		for i := range node.Variants {
			variants[i] = node.Variants[i].Type
		}
		parts = []any{"union", node.Exclusive, node.Closed, node.Constraints, takeAll(variants, take)}
	case *ir.Model:
		sk, ok := modelSkeleton(node)
		if !ok || node.Base != nil || len(node.Mixins) > 0 {
			return alikeContent{}
		}
		children = sk.refs
		parts = []any{"model", sk.model, sk.tag}
	default:
		return alikeContent{}
	}
	return alikeContent{hash: encodeKey(parts), children: children}
}

// optionalRef is ref as a list of none or one.
func optionalRef(ref *ir.TypeRef) []ir.TypeRef {
	if ref == nil {
		return nil
	}
	return []ir.TypeRef{*ref}
}

// ref keys the node ref names a level down, where depth reads past it: its
// kind alone at the bound, and a primitive by its ID, which is its kind.
func (k alikeKeys) ref(ref *ir.TypeRef, depth int) string {
	td, ok := k.reg.resolve(ref.Target)
	if !ok {
		return "?"
	}
	if _, primitive := td.(*ir.Primitive); primitive || depth == 0 {
		return string(td.Kind()) + ":" + primitiveName(td)
	}
	key, ok := k.of(ref.Target, depth-1)
	if !ok {
		return string(ref.Target)
	}
	return key
}

// primitiveName is a primitive's kind, and "" for any other node.
func primitiveName(td ir.TypeDef) string {
	if primitive, ok := td.(*ir.Primitive); ok {
		return string(primitive.PrimitiveKind)
	}
	return ""
}

// encodeKeyText encodes v deterministically, an encoding that fails keying
// apart, as encodeKey says.
func encodeKeyText(v any) string {
	data, err := json.Marshal(v, json.Deterministic(true))
	return string(data) + fmt.Sprint(err)
}

// encodeKey hashes parts, encoded deterministically, to one fixed-size key, so
// a key naming another's stays short however deep it reads. No part the IR
// holds fails to encode; one that did keys apart, which only leaves its node a
// class of its own, and two keys colliding only grow a bucket the judgment then
// splits.
func encodeKey(parts []any) string {
	sum := fnv.New128a()
	sum.Write([]byte(encodeKeyText(parts)))
	return hex.EncodeToString(sum.Sum(nil))
}

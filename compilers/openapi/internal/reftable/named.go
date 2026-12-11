// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"context"
	"encoding/json/jsontext"
	"math"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/fragment"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// NamedPointerBytes totals the JSON pointers, keys as written, of the nodes a
// compile of root names one by one, as docs/compilers/openapi.md#source-budgets
// says, reading schemas by the minor's grammar: its caller answers for
// dialects and for keys the Format section refuses. complete is false where
// the total cannot be taken: a reference leaves the document, names nothing,
// passes a Reference Object or is read under an `$id`; a fragment is no JSON
// pointer; merges nest past nodeview.MergeDepthLimit; or past maxSteps.
//
// Two generated tests hold it to the walks it predicts, over their grammars
// alone: TestNamedPointerBytes_TotalsWhatATablesWalksSpell the binder's,
// e2e's TestCompile_SpellsNoPointerTheNamedTotalLeavesOut a compile's.
func NamedPointerBytes(ctx context.Context, treeRoot *yaml.Node, maxSteps int) (bytes int, complete bool) {
	counter := namedCounter{memo: map[namedKey]namedShape{}, steps: budget.New(budget.AtMost(maxSteps)),
		view: nodeview.New(), root: nodeview.DocumentRoot(treeRoot), complete: true}
	if counter.root == nil {
		return 0, true
	}
	counter.components, counter.schemes = counter.declared("schemas"), counter.declared("securitySchemes")
	version, _ := scalarText(counter.view.ChildByToken(counter.root, "openapi"))
	counter.keysByURI = specrules.Table().SecurityRules(version).NamesByURI()
	total := counter.shapeOf(ctx, namedKey{node: counter.root, atState: sDocument}).pointers
	landed := map[namedLanding]bool{}
	for i := 0; i < len(counter.refs) && counter.complete; i++ {
		target, pointer, ok := counter.landing(counter.refs[i].ref)
		at := namedLanding{pointer: pointer, atState: counter.refs[i].atState}
		if !ok || landed[at] || stateOf(sDocument, slices.Collect(pointer.Tokens())) == at.atState {
			continue
		}
		landed[at] = true
		got := counter.shapeOf(ctx, namedKey{node: target, atState: at.atState})
		total = sat(total, sat(got.pointers, satMul(got.nodes, pointerBytes(pointer))))
	}
	return total, counter.complete && !counter.view.Exhausted()
}

// pointerBytes is the bytes of pointer as its tokens are written.
func pointerBytes(pointer jsontext.Pointer) int {
	count := 0
	for token := range pointer.Tokens() {
		count = sat(count, len(token)+1)
	}
	return count
}

// namedKey is a node read at a state of the grammar.
type namedKey struct {
	node    *yaml.Node
	atState grammarState
}

// namedShape is what a node read at a state names: how many nodes, and how
// many bytes their pointers from the node total.
type namedShape struct{ nodes, pointers int }

// namedRef is a reference a node read at atState writes, which lands in
// atState's kind.
type namedRef struct {
	ref     string
	atState grammarState
}

// namedLanding is a position a reference lands at, read as the kind atState
// reads. The binder walks each from where it lands, and an anchor can place
// one node at many, so a landing is told apart by its pointer, not by its node.
type namedLanding struct {
	pointer jsontext.Pointer
	atState grammarState
}

// namedCounter is one NamedPointerBytes in progress: each (node, state)
// measured, and the references found on the way, read once each. components
// and schemes are the keys of the document's schema and security scheme
// components, which a discriminator's value and a Security Requirement Object's
// key name by key as the binder reads one (Config.Components,
// Config.SecuritySchemes), and keysByURI whether the minor it declares reads
// any other such key as a URI (Config.KeysByURI).
type namedCounter struct {
	memo       map[namedKey]namedShape
	view       *nodeview.View
	root       *yaml.Node
	components map[string]bool
	schemes    map[string]bool
	refs       []namedRef
	steps      budget.Budget
	keysByURI  bool
	complete   bool
}

// declared is the keys the document writes under kind in its components.
func (w *namedCounter) declared(kind string) map[string]bool {
	keys := map[string]bool{}
	for _, pair := range w.view.MappingPairs(w.view.ChildByToken(nodeview.Deref(w.view.ChildByToken(w.root, "components")), kind)) {
		keys[pair.Key] = true
	}
	return keys
}

// namedFrame is a (node, state) the walk has entered, and whether its
// children were pushed.
type namedFrame struct {
	key    namedKey
	pushed bool
}

// shapeOf measures what top names, over an explicit stack: each (node, state)
// once, an alias as what it names, a node read raw as rawNamed counts it.
func (w *namedCounter) shapeOf(ctx context.Context, top namedKey) namedShape {
	stack := []namedFrame{{key: top}}
	for len(stack) > 0 && w.complete {
		current := &stack[len(stack)-1]
		if _, done := w.memo[current.key]; done {
			stack = stack[:len(stack)-1]
			continue
		}
		if !w.steps.Spend(1) || w.steps.Spent()%nodeview.AskEvery == 0 && ctx.Err() != nil {
			w.complete = false
			break
		}
		if !current.pushed {
			current.pushed = true
			stack = append(stack, w.below(current.key)...)
			continue
		}
		w.memo[current.key] = w.measured(current.key)
		stack = stack[:len(stack)-1]
	}
	return w.memo[top]
}

// below returns the (node, state) pairs at's shape is made of, and
// notes the references at writes. A scalar read raw holds none, so a
// raw value costs a step for each mapping and list it holds.
func (w *namedCounter) below(at namedKey) []namedFrame {
	node := at.node
	if node == nil {
		return nil
	}
	w.noteRefs(at)
	var out []namedFrame
	w.eachNamedChild(node, at.atState, func(child *yaml.Node, childState grammarState, _ int) {
		if childState == sRaw && (child == nil || child.Kind == yaml.ScalarNode) {
			return
		}
		if _, done := w.memo[namedKey{node: child, atState: childState}]; !done {
			out = append(out, namedFrame{key: namedKey{node: child, atState: childState}})
		}
	})
	return out
}

// measured is at's shape once what it is made of is measured. A node
// read raw names what a compile names inside it and not itself, which the node
// holding it adds (rawNamed).
func (w *namedCounter) measured(at namedKey) namedShape {
	node := at.node
	if node == nil {
		return namedShape{}
	}
	out := namedShape{nodes: 1}
	if at.atState == sRaw {
		out = rawNamed(node)
	}
	member := node.Kind == yaml.MappingNode && at.atState != sRaw
	w.eachNamedChild(node, at.atState, func(child *yaml.Node, childState grammarState, edge int) {
		got := w.memo[namedKey{node: child, atState: childState}]
		if childState == sRaw && at.atState != sRaw {
			// A raw value's root, which a compile names alone.
			got.nodes = sat(got.nodes, 1)
		}
		if member {
			// The member's key, a node at its value's pointer.
			got.nodes = sat(got.nodes, 1)
		}
		out.nodes = sat(out.nodes, got.nodes)
		out.pointers = sat(out.pointers, sat(got.pointers, satMul(got.nodes, edge)))
	})
	return out
}

// rawNamed is what a compile names at node itself, a node inside a value the
// grammar keeps raw: each key a mapping writes more than once, where the rule
// table places a finding at that key's pointer (nodeview.RepeatedKeys, as
// specrules' check of a raw value asks), and nothing else.
func rawNamed(node *yaml.Node) namedShape {
	var out namedShape
	if node.Kind != yaml.MappingNode {
		return out
	}
	for _, key := range nodeview.RepeatedKeys(node) {
		out.nodes = sat(out.nodes, 1)
		out.pointers = sat(out.pointers, len(key)+1)
	}
	return out
}

// eachNamedChild hands visit each child of node read at curState, what an
// alias names in its place, with the state it is read at and the bytes its step
// adds to a pointer: a key or an index, and a '/'. A mapping's are its members'
// values as the binder reads them (nodeview.View.MappingPairs): those a `<<`
// merge key brings in among its own, which a compile names at the mapping, and
// a key written twice at its last copy.
func (w *namedCounter) eachNamedChild(node *yaml.Node, curState grammarState, visit func(child *yaml.Node, childState grammarState, edge int)) {
	switch node.Kind {
	case yaml.MappingNode:
		for _, pair := range w.view.MappingPairs(node) {
			visit(pair.Val, step(curState, pair.Key), len(pair.Key)+1)
		}
	case yaml.SequenceNode:
		for i, item := range node.Content {
			token := strconv.Itoa(i)
			visit(nodeview.Deref(item), step(curState, token), len(token)+1)
		}
	default:
	}
}

// noteRefs notes what the mapping key reads as a reference: its $ref
// where its state reads one, and for a schema its $dynamicRef, which lands as a
// $ref does or on the anchor its plain name expands to, and each value its
// discriminator names a schema by (mappingValues), by its text whatever its
// tag, that spells no schema component's key, which names that component where
// it is declared. A Security Requirement Object's are its keys (noteKeys).
func (w *namedCounter) noteRefs(key namedKey) {
	if key.node.Kind != yaml.MappingNode {
		return
	}
	if key.atState == sSecurityRequirement {
		w.noteKeys(key.node)
		return
	}
	_, object := refKinds[key.atState]
	if key.atState != sSchema && !object {
		return
	}
	if ref, ok := scalarText(w.view.ChildByToken(key.node, "$ref")); ok {
		w.refs = append(w.refs, namedRef{ref: ref, atState: key.atState})
	}
	if key.atState != sSchema {
		return
	}
	if ref, ok := scalarText(w.view.ChildByToken(key.node, "$dynamicRef")); ok {
		w.refs = append(w.refs, namedRef{ref: ref, atState: sSchema})
	}
	if w.view.ChildByToken(key.node, "$id") != nil {
		w.complete = false
		return
	}
	for _, node := range mappingValues(w.view, key.node) {
		if !w.components[node.Value] {
			w.refs = append(w.refs, namedRef{ref: node.Value, atState: sSchema})
		}
	}
}

// noteKeys notes each key of the Security Requirement Object node that names no
// security scheme component as a reference to a Security Scheme Object, the
// key its URI, where the document's minor reads a key so, as the binder reads
// one (finder.requirementKeys).
func (w *namedCounter) noteKeys(node *yaml.Node) {
	for _, pair := range w.view.MappingPairs(node) {
		if w.keysByURI && !w.schemes[pair.Key] {
			w.refs = append(w.refs, namedRef{ref: pair.Key, atState: sSecurityScheme})
		}
	}
}

// landing returns the node ref names in the document and its pointer, its
// fragment read as the binder reads one (fragment.Pointer). It is false, and
// the total incomplete, for a reference leaving the document, whose fragment
// is no JSON pointer, or whose pointer names nothing or passes a Reference
// Object, either of which the binder answers by a rule of its own.
func (w *namedCounter) landing(ref string) (*yaml.Node, jsontext.Pointer, bool) {
	pointer := fragment.Pointer(ref)
	if !strings.HasPrefix(ref, "#") || pointer != "" && !strings.HasPrefix(string(pointer), "/") || !pointer.IsValid() {
		w.complete = false
		return nil, "", false
	}
	path, found := w.view.DocumentPath(w.root, pointer)
	if !found || len(path) == 0 || w.passesReference(path, pointer) {
		w.complete = false
		return nil, "", false
	}
	return path[len(path)-1], pointer, true
}

// passesReference reports whether pointer, read from the document's root
// along path, passes a mapping the grammar reads as a Reference Object that
// writes a $ref. The binder reads on in the object that reference names
// (resolver.through), not in what the mapping writes beside its $ref. A path
// item's own fields, which the binder reads in place, are not told apart.
func (w *namedCounter) passesReference(path []*yaml.Node, pointer jsontext.Pointer) bool {
	curState, i := sDocument, 0
	for token := range pointer.Tokens() {
		_, object := refKinds[curState]
		if _, refs := scalarText(w.view.ChildByToken(path[i], "$ref")); object && refs {
			return true
		}
		curState, i = step(curState, token), i+1
	}
	return false
}

// scalarText is the text of node, its alias followed, when it is a scalar that
// is no null.
func scalarText(node *yaml.Node) (string, bool) {
	node = nodeview.Deref(node)
	if node == nil || node.Kind != yaml.ScalarNode || node.ShortTag() == "!!null" {
		return "", false
	}
	return node.Value, true
}

// sat is a+b for counts that are not negative, held at math.MaxInt.
func sat(a, b int) int {
	if a > math.MaxInt-b {
		return math.MaxInt
	}
	return a + b
}

// satMul is a*b for counts that are not negative, held at math.MaxInt.
func satMul(a, b int) int {
	if a != 0 && b > math.MaxInt/a {
		return math.MaxInt
	}
	return a * b
}

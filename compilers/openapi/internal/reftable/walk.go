// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
)

// walkRoot is a position a walk for reference sites starts from, and the state
// it is read at: the source's root, a position a schema $ref's hop lands on,
// read as a schema, or one a reference object's lands on, read as its kind.
type walkRoot struct {
	at    DocumentPointer
	state grammarState
}

// walkFrame is one position a walk has yet to read. In the source's own walk,
// which reads the identifiers its schemas declare, res indexes the resource
// its parent's content is in (identifiers.resources), and dialect is the one
// its parent is read in. A frame pushed below another holds its parent's
// position and, in token, its own key or index (below), and its pointer is
// spelled once the walk reads it, so a value it drops unread spells none.
type walkFrame struct {
	node    *yaml.Node
	at      DocumentPointer
	token   string
	dialect string
	res     int32
	state   grammarState
	below   bool
}

// spelled returns f holding its own position, spelled where it held its
// parent's (below): what a walk calls on each frame it reads.
func (f walkFrame) spelled() walkFrame {
	if f.below {
		f.at, f.below = f.at.below(f.token), false
	}
	return f
}

// finder finds the positions a table answers for: the schema sites, the
// discriminator mapping values, the reference objects, and the landings of
// each, walking each root as it is noted, and the identifiers each document's
// schemas declare. It keeps what it has found, and which of that is new since
// the table last settled.
type finder struct {
	docs          *documentSet
	ids           *identifiers
	work          *workBudget
	sites         map[DocumentPointer]bool
	mappingSites  map[discriminatorMappingKey]bool
	objects       map[objectKey]bool
	fresh         []DocumentPointer
	freshMappings []discriminatorMappingKey
	freshObjects  []objectKey
	freshDynamic  []dynamicRefSite
	// freshRecursive is each $recursiveRef found since the table last settled
	// (dynamicOf).
	freshRecursive []DocumentPointer
	expansions     []dynamicExpansion
	landings       map[DocumentPointer]bool
	// objLandings is each position a reference object's chain lands on that
	// the grammar reads as no object of its kind (ExternalObjectTarget).
	objLandings map[objectKey]bool
	// tupled is each schema the parser's model cannot hold, by the schema
	// writing it (tupleOf).
	tupled map[DocumentPointer]DocumentPointer
	// discriminators is each discriminator object a schema the walks read
	// writes, by where it is written (noteDiscriminator).
	discriminators map[DocumentPointer]*yaml.Node
	// patterns is each distinct pattern or patternProperties key written on a
	// reached schema per document, lazily allocated only when a schema carries one.
	patterns map[DocID]map[string]bool
	pending  []walkRoot
	covered  map[walkRoot]bool
	roots    map[DocumentPointer]grammarState
}

// newFinder returns a finder over docs that has found nothing, noting what the
// documents declare in ids.
func newFinder(docs *documentSet, work *workBudget, ids *identifiers) *finder {
	return &finder{docs: docs, ids: ids, work: work, sites: map[DocumentPointer]bool{}, mappingSites: map[discriminatorMappingKey]bool{},
		objects: map[objectKey]bool{}, landings: map[DocumentPointer]bool{}, objLandings: map[objectKey]bool{},
		tupled: map[DocumentPointer]DocumentPointer{}, discriminators: map[DocumentPointer]*yaml.Node{}, covered: map[walkRoot]bool{},
		roots: map[DocumentPointer]grammarState{}}
}

// walk reads every position below from by the grammar, noting each schema position
// that writes a $ref (a site), each discriminator mapping value that can name a
// position (mapping), and each reference object (objects). A node an alias places at several positions is read at each,
// as the parser reads it. With mark, each position read at a state is noted, so
// a later root inside one already read is not read again; the source's own walk
// from its root notes none, and reads its identifiers the first time it runs.
func (w *finder) walk(from walkRoot, mark bool) {
	if prev, seen := w.roots[from.at]; !seen || from.state < prev {
		w.roots[from.at] = from.state
	}
	declaring := !mark && !w.ids.read[from.at.Doc]
	if !declaring {
		// The dialect roots a walk reads are those its document declares.
		w.identify(from.at.Doc)
	}
	w.ids.read[from.at.Doc] = w.ids.read[from.at.Doc] || declaring
	startNode := w.docs.node(from.at)
	stack := []walkFrame{{node: startNode, at: from.at, state: from.state, dialect: startDialect(w.docs, w.ids.dialects, w.landings, from.at, startNode)}}
	for len(stack) > 0 && w.work.spend(1) {
		frame := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		node := yamltree.Deref(frame.node)
		if node == nil || !modelled(frame.state) {
			continue
		}
		frame = frame.spelled()
		if mark {
			if w.covered[walkRoot{frame.at, frame.state}] {
				continue
			}
			w.covered[walkRoot{frame.at, frame.state}] = true
		}
		w.visit(node, frame)
		if declaring {
			frame = w.declared(node, frame)
		} else if len(w.ids.dialects) > 0 {
			frame.dialect = rootDialect(w.ids.dialects, frame.at, frame.dialect)
		}
		if frame.state == sSchema {
			w.dynamicOf(node, frame)
		}
		w.tupleOf(node, frame)
		stack = w.pushChildren(stack, node, frame)
	}
}

// identify reads what the schemas of document id declare, the first time it is
// asked, whole: OAS 3.1 §4.3.1 has a document parsed complete before a reference
// to it is deemed unresolvable, so what a reference names of it depends on
// nothing read before. It notes no site, as a position of another document
// answers only for what a reference reaches.
func (w *finder) identify(id DocID) {
	if w.ids.read[id] {
		return
	}
	w.ids.read[id] = true
	res := w.ids.document(id, resources{w.docs}.document(id))
	doc := w.docs.at(id)
	stack := []walkFrame{{node: doc.root, at: DocumentPointer{Doc: id}, state: doc.identityState(), res: res,
		dialect: doc.defaultDialect()}}
	for len(stack) > 0 && w.work.spend(1) {
		frame := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		node := yamltree.Deref(frame.node)
		if node == nil || !modelled(frame.state) {
			continue
		}
		stack = w.pushChildren(stack, node, w.declared(node, frame.spelled()))
	}
}

// identifyAll reads what each document opened so far declares, starting past
// those an earlier call read, so a pass that drains many times reads each once.
func (w *finder) identifyAll() {
	for ; w.ids.scanned < DocID(w.docs.count()); w.ids.scanned++ {
		if !w.work.spend(1) {
			return
		}
		w.identify(w.ids.scanned)
	}
}

// declared notes the identifiers the schema at frame, holding node,
// declares, and returns frame as its children read it: in the resource its
// content is in.
func (w *finder) declared(node *yaml.Node, frame walkFrame) walkFrame {
	if frame.state == sSchema || frame.state == sLoose {
		frame.res, frame.dialect = w.ids.declare(resources{w.docs}, frame.res, frame.at, node, frame.dialect)
	}
	return frame
}

// visit notes what the position frame, holding node, gives the table.
func (w *finder) visit(node *yaml.Node, frame walkFrame) {
	if frame.state == sSecurityRequirement {
		w.requirementKeys(node, frame)
		return
	}
	if frame.state != sSchema {
		w.objectOf(node, frame)
		return
	}
	if _, ok := w.docs.at(frame.at.Doc).refOf(node); ok && !w.sites[frame.at] {
		w.sites[frame.at] = true
		w.fresh = append(w.fresh, frame.at)
	}
	w.mappingsOf(node, frame.at)
	w.patternsOf(node, frame.at.Doc)
}

// patternsOf records each string pattern and patternProperties key written on
// the schema node in doc so downstream pattern admission can pre-admit them in
// canonical order.
func (w *finder) patternsOf(node *yaml.Node, doc DocID) {
	view := w.docs.at(doc).view
	if patternNode := yamltree.Deref(view.ChildByToken(node, "pattern")); patternNode != nil && patternNode.Kind == yaml.ScalarNode && patternNode.Tag == "!!str" {
		w.notePattern(doc, patternNode.Value)
	}
	if patternProps := yamltree.Deref(view.ChildByToken(node, "patternProperties")); patternProps != nil && patternProps.Kind == yaml.MappingNode {
		for _, pair := range view.MappingPairs(patternProps) {
			w.notePattern(doc, pair.Key)
		}
	}
}

// notePattern records pattern under doc in w's lazily allocated pattern set.
func (w *finder) notePattern(doc DocID, pattern string) {
	if w.patterns == nil {
		w.patterns = map[DocID]map[string]bool{}
	}
	set := w.patterns[doc]
	if set == nil {
		set = map[string]bool{}
		w.patterns[doc] = set
	}
	set[pattern] = true
}

// objectOf notes the position frame, holding node, as a reference object
// of the kind its state reads, where it writes a $ref: a string one, read as
// the model reads the mapping, a `<<` merging it in included.
func (w *finder) objectOf(node *yaml.Node, frame walkFrame) {
	kind, ok := refKinds[frame.state]
	if !ok {
		return
	}
	if _, refs := w.docs.at(frame.at.Doc).refOf(node); !refs {
		return
	}
	if key := (objectKey{at: frame.at, kind: kind}); !w.objects[key] {
		w.objects[key] = true
		w.freshObjects = append(w.freshObjects, key)
	}
}

// requirementKeys notes each key of the Security Requirement Object node, at
// frame, that names no securitySchemes component of the source, as a
// reference to a Security Scheme Object written where the key is, the key its
// URI, where the document holding it reads a key as a URI (Config.KeysByURI).
func (w *finder) requirementKeys(node *yaml.Node, frame walkFrame) {
	if node.Kind != yaml.MappingNode || !w.docs.keysByURI(frame.at.Doc) {
		return
	}
	for _, pair := range yamltree.Pairs(node) {
		if w.docs.schemes[pair.Key] {
			continue
		}
		at := frame.at.below(pair.Key)
		w.docs.keyRefs[at] = pair.Key
		if key := (objectKey{at: at, kind: RefSecurityScheme}); !w.objects[key] {
			w.objects[key] = true
			w.freshObjects = append(w.freshObjects, key)
		}
	}
}

// tupleOf notes each schema the schema at frame, holding node and read in
// frame's dialect, writes where the parser's model has no member to hold
// one: each entry of an `items` written as a list the dialect reads as a tuple,
// and the `additionalItems` beside it, its rest. The table builds a schema for
// each, as for a landing, held by the schema writing it.
func (w *finder) tupleOf(node *yaml.Node, frame walkFrame) {
	schema := frame.state == sSchema || frame.state == sLoose
	view := w.docs.at(frame.at.Doc).view
	if !schema || !w.docs.dialectRule(frame.at.Doc, frame.dialect).Tuples || !listsItems(view, node) {
		return
	}
	items := frame.at.below("items")
	for i := range yamltree.Deref(view.ChildByToken(node, "items")).Content {
		w.tupled[items.below(strconv.Itoa(i))] = frame.at
	}
	if yamltree.Deref(view.ChildByToken(node, "additionalItems")) != nil {
		w.tupled[frame.at.below("additionalItems")] = frame.at
	}
}

// dynamicRefSite is a $dynamicRef: where it is written, its value, and whether
// a $ref is written beside it, which is then the schema's reference.
type dynamicRefSite struct {
	at     DocumentPointer
	value  string
	beside bool
}

// dynamicExpansion is a dynamic reference written at from and the schema at to
// it names, which it reaches as a $ref reaches what it names: the one anchor
// of a $dynamicRef's name, or the root of a $recursiveRef's resource.
type dynamicExpansion struct {
	from, to DocumentPointer
}

// dynamicOf notes the dynamic reference the schema at frame, holding node
// and read in frame's dialect, writes: a $dynamicRef, which settle reads
// as the $ref it spells or as dynamic (staticSites), and a $recursiveRef of "#"
// where the dialect defines one (DialectRule.Recursive). Nothing but a
// reference builds a schema the model does not hold, another document's or raw
// YAML's (landed), and an expansion is one, so settle lands on what each
// dynamic one names (landDynamic).
func (w *finder) dynamicOf(node *yaml.Node, frame walkFrame) {
	doc := w.docs.at(frame.at.Doc)
	if ref, ok := dynamicRefValue(doc.view, node); ok {
		_, beside := doc.refOf(node)
		w.freshDynamic = append(w.freshDynamic, dynamicRefSite{at: frame.at, value: ref, beside: beside})
		return
	}
	ref, ok := scalarOf(doc.view.ChildByToken(node, "$recursiveRef"))
	if ok && strings.TrimSpace(ref) == "#" && w.docs.dialectRule(frame.at.Doc, frame.dialect).Recursive {
		w.freshRecursive = append(w.freshRecursive, frame.at)
	}
}

// landOn notes hop, the hop the dynamic reference written at from takes to what
// it names, as a $ref's would be (landed).
func (w *finder) landOn(from DocumentPointer, hop Hop) {
	w.landed(hop)
	w.expansions = append(w.expansions, dynamicExpansion{from: from, to: hop.Target})
}

// mappingsOf notes the discriminator the schema at schemaPointer, holding
// node, writes (noteDiscriminator), and each value of it that names no schema
// component of the source (Config.Components): a URI reference, with a
// fragment or without, as OpenAPI reads a value naming no schema. The parser
// reads none (docs/parser-library.md#mapping-unresolved), so each is bound
// here.
func (w *finder) mappingsOf(node *yaml.Node, schemaPointer DocumentPointer) {
	view := w.docs.at(schemaPointer.Doc).view
	w.noteDiscriminator(view, node, schemaPointer)
	values := mappingValues(view, node)
	if len(values) == 0 {
		return // an optimization: no pointer is spelled that nothing reads
	}
	disc := schemaPointer.below("discriminator")
	for _, mapping := range values {
		if w.docs.components[mapping.Value] {
			continue
		}
		if key := (discriminatorMappingKey{at: disc, value: mapping.Value}); !w.mappingSites[key] {
			w.mappingSites[key] = true
			w.freshMappings = append(w.freshMappings, key)
		}
	}
}

// mappingValues returns the scalars the discriminator of the schema node names
// schemas by, as view reads them, aliases followed: each value of its mapping,
// then its defaultMapping. The finder binds them and NamedPointerBytes weighs
// where they land, each by its text whatever its tag, so both ask here.
func mappingValues(view *yamltree.View, node *yaml.Node) []*yaml.Node {
	discriminatorNode := yamltree.Deref(view.ChildByToken(node, "discriminator"))
	if discriminatorNode == nil || discriminatorNode.Kind != yaml.MappingNode {
		return nil
	}
	var values []*yaml.Node
	for _, pair := range view.MappingPairs(yamltree.Deref(view.ChildByToken(discriminatorNode, "mapping"))) {
		values = append(values, pair.Val)
	}
	values = append(values, yamltree.Deref(view.ChildByToken(discriminatorNode, "defaultMapping")))
	return slices.DeleteFunc(values, func(otherNode *yaml.Node) bool { return otherNode == nil || otherNode.Kind != yaml.ScalarNode })
}

// pushChildren returns stack with the positions directly below parent,
// whose node is node, appended in order, so a walk reads its children with no
// slice of their own. Nothing beside a reference object's $ref is read but a
// path item's fields (refsOnly): OpenAPI ignores it, so it holds no reference
// and declares no identifier. Every frame a walk reads past its root is pushed
// here, which is where a test counts the pointers the walks may spell
// (Config.pushed).
func (w *finder) pushChildren(stack []walkFrame, node *yaml.Node, parent walkFrame) []walkFrame {
	if w.refsOnly(node, parent) {
		return stack
	}
	from := len(stack)
	switch node.Kind {
	case yaml.MappingNode:
		for _, pair := range w.docs.at(parent.at.Doc).view.MappingPairs(node) {
			stack = append(stack, walkFrame{node: pair.Val, at: parent.at, token: pair.Key, below: true,
				state: stepIn(w.docs, parent.at.Doc, node, parent.state, pair.Key, parent.dialect), res: parent.res, dialect: parent.dialect})
		}
	case yaml.SequenceNode:
		for i, child := range node.Content {
			token := strconv.Itoa(i)
			stack = append(stack, walkFrame{node: child, at: parent.at, token: token, below: true, state: step(parent.state, token),
				res: parent.res, dialect: parent.dialect})
		}
	}
	if note := w.docs.cfg.pushed; note != nil {
		for _, pushedFrame := range stack[from:] {
			note(pushedFrame.at.below(pushedFrame.token), node.Kind == yaml.MappingNode)
		}
	}
	return stack
}

// refsOnly reports whether frame, holding node, is a reference object
// other than a path item, whose fields beside its $ref OpenAPI gives a meaning
// (docs/compilers/openapi.md#path-item-ref-fields): one whose $ref is all of it
// the specification reads.
func (w *finder) refsOnly(node *yaml.Node, frame walkFrame) bool {
	kind, ok := refKinds[frame.state]
	if !ok || kind == RefPathItem {
		return false
	}
	_, refs := w.docs.at(frame.at.Doc).refOf(node)
	return refs
}

// below is the position token names under p.
func (p DocumentPointer) below(token string) DocumentPointer {
	return DocumentPointer{Doc: p.Doc, Pointer: jsonpointer.Append(p.Pointer, token)}
}

// landed notes the root a resolved hop gives a walk, and, where the model
// holds no schema at its target, a landing the table builds one for.
func (w *finder) landed(hop Hop) {
	w.pending = append(w.pending, walkRoot{at: hop.Target, state: sSchema})
	if hop.Role != Schema {
		w.landings[hop.Target] = true
	}
}

// landedObject notes the root a reference object's hop of kind gives a walk,
// its target at, and, where the grammar reads no object of kind there (raw),
// an object landing the load phase builds one for.
func (w *finder) landedObject(at DocumentPointer, kind RefKind, raw bool) {
	w.pending = append(w.pending, walkRoot{at: at, state: kind.state()})
	if raw {
		w.objLandings[objectKey{at: at, kind: kind}] = true
	}
}

// walkPending walks each root noted since the last round, in order, skipping
// a source position its own grammar already reads at that state.
func (w *finder) walkPending() bool {
	roots := w.pending
	w.pending = nil
	sortByPositionKeys(w.docs, roots,
		func(keys positionSortKeyWriter, key []byte, root walkRoot) []byte {
			return append(keys.append(key, root.at), byte(root.state))
		},
		func(a, b walkRoot) int {
			return cmp.Or(w.docs.compare(a.at, b.at), cmp.Compare(a.state, b.state))
		},
	)
	anyWalked := false
	for _, root := range slices.Compact(roots) {
		if w.work.cancelled() {
			break
		}
		if root.at.Doc == Source && w.docs.at(Source).stateAt(root.at.Pointer) == root.state {
			continue
		}
		w.walk(root, true)
		anyWalked = true
	}
	return anyWalked
}

// discriminatorMappingKey is a mapping value and the discriminator writing it.
type discriminatorMappingKey struct {
	at    DocumentPointer
	value string
}

// mapping is where the mapping value key names, read as a $ref written at the
// discriminator: a hop, and the chain on from where it lands. It reports
// isWaiting where either waits for a document the pass has yet to read
// (deferredWaits).
func (b *binder) mapping(key discriminatorMappingKey) (Mapping, bool) {
	// A discriminator is a position its document holds, so the path reaches it.
	path, _ := b.res.docs.path(key.at)
	mapping := Mapping{At: key.at, Hop: b.res.resolve(key.at, path, key.value, false)}
	if b.res.work.over() {
		mapping.Hop = Hop{Ref: key.value, Status: OverBudget}
	}
	if mapping.Hop.Status != Resolved {
		mapping.Chain = Chain{Status: mapping.Hop.Status}
		if mapping.Hop.Reason == PendingExternalDocumentRead {
			b.res.wait.heldMappings = append(b.res.wait.heldMappings, key)
			return mapping, true
		}
		return mapping, false
	}
	b.res.find.landed(mapping.Hop)
	if !b.holdsRef(mapping.Hop.Target) {
		mapping.Chain = Chain{Status: Resolved, End: mapping.Hop.Target, Hops: 1}
		return mapping, false
	}
	chain, isWaiting := b.chain(mapping.Hop.Target)
	if chain.Status == Resolved {
		chain.Hops++
	}
	mapping.Chain = chain
	return mapping, isWaiting
}

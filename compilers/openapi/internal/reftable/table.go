// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// MaxSteps bounds the work the load phase lets one table cost: each node
// read, token walked, hop followed, pure-reference graph vertex closed, and
// document opened, read for what it declares or counted at a drain is a step.
// The source and every document it names are each held to the compiler's node
// budget before they get here; Cloudflare's 29.5 MiB description spends
// 1,017,786 steps (65.9x headroom), so only a document built to multiply that
// work hits this limit.
const MaxSteps = 1 << 26

// Config is what a table needs from the compile reading it.
type Config struct {
	// Self is the source's name, as Locate names documents.
	Self string
	// Locate returns the name of the document uri, a reference's document
	// part, names when written in the document named base, and false when it
	// names none. Nil names each document by its uri.
	Locate func(uri, base string) (string, bool)
	// Map returns where the document a located name names is read: a location
	// the caller put its URL at, else name itself. It is asked where a document
	// is opened and never where an identifier is resolved, so an $id or a
	// $self keeps the URI it writes, and a reference relative to one is read
	// against that URI. Nil maps nothing.
	Map func(name string) string
	// Open returns the tree of the document named name, as a reference
	// written in the document named from reads it, under the compile's
	// budgets, or an *UnparsableError for one that was read and does not
	// parse, ErrEmptyDocument for one that holds nothing, or a *BarredError
	// for one refused to from alone. It is asked again of a document read
	// before, for each asker read over http(s), which it may refuse. Nil
	// reads no other document.
	Open func(name, from string) (*yaml.Node, error)
	// Refuse returns why a reference whose document part is uri, as written,
	// is refused unread by that spelling alone, however another reference
	// names the same document, or nil. Nil refuses none.
	Refuse func(uri string) error
	// Limit bounds the work, in steps (see MaxSteps). Unset, it is unbounded,
	// as the zero budget.Limit is.
	Limit budget.Limit
	// Dialect returns how a schema of document name read in dialect, the URI
	// a `$schema` or a jsonSchemaDialect names, or "" for none, names its
	// resource and holds its subschemas (DialectRule). Nil, or the zero rule,
	// reads it as JSON Schema 2020-12 does.
	Dialect func(name, dialect string) DialectRule
	// Components is the keys of the source's schema components. A
	// discriminator mapping value spelling one names that component, in
	// whichever document it is written, so the table reads every other value,
	// and none of these, as a reference (ReferenceTargetTable.Mapping).
	Components []string
	// SecuritySchemes is the keys of the source's securitySchemes components.
	// A Security Requirement key spelling one names that component, in
	// whichever document it is written; where KeysByURI holds for the document
	// writing it, the table reads any other as a reference to a Security
	// Scheme Object, written where the key is (ReferenceTargetTable.Reference).
	SecuritySchemes []string
	// KeysByURI reports whether the document named name reads a requirement
	// key as a URI, as OpenAPI 3.2 does. Nil reads none so.
	KeysByURI func(name string) bool
	// pushed, where set, is told each position a walk pushes a frame for, and
	// whether a mapping holds it, whose key is a node at that pointer too. Only
	// this package's tests set it, to total the pointers a table's walks may
	// spell, as a walk spells a frame's once it reads the frame (Config.Spelling).
	pushed func(at DocumentPointer, member bool)
}

// DialectRule is what the table reads otherwise in a dialect than in 2020-12.
// Keyword is the identifier's keyword, `$id` where empty, or draft 4's `id`.
// With Fragments one naming a fragment alone declares that name: any no JSON
// pointer spells, as in draft 4, or with PlainFragments a plain name, as in
// drafts 6 and 7. With Definitions `definitions` holds schemas, with
// Dependencies a schema in `dependencies` is one, as before 2019-09, with
// PlainNames `$anchor` takes that grammar, as in 2019-09, and with Tuples an
// `items` list is a tuple, as before 2020-12. With NamesNone the value names
// no dialect, so its `$schema` chooses none.
type DialectRule struct {
	Keyword        string
	Fragments      bool
	PlainFragments bool
	Definitions    bool
	Dependencies   bool
	PlainNames     bool
	Tuples         bool
	// Recursive has a `$recursiveAnchor` of true mark its resource for a
	// `$recursiveRef`, as in 2019-09.
	Recursive bool
	// IgnoresRefFields has a schema writing a `$ref` write no identifier, as
	// the drafts before 2019-09 ignore every keyword beside one.
	IgnoresRefFields bool
	NamesNone        bool
	// Schema is the rows a schema read in the dialect is read with, which read
	// a key beside a link's allOf as every reader of a schema's keys reads it
	// (specrules.SchemaRules.ReadsValue). The zero rows define no keyword.
	Schema specrules.SchemaRules
}

// ErrEmptyDocument is the failure of Config.Open, or of the tree it returns,
// for a document that was read and holds nothing (see IsEmpty).
var ErrEmptyDocument = errors.New("the document is empty")

// IsEmpty reports whether tree, a document as parsed, holds nothing: no node,
// though it may hold white space and comments. A document holding null is not
// empty.
func IsEmpty(tree *yaml.Node) bool {
	docRoot := nodeview.DocumentRoot(tree)
	return docRoot == nil || docRoot.Kind == 0
}

// UnparsableError is the failure of Config.Open for a document that was read
// and does not parse: Err is the parser's reason, which says where.
type UnparsableError struct {
	Err error
}

// Error says the document does not parse, and the parser's reason.
func (e *UnparsableError) Error() string { return "it does not parse: " + e.Err.Error() }

// Unwrap returns the parser's reason.
func (e *UnparsableError) Unwrap() error { return e.Err }

// workBudget is the steps a table has spent, against its limit, and the
// context the binding runs under. Every loop of a binding asks it before it
// does more, so the context is asked there with the budget, and a cancel stops
// the binding at its next step, as running out does.
type workBudget struct {
	ctx   context.Context
	steps budget.Budget
	// contextDone is set once ctx is done, which it stays from then on.
	contextDone bool
}

// spend charges amount steps and reports whether the binding may go on.
func (w *workBudget) spend(amount int) bool {
	w.steps.Spend(amount)
	return !w.over()
}

// over reports whether the binding must stop: its budget has run out, or its
// context is done.
func (w *workBudget) over() bool { return w.steps.Exhausted() || w.cancelled() }

// cancelled reports whether the binding's context is done. A loop over what is
// left to read asks it, and leaves: past an exhausted budget each item is
// still recorded, cut, but a cancelled binding is read by no one. A binding
// its context stopped reports nothing, the budget included. Once the context
// is done, it is not asked again.
func (w *workBudget) cancelled() bool {
	w.contextDone = w.contextDone || w.ctx.Err() != nil
	return w.contextDone
}

// binder is the state of one pass of a table's building: every reference read
// once against the URIs its identifiers hold (identifiers.commit). committed
// reports that a drain of the pass has committed what it reached, and stale
// that the declarations of a URI it asked for changed, so the pass is read
// again (reread).
type binder struct {
	res       *resolver
	chains    map[DocumentPointer]Chain
	loops     []Loop
	committed bool
	stale     bool
	// grew says the pass's last drain reached a document no drain before it
	// had.
	grew bool
}

// Bind reads every reference the source tree src holds, a schema's or a
// Reference Object's, and every position one reaches, into a table, within the
// budget. Once ctx is done it returns an empty table.
//
// It reads in passes, as whether a URI is an identifier turns on which
// documents are read, and which are read on what the URIs name. A pass reruns
// only when what it reached changes a URI it asked for, and only the last
// remains, so no declaration order reaches an answer (reread); each reads what
// none before it did (identifiers.commit).
func Bind(ctx context.Context, src *yaml.Node, cfg Config) *ReferenceTargetTable {
	work := &workBudget{ctx: ctx, steps: budget.New(cfg.Limit)}
	docs := newDocs(src, cfg, work)
	ids := newIdentifiers(resources{docs}.document(Source))
	asked := newReads()
	for passes := 1; ; passes++ {
		pass := newBinder(docs, work, ids, asked)
		referenceTargetTable := run(pass)
		if work.cancelled() {
			return &ReferenceTargetTable{}
		}
		if !reread(pass) {
			referenceTargetTable.passes = passes
			return pass.table(referenceTargetTable)
		}
	}
}

// newBinder returns a pass over docs, knowing what ids holds and who asked
// for what (asked), and nothing else.
func newBinder(docs *documentSet, work *workBudget, ids *identifiers, asked *reads) *binder {
	docs.resetPass()
	clear(asked.held)
	dyn := newDynamicRefs()
	res := &resolver{
		docs:      docs,
		work:      work,
		defs:      definitions{docs: docs, work: work},
		resources: resources{docs},
		find:      newFinder(docs, work, ids),
		ids:       ids,
		reads:     asked,
		wait:      newWaits(),
		hops:      map[DocumentPointer]Hop{},
		dyn:       dyn,
	}
	created := &binder{res: res, chains: map[DocumentPointer]Chain{}}
	dyn.res = res
	res.objs = &objects{res: res, loops: &created.loops, hops: map[DocumentPointer]objectHop{}, chains: map[objectKey]Chain{}}
	return created
}

// run answers every reference the pass reaches, going on past what it held
// for as long as that changes no answer it gave (goOn). A site still waiting
// when the pass ends, as the budget or a change stopped it, has no entry: the
// table says why (ReferenceTargetTable.Unread), or the pass is read again.
func run(pass *binder) *ReferenceTargetTable {
	pass.res.find.walk(rootOf(Source, sDocument), false)
	pass.res.ids.begin()
	referenceTargetTable := &ReferenceTargetTable{referenceSites: map[DocumentPointer]ReferenceSite{}, mappings: map[discriminatorMappingKey]Mapping{}, references: map[objectKey]Reference{}}
	for {
		for more := true; more && !pass.res.work.over(); more = pass.res.find.walkPending() {
			pass.settle(referenceTargetTable)
		}
		if pass.res.work.over() {
			pass.placeLoops()
			return referenceTargetTable
		}
		if !goOn(pass) {
			break
		}
	}
	if !pass.stale && !pass.res.work.over() {
		scanner := pureReferenceScanner{
			docs:           pass.res.docs,
			ids:            pass.res.ids,
			work:           pass.res.work,
			referenceSites: referenceTargetTable.referenceSites,
		}
		scanner.closeLoops(pass.chains, &pass.loops)
	}
	pass.placeLoops()
	return referenceTargetTable
}

// goOn reports whether the pass, its walks done, goes on. It does while
// what the documents it reached declare changes no URI whose answer it kept
// (settled): to read the documents it held (readHeld), to ask again the hops
// that wait for a declaration of a document read and not yet reached, or,
// once nothing is held or waits so, to settle what waited. A change ends it,
// to be read again. Each round is a step of the work, so one that changes
// nothing ends on the budget rather than going on unbounded.
func goOn(pass *binder) bool {
	pass.res.work.steps.Spend(1)
	if !settled(pass) {
		pass.stale = true
		return false
	}
	switch {
	case len(pass.res.reads.held) > 0:
		readHeld(pass)
	case len(pass.res.wait.held) > 0 || len(pass.res.wait.heldObjects) > 0 || len(pass.res.wait.heldMappings) > 0:
		// What waits, waits for a declaration of a document read and not yet
		// reached: while a drain reaches one, ask again. Once one reaches none,
		// the documents declaring what waits are reached, as a read reaches the
		// document it reads; once that reaches none either, what still waits is
		// read as a location.
		pass.res.wait.unwaited = pass.res.wait.unwaited || !pass.grew && !reachDeclaring(pass)
	default:
		return pass.res.wait.release(pass.res.find)
	}
	pass.res.wait.requeue(pass.res.find, pass.res.hops, pass.res.objs.hops)
	return true
}

// settled reports whether what the documents the pass reached declare leaves
// the declarations of every URI it asked for as it read them. Its first drain
// commits what it reached whole, as a document an earlier pass reached may no
// longer be. A pass only adds to what it reaches, so a later drain grows by
// what it reached since (identifiers.grow), and commits only to judge a change.
// Each document a drain counts is a step.
func settled(pass *binder) bool {
	pass.res.find.identifyAll()
	fresh := pass.res.docs.takeFresh()
	pass.grew = len(fresh) > 0
	pass.res.work.spend(len(fresh))
	if pass.committed && !pass.res.ids.grow(fresh) {
		return true
	}
	pass.committed = true
	pass.res.work.spend(len(pass.res.docs.reached))
	return !pass.res.ids.commit(pass.res.docs.reached)
}

// reread reports whether the pass, ended, must be run again: what the
// documents it reached declare changed a URI it asked for, so an answer it gave
// is not theirs (goOn). A document only an earlier pass reached declares
// nothing. The pass the budget runs out in, wherever in it, is the last, and
// its answers remain, so no pass begins with nothing to spend. Only a location
// whose own content leads to a declaration of its URI reads a pass again: a
// reference a declaration may answer waits for it (goOn).
func reread(pass *binder) bool {
	return pass.stale && !pass.res.work.over()
}

// readHeld reads the documents the pass held back, as no document it read
// answers for their names (OAS 3.1 §4.3.1), in a drain's two tiers
// (reads.drain): a URL a document open declares to its asker is not read
// while what waits for that declaration may wait.
func readHeld(pass *binder) {
	pass.res.reads.drain(pass.res.docs, pass.res.find.identifyAll, func(uri string, from DocID) bool {
		return !pass.res.wait.unwaited && declaredFor(pass.res.docs, pass.res.ids.declared[uri], pass.res.reads, uri, from)
	})
}

// reachDeclaring reaches each document whose declaration a hop waits for, and
// reports whether one was not reached before.
func reachDeclaring(pass *binder) bool {
	reached := false
	for _, id := range pass.res.wait.declaring {
		reached = reached || !pass.res.docs.reached[id]
		pass.res.docs.reach(id)
	}
	return reached
}

// declaredFor reports whether a document open in declarations declares uri to
// the document asker (admitted, reads.admits).
func declaredFor(docs *documentSet, declarations []DocumentPointer, asked *reads, uri string, asker DocID) bool {
	for _, documentPointer := range declarations {
		if admitted(docs, documentPointer.Doc, asker, uri) && asked.admits(docs, documentPointer.Doc, asker) {
			return true
		}
	}
	return false
}

// rootOf is the walkRoot at the root of document id, read at startState.
func rootOf(id DocID, startState grammarState) walkRoot {
	return walkRoot{at: DocumentPointer{Doc: id}, state: startState}
}

// settle answers every site, mapping value and reference object noted since it
// last ran, in order, so that where the budget runs out does not depend on what
// was noted first. Each is sorted once, in the round that noted it, and costs a
// step, so a round that answered one again would show in the work.
func (b *binder) settle(referenceTargetTable *ReferenceTargetTable) {
	b.res.dyn.staticSites()
	sites, keys, pendingObjects := b.res.find.fresh, b.res.find.freshMappings, b.res.find.freshObjects
	b.res.find.fresh, b.res.find.freshMappings, b.res.find.freshObjects = nil, nil, nil
	b.res.work.spend(len(sites) + len(keys) + len(pendingObjects))
	if b.res.work.cancelled() {
		return
	}
	sortByPositionKeys(b.res.docs, sites, positionSortKeyWriter.append, b.res.docs.compare)
	for _, site := range sites {
		if b.res.work.cancelled() {
			return
		}
		if b.res.dyn.resettle(site) {
			continue
		}
		if chain, isWaiting := b.chain(site); isWaiting {
			b.res.wait.sites[site] = true
		} else {
			referenceTargetTable.referenceSites[site] = ReferenceSite{Site: site, Hop: b.res.hops[site], Chain: chain, Keyword: b.res.dyn.keywordAt(site)}
		}
	}
	slices.SortFunc(keys, mappingOrder(b.res.docs))
	for _, key := range keys {
		if b.res.work.cancelled() {
			return
		}
		if mapping, isWaiting := b.mapping(key); isWaiting {
			b.res.wait.mappings[key] = true
		} else {
			referenceTargetTable.mappings[key] = mapping
		}
	}
	b.res.objs.settleAll(referenceTargetTable, pendingObjects)
	b.res.dyn.landDynamic()
}

// mappingOrder orders mapping values by their discriminator's position in
// docs, then by value.
func mappingOrder(docs *documentSet) func(first, second discriminatorMappingKey) int {
	return func(first, second discriminatorMappingKey) int {
		if order := docs.compare(first.at, second.at); order != 0 {
			return order
		}
		return cmp.Compare(first.value, second.value)
	}
}

// table finishes referenceTargetTable: an entry for each position a chain
// passed that no walk found, which only a budget cutting the walks leaves, the
// loops, the landings, and the answers of the budget and of the merge bound.
func (b *binder) table(referenceTargetTable *ReferenceTargetTable) *ReferenceTargetTable {
	for documentPointer, chain := range b.chains {
		if _, found := referenceTargetTable.referenceSites[documentPointer]; !found {
			referenceTargetTable.referenceSites[documentPointer] = ReferenceSite{Site: documentPointer, Hop: b.res.hops[documentPointer], Chain: chain, Keyword: b.res.dyn.keywordAt(documentPointer)}
		}
	}
	for entry, chain := range b.res.objs.chains {
		if _, found := referenceTargetTable.references[entry]; !found {
			_, isReqKey := b.res.docs.keyRefs[entry.at]
			referenceTargetTable.references[entry] = Reference{Site: entry.at, Kind: entry.kind, Hop: ofKind(b.res.objs.hops[entry.at], entry.kind), Chain: chain,
				IsSecurityRequirementKey: isReqKey}
		}
	}
	keys := positionSortKeyWriterOf(b.res.docs)
	referenceTargetTable.referenceSiteList = slices.Collect(maps.Values(referenceTargetTable.referenceSites))
	sortByKeys(referenceTargetTable.referenceSiteList, func(key []byte, referenceSite ReferenceSite) []byte { return keys.append(key, referenceSite.Site) })
	referenceTargetTable.roots, referenceTargetTable.bases, referenceTargetTable.ids = b.res.find.roots, newBases(b.res.resources, b.res.ids), b.res.ids
	shared := sharedNames(b.res.ids.dynamic)
	var graph reachGraph
	if len(b.res.ids.recursive) > 0 || len(shared) > 0 {
		graph = reachOf(reachInputs{
			work:           b.res.work,
			docs:           b.res.docs,
			bases:          referenceTargetTable.bases,
			mappings:       referenceTargetTable.mappings,
			reachedDocs:    b.res.docs.reached,
			resources:      b.res.ids.resources,
			referenceSites: referenceTargetTable.referenceSiteList,
		})
	}
	referenceTargetTable.recursive = recursiveAnchorsOf(b.res.ids.recursive, referenceTargetTable.bases, graph)
	reached := dynamicReachOf(b.res.ids.dynamic, referenceTargetTable.bases, graph, shared)
	referenceTargetTable.loops, referenceTargetTable.steps, referenceTargetTable.limit, referenceTargetTable.exhausted = b.loops, b.res.work.steps.Spent(), b.res.work.steps.Limit(), b.res.work.steps.Exhausted()
	referenceTargetTable.dynamic = dynamicAnchorsOf(b.res.ids.dynamic, b.res.ids.truncated, referenceTargetTable.exhausted, reached)
	dialects := dialectsByDocument(withLandingRoots(b.res.docs, b.res.find.landings, b.res.ids.dialects))
	discriminators := discriminatorsByDocument(b.res.find.discriminators)
	for id, doc := range b.res.docs.list {
		docReached := b.res.docs.reached[DocID(id)]
		referenceTargetTable.docs = append(referenceTargetTable.docs, ReferencedDocument{Name: doc.name, Self: doc.self, Root: doc.root, Unreached: !docReached,
			Dialects: dialects[DocID(id)], Discriminators: discriminators[DocID(id)]})
		referenceTargetTable.truncated = referenceTargetTable.truncated || docReached && doc.view.Exhausted()
	}
	attributed := b.attribute(referenceTargetTable)
	for at := range b.res.find.landings {
		site, isReached := attributed[at]
		referenceTargetTable.landings = append(referenceTargetTable.landings, Landing{At: at, Name: referenceTargetTable.docs[at.Doc].Name, Site: site, Reached: isReached})
	}
	for at, holder := range b.res.find.tupled {
		if !b.res.find.landings[at] {
			referenceTargetTable.landings = append(referenceTargetTable.landings, Landing{At: at, Name: referenceTargetTable.docs[at.Doc].Name, Site: holder, Reached: true})
		}
	}
	keys = positionSortKeyWriterOf(b.res.docs)
	sortByKeys(referenceTargetTable.landings, func(key []byte, landing Landing) []byte { return keys.append(key, landing.At) })
	referenceTargetTable.objLandings = b.res.objs.landings(referenceTargetTable)
	referenceTargetTable.refList = slices.Collect(maps.Values(referenceTargetTable.references))
	sortByKeys(referenceTargetTable.refList, keys.appendReference)
	if len(b.res.find.patterns) > 0 {
		referenceTargetTable.patterns = slices.Sorted(maps.Keys(b.res.find.patterns))
	}
	return referenceTargetTable
}

// attribute returns, for each position some $ref's, mapping value's or
// expanding $dynamicRef's chain reaches, the least such position, in whichever
// document. Starting from each in order, a chain is followed until it
// encounters a position a lesser start reached, whose chain on from there that
// start has marked, so each position is marked once.
func (b *binder) attribute(referenceTargetTable *ReferenceTargetTable) map[DocumentPointer]DocumentPointer {
	type start struct {
		from, first DocumentPointer
	}
	var starts []start
	add := func(from DocumentPointer, hop Hop) {
		if hop.Status == Resolved {
			starts = append(starts, start{from: from, first: hop.Target})
		}
	}
	for _, referenceSite := range referenceTargetTable.referenceSites {
		add(referenceSite.Site, referenceSite.Hop)
	}
	for _, mapping := range referenceTargetTable.mappings {
		add(mapping.At, mapping.Hop)
	}
	for _, exp := range b.res.find.expansions {
		add(exp.from, Hop{Status: Resolved, Target: exp.to})
	}
	keys := positionSortKeyWriterOf(b.res.docs)
	sortByKeys(starts, func(key []byte, item start) []byte {
		return keys.append(keys.append(key, item.from), item.first)
	})
	attributed := map[DocumentPointer]DocumentPointer{}
	for _, item := range starts {
		for documentPointer := item.first; ; {
			if _, seen := attributed[documentPointer]; seen {
				break
			}
			attributed[documentPointer] = item.from
			hop, ok := b.res.hops[documentPointer]
			if !ok || hop.Status != Resolved {
				break
			}
			documentPointer = hop.Target
		}
	}
	return attributed
}

// ReferencedDocument is a document a table read: its name and its root node.
// Unreached reports that only a pass that did not remain asked for it, so that
// nothing the table holds is in it: a reference read it as a location before a
// later document declared that URI. Dialects is each schema resource root in it
// that names its dialect, in pointer order, and Discriminators each
// discriminator object a schema the walks read in it writes.
type ReferencedDocument struct {
	Name string
	// Self is the URI the document's $self names, resolved against Name, or
	// empty for none: a second name of the document, and its base.
	Self           string
	Root           *yaml.Node
	Dialects       []DialectRoot
	Discriminators Discriminators
	Unreached      bool
}

// ReferenceTargetTable is every reference a source holds, a schema's $ref or a
// Reference Object's, where each lands and where its chain ends, the loops
// among them, and what the reading cost. It is built once, and no answer it
// gives changes after: only its base lookups write, to remember the walks they
// make (baseCache), so one is not safe for concurrent use. Each list it gives
// is sorted once, as it is built, in the order documentSet.compare reads
// positions in.
type ReferenceTargetTable struct {
	referenceSites    map[DocumentPointer]ReferenceSite
	references        map[objectKey]Reference
	roots             map[DocumentPointer]grammarState
	mappings          map[discriminatorMappingKey]Mapping
	loops             []Loop
	landings          []Landing
	objLandings       []ObjectLanding
	referenceSiteList []ReferenceSite
	refList           []Reference
	docs              []ReferencedDocument
	patterns          []string
	steps             int
	passes            int
	limit             budget.Limit
	exhausted         bool
	truncated         bool
	// bases remembers each walk Base and Resource make, filled as they
	// ask. It changes no answer, each being what a walk from the root gives,
	// and nothing guards it, as only the lowering asks, on one goroutine.
	bases     *baseCache
	ids       *identifiers
	recursive map[DocID]documentRecursiveAnchors
	dynamic   map[documentDynamicKey]DynamicAnchor
}

// Patterns returns every distinct schema pattern and patternProperties key the
// table's walks reached, sorted lexicographically. A nil table returns nil.
func (t *ReferenceTargetTable) Patterns() []string {
	if t == nil {
		return nil
	}
	return slices.Clone(t.patterns)
}

// ReferenceSiteAt returns the reference site of the $ref written at site, and
// false for a position the table read no $ref at: one writing none, or one the
// budget left unread. A nil table read none.
func (t *ReferenceTargetTable) ReferenceSiteAt(site DocumentPointer) (ReferenceSite, bool) {
	if t == nil {
		return ReferenceSite{}, false
	}
	referenceSite, ok := t.referenceSites[site]
	return referenceSite, ok
}

// ReferenceSites returns every reference site, ordered by site.
func (t *ReferenceTargetTable) ReferenceSites() []ReferenceSite {
	return slices.Clone(t.referenceSiteList)
}

// Mapping returns where the mapping value written by the discriminator at at
// lands, and false for one the table did not read: a value naming a schema
// component of the source (Config.Components), or one it left unread (Unread).
func (t *ReferenceTargetTable) Mapping(at DocumentPointer, value string) (Mapping, bool) {
	mapping, ok := t.mappings[discriminatorMappingKey{at: at, value: value}]
	return mapping, ok
}

// Loops returns every loop of $refs.
func (t *ReferenceTargetTable) Loops() []Loop { return slices.Clone(t.loops) }

// Landings returns every landing, ordered by position.
func (t *ReferenceTargetTable) Landings() []Landing { return slices.Clone(t.landings) }

// Document returns the document id names.
func (t *ReferenceTargetTable) Document(id DocID) ReferencedDocument { return t.docs[id] }

// Documents reports how many documents the table read, the source included.
func (t *ReferenceTargetTable) Documents() int { return len(t.docs) }

// Reference returns the entry of the Reference Object written at site, read
// as kind, and false for a position the table read no such reference at: one
// writing no $ref, one no walk read as that kind, or one the budget left
// unread.
func (t *ReferenceTargetTable) Reference(site DocumentPointer, kind RefKind) (Reference, bool) {
	reference, ok := t.references[objectKey{at: site, kind: kind}]
	return reference, ok
}

// References returns every Reference Object's entry, ordered by site, then
// kind.
func (t *ReferenceTargetTable) References() []Reference { return slices.Clone(t.refList) }

// ObjectLandings returns every object landing, ordered by position, then
// kind.
func (t *ReferenceTargetTable) ObjectLandings() []ObjectLanding { return slices.Clone(t.objLandings) }

// DynamicAnchor is what the $dynamicAnchor declarations of one name in one
// document say: the first in pointer order, how many there are, whether a
// resource of another document declaring the name reaches that one, and
// whether that is all known: false where the budget or a merge past the bound
// may have hidden a declaration or a path, so a count of one proves nothing.
type DynamicAnchor struct {
	Site     DocumentPointer
	Count    int
	Reached  bool
	Complete bool
}

// DynamicAnchor returns what document id's declarations of the $dynamicAnchor
// name say, sorted once as the table was built. A nil table knows of none.
func (t *ReferenceTargetTable) DynamicAnchor(id DocID, name string) DynamicAnchor {
	if t == nil {
		return DynamicAnchor{Complete: true}
	}
	if anchor, ok := t.dynamic[documentDynamicKey{doc: id, name: name}]; ok {
		return anchor
	}
	return DynamicAnchor{Complete: !t.exhausted && !t.ids.truncated[id]}
}

// dynamicAnchorsOf returns what each name's declarations in dynamic say
// (ReferenceTargetTable.DynamicAnchor), each name's sorted once, and whether
// another document's declaring resource reaches the first, as reached read it.
func dynamicAnchorsOf(dynamic map[documentDynamicKey][]DocumentPointer, truncated map[DocID]bool, exhausted bool, reached dynamicReach) map[documentDynamicKey]DynamicAnchor {
	out := make(map[documentDynamicKey]DynamicAnchor, len(dynamic))
	for key, sites := range dynamic {
		out[key] = DynamicAnchor{Site: slices.MinFunc(sites, comparePositions), Count: len(sites),
			Reached: reached.by[key], Complete: !exhausted && !truncated[key.doc] && !reached.unknown[key]}
	}
	return out
}

// RecursiveAnchor reports what the schemas declaring `$recursiveAnchor` true,
// where their dialect defines the keyword (DialectRule.Recursive), say of a
// $recursiveRef reaching resourceRoot, a resource's root: whether resourceRoot
// declares it, whether a schema resource other than resourceRoot's holding a
// declaration, in any document, reaches it (reachGraph), so is in its dynamic
// scope, and whether both are known, as DynamicAnchor says, each declaration's
// resource and the resources on the way included. A nil table knows of none.
func (t *ReferenceTargetTable) RecursiveAnchor(resourceRoot DocumentPointer) (declared, reached, known bool) {
	if t == nil {
		return false, false, true
	}
	anchors := t.recursive[resourceRoot.Doc]
	return anchors.sites[resourceRoot], anchors.reached[resourceRoot], !t.exhausted && !t.ids.truncated[resourceRoot.Doc] && !anchors.unplaced
}

// documentRecursiveAnchors is what the `$recursiveAnchor: true` declarations
// of one document say (ReferenceTargetTable.RecursiveAnchor): where they are,
// which of the resources holding them another such resource reaches, and
// whether one lies where a merge past the bound may hide the resource it is
// in, or a resource on the way.
type documentRecursiveAnchors struct {
	sites    map[DocumentPointer]bool
	reached  map[DocumentPointer]bool
	unplaced bool
}

// recursiveAnchorsOf returns what the declarations in recursive say, by
// document, the resource of each read from cache once, and which resource
// another declaring one reaches read over graph in one walk, so a
// $recursiveRef asks a lookup rather than a read of every declaration.
func recursiveAnchorsOf(recursive map[DocID][]DocumentPointer, cache *baseCache, graph reachGraph) map[DocID]documentRecursiveAnchors {
	out := make(map[DocID]documentRecursiveAnchors, len(recursive))
	var origins []DocumentPointer
	for id, sites := range recursive {
		anchors := documentRecursiveAnchors{sites: make(map[DocumentPointer]bool, len(sites)), reached: map[DocumentPointer]bool{},
			unplaced: !graph.known}
		for _, site := range sites {
			anchors.sites[site] = true
			if !graph.known {
				continue // no answer is known, so none is read
			}
			res, known := cache.holding(site)
			anchors.reached[res.root] = false
			anchors.unplaced = anchors.unplaced || !known
			origins = append(origins, res.root)
		}
		out[id] = anchors
	}
	walk := newReachWalk(graph)
	walk.from(origins)
	for _, anchors := range out {
		for resRoot := range anchors.reached {
			anchors.reached[resRoot] = walk.reachedByAnother(resRoot)
		}
	}
	return out
}

// Resource returns the root of the schema resource the schema at
// documentPointer lies in, its own identifier counted: the schema whose
// identifier starts it, or its document's root where none on the way does. It
// is false where a schema on the way may hide one past the merge bound. A nil
// table reads every position as its document's.
func (t *ReferenceTargetTable) Resource(documentPointer DocumentPointer) (resourceRoot DocumentPointer, known bool) {
	if t == nil {
		return DocumentPointer{Doc: documentPointer.Doc}, true
	}
	res, isKnown := t.bases.holding(documentPointer)
	return res.root, isKnown
}

// Base returns the URI a reference written in the schema at documentPointer
// resolves against, its own identifier counted: its document's, or the
// resource's an identifier at or above it names. Two schemas with one base read
// every reference they write alike. It is false where a schema on the way may
// hide one past the merge bound, and a nil table knows none.
func (t *ReferenceTargetTable) Base(documentPointer DocumentPointer) (string, bool) {
	if t == nil {
		return "", false
	}
	res, known := t.bases.holding(documentPointer)
	return res.uri, known
}

// Limit reports the work the table was allowed (Config.Limit).
func (t *ReferenceTargetTable) Limit() budget.Limit { return t.limit }

// Exhausted reports whether the budget ran out, so that a site may be missing
// or answered OverBudget.
func (t *ReferenceTargetTable) Exhausted() bool { return t.exhausted }

// Truncated reports whether a mapping of a document the table reached merges
// through `<<` deeper than the view expands (nodeview.MergeDepthLimit), so that
// a site past the bound may be missing, and a position past it read as holding
// nothing.
func (t *ReferenceTargetTable) Truncated() bool { return t.truncated }

// Unread returns why a schema $ref the table holds no entry for went unread:
// the budget ran out, or a merge past the bound hid it. It is empty when
// neither happened, and every $ref was read, or for a nil table, which read
// none.
func (t *ReferenceTargetTable) Unread() string {
	switch {
	case t == nil:
		return ""
	case t.exhausted:
		return Hop{Status: OverBudget}.Why()
	case t.truncated:
		return fmt.Sprintf("it is past a `<<` merge chain deeper than the %d levels the compiler expands",
			nodeview.MergeDepthLimit)
	default:
		return ""
	}
}

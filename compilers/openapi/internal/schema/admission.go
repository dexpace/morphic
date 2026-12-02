// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// admission is what one statement admits, read once a run, and what the read
// met on the way.
type admission struct {
	// admitted is what an election compares.
	admitted admitted
	// admits is the kinds of instance the statement's keywords leave, null
	// aside; words those the keywords beside its $ref leave; and kinds those it
	// lowers to, which a bound is placed by (settleKinds).
	admits, words, kinds kindSet
	// firm is the kinds what the statement declares leaves, its `type` and
	// value sets conjoined with each conjunct's; claims the kinds the
	// kind-inference policy reads off its own shape keywords (claimedKinds),
	// united with the kinds of each conjunct whose kinds are claims.
	firm, claims kindSet
	// partial is the kinds some instance of which a keyword the read took in
	// refuses while admitting others (narrowedWithin), so admits holds every
	// instance of a kind only where partial does not hold it.
	partial kindSet
	// loose marks a statement meeting a keyword the read does not follow that
	// could refuse a kind (logicKinds), a $dynamicRef the bindings read as no
	// $ref among them, so admits may claim more than the schema admits;
	// inferred one whose kinds are its claims, nothing it declares naming a
	// kind.
	loose, inferred bool
	// expands marks a statement whose dynamic reference, or one its allOf's
	// entry standing in place writes, the read expanded to what it names, read
	// alone (dynamicExpansionOf).
	expands bool
	// reads and members are the schemas and value-set members the read takes
	// in, each counted per path and held to one past a reader's cap.
	reads, members int
}

// conjoin adds what r's conjunct child admits, declares and claims, and what
// its read took in, to r. A kind child admits only in part is admitted so by
// both.
func (r *admission) conjoin(child *admission) {
	r.admits &= child.admits
	r.partial |= child.partial
	r.conjoinKinds(child)
	if r.addChildReadCostAndCheckCaps(child) {
		r.admitted = r.admitted.and(child.admitted)
	}
}

// conjoinKinds adds what child declares to what r declares, and its kinds to
// r's claims where they are claims: JSON Schema applies a shape keyword to the
// instances of its kind and passes every other, so a claim narrows nothing a
// conjunct beside it declares (docs/compilers/openapi.md#shape-applicator).
func (r *admission) conjoinKinds(child *admission) {
	r.firm &= child.firm
	if child.inferred {
		r.claims |= child.kinds
	}
}

// settleKinds derives the kinds r lowers to once its conjuncts are read: what
// it declares where that names a kind, else what it claims where that names
// one, inferred, else every kind.
func (r *admission) settleKinds() {
	switch {
	case r.firm != anyInstance:
		r.kinds, r.inferred = r.firm, false
	case r.claims != 0 && r.claims != anyInstance:
		r.kinds, r.inferred = r.claims, true
	default:
		r.kinds, r.inferred = anyInstance, false
	}
}

// addChildReadCostAndCheckCaps adds what child's read took in and met to r's,
// and reports whether r is still within both caps. One past either stops
// (past).
func (r *admission) addChildReadCostAndCheckCaps(child *admission) bool {
	r.loose = r.loose || child.loose
	r.reads = min(r.reads+child.reads, maxAdmissionReads+1)
	r.members = min(r.members+child.members, maxAdmissionMembers+1)
	if r.within() {
		return true
	}
	r.past(child)
	return false
}

// within reports whether r's read takes in no more schemas than
// maxAdmissionReads and no more value-set members than maxAdmissionMembers.
func (r *admission) within() bool {
	return r.reads <= maxAdmissionReads && r.members <= maxAdmissionMembers
}

// past is r once its read takes in more than a cap: what an election compares
// admits every kind and holds no value set or format, so what it merges stops
// growing with the paths to it, as the formats a read conjoins are one per
// schema taken in, and the election reads it as cut short (admissionReader.of). The
// kinds r admits, declares and lowers to are still read over every edge, each
// statement once, so they stay whole. The element schema
// is kept, child's where r holds none, which missingArrayItems reads
// past a cut.
func (r *admission) past(child *admission) {
	items := r.admitted.items
	if items == nil {
		items = child.admitted.items
	}
	r.admitted = admitted{kinds: kindAny, items: items}
}

// cycleSeed is where the reading of a statement on a cycle of conjunct edges
// starts: every kind, which a loop admits there, so the reading is the
// greatest fixpoint (settleCycle).
func cycleSeed() *admission {
	return &admission{admitted: admitted{kinds: kindAny}, admits: anyInstance, words: anyInstance, kinds: anyInstance,
		firm: anyInstance, reads: 1}
}

// kindBits is the number of JSON instance kinds a kindSet tells apart.
const kindBits = 7

// settleCycle reads members, a cycle of conjunct edges, to the greatest
// fixpoint: each starts at every kind (cycleSeed) and is read over its edges
// (readOne) until no member's kinds narrow, a loop admitting every kind there
// (docs/compilers/openapi.md#allof-refinement). Each pass but the last
// narrows a member's declared or admitted kinds or widens its claims, so it
// ends within the passes kindBits allows each. A member's values are not
// compared: what it admits is its kinds alone.
func (w *admissionWalk) settleCycle(members []*statement.Statement) {
	edges := make([][]*statement.Statement, len(members))
	conditions := make([]conditionKinds, len(members))
	for i, member := range members {
		var condition *statement.Statement
		edges[i], condition = splitCondition(member, readEdgesOf(w.c, member))
		conditions[i] = w.conditionRead(condition)
	}
	for _, member := range members {
		w.store.read[member] = cycleSeed()
	}
	for range 3*kindBits*len(members) + 1 {
		changed := false
		for i, member := range members {
			next, previous := w.readOne(member, edges[i], conditions[i]), w.store.read[member]
			changed = changed || next.firm != previous.firm || next.admits != previous.admits || next.claims != previous.claims
			w.store.read[member] = next
		}
		if !changed {
			break
		}
	}
	for _, member := range members {
		settled := w.store.read[member]
		root := settled.admitted.root
		settled.admitted = admitted{kinds: settled.admitted.kinds, items: settled.admitted.items, marks: root, root: root}
		settled.reads, settled.members = 1, 0
	}
}

// admissionsIn keys a run's admissions. A statement the bindings do not place
// is read in the dialect of the context asking (definesNullableFor), so each
// dialect keeps its own.
type admissionsIn struct {
	nullable bool
}

// admissions is the run's store of what each statement admits; how many
// statements and conjunct edges its walks have visited, which the tests hold to
// one each; and how many formats and value-set members the admissions it
// settled hold, which they hold to grow with the document and not with its
// paths.
type admissions struct {
	read map[*statement.Statement]*admission
	// unexpanded is what an allOf entry writing a dynamic reference admits
	// read beside another conjunct, which no position expands (unexpanded).
	unexpanded            map[*statement.Statement]*admission
	visits, edges, merged int
}

// admissionOf returns what st admits, read once a run. The first ask walks
// every statement st reaches by its conjunct edges that no read has settled,
// and settles each.
func admissionOf(loweringContext lowering.Ctx, st *statement.Statement) *admission {
	store := admissionStore(loweringContext)
	if admission, ok := store.read[st]; ok {
		return admission
	}
	admissionWalkValue := admissionWalk{c: loweringContext, store: store, index: map[*statement.Statement]int{}}
	admissionWalkValue.run(st)
	return store.read[st]
}

// admissionStore returns the run's admissions in the dialect loweringContext
// reads an unplaced schema in.
func admissionStore(loweringContext lowering.Ctx) *admissions {
	return lowering.ReadOncePerRun(loweringContext, admissionsIn{loweringContext.SchemaRules().Defines("nullable")}, func() *admissions {
		return &admissions{read: map[*statement.Statement]*admission{}, unexpanded: map[*statement.Statement]*admission{}}
	})
}

// conjunctsOf returns the statements st conjoins with, each conjunct edge in
// the order the read conjoins them, a statement as often as st names it: the
// reference written beside its keywords (statement.Schema.BesideRef) and its
// allOf entries, its oneOf and then anyOf branches, and the statement its
// $ref's first hop lands on, or, for a $dynamicRef the bindings read as no
// $ref, the one it expands to (dynamicExpansionOf). A `properties` or an
// `items` consumes the instance, so it is no edge.
func conjunctsOf(loweringContext lowering.Ctx, st *statement.Statement) []*statement.Statement {
	if st.Truth != statement.Stated {
		return nil
	}
	choice := st.ChoiceKeywords()
	subs := slices.Concat(st.AllOf, choice.OneOf, choice.AnyOf)
	out := make([]*statement.Statement, 0, len(subs)+2)
	if st.BesideRef != nil {
		out = append(out, loweringContext.Statements().Read(st.BesideRef))
	}
	for _, b := range subs {
		out = append(out, loweringContext.Statements().Subschema(b))
	}
	if next, _ := declaredOf(loweringContext, st); next != nil {
		out = append(out, next)
	} else if at, ok := dynamicExpansionOf(loweringContext, st); ok {
		out = append(out, loweringContext.Statements().At(at))
	}
	return out
}

// readEdgesOf returns the statements the read of st waits on: its conjuncts
// (conjunctsOf) and then the `if` it writes, which applies to the same
// instance and decides which of its branches applies to each kind.
func readEdgesOf(loweringContext lowering.Ctx, st *statement.Statement) []*statement.Statement {
	edges := conjunctsOf(loweringContext, st)
	if writesCondition(st) {
		edges = append(edges, loweringContext.Statements().Subschema(st.Logic.If))
	}
	return edges
}

// splitCondition returns edges, st's read edges (readEdgesOf), as its
// conjuncts and the statement of the `if` it writes, nil where it writes none.
func splitCondition(st *statement.Statement, edges []*statement.Statement) ([]*statement.Statement, *statement.Statement) {
	if !writesCondition(st) {
		return edges, nil
	}
	return edges[:len(edges)-1], edges[len(edges)-1]
}

// writesCondition reports whether st writes an `if` schema, one written null
// being the keyword left out (docs/compilers/openapi.md#null-schema).
func writesCondition(st *statement.Statement) bool {
	return st.Truth == statement.Stated && st.Logic != nil && written(st.Logic.If)
}

// dynamicExpansionOf returns the position the $dynamicRef or $recursiveRef st
// writes names, read at st's own position in its own document, where dynamic
// scope is static (dynamicTarget), and false where it writes none the bindings
// do not read as a $ref, names none, or is placed nowhere. It reads st alone, as
// a $ref naming it does; the allOf listing st as an entry beside another
// conjunct reads it unexpanded (admissionWalk.entryAdmission).
func dynamicExpansionOf(loweringContext lowering.Ctx, st *statement.Statement) (reftable.DocumentPointer, bool) {
	at, placed := siteOf(st.Schema)
	if st.Ref != nil || !placed || !declaresDynamicRef(st.Schema) {
		return reftable.DocumentPointer{}, false
	}
	in, _ := lowering.InDocument(loweringContext, at.Doc)
	return dynamicTarget(in, st.Schema, at.Pointer)
}

// entryInPlace reports whether the one entry schema's allOf lists stands in
// place, as written at schema (JSON Schema Core 2020-12 §10.2.1.1): it is
// schema's only conjunct, and schema writes beside it nothing a dynamic
// reference's expansion cannot carry (dynamicRefSiblings), so a dynamic
// reference the entry writes expands as written at schema
// (docs/compilers/openapi.md#dynamic-ref).
func entryInPlace(schema *statement.Schema) bool {
	return len(schema.AllOf) == 1 && schema.BesideRef == nil && schema.Ref == nil && !declaresUnion(schema) &&
		slices.Equal(siblingKeywords(schema), []string{"allOf"})
}

// admissionWalk is one walk settling the admissions a first ask needs, by
// Tarjan's strongly connected components over the conjunct edges, on stacks
// of its own: it recurses nowhere, and visits each statement it has not
// settled and each of that statement's edges once. A component is settled
// when its root returns, every component it reaches settled before it.
type admissionWalk struct {
	c      lowering.Ctx
	store  *admissions
	index  map[*statement.Statement]int
	low    []int
	open   []*statement.Statement
	frames []admissionFrame
}

// admissionFrame is one statement the walk is inside: its place in the order
// visited, its conjunct edges, and the next one to follow.
type admissionFrame struct {
	st    *statement.Statement
	at    int
	edges []*statement.Statement
	next  int
}

// run walks from root. Each pass of the loop follows one edge or leaves one
// statement, so it ends after the statements and edges reached, twice over.
func (w *admissionWalk) run(root *statement.Statement) {
	w.enter(root)
	for len(w.frames) > 0 {
		top := len(w.frames) - 1
		if admissionFrame := &w.frames[top]; admissionFrame.next < len(admissionFrame.edges) {
			next := admissionFrame.edges[admissionFrame.next]
			admissionFrame.next++
			w.follow(admissionFrame.at, next)
			continue
		}
		admissionFrameValue := w.frames[top]
		w.frames = w.frames[:top]
		if top > 0 {
			parent := w.frames[top-1].at
			w.low[parent] = min(w.low[parent], w.low[admissionFrameValue.at])
		}
		if w.low[admissionFrameValue.at] == admissionFrameValue.at {
			w.settle(&admissionFrameValue)
		}
	}
}

// enter visits st: it is given the next place in the order, pushed open, and
// its edges read (readEdgesOf).
func (w *admissionWalk) enter(st *statement.Statement) {
	at := len(w.low)
	w.index[st] = at
	w.low = append(w.low, at)
	w.open = append(w.open, st)
	edges := readEdgesOf(w.c, st)
	w.frames = append(w.frames, admissionFrame{st: st, at: at, edges: edges})
	w.store.visits++
	w.store.edges += len(edges)
}

// follow takes the edge from the statement at place from to next: settled
// already, there is nothing to walk; unvisited, it is entered; still open, it
// is on from's component.
func (w *admissionWalk) follow(from int, next *statement.Statement) {
	if _, settled := w.store.read[next]; settled {
		return
	}
	at, seen := w.index[next]
	if !seen {
		w.enter(next)
		return
	}
	w.low[from] = min(w.low[from], at)
}

// settle pops the component whose root is admissionFrameValue's statement and
// records what each of its statements admits: one holding more than one
// statement, or one naming itself, is a cycle; any other reads over its edges,
// each settled.
func (w *admissionWalk) settle(admissionFrameValue *admissionFrame) {
	from := len(w.open) - 1
	for w.open[from] != admissionFrameValue.st {
		from--
	}
	members := w.open[from:]
	if len(members) > 1 || slices.Contains(admissionFrameValue.edges, admissionFrameValue.st) {
		w.settleCycle(members)
	} else {
		conjuncts, condition := splitCondition(admissionFrameValue.st, admissionFrameValue.edges)
		admission := w.readOne(admissionFrameValue.st, conjuncts, w.conditionRead(condition))
		w.store.read[admissionFrameValue.st] = admission
		w.store.merged += len(admission.admitted.forms) + admission.admitted.size()
	}
	w.open = w.open[:from]
}

// readOne reads st, whose conjunct edges each lead to a settled statement:
// what its own keywords say, in the dialect of the document holding it, the
// `if` it writes as condition tells (readOwnAdmission), conjoined with its
// allOf entries, the join of each union's branches and what its $ref lands on,
// in conjunctsOf's order, its kinds settled last (settleKinds). A statement
// stating no schema object admits nothing where it reads as `false`, and
// anything else.
func (w *admissionWalk) readOne(st *statement.Statement, edges []*statement.Statement, condition conditionKinds) *admission {
	if st.Truth != statement.Stated {
		if st.Truth.ReadsFalse() {
			return &admission{reads: 1}
		}
		return &admission{admitted: admitted{kinds: kindAny}, admits: anyInstance, words: anyInstance, kinds: anyInstance,
			firm: anyInstance, reads: 1}
	}
	admissionValue := readOwnAdmission(w.c, st, condition)
	choice := st.ChoiceKeywords()
	conjuncts := len(st.AllOf)
	if st.BesideRef != nil {
		conjuncts++
	}
	for _, schemaStatement := range edges[:conjuncts] {
		entry := w.entryAdmission(st, schemaStatement)
		admissionValue.conjoin(entry)
		// An entry standing in place expands as written at st, so st expands
		// what it does, and beside another conjunct is read unexpanded too.
		admissionValue.expands = admissionValue.expands || entry.expands
	}
	edges = edges[conjuncts:]
	for i, branches := range [][]statement.Subschema{choice.OneOf, choice.AnyOf} {
		if len(branches) > 0 {
			admissionValue.conjoin(w.join(edges[:len(branches)], i == 0))
			edges = edges[len(branches):]
		}
	}
	admissionValue.words = admissionValue.admits
	switch {
	case st.Ref != nil && len(edges) == 0:
		// A $ref landing on no schema admits every kind and cuts nothing
		// (docs/compilers/openapi.md#allof-refinement).
	case st.Ref != nil:
		admissionValue.conjoin(w.store.read[edges[0]])
	case len(edges) > 0:
		admissionValue.expands = true
		admissionValue.conjoin(w.store.read[edges[0]])
	}
	admissionValue.settleKinds()
	admissionValue.admitted.root = admissionValue.admitted.settledRoot(st.Schema)
	return admissionValue
}

// entryAdmission returns what entry, a conjunct st lists, admits as st reads
// it (entryAdmissionIn): in place where it is st's one entry (entryInPlace).
func (w *admissionWalk) entryAdmission(st, entry *statement.Statement) *admission {
	return entryAdmissionIn(w.c, w.store, entryInPlace(st.Schema), entry, w.store.read[entry])
}

// composedEntryAdmission returns what entry, an entry of the flattened allOf
// schema writes, admits as schema reads it (entryAdmissionIn): in place where
// it stands so at schema (standsInPlace).
func composedEntryAdmission(loweringContext lowering.Ctx, schema *statement.Schema, entry *statement.Statement) *admission {
	inPlace := standsInPlace(loweringContext, schema, entry.Schema)
	return entryAdmissionIn(loweringContext, admissionStore(loweringContext), inPlace, entry, admissionOf(loweringContext, entry))
}

// standsInPlace reports whether entry, listed in the flattened allOf schema
// writes, stands in place at schema: it ends the chain of one-entry allOfs
// from schema each of which holds its entry in place (entryInPlace), which
// flattening nests at most statement.MaxFlattenDepth deep.
func standsInPlace(loweringContext lowering.Ctx, schema, entry *statement.Schema) bool {
	for depth := 0; depth <= statement.MaxFlattenDepth && entryInPlace(schema); depth++ {
		schema = loweringContext.Statements().Subschema(schema.AllOf[0]).Schema
		if schema == entry {
			return true
		}
	}
	return false
}

// entryAdmissionIn returns what entry, a conjunct of an allOf, admits as the
// allOf reads it, read being what it admits alone: an entry whose dynamic
// reference expands read alone is read unexpanded beside another conjunct, as
// no position expands it there (keepEntryDynamicRef), and expanded where it
// stands in place. Each entry's unexpanded reading is read once a run.
func entryAdmissionIn(loweringContext lowering.Ctx, store *admissions, inPlace bool, entry *statement.Statement, read *admission) *admission {
	if !read.expands || inPlace {
		return read
	}
	if unexpanded, ok := store.unexpanded[entry]; ok {
		return unexpanded
	}
	unexpanded := readUnexpanded(loweringContext, entry)
	store.unexpanded[entry] = unexpanded
	return unexpanded
}

// readUnexpanded reads what entry, whose dynamic reference expands read alone,
// admits unexpanded: its own keywords and those of each schema down the chain
// of entries it holds in place (entryInPlace) to the one writing the
// reference. An expanding dynamic reference is written beside no other
// conjunct (dynamicRefSiblings), and each link of the chain writes its one
// entry and no other conjunct, so their keywords are all the chain says. An
// `if` the chain writes is not followed (unreadCondition): the reading is kept
// once a run, and may be asked while a cycle holding the `if` settles.
func readUnexpanded(loweringContext lowering.Ctx, entry *statement.Statement) *admission {
	unexpanded := readOwnAdmission(loweringContext, entry, unreadCondition())
	link := entry
	for depth := 0; depth <= statement.MaxFlattenDepth && entryInPlace(link.Schema); depth++ {
		link = loweringContext.Statements().Subschema(link.AllOf[0])
		own := readOwnAdmission(loweringContext, link, unreadCondition())
		own.settleKinds()
		unexpanded.conjoin(own)
	}
	unexpanded.words = unexpanded.admits
	unexpanded.settleKinds()
	unexpanded.admitted.root = unexpanded.admitted.settledRoot(entry.Schema)
	return unexpanded
}

// readOwnAdmission reads what st's own keywords say: what they admit, the
// kinds their type and value sets leave, and the members those sets hold. The
// `if` st writes is read as condition tells (logicKinds).
func readOwnAdmission(loweringContext lowering.Ctx, st *statement.Statement, condition conditionKinds) *admission {
	own := admissionReader{c: loweringContext, reads: budget.New(budget.Unbounded()), members: budget.New(budget.Unbounded())}
	admissionValue := &admission{reads: 1, admitted: own.written(st.Schema, definesNullableFor(loweringContext, st.Schema))}
	admissionValue.firm, admissionValue.claims = ownKinds(loweringContext, st.Schema)
	logic, logicPartial, exact := logicKinds(loweringContext, st.Schema, condition)
	admissionValue.firm &= logic
	admissionValue.admits = admissionValue.firm
	admissionValue.partial = narrowedWithin(loweringContext.Statements(), st.Schema) | logicPartial
	admissionValue.members = min(own.members.Spent(), maxAdmissionMembers+1)
	if !admissionValue.within() {
		admissionValue.past(admissionValue)
	}
	admissionValue.loose = declaresDynamicRef(st.Schema) && st.Ref == nil || !exact
	return admissionValue
}

// ownKinds returns the kinds the keywords schema writes itself leave: firm,
// those its type declares met with those its value sets hold (valueKinds), and
// claims, those the kind-inference policy reads off its shape keywords
// (claimedKinds). The walk (readOwnAdmission), restKinds, which reads a schema with its
// union left out, and the union reading (restOfConjunction) take them from here; toldWhereWritten
// still meets a schema's type with its value sets in a switch arm of its own.
func ownKinds(loweringContext lowering.Ctx, schema *statement.Schema) (firm, claims kindSet) {
	return declaredInstanceTypes(schema) & valueKinds(loweringContext, schema), claimedKinds(loweringContext, schema)
}

// join is what any of a union's settled branches admits, declares and lowers
// to, with what their reads took in: a branch reading as every kind leaves
// what the join declares open, so the kinds the branches lower to reach the
// position as a claim where any branch's is one. A kind is admitted whole
// where some branch admits it whole and, for an exclusive union, which refuses
// an instance two branches admit, no other branch admits it at all.
func (w *admissionWalk) join(branches []*statement.Statement, exclusive bool) *admission {
	first := w.store.read[branches[0]]
	out := &admission{admitted: first.admitted, admits: first.admits, kinds: first.kinds, firm: first.firm,
		inferred: first.inferred}
	out.addChildReadCostAndCheckCaps(first)
	whole, shared := first.admits&^first.partial, kindSet(0)
	for _, b := range branches[1:] {
		branch := w.store.read[b]
		shared |= out.admits & branch.admits
		whole |= branch.admits &^ branch.partial
		out.admits |= branch.admits
		out.kinds |= branch.kinds
		out.firm |= branch.firm
		out.inferred = out.inferred || branch.inferred
		if out.addChildReadCostAndCheckCaps(branch) {
			out.admitted = out.admitted.or(branch.admitted)
		}
	}
	out.partial = out.admits &^ whole
	if exclusive {
		out.partial |= shared
	}
	out.admitted = out.admitted.branchesRead()
	return out
}

// narrowedWithin returns the kinds some instance of which schema's own keywords
// may refuse while admitting others: every kind for a value set, a number for a
// numeric bound, a string for a string bound, a string and a number for a
// format, and an array or an object for a keyword applying to that kind alone
// (specrules.SlotOf), `dependentSchemas` and the drafts' `dependencies` among
// them, but one refusing none (refusesNothing). A `type` refuses a kind whole,
// which admits holds; a `not` and an `if` are read by logicKinds; and a
// keyword written null is left out.
func narrowedWithin(memoizingSchemaReader *statement.MemoizingSchemaReader, schema *statement.Schema) kindSet {
	var out kindSet
	for _, key := range schema.Keys {
		if key.Null {
			continue
		}
		switch key.Slot {
		case specrules.SlotValues:
			out |= anyInstance
		case specrules.SlotFormat:
			if _, ok := formOf(schema); ok {
				out |= kindString | kindNumber
			}
		case specrules.SlotNumber:
			out |= kindNumber
		case specrules.SlotText:
			out |= kindString
		case specrules.SlotArray:
			if !refusesNothing(memoizingSchemaReader, schema, key.Name) {
				out |= kindArray
			}
		case specrules.SlotObject:
			if !refusesNothing(memoizingSchemaReader, schema, key.Name) {
				out |= kindObject
			}
		case specrules.SlotLogic:
			if key.Name == "dependentSchemas" || key.Name == "dependencies" {
				out |= kindObject
			}
		default:
		}
	}
	return out
}

// refusesNothing reports whether the keyword name schema writes refuses no
// instance of the kind it applies to: a schema applied to each of an instance's
// parts that states nothing, `true`, `{}` or one writing only identifier and
// meta keywords, or a `properties`,
// `patternProperties` or `prefixItems` each of whose schemas states nothing.
// Any other array or object keyword is read as refusing some.
func refusesNothing(memoizingSchemaReader *statement.MemoizingSchemaReader, schema *statement.Schema, name string) bool {
	statesNothing := func(sub statement.Subschema) bool {
		return sub.SchemaValueForm() == statement.Anything || sub.SchemaValueForm() == statement.Stated && memoizingSchemaReader.Subschema(sub).WritesOnlyIdentifierAndMetaKeywords()
	}
	switch name {
	case "items":
		return statesNothing(schema.ArrayKeywords().Items)
	case "unevaluatedItems":
		return statesNothing(schema.ArrayKeywords().UnevaluatedItems)
	case "prefixItems":
		return !slices.ContainsFunc(schema.ArrayKeywords().PrefixItems, func(sub statement.Subschema) bool { return !statesNothing(sub) })
	case "additionalProperties":
		return statesNothing(schema.ObjectKeywords().AdditionalProperties)
	case "propertyNames":
		return statesNothing(schema.ObjectKeywords().PropertyNames)
	case "unevaluatedProperties":
		return statesNothing(schema.ObjectKeywords().UnevaluatedProperties)
	case "properties":
		return !slices.ContainsFunc(schema.ObjectKeywords().Properties, func(sub statement.Subschema) bool { return !statesNothing(sub) })
	case "patternProperties":
		return !slices.ContainsFunc(schema.ObjectKeywords().PatternProperties, func(sub statement.Subschema) bool { return !statesNothing(sub) })
	default:
		return false
	}
}

// logicKinds returns the kinds schema's logic keywords leave, those of them
// they leave only in part, and whether the read follows all they say (GitHub
// #1671): a `not` of a schema stating only a type refuses those kinds alone,
// and an `if` sends each kind to a branch absent or stating only a type, as
// condition, the read of its `if` schema, tells (conditionKinds.leaves). A
// `not` or a branch saying more, and a `dependentSchemas` holding a schema,
// could refuse a value of some kind the read does not follow: not exact. One
// written null is the keyword left out (docs/compilers/openapi.md#null-schema).
func logicKinds(loweringContext lowering.Ctx, schema *statement.Schema, condition conditionKinds) (kinds, partial kindSet, exact bool) {
	if schema.Logic == nil {
		return anyInstance, 0, true
	}
	logic := schema.Logic
	if slices.ContainsFunc(logic.DependentSchemas, written) {
		return anyInstance, 0, false
	}
	kinds, exact = anyInstance, true
	if written(logic.Not) {
		refused, typed := typeOnlyKinds(loweringContext, logic.Not)
		kinds, exact = kinds&^refused, typed
	}
	if written(logic.If) {
		then, thenTyped := branchKinds(loweringContext, logic.Then)
		otherwise, elseTyped := branchKinds(loweringContext, logic.Else)
		conditional, conditionalPartial := condition.leaves(then, otherwise)
		kinds, partial, exact = kinds&conditional, kinds&conditionalPartial, exact && thenTyped && elseTyped
	}
	return kinds, partial, exact
}

// conditionKinds is what the read of an `if` schema tells of each kind: the
// kinds it admits every instance of, and those it admits any instance of.
type conditionKinds struct {
	whole, admitted kindSet
}

// unreadCondition is an `if` the read does not follow: one admitting some
// instances of each kind, so each goes to either branch.
func unreadCondition() conditionKinds {
	return conditionKinds{admitted: anyInstance}
}

// conditionRead returns what the walk's read of condition, the statement of an
// `if`, tells of each kind: unread (unreadCondition) where it is not settled,
// as none is and one on the cycle of the statement writing it is not
// (settleCycle). A loose read admits no kind whole, as it may claim more than
// the schema admits; a kind it leaves out it still admits none of.
func (w *admissionWalk) conditionRead(condition *statement.Statement) conditionKinds {
	read, settled := w.store.read[condition]
	if !settled {
		return unreadCondition()
	}
	if read.loose {
		return conditionKinds{admitted: read.admits}
	}
	return conditionKinds{whole: read.admits &^ read.partial, admitted: read.admits}
}

// leaves returns the kinds an `if` whose condition reads as c leaves, its
// `then` admitting then and its `else` otherwise, and those of them it leaves
// in part (JSON Schema Core 2020-12 §10.2.2.1): a kind c admits whole goes to
// then alone, one c admits none of to otherwise alone, and any other to
// either, so admitted only in part.
func (c conditionKinds) leaves(then, otherwise kindSet) (kinds, partial kindSet) {
	partial = (c.admitted &^ c.whole) & (then | otherwise)
	return (c.whole & then) | ((anyInstance &^ c.admitted) & otherwise) | partial, partial
}

// branchKinds returns what an `if`'s branch, sub, admits: every kind where it
// is left out or `true`, none where it is `false`, else the kinds it states
// through `type` alone (typeOnlyKinds).
func branchKinds(loweringContext lowering.Ctx, sub statement.Subschema) (kindSet, bool) {
	switch {
	case !written(sub), sub.SchemaValueForm() == statement.Anything:
		return anyInstance, true
	case sub.SchemaValueForm() == statement.Nothing:
		return 0, true
	default:
		return typeOnlyKinds(loweringContext, sub)
	}
}

// typeOnlyKinds returns the kinds the schema sub holds states through `type`
// alone, and false where it states anything else that could refuse a value:
// any key read beside `type` but a note, an identifier or an extension.
func typeOnlyKinds(loweringContext lowering.Ctx, sub statement.Subschema) (kindSet, bool) {
	schema := loweringContext.Statements().Subschema(sub).Schema
	if !stated(schema) || schema.Truncated || schema.Ref != nil {
		return 0, false
	}
	typed := false
	for _, key := range schema.Keys {
		if _, read := schema.Key(key.Name); !read || key.Slot == specrules.SlotNotes || key.Slot == specrules.SlotResource {
			continue
		}
		if key.Name != "type" {
			return 0, false
		}
		typed = true
	}
	kinds := declaredInstanceTypes(schema)
	return kinds, typed && kinds != 0
}

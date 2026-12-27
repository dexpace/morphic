// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// admission is what one statement admits, read once a run, and what the read
// met on the way.
type admission struct {
	// admitted is what a choice compares.
	admitted admitted
	// admits is the kinds of instance the statement's keywords leave, null aside;
	// besideRefKinds those the keywords beside its $ref leave; and kinds those it
	// lowers to, which a bound is placed by (settleKinds).
	admits, besideRefKinds, kinds kindSet
	// firm is the kinds what the statement declares leaves, its `type` and value
	// sets conjoined with each conjunct's; inferredKinds the kinds the
	// kind-inference policy reads off its own shape keywords
	// (kindsInferredFromShape), united with the kinds of each conjunct whose kinds
	// are inferred.
	firm, inferredKinds kindSet
	// partial is the kinds some instance of which a keyword the read took in
	// refuses while admitting others (narrowedWithin), so admits holds every
	// instance of a kind only where partial does not hold it.
	partial kindSet
	// loose marks a statement meeting a keyword the read does not follow that
	// could refuse a kind (logicKinds), a $dynamicRef the bindings read as no
	// $ref among them, so admits may claim more than the schema admits;
	// inferred one whose kinds are its inferredKinds, nothing it declares naming a
	// kind.
	loose, inferred bool
	// expands marks a statement whose dynamic reference, or one its allOf's
	// entry in place writes, the read expanded to what it names, read
	// alone (dynamicExpansionOf).
	expands bool
	// reads and members are the schemas and value-set members the read takes
	// in, each counted per path and held to one past a reader's cap.
	reads, members int
}

// conjoin adds what r's conjunct child admits, declares and claims, and what
// its read took in, to r, with own being the schema r reads for (nil for a
// union). A kind child admits only in part is admitted so by both.
func (r *admission) conjoin(own *schemaast.Schema, child *admission) {
	r.admits &= child.admits
	r.partial |= child.partial
	r.conjoinKinds(child)
	if r.addChildReadCostAndCheckCaps(own, child) {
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
		r.inferredKinds |= child.kinds
	}
}

// settleKinds derives the kinds r lowers to once its conjuncts are read: what
// it declares where that names a kind, else what it claims where that names
// one, inferred, else every kind.
func (r *admission) settleKinds() {
	switch {
	case r.firm != everyKindButNull:
		r.kinds, r.inferred = r.firm, false
	case r.inferredKinds != 0 && r.inferredKinds != everyKindButNull:
		r.kinds, r.inferred = r.inferredKinds, true
	default:
		r.kinds, r.inferred = everyKindButNull, false
	}
}

// addChildReadCostAndCheckCaps adds what child's read took in and met to r's,
// and reports whether r is still within both caps. One past either stops
// (past).
func (r *admission) addChildReadCostAndCheckCaps(own *schemaast.Schema, child *admission) bool {
	r.loose = r.loose || child.loose
	r.reads = min(r.reads+child.reads, maxAdmissionReads+1)
	r.members = min(r.members+child.members, maxAdmissionMembers+1)
	if r.within() {
		return true
	}
	r.past(own, child)
	return false
}

// within reports whether r's read takes in no more schemas than
// maxAdmissionReads and no more value-set members than maxAdmissionMembers.
func (r *admission) within() bool {
	return r.reads <= maxAdmissionReads && r.members <= maxAdmissionMembers
}

// past is r once its read takes in more than a cap: what a choice compares
// admits every kind and holds no value set or format, so what it merges stops
// growing with the paths to it, as the formats a read conjoins are one per
// schema taken in, and the choice reads it as cut short (admissionReader.of).
// The kinds r admits, declares and lowers to, and its boundRoot marks, stay
// whole. The element schema is kept, child's where r holds none, which
// missingArrayItems reads past a cut.
func (r *admission) past(own *schemaast.Schema, child *admission) {
	items := r.admitted.items
	if items == nil {
		items = child.admitted.items
	}
	marks := r.admitted.marks | r.admitted.root | child.admitted.marks | child.admitted.root
	if own != nil {
		marks |= r.admitted.settledRoot(own)
	}
	r.admitted = admitted{kinds: kindAny, items: items, marks: marks, root: marks}
}

// cycleSeed is where the reading of a statement on a cycle of conjunct edges
// starts: every kind, which a loop admits there, so the reading is the
// greatest fixpoint (narrowCycleKinds).
func cycleSeed() *admission {
	return &admission{admitted: admitted{kinds: kindAny}, admits: everyKindButNull, besideRefKinds: everyKindButNull, kinds: everyKindButNull,
		firm: everyKindButNull, reads: 1}
}

// kindBits is the number of JSON instance kinds a kindSet tells apart.
const kindBits = 7

// narrowCycleKinds reads members, a cycle of conjunct edges, to the greatest
// fixpoint: each starts at every kind (cycleSeed) and is reread over its edges
// in synchronous waves from the previous wave's state, queuing only dependents
// of changed members so the result is independent of member order and scales
// linearly on cycles (docs/compilers/openapi.md#allof-refinement).
func (walk *admissionWalk) narrowCycleKinds(members []*schemaast.NormalizedSchema) {
	edges, conditions, readers := walk.prepareCycle(members)
	for _, member := range members {
		walk.store.read[member] = cycleSeed()
	}
	dirty := make([]int, len(members))
	for i := range dirty {
		dirty[i] = i
	}
	queued := make([]bool, len(members))
	nextVals := make([]*admission, 0, len(members))
	for range 3*kindBits*len(members) + 1 {
		if len(dirty) == 0 {
			break
		}
		nextVals = nextVals[:0]
		for _, idx := range dirty {
			walk.store.cycleReads++
			nextVals = append(nextVals, walk.readOne(members[idx], edges[idx], conditions[idx]))
		}
		dirty = walk.applyCycleWave(members, dirty, nextVals, readers, queued)
	}
	for _, member := range members {
		settled := walk.store.read[member]
		root := settled.admitted.root
		settled.admitted = admitted{kinds: settled.admitted.kinds, items: settled.admitted.items, marks: root, root: root}
		settled.reads, settled.members = 1, 0
	}
}

// applyCycleWave compacts nextVals, writes them into walk.store.read for dirty
// members, and returns the unique dependent member indices whose inputs changed.
func (walk *admissionWalk) applyCycleWave(members []*schemaast.NormalizedSchema, dirty []int, nextVals []*admission, readers [][]int, queued []bool) []int {
	var nextDirty []int
	for pos, idx := range dirty {
		next, previous := nextVals[pos], walk.store.read[members[idx]]
		compactCycleAdmission(next)
		walk.store.read[members[idx]] = next
		if !cycleAdmissionChanged(previous, next) {
			continue
		}
		for _, readerIdx := range readers[idx] {
			if !queued[readerIdx] {
				queued[readerIdx] = true
				nextDirty = append(nextDirty, readerIdx)
			}
		}
	}
	for _, idx := range nextDirty {
		queued[idx] = false
	}
	return nextDirty
}

// compactCycleAdmission projects a cycle member's wave admission to the
// finite-height fields needed during fixpoint iteration (kinds, items,
// typed/types, and marks/root), dropping value sets and forms and holding cost
// at (reads=1, members=0) so cycles longer than maxAdmissionReads converge
// linearly without triggering past() mid-fixpoint.
func compactCycleAdmission(next *admission) {
	root := next.admitted.root
	next.admitted = admitted{
		kinds: next.admitted.kinds,
		items: next.admitted.items,
		typed: next.admitted.typed,
		types: next.admitted.types,
		marks: root,
		root:  root,
	}
	next.reads, next.members = 1, 0
}

// prepareCycle collects each cycle member's conjunct edges, conditional reads,
// and reverse dependency lists within members.
func (walk *admissionWalk) prepareCycle(members []*schemaast.NormalizedSchema) ([][]*schemaast.NormalizedSchema, []conditional, [][]int) {
	indexOf := make(map[*schemaast.NormalizedSchema]int, len(members))
	for i, member := range members {
		indexOf[member] = i
	}
	edges := make([][]*schemaast.NormalizedSchema, len(members))
	conditions := make([]conditional, len(members))
	readers := make([][]int, len(members))
	for i, member := range members {
		var logic logicEdges
		edges[i], logic = splitLogic(walk.loweringContext, member, readEdgesOf(walk.loweringContext, member))
		conditions[i] = walk.conditionalRead(logic)
		for _, edge := range edges[i] {
			if targetIdx, inCycle := indexOf[edge]; inCycle {
				readers[targetIdx] = append(readers[targetIdx], i)
			}
		}
	}
	return edges, conditions, readers
}

// cycleAdmissionChanged reports whether any field of a cycle member's admission
// that dependent members observe changed between waves.
func cycleAdmissionChanged(previous, next *admission) bool {
	return next.firm != previous.firm || next.admits != previous.admits || next.inferredKinds != previous.inferredKinds ||
		next.partial != previous.partial || next.loose != previous.loose || next.expands != previous.expands ||
		next.admitted.kinds != previous.admitted.kinds || next.admitted.root != previous.admitted.root ||
		next.admitted.typed != previous.admitted.typed || next.admitted.types != previous.admitted.types ||
		next.admitted.items != previous.admitted.items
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
	read map[*schemaast.NormalizedSchema]*admission
	// unexpanded is what an allOf entry writing a dynamic reference admits
	// read beside another conjunct, which no position expands (unexpanded).
	unexpanded                        map[*schemaast.NormalizedSchema]*admission
	visits, edges, merged, cycleReads int
}

// admissionOf returns what schemaStatement admits, read once a run. The first
// ask walks every statement schemaStatement reaches by its conjunct edges that
// no read has settled, and settles each.
func admissionOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) *admission {
	store := admissionStore(loweringContext)
	if admission, ok := store.read[schemaStatement]; ok {
		return admission
	}
	walk := admissionWalk{loweringContext: loweringContext, store: store}
	rootEdges := walk.edgesOf(schemaStatement)
	if len(rootEdges) == 0 {
		adm := walk.readOne(schemaStatement, nil, conditional{})
		store.read[schemaStatement] = adm
		store.merged += len(adm.admitted.forms) + adm.admitted.size()
		return adm
	}
	walkComponentsIn(statementWalkPool(loweringContext), schemaStatement,
		func(next *schemaast.NormalizedSchema) []*schemaast.NormalizedSchema {
			if next == schemaStatement {
				return rootEdges
			}
			return walk.edgesOf(next)
		},
		func(next *schemaast.NormalizedSchema) bool { _, settled := store.read[next]; return settled }, walk.settle)
	return store.read[schemaStatement]
}

// admissionStore returns the run's admissions in the dialect loweringContext
// reads an unplaced schema in.
func admissionStore(loweringContext schemactx.Context) *admissions {
	return schemactx.Memoize(loweringContext, admissionsIn{loweringContext.SchemaRules().Defines("nullable")}, func() *admissions {
		return &admissions{read: map[*schemaast.NormalizedSchema]*admission{}, unexpanded: map[*schemaast.NormalizedSchema]*admission{}}
	})
}

// conjunctsOf returns the statements schemaStatement conjoins with, each
// conjunct edge in the order the read conjoins them, a statement as often as
// schemaStatement names it: the reference written beside its keywords
// (schemaast.Schema.PositionRef) and its allOf entries, its oneOf and then anyOf
// branches, and the statement its $ref's first hop lands on, or, for a
// $dynamicRef the bindings read as no $ref, the one it expands to
// (dynamicExpansionOf). A `properties` or an `items` consumes the instance, so
// it is no edge.
func conjunctsOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) []*schemaast.NormalizedSchema {
	if schemaStatement.Form != schemaast.FormObject {
		return nil
	}
	choice := schemaStatement.ChoiceKeywords()
	out := conjunctsIn(loweringContext, schemaStatement.Schema)
	for _, branch := range slices.Concat(choice.OneOf, choice.AnyOf) {
		out = append(out, loweringContext.Statements().Subschema(branch))
	}
	if next, _ := declaredOf(loweringContext, schemaStatement); next != nil {
		out = append(out, next)
	} else if at, ok := dynamicExpansionOf(loweringContext, schemaStatement); ok {
		out = append(out, loweringContext.Statements().At(at))
	}
	return out
}

// readEdgesOf returns the statements the read of schemaStatement waits on: its
// conjuncts (conjunctsOf) and then the `if` it writes, which applies to the
// same instance and decides which of its branches applies to each kind, and
// those branches (logicOf).
func readEdgesOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) []*schemaast.NormalizedSchema {
	out := conjunctsOf(loweringContext, schemaStatement)
	logic := logicOf(loweringContext, schemaStatement)
	if logic.condition == nil {
		return out
	}
	out = append(out, logic.condition)
	if logic.then != nil {
		out = append(out, logic.then)
	}
	if logic.otherwise != nil {
		out = append(out, logic.otherwise)
	}
	return out
}

// splitLogic returns edges, schemaStatement's read edges (readEdgesOf), as its
// conjuncts and the statements of the `if` it writes and of that if's branches.
func splitLogic(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, edges []*schemaast.NormalizedSchema) ([]*schemaast.NormalizedSchema, logicEdges) {
	logic := logicOf(loweringContext, schemaStatement)
	return edges[:len(edges)-logic.count()], logic
}

// logicEdges are the statements of the `if` a statement writes and of the
// `then` and `else` beside it, each nil where it is not written.
type logicEdges struct {
	condition, then, otherwise *schemaast.NormalizedSchema
}

// logicOf returns the statements of the `if` schemaStatement writes and of its
// branches, none where it writes no `if`, which leaves its branches applying to
// nothing (JSON Schema Core 2020-12 §10.2.2).
func logicOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) logicEdges {
	if !writesCondition(schemaStatement) {
		return logicEdges{}
	}
	logic := schemaStatement.Logic
	out := logicEdges{condition: loweringContext.Statements().Subschema(logic.If)}
	if written(logic.Then) {
		out.then = loweringContext.Statements().Subschema(logic.Then)
	}
	if written(logic.Else) {
		out.otherwise = loweringContext.Statements().Subschema(logic.Else)
	}
	return out
}

// count returns how many non-nil statements l holds.
func (l logicEdges) count() int {
	if l.condition == nil {
		return 0
	}
	total := 1
	if l.then != nil {
		total++
	}
	if l.otherwise != nil {
		total++
	}
	return total
}

// writesCondition reports whether schemaStatement writes an `if` schema, one
// written null being the keyword left out
// (docs/compilers/openapi.md#null-schema).
func writesCondition(schemaStatement *schemaast.NormalizedSchema) bool {
	return schemaStatement.Form == schemaast.FormObject && schemaStatement.Logic != nil && written(schemaStatement.Logic.If)
}

// dynamicExpansionOf returns the position the $dynamicRef or $recursiveRef
// schemaStatement writes names, read at schemaStatement's own position in its
// own document, where dynamic scope is static (dynamicTarget), and false where
// it writes none the bindings do not read as a $ref, names none, or is placed
// nowhere. It reads schemaStatement alone, as a $ref naming it does; the allOf
// listing schemaStatement as an entry beside another conjunct reads it
// unexpanded (admissionWalk.entryAdmission).
func dynamicExpansionOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) (reftable.DocumentPointer, bool) {
	at, placed := siteOf(schemaStatement.Schema)
	if schemaStatement.Ref != nil || !placed || !declaresDynamicRef(schemaStatement.Schema) {
		return reftable.DocumentPointer{}, false
	}
	in, _ := schemactx.InDocument(loweringContext, at.Doc)
	return dynamicTarget(in, schemaStatement.Schema, at.Pointer)
}

// entryInPlace reports whether the one entry schema's allOf lists is in
// place, as written at schema (JSON Schema Core 2020-12 §10.2.1.1): it is
// schema's only conjunct, and schema writes beside it nothing a dynamic
// reference's expansion cannot carry (dynamicRefSiblings), so a dynamic
// reference the entry writes expands as written at schema
// (docs/compilers/openapi.md#dynamic-ref).
func entryInPlace(schema *schemaast.Schema) bool {
	return len(schema.AllOf) == 1 && schema.PositionRef == nil && schema.Ref == nil && !declaresUnion(schema) &&
		slices.Equal(siblingKeywords(schema), []string{"allOf"})
}

// admissionWalk is what one walk settling the admissions a first ask needs
// reads and keeps (walkComponents), by Tarjan's strongly connected components
// over the conjunct edges: it recurses nowhere, and visits each statement it
// has not settled and each of that statement's edges once. A component is
// settled when its root returns, every component it reaches settled before it.
type admissionWalk struct {
	loweringContext schemactx.Context
	store           *admissions
}

// edgesOf returns the conjunct edges of schemaStatement (readEdgesOf), and
// counts the visit and the edges.
func (walk *admissionWalk) edgesOf(schemaStatement *schemaast.NormalizedSchema) []*schemaast.NormalizedSchema {
	edges := readEdgesOf(walk.loweringContext, schemaStatement)
	walk.store.visits++
	walk.store.edges += len(edges)
	return edges
}

// settle records what each statement of component admits: a component holding
// more than one statement, or one naming itself, is a cycle; any other reads
// over its edges, each settled.
func (walk *admissionWalk) settle(component closedComponent[*schemaast.NormalizedSchema]) {
	if component.cyclic {
		walk.narrowCycleKinds(component.members)
		return
	}
	root := component.members[0]
	conjuncts, logic := splitLogic(walk.loweringContext, root, component.rootEdges)
	admission := walk.readOne(root, conjuncts, walk.conditionalRead(logic))
	walk.store.read[root] = admission
	walk.store.merged += len(admission.admitted.forms) + admission.admitted.size()
}

// readOne reads schemaStatement, whose conjunct edges each lead to a settled
// statement: what its own keywords say, in the dialect of the document holding
// it, the `if` it writes as logic tells (readOwnAdmission), conjoined with
// its allOf entries, the combination of each union's branches and what its $ref
// lands on, in conjunctsOf's order, its kinds settled last (settleKinds). A
// statement stating no schema object admits nothing where it reads as `false`,
// and anything else.
func (walk *admissionWalk) readOne(schemaStatement *schemaast.NormalizedSchema, edges []*schemaast.NormalizedSchema, logic conditional) *admission {
	if schemaStatement.Form != schemaast.FormObject {
		if schemaStatement.Form.IsFalseSchema() {
			return &admission{reads: 1}
		}
		return &admission{admitted: admitted{kinds: kindAny}, admits: everyKindButNull, besideRefKinds: everyKindButNull, kinds: everyKindButNull,
			firm: everyKindButNull, reads: 1}
	}
	adm := readOwnAdmission(walk.loweringContext, schemaStatement, logic)
	choice := schemaStatement.ChoiceKeywords()
	conjuncts := len(schemaStatement.AllOf)
	if schemaStatement.PositionRef != nil {
		conjuncts++
	}
	for _, edge := range edges[:conjuncts] {
		entry := walk.entryAdmission(schemaStatement, edge)
		adm.conjoin(schemaStatement.Schema, entry)
		// An entry in place expands as written at schemaStatement, so
		// schemaStatement expands what it does, and beside another conjunct is read
		// unexpanded too.
		adm.expands = adm.expands || entry.expands
	}
	edges = edges[conjuncts:]
	for i, branches := range [][]schemaast.Subschema{choice.OneOf, choice.AnyOf} {
		if len(branches) > 0 {
			adm.conjoin(schemaStatement.Schema, walk.unionOfBranches(edges[:len(branches)], i == 0))
			edges = edges[len(branches):]
		}
	}
	adm.besideRefKinds = adm.admits
	switch {
	case schemaStatement.Ref != nil && len(edges) == 0:
		// A $ref landing on no schema admits every kind and cuts nothing
		// (docs/compilers/openapi.md#allof-refinement).
	case schemaStatement.Ref != nil:
		adm.conjoin(schemaStatement.Schema, walk.store.read[edges[0]])
	case len(edges) > 0:
		adm.expands = true
		adm.conjoin(schemaStatement.Schema, walk.store.read[edges[0]])
	}
	adm.settleKinds()
	adm.admitted.root = adm.admitted.settledRoot(schemaStatement.Schema)
	return adm
}

// entryAdmission returns what entry, a conjunct schemaStatement lists, admits
// as schemaStatement reads it (entryAdmissionIn): in place where it is
// schemaStatement's one entry (entryInPlace).
func (walk *admissionWalk) entryAdmission(schemaStatement, entry *schemaast.NormalizedSchema) *admission {
	return entryAdmissionIn(walk.loweringContext, walk.store, entryInPlace(schemaStatement.Schema), entry, walk.store.read[entry])
}

// composedEntryAdmission returns what entry, an entry of the flattened allOf
// schema writes, admits as schema reads it (entryAdmissionIn): in place where
// it is so at schema (endsInPlaceChain).
func composedEntryAdmission(loweringContext schemactx.Context, schema *schemaast.Schema, entry *schemaast.NormalizedSchema) *admission {
	inPlace := endsInPlaceChain(loweringContext, schema, entry.Schema)
	return entryAdmissionIn(loweringContext, admissionStore(loweringContext), inPlace, entry, admissionOf(loweringContext, entry))
}

// endsInPlaceChain reports whether entry, listed in the flattened allOf schema
// writes, is in place at schema: it ends the chain of one-entry allOfs
// from schema each of which holds its entry in place (entryInPlace), which
// flattening nests at most schemaast.MaxFlattenDepth deep.
func endsInPlaceChain(loweringContext schemactx.Context, schema, entry *schemaast.Schema) bool {
	for depth := 0; depth <= schemaast.MaxFlattenDepth && entryInPlace(schema); depth++ {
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
// is in place. Each entry's unexpanded reading is read once a run.
func entryAdmissionIn(loweringContext schemactx.Context, store *admissions, inPlace bool, entry *schemaast.NormalizedSchema, read *admission) *admission {
	if !read.expands || inPlace {
		return read
	}
	if unexpanded, ok := store.unexpanded[entry]; ok {
		return unexpanded
	}
	unexpanded := readUnexpanded(loweringContext, store, entry)
	store.unexpanded[entry] = unexpanded
	return unexpanded
}

// readUnexpanded reads what entry, whose dynamic reference expands read alone,
// admits unexpanded: its own keywords and those of each schema down the chain
// of entries it holds in place (entryInPlace) to the one writing the
// reference. An expanding dynamic reference is written beside no other
// conjunct (dynamicRefSiblings), and each hop of the chain writes its one
// entry and no other conjunct, so their keywords are all the chain says. An
// `if` the chain writes is not followed (unreadCondition), its branches read
// as store holds them (branchReadIn): the reading may be asked while a cycle
// holding the `if` settles.
func readUnexpanded(loweringContext schemactx.Context, store *admissions, entry *schemaast.NormalizedSchema) *admission {
	unfollowed := func(schemaStatement *schemaast.NormalizedSchema) conditional {
		logic := logicOf(loweringContext, schemaStatement)
		return conditional{condition: unreadCondition(), then: branchReadIn(store, logic.then), otherwise: branchReadIn(store, logic.otherwise)}
	}
	unexpanded := readOwnAdmission(loweringContext, entry, unfollowed(entry))
	chainNode := entry
	for depth := 0; depth <= schemaast.MaxFlattenDepth && entryInPlace(chainNode.Schema); depth++ {
		chainNode = loweringContext.Statements().Subschema(chainNode.AllOf[0])
		own := readOwnAdmission(loweringContext, chainNode, unfollowed(chainNode))
		own.settleKinds()
		unexpanded.conjoin(entry.Schema, own)
	}
	unexpanded.besideRefKinds = unexpanded.admits
	unexpanded.settleKinds()
	unexpanded.admitted.root = unexpanded.admitted.settledRoot(entry.Schema)
	return unexpanded
}

// readOwnAdmission reads what schemaStatement's own keywords say: what they
// admit, the kinds their type and value sets leave, and the members those sets
// hold. The `if` schemaStatement writes is read as logic tells (logicKinds).
func readOwnAdmission(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, logic conditional) *admission {
	own := admissionReader{loweringContext: loweringContext, reads: budget.New(budget.Unbounded()), members: budget.New(budget.Unbounded())}
	adm := &admission{reads: 1, admitted: own.written(schemaStatement.Schema, definesNullableFor(loweringContext, schemaStatement.Schema))}
	adm.firm, adm.inferredKinds = ownKinds(loweringContext, schemaStatement.Schema)
	logicAdmits, logicPartial, exact := logicKinds(loweringContext, schemaStatement.Schema, logic)
	adm.firm &= logicAdmits
	adm.admits = adm.firm
	adm.partial = narrowedWithin(loweringContext.Statements(), schemaStatement.Schema) | logicPartial
	adm.members = min(own.members.Spent(), maxAdmissionMembers+1)
	if !adm.within() {
		adm.past(schemaStatement.Schema, adm)
	}
	adm.loose = declaresDynamicRef(schemaStatement.Schema) && schemaStatement.Ref == nil || !exact
	return adm
}

// ownKinds returns the kinds the keywords schema writes itself leave: firm,
// those its type declares intersected with those its value sets hold
// (valueKinds), and inferredKinds, those the kind-inference policy reads off
// its shape keywords (kindsInferredFromShape). The walk (readOwnAdmission),
// restKinds, which reads a schema with its union left out, and the union
// reading (restOfConjunction) take them from here; toldWhereWritten still
// intersects a schema's type with its value sets in a switch arm of its own.
func ownKinds(loweringContext schemactx.Context, schema *schemaast.Schema) (firm, inferredKinds kindSet) {
	return declaredInstanceTypes(schema) & valueKinds(loweringContext, schema), kindsInferredFromShape(loweringContext, schema)
}

// unionOfBranches is what any of a union's settled branches admits, declares
// and lowers to, with what their reads took in: a branch reading as every kind
// leaves what the unionOfBranches declares open, so the kinds the branches
// lower to reach the position as a claim where any branch's is one. A kind is
// admitted whole where some branch admits it whole and, for an exclusive union,
// which refuses an instance two branches admit, no other branch admits it at
// all.
func (walk *admissionWalk) unionOfBranches(branches []*schemaast.NormalizedSchema, exclusive bool) *admission {
	first := walk.store.read[branches[0]]
	out := &admission{admitted: first.admitted, admits: first.admits, kinds: first.kinds, firm: first.firm,
		inferred: first.inferred}
	out.addChildReadCostAndCheckCaps(nil, first)
	whole, shared := first.admits&^first.partial, kindSet(0)
	for _, branch := range branches[1:] {
		branchAdmission := walk.store.read[branch]
		shared |= out.admits & branchAdmission.admits
		whole |= branchAdmission.admits &^ branchAdmission.partial
		out.admits |= branchAdmission.admits
		out.kinds |= branchAdmission.kinds
		out.firm |= branchAdmission.firm
		out.inferred = out.inferred || branchAdmission.inferred
		if out.addChildReadCostAndCheckCaps(nil, branchAdmission) {
			out.admitted = out.admitted.or(branchAdmission.admitted)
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
// (specrules.ParamKeyOf), `dependentSchemas` and the drafts' `dependencies` among
// them, but one refusing none (refusesNothing). A `type` refuses a kind whole,
// which admits holds; a `not` and an `if` are read by logicKinds; and a
// keyword written null is left out.
func narrowedWithin(memoizingSchemaReader *schemaast.SchemaCache, schema *schemaast.Schema) kindSet {
	var out kindSet
	for _, key := range schema.Keys {
		if key.WritesNull() {
			continue
		}
		switch key.Slot {
		case specrules.SlotValues:
			out |= everyKindButNull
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
func refusesNothing(memoizingSchemaReader *schemaast.SchemaCache, schema *schemaast.Schema, name string) bool {
	statesNothing := func(sub schemaast.Subschema) bool {
		return sub.SchemaValueForm() == schemaast.FormTrue || sub.SchemaValueForm() == schemaast.FormObject && memoizingSchemaReader.Subschema(sub).WritesOnlyIdentifierAndMetaKeywords()
	}
	switch name {
	case "items":
		return statesNothing(schema.ArrayKeywords().Items)
	case "unevaluatedItems":
		return statesNothing(schema.ArrayKeywords().UnevaluatedItems)
	case "prefixItems":
		return !slices.ContainsFunc(schema.ArrayKeywords().PrefixItems, func(sub schemaast.Subschema) bool { return !statesNothing(sub) })
	case "additionalProperties":
		return statesNothing(schema.ObjectKeywords().AdditionalProperties)
	case "propertyNames":
		return statesNothing(schema.ObjectKeywords().PropertyNames)
	case "unevaluatedProperties":
		return statesNothing(schema.ObjectKeywords().UnevaluatedProperties)
	case "properties":
		return !slices.ContainsFunc(schema.ObjectKeywords().Properties, func(sub schemaast.Subschema) bool { return !statesNothing(sub) })
	case "patternProperties":
		return !slices.ContainsFunc(schema.ObjectKeywords().PatternProperties, func(sub schemaast.Subschema) bool { return !statesNothing(sub) })
	default:
		return false
	}
}

// logicKinds returns the kinds schema's logic keywords leave, those of them
// they leave only in part, and whether the read follows all they say (GitHub
// #1671): a `not` of a schema stating only a type refuses those kinds alone,
// and an `if` sends each kind to a branch as logic, the read of its `if` and
// its branches, tells (conditional.leaves). A `not` saying more, a branch read
// loosely, and a `dependentSchemas` holding a schema could refuse a value of
// some kind the read does not follow: not exact. One written null is the
// keyword left out (docs/compilers/openapi.md#null-schema).
func logicKinds(loweringContext schemactx.Context, schema *schemaast.Schema, logic conditional) (kinds, partial kindSet, exact bool) {
	if schema.Logic == nil {
		return everyKindButNull, 0, true
	}
	keywords := schema.Logic
	if slices.ContainsFunc(keywords.DependentSchemas, written) {
		return everyKindButNull, 0, false
	}
	kinds, exact = everyKindButNull, true
	if written(keywords.Not) {
		refused, typed := typeOnlyKinds(loweringContext, keywords.Not)
		kinds, exact = kinds&^refused, typed
	}
	if written(keywords.If) {
		left, leftPartial := logic.leaves()
		kinds, partial, exact = kinds&left, kinds&leftPartial, exact && logic.then.exact && logic.otherwise.exact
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
	return conditionKinds{admitted: everyKindButNull}
}

// conditionRead returns what the walk's read of condition, the statement of an
// `if`, tells of each kind: unread (unreadCondition) where it is not settled,
// as none is and one on the cycle of the statement writing it is not
// (narrowCycleKinds). A loose read admits no kind whole, as it may claim more
// than the schema admits; a kind it leaves out it still admits none of.
func (walk *admissionWalk) conditionRead(condition *schemaast.NormalizedSchema) conditionKinds {
	read, settled := walk.store.read[condition]
	if !settled {
		return unreadCondition()
	}
	if read.loose {
		return conditionKinds{admitted: read.admits}
	}
	return conditionKinds{whole: read.admits &^ read.partial, admitted: read.admits}
}

// conditional is what the read of an `if` and of its branches tells: of each
// kind, what its condition admits (conditionKinds), and what its `then` and
// its `else` admit (branchRead).
type conditional struct {
	condition       conditionKinds
	then, otherwise branchRead
}

// conditionalRead returns what the walk's read of logic, the statements of an
// `if` and of its branches, tells (conditionRead, branchReadIn).
func (walk *admissionWalk) conditionalRead(logic logicEdges) conditional {
	return conditional{condition: walk.conditionRead(logic.condition), then: branchReadIn(walk.store, logic.then),
		otherwise: branchReadIn(walk.store, logic.otherwise)}
}

// leaves returns the kinds an `if` read as c leaves, and those of them it
// leaves in part (JSON Schema Core 2020-12 §10.2.2.1): a kind its condition
// admits whole goes to its `then` alone, one the condition admits none of to
// its `else` alone, each as that branch admits it, and any other to either, so
// admitted only in part.
func (c conditional) leaves() (kinds, partial kindSet) {
	toThen, toElse := c.condition.whole, everyKindButNull&^c.condition.admitted
	either := (c.condition.admitted &^ c.condition.whole) & (c.then.admits | c.otherwise.admits)
	kinds = toThen&c.then.admits | toElse&c.otherwise.admits | either
	return kinds, toThen&c.then.partial | toElse&c.otherwise.partial | either
}

// branchRead is what the read of an `if`'s `then` or `else` tells: the kinds
// it admits, those of them it admits only in part, and whether the read
// follows all it says.
type branchRead struct {
	admits, partial kindSet
	exact           bool
}

// branchReadIn returns what store holds of branch, an `if`'s `then` or `else`,
// as every position's kinds are read (admissionOf): every kind where it is not
// written, and where its read is not settled, as none is on the cycle of the
// statement writing it (narrowCycleKinds), some of each kind, not followed. A
// loose read admits no kind whole and is not followed either.
func branchReadIn(store *admissions, branch *schemaast.NormalizedSchema) branchRead {
	if branch == nil {
		return branchRead{admits: everyKindButNull, exact: true}
	}
	read, settled := store.read[branch]
	switch {
	case !settled:
		return branchRead{admits: everyKindButNull, partial: everyKindButNull}
	case read.loose:
		return branchRead{admits: read.admits, partial: read.admits}
	default:
		return branchRead{admits: read.admits, partial: read.partial, exact: true}
	}
}

// typeOnlyKinds returns the kinds the schema sub, a `not`'s, states through
// `type` alone, and false where it states anything else that could refuse a
// value: any key read beside `type` but a note, an identifier or an extension.
func typeOnlyKinds(loweringContext schemactx.Context, sub schemaast.Subschema) (kindSet, bool) {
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

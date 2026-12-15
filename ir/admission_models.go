// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"cmp"
	"slices"

	"github.com/dexpace/morphic/stronglyconnected"
)

// factNode is an immutable DAG node holding one component's own entries and
// distinct non-nil parent nodes. When a component contributes nothing and has
// one parent, combineFacts reuses that parent pointer directly so sparse
// chains allocate nothing per link.
type factNode[T any] struct {
	own     []T
	parents []*factNode[T]
}

// combineFacts builds a factNode combining own with distinct non-nil parent
// nodes, returning nil when empty and reusing a single parent when own is
// empty.
func combineFacts[T any](own []T, parentNodes []*factNode[T]) *factNode[T] {
	var unique []*factNode[T]
	switch {
	case len(parentNodes) == 1:
		unique = parentNodes
	case len(parentNodes) > 1:
		seen := make(map[*factNode[T]]bool, len(parentNodes))
		for _, parent := range parentNodes {
			if !seen[parent] {
				seen[parent] = true
				unique = append(unique, parent)
			}
		}
	}
	if len(own) == 0 {
		if len(unique) == 0 {
			return nil
		}
		if len(unique) == 1 {
			return unique[0]
		}
	}
	return &factNode[T]{own: own, parents: unique}
}

// visit calls callback for every item reachable from root, stopping early when
// callback returns false. Linear chains allocate nothing; branching DAGs visit
// each reachable node once.
func (root *factNode[T]) visit(callback func(T) bool) bool {
	if root == nil {
		return true
	}
	current := root
	for len(current.parents) <= 1 {
		for _, item := range current.own {
			if !callback(item) {
				return false
			}
		}
		if len(current.parents) == 0 {
			return true
		}
		current = current.parents[0]
	}
	return current.visitBranching(callback)
}

// visitBranching walks a branching factNode DAG iteratively, visiting each
// reachable node once and stopping early when callback returns false.
func (root *factNode[T]) visitBranching(callback func(T) bool) bool {
	seen := map[*factNode[T]]bool{root: true}
	stack := []*factNode[T]{root}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, item := range node.own {
			if !callback(item) {
				return false
			}
		}
		for _, parent := range node.parents {
			if !seen[parent] {
				seen[parent] = true
				stack = append(stack, parent)
			}
		}
	}
	return true
}

// modelCompositionFacts holds the SCC-memoized composition facts of one
// strongly connected component of models along ComposedOf (Base and Mixins
// through alias scalars).
type modelCompositionFacts struct {
	// unmodeled holds composed models carrying non-empty Unmodeled entries.
	unmodeled *factNode[TypeID]
	// aliases holds non-empty alias chains traversed on ComposedOf edges.
	aliases *factNode[*aliasChainFacts]
	// closures holds composed models declaring AdditionalProperties or a
	// non-unspecified Additional mode.
	closures *factNode[TypeID]
	// evaluatedAnswer caches the AdditionalClosedAfterComposition answer for
	// models in this component.
	evaluatedAnswer admissionAnswer
	// holdsUnion reports that a ComposedOf edge reaches a Union.
	holdsUnion bool
	// holdsMap reports that a ComposedOf edge reaches a MapT.
	holdsMap bool
	// hasUnreadAssertion reports that a composed model or alias chain keeps a
	// validation_only or degraded_lowering Unmodeled entry.
	hasUnreadAssertion bool
	// hasCatchAllValue reports that a composed model declares
	// AdditionalProperties with a non-nil Value.
	hasCatchAllValue bool
	// hasPatternCatchAll reports that a composed model declares
	// AdditionalProperties with a nil Value.
	hasPatternCatchAll bool
}

// modelFlatteningFacts holds the SCC-memoized flattening facts of one strongly
// connected component of models along Base, Implements, and Mixins through
// alias scalars.
type modelFlatteningFacts struct {
	// ownProperties holds properties declared directly by models in this SCC.
	ownProperties []*Property
	// ownIndex lazily indexes ownProperties by EffectiveWireName once a
	// component declares more than smallObject properties.
	ownIndex map[string][]*Property
	// parents holds distinct parent flattening SCCs.
	parents []*modelFlatteningFacts
	// chainRoot is the earliest component on this fork-free single-parent chain
	// (self when this component starts a chain). All ancestors beyond this chain
	// are reached through chainRoot.parents.
	chainRoot *modelFlatteningFacts
	// required holds all required wire names across this SCC and its parents.
	required *factNode[string]
	// unflattened holds non-model composition targets across this SCC and its
	// parents.
	unflattened *factNode[TypeID]
	// topologicalRank increases strictly in reverse topological close order, so
	// a component cannot reach one with a higher rank.
	topologicalRank int
	// hasChainChild reports that a first child has already inherited chainRoot.
	hasChainChild bool
}

// modelCompositionEdge returns model's edge target at index along ComposedOf
// (Base and Mixins) or flattening (Base, Implements, and Mixins).
func modelCompositionEdge(model *Model, index int, includeImplements bool) (TypeID, bool) {
	if includeImplements {
		return entry(model, index)
	}
	return composedPart(model, index)
}

// collectUnclosedModels discovers all models reachable from root not yet in
// closed and returns their local dense adjacency list for
// stronglyconnected.Components. Because closed is downward-closed under
// reachability, no component can straddle closed and unclosed models.
func collectUnclosedModels[T any](reader *ValueAdmissionReader, root TypeID, closed map[TypeID]*T,
	includeImplements bool) (nodes []TypeID, adjacency [][]int) {
	index := map[TypeID]int{root: 0}
	nodes = []TypeID{root}
	adjacency = [][]int{nil}
	for head := 0; head < len(nodes); head++ {
		model, _ := reader.nodeOf(nodes[head]).(*Model)
		var edges []int
		for edgeIndex := 0; ; edgeIndex++ {
			target, more := modelCompositionEdge(model, edgeIndex, includeImplements)
			if !more {
				break
			}
			if target == "" {
				continue
			}
			end, _ := reader.aliasChains.End(target)
			if _, isModel := reader.nodeOf(end).(*Model); !isModel {
				continue
			}
			if _, done := closed[end]; done {
				continue
			}
			neighbor, seen := index[end]
			if !seen {
				neighbor = len(nodes)
				index[end] = neighbor
				nodes = append(nodes, end)
				adjacency = append(adjacency, nil)
			}
			edges = append(edges, neighbor)
		}
		adjacency[head] = edges
	}
	return nodes, adjacency
}

// modelCompositionFactsOf returns the SCC-memoized composition facts of the
// model at id, closing its reachable unclosed components once for the reader's
// life.
func (reader *ValueAdmissionReader) modelCompositionFactsOf(id TypeID) *modelCompositionFacts {
	if facts, cached := reader.modelCompositions[id]; cached {
		return facts
	}
	nodes, adjacency := collectUnclosedModels(reader, id, reader.modelCompositions, false)
	for _, component := range stronglyconnected.Components(adjacency) {
		members := make([]TypeID, len(component))
		for i, vertex := range component {
			members[i] = nodes[vertex]
		}
		reader.closeCompositionComponent(members)
	}
	return reader.modelCompositions[id]
}

// recordUnique appends item to items once, lazily allocating seen.
func recordUnique[T comparable](items *[]T, seen *map[T]bool, item T) {
	if (*seen)[item] {
		return
	}
	if *seen == nil {
		*seen = map[T]bool{}
	}
	(*seen)[item] = true
	*items = append(*items, item)
}

// closeCompositionComponent builds and stores modelCompositionFacts for one
// closed strongly connected component of models along ComposedOf.
func (reader *ValueAdmissionReader) closeCompositionComponent(members []TypeID) {
	composition := &modelCompositionFacts{}
	var ownUnmodeled, ownClosures []TypeID
	var ownAliases []*aliasChainFacts
	var parentComponents []*modelCompositionFacts
	var parentSeen map[*modelCompositionFacts]bool
	for _, id := range members {
		model, _ := reader.nodeOf(id).(*Model)
		if len(model.Unmodeled) > 0 {
			ownUnmodeled = append(ownUnmodeled, id)
			composition.hasUnreadAssertion = composition.hasUnreadAssertion || model.Unmodeled.HasUnreadAssertion()
		}
		if model.AdditionalProperties != nil || model.Additional != AdditionalUnspecified {
			ownClosures = append(ownClosures, id)
		}
		if catchAll := model.AdditionalProperties; catchAll != nil {
			if catchAll.Value != nil {
				composition.hasCatchAllValue = true
			} else {
				composition.hasPatternCatchAll = true
			}
		}
		reader.readCompositionEdges(model, composition, &ownAliases, &parentComponents, &parentSeen)
	}
	mergeParentCompositions(composition, parentComponents, ownUnmodeled, ownClosures, ownAliases)
	composition.evaluatedAnswer = composition.computeEvaluatedAnswer()
	for _, id := range members {
		reader.modelCompositions[id] = composition
	}
}

// mergeParentCompositions propagates flags and combines DAG fact lists from
// parentComponents into composition.
func mergeParentCompositions(composition *modelCompositionFacts, parentComponents []*modelCompositionFacts,
	ownUnmodeled, ownClosures []TypeID, ownAliases []*aliasChainFacts) {
	var parentUnmodeled, parentClosures []*factNode[TypeID]
	var parentAliases []*factNode[*aliasChainFacts]
	for _, parent := range parentComponents {
		composition.holdsUnion = composition.holdsUnion || parent.holdsUnion
		composition.holdsMap = composition.holdsMap || parent.holdsMap
		composition.hasUnreadAssertion = composition.hasUnreadAssertion || parent.hasUnreadAssertion
		composition.hasCatchAllValue = composition.hasCatchAllValue || parent.hasCatchAllValue
		composition.hasPatternCatchAll = composition.hasPatternCatchAll || parent.hasPatternCatchAll
		if parent.unmodeled != nil {
			parentUnmodeled = append(parentUnmodeled, parent.unmodeled)
		}
		if parent.aliases != nil {
			parentAliases = append(parentAliases, parent.aliases)
		}
		if parent.closures != nil {
			parentClosures = append(parentClosures, parent.closures)
		}
	}
	composition.unmodeled = combineFacts(ownUnmodeled, parentUnmodeled)
	composition.aliases = combineFacts(ownAliases, parentAliases)
	composition.closures = combineFacts(ownClosures, parentClosures)
}

// readCompositionEdges records ComposedOf targets, alias chains, and closed
// parent composition SCCs for model.
func (reader *ValueAdmissionReader) readCompositionEdges(model *Model, composition *modelCompositionFacts,
	ownAliases *[]*aliasChainFacts, parentComponents *[]*modelCompositionFacts,
	parentSeen *map[*modelCompositionFacts]bool) {
	for edgeIndex := 0; ; edgeIndex++ {
		part, more := composedPart(model, edgeIndex)
		if !more {
			break
		}
		if part == "" {
			continue
		}
		chain, held := reader.chains.ValueFor(part)
		end, _ := reader.aliasChains.End(part)
		if held && end != part {
			composition.hasUnreadAssertion = composition.hasUnreadAssertion || chain.unreadAssertion
			if !chain.empty() {
				*ownAliases = append(*ownAliases, chain)
			}
		}
		switch targetNode := reader.nodeOf(end).(type) {
		case *Model:
			if parent := reader.modelCompositions[end]; parent != nil {
				recordUnique(parentComponents, parentSeen, parent)
			}
		case *Union:
			composition.holdsUnion = true
		case *MapT:
			composition.holdsMap = true
		case *Primitive, *Scalar, *Enum, *List, *Tuple, *Literal, *External, *Any:
			composition.hasUnreadAssertion = composition.hasUnreadAssertion || targetNode.Common().Unmodeled.HasUnreadAssertion()
		default:
		}
	}
}

// computeEvaluatedAnswer returns whether a member a model closed after
// composition declares none for is evaluated by its own composition. A
// catch-all with a value or a map evaluates and judges it itself (yes);
// patterns alone, an unread assertion, or a union may evaluate it (unknown);
// otherwise it is refused as unevaluated-only.
func (composition *modelCompositionFacts) computeEvaluatedAnswer() admissionAnswer {
	if composition.holdsMap || composition.hasCatchAllValue {
		return admitted()
	}
	if composition.holdsUnion || composition.hasUnreadAssertion || composition.hasPatternCatchAll {
		return undecided()
	}
	return admissionAnswer{admission: AdmitsNo, unevaluatedOnly: true}
}

// CompositionEvaluatesUndeclared reports whether id or its composition holds
// anything that may evaluate an undeclared member under
// [AdditionalClosedAfterComposition]: a catch-all, map, union, or kept
// validation-only or degraded-lowering entry on id, its alias chain, or any
// composed type. A nil or uninitialized reader returns false.
func (reader *ValueAdmissionReader) CompositionEvaluatesUndeclared(id TypeID) bool {
	if reader == nil || reader.lookup == nil {
		return false
	}
	if chain, held := reader.chains.ValueFor(id); held && chain.unreadAssertion {
		return true
	}
	end, cyclic := reader.aliasChains.End(id)
	if cyclic {
		return false
	}
	switch typeDef := reader.nodeOf(end).(type) {
	case *Union, *MapT:
		return true
	case *Model:
		return reader.modelCompositionFactsOf(end).evaluatedAnswer.admission != AdmitsNo
	case *Primitive, *Scalar, *Enum, *List, *Tuple, *Literal, *External, *Any:
		return typeDef.Common().Unmodeled.HasUnreadAssertion()
	default:
	}
	return false
}

// modelFlatteningFactsOf returns the SCC-memoized flattening facts of the
// model at id, closing its reachable unclosed components once for the reader's
// life.
func (reader *ValueAdmissionReader) modelFlatteningFactsOf(id TypeID) *modelFlatteningFacts {
	if facts, cached := reader.modelFlattenings[id]; cached {
		return facts
	}
	nodes, adjacency := collectUnclosedModels(reader, id, reader.modelFlattenings, true)
	for _, component := range stronglyconnected.Components(adjacency) {
		members := make([]TypeID, len(component))
		for i, vertex := range component {
			members[i] = nodes[vertex]
		}
		reader.closeFlatteningComponent(members)
	}
	return reader.modelFlattenings[id]
}

// closeFlatteningComponent builds and stores modelFlatteningFacts for one
// closed strongly connected component of models along Base, Implements, and
// Mixins.
func (reader *ValueAdmissionReader) closeFlatteningComponent(members []TypeID) {
	reader.nextFlatteningRank++
	flattening := &modelFlatteningFacts{topologicalRank: reader.nextFlatteningRank}
	var ownRequired []string
	var ownUnflattened []TypeID
	var unflattenedSeen map[TypeID]bool
	var parentSeen map[*modelFlatteningFacts]bool
	for _, id := range members {
		model, _ := reader.nodeOf(id).(*Model)
		for i := range model.Properties {
			property := &model.Properties[i]
			flattening.ownProperties = append(flattening.ownProperties, property)
			if property.Required {
				ownRequired = append(ownRequired, property.EffectiveWireName())
			}
		}
		ownRequired = append(ownRequired, model.Requires...)
		reader.readFlatteningEdges(model, flattening, &ownUnflattened, &unflattenedSeen, &parentSeen)
	}
	reader.finishFlatteningComponent(flattening, members, ownRequired, ownUnflattened)
}

// readFlatteningEdges records unflattened non-model targets and distinct
// closed parent flattening SCCs for model.
func (reader *ValueAdmissionReader) readFlatteningEdges(model *Model, flattening *modelFlatteningFacts,
	ownUnflattened *[]TypeID, unflattenedSeen *map[TypeID]bool, parentSeen *map[*modelFlatteningFacts]bool) {
	for edgeIndex := 0; ; edgeIndex++ {
		target, more := entry(model, edgeIndex)
		if !more {
			break
		}
		if target == "" {
			continue
		}
		end, _ := reader.aliasChains.End(target)
		if _, isModel := reader.nodeOf(end).(*Model); !isModel {
			recordUnique(ownUnflattened, unflattenedSeen, target)
			continue
		}
		if parent := reader.modelFlattenings[end]; parent != nil {
			recordUnique(&flattening.parents, parentSeen, parent)
		}
	}
}

// finishFlatteningComponent assigns chainRoot, combines parent DAG nodes,
// records property declaration ranks and chain declarers, and maps members to
// flattening.
func (reader *ValueAdmissionReader) finishFlatteningComponent(flattening *modelFlatteningFacts, members []TypeID,
	ownRequired []string, ownUnflattened []TypeID) {
	if len(flattening.parents) == 1 && !flattening.parents[0].hasChainChild {
		flattening.parents[0].hasChainChild = true
		flattening.chainRoot = flattening.parents[0].chainRoot
	} else {
		flattening.chainRoot = flattening
	}
	var parentRequired []*factNode[string]
	var parentUnflattened []*factNode[TypeID]
	for _, parent := range flattening.parents {
		if parent.required != nil {
			parentRequired = append(parentRequired, parent.required)
		}
		if parent.unflattened != nil {
			parentUnflattened = append(parentUnflattened, parent.unflattened)
		}
	}
	flattening.required = combineFacts(ownRequired, parentRequired)
	flattening.unflattened = combineFacts(ownUnflattened, parentUnflattened)
	for _, property := range flattening.ownProperties {
		name := property.EffectiveWireName()
		if _, known := reader.propertyMinRank[name]; !known {
			reader.propertyMinRank[name] = flattening.topologicalRank
		}
		chainKey := memberDeclarationKey{flattening: flattening.chainRoot, name: name}
		declarers := reader.chainPropertyDeclarers[chainKey]
		if len(declarers) == 0 || declarers[len(declarers)-1] != flattening {
			reader.chainPropertyDeclarers[chainKey] = append(declarers, flattening)
		}
	}
	for _, id := range members {
		reader.modelFlattenings[id] = flattening
	}
}

// ownDeclarationsOf returns the properties declared directly by models in
// flattening whose EffectiveWireName equals name.
func (flattening *modelFlatteningFacts) ownDeclarationsOf(name string) []*Property {
	if len(flattening.ownProperties) <= smallObject {
		var matched []*Property
		for _, property := range flattening.ownProperties {
			if property.EffectiveWireName() == name {
				matched = append(matched, property)
			}
		}
		return matched
	}
	if flattening.ownIndex == nil {
		flattening.ownIndex = make(map[string][]*Property, len(flattening.ownProperties))
		for _, property := range flattening.ownProperties {
			wire := property.EffectiveWireName()
			flattening.ownIndex[wire] = append(flattening.ownIndex[wire], property)
		}
	}
	return flattening.ownIndex[name]
}

// maxMemberDeclarationCache caps the number of (component, wire name) entries
// retained in ValueAdmissionReader.memberDeclarations so repeated queries over
// distinct DAG nodes and names stay bounded in memory.
const maxMemberDeclarationCache = 4096

// memberDeclarationKey keys memoized property declarations for one flattening
// component and one member wire name.
type memberDeclarationKey struct {
	flattening *modelFlatteningFacts
	name       string
}

// memberWalkStep is one frame of the iterative post-order walk computing
// memberDeclarations.
type memberWalkStep struct {
	node *modelFlatteningFacts
	next int
}

// memberDeclarationEntry pairs one flattening component with its computed
// declarations during a walkMemberDeclarations traversal.
type memberDeclarationEntry struct {
	node         *modelFlatteningFacts
	declarations *factNode[*Property]
}

// memberDeclarationsOf returns the declarations of wire name across flattening
// and all its flattening ancestors, memoized per (component, name) up to
// maxMemberDeclarationCache. It returns ok false when call runs out of
// judgments during an uncached walk.
func (reader *ValueAdmissionReader) memberDeclarationsOf(call *admissionCall,
	flattening *modelFlatteningFacts, name string) (*factNode[*Property], bool) {
	minRank := reader.propertyMinRank[name]
	if minRank == 0 {
		return nil, true
	}
	if declarations, direct, ok := reader.directMemberDeclarations(call, flattening, name, minRank); direct || !ok {
		return declarations, ok
	}
	return reader.walkMemberDeclarations(call, flattening, name, minRank)
}

// directMemberDeclarations resolves declarations of name for flattening in O(1)
// when flattening is pruned by minRank, has no ancestors above its chain that
// can declare name, or is already cached in memberDeclarations.
func (reader *ValueAdmissionReader) directMemberDeclarations(call *admissionCall,
	flattening *modelFlatteningFacts, name string, minRank int) (declarations *factNode[*Property], direct, ok bool) {
	if flattening.topologicalRank < minRank {
		return nil, true, true
	}
	if len(flattening.chainRoot.parents) == 0 || flattening.chainRoot.topologicalRank <= minRank {
		declarations, ok = reader.chainDeclarationsOf(call, flattening, name)
		return declarations, true, ok
	}
	if cached, found := reader.memberDeclarations[memberDeclarationKey{flattening: flattening, name: name}]; found {
		return cached, true, true
	}
	return nil, false, true
}

// chainDeclarersUpTo returns the components on flattening's chain declaring
// name with topologicalRank at most flattening.topologicalRank.
func (reader *ValueAdmissionReader) chainDeclarersUpTo(flattening *modelFlatteningFacts, name string) []*modelFlatteningFacts {
	declarers := reader.chainPropertyDeclarers[memberDeclarationKey{flattening: flattening.chainRoot, name: name}]
	count, _ := slices.BinarySearchFunc(declarers, flattening.topologicalRank+1, func(declarer *modelFlatteningFacts, limit int) int {
		return cmp.Compare(declarer.topologicalRank, limit)
	})
	return declarers[:count]
}

// collectChainProperties returns all properties named name declared by
// declarers, charging each override component against call when multiple
// components on one chain declare name.
func collectChainProperties(call *admissionCall, declarers []*modelFlatteningFacts, name string) ([]*Property, bool) {
	switch len(declarers) {
	case 0:
		return nil, true
	case 1:
		return declarers[0].ownDeclarationsOf(name), true
	default:
		var matched []*Property
		for _, declarer := range declarers {
			if !call.take() {
				return nil, false
			}
			matched = append(matched, declarer.ownDeclarationsOf(name)...)
		}
		return matched, true
	}
}

// chainDeclarationsOf returns a factNode holding declarations of name from
// flattening's chain up to flattening.topologicalRank.
func (reader *ValueAdmissionReader) chainDeclarationsOf(call *admissionCall,
	flattening *modelFlatteningFacts, name string) (*factNode[*Property], bool) {
	declarers := reader.chainDeclarersUpTo(flattening, name)
	if len(declarers) == 1 {
		return reader.ownDeclarationNode(declarers[0], name), true
	}
	matched, ok := collectChainProperties(call, declarers, name)
	if !ok || len(matched) == 0 {
		return nil, ok
	}
	return &factNode[*Property]{own: matched}, true
}

// ownDeclarationNode returns and caches a leaf factNode for a property declared
// directly by owner.
func (reader *ValueAdmissionReader) ownDeclarationNode(owner *modelFlatteningFacts, name string) *factNode[*Property] {
	key := memberDeclarationKey{flattening: owner, name: name}
	if declarations, cached := reader.memberDeclarations[key]; cached {
		return declarations
	}
	declarations := &factNode[*Property]{own: owner.ownDeclarationsOf(name)}
	reader.cacheMemberDeclarations(key, declarations)
	return declarations
}

// cacheMemberDeclarations stores declarations under key when the cache has room
// below maxMemberDeclarationCache.
func (reader *ValueAdmissionReader) cacheMemberDeclarations(key memberDeclarationKey, declarations *factNode[*Property]) {
	if len(reader.memberDeclarations) < maxMemberDeclarationCache {
		reader.memberDeclarations[key] = declarations
	}
}

// walkMemberDeclarations computes memberDeclarations for flattening and its
// uncached flattening ancestors in iterative post-order, charging each parent
// edge visited against call and committing entries to reader.memberDeclarations
// only when the walk completes within budget.
func (reader *ValueAdmissionReader) walkMemberDeclarations(call *admissionCall,
	flattening *modelFlatteningFacts, name string, minRank int) (*factNode[*Property], bool) {
	resolved := map[*modelFlatteningFacts]*factNode[*Property]{}
	pushed := map[*modelFlatteningFacts]bool{flattening: true}
	var computed []memberDeclarationEntry
	stack := []memberWalkStep{{node: flattening}}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		parents := top.node.chainRoot.parents
		if top.next < len(parents) {
			parent := parents[top.next]
			top.next++
			var ok bool
			stack, ok = reader.stepMemberWalkParent(call, parent, name, minRank, pushed, resolved, stack)
			if !ok {
				return nil, false
			}
			continue
		}
		node := top.node
		stack = stack[:len(stack)-1]
		declarations, ok := reader.finishMemberWalkNode(call, node, parents, name, resolved)
		if !ok {
			return nil, false
		}
		resolved[node] = declarations
		computed = append(computed, memberDeclarationEntry{node: node, declarations: declarations})
	}
	for _, entry := range computed {
		reader.cacheMemberDeclarations(memberDeclarationKey{flattening: entry.node, name: name}, entry.declarations)
	}
	return resolved[flattening], true
}

// stepMemberWalkParent advances a member-declaration walk to one parent of a
// chain root, resolving it directly when possible or pushing it onto stack.
func (reader *ValueAdmissionReader) stepMemberWalkParent(call *admissionCall, parent *modelFlatteningFacts,
	name string, minRank int, pushed map[*modelFlatteningFacts]bool,
	resolved map[*modelFlatteningFacts]*factNode[*Property], stack []memberWalkStep) ([]memberWalkStep, bool) {
	if !call.take() {
		return nil, false
	}
	if pushed[parent] {
		return stack, true
	}
	declarations, direct, ok := reader.directMemberDeclarations(call, parent, name, minRank)
	if !ok {
		return nil, false
	}
	pushed[parent] = true
	if direct {
		resolved[parent] = declarations
		return stack, true
	}
	return append(stack, memberWalkStep{node: parent}), true
}

// finishMemberWalkNode combines a completed node's chain declarations with its
// chain root's already-resolved parent declarations.
func (reader *ValueAdmissionReader) finishMemberWalkNode(call *admissionCall, node *modelFlatteningFacts,
	parents []*modelFlatteningFacts, name string,
	resolved map[*modelFlatteningFacts]*factNode[*Property]) (*factNode[*Property], bool) {
	own, ok := collectChainProperties(call, reader.chainDeclarersUpTo(node, name), name)
	if !ok {
		return nil, false
	}
	var parentDeclarations []*factNode[*Property]
	for _, parent := range parents {
		if declarations := resolved[parent]; declarations != nil {
			parentDeclarations = append(parentDeclarations, declarations)
		}
	}
	return combineFacts(own, parentDeclarations), true
}

// modelAnswer is what the model at id decides of value itself, judged as JSON
// Schema judges its composition, and its edges, the composition entries naming
// no model, each of which must admit value too.
func (call *admissionCall) modelAnswer(id TypeID, value *Value, depth int) (admissionAnswer, []admissionEdge) {
	if value.Kind != ValueObject {
		return kindRefused(call.reader.nodeOf(id)), nil
	}
	reader := call.reader
	composition := reader.modelCompositionFactsOf(id)
	flattening := reader.modelFlatteningFactsOf(id)
	judged := constraintsAnswer(reader.propertyCounts.Of(id), value, depth, reader.patterns, &call.judgmentsLeft)
	var ok bool
	if judged, ok = call.compositionHeaderAnswer(composition, value, depth, judged); !ok {
		return undecided(), nil
	}
	members := objectMembers{value: value}
	judged = judged.and(requiredAnswer(flattening.required, &members, &call.judgmentsLeft))
	if call.judgmentsLeft < 0 {
		return undecided(), nil
	}
	if judged, ok = call.objectMembersAnswer(id, composition, flattening, &members, depth, judged); !ok {
		return undecided(), nil
	}
	edges, ok := call.unflattenedEdges(flattening.unflattened)
	if !ok {
		return undecided(), nil
	}
	return judged, edges
}

// compositionHeaderAnswer judges value against a model composition's unmodeled
// entries and composed alias chains, charging each visited entry against call.
func (call *admissionCall) compositionHeaderAnswer(composition *modelCompositionFacts,
	value *Value, depth int, judged admissionAnswer) (admissionAnswer, bool) {
	reader := call.reader
	if !composition.unmodeled.visit(func(model TypeID) bool {
		if !call.take() {
			return false
		}
		judged = judged.and(keptEntryAnswer(reader.nodeOf(model).Common().Unmodeled, reader.sourceFormats, value))
		return true
	}) {
		return undecided(), false
	}
	if !composition.aliases.visit(func(chain *aliasChainFacts) bool {
		if !call.take() {
			return false
		}
		judged = judged.and(chain.judge(reader, value, depth, &call.judgmentsLeft))
		return call.judgmentsLeft >= 0
	}) {
		return undecided(), false
	}
	return judged, true
}

// unflattenedEdges turns the distinct non-model composition targets reachable
// from unflattened into admission edges, charging each target against call.
func (call *admissionCall) unflattenedEdges(unflattened *factNode[TypeID]) ([]admissionEdge, bool) {
	if unflattened == nil {
		return nil, true
	}
	var edges []admissionEdge
	var seen map[TypeID]bool
	if len(unflattened.parents) > 0 {
		seen = map[TypeID]bool{}
	}
	if !unflattened.visit(func(target TypeID) bool {
		if !call.take() {
			return false
		}
		if seen != nil {
			if seen[target] {
				return true
			}
			seen[target] = true
		}
		edges = append(edges, admissionEdge{ref: TypeRef{Target: target}})
		return true
	}) {
		return nil, false
	}
	return edges, true
}

// requiredAnswer refuses an object, whose members are members, missing one
// of required, charging each checked name against judgmentsLeft when non-nil.
func requiredAnswer(required *factNode[string], members *objectMembers, judgmentsLeft *int) admissionAnswer {
	missing := false
	if !required.visit(func(name string) bool {
		if !spendJudgments(judgmentsLeft, 1) {
			return false
		}
		if !members.holds(name) {
			missing = true
			return false
		}
		return true
	}) {
		if missing {
			return refused()
		}
		return undecided()
	}
	return admitted()
}

// smallObject is the threshold shared by objectMembers (linear scan vs name
// set), modelFlatteningFacts.ownDeclarationsOf (linear scan vs ownIndex), and
// modelAnswer (per-field declaration lookup vs single ancestor walk).
const smallObject = 8

// objectMembers answers whether an object value holds a member of a name: a
// small object by a scan of its members, a larger one by a set of their names
// read at its first question.
type objectMembers struct {
	value *Value
	names map[string]bool
}

// holds reports whether the object holds a member named name.
func (members *objectMembers) holds(name string) bool {
	if len(members.value.Object) <= smallObject {
		return slices.ContainsFunc(members.value.Object, func(field Field) bool { return field.Name == name })
	}
	if members.names == nil {
		members.names = make(map[string]bool, len(members.value.Object))
		for i := range members.value.Object {
			members.names[members.value.Object[i].Name] = true
		}
	}
	return members.names[name]
}

// objectMembersAnswer judges every member of members.value against flattening's
// declarations and composition's closures. Objects larger than smallObject
// collect matching declarations in a single walk over flattening's ancestors
// instead of walking per field.
func (call *admissionCall) objectMembersAnswer(id TypeID, composition *modelCompositionFacts,
	flattening *modelFlatteningFacts, members *objectMembers, depth int, judged admissionAnswer) (admissionAnswer, bool) {
	fields := members.value.Object
	if len(fields) > smallObject {
		return call.largeObjectMembersAnswer(id, composition, flattening, members, depth, judged)
	}
	for i := range fields {
		judged = judged.and(call.memberAnswer(id, composition, flattening, &fields[i], depth))
		if call.judgmentsLeft < 0 {
			return undecided(), false
		}
	}
	return judged, true
}

// largeObjectMembersAnswer judges every member of members.value (larger than
// smallObject) by collecting matching declarations across flattening's
// ancestors in a single budgeted walk before checking values and closures.
func (call *admissionCall) largeObjectMembersAnswer(id TypeID, composition *modelCompositionFacts,
	flattening *modelFlatteningFacts, members *objectMembers, depth int, judged admissionAnswer) (admissionAnswer, bool) {
	declared, ok := call.collectObjectDeclarations(flattening, members)
	if !ok {
		return undecided(), false
	}
	fields := members.value.Object
	for i := range fields {
		field := &fields[i]
		if !call.take() {
			return undecided(), false
		}
		for _, property := range declared[field.Name] {
			if !call.take() {
				return undecided(), false
			}
			judged = judged.and(call.declarationAnswer(property, &field.Value, depth))
			if call.judgmentsLeft < 0 {
				return undecided(), false
			}
		}
	}
	if !composition.closures.visit(func(closureModel TypeID) bool {
		closureJudged, ok := call.largeObjectClosureAnswer(id, closureModel, members, declared, depth)
		if !ok {
			return false
		}
		judged = judged.and(closureJudged)
		return true
	}) {
		return undecided(), false
	}
	return judged, true
}

// largeObjectClosureAnswer judges every member of members.value undeclared in
// closureModel's flattening against closureModel's closure, reusing declared
// when closureModel == id and collecting closureModel's declared names in a
// single walk otherwise.
func (call *admissionCall) largeObjectClosureAnswer(id, closureModel TypeID, members *objectMembers,
	declared map[string][]*Property, depth int) (admissionAnswer, bool) {
	closureDeclared := declared
	if closureModel != id {
		closureDeclared = nil
		if len(declared) > 0 {
			var ok bool
			closureDeclared, ok = call.collectObjectDeclarations(call.reader.modelFlatteningFactsOf(closureModel), members)
			if !ok {
				return undecided(), false
			}
		}
	}
	judged := admitted()
	fields := members.value.Object
	for i := range fields {
		field := &fields[i]
		if len(closureDeclared[field.Name]) > 0 {
			continue
		}
		if !call.take() {
			return undecided(), false
		}
		judged = judged.and(call.closureAnswer(closureModel, field, depth))
		if call.judgmentsLeft < 0 {
			return undecided(), false
		}
	}
	return judged, true
}

// collectObjectDeclarations walks flattening and its reachable ancestor
// components once, collecting every own property whose wire name appears in
// members and charging each visited component and checked property against
// call.
func (call *admissionCall) collectObjectDeclarations(flattening *modelFlatteningFacts,
	members *objectMembers) (map[string][]*Property, bool) {
	var declared map[string][]*Property
	walk := func(component *modelFlatteningFacts) bool {
		if !call.take() {
			return false
		}
		if len(component.ownProperties) == 0 {
			return true
		}
		return collectComponentDeclarations(call, component, members, &declared)
	}
	if !visitFlatteningComponents(flattening, walk) {
		return nil, false
	}
	return declared, true
}

// visitFlatteningComponents calls visit once for root and every reachable
// ancestor component, stopping early when visit returns false. Linear chains
// allocate nothing; branching DAGs track visited components in a set.
func visitFlatteningComponents(root *modelFlatteningFacts, visit func(*modelFlatteningFacts) bool) bool {
	current := root
	for len(current.parents) <= 1 {
		if !visit(current) {
			return false
		}
		if len(current.parents) == 0 {
			return true
		}
		current = current.parents[0]
	}
	seen := map[*modelFlatteningFacts]bool{current: true}
	stack := []*modelFlatteningFacts{current}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !visit(node) {
			return false
		}
		for _, parent := range node.parents {
			if !seen[parent] {
				seen[parent] = true
				stack = append(stack, parent)
			}
		}
	}
	return true
}

// collectComponentDeclarations appends every own property of component whose
// wire name appears in members to declared, scanning whichever of component's
// ownProperties or members's fields is smaller, charging each check against
// call.
func collectComponentDeclarations(call *admissionCall, component *modelFlatteningFacts,
	members *objectMembers, declared *map[string][]*Property) bool {
	if len(component.ownProperties) > len(members.value.Object) {
		return collectIndexedDeclarations(call, component, members.value.Object, declared)
	}
	for _, property := range component.ownProperties {
		if !call.take() {
			return false
		}
		wire := property.EffectiveWireName()
		if members.holds(wire) {
			if *declared == nil {
				*declared = map[string][]*Property{}
			}
			(*declared)[wire] = append((*declared)[wire], property)
		}
	}
	return true
}

// collectIndexedDeclarations matches each distinct member name in fields
// against component's own property index, charging each field checked against
// call.
func collectIndexedDeclarations(call *admissionCall, component *modelFlatteningFacts,
	fields []Field, declared *map[string][]*Property) bool {
	seen := make(map[string]bool, len(fields))
	for i := range fields {
		if !call.take() {
			return false
		}
		name := fields[i].Name
		if seen[name] {
			continue
		}
		seen[name] = true
		if own := component.ownDeclarationsOf(name); len(own) > 0 {
			if *declared == nil {
				*declared = map[string][]*Property{}
			}
			(*declared)[name] = append((*declared)[name], own...)
		}
	}
	return true
}

// memberAnswer judges one member of an object a model judges: against every
// declaration of it, and against the closure of each model of the composition
// whose own flattening declares none, charging each check against the judgment
// budget.
func (call *admissionCall) memberAnswer(id TypeID, composition *modelCompositionFacts, flattening *modelFlatteningFacts,
	field *Field, depth int) admissionAnswer {
	if !call.take() {
		return undecided()
	}
	judged := admitted()
	declarations, ok := call.reader.memberDeclarationsOf(call, flattening, field.Name)
	if !ok {
		return undecided()
	}
	if !declarations.visit(func(property *Property) bool {
		if !call.take() {
			return false
		}
		judged = judged.and(call.declarationAnswer(property, &field.Value, depth))
		return call.judgmentsLeft >= 0
	}) {
		return undecided()
	}
	if !composition.closures.visit(func(closureModel TypeID) bool {
		if declarations != nil && closureModel == id {
			return true
		}
		if !call.take() {
			return false
		}
		closureDeclarations, ok := call.reader.memberDeclarationsOf(call, call.reader.modelFlatteningFactsOf(closureModel), field.Name)
		if !ok {
			return false
		}
		if closureDeclarations == nil {
			judged = judged.and(call.closureAnswer(closureModel, field, depth))
		}
		return call.judgmentsLeft >= 0
	}) {
		return undecided()
	}
	return judged
}

// declarationAnswer judges a member's value against one declaration of it: its
// type, and its own bounds, encoding and kept Unmodeled entries.
func (call *admissionCall) declarationAnswer(property *Property, value *Value, depth int) admissionAnswer {
	sourceFormats := call.reader.sourceFormats
	judged := call.judgeRef(property.Type, value, depth+1)
	judged = judged.and(constraintsAnswer(property.Constraints, value, depth+1, call.reader.patterns, &call.judgmentsLeft))
	if property.Encoding.Encodes() {
		judged = judged.and(askEncoding(sourceFormats, property.Encoding, value))
	}
	return judged.and(keptEntryAnswer(property.Unmodeled, sourceFormats, value))
}

// closureAnswer judges a member the model at id's own flattening declares
// none for by that model's closure. A pattern catch-all answers unknown, as a
// pattern might match the name.
func (call *admissionCall) closureAnswer(id TypeID, field *Field, depth int) admissionAnswer {
	model, _ := call.reader.nodeOf(id).(*Model)
	catchAll := model.AdditionalProperties
	switch {
	case catchAll != nil && len(catchAll.Patterns) > 0:
		return undecided()
	case catchAll != nil && catchAll.Value != nil:
		return call.keyAnswer(catchAll.Key, field.Name, depth).and(call.judgeRef(*catchAll.Value, &field.Value, depth+1))
	}
	switch model.Additional {
	case AdditionalClosed:
		return refused()
	case AdditionalClosedAfterComposition:
		return call.reader.modelCompositionFactsOf(id).evaluatedAnswer
	case AdditionalUnspecified:
		return admitted()
	default:
		return undecided()
	}
}

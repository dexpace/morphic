// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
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
	// evaluatedAnswer caches the AdditionalClosedAfterComposition verdict for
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
	// required holds all required wire names across this SCC and its parents.
	required *factNode[string]
	// unflattened holds non-model composition targets across this SCC and its
	// parents.
	unflattened *factNode[TypeID]
	// topologicalRank increases strictly in reverse topological close order, so
	// a component cannot reach one with a higher rank.
	topologicalRank int
	// chainID identifies a fork-free single-parent chain for O(1) reachability
	// along single-inheritance hierarchies.
	chainID int
	// hasChainChild reports that a first child has already inherited chainID.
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
			composition.hasUnreadAssertion = composition.hasUnreadAssertion || keepsUnreadAssertion(model.Unmodeled)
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
		switch reader.nodeOf(end).(type) {
		case *Model:
			if parent := reader.modelCompositions[end]; parent != nil {
				recordUnique(parentComponents, parentSeen, parent)
			}
		case *Union:
			composition.holdsUnion = true
		case *MapT:
			composition.holdsMap = true
		case *Primitive, *Scalar, *Enum, *List, *Tuple, *Literal, *External, *Any:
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

// finishFlatteningComponent assigns chainID, combines parent DAG nodes,
// registers own property owners, and maps members to flattening.
func (reader *ValueAdmissionReader) finishFlatteningComponent(flattening *modelFlatteningFacts, members []TypeID,
	ownRequired []string, ownUnflattened []TypeID) {
	if len(flattening.parents) == 1 && !flattening.parents[0].hasChainChild {
		flattening.parents[0].hasChainChild = true
		flattening.chainID = flattening.parents[0].chainID
	} else {
		reader.nextChainID++
		flattening.chainID = reader.nextChainID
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
		owner, known := reader.propertyDeclarationOwner[name]
		switch {
		case !known:
			reader.propertyDeclarationOwner[name] = flattening
		case owner != flattening:
			reader.propertyDeclarationOwner[name] = nil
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

// memberDeclarationsOf returns the declarations of wire name across flattening
// and all its flattening ancestors, memoized per (component, name).
func (reader *ValueAdmissionReader) memberDeclarationsOf(flattening *modelFlatteningFacts, name string) *factNode[*Property] {
	owner, known := reader.propertyDeclarationOwner[name]
	if !known {
		return nil
	}
	if owner == flattening {
		return reader.ownDeclarationNode(flattening, name)
	}
	if owner != nil {
		if flattening.topologicalRank < owner.topologicalRank {
			return nil
		}
		if flattening.chainID == owner.chainID {
			return reader.ownDeclarationNode(owner, name)
		}
	}
	key := memberDeclarationKey{flattening: flattening, name: name}
	if declarations, cached := reader.memberDeclarations[key]; cached {
		return declarations
	}
	return reader.walkMemberDeclarations(flattening, name)
}

// ownDeclarationNode returns and caches a leaf factNode for a property owned
// uniquely by owner.
func (reader *ValueAdmissionReader) ownDeclarationNode(owner *modelFlatteningFacts, name string) *factNode[*Property] {
	key := memberDeclarationKey{flattening: owner, name: name}
	if declarations, cached := reader.memberDeclarations[key]; cached {
		return declarations
	}
	declarations := &factNode[*Property]{own: owner.ownDeclarationsOf(name)}
	reader.memberDeclarations[key] = declarations
	return declarations
}

// walkMemberDeclarations computes and caches memberDeclarations for flattening
// and its uncached flattening ancestors in iterative post-order.
func (reader *ValueAdmissionReader) walkMemberDeclarations(flattening *modelFlatteningFacts, name string) *factNode[*Property] {
	stack := []memberWalkStep{{node: flattening}}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if top.next < len(top.node.parents) {
			parent := top.node.parents[top.next]
			top.next++
			if _, cached := reader.memberDeclarations[memberDeclarationKey{flattening: parent, name: name}]; !cached {
				stack = append(stack, memberWalkStep{node: parent})
			}
			continue
		}
		node := top.node
		stack = stack[:len(stack)-1]
		var parentDeclarations []*factNode[*Property]
		for _, parent := range node.parents {
			if declarations := reader.memberDeclarations[memberDeclarationKey{flattening: parent, name: name}]; declarations != nil {
				parentDeclarations = append(parentDeclarations, declarations)
			}
		}
		reader.memberDeclarations[memberDeclarationKey{flattening: node, name: name}] = combineFacts(node.ownDeclarationsOf(name), parentDeclarations)
	}
	return reader.memberDeclarations[memberDeclarationKey{flattening: flattening, name: name}]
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
	composition.unmodeled.visit(func(model TypeID) bool {
		judged = judged.and(keptEntryAnswer(reader.nodeOf(model).Common().Unmodeled, reader.sourceFormats, value))
		return true
	})
	composition.aliases.visit(func(chain *aliasChainFacts) bool {
		judged = judged.and(chain.judge(reader, value, depth, &call.judgmentsLeft))
		return true
	})
	judged = judged.and(requiredAnswer(flattening.required, &objectMembers{value: value}))
	for i := range value.Object {
		judged = judged.and(call.memberAnswer(id, composition, flattening, &value.Object[i], depth))
		if call.judgmentsLeft < 0 {
			return undecided(), nil
		}
	}
	return judged, unflattenedEdges(flattening.unflattened)
}

// unflattenedEdges turns the distinct non-model composition targets reachable
// from unflattened into admission edges.
func unflattenedEdges(unflattened *factNode[TypeID]) []admissionEdge {
	if unflattened == nil {
		return nil
	}
	var edges []admissionEdge
	var seen map[TypeID]bool
	if len(unflattened.parents) > 0 {
		seen = map[TypeID]bool{}
	}
	unflattened.visit(func(target TypeID) bool {
		if seen != nil {
			if seen[target] {
				return true
			}
			seen[target] = true
		}
		edges = append(edges, admissionEdge{ref: TypeRef{Target: target}})
		return true
	})
	return edges
}

// requiredAnswer refuses an object, whose members are members, missing one
// of required.
func requiredAnswer(required *factNode[string], members *objectMembers) admissionAnswer {
	if required.visit(func(name string) bool { return members.holds(name) }) {
		return admitted()
	}
	return refused()
}

// smallObject is the most members an objectMembers scans for a name before
// it reads them into a set.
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

// memberAnswer judges one member of an object a model judges: against every
// declaration of it, and against the closure of each model of the composition
// whose own flattening declares none, charging each check against the judgment
// budget.
func (call *admissionCall) memberAnswer(id TypeID, composition *modelCompositionFacts, flattening *modelFlatteningFacts,
	field *Field, depth int) admissionAnswer {
	judged := admitted()
	declarations := call.reader.memberDeclarationsOf(flattening, field.Name)
	if !declarations.visit(func(property *Property) bool {
		if !call.take() {
			return false
		}
		judged = judged.and(call.declarationAnswer(property, &field.Value, depth))
		return true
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
		if call.reader.memberDeclarationsOf(call.reader.modelFlatteningFactsOf(closureModel), field.Name) == nil {
			judged = judged.and(call.closureAnswer(closureModel, field, depth))
		}
		return true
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

// keepsUnreadAssertion reports whether unmodeled keeps an Unmodeled entry
// validating what the IR does not model, or a degraded one, which ir reads no
// further.
func keepsUnreadAssertion(unmodeled Unmodeled) bool {
	for _, entry := range unmodeled {
		if entry.Reason == ReasonValidationOnly || entry.Reason == ReasonDegradedLowering {
			return true
		}
	}
	return false
}

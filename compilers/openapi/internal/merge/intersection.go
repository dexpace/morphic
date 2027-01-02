// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"reflect"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// builder builds the node the members at one position intersect in
// (docs/compilers/openapi.md#allof-redeclared-property): the chosen member's node
// holding what each member intersecting it adds, its members built the same way a
// level down. A dry run mints and reports nothing, so a fold learns whether
// every position builds before it registers a node; failed says one did not.
type builder struct {
	reports      *foldReports
	fieldPointer jsontext.Pointer
	assembled    []jsontext.Pointer
	dry          bool
	failed       bool
}

// mint registers node at pointer, its parts carried where partPointers says and
// placed as the field is (builder.assembled; FieldDeclarationContext.SynthesizeType), or
// in a dry run names nothing.
func (b *builder) mint(pointer jsontext.Pointer, node ir.TypeDef, partPointers []jsontext.Pointer) ir.TypeID {
	if b.dry {
		return ""
	}
	return b.reports.merger.Context.SynthesizeType(pointer, node, partPointers, b.assembled)
}

// intersectionNode returns the node base and partners, members that intersect it, rest on:
// base's own where no partner adds anything, and otherwise one minted at
// pointer, built from the node each represents (registry.view). A literal among
// them is the node, since it is within each; a literal intersects only one node, so
// it is built beside one partner alone.
func (b *builder) intersectionNode(base member, partners []member, pointer jsontext.Pointer, depth int) ir.TypeID {
	if len(partners) == 0 {
		return base.ref.Target
	}
	all := append([]member{base}, partners...)
	nodes, written := make([]ir.TypeDef, len(all)), make([]ir.Provenance, len(all))
	registry := b.reports.merger.registryReader()
	for index, current := range all {
		typeDef, ok := registry.lookup(current.ref.Target)
		if !ok {
			b.failed = true
			return base.ref.Target
		}
		nodes[index], written[index] = typeDef, typeDef.Common().Provenance
	}
	stop := registry.sharedAlias(nodes...)
	for index, typeDef := range nodes {
		nodes[index] = registry.view(typeDef, stop)
	}
	if index := slices.IndexFunc(nodes, isLiteral); index > 0 {
		all[0], all[index], nodes[0], nodes[index] = all[index], all[0], nodes[index], nodes[0]
	}
	if _, bare := nodes[0].(*ir.Primitive); bare && len(nodes) == 2 {
		// A bare kind intersects only an alias keeping a format (formatIntersectionKind),
		// which the node is built from.
		all[0], all[1], nodes[0], nodes[1] = all[1], all[0], nodes[1], nodes[0]
	}
	built, ok := b.build(all, nodes, pointer, depth)
	if !ok {
		b.failed = true
		return base.ref.Target
	}
	built = b.adoptInto(built, all, nodes)
	if reused, ok := reusedNode(built, all, nodes, written); ok {
		return reused
	}
	if scalar, alias := built.(*ir.Scalar); alias && scalar.Base != nil && aliasAddsNothingBeyondBase(scalar) {
		return scalar.Base.Target
	}
	if enum, ok := built.(*ir.Enum); ok && len(enum.Members) == 0 {
		b.keepValueSets(enum, all)
	}
	return b.mint(pointer, built, nil)
}

// everyAdmitsNull reports whether every member admits null (registry.nullAdmission),
// so two value sets sharing no other member intersect at null alone
// (nullIntersection).
func everyAdmitsNull(all []member, admits func(ir.TypeRef) bool) bool {
	return !slices.ContainsFunc(all, func(current member) bool { return !admits(current.ref) })
}

// keepValueSets keeps on enum, the closed enum of no member value sets
// sharing null alone intersect in, the set each declaration the model holds alone
// gives, verbatim, as one position keeps each set its allOf writes: under its
// own key (chosenDeclarationKey), each with an info. A set another model's
// declaration brings stays there. A dry run keeps nothing.
func (b *builder) keepValueSets(enum *ir.Enum, all []member) {
	if b.dry {
		return
	}
	places := b.reports.merger.places()
	for _, current := range all {
		decl := b.reports.declarations[current.decl]
		if decl.via != nil {
			continue
		}
		at := decl.property.Provenance
		for _, diagnostic := range b.reports.merger.keepVerbatim(&enum.Unmodeled, chosenDeclarationKey(b.fieldPointer, at.Pointer), at, decl.source) {
			b.reports.notes[current.decl] = append(b.reports.notes[current.decl], note{severity: diagnostic.Severity, code: diagnostic.Code,
				message: diagnostic.Message, at: diagnostic.Provenance})
		}
		place := fieldPlace(places, decl, fieldGivenTogether)
		b.reports.note(current.decl, ir.SeverityInfo, diag.DegradedConstruct,
			"field %q admits null alone, the one value the value sets of its declarations share, as a closed enum "+
				"of no member behind a nullable reference; the set the declaration at %s gives is kept verbatim "+
				"under Unmodeled at that enum", b.reports.wireName, placeName(b.reports.merger.Sources, place, place.Source))
	}
}

// reusedNode returns the least target (compareWrittenTargets) of the members
// all whose node, of nodes, is built but for where it was declared, and false
// where none is: the intersection names a node a declaration already gives
// rather than minting a copy of it.
func reusedNode(built ir.TypeDef, all []member, nodes []ir.TypeDef, written []ir.Provenance) (ir.TypeID, bool) {
	var reused ir.TypeID
	var reusedAt ir.Provenance
	for index, typeDef := range nodes {
		target := all[index].ref.Target
		if (reused == "" || compareWrittenTargets(target, written[index], reused, reusedAt) < 0) && sitelessCopy(built, typeDef) {
			reused, reusedAt = target, written[index]
		}
	}
	return reused, reused != ""
}

// sitelessCopy reports whether first and second are nodes of one kind equal but
// for where each was declared (siteless) and their enum members' IDs, notes
// included, so naming one in the other's place loses nothing.
func sitelessCopy(first, second ir.TypeDef) bool {
	firstValue, secondValue := reflect.ValueOf(first), reflect.ValueOf(second)
	if firstValue.Type() != secondValue.Type() {
		return false
	}
	firstCopy := reflect.New(firstValue.Type().Elem()).Elem()
	secondCopy := reflect.New(secondValue.Type().Elem()).Elem()
	firstCopy.Set(firstValue.Elem())
	secondCopy.Set(secondValue.Elem())
	firstCopy.FieldByName("TypeCommon").Set(reflect.ValueOf(siteless(*first.Common())))
	secondCopy.FieldByName("TypeCommon").Set(reflect.ValueOf(siteless(*second.Common())))
	if members := firstCopy.FieldByName("Members"); members.IsValid() {
		firstMembers, _ := reflect.TypeAssert[[]ir.EnumMember](members)
		secondMembers, _ := reflect.TypeAssert[[]ir.EnumMember](secondCopy.FieldByName("Members"))
		members.Set(reflect.ValueOf(idless(firstMembers)))
		secondCopy.FieldByName("Members").Set(reflect.ValueOf(idless(secondMembers)))
	}
	return reflect.DeepEqual(firstCopy.Interface(), secondCopy.Interface())
}

// build returns nodes[0] holding what each of nodes[1:] adds: its members built
// from all the nodes' (settle), its bounds intersected with theirs
// (intersectConstraints), and what else they say adopted (adopt), or false
// where the nodes are of kinds no node holds together.
func (b *builder) build(all []member, nodes []ir.TypeDef, pointer jsontext.Pointer, depth int) (ir.TypeDef, bool) {
	switch node := nodes[0].(type) {
	case *ir.Literal:
		out := *node
		return &out, len(nodes) == 2
	case *ir.Scalar:
		if bare, ok := nodes[len(nodes)-1].(*ir.Primitive); ok && len(nodes) == 2 {
			return b.formatIntersection(node, bare)
		}
		out := *node
		return &out, sameKind[*ir.Scalar](nodes)
	case *ir.Union:
		// Unions intersect only where their variants are the same (unionsAlike), so
		// the node is the first's, holding the bounds every one says.
		out := *node
		return &out, sameKind[*ir.Union](nodes)
	case *ir.Enum:
		out := *node
		out.Members = sharedBy(node.Members, nodes[1:])
		valueType, narrowest := narrowestValueType(nodes)
		out.ValueType = valueType
		registry := b.reports.merger.registryReader()
		admitsNull := func(ref ir.TypeRef) bool { admits, _ := registry.nullAdmission(ref, depth); return admits }
		return &out, narrowest && (len(out.Members) > 0 || everyAdmitsNull(all, admitsNull))
	case *ir.List:
		out := *node
		out.ElementType = b.settle(membersOf(all, nodes, func(list *ir.List) ir.TypeRef { return list.ElementType }), pointer+"/items", depth)
		return &out, sameKind[*ir.List](nodes)
	case *ir.Map:
		out := *node
		out.Value = b.settle(membersOf(all, nodes, func(mapT *ir.Map) ir.TypeRef { return mapT.Value }), pointer+"/additionalProperties", depth)
		return &out, sameKind[*ir.Map](nodes)
	case *ir.Tuple:
		return b.tuple(node, all, nodes, pointer, depth)
	case *ir.Primitive, *ir.Model, *ir.External, *ir.Any:
	default:
	}
	return nil, false
}

// tuple is build for a tuple: each position, and what may follow the last,
// built from all the tuples' (settle), which intersect only at one length and one
// presence of what follows (typeComparator.tuples).
func (b *builder) tuple(tuple *ir.Tuple, all []member, nodes []ir.TypeDef, pointer jsontext.Pointer, depth int) (ir.TypeDef, bool) {
	if !shapedAs(tuple, nodes) {
		return nil, false
	}
	out := *tuple
	out.ElementTypes = make([]ir.TypeRef, len(tuple.ElementTypes))
	for i := range tuple.ElementTypes {
		at := pointer + jsontext.Pointer(fmt.Sprintf("/prefixItems/%d", i))
		out.ElementTypes[i] = b.settle(membersOf(all, nodes, func(irTuple *ir.Tuple) ir.TypeRef { return irTuple.ElementTypes[i] }), at, depth)
	}
	if tuple.Rest != nil {
		rest := b.settle(membersOf(all, nodes, func(irTuple *ir.Tuple) ir.TypeRef { return *irTuple.Rest }), pointer+"/items", depth)
		out.Rest = &rest
	}
	return &out, true
}

// shapedAs reports whether every node is a tuple of tuple's length, and admits
// what follows its last position where tuple does.
func shapedAs(tuple *ir.Tuple, nodes []ir.TypeDef) bool {
	for _, typeDef := range nodes {
		irTuple, ok := typeDef.(*ir.Tuple)
		if !ok || len(irTuple.ElementTypes) != len(tuple.ElementTypes) || (irTuple.Rest == nil) != (tuple.Rest == nil) {
			return false
		}
	}
	return true
}

// sameKind reports whether every node is a T.
func sameKind[T ir.TypeDef](nodes []ir.TypeDef) bool {
	return !slices.ContainsFunc(nodes, func(typeDef ir.TypeDef) bool { _, ok := typeDef.(T); return !ok })
}

// membersOf returns what each node, a T, holds at one position (of), each the
// member of the declaration whose node it is.
func membersOf[T ir.TypeDef](all []member, nodes []ir.TypeDef, of func(T) ir.TypeRef) []member {
	out := make([]member, 0, len(nodes))
	for index, typeDef := range nodes {
		if typed, ok := typeDef.(T); ok {
			out = append(out, member{ref: of(typed), decl: all[index].decl})
		}
	}
	return out
}

// sharedBy returns the members of members whose value every enum of others
// holds, in members's order: the values of all the enums at once. A node of
// others that is no enum holds none of them.
func sharedBy(members []ir.EnumMember, others []ir.TypeDef) []ir.EnumMember {
	indexes := make([]memberIndex, len(others))
	for index, typeDef := range others {
		enum, ok := typeDef.(*ir.Enum)
		if !ok {
			return nil
		}
		indexes[index] = indexMembers(enum.Members)
	}
	out := make([]ir.EnumMember, 0, len(members))
	for _, enumMember := range members {
		if heldByAll(indexes, enumMember.Value) {
			out = append(out, enumMember)
		}
	}
	if len(out) == len(members) {
		return members
	}
	return out
}

// heldByAll reports whether each enum indexes indexed holds value.
func heldByAll(indexes []memberIndex, value ir.Value) bool {
	for _, indexed := range indexes {
		if _, held := indexed.find(value); !held {
			return false
		}
	}
	return true
}

// settle returns the type of one position of the nodes built at depth, its
// members members: the model they compose, or the node they intersect in built
// a level down, at pointer, admitting null as position.null reads them. A
// member outside the chosen member's cone fails the build, since no node holds
// it beside the rest. members are judged in declaration order, as a field's own
// types are, so a tie goes to the later and what they compose is listed as they
// are written.
func (b *builder) settle(members []member, pointer jsontext.Pointer, depth int) ir.TypeRef {
	members = slices.SortedStableFunc(slices.Values(members), func(first, second member) int { return cmp.Compare(first.decl, second.decl) })
	pos := b.reports.merger.judgePosition(b.reports.declarations, members, depth+1)
	all := func(int) bool { return true }
	var target ir.TypeID
	if len(pos.conjuncts) > 0 {
		target = b.compose(pos.conjuncts, pointer)
	} else {
		for index := range members {
			if !pos.subsumes(pos.chosen, index) {
				b.failed = true
				return members[pos.chosen].ref
			}
		}
		base, partners := pos.intersecting(all, unheldCopy(b.reports.merger.resolve, b.reports.declarations, pos))
		target = b.intersectionNode(base, partners, pointer, depth+1)
		if !b.dry {
			markApart(b.reports, pos, all, target, depth+1)
		}
	}
	return pos.null(b.reports.merger.registryReader(), all, target, depth+1)
}

// adoptInto returns built, the node nodes[0] represents with its members built,
// holding the bounds every node says together and what else each of nodes[1:]
// adds. A field two give differently is the first's, and the later one is
// reported and kept verbatim. A literal takes no bounds, since every node
// intersecting it admits its value.
func (b *builder) adoptInto(built ir.TypeDef, all []member, nodes []ir.TypeDef) ir.TypeDef {
	sets := make([]*ir.Constraints, len(b.reports.declarations))
	for index, typeDef := range nodes {
		sets[all[index].decl] = boundsOf(typeDef)
	}
	if !isLiteral(built) {
		if intersected := intersectConstraints(sets, b.reports.writtenFirst(), b.disagree); !sameBounds(intersected, boundsOf(nodes[0])) {
			built = withBounds(built, intersected)
		}
	}
	others := make([]ir.TypeCommon, len(nodes)-1)
	for index, typeDef := range nodes[1:] {
		others[index] = *typeDef.Common()
	}
	typeCommon := built.Common()
	*typeCommon = adopt(*typeCommon, others, func(passedOver, chosen int, field string, agrees memberPredicate) {
		b.differ(all[passedOver].decl, all[chosen].decl, field, agreeingDeclarations(all, agrees))
	})
	enum, isEnum := built.(*ir.Enum)
	typeCommon.Unmodeled = b.intersectionEntries(typeCommon.Unmodeled, all, nodes, isEnum && len(enum.Members) == 0,
		bindsText(b.reports.merger.registryReader(), built))
	b.keepExamples(typeCommon.Examples, all, nodes)
	if list, ok := built.(*ir.List); ok && list.Encoding == nil {
		b.adoptEncoding(list, all, nodes)
	}
	return built
}

// keepExamples reports, as adoptInto reports a field, each of nodes[1:] giving
// examples otherwise than the built node keeps, built: no node adopts another's
// examples, which nothing shows it admits, so they are kept verbatim with
// their declaration.
func (b *builder) keepExamples(built []ir.Example, all []member, nodes []ir.TypeDef) {
	gives := func(index int) bool { return index == 0 || sameExamples(nodes[index].Common().Examples, built) }
	for index, typeDef := range nodes[1:] {
		if examples := typeDef.Common().Examples; len(examples) > 0 && !sameExamples(examples, built) {
			b.differ(all[index+1].decl, all[0].decl, "examples", agreeingDeclarations(all, gives))
		}
	}
}

// adoptEncoding sets on list, a list giving no encoding, the first one
// nodes[1:] give, reporting each later list giving another as adopt reports a
// field.
func (b *builder) adoptEncoding(list *ir.List, all []member, nodes []ir.TypeDef) {
	keptFrom := 0
	encodes := func(index int) bool {
		other, ok := nodes[index].(*ir.List)
		return ok && other.Encoding != nil && reflect.DeepEqual(other.Encoding, list.Encoding)
	}
	for index, typeDef := range nodes[1:] {
		other, ok := typeDef.(*ir.List)
		switch {
		case !ok || other.Encoding == nil:
		case list.Encoding == nil:
			list.Encoding, keptFrom = other.Encoding, index+1
		case !reflect.DeepEqual(list.Encoding, other.Encoding):
			b.differ(all[index+1].decl, all[keptFrom].decl, "encoding", agreeingDeclarations(all, encodes))
		}
	}
}

// disagree is foldReports.disagree, heard only where the build is not a dry run.
func (b *builder) disagree(passedOverIndex, chosenIndex declarationIndex, reportedField, disagreesOver string, agrees declarationPredicate) {
	if !b.dry {
		b.reports.disagree(passedOverIndex, chosenIndex, reportedField, disagreesOver, agrees)
	}
}

// differ reports at declaration decl that it gives what reportedField names of
// a type the field holds otherwise than the chosen declaration, whose value the
// type keeps, as do the declarations agrees names, and keeps decl verbatim.
func (b *builder) differ(decl, chosenIndex declarationIndex, reportedField string, agrees declarationPredicate) {
	if b.dry {
		return
	}
	b.reports.passedOver[decl] = true
	places := b.reports.merger.places()
	chosenFirst := b.reports.chosenDeclaration(chosenIndex, agrees, fieldGivenTogether)
	passedOverAt := fieldPlace(places, b.reports.declarations[decl], fieldGivenTogether)
	chosenPlace := fieldPlace(places, b.reports.declarations[chosenFirst], fieldGivenTogether)
	chosenName := placeName(b.reports.merger.Sources, chosenPlace, passedOverAt.Source)
	b.reports.notes[decl] = append(b.reports.notes[decl], note{severity: ir.SeverityInfo, code: diag.DegradedConstruct,
		at: passedOverAt, chosenAt: &chosenPlace, heldField: reportedField,
		message: b.reports.aboutPair(decl, passedOverAt, chosenPlace, "give the "+reportedField+" of a type it holds differently",
			"the one "+chosenName+" gives")})
}

// agreeingDeclarations is which declarations agrees, read over the members
// all lists by their index there, names: those a member of all represents.
func agreeingDeclarations(all []member, agrees memberPredicate) declarationPredicate {
	return func(declarationAt declarationIndex) bool {
		for index, current := range all {
			if current.decl == declarationAt && agrees(index) {
				return true
			}
		}
		return false
	}
}

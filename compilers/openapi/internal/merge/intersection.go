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
	f      *fieldFold
	dry    bool
	failed bool
}

// mint registers node at pointer, its parts carried where carried says and
// placed as the field is (folding.assembled; FieldDeclarationContext.Mint), or
// in a dry run names nothing.
func (b *builder) mint(pointer jsontext.Pointer, node ir.TypeDef, partPointers []jsontext.Pointer) ir.TypeID {
	if b.dry {
		return ""
	}
	return b.f.g.Walk.Mint(pointer, node, partPointers, b.f.assembled)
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
	reg := b.f.g.registryReader()
	for k, member := range all {
		typeDef, ok := reg.resolve(member.ref.Target)
		if !ok {
			b.failed = true
			return base.ref.Target
		}
		nodes[k], written[k] = typeDef, typeDef.Common().Provenance
	}
	stop := reg.sharedAlias(nodes...)
	for k, typeDef := range nodes {
		nodes[k] = reg.view(typeDef, stop)
	}
	if k := slices.IndexFunc(nodes, isLiteral); k > 0 {
		all[0], all[k], nodes[0], nodes[k] = all[k], all[0], nodes[k], nodes[0]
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

// everyAdmitsNull reports whether every member's reference admits null, so two
// value sets sharing no other member intersect at null alone (typeJudge.nullIntersection).
func everyAdmitsNull(all []member) bool {
	return !slices.ContainsFunc(all, func(member member) bool { return !member.ref.Nullable })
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
	for _, member := range all {
		declaration := b.f.decls[member.decl]
		if declaration.via != nil {
			continue
		}
		at := declaration.property.Provenance
		for _, diagnostic := range b.f.g.keepVerbatim(&enum.Unmodeled, chosenDeclarationKey(b.f.fieldPointer, at.Pointer), at, declaration.source) {
			b.f.notes[member.decl] = append(b.f.notes[member.decl], note{sev: diagnostic.Severity, code: diagnostic.Code,
				message: diagnostic.Message, at: diagnostic.Provenance})
		}
		place := fieldPlace(b.f.g, declaration, fieldGivenTogether)
		b.f.note(member.decl, ir.SeverityInfo, diag.DegradedConstruct,
			"field %q admits null alone, the one value the value sets of its declarations share, as a closed enum "+
				"of no member behind a nullable reference; the set the declaration at %s gives is kept verbatim "+
				"under Unmodeled at that enum", b.f.merged.WireName, placeName(b.f.g.Sources, place, place.Source))
	}
}

// reusedNode returns the least target (compareWrittenTargets, each written
// where written says) of the members all whose node, of nodes, is built but for
// where it was declared (sitelessCopy), and false where none is: the intersection names
// a node a declaration already gives rather than minting a copy of it,
// whichever declaration lists it first.
func reusedNode(built ir.TypeDef, all []member, nodes []ir.TypeDef, written []ir.Provenance) (ir.TypeID, bool) {
	var reused ir.TypeID
	var reusedAt ir.Provenance
	for k, typeDef := range nodes {
		target := all[k].ref.Target
		if (reused == "" || compareWrittenTargets(target, written[k], reused, reusedAt) < 0) && sitelessCopy(built, typeDef) {
			reused, reusedAt = target, written[k]
		}
	}
	return reused, reused != ""
}

// sitelessCopy reports whether a and b are nodes of one kind equal but for
// where each was declared (siteless) and their enum members' IDs, notes
// included, so naming one in the other's place loses nothing.
func sitelessCopy(a, b ir.TypeDef) bool {
	av, bv := reflect.ValueOf(a), reflect.ValueOf(b)
	if av.Type() != bv.Type() {
		return false
	}
	x, y := reflect.New(av.Type().Elem()).Elem(), reflect.New(bv.Type().Elem()).Elem()
	x.Set(av.Elem())
	y.Set(bv.Elem())
	x.FieldByName("TypeCommon").Set(reflect.ValueOf(siteless(*a.Common())))
	y.FieldByName("TypeCommon").Set(reflect.ValueOf(siteless(*b.Common())))
	if members := x.FieldByName("Members"); members.IsValid() {
		xm, _ := reflect.TypeAssert[[]ir.EnumMember](members)
		ym, _ := reflect.TypeAssert[[]ir.EnumMember](y.FieldByName("Members"))
		members.Set(reflect.ValueOf(idless(xm)))
		y.FieldByName("Members").Set(reflect.ValueOf(idless(ym)))
	}
	return reflect.DeepEqual(x.Interface(), y.Interface())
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
		return &out, narrowest && (len(out.Members) > 0 || everyAdmitsNull(all))
	case *ir.List:
		out := *node
		out.ElementType = b.settle(membersOf(all, nodes, func(list *ir.List) ir.TypeRef { return list.ElementType }), pointer+"/items", depth)
		return &out, sameKind[*ir.List](nodes)
	case *ir.MapT:
		out := *node
		out.Value = b.settle(membersOf(all, nodes, func(mapT *ir.MapT) ir.TypeRef { return mapT.Value }), pointer+"/additionalProperties", depth)
		return &out, sameKind[*ir.MapT](nodes)
	case *ir.Tuple:
		return b.tuple(node, all, nodes, pointer, depth)
	default:
		return nil, false
	}
}

// tuple is build for a tuple: each position, and what may follow the last,
// built from all the tuples' (settle), which intersect only at one length and one
// presence of what follows (typeJudge.tuples).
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
	for k, typeDef := range nodes {
		if typed, ok := typeDef.(T); ok {
			out = append(out, member{ref: of(typed), decl: all[k].decl})
		}
	}
	return out
}

// sharedBy returns the members of ms whose value every enum of others holds,
// in ms's order: the values of all the enums at once. A node of others that is
// no enum holds none of them.
func sharedBy(ms []ir.EnumMember, others []ir.TypeDef) []ir.EnumMember {
	indexes := make([]memberIndex, len(others))
	for k, typeDef := range others {
		enum, ok := typeDef.(*ir.Enum)
		if !ok {
			return nil
		}
		indexes[k] = indexMembers(enum.Members)
	}
	out := make([]ir.EnumMember, 0, len(ms))
	for _, enumMember := range ms {
		if heldByAll(indexes, enumMember.Value) {
			out = append(out, enumMember)
		}
	}
	if len(out) == len(ms) {
		return ms
	}
	return out
}

// heldByAll reports whether each enum indexes indexed holds value.
func heldByAll(indexes []memberIndex, value ir.Value) bool {
	for _, memberIndex := range indexes {
		if _, held := memberIndex.find(value); !held {
			return false
		}
	}
	return true
}

// settle returns the type of one position of the nodes built at depth, its
// members ms: the model they compose, or the node they intersect in built a level
// down, at pointer, admitting null as position.null reads them. A member
// outside the chosen member's cone fails the build, since no node holds it beside the
// rest. ms are judged in declaration order, as a field's own types are, so a
// tie goes to the later and what they compose is listed as they are written.
func (b *builder) settle(ms []member, pointer jsontext.Pointer, depth int) ir.TypeRef {
	ms = slices.SortedStableFunc(slices.Values(ms), func(member, otherMember member) int { return cmp.Compare(member.decl, otherMember.decl) })
	position := b.f.g.judgePosition(b.f.decls, ms, depth+1)
	all := func(int) bool { return true }
	var target ir.TypeID
	if len(position.conjuncts) > 0 {
		target = b.compose(position.conjuncts, pointer)
	} else {
		for k := range ms {
			if !position.subsumes(position.chosen, k) {
				b.failed = true
				return ms[position.chosen].ref
			}
		}
		base, partners := position.intersecting(all, unheldCopy(b.f, position))
		target = b.intersectionNode(base, partners, pointer, depth+1)
		if !b.dry {
			markApart(b.f, position, all, target, depth+1)
		}
	}
	ref := position.null(b.f.g.registryReader(), all, depth+1)
	ref.Target = target
	return ref
}

// adoptInto returns built, the node nodes[0] represents with its members built,
// holding the bounds every node says together and what else each of nodes[1:]
// adds: all a reference to each would read. A field two give differently is
// the first's, and the later one is reported where its declaration is written
// and kept verbatim, as foldDocs keeps a property's; what they keep under
// Unmodeled intersects as intersectionEntries says, an enum of no member keeping each
// declaration whole. A literal takes no bounds, since every node intersecting it
// admits its value.
func (b *builder) adoptInto(built ir.TypeDef, all []member, nodes []ir.TypeDef) ir.TypeDef {
	sets := make([]*ir.Constraints, len(b.f.decls))
	for k, typeDef := range nodes {
		sets[all[k].decl] = boundsOf(typeDef)
	}
	if !isLiteral(built) {
		if intersected := intersectConstraints(sets, writtenFirst(b.f), b.disagree); !sameBounds(intersected, boundsOf(nodes[0])) {
			built = withBounds(built, intersected)
		}
	}
	others := make([]ir.TypeCommon, len(nodes)-1)
	for k, typeDef := range nodes[1:] {
		others[k] = *typeDef.Common()
	}
	typeCommon := built.Common()
	*typeCommon = adopt(*typeCommon, others, func(passedOver, chosen int, field string, agrees func(k int) bool) {
		b.differ(all[passedOver+1].decl, all[chosen+1].decl, field, agreeingDeclarations(all, func(k int) bool {
			return k == chosen+1 || k > 0 && agrees(k-1)
		}))
	})
	enum, isEnum := built.(*ir.Enum)
	typeCommon.Unmodeled = b.intersectionEntries(typeCommon.Unmodeled, all, nodes, isEnum && len(enum.Members) == 0,
		bindsText(b.f.g.registryReader(), built))
	b.keepExamples(typeCommon.Examples, all, nodes)
	if list, ok := built.(*ir.List); ok && list.Encoding == nil {
		b.adoptEncoding(list, all, nodes)
	}
	return built
}

// keepExamples reports, as adoptInto reports a field, each of nodes[1:] giving
// examples otherwise than the built node keeps, built: no node adopts another's
// examples, which nothing shows it admits, so they are kept verbatim with
// their declaration. Only a copy of the node built from (intersecting) can give
// any, as examples only one node gives leave two nodes no intersect.
func (b *builder) keepExamples(built []ir.Example, all []member, nodes []ir.TypeDef) {
	gives := func(k int) bool { return k == 0 || sameExamples(nodes[k].Common().Examples, built) }
	for k, typeDef := range nodes[1:] {
		if examples := typeDef.Common().Examples; len(examples) > 0 && !sameExamples(examples, built) {
			b.differ(all[k+1].decl, all[0].decl, "examples", agreeingDeclarations(all, gives))
		}
	}
}

// adoptEncoding sets on list, a list giving no encoding, the first one
// nodes[1:] give, reporting each later list giving another as adopt reports a
// field.
func (b *builder) adoptEncoding(list *ir.List, all []member, nodes []ir.TypeDef) {
	keptFrom := 0
	encodes := func(k int) bool {
		other, ok := nodes[k].(*ir.List)
		return ok && other.Encoding != nil && reflect.DeepEqual(other.Encoding, list.Encoding)
	}
	for k, typeDef := range nodes[1:] {
		other, ok := typeDef.(*ir.List)
		switch {
		case !ok || other.Encoding == nil:
		case list.Encoding == nil:
			list.Encoding, keptFrom = other.Encoding, k+1
		case !reflect.DeepEqual(list.Encoding, other.Encoding):
			b.differ(all[k+1].decl, all[keptFrom].decl, "encoding", agreeingDeclarations(all, encodes))
		}
	}
}

// disagree is folding.disagree, heard only where the build is not a dry run.
func (b *builder) disagree(i, chosenIndex declarationIndex, reportedField, disagreesOver string, agrees func(declarationIndex) bool) {
	if !b.dry {
		b.f.disagree(i, chosenIndex, reportedField, disagreesOver, agrees)
	}
}

// differ reports at declaration decl that it gives what field names of a type
// the field holds otherwise than the chosen declaration, whose value the type
// keeps, as do the declarations agrees names, and keeps decl verbatim.
func (b *builder) differ(decl, chosenIndex declarationIndex, reportedField string, agrees func(declarationIndex) bool) {
	if b.dry {
		return
	}
	b.f.passedOver[decl] = true
	chosenFirst := chosenDeclaration(b.f, chosenIndex, agrees, fieldGivenTogether)
	passedOverAt, chosenPlace := fieldPlace(b.f.g, b.f.decls[decl], fieldGivenTogether), fieldPlace(b.f.g, b.f.decls[chosenFirst], fieldGivenTogether)
	b.f.notes[decl] = append(b.f.notes[decl], note{sev: ir.SeverityInfo, code: diag.DegradedConstruct, at: passedOverAt, chosenAt: &chosenPlace,
		heldField: reportedField, message: aboutPair(b.f, decl, passedOverAt, chosenPlace, "give the "+reportedField+" of a type it holds differently", "the one the first gives")})
}

// agreeingDeclarations is which declarations agrees, read over the members
// all lists by their index there, names: those a member of all represents.
func agreeingDeclarations(all []member, agrees func(k int) bool) func(declarationIndex) bool {
	return func(j declarationIndex) bool {
		for k, member := range all {
			if member.decl == j && agrees(k) {
				return true
			}
		}
		return false
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/ir"
)

// RedeclaredWireNameTable is what a model's composition says of the wire names
// more than one model declares: for each, the declaration its flattening takes
// (ir.FlattenedProperties), which a model settled before holds taken into one
// from every other its composition gives the name. A name one model alone
// declares never decides a member twice, so a settlement reads none.
type RedeclaredWireNameTable map[string]Declared

// Declared is the declaration a flattening takes for one name, and where the
// nodes of its type are written: at the declaration, or, for a member a fold
// settled, where the fold says (Merger.typeSites). A settled member keeps its
// first declaration's identity whichever gave its type, so its own pointer
// does not say (declaration.sites).
type Declared struct {
	// ValueAt is, for a settled member, where the value of each field its
	// fold took from one declaration is written, by the field's name in a
	// report (singleSource).
	ValueAt map[string]ir.Provenance
	ir.PropertyDecl
	TypeAt []ir.Provenance
}

// DeclaredAt is propertyDecl as a model's flattening takes it unsettled: its
// type is written where it is.
func DeclaredAt(propertyDecl ir.PropertyDecl) Declared {
	return Declared{PropertyDecl: propertyDecl, TypeAt: []ir.Provenance{propertyDecl.Property.Provenance}}
}

// Reconcile folds each member of the model more than one declaration decides,
// its own and those its entries bring
// (docs/compilers/openapi.md#allof-redeclared-property), in the order the walk
// met them, so a $ref and the schema it names written inline fold alike, but
// for a tie the entry settled. tables holds the RedeclaredWireNameTable of each
// type the model composes, settled first, and shared the names more than one
// model declares. It returns the model's RedeclaredWireNameTable.
func (declarations *ModelPropertyDeclarations) Reconcile(merger Merger, tables map[ir.TypeID]RedeclaredWireNameTable, shared map[string]bool) ([]ir.Diagnostic, RedeclaredWireNameTable) {
	entryDeclarations, inherited := declarations.entryDeclarations(merger, tables)
	diags := make([]ir.Diagnostic, 0, len(declarations.byWire))
	for _, own := range declarations.ownDeclarations() {
		wire := own[0].property.WireName
		diags = append(diags, declarations.settle(merger, inOrder(own, entryDeclarations[wire]))...)
		delete(entryDeclarations, wire)
	}
	for _, wire := range slices.Sorted(maps.Keys(entryDeclarations)) {
		diags = append(diags, declarations.settle(merger, entryDeclarations[wire])...)
	}
	return diags, declarations.members(shared, inherited)
}

// ownDeclarations returns every declaration of each field the model declares,
// the fields in the order their properties sit and the first declaration's
// property read off the model.
func (declarations *ModelPropertyDeclarations) ownDeclarations() [][]declaration {
	out := make([][]declaration, 0, len(declarations.byWire))
	for _, memberField := range slices.SortedFunc(maps.Values(declarations.byWire), func(first, second *field) int { return cmp.Compare(first.pos, second.pos) }) {
		own := slices.Clone(memberField.decls)
		own[0].property = declarations.model.Properties[memberField.pos]
		out = append(out, own)
	}
	return out
}

// members returns the model's RedeclaredWireNameTable once settled: each name
// its parts leave one declaration of, and each shared one it declares itself,
// which takes precedence over theirs, its type written where its fold says
// (Merger.typeSites) or, where one declaration alone decides it, there.
func (declarations *ModelPropertyDeclarations) members(shared map[string]bool, inherited RedeclaredWireNameTable) RedeclaredWireNameTable {
	out := make(RedeclaredWireNameTable, len(inherited))
	maps.Copy(out, inherited)
	for i := range declarations.model.Properties {
		property := &declarations.model.Properties[i]
		if !shared[property.WireName] {
			continue
		}
		declared := DeclaredAt(ir.PropertyDecl{Owner: declarations.model.ID, Property: property})
		if at, settled := declarations.typeAt[property.WireName]; settled {
			declared.TypeAt, declared.ValueAt = at, declarations.valueWrittenAt[property.WireName]
		}
		out[property.WireName] = declared
	}
	return out
}

// settle folds fieldDeclarations, one member's declarations, where at least two
// are, into the model (place). A member only the model declares keeps its
// identity; one an entry brings a declaration of takes identity's.
func (declarations *ModelPropertyDeclarations) settle(merger Merger, fieldDeclarations []declaration) []ir.Diagnostic {
	if len(fieldDeclarations) < 2 {
		return nil
	}
	var merged ir.Property
	var valueWrittenAt map[string]ir.Provenance
	var diags []ir.Diagnostic
	if slices.ContainsFunc(fieldDeclarations, isFromEntry) {
		own := slices.DeleteFunc(slices.Clone(fieldDeclarations), isFromEntry)
		identity := declarations.identity(merger, fieldDeclarations[0].property.WireName, own, assembledFrom(fieldDeclarations))
		merged, valueWrittenAt, diags = merger.foldAt(fieldDeclarations, identity.key, identity.assembled)
		merged, _ = declarations.adopt(merged, identity)
	} else {
		merged, valueWrittenAt, diags = merger.fold(fieldDeclarations)
		declarations.place(merged)
	}
	discardDropped(merger.Discarded, fieldDeclarations, merged)
	declarations.typeAt[merged.WireName], declarations.valueWrittenAt[merged.WireName] = typeSites(merger.resolve, merged, fieldDeclarations), valueWrittenAt
	return deciding(diags, merged.ID, declarations.model.Provenance)
}

// memberIdentity is the identity a member more than one model declares takes on
// one of them: its ID and where it is placed, key, the pointer the nodes its
// fold mints sit under, and assembled, the declarations a member no schema is
// written at is assembled from, nil for one keeping a declaration's identity.
type memberIdentity struct {
	id         ir.PropertyID
	key        jsontext.Pointer
	assembled  []jsontext.Pointer
	provenance ir.Provenance
}

// identity returns the identity the member wire takes on the model: where one
// of own, the model's declarations of it, gives the member its identity and no
// other model holds that one (heldAlone), that declaration's, so no order of
// them moves it (GitHub #1931); else one in the composed namespace
// (composedMember), placed by assembled, where its declarations are written.
func (declarations *ModelPropertyDeclarations) identity(merger Merger, wire string, own []declaration, assembled []jsontext.Pointer) memberIdentity {
	if len(own) > 0 {
		judged, _ := judgedFirst(merger.places(), own)
		if chosen := identityDeclaration(judged).property; declarations.heldAlone(merger, chosen) {
			_, key := fieldSpan(judged)
			return memberIdentity{id: chosen.ID, provenance: chosen.Provenance, key: key}
		}
	}
	at := composedMember(merger.IDs, declarations.model, wire)
	return memberIdentity{id: merger.IDs.ComposedProperty(at), provenance: merger.Doc.At(at, assembled...), key: at, assembled: assembled}
}

// adopt places merged, a member other models' declarations decide too, on the
// model under identity, required where the model requires a name it did not
// declare, and returns it as placed and its index in model.Properties.
func (declarations *ModelPropertyDeclarations) adopt(merged ir.Property, identity memberIdentity) (ir.Property, int) {
	identity.provenance.Inferred = merged.Provenance.Inferred
	merged.ID, merged.Provenance = identity.id, identity.provenance
	if i := slices.Index(declarations.model.RequiredProperties, merged.WireName); i >= 0 {
		declarations.model.RequiredProperties = slices.Delete(declarations.model.RequiredProperties, i, i+1)
		merged.Required = true
	}
	return merged, declarations.place(merged)
}

// discardDropped records any TypeID a declaration in decls carried that merged
// did not adopt, so post-settlement pruning can remove superseded anonymous
// nodes (and their unreachable descendants) without hiding unrelated orphans.
func discardDropped(discarded map[ir.TypeID]bool, decls []declaration, merged ir.Property) {
	if discarded == nil {
		return
	}
	for _, declared := range decls {
		if declared.property.Type.Target != merged.Type.Target {
			discarded[declared.property.Type.Target] = true
		}
	}
}

// maxTypeSites bounds the nodes a settled member reads of a type its fold
// built, to record where they are written (builtSites; styleguide
// bounded-everything rule). A node past them reads as one a $ref reached.
const maxTypeSites = 2 * maxFoldDeclarations

// typeSites returns where the nodes of the type of merged, the member decls
// fold to, are written, so a later fold tells one hoisted at a declaration
// from one a $ref reached (hoistedAt): where the one declaration naming its
// node says; nowhere for a named node or a primitive several name, which no
// declaration writes; for a hoisted node several name, where the first whose
// places hold it says; and builtSites for a node the fold built.
func typeSites(lookup ir.TypeLookup, merged ir.Property, decls []declaration) []ir.Provenance {
	var naming [][]ir.Provenance
	for _, decl := range decls {
		if decl.property.Type.Target == merged.Type.Target {
			naming = append(naming, decl.sites())
		}
	}
	typeDef, registered := lookup(merged.Type.Target)
	switch {
	case len(naming) == 1:
		return naming[0]
	case !registered || !typeDef.Common().Anonymous:
		return nil
	case len(naming) > 1:
		at := slices.IndexFunc(naming, func(sites []ir.Provenance) bool { return hoistedAt(typeDef, sites) })
		return naming[max(at, 0)]
	default:
		return builtSites(lookup, typeDef, decls)
	}
}

// builtSites returns where the nodes of typeDef, which a fold of decls built,
// are written: where typeDef sits, and, for each node it holds, the first
// place a declaration says that holds it. A node none holds was reached by a
// $ref, and so was what it holds. It reads each node once, maxTypeSites of
// them at most.
func builtSites(lookup ir.TypeLookup, typeDef ir.TypeDef, decls []declaration) []ir.Provenance {
	places := make([][]ir.Provenance, len(decls))
	for i, decl := range decls {
		places[i] = decl.sites()
	}
	out := []ir.Provenance{typeDef.Common().Provenance}
	seen := map[ir.TypeID]bool{}
	queue := heldTypes(typeDef)
	for len(queue) > 0 && len(seen) < maxTypeSites {
		id := queue[0]
		queue = queue[1:]
		node, registered := lookup(id)
		if seen[id] || !registered {
			continue
		}
		seen[id] = true
		if !hoistedAt(node, out) {
			at, held := writtenAt(node, places)
			if !held {
				continue
			}
			out = append(out, at)
		}
		queue = append(queue, heldTypes(node)...)
	}
	return out
}

// writtenAt returns the first of places, each declaration's in order, that
// node is hoisted at or under (hoistedUnder), and false where none is.
func writtenAt(node ir.TypeDef, places [][]ir.Provenance) (ir.Provenance, bool) {
	typeCommon := node.Common()
	for _, sites := range places {
		for _, at := range sites {
			if hoistedUnder(typeCommon, at) {
				return at, true
			}
		}
	}
	return ir.Provenance{}, false
}

// heldTypes returns the types typeDef holds values of: a list's element, a map's
// value, a tuple's positions and what follows them, and what a model or an
// alias composes (ir.ComposedOf).
func heldTypes(typeDef ir.TypeDef) []ir.TypeID {
	switch typed := typeDef.(type) {
	case *ir.List:
		return []ir.TypeID{typed.ElementType.Target}
	case *ir.Map:
		return []ir.TypeID{typed.Value.Target}
	case *ir.Tuple:
		held := make([]ir.TypeID, 0, len(typed.ElementTypes)+1)
		for _, typeRef := range typed.ElementTypes {
			held = append(held, typeRef.Target)
		}
		if typed.Rest != nil {
			held = append(held, typed.Rest.Target)
		}
		return held
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Union, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return ir.ComposedOf(typeDef)
}

// composedMember is where model declares a member named wire that takes an
// identity in the composed namespace, which no schema occupies:
// <model>/allOf/properties/<name>, and one allOf deeper for a model the merge
// composed, a field's composition or a distributed variant, since the schema
// written at its pointer may settle a member of that name too. No schema is
// written at an allOf, so neither path is a declaration's.
func composedMember(documentIDNamespace ids.DocNamespace, model *ir.Model, wire string) jsontext.Pointer {
	return settledAt(model, wire, documentIDNamespace.ComposedType(model.Provenance.Pointer) == model.ID)
}

// settledAt is composedMember's path for model, one allOf deeper where deeper.
func settledAt(model *ir.Model, wire string, deeper bool) jsontext.Pointer {
	if deeper {
		return jsonpointer.Append(model.Provenance.Pointer, "allOf", "allOf", "properties", wire)
	}
	return jsonpointer.Append(model.Provenance.Pointer, "allOf", "properties", wire)
}

// assembledFrom returns where the model writes each of decls, a member's
// declarations: an entry bringing one, or its own. A member declared where no
// schema is written is assembled from them, so it is credited to an overlay
// that wrote each (provenance.Attribution.WriterOf).
func assembledFrom(decls []declaration) []jsontext.Pointer {
	out := make([]jsontext.Pointer, len(decls))
	for i, decl := range decls {
		out[i] = decl.assemblyPointer()
	}
	return out
}

// isFromEntry reports whether decl is one an entry brings, which another model
// holds.
func isFromEntry(decl declaration) bool { return decl.via != nil }

// heldAlone reports whether no model but this one holds declared, its own
// declaration, so the member it decides may keep declared's identity: declared
// is written inside the model's schema, as the body a distributed variant
// shares with its siblings is not, and no schema between the two serves as a
// node of its own (carriedApart).
func (declarations *ModelPropertyDeclarations) heldAlone(merger Merger, declared ir.Property) bool {
	model, at := declarations.model.Provenance.Pointer, declared.Provenance
	return model.Contains(at.Pointer) && !carriedApart(merger.Context, at, model)
}

// place writes property as the model's property of its wire name, or appends it
// where the model declares none, and returns its index. A discriminator naming
// the property it replaces names property, and so does one naming by its name
// a member the model did not declare when the walk read it, which the model
// now declares (docs/compilers/openapi.md#discriminator).
func (declarations *ModelPropertyDeclarations) place(property ir.Property) int {
	discriminator := declarations.model.Discriminator
	memberField, declared := declarations.byWire[property.WireName]
	if !declared {
		declarations.model.Properties = append(declarations.model.Properties, property)
		if discriminator != nil && discriminator.Property == "" && discriminator.PropertyName != "" && discriminator.PropertyName == property.Name.Source {
			discriminator.Property, discriminator.PropertyName = property.ID, ""
		}
		return len(declarations.model.Properties) - 1
	}
	if discriminator != nil && discriminator.Property == declarations.model.Properties[memberField.pos].ID {
		discriminator.Property = property.ID
	}
	declarations.model.Properties[memberField.pos] = property
	return memberField.pos
}

// deciding returns diags, each listing id, the property the fold decided, as
// ir.RelatedAffectedNode at model, the place of the model declaring it: every model
// composing the declarations a report is about draws it alike, and the run
// says it once for all of them, naming each (ReportOnce).
func deciding(diags []ir.Diagnostic, id ir.PropertyID, model ir.Provenance) []ir.Diagnostic {
	for i := range diags {
		diags[i].Related = append(diags[i].Related, ir.Related{
			Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: model.Source, Pointer: model.Pointer, Node: string(id)},
		})
	}
	return diags
}

// candidate is a declaration one of the model's parts brings, and that part.
type candidate struct {
	decl Declared
	part int
}

// entryDeclarations returns, by wire name, the declarations the model's parts
// bring, each read where the walk met the entry naming its part, and the one
// declaration each name its parts leave one of. A declaration two parts bring
// is read once, and one within another's composition is left out, as the
// model composing it narrows it there already. A part on a cycle may hold the
// model's own declaration, which the model reads as its own.
func (declarations *ModelPropertyDeclarations) entryDeclarations(merger Merger, tables map[ir.TypeID]RedeclaredWireNameTable) (map[string][]declaration, RedeclaredWireNameTable) {
	parts := declarations.parts()
	byWire := map[string][]candidate{}
	for i, part := range parts {
		for wire, declared := range tables[part.target] {
			if declared.Owner != declarations.model.ID {
				byWire[wire] = append(byWire[wire], candidate{decl: declared, part: i})
			}
		}
	}
	return resolveWireCandidates(merger.Context, parts, byWire)
}

// resolveWireCandidates resolves byWire across parts in sorted wire-name order,
// filtering out declarations already narrowed inside another candidate's
// composition and returning both the carried declarations and the inherited
// single-declaration table.
func resolveWireCandidates(walk FieldDeclarationContext, parts []composedEntry, byWire map[string][]candidate) (map[string][]declaration, RedeclaredWireNameTable) {
	out, inherited := map[string][]declaration{}, RedeclaredWireNameTable{}
	for _, wire := range slices.Sorted(maps.Keys(byWire)) {
		left := candidatesNotReadElsewhere(walk, byWire[wire])
		for _, item := range left {
			out[wire] = append(out[wire], declarationFromEntry(item.decl, &parts[item.part]))
		}
		if len(left) == 1 {
			inherited[wire] = left[0].decl
		}
	}
	return out, inherited
}

// candidatesNotReadElsewhere returns items, one name's candidates in part
// order, but those read elsewhere: one an earlier part brings, or one whose
// model another candidate's composes without being composed by it in turn, as
// two models on a cycle each compose the other. The walk answers what composes
// what at any depth, so no cut decides which candidates remain.
func candidatesNotReadElsewhere(walk FieldDeclarationContext, items []candidate) []candidate {
	type key struct {
		owner ir.TypeID
		id    ir.PropertyID
	}
	var owners []ir.TypeID
	for _, item := range items {
		if !slices.Contains(owners, item.decl.Owner) {
			owners = append(owners, item.decl.Owner)
		}
	}
	entryDeclarations := map[key]bool{}
	var out []candidate
	for _, item := range items {
		entryKey := key{owner: item.decl.Owner, id: item.decl.Property.ID}
		if entryDeclarations[entryKey] {
			continue
		}
		entryDeclarations[entryKey] = true
		within := func(by ir.TypeID) bool {
			return by != item.decl.Owner && walk.IsComposedOf(by, item.decl.Owner) && !walk.IsComposedOf(item.decl.Owner, by)
		}
		if !slices.ContainsFunc(owners, within) {
			out = append(out, item)
		}
	}
	return out
}

// parts returns the types the model composes (ir.ComposedOf), each with the
// entry naming it: the first the walk met, or one at the model, read first,
// where none does. A type written twice brings its declarations once
// (candidatesNotReadElsewhere).
func (declarations *ModelPropertyDeclarations) parts() []composedEntry {
	var out []composedEntry
	for _, target := range ir.ComposedOf(declarations.model) {
		at := slices.IndexFunc(declarations.entries, func(entry composedEntry) bool { return entry.target == target })
		if at < 0 {
			out = append(out, composedEntry{target: target, at: declarations.model.Provenance.Pointer})
			continue
		}
		out = append(out, declarations.entries[at])
	}
	return out
}

// InheritedPropertyDecl returns the declaration of member a flattening takes but those of
// from: a composition on a cycle reaches from in turn, whose declarations from
// holds already, so the one taken before them is used instead. It is false where
// every declaration is from's.
func InheritedPropertyDecl(member ir.FlatProperty, from ir.TypeID) (ir.PropertyDecl, bool) {
	if member.Owner != from {
		return member.PropertyDecl, true
	}
	for _, propertyDecl := range slices.Backward(member.Overridden) {
		if propertyDecl.Owner != from {
			return propertyDecl, true
		}
	}
	return ir.PropertyDecl{}, false
}

// declarationFromEntry is from, which another model declares, as an entry, via,
// brings it, its type judged where it may be written (Declared.TypeAt). The
// registry does not say which heuristic set its Secret, so where it is secret
// its marker is read as covering that too (declaration.secretBy), as
// foldAnnotations reads one covering a deprecation.
func declarationFromEntry(from Declared, via *composedEntry) declaration {
	decl := declaration{property: *from.Property, order: via.order, via: via, typeAt: from.TypeAt, owner: from.Owner,
		valueWrittenAt: from.ValueAt}
	if decl.property.Secret {
		decl.secretBy = decl.property.Provenance.Inferred
	}
	return decl
}

// inOrder returns own and carried, the declarations of one member, in the
// order the walk met them.
func inOrder(own, entryDeclarations []declaration) []declaration {
	out := slices.Concat(own, entryDeclarations)
	slices.SortStableFunc(out, func(a, b declaration) int { return cmp.Compare(a.order, b.order) })
	return out
}

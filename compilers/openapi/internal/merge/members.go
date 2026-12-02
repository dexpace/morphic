// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/ir"
)

// RedeclaredWireNameTable is what a model's composition says of the wire names
// more than one model declares: for each, the declaration its flattening takes
// (ir.FlattenedProperties), which a model settled before holds folded from
// every other its composition gives the name. A name one model alone declares
// never decides a member twice, so a settlement reads none.
type RedeclaredWireNameTable map[string]Declared

// Declared is the declaration a flattening takes for one name, and where the
// nodes of its type are written: at the declaration, or, for a member a fold
// settled, where the fold says (Merger.typeSites). A settled member keeps its
// first declaration's identity whichever gave its type, so its own pointer
// does not say (declaration.sites).
type Declared struct {
	ir.PropertyDecl
	TypeAt []ir.Provenance
	// ValueAt is, for a settled member, where the value of each field its
	// fold took from one declaration is written, by the field's name in a
	// report (singleSource).
	ValueAt map[string]ir.Provenance
}

// DeclaredAt is propertyDecl as a model's flattening takes it unsettled: its
// type is written where it is.
func DeclaredAt(propertyDecl ir.PropertyDecl) Declared {
	return Declared{PropertyDecl: propertyDecl, TypeAt: []ir.Provenance{propertyDecl.Property.Provenance}}
}

// Settle folds each member of the model more than one declaration decides,
// its own and those its entries bring
// (docs/compilers/openapi.md#allof-redeclared-property), which the flattening
// would take one of by where it reads it, judging none. Each fold reads them in
// the order the walk met them, an entry's where it met the entry, so a $ref
// and the schema it names written inline fold alike, but for a tie the entry
// settled. tables holds the RedeclaredWireNameTable of each type the model
// composes (ir.ComposedOf), settled first, and shared the names more than one
// model declares. It returns the model's RedeclaredWireNameTable.
func (idx *ModelPropertyDeclarations) Settle(merger Merger, tables map[ir.TypeID]RedeclaredWireNameTable, shared map[string]bool) ([]ir.Diagnostic, RedeclaredWireNameTable) {
	entryDeclarations, inherited := idx.entryDeclarations(merger, tables)
	diags := make([]ir.Diagnostic, 0, len(idx.byWire))
	for _, fieldValue := range slices.SortedFunc(maps.Values(idx.byWire), func(a, b *field) int { return cmp.Compare(a.pos, b.pos) }) {
		decls := slices.Clone(fieldValue.decls)
		decls[0].property = idx.m.Properties[fieldValue.pos]
		wire := decls[0].property.WireName
		decls = inOrder(decls, entryDeclarations[wire])
		delete(entryDeclarations, wire)
		diags = append(diags, idx.settle(merger, fieldValue.pos, decls)...)
	}
	for _, wire := range slices.Sorted(maps.Keys(entryDeclarations)) {
		diags = append(diags, idx.settle(merger, -1, entryDeclarations[wire])...)
	}
	return diags, idx.members(shared, inherited)
}

// members returns the model's RedeclaredWireNameTable once settled: each name
// its parts leave one declaration of, and each shared one it declares itself,
// which takes precedence over theirs, its type written where its fold says
// (Merger.typeSites) or, where one declaration alone decides it, there.
func (idx *ModelPropertyDeclarations) members(shared map[string]bool, inherited RedeclaredWireNameTable) RedeclaredWireNameTable {
	out := make(RedeclaredWireNameTable, len(inherited))
	maps.Copy(out, inherited)
	for i := range idx.m.Properties {
		property := &idx.m.Properties[i]
		if !shared[property.WireName] {
			continue
		}
		declared := DeclaredAt(ir.PropertyDecl{Owner: idx.m.ID, Property: property})
		if at, settled := idx.typeAt[property.WireName]; settled {
			declared.TypeAt, declared.ValueAt = at, idx.valueWrittenAt[property.WireName]
		}
		out[property.WireName] = declared
	}
	return out
}

// settle folds decls, one member's declarations, where at least two are, into
// the model's property at pos, or appends one where pos is -1. A member only
// the model declares keeps its identity (Merger.fold), and so does one it
// declares beside an entry's where no other model holds the own declaration
// identityDeclaration elects (heldAlone), so no order of them moves it (GitHub
// #1931). Any other takes an identity in the composed namespace
// (composedMember), placed by where its declarations are written
// (assembledFrom). Each report lists the member it decided (deciding).
func (idx *ModelPropertyDeclarations) settle(merger Merger, pos int, decls []declaration) []ir.Diagnostic {
	if len(decls) < 2 {
		return nil
	}
	if !slices.ContainsFunc(decls, isFromEntry) {
		merged, valueWrittenAt, diags := merger.fold(decls)
		merger.discardDropped(decls, merged)
		idx.place(pos, merged)
		idx.typeAt[merged.WireName], idx.valueWrittenAt[merged.WireName] = merger.typeSites(merged, decls), valueWrittenAt
		return deciding(diags, merged.ID, idx.m.Provenance)
	}
	own := slices.DeleteFunc(slices.Clone(decls), isFromEntry)
	var fieldPointer jsontext.Pointer
	var chosenIdentity ir.Property
	if len(own) > 0 {
		judged, _ := judgedFirst(&merger, own)
		chosenIdentity = identityDeclaration(judged).property
		_, fieldPointer = fieldSpan(judged)
	}
	identityKept := len(own) > 0 && idx.heldAlone(merger, chosenIdentity)
	if !identityKept {
		fieldPointer = composedMember(merger.IDs, idx.m, decls[0].property.WireName)
	}
	var assembled []jsontext.Pointer
	if !identityKept {
		assembled = assembledFrom(decls)
	}
	merged, valueWrittenAt, diags := merger.foldAt(decls, fieldPointer, assembled)
	merger.discardDropped(decls, merged)
	inferred := merged.Provenance.Inferred
	if identityKept {
		merged.ID, merged.Provenance = chosenIdentity.ID, chosenIdentity.Provenance
	} else {
		merged.ID, merged.Provenance = merger.IDs.ComposedProperty(fieldPointer), merger.Doc.At(fieldPointer, assembled...)
	}
	merged.Provenance.Inferred = inferred
	if i := slices.Index(idx.m.Requires, merged.WireName); i >= 0 {
		idx.m.Requires = slices.Delete(idx.m.Requires, i, i+1)
		merged.Required = true
	}
	idx.place(pos, merged)
	idx.typeAt[merged.WireName], idx.valueWrittenAt[merged.WireName] = merger.typeSites(merged, decls), valueWrittenAt
	return deciding(diags, merged.ID, idx.m.Provenance)
}

// discardDropped records any TypeID a declaration in decls carried that merged
// did not adopt, so post-settlement pruning can remove superseded anonymous
// nodes (and their unreachable descendants) without hiding unrelated orphans.
func (g *Merger) discardDropped(decls []declaration, merged ir.Property) {
	if g.Discarded == nil {
		return
	}
	for _, d := range decls {
		if d.property.Type.Target != merged.Type.Target {
			g.Discarded[d.property.Type.Target] = true
		}
	}
}

// maxTypeSites bounds the nodes a settled member reads of a type its fold
// built, to record where they are written (Merger.builtSites; styleguide
// bounded-everything rule). A node past them reads as one a $ref reached.
const maxTypeSites = 2 * maxFoldDeclarations

// typeSites returns where the nodes of the type of merged, the member decls
// fold to, are written, so a later fold tells one hoisted at a declaration
// from one a $ref reached (hoistedAt): where the one declaration naming its
// node says; nowhere for a named node or a primitive several name, which no
// declaration writes; for a hoisted node several name, where the first whose
// places hold it says; and builtSites for a node the fold built.
func (g *Merger) typeSites(merged ir.Property, decls []declaration) []ir.Provenance {
	var naming [][]ir.Provenance
	for _, declaration := range decls {
		if declaration.property.Type.Target == merged.Type.Target {
			naming = append(naming, declaration.sites())
		}
	}
	typeDef, registered := g.resolve(merged.Type.Target)
	switch {
	case len(naming) == 1:
		return naming[0]
	case !registered || !typeDef.Common().Anonymous:
		return nil
	case len(naming) > 1:
		at := slices.IndexFunc(naming, func(sites []ir.Provenance) bool { return hoistedAt(typeDef, sites) })
		return naming[max(at, 0)]
	default:
		return g.builtSites(typeDef, decls)
	}
}

// builtSites returns where the nodes of td, which a fold of decls built, are
// written: where td sits, and, for each node it holds (heldTypes), the first
// place a declaration says that holds it. A node none holds was reached by a
// $ref, and so was what it holds. A hierarchy building a node at every level
// so records what each node holds, not its depth. It reads each node once,
// maxTypeSites of them at most.
func (g *Merger) builtSites(typeDef ir.TypeDef, decls []declaration) []ir.Provenance {
	places := make([][]ir.Provenance, len(decls))
	for i, declaration := range decls {
		places[i] = declaration.sites()
	}
	out := []ir.Provenance{typeDef.Common().Provenance}
	seen := map[ir.TypeID]bool{}
	queue := heldTypes(typeDef)
	for len(queue) > 0 && len(seen) < maxTypeSites {
		id := queue[0]
		queue = queue[1:]
		node, registered := g.resolve(id)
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

// heldTypes returns the types td holds values of: a list's element, a map's
// value, a tuple's positions and what follows them, and what a model or an
// alias composes (ir.ComposedOf).
func heldTypes(typeDef ir.TypeDef) []ir.TypeID {
	switch t := typeDef.(type) {
	case *ir.List:
		return []ir.TypeID{t.ElementType.Target}
	case *ir.MapT:
		return []ir.TypeID{t.Value.Target}
	case *ir.Tuple:
		held := make([]ir.TypeID, 0, len(t.ElementTypes)+1)
		for _, typeRef := range t.ElementTypes {
			held = append(held, typeRef.Target)
		}
		if t.Rest != nil {
			held = append(held, t.Rest.Target)
		}
		return held
	default:
		return ir.ComposedOf(typeDef)
	}
}

// composedMember is where model declares a member named wire that takes an
// identity in the composed namespace, which no schema occupies:
// <model>/allOf/properties/<name>, and one allOf deeper for a model the merge
// composed, a field's composition or a distributed variant, since the schema
// written at its pointer may settle a member of that name too. No schema is
// written at an allOf, so neither path is a declaration's.
func composedMember(documentIDNamespace ids.DocumentIDNamespace, model *ir.Model, wire string) jsontext.Pointer {
	return settledAt(model, wire, documentIDNamespace.ComposedType(model.Provenance.Pointer) == model.ID)
}

// settledAt is composedMember's path for model, one allOf deeper where deeper.
func settledAt(model *ir.Model, wire string, deeper bool) jsontext.Pointer {
	at := model.Provenance.Pointer + ids.Ptr("allOf")
	if deeper {
		at += ids.Ptr("allOf")
	}
	return at + ids.Ptr("properties", wire)
}

// assembledFrom returns where the model writes each of decls, a member's
// declarations: an entry bringing one, or its own. A member declared where no
// schema is written is assembled from them, so it is credited to an overlay
// that wrote each (provenance.Attribution.WriterOf).
func assembledFrom(decls []declaration) []jsontext.Pointer {
	out := make([]jsontext.Pointer, len(decls))
	for i, declaration := range decls {
		out[i] = declaration.assemblyPointer()
	}
	return out
}

// isFromEntry reports whether declarationValue is a declaration an entry brings,
// which another model holds.
func isFromEntry(declarationValue declaration) bool { return declarationValue.via != nil }

// heldAlone reports whether no model but this one holds declared, its own
// declaration, so the member it decides may keep declared's identity: declared
// is written inside the model's schema, as the body a distributed variant
// shares with its siblings is not, and no schema between the two serves as a
// node of its own (Merger.carriedApart).
func (idx *ModelPropertyDeclarations) heldAlone(merger Merger, declared ir.Property) bool {
	model, at := idx.m.Provenance.Pointer, declared.Provenance
	return model.Contains(at.Pointer) && !merger.carriedApart(at, model)
}

// place writes property as the model's property at pos, or appends it where pos
// is -1. A discriminator naming the property it replaces names property, and so
// does one naming by its name a member the model did not declare when the walk
// read it, which the model now declares
// (docs/compilers/openapi.md#discriminator).
func (idx *ModelPropertyDeclarations) place(pos int, property ir.Property) {
	discriminator := idx.m.Discriminator
	if pos < 0 {
		idx.m.Properties = append(idx.m.Properties, property)
		if discriminator != nil && discriminator.Property == "" && discriminator.PropertyName != "" && discriminator.PropertyName == property.Name.Source {
			discriminator.Property, discriminator.PropertyName = property.ID, ""
		}
		return
	}
	if discriminator != nil && discriminator.Property == idx.m.Properties[pos].ID {
		discriminator.Property = property.ID
	}
	idx.m.Properties[pos] = property
}

// deciding returns diags, each listing id, the property the fold decided,
// among what it concerns (ir.RelatedDecided), at the source and pointer of
// model, the place of the model declaring it: every model composing the
// declarations a report is about draws it alike, and the run says it once for
// all of them, naming each (ReportOnce), where one node named beside its place
// could not say which.
func deciding(diags []ir.Diagnostic, id ir.PropertyID, model ir.Provenance) []ir.Diagnostic {
	for i := range diags {
		diags[i].Related = append(diags[i].Related, ir.Related{
			Role: ir.RelatedDecided, Provenance: ir.Provenance{Source: model.Source, Pointer: model.Pointer, Node: string(id)},
		})
	}
	return diags
}

// candidate is a declaration one of the model's parts brings, and that part.
type candidate struct {
	decl Declared
	part int
	// listed is where the candidate sits in the list its caller hands
	// candidatesNotReadElsewhere, so the caller reads what it knows of each candidate left.
	listed int
}

// entryDeclarations returns, by wire name, the declarations the model's parts bring, as
// tables holds them, each read where the walk met the entry naming its part
// (parts), and the one declaration each name its parts leave one of. A
// declaration two parts bring is read once, at the first, and one within
// another's composition is left out: the model composing it narrows it there
// already (candidatesNotReadElsewhere). A part on a cycle may hold the model's own declaration,
// which the model reads as its own, not taken from an entry.
func (idx *ModelPropertyDeclarations) entryDeclarations(merger Merger, tables map[ir.TypeID]RedeclaredWireNameTable) (map[string][]declaration, RedeclaredWireNameTable) {
	parts := idx.parts()
	byWire := map[string][]candidate{}
	for i, part := range parts {
		for wire, declared := range tables[part.target] {
			if declared.Owner != idx.m.ID {
				byWire[wire] = append(byWire[wire], candidate{decl: declared, part: i})
			}
		}
	}
	out, inherited := map[string][]declaration{}, RedeclaredWireNameTable{}
	for _, wire := range slices.Sorted(maps.Keys(byWire)) {
		left := candidatesNotReadElsewhere(merger.Walk, byWire[wire])
		for _, cd := range left {
			out[wire] = append(out[wire], declarationFromEntry(cd.decl, &parts[cd.part]))
		}
		if len(left) == 1 {
			inherited[wire] = left[0].decl
		}
	}
	return out, inherited
}

// candidatesNotReadElsewhere returns cs, one name's candidates in part order, but those it reads
// elsewhere: one an earlier part brings, or one whose model another
// candidate's composes without being composed by it in turn, as two models on
// a cycle each compose the other. The walk answers what composes what
// (FieldDeclarationContext.IsComposedOf) at any depth, so no cut decides
// which candidates remain.
func candidatesNotReadElsewhere(walk FieldDeclarationContext, cs []candidate) []candidate {
	type key struct {
		owner ir.TypeID
		id    ir.PropertyID
	}
	var owners []ir.TypeID
	for _, cd := range cs {
		if !slices.Contains(owners, cd.decl.Owner) {
			owners = append(owners, cd.decl.Owner)
		}
	}
	entryDeclarations := map[key]bool{}
	var out []candidate
	for _, cd := range cs {
		keyValue := key{owner: cd.decl.Owner, id: cd.decl.Property.ID}
		if entryDeclarations[keyValue] {
			continue
		}
		entryDeclarations[keyValue] = true
		within := func(by ir.TypeID) bool {
			return by != cd.decl.Owner && walk.IsComposedOf(by, cd.decl.Owner) && !walk.IsComposedOf(cd.decl.Owner, by)
		}
		if !slices.ContainsFunc(owners, within) {
			out = append(out, cd)
		}
	}
	return out
}

// parts returns the types the model composes (ir.ComposedOf), each with the
// entry naming it: the first the walk met, or one at the model, read first,
// where none does. A type written twice brings its declarations once
// (candidatesNotReadElsewhere).
func (idx *ModelPropertyDeclarations) parts() []composedEntry {
	var out []composedEntry
	for _, target := range ir.ComposedOf(idx.m) {
		at := slices.IndexFunc(idx.entries, func(composedEntryValue composedEntry) bool { return composedEntryValue.target == target })
		if at < 0 {
			out = append(out, composedEntry{target: target, at: idx.m.Provenance.Pointer})
			continue
		}
		out = append(out, idx.entries[at])
	}
	return out
}

// TakenOutside returns the declaration of member a flattening takes but those of
// from: a composition on a cycle reaches from in turn, whose declarations from
// holds already, so the one taken before them is used instead. It is false where
// every declaration is from's.
func TakenOutside(member ir.FlatProperty, from ir.TypeID) (ir.PropertyDecl, bool) {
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
	declarationValue := declaration{property: *from.Property, order: via.order, via: via, typeAt: from.TypeAt, owner: from.Owner,
		valueWrittenAt: from.ValueAt}
	if declarationValue.property.Secret {
		declarationValue.secretBy = declarationValue.property.Provenance.Inferred
	}
	return declarationValue
}

// inOrder returns own and carried, the declarations of one member, in the
// order the walk met them.
func inOrder(own, entryDeclarations []declaration) []declaration {
	out := slices.Concat(own, entryDeclarations)
	slices.SortStableFunc(out, func(a, b declaration) int { return cmp.Compare(a.order, b.order) })
	return out
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "github.com/dexpace/morphic/stronglyconnected"

// FlattenedModel is the shape of a model across its composition, as
// [FlattenedProperties] computes it (docs/ir/models.md#the-flattening), and
// [NarrowedShapes] for each shape over a union: its properties, and which of
// them are required, redacted or deprecated, while each model's catch-all stays
// its own. It points into the registry it was computed from and copies no
// property, so it describes that registry as it was; a caller that changes the
// registry flattens again.
type FlattenedModel struct {
	// Properties are the members, one per wire name, each at the place the walk
	// first reads its wire name.
	Properties []FlatProperty
	// Undeclared are the names a RequiredProperties along the walk lists that no member
	// carries, once each, in the order the walk reads them: members only a
	// catch-all governs.
	Undeclared []string
	// Unflattened are the targets of the composition entries along the walk
	// that name no model once read through alias scalars, once each, in the
	// order the walk reads them, a variant read in a union's place as its
	// union writes it. What such a conjunct contributes is no property, so its
	// consumer lowers it.
	Unflattened []TypeID
}

// FlatProperty is one member of a [FlattenedModel]: the declaration it takes, the
// other declarations of its wire name, whether an instance must carry it,
// whether its value is redacted, and whether it is deprecated.
type FlatProperty struct {
	// PropertyDecl is the declaration the member takes: the last of its wire
	// name the walk reads, so a model's declaration overrides that of every
	// model it composes that does not compose it in turn.
	PropertyDecl
	// Overridden are the member's other declarations, once each, in the order
	// the walk first reads them.
	Overridden []PropertyDecl
	// Deprecation is the member's deprecation, nil where none of its
	// declarations states one. Like Required, it accumulates over every
	// declaration; it points at the Deprecation of the last declaration the
	// walk reads that states one, the taken one's where it does.
	Deprecation *Deprecation
	// Required reports that an instance must carry the member: one of its
	// declarations is Required, or a model along the walk lists its wire name
	// in RequiredProperties.
	Required bool
	// Secret reports that the member's value is redacted: one of its
	// declarations is Secret, or is of a type that is Sensitive or whose Base
	// reaches one. Like Required, it accumulates over every declaration.
	Secret bool
}

// PropertyDecl is one property declaration and the model declaring it.
type PropertyDecl struct {
	// Owner is the model whose Properties hold Property.
	Owner TypeID
	// Property points at the declaration in Owner's Properties.
	Property *Property
}

// FlattenedProperties returns the shape of the model root names across its
// composition (docs/ir/models.md#the-flattening). Root and each composition
// entry are read through alias scalars. The walk goes depth first, following a
// model's Base, then Implements, then Mixins, and reads each model's own
// properties after those of every model it composes that does not compose it
// too: layout order. It reads the declarations [ExposedProperties] reaches, one
// member per wire name, a later declaration overriding an earlier one in its
// place. A root naming no model has an empty shape; a cyclic composition is
// read to its fixpoint. It writes nothing to types.
func FlattenedProperties(types TypeRegistry, root TypeID) FlattenedModel {
	walk := flattener{
		types:       types,
		sensitivity: SensitivityLookup{types: types},
	}
	return walk.flatten(root)
}

// FlattenedView flattens models across one registry
// (docs/ir/models.md#the-flattening), sharing the alias scalar and sensitivity
// reads across [FlattenedView.Flatten] calls so a chain many models name is
// walked once per reader. Like a [FlattenedModel], it describes the registry as it
// was when it read it. A FlattenedView is not safe for concurrent use.
type FlattenedView struct {
	types TypeRegistry
	// aliases is the index the reader builds on first alias scalar use,
	// counting in aliasReads the alias scalars it reads.
	aliases     *AliasChainIndex
	aliasReads  *int
	sensitivity SensitivityLookup
	// steps counts what every Flatten call has read: each composition entry
	// and model end, alias scalar, property, RequiredProperties name, and type a
	// redaction is read off.
	steps int
}

// NewFlattenedView returns a FlattenedView over types that has read
// nothing.
func NewFlattenedView(types TypeRegistry) *FlattenedView {
	return &FlattenedView{
		types:       types,
		sensitivity: SensitivityLookup{types: types},
	}
}

// Flatten returns the same [FlattenedModel] as [FlattenedProperties](types, root),
// reusing the alias scalar and sensitivity reads earlier calls recorded.
func (r *FlattenedView) Flatten(root TypeID) FlattenedModel {
	walk := flattener{
		types:       r.types,
		aliases:     r.aliases,
		aliasReads:  r.aliasReads,
		sensitivity: r.sensitivity,
	}
	flattening := walk.flatten(root)
	r.aliases = walk.aliases
	r.aliasReads = walk.aliasReads
	r.sensitivity = walk.sensitivity
	r.steps += walk.steps
	return flattening
}

// flattener is the state of one [FlattenedProperties] walk.
type flattener struct {
	types TypeRegistry
	// aliases is the index a walk of a registry builds on first use (resolve),
	// counting in aliasReads the alias scalars it reads.
	aliases    *AliasChainIndex
	aliasReads *int
	// met marks each entry target naming no model the walk has recorded.
	met map[TypeID]bool
	// finished are the models the walk has left, every entry of theirs
	// followed, but has yet to read, in the order it left them.
	finished []frame
	// members are the wire names read so far, in layout order, and index
	// places each name among them.
	members []member
	index   map[string]int
	// requires are the names a RequiredProperties lists, once each, in layout order.
	requires []string
	required map[string]bool
	// unflattened are the entry targets naming no model, in walk order.
	unflattened []TypeID
	// sensitivity caches sensitivity reads across one walk or one reader.
	sensitivity SensitivityLookup
	// steps counts what the walk reads: each entry and model end, alias
	// scalar, property and RequiredProperties name, and each type a redaction is read
	// off.
	steps int
	// narrow is what a [NarrowedShapes] walk reads beside the flattening, nil
	// in a [FlattenedProperties] walk.
	narrow *narrowState
	// query is the one member a [PropertyLookup] walk reads in place of every
	// member, nil in any other walk.
	query *memberQuery
}

// member is one wire name's declarations, in the order the walk reads them.
type member struct {
	reads []PropertyDecl
}

// frame is a model the walk has met, a vertex of the composition it searches.
type frame struct {
	id    TypeID
	model *Model
}

// flatten is [FlattenedProperties] over f's registry.
func (f *flattener) flatten(root TypeID) FlattenedModel {
	if !f.read(root) {
		return FlattenedModel{}
	}
	return f.result()
}

// read walks the model root names, read through alias scalars, and returns
// false where it names no model, which has no member to read.
func (f *flattener) read(root TypeID) bool {
	id := f.resolve(root)
	model, ok := f.typeAt(id).(*Model)
	if !ok || model == nil {
		return false
	}
	if f.narrow != nil {
		f.narrow.root = id
	}
	f.walk(id, model)
	return true
}

// typeAt returns the node the registry holds at id, nil where it holds none.
func (f *flattener) typeAt(id TypeID) TypeDef {
	return f.types[id]
}

// walk reads the model id names and every model it composes in layout order.
// It reads each strongly connected component of the composition as it closes,
// so a model is read after every model it composes, unless that one composes
// it too; the models of one component are read in the order the walk left
// them. Each model is met once, so the walk follows at most every entry of the
// models it meets.
func (f *flattener) walk(id TypeID, model *Model) {
	f.met = map[TypeID]bool{}
	f.index = map[string]int{}
	stronglyconnected.NewSearch[frame](f).From(frame{id: id, model: model})
}

// Edge returns the model from's composition entry at index composes in, which
// the search follows, an entry naming no model leading to none (parent), and
// false past from's last entry. Each call is a step.
func (f *flattener) Edge(from frame, index int) (to frame, follow, more bool) {
	f.steps++
	target, more := entry(from.model, index)
	if !more {
		return frame{}, false, false
	}
	id, model, isModel := f.parent(target)
	return frame{id: id, model: model}, isModel, true
}

// LeaveVertex records that the walk has followed every entry of left, which it
// reads once its component closes.
func (f *flattener) LeaveVertex(leftFrame frame) {
	f.finished = append(f.finished, leftFrame)
}

// CloseComponent reads the models of a component as it closes: the last of the
// models the walk has left and not read, as many as members holds, in the
// order it left them. A narrowing walk records first the component holding its
// root, the first model met, which is the last to close.
func (f *flattener) CloseComponent(members []frame) {
	since := len(f.finished) - len(members)
	if f.narrow != nil && members[0].id == f.narrow.root {
		f.narrow.readRoot(f.finished[since:])
	}
	for _, memberFrame := range f.finished[since:] {
		f.emit(memberFrame.id, memberFrame.model)
	}
	f.finished = f.finished[:since]
}

// entry returns the target of model's i-th composition entry, counting its Base
// where it has one, then its Implements, then its Mixins, and false past the
// last.
func entry(model *Model, i int) (TypeID, bool) {
	if model.Base != nil {
		if i == 0 {
			return model.Base.Target, true
		}
		i--
	}
	if i < len(model.Implements) {
		return model.Implements[i].Target, true
	}
	i -= len(model.Implements)
	if i < len(model.Mixins) {
		return model.Mixins[i].Target, true
	}
	return "", false
}

// parent returns the model an entry naming target composes in, read through
// alias scalars and, in a [NarrowedShapes] walk, through the variant it reads
// in a union's place, and false where it names none. An entry naming no model
// is recorded as unflattened, as written or as the variant taking its place
// writes it, the first time the walk reads it, and an unset one names nothing
// at all.
func (f *flattener) parent(target TypeID) (TypeID, *Model, bool) {
	if target == "" {
		return "", nil, false
	}
	id := f.resolve(target)
	if f.narrow != nil {
		target, id = f.substitute(target, id)
	}
	model, ok := f.typeAt(id).(*Model)
	if !ok || model == nil {
		if !f.met[target] {
			f.met[target] = true
			f.unflattened = append(f.unflattened, target)
		}
		if f.narrow != nil {
			f.narrow.meet(f.types, id)
		}
		return "", nil, false
	}
	return id, model, true
}

// resolve returns the type id names: id itself unless it names an alias scalar,
// else the type at the end of its chain, or on a cyclic chain one of the
// cycle's scalars, which is no model either way. A walk or reader reads each
// scalar once, through an alias index, and takes a step for each alias that
// index reads beside the one for id, as a walk reading each chain one hop at a
// time, and each once, would.
func (f *flattener) resolve(id TypeID) TypeID {
	f.steps++
	if _, alias := AliasBase(f.types, id); !alias {
		return id
	}
	if f.aliases == nil {
		f.aliases, f.aliasReads = registryAliasIndex(f.types)
	}
	read := *f.aliasReads
	end, _ := f.aliases.End(id)
	f.steps += *f.aliasReads - read
	return end
}

// registryAliasIndex returns an index over types and the count of the alias
// scalars it has read.
func registryAliasIndex(types TypeRegistry) (*AliasChainIndex, *int) {
	reads := new(int)
	return NewAliasChainIndex(func(id TypeID) (TypeDef, bool) {
		typeDef, held := types[id]
		if _, alias := AliasBase(types, id); alias {
			*reads++
		}
		return typeDef, held
	}), reads
}

// emit reads the model id names: each of its own properties, in source order,
// as a declaration of its wire name, and each name its RequiredProperties lists. A
// [PropertyLookup] walk reads the declaration of its one wire name alone.
func (f *flattener) emit(id TypeID, model *Model) {
	if f.query != nil {
		f.steps++
		f.query.emit(id, model)
		return
	}
	for i := range model.Properties {
		f.steps++
		propertyDecl := PropertyDecl{Owner: id, Property: &model.Properties[i]}
		wire := propertyDecl.Property.EffectiveWireName()
		at, known := f.index[wire]
		if !known {
			at = len(f.members)
			f.index[wire] = at
			f.members = append(f.members, member{})
		}
		f.members[at].reads = append(f.members[at].reads, propertyDecl)
	}
	for _, name := range model.RequiredProperties {
		f.steps++
		if f.required[name] {
			continue
		}
		if f.required == nil {
			f.required = map[string]bool{}
		}
		f.required[name] = true
		f.requires = append(f.requires, name)
	}
}

// result assembles the walk's members, the RequiredProperties names no member declares,
// and the entries naming no model.
func (f *flattener) result() FlattenedModel {
	out := FlattenedModel{Unflattened: f.unflattened}
	if len(f.members) > 0 {
		out.Properties = make([]FlatProperty, len(f.members))
	}
	before := f.sensitivity.steps
	for i, mb := range f.members {
		out.Properties[i] = f.flat(mb)
	}
	f.steps += f.sensitivity.steps - before
	for _, name := range f.requires {
		if _, declared := f.index[name]; !declared {
			out.Undeclared = append(out.Undeclared, name)
		}
	}
	return out
}

// flat returns the member as a FlatProperty: the declaration taken takes it,
// and every other is overridden, listed at its first reading.
func (f *flattener) flat(mb member) FlatProperty {
	last := taken(mb.reads)
	fp := FlatProperty{PropertyDecl: last, Required: f.required[last.Property.EffectiveWireName()]}
	var listed map[PropertyID]bool
	for _, propertyDecl := range mb.reads {
		fp.Required = fp.Required || propertyDecl.Property.Required
		fp.Secret = fp.Secret || propertyDecl.Property.Secret || f.sensitivity.Sensitive(propertyDecl.Property.Type.Target)
		if propertyDecl.Property.Deprecation != nil {
			fp.Deprecation = propertyDecl.Property.Deprecation
		}
		if propertyDecl.Property.ID == last.Property.ID || listed[propertyDecl.Property.ID] {
			continue
		}
		if listed == nil {
			listed = map[PropertyID]bool{}
		}
		listed[propertyDecl.Property.ID] = true
		fp.Overridden = append(fp.Overridden, propertyDecl)
	}
	return fp
}

// taken returns the declaration a member takes of reads, its wire name's
// declarations in the order the walk reads them, which holds one at least: the
// last. It is the one rule [FlattenedProperties] and [PropertyLookup] take a
// declaration by, so a change to it changes both.
func taken(reads []PropertyDecl) PropertyDecl {
	return reads[len(reads)-1]
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// PropertyLookup reads single members of the flattenings of one registry's
// models, for a reader asking a model for a name or two rather than for its
// whole shape. It runs the walk [FlattenedProperties] runs, so the two take the
// same declaration, but reads each model's own properties through an index of
// them by wire name, made at the model's first read and kept. A read costs the
// root's composition, and each model's properties once per reader. Like a
// [FlattenedModel], it describes the registry as it was when it read it. A
// PropertyLookup is not safe for concurrent use.
type PropertyLookup struct {
	types TypeRegistry
	// own places, for each model read, each wire name among its own
	// properties: the index of each declaring it, in source order.
	own map[TypeID]map[string][]int
	// aliases is the index the reader builds on first alias scalar use,
	// counting in aliasReads the alias scalars it reads.
	aliases    *AliasChainIndex
	aliasReads *int
	// steps counts what every read has read: the steps of each walk, as a
	// flattening counts them, and each property an index was made of.
	steps int
}

// NewPropertyLookup returns a PropertyLookup over types that has read nothing.
func NewPropertyLookup(types TypeRegistry) *PropertyLookup {
	return &PropertyLookup{types: types, own: map[TypeID]map[string][]int{}}
}

// Property returns the declaration FlattenedProperties(types, root) takes for
// wire, and false where that flattening holds no such member: where root
// names no model, read through alias scalars, or none it composes declares
// the name.
func (r *PropertyLookup) Property(root TypeID, wire string) (PropertyDecl, bool) {
	query := memberQuery{reader: r, wire: wire}
	walk := flattener{
		types:      r.types,
		aliases:    r.aliases,
		aliasReads: r.aliasReads,
		query:      &query,
	}
	walk.read(root)
	r.aliases = walk.aliases
	r.aliasReads = walk.aliasReads
	r.steps += walk.steps
	if len(query.reads) == 0 {
		return PropertyDecl{}, false
	}
	return taken(query.reads), true
}

// memberQuery is the one wire name a PropertyLookup's walk reads, and the
// declarations of it the walk has read, in its order.
type memberQuery struct {
	reader *PropertyLookup
	wire   string
	reads  []PropertyDecl
}

// emit reads the model id names for the query's wire name, through the
// model's own index: each of its own declarations of the name, in source
// order, as a flattening's walk reads them.
func (q *memberQuery) emit(id TypeID, model *Model) {
	for _, i := range q.reader.ownIndex(id, model)[q.wire] {
		q.reads = append(q.reads, PropertyDecl{Owner: id, Property: &model.Properties[i]})
	}
}

// ownIndex returns the index of the model model, which id names, by the wire
// names of its own properties, made at its first read.
func (r *PropertyLookup) ownIndex(id TypeID, model *Model) map[string][]int {
	if own, read := r.own[id]; read {
		return own
	}
	own := make(map[string][]int, len(model.Properties))
	for i := range model.Properties {
		r.steps++
		wire := model.Properties[i].EffectiveWireName()
		own[wire] = append(own[wire], i)
	}
	r.own[id] = own
	return own
}

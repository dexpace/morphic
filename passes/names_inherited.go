// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

import (
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// inherited reads the members a model exposes, its own properties and those it
// inherits, for two spellings of one neutral name that first meet there: a
// derived model's property beside its base's, or two mixins' properties. Every
// model's own properties are read as one list first, and only the models where
// two spellings can first meet are flattened, so a document with no such set
// costs the list, and a hierarchy is not flattened once a model deep. A model
// below the one that met the pair is not told again.
func (c *nameCheck) inherited(doc *ir.Document) {
	ids := liveTypeIDs(doc)
	c.owners, c.wires = c.owners[:0], c.wires[:0]
	c.reader.entries = c.reader.entries[:0]
	for k, id := range ids {
		model, ok := doc.Types[id].(*ir.Model)
		if !ok {
			continue
		}
		for i := range model.Properties {
			c.reader.entries = append(c.reader.entries, entryFromNaming(model.Properties[i].Name))
			c.owners = append(c.owners, int32(k))
			c.wires = append(c.wires, model.Properties[i].WireName)
		}
	}
	if !c.reader.read(byWords) || len(c.reader.shared) == 0 {
		return
	}
	var facts *irfacts.Index
	for _, id := range c.candidateModels(doc, ids) {
		if facts == nil {
			facts = irfacts.New(doc)
		}
		c.exposed(doc, facts, id)
	}
}

// candidateModels returns, sorted, the models to flatten: each owner of a
// property of a set of one neutral name spelled on the wire two ways that
// composes anything, and each model composing two or more. None where no set
// has distinct wire names.
func (c *nameCheck) candidateModels(doc *ir.Document, ids []ir.TypeID) []ir.TypeID {
	var models []ir.TypeID
	candidate := false
	for _, first := range c.reader.shared {
		if !c.hasDistinctWireNames(first) {
			continue
		}
		candidate = true
		for i := first; i >= 0; i = c.reader.later[i] {
			id := ids[c.owners[i]]
			if model, ok := doc.Types[id].(*ir.Model); ok && entries(model) > 0 {
				models = append(models, id)
			}
		}
	}
	if !candidate {
		return nil
	}
	for _, id := range ids {
		if model, ok := doc.Types[id].(*ir.Model); ok && entries(model) >= 2 {
			models = append(models, id)
		}
	}
	slices.Sort(models)
	return slices.Compact(models)
}

// hasDistinctWireNames reports whether the set from first holds two properties
// of different wire names.
func (c *nameCheck) hasDistinctWireNames(first int) bool {
	for i := c.reader.later[first]; i >= 0; i = c.reader.later[i] {
		if c.wires[i] != c.wires[first] {
			return true
		}
	}
	return false
}

// entries counts the composition entries of model: its base, the interfaces it
// implements and its mixins.
func entries(model *ir.Model) int {
	composedCount := len(model.Implements) + len(model.Mixins)
	if model.Base != nil {
		composedCount++
	}
	return composedCount
}

// exposed reads the members the model id exposes as one scope and reports each
// set of one neutral name the model is the first to combine.
func (c *nameCheck) exposed(doc *ir.Document, facts *irfacts.Index, id ir.TypeID) {
	fl := ir.FlattenedProperties(doc.Types, id)
	members := fl.Properties
	c.reader.entries = c.reader.entries[:0]
	for i := range members {
		c.reader.entries = append(c.reader.entries, entryFromNaming(members[i].Property.Name))
	}
	c.reader.read(byWords)
	c.reader.wordless = c.reader.wordless[:0]
	c.reader.shared = slices.DeleteFunc(c.reader.shared, func(first int) bool {
		return !c.first(doc, facts, id, members, first)
	})
	if len(c.reader.shared) == 0 {
		return
	}
	c.reader.report(scope{in: "model", id: string(id), one: "exposed property", many: "exposed properties",
		ids: idsOf(len(members), func(i int) string { return memberLabel(doc, id, members[i].PropertyDecl) })})
}

// first reports whether the model id is the first to combine the set of
// members from first: not where its own scope reports it, with every member
// its own, and not where a model it composes already exposed two of them.
func (c *nameCheck) first(doc *ir.Document, facts *irfacts.Index, id ir.TypeID, members []ir.FlatProperty, first int) bool {
	owned, total := 0, 0
	for i := first; i >= 0; i = c.reader.later[i] {
		total++
		if members[i].Owner == id {
			owned++
		}
	}
	if owned == total {
		return false
	}
	if owned > 0 {
		return true
	}
	model, ok := doc.Types[id].(*ir.Model)
	return !ok || !slices.ContainsFunc(entryTargets(model), func(target ir.TypeID) bool {
		exposing := 0
		for i := first; i >= 0; i = c.reader.later[i] {
			if facts.Exposes(target, members[i].Property.ID) {
				exposing++
			}
		}
		return exposing >= 2
	})
}

// entryTargets lists the types model's composition entries name.
func entryTargets(model *ir.Model) []ir.TypeID {
	targets := make([]ir.TypeID, 0, entries(model))
	if model.Base != nil {
		targets = append(targets, model.Base.Target)
	}
	for i := range model.Implements {
		targets = append(targets, model.Implements[i].Target)
	}
	for i := range model.Mixins {
		targets = append(targets, model.Mixins[i].Target)
	}
	return targets
}

// memberLabel names a member by its index in its owner's properties, and the
// owner where that is not the model id whose members are read.
func memberLabel(doc *ir.Document, id ir.TypeID, decl ir.PropertyDecl) string {
	label := "?"
	if owner, ok := doc.Types[decl.Owner].(*ir.Model); ok {
		for k := range owner.Properties {
			if &owner.Properties[k] == decl.Property {
				label = strconv.Itoa(k)
				break
			}
		}
	}
	if decl.Owner != id {
		label += " of model " + string(decl.Owner)
	}
	return label
}

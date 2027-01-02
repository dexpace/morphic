// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

import (
	"context"
	"maps"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchmap"
)

var _ Pass = NameCollisions{}

// NameCollisionsPassName is the stable name of the [NameCollisions] pass.
const NameCollisionsPassName = "names"

// NameCollisions reports what a document's names leave to its targets: entities
// of one scope whose names a target may render alike, which only its collision
// rule can then tell apart (docs/emitters/refine/naming.md), and a name with no
// word character, which a target names from its characters
// (docs/ir/naming.md#names-one-scope-shares). It is an analysis, so Run hands
// back the document it was given, and it holds no state, so it is safe for
// concurrent use.
type NameCollisions struct{}

// Name returns [NameCollisionsPassName].
func (NameCollisions) Name() string { return NameCollisionsPassName }

// Run returns doc unchanged, with what checkNames reports about it, or with
// nothing once ctx is done.
func (NameCollisions) Run(ctx context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	diags, err := checkNames(ctx, doc)
	if err != nil {
		return doc, nil
	}
	return doc, diags
}

// nameCheck drives the scope families of [NameCollisions] over one [nameReader]
// and keeps the per-family scratch buffers used by union variants and inherited
// properties.
type nameCheck struct {
	reader nameReader
	// variants maps each type a union's variants name to the first naming it.
	variants scratchmap.Map[ir.TypeID, int]
	// owners and wires hold, for each entry of the models' own properties read
	// as one list, the index of the model that declares it and its wire name.
	owners []int32
	wires  []string
}

// checkNames reads every scope whose names a target renders into one
// namespace, a family of scopes at a time, and returns what they report, or
// ctx's error alone once ctx is done. It asks ctx before each family and after
// the last, so a cancel waits out one at most. Servers, channels, messages, a
// field's arguments and a resource's identifiers and properties wait for a
// target to name them (GitHub #1413), and a service's renames for a compiler to
// write one (GitHub #1419).
func checkNames(ctx context.Context, doc *ir.Document) ([]ir.Diagnostic, error) {
	if doc == nil {
		return nil, nil
	}
	var check nameCheck
	for _, family := range check.families() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		family(doc)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return check.reader.diags, nil
}

// families returns the families of scopes c reads, in the order they report.
func (c *nameCheck) families() []func(*ir.Document) {
	return []func(*ir.Document){c.services, c.groups, c.headers, c.types, c.auth, c.inherited}
}

// services reads the document's services as one scope.
func (c *nameCheck) services(doc *ir.Document) {
	svcs := doc.Services
	if c.reader.readScope(byWords, len(svcs), func(i int) ir.Naming { return svcs[i].Name }) {
		c.reader.report(scope{one: "service", many: "services",
			ids: idsOf(len(svcs), func(i int) string { return string(svcs[i].ID) })})
	}
}

// groups reads each service's top-level groups, and below them each group's
// groups, its operations and each operation's parameters. Groups past
// ir.ForEachGroup's bounds go unread, which validate reports as
// ir/walk-truncated. An operation overloading another (OverloadOf) is compared
// like any other, as no compiler sets one yet.
func (c *nameCheck) groups(doc *ir.Document) {
	for _, svc := range doc.Services {
		c.groupList("service", string(svc.ID), svc.Groups)
	}
	ir.ForEachGroup(doc, func(operationGroup ir.OperationGroup) {
		c.groupList("operation group", string(operationGroup.ID), operationGroup.Groups)
		operations := operationGroup.Operations
		if c.reader.readScope(byWords, len(operations), func(i int) ir.Naming { return operations[i].Name }) {
			c.reader.report(scope{in: "operation group", id: string(operationGroup.ID), one: "operation", many: "operations",
				ids: idsOf(len(operations), func(i int) string { return string(operations[i].ID) })})
		}
		for i := range operations {
			c.params(operations[i].ID, operations[i].Params)
			c.choices(operations[i].ID, operations[i].ParamChoices)
		}
	})
}

// groupList reads groups, held by the in named id, as one scope compared
// without word breaks.
func (c *nameCheck) groupList(in, id string, groups []ir.OperationGroup) {
	if c.reader.readScope(byJoinedWords, len(groups), func(i int) ir.Naming { return groups[i].Name }) {
		c.reader.report(scope{in: in, id: id, one: "operation group", many: "operation groups",
			ids: idsOf(len(groups), func(i int) string { return string(groups[i].ID) })})
	}
}

// params reads the parameters of the operation operation as one scope.
func (c *nameCheck) params(operation ir.OperationID, params []ir.Parameter) {
	if c.reader.readScope(byWords, len(params), func(i int) ir.Naming { return params[i].Name }) {
		c.reader.report(scope{in: "operation", id: string(operation), one: "parameter", many: "parameters",
			ids: idsOf(len(params), func(i int) string { return string(params[i].ID) })})
	}
}

// choices reads the parameter choices of the operation operation as one scope,
// and each choice's variants as one of its own. Neither holds an ID, so an
// entry is named by its index, and a target tells two named alike apart by
// position.
func (c *nameCheck) choices(operation ir.OperationID, choices []ir.ParamChoice) {
	if c.reader.readScope(byWords, len(choices), func(i int) ir.Naming { return choices[i].Name }) {
		c.reader.report(scope{in: "operation", id: string(operation), one: "parameter choice", many: "parameter choices",
			disambiguator: "position"})
	}
	for i := range choices {
		variants := choices[i].Variants
		if c.reader.readScope(byWords, len(variants), func(k int) ir.Naming { return variants[k].Name }) {
			c.reader.report(scope{in: "parameter choice " + strconv.Itoa(i) + " of operation", id: string(operation),
				one: "variant", many: "variants", disambiguator: "position"})
		}
	}
}

// types reads the parts of every live type, each type's as one scope, and then
// the declared types as one scope of their own, compared without word breaks.
// An anonymous type is left out of that one: a target may inline it rather
// than name it, and its hint is a suggestion, which a target names after a
// declared name of its rank (docs/emitters/refine/naming.md). So is a type a
// target resolves through its type table, which it never declares.
func (c *nameCheck) types(doc *ir.Document) {
	ids := liveTypeIDs(doc)
	for _, id := range ids {
		c.typeParts(id, doc.Types[id])
	}
	declared := ids[:0]
	c.reader.entries = c.reader.entries[:0]
	for _, id := range ids {
		typeDef := doc.Types[id]
		if typeDef.Common().Anonymous || builtIn(typeDef) {
			continue
		}
		declared = append(declared, id)
		c.reader.entries = append(c.reader.entries, entryFromNaming(typeDef.Common().Name))
	}
	if c.reader.read(byJoinedWords) {
		c.reader.report(scope{one: "type", many: "types",
			ids: idsOf(len(declared), func(i int) string { return string(declared[i]) })})
	}
}

// builtIn reports whether typeDef is a type a target resolves through its type
// table, by its primitive or identity, rather than declares: a primitive, an
// any node or an external (docs/emitters/contract/type-table.md).
func builtIn(typeDef ir.TypeDef) bool {
	switch typeDef.(type) {
	case *ir.Primitive, *ir.Any, *ir.External:
		return true
	case *ir.Scalar, *ir.Model, *ir.Union, *ir.Enum, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal:
	default:
	}
	return false
}

// typeParts reads the named parts of the type at id, its properties, members
// or variants, as one scope, a union's variants compared without word breaks.
// A model's are its own properties; inherited reads the rest. A variant naming
// the type an earlier one names is read as naming nothing, which read passes
// over: the two share a name because they share a type, which the
// repeated-variant finding reports (docs/ir/unions.md#a-type-listed-twice).
func (c *nameCheck) typeParts(id ir.TypeID, typeDef ir.TypeDef) {
	switch node := typeDef.(type) {
	case *ir.Model:
		if c.reader.readScope(byWords, len(node.Properties), func(i int) ir.Naming { return node.Properties[i].Name }) {
			c.reader.report(scope{in: "model", id: string(id), one: "property", many: "properties"})
		}
	case *ir.Enum:
		if c.reader.readScope(byWords, len(node.Members), func(i int) ir.Naming { return node.Members[i].Name }) {
			c.reader.report(scope{in: "enum", id: string(id), one: "member", many: "members"})
		}
	case *ir.Union:
		first := c.firstVariants(node)
		if c.reader.readScope(byJoinedWords, len(node.Variants), func(i int) ir.Naming {
			if first[node.Variants[i].Type.Target] != i {
				return ir.Naming{}
			}
			return node.Variants[i].Name
		}) {
			c.reader.report(scope{in: "union", id: string(id), one: "variant", many: "variants",
				ids: idsOf(len(node.Variants), func(i int) string { return string(node.Variants[i].Type.Target) })})
		}
	case *ir.Primitive, *ir.Scalar, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
		// No other kind names its parts.
	default:
	}
}

// firstVariants maps each type a variant of union names to the first variant
// naming it, in a map c reuses for every union.
func (c *nameCheck) firstVariants(union *ir.Union) map[ir.TypeID]int {
	first := c.variants.Reset()
	for i, variant := range slices.Backward(union.Variants) {
		first[variant.Type.Target] = i
	}
	return first
}

// auth reads the document's auth schemes as one scope, in ID order.
func (c *nameCheck) auth(doc *ir.Document) {
	ids := slices.Sorted(maps.Keys(doc.Auth))
	c.reader.entries = c.reader.entries[:0]
	for _, id := range ids {
		c.reader.entries = append(c.reader.entries, entryFromNaming(doc.Auth[id].Name))
	}
	if c.reader.read(byWords) {
		c.reader.report(scope{one: "auth scheme", many: "auth schemes",
			ids: idsOf(len(ids), func(i int) string { return string(ids[i]) })})
	}
}

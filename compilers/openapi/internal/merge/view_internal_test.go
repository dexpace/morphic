// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// viewRegistry holds the nodes the view tests read through: an enum, a const,
// a scalar, a list, a map, a tuple and a model, each with aliases over it.
func viewRegistry() map[ir.TypeID]ir.TypeDef {
	reg := narrowingRegistry()
	alias := func(id, base ir.TypeID, typeCommon ir.TypeCommon, bounds *ir.Constraints) {
		typeCommon.ID, typeCommon.Provenance = id, ptrAt("/alias/"+jsontext.Pointer(id))
		reg[id] = &ir.Scalar{TypeCommon: typeCommon, Base: &ir.TypeRef{Target: base}, Constraints: bounds}
	}
	described := func(d string) ir.TypeCommon { return ir.TypeCommon{Docs: ir.Docs{Description: d}} }
	kept := func(key, v string) ir.Unmodeled { return ir.Unmodeled{key: {Value: ir.RawValue(v)}} }
	reg["type/E"] = &ir.Enum{ID: "type/E", Anonymous: true, Provenance: ptrAt("/E"), ValueType: ir.PrimitiveString, Sensitive: true, Closed: true,
		Docs: ir.Docs{Description: "e"}, Unmodeled: kept("openapi:x-e", "1"),
		Members: []ir.EnumMember{{ID: "enum-member/E/string:a", Value: stringValue("a")}, {ID: "enum-member/E/string:bb", Value: stringValue("bb")}}}
	reg["type/C"] = &ir.Literal{ID: "type/C", Value: stringValue("abc")}
	reg["type/OE"] = &ir.Enum{ID: "type/OE", ValueType: ir.PrimitiveString, Members: []ir.EnumMember{{ID: "enum-member/OE/string:a", Value: stringValue("a")}}}
	reg["type/S"] = &ir.Scalar{ID: "type/S", Base: &ir.TypeRef{Target: "type/primitive/string"}, Docs: ir.Docs{Description: "s"},
		Constraints: &ir.Constraints{MaxLength: new(int64(5))}}
	reg["type/L"] = &ir.List{ID: "type/L", ElementType: primitiveRef(ir.PrimitiveInt32), Constraints: &ir.Constraints{MinItems: new(int64(1))}}
	reg["type/M"] = &ir.Map{ID: "type/M", Value: primitiveRef(ir.PrimitiveInt32)}
	reg["type/T"] = &ir.Tuple{ID: "type/T", ElementTypes: []ir.TypeRef{primitiveRef(ir.PrimitiveInt32)}}
	reg["type/Model"] = declaring("type/Model")
	reg["type/Ref"] = &ir.List{ID: "type/Ref", ElementType: primitiveRef(ir.PrimitiveInt32),
		Unmodeled: kept("openapi:not", `{"$ref":"n.json"}`)}
	alias("type/E-docs", "type/E", ir.TypeCommon{Docs: ir.Docs{Description: "near"}, Unmodeled: kept("openapi:x-near", "2")}, nil)
	alias("type/E-same-key", "type/E", ir.TypeCommon{Unmodeled: kept("openapi:x-e", "3")}, nil)
	alias("type/E-over-docs", "type/E-docs", described("nearest"), nil)
	alias("type/E-max", "type/E", ir.TypeCommon{}, &ir.Constraints{MaxLength: new(int64(2))})
	alias("type/E-cut", "type/E", ir.TypeCommon{}, &ir.Constraints{MaxLength: new(int64(1))})
	alias("type/E-pattern", "type/E", ir.TypeCommon{}, &ir.Constraints{Pattern: "^a"})
	alias("type/E-foreign", "type/E", ir.TypeCommon{}, &ir.Constraints{MinItems: new(int64(1))})
	alias("type/OE-max", "type/OE", ir.TypeCommon{}, &ir.Constraints{MaxLength: new(int64(2))})
	alias("type/OE-docs", "type/OE", described("near"), nil)
	alias("type/E-docs-title", "type/E-docs", ir.TypeCommon{Docs: ir.Docs{Summary: "title", ExternalDocs: []ir.ExternalDoc{{URL: "u"}}}}, nil)
	alias("type/C-docs", "type/C", described("near"), nil)
	alias("type/C-max", "type/C", ir.TypeCommon{}, &ir.Constraints{MaxLength: new(int64(3))})
	alias("type/C-cut", "type/C", ir.TypeCommon{}, &ir.Constraints{MaxLength: new(int64(2))})
	alias("type/C-pattern", "type/C", ir.TypeCommon{}, &ir.Constraints{Pattern: "^(?=a)"})
	alias("type/C-pattern-met", "type/C", ir.TypeCommon{}, &ir.Constraints{Pattern: "^a"})
	alias("type/S-min", "type/S", ir.TypeCommon{}, &ir.Constraints{MinLength: new(int64(2))})
	alias("type/S-pattern", "type/S", ir.TypeCommon{}, &ir.Constraints{Pattern: "^a"})
	alias("type/S-pattern-b", "type/S-pattern", ir.TypeCommon{}, &ir.Constraints{Pattern: "^b"})
	alias("type/L-max", "type/L", ir.TypeCommon{}, &ir.Constraints{MaxItems: new(int64(3))})
	alias("type/L-max-docs", "type/L-max", described("near"), &ir.Constraints{MinItems: new(int64(2))})
	alias("type/L-kept", "type/L", ir.TypeCommon{Unmodeled: kept("openapi:x-k", "1")}, nil)
	alias("type/M-docs", "type/M", described("near"), &ir.Constraints{MinProperties: new(int64(1))})
	alias("type/T-docs", "type/T", described("near"), nil)
	alias("type/Model-docs", "type/Model", described("near"), nil)
	alias("type/Ref-docs", "type/Ref", described("near"), nil)
	alias("type/L-ref", "type/L", ir.TypeCommon{Unmodeled: kept("openapi:not", `{"$ref":"n.json"}`)}, nil)
	alias("type/gone", "type/absent", ir.TypeCommon{}, nil)
	alias("type/gone-deep", "type/gone", ir.TypeCommon{}, nil)
	reg["type/L-encoded"] = &ir.Scalar{ID: "type/L-encoded", Base: &ir.TypeRef{Target: "type/L"}, Encoding: &ir.Encoding{Name: "csv"}}
	return reg
}

// TestView_ReadsAnAliasAsTheNodeItRepresents pins what the judgment reads an
// alias chain as: the node it ends in, holding the bounds the chain and the node
// say together and, field by field, the detail the nearest node sets, at the
// first alias's site but for the ID, the end's, beneath which an enum's members
// are named. A chain the view cannot read so represents itself.
func TestView_ReadsAnAliasAsTheNodeItRepresents(t *testing.T) {
	t.Parallel()
	registry := testRegistryReader(stubResolve(viewRegistry()), nil)
	read := func(id ir.TypeID) ir.TypeDef {
		typeDef, ok := registry.lookup(id)
		require.True(t, ok, id)
		return registry.view(typeDef, "")
	}

	enum := openapitest.RequireKind[*ir.Enum](t, read("type/E-docs"), "an alias of an enum reads as the enum")
	assert.Equal(t, ir.TypeID("type/E"), enum.ID, "named as the enum its members are named beneath")
	assert.Equal(t, ptrAt("/alias/type/E-docs"), enum.Provenance, "written where the alias is")
	assert.False(t, enum.Anonymous, "as the alias is, not its end")
	assert.Equal(t, "near", enum.Docs.Description, "the nearest description")
	assert.True(t, enum.Sensitive, "a redaction the end asks for")
	assert.Equal(t, ir.Unmodeled{"openapi:x-e": {Value: ir.RawValue("1")}, "openapi:x-near": {Value: ir.RawValue("2")}},
		enum.Unmodeled, "every key either keeps")
	assert.Equal(t, viewRegistry()["type/E"].(*ir.Enum).Members, enum.Members)
	assert.Equal(t, ir.RawValue("1"), viewRegistry()["type/E"].Common().Unmodeled["openapi:x-e"].Value, "the end is as it was")

	same := openapitest.RequireKind[*ir.Enum](t, read("type/E-same-key"))
	assert.Equal(t, ir.RawValue("3"), same.Unmodeled["openapi:x-e"].Value, "a key both keep is the nearest's")
	nearest := openapitest.RequireKind[*ir.Enum](t, read("type/E-over-docs"))
	assert.Equal(t, "nearest", nearest.Docs.Description, "over a chain of two, the nearest alias's")
	assert.Equal(t, ir.Docs{Summary: "title", Description: "near", ExternalDocs: []ir.ExternalDoc{{URL: "u"}}},
		read("type/E-docs-title").Common().Docs, "docs read field by field: a title over an alias's description keeps it")

	_, ok := read("type/OE-docs").(*ir.Enum)
	assert.True(t, ok, "an open enum's alias bounding nothing reads as the enum")

	eMax := openapitest.RequireKind[*ir.Enum](t, read("type/E-max"),
		"an alias adding text bounds to a string enum reads as the enum holding them")
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(2))}, eMax.Constraints)
	eCut := openapitest.RequireKind[*ir.Enum](t, read("type/E-cut"),
		"a closed enum preserves its text bounds on Enum.Constraints")
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(1))}, eCut.Constraints)
	ePat := openapitest.RequireKind[*ir.Enum](t, read("type/E-pattern"),
		"a closed enum preserves its pattern on Enum.Constraints")
	assert.Equal(t, &ir.Constraints{Pattern: "^a"}, ePat.Constraints)
	oeMax := openapitest.RequireKind[*ir.Enum](t, read("type/OE-max"),
		"an open enum preserves its text bounds on Enum.Constraints")
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(2))}, oeMax.Constraints)
	lit := openapitest.RequireKind[*ir.Literal](t, read("type/C-max"), "nor of a const its value intersects")
	assert.Equal(t, stringValue("abc"), lit.Value)
	lit = openapitest.RequireKind[*ir.Literal](t, read("type/C-pattern-met"), "nor does a pattern its value intersects")
	assert.Equal(t, stringValue("abc"), lit.Value)
	assert.Equal(t, "near", read("type/C-docs").Common().Docs.Description)

	scalar := openapitest.RequireKind[*ir.Scalar](t, read("type/S-min"))
	assert.Equal(t, &ir.Constraints{MinLength: new(int64(2)), MaxLength: new(int64(5))}, scalar.Constraints, "bounds intersect")
	assert.Equal(t, ir.TypeRef{Target: "type/primitive/string"}, *scalar.Base, "an alias of a scalar reads as the scalar over its kind")
	list := openapitest.RequireKind[*ir.List](t, read("type/L-max-docs"))
	assert.Equal(t, &ir.Constraints{MinItems: new(int64(2)), MaxItems: new(int64(3))}, list.Constraints,
		"bounds intersect down the chain")
	assert.Equal(t, "near", list.Docs.Description)
	assert.Equal(t, ir.Unmodeled{"openapi:x-k": {Value: ir.RawValue("1")}}, read("type/L-kept").Common().Unmodeled,
		"a key only the alias keeps")
	mapT := openapitest.RequireKind[*ir.Map](t, read("type/M-docs"))
	assert.Equal(t, &ir.Constraints{MinProperties: new(int64(1))}, mapT.Constraints)
	tuple := openapitest.RequireKind[*ir.Tuple](t, read("type/T-docs"))
	assert.Nil(t, tuple.Constraints, "a chain bounding nothing adds no bounds")

	for _, id := range []ir.TypeID{
		"type/E-foreign", "type/C-cut", "type/C-pattern", "type/S-pattern-b", "type/L-encoded", "type/L-ref", "type/Ref-docs",
		"type/Model-docs", "type/gone", "type/gone-deep", "type/S", "type/E", "type/primitive/string",
	} {
		typeDef, _ := registry.lookup(id)
		assert.Same(t, typeDef, read(id), "%s represents itself", id)
	}
}

// TestView_StopsAtTheNodeTheChainsShare pins the view read down to a node:
// an alias naming it is the node, and a chain past it reads to its own end.
func TestView_StopsAtTheNodeTheChainsShare(t *testing.T) {
	t.Parallel()
	registry := testRegistryReader(stubResolve(viewRegistry()), nil)
	maxDocs, _ := registry.lookup("type/L-max-docs")
	maxOnly, _ := registry.lookup("type/L-max")

	assert.Same(t, maxOnly, registry.view(maxOnly, "type/L"), "an alias naming the stop is the node")
	scalar := openapitest.RequireKind[*ir.Scalar](t, registry.view(maxDocs, "type/L"),
		"a chain read down to the stop is an alias of it")
	assert.Equal(t, ir.TypeRef{Target: "type/L"}, *scalar.Base)
	assert.Equal(t, &ir.Constraints{MinItems: new(int64(2)), MaxItems: new(int64(3))}, scalar.Constraints)
	assert.Equal(t, "near", scalar.Docs.Description)
}

// TestSharedAlias_NamesTheFirstNodeEveryChainNames pins where aliases stop being
// read through: at the first node every chain names, and nowhere where one names
// none, or no node all of them name.
func TestSharedAlias_NamesTheFirstNodeEveryChainNames(t *testing.T) {
	t.Parallel()
	registry := testRegistryReader(stubResolve(viewRegistry()), nil)
	node := func(id ir.TypeID) ir.TypeDef { typeDef, _ := registry.lookup(id); return typeDef }
	for _, tc := range []struct {
		name string
		ids  []ir.TypeID
		want ir.TypeID
	}{
		{"two aliases of one list", []ir.TypeID{"type/L-max", "type/L-ref"}, "type/L"},
		{"a chain and an alias of its end", []ir.TypeID{"type/L-max-docs", "type/L-ref"}, "type/L"},
		{"a chain and an alias of its alias", []ir.TypeID{"type/L-max-docs", "type/L-max-docs"}, "type/L-max"},
		{"three aliases of one enum", []ir.TypeID{"type/E-docs", "type/E-max", "type/E-over-docs"}, "type/E"},
		{"one alias among three of another node", []ir.TypeID{"type/E-docs", "type/E-max", "type/L-max"}, ""},
		{"aliases of two nodes", []ir.TypeID{"type/E-docs", "type/L-max"}, ""},
		{"an alias and its own end", []ir.TypeID{"type/E-docs", "type/E"}, ""},
		{"a scalar over a kind names no node", []ir.TypeID{"type/S", "type/S"}, ""},
	} {
		tds := make([]ir.TypeDef, len(tc.ids))
		for k, id := range tc.ids {
			tds[k] = node(id)
		}
		assert.Equal(t, tc.want, registry.sharedAlias(tds...), tc.name)
	}
}

// TestView_ReadsAChainToItsEnd pins view and relateAliasChainTo on a long
// chain: one of any length is read to the node it ends in, past the 64
// aliases a walk once stopped at, where one more read as no chain.
func TestView_ReadsAChainToItsEnd(t *testing.T) {
	t.Parallel()
	for _, aliases := range []int{64, 65, 200} {
		reg := viewRegistry()
		next := ir.TypeID("type/L")
		for i := range aliases {
			id := ir.TypeID(fmt.Sprintf("type/link-%d", i))
			reg[id] = &ir.Scalar{ID: id, Base: &ir.TypeRef{Target: next}}
			next = id
		}
		registry := testRegistryReader(stubResolve(reg), nil)

		_, isList := registry.view(reg[next], "").(*ir.List)

		assert.True(t, isList, "%d aliases", aliases)
		assert.Equal(t, relFirstNarrower, registry.relateAliasChainTo(reg[next], "type/L", false), "%d aliases: relateAliasChainTo reads as far", aliases)
	}
}

// TestRepresents_ReadsOnlyAnAliasChain pins which types an alias represents:
// each node its chain names, within it, but through an alias admitting null a
// use admitting null names, which adds null to it alone or more, docs counted;
// an alias's null going no further than the use's bit
// (docs/ir/scalars.md#aliases); and nothing for a node that is no alias, a
// chain naming nothing the registry holds, or a type the chain does not name.
func TestRepresents_ReadsOnlyAnAliasChain(t *testing.T) {
	t.Parallel()
	reg := nullableAliases(viewRegistry())
	registry := testRegistryReader(stubResolve(reg), nil)
	for _, tc := range []struct {
		typeDef     ir.TypeID
		id          ir.TypeID
		useNullable bool
		want        relation
	}{
		{"type/L-max-docs", "type/L-max", true, relFirstNarrower},
		{"type/L-max-docs", "type/L", true, relFirstNarrower},
		{"type/L-max", "type/L-max-docs", true, relUnrelated},
		{"type/L", "type/L", true, relUnrelated},
		{"type/gone", "type/L", true, relUnrelated},
		{"type/S", "type/primitive/string", true, relFirstNarrower},
		{"type/L-null", "type/L", true, relSecondNarrower},
		{"type/L-null-docs", "type/L", true, relUnrelated},
		{"type/L-null-max", "type/L", true, relUnrelated},
		{"type/L-over-null", "type/L", true, relUnrelated},
		{"type/L-over-null", "type/L-null", true, relFirstNarrower},
		{"type/L-over-null-docs", "type/L", true, relUnrelated},
		{"type/L-over-null-bare", "type/L", true, relSecondNarrower},
		{"type/L-null", "type/L", false, relFirstNarrower},
		{"type/L-null-docs", "type/L", false, relFirstNarrower},
		{"type/L-over-null-bare", "type/L", false, relFirstNarrower},
	} {
		assert.Equal(t, tc.want, registry.relateAliasChainTo(reg[tc.typeDef], tc.id, tc.useNullable), "%s for %s, use nullable %t", tc.typeDef, tc.id, tc.useNullable)
	}
	assert.Empty(t, cmp.Diff(nullableAliases(viewRegistry()), reg), "reading writes to no node")
}

// nullableAliases adds to reg aliases of t/L whose chains admit null: one adding
// null alone, one adding docs, one adding a bound, and over the first two, one
// holding docs and one holding nothing.
func nullableAliases(reg map[ir.TypeID]ir.TypeDef) map[ir.TypeID]ir.TypeDef {
	nullable := func(id ir.TypeID, typeCommon ir.TypeCommon, bounds *ir.Constraints) {
		typeCommon.ID = id
		reg[id] = &ir.Scalar{TypeCommon: typeCommon, Base: &ir.TypeRef{Target: "type/L", Nullable: true}, Constraints: bounds}
	}
	nullable("type/L-null", ir.TypeCommon{}, nil)
	nullable("type/L-null-docs", ir.TypeCommon{Docs: ir.Docs{Description: "near"}}, nil)
	nullable("type/L-null-max", ir.TypeCommon{}, &ir.Constraints{MaxItems: new(int64(3))})
	reg["type/L-over-null"] = &ir.Scalar{ID: "type/L-over-null", Base: &ir.TypeRef{Target: "type/L-null"},
		Docs: ir.Docs{Description: "over"}}
	reg["type/L-over-null-docs"] = &ir.Scalar{ID: "type/L-over-null-docs", Base: &ir.TypeRef{Target: "type/L-null-docs"}}
	reg["type/L-over-null-bare"] = &ir.Scalar{ID: "type/L-over-null-bare", Base: &ir.TypeRef{Target: "type/L-null"}}
	return reg
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestTypeJudge_AnAliasOfTheTopTypeIsJudgedByWhatItsSourceAdmits pins an
// alias of the top type saying something of its values against a kind, in
// either order: disjoint where its source, or an alias below, admits no
// instance of the kind; the kind narrower where every source admits every one
// and a type replacing the alias loses nothing, what a node declared apart
// keeps aside; and an overlap where a source admits some, is read inexactly,
// or the alias, hoisted where it is declared, keeps what a replacement loses.
// An alias keeping an `if` is judged as any other, by what its source admits.
func TestTypeJudge_AnAliasOfTheTopTypeIsJudgedByWhatItsSourceAdmits(t *testing.T) {
	t.Parallel()
	top := primitiveRef(ir.PrimitiveAny)
	not, condition := ir.Unmodeled{"openapi:not": kept(`{"type":"string"}`)}, ir.Unmodeled{"openapi:if-then-else": kept(`{}`)}
	alias := func(id ir.TypeID, at jsontext.Pointer, base ir.TypeRef, unmodeled ir.Unmodeled) *ir.Scalar {
		return &ir.Scalar{ID: id, Base: &base, Unmodeled: unmodeled, Provenance: ptrAt(at)}
	}
	reg := narrowingRegistry()
	reg["type/admitting"] = alias("type/admitting", "/untyped/admitting", top, not)
	reg["type/refusing"] = alias("type/refusing", "/refusing/x", top, not)
	reg["type/some"] = alias("type/some", "/some/x", top, not)
	reg["type/loose"] = alias("type/loose", "/loose/x", top, not)
	reg["type/other-top"] = alias("type/other-top", "/untyped/other-top", top, ir.Unmodeled{"openapi:not": kept(`{"type":"integer"}`)})
	reg["type/conditional"] = alias("type/conditional", "/untyped/conditional", top, condition)
	reg["type/conditional-refusing"] = alias("type/conditional-refusing", "/refusing/conditional", top, condition)
	reg["type/over-refusing"] = alias("type/over-refusing", "/untyped/over-refusing", ref("type/refusing"), nil)
	reg["type/over-conditional"] = alias("type/over-conditional", "/untyped/over-conditional", ref("type/conditional"), nil)
	reg["type/over-admitting"] = alias("type/over-admitting", "/untyped/over-admitting", ref("type/admitting"), nil)
	hoistedAlias := alias("type/hoisted", "/untyped/hoisted", top, not)
	hoistedAlias.Anonymous = true
	reg["type/hoisted"] = hoistedAlias
	documented := alias("type/documented", "/untyped/documented", top, nil)
	documented.Docs = ir.Docs{Description: "carried"}
	reg["type/documented"] = documented
	reg["type/described-integer"] = &ir.Scalar{ID: "type/described-integer", Base: new(primitiveRef(ir.PrimitiveInteger)),
		Docs: ir.Docs{Description: "an integer"}}
	stubbed, _ := stubMerger(reg)
	integer := primitiveRef(ir.PrimitiveInteger)
	for _, tc := range []struct {
		name  string
		alias ir.TypeID
		kind  ir.TypeRef
		want  relation
	}{
		{"a source admitting every integer", "type/admitting", integer, secondTypeIsNarrower},
		{"a source admitting no integer", "type/refusing", integer, relDisjoint},
		{"a source admitting some integers", "type/some", integer, relOverlap},
		{"a source admitting some integers beside int32", "type/some", primitiveRef(ir.PrimitiveInt32), relUndecided},
		{"a source read inexactly", "type/loose", integer, relUndecided},
		{"an if whose source admits every integer", "type/conditional", integer, secondTypeIsNarrower},
		{"an if beside a source admitting none", "type/conditional-refusing", integer, relDisjoint},
		{"an alias over one admitting none", "type/over-refusing", integer, relDisjoint},
		{"an alias over one keeping an if", "type/over-conditional", integer, relOverlap},
		{"an alias over one saying more", "type/over-admitting", integer, relOverlap},
		{"one hoisted where it is declared", "type/hoisted", integer, relOverlap},
		{"one documented, carried down", "type/documented", integer, secondTypeIsNarrower},
		{"a kind saying more", "type/admitting", ref("type/described-integer"), secondTypeIsNarrower},
		{"an alias of the top type beside another", "type/admitting", ref("type/other-top"), relUnrelated},
	} {
		assert.Equal(t, tc.want, judge(stubbed).relate(ref(tc.alias), tc.kind), tc.name)
		assert.Equal(t, tc.want.flipped(), judge(stubbed).relate(tc.kind, ref(tc.alias)), "%s, swapped", tc.name)
	}
}

// TestFold_ADroppedDeclarationsShapeGoesWithIt pins what a declaration the
// field drops gives it of what its property keeps: not a keyword it writes
// itself for want of a home on its type, which the declaration kept verbatim
// holds, but a note, a use-bound keyword, an extension, an entry written
// elsewhere, what a fold kept of another declaration, and an entry of another
// vocabulary.
func TestFold_ADroppedDeclarationsShapeGoesWithIt(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(narrowingRegistry())
	decls := declsOf(primitiveRef(ir.PrimitiveInteger).Target, primitiveRef(ir.PrimitiveString).Target)
	under := func(suffix jsontext.Pointer) ir.Provenance { return ptrAt(declaredAt(0) + "/" + suffix) }
	decls[0].property.Unmodeled = ir.Unmodeled{
		"openapi:properties": {Value: ir.RawValue(`{}`), Provenance: under("properties")},
		"openapi:readOnly":   {Value: ir.RawValue(`true`), Provenance: under("readOnly")},
		"openapi:x-tag":      {Value: ir.RawValue(`1`), Provenance: under("x-tag")},
		"openapi:maxLength":  {Value: ir.RawValue(`1`), Provenance: ptrAt("/elsewhere/maxLength")},
		"openapi:conflicting-redeclaration/elsewhere": {Value: ir.RawValue(`{}`), Provenance: ptrAt("/elsewhere")},
		"graphql:shape": {Value: ir.RawValue(`{}`), Provenance: under("shape")},
	}

	got := stubbed.fold(decls)

	assert.Equal(t, primitiveRef(ir.PrimitiveString).Target, got.Type.Target)
	for _, key := range []string{"openapi:readOnly", "openapi:x-tag", "openapi:maxLength",
		"openapi:conflicting-redeclaration/elsewhere", "graphql:shape"} {
		assert.Contains(t, got.Unmodeled, key)
	}
	assert.NotContains(t, got.Unmodeled, "openapi:properties", "the shape passed over goes with it")
	assert.Contains(t, got.Unmodeled, passedOverDeclarationKey+string(declaredAt(0)), "the declaration is kept verbatim")
}

// TestTopAliasAgainstKind_ReadsNothingOfAChainItCannotRead pins the judgment's
// guard: an alias of the top type over a type the registry lacks reads
// nothing.
func TestTopAliasAgainstKind_ReadsNothingOfAChainItCannotRead(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(narrowingRegistry())
	typeDef := &ir.Scalar{ID: "type/alias", Base: new(ref("type/missing")), Provenance: ptrAt("/untyped/alias")}

	_, read := topAliasAgainstKind(judge(stubbed).siteJudge, typeDef, valueKind{primitive: ir.PrimitiveAny}, nil, 0, InstanceInteger, true)

	assert.False(t, read)
}

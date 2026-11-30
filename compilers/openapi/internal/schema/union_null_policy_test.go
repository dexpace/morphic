// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// nullBodySpellings writes a union beside body flat, beside an allOf of the
// body and on an entry after it, with where each spelling writes the union.
func nullBodySpellings(body, union string) map[string][2]string {
	return map[string][2]string{
		"Flat":   {"{" + body + ", " + union + "}", ""},
		"Beside": {"{allOf: [{" + body + "}], " + union + "}", ""},
		"Entry":  {"{allOf: [{" + body + "}, {" + union + "}]}", "/allOf/1"},
	}
}

// warningsUnder returns the warnings drawn at or beneath the schema name.
func warningsUnder(diags []ir.Diagnostic, name string) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, diagnostic := range diags {
		at := string(diagnostic.Provenance.Pointer)
		if diagnostic.Severity == ir.SeverityWarning && (at == "/components/schemas/"+name || strings.HasPrefix(at, "/components/schemas/"+name+"/")) {
			out = append(out, diagnostic)
		}
	}
	return out
}

// TestUnion_ANullOnlyBodyNamesItsDeadBranchesAtTheUnion holds a union every
// branch of which shares no kind with a body admitting null alone, at 3.0 and
// 3.1 and in every spelling, to the closed empty Enum the body is, keeping the
// union once, with the one warning naming each dead branch at the union
// keyword and none at the schema
// (docs/compilers/openapi.md#union-beside-structure).
func TestUnion_ANullOnlyBodyNamesItsDeadBranchesAtTheUnion(t *testing.T) {
	t.Parallel()
	for version, null := range map[string]string{"3.0.3": "type: object, enum: [null], nullable: true", "3.1.0": "type: 'null'"} {
		spellings := nullBodySpellings(null, "anyOf: [{type: string}, {type: integer}]")
		var written strings.Builder
		for name, spelling := range spellings {
			written.WriteString("    " + name + ": " + spelling[0] + "\n")
		}
		doc, diags := parseFull(t, openapitest.ComponentSpecVer(version, written.String()))
		openapitest.RequireNoErrorDiags(t, diags)
		for name, spelling := range spellings {
			enum, ok := typeByName(doc, name).(*ir.Enum)
			require.True(t, ok, "%s %s is the null type; got %T", version, name, typeByName(doc, name))
			assert.Empty(t, enum.Members, name)
			assert.Equal(t, ir.ReasonDegradedLowering, enum.Unmodeled["openapi:anyOf"].Reason, "%s %s", version, name)
			warned := warningsUnder(diags, name)
			require.Len(t, warned, 1, "%s %s", version, name)
			assert.Equal(t, "/components/schemas/"+name+spelling[1]+"/anyOf", string(warned[0].Provenance.Pointer), "%s %s", version, name)
			assert.Contains(t, warned[0].Message, "2 of the 2 branches of this anyOf share no value", "%s %s", version, name)
		}
	}
}

// TestUnion_ThePolicyLeavesNullAloneWhereNoBranchLives holds a conjunction the
// nullable-inference policy reads as admitting null while no branch of its
// union lives, at 3.0 and 3.1 and in every spelling: a null branch beside an
// object keeping null out, alone or beside a dead branch, a restating one
// among them, and a `nullable: true` beside an object. With the policy on, the
// position is null alone behind a reference the policy marks, dead branches
// named at the union; with it off, the null branch is dead, so the object body
// keeps the union with the warning that no instance satisfies the schema
// (docs/compilers/openapi.md#union-beside-structure).
func TestUnion_ThePolicyLeavesNullAloneWhereNoBranchLives(t *testing.T) {
	t.Parallel()
	const object = "type: object, properties: {a: {type: string}}"
	for version, null := range map[string]string{"3.0.3": "{type: object, enum: [null], nullable: true}", "3.1.0": "{type: 'null'}"} {
		rows := map[string]struct {
			union string
			dead  bool
		}{
			"Lone":      {"oneOf: [" + null + "]", false},
			"Restating": {"oneOf: [{type: 'null', properties: {a: {type: string}}}]", false},
			"Dead":      {"oneOf: [" + null + ", {type: integer}]", true},
		}
		if version == "3.0.3" {
			delete(rows, "Restating")
		}
		var written strings.Builder
		holder := "    Holder:\n      type: object\n      properties:\n"
		for row, union := range rows {
			for name, spelling := range nullBodySpellings(object, union.union) {
				written.WriteString("    " + row + name + ": " + spelling[0] + "\n")
				holder += "        p" + row + name + ": {$ref: '#/components/schemas/" + row + name + "'}\n"
			}
		}
		spec := openapitest.ComponentSpecVer(version, written.String()+holder)
		for _, off := range []bool{false, true} {
			doc, diags := schema.LowerSpecWith(t, spec, lowering.Policy{NullableInference: lowering.NullableInference{Disabled: off}})
			openapitest.RequireNoErrorDiags(t, diags)
			holderModel, ok := typeByName(doc, "Holder").(*ir.Model)
			require.True(t, ok)
			properties := openapitest.PropertiesByWire(holderModel.Properties)
			for row, union := range rows {
				for name, spelling := range nullBodySpellings(object, union.union) {
					label := version + " " + row + name
					warned := warningsUnder(diags, row+name)
					if off {
						_, isModel := typeByName(doc, row+name).(*ir.Model)
						assert.True(t, isModel, "%s is its object body with the policy off", label)
						require.Len(t, warned, 1, label)
						assert.Equal(t, "/components/schemas/"+row+name, string(warned[0].Provenance.Pointer), label)
						assert.False(t, properties["p"+row+name].Type.Nullable, label)
						continue
					}
					enum, isEnum := typeByName(doc, row+name).(*ir.Enum)
					require.True(t, isEnum, "%s is null alone; got %T", label, typeByName(doc, row+name))
					assert.Empty(t, enum.Members, label)
					ref := properties["p"+row+name].Type
					assert.True(t, ref.Nullable, label)
					assert.Equal(t, lowering.NullableInferenceHeuristic, ref.Inferred, label)
					assert.True(t, openapitest.HasDiagCodeAt(diags, diag.InferredNullable,
						"/components/schemas/"+row+name+spelling[1]+"/oneOf/0"), "%s: the policy's null is said at its branch", label)
					if !union.dead {
						assert.Empty(t, warned, label)
						continue
					}
					require.Len(t, warned, 1, label)
					assert.Equal(t, "/components/schemas/"+row+name+spelling[1]+"/oneOf", string(warned[0].Provenance.Pointer), label)
				}
			}
		}
	}
}

// TestUnion_ThePolicysNullableLeavesNullAloneWhereNoBranchLives holds a
// `nullable: true` the policy reads beside an object and a union no branch of
// which shares a kind with it, flat and on an entry writing no properties, to
// null alone with the dead branch named at the union, and, with the policy
// off at 3.0, where the keyword is the type's, to the object keeping the
// union with the warning at the schema.
func TestUnion_ThePolicysNullableLeavesNullAloneWhereNoBranchLives(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		spec := openapitest.ComponentSpecVer(version, `    Flat: {type: object, nullable: true, properties: {a: {type: string}}, oneOf: [{type: string}]}
    Entry: {allOf: [{type: object, properties: {a: {type: string}}}, {nullable: true, type: object}], oneOf: [{type: string}]}
`)
		for _, off := range []bool{false, true} {
			doc, diags := schema.LowerSpecWith(t, spec, lowering.Policy{NullableInference: lowering.NullableInference{Disabled: off}})
			for _, name := range []string{"Flat", "Entry"} {
				warned := warningsUnder(diags, name)
				require.Len(t, warned, 1, "%s %s %t", version, name, off)
				if off {
					_, isModel := typeByName(doc, name).(*ir.Model)
					assert.True(t, isModel, "%s %s", version, name)
					assert.Equal(t, "/components/schemas/"+name, string(warned[0].Provenance.Pointer), "%s %s", version, name)
					continue
				}
				_, isEnum := typeByName(doc, name).(*ir.Enum)
				assert.True(t, isEnum, "%s %s is null alone; got %T", version, name, typeByName(doc, name))
				assert.Equal(t, "/components/schemas/"+name+"/oneOf", string(warned[0].Provenance.Pointer), "%s %s", version, name)
			}
		}
	}
}

// TestUnion_ANullAlonePrincipalIsNamedAsTheNodeItIs holds the report of what an
// entry beside a union principal keeps to what the position lowered to: where
// the conjunction leaves null alone, the enum of null, never the nullable
// reference the union written alone collapses to, and where a branch is dead,
// that union's node.
func TestUnion_ANullAlonePrincipalIsNamedAsTheNodeItIs(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    M:
      allOf:
        - {type: [string, 'null'], allOf: [{minLength: 1}]}
        - {oneOf: [{type: object, properties: {u: {type: string}}}, {type: 'null'}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	_, isEnum := typeByName(doc, "M").(*ir.Enum)
	require.True(t, isEnum, "M is null alone")
	message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/M/allOf/0/allOf/0")
	assert.Contains(t, message, `a node of kind "enum"`)
	assert.NotContains(t, message, "nullable reference")
}

// TestUnion_ANullOnlyOutcomeLowersAsItsNullTwin holds a union of an integer
// and null beside a string admitting null, the 3.1 type list and the 3.0
// nullable, under either policy and in every spelling, to what `{type:
// 'null'}` lowers to: the empty Enum typed by no kind, keeping the union and
// no type, the one warning naming the dead integer branch at the union
// keyword (docs/compilers/openapi.md#union-null-only).
func TestUnion_ANullOnlyOutcomeLowersAsItsNullTwin(t *testing.T) {
	t.Parallel()
	bodies := map[string][2]string{
		"3.1.0": {"type: [string, 'null']", "{type: 'null'}"},
		"3.0.3": {"type: string, nullable: true", "{type: object, enum: [null], nullable: true}"},
	}
	for version, written := range bodies {
		spellings := twinSpellings(written[0], "oneOf: [{type: integer}, "+written[1]+"]")
		var schemas strings.Builder
		for name, schema := range spellings {
			schemas.WriteString("    " + name + ": " + schema + "\n")
		}
		for _, off := range []bool{false, true} {
			doc, diags := schema.LowerSpecWith(t, openapitest.ComponentSpecVer(version, schemas.String()),
				lowering.Policy{NullableInference: lowering.NullableInference{Disabled: off}})
			openapitest.RequireNoErrorDiags(t, diags)
			for name := range spellings {
				label := fmt.Sprintf("%s %s off=%t", version, name, off)
				enum, ok := typeByName(doc, name).(*ir.Enum)
				require.True(t, ok, "%s: got %T", label, typeByName(doc, name))
				assert.Empty(t, enum.Members, label)
				assert.Equal(t, ir.PrimitiveAny, enum.ValueType, label)
				assert.Equal(t, []string{"openapi:oneOf"}, slices.Sorted(maps.Keys(enum.Unmodeled)), label)
				warned := warningsUnder(diags, name)
				require.Len(t, warned, 1, label)
				assert.True(t, strings.HasSuffix(string(warned[0].Provenance.Pointer), "/oneOf"), label)
				assert.Contains(t, warned[0].Message, "oneOf/0: integer", label)
			}
		}
	}
}

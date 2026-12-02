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

// nullBodySpellings writes a union beside body in every placement
// openapitest.Spellings gives, with where each writes the union.
func nullBodySpellings(body, union string) map[string][2]string {
	return withUnionAt(openapitest.Spellings(body, union))
}

// withUnionAt pairs each spelling with where its placement writes the union.
func withUnionAt(spellings map[string]string) map[string][2]string {
	out := map[string][2]string{}
	for name, spelling := range spellings {
		out[name] = [2]string{spelling, openapitest.PartsAt(name, true)}
	}
	return out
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
		placed := openapitest.Spellings(null, "anyOf: [{type: string}, {type: integer}]")
		if version == "3.0.3" {
			placed = openapitest.Except(placed, "defect: at 3.0 a null-only body and a union written on the one entry "+
				"draw no warning that no instance satisfies the union", "OneEntry")
		}
		spellings := withUnionAt(placed)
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

// TestUnion_ThePolicyLeavesNullAloneWhereNoBranchLives holds a null branch
// beside an object keeping null out, alone, restating the object or beside a
// dead branch, at 3.0 and 3.1 in every spelling. With the nullable-inference
// policy on, null branches alone lift onto the reference to the object's
// Model, which the policy marks and which keeps what a branch writes beside
// its null, with no warning; beside a dead branch the position is null alone,
// the dead branch named at the union. With the policy off the null branch is
// dead: the object keeps the union, warning at the schema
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
					ref := properties["p"+row+name].Type
					assert.True(t, ref.Nullable, label)
					assert.Equal(t, lowering.NullableInferenceHeuristic, ref.Inferred, label)
					assert.True(t, openapitest.HasDiagCodeAt(diags, diag.InferredNullable,
						"/components/schemas/"+row+name+spelling[1]+"/oneOf/0"), "%s: the policy's null is said at its branch", label)
					if !union.dead {
						model, isModel := typeByName(doc, row+name).(*ir.Model)
						require.True(t, isModel, "%s is its object body behind the lifted null; got %T", label, typeByName(doc, row+name))
						assert.Len(t, model.Properties, 1, "%s: its members stay members", label)
						assert.NotContains(t, model.Unmodeled, "openapi:oneOf", "%s: the lifted union is said", label)
						if row == "Restating" {
							assert.Equal(t, ir.ReasonNoIRHome, model.Unmodeled["openapi:oneOf/0"].Reason, "%s keeps what its null branch writes", label)
						}
						assert.Empty(t, warned, label)
						continue
					}
					enum, isEnum := typeByName(doc, row+name).(*ir.Enum)
					require.True(t, isEnum, "%s is null alone; got %T", label, typeByName(doc, row+name))
					assert.Empty(t, enum.Members, label)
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
		spellings := openapitest.Spellings(written[0], "oneOf: [{type: integer}, "+written[1]+"]")
		var schemas strings.Builder
		for name, spelled := range spellings {
			schemas.WriteString("    " + name + ": " + spelled + "\n")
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

// TestUnion_AOneOfRefusesANullItsBranchesShare holds a oneOf of two format
// branches beside a string admitting null, in every spelling, to the Union of
// the two formats behind a reference null matches more than one branch of,
// which the oneOf refuses: at 3.1, and at 3.0 with the policy off, no null,
// with one warning at the oneOf naming both branches; at 3.0 with it on, the
// nullable the policy reads, marked inferred
// (docs/compilers/openapi.md#union-null-only).
func TestUnion_AOneOfRefusesANullItsBranchesShare(t *testing.T) {
	t.Parallel()
	bodies := map[string]string{"3.1.0": "type: [string, 'null']", "3.0.3": "type: string, nullable: true"}
	for version, body := range bodies {
		spellings := openapitest.Spellings(body, "oneOf: [{format: uuid}, {format: date}]")
		var schemas strings.Builder
		holder := "    Holder:\n      type: object\n      properties:\n"
		for name, spelled := range spellings {
			schemas.WriteString("    " + name + ": " + spelled + "\n")
			holder += "        p" + name + ": {$ref: '#/components/schemas/" + name + "'}\n"
		}
		for _, off := range []bool{false, true} {
			doc, diags := schema.LowerSpecWith(t, openapitest.ComponentSpecVer(version, schemas.String()+holder),
				lowering.Policy{NullableInference: lowering.NullableInference{Disabled: off}})
			openapitest.RequireNoErrorDiags(t, diags)
			holderModel, ok := typeByName(doc, "Holder").(*ir.Model)
			require.True(t, ok)
			properties := openapitest.PropertiesByWire(holderModel.Properties)
			widened := version == "3.0.3" && !off
			for name := range spellings {
				label := fmt.Sprintf("%s %s off=%t", version, name, off)
				union, ok := typeByName(doc, name).(*ir.Union)
				require.True(t, ok, "%s: got %T", label, typeByName(doc, name))
				assert.Len(t, union.Variants, 2, label)
				assert.Equal(t, widened, properties["p"+name].Type.Nullable, label)
				warned := warningsUnder(diags, name)
				if widened {
					assert.Empty(t, warned, label)
					assert.Equal(t, lowering.NullableInferenceHeuristic, properties["p"+name].Type.Inferred, label)
					continue
				}
				require.Len(t, warned, 1, label)
				assert.True(t, strings.HasSuffix(string(warned[0].Provenance.Pointer), "/oneOf"), label)
				assert.Contains(t, warned[0].Message, "oneOf/0, oneOf/1", label)
			}
		}
	}
}

// TestUnion_AOneOfReadsALongBranchToItsEnd holds a oneOf whose third branch
// is a chain of 300 allOf references ending on a string, beside a string
// admitting null, to the null verdict, which no depth cuts: the chain keeps
// null out, the two format branches leave it in, so the oneOf refuses it, the
// reference admits none, and the one warning names those two branches.
func TestUnion_AOneOfReadsALongBranchToItsEnd(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	var written strings.Builder
	written.WriteString("    Past: {type: [string, 'null'], oneOf: [{format: uuid}, {format: date}, {allOf: [" + ref("B0") + "]}]}\n")
	written.WriteString("    Holder: {type: object, properties: {p: " + ref("Past") + "}}\n")
	for i := range 300 {
		fmt.Fprintf(&written, "    B%d: {allOf: [%s]}\n", i, ref(fmt.Sprintf("B%d", i+1)))
	}
	written.WriteString("    B300: {type: string}\n")
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
	openapitest.RequireNoErrorDiags(t, diags)
	holder, ok := typeByName(doc, "Holder").(*ir.Model)
	require.True(t, ok)
	assert.False(t, openapitest.PropertiesByWire(holder.Properties)["p"].Type.Nullable, "the oneOf refuses the null")
	warned := warningsUnder(diags, "Past")
	require.Len(t, warned, 1)
	assert.Contains(t, warned[0].Message, "null matches 2 of the 3 branches of this oneOf (oneOf/0, oneOf/1)")
}

// TestUnionBeside_ADeadBranchBesideAnObjectOrAStringIsNamedByWhatTheBodyAdmits
// holds the report of a boolean branch beside an object or a string to the
// kinds the body admits, never objects alone.
func TestUnionBeside_ADeadBranchBesideAnObjectOrAStringIsNamedByWhatTheBodyAdmits(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    A: {type: object, properties: {a: {type: string}}}\n"+
		"    OS: {type: [object, string], oneOf: [{$ref: '#/components/schemas/A'}, {type: boolean}]}\n"))
	warned := warningsUnder(diags, "OS")
	require.Len(t, warned, 1)
	assert.Contains(t, warned[0].Message, "admits only an instance of type object or string, and 1 of its branches admits none of them")
}

// TestUnion_AOneOfLeadingRoundToItselfIsReadOnce holds a oneOf whose branch
// leads back to its own schema, directly, through another such schema and
// through an allOf, beside a string admitting null, to a compile that ends:
// reading whether the oneOf refuses null reads each branch apart from any
// union reading, so no reading enters itself again.
func TestUnion_AOneOfLeadingRoundToItselfIsReadOnce(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    S: {type: [string, 'null'], oneOf: [{format: uuid}, {$ref: '#/components/schemas/S'}]}
    A: {type: [string, 'null'], oneOf: [{format: uuid}, {$ref: '#/components/schemas/B'}]}
    B: {type: [string, 'null'], oneOf: [{format: date}, {$ref: '#/components/schemas/A'}]}
    C: {type: [string, 'null'], oneOf: [{format: uuid}, {allOf: [{$ref: '#/components/schemas/C'}]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"S", "A", "B", "C"} {
		assert.NotNil(t, typeByName(doc, name), name)
	}
}

// TestUnion_ANullBranchBesideALiveOneIsDeadWithThePolicyOff holds a null
// branch beside an object branch that lives, the union flat and beside an
// allOf of the body: with the policy off, read as written, the null shares no
// value with the object, so it is no variant, kept under its index with the
// one warning naming it, and the reference admits no null.
func TestUnion_ANullBranchBesideALiveOneIsDeadWithThePolicyOff(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{type: 'null'}, {$ref: '#/components/schemas/A'}]"
	spec := openapitest.ComponentSpecVer("3.1.0", `    A: {type: object, properties: {x: {type: string}}}
    Flat: {type: object, properties: {a: {type: string}}, `+union+`}
    Beside: {allOf: [{type: object, properties: {a: {type: string}}}], `+union+`}
`)
	doc, diags := schema.LowerSpecWith(t, spec, lowering.Policy{NullableInference: lowering.NullableInference{Disabled: true}})
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Flat", "Beside"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s: got %T", name, typeByName(doc, name))
		assert.Len(t, union.Variants, 1, name)
		assert.Contains(t, union.Unmodeled, "openapi:oneOf/0", "%s keeps the null branch", name)
		warned := warningsUnder(diags, name)
		require.Len(t, warned, 1, name)
		assert.Contains(t, warned[0].Message, "oneOf/0: null", name)
	}
}

// TestUnion_ThePolicysNullIsSaidToBeThePolicys holds the info of a position the
// nullable-inference policy leaves null alone to where its null comes from, a
// 3.0 `nullable: true` over the position, never a branch sharing null with the
// rest, which none does; a null branch the policy lifts onto an object is said
// at the branch, the position no enum.
func TestUnion_ThePolicysNullIsSaidToBeThePolicys(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", `    Nullable: {type: object, nullable: true, properties: {a: {type: string}}, oneOf: [{type: string}]}
    Lifted: {type: object, properties: {a: {type: string}}, oneOf: [{type: object, enum: [null], nullable: true}]}
`))
	told := map[string][]string{}
	for _, diagnostic := range diags {
		if name, ok := strings.CutPrefix(string(diagnostic.Provenance.Pointer), "/components/schemas/"); ok && strings.Contains(diagnostic.Message, "enum with no member") {
			told[name] = append(told[name], diagnostic.Message)
		}
	}
	require.Len(t, told["Nullable"], 1)
	assert.Contains(t, told["Nullable"][0], "reads its nullable: true")
	assert.NotContains(t, told["Nullable"][0], "but null,")
	assert.Empty(t, told["Lifted"], "the lifted null leaves the object its Model")
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.InferredNullable, "/components/schemas/Lifted/oneOf/0"))
}
